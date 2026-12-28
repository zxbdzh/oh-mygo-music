// Package listening 在宿主内访问用户授权的 WebDAV，插件只收发进度。
package listening

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"runtime"
	"strings"
	"time"

	"mygo-music/internal/credential"
	"mygo-music/internal/i18n"
)

const Source = "fanqie-novel"
const maxSize = 2 << 20

var (
	number  = regexp.MustCompile(`^[0-9]{1,24}$`)
	device  = regexp.MustCompile(`^[a-f0-9]{32}$`)
	invalid = errors.New(i18n.T("The progress file looks wrong, the local record is kept"))
)

type Mark struct {
	Chapter  string           `json:"chapter"`
	Position int64            `json:"positionMs"`
	Duration int64            `json:"durationMs"`
	Tone     string           `json:"tone"`
	Updated  int64            `json:"updated"`
	Device   string           `json:"device"`
	Clock    map[string]int64 `json:"clock"`
}

type File struct {
	Device string          `json:"device"`
	Books  map[string]Mark `json:"books"`
}

func (f File) valid(id string) bool {
	if f.Device != id || !device.MatchString(id) || f.Books == nil || len(f.Books) > 5000 {
		return false
	}
	for book, m := range f.Books {
		if !number.MatchString(book) || !number.MatchString(m.Chapter) || !number.MatchString(m.Tone) ||
			m.Device != id || m.Clock[id] < 1 || len(m.Clock) > 128 || m.Updated < 1 || m.Updated > 253402300799999 ||
			m.Position < 0 || m.Position > 604800000 || m.Duration < 0 || m.Duration > 604800000 {
			return false
		}
		for k, v := range m.Clock {
			if !device.MatchString(k) || v < 1 || v > 9007199254740991 {
				return false
			}
		}
	}
	return true
}

type Config struct {
	Server    string `json:"server"`
	Directory string `json:"directory"`
	Username  string `json:"username"`
}

func (c Config) Normalize() (Config, error) {
	u, err := url.Parse(strings.TrimSpace(c.Server))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return c, errors.New(i18n.T("Enter an HTTPS address; username and password go in their own fields"))
	}
	c.Username = strings.TrimSpace(c.Username)
	if c.Username == "" || strings.Contains(c.Username, ":") {
		return c, errors.New(i18n.T("Enter a valid WebDAV username"))
	}
	c.Server = strings.TrimRight(u.String(), "/") + "/"
	if strings.TrimSpace(c.Directory) == "" {
		c.Directory = "myMusic"
	}
	var parts []string
	for _, s := range strings.Split(strings.TrimSpace(c.Directory), "/") {
		if s == "" {
			continue
		}
		if s == "." || s == ".." || strings.Contains(s, `\`) {
			return c, errors.New(i18n.T("Enter a WebDAV folder"))
		}
		parts = append(parts, s)
	}
	c.Directory = strings.Join(parts, "/") + "/"
	return c, nil
}

func hash(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func (c Config) Binding() string {
	if c.Server == "" {
		return ""
	}
	return hash(c.Server + "\x00" + c.Username + "\x00" + c.Directory)
}

func (c Config) target() string { return "OhMyGoMusic/listening/" + c.Binding() }

// SavedPassword 只复用本机已保存的连接，不改变听书目录或同步开关。
func (c Config) SavedPassword() (string, error) {
	safe, err := c.Normalize()
	if err != nil || safe != c {
		return "", errors.New(i18n.N("Save the audiobook WebDAV connection first"))
	}
	pass, ok, err := credential.Get(c.target())
	if err != nil || !ok || pass == "" {
		return "", errors.New(i18n.N("Enter the WebDAV password again"))
	}
	return pass, nil
}

func (c Config) Store(password string) error {
	if password == "" {
		if _, ok, err := credential.Get(c.target()); err != nil || !ok {
			return errors.New(i18n.T("Enter the WebDAV password"))
		}
		return nil
	}
	if credential.Set(c.target(), password) != nil {
		if runtime.GOOS == "darwin" {
			return errors.New(i18n.T("Could not save to the macOS Keychain"))
		}
		return errors.New(i18n.T("Could not save to the Windows Credential Manager"))
	}
	return nil
}

type Folder struct {
	speedIDs                           []string
	client                             http.Client
	base, relative, username, password string
}

func (c Config) Open(user string) (*Folder, error) {
	safe, err := c.Normalize()
	if err != nil || safe != c {
		return nil, errors.New(i18n.T("Check the WebDAV settings again"))
	}
	if user != "guest" {
		if !number.MatchString(user) {
			return nil, errors.New(i18n.T("Confirm the Tomato login first"))
		}
		user = hash(user)
	}
	password, ok, err := credential.Get(c.target())
	if err != nil || !ok || password == "" {
		return nil, errors.New(i18n.T("Save the WebDAV password again"))
	}
	dir := strings.TrimPrefix(c.Directory, "/") + "fanqie/v1/" + user + "/"
	return &Folder{client: http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		base: c.Server, relative: dir, username: c.Username, password: password}, nil
}

func (f *Folder) request(ctx context.Context, method, rel string, data []byte) ([]byte, int, error) {
	target := f.base + (&url.URL{Path: rel}).EscapedPath()
	build := func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(data))
		if err != nil {
			return nil, errors.New(i18n.T("That WebDAV address is not valid"))
		}
		req.SetBasicAuth(f.username, f.password)
		if method == "PROPFIND" {
			req.Header.Set("Depth", "1")
			req.Header.Set("Content-Type", "application/xml; charset=utf-8")
		}
		if method == "PUT" {
			req.Header.Set("Content-Type", "application/json")
		}
		return req, nil
	}
	req, err := build()
	if err != nil {
		return nil, 0, err
	}
	res, err := f.client.Do(req)
	// 电脑休眠或切网之后，连接池里的空闲连接可能已经被对端悄悄丢掉，第一次请求要干等到
	// 总超时才失败；失败的那条连接 net/http 会自己丢弃，重新构造请求换条连接再试一次。
	if err != nil && ctx.Err() == nil {
		if again, buildErr := build(); buildErr == nil {
			res, err = f.client.Do(again)
		}
	}
	if err != nil {
		return nil, 0, errors.New(i18n.T("Could not reach WebDAV: check the network and the HTTPS certificate"))
	}
	defer res.Body.Close()
	code := res.StatusCode
	if method == "MKCOL" && code == 405 {
		return nil, code, nil
	}
	if code < 200 || code >= 300 {
		return nil, code, fmt.Errorf(i18n.T("WebDAV request failed (HTTP %d)"), code)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxSize+1))
	if err != nil || len(body) > maxSize {
		return nil, code, invalid
	}
	return body, code, nil
}

func (f *Folder) Read(ctx context.Context) ([]File, error) {
	list := func() ([]byte, int, error) {
		return f.request(ctx, "PROPFIND", f.relative, []byte(`<propfind xmlns="DAV:"><prop><resourcetype/></prop></propfind>`))
	}
	body, code, err := list()
	if code == 404 || code == 409 {
		var dir string
		for _, part := range strings.Split(strings.TrimSuffix(f.relative, "/"), "/") {
			dir += part + "/"
			if _, _, err = f.request(ctx, "MKCOL", dir, nil); err != nil {
				return nil, err
			}
		}
		body, _, err = list()
	}
	if err != nil {
		return nil, err
	}
	var index struct {
		XMLName xml.Name `xml:"multistatus"`
		Hrefs   []string `xml:"response>href"`
	}
	if xml.Unmarshal(body, &index) != nil {
		return nil, invalid
	}
	f.speedIDs = nil
	seen := map[string]bool{}
	files := []File{}
	for _, href := range index.Hrefs {
		// 服务器返回的 href 只提取设备号，不跟随链接，不把凭据送到其他主机。
		u, err := url.Parse(href)
		if err != nil || !strings.HasSuffix(u.Path, ".json") {
			continue
		}
		id := strings.TrimSuffix(path.Base(u.Path), ".json")
		// 旧版只认 <设备号>.json；倍速文件不参与章节校验，也不能阻塞进度合并。
		if key, ok := strings.CutSuffix(id, ".speed"); ok && device.MatchString(key) && len(f.speedIDs) < 128 {
			f.speedIDs = append(f.speedIDs, key)
			continue
		}
		if !device.MatchString(id) || seen[id] {
			continue
		}
		seen[id] = true
		if len(seen) > 128 {
			return nil, invalid
		}
		raw, _, err := f.request(ctx, http.MethodGet, f.relative+id+".json", nil)
		if err != nil {
			return nil, err
		}
		var file File
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&file) != nil || decoder.Decode(new(any)) != io.EOF || !file.valid(id) {
			return nil, invalid
		}
		files = append(files, file)
	}
	return files, nil
}

func (f *Folder) Write(ctx context.Context, id string, file File) error {
	if !file.valid(id) {
		return invalid
	}
	body, err := json.Marshal(file)
	if err != nil || len(body) > maxSize {
		return invalid
	}
	_, _, err = f.request(ctx, http.MethodPut, f.relative+id+".json", body)
	return err
}

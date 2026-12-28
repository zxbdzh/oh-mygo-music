package devicesync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mygo-music/internal/i18n"
	"mygo-music/internal/listening"
)

var (
	ErrMissing = errors.New(i18n.N("Settings not found. Check the folder or create a new space separately."))
	ErrChanged = errors.New(i18n.N("Drive data changed. Sync again."))
	ErrUnsafe  = errors.New(i18n.N("Drive could not enforce conditional writes or an exclusive WebDAV lock. Sync paused."))
	errDAV     = errors.New(i18n.N("Can't access WebDAV. Check network, address and permissions."))
)

type DAV struct {
	cfg    listening.Config
	pass   string
	client http.Client
}

func Connect(cfg listening.Config, pass string) (*DAV, error) {
	c, err := cfg.Normalize()
	if err != nil {
		return nil, err
	}
	if pass == "" {
		return nil, errDAV
	}
	return &DAV{c, pass, http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

const folder = "oh-mygo-sync/"
const object = folder + "settings.bin"

func (d *DAV) request(ctx context.Context, method, path string, headers http.Header, data []byte) ([]byte, string, int, error) {
	target := d.cfg.Server + (&url.URL{Path: path}).EscapedPath()
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(data))
	if err != nil {
		return nil, "", 0, errDAV
	}
	req.SetBasicAuth(d.cfg.Username, d.pass)
	for name, values := range headers {
		req.Header[name] = values
	}
	if method == "PUT" {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	res, err := d.client.Do(req)
	if err != nil {
		return nil, "", 0, errDAV
	}
	defer res.Body.Close()
	if method == "LOCK" {
		return nil, res.Header.Get("Lock-Token"), res.StatusCode, nil
	}
	if method == "GET" && res.StatusCode == 200 {
		b, err := io.ReadAll(io.LimitReader(res.Body, maxSize+1))
		if err != nil {
			return nil, "", 0, errDAV
		}
		if len(b) > maxSize {
			return nil, "", 0, ErrSize
		}
		return b, res.Header.Get("ETag"), 200, nil
	}
	return nil, "", res.StatusCode, nil
}

func (d *DAV) Read(ctx context.Context) ([]byte, string, error) {
	b, tag, status, err := d.request(ctx, "GET", d.cfg.Directory+object, http.Header{"Cache-Control": {"no-cache"}}, nil)
	if err != nil {
		return nil, "", err
	}
	switch status {
	case 404:
		return nil, "", ErrMissing
	case 200:
		if len(tag) < 3 || tag[0] != '"' || tag[len(tag)-1] != '"' || strings.ContainsAny(tag[1:len(tag)-1], "\"\r\n") {
			// 弱标记或缺少 ETag 时，仅用密文摘要识别版本，绝不把它当成 HTTP 条件头。
			sum := sha256.Sum256(b)
			tag = "sha256:" + hex.EncodeToString(sum[:])
		}
		return b, tag, nil
	default:
		return nil, "", errDAV
	}
}

// 网盘可能忽略条件头。只在独立探测文件上验证，绝不拿用户的配置试写。
func (d *DAV) check(ctx context.Context, create bool) error {
	dir := d.cfg.Directory + folder
	if create {
		path := ""
		for _, p := range strings.Split(strings.Trim(dir, "/"), "/") {
			if p == "" {
				continue
			}
			path += p + "/"
			_, _, status, err := d.request(ctx, "MKCOL", path, nil, nil)
			if err != nil || status != 201 && status != 405 {
				return errDAV
			}
		}
	}
	probe := dir + "conditional.bin"
	for i, tag := range []string{"", "", "\"never-valid-v1\""} {
		_, _, status, err := d.request(ctx, "PUT", probe, conditions(tag), []byte{1})
		if err != nil {
			return err
		}
		if status == http.StatusLocked {
			return ErrChanged
		}
		if status != 412 && !(i == 0 && putOK(status)) {
			if status == 401 || status == 403 || status >= 500 {
				return errDAV
			}
			return ErrUnsafe
		}
	}
	return nil
}

func putOK(status int) bool {
	return status == 200 || status == 201 || status == 204
}

func conditions(tag string) http.Header {
	if tag == "" {
		return http.Header{"If-None-Match": {"*"}}
	}
	return http.Header{"If-Match": {tag}}
}

// 锁住配置专用目录而不是尚不存在的 settings.bin，防止首次创建失败留下空配置。
func (d *DAV) lockFolder(ctx context.Context) (string, error) {
	dir := d.cfg.Directory + folder
	const body = `<lockinfo xmlns="DAV:"><lockscope><exclusive/></lockscope><locktype><write/></locktype></lockinfo>`
	_, token, status, err := d.request(ctx, "LOCK", dir, http.Header{
		"Depth": {"infinity"}, "Timeout": {"Second-120"}, "Content-Type": {"application/xml; charset=utf-8"},
	}, []byte(body))
	if err != nil {
		return "", err
	}
	if status == http.StatusLocked {
		return "", ErrChanged
	}
	if status != 200 || len(token) < 3 || token[0] != '<' || token[len(token)-1] != '>' || strings.ContainsAny(token[1:len(token)-1], "<> ()\r\n\t") {
		return "", ErrUnsafe
	}
	// 有些代理接受 LOCK 却不执行锁约束。仅用独立探测文件核实无锁和失效锁均被拒绝。
	for _, h := range []http.Header{nil, {"If": {"(<urn:uuid:00000000-0000-0000-0000-000000000000>)"}}} {
		_, _, status, err := d.request(ctx, "PUT", dir+"conditional.bin", h, []byte{1})
		if err != nil || status != http.StatusLocked && status != http.StatusPreconditionFailed {
			d.unlockFolder(ctx, token)
			if err != nil {
				return "", err
			}
			return "", ErrUnsafe
		}
	}
	return token, nil
}

func (d *DAV) unlockFolder(ctx context.Context, token string) {
	// 取消和超时也尝试释放；清理失败由短租期兜底，不能因此重发已完成的写入。
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _, _, _ = d.request(cleanup, "UNLOCK", d.cfg.Directory+folder, http.Header{"Lock-Token": {token}}, nil)
}

func (d *DAV) Write(ctx context.Context, tag string, data []byte) error {
	if len(data) == 0 || len(data) > maxSize {
		return ErrSize
	}
	err := d.check(ctx, tag == "")
	if err != nil && err != ErrUnsafe {
		return err
	}
	headers := conditions(tag)
	if err == ErrUnsafe || strings.HasPrefix(tag, "sha256:") {
		token, err := d.lockFolder(ctx)
		if err != nil {
			return err
		}
		defer d.unlockFolder(ctx, token)
		// 预览期间不持锁。拿到锁后重新确认创建目标仍为空，或更新目标还是同一版本。
		_, current, err := d.Read(ctx)
		if err != nil && err != ErrMissing {
			return err
		}
		if current != tag || (err == ErrMissing) != (tag == "") {
			return ErrChanged
		}
		headers = http.Header{"If": {"(" + token + ")"}}
	}
	_, _, status, err := d.request(ctx, "PUT", d.cfg.Directory+object, headers, data)
	if err != nil {
		return err
	}
	if status == 412 || status == http.StatusLocked {
		return ErrChanged
	}
	if !putOK(status) {
		return errDAV
	}
	saved, _, err := d.Read(ctx)
	if err != nil {
		return err
	}
	if !bytes.Equal(saved, data) {
		return ErrChanged
	}
	return nil
}

package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"mygo-music/internal/listening"
)

const mmRemoteName = "mymusic-library.json"

// 保持错误身份稳定，在展示时按当前语言翻译。
type mmSyncError string

func (e mmSyncError) Error() string { return T(string(e)) }

var (
	errMMReadOnly = mmSyncError(N("The drive contains device IDs, credentials or scripts. You can only download online playlists and favorites."))
	errMMChanged  = mmSyncError(N("The remote file changed. Preview again. No changes were overwritten."))
)

type mmSnapshot struct {
	Schema  string `json:"schema"`
	Version int    `json:"version"`
	Updated string `json:"updatedAt"`
	mmLibrary
	// 只兼容 Android 默认的空占位。非空时整份禁止写回，避免复制或抹除别端数据。
	Device  string            `json:"deviceId,omitempty"`
	Cookies []json.RawMessage `json:"cookies,omitempty"`
	Sources []json.RawMessage `json:"lxSources,omitempty"`
	Soda    *json.RawMessage  `json:"sodaIdentity,omitempty"`
	Netease *json.RawMessage  `json:"neteaseIdentity,omitempty"`
}

// encoding/json 默认忽略大小写并让重复键覆盖旧值，远端读改写必须拒绝这种歧义。
func mmCheckJSON(d *json.Decoder, depth int, field string) bool {
	if depth > 16 {
		return false
	}
	tok, err := d.Token()
	if err != nil {
		return false
	}
	// Go 把 null 解成字符串零值。Android 只把 null 当未删除，空字符串仍是删除标记。
	if tok == nil {
		return field == "deletedAt" || field == "track" || field == "link"
	}
	if field == "deletedAt" && tok == "" {
		return false
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return true
	}
	seen := map[string]bool{}
	for d.More() {
		key := ""
		if delim == '{' {
			v, e := d.Token()
			k, ok := v.(string)
			if e != nil || !ok || seen[k] || k == "" {
				return false
			}
			// 严格匹配字段拼写，尤其不能把大小写不同的扩展字段吞进已有字段。
			switch k {
			case "schema", "version", "updatedAt", "deviceId", "playlists", "favorites", "cookies", "lxSources", "sodaIdentity", "neteaseIdentity",
				"id", "name", "createdAt", "deletedAt", "tracks", "link", "key", "addedAt", "track", "provider", "title", "artist", "album", "durationSec", "cover", "extra", "ext",
				"audio_id", "copyright_id", "hash", "album_id", "songmid", "mid", "vid", "subsonic_cover", "mbid", "isrc", "disc", "year":
			default:
				return false
			}
			seen[k] = true
			key = k
			// 这些字段只判断是否为空。拒绝回写时也不解析内部凭据或脚本。
			if depth == 0 && (k == "cookies" || k == "lxSources" || k == "sodaIdentity" || k == "neteaseIdentity") {
				var ignored json.RawMessage
				if d.Decode(&ignored) != nil {
					return false
				}
				continue
			}
		}
		if !mmCheckJSON(d, depth+1, key) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}

func mmUnpack(b []byte) ([]byte, error) {
	if len(b) > 40<<20 {
		return nil, errors.New(T("The remote file exceeds 40 MB"))
	}
	if !bytes.HasPrefix(b, []byte{31, 139}) {
		return b, nil
	}
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, errors.New(T("The remote gzip file is corrupt"))
	}
	defer r.Close()
	return mmRead(r, mmLimit)
}

func mmSnapshotRead(b []byte) (mmLibrary, error) {
	var s mmSnapshot
	invalid := errors.New(T("Only standalone mymusic.library v3 online playlists are supported. Linked playlists, local tracks, unknown fields or corrupt data prevent uploads."))
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if !utf8.Valid(b) || !json.Valid(b) || !mmCheckJSON(json.NewDecoder(bytes.NewReader(b)), 0, "") || d.Decode(&s) != nil || s.Schema != "mymusic.library" || s.Version != 3 || !mmDate(s.Updated) || s.Lists == nil || s.Favorites == nil || !s.valid() {
		return mmLibrary{}, invalid
	}
	// 严格校验后再统一空 extra 与省略字段，避免 PUT 后读回时把 {} 和 nil 判为不同。
	library := s.mmLibrary.wire()
	if s.Device != "" || len(s.Cookies) > 0 || len(s.Sources) > 0 || s.Soda != nil || s.Netease != nil {
		return library, errMMReadOnly
	}
	return library, nil
}

func mmPack(m mmLibrary) ([]byte, error) {
	if !m.valid() || m.Lists == nil || m.Favorites == nil {
		return nil, errors.New(T("Invalid sync data. Nothing uploaded."))
	}
	b, err := json.Marshal(mmSnapshot{Schema: "mymusic.library", Version: 3, Updated: mmNow(), mmLibrary: m})
	if err != nil || len(b) > 32<<20 {
		return nil, errors.New(T("Could not encode sync data or it exceeds 32 MB"))
	}
	if len(b) > 1<<20 {
		var buf bytes.Buffer
		z := gzip.NewWriter(&buf)
		_, err = z.Write(b)
		if closeErr := z.Close(); err != nil || closeErr != nil {
			return nil, errors.New(T("Compression failed"))
		}
		if buf.Len() < len(b) {
			return buf.Bytes(), nil
		}
	}
	return b, nil
}

type mmDAV struct {
	cfg       listening.Config
	pass      string
	transport http.RoundTripper
}

func (c mmDAV) request(ctx context.Context, method, revision string, body []byte) (*http.Response, error) {
	cfg, err := c.cfg.Normalize()
	if err != nil || cfg != c.cfg || c.pass == "" {
		return nil, errors.New(T("Enter an HTTPS address, username and password"))
	}
	target := cfg.Server + (&url.URL{Path: strings.TrimPrefix(cfg.Directory, "/") + mmRemoteName}).EscapedPath()
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New(T("Invalid WebDAV address"))
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.SetBasicAuth(cfg.Username, c.pass)
	if method == "PUT" {
		req.Header.Set("Content-Type", "application/json")
		if revision == "" {
			req.Header.Set("If-None-Match", "*")
		} else if mmStrong(revision) {
			req.Header.Set("If-Match", revision)
		} else {
			return nil, errors.New(T("A strong ETag is required to upload"))
		}
	}
	client := http.Client{Transport: c.transport, Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New(T("WebDAV connection failed. Check your network, certificate and server."))
	}
	return res, nil
}

func mmStrong(tag string) bool {
	if len(tag) < 2 || tag[0] != '"' || tag[len(tag)-1] != '"' {
		return false
	}
	for _, c := range tag[1 : len(tag)-1] {
		if c < 33 || c > 126 || c == '"' {
			return false
		}
	}
	return true
}

func (c mmDAV) read(ctx context.Context) (mmLibrary, string, bool, error) {
	res, err := c.request(ctx, "GET", "", nil)
	if err != nil {
		return mmLibrary{}, "", false, err
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return mmLibrary{}, "", true, nil
	}
	if res.StatusCode != 200 {
		return mmLibrary{}, "", false, errors.New(Tf("WebDAV read failed (HTTP %d)", res.StatusCode))
	}
	b, err := mmRead(res.Body, 40<<20)
	if err == nil {
		b, err = mmUnpack(b)
	}
	if err != nil {
		return mmLibrary{}, "", false, err
	}
	m, err := mmSnapshotRead(b)
	tag := res.Header.Get("ETag")
	if len(res.Header.Values("ETag")) != 1 || !mmStrong(tag) {
		tag = ""
	}
	return m, tag, false, err
}

func (c mmDAV) preview(ctx context.Context, s mmStore) (mmPlan, error) {
	binding := c.cfg.Binding()
	if s.Base != nil && binding != s.Binding {
		return mmPlan{}, errors.New(T("Sync stopped because the address, folder or account changed"))
	}
	m, tag, create, err := c.read(ctx)
	readOnly := errors.Is(err, errMMReadOnly)
	if err != nil && !readOnly {
		return mmPlan{}, err
	}
	if create && s.Base != nil {
		return mmPlan{}, errors.New(T("The remote file disappeared. Check the drive before syncing again."))
	}
	p, err := s.compare(m, nil)
	p.ReadOnly = readOnly
	p.Revision, p.Create, p.Binding = tag, create, binding
	return p, err
}

func (s mmStore) compare(m mmLibrary, choices map[string]string) (mmPlan, error) {
	var base mmLibrary
	if s.Base != nil {
		base = *s.Base
	}
	return mmMerge(base, s.Current.wire(), m, choices, mmNow())
}

func (c mmDAV) apply(ctx context.Context, s mmStore, p mmPlan, choices map[string]string, path string) (mmStore, error) {
	if c.cfg.Binding() != p.Binding || s.Base != nil && s.Binding != p.Binding {
		return s, errors.New(T("Connection changed. Preview again."))
	}
	plan, err := s.compare(p.Remote, choices)
	if err != nil {
		return s, err
	}
	for _, v := range plan.Conflicts {
		switch choices[v.Here.ID] {
		case "local", "remote", "merge":
		default:
			return s, errors.New(T("Resolve playlist conflicts first"))
		}
	}
	result := plan.Result
	next := s.changed(result.enrich(s.Current))
	next.Base, next.Binding = &result, p.Binding
	data, err := next.encode()
	if err != nil {
		return s, err
	}
	write := p.Create || plan.needsWrite()
	if write {
		if p.ReadOnly {
			return s, errMMReadOnly
		}
		if !p.Create && !mmStrong(p.Revision) {
			return s, errors.New(T("The drive did not provide a strong ETag. Writes are disabled."))
		}
		body, err := mmPack(result)
		if err != nil {
			return s, err
		}
		res, err := c.request(ctx, "PUT", p.Revision, body)
		if err != nil {
			return s, err
		}
		res.Body.Close()
		switch res.StatusCode {
		case 200, 201, 204:
		case 412:
			return s, errMMChanged
		default:
			return s, errors.New(Tf("WebDAV write failed (HTTP %d). Check the destination folder.", res.StatusCode))
		}
	}
	// PUT 的响应可能丢失，拉取预览也可能过期。始终读回核对后才一次性替换本机内容与基线。
	remote, _, gone, err := c.read(ctx)
	if !write && p.ReadOnly && errors.Is(err, errMMReadOnly) {
		err = nil
	}
	if err != nil || gone || write && !reflect.DeepEqual(remote, result) || !write && !reflect.DeepEqual(remote, p.Remote) {
		return s, errors.New(T("The remote file changed or could not be verified. Local data is unchanged. Preview again."))
	}
	if atomicWrite(path, data) != nil {
		return s, errors.New(T("The remote file was verified but could not be saved locally. Your old data is intact. Preview again."))
	}
	return next, nil
}

func (s mmStore) changed(m mmLibrary) mmStore {
	old := s.Current
	if !reflect.DeepEqual(m, old) {
		s.Previous = &old
	}
	s.Current = m
	s.Version = 1
	return s
}

func (s mmStore) encode() ([]byte, error) {
	b, err := json.Marshal(s)
	if err != nil || len(b) > mmLimit || !s.Current.wire().valid() {
		return nil, errors.New(T("Playlist data is invalid or exceeds 64 MB. Nothing saved."))
	}
	return b, nil
}

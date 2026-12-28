package devicesync

import (
	"bytes"
	"context"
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
	ErrUnsafe  = errors.New(i18n.N("Drive does not support safe conditional writes. Sync paused."))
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

func (d *DAV) request(ctx context.Context, method, path, tag string, data []byte) ([]byte, string, int, error) {
	target := d.cfg.Server + (&url.URL{Path: path}).EscapedPath()
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(data))
	if err != nil {
		return nil, "", 0, errDAV
	}
	req.SetBasicAuth(d.cfg.Username, d.pass)
	if method == "PUT" {
		req.Header.Set("Content-Type", "application/octet-stream")
		if tag == "" {
			req.Header.Set("If-None-Match", "*")
		} else {
			req.Header.Set("If-Match", tag)
		}
	}
	res, err := d.client.Do(req)
	if err != nil {
		return nil, "", 0, errDAV
	}
	defer res.Body.Close()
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
	b, tag, status, err := d.request(ctx, "GET", d.cfg.Directory+object, "", nil)
	if err != nil {
		return nil, "", err
	}
	switch status {
	case 404:
		return nil, "", ErrMissing
	case 200:
		if len(tag) < 3 || tag[0] != '"' || tag[len(tag)-1] != '"' || strings.ContainsAny(tag[1:len(tag)-1], "\"\r\n") {
			return nil, "", ErrUnsafe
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
			_, _, status, err := d.request(ctx, "MKCOL", path, "", nil)
			if err != nil || status != 201 && status != 405 {
				return errDAV
			}
		}
	}
	probe := dir + "conditional.bin"
	for i, tag := range []string{"", "", "\"never-valid-v1\""} {
		_, _, status, err := d.request(ctx, "PUT", probe, tag, []byte{1})
		if err != nil {
			return err
		}
		if status != 412 && !(i == 0 && status == 201) {
			return ErrUnsafe
		}
	}
	return nil
}

func (d *DAV) Write(ctx context.Context, tag string, data []byte) error {
	if len(data) == 0 || len(data) > maxSize {
		return ErrSize
	}
	if err := d.check(ctx, tag == ""); err != nil {
		return err
	}
	_, _, status, err := d.request(ctx, "PUT", d.cfg.Directory+object, tag, data)
	if err != nil {
		return err
	}
	if status == 412 {
		return ErrChanged
	}
	if status != 200 && status != 201 && status != 204 {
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

package music

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Agent is who the app says it is when fetching what it plays and shows.
const Agent = "MyGoMusic/1.0"

// fetchClient gets covers: they're small, and a slow one shouldn't hold a
// slot for long.
var fetchClient = &http.Client{Timeout: 30 * time.Second}

// maxFetch is the most a cover may take.
const maxFetch = 64 << 20

// ImageHeaders, when set, answers the headers to fetch the picture at u with,
// such as the cookie of a source that keeps its covers behind its session.
// It may answer nil.
var ImageHeaders func(u *url.URL) map[string]string

// SizedImage returns the URL to fetch the picture at u with to show it px
// pixels across: u with its size filled in, where it says it goes with
// {size}, else u itself.
func SizedImage(u string, px int) string {
	if px <= 0 {
		px = placeholderSize
	}
	if !strings.Contains(u, "size") {
		return u
	}
	return sizePlaceholder.ReplaceAllLiteralString(u, strconv.Itoa(px))
}

// placeholderSize is the size a picture whose URL says where its size goes
// is fetched at where nothing asks for one: the most the app shows one at.
const placeholderSize = 600

// sizePlaceholder is where a picture's URL says its size goes, in the URL
// as a source gives it or escaped, as a URL parsed and written again has it.
var sizePlaceholder = regexp.MustCompile(`\{size\}|%7[Bb]size%7[Dd]`)

// Fetch returns what's at url, of the web or a file://, such as a cover.
func Fetch(u string) ([]byte, error) {
	if path, ok := PathOf(u); ok {
		return os.ReadFile(path)
	}
	return fetchImage(context.Background(), u, maxFetch)
}

// FetchContext fetches an image with cancellation for network requests.
func FetchContext(ctx context.Context, u string) ([]byte, error) {
	if path, ok := PathOf(u); ok {
		return os.ReadFile(path)
	}
	return fetchImage(ctx, u, maxFetch)
}

// FetchImageContext 复用封面请求头，并拒绝超限的在线图片，避免把截断的封面写入文件。
func FetchImageContext(ctx context.Context, u string, limit int64) ([]byte, error) {
	if limit <= 0 || limit > maxFetch {
		return nil, errors.New("invalid image size limit")
	}
	data, err := fetchImage(ctx, u, limit+1)
	if int64(len(data)) > limit {
		return nil, errors.New("image exceeds size limit")
	}
	return data, err
}

func fetchImage(ctx context.Context, u string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", Agent)
	var headers map[string]string
	if ImageHeaders != nil {
		headers = ImageHeaders(req.URL)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := HeadersStay(fetchClient, req.URL.Hostname(), headers).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New(res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, limit))
}

// OpenAudio 只在发请求时拼接私有查询参数。拒绝重定向，防止 Referer 携带签名。
func (s Stream) OpenAudio(ctx context.Context) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", Agent)
	for k, v := range s.Headers {
		req.Header.Set(k, v)
	}
	if s.PrivateQuery == "" {
		res, err := HeadersStay(http.DefaultClient, req.URL.Hostname(), s.Headers).Do(req)
		if err == nil && res.StatusCode != http.StatusOK {
			res.Body.Close()
			return nil, errors.New(res.Status)
		}
		return res, err
	}
	if req.URL.Scheme != "https" || req.URL.User != nil {
		return nil, errors.New("private audio requires HTTPS")
	}
	if req.URL.RawQuery != "" {
		req.URL.RawQuery += "&"
	}
	req.URL.RawQuery += s.PrivateQuery
	c := *http.DefaultClient
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := c.Do(req)
	if err != nil {
		// net/http 的错误包含完整请求地址，不能交给日志或用户界面。
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("private audio request failed")
	}
	// 有些 NAS 代理对整首歌也返回 206。播放和保存都不能把局部片段当作完整文件。
	if res.StatusCode == http.StatusPartialContent && res.ContentLength > 0 {
		n := res.ContentLength
		if strings.EqualFold(res.Header.Get("Content-Range"), fmt.Sprintf("bytes 0-%d/%d", n-1, n)) {
			return res, nil
		}
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, errors.New("private audio: " + http.StatusText(res.StatusCode))
	}
	return res, nil
}

// HeadersStay returns client, or, with headers to send, one like it that
// asks a redirect to a host other than host, or one below it, without them,
// so that what a source asks with, such as its token, reaches no one else.
// It's the rule Go keeps for Cookie and Authorization, for every header.
func HeadersStay(client *http.Client, host string, headers map[string]string) *http.Client {
	if len(headers) == 0 {
		return client
	}
	host = strings.ToLower(host)
	c := *client
	c.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if to := strings.ToLower(next.URL.Hostname()); to != host && !strings.HasSuffix(to, "."+host) {
			for k := range headers {
				next.Header.Del(k)
			}
		}
		return nil
	}
	return &c
}

// FileURL is the file:// URL of a path.
func FileURL(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // C:/Music
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// PathOf returns the path a file:// URL names, and whether u is one.
func PathOf(u string) (string, bool) {
	if !strings.HasPrefix(u, "file:") {
		return "", false
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Path == "" {
		return "", false
	}
	path := parsed.Path
	if runtime.GOOS == "windows" {
		path = strings.TrimPrefix(path, "/")
	}
	return filepath.FromSlash(path), true
}

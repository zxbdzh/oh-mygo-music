package app

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"mygo-music/internal/ghmirror"
)

// 更新镜像：GitHub 直连之外再挂多路代理，参考 myMusic 的多源更新。
// 只改变"从哪里取字节"，清单里的 Ed25519 签名仍由 mygo.Updater 用构建时的公钥校验，
// 镜像改过内容会被拒绝安装，所以多挂几路不降低安全性。
var updateMirrorPrefixes = ghmirror.Files
var manifestRoutes ghmirror.Pool

// 下载速度门槛：一条线路在 updateGateWindow 内必须至少给出 updateGateBytes，
// 否则视为卡住，自动换下一条并从已下载位置续传。与 myMusic 的
// 「5 秒 1 MB」门槛一致。变量是为了测试能缩短等待。
var (
	updateGateWindow       = 5 * time.Second
	updateGateBytes  int64 = 1 << 20
)

// updateHTTP 只对"连得上、给得出响应头"设时限：安装包慢慢下不打断，
// 而某一路半天不给响应头就换下一路。整体超时交给调用方的 ctx。
var updateHTTP = &http.Client{Transport: &http.Transport{
	DialContext:           (&net.Dialer{Timeout: 6 * time.Second}).DialContext,
	TLSHandshakeTimeout:   8 * time.Second,
	ResponseHeaderTimeout: 8 * time.Second,
	ForceAttemptHTTP2:     true,
}, CheckRedirect: checkUpdateRedirect}

var errUpdateRedirect = errors.New("refusing update redirect")

func checkUpdateRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 || req.URL.Scheme != "https" || req.URL.User != nil {
		return errUpdateRedirect
	}
	// 直连只跟随 GitHub 自身和发布资产存储的跳转。
	if via[0].URL.Host == "github.com" {
		switch req.URL.Host {
		case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
		default:
			return errUpdateRedirect
		}
	}
	return nil
}

func updateRouteRejected(err error) bool {
	var certErr *tls.CertificateVerificationError
	return errors.Is(err, errUpdateRedirect) || errors.As(err, &certErr)
}

// mirrorSource 是 mygo.Updater 的更新源：从 GitHub Releases 取本平台的清单，
// 清单并发读取，安装包则按测速结果逐路重试。
type mirrorSource struct {
	repo string // owner/name，来自 release.json
	base string // 测试用；空表示 https://github.com
}

func (m mirrorSource) baseURL() string {
	if m.base != "" {
		return strings.TrimSuffix(m.base, "/")
	}
	return "https://github.com"
}

// Manifest 取当前平台的最新正式版清单。latest/download 会稳定指向最新
// 正式版的同名资产，省掉一次 GitHub API 请求，也让所有镜像都能直接代理。
func (m mirrorSource) Manifest(ctx context.Context, _ bool) (io.ReadCloser, error) {
	name := "update-" + runtime.GOOS + "-" + runtime.GOARCH + ".json"
	url := m.baseURL() + "/" + m.repo + "/releases/latest/download/" + name
	return fetchManifest(ctx, append([]string{url}, mirrorURLs(url)...))
}

// 清单可能经过镜像，只允许构建配置指定的仓库和单段标签、文件名。
var releaseAssetPath = regexp.MustCompile("^[a-zA-Z0-9_-][a-zA-Z0-9._+-]*/[a-zA-Z0-9_-][a-zA-Z0-9._+-]*$")

func (m mirrorSource) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	asset, ok := strings.CutPrefix(url, "https://github.com/"+m.repo+"/releases/download/")
	if m.repo == "" || !ok || !releaseAssetPath.MatchString(asset) {
		return nil, fmt.Errorf("refusing update file %q", url)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return m.get(ctx, url, orderByThroughput)
}

// get 并发探测直连和各路镜像，按 probe 排定的顺序逐个尝试，
// 返回第一个成功的响应体；响应体在读取过程中还能继续换路。
func (m mirrorSource) get(ctx context.Context, url string, probe func(context.Context, []string) []string) (io.ReadCloser, error) {
	candidates := probe(ctx, append([]string{url}, mirrorURLs(url)...))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// 插件或测速失败会暂时排除直连。只在首轮补回缺席的原址，不重复下载或绕过限流。
	if !slices.Contains(candidates, url) && !ghmirror.Downloads.RateLimited(url) {
		candidates = append(candidates, url)
	}
	var directErr, lastErr error
	for i, candidate := range candidates {
		body, err := openBody(ctx, candidate, 0)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if updateRouteRejected(err) {
				return nil, err
			}
			if candidate == url {
				directErr = err
			}
			lastErr = err
			continue
		}
		mb := &mirrorBody{
			ctx: ctx, candidates: candidates[i+1:], body: body, url: candidate,
			// 候选用完后再探一轮：线路会在下载途中才挂掉，第一次排序时看着都正常。
			refresh: func() []string { return probe(ctx, append([]string{url}, mirrorURLs(url)...)) },
		}
		mb.armGate()
		return mb, nil
	}
	if directErr != nil {
		return nil, directErr
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no mirror could fetch %s", url)
	}
	return nil, lastErr
}

// openBody 向一条线路要一段响应体。offset 大于 0 时从该位置续传：
// 支持 Range 的线路返回 206，不支持的返回 200，由这里丢弃已下载部分。
func openBody(ctx context.Context, url string, offset int64) (io.ReadCloser, error) {
	return openRoute(ctx, ghmirror.Downloads, url, offset)
}

func openRoute(ctx context.Context, pool *ghmirror.Pool, url string, offset int64) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	// GitHub 不带 User-Agent 会被拒，镜像也沿用同一套规则。
	req.Header.Set("User-Agent", "oh-mygo-music-updater")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := updateHTTP.Do(req)
	if err != nil {
		if ctx.Err() == nil {
			pool.Failure(url)
		}
		return nil, err
	}
	pool.Observe(url, resp)
	switch resp.StatusCode {
	case http.StatusPartialContent:
		return resp.Body, nil
	case http.StatusOK:
		if offset > 0 {
			// 服务器忽略了 Range：先扔掉已经交给上层的那段，避免重复。
			if _, err := io.CopyN(io.Discard, resp.Body, offset); err != nil {
				resp.Body.Close()
				return nil, err
			}
		}
		return resp.Body, nil
	default:
		resp.Body.Close()
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
}

// mirrorBody 是一条线路的响应体：读取中断、或速度低于门槛时自动换下一条，
// 用 Range 从已读位置续传，上层看到的是一条连续的流。
type mirrorBody struct {
	ctx        context.Context
	candidates []string // 还没试过的线路
	body       io.ReadCloser
	url        string
	offset     int64       // 已经交给上层的字节数
	connBytes  int64       // 本条连接交给上层的字节数，门槛用
	gate       *time.Timer // 速度门槛的计时器
	// refresh 重新探测并排定线路，候选用完时再试一次；nil 表示不重探。
	refresh func() []string
}

func (m *mirrorBody) Read(p []byte) (int, error) {
	for {
		n, err := m.body.Read(p)
		m.offset += int64(n)
		atomic.AddInt64(&m.connBytes, int64(n))
		if err == nil {
			return n, nil
		}
		if err == io.EOF {
			m.stopGate()
			ghmirror.Downloads.Success(m.url)
			return n, io.EOF
		}
		// 断线，或门槛关掉了这条连接：换下一路续传。
		if m.ctx.Err() == nil {
			ghmirror.Downloads.Failure(m.url)
		}
		if m.next() {
			if n > 0 {
				return n, nil
			}
			continue
		}
		m.stopGate()
		return n, err
	}
}

func (m *mirrorBody) Close() error {
	m.stopGate()
	return m.body.Close()
}

// next 换到下一条线路，从已读位置续传。候选用完时重探一轮，
// 再没有可用线路才返回 false。
func (m *mirrorBody) next() bool {
	m.stopGate()
	m.body.Close()
	if m.ctx.Err() != nil {
		return false
	}
	if len(m.candidates) == 0 && m.refresh != nil {
		refresh := m.refresh
		m.refresh = nil
		m.candidates = refresh()
	}
	for len(m.candidates) > 0 {
		url := m.candidates[0]
		m.candidates = m.candidates[1:]
		body, err := openBody(m.ctx, url, m.offset)
		if err != nil {
			if m.ctx.Err() != nil || updateRouteRejected(err) {
				return false
			}
			continue
		}
		m.body, m.url = body, url
		m.armGate()
		return true
	}
	return false
}

// armGate 开始为当前连接计时：窗口内给不够门槛就关掉连接，
// 让 Read 返回错误并触发换路。
func (m *mirrorBody) armGate() {
	atomic.StoreInt64(&m.connBytes, 0)
	body := m.body
	m.gate = time.AfterFunc(updateGateWindow, func() {
		if atomic.LoadInt64(&m.connBytes) < updateGateBytes {
			body.Close()
		}
	})
}

func (m *mirrorBody) stopGate() {
	if m.gate != nil {
		m.gate.Stop()
		m.gate = nil
	}
}

// fetchManifest races the small GETs themselves. Waiting for every mirror's
// HEAD before starting the GET used to delay the launch prompt by seconds.
func fetchManifest(parent context.Context, urls []string) (io.ReadCloser, error) {
	data, err := ghmirror.First(parent, &manifestRoutes, urls, readManifest)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func readManifest(ctx context.Context, url string) ([]byte, error) {
	body, err := openRoute(ctx, &manifestRoutes, url, 0)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	const limit = 1 << 20 // mygo internal/update.MaxManifestSize
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, err
	}
	// A proxy's HTML landing page or truncated JSON must not win the race.
	var m struct{ Version, URL, Signature string }
	if len(data) > limit || json.Unmarshal(data, &m) != nil || m.Version == "" || m.URL == "" || m.Signature == "" {
		return nil, fmt.Errorf("invalid update manifest from %s", url)
	}
	return data, nil
}

func orderByThroughput(ctx context.Context, urls []string) []string {
	return ghmirror.OrderByThroughput(ctx, updateHTTP, urls)
}

func mirrorURLs(url string) []string {
	return updateMirrorPrefixes.URLs(url)[1:]
}

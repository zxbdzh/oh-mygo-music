package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// 更新镜像：GitHub 直连之外再挂多路代理，参考 myMusic 的多源更新。
// 只改变"从哪里取字节"，清单里的 Ed25519 签名仍由 mygo.Updater 用构建时的公钥校验，
// 镜像改过内容会被拒绝安装，所以多挂几路不降低安全性。
// 只留实测能稳定给出带宽的两路；限流（429）、超时或只有几十 KB/s 的
// 线路以前会拖慢甚至打断下载，留着纯属噪音。
var updateMirrorPrefixes = []string{
	"https://ghfast.top/",
	"https://gh.3w.pm/",
}

// updateProbeTimeout 是测速的总时限：某一路半天不回就按不可用处理，
// 不能让更新检查被最慢的镜像拖住。
const updateProbeTimeout = 3 * time.Second

// updateProbeBytes 是实测吞吐时每路只取开头的一段。16 MB 的安装包
// 没必要为排序整段下载；256 KB 足够看出带宽量级。
const updateProbeBytes = 256 << 10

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
}}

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

// Open 取清单里点名的安装包或增量包，同样逐路重试。清单可能经过镜像，
// 只接受 GitHub 资产地址，避免被篡改的清单把请求引向本机或内网。
// 安装包按实测吞吐选路，并带速度门槛：卡住的线路会被换掉。
func (m mirrorSource) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	if !isReleaseAssetURL(url) {
		return nil, fmt.Errorf("refusing update file %q", url)
	}
	return m.get(ctx, url, orderByThroughput)
}

func isReleaseAssetURL(raw string) bool {
	u, err := neturl.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "github.com" || host == "objects.githubusercontent.com"
}

// get 并发探测直连和各路镜像，按 probe 排定的顺序逐个尝试，
// 返回第一个成功的响应体；响应体在读取过程中还能继续换路。
func (m mirrorSource) get(ctx context.Context, url string, probe func(context.Context, []string) []string) (io.ReadCloser, error) {
	candidates := probe(ctx, append([]string{url}, mirrorURLs(url)...))
	var lastErr error
	for i, candidate := range candidates {
		body, err := openBody(ctx, candidate, 0)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		mb := &mirrorBody{
			ctx: ctx, candidates: candidates[i+1:], body: body,
			// 候选用完后再探一轮：线路会在下载途中才挂掉，第一次排序时看着都正常。
			refresh: func() []string { return probe(ctx, append([]string{url}, mirrorURLs(url)...)) },
		}
		mb.armGate()
		return mb, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no mirror could fetch %s", url)
	}
	return nil, lastErr
}

// openBody 向一条线路要一段响应体。offset 大于 0 时从该位置续传：
// 支持 Range 的线路返回 206，不支持的返回 200，由这里丢弃已下载部分。
func openBody(ctx context.Context, url string, offset int64) (io.ReadCloser, error) {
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
		return nil, err
	}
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
			return n, io.EOF
		}
		// 断线，或门槛关掉了这条连接：换下一路续传。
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
			continue
		}
		m.body = body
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
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	type result struct {
		data []byte
		err  error
	}
	results := make(chan result, len(urls))
	for _, u := range urls {
		go func() {
			data, err := readManifest(ctx, u)
			results <- result{data, err}
		}()
	}
	var last error
	for range urls {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case r := <-results:
			if r.err == nil {
				return io.NopCloser(bytes.NewReader(r.data)), nil
			}
			last = r.err
		}
	}
	return nil, last
}

func readManifest(ctx context.Context, url string) ([]byte, error) {
	body, err := openBody(ctx, url, 0)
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

// orderByThroughput 并发实测各线路开头一段的下载速度，按吞吐从高到低排序。
// HEAD 响应快不代表下载快：有的镜像应答很快，实际带宽只有几百 KB/s，
// 用延迟排序会把安装包交给最慢的那一路。
func orderByThroughput(ctx context.Context, urls []string) []string {
	if len(urls) < 2 {
		return urls
	}
	type probe struct {
		index int
		ok    bool
		bps   int64
	}
	results := make([]probe, len(urls))
	probeCtx, cancel := context.WithTimeout(ctx, updateProbeTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for i, u := range urls {
		wg.Add(1)
		go func(i int, u string) {
			defer wg.Done()
			bps, ok := probeThroughput(probeCtx, u)
			results[i] = probe{index: i, ok: ok, bps: bps}
		}(i, u)
	}
	wg.Wait()
	sort.SliceStable(results, func(a, b int) bool {
		ra, rb := results[a], results[b]
		if ra.ok != rb.ok {
			return ra.ok
		}
		if ra.ok && ra.bps != rb.bps {
			return ra.bps > rb.bps
		}
		return ra.index < rb.index
	})
	out := make([]string, len(urls))
	for i, r := range results {
		out[i] = urls[r.index]
	}
	return out
}

// probeThroughput 取开头 updateProbeBytes 字节计时，返回每秒字节数。
// 小文件读不满也按实际读到的算；一个字节都没读到算不可用。
func probeThroughput(ctx context.Context, url string) (int64, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, false
	}
	req.Header.Set("User-Agent", "oh-my-go-music-updater")
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", updateProbeBytes-1))
	started := time.Now()
	resp, err := updateHTTP.Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return 0, false
	}
	n, _ := io.CopyN(io.Discard, resp.Body, updateProbeBytes)
	if n == 0 {
		return 0, false
	}
	// 分母至少取 1 纳秒：局域网镜像可能在同一时钟刻度内读完，
	// 除零会换算成 MinInt64，反而把最快的线路排到最后。
	elapsed := time.Since(started)
	if elapsed <= 0 {
		elapsed = time.Nanosecond
	}
	return n * int64(time.Second) / int64(elapsed), true
}

// mirrorURLs 把原始地址挂到各路镜像后面。代理是前缀式的：
// https://gh-proxy.com/https://github.com/...
func mirrorURLs(url string) []string {
	out := make([]string, 0, len(updateMirrorPrefixes))
	if !strings.HasPrefix(url, "https://") {
		return out
	}
	for _, prefix := range updateMirrorPrefixes {
		out = append(out, prefix+url)
	}
	return out
}

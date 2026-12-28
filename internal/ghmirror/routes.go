// Package ghmirror shares GitHub routes between the app updater and plugins.
package ghmirror

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

type Prefixes []string

// 文件代理只负责发布包和源码归档。
var Files = Prefixes{
	"https://ghfast.top/",
	"https://gh.3w.pm/",
	"https://ghproxy.net/",
}

// 文件镜像不一定支持 api.github.com。接口与文件分开选路，避免同一代理同时提供插件和校验值。
var API = Prefixes{
	"https://gh-proxy.com/",
	"https://gh.gh-proxy.cn/github/",
	"https://gh-proxy.org/",
}

func (p Prefixes) URLs(url string) []string {
	out := []string{url}
	if strings.HasPrefix(url, "https://") {
		for _, prefix := range p {
			out = append(out, prefix+url)
		}
	}
	return out
}

// updateProbeTimeout 是测速的总时限：某一路半天不回就按不可用处理，
// 不能让更新检查被最慢的镜像拖住。
const updateProbeTimeout = 3 * time.Second

// updateProbeBytes 是实测吞吐时每路只取开头的一段。16 MB 的安装包
// 没必要为排序整段下载；256 KB 足够看出带宽量级。
const updateProbeBytes = 256 << 10

// OrderByThroughput 并发实测各线路开头一段的下载速度，按吞吐从高到低排序。
// HEAD 响应快不代表下载快：有的镜像应答很快，实际带宽只有几百 KB/s，
// 用延迟排序会把安装包交给最慢的那一路。
func OrderByThroughput(ctx context.Context, client *http.Client, urls []string) []string {
	urls, warm := Downloads.order(urls)
	if warm || len(urls) < 2 {
		return urls
	}
	type probe struct {
		index int
		ok    bool
		bps   int64
	}
	results := make([]probe, len(urls))
	// 先比较两条，已有两条有效结果就把其余线路留作备用，避免每次都下载四份样本。
	for start := 0; start < len(urls); start += 2 {
		stop := min(start+2, len(urls))
		probeCtx, cancel := context.WithTimeout(ctx, updateProbeTimeout)
		var wg sync.WaitGroup
		for i := start; i < stop; i++ {
			wg.Go(func() {
				bps, ok := probeThroughput(probeCtx, client, urls[i])
				results[i] = probe{index: i, ok: ok, bps: bps}
			})
		}
		wg.Wait()
		cancel()
		if ctx.Err() != nil || results[start].ok && results[stop-1].ok {
			for i := stop; i < len(urls); i++ {
				results[i] = probe{index: i, ok: true}
			}
			break
		}
	}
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
	out := make([]string, 0, len(urls))
	for _, r := range results {
		if Downloads.ready(urls[r.index]) {
			out = append(out, urls[r.index])
		}
	}
	return out
}

// probeThroughput 取开头 updateProbeBytes 字节计时，返回每秒字节数。
// 小文件读不满也按实际读到的算；一个字节都没读到算不可用。
func probeThroughput(ctx context.Context, client *http.Client, url string) (int64, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, false
	}
	req.Header.Set("User-Agent", "oh-my-go-music-updater")
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", updateProbeBytes-1))
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() == nil {
			Downloads.Failure(url)
		}
		return 0, false
	}
	defer resp.Body.Close()
	Downloads.Observe(url, resp)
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

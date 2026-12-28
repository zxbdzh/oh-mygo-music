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

// 只留实测能稳定给出带宽的两路；限流（429）、超时或只有几十 KB/s 的
// 线路以前会拖慢甚至打断下载，留着纯属噪音。
var Files = Prefixes{
	"https://ghfast.top/",
	"https://gh.3w.pm/",
}

// 文件镜像不一定支持 api.github.com。接口与文件分开选路，避免同一代理同时提供插件和校验值。
var API = Prefixes{"https://gh-proxy.com/"}

func (p Prefixes) URLs(url string) []string {
	out := []string{url}
	if strings.HasPrefix(url, "https://") {
		for _, prefix := range p {
			out = append(out, prefix+url)
		}
	}
	return out
}

// First 并发读取小清单，首个校验通过的结果胜出。全部失败则返回直连错误。
func First[T any](parent context.Context, urls []string, read func(context.Context, string) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	type result struct {
		index int
		data  T
		err   error
	}
	results := make(chan result, len(urls))
	for i, u := range urls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data, err := read(ctx, u)
			results <- result{i, data, err}
		}()
	}
	var zero T
	var direct error
	for range urls {
		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case r := <-results:
			if r.err == nil {
				return r.data, nil
			}
			if r.index == 0 {
				direct = r.err
			}
		}
	}
	return zero, direct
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
			bps, ok := probeThroughput(probeCtx, client, u)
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

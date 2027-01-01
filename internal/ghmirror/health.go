package ghmirror

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// 搜索额度、仓库额度、更新清单和文件下载互不影响。只在进程内保留主机名。
type Pool struct {
	mu    sync.Mutex
	best  string
	until time.Time
	cold  map[string]time.Time
	limit map[string]time.Time
}

var Downloads = new(Pool)

func host(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}

func (p *Pool) Success(raw string) {
	h := host(raw)
	p.mu.Lock()
	defer p.mu.Unlock()
	if h != "" && (h != p.best || !time.Now().Before(p.until)) {
		p.best, p.until = h, time.Now().Add(5*time.Minute)
	}
}

func (p *Pool) pause(raw string, until time.Time, shared bool) {
	h := host(raw)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cold == nil {
		p.cold = make(map[string]time.Time)
		p.limit = make(map[string]time.Time)
	}
	for _, name := range []string{h, sibling(h)} {
		if shared && name != "" && until.After(p.limit[name]) {
			p.limit[name] = until
		}
		if name != "" && until.After(p.cold[name]) {
			p.cold[name] = until
			if name == p.best {
				p.best = ""
			}
		}
		if !shared {
			break
		}
	}
}

// 同服务域名可应对连接故障，不能用来绕过搜索配额。
func sibling(h string) string {
	switch h {
	case "gh-proxy.com":
		return "gh-proxy.org"
	case "gh-proxy.org":
		return "gh-proxy.com"
	}
	return ""
}

func (p *Pool) Failure(raw string) {
	p.pause(raw, time.Now().Add(30*time.Second), false)
}

// Observe 只对服务故障和明确的限流退避。单个仓库没有发布版或无权限不影响其他仓库。
func (p *Pool) Observe(raw string, resp *http.Response) {
	if resp.StatusCode >= 500 {
		p.Failure(raw)
		return
	}
	retry := resp.Header.Get("Retry-After")
	if resp.StatusCode != 429 && !(resp.StatusCode == 403 && (resp.Header.Get("X-RateLimit-Remaining") == "0" || retry != "")) {
		return
	}
	now := time.Now()
	until := now.Add(time.Minute)
	if n, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil && time.Unix(n, 0).After(now) {
		until = time.Unix(n, 0)
	}
	if seconds, err := strconv.Atoi(retry); err == nil && seconds > 0 {
		until = now.Add(time.Duration(min(seconds, 3600)) * time.Second)
	} else if date, err := http.ParseTime(retry); err == nil && date.After(now) {
		until = date
	}
	// 不让异常响应头永久禁用线路。
	if limit := now.Add(time.Hour); until.After(limit) {
		until = limit
	}
	p.pause(raw, until, true)
}

func (p *Pool) ready(raw string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !time.Now().Before(p.cold[host(raw)])
}

// RateLimited 只检查明确的限流期限，恢复请求也必须遵守。
func (p *Pool) RateLimited(raw string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Now().Before(p.limit[host(raw)])
}

func (p *Pool) order(urls []string) ([]string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	out := make([]string, 0, len(urls))
	warm := false
	for _, raw := range urls {
		h := host(raw)
		if now.Before(p.cold[h]) {
			continue
		}
		out = append(out, raw)
		if h == p.best && now.Before(p.until) {
			copy(out[1:], out[:len(out)-1])
			out[0], warm = raw, true
		}
	}
	// 整机断网会同时冷却所有线路。重试时允许一次恢复探测，仍严格遵守服务端限流。
	if len(out) == 0 {
		for _, raw := range urls {
			h := host(raw)
			if !now.Before(p.limit[h]) {
				delete(p.cold, h)
				out = append(out, raw)
				break
			}
		}
	}
	return out, warm
}

// First 首轮只发直连和主镜像，已有近期赢家时先单独请求它。慢响应按间隔补路，失败立即补路。
func First[T any](parent context.Context, pool *Pool, urls []string, read func(context.Context, string) (T, error)) (T, error) {
	var zero T
	if len(urls) == 0 {
		return zero, errors.New("no GitHub route")
	}
	direct := urls[0]
	urls, warm := pool.order(urls)
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	type result struct {
		url  string
		data T
		err  error
	}
	results := make(chan result, len(urls))
	active := 0
	launch := func() {
		for len(urls) > 0 {
			u := urls[0]
			urls = urls[1:]
			// 前一个入口可能刚刚报告同一服务的额度耗尽。
			if !pool.ready(u) {
				continue
			}
			active++
			wg.Go(func() {
				data, err := read(ctx, u)
				if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) && ctx.Err() == context.DeadlineExceeded {
					pool.Failure(u)
				}
				results <- result{u, data, err}
			})
			return
		}
	}
	launch()
	if !warm {
		launch()
	}
	const delay = 1500 * time.Millisecond
	timer := time.NewTimer(delay)
	defer timer.Stop()
	var firstErr, directErr error
	for active > 0 {
		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case r := <-results:
			active--
			if r.err == nil {
				pool.Success(r.url)
				return r.data, nil
			}
			if r.url == direct {
				directErr = r.err
			}
			if firstErr == nil {
				firstErr = r.err
			}
		case <-timer.C:
		}
		launch()
		timer.Reset(delay)
	}
	if directErr != nil {
		return zero, directErr
	}
	if firstErr == nil {
		firstErr = errors.New("GitHub routes temporarily unavailable")
	}
	return zero, firstErr
}

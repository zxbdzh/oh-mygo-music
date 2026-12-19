package app

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
)

// staleRefresh 是一次没成功的刷新：页面留着旧内容，提示里给重试入口。
type staleRefresh struct {
	route route
	toast ui.Toast
	shown bool // 提示已交给窗口
}

// refreshFailed 记下 r 这一页的刷新失败并显示提示：点重试就再刷一次。
// 提示只在它说的那一页留着，换了页面就收起。
func (a *app) refreshFailed(r route, title string, retry func()) {
	a.stale = &staleRefresh{
		route: r,
		toast: ui.Toast{
			ID:       "refresh-failed-" + strconv.Itoa(int(r.page)) + "-" + r.src + "-" + r.id,
			Title:    title,
			Action:   T("Retry"),
			OnAction: func() { a.stale = nil; retry() },
			Timeout:  10 * time.Second,
		},
	}
	bump(ensureSignal(&a.staleRev))
}

// watchStale 让刷新失败的提示跟着信号出现和收起。根视图只在主题变化时重跑，
// 提示不能像 a.toast 那样放在那里等下一次重跑。
func (a *app) watchStale() {
	type key struct {
		rev   int
		route route
	}
	ui.Watch(func() key { a.pageRev.Get(); return key{ensureSignal(&a.staleRev).Get(), a.route} }, func(_, _ key) {
		if a.stale == nil {
			return
		}
		c := ui.Current()
		if a.stale.route != a.route {
			if a.stale.shown {
				c.CloseToast(a.stale.toast.ID)
			}
			a.stale = nil
			return
		}
		if !a.stale.shown {
			a.stale.shown = true
			c.AddToast(a.stale.toast)
		}
	})
}

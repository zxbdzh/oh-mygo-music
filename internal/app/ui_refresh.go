package app

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// refreshMinTime 是手动刷新动画的最短时长：再快的请求也看得出转过一下。
const refreshMinTime = 600 * time.Millisecond

// afterRefreshMinTime 等够时长再执行 fn；测试里换成不等待。
var afterRefreshMinTime = func(d time.Duration, fn func()) { time.AfterFunc(d, fn) }

// refreshNow 是给刷新计时用的时钟；测试里换成固定时间。
var refreshNow = time.Now

// refreshState 是一个手动刷新入口的进行中状态。
type refreshState struct {
	busy    *ui.Signal[bool]
	started time.Time
}

// refreshing 返回入口 key 的进行中状态，供图标和禁用读取。
func (a *app) refreshing(key string) func() bool {
	return a.refreshState(key).busy.Get
}

// beginRefresh 记下入口 key 的手动刷新开始；它还在进行中就返回 false。
func (a *app) beginRefresh(key string) bool {
	st := a.refreshState(key)
	if st.busy.Peek() {
		return false
	}
	st.started = refreshNow()
	st.busy.Set(true)
	return true
}

// endRefresh 在请求结束时调用：没手动开始过的不动，没转够最短时长就等够再停。
func (a *app) endRefresh(key string) {
	st := a.refreshState(key)
	if !st.busy.Peek() {
		return
	}
	if wait := refreshMinTime - refreshNow().Sub(st.started); wait > 0 {
		afterRefreshMinTime(wait, func() { a.post(func() { st.busy.Set(false) }) })
		return
	}
	st.busy.Set(false)
}

func (a *app) refreshState(key string) *refreshState {
	st := a.refreshes[key]
	if st == nil {
		if a.refreshes == nil {
			a.refreshes = map[string]*refreshState{}
		}
		st = &refreshState{busy: ui.NewSignal(false)}
		a.refreshes[key] = st
	}
	return st
}

// refreshIcon 画出刷新图标：进行中匀速旋转，结束后停下；系统要求减少动效时停住不转。
func refreshIcon(size float32, busy func() bool) {
	ui.Dynamic(func() {
		if !busy() {
			ui.Icon(iconRefresh).Style(style.Width(size), style.Height(size))
			return
		}
		spin := ui.Loop(time.Second, ui.Linear)
		ui.Icon(iconRefresh).Style(style.Width(size), style.Height(size),
			style.Rotate(func() float64 { return float64(360 * spin.Get()) }))
	})
}

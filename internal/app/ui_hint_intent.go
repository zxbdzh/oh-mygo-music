package app

import (
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 仅记录本窗口的最后两次移动，不接管滚轮、拖动、焦点或菜单键。
type hintIntent struct {
	point, delta ui.Point
	at           time.Time
	busy         *ui.Signal[bool]
	dragging     *ui.Signal[*music.Track]
	cancel       func()
}

func (h *hintIntent) suppressed() bool {
	return h.busy.Get() || h.dragging != nil && h.dragging.Get() != nil
}
func (h *hintIntent) pause(c *ui.Context) {
	if h.busy == nil {
		return
	}
	if h.cancel != nil {
		h.cancel()
	}
	h.busy.Set(true)
	h.cancel = c.After(130*time.Millisecond, func() {
		h.cancel = nil
		h.busy.Set(false)
	})
}

func (h *hintIntent) move(c *ui.Context, x, y float32) {
	now := c.Now()
	dt := now.Sub(h.at)
	dx, dy := x-h.point.X, y-h.point.Y
	if dx == 0 && dy == 0 {
		return
	}
	h.point, h.at = ui.Point{X: x, Y: y}, now
	h.delta = ui.Point{}
	// 单次跨按钮移动保留相邻切换；连续快速掠过才延后，过滤静止时的像素抖动。
	if dt > 0 && dt < 80*time.Millisecond {
		h.delta = ui.Point{X: dx, Y: dy}
		d := max(abs32(dx), abs32(dy))
		if d >= 4 && d > 340*float32(dt.Seconds()) {
			h.pause(c)
		}
	}
}

func (a *app) watchHintScroll(scroll *ui.ScrollState) {
	if scroll == nil || a.intent.busy == nil {
		return
	}
	c := ui.Current()
	first := true
	ui.Watch(scroll.Y, func(y, prev float32) {
		if !first && abs32(y-prev) > .1 {
			a.intent.pause(c)
		}
		first = false
	})
}

// 预测接下来约一个按钮的路径。只在挡住去路且侧面有足够空间时横移。
func (h *hintIntent) clearPath(r ui.Rect, width float32, now time.Time) ui.Rect {
	d := max(abs32(h.delta.X), abs32(h.delta.Y))
	if d < 2 || now.Sub(h.at) > 500*time.Millisecond {
		return r
	}
	x, y := h.point.X+48*h.delta.X/d, h.point.Y+48*h.delta.Y/d
	if x < r.X-6 || x > r.X+r.W+6 || y < r.Y-6 || y > r.Y+r.H+6 {
		return r
	}
	right, left := max(x, h.point.X)+18, min(x, h.point.X)-18-r.W
	if right+r.W < width-4 && (h.delta.X <= 0 || left < 4) {
		r.X = right
	} else if left >= 4 {
		r.X = left
	}
	return r
}

// 共用 MyGo 原生提示层。移动期间不挂载详情，避免扫过触发专辑补查或卡片渲染。
func hoverTip[V ui.StringValue](a *app, anchor ui.Element, label V, draw func(ui.Element)) {
	ui.TooltipBase(anchor, label, func(panel ui.Element) {
		if a.intent.busy != nil && ui.Current() == a.winCtx {
			panel.Hidden(a.intent.suppressed)
		}
		if a.settings.HintDensity == "compact" {
			return // 使用原生文字，保留读屏说明。
		}
		if a.intent.busy == nil || ui.Current() != a.winCtx {
			draw(panel)
			return
		}
		// 空内容会被 MyGo 补成普通提示，常驻空容器避免停稳后出现两份文字。
		ui.Box().Children(func() {
			ui.Show(func() bool { return !a.intent.suppressed() }, func() {
				box := ui.Box()
				box.Children(func() { draw(box) })
			})
		})
	})
}

// 在浮层里展开，不改变原行高度或鼠标位置。短标题不申请额外定时器。
func (a *app) hintTitle(name string, size float32) {
	text := ui.Text(name).Style(s.FontSize(size), s.FontWeight(600), s.MaxLines(2))
	if utf8.RuneCountInString(name) < 16 {
		return
	}
	c := ui.Current()
	open := ui.NewSignal(a.settings.HintDensity == "rich" || c.Preferences().ReduceMotion)
	if !open.Peek() {
		ui.OnCleanup(c.After(340*time.Millisecond, func() { open.Set(true) }))
	}
	text.Style(s.When(open.Get, s.MaxLines(6)), s.Opacity(func() float32 {
		if open.Get() {
			return 1
		}
		return .84
	}), ui.Animate(&ui.Transition{Opacity: true, Animation: contentEase}))
}

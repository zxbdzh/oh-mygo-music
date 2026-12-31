package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 仅记录本窗口的最后两次移动，不接管滚轮、拖动、焦点或菜单键。
type hintIntent struct {
	point    ui.Point
	at       time.Time
	busy     *ui.Signal[bool]
	dragging *ui.Signal[*music.Track]
	cancel   func()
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
	// 单次跨按钮移动保留相邻切换；连续快速掠过才延后，过滤静止时的像素抖动。
	if dt > 0 && dt < 80*time.Millisecond {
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

// 共用 MyGo 原生提示层。移动期间不挂载详情，避免扫过触发专辑补查或卡片渲染。
func hoverTip[V ui.StringValue](a *app, anchor ui.Element, label V, draw func(ui.Element)) {
	ui.TooltipBase(anchor, label, func(panel ui.Element) {
		// 记下本次提示的命中区，供下一块判断是否紧邻；失效或非主窗口的锚点按未知处理。
		a.hintAnchor = ui.Rect{}
		if ui.Current() == a.winCtx && anchor.Valid() {
			a.hintAnchor = anchor.Bounds()
		}
		c := ui.Current()
		// 紧邻目标之间只是换内容：按移动速度整块隐藏会让菜单里每换一行都空一两帧。
		// 豁免只持续到切换窗口结束，之后照常响应抑制，否则这张提示再也收不起来。
		exempt := ui.NewSignal(false)
		if left := a.hintSwitchLeft(c); left > 0 {
			exempt.Set(true)
			ui.OnCleanup(c.After(left, func() { exempt.Set(false) }))
		}
		if a.intent.busy != nil && c == a.winCtx {
			panel.Hidden(func() bool { return !exempt.Get() && a.intent.suppressed() })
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
			ui.Show(func() bool { return exempt.Get() || !a.intent.suppressed() }, func() {
				box := ui.Box()
				box.Children(func() { draw(box) })
			})
		})
	})
}

// 在浮层里展开，不改变原行高度或鼠标位置。短标题不申请额外定时器。
// 标题最多两行，不改变原行高度或鼠标位置。
func (a *app) hintTitle(name string, size float32) {
	ui.Text(name).Style(s.FontSize(size), s.FontWeight(600), s.MaxLines(2))
}

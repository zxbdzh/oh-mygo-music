package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 侧栏和播放页右栏各有一条细把手，可以把面板拖宽；宽度存进设置，下次打开照旧。
// 没拖过时（0）宽度和以前完全一样，窄窗的收窄仍由断点决定。
const (
	// 侧栏只能拖宽：比默认窄就交给断点，所以默认宽度就是下限。
	sidebarMaxWidth = 360
	railMinWidth    = 320
	railMaxWidth    = 640
	// 把手比看起来宽，才好按住；一半压在面板边缘上，一半落在它旁边的留白里。
	resizeHandleWidth = 7.0
)

// edgeDrag 是一条把手的拖动范围：dir 为 1 是面板右边缘（向右拖变宽），-1 是左边缘；
// 宽度写进 at，夹在 min 和 max 之间，从 width 起的当前宽度算。
type edgeDrag struct {
	dir      float32
	min, max float32
	at       *float64
	width    func() float32
	// pages 让正文跟着重排：侧栏的宽度就是正文的可用宽度，页面按它排版。
	pages bool
}

// widthDrag 是拖动中的一次按下：起点和当时的宽度，移动都相对它算，不会累加。
type widthDrag struct {
	from  ui.Point
	start float32
	down  bool // 指针是按在把手上
	moved bool
}

// drag 处理把手上的指针事件：按下记起点，移动改宽度，松手把设置存下来。
// 按在把手上的指针由它接住，拖动中重排视图也还在同一条拖动里。
func (a *app) drag(d *widthDrag, e edgeDrag, ev ui.PointerEvent) {
	switch ev.Kind {
	case ui.PointerPress:
		if ev.Button != 0 {
			return
		}
		d.from, d.start, d.down, d.moved = ev.Window, e.width(), true, false
	case ui.PointerMove:
		// 把手上的移动未必是拖动（悬停也回报），只有按下之后才算。
		if !d.down || ev.Button != 0 {
			return
		}
		// 只有真的动了才写，点一下边缘不会改写设置。
		if ev.Window == d.from {
			return
		}
		d.moved = true
		width := float64(min(max(d.start+e.dir*(ev.Window.X-d.from.X), e.min), e.max))
		// 到了上下限就不再重排：指针还在动，宽度没变。
		if width == *e.at {
			return
		}
		*e.at = width
		bump(a.widthRev)
		// 页面的宽度在构建时算，和窗口缩放一样按修订号重排。
		if e.pages {
			bump(a.pageRev)
		}
	case ui.PointerCancel:
		d.down, d.moved = false, false
	case ui.PointerRelease:
		if !d.down {
			return
		}
		d.down = false
		if !d.moved {
			return
		}
		d.moved = false
		if err := a.settings.save(); err != nil {
			a.say(T("Could not save display preferences"))
		}
	}
}

// sidebarWidth 是侧栏此刻的宽度：窄窗仍由断点收窄，宽窗用拖出来的宽度。
func (a *app) sidebarWidth(w float32) float32 {
	a.widthRev.Get()
	if narrow := navWidth(w); narrow < sidebarWidth {
		return narrow
	}
	return min(max(float32(a.settings.SidebarWidth), sidebarWidth), sidebarMaxWidth)
}

// railWidth 是播放页右栏的宽度：拖过之后用拖动值，最宽仍不超过窗口的 46%。
func (a *app) railWidth(w float32) float32 {
	a.widthRev.Get()
	width := float32(a.settings.RailWidth)
	if width <= 0 {
		return queueDrawerWidth(w)
	}
	return min(w*0.46, min(max(width, railMinWidth), railMaxWidth))
}

// sidebarResize 是侧栏右边缘的把手，跟着面板的宽度走，悬停时整条亮起。
// current 是侧栏此刻的宽度，拖动就从它算起。
func (a *app) sidebarResize(current func() float32) {
	ui.Box().Key("sidebar-resize").Label(T("Resize sidebar")).Style(
		s.Position(s.Absolute), s.Top(8), s.Bottom(playerBarHeight+8),
		s.Left(func() float32 { return current() - 8 - resizeHandleWidth/2 }),
		s.Width(resizeHandleWidth), s.Radius(resizeHandleWidth/2), s.Cursor(s.CursorResizeColumn),
		s.Hover(s.Background(a.pal.accent.Alpha(0.4))),
	).OnPointer(func(ev ui.PointerEvent) {
		a.drag(&a.resizing, edgeDrag{dir: 1, min: sidebarWidth, max: sidebarMaxWidth, at: &a.settings.SidebarWidth,
			width: current, pages: true}, ev)
	})
}

// railResize 是播放页右栏左边缘的把手：右栏开着才出现，位置跟着它的宽度走。
// window 是窗口宽度，右栏宽度按它和拖出来的值算。
func (a *app) railResize(window func() float32) {
	ui.Show(func() bool { return a.npDrawer.Get() != 0 }, func() {
		ui.Box().Key("rail-resize").Label(T("Resize now playing panel")).Style(
			s.Position(s.Absolute), s.Top(a.playingToolsHeight()), s.Bottom(playerBarHeight),
			s.Left(func() float32 { return window() - a.railWidth(window()) - resizeHandleWidth/2 }),
			s.Width(resizeHandleWidth), s.Radius(resizeHandleWidth/2), s.Cursor(s.CursorResizeColumn),
			s.Hover(s.Background(a.readingInk().Alpha(0.4))),
		).OnPointer(func(ev ui.PointerEvent) {
			a.drag(&a.resizing, edgeDrag{dir: -1, min: railMinWidth, max: railMaxWidth, at: &a.settings.RailWidth,
				width: func() float32 { return a.railWidth(window()) }}, ev)
		})
	})
}

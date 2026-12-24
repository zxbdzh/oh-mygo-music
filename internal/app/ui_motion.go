package app

import (
	"cmp"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var contentEase = ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}

// 动画属于外层窗口分支；数据到达、列表重建都不重新计时，也不保留旧页面。
type contentMotion struct {
	x, opacity *ui.Animated
}

func newContentMotion() contentMotion {
	return contentMotion{ui.NewAnimated(0, contentEase), ui.NewAnimated(1, contentEase)}
}

func (m contentMotion) enter(dx float32) {
	if m.x == nil {
		return
	}
	m.x.Jump(dx)
	m.x.Set(0)
	m.opacity.Jump(0.72)
	m.opacity.Set(1)
}

func (m contentMotion) switchTab(from, to int) {
	if from != to {
		m.enter(6 * float32(cmp.Compare(to, from)))
	}
}

func (m contentMotion) apply(e ui.Element) ui.Element {
	if m.x == nil {
		return e
	}
	return e.Style(ui.LivePose(func() s.Transform { return s.Transform{X: m.x.Get()} }), ui.LiveOpacity(m.opacity))
}

func (a *app) browseContent() {
	c := ui.Current()
	motion := newContentMotion()
	a.browseMotion = motion
	pull := ui.NewAnimated(0, contentEase)
	a.navMove = ui.NewAnimated(1, contentEase)
	var start ui.Point
	var edge int
	// 浏览层可能在播放页展开后卸载，不能继续驱动旧窗口分支的动画。
	ui.OnCleanup(func() {
		// 主题切换会先挂载新分支，再清理旧分支，不能清掉新分支的动画。
		if a.browseMotion == motion {
			a.browseMotion = contentMotion{}
			a.navMove = nil
			a.navMark = ui.Rect{}
		}
	})
	ui.Watch(func() route { a.pageRev.Get(); return a.route }, func(_, _ route) {
		edge = 0
		pull.Jump(0)
	})
	turn := func(dir int) {
		if a.nowPlaying.Peek() {
			return
		}
		if dir < 0 {
			a.back()
		} else if dir > 0 {
			a.goForward()
		}
	}
	// 横滑由内向外传，卡片翻页和页签先处理自己的手势。
	body := ui.Column().Key("browse-body").Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip))
	a.flyBody, a.flyTop, a.motionOK = body, topBar(), !c.Preferences().ReduceMotion
	// 动效偏好中途会变（设置里的开关、系统的设置），别让飞行和队列反馈用着构建时的旧值。
	ui.Watch(func() bool { return !c.Preferences().ReduceMotion }, func(ok, _ bool) { a.motionOK = ok })
	body.OnScroll(func(ev ui.ScrollEvent) bool {
		if !ev.Precise || ev.Mods != 0 || abs32(ev.DX) <= abs32(ev.DY)*1.5 {
			return false
		}
		if !ev.Momentum {
			turn(a.pageSwipe.swipe(ev.DX, 76, c.Now()))
		}
		return true
	})
	const gutter = pagePad - 12 // 歌曲行已从页边向外延伸 12px。
	// 只在边缘按下的那一刻接管，平时让滚轮、悬停和滚动条直达列表。
	// 不能给整个正文挂 OnPointer，否则普通文字也会变成点击目标。
	armed := 0
	body.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind != ui.InputPointerDown {
			return
		}
		armed = 0
		if ev.Button != 0 || ev.Mods != 0 || ev.Y < topBar() || a.inSettings() {
			return
		}
		r := body.Bounds()
		if ev.Y > r.H-playerBarHeight {
			return
		}
		right := r.W - ev.X
		switch {
		case ev.X < gutter && len(a.history) > 0:
			armed = -1
		case right < gutter && right >= (ui.ScrollbarStyle{}).Resolve(c.Theme()).TrackWidth && len(a.forward) > 0:
			armed = 1
		}
	})
	const threshold = 72
	body.Children(func() {
		wrap := ui.Column().Style(s.Grow(1), s.MinHeight(0), ui.LiveOpacity(motion.opacity), ui.LivePose(func() s.Transform {
			if c.Preferences().ReduceMotion {
				return s.Transform{}
			}
			return s.Transform{X: motion.x.Get() + 26*pull.Get()}
		}))
		wrap.Children(func() { ui.DynamicOn(a.pageRev.Get, func(int) { a.content() }) })
		drag := func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress {
				start, edge, armed = ev.Window, armed, 0
				return
			}
			if edge == 0 {
				return
			}
			dx, dy := ev.Window.X-start.X, ev.Window.Y-start.Y
			if ev.Kind == ui.PointerCancel || abs32(dy) > max(10, abs32(dx)) {
				edge = 0
				pull.Set(0)
				return
			}
			distance := -float32(edge) * dx
			if ev.Kind == ui.PointerRelease {
				dir := edge
				edge = 0
				if distance >= threshold {
					pull.Jump(0)
					turn(dir)
				} else {
					pull.Set(0)
				}
				return
			}
			pull.Jump(-float32(edge) * min(1.25, max(0, distance/threshold)))
		}
		for _, dir := range []int{-1, 1} {
			// 原生网页按手势层的矩形避让，HitTest 返回 false 也会挡住预览，故只覆盖两侧边缘。
			side := s.Left(0)
			if dir > 0 {
				side = s.Right(0)
			}
			ui.Box().Style(s.Position(s.Absolute), side, s.Width(gutter), s.Top(0), s.Bottom(0)).
				HitTest(func(x, y float32, r ui.Rect) bool { return armed == dir }).
				OnPointer(drag)
			ui.Show(func() bool { return pull.Get()*float32(dir) < 0 }, func() {
				icon, side := iconBack, s.Left(10)
				if dir > 0 {
					icon, side = iconForward, s.Right(10)
				}
				ui.Box().Style(s.Position(s.Absolute), side, s.Top(s.Percent(50)), s.Y(-17), s.Width(34), s.Height(34),
					s.Align(s.Center), s.Justify(s.Center), s.Radius(17), s.Background(a.pal.accent), s.TextColor(a.pal.onAccent),
					ui.LiveOpacity(func() float32 { return clamp01(abs32(pull.Get())) })).IgnoreInput(true).Children(func() {
					ui.Icon(icon).Style(s.Width(18), s.Height(18))
				})
			})
		}
	})
}

// 短筛选项按各自文字宽度占位，避免英文最长的一项挤掉旁边的查找和批量操作。
func (a *app) textFilters(labels []string, current int, change func(int)) {
	p := a.pal
	a.filterTabs(ui.Row().Style(s.Gap(4)), len(labels), current, change, func(i int, _ func() bool) ui.Element {
		b := ui.ButtonBase().Key(labels[i]).Label(labels[i]).Style(s.Height(30), s.PaddingX(6), s.Align(s.Center), s.Radius(6),
			s.TextColor(p.muted), s.Checked(s.TextColor(p.accent)), s.Hover(s.Background(p.hover)))
		if a.glassOn(ui.Current()) {
			b.Style(s.Checked(s.Background(p.selectedTint())))
		}
		return b.Children(func() { ui.Text(labels[i]).Style(s.FontSize(12.5), s.SingleLine(true)) })
	})
}

// 筛选条保留各自的外形；预览不改业务值，松开后由页面重建结果。
func (a *app) filterTabs(row ui.Element, count, current int, change func(int), render func(int, func() bool) ui.Element) {
	preview := newTabPreview()
	choose := func(i int) {
		if i != current {
			a.browseMotion.switchTab(current, i)
			change(i)
		}
	}
	buttons := make([]ui.Element, count)
	row.Children(func() {
		for i := range buttons {
			active := func() bool { return preview.Get() == i || preview.Get() < 0 && current == i }
			buttons[i] = choiceGlass(render(i, active), 6, active).Checked(active).Style(s.Pressed(s.Scale(0.97)), roundBtnTransition).OnClick(func() { choose(i) })
		}
	})
	tabGestures(row, buttons, preview, func() int { return current }, choose, &a.pageSwipe)
}

// 原按钮保留单击、键盘和无障碍操作；只有拖到别项再松手才代它提交一次。
func tabGestures(group ui.Element, buttons []ui.Element, preview tabPreview, current func() int, choose func(int), swipe *pagerGesture) {
	for i, button := range buttons {
		button.OnPointer(func(ev ui.PointerEvent) {
			if ev.Button != 0 {
				return
			}
			target := -1
			var drift float32
			for j, item := range buttons {
				r := item.Bounds()
				if r.Contains(ev.Window) {
					target = j
					// 选中块只向相邻项伸展，首尾不能越过轨道。
					drift = min(1, max(-1, (ev.Window.X-r.Center().X)*2/r.W))
					if j == 0 && drift < 0 || j == len(buttons)-1 && drift > 0 {
						drift = 0
					}
					break
				}
			}
			switch ev.Kind {
			case ui.PointerPress, ui.PointerMove:
				preview.Set(target)
				preview.drift.Set(drift)
			case ui.PointerCancel, ui.PointerRelease:
				preview.Set(-1)
				preview.drift.Set(0)
				if ev.Kind == ui.PointerRelease && target >= 0 && target != i && target != current() {
					choose(target)
				}
			}
		})
	}
	group.OnScroll(func(ev ui.ScrollEvent) bool {
		if ev.Mods != 0 {
			return false
		}
		if swipe == nil || len(buttons) < 2 || preview.Peek() >= 0 {
			// 偏好控件不换项，也不把横滑传给正文历史；竖滚仍交给列表。
			return ev.Precise && abs32(ev.DX) > abs32(ev.DY)
		}
		delta := ev.DX
		if abs32(delta) <= abs32(ev.DY) {
			if ev.Precise || ev.DY == 0 {
				return false
			}
			delta = ev.DY
		}
		if !ev.Momentum {
			dir := cmp.Compare(delta, 0)
			if ev.Precise {
				dir = swipe.swipe(delta, 36, ui.Current().Now())
			}
			if to := current() + dir; dir != 0 && to >= 0 && to < len(buttons) {
				choose(to)
			}
		}
		return true
	})
}

package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 扫过行时只亮操作，停稳才展开提示。连续浏览工具栏与键盘聚焦沿用 MyGo 的即时切换。
const hintDelay = 280 * time.Millisecond

// 固定深色读数面，浅色曲库切进深色播放页时不闪白。只淡入，换目标时旧提示立即让位。
func hintLook(radius float32) s.Attr {
	pop := popoverColors(true)
	return s.Of(s.Background(pop.fill), s.TextColor(darkPalette.text), s.Radius(radius),
		s.BorderWidth(1), s.BorderColor(pop.edge),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Spread: -2, Color: s.RGBA(0, 0, 0, 0.18)}))
}

// 只淡入，换目标时旧提示立即让位。
func hintFade() s.Attr {
	return s.Of(s.Enter(s.Opacity(0)), ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 90 * time.Millisecond}}))
}

func hintSurface(radius float32) s.Attr {
	return s.Of(hintLook(radius), hintFade())
}

// 上一块预览收起后这么久之内，紧邻目标之间直接换内容。
const hintSwitchWindow = 210 * time.Millisecond

// 紧邻指两块命中区的间距不超过一个控件的缝隙：菜单行和工具栏按钮实测 1–10px，隔一行就在 30px 以上。
const hintNeighbourGap = 24

func hintNeighbours(was, now ui.Rect) bool {
	if was.W <= 0 || was.H <= 0 || now.W <= 0 || now.H <= 0 {
		return false
	}
	gap := max(max(was.X-(now.X+now.W), now.X-(was.X+was.W)), max(was.Y-(now.Y+now.H), now.Y-(was.Y+was.H)))
	return gap <= hintNeighbourGap
}

// 上一块预览是否刚收起、且新目标紧邻它：两者之间直接换内容，不重播入场动效。
// 快速移向无关目标不算，仍按移动速度抑制，避免扫过时触发补查或卡片渲染。
func (a *app) hintJustClosed(c *ui.Context) bool {
	closed := a.previewFlow.closed
	return c == a.winCtx && !closed.IsZero() && !c.Now().Before(closed) && c.Now().Sub(closed) < hintSwitchWindow &&
		hintNeighbours(a.previewFlow.anchor, a.hintAnchor)
}

// hintSwitchLeft 是紧邻豁免还剩多久；不是紧邻切换时为 0。
func (a *app) hintSwitchLeft(c *ui.Context) time.Duration {
	if !a.hintJustClosed(c) {
		return 0
	}
	return hintSwitchWindow - c.Now().Sub(a.previewFlow.closed)
}

// 只显示当前窗口确实可用的命令，动态注册失败的全局组合键不作提示。
func hintKeys(label, key string) {
	ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(500))
		if key != "" {
			ui.Text(key).Style(s.FontSize(11), s.FontWeight(600), s.Padding(2, 5), s.Radius(4),
				s.TextColor(darkPalette.text), s.Background(darkPalette.press), s.BorderWidth(1), s.BorderColor(darkPalette.hairline))
		}
	})
}

func (a *app) registeredHint(action shortcutAction) string {
	m := a.globalShortcuts
	if m == nil || m.paused || m.stopped || !m.config.Enabled || !m.config.Bindings[action].Enabled || m.active[action] == nil {
		return ""
	}
	return shortcutDisplay(m.active[action].key)
}

// 只留上一次的窗口坐标，不跨重建持有控件。两个窗口不共用动效。
type hintFlow struct {
	box    ui.Rect
	anchor ui.Rect
	closed time.Time
}

func (a *app) animateHint(panel ui.Element, beside ...ui.Element) {
	c := ui.Current()
	if c != a.winCtx {
		return
	}
	from := a.previewFlow
	begin := c.Now()
	var shown ui.Rect
	pose := ui.NewSignal(s.Transform{})
	panel.Style(ui.LivePose(pose.Get))
	// 首帧先按 MyGo 的原生位置（以锚点居中、夹进窗口）画，会压在菜单上闪一下；落位后再显示。
	var placed *ui.Signal[bool]
	if len(beside) > 0 {
		placed = ui.NewSignal(false)
		panel.Style(ui.LiveOpacity(func() float32 {
			if placed.Get() {
				return 1
			}
			return 0
		}))
	}
	ui.OnCleanup(func() {
		if shown.W > 0 {
			a.previewFlow = hintFlow{box: shown, anchor: a.hintAnchor, closed: c.Now()}
		}
	})
	// 只在短距离连续移入时滑动。远距离跳转、跨栏和精简动效都直接落位。
	ui.OnFrame(func(f ui.Frame) bool {
		r := panel.LayoutBounds()
		if r.W <= 0 || r.H <= 0 {
			return f.Now.Sub(begin) < 100*time.Millisecond
		}
		target := r
		size := c.Size().Peek()
		// 菜单上下都是其他可点项，横向放得下时把浮层让到菜单外。
		if len(beside) > 0 {
			b := beside[0].Bounds()
			if b.X+b.W+24+r.W <= size.Width-4 {
				target.X = b.X + b.W + 24
			} else if b.X >= r.W+28 {
				target.X = b.X - r.W - 24
			}
			// 内容多少只改变卡片向下展开的部分，顶部固定贴着菜单，避免高度变化带着整卡上下跳。
			target.Y = min(max(b.Y, 4), max(4, size.Height-r.H-4))
		}
		dx, dy := from.box.Center().X-target.Center().X, from.box.Center().Y-target.Center().Y
		if len(beside) > 0 {
			dy = from.box.Y - target.Y
		}
		k := float32(0)
		if !c.Preferences().ReduceMotion && !from.closed.IsZero() && begin.Sub(from.closed) >= 0 && begin.Sub(from.closed) < 210*time.Millisecond && abs32(dx) <= 210 && abs32(dy) <= 110 {
			k = 1 - clamp01(float32(f.Now.Sub(begin))/float32(145*time.Millisecond))
			k *= k
		}
		scale := 1 + (min(1.12, max(0.86, from.box.W/r.W))-1)*k
		x := min(max(target.X+dx*k, 4), max(4, size.Width-r.W-4))
		y := min(max(target.Y+dy*k, 4), max(4, size.Height-r.H-4))
		shown = ui.Rect{X: x, Y: y, W: r.W, H: r.H}
		pose.Set(s.Transform{X: x - r.X, Y: y - r.Y, Scale: scale})
		if placed != nil {
			placed.Set(true)
		}
		// 展开期间 LayoutBounds 仍是插值尺寸，记到动画结束才能作为下一块的起点。
		return k > 0 || !c.Preferences().ReduceMotion && f.Now.Sub(begin) < 180*time.Millisecond
	})
}

// 初次停留先显示动作名。已在同一工具栏上连续查看时，直接切换到完整内容。
func (a *app) revealHint(panel ui.Element, label string, detail func(ui.Element)) {
	c := ui.Current()
	if a.settings.HintDensity == "rich" || a.hintJustClosed(c) {
		detail(panel)
		return
	}
	expanded := ui.NewSignal(false)
	// 同一个宿主从短提示扩展到详情，内容各自按最终尺寸排版，不拉伸封面文字。
	if !c.Preferences().ReduceMotion {
		panel.Style(ui.Animate(&ui.Transition{Size: true, Position: true, Animation: ui.Animation{Duration: 165 * time.Millisecond, Ease: ui.EaseOut}}))
	}
	ui.OnCleanup(c.After(145*time.Millisecond, func() { expanded.Set(true) }))
	ui.Show(expanded.Get, func() {
		box := ui.Box()
		box.Children(func() { detail(box) })
	}, func() {
		ui.Text(label).Style(hintSurface(8), s.Padding(6, 10), s.MaxWidth(300), s.MaxLines(2), s.FontSize(13))
	})
}

// 按窗口可用空间收放内容，不缩放文字。只更新样式和条目数量，不卸载锚点。
func hintRows() int {
	size := ui.Current().Size().Get()
	switch {
	case size.Width < 960 || size.Height < 630:
		return 2
	case size.Width >= 1320 && size.Height >= 800:
		return 4
	default:
		return 3
	}
}

func hintWidth(base float32) func() float32 {
	c := ui.Current()
	return func() float32 {
		w := c.Size().Get().Width
		return min(max(1, w-16), base+min(46, max(-26, (w-1100)*.15)))
	}
}
func hintVideoHeight(base float32) func() float32 {
	width := hintWidth(base)
	return func() float32 {
		padding := float32(12)
		if hintRows() == 2 {
			padding = 9
		}
		return (width() - 2*padding) * 9 / 16
	}
}

// 富提示也走 TooltipBase 的无输入图层，避免与普通提示重叠或抢走滚轮。
func (a *app) previewPanel(panel ui.Element, beside ...ui.Element) {
	a.npDarkGlass(panel)
	// 旧卡已经让位，再从透明淡入会留下一两帧空白，看起来就是一闪。
	look := hintLook(12)
	if !a.hintJustClosed(ui.Current()) {
		look = s.Of(look, hintFade())
	}
	panel.Style(look, s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(8), s.Padding(12),
		s.When(func() bool { return hintRows() == 2 }, s.Padding(9), s.Gap(5)))
	a.animateHint(panel, beside...)
}

// 内容在提示真正展开时才取，扫过按钮不加载封面。手动切歌的目标与自然连播不一定相同。
func (a *app) skipHint(button ui.Element, previous bool, label string) {
	hoverTip(a, button, label, func(panel ui.Element) {
		a.revealHint(panel, label, func(panel ui.Element) {
			a.previewPanel(panel)
			panel.Style(s.Padding(9, 12, 9, 9))
			ui.Dynamic(func() {
				a.ps.queueRev.Get()
				a.ps.track.Get()
				a.settingsRev.Get()
				tr, random := a.pl.SkipPreview(previous)
				if tr == nil || tr.Unavailable || tr.Name == "" {
					hint := label
					if random {
						hint = Tf("%s · %s", label, T("Reshuffle on Song Change"))
					}
					ui.Text(hint).Style(s.FontSize(13))
					return
				}
				ui.Row().Style(s.Width(hintWidth(244)), s.Align(s.Center), s.Gap(11)).Children(func() {
					a.cover(tr.Album.ImageURL, 120, 56, 8).Style(s.NoShrink(true))
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.FontSize(11), s.TextColor(darkPalette.muted)).Children(func() {
							ui.Text(label)
							ui.Spacer()
							if tr.Duration > 0 {
								ui.Text(clock(tr.Length())).Style(s.FontFeatures("tnum"))
							}
						})
						a.hintTitle(tr.Name, 15)
						by := tr.ArtistNames()
						if by == "" || a.inAudiobook() {
							by = tr.Album.Name
						}
						if by != "" {
							ui.Text(by).Style(s.FontSize(12), s.TextColor(darkPalette.muted), s.SingleLine(true))
						}
					})
				})
			})
			action := shortcutNext
			if previous {
				action = shortcutPrev
			}
			if key := a.registeredHint(action); key != "" {
				hintKeys(label, key)
			}
		})
	})
}

// 常驻叠层只绑定透明度，悬停变化不重建整行，也不遮挡子控件的命中区。
func fadeLayer(color s.Color, shown func() bool, radius float32) {
	ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
		s.Radius(radius), s.Background(color), s.Opacity(func() float32 {
			if shown() {
				return 1
			}
			return 0
		}), ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}})).PassThrough(true)
}

// 跟手的悬停底色：指针进来这一帧就是满亮，移开才淡出，快扫时不拖在指针后面。
func followLayer(color s.Color, shown func() bool, radius float32) {
	ui.Show(shown, func() {
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
			s.Radius(radius), s.Background(color), s.Exit(s.Opacity(0)),
			ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 140 * time.Millisecond}})).PassThrough(true)
	})
}

// rowRestTime 是指针在行上停稳多久，未喜欢的心形才出现。
const rowRestTime = 100 * time.Millisecond

// rowRest 报告指针是否已在行上停稳 rowRestTime：进入时开始计时，离开或行被拆掉时取消。
func rowRest() (*ui.Signal[bool], func(bool)) {
	rested := ui.NewSignal(false)
	var cancel func()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	})
	return rested, func(in bool) {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		rested.Set(false)
		if in {
			cancel = ui.Current().After(rowRestTime, func() { rested.Set(true) })
		}
	}
}

// 按钮保持挂载和固定命中区；键盘聚焦时也要显示，避免 Tab 选中透明按钮。
func coverPlayLook(button ui.Element, shown func() bool) {
	button.Style(s.Opacity(func() float32 {
		if shown() {
			return 1
		}
		return 0
	}), s.Scale(func() float32 {
		if shown() {
			return 1
		}
		return 0.8
	}), s.Y(func() float32 {
		if shown() {
			return 0
		}
		return 6
	}), s.FocusVisible(s.Opacity(1), s.Scale(1), s.Y(0)), s.Hover(s.Opacity(1), s.Scale(1.05), s.Y(0)),
		s.Pressed(s.Scale(0.93)), ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: ui.Snappy}))
}

// 只缩进行内内容，不移动行的命中区，避免指针在边缘来回触发悬停。
func statsRankHover(row ui.Element, tint s.Color) {
	row.Style(s.Radius(6), s.Hover(s.Background(tint)))
	if !ui.Current().Preferences().ReduceMotion {
		hot := ui.NewSignal(false)
		row.OnHover(hot.Set)
		indent := ui.AnimateTo(func() float32 {
			if hot.Get() {
				return 3
			}
			return 0
		}, ui.Animation{Duration: 130 * time.Millisecond})
		row.Style(s.PaddingLeft(indent.Get))
	}
}

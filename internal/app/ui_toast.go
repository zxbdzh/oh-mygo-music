package app

import (
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"time"
)

// toastViewport 给窗口的提示条换成应用自己的样子：每条都带 ✕，点它只关掉这一条，
// 不触发撤销之类的回调。位置在顶栏下方居中，不挡搜索框，也不压住底部播放控制。
func (a *app) toastViewport() {
	ui.ToastViewportBase(func(v ui.Element) {
		// 上边距留出顶栏，下边距自动把这一列顶到窗口上方居中，盒子仍只包住提示条本身：
		// 旁边的控件照常可点，指针也只有停在提示条上才暂停计时。
		v.Style(s.MarginTop(func() float32 { top, _ := a.insets(); return top + 12 }), s.MarginBottom(s.AutoMargin), s.MarginX(s.AutoMargin), s.Align(s.Center), s.Gap(8))
	}, func(t ui.ToastParts) {
		p := a.pal
		// 玻璃开启时底色交给玻璃，文字改用主题正文色，在磨砂底上才读得清。
		ink := p.bg
		root := t.Root.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(8, 14), s.Radius(8), s.MaxWidth(480),
			s.Background(p.text), s.TextColor(p.bg), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: p.cardShade}))
		saved := t.Type == "ai-added" || t.Type == "ai-collection"
		if saved {
			// 让两行回执有独立底色，避免曲库里的深色操作透到歌单名下。
			if a.npDarkSurface() {
				p = darkPalette
			}
			ink = p.text
			root.Style(s.Padding(10, 12), s.Radius(16), s.Gap(10), s.TextColor(ink), s.Background(p.sidebar),
				s.BorderWidth(1), s.BorderColor(p.hairline))
		} else if a.glassOn(ui.Current()) {
			root.Material(glass.Glass{}).Style(s.TextColor(p.text))
			ink = p.text
		}
		root.Children(func() {
			if saved {
				ui.Box().Style(s.Width(30), s.Height(30), s.Radius(15), s.NoShrink(true), s.Background(p.accent.Alpha(0.14)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(iconCheck).Style(s.Width(16), s.Height(16), s.TextColor(p.accent))
				})
				ui.Column().Style(s.Shrink(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Text(t.Title).Style(s.FontSize(13.5), s.FontWeight(600), s.SingleLine(true)).TooltipTruncated()
					ui.Text(t.Description).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(p.muted)).TooltipTruncated()
				})
			} else {
				ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
					ui.Text(t.Title).Style(s.FontWeight(s.Medium))
					if t.Description != "" {
						ui.Text(t.Description).Style(s.Opacity(0.75))
					}
				})
			}
			if t.Type == "ai-collection" {
				capsuleButton(nil, T("Show details"), p.hover, ink).Key("collection-details").Style(s.Height(27), s.PaddingX(8)).OnClick(func() {
					if !ensureSignal(&a.collections.open).Peek() && (!a.nowPlaying.Peek() || a.npDrawer.Peek() != paneCollections) {
						a.toggleCollections()
					}
					a.collections.tab = 2
					bump(a.aiRev)
				})
			}
			if t.Action != "" {
				t.ActionButton().Style(s.Padding(4, 10), s.Radius(6), s.Background(ink.Alpha(0.15)), s.TextColor(ink),
					s.Hover(s.Background(ink.Alpha(0.25))), s.Pressed(s.Background(ink.Alpha(0.3)))).Children(func() { ui.Text(t.Action) })
			}
			t.CloseButton().Label(T("Close")).Style(s.Width(24), s.Height(24), s.Radius(12), s.TextColor(ink),
				s.Hover(s.Background(ink.Alpha(0.25))), s.Pressed(s.Background(ink.Alpha(0.3)))).Children(func() {
				ui.Icon(iconX).Style(s.Width(14), s.Height(14))
			})
		})
	})
}

// barHint 是主播放键上方的那条播放提示：顺播可撤销，插播只告知。连点时原位替换。
type barHint struct {
	title, action string
	run           func()
	left          time.Duration // 剩余显示时间；指针停在提示上或进度预览占着位置时不流逝
	since         time.Time
	cancel        func()
	hover, yield  bool
}

// barHintTime 是播放提示停留多久。
const barHintTime = 5200 * time.Millisecond

// showBarHint 在主播放键上方显示一条播放提示，替换正在显示的那条；只有点撤销才执行 run。
func (a *app) showBarHint(title, action string, run func()) {
	if old := a.barHint; old != nil && old.cancel != nil {
		old.cancel()
	}
	h := &barHint{title: title, action: action, run: run, left: barHintTime}
	a.barHint = h
	a.holdBarHint(h)
	bump(a.barHintRev)
}

func (a *app) hideBarHint() {
	h := a.barHint
	if h == nil {
		return
	}
	if h.cancel != nil {
		h.cancel()
	}
	a.barHint = nil
	bump(a.barHintRev)
}

// holdBarHint 停住或恢复倒计时：指针停在提示上，或进度预览占着位置时，时间不流逝。
func (a *app) holdBarHint(h *barHint) {
	if h.hover || h.yield {
		if h.cancel != nil {
			h.cancel()
			h.cancel = nil
			h.left -= time.Since(h.since)
		}
		return
	}
	if h.cancel == nil && a.winCtx != nil {
		h.since = time.Now()
		h.cancel = a.winCtx.After(h.left, a.hideBarHint)
	}
}

// watchBarHint 让播放提示给进度预览让位：预览出现时收起并暂停倒计时，结束后按剩余时间恢复。
func (a *app) watchBarHint() {
	previewing := func() bool {
		for _, st := range []*scrubState{&a.barScrub, &a.npScrub} {
			if ensureSignal(&st.dwelled).Get() || ensureSignal(&st.held).Get() {
				return true
			}
		}
		return false
	}
	ui.Watch(previewing, func(preview, _ bool) {
		h := a.barHint
		if h == nil || h.yield == preview {
			return
		}
		h.yield, h.hover = preview, false
		a.holdBarHint(h)
		bump(a.barHintRev)
	})
}

// barHintView 把播放提示画在主播放键上方、底栏上沿之外，不遮封面标题和播控；进度预览占着位置时让位收起。
func (a *app) barHintView() {
	h := a.barHint
	if h == nil || h.yield {
		return
	}
	c := ui.Current()
	p := a.pal
	// 玻璃开启时交给玻璃，文字改用主题正文色，在磨砂底上才读得清。
	ink := p.bg
	// 锚点给足宽度并让指针穿过：零宽会把标题压成 0，穿透后不会挡住下面的列表。
	const span = 480
	anchor := ui.Column().Key("bar-hint").PassThrough(true).Style(
		s.Position(s.Absolute), s.Bottom(playerBarHeight+8), s.Width(span), s.Align(s.Center),
		s.Left(func() float32 {
			center := c.Size().Get().Width / 2
			if a.usesPlayerBar() {
				if b := a.barScrub.above.LayoutBounds(); b.W > 0 {
					center = b.X + b.W/2
				}
			}
			return center - span/2
		}))
	anchor.Children(func() {
		root := ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Padding(6, 6, 6, 14), s.Radius(8), s.MaxWidth(span),
			s.Background(p.text), s.TextColor(p.bg), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: p.cardShade}))
		if a.glassOn(c) {
			root.Material(glass.Glass{}).Style(s.TextColor(p.text))
			ink = p.text
		}
		root.OnHover(func(in bool) {
			h.hover = in
			a.holdBarHint(h)
		})
		root.Children(func() {
			ui.Text(h.title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true), s.MaxWidth(340)).TooltipTruncated()
			if h.action != "" {
				pressGlass(ui.ButtonBase(), 6).Key("bar-hint-action").Label(h.action).Style(s.Padding(4, 10), s.Radius(6), s.Background(ink.Alpha(0.15)), s.TextColor(ink),
					s.Hover(s.Background(ink.Alpha(0.25))), s.Pressed(s.Background(ink.Alpha(0.3)))).Children(func() { ui.Text(h.action) }).OnClick(func() {
					a.hideBarHint()
					h.run()
				})
			}
			pressGlass(ui.ButtonBase(), 12).Key("bar-hint-close").Label(T("Close")).Style(s.Width(24), s.Height(24), s.Radius(12), s.TextColor(ink),
				s.Hover(s.Background(ink.Alpha(0.25))), s.Pressed(s.Background(ink.Alpha(0.3)))).Children(func() {
				ui.Icon(iconX).Style(s.Width(14), s.Height(14))
			}).OnClick(a.hideBarHint)
		})
	})
}

// playNotice 显示一条播放类短提示：底栏在时在主播放键上方，否则退回顶部提示条。
// say 记下提示并让提示条立刻出现：只写 a.toast 不会让主视图重跑，失败提示会等到下次主题或设置变化。
func (a *app) say(text string) {
	a.toast = text
	bump(a.toastRev)
}

// 菜单栏和托盘的回调不在窗口的处理里，提示的计时靠 a.winCtx；还没有主窗口时也退回提示条。
func (a *app) playNotice(title string) {
	if a.barHidden() || a.winCtx == nil {
		a.say(title)
		return
	}
	a.showBarHint(title, "", nil)
}

// queueNotice 是一条待播增删的提示：清单里那一行或底栏的队列图标回应过就不再弹，否则用顶部提示条。
func (a *app) queueNotice(title string) {
	if !a.queueTold {
		a.say(title)
	}
}

// doneTime 是按钮上的对勾停留多久。
const doneTime = 1400 * time.Millisecond

// markDone 记下 key 这个按钮刚刚成功：复制、保存就在触发处反馈，不再弹顶部提示。
func (a *app) markDone(key string) { a.markDoneIn(ui.Current(), key) }

// markDoneIn 用给定的窗口上下文记下完成时刻：后台任务的结果回到主线程时已不在窗口的处理里，
// 只能带着点击那一刻的上下文来记，计时器和信号写入都靠它。
func (a *app) markDoneIn(c *ui.Context, key string) {
	if c == nil || key == "" {
		return
	}
	rev := ensureSignal(&a.doneRev)
	if a.doneAt == nil {
		a.doneAt = map[string]time.Time{}
	}
	a.doneAt[key] = c.Now()
	bump(rev)
	c.After(doneTime, func() { bump(rev) })
}

// doneFace 是复制、保存按钮的脸：刚成功的一小段时间里只有对勾，其余时候是文字。
func (a *app) doneFace(key, label string, text ...s.Attr) {
	ui.Dynamic(func() {
		ensureSignal(&a.doneRev).Get()
		if at, ok := a.doneAt[key]; ok && ui.Current().Now().Sub(at) < doneTime {
			ui.Icon(iconCheck).Style(s.Width(15), s.Height(15))
			return
		}
		ui.Text(label).Style(append([]s.Attr{s.SingleLine(true)}, text...)...)
	})
}

// doneButton 是成功后在原地短暂显示对勾的 ui.Button。
func (a *app) doneButton(key, label string) ui.Element {
	return actionButton("").Key(key).Label(label).Children(func() { a.doneFace(key, label) })
}

// pillDoneButton 是成功后在原地短暂显示对勾的 pillButton。
func (a *app) pillDoneButton(key, label string, bg, fg s.Color) ui.Element {
	return pillButtonWith(7, nil, "", bg, fg).Label(label).Children(func() {
		a.doneFace(key, label, s.FontSize(14), s.FontWeight(600))
	})
}

// doneIconButton 是成功后在原地短暂显示对勾的 iconButton。
func (a *app) doneIconButton(key string, icon *ui.SVG, size float32, color s.Color, label string) ui.Element {
	return iconButtonWith(func() {
		ui.Dynamic(func() {
			ensureSignal(&a.doneRev).Get()
			shown := icon
			if at, ok := a.doneAt[key]; ok && ui.Current().Now().Sub(at) < doneTime {
				shown = iconCheck
			}
			ui.Icon(shown).Style(s.Width(size), s.Height(size))
		})
	}, size, color, label)
}

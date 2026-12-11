package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type sleepMode int

const (
	sleepModeAtDeadline sleepMode = iota
	sleepModeEndOfTrack
)

const (
	minSleepMinutes = 1
	maxSleepMinutes = 720
)

var sleepPresetMinutes = []int{15, 30, 45, 60, 90}

// sleepTimerState 保存当前会话的睡眠定时状态；应用退出后不持久化。
type sleepTimerState struct {
	active        bool
	mode          sleepMode
	deadline      time.Time // 使用 Round(0) 剥离单调时钟，确保系统休眠期间按实际墙钟时间流逝
	waitingForEnd bool      // 倒计时已结束，正在等待当前播放曲目播完
	open          bool
	anchor        string
	customMinutes string
	customError   string
	timer         *time.Timer
	gen           uint64
}

func (a *app) currentTime() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func (a *app) sleepRemaining() time.Duration {
	if !a.sleep.active || a.sleep.waitingForEnd {
		return 0
	}
	rem := a.sleep.deadline.Round(0).Sub(a.currentTime().Round(0))
	if rem < 0 {
		return 0
	}
	return rem
}

func (a *app) startSleepTimer(minutes int, mode sleepMode) {
	if minutes < minSleepMinutes || minutes > maxSleepMinutes {
		return
	}
	if a.pl != nil && a.pl.Remote() {
		mode = sleepModeAtDeadline
	}
	if a.pl != nil {
		a.pl.SetStopAfterTrack(false)
	}
	a.sleep.gen++
	a.sleep.active = true
	a.sleep.mode = mode
	a.sleep.waitingForEnd = false
	// 剥离 monotonic clock，避免电脑休眠时单调时钟停走导致唤醒后继续计时。
	a.sleep.deadline = a.currentTime().Add(time.Duration(minutes) * time.Minute).Round(0)
	a.sleep.customError = ""
	a.scheduleSleepTimer()
}

func (a *app) setSleepMode(mode sleepMode) {
	if a.pl != nil && a.pl.Remote() && mode == sleepModeEndOfTrack {
		return
	}
	a.sleep.mode = mode
	if a.sleep.active && a.sleep.waitingForEnd && mode == sleepModeAtDeadline {
		// 等待曲尾阶段改回“到点暂停”时，倒计时已过期，应立即暂停并结束定时。
		a.triggerSleepPause()
	}
}

func (a *app) cancelSleepTimer() {
	if a.pl != nil {
		a.pl.SetStopAfterTrack(false)
	}
	a.clearSleepTimer()
}

func (a *app) clearSleepTimer() {
	if a.sleep.timer != nil {
		a.sleep.timer.Stop()
		a.sleep.timer = nil
	}
	a.sleep.gen++
	a.sleep.active = false
	a.sleep.waitingForEnd = false
	a.sleep.deadline = time.Time{}
}

func (a *app) scheduleSleepTimer() {
	if a.sleep.timer != nil {
		a.sleep.timer.Stop()
		a.sleep.timer = nil
	}
	if !a.sleep.active || a.sleep.waitingForEnd {
		return
	}
	// 仅在存在主窗口事件循环时挂载后台定时器，无窗口单测由时钟注入驱动。
	if a.win == nil {
		return
	}
	rem := a.sleepRemaining()
	// 最多每 15 秒校对一次墙钟，保证窗口隐藏在托盘期间系统休眠唤醒后仍能尽快收敛。
	wait := min(rem, 15*time.Second)
	if wait <= 0 {
		wait = time.Millisecond
	}
	gen := a.sleep.gen
	a.sleep.timer = time.AfterFunc(wait, func() {
		a.post(func() {
			if gen != a.sleep.gen {
				return
			}
			a.checkSleepTimer()
		})
	})
}

func (a *app) checkSleepTimer() {
	if !a.sleep.active || a.sleep.waitingForEnd {
		return
	}
	now := a.currentTime().Round(0)
	if now.Before(a.sleep.deadline.Round(0)) {
		a.scheduleSleepTimer()
		return
	}
	if a.sleep.mode == sleepModeEndOfTrack && a.pl != nil && !a.pl.Remote() {
		if !a.pl.Playing() {
			// 到点时已处于手动暂停状态，保持暂停并结束定时，不影响后续手动续播。
			a.clearSleepTimer()
			return
		}
		if a.sleep.timer != nil {
			a.sleep.timer.Stop()
			a.sleep.timer = nil
		}
		a.sleep.waitingForEnd = true
		a.pl.SetStopAfterTrack(true)
		return
	}
	a.triggerSleepPause()
}

func (a *app) triggerSleepPause() {
	a.clearSleepTimer()
	if a.pl == nil || !a.pl.Playing() {
		return
	}
	a.pl.PauseForSleep(func(error) {
		a.toast = T("Could not pause remote playback for sleep timer")
		a.redraw()
	})
}

func (a *app) syncSleepTimerPlayback() {
	if a.sleep.active && a.pl != nil && a.pl.Remote() && a.sleep.mode == sleepModeEndOfTrack {
		a.sleep.mode = sleepModeAtDeadline
	}
	a.checkSleepTimer()
}

func parseSleepMinutes(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < minSleepMinutes || v > maxSleepMinutes {
		return 0, false
	}
	return v, true
}

func formatSleepClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	// 向上取整到整秒，避免刚设置 15 分钟瞬间显示 14:59。
	secs := int((d + time.Second - time.Nanosecond) / time.Second)
	h := secs / 3600
	m := (secs % 3600) / 60
	s := secs % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func (a *app) sleepStatusText() string {
	if !a.sleep.active {
		return ""
	}
	if a.sleep.waitingForEnd {
		return T("Track end")
	}
	return formatSleepClock(a.sleepRemaining())
}

func (a *app) tickSleepTimer() {
	c := ui.Current()
	if !a.sleep.active || a.sleep.waitingForEnd {
		return
	}
	rem := a.sleepRemaining()
	if rem <= 0 {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(time.Millisecond)
		return
	}
	step := rem % time.Second
	if step == 0 {
		step = time.Second
	}
	// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
	c.After(step + 10*time.Millisecond)
}

func (a *app) sleepTimerButton(kind string, color style.Color, dark, centerAnchor bool) {
	c := ui.Current()
	a.tickSleepTimer()
	active := a.sleep.active
	accent := a.pal.accent
	status := a.sleepStatusText()
	var button ui.Element
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !active {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		button = iconButton(iconSleep, 16, color, T("Sleep Timer")).Key("sleep-timer").Tooltip(T("Sleep Timer"))
	} else {
		// TODO(mygo 1.0): .TextColor(accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		button = ui.ButtonBase().Key("sleep-timer").Style(style.Height(28), style.Padding(0, 9, 0, 9), style.Gap(5), style.Radius(999), style.Align(style.Center), style.TextColor(accent)).Label(T("Sleep Timer")).Tooltip(status)
		bg := accent.Alpha(0.14)
		if button.Hovered() {
			bg = accent.Alpha(0.22)
		}
		button.Style(style.Background(button.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond})))
		pose := style.Transform{}
		if button.Pressed() {
			pose.Scale = 0.94
		}
		button.AnimatePose(pose, ui.Snappy)
		button.Children(func() {
			ui.Icon(iconSleep).Style(style.Width(14), style.Height(14))
			ui.Text(status).Style(style.FontSize(11.5), style.FontWeight(650), style.FontFeatures("tnum"), style.SingleLine(true))
		})
	}
	if button.Clicked() {
		if a.sleep.open && a.sleep.anchor == kind {
			a.sleep.open = false
		} else {
			a.sleep.open = true
			a.sleep.anchor = kind
			a.sleep.customError = ""
		}
	}
	open := a.sleep.open && a.sleep.anchor == kind
	wasOpen := open
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	ui.PopoverBase(button, &open, func(panel ui.Element) {
		a.sleepTimerPopover(panel, button, dark, centerAnchor)
	}).Key("sleep-timer-popover")

	if wasOpen && !open {
		a.sleep.open = false
	}
}

type sleepPopoverTheme struct {
	pop                      popover
	ink, muted, hover, press style.Color
}

func (a *app) sleepTheme(dark bool) sleepPopoverTheme {
	th := sleepPopoverTheme{
		pop:   popoverColors(dark),
		ink:   a.pal.text,
		muted: a.pal.muted,
		hover: a.pal.hover,
		press: a.pal.press,
	}
	if dark && !a.pal.dark {
		// 全屏播放页在浅色系统主题下也使用深色背景，面板配色需保持高对比浅字。
		th.ink = style.Hex("#f5f5f7")
		th.muted = style.RGBA(235, 235, 245, 0.56)
		th.hover = style.RGBA(255, 255, 255, 0.08)
		th.press = style.RGBA(255, 255, 255, 0.14)
	}
	return th
}

func (a *app) sleepTimerPopover(panel, anchor ui.Element, dark, centerAnchor bool) {
	th := a.sleepTheme(dark)
	pop, ink, muted, hover, press := th.pop, th.ink, th.muted, th.hover, th.press
	if centerAnchor {
		panel.AttachTo(anchor, style.AnchorTop, style.AnchorBottom)
	} else {
		panel.AttachTo(anchor, style.AnchorTopEnd, style.AnchorBottomEnd)
	}
	panel.Style(style.Margin(0, 0, 10, 0)).Width(288).Padding(14).Gap(12).Radius(14).
		Background(pop.fill).Border(0.5, pop.edge).
		Shadow(0, 8, 28, -4, style.RGBA(0, 0, 0, 0.24)).
		TextColor(ink).Label(T("Sleep Timer"))

	// 标题行
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconSleep).Style(style.Width(16), style.Height(16), style.TextColor(a.pal.accent))
		ui.Text(T("Sleep Timer")).Style(style.FontSize(14), style.FontWeight(650), style.Grow(1))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.sleep.active {
			// TODO(mygo 1.0): .TextColor(a.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(a.sleepStatusText()).Style(style.FontSize(12), style.FontWeight(650), style.FontFeatures("tnum"), style.TextColor(a.pal.accent))
		}
	})

	// 启用状态卡
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.sleep.active {
		// TODO(mygo 1.0): .Background(a.pal.accent.Alpha(0.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Padding(9, 11), style.Gap(2), style.Radius(10), style.Background(a.pal.accent.Alpha(0.12))).Children(func() {
			if a.sleep.waitingForEnd {
				// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Pausing after current track")).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(ink))
			} else {
				// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(formatSleepClock(a.sleepRemaining())).Style(style.FontSize(18), style.FontWeight(700), style.FontFeatures("tnum"), style.TextColor(ink))
				modeLabel := T("Pausing when timer ends")
				if a.sleep.mode == sleepModeEndOfTrack {
					modeLabel = T("Waiting for track to finish after timer")
				}
				// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(modeLabel).Style(style.FontSize(11.5), style.TextColor(muted))
			}
		})
	}

	// 暂停方式选择
	remote := a.pl != nil && a.pl.Remote()
	if remote && a.sleep.mode == sleepModeEndOfTrack {
		a.sleep.mode = sleepModeAtDeadline
	}
	ui.Column().Style(style.Gap(5)).Children(func() {
		// TODO(mygo 1.0): .Background(hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Padding(3), style.Gap(3), style.Radius(9), style.Background(hover)).Children(func() {
			modes := []struct {
				mode     sleepMode
				label    string
				disabled bool
			}{
				{sleepModeAtDeadline, T("At timer end"), false},
				{sleepModeEndOfTrack, T("After current track"), remote},
			}
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, item := range modes {
				selected := a.sleep.mode == item.mode
				btn := ui.ButtonBase().Key(item.mode).Style(style.Grow(1), style.Basis(0), style.Height(28), style.Padding(0, 6, 0, 6), style.Radius(7), style.Align(style.Center), style.Justify(style.Center)).Disabled(item.disabled).Label(item.label).FocusRing(false)
				bg := style.Transparent
				fg := muted
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if selected {
					bg = a.pal.accent
					fg = a.pal.onAccent
				} else if !item.disabled && btn.Hovered() {
					bg = press
					fg = ink
				}
				if item.disabled {
					fg = muted.Alpha(0.45)
				}
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				btn.Style(style.Background(bg)).TextColor(fg).Children(func() {
					ui.Text(item.label).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true))
				})
				btn.OnClick(func() {
					a.setSleepMode(item.mode)
				})
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if remote {
			// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Remote playback only supports pausing at timer end")).Style(style.FontSize(11), style.TextColor(muted))
		}
	})

	// 快捷时长按钮
	ui.Row().Style(style.Gap(6)).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, mins := range sleepPresetMinutes {
			label := Tf("%dm", mins)
			btn := ui.ButtonBase().Key(mins).Style(style.Grow(1), style.Basis(0), style.Height(30), style.Radius(8), style.Align(style.Center), style.Justify(style.Center)).Label(label).FocusRing(false)
			bg, fg := hover, ink
			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if btn.Pressed() {
				bg = press
			} else if btn.Hovered() {
				bg = press
			}
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			btn.Style(style.Background(bg)).TextColor(fg).Children(func() {
				ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.FontFeatures("tnum"), style.SingleLine(true))
			})
			btn.OnClick(func() {
				a.startSleepTimer(mins, a.sleep.mode)
			})
		}
	})

	// 自定义整分钟输入（1–720）
	ui.Column().Style(style.Gap(5)).Children(func() {
		submitCustom := func() {
			mins, ok := parseSleepMinutes(a.sleep.customMinutes)
			if !ok {
				a.sleep.customError = T("Enter a whole number from 1 to 720")
				return
			}
			a.sleep.customError = ""
			a.startSleepTimer(mins, a.sleep.mode)
		}
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.sleep.customMinutes in a *ui.Signal and pass it
			in := ui.TextInput(&a.sleep.customMinutes).
				Placeholder(T("1–720 min")).Key("sleep-custom-minutes").
				Label(T("Custom minutes")).Style(style.FontSize(12.5), style.Grow(1), style.MinWidth(0))
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if in.Changed() && a.sleep.customError != "" {
				a.sleep.customError = ""
			}
			// TODO(mygo 1.0): .Background(a.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(a.pal.onAccent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			setBtn := ui.ButtonBase().Key("sleep-set").Style(style.Height(30), style.Padding(0, 12, 0, 12), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Background(a.pal.accent), style.TextColor(a.pal.onAccent)).Label(T("Set")).FocusRing(false)
			setBtn.Children(func() {
				ui.Text(T("Set")).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true))
			})
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
			if setBtn.Clicked() || in.Submitted() {
				submitCustom()
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.sleep.customError != "" {
			ui.Text(a.sleep.customError).Style(style.FontSize(11), style.TextColor(style.RGB(218, 72, 72)))
		}
	})

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.sleep.active {
		cancelBtn := ui.ButtonBase().Key("sleep-cancel").Style(style.Height(32), style.Radius(8), style.Align(style.Center), style.Justify(style.Center)).
			Label(T("Cancel Timer")).FocusRing(false)
		bg := hover
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if cancelBtn.Hovered() || cancelBtn.Pressed() {
			bg = press
		}
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		cancelBtn.Style(style.Background(bg)).TextColor(ink).Children(func() {
			ui.Text(T("Cancel Timer")).Style(style.FontSize(12.5), style.FontWeight(600), style.SingleLine(true))
		})
		cancelBtn.OnClick(func() {
			a.cancelSleepTimer()
		})
	}
}

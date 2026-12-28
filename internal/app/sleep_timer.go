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
	open          *ui.Signal[bool]
	rev           *ui.Signal[int]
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
	bump(a.sleep.rev)
	a.scheduleSleepTimer()
}

func (a *app) setSleepMode(mode sleepMode) {
	if a.pl != nil && a.pl.Remote() && mode == sleepModeEndOfTrack {
		return
	}
	a.sleep.mode = mode
	bump(a.sleep.rev)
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
	bump(a.sleep.rev)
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
		bump(a.sleep.rev)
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
		a.say(T("Could not pause remote playback for sleep timer"))
		a.redraw()
	})
}

func (a *app) syncSleepTimerPlayback() {
	if a.sleep.active && a.pl != nil && a.pl.Remote() && a.sleep.mode == sleepModeEndOfTrack {
		a.sleep.mode = sleepModeAtDeadline
		bump(a.sleep.rev)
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

// sleepTimerTick 让倒计时文本随墙钟推进刷新；到点暂停由后台计划器负责，
// 界面只需在倒计时结束后继续观察状态何时被清空。
func (a *app) sleepTimerTick() *ui.Signal[int] {
	return watchTimer(func() bool {
		return a.sleep.active && !a.sleep.waitingForEnd
	}, func(on bool) time.Duration {
		if !on {
			return 0
		}
		rem := a.sleepRemaining()
		if rem <= 0 {
			return 200 * time.Millisecond
		}
		// 对齐到下一个整秒，多等 10ms 避免浮点误差导致的重复刷新。
		step := rem % time.Second
		if step == 0 {
			step = time.Second
		}
		return step + 10*time.Millisecond
	})
}

func (a *app) sleepTimerButton(kind string, color style.Color, dark, centerAnchor bool) {
	// 仅在启动、取消或切换模式时重建，倒计时每秒只更新文本。
	ui.DynamicOn(a.sleep.rev.Get, func(int) {
		a.sleepTimerControl(kind, color, dark, centerAnchor)
	})
}

func (a *app) sleepTimerControl(kind string, color style.Color, dark, centerAnchor bool) {
	tick := a.sleepTimerTick()
	active := a.sleep.active
	accent := a.pal.accent
	status := a.sleepStatusText()
	var button ui.Element
	if !active {
		button = iconButton(iconSleepTimer, 16, color, T("Sleep Timer")).Key("sleep-timer").Tooltip(T("Sleep Timer"))
	} else {
		button = pressGlass(ui.ButtonBase(), 999).Key("sleep-timer").Style(style.Height(28), style.Padding(0, 9, 0, 9), style.Gap(5), style.Radius(999), style.Align(style.Center), style.TextColor(accent)).Label(T("Sleep Timer")).Tooltip(status)
		bg := accent.Alpha(0.14)
		button.Style(style.Background(bg), style.Hover(style.Background(accent.Alpha(0.22))), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}}))
		button.Style(style.Pressed(style.Scale(0.94)), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
		button.Children(func() {
			ui.Icon(iconSleepTimer).Style(style.Width(14), style.Height(14))
			ui.Text(func() string { tick.Get(); return a.sleepStatusText() }).Style(style.FontSize(11.5), style.FontWeight(650), style.FontFeatures("tnum"), style.SingleLine(true))
		})
	}
	open := ui.NewSignal(ensureSignal(&a.sleep.open).Peek() && a.sleep.anchor == kind)
	button.OnClick(func() {
		if ensureSignal(&a.sleep.open).Peek() && a.sleep.anchor == kind {
			ensureSignal(&a.sleep.open).Set(false)
		} else {
			ensureSignal(&a.sleep.open).Set(true)
			a.sleep.anchor = kind
			a.sleep.customError = ""
		}
		open.Set(a.sleep.open.Peek())
	})
	a.popover(button, open, func(panel ui.Element) {
		if dark {
			a.npDarkGlass(panel)
		}
		panel.Key("sleep-timer-popover")
		ui.DynamicOn(a.ps.ready.Get, func(bool) { a.sleepTimerPopover(panel, tick, dark) })
	}, popoverPlace(ui.SideTop, popoverAlign(centerAnchor)))

	ui.Watch(open.Get, func(shown, wasOpen bool) {
		if wasOpen && !shown {
			ensureSignal(&a.sleep.open).Set(false)
		}
	})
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

func (a *app) sleepTimerPopover(panel ui.Element, tick *ui.Signal[int], dark bool) {
	th := a.sleepTheme(dark)
	pop, ink, muted, hover, press := th.pop, th.ink, th.muted, th.hover, th.press
	panel.Style(style.Margin(0, 0, 10, 0), style.Width(288), style.Padding(14), style.Gap(12), style.Radius(14), style.Background(pop.fill), style.BorderWidth(0.5), style.BorderColor(pop.edge), style.Shadow(style.BoxShadow{Y: 8, Blur: 28, Spread: -4, Color: style.RGBA(0, 0, 0, 0.24)}), style.TextColor(ink)).Label(T("Sleep Timer"))

	// 标题行
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Icon(iconSleepTimer).Style(style.Width(16), style.Height(16), style.TextColor(a.pal.accent))
		ui.Text(T("Sleep Timer")).Style(style.FontSize(14), style.FontWeight(650), style.Grow(1))
		if a.sleep.active {
			ui.Text(func() string { tick.Get(); return a.sleepStatusText() }).Style(style.FontSize(12), style.FontWeight(650), style.FontFeatures("tnum"), style.TextColor(a.pal.accent))
		}
	})

	// 启用状态卡
	if a.sleep.active {
		ui.Column().Style(style.Padding(9, 11), style.Gap(2), style.Radius(10), style.Background(a.pal.accent.Alpha(0.12))).Children(func() {
			if a.sleep.waitingForEnd {
				ui.Text(T("Pausing after current track")).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(ink))
			} else {
				ui.Text(func() string { tick.Get(); return formatSleepClock(a.sleepRemaining()) }).Style(style.FontSize(18), style.FontWeight(700), style.FontFeatures("tnum"), style.TextColor(ink))
				modeLabel := T("Pausing when timer ends")
				if a.sleep.mode == sleepModeEndOfTrack {
					modeLabel = T("Waiting for track to finish after timer")
				}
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
		ui.Row().Style(style.Padding(3), style.Gap(3), style.Radius(9), style.Background(hover)).Children(func() {
			modes := []struct {
				mode     sleepMode
				label    string
				disabled bool
			}{
				{sleepModeAtDeadline, T("At timer end"), false},
				{sleepModeEndOfTrack, T("After current track"), remote},
			}
			for _, item := range modes {
				selected := a.sleep.mode == item.mode
				btn := choiceGlass(ui.ButtonBase(), 7, func() bool { return selected }).Key(item.mode).Style(style.Grow(1), style.Basis(0), style.Height(28), style.Padding(0, 6, 0, 6), style.Radius(7), style.Align(style.Center), style.Justify(style.Center)).Disabled(item.disabled).Label(item.label).FocusRing(false)
				bg := style.Transparent
				fg := muted
				if selected {
					bg = a.pal.accent
					fg = a.pal.onAccent
				} else if !item.disabled {
					btn.Style(style.Hover(style.Background(press), style.TextColor(ink)))
				}
				if item.disabled {
					fg = muted.Alpha(0.45)
				}
				btn.Style(style.Background(bg), style.TextColor(fg)).Children(func() {
					ui.Text(item.label).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true))
				})
				btn.OnClick(func() {
					a.setSleepMode(item.mode)
				})
			}
		})
		if remote {
			ui.Text(T("Remote playback only supports pausing at timer end")).Style(style.FontSize(11), style.TextColor(muted))
		}
	})

	// 快捷时长按钮
	ui.Row().Style(style.Gap(6)).Children(func() {
		for _, mins := range sleepPresetMinutes {
			label := Tf("%dm", mins)
			btn := pressGlass(ui.ButtonBase(), 8).Key(mins).Style(style.Grow(1), style.Basis(0), style.Height(30), style.Radius(8), style.Align(style.Center), style.Justify(style.Center)).Label(label).FocusRing(false)
			// 悬停与按下是同一档底色，用状态样式表表达，不再逐帧查询。
			btn.Style(style.Background(hover), style.Hover(style.Background(press)), style.Pressed(style.Background(press)), style.TextColor(ink)).Children(func() {
				ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.FontFeatures("tnum"), style.SingleLine(true))
			})
			btn.OnClick(func() {
				a.startSleepTimer(mins, a.sleep.mode)
			})
		}
	})

	// 自定义整分钟输入（1–720）
	ui.Column().Style(style.Gap(5)).Children(func() {
		errText := ui.NewSignal(a.sleep.customError)
		submitCustom := func() {
			mins, ok := parseSleepMinutes(a.sleep.customMinutes)
			if !ok {
				a.sleep.customError = T("Enter a whole number from 1 to 720")
				errText.Set(a.sleep.customError)
				return
			}
			a.sleep.customError = ""
			a.startSleepTimer(mins, a.sleep.mode)
		}
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			in := draftInput(&a.sleep.customMinutes)
			in.
				Placeholder(T("1–720 min")).Key("sleep-custom-minutes").
				Label(T("Custom minutes")).Style(style.FontSize(12.5), style.Grow(1), style.MinWidth(0))
			in.OnChange(func() { a.sleep.customError = ""; errText.Set("") })
			setBtn := pressGlass(ui.ButtonBase(), 8).Key("sleep-set").Style(style.Height(30), style.Padding(0, 12, 0, 12), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Background(a.pal.accent), style.TextColor(a.pal.onAccent)).Label(T("Set")).FocusRing(false)
			setBtn.Children(func() {
				ui.Text(T("Set")).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true))
			})
			setBtn.OnClick(submitCustom)
			in.OnSubmit(submitCustom)
		})
		ui.Show(func() bool { return errText.Get() != "" }, func() {
			ui.Text(errText.Get).Style(style.FontSize(11), style.TextColor(style.RGB(218, 72, 72)))
		})
	})
	if a.sleep.active {
		cancelBtn := pressGlass(ui.ButtonBase(), 8).Key("sleep-cancel").Style(style.Height(32), style.Radius(8), style.Align(style.Center), style.Justify(style.Center)).
			Label(T("Cancel Timer")).FocusRing(false)
		// 悬停与按下是同一档底色，用状态样式表表达。
		cancelBtn.Style(style.Background(hover), style.Hover(style.Background(press)), style.Pressed(style.Background(press)), style.TextColor(ink)).Children(func() {
			ui.Text(T("Cancel Timer")).Style(style.FontSize(12.5), style.FontWeight(600), style.SingleLine(true))
		})
		cancelBtn.OnClick(func() {
			a.cancelSleepTimer()
		})
	}
}

package app

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
)

// 使用媒体时间差再换算实际耗时；暂停时仍可看还需听多久，不承诺结束时刻。
func (a *app) listeningLeft() time.Duration {
	if a.pl == nil || a.pl.Current() == nil || a.pl.Duration() <= 0 {
		return 0
	}
	return time.Duration(float64(max(0, a.pl.Duration()-a.pl.Position())) / max(0.5, a.currentSpeed()))
}

func (a *app) speedHint(button ui.Element) {
	ui.TooltipBase(button, T("Playback speed"), func(panel ui.Element) {
		a.previewPanel(panel)
		panel.Style(s.Gap(4))
		ui.Text(func() string {
			a.ps.rev.Get()
			return Tf("%s · %s", T("Playback speed"), speedText(a.currentSpeed()))
		}).Style(s.FontSize(14), s.FontWeight(600))
		ui.Text(func() string {
			a.ps.pos.Get()
			a.ps.rev.Get()
			if left := a.listeningLeft(); a.pl.Duration() > 0 && !a.pl.Remote() {
				return Tf("Time left: %s", formatSleepClock(left))
			}
			return T("Track duration unknown")
		}).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(darkPalette.muted))
	})
}

func (a *app) sleepHint(button ui.Element, tick *ui.Signal[int]) {
	ui.TooltipBase(button, T("Sleep Timer"), func(panel ui.Element) {
		a.previewPanel(panel)
		panel.Style(s.Gap(4), s.MaxWidth(252))
		ui.Text(func() string {
			tick.Get()
			if a.sleep.waitingForEnd {
				return T("Pausing after current track")
			}
			return Tf("%s · %s", T("Sleep Timer"), a.sleepStatusText())
		}).Style(s.FontSize(14), s.FontWeight(600), s.FontFeatures("tnum"))
		ui.Text(func() string {
			tick.Get()
			deadline := a.sleep.deadline.Format("15:04")
			if a.sleep.mode == sleepModeAtDeadline {
				return Tf("Pauses at %s", deadline)
			}
			// 到点后可能换歌或暂停。仅当前曲确实会跨过截止时间时才推算曲尾。
			a.ps.pos.Get()
			a.ps.rev.Get()
			if left := a.listeningLeft(); a.pl.Playing() && !a.pl.Remote() && left > a.sleepRemaining() {
				return Tf("About %s to pause", a.currentTime().Add(left).Format("15:04"))
			}
			if a.sleep.waitingForEnd {
				return T("Track end")
			}
			return Tf("%s · %s", Tf("Timer ends at %s", deadline), T("After current track"))
		}).Style(s.FontSize(12), s.TextColor(darkPalette.muted))
	})
}

// 只读已确认的身份与诊断结果。主页刷新、切歌不能冒充账号刷新，更不能在悬停时登录。
func (a *app) accountHint(button ui.Element, lib *library, label string, beside ...ui.Element) {
	ui.TooltipBase(button, label, func(panel ui.Element) {
		if lib == nil {
			return
		}
		a.previewPanel(panel, beside...)
		panel.Style(s.Width(280), s.Gap(5))
		ui.Dynamic(func() {
			a.pageRev.Get()
			if a.libOf(lib.id) != lib {
				return
			}
			ui.Text(lib.name()).Style(s.FontSize(14), s.FontWeight(600), s.MaxLines(2))
			if acc := lib.account; acc != nil {
				if lib.id == local.ID {
					a.historyRows(lib, 1)
					return
				}
				hintLine(acc.Name)
			}
			status := T("No requests yet")
			switch {
			case lib.accountBusy:
				status = T("Checking…")
			case lib.needsSetup:
				status = T("Setup required")
			case lib.needsSignIn:
				status = T("Sign in required")
			case lib.accountFailed:
				status = T("Account check failed")
			case lib.health.last.category != "":
				status = T("Last request failed")
			case lib.account != nil || lib.signedOut():
				status = T("Not signed in")
				if lib.account != nil {
					status = T("Signed in")
				}
				if !lib.health.last.at.IsZero() {
					status = Tf("%s · %s", status, T("Connected"))
				}
			case lib.accountUnknown():
				status = T("Account status not checked")
			case !lib.health.last.at.IsZero():
				status = T("Source Available")
			}
			hintLine(status)
			if at := lib.health.accountAt; !at.IsZero() {
				hintLine(Tf("Last refresh: %s", at.Format("01-02 15:04")))
			}
			a.historyRows(lib, 1)
		})
	})
}

func (a *app) downloadHint(button ui.Element) {
	ui.TooltipBase(button, T("Downloads"), func(panel ui.Element) {
		a.previewPanel(panel)
		panel.Style(s.Width(270))
		expiry := ui.NewSignal(0)
		ui.Dynamic(func() {
			a.tasksRev.Get()
			expiry.Get()
			d := a.downloads.active
			if d == nil {
				ui.Text(T("Downloads")).Style(s.FontSize(14), s.FontWeight(600))
				status := a.downloadStatus()
				if status == "" {
					status = T("No active downloads")
				}
				hintLine(status)
				return
			}
			a.hintTrack(&d.track, false)
			fraction := a.downloadStatus()
			speed := "—"
			if at := a.downloads.attempt; at != nil && at.rate > 0 {
				// 传输停住后不会再有进度回调，旧读数只保留两秒。
				if left := at.rateAt.Add(2 * time.Second).Sub(a.currentTime()); left > 0 {
					scheduleIn(expiry, left)
					if at.rate >= 1<<20 {
						speed = fmt.Sprintf("%.1f MB/s", float64(at.rate)/(1<<20))
					} else {
						speed = fmt.Sprintf("%.1f KB/s", float64(at.rate)/1024)
					}
				}
			}
			hintLine(Tf("%s · %s", fraction, Tf("%s: %s", T("Transfer speed"), speed)))
			hintLine(Tf("%d more in queue", len(a.downloads.pending)))
		})
	})
}

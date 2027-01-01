package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

const qqSkillsURL = "https://y.qq.com/n/ryqq_v2/qqmusic_skills"

type qqCachedReport struct {
	report music.QQReport
	at     time.Time
}

// 两个入口共用已保存的报告。未落库的 Key、报告和请求只归当前页面所有。
type qqReportPage struct {
	lib              *library
	src              music.QQReportSource
	epoch            uint64
	period           string
	report           music.QQReport
	draft            *ui.Signal[string]
	pending          string
	issue            string
	skipped, confirm bool
	cancel           context.CancelFunc
}

func isQQFootprint(lib *library, id string) bool {
	return lib.id == "qqmusic" && (id == "listen" || strings.HasPrefix(id, "listen:"))
}

func (a *app) leaveQQReport() {
	if q := a.statsPage.qq; q != nil {
		q.stop()
		q.report = music.QQReport{}
		a.statsPage.qq = nil
	}
}

func (q *qqReportPage) stop() {
	if q.cancel != nil {
		q.cancel()
		q.cancel = nil
	}
	if q.draft != nil {
		q.draft.Set("")
		q.draft = nil
	}
	q.pending = ""
}

func (a *app) qqReportFor(lib *library, period string) *qqReportPage {
	if period != "week" && period != "month" {
		period = "today"
	}
	q := a.statsPage.qq
	if q != nil && q.lib == lib && q.epoch == lib.pageEpoch && q.period == period {
		return q
	}
	a.leaveQQReport()
	src, _ := lib.src.(music.QQReportSource)
	q = &qqReportPage{lib: lib, src: src, epoch: lib.pageEpoch, period: period}
	a.statsPage.qq = q
	cached := lib.qqReports[period]
	switch {
	case src == nil || !lib.src.Can("qqReportV1"):
		q.issue = "upgrade"
	case lib.qqReconfirm:
		q.edit("unconfirmed")
	case cached.report.Statistics != nil && time.Since(cached.at) < 5*time.Minute && src.QQReportCurrent(cached.report.Owner):
		q.report = cached.report
	default:
		a.requestQQReport(q)
	}
	return q
}

func (q *qqReportPage) edit(issue string) {
	q.stop()
	q.skipped, q.confirm, q.issue = false, false, issue
	q.draft = ui.NewSignal("")
}

func (q *qqReportPage) changed() {
	q.lib.qqReports = nil
	q.lib.qqReconfirm = true
	q.report = music.QQReport{}
	q.edit("changed")
}

func (a *app) currentQQReport(q *qqReportPage) bool {
	return !a.quitting && a.statsPage.qq == q && a.libraryCurrent(q.lib, q.epoch)
}

func (a *app) requestQQReport(q *qqReportPage) {
	if !a.currentQQReport(q) || q.cancel != nil {
		return
	}
	key := ""
	if q.draft != nil {
		key = strings.TrimSpace(q.draft.Peek())
		if !music.ValidQQReportKey(key) {
			q.issue = "format"
			bump(a.pageRev)
			return
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	q.cancel, q.issue = cancel, ""
	go func() {
		report := q.src.QQReport(ctx, q.period, key)
		a.post(func() {
			// 取消也可能晚于 JS 回包；提交和展示必须在主线程再次核对本次操作。
			if ctx.Err() != nil || !a.currentQQReport(q) {
				return
			}
			cancel()
			q.cancel = nil
			defer bump(a.pageRev)
			if report.Code == "changed" || report.Code == "" && !q.src.QQReportCurrent(report.Owner) {
				q.changed()
				return
			}
			if report.Code != "" {
				q.issue = report.Code
				if key == "" && (report.Code == "missing" || report.Code == "unconfirmed" || report.Code == "rejected" || report.Code == "store") {
					q.lib.qqReports = nil
					q.report = music.QQReport{}
					q.lib.qqReconfirm = report.Code == "rejected"
					q.edit(report.Code)
				}
				return
			}
			q.stop()
			q.report, q.pending = report, key
			a.saveQQReport(q)
		})
	}()
}

// 系统凭据的本地提交与离开事件串行，保存失败时只重试提交，不再验证。
func (a *app) saveQQReport(q *qqReportPage) {
	if !a.currentQQReport(q) || q.report.Statistics == nil {
		return
	}
	if q.pending != "" {
		if err := q.src.SaveQQReportKey(q.pending, q.report.Owner); err == music.ErrQQReportChanged {
			q.changed()
			return
		} else if err != nil {
			q.issue = "unsaved"
			return
		}
		q.pending, q.issue = "", ""
		q.lib.qqReports = nil
		q.lib.qqReconfirm = false
	}
	if q.lib.qqReports == nil {
		q.lib.qqReports = make(map[string]qqCachedReport)
	}
	q.lib.qqReports[q.period] = qqCachedReport{q.report, time.Now()}
}

func (a *app) removeQQReport(q *qqReportPage) {
	if !a.currentQQReport(q) || !q.confirm {
		return
	}
	defer bump(a.pageRev)
	if q.src.RemoveQQReportKey() != nil {
		q.issue = "remove"
		return
	}
	q.lib.qqReports = nil
	q.lib.qqReconfirm = false
	q.report = music.QQReport{}
	q.stop()
	q.confirm, q.issue = false, ""
	q.skipped = true
}

func (a *app) qqFootprint(lib *library, id string) {
	period := "today"
	switch id {
	case "listen:w":
		period = "week"
	case "listen:m":
		period = "month"
	case "listen":
		// 从统计页打开足迹时沿用刚确认的周期，明确的日/周/月链接仍按原意打开。
		if selected := statisticsPeriodName(a.statsPage.platformPeriod); lib.qqReports[selected].report.Footprint != nil {
			period = selected
		}
	}
	q := a.qqReportFor(lib, period)
	page := q.report.Footprint
	if page == nil {
		page = &music.Browse{}
	}
	a.browseRows(page, id, func() {
		ui.Column().Style(style.Gap(16), style.Padding(0, 0, 16, 0)).Children(func() {
			toolPageTitle(T("Listening Footprint"))
			a.qqReportControls(q)
		})
	})
}

func qqReportProblem(code string) string {
	switch code {
	case "missing", "":
		return ""
	case "unconfirmed", "changed":
		return T("Paste your Key again to confirm this account on this device.")
	case "format":
		return T("Enter the full personal Key starting with qmk-.")
	case "rejected":
		return T("QQ Music rejected this Key. Check it or get a new one.")
	case "limited":
		return T("Too many requests. Try again later.")
	case "network":
		return T("Could not reach QQ Music. Check your connection and retry.")
	case "business":
		return T("QQ Music could not provide this report. Try again later.")
	case "store":
		return T("The system credential store is unavailable.")
	case "remove":
		return T("Could not remove the local Key. Please retry.")
	case "unsaved":
		return T("Not saved. This report is available only until you leave this page.")
	default:
		return T("Invalid report response. Please retry.")
	}
}

func (a *app) qqReportControls(q *qqReportPage) {
	note := func(text string) {
		ui.Text(text).Style(style.FontSize(13), style.TextColor(a.pal.muted), style.LineHeight(1.45))
	}
	row := func(body func()) {
		ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(10)).Children(body)
	}
	refresh := func() { bump(a.pageRev) }
	switch {
	case q.issue == "upgrade":
		a.statsCard("qq-update", func() {
			note(T("Update the QQ Music plugin to connect your listening report."))
			actionButton(T("Plugins")).OnClick(func() { a.openPluginDetails(q.lib) })
		})
	case q.skipped:
		actionButton(T("Connect QQ Music report")).Style(style.AlignSelf(style.Start)).OnClick(func() { q.edit(""); refresh() })
	case q.draft != nil:
		a.statsCard("qq-setup", func() {
			a.statsCardTitle(T("QQ Music listening report"), T("All devices"))
			note(T("The report belongs to the Key’s account. Requests go directly to Tencent. Your Key stays in this device’s system credential store."))
			row(func() {
				actionButton(T("Get a personal Key from QQ Music")).OnClick(func() { ui.Current().OpenURL(qqSkillsURL) })
				note(T("Sign in on the website, copy your personal Key, then paste it here."))
			})
			busy := q.cancel != nil
			draft := q.draft
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.TextInput(draft).Password(true).Placeholder(T("Paste your personal Key here")).Key(draft).
					Label(T("QQ Music API Key")).Disabled(busy).Style(style.Grow(1), style.MinWidth(0), style.FontSize(14))
				actionButton(T("Paste")).Disabled(busy).OnClick(func() { draft.Set(strings.TrimSpace(ui.Current().Clipboard().Text())) })
			})
			if message := qqReportProblem(q.issue); message != "" {
				note(message)
			}
			row(func() {
				primaryButton(T("Verify and save")).Disabled(busy).OnClick(func() { a.requestQQReport(q); refresh() })
				if busy {
					ui.Spinner().Label(T("Verifying Key"))
				}
				actionButton(T("Maybe later")).OnClick(func() {
					q.stop()
					q.skipped = q.report.Statistics == nil
					q.issue = ""
					refresh()
				})
			})
		})
	case q.pending != "":
		a.statsCard("qq-unsaved", func() {
			note(T("All devices"))
			note(qqReportProblem(q.issue))
			actionButton(T("Retry saving")).Style(style.AlignSelf(style.Start)).OnClick(func() { a.saveQQReport(q); refresh() })
		})
	case q.confirm:
		a.statsCard("qq-remove", func() {
			note(T("Remove the Key and cached reports from this device? This will not revoke the Key at Tencent or sign you out."))
			if q.issue != "" {
				note(qqReportProblem(q.issue))
			}
			row(func() {
				primaryButton(T("Confirm removal")).OnClick(func() { a.removeQQReport(q) })
				actionButton(T("Cancel")).OnClick(func() { q.confirm = false; q.issue = ""; refresh() })
			})
		})
	case q.cancel != nil:
		a.statsLoadingPanel()
	case q.issue != "":
		a.statsErrorPanel(qqReportProblem(q.issue), func() { a.requestQQReport(q); refresh() })
	default:
		row(func() {
			note(T("All devices") + " · " + T("Report for the Key’s account"))
			actionButton(T("Replace Key")).OnClick(func() { q.edit(""); refresh() })
			actionButton(T("Remove Key")).OnClick(func() { q.confirm = true; refresh() })
		})
	}
}

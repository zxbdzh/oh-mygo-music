package app

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

type fakeQQReport struct {
	*fakeSource
	saved, failure            string
	failWrite                 bool
	requests, writes, removes int
}

func (s *fakeQQReport) QQReport(_ context.Context, period, key string) music.QQReport {
	if key == "" && s.saved == "" {
		return music.QQReport{Code: "missing"}
	}
	s.requests++
	if s.failure != "" {
		return music.QQReport{Code: s.failure}
	}
	ms, peak, plays := int64(3600000), int64(21), int64(3)
	stats := &music.Statistics{
		Schema: 1, Period: period, Periods: []string{"today", "week", "month"},
		TotalMs: &ms, PeakHour: &peak, TopSongs: []music.StatisticsItem{{ID: "1", Name: "海边散步", Plays: &plays}},
	}
	page := &music.Browse{Sections: []music.Section{
		{Filters: []music.Link{{Title: "今日", Page: "listen:d", Active: period == "today"}, {Title: "本周", Page: "listen:w", Active: period == "week"}, {Title: "本月", Page: "listen:m", Active: period == "month"}}},
		{Stats: []music.Stat{{Label: "今日收听", Value: "1 小时", Hint: "活跃时段 21 点"}}},
		{Title: "今日常听歌曲", Tracks: []music.Track{{Source: "qqmusic", ID: "1", Name: "海边散步"}}},
	}}
	return music.QQReport{Owner: "guest", Statistics: stats, Footprint: page}
}

func (s *fakeQQReport) QQReportCurrent(owner string) bool { return owner == "guest" }

func (s *fakeQQReport) SaveQQReportKey(key, owner string) error {
	s.writes++
	if s.failWrite {
		return errors.New("unavailable")
	}
	s.saved = key
	return nil
}

func (s *fakeQQReport) RemoveQQReportKey() error {
	s.removes++
	s.saved = ""
	return nil
}

func qqTestApp(t *testing.T, browse bool) (*app, *fakeQQReport, chan func()) {
	t.Helper()
	withPlayStatsFile(t)
	a := newTestApp()
	src := &fakeQQReport{fakeSource: newFakeSource("qqmusic")}
	src.info.Name = "QQ 音乐"
	src.info.Navigation = []music.NavItem{{Title: "听歌足迹", Page: "listen"}}
	src.caps = map[string]bool{"qqReportV1": true, "statistics": true, "browse": true}
	lib := newLibrary(src)
	lib.started = true
	a.libs = append(a.libs, lib)
	a.allLibs = append(a.allLibs, lib)
	a.library = lib
	a.route = route{page: pagePlayStats, src: lib.id}
	a.statsPage.selectedTab = lib.id
	if browse {
		a.route = route{page: pageBrowse, src: lib.id, id: "listen"}
	}
	return a, src, posts(a)
}

func qqClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(T(label)); err != nil {
		t.Fatal(err)
	}
	settled(tt)
}

// 两个入口都只在主动粘贴后使用候选值，一次验证的结果在另一入口直接复用。
func TestQQReportEntryPoints(t *testing.T) {
	for _, browse := range []bool{false, true} {
		a, src, posted := qqTestApp(t, browse)
		tt := ui.NewTester(a.view, 1100, 900)
		tt.SetClipboard("qmk-fixture")
		settled(tt)
		runPost(t, posted)
		settled(tt)
		q := a.statsPage.qq
		if q == nil || q.draft == nil || q.draft.Peek() != "" {
			t.Fatal("unexpected initial draft")
		}
		qqClick(t, tt, "Verify and save")
		if q.issue != "format" || q.cancel != nil {
			t.Fatal("invalid input reached plugin")
		}
		if browse {
			qqClick(t, tt, "QQ Music API Key")
			tt.Key(ui.Cmd, ui.KeyV)
			settled(tt)
		} else {
			qqClick(t, tt, "Paste")
		}
		field, ok := tt.AccessNamed(T("QQ Music API Key"))
		if !ok || !field.Password || strings.Contains(field.Value, "qmk-fixture") || q.draft.Peek() != "qmk-fixture" {
			t.Fatal("paste or masking failed")
		}
		qqClick(t, tt, "Verify and save")
		runPost(t, posted)
		settled(tt)
		if q.draft != nil || src.saved != "qmk-fixture" || src.writes != 1 || q.report.Statistics == nil {
			t.Fatal("verification did not commit")
		}
		if browse {
			a.show(route{page: pagePlayStats, src: "qqmusic"})
		} else {
			a.show(route{page: pageBrowse, src: "qqmusic", id: "listen"})
		}
		settled(tt)
		if next := a.statsPage.qq; next == nil || next.cancel != nil || next.report.Footprint == nil || next.report.Statistics == nil || src.requests != 1 {
			t.Fatal("second view did not reuse the verified response")
		}
	}
}

// 更换失败保留旧值，保存失败仅重试写入，确认移除才清除两个入口的缓存。
func TestQQReportReplaceRetryRemove(t *testing.T) {
	a, src, posted := qqTestApp(t, false)
	src.saved = "qmk-old"
	tt := ui.NewTester(a.view, 1100, 900)
	settled(tt)
	runPost(t, posted)
	settled(tt)
	q := a.statsPage.qq
	qqClick(t, tt, "Replace Key")
	if q.draft.Peek() != "" {
		t.Fatal("replacement exposed the old key")
	}
	q.draft.Set("qmk-next")
	for _, code := range []string{"rejected", "network", "limited", "malformed"} {
		src.failure = code
		qqClick(t, tt, "Verify and save")
		runPost(t, posted)
		settled(tt)
		if src.saved != "qmk-old" || src.writes != 0 || q.draft.Peek() != "qmk-next" || q.issue != code {
			t.Fatal("failed replacement changed the credential or lost the draft")
		}
	}
	src.failure, src.failWrite = "", true
	qqClick(t, tt, "Verify and save")
	runPost(t, posted)
	settled(tt)
	if q.issue != "unsaved" || q.report.Statistics == nil || src.saved != "qmk-old" {
		t.Fatal("lost temporary report or previous key")
	}
	requests := src.requests
	src.failWrite = false
	qqClick(t, tt, "Retry saving")
	if src.requests != requests || src.saved != "qmk-next" || q.pending != "" {
		t.Fatal("saving repeated the request")
	}
	qqClick(t, tt, "Remove Key")
	qqClick(t, tt, "Cancel")
	if src.removes != 0 || len(a.library.qqReports) == 0 {
		t.Fatal("removed before confirmation")
	}
	qqClick(t, tt, "Remove Key")
	qqClick(t, tt, "Confirm removal")
	if src.removes != 1 || src.saved != "" || len(a.library.qqReports) != 0 || q.report.Statistics != nil {
		t.Fatal("removal left data behind")
	}
}

// 即使验证结果已排进 UI 队列，稍后再说、换页、换 Tab、关闭和换号仍可阻止写入。
func TestQQReportLateResult(t *testing.T) {
	for _, action := range []string{"skip", "page", "tab", "close", "account"} {
		t.Run(action, func(t *testing.T) {
			a, src, posted := qqTestApp(t, false)
			tt := ui.NewTester(a.view, 1100, 900)
			settled(tt)
			runPost(t, posted)
			settled(tt)
			q := a.statsPage.qq
			draft := q.draft
			draft.Set("qmk-late")
			var late func()
			a.postFn = func(fn func()) { posted <- func() { late = fn } }
			qqClick(t, tt, "Verify and save")
			// 先让验证完成但不处理回调，避免与换号后首页的回调竞争。
			runPost(t, posted)
			switch action {
			case "skip":
				qqClick(t, tt, "Maybe later")
			case "page":
				a.show(route{page: pageBrowse, src: "qqmusic", id: "listen"})
			case "tab":
				a.setStatisticsTab(local.ID)
			case "close":
				a.leaveQQReport()
			case "account":
				a.library.account = &music.Account{ID: "42"}
				a.afterAccount(a.library)
			}
			late()
			if draft.Peek() != "" || src.writes != 0 || q.report.Statistics != nil || len(a.library.qqReports) > 0 {
				t.Fatal("late response restored private data")
			}
		})
	}
}

// 临时报告不能进入共享缓存，退出账号后也不能再使用原确认。
func TestQQReportTemporaryAndAccount(t *testing.T) {
	a, src, posted := qqTestApp(t, false)
	q := a.qqReportFor(a.library, "today")
	runPost(t, posted)
	src.failWrite = true
	q.draft.Set("qmk-temporary")
	a.requestQQReport(q)
	runPost(t, posted)
	if q.pending == "" || q.report.Footprint == nil || len(a.library.qqReports) != 0 {
		t.Fatal("temporary report was lost or cached")
	}
	a.setStatisticsTab(local.ID)
	if q.pending != "" || q.report.Footprint != nil {
		t.Fatal("temporary report survived tab change")
	}
	src.saved, src.failWrite = "qmk-saved", false
	a.setStatisticsTab("qqmusic")
	runPost(t, posted)
	q = a.statsPage.qq
	if q.draft != nil || q.report.Statistics == nil || len(a.library.qqReports) != 1 {
		t.Fatal("saved configuration should open the report directly")
	}
	a.library.account = &music.Account{ID: "123"}
	a.signOut(a.library)
	next := a.qqReportFor(a.library, "today")
	if q.report.Statistics != nil || len(a.library.qqReports) != 0 || next.cancel != nil || next.draft == nil || next.draft.Peek() != "" {
		t.Fatal("sign-out reused the previous account's report")
	}
}

// 不支持新契约时不能回落到旧插件的自动请求。
func TestQQReportUpgrade(t *testing.T) {
	a, src, _ := qqTestApp(t, false)
	delete(src.caps, "qqReportV1")
	src.saved = "qmk-legacy"
	q := a.qqReportFor(a.library, "today")
	if q.issue != "upgrade" || q.cancel != nil || src.requests != 0 {
		t.Fatal("legacy plugin was called")
	}
}

// MM_FRAMES 只使用模拟凭据和报告，生成中文正常窗口及窄窗的引导和已配置页面。
func TestQQReportFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip("set MM_FRAMES for visual acceptance")
	}
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(prev)
	for _, size := range []struct {
		name string
		w, h float32
	}{{"normal", 1180, 820}, {"narrow", 880, 580}} {
		for _, browse := range []bool{false, true} {
			a, _, posted := qqTestApp(t, browse)
			name := "qq-stats-" + size.name
			if browse {
				name = "qq-footprint-" + size.name
			}
			tt := ui.NewTester(a.view, size.w, size.h)
			settled(tt)
			runPost(t, posted)
			settled(tt)
			saveFrame(t, dir, name+"-setup.png", tt.Image())
			q := a.statsPage.qq
			q.draft.Set("qmk-screenshot-fixture")
			a.requestQQReport(q)
			runPost(t, posted)
			settled(tt)
			saveFrame(t, dir, name+"-report.png", tt.Image())
		}
	}
}

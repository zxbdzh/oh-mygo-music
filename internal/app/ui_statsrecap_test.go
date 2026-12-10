package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
)

// 回顾页的额外事实都对全量记录算：连续天数、周期前听过的歌、凌晨最晚一次。
func TestBuildStatsRecap(t *testing.T) {
	day := time.Date(2026, 12, 8, 0, 0, 0, 0, time.Local)
	all := []playStatsEvent{
		{At: day.Add(9 * time.Hour), Source: "s", TrackID: "1", Title: "Old"},
		{At: day.Add(23 * time.Hour), Source: "s", TrackID: "2", Title: "Night", Artists: []string{"A"}},
		{At: day.AddDate(0, 0, 1).Add(2 * time.Hour), Source: "s", TrackID: "3", Title: "Late", Artists: []string{"B"}},
		{At: day.AddDate(0, 0, 2).Add(10 * time.Hour), Source: "s", TrackID: "1", Title: "Old"},
	}
	from := day.AddDate(0, 0, 1)
	to := day.AddDate(0, 0, 3)
	recap := buildStatsRecap(all, from, to)
	if recap.Sum.Plays != 2 {
		t.Fatalf("plays %d", recap.Sum.Plays)
	}
	if recap.LongestStreak != 2 {
		t.Errorf("streak %d", recap.LongestStreak)
	}
	// 周期内只有 track 3 是新的，track 1 周期前听过。
	if recap.FirstTime != 1 {
		t.Errorf("first time %d", recap.FirstTime)
	}
	if recap.LatestNight == nil || recap.LatestNight.Title != "Late" {
		t.Fatalf("latest night %+v", recap.LatestNight)
	}
}

// 回顾页能打开、显示数据，并回到统计页。
func TestStatsRecapPage(t *testing.T) {
	a := withPlayStatsEvents(t)
	a.statsPage.period = playStatsYear
	a.openStatsRecap(playStatsYear)
	if a.route.page != pageStatsRecap {
		t.Fatalf("page %d", a.route.page)
	}
	tt := ui.NewTester(a.view, 1000, 1000)
	settled(tt)
	tt.Image()
	a.back()
	if a.route.page != pagePlayStats {
		t.Fatalf("back went to %d", a.route.page)
	}
}

// With MM_FRAMES set, saves the recap page.
func TestStatsRecapFrame(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip("set MM_FRAMES for visual acceptance")
	}
	a := withPlayStatsEvents(t)
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(previous)
	a.statsPage.period = playStatsYear
	a.openStatsRecap(playStatsYear)
	tt := ui.NewTester(a.view, 1000, 1100)
	settled(tt)
	saveFrame(t, dir, "stats-recap.png", tt.Image())
}

// 统计页也能直接出分享图，不必先进回顾页。
func TestShareFromStatsPage(t *testing.T) {
	a := withPlayStatsEvents(t)
	a.statsPage.loaded = false
	tt := ui.NewTester(a.view, 1000, 800)
	settled(tt)
	path := filepath.Join(t.TempDir(), "stats.png")
	old := saveCardAs
	saveCardAs = func(*app, string, string) (string, error) { return path, nil }
	defer func() { saveCardAs = old }()
	a.shareLocalStatistics()
	if a.toast != T("Share card saved") {
		t.Fatalf("toast %q", a.toast)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		if data, err := os.ReadFile(path); err == nil {
			_ = os.WriteFile(filepath.Join(dir, "stats-card-share.png"), data, 0o644)
		}
	}
}

// 回顾页能生成分享图并保存到用户选的位置。
func TestSaveStatsShareCard(t *testing.T) {
	a := withPlayStatsEvents(t)
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(previous)
	a.statsPage.period = playStatsYear
	a.openStatsRecap(playStatsYear)
	path := filepath.Join(t.TempDir(), "recap.png")
	old := saveCardAs
	saveCardAs = func(*app, string, string) (string, error) { return path, nil }
	defer func() { saveCardAs = old }()
	a.saveStatsShareCard(a.statsRecap.period, a.statsRecap.data)
	if a.toast != T("Share card saved") {
		t.Fatalf("toast %q", a.toast)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		if data, err := os.ReadFile(path); err == nil {
			_ = os.WriteFile(filepath.Join(dir, "stats-card-share.png"), data, 0o644)
		}
	}
}

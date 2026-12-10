package app

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// 周期边界按本机日期切：周一是一周的开始，跨月、跨年都落在正确区间。
func TestPlayStatsRange(t *testing.T) {
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.Local) // 周四
	cases := []struct {
		period playStatsPeriod
		from   time.Time
	}{
		{playStatsToday, time.Date(2026, 12, 10, 0, 0, 0, 0, time.Local)},
		{playStatsWeek, time.Date(2026, 12, 7, 0, 0, 0, 0, time.Local)},
		{playStatsMonth, time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)},
		{playStatsYear, time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local)},
	}
	for _, c := range cases {
		from, to := playStatsRange(c.period, now)
		if !from.Equal(c.from) {
			t.Errorf("period %d starts %s, want %s", c.period, from, c.from)
		}
		if !to.After(from) {
			t.Errorf("period %d ends %s before it starts", c.period, to)
		}
	}
	from, to := playStatsRange(playStatsAll, now)
	if !from.IsZero() || !to.IsZero() {
		t.Errorf("all should be unbounded, got %s..%s", from, to)
	}
}

// 周期过滤用左闭右开区间：当晚 23:59 算今天，次日 00:00 不算。
func TestFilterPlayStats(t *testing.T) {
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.Local)
	events := []playStatsEvent{
		{At: day.Add(23*time.Hour + 59*time.Minute), Title: "in"},
		{At: day.Add(24 * time.Hour), Title: "out"},
		{At: day.Add(-time.Minute), Title: "before"},
	}
	got := filterPlayStats(events, day, day.AddDate(0, 0, 1))
	if len(got) != 1 || got[0].Title != "in" {
		t.Fatalf("filtered %+v", got)
	}
}

func withPlayStatsEvents(t *testing.T) *app {
	t.Helper()
	withPlayStatsFile(t)
	now := time.Now()
	for i, title := range []string{"A", "B", "A"} {
		ev := playStatsEvent{
			At: now.Add(-time.Duration(i) * 3 * time.Hour), Source: "fake",
			TrackID: title, Title: title, Artists: []string{"X", "Y"}, Heard: 90_000,
		}
		if err := appendPlayStats(ev); err != nil {
			t.Fatal(err)
		}
	}
	a := newTestApp()
	a.route = route{page: pagePlayStats}
	return a
}

// 统计页画出记录；没有记录时显示空状态而不是空白。
func TestPlayStatsPage(t *testing.T) {
	a := withPlayStatsEvents(t)
	tt := ui.NewTester(a.view, 1000, 800)
	settled(tt)
	tt.Image()

	// 切到“今年”后页面改用年度范围重算。
	if err := tt.Click(T("This year")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.statsPage.period != playStatsYear {
		t.Fatalf("period %d", a.statsPage.period)
	}

	withPlayStatsFile(t)
	a.statsPage.loaded = false
	tt = ui.NewTester(a.view, 1000, 800)
	settled(tt)
	tt.Image()
}

// With MM_FRAMES set, saves the stats page.
func TestPlayStatsPageFrame(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip("set MM_FRAMES for visual acceptance")
	}
	a := withPlayStatsEvents(t)
	tt := ui.NewTester(a.view, 1000, 1400)
	settled(tt)
	saveFrame(t, dir, "listening-stats-page.png", tt.Image())
	if err := tt.Click(T("This year")); err == nil {
		settled(tt)
		saveFrame(t, dir, "listening-stats-year.png", tt.Image())
	}
}

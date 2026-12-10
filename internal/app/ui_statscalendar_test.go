package app

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
)

// 移过闰日、空日和年外空格时，标题应跟随实际命中；离开后不能留下旧读数。
func TestStatsCalendarHover(t *testing.T) {
	a := newTestApp()
	tt := ui.NewTester(func(c *ui.Context) {
		a.statsCalendarCard(c, []playStatsDay{{Date: "2020-02-29", Ms: 15000}}, 2020)
	}, 920, 360)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	r, ok := tt.Find(T("Daily duration"))
	if !ok {
		t.Fatal("calendar grid missing")
	}
	// 2020 年共 53 列，元旦为周三，闰日位于第九列周六。
	size, left := calendarGeometry(r, 53)
	step, mid := size+statsDayGap, size/2
	leap := Tf("%s · %s", "2020-02-29", T("Less than a minute"))
	for _, probe := range []struct {
		x, y float32
		want string
	}{
		{8*step + mid, 5*step + mid, leap},
		{8*step + mid, 6*step + mid, Tf("%s · %s", "2020-03-01", Tf("%d min", 0))},
		{8*step + size + statsDayGap/2, 6*step + mid, "2020"}, // 列间隙
		{mid, mid, "2020"},                    // 年初补位
		{52*step + mid, 6*step + mid, "2020"}, // 年尾补位
		{8*step + mid, 5*step + mid, leap},
		{-5, -5, "2020"},
	} {
		tt.Move(r.X+left+probe.x, r.Y+probe.y)
		if _, found := tt.Find(probe.want); !found {
			t.Fatalf("pointer at %.1f, %.1f: want %q; got %v", probe.x, probe.y, probe.want, tt.Texts())
		}
	}
}

// 用当前年的真实汇总选出一个有记录的日期，保存年度页悬停时的中文读数。
func TestStatsCalendarHoverFrame(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip("set MM_FRAMES for visual acceptance")
	}
	a := listeningStatsFrameApp(t)
	a.statsPage.period = playStatsYear
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(previous)
	tt := ui.NewTester(a.view, 1280, 1060)
	settled(tt)
	grid, ok := tt.Find(T("Daily duration"))
	if !ok || len(a.statsPage.events) == 0 {
		t.Fatal("calendar or listening record missing")
	}
	day := a.statsPage.events[0].At.In(time.Local)
	jan := time.Date(day.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
	offset := (int(jan.Weekday()) + 6) % 7
	i := offset + day.YearDay() - 1
	columns := (offset + jan.AddDate(1, 0, -1).YearDay() + 6) / 7
	size, left := calendarGeometry(grid, columns)
	tt.Move(grid.X+left+float32(i/7)*(size+statsDayGap)+size/2, grid.Y+float32(i%7)*(size+statsDayGap)+size/2)
	if !tt.HasText(day.Format(time.DateOnly)) {
		t.Fatal("hovered date missing from calendar header")
	}
	saveFrame(t, dir, "listening-stats-calendar-hover.png", tt.Image())
}

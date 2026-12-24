package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 午夜前后只差几分钟也属于两个自然日，缺失的时间不能算作「更早」。
func TestRecentCalendarDays(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 3, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	for day, at := range []time.Time{{}, now.UTC(), now.Add(-5 * time.Minute), now.Add(-25 * time.Hour)} {
		if got := recentDay(at, now); got != day {
			t.Fatalf("%v grouped as %d, want %d", at, got, day)
		}
	}
}

// 读盘回来后，按日期和歌名同时筛选只播放交集，回到「全部」仍能播放没有时间的音源记录。
func TestRecentDateAndQuery(t *testing.T) {
	withPlayStatsFile(t)
	a := newTestApp()
	without(a, "isLiked")
	ch := posts(a)
	a.recent = []music.Track{song("p", "Ocean Radio")}
	for _, tr := range []music.Track{song("1", "Ocean Song"), song("2", "Forest")} {
		if err := appendPlayStats(playStatsEvent{Source: a.id, TrackID: tr.ID, Title: tr.Name, At: time.Unix(100, 0), Heard: 1000}); err != nil {
			t.Fatal(err)
		}
	}
	a.loadListeningHistory()
	runPost(t, ch)
	a.route = route{page: pageRecent, src: a.id}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickShortcut(t, tt, T("Today"))
	settled(tt)
	if tt.HasText("Ocean Radio") || tt.HasText("Ocean Song") {
		t.Fatal("empty day leaked another date or a remote track")
	}
	clickShortcut(t, tt, T("Earlier"))
	settled(tt)
	a.pl.Cue([]music.Track{song("current", "Now"), song("tail", "Next")})
	settled(tt)
	clickShortcut(t, tt, "Forest")
	if q := a.pl.Queue(); len(q) != 3 || a.pl.Current().ID != "2" || q[2].ID != "tail" {
		t.Fatalf("date-only pick replaced the original queue: %+v", q)
	}
	settled(tt)
	clickShortcut(t, tt, T("Search Songs"))
	settled(tt)
	tt.Type("ocean")
	settled(tt)
	clickShortcut(t, tt, T("Shuffle"))
	if q := a.pl.Queue(); len(q) != 1 || q[0].ID != "1" {
		t.Fatalf("date and search played %+v", q)
	}
	settled(tt)
	clickShortcut(t, tt, T("All"))
	settled(tt)
	clickShortcut(t, tt, "Ocean Radio")
	if a.pl.Current().ID != "p" || len(a.pl.Queue()) != 2 {
		t.Fatalf("wrong history after resetting the date: %+v", a.pl.Queue())
	}
	a.clearPlayStats()
	if len(a.recentAt) != 0 || len(a.recentTracks) != 0 {
		t.Fatal("cleared history left timestamps behind")
	}
}

// 桌面显示上次播放时间，小窗要给日期、查找和多选留足空间。
func TestRecentDateFrames(t *testing.T) {
	dir := framesDir(t)
	lang := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(lang) })
	for _, width := range []int{1243, 880, 760} {
		i18n.SetLanguage(i18n.Chinese)
		if width == 760 {
			i18n.SetLanguage(lang)
		}
		a := newTestApp()
		a.route = route{page: pageRecent, src: a.id}
		a.recentTracks = framesTracks(a)
		a.recentAt = map[trackKey]time.Time{}
		now := time.Now()
		for i, tr := range a.recentTracks[:7] {
			a.recentAt[trackKey{tr.Source, tr.ID}] = now.Add(-time.Duration(i*i) * time.Hour)
		}
		tt := ui.NewTester(a.view, float32(width), 580)
		if width > 1000 {
			tt.Resize(float32(width), 790)
		}
		tt.SetDark(width == 880)
		settled(tt)
		if width == 760 {
			clickShortcut(t, tt, T("Search Songs"))
			settled(tt)
		}
		saveFrame(t, dir, fmt.Sprintf("history-%d.png", width), tt.Image())
	}
}

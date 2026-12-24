package app

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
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

// 旧记录没有编号且倒序写入时，仍按标题去重并找出周期内最早听到的新歌。
func TestStatsRecapLegacyFirstListen(t *testing.T) {
	day := time.Date(2026, 12, 8, 0, 0, 0, 0, time.Local)
	events := []playStatsEvent{
		{At: day.Add(3 * time.Hour), Source: "s", Title: "New"},
		{At: day.Add(2 * time.Hour), Source: "s", Title: "Later"},
		{At: day.Add(time.Hour), Source: "s", Title: "New"},
		{At: day, Source: "s", Title: "Old"},
		{At: day.Add(-time.Hour), Source: "s", Title: "Old"},
	}
	recap := buildStatsRecap(events, day, day.AddDate(0, 0, 1))
	if recap.FirstTime != 2 || recap.FirstTrack == nil || recap.FirstTrack.Title != "New" || !recap.FirstTrack.At.Equal(events[2].At) {
		t.Fatalf("未按歌名识别首次收听 %+v", recap)
	}
}

// 回顾重播按次数榜首的原音源插播，不能错播同名的时长榜首或丢掉后续待播。
func TestStatsRecapReplay(t *testing.T) {
	a := newTestApp()
	addFake(a, newFakeSource("second"))
	a.pl.Cue([]music.Track{song("now", "Now"), song("next", "Next")})
	day := time.Date(2026, 11, 1, 9, 0, 0, 0, time.Local)
	first := playStatsEvent{At: day, Source: a.id, TrackID: "1", Title: "Rain", Heard: 300_000}
	best := playStatsEvent{At: day.Add(time.Hour), Source: "second", TrackID: "1", Title: "Rain", Heard: 20_000}
	a.statsRecap = statsRecapState{data: buildStatsRecap([]playStatsEvent{first, best, best}, time.Time{}, time.Time{}), chapterDelay: map[string]time.Duration{}}
	a.route = route{page: pageStatsRecap, src: a.id}
	tt := ui.NewTester(a.view, 1243, 790)
	settled(tt)
	if err := tt.Focus(Tf("Play %s", best.Title)); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if tr, q := a.pl.Current(), a.pl.Queue(); tr == nil || tr.Source != best.Source || tr.ID != best.TrackID || len(q) != 3 || q[2].ID != "next" {
		t.Fatalf("wrong replay or queue: %+v, %+v", tr, q)
	}
	settled(tt)
	clickShortcut(t, tt, Tf("%s · %s", T("First Time"), first.Title))
	if tr := a.pl.Current(); tr == nil || tr.Source != first.Source || tr.ID != first.TrackID {
		t.Fatalf("wrong first listen: %+v", tr)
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

// 未滚到的章节不会提前入场；减少动态效果时读到的结尾在滚回后仍可直接操作。
func TestStatsRecapChapterScroll(t *testing.T) {
	a := withPlayStatsEvents(t)
	a.openStatsRecap(playStatsAll)
	tt := ui.NewTester(a.view, 1000, 640)
	settled(tt)
	if _, ok := a.statsRecap.chapterDelay["cover"]; !ok {
		t.Fatal("cover did not enter the viewport")
	}
	if _, ok := a.statsRecap.chapterDelay["share"]; ok {
		t.Fatal("offscreen ending entered before scrolling")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Scroll(ui.Point{X: 800, Y: 350}, 0, 20000)
	settled(tt)
	delay, read := a.statsRecap.chapterDelay["share"]
	if !read {
		t.Fatal("scrolling with reduced motion did not mark the ending as read")
	}
	tt.Scroll(ui.Point{X: 800, Y: 350}, 0, -20000)
	settled(tt)
	tt.SetPreferences(ui.Preferences{})
	if _, read := a.statsRecap.chapterDelay["share"]; !read {
		t.Fatal("scrolling out of view reset the ending")
	}
	tt.Scroll(ui.Point{X: 800, Y: 350}, 0, 20000)
	settled(tt)
	if got := a.statsRecap.chapterDelay["share"]; got != delay {
		t.Fatalf("replayed ending: first delay %v, return delay %v", delay, got)
	}
	var copied string
	old := copyText
	copyText = func(s string) error { copied = s; return nil }
	defer func() { copyText = old }()
	if err := tt.Click(T("Copy Share Text")); err != nil {
		t.Fatal(err)
	}
	if copied != a.statsShareText(playStatsAll, a.statsRecap.data) {
		t.Fatalf("unexpected share text: %q", copied)
	}
}

// recapFrameApp 打开中文的年度回顾；记录来自截图共用的 fixture。
func recapFrameApp(t *testing.T) *app {
	t.Helper()
	a := listeningStatsFrameApp(t)
	addFake(a, newFakeSource(local.ID))
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	a.statsPage.period = playStatsYear
	a.openStatsRecap(playStatsYear)
	return a
}

// With MM_FRAMES set, saves the recap story's cover and first screens.
func TestStatsRecapFrame(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip("set MM_FRAMES for visual acceptance")
	}
	a := recapFrameApp(t)
	// 回顾页现在跟随系统外观，原有深色截图显式固定深色，避免测试默认值改变画面。
	tt := ui.NewTesterWith(a.view, 1000, 1500, ui.TesterOptions{Dark: true})
	settled(tt)
	saveFrame(t, dir, "stats-recap.png", tt.Image())
}

// With MM_FRAMES set, saves the end of the dark story: lists, memories and the buttons.
func TestStatsRecapEndFrame(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip("set MM_FRAMES for visual acceptance")
	}
	a := recapFrameApp(t)
	tt := ui.NewTesterWith(a.view, 1000, 1500, ui.TesterOptions{Dark: true})
	settled(tt)
	// 容器会把 MaxFloat32 夹到最大偏移，这就是故事的最后一屏。
	a.pageScroll.ScrollTo(0, math.MaxFloat32)
	settled(tt)
	saveFrame(t, dir, "stats-recap-end.png", tt.Image())
}

// With MM_FRAMES set, saves the light story's cover and first screens.
func TestStatsRecapLightFrame(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip("set MM_FRAMES for visual acceptance")
	}
	a := recapFrameApp(t)
	tt := ui.NewTesterWith(a.view, 1000, 1500, ui.TesterOptions{Dark: false})
	settled(tt)
	saveFrame(t, dir, "stats-recap-light.png", tt.Image())
	for _, size := range [][2]float32{{1243, 790}, {880, 580}} {
		tt.Resize(size[0], size[1])
		settled(tt)
		saveFrame(t, dir, "recap-"+strconv.Itoa(int(size[0]))+".png", tt.Image())
	}
}

// With MM_FRAMES set, saves the light story's ending, including the clock and actions.
func TestStatsRecapLightEndFrame(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip("set MM_FRAMES for visual acceptance")
	}
	a := recapFrameApp(t)
	tt := ui.NewTesterWith(a.view, 1000, 1500, ui.TesterOptions{Dark: false})
	settled(tt)
	// 容器会把 MaxFloat32 夹到最大偏移，这就是故事的最后一屏。
	a.pageScroll.ScrollTo(0, math.MaxFloat32)
	settled(tt)
	saveFrame(t, dir, "stats-recap-light-end.png", tt.Image())
}

// With MM_FRAMES set, saves the recap in a narrow window with the sidebar.
func TestStatsRecapNarrowFrame(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip("set MM_FRAMES for visual acceptance")
	}
	a := recapFrameApp(t)
	tt := ui.NewTesterWith(a.view, 800, 1400, ui.TesterOptions{Dark: true})
	settled(tt)
	saveFrame(t, dir, "stats-recap-narrow.png", tt.Image())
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
	if !a.shareLocalStatistics() {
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
	if !a.saveStatsShareCard(a.statsRecap.period, a.statsRecap.data) {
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

// 分享图可以直接复制到剪贴板，和保存走同一份像素。
func TestCopyStatsShareCard(t *testing.T) {
	a := withPlayStatsEvents(t)
	a.statsPage.period = playStatsYear
	a.openStatsRecap(playStatsYear)
	old := copyImage
	var copied []byte
	copyImage = func(data []byte) error { copied = data; return nil }
	defer func() { copyImage = old }()
	if !a.copyStatsShareCard(a.statsRecap.period, a.statsRecap.data) {
		t.Fatalf("toast %q", a.toast)
	}
	if len(copied) == 0 {
		t.Fatal("nothing copied")
	}
}

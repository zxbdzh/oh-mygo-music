package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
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

// 周期过滤用左闭右开区间：次日零点归到下一天。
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
		ev := playStatsEvent{At: now.Add(-time.Duration(i) * 3 * time.Hour), Source: "fake", TrackID: title, Title: title, Artists: []string{"X", "Y"}, Heard: 90_000}
		if err := appendPlayStats(ev); err != nil {
			t.Fatal(err)
		}
	}
	a := newTestApp()
	a.route = route{page: pagePlayStats}
	return a
}

func listenStatsSource(a *app, id, name string, response func(string) (*music.Statistics, error)) *fakeSource {
	src := newFakeSource(id)
	src.info = music.Info{ID: id, Name: name, Navigation: []music.NavItem{{Title: "Footprint", Page: "listen"}}}
	src.caps["statistics"] = true
	src.statistics = response
	lib := newLibrary(src)
	a.allLibs = append(a.allLibs, lib)
	a.libs = append(a.libs, lib)
	return src
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !cond() {
		t.Fatal("condition was not reached")
	}
}

func statsPeriod(period string) *music.Statistics {
	ms, plays, songs := int64(3600000), int64(12), int64(5)
	return &music.Statistics{Schema: 1, Periods: []string{"today", "week"}, Period: period, TotalMs: &ms, Plays: &plays, Songs: &songs}
}

// 统计页通过可选接口发现 Tab，且展示平台时不改变播放器来源。
func TestPlayStatsTabsAndSourceIsolation(t *testing.T) {
	a := newTestApp()
	a.route.src = "fake"
	var calls int
	listenStatsSource(a, "netease", "网易云", func(period string) (*music.Statistics, error) { calls++; return statsPeriod(period), nil })
	listenStatsSource(a, "qq", "QQ", func(period string) (*music.Statistics, error) { calls++; return statsPeriod(period), nil })
	noStats := newFakeSource("without-stats")
	noStats.info = music.Info{ID: "without-stats", Name: "No stats", Navigation: []music.NavItem{{Page: "listen"}}}
	lib := newLibrary(noStats)
	a.libs = append(a.libs, lib)
	// 只有导出 statistics 的来源出 Tab；没有统计能力的不出。
	if got := a.statisticsLibraries(); len(got) != 2 || got[0].id != "netease" || got[1].id != "qq" {
		t.Fatalf("tabs: %+v", got)
	}

	posted := posts(a)
	a.setStatisticsTab("netease")
	if a.route.src != "fake" {
		t.Fatalf("tab changed active source: %s", a.route.src)
	}
	until(t, posted, func() bool {
		entry := a.statsPage.remote["netease"]["today"]
		return entry.data != nil || entry.err != ""
	})
	if calls != 1 {
		t.Fatalf("first load calls %d", calls)
	}
	a.loadRemoteStatistics(a.libOf("netease"), "today", false)
	if calls != 1 {
		t.Fatalf("cached load called again: %d", calls)
	}
	posted = posts(a)
	a.loadRemoteStatistics(a.libOf("netease"), "week", false)
	until(t, posted, func() bool { return a.statsPage.remote["netease"]["week"].data != nil })
	if calls != 2 {
		t.Fatalf("period cache calls %d", calls)
	}
}

// 超过五分钟的响应会刷新；失败保留错误，用户重试后更新数据。
func TestPlayStatsCacheExpiryAndRetry(t *testing.T) {
	a := newTestApp()
	calls := 0
	lib := addFake(a, newFakeSource("remote"))
	lib.caps["statistics"] = true
	lib.src.(*fakeSource).statistics = func(period string) (*music.Statistics, error) {
		calls++
		if calls == 2 {
			return nil, music.ErrSetup
		}
		return statsPeriod(period), nil
	}
	lib.src.(*fakeSource).info.Navigation = []music.NavItem{{Page: "listen"}}
	lib.caps["statistics"] = true
	posted := posts(a)
	a.loadRemoteStatistics(lib, "today", false)
	until(t, posted, func() bool {
		return !a.statsPage.remote["remote"]["today"].loading && a.statsPage.remote["remote"]["today"].data != nil
	})
	entry := a.statsPage.remote["remote"]["today"]
	entry.at = time.Now().Add(-6 * time.Minute)
	a.statsPage.remote["remote"]["today"] = entry
	a.loadRemoteStatistics(lib, "today", false)
	until(t, posted, func() bool {
		return !a.statsPage.remote["remote"]["today"].loading && a.statsPage.remote["remote"]["today"].err != ""
	})
	a.loadRemoteStatistics(lib, "today", true)
	until(t, posted, func() bool {
		return !a.statsPage.remote["remote"]["today"].loading && a.statsPage.remote["remote"]["today"].data != nil
	})
	if calls != 3 {
		t.Fatalf("expected expiry + retry, calls %d", calls)
	}
}

// 切换到已持久化的平台 Tab 后，应用重建仍恢复来源 ID；停用该源回退本机。
func TestPlayStatsTabPreferenceFallback(t *testing.T) {
	a := newTestApp()
	a.settings.StatisticsTab = "missing"
	a.route = route{page: pagePlayStats}
	tt := ui.NewTester(a.view, 1000, 800)
	settled(tt)
	if a.statsPage.selected() != local.ID || a.settings.StatisticsTab != local.ID {
		t.Fatalf("invalid tab not reset: %q", a.settings.StatisticsTab)
	}
}

// 统计页渲染本地/空状态并允许周期切换。
func TestPlayStatsPage(t *testing.T) {
	a := withPlayStatsEvents(t)
	tt := ui.NewTester(a.view, 1000, 800)
	settled(tt)
	tt.Image()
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

// With MM_FRAMES set, saves a platform tab drawn from the statistics export.
func TestPlayStatsPlatformFrame(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip("set MM_FRAMES for visual acceptance")
	}
	a := withPlayStatsEvents(t)
	previousLanguage := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(previousLanguage)
	posted := posts(a)
	artistCover, _ := filepath.Abs(filepath.Join("..", "..", "resources", "icon.png"))
	seedCover(t, a, artistCover, 96)
	listenStatsSource(a, "netease", "网易云", func(period string) (*music.Statistics, error) {
		total, plays, songs, artists := int64(9_300_000), int64(48), int64(32), int64(14)
		return &music.Statistics{
			Schema: 1, Periods: []string{"today", "week", "month", "year"}, Period: period,
			TotalMs: &total, Plays: &plays, Songs: &songs, Artists: &artists,
			Daily: []music.StatisticsDay{{Date: "2026-12-08", Ms: 2_400_000}, {Date: "2026-12-09", Ms: 4_100_000}, {Date: "2026-12-10", Ms: 2_800_000}},
			TopSongs: []music.StatisticsItem{
				{Name: "夜航", Artist: "某某", Plays: int64p(12), Ms: int64p(1_800_000)},
				{Name: "海边的房间", Artist: "某某", Plays: int64p(8), Ms: int64p(1_200_000)},
			},
			TopArtists: []music.StatisticsItem{{Name: "某某", Cover: artistCover, Ms: int64p(3_000_000)}},
		}, nil
	})
	a.setStatisticsTab("netease")
	until(t, posted, func() bool {
		entry := a.statsPage.remote["netease"]["today"]
		return entry.data != nil || entry.err != ""
	})
	tt := ui.NewTester(a.view, 1000, 1100)
	settled(tt)
	saveFrame(t, dir, "listening-stats-platform.png", tt.Image())
}

func int64p(v int64) *int64 { return &v }

// 截图走真实的读档和汇总路径，让真实歌手、专辑和跨月分布一起参与排版。
func listeningStatsFrameApp(t *testing.T) *app {
	t.Helper()
	withPlayStatsFile(t)
	now := time.Now()
	tracks := []struct{ song, artist, album string }{
		{"Night Ferry", "Low Tide", "After Hours"},
		{"Room with a View", "Iris Vale", "Open Windows"},
		{"Slow Motion", "Low Tide", "After Hours"},
		{"Last Light on the Platform", "Northbound", "Departures"},
	}
	// 用仓库里的两张图当本地封面，截图能看到真实的图片位置。
	covers := make([]string, 0, 2)
	for _, name := range []string{"icon.png", "icon-dev.png"} {
		if path, err := filepath.Abs(filepath.Join("..", "..", "resources", name)); err == nil {
			covers = append(covers, path)
		}
	}
	for i := 0; i < 64; i++ {
		day := now.AddDate(0, 0, -min(i*5, now.YearDay()-1))
		for j := 0; j < 1+i%4; j++ {
			tr := tracks[(i+j)%len(tracks)]
			at := time.Date(day.Year(), day.Month(), day.Day(), []int{1, 9, 17, 20}[j], 12, 0, 0, day.Location())
			cover := ""
			if len(covers) > 0 {
				cover = covers[(i+j)%len(covers)]
			}
			if err := appendPlayStats(playStatsEvent{At: at, Source: local.ID, TrackID: tr.song, Title: tr.song, Artists: []string{tr.artist}, Album: tr.album, Cover: cover, Heard: int64(154+i%37+j*25) * 1000}); err != nil {
				t.Fatal(err)
			}
		}
	}
	a := newTestApp()
	for _, path := range covers {
		seedCover(t, a, path, 80, 96, 480)
	}
	a.route = route{page: pagePlayStats}
	return a
}

// 截图测试没有窗口，封面异步加载的回调不会回到主线程；这里同步塞一份，
// 让截图能看到真实图片的位置和裁切。
func seedCover(t *testing.T, a *app, path string, sizes ...int) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, px := range sizes {
		bmp, _, size, err := artOf(data, px)
		if err != nil || bmp == nil {
			continue
		}
		if a.art.art == nil {
			a.art.art = map[string]*artwork{}
		}
		a.art.art[sized(path, px)] = &artwork{bmp: bmp, size: size}
	}
}

// 窄窗下仍能切换周期，并从工具栏打开对应周期的回顾。
func TestPlayStatsCompactReview(t *testing.T) {
	a := withPlayStatsEvents(t)
	tt := ui.NewTester(a.view, 770, 760)
	settled(tt)
	if err := tt.Click(T("All")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if err := tt.Click(T("Open Review")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.route.page != pageStatsRecap || a.statsRecap.period != playStatsAll || a.statsRecap.data.Sum.Plays == 0 {
		t.Fatalf("review route=%v period=%v plays=%v", a.route.page, a.statsRecap.period, a.statsRecap.data.Sum.Plays)
	}
}

// 拖选只在松手时切榜，旧记录只打开原音源完全匹配的对象，切榜后的旧答复失效。
func TestPlayStatsRankLookup(t *testing.T) {
	a := newTestApp()
	a.route = route{page: pagePlayStats, src: "fake"}
	a.statsPage = playStatsPageState{loaded: true, period: playStatsAll, events: []playStatsEvent{
		{Source: "fake", TrackID: "42", Title: "Rain", Artists: []string{"North"}, Album: "Night", Heard: 62_000},
	}}
	posted := posts(a)
	fake(a).search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		if kind == music.SearchArtists && q == "North" {
			return &music.SearchResult{Artists: []music.Artist{{ID: "1", Name: "North"}}}, nil
		}
		if kind == music.SearchAlbums && q == "Night" {
			return &music.SearchResult{Albums: []music.Album{{ID: "wrong", Name: "Nightfall"}, {ID: "6", Name: " NIGHT "}}}, nil
		}
		return nil, music.ErrUnsupported
	}
	tt := ui.NewTester(a.view, 1180, 850)
	settled(tt)
	from, to := tabPoint(t, tt, "Songs"), tabPoint(t, tt, "Artists")
	tt.PressButton(from, 0, 1)
	tt.MoveTo(to)
	if a.statsPage.rank == music.SearchArtists {
		t.Fatal("preview switched ranking before release")
	}
	tt.ReleaseButton(to, 0)
	settled(tt)
	if err := tt.Click(Tf("Open %s", "North")); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(T("Albums")); err != nil {
		t.Fatal(err)
	}
	runPost(t, posted)
	settled(tt)
	if a.route.page != pagePlayStats || a.statsPage.rank != music.SearchAlbums {
		t.Fatalf("late answer changed selection: %+v", a.route)
	}
	if err := tt.Click(Tf("Open %s", "Night")); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { return a.route.page == pageAlbum })
	if a.route.id != "6" || a.route.src != "fake" {
		t.Fatalf("opened %+v", a.route)
	}
}

// 两个音源同名曲目在排序后仍应点到所选版本，不能改掉正在浏览的音源。
func TestPlayStatsRankSong(t *testing.T) {
	a := newTestApp()
	addFake(a, newFakeSource("second"))
	a.route = route{page: pagePlayStats, src: "fake"}
	a.statsPage = playStatsPageState{loaded: true, period: playStatsAll, events: []playStatsEvent{
		{Source: "fake", TrackID: "1", Title: "Rain", Heard: 180_000},
		{Source: "second", TrackID: "2", Title: "Rain", Heard: 30_000},
		{Source: "second", TrackID: "2", Title: "Rain", Heard: 30_000},
	}}
	tt := ui.NewTester(a.view, 1080, 780)
	settled(tt)
	if err := tt.Click(T("By plays")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if err := tt.Focus(Tf("Play %s", "Rain")); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if tr := a.pl.Current(); tr == nil || tr.ID != "2" || tr.Source != "second" || a.route.src != "fake" {
		t.Fatalf("selected track=%+v route=%+v", tr, a.route)
	}
}

// 平台缺失时长的记录排在真正的零之后，切换指标后仍保留未提供的状态。
func TestPlayStatsPlatformRanking(t *testing.T) {
	items := []music.StatisticsItem{
		{Name: "Count", Plays: int64p(8)},
		{Name: "Time", Ms: int64p(0)},
	}
	byTime, byPlays := platformRanks(items, "source", false), platformRanks(items, "source", true)
	if byTime[0].Name != "Time" || byTime[0].Plays >= 0 || byPlays[0].Name != "Count" || byPlays[0].Ms >= 0 {
		t.Fatalf("time=%+v plays=%+v", byTime, byPlays)
	}
}

// 全部时段的趋势不能静默丢掉较早的月份，回顾和统计都要与累计时长对应。
func TestPlayStatsLongTrend(t *testing.T) {
	var sum playStatsSum
	first := time.Date(2023, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := range 25 {
		sum.Daily = append(sum.Daily, playStatsDay{Date: first.AddDate(0, i, 0).Format(time.DateOnly), Ms: 90_000})
	}
	values, ticks, _ := statsChartData(sum, playStatsAll, first)
	if len(values) != 3 || ticks[0] != "2023" || values[0] != 90_000 || values[1] != 12*90_000 || values[2] != 12*90_000 {
		t.Fatalf("long trend %v, %v", ticks, values)
	}
}

// 指针即使停在空柱上方也能读数，跨柱会更新标题，离开绘图区即恢复峰值。
func TestPlayStatsBarInspection(t *testing.T) {
	a := newTestApp()
	labels := []string{T("Mon"), T("Tue"), T("Wed")}
	values := []int64{180000, 0, 12000}
	title := T("Listening Trend")
	peak := Tf("Peak: %s", statsBarDuration(values[0]))
	tt := ui.NewTester(func() {
		a.statsCard("chart", func() { a.statsBars(title, peak, values, labels, 90, -1) })
	}, 470, 240)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, i := range []int{1, 2, 0} {
		reading := Tf("%s · %s", labels[i], statsBarDuration(values[i]))
		cell, ok := tt.Find(reading)
		if !ok {
			t.Fatalf("missing sample: %s", reading)
		}
		tt.MoveTo(ui.Point{X: cell.X + cell.W/2, Y: cell.Y + 2})
		// 柱子的辅助标签也包含读数；只有标题位置出现它才算预览成功。
		if note, ok := tt.Find(reading); !ok || note.Y >= cell.Y || tt.HasText(peak) {
			t.Fatalf("missing header preview for %q: %v", reading, tt.Texts())
		}
	}
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	if !tt.HasText(peak) {
		t.Fatal("leaving the plot did not restore the peak")
	}
}

// 键盘聚焦柱子时读数同样跟上，没有鼠标也能读到每根柱子的时长。
func TestPlayStatsBarFocusReadout(t *testing.T) {
	a := newTestApp()
	labels := []string{T("Mon"), T("Tue"), T("Wed")}
	values := []int64{180000, 0, 12000}
	title := T("Listening Trend")
	peak := Tf("Peak: %s", statsBarDuration(values[0]))
	tt := ui.NewTester(func() {
		a.statsCard("chart", func() { a.statsBars(title, peak, values, labels, 90, -1) })
		ui.Button("next")
	}, 470, 240)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	reading := Tf("%s · %s", labels[2], statsBarDuration(values[2]))
	cell, ok := tt.Find(reading)
	if !ok {
		t.Fatalf("missing sample: %s", reading)
	}
	if err := tt.Focus(reading); err != nil {
		t.Fatal(err)
	}
	// 柱子的辅助标签也包含读数；只有标题位置出现它才算预览成功。
	if note, ok := tt.Find(reading); !ok || note.Y >= cell.Y || tt.HasText(peak) {
		t.Fatalf("missing header preview for %q: %v", reading, tt.Texts())
	}
	tt.Key(0, ui.KeyLeft)
	zero := Tf("%s · %s", labels[1], statsBarDuration(0))
	if note, ok := tt.Find(zero); !ok || note.Y >= cell.Y {
		t.Fatal("left arrow did not inspect the empty bar")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.HasText(peak) {
		t.Fatal("Tab should exit the plot in a single step")
	}
}

// 平台周期尚在加载时仍能切回今天；迟到的本周响应不能覆盖今天的图表。
func TestPlayStatsSwitchDuringLoad(t *testing.T) {
	a := withPlayStatsEvents(t)
	posted := posts(a)
	release := make(chan struct{})
	t.Cleanup(func() {
		if release != nil {
			close(release)
		}
	})
	gate := release
	listenStatsSource(a, "remote", "Remote", func(period string) (*music.Statistics, error) {
		if period == "week" {
			<-gate
		}
		data := statsPeriod(period)
		data.Daily = []music.StatisticsDay{{Date: period, Ms: 120000}}
		return data, nil
	})
	tt := ui.NewTester(a.view, 1000, 900)
	if err := tt.Click(T("Listening Stats") + " · Remote"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { return a.statsPage.remote["remote"]["today"].data != nil })
	settled(tt)
	if err := tt.Click(T("This week")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if !a.statsPage.remote["remote"]["week"].loading {
		t.Fatal("week not loading")
	}
	if err := tt.Click(T("Today")); err != nil {
		t.Fatal(err)
	}
	close(release)
	release = nil
	until(t, posted, func() bool { return a.statsPage.remote["remote"]["week"].data != nil })
	settled(tt)
	if !tt.HasText(Tf("%s · %s", "today", statsBarDuration(120000))) || a.statsPage.platformPeriod != playStatsToday {
		t.Fatal("stale period replaced selected data")
	}
}

// With MM_FRAMES set, saves the stats page.
func TestPlayStatsPageFrame(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip("set MM_FRAMES for visual acceptance")
	}
	a := listeningStatsFrameApp(t)
	addFake(a, newFakeSource(local.ID))
	a.statsPage.period = playStatsAll
	previousLanguage := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(previousLanguage)
	tt := ui.NewTester(a.view, 1280, 1060)
	settled(tt)
	saveFrame(t, dir, "listening-stats-page.png", tt.Image())
	if err := tt.Click(T("This year")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveFrame(t, dir, "listening-stats-year.png", tt.Image())
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "listening-stats-dark.png", tt.Image())
	values, labels, _ := statsChartData(a.statsPage.summary, playStatsYear, time.Now())
	reading := Tf("%s · %s", labels[6], statsBarDuration(values[6]))
	bar, ok := tt.Find(reading)
	if !ok {
		t.Fatal("yearly sample missing")
	}
	tt.MoveTo(ui.Point{X: bar.X + bar.W/2, Y: bar.Y + 4})
	saveFrame(t, dir, "listening-stats-trend-hover-dark.png", tt.Image())
	tt.MoveTo(ui.Point{})
	if err := tt.Click(T("Artists")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveFrame(t, dir, "listening-stats-artists.png", tt.Image())
	if err := tt.Click(T("Songs")); err != nil {
		t.Fatal(err)
	}
	for _, width := range []float32{880, 760} {
		compact := ui.NewTester(a.view, width, 580)
		settled(compact)
		name := "listening-stats-narrow.png"
		if width == 880 {
			name = "listening-stats-compact.png"
			compact.SetDark(true)
			settled(compact)
		}
		saveFrame(t, dir, name, compact.Image())
	}
	i18n.SetLanguage(i18n.English)
	compact := ui.NewTester(a.view, 760, 580)
	settled(compact)
	saveFrame(t, dir, "listening-stats-english.png", compact.Image())
}

// 有插件等更新时统计页底部给出更新入口，点了进插件页；没有就不占位。
func TestPlayStatsPluginHintLeadsToPlugins(t *testing.T) {
	a := withPlayStatsEvents(t)
	// 真实页面总有当前音源，插件页也要它才不落到首页。
	a.route = route{page: pagePlayStats, src: "fake"}
	// 提示在页面最底部，窗口开高些，不用滚动就点得到。
	tt := ui.NewTester(a.view, 1000, 2400)
	settled(tt)
	hint := T("More platforms appear once their plugins are up to date")
	if _, ok := tt.Find(hint); ok {
		t.Fatal("the hint showed with no plugin update waiting")
	}

	a.settings.PluginUpdates = map[string]string{"fake": "9.9.9"}
	bump(a.installer.updateRev)
	settled(tt)
	if err := tt.Click(hint); err != nil {
		t.Fatal(err)
	}
	if a.route.page != pagePlugins {
		t.Fatalf("the hint opened %v, want the plugins page", a.route.page)
	}
}

// 读不到本机记录时页面给重试入口，重试后重新读取，不把失败显示成「还没有听歌记录」。
func TestPlayStatsReadFailureOffersRetry(t *testing.T) {
	dir := withPlayStatsFile(t)
	// 一行超过扫描缓冲上限，读取会中途失败；这既不是「文件不存在」，也不会被当成坏行跳过。
	bad := filepath.Join(dir, "broken.jsonl")
	playStatsFile = func() string { return bad }
	ev := playStatsEvent{At: time.Now(), Source: "fake", TrackID: "A", Title: "A", Artists: []string{"X"}, Heard: 90_000}
	if err := appendPlayStats(ev); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(bad, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(strings.Repeat("x", 70_000) + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()

	a := newTestApp()
	a.route = route{page: pagePlayStats, src: "fake"}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	if a.statsPage.readErr == nil {
		t.Fatal("读取失败却没有记下错误")
	}

	// 记录换成能读完的文件后点重试，页面应重新读取。
	playStatsFile = func() string { return filepath.Join(dir, "play-stats.jsonl") }
	for _, title := range []string{"A", "B"} {
		ev := playStatsEvent{At: time.Now(), Source: "fake", TrackID: title, Title: title, Artists: []string{"X"}, Heard: 90_000}
		if err := appendPlayStats(ev); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click(T("Retry")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.statsPage.readErr != nil || len(a.statsPage.events) != 2 {
		t.Fatalf("重试后没有读到记录：err=%v events=%d", a.statsPage.readErr, len(a.statsPage.events))
	}
}

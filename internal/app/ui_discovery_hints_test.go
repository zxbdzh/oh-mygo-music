package app

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 版本标签只比较同一歌手的版本，重复入队和同名翻唱不应混进来。
func TestDiscoveryVersionPreview(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	tracks[1].Name, tracks[1].Album.Released = "Northern Lights (Remastered)", "2026-03-07"
	tracks[2].Name = "Northern Lights (Acoustic)"
	tracks[2].Artists = []music.Artist{{Name: "Someone Else"}}
	tracks[3].Name, tracks[3].Album.Released = "Northern Lights (Studio Version)", "2021-10-01"
	a.pl.Cue(tracks[:4])
	a.recentTracks = tracks[:4]
	if rows := a.versionRows(&tracks[0]); len(rows) != 3 || rows[1].ID != tracks[1].ID || rows[2].ID != tracks[3].ID {
		t.Fatalf("wrong versions: %+v", rows)
	}
	tt := ui.NewTester(a.view, 1100, 730)
	settled(tt)
	text := captureHint(t, tt, find(t, tt, "Live").Center(), "versions")
	if !strings.Contains(text, "2026-03-07") || a.pl.Current().ID != tracks[0].ID {
		t.Fatal("version comparison missing or changed playback")
	}
}

// 间奏期间跳播应重算剩余秒数，不能沿用上句的译文或误播下一句。
func TestDiscoveryInterlude(t *testing.T) {
	a, _ := extraHintPlayer(t)
	a.pl.SetLyrics([]lyrics.Line{{At: time.Second, End: 4 * time.Second, Text: "小城灯火", Translation: "Town"}, {At: 20 * time.Second, End: 24 * time.Second, Text: "站台的风"}})
	a.pl.Hold(9 * time.Second)
	tt := ui.NewTester(a.view, 980, 640)
	settled(tt)
	text := captureHint(t, tt, barButtonBounds(t, tt, T("Lyrics")).Center(), "interlude")
	if !strings.Contains(text, "0:16") || !strings.Contains(text, "11") || !strings.Contains(text, "站台的风") || tt.HasText("Town") {
		t.Fatalf("wrong break: %s", text)
	}
	a.pl.Hold(18 * time.Second)
	settled(tt)
	if !tt.HasText(Tf("Interlude %s · Next line in %ds", "0:16", 2)) || a.nowPlaying.Peek() {
		t.Fatal("stale countdown or hover opened playback")
	}
}

// 播客卡片读取来源的续播标记，悬停不启动节目或进入详情。
func TestDiscoveryEpisodeResume(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(prev)
	a := catalogApp()
	d := a.shows["5"]
	d.episodes[1].StartAt = 750000
	a.open(route{page: pageShows})
	tt := ui.NewTester(a.view, 940, 630)
	settled(tt)
	r := find(t, tt, d.show.Name)
	text := captureHint(t, tt, ui.Point{X: r.X + r.W/2, Y: r.Y + r.W/2}, "podcast")
	if !strings.Contains(text, "17:30") || !tt.HasText(d.episodes[1].Name) || a.route.page != pageShows || a.pl.Current() != nil || d.thenPlay {
		t.Fatalf("resume hint: %s", text)
	}
}

// 电台只预览已经返回的节目，不触发补歌或把插播曲算成推荐。
func TestDiscoveryStationPreview(t *testing.T) {
	a, _ := radioApp()
	tracks := framesTracks(a)
	st := &a.stations[0]
	a.pl.PlayRadio(radioName(a.id, st), tracks[:5:5], func(func([]music.Track)) { t.Error("requested another batch") })
	a.pl.PlayNext(tracks[7])
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(204), s.Margin(14, 30)).Children(func() { a.stationCard(st) })
	}, 880, 580)
	settled(tt)
	text := captureHint(t, tt, ui.Point{X: 160, Y: 110}, "station")
	if !strings.Contains(text, tracks[1].Name) || strings.Contains(text, tracks[7].Name) || a.pl.Current().ID != tracks[0].ID {
		t.Fatalf("wrong station queue: %s", text)
	}
}

// 喜欢列表与本机最近播放按来源分开，不能把状态检查时间当收藏日期。
func TestDiscoveryLibraryPreview(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	a.likedPaged = paged{loaded: true, more: true, total: 91}
	a.likedList = tracks[1:4]
	at := time.Date(2025, 6, 7, 18, 5, 0, 0, time.Local)
	a.recentTracks = append([]music.Track{{Source: "other", Name: "Hidden"}}, tracks[4:]...)
	a.recentAt = map[trackKey]time.Time{{a.id, tracks[4].ID}: at}
	tt := ui.NewTester(a.view, 1180, 760)
	settled(tt)
	before := a.route
	text := captureHint(t, tt, barButtonBounds(t, tt, T("Liked Songs")).Center(), "liked-preview")
	if !strings.Contains(text, "91") || !strings.Contains(text, tracks[3].Name) || a.route != before {
		t.Fatalf("partial list total or route changed: %s", text)
	}
	text = captureHint(t, tt, barButtonBounds(t, tt, T("Recently Played")).Center(), "recent-preview")
	if !strings.Contains(text, "18:05") || strings.Contains(text, "Hidden") || a.route != before {
		t.Fatalf("mixed source history: %s", text)
	}
	if !a.likedCache.likedAt[tracks[0].ID].IsZero() {
		t.Fatal("status check became a like date")
	}
	a.likedChanged(a.library, tracks[0], true)
	if a.likedCache.likedAt[tracks[0].ID].IsZero() {
		t.Fatal("confirmed like did not record date")
	}
	a.likedChanged(a.library, tracks[0], false)
	if !a.likedCache.likedAt[tracks[0].ID].IsZero() {
		t.Fatal("unlike left an old date")
	}
}

// 同比按去年同一日历区间比较，歌曲按累计实听时长排名，闰日不借用三月。
func TestDiscoveryTrend(t *testing.T) {
	now := time.Date(2024, 2, 29, 18, 0, 0, 0, time.Local)
	day := now.AddDate(0, 0, -1)
	events := []playStatsEvent{
		{At: day, Title: "Harbor", Heard: 40000}, {At: day, Title: "Harbor", Heard: 40000},
		{At: day, Title: "Snow", Heard: 70000}, {At: day.AddDate(-1, 0, 0), Heard: 100000},
		{At: now, Title: "Night", Heard: 30000}, {At: now.AddDate(-1, 0, 0), Heard: 45000},
	}
	if song, change := trendDetail(events, playStatsMonth, now, 27, "28"); song != "Harbor" || change != "+50.0%" {
		t.Fatalf("wrong comparison %q %q", song, change)
	}
	if _, change := trendDetail(events, playStatsMonth, now, 28, "29"); change != "" {
		t.Fatal("invented leap-day baseline")
	}
	a, _ := extraHintPlayer(t)
	a.statsPage.events = events
	values, labels, at := statsChartData(summarizePlayStats(events[:3]), playStatsMonth, now)
	tt := ui.NewTester(func() {
		a.statsCard("trend", func() {
			a.statsBars(T("Listening Trend"), "", values, labels, 90, at, a.trendHint(values, labels, playStatsMonth, now))
		})
	}, 660, 320)
	settled(tt)
	cell := find(t, tt, Tf("%s · %s", "28", statsBarDuration(values[27])))
	text := captureHint(t, tt, cell.Center(), "trend")
	if !strings.Contains(text, "+50.0%") || !strings.Contains(text, "Harbor") {
		t.Fatalf("wrong trend detail: %s", text)
	}
}

// 悬停历史记录不提交搜索，不把已失效的联搜结果当作当前平台的结果。
func TestDiscoveryCachedSearch(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	a.settings.SearchAll = false
	a.settings.SearchHistory = []string{"Polar"}
	r := route{page: pageSearch, src: a.id, query: "Polar", kind: music.SearchTracks}
	a.searches[r] = &searchData{res: music.SearchResult{Tracks: tracks[:2]}, page: paged{loaded: true}}
	a.cross = &crossSearch{query: "Polar", groups: []*crossGroup{{lib: a.library, res: music.SearchResult{Tracks: tracks[5:]}, page: paged{loaded: true}}}}
	a.route = route{page: pageHome, src: a.id}
	tt := ui.NewTester(a.view, 1080, 700)
	settled(tt)
	tt.ClickAt(a.searchBox.Bounds().Center())
	settled(tt)
	text := captureHint(t, tt, find(t, tt, "Polar").Center(), "cached-search")
	if !strings.Contains(text, "3:21") || strings.Contains(text, tracks[6].Name) || a.query != "" || a.route.page != pageHome {
		t.Fatalf("history leaked or navigated: %s", text)
	}
}

// 设置样张不改变真实选项，点击才生效，关闭虚化不改歌词时间。
func TestDiscoverySettingsPreview(t *testing.T) {
	a, _ := extraHintPlayer(t)
	a.settingsPage = "lyrics"
	a.openSettings()
	tt := ui.NewTester(a.view, 1120, 820)
	settled(tt)
	control, ok := tt.AccessByRole(ui.RoleSwitch, T("Blur surrounding lyrics"))
	if !ok {
		t.Fatal("no lyric effect switch")
	}
	pos := control.Bounds.Center()
	captureHint(t, tt, pos, "lyrics-compare")
	if a.settings.ClearLyricNeighbors || a.settings.LyricsOffsetMs != 0 {
		t.Fatal("hover changed lyrics")
	}
	tt.ClickAt(pos)
	settled(tt)
	if !a.settings.ClearLyricNeighbors {
		t.Fatal("tooltip blocked the switch")
	}
}

// 已导出的尺寸和大小来自作品快照，悬停草稿不能打开编辑页或编码器。
func TestDiscoveryArtworkPreview(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	w := &videoWork{ID: 7, Track: tracks[1]}
	w.Versions[0] = videoWorkVersion{Style: "monet", Height: 1080, State: videoReady, Size: 18 << 20}
	w.Versions[1] = videoWorkVersion{Style: "monet", Height: 720, State: videoDraft}
	a.videoWorks = []*videoWork{w}
	a.route = route{page: pageVideoWorks, src: a.id}
	tt := ui.NewTester(a.view, 1080, 720)
	settled(tt)
	r := find(t, tt, T("Show versions")+" · "+w.Track.Name)
	text := captureHint(t, tt, ui.Point{X: r.X + 80, Y: r.Y - 66}, "video-project")
	if !strings.Contains(text, "18.0 MiB") || !strings.Contains(text, "720 × 1280") || a.route.page != pageVideoWorks || w.Versions[1].State != videoDraft {
		t.Fatalf("wrong project snapshot: %s", text)
	}
}

// 切换菜单里的历史跟随指针而非当前平台，悬停不能替用户切源。
func TestDiscoverySourcePreview(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	_, lib := addOther(a)
	lib.account = &music.Account{ID: "2", Name: "听众"}
	tr := tracks[6]
	tr.Source, tr.Name = lib.id, "Other Platform Song"
	lib.recent = []music.Track{tr}
	tt := ui.NewTester(a.view, 980, 680)
	settled(tt)
	clickShortcut(t, tt, T("Switch Music Source"))
	settled(tt)
	text := captureHint(t, tt, find(t, tt, lib.name()).Center(), "source-choice")
	if !strings.Contains(text, tr.Name) || a.library == lib || a.pl.Current().ID != tracks[0].ID {
		t.Fatalf("wrong source: %s", text)
	}
}

// 推荐卡片只展示首三首和来源说明，不触发播放或跳页。
func TestDiscoveryDailyPreview(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	sec := music.Section{Title: "每日推荐", Reason: "来自你关注的歌手", Tracks: tracks[2:]}
	a.home = &music.Browse{Sections: []music.Section{sec}}
	a.route = route{page: pageHome, src: a.id}
	tt := ui.NewTester(a.view, 1180, 850)
	settled(tt)
	r := barButtonBounds(t, tt, sec.Title)
	text := captureHint(t, tt, ui.Point{X: r.X + 8, Y: r.Y + 50}, "daily-preview")
	if !strings.Contains(text, sec.Reason) || !strings.Contains(text, tracks[4].Name) || a.route.page != pageHome || a.pl.Current().ID != tracks[0].ID {
		t.Fatalf("wrong recommendation preview: %s", text)
	}
}

// 开关对照不能切换真实玻璃模式或覆盖系统透明度偏好。
func TestDiscoveryGlassPreview(t *testing.T) {
	a, _ := extraHintPlayer(t)
	a.settingsPage = "general"
	a.openSettings()
	tt := ui.NewTester(a.view, 1150, 820)
	tt.SetDark(true)
	settled(tt)
	before := a.settings.Glass
	captureHint(t, tt, find(t, tt, T("On")).Center(), "glass-compare")
	if a.settings.Glass != before {
		t.Fatal("preview changed glass mode")
	}
	control, ok := tt.AccessByRole(ui.RoleSwitch, T("Cover Backdrop"))
	if !ok {
		t.Fatal("no backdrop switch")
	}
	backdrop := a.settings.CoverBackdrop
	captureHint(t, tt, control.Bounds.Center(), "backdrop-compare")
	if a.settings.CoverBackdrop != backdrop {
		t.Fatal("preview changed backdrop")
	}
}

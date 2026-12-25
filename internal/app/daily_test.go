package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// featureApp is Home led by a feature card of three songs.
func featureApp(more string) *app {
	a := newTestApp()
	a.home = &music.Browse{Sections: []music.Section{{
		Title:    "For You",
		Tracks:   sourced(song("1", "一", "甲"), song("2", "二", "乙"), song("3", "三", "丙")),
		MorePage: more,
	}}}
	return a
}

// 发现页从当前音源直接展示推荐。进入单曲详情和返回都应保留音源、推荐分区和原播放队列。
func TestDiscoveryNavigation(t *testing.T) {
	a := featureApp("")
	a.recentTracks = sourced(song("h", "Recent"))
	a.mine = []music.Playlist{{ID: "mine", Name: "Library"}}
	a.pl.Cue(a.recentTracks)
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	clickShortcut(t, tt, "Discover")
	settled(tt)
	if a.route != (route{page: pageDiscover, src: a.id}) || a.pl.Current().ID != "h" {
		t.Fatal("opening recommendations changed the source or playback")
	}
	clickShortcut(t, tt, "For You")
	settled(tt)
	if a.route.page != pageSection || a.sectionOf(a.route) != &a.home.Sections[0] {
		t.Fatalf("opened %+v", a.route)
	}
	tt.Key(0, ui.KeyBack)
	settled(tt)
	clickShortcut(t, tt, "二")
	if a.route.page != pageDiscover || a.pl.Current().ID != "2" || len(a.pl.Queue()) != 3 {
		t.Fatal("pick did not play the recommended list from the clicked song")
	}
	// 插件已有同名导航时，不能再造一个同名入口拦住它。
	fake(a).info.Navigation = []music.NavItem{{Title: "Discover", Page: "special"}}
	if items := a.sidebarItems(); len(items) != 1 || items[0].route.id != "special" {
		t.Fatalf("source navigation was shadowed: %+v", items)
	}
	// 音源首页叫「发现音乐」时，也不能再给一个「发现」的第二个入口。
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(language)
	fake(a).info.Navigation = []music.NavItem{{Builtin: "home", Title: "发现音乐"}}
	if items := a.sidebarItems(); len(items) != 1 || items[0].route.page != pageHome {
		t.Fatalf("discover was added beside a source's own: %+v", items)
	}
}

// The feature card opens all of its songs: their section's page, back from
// which is Home, or the page its source says has the rest.
func TestFeatureCardOpens(t *testing.T) {
	a := featureApp("")
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("For You"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route != (route{page: pageSection, src: "fake", query: "0"}) {
		t.Fatalf("opened %+v", a.route)
	}
	if _, ok := tt.Find("三"); !ok {
		t.Error("its page doesn't list the songs")
	}
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if a.route.page != pageHome {
		t.Errorf("back went to %+v", a.route)
	}

	a = featureApp("more")
	tt = ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("For You"); err != nil {
		t.Fatal(err)
	}
	if a.route != (route{page: pageBrowse, src: "fake", id: "more"}) {
		t.Errorf("opened %+v", a.route)
	}
}

// The feature card's button plays its songs without opening them, and pauses
// them once they play.
func TestFeatureCardPlays(t *testing.T) {
	a := featureApp("")
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Play"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if cur := a.pl.Current(); cur == nil || cur.ID != "1" || len(a.pl.Queue()) != 3 || a.route.page != pageHome {
		t.Fatalf("playing %+v of %d on %+v", cur, len(a.pl.Queue()), a.route)
	}
	// Under the pointer, it pauses what plays.
	if err := tt.Click("Pause"); err != nil {
		t.Fatal(err)
	}
	if a.pl.Playing() || a.pl.Current().ID != "1" {
		t.Errorf("playing %v, %+v", a.pl.Playing(), a.pl.Current())
	}
}

// On a wide page, a pick on the feature card plays its songs from it.
func TestFeatureCardPicks(t *testing.T) {
	a := featureApp("")
	tt := ui.NewTester(a.view, 1500, 800)
	tt.Frame()
	if err := tt.Click("二"); err != nil {
		t.Fatal(err)
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != "2" || len(a.pl.Queue()) != 3 {
		t.Fatalf("playing %+v of %d", cur, len(a.pl.Queue()))
	}
}

// Playlists in the feature card's own section keep off it as rows of cards keep
// apart: they came right under it, as its section's title, which would have
// kept them off, is the card's.
func TestFeatureCardKeepsItsSectionOff(t *testing.T) {
	a := featureApp("")
	a.home.Sections[0].Playlists = []music.Playlist{{ID: "p1", Name: "Coding BGM"}}
	tt := ui.NewTester(a.view, 1200, 900)
	settled(tt)
	card, ok := tt.Find("For You")
	list, ok2 := tt.Find("Coding BGM")
	if !ok || !ok2 {
		t.Fatalf("shows %q", tt.Texts())
	}
	if gap := list.Y - (card.Y + card.H); gap < cardRowGap-0.5 {
		t.Errorf("the playlists are %.1f under the card", gap)
	}
}

// The page the feature card opens is headed by the section's pageTitle, if
// it has one, and its subtitle follows the count of songs.
func TestSectionPageHeading(t *testing.T) {
	a := featureApp("")
	a.home.Sections[0].PageTitle = "Daily Song Picks"
	a.home.Sections[0].Subtitle = "New every day"
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("For You"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Daily Song Picks"); !ok {
		t.Error("the page isn't headed by its pageTitle")
	}
	if _, ok := tt.Find("3 songs · New every day"); !ok {
		t.Error("the subtitle doesn't follow the count")
	}
}

// 每日推荐的详情播放按钮跟随当前筛选，清空后仍保留完整的音源数据。
func TestSectionPageFilter(t *testing.T) {
	a := featureApp("")
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickShortcut(t, tt, "For You")
	settled(tt)
	clickShortcut(t, tt, T("Search Songs"))
	settled(tt)
	tt.Type("乙")
	settled(tt)
	clickShortcut(t, tt, T("Shuffle"))
	if q := a.pl.Queue(); len(q) != 1 || q[0].ID != "2" || len(a.home.Sections[0].Tracks) != 3 {
		t.Fatalf("filtered queue %+v", q)
	}
	settled(tt)
	clickShortcut(t, tt, T("Clear Search"))
	settled(tt)
	clickShortcut(t, tt, T("Select"))
	settled(tt)
	clickShortcut(t, tt, "一")
	settled(tt)
	clickShortcut(t, tt, T("Shuffle"))
	if q := a.pl.Queue(); len(q) != 1 || q[0].ID != "1" {
		t.Fatalf("selection played songs outside the checked rows: %+v", q)
	}
}

// 发现页筛选只改变当前目录的展示，连续输入和进入详情时仍命中屏幕上的歌单。
func TestBrowsePlaylistFilter(t *testing.T) {
	a := newTestApp()
	sec := music.Section{Playlists: []music.Playlist{{ID: "1", Name: "白天"}, {ID: "2", Name: "夜航"}}}
	a.route = route{page: pageBrowse, src: a.id, id: "picks"}
	a.browses["picks"] = &browseData{page: &music.Browse{Title: "Picks", Sections: []music.Section{sec}}}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickShortcut(t, tt, T("Search Playlists"))
	tt.Type("y")
	settled(tt)
	tt.Type("h")
	settled(tt)
	if tt.HasText("白天") || a.browses["picks"].playlistFilter.Peek() != "yh" {
		t.Fatal("the catalog filter lost its focus or kept hidden items")
	}
	clickShortcut(t, tt, "夜航")
	if a.route.page != pagePlaylist || a.route.id != "2" || len(a.browses["picks"].page.Sections[0].Playlists) != 2 {
		t.Fatalf("opened %+v", a.route)
	}
}

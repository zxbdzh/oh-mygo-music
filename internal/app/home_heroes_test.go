package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 切源后的大卡只排新平台的可播放历史，切源本身保留原进度和队列。
func TestHomeQuickRecentAfterSwitch(t *testing.T) {
	a := newTestApp()
	without(a, "isLiked")
	_, other := addOther(a)
	tracks := framesTracks(a)
	a.pl.Cue(tracks)
	a.pl.Hold(18 * time.Second)
	other.recent = []music.Track{{ID: "1", Name: "Unavailable", Unavailable: true}, {ID: "2", Name: "Available"}, {ID: "3", Name: "Last"}}
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	chooseSource(t, tt, other.name())
	settled(tt)
	if a.pl.Current().Source != "fake" || len(a.pl.Queue()) != len(tracks) || a.ps.pos.Peek() != 18*time.Second {
		t.Fatalf("switch changed playback: %+v at %v", a.pl.Current(), a.ps.pos.Peek())
	}
	clickShortcut(t, tt, "Available")
	if a.pl.Current().ID != "2" || a.pl.Current().Source != other.id || a.playSource.r != (route{page: pageRecent, src: other.id}) {
		t.Fatalf("wrong shortcut: %+v from %+v", a.pl.Current(), a.playSource)
	}
	if next, ok := a.pl.UpNext(); !ok || next.ID != "3" || next.Source != other.id {
		t.Fatalf("wrong queue: %+v", a.pl.Queue())
	}
}

// 最近播放右键插播的是所选行，不是当前播放的歌。
func TestHomeRecentCardQueuesSong(t *testing.T) {
	a := newTestApp()
	without(a, "isLiked", "signIn")
	songs := sourced(song("1", "一", "甲"), song("2", "二", "乙"), song("3", "三", "丙"))
	for i := range songs {
		songs[i].Album.ImageURL = fmt.Sprintf("cover:%d", i)
	}
	a.recentTracks = songs
	a.pl.Cue([]music.Track{songs[0], songs[2]})
	tt := ui.NewTester(a.view, 880, 700)
	settled(tt)
	queueSongNext(t, tt, songs[1].Name)
	assertUpcomingIDs(t, a, []string{"1", "2", "3"})
}

// 首页主封面打开当前曲的歌词，不应重新起播或更换队列。
func TestHomeCoverOpensCurrentTrack(t *testing.T) {
	a := newTestApp()
	tracks := framesTracks(a)
	a.pl.Cue(tracks)
	a.pl.Hold(24 * time.Second)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickShortcut(t, tt, T("Now Playing")+" · "+tracks[0].Name)
	settled(tt)
	if !a.nowPlaying.Peek() || a.npPane.Peek() != paneLyrics || a.pl.Current().ID != tracks[0].ID || a.ps.pos.Peek() != 24*time.Second || len(a.pl.Queue()) != len(tracks) {
		t.Fatalf("opening the cover changed playback: track=%v, position=%v", a.pl.Current(), a.ps.pos.Peek())
	}
}

// 高窗快捷卡和紧凑窗口的电台按钮都从本平台开播，且不离开首页。
func TestHomeQuickStation(t *testing.T) {
	for _, height := range []float32{580, 900} {
		a, ch := radioApp()
		a.route = route{page: pageHome, src: a.id}
		a.mine = []music.Playlist{{ID: "1", Name: "List"}}
		fake(a).stationNext = func(id string) ([]music.Track, error) {
			return sourced(song(id, "First"), song("2", "Second"), song("3", "Last")), nil
		}
		tt := ui.NewTester(a.view, 880, height)
		settled(tt)
		clickShortcut(t, tt, a.stations[0].Name)
		until(t, ch, func() bool { return a.pl.Radio() != "" })
		if a.route.page != pageHome || a.pl.Current().ID != "st" || a.pl.Current().Source != a.id {
			t.Fatalf("wrong station on %v: %+v", a.route, a.pl.Current())
		}
	}
}

// 设置 MM_FRAMES 后核对大卡、专辑行和两列列表在深浅主题下的可见范围。
func TestHomeHeroesFrames(t *testing.T) {
	dir := framesDir(t)
	lang := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(lang) })
	a := newTestApp()
	without(a, "isLiked")
	a.account = &music.Account{ID: "1", Name: "Alex"}
	fake(a).info.Name = "网易云音乐"
	other, _ := addOther(a)
	other.info.Name = "本地音乐"
	tracks := framesTracks(a)
	a.recentTracks = tracks
	a.pl.Cue(tracks)
	a.pl.Hold(35 * time.Second)
	a.playSource = &playSource{r: route{page: pageRecent, src: a.id}, title: T("Recently Played")}
	for i, name := range []string{"夜航", "旅行途中", "钢琴曲", "吉他弹唱", "慢慢走", "雨天听歌"} {
		a.mine = append(a.mine, music.Playlist{ID: fmt.Sprint(i), Name: name, ImageURL: tracks[i].Album.ImageURL, Mine: true})
	}
	var albums []music.Album
	for i, name := range []string{"极光", "潮汐", "向北", "纸船", "夜港", "雪原"} {
		albums = append(albums, music.Album{ID: fmt.Sprint(i), Name: name, ImageURL: fmt.Sprintf("cover:%d", i%3), Artists: []music.Artist{{Name: "The Polar Lights"}}})
	}
	a.home = &music.Browse{Sections: []music.Section{{Title: "每日推荐", Tracks: tracks[1:5]}, {Title: "最新专辑", Albums: albums, MorePage: "albums"}, {Title: "推荐歌单", Playlists: []music.Playlist{{ID: "r", Name: "放松一下", ImageURL: "cover:2"}}}}}
	a.stations = []music.Station{{ID: "fm", Name: "私人电台", ImageURL: "cover:1"}, {ID: "drive", Name: "兜风", ImageURL: "cover:2"}, {ID: "quiet", Name: "安静时分", ImageURL: "cover:0"}}
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, size := range [][2]float32{{880, 580}, {1040, 690}, {1243, 790}, {1300, 900}} {
		tt.Resize(size[0], size[1])
		for _, dark := range []bool{true, false} {
			tt.SetDark(dark)
			settled(tt)
			saveFrame(t, dir, fmt.Sprintf("home-%.0f-dark-%t.png", size[0], dark), tt.Image())
		}
	}
}

// 宽窗点击预览末行后应接着播放未展示的历史曲目。
func TestHomeSideColumnRecentPreview(t *testing.T) {
	a := newTestApp()
	without(a, "isLiked")
	tracks := framesTracks(a)
	a.recentTracks = tracks
	a.pl.Cue(tracks)
	a.pl.Hold(35 * time.Second)
	a.playSource = &playSource{r: route{page: pageRecent, src: a.id}, title: T("Recently Played")}
	tt := ui.NewTester(a.view, 1243, 790)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	clickShortcut(t, tt, tracks[3].Name)
	if next, ok := a.pl.UpNext(); !ok || next.ID != tracks[4].ID || a.pl.Current().ID != tracks[3].ID {
		t.Fatal("preview truncated or reordered the history queue")
	}
}

// 同一批封面用于核对发现页的点播预览、推荐详情以及独立歌单目录。
func TestDiscoveryFrames(t *testing.T) {
	dir := framesDir(t)
	lang := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(lang) })
	a := newTestApp()
	a.account = &music.Account{ID: "1"}
	tracks := framesTracks(a)
	lists := []music.Playlist{}
	for i, tr := range tracks {
		lists = append(lists, music.Playlist{ID: fmt.Sprint(i), Name: tr.Name, ImageURL: tr.Album.ImageURL, TrackCount: 18 + i})
	}
	a.recentTracks = tracks[4:]
	a.mine = lists[:3]
	a.home = &music.Browse{Sections: []music.Section{{Title: "每日推荐", Tracks: tracks}, {Title: "精选歌单", Playlists: lists}}}
	a.browses["picks"] = &browseData{page: &music.Browse{Title: "推荐歌单", Sections: []music.Section{{
		Filters:   []music.Link{{Title: "全部", Page: "picks", Active: true}, {Title: "华语", Page: "cn"}, {Title: "流行", Page: "pop"}},
		Playlists: lists,
	}}}}
	tt := ui.NewTester(a.view, 1243, 790)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, item := range []struct {
		name string
		r    route
	}{
		{"discover", route{page: pageDiscover, src: a.id}},
		{"daily", route{page: pageSection, src: a.id, query: "0"}},
		{"section", route{page: pageBrowse, src: a.id, id: "picks"}},
	} {
		a.route = item.r
		bump(a.pageRev)
		tt.Resize(1243, 790)
		for _, width := range []float32{1243, 880, 760} {
			if width < 1000 {
				tt.Resize(width, 580)
			}
			tt.SetDark(width == 880)
			settled(tt)
			saveFrame(t, dir, fmt.Sprintf("%s-%.0f.png", item.name, width), tt.Image())
		}
	}
}

// 网易云的推荐是第二组页面链接：每个入口都直接打开自己的页面，来回缩放不能改写原数据。
func TestHomeWideRecommendationLinks(t *testing.T) {
	a, ch, asked := browseApp()
	a.mine = []music.Playlist{{ID: "a", Name: "Morning"}}
	tracks := framesTracks(a)
	a.pl.Cue(tracks)
	a.pl.Hold(31 * time.Second)
	before, count := a.pl.Current().ID, len(a.pl.Queue())
	a.recentTracks = a.pl.Queue()
	links := []music.Link{
		{Page: "daily", Title: "Daily", ImageURL: tracks[0].Album.ImageURL},
		{Page: "radar", Title: "Radio picks", ImageURL: tracks[1].Album.ImageURL},
		{Page: "sets", Title: "Mixes", ImageURL: tracks[2].Album.ImageURL},
		{Page: "new", Title: "New", ImageURL: tracks[3].Album.ImageURL},
		{Page: "following", Title: "Following"},
	}
	a.home = &music.Browse{Sections: []music.Section{
		{Title: "Library", Links: []music.Link{{Page: "week", Title: "Week"}}},
		{Title: "For you", Columns: 5, Links: links},
		{Title: "Discover", Links: []music.Link{{Page: "newest", Title: "New Albums"}}},
		{Title: "More", Links: []music.Link{{Page: "past", Title: "Previous picks"}}},
	}}
	// 首屏有大卡和两排封面，高度要够让全部入口落在窗口内。
	tt := ui.NewTester(a.view, 2560, 2400)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	for _, link := range links {
		if _, ok := tt.Find(link.Title); !ok {
			t.Fatalf("link %q is not on home: %q", link.Title, tt.Texts())
		}
	}
	for _, section := range a.home.Sections {
		for _, link := range section.Links {
			clickShortcut(t, tt, link.Title)
			if page := wait(t, asked, "recommendation page"); page != link.Page || a.route.src != a.id {
				t.Fatalf("opened %q via %+v", page, a.route)
			}
			runPost(t, ch)
			tt.Key(0, ui.KeyBack)
			settled(tt)
			tt.Resize(880, 580)
			settled(tt)
			tt.Resize(2560, 2400)
			settled(tt)
		}
	}
	if len(a.home.Sections[1].Links) != 5 || a.home.Sections[1].Links[0].Page != "daily" ||
		a.pl.Current().ID != before || a.ps.pos.Peek() != 31*time.Second || len(a.pl.Queue()) != count {
		t.Fatal("opening links changed the source's home page or playback")
	}
}

// 缩窗再展开后，点末排歌单和窄窗口里最后一列的歌都应命中展示项，最近播放还要保留下一首。
func TestHomeWideShelfAndHistory(t *testing.T) {
	a := newTestApp()
	without(a, "isLiked")
	a.mineCollapsed, a.savedCollapsed = true, true
	for i := range 14 {
		id := fmt.Sprint(i + 1)
		a.mine = append(a.mine, music.Playlist{ID: id, Name: "List " + id, Mine: true})
		tr := song(id, "Track "+id)
		tr.Source = a.id
		a.recentTracks = append(a.recentTracks, tr)
	}
	a.playlists["12"] = &a.mine[11]
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	tt.Resize(2560, 1392)
	settled(tt)
	clickShortcut(t, tt, "List 12")
	if a.route.page != pagePlaylist || a.route.id != "12" {
		t.Fatalf("opened %+v", a.route)
	}
	tt.Key(0, ui.KeyBack)
	settled(tt)
	tt.Resize(880, 580)
	settled(tt)
	clickShortcut(t, tt, "Track 3")
	// 仅拉宽窗口时，过去按足高窗口排版，末行落到了底栏后面。
	tt.Resize(2560, 780)
	settled(tt)
	if r, ok := tt.Find("Track 12"); !ok || r.Y+r.H > 780-playerBarHeight {
		t.Fatalf("last recent track behind player bar: %+v", r)
	}
	clickShortcut(t, tt, "Track 12")
	if next, ok := a.pl.UpNext(); !ok || next.ID != "13" || a.pl.Current().ID != "12" || len(a.pl.Queue()) != 14 {
		t.Fatalf("lost history beyond the last cell: %+v", a.pl.Queue())
	}
}

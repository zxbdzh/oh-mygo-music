package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 切到收藏后用首字母筛选，右键只能加入命中的歌单，清空后仍能打开另一张。
func TestShelfPlaylistFilter(t *testing.T) {
	a := editTestApp()
	a.saved = append(a.saved, music.Playlist{ID: "21", Name: "夜航", Saved: true})
	a.playlists["21"] = &music.Playlist{ID: "21", Tracks: []music.Track{song("y", "夜曲")}}
	a.mineCollapsed, a.savedCollapsed = true, true
	a.pl.Cue(sourced(song("now", "Before")))
	a.route = route{page: pagePlaylists, src: a.id}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickShortcut(t, tt, T("Saved"))
	settled(tt)
	clickShortcut(t, tt, T("Search Playlists"))
	tt.Type("YH")
	settled(tt)
	if tt.HasText("飙升榜") || tt.HasText("通勤") {
		t.Fatal("hidden playlists still visible")
	}
	if err := tt.RightClick("夜航"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, T("Add to Queue")); err != nil {
		t.Fatal(err)
	}
	assertUpcomingIDs(t, a, []string{"now", "y"})
	settled(tt)
	clickShortcut(t, tt, T("Search Playlists"))
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if tt.HasText("通勤") || len(a.saved) != 2 {
		t.Fatal("clearing the filter changed the group or its contents")
	}
	clickShortcut(t, tt, "飙升榜")
	if a.route.id != "20" {
		t.Fatalf("opened %+v", a.route)
	}
}

// 用艺人和主播筛选后，唱片架与播客封面打开筛选后的作品。
func TestShelfAlbumAndShowFilter(t *testing.T) {
	a := catalogApp()
	a.savedAlbums = []music.Album{{ID: "1", Name: "A"}, {ID: "8", Name: "B", Artists: []music.Artist{{Name: "Orion"}}}}
	a.savedAlbumsPaged = paged{loaded: true}
	a.subscribed = append([]music.Show{{ID: "4", Name: "Morning"}}, a.subscribed...)
	a.open(route{page: pageSavedAlbums})
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickShortcut(t, tt, T("Filter loaded albums"))
	tt.Type("orion")
	settled(tt)
	clickShortcut(t, tt, T("Record shelf"))
	settled(tt)
	clickShortcut(t, tt, "B")
	if a.route.page != pageAlbum || a.route.id != "8" {
		t.Fatalf("album %+v", a.route)
	}
	a.open(route{page: pageShows})
	settled(tt)
	clickShortcut(t, tt, T("Filter podcasts"))
	tt.Type("主播")
	settled(tt)
	if tt.HasText("Morning") {
		t.Fatal("unmatched show")
	}
	clickShortcut(t, tt, "夜航电台")
	if a.route.page != pageShow || a.route.id != "5" {
		t.Fatalf("show %+v", a.route)
	}
}

// 最近播放里筛选后随机播放只用匹配项，不能把已经隐藏的条目也加入队列。
func TestRecentFilterShuffle(t *testing.T) {
	a := newTestApp()
	a.recent = []music.Track{song("1", "First"), song("2", "Second")}
	a.route = route{page: pageRecent, src: a.id}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickShortcut(t, tt, T("Search Songs"))
	settled(tt)
	tt.Type("second")
	settled(tt)
	clickShortcut(t, tt, T("Shuffle"))
	if q := a.pl.Queue(); len(q) != 1 || q[0].ID != "2" {
		t.Fatalf("wrong selection %+v", q)
	}
}

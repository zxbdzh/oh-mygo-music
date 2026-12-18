package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 以墙浏览一份列表：点卡展开，播放后改用这份列表开播，墙回到队列。
func TestWallBrowsePlaysList(t *testing.T) {
	a := newTestApp()
	tracks := []music.Track{song("1", "甲"), song("2", "乙"), song("3", "丙")}
	a.browseWall("Results", tracks)
	if !a.nowPlaying.Get() || a.npPane.Peek() != paneWall || a.wallBrowse == nil {
		t.Fatal("browsing did not open the wall")
	}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	r, ok := tt.Find("甲")
	if !ok || r.W == 0 {
		t.Fatalf("no card for the first song: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if !a.wallState.expanded {
		t.Fatal("the card did not open")
	}
	if err := tt.Click(T("Play")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.wallBrowse != nil {
		t.Fatal("still browsing after playing")
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != "1" {
		t.Fatalf("played %v, want the first song", cur)
	}
}

// 从搜索结果的更多菜单打开封面墙，不改变当前播放。
func TestSearchBrowseWallEntry(t *testing.T) {
	a := newTestApp()
	tracks := []music.Track{song("1", "甲"), song("2", "乙")}
	r := route{page: pageSearch, src: "fake", query: "x", kind: music.SearchTracks}
	a.library.searches[r] = &searchData{res: music.SearchResult{Tracks: tracks}, page: paged{loaded: true}}
	a.route = r
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click(T("More search actions")); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, T("Browse as Wall")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.wallBrowse == nil || a.npPane.Peek() != paneWall || !a.nowPlaying.Get() {
		t.Fatal("the search results did not open on the wall")
	}
	if a.pl.Current() != nil {
		t.Fatal("browsing started playback")
	}
}

// 浏览墙按 Esc 回到之前的页面，不改动正在播放的歌。
func TestWallBrowseEscape(t *testing.T) {
	a := newTestApp()
	a.browseWall("Results", []music.Track{song("1", "甲"), song("2", "乙")})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.nowPlaying.Get() || a.wallBrowse != nil {
		t.Fatal("Escape left the wall browsing")
	}
}

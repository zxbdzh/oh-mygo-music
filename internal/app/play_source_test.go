package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

func sourceApp(t *testing.T) (*app, *music.Playlist) {
	t.Helper()
	a := newTestApp()
	lib := a.libOf("fake")
	if lib.playlists == nil {
		lib.playlists = map[string]*music.Playlist{}
	}
	tracks := []music.Track{song("1", "甲"), song("2", "乙"), song("3", "丙")}
	for i := range tracks {
		tracks[i].Album.ImageURL = "https://example.test/cover.png"
	}
	pl := &music.Playlist{ID: "10", Name: "测试歌单", Tracks: tracks}
	lib.playlists[pl.ID] = pl
	a.route = route{page: pagePlaylist, src: "fake", id: pl.ID}
	return a, pl
}

// 从歌单里点歌会记下来源，队列页显示「播放自」，点它回到歌单并定位。
func TestPlaySourceLinkReturnsToPlaylist(t *testing.T) {
	a, pl := sourceApp(t)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click(pl.Tracks[1].Name); err != nil {
		t.Fatal(err)
	}
	if src := a.playSource; src == nil || src.title != pl.Name || src.row != 1 || src.r != a.route {
		t.Fatalf("play source %+v, want %q row 1 on the playlist", src, pl.Name)
	}
	a.nowPlaying.Set(true)
	settled(tt)
	label := Tf("Playing from %s", pl.Name)
	// 来源入口在 ⋯ 里。
	if err := tt.Click(T("More")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if !tt.HasText(label) {
		t.Fatalf("the menu did not show where it plays from: %q", tt.Texts())
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.route != (route{page: pagePlaylist, src: "fake", id: pl.ID}) {
		t.Fatalf("went to %+v, want the playlist page", a.route)
	}
	if a.locate != nil {
		t.Fatal("the locate request was not used")
	}
}

// 播放全部也会记下来源，即使队列是从别的页开始播的。
func TestPlayQueueFromRecordsPage(t *testing.T) {
	a, pl := sourceApp(t)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click(T("Play All")); err != nil {
		t.Fatal(err)
	}
	if src := a.playSource; src == nil || src.title != pl.Name || src.r.page != pagePlaylist {
		t.Fatalf("play source %+v", src)
	}
}

// 搜索和歌单筛选里点歌只插播这一首，下一首接回原队列，保留原来的播放来源。
func TestPlayTrackFromSearchInsertsOne(t *testing.T) {
	for _, search := range []bool{true, false} {
		a := editTestApp()
		tracks := sourced(song("one", "Blue"), song("two", "Blue (Live)"))
		if search {
			a.route = route{page: pageSearch, src: "fake", query: "Blue", kind: music.SearchTracks}
			a.searches[a.route] = &searchData{res: music.SearchResult{Tracks: tracks}, page: paged{loaded: true}}
		} else {
			a.playlists["10"].Tracks = append(tracks, song("other", "Red"))
		}
		previous := &playSource{title: "Old list"}
		a.playSource = previous
		a.pl.Cue(sourced(song("current", "Current song"), song("later", "Next song")))
		tt := ui.NewTester(a.view, 880, 580)
		settled(tt)
		if !search {
			if err := tt.Click(T("Search Songs")); err != nil {
				t.Fatal(err)
			}
			settled(tt)
			tt.Type("Blue")
			settled(tt)
		}
		if err := tt.Click(tracks[1].Name); err != nil {
			t.Fatal(err)
		}
		assertUpcomingIDs(t, a, []string{"current", "two", "later"})
		if a.pl.Current().ID != "two" || a.playSource != previous {
			t.Fatal("点歌没有立即插播或改变了原队列来源")
		}
		a.pl.Next()
		if a.pl.Current().ID != "later" {
			t.Fatal("插播后没有接回原待播歌曲")
		}
	}
}

// 普通歌单和专辑从所点位置顺播，撤销恢复原队列、进度、随机模式和来源。
func TestPlayTrackFromCollectionUndo(t *testing.T) {
	for _, album := range []bool{false, true} {
		a := editTestApp()
		tracks := sourced(song("one", "Red"), song("two", "Blue"), song("three", "Green"))
		if album {
			a.route = route{page: pageAlbum, src: "fake", id: "20"}
			a.albums["20"] = &albumData{album: &music.AlbumPage{Album: music.Album{ID: "20", Name: "Colors"}, Tracks: tracks}}
		} else {
			a.playlists["10"].Tracks = tracks
		}
		previous := &playSource{title: "Old list"}
		a.playSource = previous
		a.pl.Cue(sourced(song("current", "Current song"), song("later", "Next song")))
		a.pl.Hold(42 * time.Second)
		a.pl.ToggleShuffle()
		tt := ui.NewTester(a.view, 1200, 800)
		settled(tt)
		if err := tt.Click("Blue"); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		assertUpcomingIDs(t, a, []string{"one", "two", "three"})
		if a.pl.Current().ID != "two" || a.pl.Shuffle() || a.playSource.r != a.route {
			t.Fatal("没有从所选位置开始顺播")
		}
		if err := tt.Click(T("Undo")); err != nil {
			t.Fatal(err)
		}
		assertUpcomingIDs(t, a, []string{"current", "later"})
		if a.playSource != previous || !a.pl.Shuffle() || !a.pl.Playing() || a.pl.Position() != 42*time.Second {
			t.Fatal("撤销没有恢复旧队列的来源、进度或播放模式")
		}
	}
}

// 缩放后专辑和喜欢列表曾沿用旧按钮宽度，切回大窗再缩小时仍须能随机播放当前列表。
func TestCollectionActionsResize(t *testing.T) {
	for _, page := range []pageKind{pagePlaylist, pageAlbum, pageLiked} {
		a := editTestApp()
		tracks := sourced(song("one", "Red"), song("two", "Blue"))
		switch page {
		case pagePlaylist:
			a.playlists["10"].Tracks = tracks
		case pageAlbum:
			a.route = route{page: pageAlbum, src: a.id, id: "20"}
			a.albums["20"] = &albumData{album: &music.AlbumPage{Album: music.Album{ID: "20", Name: "Colors"}, Tracks: tracks}}
		case pageLiked:
			a.route = route{page: pageLiked, src: a.id}
			a.likedList, a.likedPaged.loaded = tracks, true
		}
		tt := ui.NewTester(a.view, 880, 580)
		width := func(w, h float32) float32 {
			tt.Resize(w, h)
			settled(tt)
			button, ok := tt.Find(T("Shuffle"))
			if !ok {
				t.Fatalf("page %v: missing shuffle", page)
			}
			return button.W
		}
		small := width(880, 580)
		if wide := width(1180, 780); wide <= small || width(880, 580) != small {
			t.Errorf("page %v: shuffle didn't reflow, widths %.0f and %.0f", page, small, wide)
			continue
		}
		clickShortcut(t, tt, T("Shuffle"))
		if cur := a.pl.Current(); cur == nil || !a.pl.Shuffle() || len(a.pl.Queue()) != len(tracks) || cur.ID != "one" && cur.ID != "two" {
			t.Fatalf("page %v: wrong shuffle target %+v", page, cur)
		}
	}
}

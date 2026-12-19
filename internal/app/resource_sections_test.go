package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 歌手区块显示在专辑下方，点击相似歌手会进入对应歌手页。
func TestArtistResourceSections(t *testing.T) {
	a := newTestApp()
	a.artists["artist"] = &artistData{page: &music.ArtistPage{
		Artist:   music.Artist{ID: "artist", Name: "主唱"},
		Tracks:   []music.Track{song("first", "初雪")},
		Albums:   []music.Album{{ID: "album", Name: "专辑"}},
		Sections: []music.Section{{Title: "相似歌手", Artists: []music.Artist{{ID: "similar", Name: "相似歌手甲"}}}},
	}}
	a.artists["similar"] = &artistData{page: &music.ArtistPage{Artist: music.Artist{ID: "similar", Name: "相似歌手甲"}}}
	a.open(route{page: pageArtist, id: "artist"})
	tt := ui.NewTester(a.view, 1200, 900)
	settled(tt)
	if _, ok := tt.Find("相似歌手甲"); ok {
		t.Fatal("相似歌手出现在专辑标签页之前")
	}
	if err := tt.Click(T("Albums")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if _, ok := tt.Find("相似歌手甲"); !ok {
		t.Fatalf("专辑下没有相似歌手区块：%q", tt.Texts())
	}
	if err := tt.Click("相似歌手甲"); err != nil {
		t.Fatal(err)
	}
	if a.route != (route{page: pageArtist, src: "fake", id: "similar"}) {
		t.Fatalf("相似歌手打开到 %+v", a.route)
	}
}

// 歌单推荐区块在曲目之后显示并进入目标歌单，搜索时自动续查没载入的歌。
func TestPlaylistResourceSectionsAndSearch(t *testing.T) {
	a := editTestApp()
	pl := a.playlists["10"]
	pl.Tracks = []music.Track{song("first", "清晨"), song("second", "晚风")}
	pl.TrackCount = 3
	pl.Sections = []music.Section{{Title: "相关歌单", Playlists: []music.Playlist{{ID: "related", Name: "相关歌单甲"}}}}
	a.playlists["related"] = &music.Playlist{ID: "related", Name: "相关歌单甲", Tracks: []music.Track{song("related-track", "推荐曲目")}}
	ch := posts(a)
	fake(a).playlistTracks = func(id string, offset int) (*music.Page, error) {
		if id != "10" || offset != 2 {
			t.Errorf("请求歌单 %q offset=%d", id, offset)
		}
		return &music.Page{Tracks: []music.Track{song("more", "更多曲目")}}, nil
	}
	tt := ui.NewTester(a.view, 1200, 900)
	settled(tt)
	if _, ok := tt.Find("相关歌单甲"); !ok {
		t.Fatalf("曲目下没有相关歌单区块：%q", tt.Texts())
	}
	if err := tt.Click("相关歌单甲"); err != nil {
		t.Fatal(err)
	}
	if a.route != (route{page: pagePlaylist, src: "fake", id: "related"}) {
		t.Fatalf("相关歌单打开到 %+v", a.route)
	}
	a.open(route{page: pagePlaylist, src: "fake", id: "10"})
	settled(tt)
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("更多")
	settled(tt)
	if tt.HasText("相关歌单甲") {
		t.Fatal("搜索态渲染了普通歌单推荐区块")
	}
	until(t, ch, func() bool { return len(pl.Tracks) == 3 })
	settled(tt)
	if err := tt.Click("更多曲目"); err != nil {
		t.Fatal(err)
	}
	if q := a.pl.Queue(); len(q) != 1 || q[0].ID != "more" {
		t.Fatalf("搜索点播队列为 %v", q)
	}
}

// 设置 MM_FRAMES 后保存歌手专辑后区块与歌单曲目后区块，供目视验收。
func TestResourceSectionsFrames(t *testing.T) {
	dir := framesDir(t)
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(language) })

	a := newTestApp()
	a.artists["artist"] = &artistData{page: &music.ArtistPage{
		Artist:   music.Artist{ID: "artist", Name: "北方的夜", ImageURL: "cover:2"},
		Tracks:   framesTracks(a)[:1],
		Albums:   []music.Album{{ID: "album", Name: "极光", ImageURL: "cover:1"}},
		Sections: []music.Section{{Title: "相似歌手", Artists: []music.Artist{{ID: "similar", Name: "The Polar Lights"}}}},
	}}
	a.artists["artist"].page.Sections[0].Artists[0].ImageURL = "cover:0"
	a.open(route{page: pageArtist, id: "artist"})
	tt := ui.NewTester(a.view, 1200, 900)
	settled(tt)
	if err := tt.Click(T("Albums")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Scroll(ui.Point{X: 750, Y: 630}, 0, 180)
	settled(tt)
	saveFrame(t, dir, "artist-sections.png", tt.Image())

	a = newTestApp()
	a.playlists["10"] = &music.Playlist{
		ID: "10", Name: "通勤", Tracks: []music.Track{song("1", "一张相片", "林宥嘉")},
		Sections: []music.Section{{Title: "相关歌单", Playlists: []music.Playlist{{ID: "20", Name: "夜间漫步"}}}},
	}
	a.route = route{page: pagePlaylist, src: "fake", id: "10"}
	tt = ui.NewTester(a.view, 1200, 900)
	settled(tt)
	saveFrame(t, dir, "playlist-sections.png", tt.Image())
}

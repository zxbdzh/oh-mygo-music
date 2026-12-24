package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 分栏后左侧播放仍应使用右侧查找的结果，窗口缩放后也不能重新播放整张歌单。
func TestDetailPanelFilteredPlay(t *testing.T) {
	a := editTestApp()
	pl := a.playlists["10"]
	pl.Tracks = framesTracks(a)
	pl.ImageURL, pl.TrackCount = "cover:0", len(pl.Tracks)
	tt := ui.NewTester(a.view, 1240, 760)
	settled(tt)
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("slow tide")
	settled(tt)
	tt.Resize(880, 580)
	settled(tt)
	tt.Resize(1440, 900)
	settled(tt)
	if err := tt.Click(Tf("Play %s", i18n.Songs(1))); err != nil {
		t.Fatal(err)
	}
	if q := a.pl.Queue(); len(q) != 1 || q[0].ID != "2" {
		t.Fatalf("played %v, want only Slow Tide", q)
	}
}

// 短歌名悬停时曾在上一行弹出重复标题，只有被截断时才需要展开，点歌仍应命中原行。
func TestDetailTitleHoverAndPick(t *testing.T) {
	a, pl := sourceApp(t)
	pl.Tracks[1].Name = "A very long recording title that cannot fit in the title column of a narrow playlist"
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	for i, tr := range pl.Tracks {
		row, ok := tt.AccessByRole(ui.RoleGroup, tr.Name)
		if !ok || row.Offscreen || row.Description == "" {
			t.Fatalf("missing song row or playback description for %q", tr.Name)
		}
		point := row.Bounds.Center()
		tt.MoveTo(point)
		settled(tt)
		if _, shown := tt.AccessByRole(ui.RoleTooltip, ""); shown != (i == 1) {
			t.Fatalf("unexpected tooltip visibility for %q: %t", tr.Name, shown)
		}
		if i == 2 {
			tt.ClickAt(point)
			if got := a.pl.Current(); got == nil || got.ID != tr.ID {
				t.Fatalf("clicked %q, now playing %+v", tr.Name, got)
			}
		}
	}
}

// 推荐曾按整窗宽度翻页，缩窄后右栏最末的卡片会跑出视野。
func TestDetailRelatedAfterResize(t *testing.T) {
	a, pl := sourceApp(t)
	pl.ImageURL = framesTracks(a)[0].Album.ImageURL
	var related []music.Playlist
	for _, id := range []string{"A", "B", "C", "D"} {
		related = append(related, music.Playlist{ID: id, Name: "Related " + id})
	}
	pl.Sections = []music.Section{{Title: "Related", Pager: true, Playlists: related}}
	a.playlists["D"] = &related[3]
	tt := ui.NewTester(a.view, 2560, 1392)
	settled(tt)
	tt.Resize(1240, 800)
	settled(tt)
	tt.Key(0, ui.KeyRight)
	settled(tt)
	clickShortcut(t, tt, "Related D")
	if a.route.page != pagePlaylist || a.route.id != "D" {
		t.Fatalf("opened %+v after resize", a.route)
	}
}

// 歌手从副标题移入独立列后，点击仍应打开歌手，不能落到歌曲行而开始播放。
func TestDetailArtistAfterResize(t *testing.T) {
	a, pl := sourceApp(t)
	pl.ImageURL = framesTracks(a)[0].Album.ImageURL
	artist := music.Artist{ID: "duet", Name: "Artist in row"}
	pl.Tracks[1].Artists = []music.Artist{artist}
	a.artists[artist.ID] = &artistData{page: &music.ArtistPage{Artist: artist}}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	for _, w := range []float32{1180, 1240, 1600, 1320, 2560} {
		tt.Resize(w, 800)
		settled(tt)
		// 旧分栏阈值在 1192，加宽后反而没法按歌手列点进详情。
		if _, ok := tt.Find(T("Artist")); !ok {
			t.Fatalf("artist column lost at %.0f", w)
		}
	}
	column, ok := tt.Find(T("Artist"))
	row, visible := tt.AccessByRole(ui.RoleGroup, pl.Tracks[1].Name)
	if !ok || !visible || row.Offscreen {
		t.Fatal("song or artist column missing after resize")
	}
	// 按表头与曲目行的交点点击，歌手仍留在副标题或与表头错位时能复现误播。
	tt.ClickAt(ui.Point{X: column.X + 5, Y: row.Bounds.Center().Y})
	if a.route.page != pageArtist || a.route.id != artist.ID || a.pl.Current() != nil {
		t.Fatalf("opened %+v, playing %+v", a.route, a.pl.Current())
	}
}

// 歌手页操作曾换行撑出首屏，缩回小窗后仍应能直接点到第五首。
func TestArtistPickAfterResize(t *testing.T) {
	a := newTestApp()
	tracks := framesTracks(a)
	artist := tracks[0].Artists[0]
	artist.ImageURL = tracks[0].Album.ImageURL
	a.artists[artist.ID] = &artistData{page: &music.ArtistPage{Artist: artist, Tracks: tracks, Albums: []music.Album{tracks[0].Album}}}
	a.open(route{page: pageArtist, id: artist.ID})
	tt := ui.NewTester(a.view, 2560, 1392)
	settled(tt)
	tt.Resize(880, 580)
	settled(tt)
	row, ok := tt.AccessByRole(ui.RoleGroup, tracks[4].Name)
	if !ok || row.Offscreen || row.Bounds.Y+row.Bounds.H > 580-playerBarHeight {
		t.Fatalf("fifth song obscured by player bar: %+v", row.Bounds)
	}
	tt.ClickAt(row.Bounds.Center())
	if tr := a.pl.Current(); tr == nil || tr.ID != tracks[4].ID {
		t.Fatalf("picked the fifth song, playing %+v", tr)
	}
}

// 从小窗放大后，搜索网格曾沿用原列数，末张专辑仍留在可见区域之外。
func TestAlbumSearchPickAfterResize(t *testing.T) {
	a := newTestApp()
	var albums []music.Album
	for i := range 12 {
		al := music.Album{ID: fmt.Sprint(i), Name: fmt.Sprintf("Album %02d", i)}
		albums = append(albums, al)
		a.albums[al.ID] = &albumData{album: &music.AlbumPage{Album: al}}
	}
	r := route{page: pageSearch, src: a.id, query: "Album", kind: music.SearchAlbums}
	a.searches[r] = &searchData{res: music.SearchResult{Albums: albums}, page: paged{loaded: true}}
	a.open(r)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	tt.Resize(2560, 1392)
	settled(tt)
	last := albums[len(albums)-1]
	card := find(t, tt, last.Name)
	if card.Y+card.H > 1392-playerBarHeight {
		t.Fatalf("last album outside the enlarged viewport: %+v", card)
	}
	tt.ClickAt(card.Center())
	if a.route.page != pageAlbum || a.route.id != last.ID {
		t.Fatalf("opened %+v from the last album", a.route)
	}
}

// 缺页和未知时长不能给出误导性的合计。
func TestDetailDuration(t *testing.T) {
	tracks := []music.Track{{Duration: 180000}, {Duration: 240000}}
	if got := detailDuration(2, tracks); got == "" || got != formatListenDuration(420000) {
		t.Fatalf("duration = %q", got)
	}
	if detailDuration(3, tracks) != "" {
		t.Fatal("total includes a missing page")
	}
	tracks[1].Duration = 0
	if detailDuration(2, tracks) != "" {
		t.Fatal("total includes a track of unknown duration")
	}
}

// 专辑筛选中点歌只插播匹配项，下一首仍从旧队列播放。
func TestDetailAlbumFilterInsert(t *testing.T) {
	a := newTestApp()
	tracks := framesTracks(a)
	album := tracks[0].Album
	a.albums[album.ID] = &albumData{album: &music.AlbumPage{Album: album, Tracks: tracks}}
	a.route = route{page: pageAlbum, src: a.id, id: album.ID}
	a.pl.Cue(sourced(song("now", "Before"), song("later", "After")))
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("slow tide")
	settled(tt)
	if err := tt.Click(tracks[1].Name); err != nil {
		t.Fatal(err)
	}
	assertUpcomingIDs(t, a, []string{"now", tracks[1].ID, "later"})
}

// 核对详情栏在横排、分栏和明暗主题中的操作、封面和文字。
func TestDetailFrames(t *testing.T) {
	dir := framesDir(t)
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(language) })
	for _, page := range []string{"playlist", "album", "artist", "liked", "show", "similar"} {
		a := newTestApp()
		tracks := framesTracks(a)
		tracks[0].Name += " (Live)"
		ar := tracks[0].Artists[0]
		ar.ImageURL = "cover:2"
		al := tracks[0].Album
		al.ImageURL, al.Artists, al.Released = "cover:1", []music.Artist{ar}, "2024-03-01"
		switch page {
		case "playlist":
			a.playlists["10"] = &music.Playlist{ID: "10", Name: "午夜航线", Owner: "Alex", Description: "沿着海岸慢慢开，听一张适合夜色和长途旅行的歌单。", ImageURL: "cover:0", Tracks: tracks}
			a.route = route{page: pagePlaylist, src: "fake", id: "10"}
		case "album":
			a.albums[al.ID] = &albumData{album: &music.AlbumPage{Album: al, Tracks: tracks}}
			a.route = route{page: pageAlbum, src: "fake", id: al.ID}
		case "artist":
			a.artists[ar.ID] = &artistData{page: &music.ArtistPage{Artist: ar, Tracks: tracks, Albums: []music.Album{al}}}
			a.route = route{page: pageArtist, src: "fake", id: ar.ID}
		case "liked":
			tracks[3].Album.ImageURL = "cover:3"
			giveCover(a, "cover:3", coverImage(a.pal.accent, a.pal.muted))
			a.likedList, a.likedPaged.loaded = tracks, true
			a.route = route{page: pageLiked, src: a.id}
		case "show":
			a.shows["daily"] = &showData{show: &music.Show{ID: "daily", Name: "城市里的声音", Publisher: "午夜电台", ImageURL: "cover:0", EpisodeCount: len(tracks)}, episodes: tracks, page: paged{loaded: true}}
			a.route = route{page: pageShow, src: a.id, id: "daily"}
		case "similar":
			a.similar["seed"] = &similarData{seed: tracks[0], tracks: tracks[1:], loaded: true}
			a.route = route{page: pageSimilar, src: a.id, id: "seed"}
		}
		tt := ui.NewTester(a.view, 1240, 760)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		for _, size := range [][2]int{{1243, 790}, {760, 580}, {1440, 900}, {880, 580}} {
			tt.Resize(float32(size[0]), float32(size[1]))
			tt.SetDark(size[0] == 1440)
			settled(tt)
			saveFrame(t, dir, fmt.Sprintf("%s-%d.png", page, size[0]), tt.Image())
		}
	}
}

// 窄窗歌单不显示专辑列：与歌手列同进退，同一行不再出现两套层级。
func TestNarrowPlaylistDropsTheAlbumColumn(t *testing.T) {
	a := editTestApp()
	tr := song("1", "一张相片", "林宥嘉")
	tr.Album = music.Album{ID: "9", Name: "迷跡波"}
	a.playlists["10"].Tracks = []music.Track{tr}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if r, ok := tt.Find(tr.Album.Name); ok {
		t.Fatalf("880 wide: the album column is still shown at %+v", r)
	}
	tt.Resize(1600, 580)
	settled(tt)
	if _, ok := tt.Find(tr.Album.Name); !ok {
		t.Fatal("1600 wide: the album column is gone")
	}
}

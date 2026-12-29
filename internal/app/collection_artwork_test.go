package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 以前保存快照时把网易云尺寸模板当成签名丢弃，重启后大封面和曲目缩略图一起消失。
func TestCacheArtworkTemplates(t *testing.T) {
	base := "https://p1.music.126.net/example/cover.jpg"
	for _, template := range []string{"{size}y{size}", "%7Bsize%7Dy%7Bsize%7D"} {
		raw := base + "?param=" + template
		tr := song("1", "One", "Artist")
		tr.Album.ImageURL, tr.Artists[0].ImageURL, tr.URL = raw, raw, raw
		got := cachedTracks([]music.Track{tr})[0]
		for _, cover := range []string{got.Album.ImageURL, got.Artists[0].ImageURL} {
			if fetchURL(sized(cover, 96)) != base+"?param=96y96" || fetchURL(sized(cover, 240)) != base+"?param=240y240" {
				t.Fatal("lost a public artwork template")
			}
		}
		if got.URL != "" || tr.Album.ImageURL != raw || tr.Artists[0].ImageURL != raw {
			t.Fatal("changed live data or relaxed song URL privacy")
		}
	}
	if got := cachedArtworkURL(base + "?signature=private&param=%7Bsize%7Dy%7Bsize%7D#private"); got != base+"?param=%7Bsize%7Dy%7Bsize%7D" {
		t.Fatal("did not isolate the resize template")
	}
	for _, raw := range []string{base + "?signature=private", base + "?param=private", "https://user@p1.music.126.net/a?param={size}y{size}", "https://p1.music.126.net.example.org/a?param={size}y{size}", "file:///private"} {
		if got := cachedTracks([]music.Track{{Album: music.Album{ImageURL: raw}}}); got[0].Album.ImageURL != "" {
			t.Fatal("saved an untrusted address")
		}
	}
}

// 自建和收藏歌单重排后，侧栏、详情和添加面板应共用新首曲；单独换封面不重查曲目。
func TestPlaylistCoverFollowsOrder(t *testing.T) {
	a, src, ch := orderTestApp()
	a.mine = a.mine[:2] // 只展示两张自建和一张收藏歌单。
	tracks := framesTracks(a)[:3]
	for i := range tracks {
		tracks[i].Source = a.id
	}
	first, second, custom := tracks[0].Album.ImageURL, tracks[1].Album.ImageURL, tracks[2].Album.ImageURL
	pl := a.playlists["10"]
	pl.Tracks, pl.ImageURL = tracks[:2], first
	a.mine[0].ImageURL, a.mine[1].ImageURL = first, custom
	a.indexPlaylistDetail(a.library, pl)
	a.indexPlaylistDetail(a.library, &music.Playlist{ID: "11", Tracks: tracks[:1]})
	a.locations.opened[pl.ID] = true
	saved := &a.saved[0]
	saved.ImageURL, saved.TrackCount = second, 2
	a.indexPlaylistDetail(a.library, &music.Playlist{ID: saved.ID, Tracks: tracks[:2]})
	a.mine[0].OrderRevision = "r2"
	src.read = func(string, []string, bool) (*music.PlaylistOrder, error) {
		return &music.PlaylistOrder{IDs: []string{"2", "1"}}, nil
	}
	a.syncPlaylistIndex(a.library)
	until(t, ch, func() bool { return !a.locations.busy })
	if a.playlistDisplay(&a.mine[0]).ImageURL != second || a.playlistDisplay(pl).ImageURL != second || playlistPickChoices(a.library, "")[0].ImageURL != second {
		t.Fatal("reordered playlist still shows the old first track")
	}
	if a.playlistDisplay(saved).ImageURL != first || saved.ImageURL != second || a.mine[0].ImageURL != first {
		t.Fatal("saved playlist not updated or source data mutated")
	}
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		previous := i18n.Language()
		i18n.SetLanguage(i18n.Chinese)
		defer i18n.SetLanguage(previous)
		src.info.Name = "网易云音乐"
		src.info.Navigation = []music.NavItem{{Builtin: "home"}}
		tt := ui.NewTester(a.view, 1080, 800)
		settled(tt)
		saveFrame(t, dir, "playlist-covers.png", tt.Image())
		a.openPlaylistPick(a.library, "", tracks[2])
		settled(tt)
		saveFrame(t, dir, "playlist-cover-picker.png", tt.Image())
	}
	a.mine[0].ImageURL = custom
	a.syncPlaylistIndex(a.library)
	if a.locations.busy || a.playlistDisplay(pl).ImageURL != custom || a.playlistDisplay(saved).ImageURL != first {
		t.Fatal("custom cover ignored, leaked to another playlist or refreshed tracks")
	}
}

// 旧快照按图片路径识别自动封面，删除旧首曲后重启仍能识别，清空和重新添加也要同步。
func TestPlaylistCoverRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	const cover = "https://p1.music.126.net/old.jpg?param=80y80"
	start := func(count int) *app {
		a, _, ch := orderTestApp()
		a.settings.path = path
		a.mine[0].ImageURL, a.mine[0].TrackCount = cover, count
		a.syncPlaylistIndex(a.library)
		runPost(t, ch)
		return a
	}
	a := start(2)
	tracks := a.playlists["10"].Tracks
	tracks[0].Album.ImageURL = "https://p3.music.126.net/old.jpg?param={size}y{size}"
	tracks[1].Album.ImageURL = "https://p3.music.126.net/new.jpg"
	old := membershipPage(a.library, nil, tracks, 2, 2)
	data, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(membershipPath(a.playlistIndexDir(a.library), "10"), data); err != nil {
		t.Fatal(err)
	}
	b := start(2)
	b.confirmPlaylistMember(b.library, "10", "1", false)
	<-b.playlistWriting
	c := start(1)
	if got := c.playlistDisplay(&c.mine[0]).ImageURL; got != tracks[1].Album.ImageURL {
		t.Fatal("deleted first cover returned after restart")
	}
	c.confirmPlaylistMember(c.library, "10", "2", false)
	if c.playlistDisplay(&c.mine[0]).ImageURL != "" {
		t.Fatal("empty playlist kept deleted cover")
	}
	c.confirmPlaylistMembers(c.library, "10", map[string]bool{"2": true}, true, tracks[1])
	<-c.playlistWriting
	if c.playlistDisplay(&c.mine[0]).ImageURL != tracks[1].Album.ImageURL {
		t.Fatal("adding the first song did not restore artwork")
	}
}

// 普通歌单和喜欢列表走不同的缓存入口；只在打开对应的旧歌单时修复一次。
func TestNeteasePlaylistCoverUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	var reads atomic.Int32
	start := func() (*app, chan func()) {
		a := editTestApp()
		a.id, fake(a).info.ID, a.route.src = "netease", "netease", "netease"
		a.mineLoaded, a.settings.path = true, path
		a.mine[1].TrackCount = 1
		fake(a).playlist = func(pid string) (*music.Playlist, error) {
			reads.Add(1)
			tr := song("1", "One")
			tr.Album.ImageURL = "https://p3.music.126.net/test/a.jpg?param={size}y{size}"
			return &music.Playlist{ID: pid, Tracks: []music.Track{tr}, TrackCount: 1}, nil
		}
		return a, posts(a)
	}
	a, ch := start()
	row := membershipPage(a.library, nil, []music.Track{song("1", "One")}, 1, 1)
	row.Artwork = false
	old, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(membershipPath(a.playlistIndexDir(a.library), "11"), old); err != nil {
		t.Fatal(err)
	}
	a.syncPlaylistIndex(a.library)
	runPost(t, ch)
	if a.locations.busy || reads.Load() != 0 {
		t.Fatal("preload should only read local data")
	}
	a.open(route{page: pagePlaylist, id: "11"})
	until(t, ch, func() bool { return !a.locations.busy })
	if !a.membership("11").Artwork || a.playlistWriting == nil {
		t.Fatal("old playlist was not repaired")
	}
	<-a.playlistWriting
	b, ch := start()
	b.open(route{page: pagePlaylist, id: "11"})
	runPost(t, ch)
	if b.locations.busy || reads.Load() != 1 || b.playlists["11"].Tracks[0].Album.ImageURL == "" {
		t.Fatal("repeated or lost the artwork repair")
	}
}

// 从旧版无封面快照进入时仅修复一次，修复前可浏览，重启保留缩略图和拼图而不再请求列表。
func TestNeteaseCoverCacheUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	var reads atomic.Int32
	start := func() (*app, chan func()) {
		a := editTestApp()
		a.settings.path = path
		a.id, fake(a).info.ID, a.route.src = "netease", "netease", "netease"
		a.mineLoaded = true
		a.mine = []music.Playlist{{ID: "fixed", Name: "我喜欢的音乐", Mine: true, Fixed: true, TrackCount: 4}}
		ch := posts(a)
		return a, ch
	}
	a, ch := start()
	tracks := framesTracks(a)[:4]
	for i := range tracks {
		tracks[i].Source, tracks[i].Album.ImageURL = a.id, ""
	}
	old, err := json.Marshal(map[string]any{"tracks": tracks, "total": 4, "fixed": map[string]int{"fixed": 4}})
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(filepath.Join(a.playlistIndexDir(a.library), "liked.json"), old); err != nil {
		t.Fatal(err)
	}
	fresh := append([]music.Track(nil), tracks...)
	for i := range fresh {
		fresh[i].Album.ImageURL = fmt.Sprintf("https://p2.music.126.net/test/%d.jpg?param=%%7Bsize%%7Dy%%7Bsize%%7D", i)
	}
	fake(a).liked = func(offset int) (*music.Page, error) {
		reads.Add(1)
		return &music.Page{Tracks: fresh, Total: 4}, nil
	}
	a.open(route{page: pagePlaylist, id: "fixed"})
	runPost(t, ch)
	if len(a.likedList) != 4 || !a.likedFresh {
		t.Fatal("old rows missing or repair not started")
	}
	runPost(t, ch)
	<-a.playlistWriting
	b, ch := start()
	fake(b).liked = fake(a).liked
	b.restoreLikedCache(b.library)
	runPost(t, ch)
	b.open(route{page: pagePlaylist, id: "fixed"})
	if len(b.likedList) != 4 || b.likedFresh || b.likedPaged.loading || reads.Load() != 1 {
		t.Fatal("repeated the repair")
	}
	for i, tr := range b.likedList {
		if fetchURL(sized(tr.Album.ImageURL, 96)) != fmt.Sprintf("https://p2.music.126.net/test/%d.jpg?param=96y96", i) {
			t.Fatal("restored wrong cover")
		}
	}
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		previous := i18n.Language()
		i18n.SetLanguage(i18n.Chinese)
		defer i18n.SetLanguage(previous)
		for i, tr := range b.likedList {
			giveCover(b, tr.Album.ImageURL, coverImage(style.RGB(24+uint8(i)*52, 90, 180), style.RGB(230, 70+uint8(i)*46, 80)))
		}
		tt := ui.NewTester(b.view, 1180, 780)
		settled(tt)
		saveFrame(t, dir, "liked-cover-restored.png", tt.Image())
	}
}

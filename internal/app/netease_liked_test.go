package app

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/music"
)

// 网易云 0.6.20 导航不含内置 liked，实际入口是个人歌单中的 specialType=5。
func TestNeteaseLikedSidebar(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	var details, pages, hearts atomic.Int32
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	start := func() (*app, *ui.Tester, chan func()) {
		a := newTestApp()
		f := fake(a)
		f.info.ID, a.id = "netease", "netease"
		f.info.Navigation = []music.NavItem{{Builtin: "home"}, {Builtin: "stations"}, {Page: "charts", Title: "Charts"}, {Builtin: "savedAlbums"}, {Builtin: "shows"}}
		a.account = &music.Account{ID: "private-listener"}
		a.mineLoaded = true
		a.mine = []music.Playlist{{ID: "private-list", Name: "Pinned Heart", Mine: true, Fixed: true, TrackCount: 2}}
		a.settings.path = path
		a.route = route{page: pageHome, src: a.id}
		f.playlist = func(string) (*music.Playlist, error) {
			details.Add(1)
			return nil, music.ErrUnavailable
		}
		f.liked = func(offset int) (*music.Page, error) {
			pages.Add(1)
			if offset == 0 {
				return &music.Page{Tracks: []music.Track{song("private-song", "First")}, More: true, Total: 2}, nil
			}
			return &music.Page{Tracks: []music.Track{song("second", "Last")}, Total: 2}, nil
		}
		f.isLiked = func([]string) (map[string]bool, error) {
			hearts.Add(1)
			return nil, music.ErrUnavailable
		}
		ch := posts(a)
		tt := ui.NewTester(a.view, 1180, 840)
		settled(tt)
		if err := tt.Click("Pinned Heart"); err != nil {
			t.Fatal(err)
		}
		if a.route.page != pageLiked {
			t.Fatalf("fixed playlist opened %v", a.route)
		}
		until(t, ch, func() bool { return a.likedComplete() })
		settled(tt)
		return a, tt, ch
	}
	a, tt, _ := start()
	if !a.liked["second"] || pages.Load() != 2 || a.playlistWriting == nil {
		t.Fatalf("missing full snapshot: pages=%d", pages.Load())
	}
	<-a.playlistWriting
	if _, err := os.Stat(filepath.Join(a.playlistIndexDir(a.library), "liked.json")); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, "netease-liked.png", tt.Image())
	}
	a.back()
	a.likedAt = time.Time{}
	a.open(route{page: pagePlaylist, id: "private-list"})
	if a.route.page != pageLiked || a.likedFresh || a.likedPaged.loading {
		t.Fatal("reopening started another scan")
	}
	b, _, _ := start()
	b.queuePlaylist(b.library, "private-list")
	if len(b.pl.Queue()) != 2 || details.Load() != 0 || pages.Load() != 2 || hearts.Load() != 0 {
		t.Fatalf("requests: playlist=%d liked=%d hearts=%d", details.Load(), pages.Load(), hearts.Load())
	}
	var trace string
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, "[collection]") {
			trace += line + "\n"
		}
	}
	if strings.Contains(trace, "private-") || strings.Count(trace, "op=liked.page via=plugin") != 2 || !strings.Contains(trace, "via=memory") || !strings.Contains(trace, "via=disk offset=0 count=2 ok=true") {
		t.Fatal("collection diagnostics missing or exposing identities")
	}
}

// 同名歌单、其他人的固定歌单、别的平台及无喜欢能力的插件都保留普通歌单入口。
func TestNeteaseLikedRouteScope(t *testing.T) {
	a := editTestApp()
	lib := a.library
	lib.mine = []music.Playlist{{ID: "fixed", Fixed: true, Mine: true}, {ID: "normal", Name: "Liked Songs", Mine: true}}
	lib.saved = []music.Playlist{{ID: "other", Fixed: true, Saved: true}}
	if lib.neteaseLikedPlaylist("fixed") {
		t.Fatal("another source was redirected")
	}
	lib.id = "netease"
	if lib.neteaseLikedPlaylist("other") || lib.neteaseLikedPlaylist("normal") || !lib.neteaseLikedPlaylist("fixed") {
		t.Fatal("wrong ownership or fixed status")
	}
	lib.account = nil
	if lib.neteaseLikedPlaylist("fixed") {
		t.Fatal("unconfirmed listener got the previous collection")
	}
	lib.account = &music.Account{ID: "1"}
	delete(lib.caps, "liked")
	if lib.neteaseLikedPlaylist("fixed") {
		t.Fatal("missing liked capability")
	}
}

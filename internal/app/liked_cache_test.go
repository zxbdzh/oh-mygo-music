package app

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 读过的分页在重启后能直接展示，滚动只取缺页；读完整表后换歌不再重新问红心。
func TestLikedCachePages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	first, second := song("1", "First"), song("2", "Next")
	first.Album.ImageURL = "https://covers.example/art.jpg"
	first.URL = "https://example.org/song?private=discard"
	var calls, hearts atomic.Int32
	start := func() (*app, chan func()) {
		a := editTestApp()
		a.library.accountAsked = true
		a.settings.path = path
		fake(a).liked = func(offset int) (*music.Page, error) {
			calls.Add(1)
			if offset == 0 {
				return &music.Page{Tracks: []music.Track{first}, More: true, Total: 2}, nil
			}
			return &music.Page{Tracks: []music.Track{second}, Total: 2}, nil
		}
		fake(a).isLiked = func([]string) (map[string]bool, error) {
			hearts.Add(1)
			return nil, music.ErrUnavailable
		}
		return a, posts(a)
	}
	a, ch := start()
	a.open(route{page: pageLiked})
	runPost(t, ch) // 磁盘未命中，第一页已经发出，尚未处理回包。
	a.pauseLikedScan(a.library)
	until(t, ch, func() bool { return a.likedCache.scanPaused && a.likedPaged.loaded })
	<-a.playlistWriting
	data, err := os.ReadFile(filepath.Join(a.playlistIndexDir(a.library), "liked.json"))
	if err != nil || strings.Contains(string(data), "private") || a.likedList[0].URL != first.URL || !a.likedPaged.more {
		t.Fatal("cache leaked temporary parameters, changed the live track, or lost the unscanned-page marker")
	}
	b, ch := start()
	b.open(route{page: pageLiked})
	until(t, ch, func() bool { return b.likedComplete() })
	if !b.isLiked(&first) || b.likedList[0].Album.ImageURL != first.Album.ImageURL || calls.Load() != 2 {
		t.Fatal("did not restore the first page and fetch only the remaining page")
	}
	<-b.playlistWriting
	c, ch := start()
	c.restoreLikedCache(c.library)
	runPost(t, ch)
	c.likedAt = time.Time{}
	c.likeChecked[second.ID] = time.Now().Add(-time.Hour)
	c.open(route{page: pageLiked})
	absent := song("absent", "Absent")
	c.wantLike(&second)
	c.wantLike(&absent)
	c.askLikes()
	if c.likedFresh || c.likedPaged.loading || !c.isLiked(&second) || c.isLiked(&absent) || len(c.likesPending) != 0 || calls.Load() != 2 || hearts.Load() != 0 {
		t.Fatal("opening the saved list or changing songs repeated a network check")
	}
	other, ch := start()
	other.account = &music.Account{ID: "second"}
	other.library.accountAsked = true
	other.restoreLikedCache(other.library)
	runPost(t, ch)
	if other.likedPaged.loaded || other.isLiked(&first) {
		t.Fatal("loaded another listener's songs")
	}
}

// 喜欢和取消仅在成功后写盘，失败的乐观状态不能跨重启保留。
func TestLikedCacheWrites(t *testing.T) {
	a := editTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	ch := posts(a)
	a.loadLikedPage(a.library)
	until(t, ch, func() bool { return a.likedPaged.loaded })
	one, two := song("one", "A"), song("two", "B")
	for _, tr := range []*music.Track{&one, &two, &one} {
		a.toggleLike(tr)
		runPost(t, ch)
	}
	fake(a).like = func(string, bool) error { return music.ErrUnavailable }
	a.toggleLike(&two)
	runPost(t, ch)
	<-a.playlistWriting
	b := editTestApp()
	b.settings.path = a.settings.path
	ch = posts(b)
	b.loadLikedPage(b.library)
	runPost(t, ch)
	if len(b.likedList) != 1 || !b.isLiked(&two) || b.isLiked(&one) || b.likedPaged.total != 1 {
		t.Fatal("restored a failed write or lost a confirmed edit")
	}
}

// 数量变化自动更新，同数量换歌可立即手动刷新，失败不清空旧列表。
func TestLikedCacheRefresh(t *testing.T) {
	a := editTestApp()
	a.mineLoaded = true
	a.mine = []music.Playlist{{ID: "fixed", Mine: true, Fixed: true, TrackCount: 1}}
	ch := posts(a)
	fake(a).liked = func(int) (*music.Page, error) { return &music.Page{Tracks: []music.Track{song("old", "Old")}}, nil }
	a.open(route{page: pageLiked})
	runPost(t, ch)
	a.mine[0].TrackCount++
	fake(a).liked = func(int) (*music.Page, error) { return nil, music.ErrUnavailable }
	a.checkLikedCounts(a.library)
	runPost(t, ch)
	if len(a.likedList) != 1 || !a.liked["old"] || a.stale == nil {
		t.Fatal("failed refresh discarded the last good snapshot")
	}
	fake(a).liked = func(int) (*music.Page, error) {
		return &music.Page{Tracks: []music.Track{song("a", "A"), song("b", "B")}}, nil
	}
	a.freshenLiked(a.library)
	runPost(t, ch)
	if len(a.likedList) != 2 || a.liked["old"] || a.likedCache.stale {
		t.Fatalf("retry: loaded=%d stale=%v old=%v", len(a.likedList), a.likedCache.stale, a.liked["old"])
	}
	fake(a).liked = func(int) (*music.Page, error) {
		return &music.Page{Tracks: []music.Track{song("a", "A"), song("c", "C")}}, nil
	}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if err := tt.Click(T("Refresh Liked Songs")); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return !a.likedFresh })
	if !a.liked["c"] || a.liked["b"] {
		t.Fatal("manual refresh was throttled or left old hearts")
	}
}

// 在宽窄窗口核对喜欢列表的刷新入口和标题区。
func TestLikedCacheFrames(t *testing.T) {
	dir := framesDir(t)
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(previous)
	a := editTestApp()
	ch := posts(a)
	tracks := framesTracks(a)
	fake(a).liked = func(int) (*music.Page, error) { return &music.Page{Tracks: tracks}, nil }
	a.open(route{page: pageLiked})
	runPost(t, ch)
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "liked-compact.png", tt.Image())
	tt.Resize(1280, 820)
	settled(tt)
	saveFrame(t, dir, "liked.png", tt.Image())
}

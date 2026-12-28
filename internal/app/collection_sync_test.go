package app

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 一次旧的批量查询曾把喜欢页刚确认的红心改回空心。
func TestCollectionSyncLikedPageWinsOverPendingCheck(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	fake(a).isLiked = func([]string) (map[string]bool, error) { return map[string]bool{"1": false}, nil }
	fake(a).liked = func(int) (*music.Page, error) {
		return &music.Page{Tracks: []music.Track{song("1", "一")}}, nil
	}
	a.askLiked(a.library, []string{"1"})
	late := wait(t, ch, "heart check")
	before := a.likesRev.Peek()
	a.loadLikedPage(a.library)
	runPost(t, ch)
	if a.likesRev.Peek() == before {
		t.Error("player heart was not notified")
	}
	late()
	if !a.liked["1"] || a.likesPending["1"] {
		t.Fatalf("old check won: %v", a.liked)
	}
}

// 全量后台扫描和刷新都要沿用最后一页的总数。
func TestCollectionSyncLikedTotal(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	total := 2
	fake(a).liked = func(offset int) (*music.Page, error) {
		if offset == 0 {
			return &music.Page{Tracks: []music.Track{song("1", "一")}, More: true, Total: total}, nil
		}
		tracks := []music.Track{song("2", "二")}
		if total == 3 {
			tracks = append(tracks, song("3", "三"))
		}
		return &music.Page{Tracks: tracks, Total: total}, nil
	}
	a.loadLikedPage(a.library)
	until(t, ch, func() bool { return len(a.likedList) == 2 && !a.likedPaged.more && !a.likedPaged.loading })
	if a.likedPaged.total != 2 {
		t.Fatal("last page lost total")
	}
	total = 3
	a.likedAt = time.Time{}
	a.freshenLiked(a.library)
	until(t, ch, func() bool { return !a.likedFresh && !a.library.likedCache.refreshPending })
	if a.likedPaged.total != 3 {
		t.Fatal("multi-page refresh hid a changed total")
	}
	a.likedChanged(a.library, song("2", "二"), false)
	if a.likedPaged.total != 2 {
		t.Fatal("completed list did not update its exact total after unlike")
	}
	a.library.forget()
	if a.likedPaged.total != 0 {
		t.Fatal("forgotten account kept a total")
	}
}

// 首次打开喜欢页时，本地已点过喜欢的歌曲不能被当作第一页的分页偏移。
func TestCollectionSyncFirstPageAfterLike(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	a.likedList = []music.Track{song("1", "一")}
	fake(a).liked = func(offset int) (*music.Page, error) {
		if offset != 0 {
			return nil, errors.New("skipped first page")
		}
		return &music.Page{Tracks: []music.Track{song("2", "二"), song("1", "一")}}, nil
	}
	a.loadLikedPage(a.library)
	runPost(t, ch)
	if len(a.likedList) != 2 || a.likedList[0].ID != "2" {
		t.Fatalf("wrong first page: %v", a.likedList)
	}
}

// 未完成的取消喜欢不应被较早的列表刷新改回喜欢。
func TestCollectionSyncRefreshDuringUnlike(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	tr := song("1", "一")
	a.liked = map[string]bool{"1": true}
	a.likedList = []music.Track{tr}
	fake(a).liked = func(int) (*music.Page, error) {
		return &music.Page{Tracks: []music.Track{tr, song("2", "二")}}, nil
	}
	fake(a).like = func(string, bool) error { return nil }
	a.freshenLiked(a.library)
	late := wait(t, ch, "refresh")
	a.toggleLike(&tr)
	late()
	if a.liked["1"] {
		t.Error("refresh undid the click")
	}
	runPost(t, ch)
	if a.liked["1"] {
		t.Fatal("confirmed unlike stayed filled")
	}
}

// 别处取消收藏后，侧栏和已打开的详情页都应去掉标记。
func TestCollectionSyncPlaylistRemovedElsewhere(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	a.playlists["20"] = &music.Playlist{ID: "20", Saved: true}
	fake(a).playlists = func() ([]music.Playlist, error) { return nil, nil }
	a.loadMine(a.library)
	runPost(t, ch)
	if a.isSaved(a.playlists["20"]) {
		t.Fatal("detail still shows saved")
	}
}

// 旧账号取消收藏失败时不能把那张歌单恢复到新账号。
func TestCollectionSyncPlaylistSwitch(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	fake(a).save = func(string, bool) error { return errors.New("offline") }
	a.toggleSaved(a.saved[0])
	a.library.forget()
	a.account = &music.Account{ID: "2"}
	runPost(t, ch)
	if len(a.saved) != 0 {
		t.Fatal("old listener's playlist leaked")
	}
}

// 收藏列表加载中取消收藏，旧列表不能把成功写入的状态盖掉。
func TestCollectionSyncAlbumRace(t *testing.T) {
	a := catalogApp()
	ch := posts(a)
	a.account = &music.Account{ID: "1"}
	d := a.albums["8"]
	d.album.Album.Saved = true
	fake(a).savedAlbums = func(int) (*music.AlbumList, error) {
		return &music.AlbumList{Albums: []music.Album{{ID: "8"}}}, nil
	}
	fake(a).saveAlbum = func(string, bool) error { return nil }
	a.loadSavedAlbums(a.library)
	late := wait(t, ch, "albums")
	a.toggleAlbumSaved(a.library, d)
	runPost(t, ch)
	late()
	if a.savedAlbumsPaged.loaded || len(a.savedAlbums) != 0 || d.album.Album.Saved {
		t.Fatal("old list restored unsaved album")
	}
}

// 刷新返回相同曲目时也要修正此前读取失败的红心。
func TestCollectionSyncUnchangedListRepairsHeart(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	a.likedList = []music.Track{song("1", "一")}
	a.likedAt = time.Now().Add(-time.Minute)
	a.liked = map[string]bool{"1": false}
	a.likesFailed["1"] = true
	fake(a).liked = func(int) (*music.Page, error) { return &music.Page{Tracks: a.likedList}, nil }
	a.freshenLiked(a.library)
	runPost(t, ch)
	if !a.liked["1"] || a.likesFailed["1"] {
		t.Fatal("same list did not repair failed check")
	}
}

// 恢复窗口时复查播放音源的过期红心，不能查到正在浏览的另一个音源。
func TestCollectionSyncRefocusPlayer(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	a.mineAt, a.plAt["10"] = time.Now(), time.Now()
	src := newFakeSource("playing")
	lib := addFake(a, src)
	lib.account = &music.Account{ID: "listener"}
	lib.liked = map[string]bool{"7": true}
	lib.likeChecked["7"] = time.Now()
	src.isLiked = func([]string) (map[string]bool, error) { return map[string]bool{"7": false}, nil }
	a.pl.Cue([]music.Track{{ID: "7", Source: lib.id, Name: "Seven"}})
	a.pl.SetLyrics(nil)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.SetWindowActive(false)
	lib.likeChecked["7"] = time.Now().Add(-time.Minute)
	tt.SetWindowActive(true)
	tt.Frame()
	until(t, ch, func() bool { return !lib.liked["7"] })
	if _, found := a.liked["7"]; found {
		t.Error("changed the browsing source")
	}
}

// 收藏专辑重新打开时更新，而未翻到的专辑不能提前标为未收藏。
func TestCollectionSyncAlbumPaging(t *testing.T) {
	a := catalogApp()
	ch := posts(a)
	a.savedAlbums = []music.Album{{ID: "8"}}
	a.savedAlbumsPaged.loaded = true
	a.savedAlbumsAt = time.Now().Add(-time.Minute)
	al := &a.albums["8"].album.Album
	al.Saved = true
	fake(a).savedAlbums = func(offset int) (*music.AlbumList, error) {
		if offset == 0 {
			return &music.AlbumList{Albums: []music.Album{{ID: "9"}}, More: true}, nil
		}
		return &music.AlbumList{Albums: []music.Album{{ID: "10"}}}, nil
	}
	a.load(route{page: pageSavedAlbums, src: "fake"})
	runPost(t, ch)
	if !al.Saved || len(a.savedAlbums) != 1 || a.savedAlbums[0].ID != "9" {
		t.Fatal("partial refresh lost the detail state or appended to the old list")
	}
	a.loadSavedAlbums(a.library)
	runPost(t, ch)
	if al.Saved || len(a.savedAlbums) != 2 {
		t.Fatal("complete refresh did not clear the saved flag")
	}
}

// 取消收藏后才到的侧栏快照不能把歌单加回来。
func TestCollectionSyncPlaylistRace(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	fake(a).playlists = func() ([]music.Playlist, error) { return a.saved, nil }
	fake(a).save = func(string, bool) error { return nil }
	a.loadMine(a.library)
	late := wait(t, ch, "sidebar")
	a.toggleSaved(a.saved[0])
	runPost(t, ch)
	late()
	if len(a.saved) != 0 {
		t.Fatal("stale playlist snapshot restored the subscription")
	}
}

// 列表还没加载时取消了播放中的歌，先前的第一页即使晚到也不能再把它标成喜欢。
func TestCollectionSyncUnlikeBeforeFirstPage(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	tr := song("7", "七")
	a.liked = map[string]bool{"7": true}
	fake(a).liked = func(int) (*music.Page, error) { return &music.Page{Tracks: []music.Track{tr}}, nil }
	a.loadLikedPage(a.library)
	late := wait(t, ch, "first page")
	a.toggleLike(&tr)
	runPost(t, ch)
	fake(a).liked = func(int) (*music.Page, error) { return &music.Page{}, nil }
	late()
	until(t, ch, func() bool { return a.likedPaged.loaded })
	if a.liked["7"] || len(a.likedList) != 0 {
		t.Fatal("stale page restored the song")
	}
}

// 外部控制点喜欢时，旧的红心查询不能覆盖已经确认的写入。
func TestCollectionSyncAgentLike(t *testing.T) {
	a, ch := agentTestApp(t)
	a.pl.Cue([]music.Track{{ID: "7", Source: "fake", Name: "Seven"}})
	a.askLiked(a.library, []string{"7"})
	late := wait(t, ch, "heart check")
	if out, isErr := agentTool(t, a, ch, "like", "{}"); isErr {
		t.Fatal(out)
	}
	late()
	if !a.liked["7"] || a.likesPending["7"] {
		t.Fatal("old check undid the agent like")
	}
}

// 播放栏和喜欢页同时刷新，旧查询不能恢复刚被移出列表的歌曲。
func TestCollectionSyncRemovedWhileChecking(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	a.likedList = []music.Track{song("7", "七")}
	a.liked = map[string]bool{"7": true}
	fake(a).isLiked = func([]string) (map[string]bool, error) { return map[string]bool{"7": true}, nil }
	a.askLiked(a.library, []string{"7"})
	late := wait(t, ch, "old heart")
	fake(a).liked = func(int) (*music.Page, error) { return &music.Page{}, nil }
	fake(a).isLiked = nil
	a.freshenLiked(a.library)
	runPost(t, ch)
	late()
	if a.liked["7"] {
		t.Fatal("old check restored a removed song")
	}
	runPost(t, ch)
	if a.liked["7"] || a.likesPending["7"] {
		t.Fatal("did not resolve the new check")
	}
}

// 别处清空收藏后，首页以前会永久保留最后一张专辑。
func TestCollectionSyncHomeAlbumsCleared(t *testing.T) {
	a := catalogApp()
	ch := posts(a)
	a.account = &music.Account{ID: "1"}
	a.library.homeAlbums = []music.Album{{ID: "8"}}
	a.library.homeAlbumsAt = time.Now().Add(-time.Minute)
	fake(a).savedAlbums = func(int) (*music.AlbumList, error) { return &music.AlbumList{}, nil }
	a.loadHomeAlbums(a.library)
	runPost(t, ch)
	if len(a.library.homeAlbums) != 0 {
		t.Fatal("removed album stayed on home")
	}
}

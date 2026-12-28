package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 后台卡静默加入，操作只控制对应的扫描，换号不再显示旧任务。
func TestCollectionScanFrame(t *testing.T) {
	dir := framesDir(t)
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(prev)
	a := heartTestPlayer()
	a.preparePlaylistIndex(a.library)
	a.scanStatus(a.library, scanPlaylists, 5, 12, false, nil)
	a.likedCache.ready = true
	a.likedPaged = paged{loaded: true, more: true, total: 3000}
	a.likedList = framesTracks(a)
	a.setScanPaused(a.library, scanLikes, true)
	if a.backgroundTasksOpen {
		t.Fatal("scan opened the panel")
	}
	a.toggleBackgroundTasks()
	tt := ui.NewTester(a.view, 1080, 760)
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "collection-scans.png", tt.Image())
	if err := tt.Click(T("Pause check")); err != nil {
		t.Fatal(err)
	}
	if !a.scanPaused(a.library, scanPlaylists) {
		t.Fatal("button did not pause playlist scanning")
	}
	a.account = &music.Account{ID: "other"}
	if _, n := a.backgroundTaskCounts(); n != 0 {
		t.Fatal("old account tasks still visible")
	}
}

// 核对期间另一首歌写入，或分页仍有后续时，都不能据旧总数认定目标不在歌单里。
func TestPlaylistScanNeverWritesUnverified(t *testing.T) {
	for _, concurrent := range []bool{true, false} {
		a := heartTestPlayer()
		ch := posts(a)
		a.mine = a.mine[:1]
		delete(a.caps, "playlists")
		var reads, writes atomic.Int32
		fake(a).playlist = func(pid string) (*music.Playlist, error) {
			if reads.Add(1) == 1 {
				return &music.Playlist{ID: pid, Tracks: []music.Track{song("1", "A")}, TrackCount: 2}, nil
			}
			return &music.Playlist{ID: pid, Tracks: []music.Track{song("B", "B"), song("C", "C")}}, nil
		}
		fake(a).playlistTracks = func(string, int) (*music.Page, error) {
			return &music.Page{More: true, Tracks: []music.Track{song("other", "Other")}}, nil
		}
		fake(a).addTo = func(string, []string) error { writes.Add(1); return nil }
		a.openPlaylistPick(a.library, "", song("B", "B"))
		a.checkPlaylistIndex(a.library, true)
		a.pickCheckedPlaylist(a.playlistPick, "10")
		if concurrent {
			a.confirmPlaylistMember(a.library, "10", "C", true)
		}
		until(t, ch, func() bool { return !a.locations.busy })
		if len(a.collections.writes) != 0 || writes.Load() != 0 || concurrent && !a.membership("10").IDs["B"] || !concurrent && !a.locations.failed["10"] {
			t.Fatalf("accepted stale membership: concurrent=%v, reads=%d", concurrent, reads.Load())
		}
	}
}

// 手动暂停的刷新在重启后只读本机，继续后从暂存偏移取下一页，完成时才替换旧列表。
func TestLikedScanPauseRestart(t *testing.T) {
	a := editTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.likedList = []music.Track{song("old", "Old")}
	a.likedPaged = paged{loaded: true, total: 1}
	a.likedCache.ready = true
	ch := posts(a)
	fake(a).liked = func(int) (*music.Page, error) {
		return &music.Page{More: true, Total: 2, Tracks: []music.Track{song("1", "First")}}, nil
	}
	a.freshenLiked(a.library)
	a.setScanPaused(a.library, scanLikes, true)
	runPost(t, ch)
	<-a.playlistWriting
	b := editTestApp()
	b.settings.path = a.settings.path
	data, err := os.ReadFile(b.settings.path)
	if err != nil || json.Unmarshal(data, &b.settings) != nil {
		t.Fatal("cannot restore the pause setting")
	}
	ch = posts(b)
	var calls atomic.Int32
	fake(b).liked = func(offset int) (*music.Page, error) {
		calls.Add(1)
		if offset != 1 {
			t.Errorf("requested offset %d, want 1", offset)
		}
		return &music.Page{Total: 2, Tracks: []music.Track{song("2", "Second")}}, nil
	}
	b.open(route{page: pageLiked})
	runPost(t, ch)
	if b.likedPaged.loading || calls.Load() != 0 || !b.likedCache.scanPaused || !b.liked["old"] || b.liked["1"] {
		t.Fatal("restart resumed the scan or showed partial data")
	}
	b.scans[scanLikes].task.scanAction.run()
	runPost(t, ch)
	<-b.playlistWriting
	if calls.Load() != 1 || b.liked["old"] || !b.liked["1"] || !b.liked["2"] || b.scanPaused(b.library, scanLikes) {
		t.Fatal("resume did not publish the complete result")
	}
}

// 暂停后取消 A 会把 B 移到第一页；继续不能从旧偏移跳过 B，截断的末页也不能发布。
func TestLikedScanChangedOffset(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	a.likedList = []music.Track{song("A", "A"), song("B", "B"), song("C", "C")}
	a.likedPaged = paged{loaded: true, total: 3}
	a.likedCache.ready = true
	fake(a).liked = func(int) (*music.Page, error) {
		return &music.Page{More: true, Total: 3, Tracks: []music.Track{song("A", "A")}}, nil
	}
	a.freshenLiked(a.library)
	a.setScanPaused(a.library, scanLikes, true)
	runPost(t, ch)
	a.likedChanged(a.library, song("A", "A"), false)
	fake(a).liked = func(offset int) (*music.Page, error) {
		if offset != 0 {
			t.Errorf("resumed from invalid offset %d", offset)
		}
		return &music.Page{Total: 2, Tracks: []music.Track{song("C", "C")}}, nil
	}
	a.setScanPaused(a.library, scanLikes, false)
	runPost(t, ch)
	if a.likedCache.scanErr == nil || len(a.likedList) != 2 || a.likedList[0].ID != "B" {
		t.Fatal("incomplete refresh lost B")
	}
}

// 正在播放的歌在未读页时只查一次；返回已喜欢后，用户的点击必须取消而不是再加一次。
func TestScanHeartClick(t *testing.T) {
	a := heartTestPlayer()
	ch := posts(a)
	tr := a.pl.Current()
	delete(a.liked, tr.ID)
	a.likedCache.ready, a.likedPaged.loaded, a.likedPaged.more = true, true, true
	var reads atomic.Int32
	fake(a).isLiked = func(ids []string) (map[string]bool, error) {
		reads.Add(1)
		return map[string]bool{ids[0]: true}, nil
	}
	writes := make(chan bool, 2)
	fake(a).like = func(id string, on bool) error { writes <- on; return nil }
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	answer := wait(t, ch, "heart")
	if err := tt.Click(T("Checking like status…")); err != nil {
		t.Fatal(err)
	}
	if !a.heartUnconfirmed(a.library, tr) || len(a.likeWrites) != 0 {
		t.Fatal("wrote an unconfirmed heart")
	}
	answer()
	if wait(t, writes, "confirmed toggle") || reads.Load() != 1 {
		t.Fatal("heart lookup duplicated or sent the wrong direction")
	}
	runPost(t, ch)
}

// 网络恢复只能消费一次续查机会，第二次断网要等用户明确重试。
func TestPlaylistScanRetryLimit(t *testing.T) {
	a := heartTestPlayer()
	ch := posts(a)
	var reads atomic.Int32
	fake(a).playlist = func(pid string) (*music.Playlist, error) {
		reads.Add(1)
		return nil, errors.New("network offline")
	}
	a.openPlaylistPick(a.library, "", *a.pl.Current())
	runPost(t, ch)
	a.sourceResult(a.library, "Play", nil)
	runPost(t, ch)
	a.sourceResult(a.library, "Play", nil)
	a.openPlaylistPick(a.library, "", *a.pl.Current())
	if a.locations.busy || reads.Load() != 2 || a.scans[scanPlaylists].waiting {
		t.Fatal("retried more than once")
	}
}

// 强制刷新后页失败时，旧版继续可用，重试只取中断的那一页。
func TestPlaylistScanAtomicRefresh(t *testing.T) {
	a := heartTestPlayer()
	ch := posts(a)
	a.mine = a.mine[:1]
	a.openPlaylistPick(a.library, "", *a.pl.Current())
	var reads, pages atomic.Int32
	fake(a).playlist = func(pid string) (*music.Playlist, error) {
		reads.Add(1)
		return &music.Playlist{ID: pid, Tracks: []music.Track{song("new", "New")}, TrackCount: 2}, nil
	}
	fake(a).playlistTracks = func(pid string, offset int) (*music.Page, error) {
		if pages.Add(1) == 1 || offset != 1 {
			return nil, music.ErrUnavailable
		}
		return &music.Page{Tracks: []music.Track{song("end", "End")}}, nil
	}
	a.checkPlaylistIndex(a.library, true)
	until(t, ch, func() bool { return !a.locations.busy })
	if !a.membership("10").IDs["2"] || a.membership("10").IDs["new"] {
		t.Fatal("partial refresh replaced the old list")
	}
	a.checkPlaylistIndex(a.library, false)
	until(t, ch, func() bool { return !a.locations.busy })
	if reads.Load() != 1 || pages.Load() != 2 || !a.membership("10").IDs["new"] || !a.membership("10").IDs["end"] || a.membership("10").IDs["2"] {
		t.Fatal("refresh did not resume or replace the complete result")
	}
}

// 已发出的一页返回后先查点击的歌单；找到即不写，未命中只在查到末页后写一次。
func TestPlaylistScanPriority(t *testing.T) {
	for _, found := range []bool{true, false} {
		a := heartTestPlayer()
		ch := posts(a)
		a.mine = []music.Playlist{{ID: "a", Mine: true}, {ID: "b", Mine: true}, {ID: "c", Mine: true}}
		delete(a.caps, "playlists")
		reads := make(chan string, 10)
		var writes atomic.Int32
		fake(a).playlist = func(pid string) (*music.Playlist, error) {
			reads <- pid
			return &music.Playlist{ID: pid, Tracks: []music.Track{song("x", "X")}, TrackCount: 2}, nil
		}
		fake(a).playlistTracks = func(pid string, offset int) (*music.Page, error) {
			reads <- pid + "+"
			id := "y"
			if found {
				id = "2"
			}
			return &music.Page{Tracks: []music.Track{song(id, "Y")}}, nil
		}
		fake(a).addTo = func(pid string, ids []string) error {
			if pid != "c" || ids[0] != "2" {
				t.Errorf("wrong target: %s %v", pid, ids)
			}
			writes.Add(1)
			return nil
		}
		a.openPlaylistPick(a.library, "", *a.pl.Current())
		a.pickCheckedPlaylist(a.playlistPick, "c")
		a.playlistPick.open.Set(false)
		until(t, ch, func() bool { return !a.locations.busy && (found || a.plMembers["c"]["2"]) })
		for _, want := range []string{"a", "c", "c+", "a+", "b", "b+"} {
			if got := wait(t, reads, "playlist page"); got != want {
				t.Fatalf("page %s, want %s", got, want)
			}
		}
		if len(reads) != 0 || found && writes.Load() != 0 || !found && writes.Load() != 1 {
			t.Fatalf("found=%v writes=%d extra reads=%d", found, writes.Load(), len(reads))
		}
	}
}

// 断网恢复只重查一次，即使确认未加入也要等用户再次点击。
func TestPlaylistScanInterruptedAdd(t *testing.T) {
	a := heartTestPlayer()
	ch := posts(a)
	a.mine = a.mine[1:]
	delete(a.caps, "playlists")
	var reads, writes atomic.Int32
	fake(a).playlist = func(pid string) (*music.Playlist, error) {
		if reads.Add(1) == 1 {
			return nil, errors.New("network offline")
		}
		return &music.Playlist{ID: pid}, nil
	}
	fake(a).addTo = func(string, []string) error { writes.Add(1); return nil }
	a.openPlaylistPick(a.library, "", *a.pl.Current())
	a.pickCheckedPlaylist(a.playlistPick, "11")
	runPost(t, ch)
	if !a.scans[scanPlaylists].waiting || a.backgroundTasksOpen {
		t.Fatal("offline scan missing or opened the task panel")
	}
	a.sourceResult(a.library, "Play", nil)
	until(t, ch, func() bool { return a.playlistRetry != nil })
	if reads.Load() != 2 || writes.Load() != 0 || a.collectionCount() != 0 {
		t.Fatal("network recovery sent a write")
	}
	a.playlistRetry.OnAction()
	until(t, ch, func() bool { return a.plMembers["11"]["2"] })
	if writes.Load() != 1 {
		t.Fatal("explicit add did not write exactly once")
	}
}

// 暂停跨重启保留，期间只有用户点名的歌单可以单独核对。
func TestPlaylistScanPauseRestart(t *testing.T) {
	a := heartTestPlayer()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.setScanPaused(a.library, scanPlaylists, true)
	b := heartTestPlayer()
	b.settings.path = a.settings.path
	data, err := os.ReadFile(b.settings.path)
	if err != nil || json.Unmarshal(data, &b.settings) != nil {
		t.Fatal("could not restore settings")
	}
	posted := posts(b)
	b.mine = []music.Playlist{{ID: "a", Mine: true}, {ID: "b", Mine: true}}
	var n atomic.Int32
	fake(b).playlist = func(pid string) (*music.Playlist, error) {
		n.Add(1)
		return &music.Playlist{ID: pid, Tracks: []music.Track{song("2", "Y")}}, nil
	}
	b.openPlaylistPick(b.library, "", *b.pl.Current())
	runPost(t, posted)
	if b.locations.busy || !b.scanPaused(b.library, scanPlaylists) {
		t.Fatal("automatically resumed a manually paused task")
	}
	b.pickCheckedPlaylist(b.playlistPick, "b")
	until(t, posted, func() bool { return !b.locations.busy })
	if n.Load() != 1 || b.membership("a") != nil || !b.membership("b").complete() {
		t.Fatal("priority lookup resumed the whole scan")
	}
	b.setScanPaused(b.library, scanPlaylists, false)
	until(t, posted, func() bool { return !b.locations.busy })
	<-b.playlistWriting
	if n.Load() != 2 || !b.membership("a").complete() {
		t.Fatal("resume lost the remaining playlist")
	}
}
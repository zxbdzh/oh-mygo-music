package app

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"mygo-music/internal/music"
)

// 刷新失败保留旧列表和已取分页，重试从未提交的 offset 继续。
func TestLikedRefreshKeepsOldListAndRetriesStagedOffset(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	old, first, second := song("old", "Old"), song("new-1", "First"), song("new-2", "Second")
	a.likedList = []music.Track{old}
	a.likedPaged = paged{loaded: true, total: 1}
	a.likedCache.ready = true
	failure := errors.New("offline")
	failed := false
	asked := make(chan int, 4)
	fake(a).liked = func(offset int) (*music.Page, error) {
		asked <- offset
		if offset == 0 {
			return &music.Page{Tracks: []music.Track{first}, More: true, Total: 2}, nil
		}
		if !failed {
			failed = true
			return nil, failure
		}
		return &music.Page{Tracks: []music.Track{second}, Total: 2}, nil
	}
	a.likedAt = time.Time{}
	a.freshenLiked(a.library)
	if got := wait(t, asked, "refresh first page"); got != 0 {
		t.Fatalf("refresh started at offset %d", got)
	}
	runPost(t, ch)
	if got := wait(t, asked, "refresh second page"); got != 1 {
		t.Fatalf("refresh continued at offset %d", got)
	}
	runPost(t, ch)
	if len(a.likedList) != 1 || a.likedList[0].ID != old.ID || len(a.likedCache.refreshTracks) != 1 || a.likedCache.scanErr != failure {
		t.Fatal("failed refresh replaced the old snapshot or lost its staged page/error")
	}
	if got := a.likedScanProgress(a.library); got.Err != failure || got.Loaded != 1 || !got.Refreshing {
		t.Fatalf("wrong progress after failure: %+v", got)
	}
	a.retryLikedScan(a.library)
	if got := wait(t, asked, "refresh retry"); got != 1 {
		t.Fatalf("retry restarted at offset %d", got)
	}
	runPost(t, ch)
	if len(a.likedList) != 2 || a.likedList[0].ID != first.ID || a.likedList[1].ID != second.ID || a.likedCache.scanErr != nil || a.likedCache.refreshPending {
		t.Fatal("retry did not atomically publish the completed refresh")
	}
}

// 账号身份未确认时不能把另一个 listener 的磁盘缓存放进当前页面。
func TestLikedCacheDoesNotRestoreBeforeAccountConfirmation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	a := editTestApp()
	a.library.accountAsked = true
	a.settings.path = path
	a.likedList = []music.Track{song("private", "Private")}
	a.likedPaged = paged{loaded: true, total: 1}
	a.likedCache.ready = true
	a.saveLikedCache(a.library)
	<-a.playlistWriting

	b := newTestApp()
	b.settings.path = path
	b.restoreLikedCache(b.library)
	if b.library.likedPaged.loaded || b.library.likedCache.reading || len(b.likedList) != 0 {
		t.Fatal("restored account-owned tracks before confirming the listener")
	}
}

// 空页和重复页都停在原 offset，不能把 More 变成无限后台请求。
func TestLikedScanStopsOnNonAdvancingPage(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	asked := make(chan int, 4)
	track := song("1", "One")
	fake(a).liked = func(offset int) (*music.Page, error) {
		asked <- offset
		if offset == 0 {
			return &music.Page{Tracks: []music.Track{track}, More: true, Total: 2}, nil
		}
		return &music.Page{Tracks: []music.Track{track}, More: true, Total: 2}, nil
	}
	a.loadLikedPage(a.library)
	if got := wait(t, asked, "first page"); got != 0 {
		t.Fatalf("first page offset = %d", got)
	}
	runPost(t, ch)
	if got := wait(t, asked, "repeated page"); got != 1 {
		t.Fatalf("repeated page offset = %d", got)
	}
	runPost(t, ch)
	if a.likedCache.scanErr != errLikedPageRepeated || !a.likedPaged.more || len(a.likedList) != 1 || len(asked) != 0 {
		t.Fatal("repeated page did not stop without corrupting the prior page")
	}

	b := editTestApp()
	ch = posts(b)
	fake(b).liked = func(int) (*music.Page, error) { return &music.Page{More: true, Total: 1}, nil }
	b.loadLikedPage(b.library)
	runPost(t, ch)
	if b.likedCache.scanErr != errLikedPageEmpty || b.likedPaged.loading || b.likedPaged.loaded {
		t.Fatal("empty page with More did not stop for retry")
	}
}

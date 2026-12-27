package app

import (
	"errors"
	"path/filepath"
	"testing"

	"mygo-music/internal/music"
)

// 两个推荐同时返回也不能换掉当前卡片；重启只恢复原账号待处理的内容，不自动写歌单。
func TestCollectionQueueRestore(t *testing.T) {
	a, ch := smartApp(t, `{"choices":[{"playlist_id":"a","confidence":0.99},{"playlist_id":"b","confidence":0.97}]}`)
	tr := song("one", "One")
	a.autoSuggestPlaylist(a.library, tr)
	a.autoSuggestPlaylist(a.library, song("two", "Two"))
	until(t, ch, func() bool { return len(a.readyCollections()) == 2 })
	if a.aiBar.track.ID != "one" {
		t.Fatal("newer song took over")
	}
	a.finishCollection(a.aiBar.row, true)
	if a.aiBar.track.ID != "two" {
		t.Fatal("later did not advance")
	}
	a.closeSuggestion()
	path := filepath.Join(t.TempDir(), "queue.json")
	a.collections.path = path
	a.saveCollections()
	other := newTestApp()
	other.settings.AIEnabled = true
	other.account = &music.Account{ID: "other"}
	other.loadCollections(path)
	if other.collectionCount() != 0 {
		t.Fatal("leaked to another listener")
	}
	other.account = &music.Account{ID: "one"}
	other.restoreCollections()
	if other.collectionCount() != 1 || other.readyCollections()[0].track.ID != "one" || len(other.collections.writes) != 0 {
		t.Fatal("did not restore deferred recommendation")
	}
}

// 关窗时未收到结果，重启后必须经过明确点选和服务端核实，不能自动重发或撤销旧收藏。
func TestCollectionQueueRestorePending(t *testing.T) {
	a, ch := smartApp(t, `{"choices":[{"playlist_id":"a","confidence":0.99}]}`)
	tr := song("one", "One")
	a.autoSuggestPlaylist(a.library, tr)
	until(t, ch, func() bool { return a.aiBar.offer != nil })
	fake(a).addTo = func(string, []string) error { return errors.New("offline") }
	a.addChoice(a.aiBar.offer, "a")
	until(t, ch, func() bool { return a.collections.rows[0].jobs[0].paused })
	path := filepath.Join(t.TempDir(), "queue.json")
	a.collections.path = path
	a.saveCollections()
	other, posted := smartApp(t, "{}")
	other.loadCollections(path)
	if len(other.collections.writes) > 0 || len(other.readyCollections()) != 1 {
		t.Fatal("restore issued a write or lost the card")
	}
	fake(other).playlist = func(id string) (*music.Playlist, error) {
		return &music.Playlist{ID: id, Tracks: []music.Track{tr}}, nil
	}
	fake(other).addTo = func(string, []string) error { t.Error("already added"); return nil }
	o := other.readyCollections()[0].bar.offer
	other.addChoice(o, "a")
	until(t, posted, func() bool { return o.added["a"] })
	if len(o.written) != 0 {
		t.Fatal("old addition should not be undoable")
	}
}

// 同账号只允许一个收藏写入；断网后先查服务端，已成功的第一项不得重发。
func TestCollectionQueueResume(t *testing.T) {
	a, ch := smartApp(t, "{}")
	tr := song("one", "One")
	writes := make(chan string, 4)
	fake(a).addTo = func(pid string, _ []string) error {
		writes <- pid
		if pid == "a" {
			return errors.New("network offline")
		}
		return nil
	}
	fake(a).playlist = func(pid string) (*music.Playlist, error) {
		return &music.Playlist{ID: pid, Tracks: []music.Track{tr}}, nil
	}
	a.addTo(a.library, "a", &tr)
	a.addTo(a.library, "a", &tr)
	a.addTo(a.library, "b", &tr)
	first := a.collectionJob(a.library, tr.ID, "a")
	until(t, ch, func() bool { return first.paused })
	if len(writes) != 1 || <-writes != "a" || len(a.collections.writes) != 2 {
		t.Fatal("duplicate or parallel write")
	}
	a.retryCollection(first)
	until(t, ch, func() bool { return len(a.collections.writes) == 0 })
	if len(writes) != 1 || <-writes != "b" || !a.plMembers["a"][tr.ID] || !a.plMembers["b"][tr.ID] {
		t.Fatal("duplicated a confirmed write or lost next item")
	}
}

// 换账号后既不能执行旧队列的第二项，也不能把第一项的完成状态记给新账号。
func TestCollectionQueueAccount(t *testing.T) {
	a, ch := smartApp(t, "{}")
	tr := song("one", "One")
	writes := make(chan string, 2)
	fake(a).addTo = func(pid string, _ []string) error { writes <- pid; return nil }
	a.addTo(a.library, "a", &tr)
	a.addTo(a.library, "b", &tr)
	a.account = &music.Account{ID: "other"}
	a.restoreCollections()
	until(t, ch, func() bool { return len(a.collections.writes) == 0 })
	if len(writes) != 1 || a.collectionCount() != 0 || a.plMembers["a"][tr.ID] {
		t.Fatal("stale account write")
	}
}

// 多歌单添加只给整组回执。重复点击不能重发，失败项单独核对后补写。
func TestCollectionQueuePartial(t *testing.T) {
	a, ch := smartApp(t, `{"choices":[{"playlist_id":"a","confidence":0.99},{"playlist_id":"b","confidence":0.96}]}`)
	tr := song("one", "One")
	calls := make(chan string, 4)
	fake(a).addTo = func(pid string, _ []string) error {
		calls <- pid
		if pid == "b" && len(calls) == 2 {
			return errors.New("unavailable")
		}
		return nil
	}
	fake(a).playlist = func(pid string) (*music.Playlist, error) { return &music.Playlist{ID: pid}, nil }
	a.autoSuggestPlaylist(a.library, tr)
	until(t, ch, func() bool { return a.aiBar.offer != nil })
	o := a.aiBar.offer
	a.addChoice(o, "a")
	a.addChoice(o, "b")
	a.addChoice(o, "b")
	until(t, ch, func() bool { return len(a.collections.writes) == 0 })
	if a.aiToast != nil || !o.added["a"] || o.added["b"] {
		t.Fatal("premature or incorrect receipt")
	}
	a.retryCollection(a.collectionJob(a.library, tr.ID, "b"))
	until(t, ch, func() bool { return a.aiToast != nil })
	if len(calls) != 3 || <-calls != "a" || <-calls != "b" || <-calls != "b" || a.collectionCount() != 0 || a.aiToast.OnAction == nil {
		t.Fatal("retry or grouped undo failed")
	}

	removed := make(chan string, 2)
	fake(a).removeFrom = func(pid string, ids []string) error { removed <- pid + ids[0]; return nil }
	a.aiToast.OnAction()
	until(t, ch, func() bool { return len(o.added) == 0 })
	if len(removed) != 2 || <-removed != "aone" || <-removed != "bone" {
		t.Fatal("group undo did not follow the original writes")
	}
}

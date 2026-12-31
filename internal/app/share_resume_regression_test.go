package app

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 误关分享页不能丢掉尚未应用的寄语或断行；重开后仍须由用户应用才改变成品。
func TestShareResumeUnappliedInput(t *testing.T) {
	for _, message := range []bool{true, false} {
		name, start, field, value := "message", "Add Message", "Message", "Keep writing"
		if !message {
			name, start, field, value = "breaks", "Edit line breaks for lyric 1", "Line Breaks", "Fi\nrst"
		}
		t.Run(name, func(t *testing.T) {
			a, draft, tt, posted := openPanelApp(t, "First")
			untilShare(t, tt, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
			clickShare(t, tt, start)
			clickShare(t, tt, field)
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type(value)
			clickShare(t, tt, "Close Share Card")
			a.openShare(draft.track)
			tt.Frame()
			if _, ok := tt.AccessNamed(field); !ok {
				t.Fatal("closing the editor discarded the unfinished input")
			}
			if draft.edits.message != "" || len(draft.edits.breaks) != 0 {
				t.Fatal("closing silently applied the edit")
			}
			clickShare(t, tt, "Apply")
			got := draft.edits.message
			if !message {
				got = draft.edits.breaks[0]
			}
			if got != value {
				t.Fatalf("restored input = %q, want %q", got, value)
			}
		})
	}
}

// 改完再还原版式应认回同一公开快照，不因修订计数增加而误判成新分享。
func TestShareReuseRestoredLayout(t *testing.T) {
	a, tt, posted, _ := onlineCardOutputApp(t)
	draft := a.sharing
	untilShare(t, tt, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	a.publishOnlineShare(draft)
	awaitShareSucceeded(t, a, tt, posted)
	draft.backgroundTask.open()
	draft = a.sharing
	p := a.sharePresentation(draft)
	p.square = !p.square
	draft.onlineRevision++
	if a.onlineLinkMatchesDraft(draft) {
		t.Fatal("changed layout reused the previous link")
	}
	p.square = !p.square
	draft.onlineRevision++
	if !a.onlineLinkMatchesDraft(draft) {
		t.Fatal("restoring the layout failed to recognize the published snapshot")
	}
}

// 公开信息变化即使未经过排版控件也要重验，不能只用界面修订数判断二维码。
func TestShareReuseDetectsMetadataChange(t *testing.T) {
	a, tt, posted, _ := onlineCardOutputApp(t)
	draft := a.sharing
	untilShare(t, tt, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	a.publishOnlineShare(draft)
	awaitShareSucceeded(t, a, tt, posted)
	draft.backgroundTask.open()
	draft = a.sharing
	draft.track.PlaybackID = "another-recording"
	if a.onlineLinkMatchesDraft(draft) {
		t.Fatal("another recording retained the old listening link")
	}
}

// 参数或权限错误重发不会恢复，立即报告而不是额外等一个网络往返。
func TestSharePermanentReuseErrorDoesNotRetry(t *testing.T) {
	var lookups atomic.Int32
	a, tt, posted, _ := onlineCardOutputApp(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/shares/reuse" {
			return false
		}
		lookups.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		return true
	})
	draft := a.sharing
	untilShare(t, tt, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	a.publishOnlineShare(draft)
	awaitShareFailed(t, a, tt, posted)
	if draft.status != T("Share details were rejected. Open to edit before retrying.") {
		t.Fatal("the failure did not identify rejected input")
	}
	if n := lookups.Load(); n != 1 {
		t.Fatalf("permanent failure requested %d times", n)
	}
}

// 关窗重开直接使用已生成的 PNG 与模板缓存，而不是重新压缩整组候选图。
func TestShareReopenReusesPreview(t *testing.T) {
	a, draft, tt, posted := panelApp(t)
	before, thumb := draft.png, draft.thumbs["vinyl"]
	clickShare(t, tt, "Close Share Card")
	a.openShare(draft.track)
	untilShare(t, tt, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	if &before[0] != &draft.png[0] || draft.thumbs["vinyl"] != thumb {
		t.Fatal("reopening discarded the current rendered previews")
	}
}

// 切换歌曲也保留未应用的输入；取消仍会丢弃这份输入，不会悄悄写进成品。
func TestShareResumeInputAfterSongSwitch(t *testing.T) {
	a, draft, tt, posted := openPanelApp(t, "First")
	untilShare(t, tt, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	clickShare(t, tt, "Add Message")
	clickShare(t, tt, "Message")
	tt.Type("Still writing")
	a.openShare(music.Track{Source: "fake", ID: "another"})
	tt.Frame()
	a.openShare(draft.track)
	tt.Frame()
	if !draft.hasShareInput() || draft.sheet.edit.Peek().text.Peek() != "Still writing" {
		t.Fatal("switching songs lost the unfinished input")
	}
	a.publishOnlineShare(draft)
	if len(a.backgroundTasks) != 0 {
		t.Fatal("unapplied input allowed publication")
	}
	clickShare(t, tt, "Cancel")
	clickShare(t, tt, "Add Message")
	if draft.sheet.edit.Peek().text.Peek() != "" || draft.edits.message != "" {
		t.Fatal("cancel applied or restored discarded text")
	}
}

// 服务端下载、处理和就绪要对应真实返回状态；服务端处理阶段不能停留在上传 100%。
func TestShareProgressFollowsServerPhase(t *testing.T) {
	var polls atomic.Int32
	a, tt, posted, uploads := onlineCardOutputApp(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPost && r.URL.Path == "/api/shares" {
			json.NewEncoder(w).Encode(shareResult{ID: "phase", Status: "fetching"})
			return true
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/shares/phase" {
			result := shareResult{ID: "phase", Status: "processing"}
			if polls.Add(1) > 1 {
				result.Status, result.URL = "ready", "https://share.example/s/phase"
			}
			json.NewEncoder(w).Encode(result)
			return true
		}
		return false
	})
	draft := a.sharing
	untilShare(t, tt, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	a.publishOnlineShare(draft)
	for _, phase := range []string{"Share service is downloading audio…", "Processing online share…"} {
		until(t, posted, func() bool { return draft.status == T(phase) })
		if draft.backgroundTask.progress == nil || *draft.backgroundTask.progress >= 0 {
			t.Fatal("server phase displayed a false upload percentage")
		}
	}
	awaitShareSucceeded(t, a, tt, posted)
	if uploads.Load() != 0 || draft.onlineURL != "https://share.example/s/phase" {
		t.Fatal("server download unnecessarily uploaded again or lost its result")
	}
}

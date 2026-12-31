package app

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 同目录项已切换录音时不得恢复旧切点；显式选回原版时仍能拿回原稿。
func TestShareRecordingSwitch(t *testing.T) {
	a, d, tt, posted := openPanelApp(t, "First")
	untilShare(t, tt, posted, d, "first image", func() bool { return len(d.png) > 0 })
	d.track.PlaybackID, d.clipStart, d.clipEnd = "old", 10, 20
	current := d.track
	current.PlaybackID = "new"
	a.pl.Cue([]music.Track{current})
	current.PlaybackID = ""
	a.openShare(current)
	if a.sharing.track.PlaybackID != "new" || a.sharing.clipEnd != 0 {
		t.Fatal("old cut reused for another recording")
	}
	a.openShare(d.track)
	if a.sharing != d || d.track.PlaybackID != "old" || d.clipEnd != 20 {
		t.Fatal("explicit original recording lost its cut")
	}
	untilShare(t, tt, posted, d, "first image", func() bool { return len(d.png) > 0 })
}

// 切歌后回到未发布的卡片，寄语、重点句和断行应当属于原曲，不串到另一首歌。
func TestShareEditsSurviveSongSwitch(t *testing.T) {
	a, draft, tt, posted := openPanelApp(t, "First")
	untilShare(t, tt, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	draft.edits = shareEdits{message: "Hello", highlight: 1, breaks: map[int]string{0: "Fi\nrst"}}
	a.requestShareRender()
	a.openShare(music.Track{Source: "other", ID: draft.track.ID})
	if a.sharing.edits.message != "" {
		t.Fatal("the other song inherited a private message")
	}
	a.openShare(draft.track)
	if a.sharing.edits.message != "Hello" || a.sharing.edits.highlight != 1 || a.sharing.edits.breaks[0] != "Fi\nrst" {
		t.Fatal("switching songs lost the local edits")
	}
	untilShare(t, tt, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
}

// 无论从任务还是歌曲重开，都应接回已应用的寄语，不改任务里那张原图。
func TestShareTaskKeepsAppliedMessage(t *testing.T) {
	a, tt, posted, _ := onlineCardOutputApp(t)
	untilShare(t, tt, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	original := a.sharing
	clickShare(t, tt, "Create Listen Link")
	awaitShareSucceeded(t, a, tt, posted)
	original.backgroundTask.open()
	tt.Frame()
	clickShare(t, tt, "Add Message")
	clickShare(t, tt, "Message")
	tt.Type("Just for you")
	clickShare(t, tt, "Apply")
	clickShare(t, tt, "Close Share Card")
	original.backgroundTask.open()
	if a.sharing.edits.message != "Just for you" {
		t.Fatal("reopening the task lost an applied message")
	}
	a.openShare(music.Track{ID: "another", Source: "fake"})
	a.openShare(original.track)
	t.Cleanup(a.sharing.closeSheet)
	untilShare(t, tt, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if a.sharing.thumbSource.Message != "Just for you" || bytes.Equal(a.sharing.png, original.png) || original.cardSnapshot.Message != "" {
		t.Fatal("the editor did not keep its own version of the task image")
	}
}

// 改变在线选项再发布要新建任务，不能覆盖第一份结果的图片或打开入口。
func TestShareRepublishKeepsFirstTask(t *testing.T) {
	a, tt, posted, _ := onlineCardOutputApp(t)
	untilShare(t, tt, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	first := a.sharing
	clickShare(t, tt, "Create Listen Link")
	awaitShareSucceeded(t, a, tt, posted)
	task := first.backgroundTask
	task.open()
	tt.Frame()
	chooseShareMenuItem(t, tt, "Audio Quality", "Lossless")
	untilShare(t, tt, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	clickShare(t, tt, "Create Listen Link")
	awaitShareSucceeded(t, a, tt, posted)
	if len(a.backgroundTasks) != 2 || a.sharing.backgroundTask == task || task.state != backgroundTaskSucceeded {
		t.Fatal("republishing replaced the original task")
	}
	task.open()
	t.Cleanup(a.sharing.closeSheet)
	untilShare(t, tt, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if a.sharing.onlineURL != first.onlineURL || !bytes.Equal(a.sharing.png, first.png) {
		t.Fatal("opening the old task returned the new publication")
	}
}

// 同一在线请求在途时，另一张只改了寄语的卡片不应被替换、关闭或重复上传。
func TestShareDuplicateKeepsEditorOpen(t *testing.T) {
	a, tt, posted, uploads := onlineCardOutputApp(t)
	untilShare(t, tt, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	first := a.sharing
	other := &shareDraft{open: ui.NewSignal(true), track: first.track, onlineMode: first.onlineMode, onlineQuality: first.onlineQuality,
		cardOnline: true, edits: shareEdits{message: "Another image"}}
	a.publishOnlineShare(first)
	// 完成回调还未投递到主线程，第二份草稿已在前台。
	a.sharing = other
	a.publishOnlineShare(other)
	if a.sharing != other || !other.open.Peek() || len(a.backgroundTasks) != 1 {
		t.Error("a duplicate request replaced or closed the active draft")
	}
	until(t, posted, func() bool { return !first.onlinePublishing })
	if uploads.Load() != 1 || other.edits.message != "Another image" {
		t.Fatal("duplicate publication lost the message or uploaded twice")
	}
}

// 另一张图片正在生成同一链接时，重试不能把原任务挂在处理中或丢掉原图。
func TestShareRetryWhileSameLinkIsRunning(t *testing.T) {
	a, tt, posted, _ := onlineCardOutputApp(t)
	untilShare(t, tt, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	first := a.sharing
	first.edits.message = "First image"
	a.publishOnlineShare(first)
	task := first.backgroundTask
	task.cancel()
	a.sharing = &shareDraft{open: ui.NewSignal(true), track: first.track, onlineMode: first.onlineMode, onlineQuality: first.onlineQuality}
	a.publishOnlineShare(a.sharing)
	first.onlineURL, first.onlinePublishedSnapshot = "https://share.example/s/prior", "prior-snapshot"
	task.retry()
	if first.onlineURL != "https://share.example/s/prior" || first.onlinePublishedSnapshot != "prior-snapshot" {
		t.Fatal("blocked retry discarded the previous publication")
	}
	if task.state == backgroundTaskRunning || task.retry == nil || first.cardSnapshot == nil || first.cardSnapshot.Message != "First image" {
		t.Errorf("blocked retry: state=%v, canRetry=%v, hasImage=%v", task.state, task.retry != nil, first.cardSnapshot != nil)
	}
	until(t, posted, func() bool { return !a.sharing.onlinePublishing })
}

// 后台按原快照重试时重开任务，取消或成功都不能丢掉后来应用的图片寄语。
func TestShareRetryKeepsEditor(t *testing.T) {
	for _, result := range []string{"cancel", "success"} {
		t.Run(result, func(t *testing.T) {
			a, tt, posted, _ := onlineCardOutputApp(t)
			untilShare(t, tt, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
			original := a.sharing
			a.publishOnlineShare(original)
			task := original.backgroundTask
			task.cancel()
			task.open()
			a.sharing.edits.message = "Keep this message"
			a.openShare(music.Track{ID: "another", Source: "fake"})
			task.retry()
			task.open()
			if result == "cancel" {
				task.cancel()
			} else {
				until(t, posted, func() bool { return task.state == backgroundTaskSucceeded })
			}
			task.open()
			editor := a.sharing
			t.Cleanup(editor.closeSheet)
			if editor.edits.message != "Keep this message" || editor.onlinePublishing || original.cardSnapshot.Message != "" {
				t.Fatal("retry discarded the message, left the editor locked or changed the submitted image")
			}
			if result == "success" && (!a.onlineLinkMatchesDraft(editor) || editor.onlineURL != original.onlineURL) {
				t.Fatal("the restored editor did not reuse the successfully retried link")
			}
		})
	}
}

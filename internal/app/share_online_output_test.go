package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 停止等待后旧任务仍可能在服务器成功。改稿另开任务，不发送 DELETE，也不重绑它的重试。
func TestOnlineShareKeepCanceledSubmission(t *testing.T) {
	var deleted atomic.Bool
	a, tt, posted, _ := onlineCardOutputApp(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodDelete {
			deleted.Store(true)
			w.WriteHeader(http.StatusNoContent)
			return true
		}
		return false
	})
	first := a.sharing
	untilShare(t, tt, posted, first, "first image", func() bool { return len(first.png) > 0 })
	a.publishOnlineShare(first)
	task := first.backgroundTask
	task.cancel()
	first.onlineID = "prior-share"
	task.open()
	editor := a.sharing
	editor.presentation.square = !editor.presentation.square
	editor.onlineRevision++
	a.publishOnlineShare(editor)
	until(t, posted, func() bool { return !editor.onlinePublishing })
	if deleted.Load() || task == editor.backgroundTask || task.state != backgroundTaskCanceled || task.retry == nil || editor.onlineError != nil {
		t.Fatalf("new submission affected the old one: deleted=%t old=%v error=%v", deleted.Load(), task.state, editor.onlineError)
	}
}

// 原曲库断开后，保留查找有效旧链接的机会，但不能从当前曲库取同编号的另一首录音。
func TestOnlineShareDisconnectedSource(t *testing.T) {
	a, tt, posted, uploads := onlineCardOutputApp(t)
	d := a.sharing
	untilShare(t, tt, posted, d, "first image", func() bool { return len(d.png) > 0 })
	d.track.Source = "disconnected"
	var requested atomic.Bool
	fake(a).stream = func(string, string) (*music.Stream, error) {
		requested.Store(true)
		return nil, music.ErrUnavailable
	}
	a.publishOnlineShare(d)
	awaitShareFailed(t, a, tt, posted)
	if requested.Load() || uploads.Load() != 0 || !errors.Is(d.onlineError, music.ErrUnavailable) {
		t.Fatal("missing library fell back to the active source")
	}
}

// 改稿上传失败后重试既要保留上一份已发布链接，又不能拿它给新排版生成二维码。
func TestOnlineShareFailedUpdateKeepsPriorLink(t *testing.T) {
	var keys []string
	a, tt, posted, _ := onlineCardOutputApp(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/api/shares" && r.Method == http.MethodPost {
			keys = append(keys, r.Header.Get("Idempotency-Key"))
			if len(keys) > 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return true
			}
		}
		return false
	})
	first := a.sharing
	untilShare(t, tt, posted, first, "first image", func() bool { return len(first.png) > 0 })
	a.publishOnlineShare(first)
	awaitShareSucceeded(t, a, tt, posted)
	first.backgroundTask.open()
	d := a.sharing
	d.presentation.square = !d.presentation.square
	d.onlineRevision++
	a.publishOnlineShare(d)
	awaitShareFailed(t, a, tt, posted)
	d.backgroundTask.retry()
	awaitShareFailed(t, a, tt, posted)
	if d.onlineURL == "" || d.onlineURL != first.onlineURL || d.onlinePublishedSnapshot != first.onlinePublishedSnapshot || a.onlineLinkMatchesDraft(d) {
		t.Fatal("failed update lost or incorrectly applied the prior link")
	}
	if len(keys) != 5 || keys[0] == keys[1] || keys[1] == "" || keys[1] != keys[2] || keys[1] != keys[3] || keys[1] != keys[4] {
		t.Fatalf("expected one stable request key per submission, got %v", keys)
	}
}

// 同键重放被明确判为已过期后，下一次重试保留图片与元数据，但不能一直使用失效的键。
func TestOnlineShareRetryExpiredKey(t *testing.T) {
	var keys []string
	a, tt, posted, _ := onlineCardOutputApp(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/shares" || r.Method != http.MethodPost {
			return false
		}
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		if len(keys) == 1 {
			json.NewEncoder(w).Encode(shareResult{ID: "old", Status: "expired"})
			return true
		}
		return false
	})
	d := a.sharing
	untilShare(t, tt, posted, d, "first image", func() bool { return len(d.png) > 0 })
	a.publishOnlineShare(d)
	awaitShareFailed(t, a, tt, posted)
	card := d.cardSnapshot
	d.backgroundTask.retry()
	awaitShareSucceeded(t, a, tt, posted)
	if len(keys) != 2 || keys[0] == "" || keys[1] == keys[0] || card != d.cardSnapshot {
		t.Fatal("retry kept the expired key or replaced the image")
	}
}

// 编辑稿仅改了寄语，复制时校验失败；后台重试仍交付原稿，不得拿新寄语覆盖任务。
func TestOnlineShareEditorDeliveryRetry(t *testing.T) {
	var failed atomic.Bool
	a, tt, posted, _ := onlineCardOutputApp(t, func(w http.ResponseWriter, r *http.Request) bool {
		if failed.Load() && r.URL.Path == "/api/shares/reuse" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return true
		}
		return false
	})
	first := a.sharing
	untilShare(t, tt, posted, first, "first image", func() bool { return len(first.png) > 0 })
	first.edits.message = "Submitted"
	a.publishOnlineShare(first)
	awaitShareSucceeded(t, a, tt, posted)
	task := first.backgroundTask
	task.open()
	editor := a.sharing
	editor.edits.message = "Editing"
	a.requestShareRender()
	untilShare(t, tt, posted, editor, "first image", func() bool { return len(editor.png) > 0 })
	failed.Store(true)
	clickShare(t, tt, "Copy Image")
	awaitShareFailed(t, a, tt, posted)
	failed.Store(false)
	task.retry()
	if !first.onlinePublishing || editor.cardSnapshot != nil {
		t.Fatal("task retry rebound to edited image")
	}
	until(t, posted, func() bool { tt.Frame(); return task.state == backgroundTaskSucceeded && len(first.png) > 0 })
	if first.cardSnapshot.Message != "Submitted" || editor.edits.message != "Editing" {
		t.Fatal("delivery retry changed a private message")
	}
}

// 重新打开分享面板后仍复用服务端未过期的同一快照，不能再次下载或上传音频。
func TestOnlineCardReusesShareAfterReopening(t *testing.T) {
	a, tester, posted, uploads := onlineCardOutputApp(t)
	previous := copyText
	var copied string
	copyText = func(text string) error { copied = text; return nil }
	defer func() { copyText = previous }()
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	track := a.sharing.track
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return copied != "" })
	first := copied
	a.openShare(track)
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return a.sharing != nil && len(a.sharing.png) > 0 })
	delete(a.library.caps, "stream")
	fake(a).stream = func(string, string) (*music.Stream, error) {
		return nil, errors.New("reuse must not need the original audio")
	}
	copied = ""
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return copied != "" || a.sharing.onlineError != nil })
	if copied != first || uploads.Load() != 1 {
		t.Fatalf("reopened share = %q, want %q; uploads=%d; error=%v", copied, first, uploads.Load(), a.sharing.onlineError)
	}
}

// 回到编辑页再次准备时必须重新验证，服务端判定失效时重新发布。
func TestOnlineCardReplacesExpiredOrRevokedLink(t *testing.T) {
	var unavailable atomic.Bool
	a, tester, posted, uploads := onlineCardOutputApp(t, func(writer http.ResponseWriter, request *http.Request) bool {
		if unavailable.Load() && request.URL.Path == "/api/shares/reuse" {
			writer.WriteHeader(http.StatusNoContent)
			return true
		}
		return false
	})
	previous := copyText
	var copied string
	copyText = func(text string) error { copied = text; return nil }
	defer func() { copyText = previous }()
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return copied != "" })
	unavailable.Store(true)
	copied = ""
	if err := tester.Click("Open task: Online card"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	unavailable.Store(false)
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return copied != "" })
	if copied != "https://share.example/s/listening-2" || uploads.Load() != 2 {
		t.Fatalf("invalidated link reused: link=%q uploads=%d", copied, uploads.Load())
	}
}

// 查询失败要恢复操作并允许重试，不能复制缓存旧链接或为网络错误重复上传。
func TestOnlineCardReuseFailureRestoresControlsWithoutCopyingStaleLink(t *testing.T) {
	var fail atomic.Bool
	a, tester, posted, uploads := onlineCardOutputApp(t, func(writer http.ResponseWriter, request *http.Request) bool {
		if fail.Load() && request.URL.Path == "/api/shares/reuse" {
			writer.WriteHeader(http.StatusServiceUnavailable)
			io.WriteString(writer, `{"error":"temporarily_unavailable"}`)
			return true
		}
		return false
	})
	previous := copyText
	var copied string
	copyText = func(text string) error { copied = text; return nil }
	defer func() { copyText = previous }()
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return copied != "" })
	first := copied
	fail.Store(true)
	copied = ""
	if err := tester.Click("Open task: Online card"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareFailed(t, a, tester, posted)
	if copied != "" || uploads.Load() != 1 {
		t.Fatal("failed reuse copied a stale link or uploaded audio again")
	}
	fail.Store(false)
	if err := tester.Click("Retry task: Online card"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return copied != "" })
	if copied != first || uploads.Load() != 1 {
		t.Fatal("retry did not reuse the original live link")
	}
}

// 在线卡片先显式生成听歌链接，再复制的 PNG 必须指向听歌页。
func TestCopyShareCardPublishesAndEncodesListeningLink(t *testing.T) {
	a, tester, posted, uploads := onlineCardOutputApp(t)
	copied := make(chan []byte, 1)
	previous := copyImage
	copyImage = func(data []byte) error { copied <- data; return nil }
	defer func() { copyImage = previous }()
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if err := tester.Click("Create Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	clickShare(t, tester, T("Copy Image"))
	until(t, posted, func() bool { tester.Frame(); return a.sharing.status == "Image copied" })
	data := wait(t, copied, "published card image")
	if uploads.Load() != 1 {
		t.Fatalf("audio uploads = %d, want one", uploads.Load())
	}
	assertCardListeningQR(t, data, "https://share.example/s/listening-1")
}

// 上传失败不交付半成品，从任务重试后可以复制。
func TestOnlineCardCopyRetriesAfterAudioFailure(t *testing.T) {
	a, tester, posted, uploads := onlineCardOutputApp(t)
	copied := make(chan []byte, 1)
	previous := copyImage
	copyImage = func(data []byte) error { copied <- data; return nil }
	defer func() { copyImage = previous }()
	stream := fake(a).stream
	fake(a).stream = func(string, string) (*music.Stream, error) { return nil, errors.New("audio unavailable") }
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if err := tester.Click("Create Listen Link"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return a.sharing.onlineError != nil && !a.sharing.onlinePublishing })
	select {
	case <-copied:
		t.Fatal("upload failure copied an unrelated card image")
	default:
	}
	fake(a).stream = stream
	if err := tester.Click("Retry task: Online card"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	clickShare(t, tester, T("Copy Image"))
	until(t, posted, func() bool { tester.Frame(); return a.sharing.status == "Image copied" })
	assertCardListeningQR(t, wait(t, copied, "retried card"), "https://share.example/s/listening-1")
	if uploads.Load() != 1 {
		t.Fatalf("uploads = %d", uploads.Load())
	}
}

// 分享准备期间播放器仍可操作，且后台完成不能自动写入剪贴板。
func TestOnlineCardRunsInBackgroundUntilExplicitCopy(t *testing.T) {
	a, _, posted, uploads := onlineCardOutputApp(t)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	stream := fake(a).stream
	fake(a).stream = func(id, quality string) (*music.Stream, error) {
		started <- struct{}{}
		<-release
		return stream(id, quality)
	}
	copied := make(chan struct{}, 1)
	previous := copyImage
	copyImage = func([]byte) error { copied <- struct{}{}; return nil }
	defer func() { copyImage = previous }()
	underlyingActions := 0
	tester := ui.NewTester(func() {
		context := ui.Current()
		a.pal = paletteFor(context.Theme())
		ui.Button("Underlying action").OnClick(func() { underlyingActions++ })
		a.shareDialog()
		a.backgroundTasksLayer()
	}, 1200, 850)
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if err := tester.Click("Create Listen Link"); err != nil {
		t.Fatal(err)
	}
	wait(t, started, "audio request")
	draft := a.sharing
	tester.Frame()
	if err := tester.Click("Underlying action"); err != nil || underlyingActions != 1 {
		t.Fatalf("background task blocked the player: clicks=%d, error=%v", underlyingActions, err)
	}
	unblock()
	until(t, posted, func() bool {
		tester.Frame()
		return draft.backgroundTask.state == backgroundTaskSucceeded &&
			len(draft.png) > 0 && draft.pngURL == draft.onlineURL
	})
	select {
	case <-copied:
		t.Fatal("background completion wrote the clipboard")
	default:
	}
	clickShare(t, tester, T("Copy Image"))
	until(t, posted, func() bool { tester.Frame(); return a.sharing.status == "Image copied" })
	wait(t, copied, "card after loading")
	if uploads.Load() != 1 {
		t.Fatalf("uploads=%d, want one", uploads.Load())
	}
}

// 历史查询也在后台运行，失败只展示任务错误而不触发导出。
func TestOnlineCardLookupLeavesUnderlyingActionsAvailable(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	a, _, posted, uploads := onlineCardOutputApp(t, func(writer http.ResponseWriter, request *http.Request) bool {
		if request.URL.Path != "/api/shares/reuse" {
			return false
		}
		started <- struct{}{}
		<-release
		writer.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(writer, `{"error":"temporarily_unavailable"}`)
		return true
	})
	underlyingActions := 0
	tester := ui.NewTester(func() {
		context := ui.Current()
		a.pal = paletteFor(context.Theme())
		ui.Shortcut(0, ui.KeySpace, func() { underlyingActions++ })
		ui.Button("Underlying action").OnClick(func() {
			underlyingActions++
		})
		a.shareDialog()
		a.backgroundTasksLayer()
	}, 1200, 850)
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	wait(t, started, "reuse lookup")
	tester.Frame()
	tester.Key(0, ui.KeySpace)
	tester.Key(0, ui.KeyEscape)
	tester.ClickAt(ui.Point{X: 10, Y: 10})
	tester.Frame()
	if underlyingActions != 2 || ensureSignal(&a.sharing.open).Peek() || !a.sharing.onlinePublishing {
		t.Fatalf("background lookup blocked input: underlyingActions=%d", underlyingActions)
	}
	unblock()
	until(t, posted, func() bool { tester.Frame(); return !a.sharing.onlinePublishing })
	if uploads.Load() != 0 {
		t.Fatal("lookup failure started an export")
	}
	if err := tester.Click("Remove"); err != nil {
		t.Fatalf("failed lookup did not expose its task: %v", err)
	}
}

// 发布完成后明确复制或保存，同一任务结果不重复上传或自动弹出保存窗口。
func TestCopyListenLinkAndSaveCardReusePublishedShare(t *testing.T) {
	a, tester, posted, uploads := onlineCardOutputApp(t)
	var link string
	oldCopy := copyText
	copyText = func(text string) error { link = text; return nil }
	defer func() { copyText = oldCopy }()
	path := filepath.Join(t.TempDir(), "online-card.png")
	oldDialog := saveCardAs
	saveCardAs = func(*app, string, string) (string, error) { return path, nil }
	defer func() { saveCardAs = oldDialog }()
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if uploads.Load() != 0 {
		t.Fatal("opening the share dialog uploaded audio without an action")
	}
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	if link != "" {
		t.Fatal("background task copied a link without a click")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("background task saved an image without a click")
	}
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return link != "" })
	if link != "https://share.example/s/listening-1" {
		t.Fatalf("copied link %q", link)
	}
	clickTaskMenu(t, tester, "Online card", T("Save PNG"))
	until(t, posted, func() bool { tester.Frame(); return a.sharing.status == "Image saved" })
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	assertCardListeningQR(t, data, link)
	if uploads.Load() != 1 {
		t.Fatalf("copied link and image caused %d uploads", uploads.Load())
	}
}

// 原曲目标不触发上传，选句变化后的在线导出必须重新发布当前快照。
func TestCardLinkTargetAndChangedSelectionKeepCorrectQRCode(t *testing.T) {
	a, tester, posted, uploads := onlineCardOutputApp(t)
	copied := make(chan []byte, 3)
	previous := copyImage
	copyImage = func(data []byte) error { copied <- data; return nil }
	defer func() { copyImage = previous }()
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	chooseShareMenuItem(t, tester, "Card Link", "Original Song Page")
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if err := tester.Click("Copy Image"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return !a.sharing.exporting })
	assertCardListeningQR(t, wait(t, copied, "original card"), "https://catalog.example/song/old")
	if uploads.Load() != 0 {
		t.Fatal("original-song card uploaded audio")
	}
	chooseShareMenuItem(t, tester, "Card Link", "Online Listening Link")
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if err := tester.Click("Create Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	clickShare(t, tester, T("Copy Image"))
	until(t, posted, func() bool { tester.Frame(); return a.sharing.status == "Image copied" })
	assertCardListeningQR(t, wait(t, copied, "online card"), "https://share.example/s/listening-1")
	if err := tester.Click("Open task: Online card"); err != nil {
		t.Fatal(err)
	}
	chooseShareMenuItem(t, tester, "Audio Quality", "Lossless")
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 && !a.sharing.rendering })
	if err := tester.Click("Create Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	clickShare(t, tester, T("Copy Image"))
	until(t, posted, func() bool { tester.Frame(); return a.sharing.status == "Image copied" })
	assertCardListeningQR(t, wait(t, copied, "updated card"), "https://share.example/s/listening-2")
	if uploads.Load() != 2 {
		t.Fatalf("updated snapshot uploads = %d, want two", uploads.Load())
	}
}

// 已生成在线链接后再次点复制图片必须直接复制，不能只重新发布并多出一条任务。
func TestCopyImageWithReadyOnlineLinkCopiesWithoutNewTask(t *testing.T) {
	a, tester, posted, uploads := onlineCardOutputApp(t)
	copied := make(chan []byte, 1)
	previous := copyImage
	copyImage = func(data []byte) error { copied <- data; return nil }
	defer func() { copyImage = previous }()
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if err := tester.Click("Create Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	tasks := len(a.backgroundTasks)
	a.openShare(a.sharing.track)
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return ensureSignal(&a.sharing.open).Peek() && len(a.sharing.png) > 0 })
	if err := tester.Click("Copy Image"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return a.sharing.status == "Image copied" })
	assertCardListeningQR(t, wait(t, copied, "ready online card"), "https://share.example/s/listening-1")
	if uploads.Load() != 1 || len(a.backgroundTasks) != tasks {
		t.Fatalf("copy created another share: uploads=%d tasks=%d", uploads.Load(), len(a.backgroundTasks))
	}
}

func awaitShareSucceeded(t *testing.T, a *app, tester *ui.Tester, posted chan func()) {
	t.Helper()
	draft := a.sharing
	until(t, posted, func() bool {
		tester.Frame()
		return !draft.onlinePublishing && len(draft.png) > 0 && draft.pngURL == draft.onlineURL && draft.onlineURL != ""
	})
	tester.Frame()
}

// clickTaskMenu 打开任务卡右侧的“…”菜单，再选一个次级动作。
func clickTaskMenu(t *testing.T, tester *ui.Tester, title, action string) {
	t.Helper()
	if err := tester.Click(Tf("More actions: %s", title)); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tester, action); err != nil {
		t.Fatal(err)
	}
}

func awaitShareFailed(t *testing.T, a *app, tester *ui.Tester, posted chan func()) {
	t.Helper()
	draft := a.sharing
	until(t, posted, func() bool {
		tester.Frame()
		return !draft.onlinePublishing && draft.onlineError != nil
	})
	tester.Frame()
}

// 任务卡快速复制遇到撤销只报失败；回到编辑页再复制才按当前草稿重新发布。
func TestRevokedTaskCopyFailsThenEditorRepublishes(t *testing.T) {
	var revoked atomic.Bool
	a, tester, posted, uploads := onlineCardOutputApp(t, func(writer http.ResponseWriter, request *http.Request) bool {
		if revoked.Load() && request.URL.Path == "/api/shares/reuse" {
			writer.WriteHeader(http.StatusNoContent)
			return true
		}
		return false
	})
	var copied string
	previous := copyText
	copyText = func(text string) error { copied = text; return nil }
	defer func() { copyText = previous }()
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if err := tester.Click("Create Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	revoked.Store(true)
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareFailed(t, a, tester, posted)
	if copied != "" || ensureSignal(&a.sharing.open).Peek() {
		t.Fatal("revoked task copied a link or left its editor open")
	}
	a.openShare(a.sharing.track)
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return ensureSignal(&a.sharing.open).Peek() && len(a.sharing.png) > 0 })
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	revoked.Store(false)
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return copied != "" })
	if copied != "https://share.example/s/listening-2" || uploads.Load() != 2 {
		t.Fatalf("reopened editor did not republish: link=%q uploads=%d", copied, uploads.Load())
	}
}

// 结果卡可能留存很久，明确复制时仍要检查撤销状态，不能复制已失效链接。
func TestBackgroundShareResultRechecksRevocationBeforeCopy(t *testing.T) {
	var revoked atomic.Bool
	a, tester, posted, _ := onlineCardOutputApp(t, func(writer http.ResponseWriter, request *http.Request) bool {
		if revoked.Load() && request.URL.Path == "/api/shares/reuse" {
			writer.WriteHeader(http.StatusNoContent)
			return true
		}
		return false
	})
	previous := copyText
	copied := false
	copyText = func(string) error { copied = true; return nil }
	defer func() { copyText = previous }()
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if err := tester.Click("Create Listen Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	revoked.Store(true)
	if err := tester.Click("Copy Listen Link"); err != nil {
		t.Fatal(err)
	}
	if copied {
		t.Fatal("a task result copied a revoked link")
	}
	awaitShareFailed(t, a, tester, posted)
}

// 同曲的整曲分享不会套用其他任务的切点，作品移除后按该任务原来的录音重建。
func TestShareVideoProjectRecovery(t *testing.T) {
	a := newTestApp()
	track := stageVideoTestTrack()
	current := track
	current.PlaybackID = "other"
	a.pl.Cue([]music.Track{current})
	clip := &backgroundTask{}
	m := &shareMetadata{Mode: "clip", ClipEndMs: 3200, FadeOutMs: 500}
	a.openShareVideoPublish(clip, track, m)
	first := a.route.id
	a.openShareVideoPublish(&backgroundTask{}, track, &shareMetadata{Mode: "full"})
	full := a.findVideoWork(a.route.id)
	if full == nil || full.id() == first || full.Versions[0].Clip || full.Versions[0].ClipEnd != track.Length() {
		t.Fatal("full song shared a project or a range with the clip")
	}
	a.videoWorks = []*videoWork{full}
	a.openShareVideoPublish(clip, track, m)
	w := a.findVideoWork(a.route.id)
	if w == nil || w == full || w.id() == first || w.Track.PlaybackID != track.PlaybackID {
		t.Fatal("missing project did not reopen with the original recording")
	}
	o := stageVideoOptionsOf(w.draft(true))
	if o.clipStart != 0 || o.clipEnd != 3200*time.Millisecond || o.fadeOutMs != 500 {
		t.Fatal("recreated vertical export lost its zero-start clip or fade")
	}
}

// 切歌后从分享任务进投稿预览，横竖版都沿用已发布片段，再次进入不覆盖改稿。
func TestShareTaskVideoPublish(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir != "" {
		previous := i18n.Language()
		i18n.SetLanguage(i18n.Chinese)
		defer i18n.SetLanguage(previous)
	}
	a, posted, uploads := onlineShareTestApp(t)
	d := a.sharing
	until(t, posted, func() bool { return !d.loading && len(d.png) > 0 })
	d.onlineMode, d.timingReliable = "clip", true
	d.lines = []lyrics.Line{{Text: "Slow Tide", At: 2 * time.Second, AtSource: true, End: 6 * time.Second, EndSource: true}}
	d.selected = map[int]bool{0: true}
	d.clipStart, d.clipEnd = 1234*time.Millisecond, 8123*time.Millisecond
	d.fadeInMs, d.fadeOutMs = 250, 500
	a.publishOnlineShare(d)
	a.pl.Cue(framesTracks(a))
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1080, 840)
	tt.SetDark(true)
	awaitShareSucceeded(t, a, tt, posted)
	settled(tt)
	if err := tt.Click(Tf("More actions: %s", d.track.Name)); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if dir != "" {
		saveFrame(t, dir, "share-video-menu.png", tt.Image())
	}
	if err := chooseMenuItem(tt, T("Export to Stage Video")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	w := a.findVideoWork(a.route.id)
	if a.route.page != pageVideoPublish || a.nowPlaying.Peek() || a.backgroundTasksOpen || w == nil || !sameTrack(&w.Track, &d.track) {
		t.Fatalf("share did not open its own post preview: %+v", a.route)
	}
	if dir != "" {
		saveFrame(t, dir, "share-video-publish.png", tt.Image())
	}
	for _, v := range w.Versions {
		if !v.Clip || v.ClipStart != d.clipStart || v.ClipEnd != d.clipEnd || v.FadeInMs != 250 || v.FadeOutMs != 500 {
			t.Fatalf("shared clip changed: %+v", v)
		}
	}
	w.Versions[1].ClipEnd = 7 * time.Second
	w.Posts["douyin"].Title = "Edited"
	a.back()
	a.toggleBackgroundTasks()
	settled(tt)
	clickTaskMenu(t, tt, d.track.Name, T("Export to Stage Video"))
	if a.route.page != pageVideoPublish || a.route.id != w.id() || len(a.videoWorks) != 1 || w.Versions[1].ClipEnd != 7*time.Second || w.Posts["douyin"].Title != "Edited" {
		t.Fatal("reopening the task replaced the edited project")
	}
	if uploads.Load() != 1 || a.stageVideo != nil || len(a.uploadQueue) != 0 || w.busy() {
		t.Fatal("opening a draft started an export or upload")
	}
}

func onlineCardOutputApp(t *testing.T, intercept ...func(http.ResponseWriter, *http.Request) bool) (*app, *ui.Tester, chan func(), *atomic.Int32) {
	t.Helper()
	a, posted, uploads := onlineShareTestApp(t, intercept...)
	tester := ui.NewTester(func() {
		context := ui.Current()
		a.pal = paletteFor(context.Theme())
		a.shareDialog()
		a.backgroundTasksLayer()
	}, 1200, 850)
	tester.Frame()
	return a, tester, posted, uploads
}

func onlineShareTestApp(t *testing.T, intercept ...func(http.ResponseWriter, *http.Request) bool) (*app, chan func(), *atomic.Int32) {
	t.Helper()
	var uploads atomic.Int32
	var serviceMu sync.Mutex
	var snapshot string
	ready := make(map[string]string)
	service := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		serviceMu.Lock()
		defer serviceMu.Unlock()
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Set("X-MyGo-Card-Layout", "1")
		if len(intercept) > 0 && intercept[0](writer, request) {
			return
		}
		switch {
		case request.Method == http.MethodPost && request.URL.Path == "/api/shares/reuse":
			data, _ := io.ReadAll(request.Body)
			if result, ok := ready[string(data)]; ok {
				io.WriteString(writer, result)
			} else {
				writer.WriteHeader(http.StatusNoContent)
			}
		case request.Method == http.MethodPost && request.URL.Path == "/api/shares":
			data, _ := io.ReadAll(request.Body)
			snapshot = string(data)
			writer.WriteHeader(http.StatusCreated)
			json.NewEncoder(writer).Encode(shareResult{ID: "card-1", Status: "awaiting_upload"})
		case request.Method == http.MethodPut && request.URL.Path == "/api/shares/card-1/audio":
			io.Copy(io.Discard, request.Body)
			uploads.Add(1)
			writer.WriteHeader(http.StatusAccepted)
			result, _ := json.Marshal(shareResult{ID: "card-1", Status: "ready", URL: fmt.Sprintf("https://share.example/s/listening-%d", uploads.Load())})
			ready[snapshot] = string(result)
			writer.Write(result)
		default:
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(service.Close)
	previous := getShareServiceSecret
	getShareServiceSecret = func(string) ([]byte, error) { return []byte("card-test-token"), nil }
	t.Cleanup(func() { getShareServiceSecret = previous })
	audio := filepath.Join(t.TempDir(), "audio.mp3")
	if err := os.WriteFile(audio, []byte("test audio copy"), 0600); err != nil {
		t.Fatal(err)
	}
	a := newTestApp()
	a.settings.ShareServerURL = service.URL
	fake(a).lyrics = func(string) (*music.Lyrics, error) { return &music.Lyrics{}, nil }
	fake(a).stream = func(string, string) (*music.Stream, error) {
		return &music.Stream{URL: "file:///" + filepath.ToSlash(audio), Type: "mp3", Quality: "high"}, nil
	}
	posted := posts(a)
	a.openShare(music.Track{ID: "card-song", Source: "fake", Name: "Online card", Duration: 12000, URL: "https://catalog.example/song/old"})
	return a, posted, &uploads
}

func assertCardListeningQR(t *testing.T, data []byte, expected string) {
	t.Helper()
	image, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	binary, err := gozxing.NewBinaryBitmapFromImage(image)
	if err != nil {
		t.Fatal(err)
	}
	result, err := qrcode.NewQRCodeReader().Decode(binary, nil)
	if err != nil || result.GetText() != expected {
		t.Fatalf("card QR = %v, error=%v, want %q", result, err, expected)
	}
}

// 无窗口保存在线卡片选择与导出入口，供目视检查桌面及紧凑布局。
func TestShareOnlineCardLinkFrame(t *testing.T) {
	directory := os.Getenv("MM_FRAMES")
	if directory == "" {
		t.Skip("set MM_FRAMES for visual acceptance")
	}
	previousLanguage := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(previousLanguage)
	a := newTestApp()
	posted := posts(a)
	a.settings.ShareServerURL = "https://music.zxbdwy.online"
	a.sharing = &shareDraft{
		open: ui.NewSignal(true), onlineMode: "full", onlineQuality: "high", cardOnline: true,
		track:    music.Track{ID: "card-preview", Source: "fake", Name: "把这一刻，唱给你听", Artists: []music.Artist{{Name: "Oh MyGo Music"}}, Duration: 12000},
		selected: map[int]bool{0: true, 2: true},
		cover:    coverImage(s.RGB(39, 75, 95), s.RGB(160, 103, 121)),
		lines: []lyrics.Line{
			{Text: "让风慢慢经过", Translation: "Let the evening wind pass softly.", At: time.Second, End: 3 * time.Second},
			{Text: "你会听见远方", At: 4 * time.Second, End: 7 * time.Second},
			{Text: "我们一起出发", Translation: "Let's set out together.", At: 8 * time.Second, End: 11 * time.Second},
		},
	}
	for _, size := range []struct {
		width, height int
		name          string
		dark          bool
	}{
		{1200, 850, "online-card-link-desktop.png", true},
		{1200, 850, "online-card-link-light.png", false},
		{760, 640, "online-card-link-compact.png", true},
	} {
		tester := ui.NewTesterWith(func() { context := ui.Current(); a.pal = paletteFor(context.Theme()); a.shareDialog() }, float32(size.width), float32(size.height), ui.TesterOptions{Dark: size.dark})
		tester.Frame()
		a.requestShareRender()
		untilShare(t, tester, posted, a.sharing, "preview", func() bool { return a.sharing.preview != nil })
		settled(tester)
		saveFrame(t, directory, size.name, tester.Image())
		a.sharing.onlinePublishing = true
		a.sharing.status = T("Checking existing shares…")
		tester.Frame()
		saveFrame(t, directory, "loading-"+size.name, tester.Image())
		a.sharing.onlinePublishing = false
		a.sharing.status = ""
		tester.Frame()
	}
}

// 片段范围和真实解码试听的播放、暂停状态各保存一张图。
func TestShareClipTimelineRealFrame(t *testing.T) {
	directory := os.Getenv("MM_FRAMES")
	if directory == "" {
		t.Skip("set MM_FRAMES for visual acceptance")
	}
	previousLanguage := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(previousLanguage)

	a := newTestApp()
	a.volume = 0
	audioPath := filepath.Join(t.TempDir(), "clip.wav")
	if err := os.WriteFile(audioPath, testWAV(8000, make([]int16, 2*8000*5)), 0600); err != nil {
		t.Fatal(err)
	}
	fake(a).stream = func(string, string) (*music.Stream, error) {
		return &music.Stream{URL: music.FileURL(audioPath), Type: "wav", Quality: "high", PlaybackID: "take-1"}, nil
	}
	track := music.Track{
		ID: "share-clip-real", Source: "fake", Name: "把这一刻，唱给你听",
		Artists: []music.Artist{{Name: "林间电台"}}, Duration: 5000,
	}
	draft := &shareDraft{
		open: ui.NewSignal(true), track: track, onlineMode: "clip", onlineQuality: "high", cardOnline: true, timingReliable: true,
		selected: map[int]bool{0: true, 2: true},
		cover:    coverImage(s.RGB(30, 52, 96), s.RGB(206, 74, 106)),
		lines: []lyrics.Line{
			{Text: "让这一刻，唱给你听", Translation: "This moment is a song for you", At: 1200 * time.Millisecond, End: 1800 * time.Millisecond, AtSource: true, EndSource: true},
			{Text: "风越过海面，留下一片星光", Translation: "Across the sea, the wind leaves starlight", At: 2200 * time.Millisecond, End: 2800 * time.Millisecond, AtSource: true, EndSource: true},
			{Text: "この歌を、あなたに届けたい", Translation: "想把这首歌，唱给你听", At: 3200 * time.Millisecond, End: 3900 * time.Millisecond, AtSource: true, EndSource: true},
		},
		clipStart: 500 * time.Millisecond, clipEnd: 4500 * time.Millisecond, clipHead: 2200 * time.Millisecond,
	}
	a.sharing = draft
	posted := posts(a)
	tester := ui.NewTesterWith(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.shareDialog()
	}, 880, 580, ui.TesterOptions{Dark: true})
	tester.SetTitleBar(ui.TitleBar{Height: buttonsHeight, Right: 138})
	a.requestShareRender()
	until(t, posted, func() bool {
		tester.Frame()
		return draft.preview != nil
	})
	settled(tester)
	clickShare(t, tester, T("Listening Link"))
	clickShare(t, tester, T("Edit Clip"))
	e := draft.clipEditor
	if e == nil {
		t.Fatal("clip editor did not open")
	}
	defer a.closeShareClip(draft)
	until(t, posted, func() bool { tester.Frame(); return !e.t.loading })
	if !e.t.hasWave() || e.recording != "take-1" {
		t.Fatalf("missing local recording: %s", e.t.waveError)
	}
	settled(tester)
	saveFrame(t, directory, "share-clip-real-range.png", tester.Image())
	tester.Resize(1280, 840)
	settled(tester)
	saveFrame(t, directory, "share-clip-1280.png", tester.Image())
	tester.Resize(880, 580)
	settled(tester)
	clickShare(t, tester, T("Expand timeline"))
	settled(tester)
	saveFrame(t, directory, "share-clip-880.png", tester.Image())
	clickShare(t, tester, T("Clip shortcuts"))
	settled(tester)
	saveFrame(t, directory, "share-clip-help.png", tester.Image())
	tester.Key(0, ui.KeyEscape)
	settled(tester)
	clickShare(t, tester, T("Play Preview"))
	until(t, posted, func() bool { tester.Frame(); return e.audio != nil || !e.t.playing })
	if e.audio == nil || !e.audio.Playing() {
		t.Fatal("local clip did not start")
	}
	saveFrame(t, directory, "share-clip-real-playing.png", tester.Image())
	clickShare(t, tester, T("Pause Preview"))
	clickShare(t, tester, T("Finish clip"))
	if draft.track.PlaybackID != "take-1" || draft.clipEditor != nil || e.audio != nil {
		t.Fatal("clip did not save the recording or release the preview")
	}
	until(t, posted, func() bool { tester.Frame(); return !draft.rendering })

	// 已发布状态复用同一段时间轴，二维码和状态只在有效快照下出现。
	draft.onlineURL = "https://music.zxbdwy.online/s/preview-example"
	draft.onlinePublishedRevision = draft.onlineRevision
	draft.status = T("Online link ready")
	tester.Frame()
	saveFrame(t, directory, "share-clip-real-published.png", tester.Image())
}

func closeShareLinkSettings(t *testing.T, tester *ui.Tester) {
	t.Helper()
	if _, ok := tester.Find(T("Audio Quality")); ok {
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
	}
}

// chooseShareMenuItem picks an item of a share dialog menu, which opens in the
// window rather than as the system's menu.
func chooseShareMenuItem(t *testing.T, tester *ui.Tester, field string, path ...string) {
	t.Helper()
	link := field == T("Audio Quality") || field == T("Card Link") || field == T("Listen Mode")
	if link {
		clickShare(t, tester, T("Listening Link"))
		defer closeShareLinkSettings(t, tester)
	}
	if err := tester.Click(field); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	for _, label := range path {
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
}

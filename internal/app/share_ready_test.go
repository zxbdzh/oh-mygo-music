package app

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync/atomic"
	"testing"
)

// 在线预览先有无听歌码的图片，此时点击复制曾会让用户意外开始上传。
func TestShareOnlineImageRequiresLink(t *testing.T) {
	a, tt, posted, _ := onlineCardOutputApp(t)
	d := a.sharing
	untilShare(t, tt, posted, d, "first image", func() bool { return len(d.png) > 0 })
	for _, label := range []string{"Copy Image", "Save PNG"} {
		if button, ok := tt.AccessNamed(label); !ok || !button.Disabled {
			t.Errorf("%s available without a listening link", label)
		}
	}
	a.copyShareImage(d)
	if d.onlinePublishing || len(a.backgroundTasks) != 0 {
		t.Fatal("image action started a publication")
	}
}

// 领取时服务短暂不可用应自动再校验，不应该要求用户重做成功的分享。
func TestShareRecoversTransientVerification(t *testing.T) {
	var checks atomic.Int32
	a, tt, posted, uploads := onlineCardOutputApp(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/api/shares/reuse" && checks.Add(1) == 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return true
		}
		return false
	})
	d := a.sharing
	untilShare(t, tt, posted, d, "first image", func() bool { return len(d.png) > 0 })
	clickShare(t, tt, "Create Listen Link")
	awaitShareSucceeded(t, a, tt, posted)
	prev := copyImage
	defer func() { copyImage = prev }()
	var copied atomic.Int32
	copyImage = func([]byte) error { copied.Add(1); return nil }
	clickShare(t, tt, "Copy Image")
	until(t, posted, func() bool { tt.Frame(); return !d.exporting })
	if copied.Load() != 1 || uploads.Load() != 1 || checks.Load() != 3 {
		t.Fatalf("copies=%d uploads=%d checks=%d status=%s", copied.Load(), uploads.Load(), checks.Load(), d.status)
	}
}

// 永久错误和已经收到上传指令的请求都不能再次提交。
func TestShareNoReplay(t *testing.T) {
	for _, tc := range []struct {
		result *shareResult
		err    error
	}{
		{nil, &shareServiceError{Status: http.StatusForbidden}},
		{nil, &shareServiceError{Status: http.StatusNotImplemented}},
		{nil, &url.Error{Err: errors.New("redirect rejected")}},
		{nil, &url.Error{Err: context.Canceled}},
		{&shareResult{ID: "uploading"}, &shareServiceError{Status: http.StatusBadGateway}},
	} {
		calls := 0
		result, err := retryShareRequest(context.Background(), func() (*shareResult, error) {
			calls++
			return tc.result, tc.err
		})
		if calls != 1 || err != tc.err || result != tc.result {
			t.Fatalf("replayed or lost %v, calls=%d result=%v err=%v", tc.err, calls, result, err)
		}
	}
}

// 首次提交和状态查询分别遇到短暂故障时，保持同一请求键和分享 ID，不能另起上传。
func TestShareTransientCreateAndPoll(t *testing.T) {
	var creates, polls atomic.Int32
	var key string
	a, tt, posted, uploads := onlineCardOutputApp(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/api/shares":
			if creates.Add(1) == 1 {
				key = r.Header.Get("Idempotency-Key")
				w.WriteHeader(http.StatusBadGateway)
				return true
			}
			if key == "" || r.Header.Get("Idempotency-Key") != key {
				t.Error("the retry changed its submission key")
			}
			w.Write([]byte(`{"id":"one","status":"processing"}`))
		case "/api/shares/one":
			if polls.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return true
			}
			w.Write([]byte(`{"id":"one","status":"ready","url":"https://share.example/s/one"}`))
		default:
			return false
		}
		return true
	})
	d := a.sharing
	untilShare(t, tt, posted, d, "first image", func() bool { return len(d.png) > 0 })
	clickShare(t, tt, "Create Listen Link")
	until(t, posted, func() bool { tt.Frame(); return !d.onlinePublishing && !d.rendering })
	if !a.shareImageReady(d) || creates.Load() != 2 || polls.Load() != 2 || uploads.Load() != 0 {
		t.Fatalf("creates=%d polls=%d uploads=%d err=%v", creates.Load(), polls.Load(), uploads.Load(), d.onlineError)
	}
	assertCardListeningQR(t, d.png, "https://share.example/s/one")
	// 有效的发布状态不能让旧预览或缺码图变成可以复制的成品。
	d.qrRectOK = false
	if a.shareImageReady(d) {
		t.Fatal("online image without a rendered QR code was available")
	}
	d.qrRectOK, d.pngURL = true, "https://share.example/s/old"
	if a.shareImageReady(d) {
		t.Fatal("online image with a stale QR code was available")
	}
}

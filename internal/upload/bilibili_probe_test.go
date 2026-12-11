//go:build windows

package upload

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// B 站投稿页的现场快照：自动化脚本照着它写选择器。
// 需要真人扫码，只在 MM_BILI_LOGIN=1 时运行，窗口会一直等登录完成。
func TestBilibiliUploadPageProbe(t *testing.T) {
	if os.Getenv("MM_BILI_LOGIN") == "" {
		t.Skip("set MM_BILI_LOGIN=1 to sign in and probe the bilibili upload page")
	}
	dir := filepath.Join(os.TempDir(), "mygo-bili-probe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	w := mygo.NewWindow(mygo.WindowOptions{Width: 1180, Height: 900, UseContentSize: true, Title: "Bilibili probe"})
	defer w.Destroy()

	dump := func(stage string) {
		raw, err := w.Page().Eval(`JSON.stringify({
			href: location.href,
			title: document.title,
			fileInputs: document.querySelectorAll('input[type=file]').length,
			body: (document.body.innerText || '').slice(0, 600),
			controls: [...document.querySelectorAll('input,button,textarea,[contenteditable="true"]')].map(el => ({
				tag: el.tagName,
				type: el.type || '',
				accept: el.accept || '',
				placeholder: el.getAttribute('placeholder') || '',
				text: (el.innerText || '').trim().slice(0, 40),
				cls: String(el.className || '').slice(0, 90)
			}))
		})`)
		if err != nil {
			t.Logf("%s: %v", stage, err)
			return
		}
		out := filepath.Join(dir, stage+"-"+time.Now().Format("150405")+".json")
		if err := os.WriteFile(out, []byte(raw.(string)), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", out)
	}

	w.Page().LoadURL("https://member.bilibili.com/platform/upload/video/frame")
	// 没登录时会被 passport 接管；登录完成后要自己回到投稿页，因为跳回来的是首页。
	signedIn, stable := false, 0
	deadline := time.Now().Add(6 * time.Minute)
	tick := time.Now()
	for time.Now().Before(deadline) {
		v, err := w.Page().Eval(`location.host !== 'passport.bilibili.com'`)
		if err == nil && v == true {
			stable++
			if stable >= 3 {
				signedIn = true
				break
			}
		} else {
			stable = 0
		}
		if time.Since(tick) > 20*time.Second {
			tick = time.Now()
			if v, err := w.Page().Eval(`JSON.stringify([location.href, (document.body.innerText || '').slice(0, 30)])`); err == nil {
				t.Logf("waiting: %v", v)
			}
		}
		time.Sleep(time.Second)
	}
	if !signedIn {
		dump("landing")
		t.Fatal("still signed out after 6 minutes")
	}
	t.Log("signed in")
	w.Page().LoadURL("https://member.bilibili.com/platform/upload/video/frame")
	if err := waitPage(w, `document.querySelectorAll('input[type=file]').length > 0`, time.Minute); err != nil {
		t.Fatalf("upload page: %v", err)
	}
	time.Sleep(5 * time.Second)
	dump("upload")
	name := filepath.Join(dir, "done-"+time.Now().Format("150405")+".ok")
	if err := os.WriteFile(name, []byte(fmt.Sprintf("done at %s", time.Now())), 0o644); err != nil {
		t.Fatal(err)
	}
}

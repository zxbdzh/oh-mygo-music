//go:build windows

package upload

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// B 站投稿页收下本地文件后长什么样：填完稿件信息才点投稿，这里只抓表单。
// 只在 MM_BILI_UPLOAD=1 时运行，会把样片传进 B 站账号（不点投稿就不公开）。
func TestBilibiliFillForm(t *testing.T) {
	if os.Getenv("MM_BILI_UPLOAD") == "" {
		t.Skip("set MM_BILI_UPLOAD=1 to upload a sample into the bilibili form")
	}
	sample := os.Getenv("MM_BILI_SAMPLE")
	if sample == "" {
		sample = `F:\tmp\mygo-upload\sample2-9x16.mp4`
	}
	dir := filepath.Join(os.TempDir(), "mygo-bili-probe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	w := mygo.NewWindow(mygo.WindowOptions{Width: 1180, Height: 900, UseContentSize: true, Title: "Bilibili upload"})
	defer w.Destroy()

	w.Page().LoadURL("https://member.bilibili.com/platform/upload/video/frame")
	if err := waitPage(w, `document.querySelector('.bcc-upload-wrapper') !== null`, time.Minute); err != nil {
		t.Fatalf("upload page: %v", err)
	}
	_, _ = w.Page().Eval(`(() => {
		const tip = [...document.querySelectorAll('button')].find(b => (b.innerText || '').trim() === '知道了');
		if (tip) tip.click();
		return true;
	})()`)

	// 站点的上传组件每次渲染都会重建文件框，塞进去的文件随即丢失；
	// 页面上写的是「点击上传或将视频拖拽到此区域」，那就真拖一个进去。
	done := make(chan error, 1)
	if err := w.DropFiles(`.bcc-upload-wrapper`, []string{sample}, func(err error) { done <- err }); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("drop: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("drop never answered")
	}
	t.Log("dropped the sample")

	// 收下文件后页面换成稿件信息表单，标题输入框出现就算接上了。
	if err := waitPage(w, `document.querySelector('input[placeholder*="标题"], textarea[placeholder*="标题"]') !== null`, 5*time.Minute); err != nil {
		raw, _ := w.Page().Eval(`JSON.stringify({href: location.href, body: (document.body.innerText || '').slice(0, 500)})`)
		t.Fatalf("form did not open: %v %v", err, raw)
	}
	time.Sleep(8 * time.Second)

	raw, err := w.Page().Eval(`JSON.stringify({
		href: location.href,
		body: (document.body.innerText || '').slice(0, 900),
		controls: [...document.querySelectorAll('input,button,textarea,[contenteditable="true"]')].map(el => ({
			tag: el.tagName,
			type: el.type || '',
			placeholder: el.getAttribute('placeholder') || '',
			text: (el.innerText || '').trim().slice(0, 40),
			value: (el.value || '').slice(0, 40),
			cls: String(el.className || '').slice(0, 90)
		}))
	})`)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "form-"+time.Now().Format("150405")+".json")
	if err := os.WriteFile(out, []byte(raw.(string)), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s", out)
}

//go:build windows

package upload

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// B 站稿件表单里「分区」选择器的结构，以及怎么把它从默认的科技数码改成音乐区。
// 只在 MM_BILI_CATEGORY=1 时运行，会把样片传进 B 站账号（不点投稿就不公开）。
func TestBilibiliCategory(t *testing.T) {
	if os.Getenv("MM_BILI_CATEGORY") == "" {
		t.Skip("set MM_BILI_CATEGORY=1 to probe the bilibili category picker")
	}
	sample := `F:\tmp\mygo-upload\sample2-9x16.mp4`
	w := mygo.NewWindow(mygo.WindowOptions{Width: 1180, Height: 900, UseContentSize: true, Title: "bilibili category"})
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
	opened := false
	for attempt := 0; attempt < 4 && !opened; attempt++ {
		time.Sleep(2 * time.Second)
		done := make(chan error, 1)
		if err := w.DropFiles(`.bcc-upload-wrapper`, []string{sample}, func(err error) { done <- err }); err != nil {
			t.Fatal(err)
		}
		<-done
		opened = waitPage(w, `document.querySelector('input[placeholder="请输入稿件标题"]') !== null`, 40*time.Second) == nil
	}
	if !opened {
		t.Fatal("form did not open")
	}
	time.Sleep(5 * time.Second)

	if v, err := w.Page().Eval(`(() => {
		const host = document.querySelector('.video-human-type');
		return host ? host.outerHTML.slice(0, 1500) : 'missing';
	})()`); err == nil {
		t.Logf("category markup: %v", v)
	}

	// 指针序列点在控制器上，看会不会展开。
	if v, err := w.Page().Eval(`(() => {
		const ctrl = document.querySelector('.video-human-type .select-controller');
		if (!ctrl) return 'no controller';
		for (const kind of ['pointerdown', 'mousedown', 'pointerup', 'mouseup', 'click']) {
			ctrl.dispatchEvent(new MouseEvent(kind, {bubbles: true, cancelable: true, view: window}));
		}
		return 'dispatched';
	})()`); err != nil {
		t.Logf("click category: %v", err)
	} else {
		t.Logf("click category: %v", v)
	}
	time.Sleep(2 * time.Second)

	// 选一级「音乐」后，二级列表会跟着展开，再从里面挑一个最合适的。
	if v, err := w.Page().Eval(`(() => {
		const item = [...document.querySelectorAll('.drop-list-v2-item')].find(e => (e.innerText || '').trim() === '音乐');
		if (!item) return 'no 音乐';
		item.click();
		return 'clicked 音乐';
	})()`); err == nil {
		t.Logf("select music: %v", v)
	}
	time.Sleep(2 * time.Second)
	if v, err := w.Page().Eval(`JSON.stringify([...document.querySelectorAll('.drop-list-v2-item')]
		.filter(e => e.offsetHeight > 0)
		.map(e => (e.innerText || '').trim()).slice(0, 35))`); err == nil {
		t.Logf("music children: %v", v)
	}
	if v, err := w.Page().Eval(`(() => {
		const host = document.querySelector('.video-human-type');
		return host ? host.outerHTML.slice(0, 1800) : 'missing';
	})()`); err == nil {
		t.Logf("after music markup: %v", v)
	}
	if v, err := w.Page().Eval(`JSON.stringify([...document.querySelectorAll('.video-human-type .select-controller')].map(e => ({text: e.innerText.trim(), html: e.outerHTML.slice(0, 350)})))`); err == nil {
		t.Logf("controllers after music: %v", v)
	}
}

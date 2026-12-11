//go:build windows

package upload

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// B 站稿件表单里「添加封面」到底怎么才能点开：几种输入方式轮流试，看哪种弹出对话框。
// 只在 MM_BILI_COVER=1 时运行，会把样片传进 B 站账号（不点投稿就不公开）。
func TestBilibiliCover(t *testing.T) {
	if os.Getenv("MM_BILI_COVER") == "" {
		t.Skip("set MM_BILI_COVER=1 to probe the bilibili cover dialog")
	}
	sample := `F:\tmp\mygo-upload\sample2-9x16.mp4`
	if v := os.Getenv("MM_BILI_SAMPLE"); v != "" {
		sample = v
	}
	w := mygo.NewWindow(mygo.WindowOptions{Hidden: true, Width: 1180, Height: 900, UseContentSize: true, Title: "bilibili cover", Page: mygo.PageOptions{BackgroundThrottling: mygo.ThrottlingOff}})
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
		if err := <-done; err != nil {
			t.Fatalf("drop: %v", err)
		}
		opened = waitPage(w, `document.querySelector('input[placeholder="请输入稿件标题"]') !== null`, 40*time.Second) == nil
	}
	if !opened {
		t.Fatal("form did not open")
	}
	time.Sleep(10 * time.Second)

	// 封面区当前状态，先记下来。
	if v, err := w.Page().Eval(`(() => {
		const el = document.querySelector('.cover-module');
		return el ? el.outerHTML.slice(0, 600) : 'missing';
	})()`); err == nil {
		t.Logf("cover module: %v", v)
	}

	report := func(stage string) {
		v, err := w.Page().Eval(`JSON.stringify({
			stage: '` + stage + `',
			overlays: [...document.querySelectorAll('body *')].filter(e => {
				const s = getComputedStyle(e);
				return (s.position === 'fixed' || s.position === 'absolute') && e.offsetHeight > 80 && e.offsetWidth > 200 && /dialog|modal|crop|drawer|upload-cover|cover-editor/i.test(String(e.className || ''));
			}).map(e => String(e.className || '').slice(0, 50)).slice(0, 8),
			inputs: [...document.querySelectorAll('input[type=file]')].map(i => i.accept.slice(0, 12)),
			bodyHas: (document.body.innerText || '').includes('上传封面')
		})`)
		if err != nil {
			t.Logf("%s: %v", stage, err)
			return
		}
		t.Logf("%v", v)
	}
	report("form")

	// 失败恢复后若仍有未提交内容，必须明确记录，避免无人知晓地累积队列。
	if v, err := w.Page().Eval(`(() => { const text = document.body.innerText || ''; return text.match(/本地浏览器存在\s*\d+个未提交的视频/)?.[0] || 'none'; })()`); err == nil {
		t.Logf("pending queue before probe upload: %v", v)
	}
	// 1) 真实鼠标点击（CDP）。
	done := make(chan error, 1)
	if err := w.ClickElement(`.cover-empty-pill`, func(err error) { done <- err }); err == nil {
		<-done
	}
	time.Sleep(3 * time.Second)
	report("cdp-click")

	// 2) 一串指针事件。
	_, _ = w.Page().Eval(`(() => {
		const el = document.querySelector('.cover-slot');
		if (!el) return 'missing';
		for (const kind of ['pointerdown', 'mousedown', 'pointerup', 'mouseup', 'click']) {
			el.dispatchEvent(new MouseEvent(kind, {bubbles: true, cancelable: true, view: window}));
		}
		return true;
	})()`)
	time.Sleep(3 * time.Second)
	report("pointer-seq")

	// 4) 既然指针序列能开封面框，就把它走完：塞封面图、点完成、点存草稿。
	cover := `F:\tmp\mygo-upload\cover-test.png`
	if v := os.Getenv("MM_BILI_COVER_IMAGE"); v != "" {
		cover = v
	}
	if v, err := w.Page().Eval(`JSON.stringify([...document.querySelectorAll('.cover-phone-view-home-video-img img, .cover-phone-view-space-video-img img')].map(e=>({src:e.src,complete:e.complete,width:e.naturalWidth,height:e.naturalHeight})))`); err == nil {
		t.Logf("cover previews before injection: %v", v)
	}
	if _, err := w.Page().Eval(`window.__coverEvents=[]; document.addEventListener('input',e=>{if(e.target?.type==='file')window.__coverEvents.push({type:'input',accept:e.target.accept,files:e.target.files?.length})},true); document.addEventListener('change',e=>{if(e.target?.type==='file')window.__coverEvents.push({type:'change',accept:e.target.accept,files:e.target.files?.length})},true)`); err != nil {
		t.Fatal(err)
	}
	done = make(chan error, 1)
	if err := w.SetFileInputFiles(`input[type=file][accept*="image"]`, []string{cover}, func(err error) { done <- err }); err != nil {
		t.Fatalf("cover file: %v", err)
	}
	<-done
	time.Sleep(4 * time.Second)
	report("cover-image")

	// 只检查当前可见的封面编辑器，避免误点页面里隐藏的其他确认框。
	if v, err := w.Page().Eval(`JSON.stringify([...document.querySelectorAll('.cover-editor')].map(e => ({
		visible: !!e.offsetHeight,
		text: (e.innerText || '').slice(-1000),
		actions: [...e.querySelectorAll('button,[role=button],[class*=btn]')].map(b => ({text: (b.innerText || '').trim().slice(0,60), cls: String(b.className || '').slice(0,80), visible: !!b.offsetHeight}))
	})))`); err != nil {
		t.Fatal(err)
	} else {
		t.Logf("cover editor: %v", v)
	}
	if v, err := w.Page().Eval(`JSON.stringify([...document.querySelectorAll('.cover-editor *')].filter(e => e.offsetHeight && e.children.length === 0 && (e.innerText || '').trim() === '完成').map(e => ({html:e.outerHTML, parent:e.parentElement.outerHTML.slice(0,1500)})))`); err != nil {
		t.Fatal(err)
	} else {
		t.Logf("completion targets: %v", v)
	}
	if v, err := w.Page().Eval(`JSON.stringify({
		events:window.__coverEvents,
		media:[...document.querySelectorAll('.cover-editor img, .cover-editor canvas')].map(e=>({tag:e.tagName,cls:String(e.className),width:e.naturalWidth||e.width,height:e.naturalHeight||e.height,complete:e.complete,src:e.currentSrc?.startsWith('blob:') ? e.currentSrc : '',parent:String(e.parentElement?.className)})),
		inputs:[...document.querySelectorAll('input[type=file][accept*="image"]')].map(i=>({accept:i.accept,files:[...i.files].map(f=>({name:f.name,type:f.type,size:f.size}))})),
		crop:[...document.querySelectorAll('.cover-editor .crop-box-fixed')].map(e=>({html:e.outerHTML.slice(0,1200),images:[...e.querySelectorAll('img')].map(i=>({src:i.src.slice(0,100),complete:i.complete,width:i.naturalWidth,height:i.naturalHeight})),canvases:e.querySelectorAll('canvas').length,background:getComputedStyle(e).backgroundImage}))
	})`); err != nil {
		t.Fatal(err)
	} else {
		t.Logf("cover preview evidence: %v", v)
	}
}

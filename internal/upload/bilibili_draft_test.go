//go:build windows

package upload

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"testing"
	"time"

	"github.com/egoist/mygo"
)

// 清理用户明确授权删除的固定数量未提交视频；提示数量或按钮结构不符则不操作。
func TestBilibiliClearPendingQueue(t *testing.T) {
	if os.Getenv("MYGO_E2E") == "" || os.Getenv("MM_BILI_CLEAR_QUEUE") == "" {
		t.Skip("set MYGO_E2E=1 MM_BILI_CLEAR_QUEUE=1 MM_BILI_CLEAR_COUNT=N to clear the authorized pending queue")
	}
	count := os.Getenv("MM_BILI_CLEAR_COUNT")
	if count == "" {
		t.Fatal("MM_BILI_CLEAR_COUNT must match the exact count authorized by the user")
	}
	phrase := "本地浏览器存在" + count + "个未提交的视频"
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	w := mygo.NewWindow(mygo.WindowOptions{Hidden: true, Width: 1180, Height: 900, UseContentSize: true, Page: mygo.PageOptions{BackgroundThrottling: mygo.ThrottlingOff}})
	defer w.Destroy()
	if err := w.Page().LoadURL(bilibiliUploadURL); err != nil {
		t.Fatal(err)
	}
	if err := waitBilibiliUploadPage(ctx, w); err != nil {
		t.Fatal(err)
	}
	if err := waitJS(ctx, w, fmt.Sprintf(`document.body.innerText.includes(%s)`, jsString(phrase)), 20*time.Second); err != nil {
		t.Fatalf("expected exactly the authorized pending queue count (%s)", phrase)
	}
	v, err := w.Page().Eval(fmt.Sprintf(`(() => {
		const phrase = %s;
		const prompt = [...document.querySelectorAll('.entrance-tip')].find(e => (e.innerText || '').includes(phrase));
		if (!prompt) return false;
		const group = prompt.querySelector('.tip-btn-group');
		const buttons = [...(group?.children || [])].filter(e => (e.innerText || '').trim() === '不用了' && e.offsetWidth > 0 && e.offsetHeight > 0);
		if (buttons.length !== 1) return false;
		const el = buttons[0], rect = el.getBoundingClientRect();
		const init = {bubbles:true, cancelable:true, view:window, button:0, buttons:1, clientX:rect.left + rect.width/2, clientY:rect.top + rect.height/2};
		el.dispatchEvent(new PointerEvent('pointerdown', {...init, pointerId:1, pointerType:'mouse'}));
		el.dispatchEvent(new MouseEvent('mousedown', init));
		el.dispatchEvent(new PointerEvent('pointerup', {...init, buttons:0, pointerId:1, pointerType:'mouse'}));
		el.dispatchEvent(new MouseEvent('mouseup', {...init, buttons:0}));
		el.dispatchEvent(new MouseEvent('click', {...init, buttons:0}));
		return true;
	})()`, jsString(phrase)))
	if err != nil || v != true {
		t.Fatalf("refused to clear queue: exact prompt or visible button mismatch: %v (%v)", v, err)
	}
	if err := waitJS(ctx, w, fmt.Sprintf(`![...document.querySelectorAll('.entrance-tip')].some(e => (e.innerText || '').includes(%s))`, jsString(phrase)), 20*time.Second); err != nil {
		t.Fatalf("pending queue prompt remains after clear: %v", err)
	}
	t.Logf("cleared the %s authorized pending video records; no new upload was started", count)
}

// 只读记录投稿页未提交队列数量，便于失败后判断是否需要用户再次授权清理。
func TestBilibiliPendingUploadQueueSnapshot(t *testing.T) {
	if os.Getenv("MYGO_E2E") == "" || os.Getenv("MM_BILI_QUEUE_SNAPSHOT") == "" {
		t.Skip("set MYGO_E2E=1 MM_BILI_QUEUE_SNAPSHOT=1 to inspect the pending upload queue")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	w := mygo.NewWindow(mygo.WindowOptions{Hidden: true, Width: 1180, Height: 900, UseContentSize: true, Page: mygo.PageOptions{BackgroundThrottling: mygo.ThrottlingOff}})
	defer w.Destroy()
	if err := w.Page().LoadURL(bilibiliUploadURL); err != nil {
		t.Fatal(err)
	}
	if err := waitBilibiliUploadPage(ctx, w); err != nil {
		t.Fatal(err)
	}
	v, err := w.Page().Eval(`(() => { const text = document.body.innerText || ''; return text.match(/本地浏览器存在\s*\d+个未提交的视频/)?.[0] || 'no pending queue prompt'; })()`)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("read-only pending upload queue: %v", v)
	if detail, err := w.Page().Eval(`JSON.stringify([...document.querySelectorAll('.entrance-tip')].map(e => ({text:(e.innerText || '').slice(0,1000),html:e.outerHTML.slice(0,3000)})))`); err == nil {
		t.Logf("pending upload prompt details: %v", detail)
	}
}

// 真实保存草稿后重新打开管理页核验，防止把点过按钮或未保存提示误报成投稿成功。
// 双重开关避免日常测试上传文件；此用例绝不点击公开投稿。
func TestBilibiliDraft(t *testing.T) {
	if os.Getenv("MYGO_E2E") == "" || os.Getenv("MM_BILI_DRAFT") == "" {
		t.Skip("set MYGO_E2E=1 MM_BILI_DRAFT=1 to save a private test draft")
	}
	post := BilibiliPost{
		Video: `F:\tmp\mygo-upload\sample2-9x16.mp4`,
		Cover: `F:\tmp\mygo-upload\cover-test.png`,
		Title: "律动视频草稿验证-" + time.Now().Format("20060102-150405"),
		Tag:   "律动视频",
	}
	if path := os.Getenv("MM_BILI_SAMPLE"); path != "" {
		post.Video = path
	}
	if path := os.Getenv("MM_BILI_COVER_IMAGE"); path != "" {
		post.Cover = path
	}
	for _, path := range []string{post.Video, post.Cover} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	w := mygo.NewWindow(mygo.WindowOptions{
		Hidden: true, Width: 1180, Height: 900, UseContentSize: true,
		Page: mygo.PageOptions{BackgroundThrottling: mygo.ThrottlingOff},
	})
	defer w.Destroy()
	t.Logf("保存不公开的草稿：%s", post.Title)
	if err := SubmitBilibiliDraft(ctx, w, post); err != nil {
		t.Fatalf("save draft: %v (%s)", err, bilibiliSnapshot(w))
	}
	if err := w.Page().LoadURL(bilibiliManageURL); err != nil {
		t.Fatal(err)
	}
	if err := waitBilibiliRecord(ctx, w, []string{post.Title, strings.TrimSuffix(filepath.Base(post.Video), filepath.Ext(post.Video))}, "草稿"); err != nil {
		t.Fatalf("draft not persisted: %v (%s)", err, bilibiliSnapshot(w))
	}
	t.Log("重新打开管理页后仍能找到本次草稿，未执行公开投稿")
}

// 封面图片就绪后，只有封面编辑器底栏的自绘「完成」按钮能提交封面。
func TestBilibiliCoverCompletion(t *testing.T) {
	if os.Getenv("MYGO_E2E") == "" {
		t.Skip("set MYGO_E2E=1 to run the hidden WebView test")
	}
	cover := filepath.Join(t.TempDir(), "cover.svg")
	if err := os.WriteFile(cover, []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="9"><rect width="16" height="9" fill="blue"/></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	w := mygo.NewWindow(mygo.WindowOptions{Hidden: true, Width: 640, Height: 480})
	defer w.Destroy()
	w.Page().LoadHTML(`<div class="cover-slot">添加封面</div>
<body class="risk-captcha-adapt">
<button id="unrelated">完成</button>
<div class="cover-editor" hidden>
  <input type="file" accept="image/*"><div class="crop-box-fixed"></div><div class="cover-phone-view-home-video-img"><img src="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='1' height='1'/%3E"></div>
  <div class="cover-editor-button"><div class="button cancel">取消</div><div class="button submit">完成</div></div>
</div>
<script>
const slot = document.querySelector('.cover-slot');
const editor = document.querySelector('.cover-editor');
let preview;
let coverFile;
window.actions = [];
slot.onclick = () => { editor.hidden = false; };
document.querySelector('#unrelated').onclick = () => actions.push('unrelated');
// 线上 16:9 预览只在点「个人空间」后创建，而且节点在编辑器之外。
editor.querySelector('input').onchange = event => {
  coverFile = event.target.files[0];
  preview = editor.querySelector('.cover-phone-view-home-video-img img');
  preview.src = URL.createObjectURL(coverFile);
};
// 线上 16:9 槽位无法通过脚本填充，点「完成」不关闭编辑器时必须走取消，且不许报错。
editor.querySelector('.cancel').onclick = () => {
  actions.push('cancel');
  editor.hidden = true;
};
editor.querySelector('.submit').onclick = () => {
  actions.push('cover');
  if (!preview?.naturalWidth) return;
};
</script>`, "")
	if err := waitJS(ctx, w, `!!document.querySelector('.cover-slot')`, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := setBilibiliCover(ctx, w, cover); err != nil {
		t.Fatal(err)
	}
	// 完成被拒后必须自动取消，且不把这次封面当成成功。
	if v, err := w.Page().Eval(`JSON.stringify(actions)`); err != nil || v != `["cover","cancel"]` {
		t.Fatalf("cover completion actions = %v, %v", v, err)
	}
	if v, err := w.Page().Eval(`!!document.querySelector('.cover-editor')?.offsetHeight`); err != nil || v != false {
		t.Fatalf("cover editor still open after cancel: %v, %v", v, err)
	}
	if _, err := w.Page().Eval(`document.body.insertAdjacentHTML('beforeend', '<section id="queue"><p>本地浏览器存在30个未提交的视频</p><button>继续编辑</button><button>不用了</button></section><div id="hidden-captcha" class="risk-captcha-adapt" style="display:none;width:100px;height:100px"></div>')`); err != nil {
		t.Fatal(err)
	}
	if err := waitBilibiliUploadQueue(w); err == nil {
		t.Fatal("pending local upload queue was not detected")
	}
	if _, err := w.Page().Eval(`document.querySelector('#queue').remove()`); err != nil {
		t.Fatal(err)
	}
	if err := waitBilibiliNotChallenged(ctx, w); err != nil {
		t.Fatalf("hidden verification element was treated as active: %v", err)
	}
	if _, err := w.Page().Eval(`document.querySelector('#hidden-captcha').style.display = 'block'`); err != nil {
		t.Fatal(err)
	}
	if err := waitBilibiliNotChallenged(ctx, w); err == nil {
		t.Fatal("visible verification element was not detected")
	}
}

// 真实页面的「存草稿」是自绘 div 里的 span，按文案找按钮必须能点中它。
func TestBilibiliSaveDraftButton(t *testing.T) {
	if os.Getenv("MYGO_E2E") == "" {
		t.Skip("set MYGO_E2E=1 to run the local WebView test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	w := mygo.NewWindow(mygo.WindowOptions{Hidden: true, Width: 640, Height: 480})
	defer w.Destroy()
	w.Page().LoadHTML(`<body><div class="submit-bar"><div class="btn"><span>存草稿</span></div></div>
<script>window.clicks = []; document.querySelector('.btn').onclick = () => window.clicks.push('save');</script>`, "")
	if err := waitJS(ctx, w, `!!document.querySelector('.btn')`, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := clickBilibiliText(ctx, w, "body", "存草稿"); err != nil {
		t.Fatal(err)
	}
	if v, err := w.Page().Eval(`JSON.stringify(window.clicks)`); err != nil || v != `["save"]` {
		t.Fatalf("save draft clicks = %v, %v", v, err)
	}
}

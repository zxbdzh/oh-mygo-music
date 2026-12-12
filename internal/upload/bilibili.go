//go:build windows

package upload

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

const (
	bilibiliUploadURL = "https://member.bilibili.com/platform/upload/video/frame"
	bilibiliManageURL = "https://member.bilibili.com/platform/upload-manager/article"
)

// ErrBilibiliSignInRequired 表示投稿窗口没有可用的 B 站登录态。
var ErrBilibiliSignInRequired = errors.New("upload: bilibili is not signed in")

// BilibiliPost 是稿件表单需要填写的内容。
type BilibiliPost struct {
	Video string
	Title string
	Tag   string
	// Tags 是预设里拆好的多个标签，逐个填进标签框；Tag 仍优先使用。
	Tags []string
	// Description 是稿件简介；页面上的简介框找不到时跳过，不算失败。
	Description string
	Cover       string
}

// SubmitBilibiliDraft 上传视频并保存为草稿，不会公开投稿。
func SubmitBilibiliDraft(ctx context.Context, w *mygo.Window, post BilibiliPost) error {
	return submitBilibili(ctx, w, post, "存草稿", false)
}

// PublishBilibili 上传并公开投稿；调用方应先取得用户对公开发布的确认。
// 页面出现验证码或风控时返回错误，窗口留给用户接管，不自动重试。
func PublishBilibili(ctx context.Context, w *mygo.Window, post BilibiliPost) error {
	return submitBilibili(ctx, w, post, "立即投稿", true)
}

func submitBilibili(ctx context.Context, w *mygo.Window, post BilibiliPost, action string, published bool) error {
	if post.Video == "" || post.Title == "" {
		return errors.New("upload: bilibili requires a video path and title")
	}
	if err := w.Page().LoadURL(bilibiliUploadURL); err != nil {
		return fmt.Errorf("upload: bilibili open upload page: %w", err)
	}
	if err := waitBilibiliUploadPage(ctx, w); err != nil {
		return err
	}
	if err := waitBilibiliUploadQueue(w); err != nil {
		return err
	}
	if err := waitBilibiliNotChallenged(ctx, w); err != nil {
		return err
	}

	if err := dropFiles(ctx, w, ".bcc-upload-wrapper", []string{post.Video}); err != nil {
		return fmt.Errorf("upload: bilibili video: %w", err)
	}
	// 一次拖放已交给网页后不再重复，避免页面慢时发起重复上传。
	if err := waitJS(ctx, w, `document.querySelector('input[placeholder="请输入稿件标题"]') !== null`, 8*time.Minute); err != nil {
		return fmt.Errorf("upload: bilibili form did not open: %w (%s)", err, bilibiliSnapshot(w))
	}
	if err := waitBilibiliNotChallenged(ctx, w); err != nil {
		return err
	}
	if err := setBilibiliInput(w, `input[placeholder="请输入稿件标题"]`, post.Title); err != nil {
		return fmt.Errorf("upload: bilibili title: %w", err)
	}
	tags := post.Tags
	if post.Tag != "" {
		tags = append([]string{post.Tag}, tags...)
	}
	for _, tag := range tags {
		if tag == "" {
			continue
		}
		if err := setBilibiliInput(w, `input[placeholder="按回车键Enter创建标签"]`, tag); err != nil {
			return fmt.Errorf("upload: bilibili tag: %w", err)
		}
		if v, err := w.Page().Eval(`(() => {
			const el = document.querySelector('input[placeholder="按回车键Enter创建标签"]');
			if (!el) return false;
			el.dispatchEvent(new KeyboardEvent('keydown', {key:'Enter', code:'Enter', bubbles:true}));
			el.dispatchEvent(new KeyboardEvent('keyup', {key:'Enter', code:'Enter', bubbles:true}));
			return true;
		})()`); err != nil || v != true {
			return fmt.Errorf("upload: bilibili tag submit failed: %v", err)
		}
	}
	if post.Description != "" {
		// 简介不是投稿必需项：填不进去就记一条日志继续，不让整次投稿失败。
		if err := setBilibiliDescription(w, post.Description); err != nil {
			log.Printf("upload: bilibili description: %v", err)
		}
	}
	if err := selectBilibiliMusic(ctx, w); err != nil {
		return fmt.Errorf("upload: bilibili category: %w", err)
	}
	if post.Cover != "" {
		if err := setBilibiliCover(ctx, w, post.Cover); err != nil {
			return fmt.Errorf("upload: bilibili cover: %w", err)
		}
	}
	if err := waitBilibiliNotChallenged(ctx, w); err != nil {
		return err
	}
	// 封面等步骤会重渲染表单，提交前再确认标题，避免草稿落成视频文件名。
	if err := setBilibiliInput(w, `input[placeholder="请输入稿件标题"]`, post.Title); err != nil {
		return fmt.Errorf("upload: bilibili title before submit: %w", err)
	}
	if err := clickBilibiliText(ctx, w, "body", action); err != nil {
		return fmt.Errorf("upload: bilibili %s: %w", action, err)
	}

	if !published {
		// 草稿列表可能显示视频文件名而不是稿件标题，两者任一命中即视为本次记录。
		return waitBilibiliRecord(ctx, w, []string{post.Title, strings.TrimSuffix(filepath.Base(post.Video), filepath.Ext(post.Video))}, "草稿")
	}
	return waitBilibiliRecord(ctx, w, []string{post.Title}, "已发布")
}

// setBilibiliDescription 填稿件简介。简介框是自绘的 textarea，按 maxlength
// 或占位文案找；找不到返回错误由调用方记日志，不影响其余步骤。
func setBilibiliDescription(w *mygo.Window, description string) error {
	script := fmt.Sprintf(`(() => {
		const el = [...document.querySelectorAll('textarea')].find(t =>
			(t.getAttribute('maxlength') || '') === '2000' || (t.placeholder || '').includes('简介'));
		if (!el) return false;
		const setter = Object.getOwnPropertyDescriptor(window.HTMLTextAreaElement.prototype, 'value').set;
		el.focus();
		setter.call(el, %q);
		el.dispatchEvent(new Event('input', { bubbles: true }));
		return true;
	})()`, description)
	v, err := w.Page().Eval(script)
	if err != nil {
		return err
	}
	if v != true {
		return errors.New("the description box was not found")
	}
	return nil
}

func waitBilibiliUploadPage(ctx context.Context, w *mygo.Window) error {
	if err := waitJS(ctx, w, `document.querySelector('.bcc-upload-wrapper') !== null || location.host === 'passport.bilibili.com'`, 2*time.Minute); err != nil {
		return fmt.Errorf("upload: bilibili upload page: %w", err)
	}
	if v, err := w.Page().Eval(`location.host === 'passport.bilibili.com'`); err == nil && v == true {
		return ErrBilibiliSignInRequired
	}
	return nil
}

// BilibiliSignedIn 判断窗口是否还带着 B 站登录态：停在投稿页说明已登录，
// 被引到 passport 说明需要重新扫码。
func BilibiliSignedIn(ctx context.Context, w *mygo.Window) (bool, error) {
	if err := w.Page().LoadURL(bilibiliUploadURL); err != nil {
		return false, err
	}
	if err := waitJS(ctx, w, `document.querySelector('.bcc-upload-wrapper') !== null || location.host === 'passport.bilibili.com'`, 2*time.Minute); err != nil {
		return false, err
	}
	v, err := w.Page().Eval(`location.host !== 'passport.bilibili.com'`)
	if err != nil {
		return false, err
	}
	signedIn, _ := v.(bool)
	return signedIn, nil
}
func dropFiles(ctx context.Context, w *mygo.Window, selector string, paths []string) error {
	if err := waitJS(ctx, w, fmt.Sprintf(`!!document.querySelector(%s)`, jsString(selector)), time.Minute); err != nil {
		return err
	}
	done := make(chan error, 1)
	if err := w.DropFiles(selector, paths, func(err error) { done <- err }); err != nil {
		return err
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func setBilibiliInput(w *mygo.Window, selector, value string) error {
	v, err := w.Page().Eval(fmt.Sprintf(`(() => {
		const el = document.querySelector(%s);
		if (!el) return false;
		const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set;
		setter.call(el, %s);
		el.dispatchEvent(new Event('input', {bubbles:true}));
		return el.value === %s;
	})()`, jsString(selector), jsString(value), jsString(value)))
	if err != nil {
		return err
	}
	if v != true {
		return errors.New("input value was not accepted")
	}
	return nil
}

func selectBilibiliMusic(ctx context.Context, w *mygo.Window) error {
	for attempt := 0; attempt < 3; attempt++ {
		v, err := w.Page().Eval(`(() => {
			const host = document.querySelector('.video-human-type');
			if (!host) return 'missing';
			return host.querySelector('.select-controller')?.innerText.trim() === '音乐' ? 'selected' : 'open';
		})()`)
		if err != nil || v == "missing" {
			continue
		}
		if v == "open" {
			if err := clickBilibiliElement(ctx, w, `.video-human-type .select-controller`); err != nil {
				continue
			}
			if err := waitJS(ctx, w, `[...document.querySelectorAll('.drop-list-v2-item')].some(e => (e.innerText || '').trim() === '音乐')`, 5*time.Second); err != nil {
				continue
			}
			if v, err := w.Page().Eval(`(() => {
				const item = [...document.querySelectorAll('.drop-list-v2-item')].find(e => (e.innerText || '').trim() === '音乐');
				if (!item) return false;
				item.click();
				return true;
			})()`); err != nil || v != true {
				continue
			}
		}
		if err := waitJS(ctx, w, `document.querySelector('.video-human-type .select-controller')?.innerText.trim() === '音乐'`, 5*time.Second); err == nil {
			return nil
		}
	}
	return errors.New("music category was not selected")
}

func setBilibiliCover(ctx context.Context, w *mygo.Window, cover string) error {
	if _, err := w.Page().Eval(`window.__mygoCoverBefore = document.querySelector('.cover-slot img')?.src || ''`); err != nil {
		return err
	}
	if err := clickBilibiliElement(ctx, w, `.cover-slot`); err != nil {
		return err
	}
	if err := waitJS(ctx, w, `document.querySelector('.cover-editor')?.offsetHeight > 0`, 10*time.Second); err != nil {
		return err
	}
	// 预览原本已有视频截图，只能以文件注入后预览变化作为就绪信号。
	if _, err := w.Page().Eval(`window.__mygoPreviewBefore = document.querySelector('.cover-phone-view-home-video-img img')?.src || ''`); err != nil {
		return err
	}
	if err := setFile(ctx, w, `input[type=file][accept*="image"]`, cover); err != nil {
		return err
	}
	if err := waitJS(ctx, w, `(() => { const img = document.querySelector('.cover-phone-view-home-video-img img'); return !!img && img.src !== window.__mygoPreviewBefore && img.complete && img.naturalWidth > 0; })()`, 20*time.Second); err != nil {
		return fmt.Errorf("home cover preview did not load: %w", err)
	}
	// 「完成」是编辑器底栏的自绘控件，同一编辑器里还有用于其他操作的确认框。
	if err := clickBilibiliElement(ctx, w, `.cover-editor .cover-editor-button .button.submit`); err != nil {
		return fmt.Errorf("apply cover: %w", err)
	}
	if err := waitJS(ctx, w, `!document.querySelector('.cover-editor')?.offsetHeight && (() => {
		const img = document.querySelector('.cover-slot img');
		return !!img && img.src !== window.__mygoCoverBefore && img.complete && img.naturalWidth > 0;
	})()`, 10*time.Second); err != nil {
		// B 站还要求 16:9「个人空间」封面，网页自动化拿不到该槽位；取消本次封面，改用平台默认封面继续存草稿。
		// 这是已知限制，不当成功处理，也不阻塞草稿。
		if _, closeErr := w.Page().Eval(`(() => {
			const buttons = [...document.querySelectorAll('.cover-editor .cover-editor-button .button')];
			const cancel = buttons.find(e => e.offsetHeight && (e.innerText || '').trim() === '取消');
			if (!cancel) return false;
			const rect = cancel.getBoundingClientRect();
			const init = {bubbles:true, cancelable:true, view:window, button:0, buttons:1, clientX:rect.left + rect.width/2, clientY:rect.top + rect.height/2};
			cancel.dispatchEvent(new PointerEvent('pointerdown', {...init, pointerId:1, pointerType:'mouse'}));
			cancel.dispatchEvent(new MouseEvent('mousedown', init));
			cancel.dispatchEvent(new PointerEvent('pointerup', {...init, buttons:0, pointerId:1, pointerType:'mouse'}));
			cancel.dispatchEvent(new MouseEvent('mouseup', {...init, buttons:0}));
			cancel.dispatchEvent(new MouseEvent('click', {...init, buttons:0}));
			return true;
		})()`); closeErr != nil {
			return fmt.Errorf("cover editor did not close and could not be cancelled: %w", err)
		}
		if err := waitJS(ctx, w, `!document.querySelector('.cover-editor')?.offsetHeight`, 10*time.Second); err != nil {
			return fmt.Errorf("cover editor stayed open after cancel: %w", err)
		}
		return nil
	}
	return nil
}

func setFile(ctx context.Context, w *mygo.Window, selector, path string) error {
	done := make(chan error, 1)
	if err := w.SetFileInputFiles(selector, []string{path}, func(err error) { done <- err }); err != nil {
		return err
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func clickBilibiliElement(ctx context.Context, w *mygo.Window, selector string) error {
	v, err := w.Page().Eval(fmt.Sprintf(`(() => {
		const el = document.querySelector(%s);
		if (!el || !el.offsetHeight) return false;
		const rect = el.getBoundingClientRect();
		const init = {bubbles:true, cancelable:true, view:window, button:0, buttons:1, clientX:rect.left + rect.width / 2, clientY:rect.top + rect.height / 2};
		el.dispatchEvent(new PointerEvent('pointerdown', {...init, pointerId:1, pointerType:'mouse'}));
		el.dispatchEvent(new MouseEvent('mousedown', init));
		el.dispatchEvent(new PointerEvent('pointerup', {...init, buttons:0, pointerId:1, pointerType:'mouse'}));
		el.dispatchEvent(new MouseEvent('mouseup', {...init, buttons:0}));
		el.dispatchEvent(new MouseEvent('click', {...init, buttons:0}));
		return true;
	})()`, jsString(selector)))
	if err != nil {
		return err
	}
	if v != true {
		return fmt.Errorf("element %q is not visible", selector)
	}
	return nil
}

func clickBilibiliText(ctx context.Context, w *mygo.Window, root, text string) error {
	v, err := w.Page().Eval(fmt.Sprintf(`(() => {
		const host = document.querySelector(%s);
		if (!host) return false;
		// B 站按钮是自绘 div/span，按文案找到可见叶子节点，点击后事件冒泡到真正的处理器。
		const el = [...host.querySelectorAll('*')].find(e => e.children.length === 0 && e.offsetHeight && (e.innerText || '').trim() === %s);
		if (!el) return false;
		const rect = el.getBoundingClientRect();
		const init = {bubbles:true, cancelable:true, view:window, button:0, buttons:1, clientX:rect.left + rect.width / 2, clientY:rect.top + rect.height / 2};
		el.dispatchEvent(new PointerEvent('pointerdown', {...init, pointerId:1, pointerType:'mouse'}));
		el.dispatchEvent(new MouseEvent('mousedown', init));
		el.dispatchEvent(new PointerEvent('pointerup', {...init, buttons:0, pointerId:1, pointerType:'mouse'}));
		el.dispatchEvent(new MouseEvent('mouseup', {...init, buttons:0}));
		el.dispatchEvent(new MouseEvent('click', {...init, buttons:0}));
		return true;
	})()`, jsString(root), jsString(text)))
	if err != nil {
		return err
	}
	if v != true {
		return fmt.Errorf("button %q not found in %s", text, root)
	}
	return waitBilibiliNotChallenged(ctx, w)
}
func waitBilibiliUploadQueue(w *mygo.Window) error {
	v, err := w.Page().Eval(`(() => {
		const text = document.body.innerText || '';
		return text.includes('本地浏览器存在') && text.includes('个未提交的视频');
	})()`)
	if err != nil {
		return fmt.Errorf("upload: inspect bilibili pending uploads: %w", err)
	}
	if v == true {
		return errors.New("upload: bilibili has unsubmitted local videos; resolve the pending upload queue in Creator Center before retrying")
	}
	return nil
}

func waitBilibiliNotChallenged(ctx context.Context, w *mygo.Window) error {
	for attempt := 0; attempt < 20; attempt++ {
		v, err := w.Page().Eval(`(() => {
		const visible = e => {
			if (!e || !e.getClientRects().length) return false;
			for (let node = e; node && node !== document.documentElement; node = node.parentElement) {
				const style = getComputedStyle(node);
				if (style.display === 'none' || style.visibility === 'hidden' || Number(style.opacity) === 0) return false;
			}
			const rect = e.getBoundingClientRect();
			return rect.width > 0 && rect.height > 0;
		};
		return JSON.stringify([...document.querySelectorAll('body .risk-captcha-adapt, body [class*=captcha], body iframe[src*=captcha]')].map(e => ({tag:e.tagName,cls:String(e.className||''),text:(e.innerText||'').slice(0,100),visible:visible(e),rect:(()=>{const r=e.getBoundingClientRect();return [r.x,r.y,r.width,r.height]})()})).filter(e=>e.visible));
	})()`)
		if err == nil && v != `[]` {
			return fmt.Errorf("upload: bilibili verification required; transfer the window to the user (%v)", v)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return nil
}

func waitBilibiliRecord(ctx context.Context, w *mygo.Window, ids []string, state string) error {
	patterns := make([]string, 0, len(ids))
	for _, id := range ids {
		patterns = append(patterns, fmt.Sprintf(`document.body.innerText.includes(%s)`, jsString(id)))
	}
	return waitJS(ctx, w, fmt.Sprintf(`location.href.includes(%s) && document.body.innerText.includes(%s) && (%s)`, jsString(bilibiliManageURL), jsString(state), strings.Join(patterns, " || ")), 3*time.Minute)
}

func bilibiliSnapshot(w *mygo.Window) string {
	v, err := w.Page().Eval(`JSON.stringify({href:location.href,body:(document.body.innerText||'').slice(-500)})`)
	if err != nil {
		return ""
	}
	s, _ := v.(string)
	return s
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

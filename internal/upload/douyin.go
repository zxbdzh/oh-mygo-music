package upload

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

const (
	douyinUploadURL = "https://creator.douyin.com/creator-micro/content/upload"
	// 发布成功后抖音停在这里，作品按最新发布排在最前。
	DouyinManageURL = "https://creator.douyin.com/creator-micro/content/manage"
)

// ErrSignInRequired 表示页面停在登录卡片上，需要听众先扫码。
var ErrSignInRequired = errors.New("upload: douyin is not signed in")

// Post 是一次投稿要填的东西。标题为空就保留页面的默认值。
type Post struct {
	Title string
	// Description 是作品描述；标签按抖音的写法接在后面成为 #话题。
	Description string
	// Tags 是预设里拆好的标签，投稿时写成 #标签 拼进描述。
	Tags []string
}

// PublishDouyin 在给定窗口里把视频发到抖音：塞文件、进编辑页、填标题、点发布。
// 窗口可以隐藏，全程不抢焦点；调用方负责在没登录时把窗口交给听众扫码。
func PublishDouyin(ctx context.Context, w *mygo.Window, video string, post Post) error {
	w.Page().LoadURL(douyinUploadURL)
	if err := waitDouyinUploadPage(ctx, w); err != nil {
		return err
	}

	done := make(chan error, 1)
	if err := w.SetFileInputFiles("input[type=file]", []string{video}, func(err error) { done <- err }); err != nil {
		return err
	}
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("upload: handing the video to douyin: %w", err)
		}
	case <-ctx.Done():
		return ctx.Err()
	}

	// 编辑页出现才算真的收下了文件；之后页面还会上传一阵。
	if err := waitJS(ctx, w, `document.querySelector('input[placeholder^="填写作品标题"]') !== null`, 3*time.Minute); err != nil {
		return fmt.Errorf("upload: douyin editor: %w", err)
	}
	// 上传完会弹「视频预览功能」气泡，不关掉会挡住后面的点击。
	_, _ = w.Page().Eval(`(() => {
		const tip = [...document.querySelectorAll('button')].find(b => (b.innerText || '').trim() === '我知道了');
		if (tip) tip.click();
		return true;
	})()`)

	if post.Title != "" {
		// React 的受控输入只认原生 setter 再派发 input，直接改 value 不会同步。
		if _, err := w.Page().Eval(fmt.Sprintf(`(() => {
			const el = document.querySelector('input[placeholder^="填写作品标题"]');
			if (!el) return false;
			const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value').set;
			setter.call(el, %q);
			el.dispatchEvent(new Event('input', { bubbles: true }));
			return true;
		})()`, post.Title)); err != nil {
			return fmt.Errorf("upload: douyin title: %w", err)
		}
	}

	if text := douyinDescriptionText(post); text != "" {
		// 描述框是自绘富文本，认不出就记日志继续，不因此让整次投稿失败。
		if err := setDouyinDescription(w, text); err != nil {
			log.Printf("upload: douyin description: %v", err)
		}
	}

	// 真实上传没完成时按钮是禁用的，等到能点再点。
	if err := waitJS(ctx, w, `(() => {
		const btn = [...document.querySelectorAll('button')].find(b => (b.innerText || '').trim() === '发布');
		if (!btn || btn.disabled) return false;
		btn.click();
		return true;
	})()`, 10*time.Minute); err != nil {
		return fmt.Errorf("upload: douyin publish button: %w", err)
	}
	// 点发布后页面立刻跳到作品管理，视频还在后台传；窗口一关这次上传就作废，
	// 所以要等进度走完、作品真的出现在列表里才算发布成功。
	// 编辑页的描述会同步标题，只看标题会误判成成功；必须同时站在作品管理页上。
	confirmed := `location.href.includes('/content/manage') && document.body.innerText.includes('发布成功')`
	if post.Title != "" {
		confirmed = fmt.Sprintf(`location.href.includes('/content/manage') && !document.body.innerText.includes('作品上传中') && document.body.innerText.includes(%q)`, post.Title)
	}
	if err := waitJS(ctx, w, confirmed, 15*time.Minute); err != nil {
		return fmt.Errorf("upload: douyin did not confirm the publish: %w (%s)", err, douyinSnapshot(w))
	}
	return nil
}

// douyinDescriptionText 把描述和标签拼成抖音的写法：描述在前，标签是 #话题。
func douyinDescriptionText(post Post) string {
	text := strings.TrimSpace(post.Description)
	for _, tag := range post.Tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || strings.Contains(text, "#"+tag) {
			continue
		}
		text = strings.TrimSpace(text + " #" + tag)
	}
	return text
}

// setDouyinDescription 填作品描述。编辑器的初始文案是标题，先全选再输入替换。
func setDouyinDescription(w *mygo.Window, text string) error {
	v, err := w.Page().Eval(fmt.Sprintf(`(() => {
		const el = document.querySelector('div.zone-container.editor-kit-container.editor') ||
			[...document.querySelectorAll('div[contenteditable="true"]')].find(d => d.offsetHeight > 40);
		if (!el) return false;
		el.focus();
		const sel = window.getSelection();
		const range = document.createRange();
		range.selectNodeContents(el);
		sel.removeAllRanges();
		sel.addRange(range);
		if (!document.execCommand('insertText', false, %q)) {
			el.textContent = %q;
			el.dispatchEvent(new Event('input', { bubbles: true }));
		}
		return true;
	})()`, text, text))
	if err != nil {
		return err
	}
	if v != true {
		return errors.New("the description box was not found")
	}
	return nil
}

// douyinSnapshot 抓一小段页面状态，失败时放进错误里，免得只看到超时。
func douyinSnapshot(w *mygo.Window) string {
	v, err := w.Page().Eval(`JSON.stringify({href: location.href, body: (document.body.innerText || '').slice(0, 400)})`)
	if err != nil {
		return ""
	}
	s, _ := v.(string)
	return s
}

// DouyinSignedIn 判断窗口是否还带着抖音登录态：加载上传页，看它停在登录卡片还是上传区。
func DouyinSignedIn(ctx context.Context, w *mygo.Window) (bool, error) {
	w.Page().LoadURL(douyinUploadURL)
	deadline := time.Now().Add(time.Minute)
	for {
		v, err := w.Page().Eval(`document.querySelector('input[type=file]') !== null`)
		if err == nil && v == true {
			return true, nil
		}
		if v, err := w.Page().Eval(`document.querySelector('input[placeholder="请输入手机号"]') !== null`); err == nil && v == true {
			return false, nil
		}
		if time.Now().After(deadline) {
			return false, fmt.Errorf("upload: douyin page did not settle: %w", ctx.Err())
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// waitDouyinUploadPage 等上传页就绪；停在登录卡片上时返回 ErrSignInRequired。
func waitDouyinUploadPage(ctx context.Context, w *mygo.Window) error {
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if v, err := w.Page().Eval(`document.querySelector('input[type=file]') !== null`); err == nil && v == true {
			return nil
		}
		if v, err := w.Page().Eval(`document.querySelector('input[placeholder="请输入手机号"]') !== null`); err == nil && v == true {
			return ErrSignInRequired
		}
		if time.Now().After(deadline) {
			return errors.New("upload: douyin upload page did not load")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// waitJS 反复求值一句页面脚本，直到它为真或超时。
func waitJS(ctx context.Context, w *mygo.Window, expr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		if v, err := w.Page().Eval(expr); err == nil && v == true {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("upload: condition did not hold within %s", timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

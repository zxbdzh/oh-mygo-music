//go:build windows

package upload

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// 隐藏窗口能把一段视频真的发到抖音并等到发布完成，前提是这个窗口是应用的第一个页面：
// WebView2 的「关掉后台节流」参数在创建环境时定死，第一个页面没开口就永远开不了。
// 会发布一条测试作品，只在 MM_DOUYIN_PUBLISH=1 时运行，事后用 TestDouyinDeletePublished 清掉。
func TestDouyinPublish(t *testing.T) {
	if os.Getenv("MM_DOUYIN_PUBLISH") == "" {
		t.Skip("set MM_DOUYIN_PUBLISH=1 to publish the sample video")
	}
	sample := os.Getenv("MM_DOUYIN_SAMPLE")
	if sample == "" {
		sample = `F:\tmp\mygo-upload\sample-9x16.mp4`
	}
	title := os.Getenv("MM_DOUYIN_TITLE")
	if title == "" {
		title = "律动视频发布测试"
	}

	w := mygo.NewWindow(mygo.WindowOptions{
		Width: 1180, Height: 900, Hidden: true,
		Page: mygo.PageOptions{BackgroundThrottling: mygo.ThrottlingOff},
	})
	defer w.Destroy()
	if v, err := w.Page().Eval(`document.visibilityState`); err == nil {
		t.Logf("visibility: %v", v)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	if err := PublishDouyin(ctx, w, sample, Post{Title: title}); err != nil {
		t.Fatal(err)
	}
	t.Log("published")
}

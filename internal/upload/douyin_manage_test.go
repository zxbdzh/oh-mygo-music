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

// 作品管理里能看到刚发布的作品：用来确认发布真的落地了。只读。
func TestDouyinManageList(t *testing.T) {
	if os.Getenv("MM_DOUYIN_CHECK") == "" {
		t.Skip("set MM_DOUYIN_CHECK=1 to list the works in the creator center")
	}
	title := os.Getenv("MM_DOUYIN_TITLE")
	if title == "" {
		title = "律动视频发布测试"
	}
	w := mygo.NewWindow(mygo.WindowOptions{Hidden: true, UseContentSize: true, Width: 1180, Height: 900})
	defer w.Destroy()
	w.Page().LoadURL(DouyinManageURL)
	if err := waitPage(w, `document.body.innerText.includes('内容管理')`, time.Minute); err != nil {
		t.Fatalf("manage page: %v", err)
	}
	time.Sleep(5 * time.Second)
	v, err := w.Page().Eval(fmt.Sprintf(`JSON.stringify({
		href: location.href,
		found: document.body.innerText.includes(%q),
		head: document.body.innerText.slice(0, 300)
	})`, title))
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(os.TempDir(), "mygo-douyin-probe", "manage-"+time.Now().Format("150405")+".json")
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(v.(string)), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s", name)
}

// waitPage 等页面上的一句 JS 变成真；给这几条真机测试共用。
func waitPage(w *mygo.Window, expr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		v, err := w.Page().Eval(expr)
		if err == nil && v == true {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s did not become true: %w", expr, err)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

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

// 作品管理里按标题把测试作品全部删掉，清理自动化留下的痕迹。
// 删除不可逆，只在 MM_DOUYIN_DELETE=1 时运行，标题由 MM_DOUYIN_TITLE 指定。
func TestDouyinDeletePublished(t *testing.T) {
	if os.Getenv("MM_DOUYIN_DELETE") == "" {
		t.Skip("set MM_DOUYIN_DELETE=1 to delete the published test works")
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

	// 一轮删一条：定位含标题的那一行再点「删除作品」，避免误删邻行。
	for round := 1; round <= 8; round++ {
		clicked, err := w.Page().Eval(fmt.Sprintf(`(() => {
			const title = %q;
			const links = [...document.querySelectorAll('*')].filter(el => (el.innerText || '').trim() === '删除作品');
			for (const link of links) {
				let row = link;
				for (let i = 0; i < 10 && row; i++, row = row.parentElement) {
					if ((row.innerText || '').includes(title)) {
						link.click();
						return 'clicked';
					}
				}
			}
			return 'not-found';
		})()`, title))
		if err != nil {
			t.Fatal(err)
		}
		if clicked != "clicked" {
			if round == 1 {
				t.Fatalf("no delete link for %q", title)
			}
			t.Logf("deleted %d works", round-1)
			return
		}
		time.Sleep(2 * time.Second)
		if _, err := w.Page().Eval(`(() => {
			const btn = [...document.querySelectorAll('button')].find(b => (b.innerText || '').trim() === '确定');
			if (btn) btn.click();
			return true;
		})()`); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Second)
	}
	name := filepath.Join(os.TempDir(), "mygo-douyin-probe", "delete-"+time.Now().Format("150405")+".json")
	if v, err := w.Page().Eval(fmt.Sprintf(`JSON.stringify({still: document.body.innerText.includes(%q)})`, title)); err == nil {
		_ = os.WriteFile(name, []byte(v.(string)), 0o644)
		t.Logf("wrote %s", name)
	}
	t.Fatalf("%q is still listed after 8 rounds", title)
}

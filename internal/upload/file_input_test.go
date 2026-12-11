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

// TestMain 只在 MYGO_E2E 设置时启动真实消息循环；其余单元测试照常直接运行。
func TestMain(m *testing.M) {
	if os.Getenv("MYGO_E2E") == "" {
		os.Exit(m.Run())
	}
	code := 1
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(func() {
		go func() {
			code = m.Run()
			mygo.App.Quit()
		}()
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(code)
}

// 隐藏窗口能把本地文件塞进网页的文件框并触发 change，这是投稿自动化的第一步。
// 需要真实 WebView，只在 MYGO_E2E=1 时运行。
func TestSetFileInputFiles(t *testing.T) {
	if os.Getenv("MYGO_E2E") == "" {
		t.Skip("set MYGO_E2E=1 to run the file input test")
	}
	file := filepath.Join(t.TempDir(), "sample.mp4")
	if err := os.WriteFile(file, []byte("not a real video"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := mygo.NewWindow(mygo.WindowOptions{Hidden: true, UseContentSize: true, Width: 480, Height: 320})
	defer w.Destroy()
	w.Page().LoadHTML(`<input id=f type=file accept="video/*"><script>
window.changes = 0;
document.getElementById('f').addEventListener('change', () => { window.changes++ });
</script>`, "")
	deadline := time.Now().Add(5 * time.Second)
	for {
		v, err := w.Page().Eval(`!!document.getElementById('f')`)
		if err == nil && v == true {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("page did not load: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}

	done := make(chan error, 1)
	if err := w.SetFileInputFiles("#f", []string{file}, func(err error) { done <- err }); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("setFileInputFiles never answered")
	}
	if name, err := w.Page().Eval(`document.getElementById('f').files[0].name`); err != nil || name != "sample.mp4" {
		t.Fatalf("file name = %v, %v", name, err)
	}
	if changes, err := w.Page().Eval(`window.changes`); err != nil || changes != float64(1) {
		t.Fatalf("change events = %v, %v", changes, err)
	}
}

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 某一帧构建崩溃时切到兜底页，进程和音乐都还在。
func TestGuardedViewFallsBackAfterPanic(t *testing.T) {
	a := newTestApp()
	tt := ui.NewTester(func() {
		a.guardedView(func() { panic("boom") })
	}, 1000, 700)
	tt.Frame()
	if a.failure == nil || a.failure.message != "boom" {
		t.Fatalf("没有记下崩溃: %+v", a.failure)
	}
	// 下一帧直接画兜底页，不能再次执行会崩溃的构建函数。
	tt.Frame()
}

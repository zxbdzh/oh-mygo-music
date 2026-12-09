package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 本机没有编码器时先弹窗问一次，取消就不开始导出。
func TestStageVideoAsksBeforeDownload(t *testing.T) {
	a := newTestApp()
	previous := findStageVideoFFmpeg
	findStageVideoFFmpeg = func(string) (string, bool) { return "", false }
	defer func() { findStageVideoFFmpeg = previous }()
	a.startStageVideoTask(stageVideoDraft{track: song("1", "甲")}, "out.mp4")
	if a.stageVideoDownload == nil {
		t.Fatal("the export did not ask before downloading the encoder")
	}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if !tt.HasText(T("Download the video encoder?")) {
		t.Fatalf("no download prompt: %q", tt.Texts())
	}
	if err := tt.Click(T("Cancel")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.stageVideoDownload != nil {
		t.Fatal("Cancel left the download prompt open")
	}
}

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

func stageVideoTestTrack() music.Track {
	return music.Track{Source: "fake", ID: "video-ui", Name: "导出一首", Artists: []music.Artist{{Name: "歌手"}}, Duration: 30000}
}

// 曲目菜单的导出入口打开面板，取消后不再挡住主界面。
func TestStageVideoExportDialog(t *testing.T) {
	a := newTestApp()
	a.settings.StageStyle = "cadenza"
	a.settings.StageBackground = "latent"
	a.openStageVideoExport(stageVideoTestTrack())
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if _, ok := tt.Find(T("Export Stage Video")); !ok {
		t.Fatal("the export dialog did not open")
	}
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, "stage-video-dialog.png", tt.Image())
	}
	if err := tt.Click(T("Cancel")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.stageVideoDraft.open {
		t.Fatal("cancel did not close the dialog")
	}
}

// 点导出后选好保存位置，任务卡出现并且可以取消。
func TestStageVideoExportStartsTask(t *testing.T) {
	a := newTestApp()
	// 测试环境没有编码器：假定已就绪，别走下载确认。
	previousFind := findStageVideoFFmpeg
	findStageVideoFFmpeg = func(string) (string, bool) { return "ffmpeg", true }
	defer func() { findStageVideoFFmpeg = previousFind }()
	a.settings.StageStyle = "cadenza"
	a.settings.StageBackground = "latent"
	track := stageVideoTestTrack()
	output := filepath.Join(t.TempDir(), "out.mp4")
	previousSave := saveStageVideoAs
	saveStageVideoAs = func(*app, string, string) (string, error) { return output, nil }
	defer func() { saveStageVideoAs = previousSave }()
	var started stageVideoOptions
	previousStart := startStageVideoFunc
	startStageVideoFunc = func(a *app, tr music.Track, out string, options stageVideoOptions) (*stageVideoJob, error) {
		started = options
		return &stageVideoJob{track: tr, outputPath: out, options: options, status: T("Recording stage video…")}, nil
	}
	defer func() { startStageVideoFunc = previousStart }()

	a.openStageVideoExport(track)
	a.stageVideoDraft.language = "original"
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click(T("Export")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.stageVideoDraft.open {
		t.Fatal("the dialog stayed open")
	}
	if len(a.backgroundTasks) != 1 {
		t.Fatalf("got %d background tasks, want 1", len(a.backgroundTasks))
	}
	task := a.backgroundTasks[0]
	if task.state != backgroundTaskRunning || task.cancel == nil {
		t.Fatalf("task state %v, cancel %v", task.state, task.cancel != nil)
	}
	if started.language != "original" {
		t.Fatalf("export language = %q, want original", started.language)
	}
	if a.settings.StageVideoLanguage != "original" {
		t.Fatalf("saved language = %q, want original", a.settings.StageVideoLanguage)
	}
}

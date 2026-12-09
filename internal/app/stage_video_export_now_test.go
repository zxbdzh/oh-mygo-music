package app

import (
	"encoding/json"
	"testing"

	"mygo-music/internal/music"
)

// 直接导出不打开面板，用当前舞台的样式、强度、语言和参数。
func TestStageVideoExportNow(t *testing.T) {
	a := newTestApp()
	a.settings.StageStyle = "cadenza"
	a.settings.StageIntensity = "gentle"
	a.settings.StageLanguage = "original"
	track := song("1", "甲")
	a.pl.Cue([]music.Track{track})
	a.pl.Jump(0)

	previousFind := findStageVideoFFmpeg
	findStageVideoFFmpeg = func(string) (string, bool) { return "ffmpeg", true }
	defer func() { findStageVideoFFmpeg = previousFind }()
	previousSave := saveStageVideoAs
	saveStageVideoAs = func(*app, string, string) (string, error) { return "out.mp4", nil }
	defer func() { saveStageVideoAs = previousSave }()
	var got stageVideoOptions
	previousStart := startStageVideoFunc
	startStageVideoFunc = func(a *app, tr music.Track, out string, options stageVideoOptions) (*stageVideoJob, error) {
		got = options
		return &stageVideoJob{track: tr, options: options, status: "…"}, nil
	}
	defer func() { startStageVideoFunc = previousStart }()

	a.exportStageVideoNow()
	if a.stageVideoDraft.open {
		t.Fatal("the export panel opened for a direct export")
	}
	if len(a.backgroundTasks) != 1 {
		t.Fatalf("got %d background tasks, want 1", len(a.backgroundTasks))
	}
	if got.style != "cadenza" || got.intensity != "gentle" || got.language != "original" {
		t.Fatalf("direct export used %+v", got)
	}
}

// 导出的外观在启动时固定，之后改设置不影响这次导出。
func TestStageVideoLookIsSnapshot(t *testing.T) {
	a := newTestApp()
	a.settings.StageTunings = map[string]json.RawMessage{"cadenza": json.RawMessage(`{"camera":1}`)}
	a.settings.StageBackgroundURL = "https://example.test/bg"
	look := a.stageVideoLookFor(song("1", "甲"), stageVideoOptions{style: "cadenza", bg: "url", language: "original"})
	if look.tuning != `{"camera":1}` || look.url != "https://example.test/bg" {
		t.Fatalf("look %+v", look)
	}
	a.settings.StageTunings["cadenza"] = json.RawMessage(`{"camera":2}`)
	a.settings.StageBackgroundURL = "https://example.test/other"
	if look.tuning != `{"camera":1}` || look.url != "https://example.test/bg" {
		t.Fatal("the look followed a later change instead of its snapshot")
	}
}

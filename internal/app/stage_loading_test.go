package app

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 网页舞台首帧前用整窗加载页盖住旧页面，首帧完成后同一次切歌不再重新出现。
func TestStageLoadingCoversFirstPresentation(t *testing.T) {
	a, _ := stagePreviewSong()
	a.stageWeb.open, a.stageWeb.opening = true, true
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if _, ok := tt.Find(T("Preparing lyric stage…")); !ok {
		t.Fatal("stage loading did not cover the first frame")
	}
	a.stageWeb.presented = true
	tt.Frame()
	if _, ok := tt.Find(T("Preparing lyric stage…")); ok {
		t.Fatal("stage loading stayed after the first frame")
	}
	next := song("next", "下一首", "北岸")
	next.Duration = 42000
	a.pl.Cue([]music.Track{next})
	tt.Frame()
	if _, ok := tt.Find(T("Preparing lyric stage…")); ok {
		t.Fatal("switching songs in the same stage showed loading again")
	}
	if tt.FramePending() {
		t.Fatal("settled stage kept asking for loading frames")
	}
}

// 创建失败或用户马上离开律动时撤掉加载页，原生歌词仍可使用。
func TestStageLoadingClearsOnFailureOrLeave(t *testing.T) {
	a, _ := stagePreviewSong()
	a.stageWeb.open, a.stageWeb.opening = true, true
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	a.stageWeb.failed = true
	a.stageWeb.open = false
	tt.Frame()
	if _, ok := tt.Find(T("Preparing lyric stage…")); ok {
		t.Fatal("stage loading stayed after the web stage failed")
	}

	a.stageWeb.open, a.stageWeb.opening, a.stageWeb.failed = true, true, false
	a.nowPlaying = false
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find(T("Preparing lyric stage…")); ok {
		t.Fatal("stage loading stayed after leaving Now Playing")
	}
}

// 系统要求降低动效时，等待页保持静态，但仍在首帧后正常消失。
func TestStageLoadingReduceMotionSettles(t *testing.T) {
	a, _ := stagePreviewSong()
	a.stageWeb.open = true
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	if _, ok := tt.Find(T("Preparing lyric stage…")); !ok {
		t.Fatal("stage loading was missing with reduced motion")
	}
	a.stageWeb.presented = true
	tt.Frame()
	settled(tt)
	if tt.FramePending() {
		t.Fatal("reduced-motion stage loading kept asking for frames")
	}
}

// MM_FRAMES 下导出深浅主题的等待页，核对封面、歌曲信息和遮罩边界。
func TestStageLoadingFrames(t *testing.T) {
	dir := framesDir(t)
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	for _, sample := range []struct {
		name string
		dark bool
	}{{"light", false}, {"dark", true}} {
		a, _ := stagePreviewSong()
		a.pl.Current().Album.ImageURL = "stage-loading-cover"
		giveCover(a, "stage-loading-cover", coverImage(s.RGB(24, 72, 104), s.RGB(205, 128, 74)))
		a.stageWeb.open, a.stageWeb.opening = true, true
		a.pl.Seek(15900 * time.Millisecond)
		tt := ui.NewTesterWith(a.view, 1166, 756, ui.TesterOptions{Dark: sample.dark})
		settled(tt)
		saveFrame(t, dir, "stage-loading-"+sample.name+".png", tt.Image())
	}
}

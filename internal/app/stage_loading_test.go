package app

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 只在投递消息期间代替原生视图，Tester 不会挂载或销毁真正的 WebView。
func stageTestPresented(a *app) {
	s := &a.stageWeb
	s.view, s.track, s.ready, s.opening = &mygo.WebView{}, a.pl.Current(), true, false
	s.last.style = "classic"
	a.stageWebAction("presented", s.epoch, []byte(`"classic"`))
	s.view = nil
}

// 过滤来自旧歌曲和双击的重复请求，收到不支持歌词的结果后移除入口。
func TestWebStageRetryLyrics(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	usePostedPlayer(a)
	tr := song("1", "歌曲")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	attempt := 0
	fake(a).lyrics = func(string) (*music.Lyrics, error) {
		attempt++
		if attempt == 1 {
			return nil, errors.New("network")
		}
		return nil, music.ErrUnsupported
	}
	a.pl.ReloadLyrics()
	until(t, ch, func() bool { _, loaded := a.pl.Lyrics(); return loaded })

	web := &a.stageWeb
	web.open, web.ready, web.view = true, true, &mygo.WebView{}
	web.out = make(chan stageWebUpdate, 1)
	scene := func() map[string]any {
		ui.NewTester(func() { a.updateWebStage(a.pl.Current(), nil) }, 880, 580).Frame()
		select {
		case update := <-web.out:
			return update.scene
		default:
			t.Fatal("web stage missed the change in lyric availability")
			return nil
		}
	}
	if scene()["retryLyrics"] == nil {
		t.Fatal("web stage received no retry action")
	}
	a.stageWebAction("retry-lyrics", web.epoch-1, nil)
	if !a.pl.LyricsFailed() {
		t.Fatal("stale retry reset the current lyrics")
	}
	a.stageWebAction("retry-lyrics", web.epoch, nil)
	a.stageWebAction("retry-lyrics", web.epoch, nil)
	until(t, ch, func() bool { _, loaded := a.pl.Lyrics(); return loaded })
	if !a.pl.LyricsUnsupported() || a.pl.LyricsFailed() || scene()["retryLyrics"] != nil || attempt != 2 {
		t.Fatal("unsupported lyrics should end the retry flow")
	}
}

// 以前刚点律动就被整窗加载页挡住，网页尚未画好时也应能看歌词、切回原页。
func TestStageLoadingKeepsLyricsAndControls(t *testing.T) {
	a, lines := stagePreviewSong()
	a.pl.Seek(15900 * time.Millisecond)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	a.stageWeb.open, a.stageWeb.opening = true, true
	if err := tt.Click("Stage"); err != nil || a.npPane.Peek() != paneStage {
		t.Fatalf("switch to stage: %v", err)
	}
	tt.MoveTo(ui.Point{X: 420, Y: 300})
	tt.Advance(250 * time.Millisecond)
	if _, ok := tt.Find(lines[2].Text); !ok {
		t.Error("lost the current lyric while waiting for the stage")
	}
	if _, ok := tt.Find("Progress"); !ok {
		t.Error("lost playback controls while waiting for the stage")
	}
	if err := tt.Click("Lyrics"); err != nil || a.npPane.Peek() != paneLyrics {
		t.Fatalf("could not switch back before first paint: %v", err)
	}
}

// 原生舞台只在首绘前标注准备状态，同一实例切歌不重新等待。
func TestStageLoadingUntilFirstPresentation(t *testing.T) {
	a, _ := stagePreviewSong()
	a.stageWeb.open, a.stageWeb.opening = true, true
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if _, ok := tt.Find(T("Preparing lyric stage…")); !ok {
		t.Fatal("stage did not announce preparation before first paint")
	}
	stageTestPresented(a)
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
	if tt.FrameRequested() {
		t.Fatal("settled stage kept asking for loading frames")
	}
}

// 创建失败仍能看当前句，立刻离开时不残留准备状态。
func TestStageLoadingClearsOnFailureOrLeave(t *testing.T) {
	a, lines := stagePreviewSong()
	a.pl.Seek(15900 * time.Millisecond)
	a.stageWeb.open, a.stageWeb.opening = true, true
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	a.webStageFailure()
	tt.Frame()
	if _, ok := tt.Find(lines[2].Translation); !ok {
		t.Fatal("lost native lyrics after the web stage failed")
	}
	if _, ok := tt.Find(T("Preparing lyric stage…")); ok {
		t.Fatal("stage loading stayed after the web stage failed")
	}

	a.stageWeb.open, a.stageWeb.opening, a.stageWeb.failed = true, true, false
	a.nowPlaying.Set(false)
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find(T("Preparing lyric stage…")); ok {
		t.Fatal("stage loading stayed after leaving Now Playing")
	}
}

// 降低动效时，暂停的原生舞台不应为等待首帧而反复刷新。
func TestStageLoadingReduceMotionSettles(t *testing.T) {
	a, _ := stagePreviewSong()
	a.stageWeb.open = true
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	if _, ok := tt.Find(T("Preparing lyric stage…")); !ok {
		t.Fatal("stage loading was missing with reduced motion")
	}
	stageTestPresented(a)
	tt.Frame()
	settled(tt)
	if tt.FrameRequested() {
		t.Fatal("reduced-motion stage loading kept asking for frames")
	}
}

// MM_FRAMES 下检查首绘前的双语歌词、播控和舞台明暗。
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
		tt.MoveTo(ui.Point{X: 500, Y: 300})
		tt.Advance(250 * time.Millisecond)
		saveFrame(t, dir, "stage-loading-"+sample.name+".png", tt.Image())
	}
}

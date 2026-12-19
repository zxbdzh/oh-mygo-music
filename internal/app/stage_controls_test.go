package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
)

// 从歌词原位点击切换律动和 MV，播控不能挪动，打开待播也不能把画面切回歌词。
func TestStageKeepsPlayerControlsInPlace(t *testing.T) {
	a, _ := stagePreviewSong()
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	out.Play()
	a.pl.Attach(out)
	defer out.Close()
	a.pl.Seek(15 * time.Second)
	seek := a.pl.SeekRev()
	a.npPane.Set(paneLyrics)
	a.settings.MVBackground = true
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetTitleBar(ui.TitleBar{Height: buttonsHeight, Right: 138})
	settled(tt)
	buttons := make(map[string]ui.Rect)
	for _, label := range []string{"Close", "Stage", "MV", "More", "Play/Pause", "Progress", "Queue", "Volume"} {
		box, ok := tt.Find(label)
		if !ok {
			t.Fatalf("no %s on lyrics page", label)
		}
		buttons[label] = box
	}
	for _, mode := range []struct {
		label string
		pane  int
	}{{"MV", paneMV}, {"Stage", paneStage}} {
		tt.ClickAt(buttons[mode.label].Center())
		settled(tt)
		if a.npPane.Peek() != mode.pane || !a.pl.Playing() || a.pl.SeekRev() != seek {
			t.Fatalf("switching to %s changed playback", mode.label)
		}
		for label, want := range buttons {
			if label == mode.label {
				continue // 刚点的图标正悬着，同名提示盖在它下面
			}
			if got, ok := tt.Find(label); !ok || got != want {
				t.Errorf("%s on %s moved from %+v to %+v", label, mode.label, want, got)
			}
		}
		tt.ClickAt(buttons["Queue"].Center())
		if a.npDrawer.Peek() != paneQueue || a.npPane.Peek() != mode.pane {
			t.Fatalf("queue button did not open the drawer over %s", mode.label)
		}
		tt.Key(0, ui.KeyEscape)
	}
	tt.ClickAt(buttons["Play/Pause"].Center())
	if a.pl.Playing() {
		t.Fatal("play button did not pause at the original position")
	}
	tt.ClickAt(buttons["Close"].Center())
	if a.nowPlaying.Peek() {
		t.Fatal("close button did not collapse the player")
	}
}

// 律动初始藏起播控，画面上移动鼠标后显现，静止两秒后同时收起上下控件。
func TestStageControlsFollowPointer(t *testing.T) {
	a, lines := stagePreviewSong()
	a.pl.Seek(15900 * time.Millisecond)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if _, ok := tt.Find("Progress"); ok {
		t.Fatal("stage controls showed before moving the pointer")
	}
	tt.MoveTo(ui.Point{X: 500, Y: 300})
	tt.Advance(250 * time.Millisecond)
	if _, ok := tt.Find("Progress"); !ok {
		t.Fatal("moving over the stage did not reveal playback controls")
	}
	if _, ok := tt.Find("More"); !ok {
		t.Fatal("moving over the stage did not reveal the top controls")
	}
	// 播控出现后，仍能看到译文和下一句，不能被公共底栏挡在下面。
	for _, line := range []string{lines[2].Translation, lines[3].Text} {
		if r, ok := tt.Find(line); !ok || r.Y+r.H > 800-playerBarHeight {
			t.Errorf("player controls cover stage text %q: %+v", line, r)
		}
	}
	tt.Advance(3 * time.Second)
	if _, ok := tt.Find("Progress"); ok {
		t.Fatal("idle stage controls did not hide")
	}
	tt.MoveTo(ui.Point{X: 520, Y: 310})
	tt.Advance(250 * time.Millisecond)
	progress, ok := tt.Find("Progress")
	if !ok {
		t.Fatal("the second pointer move did not reveal playback controls")
	}
	tt.MoveTo(ui.Point{X: progress.X + progress.W/2, Y: progress.Y + progress.H/2})
	tt.Advance(4 * time.Second)
	if _, ok := tt.Find("Progress"); !ok {
		t.Fatal("playback controls hid while the pointer was over them")
	}
	if err := clickNPMore(tt, "Stage Language"); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(ui.Point{X: 500, Y: 300})
	tt.Advance(4 * time.Second)
	if _, ok := tt.Find("Original Lyrics"); !ok {
		t.Fatal("the language menu closed while its controls were idle")
	}
	if _, ok := tt.Find("Progress"); !ok {
		t.Fatal("an open language menu lost its controls")
	}
	tt.Key(0, ui.KeyEscape)
	tt.MoveTo(ui.Point{X: 510, Y: 305})
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("More playback options"); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(ui.Point{X: 500, Y: 300})
	tt.Advance(4 * time.Second)
	if _, ok := tt.Find("Progress"); !ok {
		t.Fatal("an open playback popover lost its controls")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(3 * time.Second)
	if _, ok := tt.Find("Progress"); ok {
		t.Fatal("controls stayed visible after the popover closed")
	}
	settled(tt)
	if tt.FrameRequested() {
		t.Fatal("hidden, paused stage kept asking for frames")
	}
	tt.MoveTo(ui.Point{X: 530, Y: 315})
	tt.Advance(250 * time.Millisecond)
	if err := clickNPMore(tt, "Enter Full Screen"); err != nil || !a.stageControls.fullScreen {
		t.Fatalf("full-screen button did not enter full screen: %v", err)
	}
}

// 全屏收起窗口拖动区，恢复窗口时工具栏回到原处且不挡系统按钮。
func TestStageFullscreenToolbarFollowsWindowFrame(t *testing.T) {
	a, _ := stagePreviewSong()
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetTitleBar(ui.TitleBar{Height: buttonsHeight, Left: 75, Right: 138})
	tt.MoveTo(ui.Point{X: 500, Y: 300})
	settled(tt)
	windowed, ok := tt.Find("More")
	if !ok || windowed.X < 75 || windowed.X+windowed.W > 1200-138 {
		t.Fatalf("windowed stage controls overlap the window buttons: %+v", windowed)
	}
	a.setStageFullScreen(true)
	tt.Frame()
	fullScreen, ok := tt.Find("More")
	if !ok || fullScreen.Y >= windowed.Y {
		t.Fatalf("full-screen controls kept the windowed top offset: windowed %+v fullscreen %+v", windowed, fullScreen)
	}
	a.setStageFullScreen(false)
	tt.Frame()
	restored, ok := tt.Find("More")
	if !ok || restored.Y != windowed.Y {
		t.Fatalf("restored stage controls moved: windowed %+v restored %+v", windowed, restored)
	}
}

// Escape 先收面板，再退全屏，最后收播放页，F11 在普通窗口中可反复使用。
func TestStageFullscreenEscapeOrder(t *testing.T) {
	a, _ := stagePreviewSong()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	tt.Key(0, ui.KeyF11)
	if !a.stageControls.fullScreen {
		t.Fatal("F11 did not enter full screen")
	}
	tt.Advance(3 * time.Second)
	if _, ok := tt.Find("Progress"); ok {
		t.Fatal("full screen kept idle controls visible")
	}
	a.stagePanelOpen.Set(true)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if a.stagePanelOpen.Get() || !a.stageControls.fullScreen || !a.nowPlaying.Get() {
		t.Fatal("Escape did not close just the style panel")
	}
	tt.Key(0, ui.KeyEscape)
	if a.stageControls.fullScreen || !a.nowPlaying.Get() {
		t.Fatal("Escape did not exit just full screen")
	}
	tt.Key(0, ui.KeyF11)
	tt.Key(0, ui.KeyF11)
	if a.stageControls.fullScreen || !a.nowPlaying.Get() {
		t.Fatal("F11 did not toggle back to windowed playback")
	}
	tt.Key(0, ui.KeyEscape)
	if a.nowPlaying.Get() {
		t.Fatal("Escape in the normal window did not close Now Playing")
	}
}

// 拖动离开进度条时继续显示播控，松开才定位，随后可以正常自动收起。
func TestStageControlsStayDuringSeek(t *testing.T) {
	a, _ := stagePreviewSong()
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	out.Play()
	a.pl.Attach(out)
	defer out.Close()
	a.pl.Seek(2 * time.Second)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.MoveTo(ui.Point{X: 500, Y: 300})
	settled(tt)
	bar, ok := tt.Find("Progress")
	if !ok {
		t.Fatal("stage progress bar did not appear")
	}
	y := bar.Y + bar.H/2
	x := bar.X + bar.W*0.6
	tt.Press(ui.Point{X: bar.X + bar.W*0.25, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x, Y: y - 160})
	tt.Advance(4 * time.Second)
	if _, ok := tt.Find("Progress"); !ok {
		t.Fatal("progress bar hid while dragging outside its bounds")
	}
	if a.pl.Position() > 3*time.Second {
		t.Fatal("dragging sought before releasing the pointer")
	}
	tt.Release(ui.Point{X: x, Y: y - 160})
	tt.Frame()
	if position := a.pl.Position(); position < 24*time.Second || position > 27*time.Second {
		t.Fatalf("releasing the stage progress bar did not seek to 60%%: %s", position)
	}
	tt.Advance(3 * time.Second)
	if _, ok := tt.Find("Progress"); ok {
		t.Fatal("controls did not hide after seeking away from the controls")
	}
}

// 导出铺满窗口时的律动：静止画面与鼠标唤出的上下浮层。
func TestStageControlsFrames(t *testing.T) {
	dir := framesDir(t)
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	a, _ := stagePreviewSong()
	a.pl.Seek(15900 * time.Millisecond)
	a.webStageTheme(stageWebKey{light: true}, songStagePalette{})
	a.stageWeb.open, a.stageWeb.ready, a.stageWeb.presented, a.stageWeb.ink = true, true, true, a.stagePalette.ink
	tt := ui.NewTesterWith(a.view, 1166, 756, ui.TesterOptions{Dark: false})
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.MoveTo(ui.Point{X: 580, Y: 300})
	settled(tt)
	tt.Advance(3 * time.Second)
	tt.Frame()
	saveFrame(t, dir, "stage-controls-hidden.png", tt.Image())
	tt.MoveTo(ui.Point{X: 590, Y: 310})
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	saveFrame(t, dir, "stage-controls-shown.png", tt.Image())
	a.setStageFullScreen(true)
	tt.Frame()
	saveFrame(t, dir, "stage-controls-fullscreen.png", tt.Image())
}

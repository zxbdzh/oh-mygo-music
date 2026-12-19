package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
)

// 切播放视图只在松开时生效，随后拖选和滚动右栏都不重置歌词及播放位置。
func TestPlayingTabGestures(t *testing.T) {
	a, tt, _ := playingApp()
	a.pl.Hold(31 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tt.MoveTo(ui.Point{X: 560, Y: 300})
	settled(tt)
	stage, lyrics := tabPoint(t, tt, "Stage"), tabPoint(t, tt, "Lyrics")
	tt.PressButton(stage, 0, 1)
	tt.MoveTo(lyrics)
	if a.npPane.Peek() != paneStage {
		t.Fatal("drag switched view before release")
	}
	tt.ReleaseButton(lyrics, 0)
	if a.npPane.Peek() != paneLyrics {
		t.Fatal("did not switch to lyrics")
	}
	settled(tt)
	if err := tt.Click("Queue"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	scroll, pos := a.lyricScroll, a.pl.Position()
	queue, comments := tabPoint(t, tt, "Up Next"), tabPoint(t, tt, "Comments")
	tt.Drag(queue, comments)
	if a.npDrawer.Peek() != paneComments {
		t.Fatalf("drag: drawer=%d", a.npDrawer.Peek())
	}
	// 原来换页签会把整个右栏重新滑入，导致刚松手的按钮和关闭键一起偏移。
	if got := tabPoint(t, tt, "Comments"); got != comments {
		t.Fatalf("switching drawer moved its tabs from %v to %v", comments, got)
	}
	settled(tt)
	tt.Wheel(tabPoint(t, tt, "Comments"), 0, -40, false, 0)
	settled(tt)
	if a.npDrawer.Peek() != paneQueue || a.npPane.Peek() != paneLyrics || scroll == nil || a.lyricScroll != scroll || a.pl.Position() != pos {
		t.Fatalf("wheel: drawer=%d pane=%d position=%v", a.npDrawer.Peek(), a.npPane.Peek(), a.pl.Position())
	}
}

// 点底栏打开待播时，检查右栏自身的位移，避免把歌词跟随请求的帧误当成入场动画。
func TestPaneEntranceSettles(t *testing.T) {
	a, tester, _ := playingApp()
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	settled(tester)

	if err := tester.Click("Queue"); err != nil {
		t.Fatal(err)
	}
	first, ok := tester.Find("Close Queue")
	if !ok || !tester.FrameRequested() {
		t.Fatal("queue drawer did not start its entrance")
	}
	settled(tester)
	if last, ok := tester.Find("Close Queue"); !ok || last.X >= first.X {
		t.Fatal("queue drawer did not slide in from the right")
	}
	if tester.FrameRequested() {
		t.Fatal("the pane entrance kept asking for frames after it ended")
	}
}

// 减少动效时窗格直接到位：切过去的第一帧就是最终画面。
func TestPaneSwitchUnderReduceMotionShowsItsResultAtOnce(t *testing.T) {
	a, tester, _ := playingApp()
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tester)

	if err := tester.Click("Queue"); err != nil {
		t.Fatal(err)
	}
	first := cloneRGBA(tester.Image())
	settled(tester)
	bounds := first.Bounds()
	// 底栏按钮有独立的按下反馈，只对比播放正文和右栏。
	body := ui.Rect{W: float32(bounds.Dx()), H: float32(bounds.Dy()) - playerBarHeight}
	if imagesDifferWithin(first, tester.Image(), body) {
		t.Fatal("reduce motion still eased the pane into place")
	}
}

// 指针进出曲目行时颜色与姿态渐变，指针离开后回到静止。
func TestSelectionFeedbackSettles(t *testing.T) {
	a, tracks := navigationApp()
	tester := ui.NewTester(a.view, 1200, 800)
	settled(tester)

	row, ok := tester.Find(tracks[0].Name)
	if !ok {
		t.Fatal("the first track is not on screen")
	}
	tester.MoveTo(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	tester.Frame()
	mid := cloneRGBA(tester.Image())
	tester.Advance(60 * time.Millisecond)
	tester.Frame()
	if !imagesDifferWithin(mid, tester.Image(), row) {
		t.Fatal("hovering a track row changed nothing")
	}
	tester.MoveTo(ui.Point{X: 4, Y: 4})
	settled(tester)
	if tester.FrameRequested() {
		t.Fatal("the row kept asking for frames after the pointer left")
	}
}

// 右栏先移动下划线，松开才换内容，窄窗仍能操作。
func TestPlayingTabFrames(t *testing.T) {
	dir := framesDir(t)
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	player, pt, _ := playingApp()
	player.pl.Hold(31 * time.Second)
	player.nowPlaying.Set(true)
	player.npDrawer.Set(paneQueue)
	pt.SetDark(true)
	settled(pt)
	pt.PressButton(tabPoint(t, pt, T("Up Next")), 0, 1)
	pt.MoveTo(tabPoint(t, pt, T("Comments")))
	pt.Advance(100 * time.Millisecond)
	saveFrame(t, dir, "drawer-preview.png", pt.Image())
	pt.ReleaseButton(tabPoint(t, pt, T("Comments")), 0)
	pt.Advance(32 * time.Millisecond)
	saveFrame(t, dir, "drawer-release.png", pt.Image())
	pt.Resize(880, 580)
	settled(pt)
	saveFrame(t, dir, "drawer-compact.png", pt.Image())
}

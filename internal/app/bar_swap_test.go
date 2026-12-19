package app

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 播放提示给进度预览让位：预览出现时收起且倒计时暂停，结束后按剩余时间恢复。
func TestBarHintYieldsToScrubPreview(t *testing.T) {
	a := editTestApp()
	a.playlists["10"].Tracks = sourced(song("one", "Red"), song("two", "Blue"))
	a.pl.Cue(sourced(song("current", "Current song"), song("later", "Next song")))
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click("Blue"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	title := Tf("Playing %s in order", "通勤")
	if !tt.HasText(title) {
		t.Fatalf("播放提示没有出现：%q", tt.Texts())
	}
	bar, ok := tt.Find("Progress")
	if !ok {
		t.Fatal("没有进度条")
	}
	tt.MoveTo(ui.Point{X: bar.X + bar.W/2, Y: bar.Y + bar.H/2})
	tt.Advance(300 * time.Millisecond)
	if !a.barScrub.dwelled.Get() {
		t.Fatal("进度预览没有出现")
	}
	tt.Frame()
	if tt.HasText(title) {
		t.Fatal("进度预览出现时播放提示没有让位")
	}
	tt.MoveTo(ui.Point{X: 4, Y: 4})
	tt.Frame()
	if !tt.HasText(title) {
		t.Fatalf("预览结束后播放提示没有恢复：%q", tt.Texts())
	}
	tt.Advance(barHintTime + time.Second)
	tt.Frame()
	if tt.HasText(title) {
		t.Fatal("恢复后倒计时没有继续")
	}
}

// 播放提示在主播放键正上方、底栏上沿之外，不遮封面标题和播控。
func TestBarHintSitsAbovePlayButton(t *testing.T) {
	a := editTestApp()
	a.playlists["10"].Tracks = sourced(song("one", "Red"), song("two", "Blue"))
	a.pl.Cue(sourced(song("current", "Current song"), song("later", "Next song")))
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click("Blue"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	undo, ok := tt.Find(T("Undo"))
	if !ok {
		t.Fatal("没有撤销按钮")
	}
	dismiss, ok := tt.Find(T("Close"))
	if !ok {
		t.Fatal("没有关闭按钮")
	}
	play, ok := tt.Find(T("Play/Pause"))
	if !ok {
		t.Fatal("没有播放键")
	}
	if undo.Y+undo.H > 800-playerBarHeight {
		t.Fatalf("播放提示压住了底栏：%v", undo)
	}
	// 提示以主播放键为中心：标题在左、关闭键在右，跨在播放键上；两侧内边距差 8 像素，内容中点会偏 4。
	title, ok := tt.Find(a.barHint.title)
	if !ok {
		t.Fatal("没有提示标题")
	}
	playMid := play.X + play.W/2
	if title.X > playMid || dismiss.X+dismiss.W < playMid {
		t.Fatalf("播放提示没有跨在主播放键上：标题 %v，关闭键 %v，播放键 %v", title, dismiss, play)
	}
	if d := (title.X+dismiss.X+dismiss.W)/2 - playMid; d > 6 || d < -6 {
		t.Fatalf("播放提示偏离主播放键：内容中点 %v，播放键中心 %v", (title.X+dismiss.X+dismiss.W)/2, playMid)
	}
}

// 底栏小封面换歌：上一首和下一首按方向短滑，点歌和自动续播原位淡换；没换成另一首时不留方向。
func TestBarCoverSwap(t *testing.T) {
	a := newTestApp()
	first, second := song("one", "Red"), song("two", "Blue")
	first.Album.ImageURL, second.Album.ImageURL = "cover://one", "cover://two"

	giveCover(a, first.Album.ImageURL, coverImage(s.RGB(200, 30, 40), s.RGB(220, 60, 80)))
	giveCover(a, second.Album.ImageURL, coverImage(s.RGB(30, 170, 60), s.RGB(60, 200, 90)))
	a.pl.Cue([]music.Track{first, second})
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click(T("Next")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.barCoverPrev != "cover://one" || a.barCoverDir != 1 {
		t.Fatalf("下一首没有按方向短滑：prev=%q dir=%d", a.barCoverPrev, a.barCoverDir)
	}
	if err := tt.Click(T("Previous")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.barCoverPrev != "cover://two" || a.barCoverDir != -1 {
		t.Fatalf("上一首没有按方向短滑：prev=%q dir=%d", a.barCoverPrev, a.barCoverDir)
	}
	a.pl.Next() // 自动续播和点歌都不经按钮
	settled(tt)
	if a.barCoverPrev != "cover://one" || a.barCoverDir != 0 {
		t.Fatalf("自动续播不是原位淡换：prev=%q dir=%d", a.barCoverPrev, a.barCoverDir)
	}
	// 单曲队列按下一首不会换歌，方向不能留给之后的那次换歌。
	a.pl.Cue([]music.Track{first})
	settled(tt)
	if err := tt.Click(T("Next")); err != nil {
		t.Fatal(err)
	}
	if a.barSkip != 0 {
		t.Fatalf("没换成另一首却留下了方向：%d", a.barSkip)
	}
}

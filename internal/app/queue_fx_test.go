package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// near reports whether two lengths differ by less than half a pixel.
func near(a, b float32) bool {
	diff := a - b
	return diff < 0.5 && diff > -0.5
}

// 待播里插入一行：清单开着且那一行在视野里时，新行在原位展开，下面的行被推开，不抢滚动位置。
func TestQueueInsertExpandsInPlace(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "第一首"), song("2", "第二首"), song("3", "第三首")})
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	if err := tt.Click("Queue"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	first, third := find(t, tt, "第一首"), find(t, tt, "第三首")
	pitch := third.Y - find(t, tt, "第二首").Y
	a.pl.PlayNext(song("x", "插进来的歌"))
	tt.Advance(48 * time.Millisecond)
	if moved := find(t, tt, "第三首").Y - third.Y; moved <= 0 || moved >= pitch {
		t.Fatalf("the row below the new one moved %v px at once, a row takes %v", moved, pitch)
	}
	settled(tt)
	if moved := find(t, tt, "第三首").Y - third.Y; !near(moved, pitch) {
		t.Fatalf("the new row took %v px, a row takes %v", moved, pitch)
	}
	if now := find(t, tt, "第一首"); now != first {
		t.Fatalf("the playing row moved from %v to %v", first, now)
	}
}

// 待播里移除一行：清单开着且那一行在视野里时，下面的行从原位滑上来合拢。
func TestQueueRemovalClosesUp(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "第一首"), song("2", "第二首"), song("3", "第三首")})
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	if err := tt.Click("Queue"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	first, third := find(t, tt, "第一首"), find(t, tt, "第三首")
	pitch := third.Y - find(t, tt, "第二首").Y
	a.pl.RemoveQueued(a.pl.QueueEntryID(1))
	tt.Advance(48 * time.Millisecond)
	if mid := find(t, tt, "第三首").Y; mid <= third.Y-pitch+1 || mid > third.Y+1 {
		t.Fatalf("the row below the removed one shows at %v, between %v and %v", mid, third.Y-pitch, third.Y)
	}
	settled(tt)
	if now := find(t, tt, "第三首").Y; !near(now, third.Y-pitch) {
		t.Fatalf("the rows closed up to %v, not %v", now, third.Y-pitch)
	}
	if now := find(t, tt, "第一首"); now != first {
		t.Fatalf("the playing row moved from %v to %v", first, now)
	}
}

// 改动不在视野里时只有底栏的队列图标回应：清单不自己打开。
func TestQueueEditOutOfViewNudgesIcon(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "第一首"), song("2", "第二首"), song("3", "第三首")})
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	icon := find(t, tt, "Queue")
	a.pl.PlayNext(song("x", "插进来的歌"))
	tt.Advance(180 * time.Millisecond)
	if grown := find(t, tt, "Queue"); grown.W <= icon.W+2 {
		t.Fatalf("the queue icon did not answer the edit: %v", grown)
	}
	settled(tt)
	if now := find(t, tt, "Queue"); !near(now.W, icon.W) {
		t.Fatalf("the queue icon stayed at %v wide, not %v", now.W, icon.W)
	}
	if a.queueOpen.Peek() {
		t.Fatal("the queue opened by itself")
	}
}

// 清单开着但改动的那一行在视野外：视野里的行不动，只有图标回应。
func TestQueueEditOutOfViewLeavesRows(t *testing.T) {
	a := newTestApp()
	tracks := make([]music.Track, 80)
	for index := range tracks {
		tracks[index] = song(fmt.Sprint(index), fmt.Sprintf("队列歌曲%02d", index))
	}
	a.pl.Cue(tracks)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	if err := tt.Click("Queue"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	top := find(t, tt, "队列歌曲00")
	tt.Scroll(ui.Point{X: top.X + top.W/2, Y: top.Y + 20}, 0, 900)
	settled(tt)
	var inView ui.Rect
	var pitch float32
	name := ""
	for index := 8; index < 40; index++ {
		first, ok := tt.Find(fmt.Sprintf("队列歌曲%02d", index))
		second, ok2 := tt.Find(fmt.Sprintf("队列歌曲%02d", index+1))
		if ok && ok2 {
			inView, name, pitch = first, fmt.Sprintf("队列歌曲%02d", index), second.Y-first.Y
			break
		}
	}
	if name == "" {
		t.Fatal("scrolling the queue did not bring two later rows into view")
	}
	icon := find(t, tt, "Queue")
	a.pl.RemoveQueued(a.pl.QueueEntryID(1))
	tt.Advance(180 * time.Millisecond)
	// 清单不滚回去看那一行：视野里的行顶多按少掉的一行挪一格。
	if now := find(t, tt, name); now.Y < inView.Y-pitch || now.Y > inView.Y+1 {
		t.Fatalf("the view jumped from %v to %v", inView, now)
	}
	if grown := find(t, tt, "Queue"); grown.W <= icon.W+2 {
		t.Fatalf("the queue icon did not answer the edit: %v", grown)
	}
}

// 换了整个队列不算增删：图标不回应。
func TestQueueReplacementIsQuiet(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "第一首"), song("2", "第二首"), song("3", "第三首")})
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	icon := find(t, tt, "Queue")
	a.pl.Cue([]music.Track{song("4", "第四首"), song("5", "第五首")})
	tt.Advance(180 * time.Millisecond)
	if now := find(t, tt, "Queue"); !near(now.W, icon.W) {
		t.Fatalf("the queue icon answered a replaced queue: %v", now)
	}
}

// 精简动效下增删直接就位。
func TestQueueEditWithoutMotion(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "第一首"), song("2", "第二首"), song("3", "第三首")})
	tt := ui.NewTesterWith(a.view, 1180, 780, ui.TesterOptions{ReduceMotion: true})
	settled(tt)
	if err := tt.Click("Queue"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	third := find(t, tt, "第三首")
	pitch := third.Y - find(t, tt, "第二首").Y
	a.pl.PlayNext(song("x", "插进来的歌"))
	tt.Frame()
	if moved := find(t, tt, "第三首").Y - third.Y; !near(moved, pitch) {
		t.Fatalf("the new row took %v px at once, a row takes %v", moved, pitch)
	}
}

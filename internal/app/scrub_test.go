package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// Dragging the progress bar seeks once, where it is let go: not as the
// pointer moves, even off the thin bar, and not to the end, which would
// play the next song, before it is let go.
func TestScrubSeeksOnRelease(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("7", "宝船"), {ID: "8", Name: "下一首"}})
	a.pl.SetLyrics(nil)
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	out.Play()
	a.pl.Attach(out)
	defer out.Close()
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	bar, ok := tt.Find("Progress")
	if !ok {
		t.Fatal("no progress bar")
	}
	y := bar.Y + bar.H/2
	at := func(f float32) float32 { return bar.X + bar.W*f }

	tt.Press(ui.Point{X: at(0.25), Y: y}, 0)
	tt.Frame()
	tt.MoveTo(ui.Point{X: at(0.6), Y: y - 40}) // off the bar, above it
	tt.Frame()
	tt.MoveTo(ui.Point{X: at(1) + 30, Y: y + 30}) // past its end, below it
	tt.Frame()
	if pos := a.pl.Position(); pos > 10*time.Second {
		t.Fatalf("seeked to %v while dragging", pos)
	}
	if a.pl.Current().ID != "7" {
		t.Fatal("went to the next song while dragging")
	}
	tt.MoveTo(ui.Point{X: at(0.6), Y: y - 40})
	tt.Frame()
	tt.Release(ui.Point{X: at(0.6), Y: y - 40})
	tt.Frame()
	tt.Frame()
	if pos := a.pl.Position(); pos < 110*time.Second || pos > 130*time.Second {
		t.Errorf("let go at 60%%, at %v", pos)
	}
}

// 缩放会重建进度条，旧条收不到松手时不能卡在拖动预览，也不能误跳到旧位置。
func TestResizeDuringProgressDrag(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("7", "宝船")})
	a.pl.SetLyrics(nil)
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	out.Play()
	a.pl.Attach(out)
	defer out.Close()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	progress := func() ui.Point {
		t.Helper()
		bar, ok := tt.Find(T("Progress"))
		if !ok {
			t.Fatal("no progress bar")
		}
		return bar.Center()
	}
	tt.Press(progress(), 0)
	tt.Frame()
	if !a.barScrub.held.Peek() {
		t.Fatal("progress drag did not start")
	}
	tt.Resize(880, 580)
	tt.Release(ui.Point{X: 4, Y: 4})
	settled(tt)
	if a.barScrub.held.Peek() || a.barScrub.active || a.pl.Position() > 10*time.Second {
		t.Fatalf("interrupted drag: held=%v active=%v position=%v", a.barScrub.held.Peek(), a.barScrub.active, a.pl.Position())
	}
	p := progress()
	tt.Press(p, 0)
	tt.Release(p)
	settled(tt)
	if pos := a.pl.Position(); pos < 95*time.Second || pos > 105*time.Second {
		t.Fatalf("click after resize sought to %v, want halfway", pos)
	}
}

// The lyric preview shows only once the pointer has rested on the bar for a
// moment: sweeping along it, or leaving it, shows nothing.
func TestScrubPreviewDwell(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("7", "宝船")})
	a.pl.SetLyrics(nil)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	bar, ok := tt.Find("Progress")
	if !ok {
		t.Fatal("no progress bar")
	}
	y := bar.Y + bar.H/2
	on := func(f float32) ui.Point { return ui.Point{X: bar.X + bar.W*f, Y: y} }

	tt.MoveTo(on(0.5))
	tt.Advance(200 * time.Millisecond)
	if a.barScrub.dwelled.Get() {
		t.Fatal("preview showed before the pointer rested")
	}
	tt.Advance(100 * time.Millisecond)
	if !a.barScrub.dwelled.Get() {
		t.Fatal("no preview after the pointer rested")
	}
	tt.MoveTo(on(0.55))
	if a.barScrub.dwelled.Get() {
		t.Fatal("preview stayed while the pointer moved")
	}
	tt.Advance(300 * time.Millisecond)
	if !a.barScrub.dwelled.Get() {
		t.Fatal("no preview after the pointer rested again")
	}
	tt.MoveTo(ui.Point{X: 4, Y: 4})
	if a.barScrub.dwelled.Get() {
		t.Fatal("preview stayed after the pointer left")
	}
}

// The preview shows the line sung at a position, and nothing in an interlude
// or for credits, as the lyrics page does.
func TestPreviewLyric(t *testing.T) {
	lines := []lyrics.Line{
		{At: 0, End: 6 * time.Second, Text: "作词 : ryo"},
		{At: 10 * time.Second, End: 16 * time.Second, Text: "让风慢慢经过"},
		{At: 18 * time.Second, End: 24 * time.Second, Text: "这一刻，唱给你听"},
		{At: 40 * time.Second, End: 46 * time.Second, Text: "我们一起出发"},
	}
	for _, c := range []struct {
		pos  time.Duration
		want string
	}{
		{-time.Second, ""},    // 第一句之前
		{5 * time.Second, ""}, // 制作名单
		{12 * time.Second, "让风慢慢经过"},
		{20 * time.Second, "这一刻，唱给你听"},
		{24500 * time.Millisecond, "这一刻，唱给你听"}, // 收尾后 1 秒内仍算在唱
		{28 * time.Second, ""},                 // 间奏：隔 4 秒以上，且已过收尾
		{50 * time.Second, "我们一起出发"},           // 最后一句
	} {
		if got := previewLyric(lines, c.pos); got != c.want {
			t.Errorf("at %v: got %q, want %q", c.pos, got, c.want)
		}
	}
}

// The played part of the bar takes the accent, lighter than the track ahead
// of it: mixing a theme color once drew it as a black streak under the glow.
func TestScrubPlayedPartTakesAccent(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "甲")})
	a.pl.SetLyrics(nil)
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	out.Play()
	a.pl.Attach(out)
	defer out.Close()
	a.pl.Seek(50 * time.Second)
	a.settings.Smoke = true
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetDark(true)
	tt.Advance(2 * time.Second)
	tt.Frame()
	settled(tt)
	bar, ok := tt.Find(T("Progress"))
	if !ok {
		t.Fatal("no progress bar")
	}
	y := int(bar.Y + bar.H/2)
	lum := func(x float32) float64 {
		r, g, b, _ := tt.Image().At(int(x), y).RGBA()
		return 0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(b)
	}
	played, ahead := lum(bar.X+bar.W*0.1), lum(bar.X+bar.W*0.6)
	if played <= ahead {
		t.Errorf("the played part is darker than the track ahead: played %d, ahead %d", int(played/257), int(ahead/257))
	}
}

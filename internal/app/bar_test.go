package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// The player bar's buttons swell under the pointer, give as they are pressed,
// and still take the click that follows.
func TestBarButtonsSwellAndGive(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "甲", "乙"), song("2", "丙", "丁")})
	a.pl.SetLyrics(nil)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	run := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	for _, label := range []string{T("Shuffle"), T("Previous"), T("Play/Pause"), T("Next"), T("Repeat"), T("Queue"), T("More playback options")} {
		idle, ok := tt.Find(label)
		if !ok {
			t.Fatalf("no %s button", label)
		}
		tt.MoveTo(ui.Point{X: 5, Y: 5})
		run(20)
		if err := tt.Hover(label); err != nil {
			t.Fatal(err)
		}
		run(12)
		hover, _ := tt.Find(label)
		if hover.W <= idle.W {
			t.Errorf("%s: hovering did not swell it: %v then %v", label, idle, hover)
		}
		tt.PressButton(hover.Center(), 0, 1)
		run(12)
		press, _ := tt.Find(label)
		if press.W >= hover.W {
			t.Errorf("%s: pressing did not give: %v then %v", label, hover, press)
		}
		tt.ReleaseButton(press.Center(), 0)
		run(20)
		if label == T("Shuffle") && !a.pl.Shuffle() {
			t.Errorf("%s: the click after the press did not arrive", label)
		}
	}
}

// On the Now Playing page the play button keeps its accent color under the
// pointer: its hover color used to come from the window theme, which turned
// the button dark gray there.
func TestPlayButtonKeepsAccentWhenHoveredOnNowPlaying(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "甲", "乙")})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	for _, dark := range []bool{true, false} {
		tt := ui.NewTester(a.view, 1200, 800)
		tt.SetDark(dark)
		tt.Advance(time.Second)
		tt.Frame()
		if err := tt.Hover(T("Play/Pause")); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 20; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		r, ok := tt.Find(T("Play/Pause"))
		if !ok {
			t.Fatal("no play button")
		}
		cr, cg, cb, _ := tt.Image().At(int(r.X+r.W/2), int(r.Y+5)).RGBA()
		// 没有封面时强调色是主题的蓝色，悬停只向图标色混 12%，不会变成主题灰。
		accent := a.settings.accentPreset().dark
		if !dark {
			accent = a.settings.accentPreset().light
		}
		want := accent.Mix(inkOn(accent), 0.12)
		if dr, dg, db := int(cr>>8)-int(want.R), int(cg>>8)-int(want.G), int(cb>>8)-int(want.B); dr > 2 || dr < -2 || dg > 2 || dg < -2 || db > 2 || db < -2 {
			t.Errorf("dark=%v: the play button lost its accent under the pointer: #%02x%02x%02x, want #%02x%02x%02x", dark, cr>>8, cg>>8, cb>>8, want.R, want.G, want.B)
		}
	}
}

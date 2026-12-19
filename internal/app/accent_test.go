package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 换歌后整个窗口的强调色滑向新封面的颜色：先是两色之间，一秒后落定；底栏和页面取的是同一个主题色。
// 关掉「强调色跟随封面」后，强调色回到所选主题色。
func TestAccentFollowsCoverAcrossWindow(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	red, green := song("1", "甲", "乙"), song("2", "丙", "丁")
	red.Album = music.Album{ImageURL: "cover:red"}
	green.Album = music.Album{ImageURL: "cover:green"}
	giveCover(a, red.Album.ImageURL, coverImage(style.RGB(200, 30, 40), style.RGB(220, 60, 80)))
	giveCover(a, green.Album.ImageURL, coverImage(style.RGB(30, 170, 60), style.RGB(60, 200, 90)))
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetDark(true)

	a.pl.Cue([]music.Track{red, green})
	settled(tt)
	first := a.art.get(sized(red.Album.ImageURL, 600), true)
	if a.themes[1].Accent != a.coverAccent(first.tint, true) {
		t.Fatalf("the window did not take the cover's accent: #%02x%02x%02x", a.themes[1].Accent.R, a.themes[1].Accent.G, a.themes[1].Accent.B)
	}
	if a.pal.accent != style.Palette.Accent {
		t.Fatal("the bar does not read the window's accent")
	}

	a.pl.Next()
	tt.Frame()
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	second := a.art.get(sized(green.Album.ImageURL, 600), true)
	from, to := a.coverAccent(first.tint, true), a.coverAccent(second.tint, true)
	if mid := a.themes[1].Accent; mid == from || mid == to {
		t.Errorf("the accent jumped from #%02x%02x%02x to #%02x%02x%02x", mid.R, mid.G, mid.B, to.R, to.G, to.B)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if a.themes[1].Accent != to {
		t.Errorf("the accent did not settle on the new cover's color: #%02x%02x%02x, want #%02x%02x%02x", a.themes[1].Accent.R, a.themes[1].Accent.G, a.themes[1].Accent.B, to.R, to.G, to.B)
	}

	a.settings.AccentFollowsCover = false
	a.changed()
	settled(tt)
	if a.themes[1].Accent != a.settings.accentPreset().dark {
		t.Error("the accent kept following the cover with the setting off")
	}
}

// 有封面在播时窗口底色跟着强调色染；没在播、封面接近灰度或关掉「强调色跟随封面」时底色回到中性。
func TestBackgroundTakesTheCoverTint(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	red, gray := song("1", "甲", "乙"), song("2", "丙", "丁")
	red.Album = music.Album{ImageURL: "cover:red"}
	gray.Album = music.Album{ImageURL: "cover:gray"}
	giveCover(a, red.Album.ImageURL, coverImage(style.RGB(200, 30, 40), style.RGB(220, 60, 80)))
	giveCover(a, gray.Album.ImageURL, coverImage(style.RGB(120, 120, 120), style.RGB(130, 130, 130)))
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetDark(true)

	if a.themes[1].Background != darkPalette.bg {
		t.Fatalf("the idle background is tinted: #%02x%02x%02x", a.themes[1].Background.R, a.themes[1].Background.G, a.themes[1].Background.B)
	}
	a.pl.Cue([]music.Track{red, gray})
	settled(tt)
	tint := a.art.get(sized(red.Album.ImageURL, 600), true).tint
	if want := darkPalette.bg.Mix(coverWash(a.coverAccent(tint, true), true), tintBgDark); a.themes[1].Background != want {
		t.Errorf("the dark background did not take the cover's tint: #%02x%02x%02x, want #%02x%02x%02x", a.themes[1].Background.R, a.themes[1].Background.G, a.themes[1].Background.B, want.R, want.G, want.B)
	}
	if want := lightPalette.bg.Mix(coverWash(a.coverAccent(tint, false), false), tintBgLight); a.themes[0].Background != want {
		t.Errorf("the light background did not take the cover's tint: #%02x%02x%02x, want #%02x%02x%02x", a.themes[0].Background.R, a.themes[0].Background.G, a.themes[0].Background.B, want.R, want.G, want.B)
	}

	a.pl.Next()
	settled(tt)
	if a.themes[1].Background != darkPalette.bg {
		t.Errorf("a gray cover tinted the background: #%02x%02x%02x", a.themes[1].Background.R, a.themes[1].Background.G, a.themes[1].Background.B)
	}

	a.settings.AccentFollowsCover = false
	a.changed()
	settled(tt)
	if a.themes[1].Background != darkPalette.bg {
		t.Errorf("the background kept the tint with the setting off: #%02x%02x%02x", a.themes[1].Background.R, a.themes[1].Background.G, a.themes[1].Background.B)
	}
}

// 清空最后一首时会同步撤掉封面色，侧栏曾在窗口回调外重新取色而崩溃。
func TestClearQueueRestoresWindowTheme(t *testing.T) {
	a := newTestApp()
	a.pl.Cue(framesTracks(a)[:1])
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	if a.themes[0].Background == lightPalette.bg {
		t.Fatal("cover did not tint the window")
	}
	a.pl.RemoveQueued(a.pl.QueueEntryID(0))
	settled(tt)
	if a.themes[0].Background != lightPalette.bg || a.themes[1].Background != darkPalette.bg {
		t.Fatal("empty queue kept the cover tint")
	}
}

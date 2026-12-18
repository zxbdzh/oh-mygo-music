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

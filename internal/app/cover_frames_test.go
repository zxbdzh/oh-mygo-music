package app

import (
	"image"
	"image/draw"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// With MM_FRAMES set, saves the three places the cover can be saved from:
// the badge on the bar's cover, Now Playing's control row, and the song menu.
func TestSaveCoverFrames(t *testing.T) {
	dir := framesDir(t)
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(language)
	for _, dark := range []bool{false, true} {
		a := newTestApp()
		tr := music.Track{ID: "1", Source: "fake", Name: "Northern Lights",
			Artists: []music.Artist{{ID: "1", Name: "The Polar Lights"}},
			Album:   music.Album{Name: "Aurora", ImageURL: "cover:0"}}
		giveCover(a, "cover:0", coverImage(s.RGB(40, 90, 170), s.RGB(220, 120, 160)))
		a.pl.Cue([]music.Track{tr})
		tt := ui.NewTester(a.view, 1180, 780)
		tt.SetDark(dark)
		settled(tt)
		suffix := "light"
		if dark {
			suffix = "dark"
		}

		// 播放条封面悬停：徽标只在指针停上去时出现。
		info, ok := tt.Find(T("Open Now Playing"))
		if !ok {
			t.Fatal("the bar has no cover")
		}
		tt.MoveTo(ui.Point{X: info.X + 24, Y: info.Y + info.H/2})
		settled(tt)
		bar := tt.Image()
		saveFrame(t, dir, "save-cover-bar-"+suffix+".png", crop(t, bar, info.X-16, info.Y-20, 420, 110))

		// Now Playing 的控制行，按钮夹在点赞和更多之间。
		tt.MoveTo(ui.Point{X: 0, Y: 0})
		a.nowPlaying.Set(true)
		a.npPane.Set(paneQueue)
		settled(tt)
		if err := tt.Click(T("More playback options")); err != nil {
			t.Fatal(err)
		}
		np := tt.Image()
		if r, ok := tt.Find(T("Save Cover")); ok {
			saveFrame(t, dir, "save-cover-np-"+suffix+".png", crop(t, np, r.X-300, r.Y-40, 520, 100))
		}

		// 歌曲菜单里的那一项，和下载排在一起。
		if err := tt.Click(T("More")); err != nil {
			t.Fatalf("opening the song menu: %v", err)
		}
		tt.Frame()
		if menu := menuItems(tt); !hasMenuItem(menu, T("Save Cover…")) {
			t.Fatalf("the menu has no saving the cover: %q", menu)
		}
		saveFrame(t, dir, "save-cover-menu-"+suffix+".png", tt.Image())
	}
}

// crop cuts out a frame of one control, clamped to the image's bounds.
func crop(t *testing.T, img image.Image, x, y, w, h float32) image.Image {
	t.Helper()
	r := image.Rect(int(x), int(y), int(x+w), int(y+h)).Intersect(img.Bounds())
	if r.Empty() {
		t.Fatalf("crop %.0f,%.0f %.0fx%.0f is outside %v", x, y, w, h, img.Bounds())
	}
	out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), img, r.Min, draw.Src)
	return out
}

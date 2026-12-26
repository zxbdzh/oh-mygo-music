package app

import (
	"image"
	"image/draw"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 截图核对悬停时的封面和独立的歌曲菜单。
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
		a.account = &music.Account{ID: "1", Name: "Alex"}
		tr.URL = "https://catalog.example/song/one"
		a.pl.Cue([]music.Track{tr})
		a.pl.SetLyrics(lyrics.Build("[00:01.00]让风慢慢经过\n[00:06.00]你会听见远方\n[00:10.00]我们一起出发", ""))
		a.pl.Hold(7 * time.Second)
		tt := ui.NewTester(a.view, 1180, 780)
		tt.SetDark(dark)
		settled(tt)
		suffix := "light"
		if dark {
			suffix = "dark"
		}

		// 悬停只显示开合箭头。
		info, ok := tt.Find(T("Open Now Playing"))
		if !ok {
			t.Fatal("the bar has no cover")
		}
		tt.MoveTo(ui.Point{X: info.X + 24, Y: info.Y + info.H/2})
		tt.Frame()
		bar := tt.Image()
		saveFrame(t, dir, "save-cover-bar-"+suffix+".png", crop(t, bar, info.X-16, info.Y-20, 420, 110))

		tt.MoveTo(ui.Point{X: 0, Y: 0})
		a.nowPlaying.Set(true)
		a.npPane.Set(paneLyrics)
		settled(tt)
		saveFrame(t, dir, "song-actions-"+suffix+".png", tt.Image())
		if err := tt.Click(T("Song actions")); err != nil {
			t.Fatal(err)
		}
		settled(tt)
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

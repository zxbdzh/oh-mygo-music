package app

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// Cover file names come from the bytes: an address's suffix often names a
// thumbnail parameter rather than the picture's format.
func TestCoverExt(t *testing.T) {
	webp := append([]byte("RIFF\x00\x00\x00\x00"), []byte("WEBP")...)
	avif := append([]byte{0, 0, 0, 0x1c}, []byte("ftypavif")...)
	heic := append([]byte{0, 0, 0, 0x18}, []byte("ftypheic")...)
	for _, c := range []struct {
		name string
		data []byte
		want string
	}{
		{"jpeg", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0, 0, 0}, ".jpg"},
		{"png", []byte("\x89PNG\r\n\x1a\n"), ".png"},
		{"gif", []byte("GIF89a"), ".gif"},
		{"bmp", []byte("BM\x00\x00"), ".bmp"},
		{"webp", webp, ".webp"},
		{"avif", avif, ".avif"},
		{"heic", heic, ".heic"},
		{"unknown", []byte("not a picture"), ""},
		{"empty", nil, ""},
	} {
		if got := coverExt(c.data); got != c.want {
			t.Errorf("coverExt(%s) = %q, want %q", c.name, got, c.want)
		}
	}
}

// The cover is written beside the audio under the audio's own name, and an
// older cover of the same song stays as it is.
func TestSaveDownloadCoverKeepsOldPicture(t *testing.T) {
	first := pngBytes(t, coverImage(s.RGB(20, 40, 60), s.RGB(200, 210, 220)))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(first)
	}))
	defer server.Close()

	dir := t.TempDir()
	audio := filepath.Join(dir, "Song - Artist.mp3")
	if !saveDownloadCover(t.Context(), audio, server.URL, false) {
		t.Fatal("the cover was not saved")
	}
	cover := filepath.Join(dir, "Song - Artist.png")
	got, err := os.ReadFile(cover)
	if err != nil || !bytes.Equal(got, first) {
		t.Fatalf("written cover = %d bytes, %v", len(got), err)
	}

	// 同名封面已经在了，再下一次保留旧图。
	second := pngBytes(t, coverImage(s.RGB(200, 30, 30), s.RGB(30, 30, 200)))
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(second) })
	if saveDownloadCover(t.Context(), audio, server.URL, false) {
		t.Error("a second save should leave the old cover alone")
	}
	if again, _ := os.ReadFile(cover); !bytes.Equal(again, first) {
		t.Error("the old cover was replaced")
	}
}

// 小封面右下角原先会保存图片，现在点击整个封面都应切换播放页。
func TestBarCoverCornerTogglesNowPlaying(t *testing.T) {
	a := newTestApp()
	tr := song("1", "First", "Artist")
	tr.Album.ImageURL = "test-cover"
	giveCover(a, tr.Album.ImageURL, coverImage(s.RGB(20, 40, 60), s.RGB(200, 210, 220)))
	a.pl.Cue([]music.Track{tr})
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	for _, want := range []bool{true, false} {
		info := a.barCover.LayoutBounds()
		corner := ui.Point{X: info.X + info.W - 11, Y: info.Y + info.H - 11}
		tt.MoveTo(corner)
		settled(tt)
		if _, ok := tt.Find(T("Save Cover")); ok {
			t.Fatal("hover revealed a download button on the cover")
		}
		tt.ClickAt(corner)
		settled(tt)
		if a.nowPlaying.Get() != want {
			t.Fatalf("click at %v did not toggle the player", corner)
		}
	}
}

func pngBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// 单独保存封面仍可由歌曲操作打开。
func TestSongMenuOffersSavingTheCover(t *testing.T) {
	a := newTestApp()
	tr := song("1", "First", "Artist")
	tr.Album.ImageURL = "test-cover"
	giveCover(a, tr.Album.ImageURL, coverImage(s.RGB(20, 40, 60), s.RGB(200, 210, 220)))
	a.pl.Cue([]music.Track{tr})
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	if err := tt.Click(T("Song actions")); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find(T("Save Cover…")); !ok {
		t.Fatal("missing save action in song menu")
	}
}

// 随下载保存封面默认开启，关掉后记反向字段，旧配置缺省时仍是开。
func TestSettingsDownloadCoverToggle(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	tt := ui.NewTester(a.settingsView, 780, 720)
	tt.Frame()
	if err := tt.Click("Downloads and Storage"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.settings.DownloadCoverOff {
		t.Fatal("saving the cover with downloads should be on by default")
	}
	clickSettingRole(t, tt, ui.RoleSwitch, T("Save Cover With Downloads"))
	settled(tt)
	if !a.settings.DownloadCoverOff {
		t.Fatal("turning it off should be remembered as the reverse field")
	}
}

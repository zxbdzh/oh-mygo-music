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

// 点播放条封面上的存封面徽标只保存封面，不会顺带打开播放页。
func TestBarCoverBadgeSavesWithoutOpening(t *testing.T) {
	picture := pngBytes(t, coverImage(s.RGB(20, 40, 60), s.RGB(200, 210, 220)))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(picture)
	}))
	defer server.Close()

	a := newTestApp()
	tr := song("1", "First", "Artist")
	tr.Album.ImageURL = server.URL + "/cover"
	a.pl.Cue([]music.Track{tr})
	posts := posts(a)

	dir := t.TempDir()
	saved := ""
	real := saveCoverAs
	saveCoverAs = func(a *app, name, ext, _ string) (string, error) {
		saved = filepath.Join(dir, name+ext)
		return saved, nil
	}
	defer func() { saveCoverAs = real }()

	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	info, ok := tt.Find(T("Open Now Playing"))
	if !ok {
		t.Fatal("the bar has no cover to hover")
	}
	// 封面在播放条左侧 48px，徽标只在悬停时出现。
	tt.MoveTo(ui.Point{X: info.X + 24, Y: info.Y + info.H/2})
	settled(tt)
	if _, ok := tt.Find(T("Save Cover")); !ok {
		t.Fatal("hovering the cover shows no badge")
	}
	if err := tt.Click(T("Save Cover")); err != nil {
		t.Fatalf("the cover badge is not clickable: %v", err)
	}
	if a.nowPlaying.Get() {
		t.Error("saving the cover opened Now Playing too")
	}
	until(t, posts, func() bool { return saved != "" })
	if data, err := os.ReadFile(saved); err != nil || !bytes.Equal(data, picture) {
		t.Fatalf("saved cover = %d bytes, %v", len(data), err)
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

// 歌曲菜单提供保存封面，有封面和没封面都列出，后者置灰并说明原因。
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
	if err := tt.Click(T("More playback options")); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(T("More")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if menu := menuItems(tt); !hasMenuItem(menu, T("Save Cover…")) {
		t.Fatalf("the song menu has no saving the cover: %q", menu)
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

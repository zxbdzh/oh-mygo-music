package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 专辑从详情页按原序发布；第二首上传失败时重试不重发第一首，成品码打开的是唯一的专辑链接。
func TestAlbumShare(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	lang := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(lang) })
	a.settings.Quality = "high"
	tracks := []music.Track{song("b", "北方的夜"), song("a", "橘色海岸"), song("b", "北方的夜")}
	al := music.Album{ID: "b", Name: "沿海公路", Artists: []music.Artist{{Name: "The Polar Lights"}}}
	a.albums[al.ID] = &albumData{album: &music.AlbumPage{Album: al, Tracks: tracks}}
	a.route = route{page: pageAlbum, src: a.id, id: al.ID}
	dir := t.TempDir()
	for _, id := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(dir, id), []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
	}
	fake(a).stream = func(id, quality string) (*music.Stream, error) {
		return &music.Stream{URL: music.FileURL(filepath.Join(dir, id)), Type: "mp3", Quality: "high"}, nil
	}
	const link = "https://share.example/s/album"
	var completed atomic.Int32
	var failed atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-MyGo-Album", "1")
		n := int(completed.Load())
		result := shareResult{ID: "album", CompletedTracks: n, Status: "awaiting_upload"}
		if n == 3 {
			result.Status, result.URL = "ready", link
		}
		switch r.URL.Path {
		case "/api/shares/reuse":
			if n < 3 {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		case "/api/shares":
			var m shareMetadata
			if json.NewDecoder(r.Body).Decode(&m) != nil || len(m.AlbumTracks) != 3 || m.AlbumTracks[0].Title != "北方的夜" || m.AudioURL != "" {
				t.Error("wrong album snapshot")
			}
		case "/api/shares/album":
		case "/api/shares/album/audio":
			data, _ := io.ReadAll(r.Body)
			if n >= 3 || r.URL.Query().Get("track") != strconv.Itoa(n) || string(data) != []string{"b", "a", "b"}[n] {
				t.Error("wrong track or duplicate upload")
			}
			if n == 1 && !failed.Swap(true) {
				w.WriteHeader(503)
				return
			}
			completed.Add(1)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(result)
	}))
	defer server.Close()
	a.settings.ShareServerURL = server.URL
	secret := getShareServiceSecret
	getShareServiceSecret = func(string) ([]byte, error) { return []byte("test-token"), nil }
	defer func() { getShareServiceSecret = secret }()
	tt := ui.NewTesterWith(a.view, 880, 580, ui.TesterOptions{Dark: true})
	settled(tt)
	if shots := os.Getenv("MM_FRAMES"); shots != "" {
		saveFrame(t, shots, "album-detail.png", tt.Image())
	}
	clickShare(t, tt, T("Share Album"))
	d := a.sharing
	until(t, ch, func() bool { return !d.rendering })
	if !a.shareImageReady(d) || d.pngURL != "" || a.findShareDraft(music.Track{ID: al.ID, Source: a.id}, nil) != nil {
		t.Fatal("offline card missing or mixed up with a song")
	}
	tracks[0].ID = "changed"
	settled(tt)
	clickShare(t, tt, T("Create Album Link"))
	until(t, ch, func() bool { return !d.onlinePublishing })
	if d.backgroundTask == nil || d.backgroundTask.state != backgroundTaskFailed || completed.Load() != 1 || d.onlineURL != "" {
		t.Fatalf("incomplete album: %s, %v", d.status, d.onlineError)
	}
	d.backgroundTask.retry()
	until(t, ch, func() bool { return !d.onlinePublishing && !d.rendering })
	if !a.shareImageReady(d) || d.onlineURL != link || d.pngURL != link {
		t.Fatalf("no album after retry: %s %v", d.status, d.onlineError)
	}
	assertCardListeningQR(t, d.png, link)
	d.backgroundTask.open()
	until(t, ch, func() bool { tt.Frame(); return !a.sharing.rendering })
	settled(tt)
	if shots := os.Getenv("MM_FRAMES"); shots != "" {
		saveFrame(t, shots, "album-share.png", tt.Image())
	}
}

// 旧版若把专辑当作整首返回命中，不能把单曲链接写到专辑卡片上。
func TestAlbumShareRequiresServiceSupport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(shareResult{ID: "song", Status: "ready", URL: "https://share.example/s/song"})
	}))
	defer server.Close()
	client, err := newShareClient(server.URL, "test-token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.reuse(context.Background(), shareMetadata{AlbumTracks: []albumTrack{{Title: "A"}}}, nil)
	if result != nil || !errors.Is(err, errAlbumVersion) {
		t.Fatalf("old service returned %v, %v", result, err)
	}
}

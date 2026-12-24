package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 清掉下载任务后仍能复用同一录音，较低音质、不同录音和用户取消勾选的曲目分别处理。
func TestDownloadBatchReusesArchivedRecording(t *testing.T) {
	dir := t.TempDir()
	// 历史路径与确认后解析出的目录写法不同时，也应认出同一个文件。
	t.Chdir(dir)
	old := downloadHistoryPath
	downloadHistoryPath = func() string { return filepath.Join(dir, "history.json") }
	defer func() { downloadHistoryPath = old }()
	a := newTestApp()
	a.restoreDownloads()
	one, two, three := song("one", "Saved"), song("two", "Upgrade"), song("three", "Other version")
	for _, tr := range []music.Track{one, two, three} {
		tr.Source = "fake"
		d := &downloadTask{track: tr, path: tr.ID + ".flac", quality: "lossless", actualQuality: "lossless"}
		if tr.ID == "two" {
			d.actualQuality = "standard"
		}
		if tr.ID == "three" {
			d.track.PlaybackID = "original"
		}
		if err := os.WriteFile(d.path, []byte("existing"), 0600); err != nil {
			t.Fatal(err)
		}
		a.attachDownload(d)
		d.card.state = backgroundTaskSucceeded
	}
	a.downloads.filter = 3
	a.clearDownloadFilter()
	b := newTestApp()
	b.restoreDownloads()
	if len(b.downloads.archived) != 3 || len(b.backgroundTasks) != 0 {
		t.Fatal("clearing a task either forgot the file or restored the task")
	}
	ch := posts(b)
	b.settings.DownloadDirectory, b.settings.DownloadQuality = dir, "high"
	fake(b).stream = func(_, _ string) (*music.Stream, error) { return nil, music.ErrUnavailable }
	three.PlaybackID = "live"
	b.downloadBatch([]music.Track{one, two, three, song("skip", "Skip")})
	until(t, ch, func() bool { return !b.downloadPrompt.checking })
	tt := ui.NewTester(b.view, 880, 580)
	settled(tt)
	clickDownloadUI(t, tt, "Skip · fake")
	clickDownloadUI(t, tt, "Download")
	until(t, ch, func() bool { return b.downloads.active == nil })
	got := b.downloads.tasks
	if len(got) != 2 || got[0].track.ID != "two" || got[1].track.ID != "three" || got[0].batchID != got[1].batchID {
		t.Fatalf("expected only the upgrade and other recording, queued %d", len(got))
	}
	if len(b.downloads.archived[0].playlists) != 1 || b.downloads.archived[0].playlists[0].Total != 3 {
		t.Fatal("offline playlist lost the reused file or counted the excluded song")
	}
}

// 暂停批次后重启，继续操作只恢复暂停的歌曲，已取消的单曲不再入队。
func TestDownloadPausedBatchSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	old := downloadHistoryPath
	downloadHistoryPath = func() string { return filepath.Join(dir, "history.json") }
	defer func() { downloadHistoryPath = old }()
	var ready atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ready.Load() {
			<-r.Context().Done()
			return
		}
		_, _ = io.WriteString(w, "audio")
	}))
	defer srv.Close()
	stream := func(_, _ string) (*music.Stream, error) { return &music.Stream{URL: srv.URL, Type: "mp3"}, nil }
	a := newTestApp()
	posts(a)
	a.restoreDownloads()
	defer a.cancelAllDownloads()
	useDirectDownloadDir(a, dir)
	fake(a).stream = stream
	a.downloadBatch([]music.Track{song("a", "A"), song("b", "B")})
	a.confirmDownloadPrompt()
	a.download(song("solo", "Solo"))
	if len(a.downloads.pending) != 2 || a.downloads.pending[0].track.ID != "solo" {
		t.Fatal("the single did not get the next slot")
	}
	a.downloads.pending[0].card.cancel()
	a.open(route{page: pageDownloads})
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickDownloadUI(t, tt, "Pause All")
	if a.downloads.active != nil || len(a.downloads.pending) != 0 {
		t.Fatal("pause started a waiting transfer")
	}
	a.stopBackgroundTasks()
	ready.Store(true)
	b := newTestApp()
	ch := posts(b)
	fake(b).stream = stream
	b.restoreDownloads()
	b.open(route{page: pageDownloads})
	view := ui.NewTester(b.view, 880, 580)
	settled(view)
	clickDownloadUI(t, view, "Resume All")
	until(t, ch, func() bool { return b.downloads.active == nil })
	d := b.downloads.tasks
	if len(d) != 3 || d[0].card.state != backgroundTaskSucceeded || d[1].card.state != backgroundTaskSucceeded || d[2].card.state != backgroundTaskCanceled {
		t.Fatal("resume lost a paused song or restarted a canceled one")
	}
}

// 两张离线歌单复用同一文件，播放时应保持各自的顺序，未接入的文件不加入播放队列。
func TestDownloadOfflinePlaylistOrder(t *testing.T) {
	a := newTestApp()
	a.downloads.localFiles = map[string]music.Track{"a": song("one", "First"), "b": song("two", "Second")}
	for _, path := range []string{"a", "b", "missing"} {
		d := &downloadTask{path: path, track: a.downloads.localFiles[path]}
		position := len(a.downloads.tasks)
		d.playlists = []offlineEntry{{"1", "Forward", position, 3}, {"2", "Reverse", 2 - position, 3}}
		a.attachDownload(d)
		d.card.state = backgroundTaskSucceeded
	}
	a.open(route{page: pageDownloads})
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickDownloadUI(t, tt, "By playlist")
	clickDownloadUI(t, tt, "Play Reverse")
	if q := a.pl.Queue(); len(q) != 2 || q[0].ID != "two" || q[1].ID != "one" {
		t.Fatalf("wrong reverse playlist: %+v", q)
	}
	clickDownloadUI(t, tt, "Play Forward")
	if q := a.pl.Queue(); len(q) != 2 || q[0].ID != "one" || q[1].ID != "two" {
		t.Fatalf("wrong forward playlist: %+v", q)
	}
}

// 分享和下载同时存在时，浮窗清理不能误删已下载的歌曲和暂停的任务。
func TestDownloadAndShareCleanupAreIndependent(t *testing.T) {
	a := newTestApp()
	saved := &downloadTask{track: song("one", "Saved"), path: "one.mp3"}
	a.attachDownload(saved)
	saved.card.state = backgroundTaskSucceeded
	paused := &downloadTask{track: song("two", "Paused"), paused: true}
	a.attachDownload(paused)
	paused.card.state = backgroundTaskCanceled
	share := a.newBackgroundTask("Sharing", "")
	share.state = backgroundTaskSucceeded
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickDownloadUI(t, tt, "Clear completed (1)")
	if !share.removed || saved.card.removed || paused.card.removed || len(a.downloads.tasks) != 2 {
		t.Fatal("clearing the floating tasks affected downloads")
	}
}

// 检查离线歌曲行、歌单展开及长歌名在小窗内是否完整可操作。
func TestDownloadedLibraryFrames(t *testing.T) {
	dir := framesDir(t)
	lang := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(lang)
	for _, size := range []struct {
		name string
		w, h float32
	}{{"compact", 880, 580}, {"desktop", 1180, 780}} {
		a := newTestApp()
		a.downloads.localFiles = map[string]music.Track{}
		for i, tr := range framesTracks(a)[:3] {
			if i == 0 {
				tr.Name = "那些你很冒险的梦 (Live)"
			}
			tr.Source = "fake"
			d := &downloadTask{track: tr, artists: tr.ArtistNames(), path: tr.ID, actualQuality: "lossless", fileType: "flac", playlists: []offlineEntry{{"ride", "通勤", i, 4}}}
			a.attachDownload(d)
			d.card.state = backgroundTaskSucceeded
			a.downloads.localFiles[tr.ID] = tr
		}
		a.open(route{page: pageDownloads})
		a.downloads.tab = 1
		tt := ui.NewTester(a.view, size.w, size.h)
		tt.SetDark(true)
		settled(tt)
		saveFrame(t, dir, size.name+"-downloaded.png", tt.Image())
		a.downloads.groupBy = 1
		a.downloads.expanded = map[string]bool{"offline-ride": true}
		bump(a.tasksRev)
		settled(tt)
		saveFrame(t, dir, size.name+"-downloaded-playlist.png", tt.Image())
	}
}

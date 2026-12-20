package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 无下载能力的列表仍可选择、取消和复制，复制按列表顺序去重并保留不同来源。
func TestTrackSelectionWithoutDownloads(t *testing.T) {
	for _, remote := range []bool{false, true} {
		t.Run(map[bool]string{false: "no-stream", true: "remote"}[remote], func(t *testing.T) {
			a := editTestApp()
			if remote {
				fake(a).info.Playback = music.PlaybackRemote
			} else {
				without(a, "stream")
			}
			first := song("1", "First", "Artist")
			first.Unavailable = true
			second := song("2", "Second")
			other := first
			other.Source, other.Name = "other", "Other"
			a.playlists["10"].Tracks = []music.Track{first, second, first, other}
			var copied string
			real := copyText
			copyText = func(s string) error { copied = s; return nil }
			defer func() { copyText = real }()
			tt := ui.NewTester(a.view, 1200, 800)
			settled(tt)
			clickDownloadUI(t, tt, "Select")
			clickDownloadUI(t, tt, "Select All")
			if len(a.selectedTracks(a.playlists["10"].Tracks)) != 3 {
				t.Fatal("selection should distinguish source IDs and deduplicate repeated rows")
			}
			clickDownloadUI(t, tt, "Download Selected")
			if ensureSignal(&a.downloadPrompt.open).Get() {
				t.Fatal("download opened without downloadable tracks")
			}
			clickDownloadUI(t, tt, "Copy Track List")
			if copied != "First - Artist\nSecond\nOther - Artist" {
				t.Fatalf("copied %q", copied)
			}
			copyText = func(string) error { return errors.New("clipboard unavailable") }
			clickDownloadUI(t, tt, "Copy Track List")
			if !tt.HasText("Could not copy track list") {
				t.Fatalf("clipboard failure missing: %v", tt.Texts())
			}
			clickDownloadUI(t, tt, "Cancel Selection")
			if a.trackSelectActive() || len(a.trackSelect.selected) != 0 || len(a.pl.Queue()) != 0 {
				t.Fatal("cancel should clear selection without starting playback")
			}
		})
	}
}

// The menu behind a song's dots in Now Playing copies its title, with its
// artists, and the link its source gave it.
func TestSongMenuCopies(t *testing.T) {
	var copied string
	real := copyText
	copyText = func(s string) error { copied = s; return nil }
	defer func() { copyText = real }()

	a := newTestApp()
	tr := song("1859", "宝船", "DOUDOU", "小明")
	tr.URL = "https://example.com/song/1859"
	a.pl.Cue([]music.Track{tr})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()

	if err := tt.Click("More playback options"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ item, want string }{
		{"Copy Title", "宝船"},
		{"Copy Title and Artists", "宝船 - DOUDOU, 小明"},
		{"Copy Link", "https://example.com/song/1859"},
	} {
		if err := tt.Click("More"); err != nil {
			t.Fatal(err)
		}
		if err := chooseMenuItem(tt, c.item); err != nil {
			t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
		}
		tt.Frame()
		if copied != c.want {
			t.Errorf("%s copied %q, want %q", c.item, copied, c.want)
		}
	}
}

// 底栏 ⋯ 在窗口右端，它的菜单与按钮右对齐，落在下方的底栏按钮上，不盖住歌名和右侧胶囊。
func TestSongMenuFromTheBarLinesUpWithItsButton(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1859", "宝船", "DOUDOU")})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click("More playback options"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	more, ok := tt.Find("More")
	if !ok {
		t.Fatal("no ⋯ button")
	}
	item, ok := tt.Find("Copy Title")
	if !ok {
		t.Fatalf("the menu shows %q", menuItems(tt))
	}
	if item.X+item.W > more.X+more.W+1 {
		t.Fatalf("the menu runs past its button: item %+v, button %+v", item, more)
	}
}

// 曲目行的三点入口弹和右键一致的菜单，歌单动作作用于那一首曲目。
func TestSongMoreFromPlaylist(t *testing.T) {
	a := editTestApp()
	removed := make(chan string, 1)
	fake(a).removeFrom = func(pid string, ids []string) error {
		removed <- pid + ":" + ids[0]
		return nil
	}
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	open := func() {
		clickDownloadUI(t, tt, "More: 宝船")
	}
	open()
	if err := chooseMenuItem(tt, "Add to Playlist…"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	tt.Frame()
	if !ensureSignal(&a.playlistPick.open).Peek() {
		t.Fatal("the add dialog did not open")
	}
	if entry, ok := tt.AccessByRole(ui.RoleButton, "通勤"); !ok || !entry.Disabled {
		t.Errorf("the current playlist isn't marked as added: %+v", entry)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ensureSignal(&a.playlistPick.open).Peek() {
		t.Fatal("Escape did not close the add dialog")
	}
	open()
	if err := chooseMenuItem(tt, "Remove from Playlist"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	if got := wait(t, removed, "the menu removal"); got != "10:2" {
		t.Fatalf("removal %q, want song 2 from playlist 10", got)
	}
}

// A right click on a song's row opens its menu, without playing it, and a song
// with no page at its source offers no link to copy.
func TestSongMenuOnRightClick(t *testing.T) {
	var copied string
	real := copyText
	copyText = func(s string) error { copied = s; return nil }
	defer func() { copyText = real }()

	a := newTestApp()
	linked := song("2", "宝船", "DOUDOU")
	linked.URL = "https://example.com/song/2"
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "飙升榜", Tracks: []music.Track{song("1", "一张相片", "林宥嘉"), linked}}
	a.route = route{page: pagePlaylist, src: "fake", id: "42"}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()

	if err := tt.RightClick("一张相片"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Copy Link"); err == nil {
		t.Error("offered the link of a song with none")
	}
	closeMenu(tt)

	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Copy Link"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	tt.Frame()
	if copied != linked.URL {
		t.Errorf("copied %q, want %q", copied, linked.URL)
	}
	if a.pl.Current() != nil {
		t.Error("the right click played the song")
	}
}

// 右键下一首播放只插入队列，不能替换原列表或打断当前播放、暂停与进度。
func TestSongMenuQueuesNextWithoutInterruptingPlayback(t *testing.T) {
	for _, playing := range []bool{false, true} {
		t.Run(map[bool]string{false: "paused", true: "playing"}[playing], func(t *testing.T) {
			a := newTestApp()
			current := song("current", "Current song", "Artist")
			current.Source = "fake"
			later := song("later", "Later song", "Artist")
			later.Source = "fake"
			picked := song("picked", "Picked song", "Artist")
			a.pl.Cue([]music.Track{current, later})
			if playing {
				a.pl.Hold(42 * time.Second)
			}
			position := a.pl.Position()
			a.playlists["42"] = &music.Playlist{ID: "42", Name: "Choices", Tracks: []music.Track{picked}}
			a.route = route{page: pagePlaylist, src: "fake", id: "42"}
			tester := ui.NewTester(a.view, 1200, 800)
			tester.Frame()
			if err := tester.RightClick("Picked song"); err != nil {
				t.Fatal(err)
			}
			if err := chooseMenuItem(tester, "Play Next"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if a.pl.Current().ID != "current" || a.pl.Playing() != playing || a.pl.Position() != position {
				t.Fatalf("insertion changed current playback: %+v, playing %v, position %s", a.pl.Current(), a.pl.Playing(), a.pl.Position())
			}
			order, at := a.pl.PlayOrder()
			queue := a.pl.Queue()
			if len(order) != 3 || at != 0 || queue[order[1]].ID != "picked" || queue[order[1]].Source != "fake" || queue[order[2]].ID != "later" {
				t.Fatalf("wrong next track or lost source: queue %+v, order %v at %d", queue, order, at)
			}
			if a.playlists["42"].Tracks[0].Source != "" {
				t.Fatal("queue insertion mutated the source list")
			}
		})
	}
}

// 来源明确标记不可播放的曲目不能通过右键下一首播放绕过限制或改变当前队列。
func TestSongMenuCannotQueueUnavailableTrack(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{{ID: "current", Source: "fake", Name: "Current song"}})
	picked := song("missing", "Unavailable song", "Artist")
	picked.Unavailable = true
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "Choices", Tracks: []music.Track{picked}}
	a.route = route{page: pagePlaylist, src: "fake", id: "42"}
	tester := ui.NewTester(a.view, 1200, 800)
	tester.Frame()
	if err := tester.RightClick("Unavailable song"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tester, "Play Next"); err == nil {
		t.Fatal("unavailable song could be queued")
	}
	closeMenu(tester)
	if len(a.pl.Queue()) != 1 || a.pl.Current().ID != "current" {
		t.Fatal("disabled action changed the queue")
	}
}

// A song's menu goes to its artist's and album's pages, as far as its source
// has them.
func TestSongMenuGoesToPages(t *testing.T) {
	a := newTestApp()
	tr := music.Track{ID: "1", Name: "宝船", Artists: []music.Artist{{ID: "12", Name: "DOUDOU"}}, Album: music.Album{ID: "8", Name: "迷跡波"}, Duration: 200000}
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "飙升榜", Tracks: []music.Track{tr}}
	a.route = route{page: pagePlaylist, src: "fake", id: "42"}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()

	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Go to Artist: DOUDOU"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	if a.route != (route{page: pageArtist, src: "fake", id: "12"}) {
		t.Fatalf("went to %+v", a.route)
	}
	tt.Key(0, ui.KeyBack)
	tt.Frame()

	without(a, "album")
	tt.Frame()
	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Go to Album: 迷跡波"); err == nil {
		t.Error("offered the page of an album its source has no pages of")
	}
	closeMenu(tt)
}

// Downloading a song from its menu saves what its source streams where the
// listener picks, suggesting a name of its credits that can't lead out of the
// folder: "AC/DC" made a folder of "AC" instead.
func TestSongMenuDownloads(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("the song"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	realPick := pickDownloadFolder
	pickDownloadFolder = func(a *app) string { return dir }
	defer func() { pickDownloadFolder = realPick }()

	a := newTestApp()
	ch := posts(a)
	fake(a).stream = func(id, quality string) (*music.Stream, error) {
		return &music.Stream{URL: srv.URL, Type: "mp3"}, nil
	}
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "飙升榜", Tracks: []music.Track{song("1", "Back in Black", "AC/DC")}}
	a.route = route{page: pagePlaylist, src: "fake", id: "42"}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()

	if err := tt.RightClick("Back in Black"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Download…"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	tt.Frame()
	if !ensureSignal(&a.downloadPrompt.open).Get() || a.downloadPrompt.fileName != "AC_DC - Back in Black" {
		t.Fatalf("unexpected download prompt state: open=%v fileName=%q", ensureSignal(&a.downloadPrompt.open).Get(), a.downloadPrompt.fileName)
	}
	clickDownloadUI(t, tt, "Browse…")
	until(t, ch, func() bool { return sameDownloadPath(a.downloadPrompt.folder, dir) })
	a.downloadPrompt.fileName = "picked"
	clickDownloadUI(t, tt, "Download")
	until(t, ch, func() bool { return downloadDone(a, "Back in Black") })
	if b, _ := os.ReadFile(filepath.Join(dir, "picked.mp3")); string(b) != "the song" {
		t.Errorf("saved %q", b)
	}
}

// A song that plays elsewhere, in its source's own app, offers no download.
func TestSongMenuDownloadsOnlyWhatStreams(t *testing.T) {
	a := newTestApp()
	fake(a).info.Playback = music.PlaybackRemote
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "飙升榜", Tracks: []music.Track{song("1", "宝船", "DOUDOU")}}
	a.route = route{page: pagePlaylist, src: "fake", id: "42"}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()

	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Download…"); err == nil {
		t.Error("offered to download a song that plays elsewhere")
	}
	closeMenu(tt)
}

// A song's menu puts it after the song playing, or at the end of the queue.
func TestSongMenuQueues(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "一张相片"), song("2", "宝船")})
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "飙升榜", Tracks: []music.Track{song("3", "晴天"), song("4", "夜曲")}}
	a.route = route{page: pagePlaylist, src: "fake", id: "42"}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()

	for _, c := range []struct{ song, item string }{{"夜曲", "Add to Queue"}, {"晴天", "Play Next"}} {
		if err := tt.RightClick(c.song); err != nil {
			t.Fatal(err)
		}
		if err := chooseMenuItem(tt, c.item); err != nil {
			t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
		}
		tt.Frame()
	}
	order, _ := a.pl.PlayOrder()
	var names []string
	for _, i := range order {
		names = append(names, a.pl.Queue()[i].Name)
	}
	if want := []string{"一张相片", "晴天", "宝船", "夜曲"}; strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("the queue is %v, want %v", names, want)
	}
	if a.pl.Current().Name != "一张相片" {
		t.Errorf("playing %s", a.pl.Current().Name)
	}
}

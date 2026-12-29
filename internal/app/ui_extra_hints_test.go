package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

func extraHintPlayer(t *testing.T) (*app, []music.Track) {
	t.Helper()
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	a := editTestApp()
	posts(a)
	tracks := framesTracks(a)
	tracks[0].Name += " (Live)"
	tracks[0].Album.Released = "2025-04-16"
	tracks[0].Qualities = []string{"high", "lossless"}
	a.playlists["10"].Tracks = tracks
	a.playlists["10"].ImageURL = tracks[0].Album.ImageURL
	a.playSource = &playSource{title: a.playlists["10"].Name, r: a.route}
	a.liked = map[string]bool{tracks[0].ID: true}
	a.likeChecked[tracks[0].ID] = time.Now()
	a.pl.SetSpeed(1.5)
	a.pl.Cue(tracks[:4:4])
	a.pl.SetLyrics(nil)
	a.pl.Hold(30 * time.Second)
	return a, tracks
}

func captureHint(t *testing.T, tt *ui.Tester, point ui.Point, name string) string {
	t.Helper()
	tt.MoveTo(point)
	settled(tt)
	if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); !ok {
		t.Fatalf("%s missing at %v", name, point)
	}
	saveHoverFrame(t, tt, name)
	return strings.Join(tt.Texts(), "\n")
}

// 点击前从当前歌曲拿热评，未发送的草稿不应被预览改写；播放来源按原歌单定位而非队列位置。
func TestCommentAndOriginHints(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	posted := posts(a)
	a.comments.draft = "unsent"
	fake(a).comments = func(id string, offset int) (*music.CommentPage, error) {
		if id != tracks[0].ID || offset != 0 {
			return nil, music.ErrUnavailable
		}
		return &music.CommentPage{Total: 85, Comments: []music.Comment{
			{Author: "桥边", Text: "普通留言", Likes: 1},
			{Author: "深夜电台", Text: "最喜欢现场版结尾的掌声。", Likes: 73},
			{Author: "南风", Text: "这首歌陪我走过了整个夏天。", Likes: 32},
		}}, nil
	}
	tt := ui.NewTester(a.view, 1180, 760)
	tt.SetDark(true)
	settled(tt)
	tt.MoveTo(barButtonBounds(t, tt, T("Song comments")).Center())
	settled(tt)
	until(t, posted, func() bool { tt.Frame(); return tt.HasText("深夜电台") })
	settled(tt)
	if !tt.HasText("南风") || tt.HasText("普通留言") || a.comments.draft != "unsent" || a.nowPlaying.Peek() {
		t.Fatal("wrong ranking or preview changed the open page/draft")
	}
	saveHoverFrame(t, tt, "comments")
	tt.MoveTo(ui.Point{X: 3, Y: 3})
	cover := barButtonBounds(t, tt, T("Open Now Playing"))
	captureHint(t, tt, cover.Center(), "large-cover")
	if a.nowPlaying.Peek() || a.pl.Current().ID != tracks[0].ID {
		t.Fatal("hover toggled playback")
	}
	tt.MoveTo(ui.Point{X: 3, Y: 3})
	name := find(t, tt, "Northern Lights")
	if text := captureHint(t, tt, name.Center(), "song"); !strings.Contains(text, "2025") || !strings.Contains(text, T("Already liked")) {
		t.Fatal("song preview missing year or like state")
	}
	if got := a.sourcePosition(&tracks[2]); got != "3 / 8" {
		t.Fatalf("position = %q", got)
	}
	other := tracks[2]
	other.Source = "other"
	if a.sourcePosition(&other) != "" {
		t.Fatal("matched a different source by ID")
	}
	tt.MoveTo(ui.Point{X: 3, Y: 3})
	if err := tt.Click(T("Queue")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	label := Tf("Playing from %s", a.playSource.title)
	if text := captureHint(t, tt, barButtonBounds(t, tt, label).Center(), "origin"); !strings.Contains(text, "1 / 8") {
		t.Fatal("source used the four-item queue instead of the original playlist")
	}
}

// 同一首歌的可用音质只读音源声明，试听前不能按偏好猜档位；点专辑仍打开原详情。
func TestSearchAndAlbumHints(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	tr := &tracks[0]
	a.albums[tr.Album.ID] = &albumData{album: &music.AlbumPage{Album: tr.Album, Tracks: tracks[4:]}}
	a.route = route{page: pageSearch, query: "Northern", src: "fake", kind: music.SearchTracks}
	a.settings.SearchAll = false
	a.searches[a.route] = &searchData{res: music.SearchResult{Tracks: tracks[:3]}, page: paged{loaded: true}}
	tt := ui.NewTester(a.view, 1220, 760)
	settled(tt)
	name := find(t, tt, "Northern Lights")
	text := captureHint(t, tt, name.Center(), "search-track")
	if !strings.Contains(text, T("Lossless")) || !strings.Contains(text, T("High")) || !strings.Contains(text, T("Already liked")) || a.searchQualities(&tracks[1]) != T("Not reported") {
		t.Fatalf("wrong track, quality or like state: %s", text)
	}
	tt.MoveTo(ui.Point{X: 4, Y: 4})
	point := barButtonBounds(t, tt, tr.Album.Name).Center()
	captureHint(t, tt, point, "album")
	if !tt.HasText(i18n.Songs(len(tracks[4:]))) || tt.HasText(tracks[7].Name) {
		t.Fatal("album preview did not use the loaded album")
	}
	tt.ClickAt(point)
	if a.route.page != pageAlbum || a.route.id != tr.Album.ID || a.pl.Current().ID != tr.ID {
		t.Fatal("album preview intercepted the click or changed playback")
	}
}

// 切换倍率只改变预计耗时；按墙钟计时的截止时间在暂停和快进后仍保持不变。
func TestSpeedAndDeadlineHints(t *testing.T) {
	a, _ := extraHintPlayer(t)
	now := time.Date(2026, 12, 10, 22, 15, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.sleep.active, a.sleep.deadline = true, now.Add(15*time.Minute)
	tt := ui.NewTester(a.view, 1080, 680)
	settled(tt)
	if err := tt.Click(T("More playback options")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	text := captureHint(t, tt, barButtonBounds(t, tt, T("Playback speed")).Center(), "speed")
	if !strings.Contains(text, "01:40") {
		t.Fatalf("150 seconds at 1.5x: %s", text)
	}
	text = captureHint(t, tt, barButtonBounds(t, tt, T("Sleep Timer")).Center(), "sleep")
	if !strings.Contains(text, "22:30") {
		t.Fatal("missing timer deadline")
	}
	now = now.Add(1 * time.Minute)
	tt.Advance(2 * time.Second)
	if !strings.Contains(strings.Join(tt.Texts(), " "), "14:00") || strings.Contains(strings.Join(tt.Texts(), " "), "15:00") || a.speedOpen.Peek() || a.sleep.open.Peek() {
		t.Fatal("timer hint did not tick independently of the controls")
	}
}

// 传输进度变化不卸载浮层；新任务不继承速率，其他请求也不能改写账号的刷新时刻。
func TestTransferAndAccountHints(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	now := time.Date(2026, 12, 10, 18, 25, 0, 0, time.UTC)
	a.account.Name = "听众"
	a.health.record("Account", nil, now)
	a.health.record("Play", nil, now.Add(time.Hour))
	progress := 0.42
	d := &downloadTask{track: tracks[4], card: &backgroundTask{state: backgroundTaskRunning, progress: &progress}}
	at := &downloadAttempt{}
	at.sampleRate(100, now)
	at.sampleRate(100+2*1024*1024, now.Add(time.Second))
	now = now.Add(time.Second)
	a.now = func() time.Time { return now }
	a.downloads.active, a.downloads.attempt = d, at
	a.downloads.pending = []*downloadTask{{}, {}}
	tt := ui.NewTester(a.view, 1180, 760)
	settled(tt)
	text := captureHint(t, tt, barButtonBounds(t, tt, T("Downloads")+" · 42%").Center(), "download")
	if !strings.Contains(text, "2.0 MB/s") || !strings.Contains(text, Tf("%d more in queue", 2)) {
		t.Fatal("transfer preview does not match the active attempt")
	}
	now = now.Add(3 * time.Second)
	tt.Advance(3 * time.Second)
	if strings.Contains(strings.Join(tt.Texts(), " "), "2.0 MB/s") {
		t.Fatal("stalled download still showed the old rate")
	}
	progress = 0.75
	a.downloads.attempt = &downloadAttempt{}
	bump(a.tasksRev)
	tt.Frame()
	text = strings.Join(tt.Texts(), " ")
	if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); !ok || !strings.Contains(text, "75%") || strings.Contains(text, "2.0 MB/s") {
		t.Fatal("stale transfer speed or detached tooltip")
	}
	text = captureHint(t, tt, barButtonBounds(t, tt, a.account.Name).Center(), "account")
	if !strings.Contains(text, "18:25") || strings.Contains(text, "19:25") || a.accountOpen.Peek() {
		t.Fatal("wrong account refresh time or opened the account menu")
	}
}

package app

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// 宽窗播放失败时，恢复操作曾挤走播放、待播和音量按钮，导致原位点击落空。
func TestBarFailureKeepsControlsInPlace(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	usePostedPlayer(a)
	fake(a).stream = func(_, _ string) (*music.Stream, error) { return nil, music.ErrUnavailable }
	tr := song("a", "Track A")
	tr.Source = a.id
	a.pl.Cue([]music.Track{tr})
	tt := ui.NewTester(a.view, 2560, 800)
	settled(tt)
	center := func(label string) ui.Point {
		t.Helper()
		r, ok := tt.Find(T(label))
		if !ok {
			t.Fatalf("missing %s", label)
		}
		return r.Center()
	}
	play, queue, volume := center("Play/Pause"), center("Queue"), center("Volume")
	a.pl.PlayTrack([]music.Track{tr}, 0)
	until(t, ch, func() bool { return a.pl.Err() != "" })
	settled(tt)
	if abs32(center("Play/Pause").X-play.X) > 1 || abs32(center("Queue").X-queue.X) > 1 || abs32(center("Volume").X-volume.X) > 1 {
		t.Fatal("recovery moved the play, queue or volume control")
	}
	clickShortcut(t, tt, T("Switch source"))
	if a.playbackSwitch == nil {
		t.Fatal("switch source action is unreachable")
	}
}

type remoteSwitchFailure struct{ *remoteSleepSource }

func (s remoteSwitchFailure) RemotePlay([]string, int, int64) error { return music.ErrUnavailable }

// 远端开播请求报错并不保证设备已停止，暂停失败时界面须提示检查原播放器且保留队列。
func TestPlaybackSwitchReportsRemotePauseFailure(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	a.pl = player.New(a.post)
	a.pl.Changed = a.syncPlayer
	a.pl.Source = a.sourceByID
	remote := remoteSwitchFailure{&remoteSleepSource{fakeSource: newFakeSource("remote"), pauseErr: music.ErrUnavailable}}
	remote.info.Playback = music.PlaybackRemote
	addFake(a, remote)
	path, err := filepath.Abs("../player/testdata/seek.mp3")
	if err != nil {
		t.Fatal(err)
	}
	candidate := song("alternate", "Alternative")
	candidate.Source = "fake"
	fake(a).stream = func(string, string) (*music.Stream, error) {
		return &music.Stream{URL: "file:///" + filepath.ToSlash(path), Type: "mp3"}, nil
	}
	original := music.Track{ID: "original", Source: "remote", Name: "Original"}
	a.pl.PlayQueue([]music.Track{original}, 0)
	until(t, ch, func() bool { return a.pl.Err() != "" })
	fb, pos := a.pl.Feedback(), a.pl.Position()
	a.playbackSwitch = &playbackSwitchDialog{failure: fb, search: crossSearch{groups: []*crossGroup{{
		lib: a.library, epoch: a.library.pageEpoch, res: music.SearchResult{Tracks: []music.Track{candidate}},
	}}}}
	shownToast := ""
	tt := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.playbackSwitchView()
		if a.toast != "" && a.toast != shownToast {
			c.Toast(a.toast)
			shownToast = a.toast
		}
	}, 920, 480)
	tt.Frame()
	if err := tt.Click("Alternative · fake · 3:20"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return a.toast != T("Switching source…") })
	if a.toast != T("Couldn't confirm the original source stopped. Pause it and try switching again.") ||
		a.pl.Current().ID != original.ID || a.pl.Position() != pos || a.pl.Feedback() != fb || a.pl.Queue()[0].ID != original.ID {
		t.Fatal("暂停失败未明确提示，或覆盖了原曲状态")
	}
	tt.Frame()
	tt.Advance(250 * time.Millisecond) // 等待现有 Toast 入场，截图检查完整提示是否可读。
	tt.Frame()
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, "playback-switch-remote-pause-failure.png", tt.Image())
	}
}

// 搜索结果排入界面回调后切到同一来源的另一首失败曲，旧结果仍不能进入弹窗。
func TestPlaybackSwitchDiscardsSearchAfterJump(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	a.pl = player.New(a.post)
	a.pl.Changed = a.syncPlayer
	a.pl.Source = a.sourceByID
	first, next := song("a", "Track A"), song("b", "Track B")
	first.Source, next.Source = "fake", "fake"
	fake(a).stream = func(_, _ string) (*music.Stream, error) { return nil, music.ErrUnavailable }
	alternate := newFakeSource("Other source")
	alternate.search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
		return &music.SearchResult{Tracks: []music.Track{song("a-live", "Track A (Live)")}}, nil
	}
	addFake(a, alternate)
	a.pl.Restore(player.Session{Queue: []music.Track{first, next}, Order: []int{0, 1}})
	until(t, ch, func() bool {
		_, lyricsLoaded := a.pl.Lyrics()
		return lyricsLoaded && a.pl.Err() != ""
	})
	tt := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.playerBar()
		a.playbackSwitchView()
	}, 920, 480)
	tt.Frame()
	if err := tt.Click(T("Switch source")); err != nil {
		t.Fatal(err)
	}
	d := a.playbackSwitch
	if d == nil || len(d.search.groups) != 1 {
		t.Fatal("cross-source search did not start")
	}
	applySearch := wait(t, ch, "alternative search callback")
	a.pl.JumpQueued(a.pl.QueueEntryID(1))
	until(t, ch, func() bool { return a.pl.Err() != "" })
	applySearch() // 不先重绘，让旧弹窗仍存在，直接检验异步结果的目标校验。
	if a.pl.Current().ID != next.ID || len(d.search.groups[0].res.Tracks) != 0 {
		t.Fatal("切歌后仍处理了原曲的换源候选")
	}
	tt.Frame()
	if a.playbackSwitch != nil {
		t.Fatal("切歌没有关闭旧曲的换源弹窗")
	}
}

// 失败后选中的其他版本应按其来源请求播放，选择前须说明从头播放。
func TestPlaybackSwitchSelectsCandidate(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	a.pl = player.New(a.post)
	a.pl.Changed = a.syncPlayer
	a.pl.Source = a.sourceByID
	original := song("original", "Northern Lights", "Polar Lights")
	original.Source = "fake"
	fake(a).stream = func(_, _ string) (*music.Stream, error) { return nil, music.ErrUnavailable }
	candidate := song("live", "Northern Lights (Live)", "Polar Lights")
	candidate.Album.Name = "Live in Oslo"
	candidate.Duration = 215000
	alternate := newFakeSource("Other source")
	queries := make(chan string, 1)
	alternate.search = func(query string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		if kind != music.SearchTracks || offset != 0 {
			t.Errorf("candidate lookup used kind %v, offset %d", kind, offset)
		}
		queries <- query
		return &music.SearchResult{Tracks: []music.Track{candidate}}, nil
	}
	requested := make(chan string, 1)
	alternate.stream = func(id, _ string) (*music.Stream, error) {
		requested <- id
		return nil, music.ErrUnavailable
	}
	// 两个平台的第一条候选连歌曲编号都相同，点击仍须落在所选平台。
	other := newFakeSource("Another source")
	other.search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
		return &music.SearchResult{Tracks: []music.Track{candidate}}, nil
	}
	addFake(a, other)
	addFake(a, alternate)
	a.pl.Restore(player.Session{Queue: []music.Track{original}, Order: []int{0}, Position: 42000})
	until(t, ch, func() bool { return a.pl.Err() != "" })
	// 换源弹层压在深色播放页上：只画底栏和弹层，播放页状态让弹层走深色分支。
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.playerBar()
		a.playbackSwitchView()
	}, 920, 480)
	tt.SetDark(true)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Frame()
	click(T("Switch source"))
	if got := wait(t, queries, "alternative search"); got != "Northern Lights Polar Lights" {
		t.Fatalf("searched for %q", got)
	}
	const option = "Northern Lights (Live) · Other source · Polar Lights · Live in Oslo · 3:35"
	until(t, ch, func() bool {
		tt.Frame()
		_, ready := tt.Find(option)
		_, otherReady := tt.Find("Northern Lights (Live) · Another source · Polar Lights · Live in Oslo · 3:35")
		return ready && otherReady
	})
	if _, ok := tt.Find(T("The selected version will play from the beginning.")); !ok {
		t.Fatal("selection did not disclose that playback restarts")
	}
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, "playback-switch.png", tt.Image())
	}
	// 面板玻璃跟着深色播放页走深色：退回按窗口主题取色时这三处是浅色。
	for _, pt := range []image.Point{{460, 320}, {240, 400}, {680, 400}} {
		if r, g, b, _ := tt.Image().At(pt.X, pt.Y).RGBA(); (r+g+b)/3 > 60<<8 {
			t.Errorf("panel at %v is light (%d, %d, %d)", pt, r>>8, g>>8, b>>8)
		}
	}
	click(option)
	if got := wait(t, requested, "chosen stream"); got != candidate.ID {
		t.Fatalf("requested %q, want %q", got, candidate.ID)
	}
	until(t, ch, func() bool { return a.toast == T("Couldn't play the selected source.") })
	if a.pl.Current().ID != original.ID || a.pl.Position() != 42*time.Second {
		t.Fatal("a failed candidate changed the original playback")
	}
}

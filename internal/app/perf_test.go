package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 大歌单恢复位置后，静止列表不能因恢复逻辑而持续请求新帧。
func TestNavigationFrameBudget(t *testing.T) {
	a, _ := navigationApp()
	tracks := make([]music.Track, 10000)
	for index := range tracks {
		tracks[index] = song(fmt.Sprint(index), fmt.Sprintf("大歌单歌曲%05d", index))
	}
	a.playlists["long"].Tracks = tracks
	a.pl.Cue(tracks[:1])
	tester := ui.NewTester(a.view, 1200, 800)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tester)
	tester.Scroll(ui.Point{X: 650, Y: 420}, 0, 20000)
	settled(tester)
	a.open(route{page: pageAlbum, id: "detail"})
	settled(tester)
	tester.Key(0, ui.KeyBack)
	settled(tester)
	if count := framesAt(a, tester, 0); count > 1 {
		t.Fatalf("restored idle list requested %d frames per second", count)
	}
}

// 听歌报告完成周/月切换和滚动后，静止的图表不应持续请求新帧。
func TestListenReportIdleFrameBudget(t *testing.T) {
	a := openListenReportFixture(t)
	var viewport ui.Rect
	builds := 0
	tt := ui.NewTester(func() {
		builds++
		viewport = listenViewport(a)
		a.view()
	}, listenFixtureWidth, listenFixtureHeight)
	settled(tt)
	checkIdle := func(phase string) {
		t.Helper()
		// Advance 会自己处理 After 等定时帧；同时记录重建数，避免漏掉持续唤醒。
		before := builds
		pending := 0
		for range 60 {
			tt.Advance(time.Second / 60)
			if tt.FrameRequested() {
				pending++
				tt.Frame()
			}
		}
		if rebuilt := builds - before; pending > 1 || rebuilt > 1 {
			t.Errorf("%s后静止一秒仍有 %d 次待绘、%d 次重建", phase, pending, rebuilt)
		}
	}
	for _, period := range []string{"本月", "本周"} {
		switchListenPeriod(t, tt, viewport, period)
		checkIdle("切换到" + period)
	}
	scrollListen(t, tt, viewport, ui.RoleText, "59 分钟")
	checkIdle("滚到最近报告")
}

// playingApp is an app playing a track with lyrics, at a position the test
// sets with pl.Seek, and the number of times its view was built.
func playingApp() (*app, *ui.Tester, *int) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("7", "宝船", "DOUDOU")})
	a.syncPlayer()
	// A line every 10 seconds, sung over the first 5 of them.
	var lrc string
	for i := range 12 {
		lrc += "[0" + string(rune('0'+i*10/60)) + ":" + string(rune('0'+i*10%60/10)) + "0.00]一二三四五六\n"
	}
	lines := lyrics.Build(lrc, "")
	for i := range lines {
		l := &lines[i]
		l.End = l.At + 5*time.Second
		l.Words = lyrics.SpreadWords(l.Text, l.At, l.End)
	}
	a.pl.SetLyrics(lines)
	a.pl.Hold(0)
	builds := 0
	tt := ui.NewTester(func() { builds++; a.view() }, 1200, 800)
	return a, tt, &builds
}

// framesAt counts the frames the view asks for over a second, at 60 a
// second, with playback held at pos.
func framesAt(a *app, tt *ui.Tester, pos time.Duration) int {
	a.pl.Seek(pos)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	asked := 0
	for range 60 {
		tt.Advance(time.Second / 60)
		if tt.FrameRequested() {
			asked++
			tt.Frame()
		}
	}
	return asked
}

// 按住音量条不动、松手后停在原地，透镜都不应持续请求新帧。
func TestBarVolumeIdleFrameBudget(t *testing.T) {
	a, tt, _ := playingApp()
	settled(tt)
	r, ok := tt.Find(T("Volume"))
	if !ok {
		t.Fatal("missing volume slider")
	}
	tt.Press(r.Center(), 0)
	to := ui.Point{X: r.X + r.W*0.8, Y: r.Center().Y}
	tt.MoveTo(to)
	if n := framesAt(a, tt, 0); n > 1 {
		t.Errorf("holding the volume knob still requested %d frames per second", n)
	}
	tt.Release(to)
	if n := framesAt(a, tt, 0); n > 1 {
		t.Errorf("volume release requested %d frames per second", n)
	}
}

// 拖住进度或长按播放键时，透镜和高光到位后不应持续请求帧。
func TestPlayerGlassIdleFrameBudget(t *testing.T) {
	a, tt, _ := playingApp()
	settled(tt)
	for _, label := range []string{T("Progress"), T("Play/Pause")} {
		at := tabPoint(t, tt, label)
		tt.Press(at, 0)
		tt.MoveTo(ui.Point{X: at.X + 8, Y: at.Y})
		if n := framesAt(a, tt, 0); n > 1 {
			t.Errorf("holding %s requested %d frames per second", label, n)
		}
		tt.Release(ui.Point{X: at.X, Y: at.Y - 90})
		if n := framesAt(a, tt, 0); n > 1 {
			t.Errorf("releasing %s requested %d frames per second", label, n)
		}
	}
}

// Now Playing asks for frames only as fast as what it shows changes. The
// Tester runs timers as it settles a frame, so this counts only what does
// not change for a while: a frame log of the app (MYGO_FRAME_STATS) measures
// the rest.
func TestNowPlayingFrameBudget(t *testing.T) {
	a, tt, _ := playingApp()
	if n := framesAt(a, tt, 12*time.Second); n > 3 {
		t.Errorf("a page under the player: %d frames a second", n)
	}
	// Its rows still, the wall asks for no more than the lyrics beside it
	// do: it moves only as it is moved.
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	lyricsFrames := framesAt(a, tt, 12*time.Second)
	a.npPane.Set(paneWall)
	if n := framesAt(a, tt, 12*time.Second); n > lyricsFrames+3 {
		t.Errorf("the wall, still: %d frames a second, the lyrics %d", n, lyricsFrames)
	}
	tt.SetPreferences(ui.Preferences{})
	a.npPane.Set(paneStage)
	a.settings.StageSparks = true
	for _, s := range stageStyles {
		a.settings.StageStyle = s.id
		if n := framesAt(a, tt, 18*time.Second); n > 12 {
			t.Errorf("the stage between lines, in %s: %d frames a second", s.label, n)
		}
	}
}

// 暂停律动在播控收起后应停止刷新，也把 After 定时唤醒计入预算。
func TestStageControlsIdleFrameBudget(t *testing.T) {
	a, _ := stagePreviewSong()
	builds := 0
	tt := ui.NewTester(func() {
		builds++
		a.view()
	}, 1200, 800)
	tt.MoveTo(ui.Point{X: 500, Y: 300})
	settled(tt)
	tt.Advance(3 * time.Second)
	before := builds
	for range 60 {
		tt.Advance(time.Second / 60)
		if tt.FrameRequested() {
			tt.Frame()
		}
	}
	if count := builds - before; count > 1 {
		t.Fatalf("hidden, paused stage controls caused %d rebuilds per second", count)
	}
}

// 暂停时打开校准浮层不能为预览引入持续重绘；先在歌词句内播放、暂停并排空待触发帧。
func TestLyricTimingPausedFrameBudget(t *testing.T) {
	a, tt, _ := playingApp()
	lines, loaded := a.pl.Lyrics()
	if !loaded || len(lines) == 0 {
		t.Fatal("lyrics must be loaded before measuring paused frames")
	}
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	out.Play()
	a.pl.Attach(out)
	defer out.Close()
	out.Seek(12 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	if a.pl.Loading() {
		t.Fatal("frame budget requires loaded playback")
	}
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "一二三四五六") {
		t.Fatal("frame budget requires a visible lyric line")
	}
	a.pl.PauseForPreview()
	if a.pl.Playing() || out.Playing() || a.pl.Loading() {
		t.Fatal("frame budget requires a loaded, paused player and audio stream")
	}
	settled(tt)
	// 暂停前的逐字帧可能仍在队列中，先推进一个周期清空再测稳定预算。
	tt.Advance(time.Second)
	tt.Frame()
	openLyricTiming(t, tt, paneLyrics)
	settled(tt)
	if err := tt.Click("Earlier 100 ms"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	frames := 0
	for range 60 {
		tt.Advance(time.Second / 60)
		if tt.FrameRequested() {
			frames++
			tt.Frame()
		}
	}
	if frames > 1 {
		t.Fatalf("paused calibration asks for %d frames per second", frames)
	}
}

// Home with a source's own page, its feature card at rest while nothing plays,
// asks for no frames once shown.
func TestHomeFrameBudget(t *testing.T) {
	a := newTestApp()
	a.home = &music.Browse{Sections: []music.Section{
		{Title: "For You", Tracks: []music.Track{song("1", "一"), song("2", "二")}},
		{Title: "New Albums", Albums: []music.Album{{ID: "8", Name: "迷跡波"}}},
	}}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(2 * time.Second)
	tt.Frame()
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Error("Home asks for frames while idle")
	}
}

// Another song's backdrop fades in over the last one's, or over the plain
// base when the last song had no cover, which is then let go, so that the
// backdrop stops asking for frames.
func TestBackdropFadeEnds(t *testing.T) {
	a, tt, _ := coverApp(t)
	a.art.art[sized("a", 600)+"#backdrop"] = &artwork{tint: mygostyle.RGB(200, 40, 40)}
	a.art.art[sized("b", 600)+"#backdrop"] = &artwork{tint: mygostyle.RGB(40, 40, 200)}
	q := a.pl.Queue()
	q[1].Album.ImageURL, q[2].Album.ImageURL = "a", "b"
	tt.Frame()
	a.pl.Next()
	tt.Frame()
	if a.readingBackdrop.before == nil && !a.readingBackdrop.fadeIn {
		t.Fatal("the backdrop changed songs without fading")
	}
	tt.Advance(backdropFade + 100*time.Millisecond)
	tt.Frame()
	if a.readingBackdrop.before != nil || a.readingBackdrop.fadeIn {
		t.Error("the last song's backdrop still fades after the fade")
	}
}

// A retro player paused, its record or reels still and its tonearm at
// rest, asks for no frames.
func TestRetroPlayerPausedFrameBudget(t *testing.T) {
	for _, style := range playerStyles[1:] {
		a := newTestApp()
		a.settings.PlayerStyle = style.id
		a.pl.Cue([]music.Track{song("7", "宝船", "DOUDOU")})
		a.pl.Seek(12 * time.Second) // cued, not playing
		a.nowPlaying.Set(true)
		a.npPane.Set(paneQueue)
		tt := ui.NewTester(a.view, 1200, 800)
		settled(tt)
		tt.Advance(2 * time.Second)
		tt.Frame()
		tt.Advance(time.Second)
		if tt.FrameRequested() {
			t.Errorf("%s paused: asks for frames", style.id)
		}
	}
}

// 已结束的任务和隐藏的运行任务不持续请求画面，避免后台任务空转。
func TestBackgroundTaskIdleFrameBudget(t *testing.T) {
	for _, state := range []backgroundTaskState{backgroundTaskRunning, backgroundTaskSucceeded, backgroundTaskFailed, backgroundTaskCanceled} {
		a := newTestApp()
		task := a.newBackgroundTask("Share", "Track")
		task.state = state
		task.hidden = state == backgroundTaskRunning
		tester := ui.NewTester(a.view, 1200, 800)
		settled(tester)
		tester.Advance(time.Second)
		if tester.FrameRequested() {
			t.Fatalf("idle task state %d keeps requesting frames", state)
		}
	}
}

// 首页同时展示续播与推荐时，暂停后不再持续请求整张封面的动画帧。
func TestHomeFeatureCardIdleFrameBudget(t *testing.T) {
	a := newTestApp()
	tracks := framesTracks(a)
	a.pl.Cue(tracks[:1])
	a.pl.Seek(10 * time.Second)
	a.home = &music.Browse{Sections: []music.Section{{Title: "For You", Tracks: a.pl.Queue()}}}
	tester := ui.NewTester(a.view, 1180, 780)
	settled(tester)
	tester.Advance(time.Second)
	if tester.FrameRequested() {
		t.Fatal("the paused home page keeps redrawing")
	}
}

// 暂停队列侧栏和空队列静止后不持续请求装饰帧。
func TestQueueDrawerIdleFrameBudget(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "一")})
	tester := ui.NewTester(a.view, 1180, 780)
	settled(tester)
	if err := tester.Click("Queue"); err != nil {
		t.Fatal(err)
	}
	settled(tester)
	if tester.FrameRequested() {
		t.Fatal("paused queue drawer continuously requests frames")
	}
	a.pl.RemoveQueued(a.pl.QueueEntryID(0))
	settled(tester)
	if tester.FrameRequested() {
		t.Fatal("empty queue drawer continuously requests frames")
	}
}

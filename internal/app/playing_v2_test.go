package app

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 小窗右栏展开时，无词歌曲仍可打开专辑，补回歌词后可以原位跳到对应时间。
func TestRecordCreditsWithDrawer(t *testing.T) {
	a := newTestApp()
	tr := song("1", "歌曲")
	tr.Album = music.Album{ID: "album-1", Name: "原版专辑"}
	a.albums[tr.Album.ID] = &albumData{album: &music.AlbumPage{Album: tr.Album, Tracks: []music.Track{tr}}}
	a.pl.Cue([]music.Track{tr})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickPlaying(t, tt, "Queue")
	settled(tt)
	a.pl.SetLyrics(lyrics.Build("[00:00]第一句\n[00:12]下一句", ""))
	settled(tt)
	if err := tt.Click("下一句"); err != nil {
		t.Fatal(err)
	}
	if a.pl.Position() != 12*time.Second || a.npDrawer.Peek() != paneQueue {
		t.Fatal("newly available lyrics did not seek in place")
	}
	a.pl.SetLyrics(nil)
	settled(tt)
	if err := tt.Click(tr.Album.Name); err != nil {
		t.Fatal(err)
	}
	if a.route.page != pageAlbum || a.route.id != tr.Album.ID || a.nowPlaying.Peek() || a.pl.Position() != 12*time.Second {
		t.Fatalf("album link changed playback or opened the wrong route: %+v", a.route)
	}
}

// 宽窗中右栏要接过大封面的专辑入口，切换页签或打开专辑都不改变播放位置。
func TestPlayingDrawerAlbumLink(t *testing.T) {
	a := newTestApp()
	tr := song("1", "Northbound", "Sea")
	tr.Album = music.Album{ID: "a1", Name: "Shore"}
	a.albums[tr.Album.ID] = &albumData{album: &music.AlbumPage{Album: tr.Album, Tracks: []music.Track{tr}}}
	a.pl.Cue([]music.Track{tr})
	a.pl.SetLyrics(lyrics.Build("[00:00]First\n[00:10]Second", ""))
	a.pl.Hold(12 * time.Second)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1243, 790)
	settled(tt)
	clickPlaying(t, tt, "Up Next")
	clickPlaying(t, tt, "Comments")
	link := find(t, tt, tr.Album.Name)
	rail := find(t, tt, T("Resize now playing panel"))
	if link.X < rail.Center().X || link.Y >= find(t, tt, T("Close Comments")).Y {
		t.Fatalf("album link is not in the panel header: %v", link)
	}
	tt.ClickAt(link.Center())
	if a.route.page != pageAlbum || a.route.id != tr.Album.ID || a.nowPlaying.Peek() || a.pl.Position() != 12*time.Second {
		t.Fatalf("drawer opened %+v at %v", a.route, a.pl.Position())
	}
}

// 手动滚动歌词后保持阅读位置，播放中停止操作五秒才恢复跟随。
func TestLyricsReadingResumesFollowing(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "歌曲")})
	var lines []lyrics.Line
	for i := range 30 {
		at := time.Duration(i) * 5 * time.Second
		lines = append(lines, lyrics.Line{At: at, End: at + 5*time.Second, Text: fmt.Sprintf("歌词%d", i)})
	}
	a.pl.SetLyrics(lines)
	a.pl.Hold(30 * time.Second)
	a.nowPlaying.Set(true)
	tester := ui.NewTester(a.view, 1180, 780)
	settled(tester)
	r, ok := tester.Find("Lyrics")
	if !ok {
		t.Fatal("no lyrics scroll view")
	}
	tester.Scroll(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, 120)
	tester.Frame()
	if !a.lyricReading.Peek() {
		t.Fatal("scrolling did not enter reading mode")
	}
	tester.Advance(3 * time.Second)
	tester.Scroll(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, 120)
	tester.Frame()
	tester.Advance(3 * time.Second)
	tester.Frame()
	if !a.lyricReading.Peek() {
		t.Fatal("reading mode ended before five seconds after the last scroll")
	}
	tester.Advance(3 * time.Second)
	tester.Frame()
	if a.lyricReading.Peek() {
		t.Fatal("reading mode did not return to the current line")
	}
}

// 以往等新歌词画出来才重置手动阅读，换到同编号的另一音源且歌词为空时会一直停留。
func TestLyricsReadingEndsOnSourceChange(t *testing.T) {
	a, tt, _ := playingApp()
	a.nowPlaying.Set(true)
	settled(tt)
	r, ok := tt.Find("Lyrics")
	if !ok {
		t.Fatal("no lyrics scroll view")
	}
	tt.Scroll(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, 120)
	tt.Frame()
	if !a.lyricReading.Peek() {
		t.Fatal("expected manual reading before switching sources")
	}
	next := *a.pl.Current()
	next.Source = "other"
	addFake(a, newFakeSource(next.Source))
	a.pl.Cue([]music.Track{next})
	a.pl.SetLyrics(nil)
	tt.Frame()
	if a.lyricReading.Peek() {
		t.Fatal("new source inherited the previous song's reading position")
	}
}

// 歌词请求失败后，普通播放与律动都能在原进度重试，热评不能挡住恢复操作。
func TestLyricsRetryAfterFailure(t *testing.T) {
	t.Run("lyrics", func(t *testing.T) { retryLyricsAfterFailure(t, paneLyrics, "playing-v2-lyrics-error") })
	t.Run("stage", func(t *testing.T) { retryLyricsAfterFailure(t, paneStage, "stage-lyrics-error") })
}

func retryLyricsAfterFailure(t *testing.T, pane int, frame string) {
	a := newTestApp()
	ch := posts(a)
	usePostedPlayer(a)
	attempt := 0
	fake(a).lyrics = func(string) (*music.Lyrics, error) {
		attempt++
		if attempt == 1 {
			return nil, errors.New("lyrics unavailable")
		}
		return &music.Lyrics{LRC: "[00:01.00]恢复的歌词"}, nil
	}
	track := song("1", "歌曲")
	track.Source = "fake"
	a.pl.Cue([]music.Track{track})
	a.pl.Hold(10 * time.Second)
	a.settings.HotComments = true
	a.comments = commentState{track: "fake\x001", id: track.ID, lib: a.library, rev: a.comments.rev, loaded: true, list: []music.Comment{{ID: "1", Text: "播放中", Likes: 20}}}
	a.nowPlaying.Set(true)
	a.npPane.Set(pane)
	tester := ui.NewTester(a.view, 880, 580)
	tester.Frame()
	a.pl.ReloadLyrics()
	until(t, ch, func() bool { _, loaded := a.pl.Lyrics(); return loaded })
	tester.Frame()
	if !a.pl.LyricsFailed() {
		t.Fatal("lyrics failure was not recorded")
	}
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, frame+".png", tester.Image())
	}
	if err := tester.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	until(t, ch, func() bool { _, loaded := a.pl.Lyrics(); return loaded })
	tester.Frame()
	lines, loaded := a.pl.Lyrics()
	if !a.pl.Playing() || a.pl.Position() != 10*time.Second || a.npPane.Peek() != pane || pane == paneLyrics && !tester.HasText("恢复的歌词") {
		t.Fatal("retry did not restore the lyrics in place during playback")
	}
	if !loaded || a.pl.LyricsFailed() || len(lines) != 1 || lines[0].Text != "恢复的歌词" {
		t.Fatalf("retry left lyrics loaded=%v failed=%v lines=%v", loaded, a.pl.LyricsFailed(), lines)
	}
}

// 短队列缩到最小窗口曾把最后两张挤出视区，应能直接点到末首并保留播放顺序。
func TestQueueWallShortQueueAfterResize(t *testing.T) {
	a := newTestApp()
	tracks := make([]music.Track, 12)
	for i := range tracks {
		tracks[i] = song(fmt.Sprint(i), fmt.Sprintf("Cover %d", i+1))
	}
	a.pl.Cue(tracks)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneWallGrid)
	tt := ui.NewTester(a.view, 2560, 1392)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	// 大屏曾在左右各空出一整列以上，先点靠近两边的最后一首和第一首，再缩小窗口。
	for _, edge := range []struct {
		i int
		x float32
	}{{11, 2460}, {0, 100}} {
		r := find(t, tt, tracks[edge.i].Name)
		tt.ClickAt(ui.Point{X: edge.x, Y: r.Center().Y})
		settled(tt)
		if a.pl.Current().ID != tracks[edge.i].ID {
			t.Fatalf("x=%v did not play cover %d at %+v", edge.x, edge.i+1, r)
		}
	}
	tt.Resize(880, 580)
	settled(tt)
	last := find(t, tt, tracks[11].Name)
	if last.Y+last.H > 580-playerBarHeight || last.X+last.W > 880 {
		t.Fatalf("last cover outside the viewport: %+v", last)
	}
	clickPlaying(t, tt, tracks[11].Name)
	if a.pl.Current().ID != tracks[11].ID || len(a.pl.Queue()) != len(tracks) {
		t.Fatal("last cover changed the queue or played the wrong track")
	}
}

// 长队列进入封面墙曾从第一张开始，改变列数后也应能点中当前歌旁边那一首。
func TestQueueWallResizeKeepsCurrent(t *testing.T) {
	a := newTestApp()
	tracks := make([]music.Track, 120)
	for i := range tracks {
		tracks[i] = song(fmt.Sprint(i), fmt.Sprintf("Cover %03d", i))
	}
	a.pl.Cue(tracks)
	a.pl.Jump(83)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneWallGrid)
	tt := ui.NewTester(a.view, 2560, 1392)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	visible := func(w, h float32) {
		t.Helper()
		r := find(t, tt, "Cover 082")
		if r.X < 0 || r.Y < 0 || r.X+r.W > w+1 || r.Y+r.H > h-playerBarHeight+1 {
			t.Fatalf("adjacent cover outside visible grid: %+v", r)
		}
	}
	visible(2560, 1392)
	tt.Resize(880, 580)
	settled(tt)
	visible(880, 580)
	tt.Scroll(ui.Point{X: 360, Y: 255}, 0, -12000)
	settled(tt)
	first := find(t, tt, "Cover 000")
	if first.Y < 0 || first.Y >= 580-playerBarHeight {
		t.Fatalf("could not scroll to the first cover: %+v", first)
	}
	clickPlaying(t, tt, "Up Next")
	first = find(t, tt, "Cover 000")
	if first.Y < 0 || first.Y >= 580-playerBarHeight {
		t.Fatalf("opening queue lost the browsed row: %+v", first)
	}
	clickPlaying(t, tt, "Close Queue")
	// 放大时当前歌曲重新进入视野，缩回来也应留在用户翻到的队尾。
	tt.Scroll(ui.Point{X: 360, Y: 255}, 0, 12000)
	settled(tt)
	tt.Resize(2560, 1392)
	settled(tt)
	tt.Resize(880, 580)
	settled(tt)
	last := find(t, tt, "Cover 119")
	if last.Y < 0 || last.Y+last.H > 580-playerBarHeight {
		t.Fatalf("resizing lost the end of the queue: %+v", last)
	}
	clickPlaying(t, tt, "Locate Current Track")
	// 小窗居中到半行曾把下一首的歌名藏在底栏后。
	next := find(t, tt, "Cover 084")
	if next.Y+next.H > 580-playerBarHeight {
		t.Fatalf("locating the current track clipped its successor: %+v", next)
	}
	clickPlaying(t, tt, "Up Next")
	visible(880-queueDrawerWidth(880), 580)
	clickPlaying(t, tt, "Cover 082")
	if a.pl.Current().ID != "82" || len(a.pl.Queue()) != len(tracks) {
		t.Fatal("grid played a different queue entry")
	}
}

// 待播和评论保持歌词页，封面墙选曲后回到同一个待播栏。
func TestQueueCoverWallRoundTrip(t *testing.T) {
	a := newTestApp()
	a.pl.Cue(framesTracks(a))
	a.pl.SetLyrics([]lyrics.Line{{At: time.Second, Text: "当前歌词"}})
	a.nowPlaying.Set(true)
	tester := ui.NewTester(a.view, 1180, 780)
	tester.SetDark(true)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tester)
	click := func(label string) { clickPlaying(t, tester, label) }
	if r, ok := tester.Find("Play/Pause"); !ok || r.Y < 780-playerBarHeight || r.Y+r.H > 780 {
		t.Fatalf("transport button outside the shared bar: %+v", r)
	}
	click("Comments")
	if a.npDrawer.Peek() != paneComments || a.npPane.Peek() != paneLyrics {
		t.Fatal("comments displaced the lyrics")
	}
	click("Up Next")
	if a.npDrawer.Peek() != paneQueue || a.npPane.Peek() != paneLyrics {
		t.Fatal("queue displaced the lyrics")
	}
	dir := os.Getenv("MM_FRAMES")
	if dir != "" {
		saveFrame(t, dir, "playing-v2-queue.png", tester.Image())
	}
	click("Open Cover Wall")
	if a.npPane.Peek() != paneWallGrid || a.npDrawer.Peek() != 0 {
		t.Fatal("cover wall did not take over the reading area")
	}
	if dir != "" {
		saveFrame(t, dir, "playing-v2-cover-wall.png", tester.Image())
	}
	track := a.pl.Queue()[1]
	if err := tester.Click(track.Name); err != nil {
		t.Fatal(err)
	}
	tester.MoveTo(ui.Point{X: 600, Y: 60})
	settled(tester)
	if a.pl.Current().ID != track.ID {
		t.Fatal("clicking a cover did not select its queue entry")
	}
	tester.Key(0, ui.KeyEscape)
	settled(tester)
	if !a.nowPlaying.Peek() || a.npPane.Peek() != paneLyrics || a.npDrawer.Peek() != paneQueue {
		t.Fatalf("Escape after wall selection: open=%v pane=%d drawer=%d return=%d from-playing=%v", a.nowPlaying.Peek(), a.npPane.Peek(), a.npDrawer.Peek(), a.npWallReturn, a.npWallFromPlaying)
	}
	tester.Key(0, ui.KeyEscape)
	settled(tester)
	if !a.nowPlaying.Peek() || a.npDrawer.Peek() != 0 || a.pl.Current().ID != track.ID {
		t.Fatal("closing the drawer changed playback or left Now Playing")
	}
}

func clickPlaying(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	if err := clickNPMore(tester, T(label)); err != nil {
		t.Fatal(err)
	}
	settled(tester)
}

// 不截掉歌名里的括号，只有可识别的演出版本单独显示。
func TestPlaybackTitle(t *testing.T) {
	for _, tc := range []struct{ title, name, version string }{
		{"长长的歌名 (主题曲) (Live)", "长长的歌名 (主题曲)", "Live"},
		{"雨声（钢琴版）", "雨声", "钢琴版"},
		{"北方 - 录音室版", "北方", "录音室版"},
		{"北方 [Acoustic]", "北方", "Acoustic"},
		{"Song (Part II)", "Song (Part II)", ""},
		{"(Live)", "(Live)", ""},
	} {
		if name, version := playbackTitle(tc.title); name != tc.name || version != tc.version {
			t.Errorf("%q returned %q and %q", tc.title, name, version)
		}
	}
}

// 最后一首移除后，不能再触发播放、跳转或改动播放顺序。
func TestEmptyPlayerDisablesTrackActions(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "歌曲")})
	tester := ui.NewTester(a.view, 880, 580)
	settled(tester)
	clickPlaying(t, tester, "Queue")
	clickPlaying(t, tester, "Remove from Queue: 歌曲")
	if a.pl.Current() != nil {
		t.Fatal("removed track stayed current")
	}
	for _, action := range []string{"Shuffle", "Previous", "Play/Pause", "Next", "Repeat", "Progress", "Lyrics", "Queue"} {
		if control, ok := tester.AccessNamed(action); !ok || !control.Disabled {
			t.Errorf("%s still enabled after queue emptied", action)
		}
	}
}

// 以长标题、来源和逐句歌词检查两档窗口的底栏、右栏和封面网格。
func TestPlayingV2Frames(t *testing.T) {
	dir := framesDir(t)
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(language) })
	for _, size := range [][2]int{{1180, 780}, {880, 580}} {
		a := newTestApp()
		tracks := framesTracks(a)
		tracks[0].Name = "沿着山谷与海岸继续前行，直到遥远的灯光再一次亮起 (Live)"
		tracks[1].Name = "沿着山谷与海岸继续前行，直到遥远的灯光再一次亮起（录音室版）"
		a.pl.Cue(tracks)
		a.pl.SetStream(&music.Stream{Platform: "网易云音乐", Quality: "lossless"})
		a.pl.SetLyrics(lyrics.Build("[00:00]把风留在海岸\n[00:04]沿着灯光走过这条街\n[00:09]直到远方的灯光再次亮起\n[00:14]我会在路口等你\n[00:18]夏天还没有过去\n[00:22]还有一些歌想唱给你听", ""))
		a.pl.Hold(11 * time.Second)
		a.comments = commentState{track: "fake\x001", id: "1", lib: a.library, rev: a.comments.rev, loaded: true, total: 123456, list: []music.Comment{{ID: "1", Author: "听众", Text: "以前放学路上总在听这首歌。", Likes: 230}}}
		tester := ui.NewTester(a.view, float32(size[0]), float32(size[1]))
		if size[0] == 880 {
			a.playSource = &playSource{title: "沿着山谷与海岸继续前行，直到遥远的灯光再一次亮起"}
			tester.SetTitleBar(ui.TitleBar{Height: buttonsHeight, Right: 138})
		}
		tester.SetDark(size[0] == 1180)
		tester.SetPreferences(ui.Preferences{ReduceMotion: true})
		settled(tester)
		for _, scene := range []struct{ action, file string }{{"Open Now Playing", "lyrics"}, {"Comments", "comments"}, {"Up Next", "queue"}, {"Open Cover Wall", "grid"}} {
			clickPlaying(t, tester, scene.action)
			tester.MoveTo(ui.Point{X: 25, Y: 80})
			settled(tester)
			saveFrame(t, dir, fmt.Sprintf("playing-v2-%d-%s.png", size[0], scene.file), tester.Image())
		}
	}
}

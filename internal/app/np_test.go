package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// A closing layer must release its controls without preventing a quick reversal from the bar.
func TestNowPlayingExitInput(t *testing.T) {
	a, pl := sourceApp(t)
	a.pl.Cue([]music.Track{song("1", "甲")})
	a.playSource = &playSource{title: pl.Name, r: a.route}
	for i := range pl.Tracks {
		pl.Tracks[i].Album.ImageURL = ""
	}
	a.route = newTestApp().route
	under := a.route
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	a.nowPlaying.Set(false)
	tt.Frame()
	// 底页也有同名来源按钮，点击播放页关闭按钮右侧的来源。
	link, ok := tt.Find("Close")
	if !ok {
		t.Fatal("missing closing toolbar")
	}
	tt.ClickAt(ui.Point{X: link.X + link.W + 48, Y: link.Y + link.H/2})
	if a.route != under {
		t.Fatalf("closing source button at %v navigated from %+v to %+v", link, under, a.route)
	}
	bar := a.barCover.LayoutBounds()
	tt.ClickAt(ui.Point{X: bar.X + 12, Y: bar.Y + 12})
	if !a.nowPlaying.Peek() || a.npAtRest(true) {
		t.Fatal("bar did not reverse the transition")
	}
	if err := tt.Click("Close"); err != nil || a.nowPlaying.Peek() {
		t.Fatalf("reopened layer did not accept Close: %v", err)
	}
	settled(tt)
	if !a.npAtRest(false) {
		t.Fatal("transition stuck")
	}
	a.nowPlaying.Set(true)
	settled(tt)
	a.nowPlaying.Set(false)
	tt.Frame()
	if err := tt.Click(Tf("Playing from %s", pl.Name)); err != nil || a.route != a.playSource.r {
		t.Fatalf("underlying source link did not navigate during exit: %v", err)
	}
}

// The closing cover must land on the resized player bar, not the opening click position.
func TestClosingCoverAfterResize(t *testing.T) {
	a := newTestApp()
	a.settings.GrowFromCover = true
	a.pl.Cue(framesTracks(a))
	a.pl.SetLyrics(nil)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	old := a.barCover.LayoutBounds()
	tt.ClickAt(ui.Point{X: old.X + 12, Y: old.Y + 12})
	settled(tt)
	tt.Resize(1280, 980)
	settled(tt)
	bar := a.barCover.LayoutBounds()
	if bar.Y == old.Y || !a.npAtRest(true) {
		t.Fatalf("expected resized bar while open: %v -> %v", old, bar)
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	var last ui.Rect
	for range 100 {
		tt.Frame()
		cover, ok := tt.Find("Album Cover")
		if !ok {
			break
		}
		last = cover
	}
	if last.X < bar.X-4 || last.X > bar.X+4 || last.Y < bar.Y-4 || last.Y > bar.Y+4 || last.W < bar.W-4 || last.W > bar.W+4 {
		t.Fatalf("last animated cover %v, want resized bar %v (old %v)", last, bar, old)
	}
}

// Now Playing closes as one layer, covering the page and the sidebar alike on
// its way out, and is gone once it has.
func TestNowPlayingClosesAsOneLayer(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "宝船", "DOUDOU")})
	a.pl.SetLyrics(nil)
	// 一张颜色明确的封面：播放页的整屏氛围和底下页面、侧栏一眼能分开；深色下侧栏的玻璃偏亮，氛围得带色才分得开。
	track := a.pl.Current()
	track.Album.ImageURL = "cover:np-close"
	giveCover(a, track.Album.ImageURL, coverImage(s.RGB(52, 60, 230), s.RGB(214, 70, 230)))
	a.pl.Cue([]music.Track{*track})
	a.pl.SetLyrics(nil)
	for _, dark := range []bool{false, true} {
		tt := ui.NewTester(a.view, 1200, 800)
		tt.SetDark(dark)
		a.nowPlaying.Set(true)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		if _, ok := tt.Find("Close"); !ok {
			t.Fatal("now playing did not open")
		}
		at := func(x, y float32) [3]uint32 {
			img := tt.Image()
			sx, sy := img.Bounds().Dx(), img.Bounds().Dy()
			r, g, b, _ := img.At(int(x*float32(sx)/1200), int(y*float32(sy)/800)).RGBA()
			return [3]uint32{r, g, b}
		}
		// 关闭途中它仍是一整层，盖住页面和侧栏：两处都是封面的氛围色，撤掉后才露出底下的页面和侧栏。
		a.nowPlaying.Set(false)
		tt.Advance(44 * time.Millisecond)
		page, sidebar := at(900, 400), at(200, 400)
		tt.Advance(2 * time.Second)
		tt.Frame()
		if _, ok := tt.Find("Close"); ok {
			t.Error("now playing still shows after closing")
		}
		far := func(a, b [3]uint32) bool {
			d := 0
			for i := range a {
				if n := int(a[i]) - int(b[i]); n < 0 {
					d -= n
				} else {
					d += n
				}
			}
			return d > 30*0x101
		}
		if !far(page, at(900, 400)) || !far(sidebar, at(200, 400)) {
			t.Errorf("dark=%v: the closing layer did not cover the page %v or the sidebar %v", dark, page, sidebar)
		}
	}
}

// A click on a song of the queue plays it, the songs before it staying listed.
func TestQueueStaysAsATrackIsPlayed(t *testing.T) {
	a := newTestApp()
	var tracks []music.Track
	for i := range 12 {
		tracks = append(tracks, song(fmt.Sprint(i+1), fmt.Sprintf("歌%02d", i)))
	}
	a.pl.Cue(tracks)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("歌05"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if got := a.pl.Current().Name; got != "歌05" {
		t.Fatalf("playing %q, want 歌05", got)
	}
	// 右栏顶部新增了当前曲目；列表是虚拟的，滚到后段再检查后续曲目。
	for _, name := range []string{"歌01", "歌04", "歌06"} {
		find(t, tt, name)
	}
	tt.Scroll(find(t, tt, "歌04").Center(), 0, 300)
	settled(tt)
	find(t, tt, "歌09")
}

// The app chooses Now Playing's pane before it makes the player: it
// crashed on start when the choice asked the player what played.
func TestLyricsPaneBeforePlayer(t *testing.T) {
	a := &app{settings: settings{LyricsStage: true}}
	if pane := a.lyricsPaneChosen(); pane != paneStage {
		t.Errorf("pane %d", pane)
	}
}

// Previous plays the song before, however far this one has played: a few
// seconds in, it went back to this one's start, and took a second click.
func TestPrevGoesBackASong(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "一"), song("2", "二")})
	a.pl.SetLyrics(nil)
	a.pl.Hold(30 * time.Second)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click("Previous"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if id := a.pl.Current().ID; id != "2" {
		t.Errorf("playing %s, want the one before, 2", id)
	}
}

// Now Playing holds still as the quality's badge goes, while the next song
// loads, and comes back: the row of times grew with it, moving the column.
func TestNowPlayingHoldsStillWithoutBadge(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "一")})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	var at []float32
	for _, st := range []*music.Stream{{Quality: "lossless"}, nil} {
		a.pl.SetStream(st)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		r, ok := tt.Find("Album Cover")
		if !ok {
			t.Fatal("no cover")
		}
		at = append(at, r.Y)
	}
	if at[0] != at[1] {
		t.Errorf("the cover moved from %v to %v as the badge went", at[0], at[1])
	}
}

// ⌘ and a number choose Now Playing's tab in that place, for a song and
// for an episode, whose tabs are others: its last is the comments.
func TestCmdNumberChoosesTab(t *testing.T) {
	for _, c := range []struct {
		track music.Track
		keys  []int // from 1, 0 for the last tab
		panes []int
	}{
		{song("1", "宝船"), []int{4, 2, 1}, []int{paneQueue, paneStage, paneLyrics}},
		{music.Track{ID: "2", Name: "节目", ShowID: "9", Duration: 200000}, []int{0, 1}, []int{paneComments, paneShow}},
	} {
		a := newTestApp()
		a.pl.Cue([]music.Track{c.track})
		a.pl.SetLyrics(nil)
		a.nowPlaying.Set(true)
		tt := ui.NewTester(a.view, 1200, 800)
		tt.Frame()
		for i, n := range c.keys {
			if n == 0 {
				n = len(a.npTabs())
			}
			tt.Key(ui.Cmd, ui.Key1+ui.Key(n-1))
			tt.Frame()
			got := a.npPane.Peek()
			if c.panes[i] == paneQueue || c.panes[i] == paneComments {
				got = a.npDrawer.Peek()
			}
			if got != c.panes[i] {
				t.Errorf("%s: ⌘%d chose %d, want %d", c.track.Name, n, got, c.panes[i])
			}
		}
	}
}

// 从歌词区与待播栏之间的留白下拉，松手前停留的时间决定是否算快划。
func pullNowPlaying(t *testing.T, dy float32, steps int, rest time.Duration) (*app, *ui.Tester) {
	t.Helper()
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "宝船", "DOUDOU")})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	// 右栏已替代大封面，从分隔条的歌词一侧起拖，避开调整栏宽的手势。
	rail := find(t, tt, T("Resize now playing panel"))
	x, y := rail.X-24, rail.Y+rail.H/3
	tt.Press(ui.Point{X: x, Y: y}, 0)
	// MoveTo 每次自带一帧，额外推进时钟会把快划测成慢拖。
	for i := 1; i <= steps; i++ {
		tt.MoveTo(ui.Point{X: x, Y: y + dy*float32(i)/float32(steps)})
	}
	if rest > 0 {
		tt.Advance(rest)
	}
	tt.Release(ui.Point{X: x, Y: y + dy})
	tt.Advance(time.Second)
	return a, tt
}

// Pulled down far and let go, Now Playing closes.
func TestPullNowPlayingDownCloses(t *testing.T) {
	a, tt := pullNowPlaying(t, 320, 12, 300*time.Millisecond)
	if a.nowPlaying.Get() || tt.HasText("Up Next") {
		t.Error("still open after a long pull")
	}
}

// A short, slow pull springs back, Now Playing still open and at rest.
func TestShortPullSpringsBack(t *testing.T) {
	a, tt := pullNowPlaying(t, 60, 6, 300*time.Millisecond)
	if !a.nowPlaying.Get() || !tt.HasText("Up Next") {
		t.Fatal("closed after a short pull")
	}
	if a.npShift.Get() != 0 || a.npPull != 0 {
		t.Errorf("not back in place: shift %v, pull %v", a.npShift.Get(), a.npPull)
	}
}

// A flick down closes Now Playing, though it went only a little way.
func TestFlickNowPlayingDownCloses(t *testing.T) {
	a, _ := pullNowPlaying(t, 80, 3, 0)
	if a.nowPlaying.Get() {
		t.Error("still open after a flick")
	}
}

// 播放页收起时，普通歌词和待播两种布局的底栏封面都不能闪空。
func TestClosingCoverLandsWithoutABlink(t *testing.T) {
	for _, pane := range []int{paneLyrics, paneQueue} {
		a := newTestApp()
		a.settings.GrowFromCover = true
		a.pl.Cue(framesTracks(a))
		a.pl.SetLyrics(nil)
		a.nowPlaying.Set(true)
		a.npPane.Set(pane)
		tt := ui.NewTester(a.view, 1180, 780)
		settled(tt)
		if !a.npAtRest(true) {
			t.Fatalf("pane %d never opened", pane)
		}
		a.nowPlaying.Set(false)
		// Frame 每次推进 16 ms，检查交接的每一帧和落稳后一帧即可。
		landed := false
		for frame := 1; frame <= 100; frame++ {
			tt.Frame()
			img := tt.Image()
			sc := float32(img.Bounds().Dx()) / 1180
			at := a.barCover.LayoutBounds()
			// The cover is colored, where the bar is gray, light or dark.
			r, g, b, _ := img.At(int((at.X+at.W/2)*sc), int((at.Y+at.H/2)*sc)).RGBA()
			if max(r, g, b)-min(r, g, b) < 0x2000 {
				t.Fatalf("pane %d frame %d: no cover at the bar", pane, frame)
			}
			if landed {
				break
			}
			landed = a.npAtRest(false)
		}
		if !landed {
			t.Fatalf("pane %d never closed", pane)
		}
	}
}

// Now Playing slides up from below the window as it opens, as it is,
// rather than fading in, unless it grows out of the bar's cover, which
// leaves the top of the window alone at first.
func TestNowPlayingSlidesUpUnlessItGrows(t *testing.T) {
	// opening is the window's top right and bottom right corners, before, a
	// little way into opening and once it has settled, and how far below its
	// place the queue's title is during the slide.
	opening := func(grow bool) (before, during, after [2][3]uint32, below float32) {
		a := newTestApp()
		a.settings.GrowFromCover = grow
		a.pl.Cue([]music.Track{song("1", "宝船", "DOUDOU")})
		a.pl.SetLyrics(nil)
		a.npPane.Set(paneQueue)
		tt := ui.NewTester(a.view, 1200, 800)
		tt.SetDark(false)
		tt.Frame()
		at := func() (px [2][3]uint32) {
			img := tt.Image()
			sc := float32(img.Bounds().Dx()) / 1200
			for i, y := range []float32{60, 700} {
				r, g, b, _ := img.At(int(1100*sc), int(y*sc)).RGBA()
				px[i] = [3]uint32{r, g, b}
			}
			return px
		}
		before = at()
		a.nowPlaying.Set(true)
		tt.Frame()
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		tt.Advance(60 * time.Millisecond)
		tt.Frame()
		during = at()
		mid, _ := tt.Find("Up Next")
		tt.Advance(time.Second)
		tt.Frame()
		after = at()
		rest, ok := tt.Find("Up Next")
		if !ok {
			t.Fatal("now playing did not open")
		}
		return before, during, after, mid.Y - rest.Y
	}
	if before, during, _, _ := opening(true); before[0] != during[0] {
		t.Fatalf("growing, the top right changed at once: %v to %v", before[0], during[0])
	}
	before, during, after, below := opening(false)
	// 滑上来时底栏位置先被整层盖住，颜色就是层停稳后的颜色；淡入的话会停在页面底色和它之间。
	near := func(a, b [3]uint32) bool {
		for i := range a {
			if d := int(a[i]) - int(b[i]); d > 514 || d < -514 {
				return false
			}
		}
		return true
	}
	if !near(during[1], after[1]) || near(during[1], before[1]) {
		t.Errorf("sliding, the bottom right went from %v to %v, resting at %v: not covered, or not yet all there", before[1], during[1], after[1])
	}
	if below < 100 {
		t.Errorf("sliding, the queue was only %v below its place", below)
	}
}

// 歌词曾偏向右上角。高窗也要用完整的读词区居中，首尾和双语行都要能滚到中间。
func TestLyricsFillATallWindow(t *testing.T) {
	var lines []lyrics.Line
	for i := range 30 {
		at := time.Duration(i) * 5 * time.Second
		lines = append(lines, lyrics.Line{At: at, End: at + 5*time.Second, Text: fmt.Sprintf("第%02d句", i)})
	}
	lines[0].Translation = "首句译文"
	for _, size := range [][2]int{{1180, 780}, {880, 580}, {750, 1330}, {600, 1400}} {
		a := newTestApp()
		a.pl.Cue([]music.Track{song("1", "改变", "与非门")})
		a.pl.SetLyrics(lines)
		a.pl.Hold(77 * time.Second) // 第15句
		a.nowPlaying.Set(true)
		w, h := size[0], size[1]
		tt := ui.NewTester(a.view, float32(w), float32(h))
		settled(tt)
		settled(tt)
		pane := find(t, tt, "Lyrics")
		right := float32(w)
		if cover, ok := tt.Find("Album Cover"); ok && cover.Y < float32(h)-playerBarHeight {
			right = cover.X
		}
		if prev := find(t, tt, "第14句"); prev.Y < pane.Y {
			t.Errorf("%dx%d: previous line clipped at %v", w, h, prev)
		}
		for _, i := range []int{15, 0, len(lines) - 1} {
			if i != 15 {
				a.pl.Seek(lines[i].At + time.Second)
				settled(tt)
			}
			lit := find(t, tt, lines[i].Text).Center()
			if abs32(lit.X-right/2) > 1 || abs32(lit.Y-pane.Center().Y) > 2 {
				t.Errorf("%dx%d: line %d at %v, want center (%.1f, %.1f)", w, h, i, lit, right/2, pane.Center().Y)
			}
		}
	}
}

// 浏览页从待播右栏进入网格，返回时仍保留原页面和右栏。
func TestUpNextTabMenuSwitchesModes(t *testing.T) {
	a := newTestApp()
	a.pl.Cue(framesTracks(a))
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickPlaying(t, tt, "Queue")
	clickPlaying(t, tt, "Open Cover Wall")
	if !a.nowPlaying.Peek() || a.npPane.Peek() != paneWallGrid || a.queueOpen.Peek() {
		t.Fatal("the cover grid did not replace the queue")
	}
	// 鼠标还在封面上时，第一次 Escape 会先关闭歌名提示。
	tt.MoveTo(ui.Point{X: 400, Y: 50})
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if a.nowPlaying.Peek() || !a.queueOpen.Peek() || a.route.page != pageHome {
		t.Fatalf("leaving the grid did not restore the browsing queue: open=%v queue=%v pane=%d route=%v fromPlaying=%v", a.nowPlaying.Peek(), a.queueOpen.Peek(), a.npPane.Peek(), a.route, a.npWallFromPlaying)
	}
	clickPlaying(t, tt, "Close Queue")
}

// 待播按钮只开右栏，下次主动展开封面墙时才恢复上次选择的墙模式。
func TestUpNextModeIsRemembered(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.pl.Cue(framesTracks(a))
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	click := func(label string) { clickPlaying(t, tt, label) }
	click("Queue")
	click("Open Cover Wall")
	click("Immersive Wall")
	data, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	var got settings
	if err := json.Unmarshal(data, &got); err != nil || !got.WallMode {
		t.Fatalf("immersive preference not saved: %v", err)
	}
	click("Queue")
	if a.npDrawer.Peek() != paneQueue || a.npPane.Peek() != paneLyrics {
		t.Fatal("remembered mode bypassed the queue")
	}
	click("Open Cover Wall")
	if a.npPane.Peek() != paneWall {
		t.Fatal("reopening the wall did not restore immersive mode")
	}
	click("Cover Grid")
	if a.settings.WallMode || a.npPane.Peek() != paneWallGrid {
		t.Fatal("could not return to the grid")
	}
}

// 切换右栏和评论计数变化都不能挤动底栏或遮挡当前歌词。
func TestNowPlayingTabsStayPut(t *testing.T) {
	a := newTestApp()
	a.pl.Cue(framesTracks(a))
	a.pl.SetLyrics(lyrics.Build("[00:00]当前一句\n[00:10]下一句", ""))
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	first, ok := tt.Find("Play/Pause")
	if !ok {
		t.Fatal("no shared playback control")
	}
	for _, label := range []string{"Comments", "Up Next", "Close Queue"} {
		if err := clickNPMore(tt, T(label)); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		a.comments.loaded, a.comments.total = true, 12345678
		bump(a.comments.rev)
		settled(tt)
		if r, ok := tt.Find("Play/Pause"); !ok || r != first {
			t.Fatalf("%s moved the player from %v to %v", label, first, r)
		}
		if r, ok := tt.Find("当前一句"); !ok || r.Y < 0 || r.Y+r.H > 580-playerBarHeight {
			t.Fatalf("%s obscured the current lyric: %v", label, r)
		}
	}
}

// 右栏缩窄且评论数变长时，尾部页签与关闭键都必须能够点击。
func TestDrawerCloseStaysInsideANarrowWindow(t *testing.T) {
	a := newTestApp()
	a.pl.Cue(framesTracks(a))
	a.pl.SetLyrics(lyrics.Build("[00:00]当前一句\n[00:10]下一句", ""))
	a.nowPlaying.Set(true)
	a.settings.RailWidth = railMinWidth
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if err := clickNPMore(tt, T("Comments")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	a.comments.loaded, a.comments.total = true, 12345678
	bump(a.comments.rev)
	settled(tt)
	saveHoverFrame(t, tt, "drawer-320-count")
	if err := tt.Click(T("Similar Songs")); err != nil || a.npDrawer.Peek() != paneSimilar {
		t.Fatalf("last tab unreachable at minimum panel width: %v", err)
	}
	settled(tt)
	if err := tt.Click(T("Comments")); err != nil || a.npDrawer.Peek() != paneComments {
		t.Fatalf("comments unreachable at minimum panel width: %v", err)
	}
	tt.Resize(560, 580)
	settled(tt)
	saveHoverFrame(t, tt, "drawer-narrow-count")
	if err := tt.Click(T("Similar Songs")); err != nil || a.npDrawer.Peek() != paneSimilar {
		t.Fatalf("last tab was clipped: %v", err)
	}
	settled(tt)
	if err := tt.Click(T("Close Similar Songs")); err != nil || a.npDrawer.Peek() != 0 {
		t.Fatalf("close button was pushed out: %v", err)
	}
}

// 展开右栏后前面的长句会换行，暂停时也要按新行高对齐当前句，不等下一句才纠正。
func TestLyricsStayAlignedAcrossDrawers(t *testing.T) {
	a := resizableApp(t)
	a.pl.Cue([]music.Track{song("1", "歌曲")})
	lines := make([]lyrics.Line, 12)
	for i := range lines {
		at := time.Duration(i) * 5 * time.Second
		lines[i] = lyrics.Line{At: at, End: at + 5*time.Second, Text: fmt.Sprintf("第%d行歌词很长需要随着可用宽度自动换行", i)}
	}
	lines[6].Text = "当前一句"
	a.pl.SetLyrics(lines)
	a.pl.Seek(31 * time.Second)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	if err := tt.Click("Open Now Playing"); err != nil {
		t.Fatal(err)
	}
	currentY := func() float32 {
		r, ok := tt.Find(lines[6].Text)
		if !ok {
			t.Fatalf("current lyric not visible: drawer=%d, at=%d, pos=%v, offset=%v", a.npDrawer.Peek(), a.lyricAt, a.pl.Position(), a.lyricScroll.Y())
		}
		return r.Y + r.H/2
	}
	settled(tt)
	start := currentY()
	if pane, ok := tt.Find("Lyrics"); !ok || start < pane.Y || start > pane.Y+pane.H {
		t.Fatalf("current line at %.1f outside pane after opening: %+v", start, pane)
	}
	for _, button := range []string{"Queue", "Comments", "Close Comments"} {
		if err := clickNPMore(tt, button); err != nil {
			t.Fatal(err)
		}
		if got := currentY(); abs32(got-start) > 2 {
			t.Errorf("%s moved current lyric on first frame from %.1f to %.1f", button, start, got)
		}
		settled(tt)
		if got := currentY(); abs32(got-start) > 2 {
			t.Errorf("%s left current lyric at %.1f, want %.1f", button, got, start)
		}
		if button == "Queue" {
			// 等开栏动画彻底停止，再拖宽右栏让前面的歌词重新换行。
			for range 6 {
				tt.Frame()
			}
			prev := find(t, tt, lines[5].Text)
			dragHandle(t, tt, T("Resize now playing panel"), -100)
			if find(t, tt, lines[5].Text).H <= prev.H {
				t.Fatal("drag did not wrap the previous line")
			}
			if got := currentY(); abs32(got-start) > 2 {
				t.Errorf("resizing the queue moved the current lyric from %.1f to %.1f", start, got)
			}
		}
		if button != "Close Comments" {
			edge := find(t, tt, T("Resize now playing panel"))
			if got := find(t, tt, lines[6].Text).Center().X; abs32(got-edge.Center().X/2) > 1 {
				t.Errorf("%s: current line at %.1f, panel starts at %.1f", button, got, edge.Center().X)
			}
		}
	}
	// 用户暂停后主动翻词，展开右栏不应抢回当前句。
	r, ok := tt.Find("Lyrics")
	if !ok {
		t.Fatal("missing lyrics pane")
	}
	tt.Scroll(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, 100)
	settled(tt)
	before := a.lyricScroll.Y()
	clickPlaying(t, tt, "Queue")
	settled(tt)
	if !a.lyricReading.Peek() || abs32(a.lyricScroll.Y()-before) > 2 {
		t.Fatalf("queue interrupted manual reading: offset %.1f -> %.1f", before, a.lyricScroll.Y())
	}
	dragHandle(t, tt, T("Resize now playing panel"), 20)
	if !a.lyricReading.Peek() || abs32(a.lyricScroll.Y()-before) > 2 {
		t.Fatalf("resizing interrupted manual reading: offset %.1f -> %.1f", before, a.lyricScroll.Y())
	}
	clickPlaying(t, tt, "Back to Current Line")
	if got := currentY(); abs32(got-start) > 2 {
		t.Fatalf("return from manual reading placed the line at %.1f, want %.1f", got, start)
	}
}

// 从待播栏切进沉浸墙，拖动后选择可见卡片，再切回待播检查当前曲目。
func TestUpNextModesRoundTrip(t *testing.T) {
	a := newTestApp()
	var tracks []music.Track
	for i := range 40 {
		tracks = append(tracks, song(fmt.Sprint(i+1), fmt.Sprintf("歌%03d", i)))
	}
	a.pl.Cue(tracks)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	clickPlaying(t, tt, "Queue")
	clickPlaying(t, tt, "Open Cover Wall")
	clickPlaying(t, tt, "Immersive Wall")
	drag(tt, wallRectInView(t, a, 1), -200, 200*time.Millisecond)
	idx := wallSongOnScreen(t, a, 1, false)
	tt.ClickAt(wallRectInView(t, a, idx).Center())
	settled(tt)
	if a.wallState.expID != a.pl.QueueEntryID(idx) {
		t.Fatal("the wrong preview opened after dragging")
	}
	clickPlaying(t, tt, "Play")
	clickPlaying(t, tt, "Queue")
	if a.npDrawer.Peek() != paneQueue || a.pl.Current().ID != tracks[idx].ID || len(a.pl.Queue()) != len(tracks) {
		t.Fatal("leaving the wall changed the queue or current song")
	}
}

// 打开和合上右栏时封面列都要经过中间大小，而不是在一帧内消失或出现。
func TestDrawerFadesTheCoverOut(t *testing.T) {
	a, tt, _ := playingApp()
	// 普通播放页展开右栏后，待播与评论占用原来唱片的位置。
	tt.Resize(1000, 700)
	a.nowPlaying.Set(true)
	settled(tt)
	before, ok := tt.Find("Album Cover")
	if !ok {
		t.Fatal("no cover before the drawer opens")
	}
	// 只追踪大封面过渡，不把右栏中的小图当作原来的唱片。
	inPlace := func(r ui.Rect) bool { return r.X <= before.X+before.W }
	// 一帧一帧往前走，看封面有没有停在中间大小的那一帧。
	inBetween := func() bool {
		for i := 0; i < 8; i++ {
			tt.Advance(20 * time.Millisecond)
			tt.Frame()
			if r, ok := tt.Find("Album Cover"); ok && inPlace(r) && r.W < before.W-8 && r.W > before.W/4 {
				return true
			}
		}
		return false
	}
	a.setNowPlayingDrawer(paneQueue)
	tt.Frame()
	if !inBetween() {
		t.Fatal("the cover went from full size to gone without an in-between frame")
	}
	tt.Advance(time.Second)
	tt.Frame()
	if r, ok := tt.Find("Album Cover"); ok && inPlace(r) && r.W > before.W/2 {
		t.Fatalf("the cover is still there with the drawer open: %+v", r)
	}
	a.setNowPlayingDrawer(0)
	tt.Frame()
	if !inBetween() {
		t.Fatal("the cover came back at full size without an in-between frame")
	}
	tt.Advance(time.Second)
	tt.Frame()
	if r, ok := tt.Find("Album Cover"); !ok || !inPlace(r) || r.W < before.W-2 || r.W > before.W+2 {
		t.Fatalf("the cover did not come back to its size: %+v, was %+v", r, before)
	}
}

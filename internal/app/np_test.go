package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// Now Playing closes as one layer, covering the page and the sidebar alike on
// its way out, and is gone once it has.
func TestNowPlayingClosesAsOneLayer(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "宝船", "DOUDOU")})
	a.pl.SetLyrics(nil)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetDark(false)
	a.nowPlaying.Set(true)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("Up Next") {
		t.Fatal("now playing did not open")
	}
	// Mid-way out, it still covers the page and the sidebar alike.
	a.nowPlaying.Set(false)
	tt.Advance(44 * time.Millisecond)
	img := tt.Image()
	sx, sy := img.Bounds().Dx(), img.Bounds().Dy()
	dark := func(x, y float32) bool {
		r, g, b, _ := img.At(int(x*float32(sx)/1200), int(y*float32(sy)/800)).RGBA()
		return (r+g+b)/3 < 0x9000
	}
	if !dark(900, 400) || !dark(100, 400) {
		t.Errorf("page %v, sidebar %v: the closing layer should cover both", dark(900, 400), dark(100, 400))
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	if tt.HasText("Up Next") {
		t.Error("now playing still shows after closing")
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
	// The tracks before it are still listed, as they were.
	for _, s := range []string{"歌01", "歌04", "歌06", "歌09"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q in %q", s, tt.Texts())
		}
	}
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
			if a.npPane.Get() != c.panes[i] {
				t.Errorf("%s: ⌘%d chose pane %d, want %d", c.track.Name, n, a.npPane.Get(), c.panes[i])
			}
		}
	}
}

// 悬停待播清单页签浮出二级菜单：选墙模式切到墙，选列表模式切回；
// 指针不在页签上时菜单不出现。
func TestUpNextTabMenuSwitchesModes(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "一")})
	a.pl.SetLyrics(nil)
	a.nowPlaying = true
	tt := ui.NewTester(a.view, 1200, 800)
	settle := func() {
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	settle()

	tab, ok := tt.Find("Up Next")
	if !ok {
		t.Fatal("no Up Next tab")
	}
	if tt.HasText(T("Wall mode")) {
		t.Fatal("the menu showed without the pointer on the tab")
	}
	tt.Move(tab.X+tab.W/2, tab.Y+tab.H/2)
	settle()
	if _, ok := tt.Find(T("Wall mode")); !ok {
		t.Fatalf("hovering Up Next showed no menu: %q", tt.Texts())
	}
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, "np-modes.png", tt.Image())
	}
	if err := tt.Click(T("Wall mode")); err != nil {
		t.Fatal(err)
	}
	settle()
	if a.npPane != paneWall {
		t.Fatalf("Wall mode chose pane %d, want the wall", a.npPane)
	}
	// 墙模式没有自己的页签，待播清单仍停在原位。
	if r, _ := tt.Find("Up Next"); r.X != tab.X || r.Y != tab.Y {
		t.Errorf("the Up Next tab moved to %v,%v, was at %v,%v", r.X, r.Y, tab.X, tab.Y)
	}
	if err := tt.Click(T("List mode")); err != nil {
		t.Fatal(err)
	}
	settle()
	if a.npPane != paneQueue {
		t.Fatalf("List mode chose pane %d, want the list", a.npPane)
	}
}

// 选过墙模式后，下次点待播清单页签直接进墙；选回列表也记住，写进设置。
func TestUpNextModeIsRemembered(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.pl.Cue([]music.Track{song("1", "一")})
	a.pl.SetLyrics(nil)
	a.nowPlaying = true
	tt := ui.NewTester(a.view, 1200, 800)
	settle := func() {
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	settle()

	tab, ok := tt.Find("Up Next")
	if !ok {
		t.Fatal("no Up Next tab")
	}
	open := func() {
		tt.Move(tab.X+tab.W/2, tab.Y+tab.H/2)
		settle()
	}
	choose := func(label string) {
		t.Helper()
		open()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle()
	}
	leaveAndReturn := func() {
		t.Helper()
		if err := tt.Click(T("Lyrics")); err != nil {
			t.Fatal(err)
		}
		settle()
		if err := tt.Click("Up Next"); err != nil {
			t.Fatal(err)
		}
		settle()
	}

	choose(T("Wall mode"))
	if !a.settings.WallMode {
		t.Fatal("choosing the wall was not remembered")
	}
	leaveAndReturn()
	if a.npPane != paneWall {
		t.Fatalf("Up Next opened pane %d, want the wall", a.npPane)
	}
	b, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	var got settings
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !got.WallMode {
		t.Error("the wall mode was not written to the settings")
	}

	choose(T("List mode"))
	if a.settings.WallMode {
		t.Fatal("choosing the list did not clear the memory")
	}
	leaveAndReturn()
	if a.npPane != paneQueue {
		t.Fatalf("Up Next opened pane %d, want the list", a.npPane)
	}
}

// Now Playing's tabs stay where they are going from one pane to another,
// and as the comments' count changes: the lyrics, the queue and the
// comments had them over the pane, and the stage and the wall at the top
// on the right, where a longer count pushed the others along.
func TestNowPlayingTabsStayPut(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "一")})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	settle := func() {
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	settle()
	first, ok := tt.Find("Lyrics")
	if !ok {
		t.Fatal("no Lyrics tab")
	}
	for _, tab := range []string{"Stage", "Up Next", "Lyrics"} {
		tt.Click(tab)
		settle()
		if a.npPane.Get() == paneLyrics && tab != "Lyrics" {
			t.Fatalf("%s was not chosen", tab)
		}
		if r, _ := tt.Find("Lyrics"); r.X != first.X || r.Y != first.Y {
			t.Errorf("on %s the Lyrics tab is at %v,%v, was at %v,%v", tab, r.X, r.Y, first.X, first.Y)
		}
	}
	for _, pane := range []int{paneStage, paneLyrics} {
		a.npPane.Set(pane)
		a.comments.loaded, a.comments.total = true, 0
		bump(a.comments.rev)
		settle()
		a.comments.total = 12345678
		bump(a.comments.rev)
		settle()
		if r, _ := tt.Find("Lyrics"); r.X != first.X || r.Y != first.Y {
			t.Errorf("in pane %d, with the count, the Lyrics tab is at %v,%v, was at %v,%v", pane, r.X, r.Y, first.X, first.Y)
		}
	}
}

// pullNowPlaying opens Now Playing on the queue and pulls it down from the
// gap between the cover and the queue, by dy over steps moves 16 ms apart,
// and lets go after rest: the pointer still for that long, it throws
// nothing.
func pullNowPlaying(t *testing.T, dy float32, steps int, rest time.Duration) (*app, *ui.Tester) {
	t.Helper()
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "宝船", "DOUDOU")})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	x, y := float32(450), float32(300)
	tt.Press(ui.Point{X: x, Y: y}, 0)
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

// The bar's cover shows in every frame as Now Playing shrinks back into
// it: in the frame its cover got there, Now Playing was gone and the bar
// still hid its own, which blinked.
func TestClosingCoverLandsWithoutABlink(t *testing.T) {
	a := newTestApp()
	a.settings.GrowFromCover = true
	a.pl.Cue(framesTracks(a))
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Advance(time.Second)
	a.nowPlaying.Set(false)
	tt.Frame()
	// A millisecond at a time, to look at every frame.
	for i := range 1500 {
		tt.Advance(time.Millisecond)
		if a.npT.Get() > 0.05 {
			continue // not near the bar yet
		}
		img := tt.Image()
		sc := float32(img.Bounds().Dx()) / 1180
		at := a.npFromRect(1180, 780)
		// The cover is colored, where the bar is gray, light or dark.
		r, g, b, _ := img.At(int((at.X+at.W/2)*sc), int((at.Y+at.H/2)*sc)).RGBA()
		if max(r, g, b)-min(r, g, b) < 0x2000 {
			t.Fatalf("at %d ms: no cover where the bar's is", i)
		}
	}
}

// Now Playing slides up from below the window as it opens, as it is,
// rather than fading in, unless it grows out of the bar's cover, which
// leaves the top of the window alone at first.
func TestNowPlayingSlidesUpUnlessItGrows(t *testing.T) {
	// opening is the window's top right and bottom right corners, before and
	// a little way into opening, and how far below its place the queue's
	// title is then.
	opening := func(grow bool) (before, during [2][3]uint32, below float32) {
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
			for i, y := range []float32{60, 780} {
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
		rest, ok := tt.Find("Up Next")
		if !ok {
			t.Fatal("now playing did not open")
		}
		return before, during, mid.Y - rest.Y
	}
	if before, during, _ := opening(true); before[0] != during[0] {
		t.Fatalf("growing, the top right changed at once: %v to %v", before[0], during[0])
	}
	before, during, below := opening(false)
	// Its backdrop is dark, where the bar under it is light: half faded
	// in, it would be between the two.
	light := func(px [3]uint32) uint32 { return (px[0] + px[1] + px[2]) / 3 }
	if light(during[1]) > light(before[1])/2 {
		t.Errorf("sliding, the bottom right went from %v to only %v: not covered, or not yet all there", before[1], during[1])
	}
	if below < 100 {
		t.Errorf("sliding, the queue was only %v below its place", below)
	}
}

// In a window taller than wide, the lyrics start under the tabs, the line
// sung a third of the way down: they started level with the cover, which
// sits ever lower in the middle of its column as the window grows taller,
// leaving the top of the window empty and the lines before cut off.
func TestLyricsFillATallWindow(t *testing.T) {
	var lines []lyrics.Line
	for i := range 30 {
		at := time.Duration(i) * 5 * time.Second
		lines = append(lines, lyrics.Line{At: at, End: at + 5*time.Second, Text: fmt.Sprintf("第%02d句", i)})
	}
	for _, size := range [][2]int{{1200, 800}, {750, 1330}, {600, 1400}} {
		a := newTestApp()
		a.pl.Cue([]music.Track{song("1", "改变", "与非门")})
		a.pl.SetLyrics(lines)
		a.pl.Hold(77 * time.Second) // 第15句
		a.nowPlaying.Set(true)
		w, h := size[0], size[1]
		tt := ui.NewTester(a.view, float32(w), float32(h))
		settled(tt)
		settled(tt)
		tab, ok := tt.Find("Lyrics")
		if !ok {
			t.Fatal("no Lyrics tab")
		}
		lit, ok := tt.Find("第15句")
		if !ok {
			t.Fatalf("%dx%d: the line sung isn't shown", w, h)
		}
		cover, _ := tt.Find("Album Cover")
		// The pane starts level with the cover where the cover fills its
		// column's height, and right under the tabs where it can't.
		top := max(cover.Y, tab.Y+tab.H+8)
		if h > w {
			top = tab.Y + tab.H + 8
		}
		if want := top + (float32(h)-top)*0.3; lit.Y > want+60 {
			t.Errorf("%dx%d: the line sung is at %v, want about %v, a third of the way down the lyrics", w, h, lit.Y, want)
		}
	}
}

// 合并后墙模式不回退：从菜单切墙，拖动并点一首，再切回列表，队列还在。
func TestUpNextModesRoundTrip(t *testing.T) {
	a := newTestApp()
	var tracks []music.Track
	for i := range 40 {
		tracks = append(tracks, song(fmt.Sprint(i+1), fmt.Sprintf("歌%03d", i)))
	}
	a.pl.Cue(tracks)
	a.pl.SetLyrics(nil)
	a.nowPlaying = true
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	tab, ok := tt.Find("Up Next")
	if !ok {
		t.Fatal("no Up Next tab")
	}
	open := func() {
		tt.Move(tab.X+tab.W/2, tab.Y+tab.H/2)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
	}
	open()
	if err := tt.Click(T("Wall mode")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.npPane != paneWall {
		t.Fatalf("the menu chose pane %d, want the wall", a.npPane)
	}
	// 拖一下再把一张封面展开，点卡里的播放才切歌。
	r := wallRectInView(t, a, 1)
	drag(tt, r, -200, 200*time.Millisecond)
	tt.Frame()
	next := wallRectInView(t, a, 2)
	tt.ClickAt(next.X+next.W/2, next.Y+next.H/2)
	tt.Frame()
	if a.wallState.expID != a.pl.QueueEntryID(2) {
		t.Fatalf("clicking song 3 opened another card")
	}
	if err := tt.Click(T("Play")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.pl.Current().Name; got != "歌002" {
		t.Errorf("playing %s, want 歌002", got)
	}
	// 切回列表，队列还在。
	open()
	if err := tt.Click(T("List mode")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.npPane != paneQueue {
		t.Fatalf("List mode chose pane %d, want the list", a.npPane)
	}
	if !tt.HasText("歌002") {
		t.Error("the list lost the queue")
	}
}

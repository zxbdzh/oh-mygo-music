package app

import (
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// playingMarkPage 把 tracks 放进一个歌单页，行首标记就在这些行里。
func playingMarkPage(a *app, tracks []music.Track) {
	for i := range tracks {
		tracks[i].Source = "fake"
	}
	a.playlists["10"] = &music.Playlist{ID: "10", Name: "列表", Tracks: tracks}
	a.route = route{page: pagePlaylist, src: "fake", id: "10"}
}

// 播放中的行首是三根跟着音乐动的音柱：指针移上去才变成暂停键，点它暂停后定格成三根短柱，
// 再移上去才是继续键；指针不在时，列表里没有第二个可点的控件。
func TestPlayingRowPauseButtonOnlyUnderPointer(t *testing.T) {
	a := newTestApp()
	tracks := []music.Track{song("1", "甲", "乙"), song("2", "丙", "丁")}
	playingMarkPage(a, tracks)
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	out.Play()
	defer out.Close()
	a.pl.Cue(tracks)
	a.pl.Attach(out)

	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	row, ok := tt.Find("甲")
	if !ok {
		t.Fatal("no row for the track playing")
	}
	pause, resume := Tf("Pause: %s", "甲"), Tf("Resume: %s", "甲")
	// 底栏也有同名的暂停键，这里只看落在这一行里的那个。
	inRow := func(name string) (ui.Rect, bool) {
		for _, n := range tt.AccessAll() {
			b := n.Bounds
			if n.Name == name && b.X >= row.X && b.X+b.W <= row.X+row.W && b.Y >= row.Y && b.Y+b.H <= row.Y+row.H {
				return b, true
			}
		}
		return ui.Rect{}, false
	}
	if _, ok := inRow(pause); ok {
		t.Fatal("the pause button shows before the pointer is on the bars")
	}
	findLead := func() (ui.Point, ui.Rect, bool) {
		for dx := float32(8); dx <= 56; dx += 6 {
			at := ui.Point{X: row.X + dx, Y: row.Y + row.H/2}
			tt.MoveTo(at)
			settled(tt)
			if btn, ok := inRow(pause); ok {
				return at, btn, true
			}
		}
		return ui.Point{}, ui.Rect{}, false
	}
	lead, btn, ok := findLead()
	if !ok {
		t.Fatalf("no pause button in the row under the pointer: %q", tt.Texts())
	}
	tt.ClickAt(btn.Center())
	settled(tt)
	if a.pl.Playing() || a.pl.Current().ID != "1" {
		t.Fatalf("the pause button did not pause this track: playing=%v, current=%q", a.pl.Playing(), a.pl.Current().ID)
	}

	tt.MoveTo(ui.Point{X: 0, Y: 0})
	settled(tt)
	if _, ok := inRow(pause); ok {
		t.Fatal("the pause button stayed after the pointer left")
	}
	if _, ok := inRow(resume); ok {
		t.Fatal("the resume button shows without the pointer")
	}

	tt.MoveTo(lead)
	settled(tt)
	rb, ok := inRow(resume)
	if !ok {
		t.Fatal("no resume button in the row under the pointer")
	}
	tt.ClickAt(rb.Center())
	settled(tt)
	if !a.pl.Playing() {
		t.Fatal("the resume button did not resume")
	}
}

// 点歌后行立刻亮起但先不转圈，等满 200ms 还没开播才转；换歌后重新计时。
func TestRowSpinsOnlyAfterWaiting(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	usePostedPlayer(a)
	release := make(chan struct{})
	defer close(release)
	fake(a).stream = func(_, _ string) (*music.Stream, error) {
		<-release
		return nil, music.ErrUnavailable
	}
	tracks := []music.Track{song("1", "甲", "乙"), song("2", "丙", "丁")}
	playingMarkPage(a, tracks)
	a.pl.PlayQueue(tracks, 0)
	until(t, ch, func() bool { return a.ps.loading.Get() })

	tt := ui.NewTester(a.view, 1180, 780)
	spinning := func(name string) bool {
		row, ok := tt.Find(name)
		if !ok {
			return false
		}
		box, ok := tt.Find(T("Loading"))
		return ok && box.X >= row.X && box.X+box.W <= row.X+40 && box.Y >= row.Y && box.Y+box.H <= row.Y+row.H
	}
	tt.Frame()
	if spinning("甲") {
		t.Fatal("the row spun before it had waited")
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !spinning("甲") {
		t.Fatalf("the row did not spin after waiting: %q", tt.Texts())
	}

	a.pl.Next()
	until(t, ch, func() bool { return a.ps.track.Get().ID == "2" && a.ps.loading.Get() })
	tt.Frame()
	if spinning("丙") {
		t.Fatal("the next row spun before it had waited")
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !spinning("丙") {
		t.Fatalf("the next row did not spin after waiting: %q", tt.Texts())
	}
}

// 播放失败的行留在原处说明原因，点它原地重试这一首，不会跳到下一首，也不会冒出暂停键。
func TestFailedRowRetriesInPlace(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	usePostedPlayer(a)
	var requests atomic.Int32
	fake(a).stream = func(_, _ string) (*music.Stream, error) {
		requests.Add(1)
		return nil, music.ErrUnavailable
	}
	tracks := []music.Track{song("1", "甲", "乙")}
	playingMarkPage(a, tracks)
	a.pl.PlayQueue(tracks, 0)
	until(t, ch, func() bool { return a.pl.Err() != "" })
	first := a.pl.Feedback().Attempt

	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	failed := Tf("Playback failed: %s", "甲")
	if _, ok := tt.Find(failed); !ok {
		t.Fatalf("the failed row is not marked: %q", tt.Texts())
	}
	if _, ok := tt.Find(Tf("Pause: %s", "甲")); ok {
		t.Fatal("a failed row offers to pause")
	}
	if err := tt.Click(failed); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return a.pl.Feedback().Attempt != first && a.pl.Err() != "" })
	if requests.Load() != 2 || a.pl.Current().ID != "1" {
		t.Fatalf("retry asked %d times and moved to %q, want 2 and the same track", requests.Load(), a.pl.Current().ID)
	}
	settled(tt)
	if _, ok := tt.Find(failed); !ok {
		t.Fatal("the row lost its mark after the retry failed too")
	}
}

// 待播清单里只有正在播的那一条带标记：指针移到它上面才出现暂停键，点它只暂停、不跳条；
// 同一首排两次时，另一条没有标记。
func TestQueueMarksOnlyTheEntryPlaying(t *testing.T) {
	a := newTestApp()
	tracks := []music.Track{song("1", "甲", "乙"), song("2", "丙", "丁"), song("3", "甲", "乙")}
	for i := range tracks {
		tracks[i].Source = "fake"
	}
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	out.Play()
	defer out.Close()
	a.pl.Cue(tracks)
	a.pl.Attach(out)

	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	if err := tt.Click("Queue"); err != nil {
		t.Fatal(err)
	}
	settled(tt)

	// 每行右端是移除键，按它从上到下分出两行同名歌曲。
	var rows []ui.Rect
	for _, n := range tt.AccessAll() {
		if n.Name == Tf("Remove from Queue: %s", "甲") {
			rows = append(rows, n.Bounds)
		}
	}
	if len(rows) != 2 {
		t.Fatalf("want two rows of the same song, got %d: %q", len(rows), tt.Texts())
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Y < rows[j].Y })

	// 在一行的右上角来回找暂停键。
	pause := Tf("Pause: %s", "甲")
	findPause := func(row ui.Rect) bool {
		for _, dy := range []float32{-12, -6, 0} {
			for x := row.X - 2; x > row.X-70; x -= 6 {
				tt.MoveTo(ui.Point{X: x, Y: row.Y + row.H/2 + dy})
				settled(tt)
				if _, ok := tt.Find(pause); ok {
					return true
				}
			}
		}
		return false
	}
	if !findPause(rows[0]) {
		t.Fatalf("the entry playing has no pause button under the pointer: %q", tt.Texts())
	}
	if err := tt.Click(pause); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.pl.Playing() || a.pl.Current().ID != "1" || len(a.pl.Queue()) != 3 {
		t.Fatalf("the pause button did not just pause: playing=%v current=%q queue=%d", a.pl.Playing(), a.pl.Current().ID, len(a.pl.Queue()))
	}
	if findPause(rows[1]) {
		t.Fatal("the other entry of the same song is marked too")
	}
}

// 每日推荐的播放键等满 200ms 才转圈，之前不显示任何等待图形。
func TestDailyButtonSpinsOnlyAfterWaiting(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	usePostedPlayer(a)
	release := make(chan struct{})
	defer close(release)
	fake(a).stream = func(_, _ string) (*music.Stream, error) {
		<-release
		return nil, music.ErrUnavailable
	}
	a.home = &music.Browse{Sections: []music.Section{{Title: "For You", Tracks: sourced(song("1", "一", "甲"), song("2", "二", "乙"))}}}

	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click("Play"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return a.ps.loading.Get() })
	tt.MoveTo(ui.Point{X: 0, Y: 0})
	tt.Frame()
	spinning := func() bool {
		var btn ui.Rect
		for _, name := range []string{T("Playing"), T("Resume"), T("Pause")} {
			if r, ok := tt.Find(name); ok {
				btn = r
				break
			}
		}
		box, ok := tt.Find(T("Loading"))
		return ok && btn.W > 0 && box.X >= btn.X && box.X+box.W <= btn.X+btn.W && box.Y >= btn.Y && box.Y+box.H <= btn.Y+btn.H
	}
	if spinning() {
		t.Fatal("the daily button spun before it had waited")
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !spinning() {
		t.Fatalf("the daily button did not spin after waiting: %q", tt.Texts())
	}
}

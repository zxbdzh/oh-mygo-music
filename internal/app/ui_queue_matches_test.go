package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 队列位置以实际播放顺序为准，输入去重且同号异源、不可用曲目不计入。
func TestFocusQueuedPositions(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	other := tracks[0]
	other.Source = "other"
	a.pl.Cue([]music.Track{tracks[0], other, tracks[1], tracks[0], tracks[2]})
	candidate := tracks[0]
	candidate.Source = ""
	if got := a.queuedMatches(a.id, []music.Track{candidate}); got != Tf("Queue entries: %d · Positions: %s", 2, "1, 4") {
		t.Fatalf("wrong single-source positions: %s", got)
	}
	unavailable := tracks[2]
	unavailable.Unavailable = true
	batch := []music.Track{candidate, candidate, tracks[1], unavailable}
	if got := a.queuedMatches(a.id, batch); got != Tf("In queue: %d songs · %d entries · Positions: %s", 2, 3, "1, 3, 4") {
		t.Fatalf("wrong unique songs or entries: %s", got)
	}
	if got := a.queuedMatches(a.id, []music.Track{tracks[4]}); got != "" {
		t.Fatal("reported a duplicate for a new song")
	}
	a.pl.PlayNext(tracks[1])
	if got := a.queuedMatches(a.id, []music.Track{tracks[1]}); got != Tf("Queue entries: %d · Positions: %s", 2, "2, 4") {
		t.Fatalf("insertion not reflected: %s", got)
	}
}

// 菜单悬停不消费位置；插队后提示原位更新，点击仍允许有意重复添加。
func TestFocusEnqueueHover(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	a.pl.Cue([]music.Track{tracks[0], tracks[1], tracks[0], tracks[2]})
	a.route = route{page: pageHome, src: a.id}
	tt := ui.NewTester(a.view, 1180, 760)
	settled(tt)
	clickShortcut(t, tt, T("Song actions"))
	settled(tt)
	button := barButtonBounds(t, tt, T("Add to Queue"))
	text := captureHint(t, tt, button.Center(), "duplicate-add")
	if !strings.Contains(text, "1, 3") || len(a.pl.Queue()) != 4 {
		t.Fatalf("missing duplicate or changed queue: %s", text)
	}
	a.pl.PlayNext(tracks[4])
	settled(tt)
	if !tt.HasText("1, 4") || len(a.pl.Queue()) != 5 {
		t.Fatal("hover kept stale positions after insertion")
	}
	saveHoverFrame(t, tt, "duplicate-shift")
	tt.ClickAt(button.Center())
	settled(tt)
	order, at := a.pl.PlayOrder()
	if len(order) != 6 || at != 0 || a.pl.Queue()[order[5]].ID != tracks[0].ID {
		t.Fatalf("intentional repeat was blocked: %v", order)
	}
}

// 打乱后的多选提示用展示位置，不按底层切片的顺序猜测，也不重新抽签。
func TestFocusBatchQueue(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	a.pl.ToggleShuffle()
	order, _ := a.pl.PlayOrder()
	before := slices.Clone(order)
	want := []music.Track{a.pl.Queue()[order[1]], a.pl.Queue()[order[3]]}
	a.enterTrackSelect()
	a.setTracksSelected(want, true)
	tt := ui.NewTester(a.view, 1240, 800)
	settled(tt)
	point := barButtonBounds(t, tt, T("Play Next")).Center()
	text := captureHint(t, tt, point, "duplicate-batch")
	after, _ := a.pl.PlayOrder()
	if !strings.Contains(text, Tf("In queue: %d songs · %d entries · Positions: %s", 2, 2, "2, 4")) || !slices.Equal(after, before) || len(a.selectedTracks(tracks)) != 2 {
		t.Fatalf("wrong shuffled positions or changed selection: %s", text)
	}
}

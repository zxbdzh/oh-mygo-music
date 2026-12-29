package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/player"
)

// 歌词与收藏只偏移一次；账号、音源和实际录音都相同才显示，短换气不画间奏。
func TestFocusMarksIdentity(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	tr := tracks[0]
	tr.PlaybackID = "live"
	a.settings.LyricsOffsetMs = 500
	one := &savedLyric{Track: tr, Listener: a.listener(), At: 8 * time.Second, Text: "A"}
	b, c, d := *one, *one, *one
	b.Listener, c.Track.Source, d.Track.PlaybackID = "someone-else", "elsewhere", "studio"
	a.book.items = []*savedLyric{one, &b, &c, &d}
	lines := []lyrics.Line{
		{At: time.Second, End: 4 * time.Second, Text: "Intro"},
		{At: 8 * time.Second, End: 11 * time.Second, Text: "A"},
		{At: 20 * time.Second, End: 22 * time.Second, Text: "B"},
	}
	m := a.timelineMarks(&tr, lines, tr.Length())
	if len(m.saved) != 1 || m.saved[0] != 8500*time.Millisecond || len(m.gaps) != 1 || m.gaps[0].From != 12500*time.Millisecond || m.gaps[0].To != 20500*time.Millisecond {
		t.Fatalf("wrong marks: %+v", m)
	}
	loop := player.LineLoop{Start: 8 * time.Second, End: 9 * time.Second, Lines: 1}
	if m.label(loop.Start, loop) != T("Looping one line") || m.label(loop.End, loop) != T("Saved") || m.label(m.gaps[0].To, loop) != "" {
		t.Fatal("loop end or next line carried a stale label")
	}
	a.settings.LyricsOffsetMs = -500
	if moved := a.timelineMarks(&tr, lines, tr.Length()); moved.saved[0] != 7500*time.Millisecond {
		t.Fatal("early lyric offset moved the marker the wrong way")
	}
}

// 指针查看间奏和收藏不会跳播，按下拖动也不吸附到标记，只有松开才提交目标位置。
func TestFocusScrubMarks(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	tr := tracks[0]
	a.pl.SetLyrics([]lyrics.Line{
		{At: 10 * time.Second, End: 36 * time.Second, Text: "站台的灯"},
		{At: 67 * time.Second, End: 95 * time.Second, Text: "沿着海岸向北"},
		{At: 99 * time.Second, End: 121 * time.Second, Text: "下一个清晨"},
		{At: 148 * time.Second, End: 169 * time.Second, Text: "再见"},
	})
	a.book.items = []*savedLyric{{Track: tr, Listener: a.listener(), At: 67 * time.Second, Text: "沿着海岸向北"}, {Track: tr, Listener: a.listener(), At: 148 * time.Second, Text: "再见"}}
	tt := ui.NewTester(a.view, 1180, 760)
	tt.SetDark(true)
	settled(tt)
	bar := find(t, tt, T("Progress"))
	at := func(sec float32) ui.Point { return ui.Point{X: bar.X + sec/180*bar.W, Y: bar.Center().Y} }
	for name, sec := range map[string]float32{"gap-marker": 52, "saved-marker": 67} {
		tt.MoveTo(at(sec))
		settled(tt)
		saveHoverFrame(t, tt, name)
		if a.pl.Position() != 30*time.Second || !a.barScrub.dwelled.Peek() {
			t.Fatal("hover changed position or failed to preview")
		}
	}
	tt.PressButton(at(67), 0, 1)
	tt.MoveTo(at(77))
	if a.pl.Position() != 30*time.Second {
		t.Fatal("marker caused early seek")
	}
	tt.ReleaseButton(at(77), 0)
	if pos := a.pl.Position(); pos < 76*time.Second || pos > 78*time.Second {
		t.Fatalf("unexpected landing: %s", pos)
	}
	loop := player.LineLoop{Start: 67 * time.Second, End: 95 * time.Second, Lines: 1}
	if !a.pl.LoopLines(loop) {
		t.Fatal("loop not started")
	}
	tt.MoveTo(at(82))
	settled(tt)
	saveHoverFrame(t, tt, "loop-marker")
	if a.pl.LineLoop() != loop || a.pl.Position() != loop.Start {
		t.Fatal("preview disturbed active loop")
	}
}

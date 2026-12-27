package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 反向选区也按歌词时间循环，偏移只换算一次；退出不修改整曲循环设置。
func TestLineLoopMenu(t *testing.T) {
	a := newTestApp()
	tr := song("one", "Test song")
	tr.Source = "fake"
	tr.Duration = 12000
	a.settings.LyricsOffsetMs = 250
	a.pl.Cue([]music.Track{tr})
	a.pl.SetLyrics(lyrics.Build("[00:01.00]First line\n[00:06.00]Second line\n[00:10.00]Third line", ""))
	a.pl.Hold(7 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	menu := func(line, action string) {
		t.Helper()
		if err := tt.RightClick(line); err != nil {
			t.Fatal(err)
		}
		if err := chooseMenuItem(tt, action); err != nil {
			t.Fatal(err)
		}
		settled(tt)
	}
	repeat := a.pl.Repeat()
	menu("Second line", "Loop this line")
	if l := a.pl.LineLoop(); l.Start != 6250*time.Millisecond || l.End != 10250*time.Millisecond || l.Lines != 1 || a.pl.Position() != l.Start {
		t.Fatalf("one: %+v, pos=%v", l, a.pl.Position())
	}
	clickShare(t, tt, "Stop lyric loop")
	if a.pl.LineLoop().Lines != 0 || repeat != a.pl.Repeat() {
		t.Fatal("stop did not restore repeat")
	}
	menu("Second line", "Start loop here…")
	clickShare(t, tt, "First line")
	if l := a.pl.LineLoop(); l.Start != 1250*time.Millisecond || l.End != 10250*time.Millisecond || l.Lines != 2 {
		t.Fatalf("two: %+v", l)
	}
	a.pl.Seek(11 * time.Second)
	if a.pl.LineLoop().Lines != 0 {
		t.Fatal("seek kept loop")
	}
}

// 检查区间标记、播放栏上方的退出按钮与短窗口的间距。
func TestLineLoopFrame(t *testing.T) {
	dir := framesDir(t)
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(prev)
	a, tt, _, _ := quickSharePlayer(t)
	tt.Resize(880, 580)
	settled(tt)
	lines, _ := a.pl.Lyrics()
	a.loopStart.Set(&lines[0])
	a.finishLineLoop(1)
	settled(tt)
	saveFrame(t, dir, "loop.png", tt.Image())
	if err := tt.Hover(lines[1].Text); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	clickShare(t, tt, T("Lyric actions"))
	settled(tt)
	saveFrame(t, dir, "loop-menu.png", tt.Image())
}

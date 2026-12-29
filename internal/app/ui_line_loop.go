package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

func (a *app) lineLoopMenu(m *ui.Menu, tr *music.Track, index int) {
	lines, _ := a.pl.Lyrics()
	if index < 0 || index >= len(lines) || !sameTrack(tr, a.pl.Current()) || a.pl.Remote() || a.pl.Duration() <= 0 || !lines[index].AtSource {
		return
	}
	line := &lines[index]
	// 菜单可能跨过一次换歌或歌词替换，不能把旧索引应用到新歌词。
	valid := func() bool {
		current, _ := a.pl.Lyrics()
		return index < len(current) && &current[index] == line && sameTrack(tr, a.pl.Current())
	}
	m.Separator()
	m.Item(T("Loop this line")).Icon(menuIcon(iconRepeat1)).OnClick(func() {
		if valid() {
			a.loopStart.Set(line)
			a.finishLineLoop(index)
		}
	})
	if a.loopStart.Peek() != nil {
		m.Item(T("Loop through this line")).OnClick(func() {
			if valid() {
				a.finishLineLoop(index)
			}
		})
	} else {
		m.Item(T("Start loop here…")).Icon(menuIcon(iconRepeat)).OnClick(func() {
			if valid() {
				a.pl.StopLineLoop()
				a.loopStart.Set(line)
			}
		})
	}
	if a.pl.LineLoop().Lines > 0 || a.loopStart.Peek() != nil {
		m.Item(T("Stop lyric loop")).OnClick(a.stopLineLoop)
	}
}

func (a *app) finishLineLoop(i int) {
	lines, _ := a.pl.Lyrics()
	start := a.loopStart.Peek()
	a.loopStart.Set(nil)
	if start == nil || i < 0 || i >= len(lines) {
		return
	}
	for j := range lines {
		if &lines[j] != start {
			continue
		}
		lo, hi := min(i, j), max(i, j)
		offset := a.lyricOffset(a.pl.Current())
		end := lines[hi].End
		// 优先用真实尾音，普通 LRC 则唱到下一句开始。
		if !lines[hi].EndSource && hi+1 < len(lines) && lines[hi+1].At > lines[hi].At {
			end = lines[hi+1].At
		}
		loop := player.LineLoop{Start: max(0, lines[lo].At+offset), End: min(a.pl.Duration(), end+offset), Lines: hi - lo + 1}
		if !a.pl.LoopLines(loop) {
			a.say(T("This line has no usable time range"))
		}
		return
	}
}

func (a *app) stopLineLoop() { a.loopStart.Set(nil); a.pl.StopLineLoop() }

func (a *app) lineLoopControl(p palette) {
	ui.Dynamic(func() {
		loop := a.ps.lineLoop.Get()
		label := T("Choose the last line")
		if loop.Lines > 0 {
			label = Tf("Looping %d lines", loop.Lines)
			if loop.Lines == 1 {
				label = T("Looping one line")
			}
		} else if a.loopStart.Get() == nil {
			return
		}
		ui.OnCleanup(func() { a.barScrub.loopButton = ui.Element{} })
		ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(-31), s.Justify(s.Center)).PassThrough(true).Children(func() {
			pressGlass(ui.ButtonBase(), 15).Ref(&a.barScrub.loopButton).Label(T("Stop lyric loop")).Tooltip(T("Stop lyric loop")).Style(s.Background(p.text), s.TextColor(p.bg), s.Radius(15), s.Height(28), s.PaddingX(11), s.Gap(7), s.Align(s.Center)).OnClick(a.stopLineLoop).Children(func() {
				ui.Icon(iconRepeat).Style(s.Width(14), s.Height(14))
				ui.Text(label).Style(s.FontSize(12), s.FontWeight(600))
				ui.Icon(iconX).Style(s.Width(12), s.Height(12))
			})
		})
	})
}

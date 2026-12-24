package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

func lyricOffsetLabel(value int) string {
	if value < 0 {
		return Tf("Earlier by %d ms", -value)
	}
	if value > 0 {
		return Tf("Later by %d ms", value)
	}
	return T("No offset")
}

func (a *app) lyricTimingControls(track *music.Track, global, dark bool) {
	ui.DynamicOn(a.ps.lyricsRev.Get, func(int) {
		value := a.settings.LyricsOffsetMs
		key := a.lyricTimingKey(track)
		_, overridden := a.settings.SongLyricsOffsets[key]
		if !global {
			value = int(a.lyricOffset(track).Milliseconds())
		}
		btnStyle := []s.Attr{s.Height(30)}
		if dark {
			// 深色弹窗里的按钮不能沿用浅色主题的底，白字会读不清。
			btnStyle = append(btnStyle, s.Background(white.Alpha(0.14)), s.TextColor(white))
		}
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			for _, step := range []struct {
				label string
				delta int
			}{{"Earlier 100 ms", -100}, {"Later 100 ms", 100}} {
				disabled := !global && key == "" || step.delta < 0 && value <= -lyricOffsetLimit || step.delta > 0 && value >= lyricOffsetLimit
				actionButton(T(step.label)).Key(step.label).Style(btnStyle...).Disabled(disabled).OnClick(func() {
					a.setLyricOffset(track, value+step.delta, global, false)
				})
			}
			label, disabled := "Restore Default Timing", !overridden
			if global {
				label, disabled = "Reset Timing to Zero", value == 0
			}
			actionButton(T(label)).Key("reset").Style(btnStyle...).Disabled(disabled).OnClick(func() {
				a.setLyricOffset(track, 0, global, true)
			})
		})
	})
}

func (a *app) lyricTimingButton(track *music.Track, narrow bool) {
	hot := ui.NewSignal(false)
	button := a.npStageGlassControl(ui.ButtonBase().Key("lyric-timing").Style(s.Padding(0, 9), s.Align(s.Center)).FocusRing(false).
		Label(T("Lyric Timing")).Tooltip(T("Lyric Timing"))).OnHover(hot.Set)
	button.Children(func() {
		fg := func() s.Color { return a.npStageControlText(hot) }
		if narrow {
			ui.Icon(iconHistory).Style(s.Width(15), s.Height(15), s.TextColor(fg))
		} else {
			ui.Text(T("Lyric Timing")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(fg))
		}
	})
	open := ui.NewSignal(false)
	button.OnClick(func() { open.Set(!open.Peek()) })
	a.holdStageControls(open)
	a.lyricTimingPopover(track, button, open)
}

func (a *app) lyricTimingPopover(track *music.Track, button ui.Element, open *ui.Signal[bool]) {
	key := a.lyricTimingKey(track)
	pop := popoverColors(true)
	a.popover(button, open, func(panel ui.Element) {
		a.npDarkGlass(panel)
		panel.Key("lyric-timing-popover").Style(s.Margin(8, 0, 0, 0), s.Width(360), s.Padding(14), s.Gap(10), s.Radius(12),
			s.Background(pop.fill), s.BorderWidth(.5), s.BorderColor(pop.edge), s.TextColor(white))
		ui.Text(track.Name).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
		ui.DynamicOn(a.ps.lyricsRev.Get, func(int) {
			_, overridden := a.settings.SongLyricsOffsets[key]
			scope := T("Following default timing")
			if overridden {
				scope = T("Timing for this version")
			}
			ui.Textf("%s · %s", scope, lyricOffsetLabel(int(a.lyricOffset(track).Milliseconds()))).Style(s.FontSize(12), s.TextColor(white.Alpha(.7)))
			lines, _ := a.pl.Lyrics()
			lines = a.displayedLyrics(track, lines)
			if current := lyrics.Index(lines, a.lyricPosition()); current >= 0 {
				ui.Text(lines[current].Text).Style(s.FontSize(15), s.FontWeight(600), s.MaxLines(2))
			}
		})
		a.lyricTimingControls(track, false, true)
		if key == "" {
			ui.Text(T("A stable song ID is required to remember timing")).Style(s.FontSize(11), s.TextColor(white.Alpha(.65)))
		}
		ui.Text(T("Applies immediately and saves automatically. Audio and MV timing stay unchanged.")).Style(s.FontSize(11), s.TextColor(white.Alpha(.65)))
		ui.Text(T("BetterLyrics receives this timing; keep its extra offset at zero.")).Style(s.FontSize(11), s.TextColor(white.Alpha(.65)))
		ui.Text(T("Exports and shared audio keep the original timestamps.")).Style(s.FontSize(11), s.TextColor(white.Alpha(.65)))
	}, popoverPlace(ui.SideBottom, s.End))
}

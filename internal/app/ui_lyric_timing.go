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

func (a *app) lyricTimingControls(track *music.Track, global bool) {
	value := a.settings.LyricsOffsetMs
	key := a.lyricTimingKey(track)
	_, overridden := a.settings.SongLyricsOffsets[key]
	if !global {
		value = int(a.lyricOffset(track).Milliseconds())
	}
	ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
		for _, step := range []struct {
			label string
			delta int
		}{{"Earlier 100 ms", -100}, {"Later 100 ms", 100}} {
			disabled := !global && key == "" || step.delta < 0 && value <= -lyricOffsetLimit || step.delta > 0 && value >= lyricOffsetLimit
			ui.Button(T(step.label)).Key(step.label).Style(s.Height(30)).Disabled(disabled).OnClick(func() {
				a.setLyricOffset(track, value+step.delta, global, false)
			})
		}
		label, disabled := "Restore Default Timing", !overridden
		if global {
			label, disabled = "Reset Timing to Zero", value == 0
		}
		ui.Button(T(label)).Key("reset").Style(s.Height(30)).Disabled(disabled).OnClick(func() {
			a.setLyricOffset(track, 0, global, true)
		})
	})
}

func (a *app) lyricTimingButton(track *music.Track) {
	button := a.npStageGlassControl(ui.ButtonBase().Key("lyric-timing").Style(s.Padding(6, 12)).FocusRing(false).
		Label(T("Lyric Timing")).Tooltip(T("Lyric Timing")))
	button.Children(func() {
		// TODO(mygo 1.0): .TextColor(a.npStageControlText(button)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Lyric Timing")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(a.npStageControlText(button)))
	})
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	open := ui.Local(button, "open", func() bool { return false })
	key := a.lyricTimingKey(track)
	previous := ui.Local(button, "song", func() string { return key })
	if *previous != key {
		*previous, *open = key, false
	}
	// TODO(mygo 1.0): this handler changes *open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	button.OnClick(func() {
		*open = !*open
	})
	if a.npPane == paneStage && *open {
		a.stageControls.popup = true
	}
	pop := popoverColors(true)
	ui.PopoverBase(button, open, func(panel ui.Element) {
		panel.AttachTo(button, s.AnchorBottomEnd, s.AnchorTopEnd).Margin(8, 0, 0, 0).
			Width(360).Padding(14).Gap(10).Radius(12).Background(pop.fill).Border(.5, pop.edge).TextColor(white)
		ui.Text(track.Name).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
		_, overridden := a.settings.SongLyricsOffsets[key]
		scope := T("Following default timing")
		if overridden {
			scope = T("Timing for this version")
		}
		ui.Textf("%s · %s", scope, lyricOffsetLabel(int(a.lyricOffset(track).Milliseconds()))).Style(s.FontSize(12), s.TextColor(white.Alpha(.7)))
		lines, _ := a.pl.Lyrics()
		lines = a.displayedLyrics(track, lines)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if current := lyrics.Index(lines, a.lyricPosition()); current >= 0 {
			ui.Text(lines[current].Text).Style(s.FontSize(15), s.FontWeight(600), s.MaxLines(2))
		}
		a.lyricTimingControls(track, false)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if key == "" {
			ui.Text(T("A stable song ID is required to remember timing")).Style(s.FontSize(11), s.TextColor(white.Alpha(.65)))
		}
		ui.Text(T("Applies immediately and saves automatically. Audio and MV timing stay unchanged.")).Style(s.FontSize(11), s.TextColor(white.Alpha(.65)))
		ui.Text(T("BetterLyrics receives this timing; keep its extra offset at zero.")).Style(s.FontSize(11), s.TextColor(white.Alpha(.65)))
		ui.Text(T("Exports and shared audio keep the original timestamps.")).Style(s.FontSize(11), s.TextColor(white.Alpha(.65)))
	}).Key("lyric-timing-popover")

}

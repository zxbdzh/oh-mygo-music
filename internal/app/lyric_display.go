package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

type lyricDisplayCache struct {
	source  *lyrics.Line
	count   int
	key     string
	options lyrics.DisplayOptions
	shown   []lyrics.Line
}

var lyricScripts = []struct{ id, label string }{
	{"", N("Follow Interface")},
	{"simplified", N("Simplified Chinese")},
}

func (a *app) lyricKey(track *music.Track) string {
	source := track.Source
	if source == "" && a.library != nil {
		source = a.library.id
	}
	return source + "\x00" + track.ID
}

func (a *app) lyricOptions(track *music.Track, hideTranslation bool) lyrics.DisplayOptions {
	simplify := a.settings.LyricsScript == "simplified" || a.settings.LyricsScript == "" && i18n.Language() == i18n.Chinese
	return lyrics.DisplayOptions{Simplify: simplify, OriginalChinese: a.settings.ChineseLyrics[a.lyricKey(track)], HideTranslation: hideTranslation}
}

func (a *app) displayedLyrics(track *music.Track, source []lyrics.Line) []lyrics.Line {
	if len(source) == 0 {
		return source
	}
	options := a.lyricOptions(track, a.settings.HidePlaybackTranslation)
	cache := &a.lyricDisplay
	key := a.lyricKey(track)
	// 播放帧只复用结果；歌词数据或任一显示选择变化时才重新转换。
	if cache.source != &source[0] || cache.count != len(source) || cache.key != key || cache.options != options {
		*cache = lyricDisplayCache{source: &source[0], count: len(source), key: key, options: options, shown: lyrics.Display(source, options)}
	}
	return cache.shown
}

func hasTranslation(lines []lyrics.Line) bool {
	for _, line := range lines {
		if line.Translation != "" {
			return true
		}
	}
	return false
}

func (a *app) saveLyricChoices() {
	if err := a.settings.save(); err != nil {
		a.toast = T("Could not save display preferences")
	}
	a.requestShareRender()
	a.redraw()
}

func (a *app) lyricScriptItems(menu *ui.Menu, track *music.Track) {
	for _, option := range lyricScripts {
		// TODO(mygo 1.0): this handler changes a.settings.LyricsScript, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		menu.Item(T(option.label)).Radio(a.settings.LyricsScript == option.id).OnClick(func() {
			a.settings.LyricsScript = option.id
			a.saveLyricChoices()
		})
	}
	menu.Separator()
	key := a.lyricKey(track)
	// TODO(mygo 1.0): this handler changes a.settings.ChineseLyrics, a.settings.ChineseLyrics[key], which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	menu.Item(T("Treat Lyrics as Chinese")).Checked(a.settings.ChineseLyrics[key]).OnClick(func() {
		if a.settings.ChineseLyrics == nil {
			a.settings.ChineseLyrics = make(map[string]bool)
		}
		if a.settings.ChineseLyrics[key] {
			delete(a.settings.ChineseLyrics, key)
		} else {
			a.settings.ChineseLyrics[key] = true
		}
		a.saveLyricChoices()
	})
}

func (a *app) lyricDisplayButton(track *music.Track) {
	button := npGlassControl(ui.ButtonBase().Key("lyrics-display").Style(s.Padding(6, 12)).FocusRing(false).Label(T("Lyrics Display")).Tooltip(T("Lyrics Display")))
	foreground := white.Alpha(0.84)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if button.Hovered() {
		foreground = white
	}
	pose := s.Transform{}
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if button.Pressed() {
		pose.Scale = 0.97
	}
	// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
	button.AnimatePose(pose, ui.Snappy)
	button.Children(func() {
		// TODO(mygo 1.0): .TextColor(button.AnimateColor("fg", foreground, ui.Animation{Duration: 120 * time.Millisecond})) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): animations keyed on an element are gone: ui.AnimateColorTo(func() style.Color { … }, a) or ui.NewAnimatedColor, made once (see docs/ui/migration.md#animation)
		ui.Text(T("Lyrics Display")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(button.AnimateColor("fg", foreground, ui.Animation{Duration: 120 * time.Millisecond})))
	})
	button.Menu(func(menu *ui.Menu) {
		lines, _ := a.pl.Lyrics()
		available := hasTranslation(lines)
		item := menu.Item(T("Show Translation")).Checked(!a.settings.HidePlaybackTranslation).Disabled(!available)
		if !available {
			item.Subtitle(T("No translation available"))
		}
		if item.Chosen() {
			a.settings.HidePlaybackTranslation = !a.settings.HidePlaybackTranslation
			a.saveLyricChoices()
		}
		menu.Separator()
		a.lyricScriptItems(menu, track)
	})
}

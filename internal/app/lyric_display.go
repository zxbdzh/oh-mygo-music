package app

import (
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
	layers, _ := a.playbackLayers(track)
	options := a.lyricOptions(track, layers.Hidden[translationLayer])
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
		a.say(T("Could not save display preferences"))
	}
	a.requestShareRender()
	a.redraw()
}

func (a *app) lyricScriptItems(menu *ui.Menu, track *music.Track, changed func()) {
	save := func() {
		a.saveLyricChoices()
		if changed != nil {
			changed()
		}
	}
	for _, option := range lyricScripts {
		menu.Item(T(option.label)).Radio(a.settings.LyricsScript == option.id).OnClick(func() {
			a.settings.LyricsScript = option.id
			save()
		})
	}
	menu.Separator()
	key := a.lyricKey(track)
	menu.Item(T("Treat Lyrics as Chinese")).Checked(a.settings.ChineseLyrics[key]).OnClick(func() {
		if a.settings.ChineseLyrics == nil {
			a.settings.ChineseLyrics = make(map[string]bool)
		}
		if a.settings.ChineseLyrics[key] {
			delete(a.settings.ChineseLyrics, key)
		} else {
			a.settings.ChineseLyrics[key] = true
		}
		save()
	})
}

func (a *app) lyricDisplayButton(track *music.Track, ink s.Color) {
	button := iconButton(iconSettings, 17, ink.Alpha(0.84), T("Lyrics Display")).Key("lyrics-display").
		Tooltip(T("Lyrics Display") + " · " + T("Lyric Timing"))
	timing := ui.NewSignal(false)
	// 原生菜单在按下时就清除按钮的 Pressed 状态，指针松开前仍应显示反馈。
	pressed := ui.NewSignal(false)
	button.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			pressed.Set(ev.Button == 0)
		case ui.PointerRelease, ui.PointerCancel:
			pressed.Set(false)
		}
	})
	button.Style(s.Scale(func() float32 { return 1 - 0.03*b2f(pressed.Get()) }), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
	button.Menu(func(menu *ui.Menu) {
		lines, _ := a.pl.Lyrics()
		available := hasTranslation(lines)
		v, song := a.playbackLayers(track)
		menu.Item(T("Languages and style")).OnClick(func() { ensureSignal(&a.lyricLayersOpen).Set(true) })
		item := menu.Item(T("Show Translation")).Checked(!v.Hidden[translationLayer]).Disabled(!available)
		if !available {
			item.Subtitle(T("No translation available"))
		}
		item.OnClick(func() {
			v.Hidden[translationLayer] = !v.Hidden[translationLayer]
			a.saveLayers(track, v, song, false)
		})
		for _, line := range lines {
			if line.Romanization != "" {
				menu.Item(T("Show Romanization")).Checked(!v.Hidden[romanLayer]).OnClick(func() {
					v.Hidden[romanLayer] = !v.Hidden[romanLayer]
					a.saveLayers(track, v, song, false)
				})
				break
			}
		}
		menu.Separator()
		a.lyricScriptItems(menu, track, nil)
		menu.Separator()
		menu.Item(T("Lyric Timing")).OnClick(func() { timing.Set(true) })
	})
	button = a.npGlassButton(button)
	a.lyricTimingPopover(track, button, timing)
}

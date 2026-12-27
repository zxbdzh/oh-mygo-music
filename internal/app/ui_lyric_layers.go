package app

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

func (a *app) lyricSources(tr *music.Track) string {
	lines, loaded := a.pl.Lyrics()
	if len(lines) == 0 {
		if !loaded {
			return T("Loading…")
		}
		return a.emptyLyricsLabel(tr)
	}
	name, translation := a.trackLib(tr).name(), ""
	if a.betterLyricsOverrides.Has(a.betterLyricsSongKey(*tr)) {
		name = T("Manual selection")
	}
	if raw, _ := a.pl.LyricsSource(); raw != nil && raw.Provider != "" {
		name, translation = raw.Provider, raw.TranslationProvider
	}
	timing := T("Line timing")
	if slices.ContainsFunc(lines, func(l lyrics.Line) bool { return l.WordsSource }) {
		timing = T("Word timing")
	}
	title := Tf("Source: %s", name) + " · " + timing
	if !hasTranslation(lines) {
		return title + " · " + T("No translation available")
	}
	if translation == "" {
		translation = name
	}
	return title + " · " + Tf("Translation: %s", translation)
}

func (a *app) lyricLayersDialog() {
	open := ensureSignal(&a.lyricLayersOpen)
	p := a.pal
	a.dialog(open, func(backdrop, panel ui.Element) {
		tr := a.pl.Current()
		if tr == nil {
			return
		}
		ui.Watch(a.ps.rev.Get, func(_, _ int) {
			if tr != a.pl.Current() {
				open.Set(false)
			}
		})
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, .42)))
		panel.Label(T("Languages and style")).Style(s.Width(518), s.Padding(20), s.Gap(14), s.Radius(14), s.Background(p.bg), s.TextColor(p.text), s.BorderWidth(1), s.BorderColor(p.hairline)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Text(T("Languages and style")).Style(s.FontSize(17), s.FontWeight(700))
				ui.Text(tr.Name).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				iconButton(iconX, 16, p.muted, T("Close")).Key("close-layers").OnClick(func() { open.Set(false) })
			})
			ui.DynamicOn(a.ps.lyricsRev.Get, func(int) {
				if tr != a.pl.Current() {
					return
				}
				v, song := a.playbackLayers(tr)
				ui.Text(a.lyricSources(tr)).Style(s.FontSize(13), s.TextColor(p.muted))
				save := func() { a.saveLayers(tr, v, song, false) }
				row := func(fn func()) { ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(fn) }
				row(func() {
					for i, title := range []string{T("Lyric layer"), T("Text size"), T("Opacity"), T("Order")} {
						ui.Text(title).Style(s.Width([]float32{162, 96, 96, 88}[i]), s.FontSize(12), s.TextColor(p.muted))
					}
				})
				names := [3]string{T("Original lyrics"), T("Romanization"), T("Translation")}
				for n, k := range v.Order {
					name := names[k]
					row(func() {
						bg, ink := p.subtle, p.muted
						if !v.Hidden[k] {
							bg, ink = p.accent.Alpha(.12), p.accent
						}
						toggle := pillButton(nil, name, bg, ink).Label(name).Key(name).Style(s.Width(162), s.Height(32)).Disabled(!v.Hidden[k] && v.Hidden[(k+1)%3] && v.Hidden[(k+2)%3])
						toggle.OnClick(func() { v.Hidden[k] = !v.Hidden[k]; save() })
						percent := func(label string, field *int, lo, hi int) {
							pillButton(iconDown, fmt.Sprintf("%d%%", *field), p.subtle, p.text).Label(name+" · "+label).Key(label).Style(s.Width(96), s.Height(32)).PopoverMenuButton(func(menu *ui.Menu) {
								for value := lo; value <= hi; value += 10 {
									menu.Item(fmt.Sprintf("%d%%", value)).Radio(value == *field).OnClick(func() { *field = value; save() })
								}
							})
						}
						percent(T("Text size"), &v.Scale[k], 70, 150)
						percent(T("Opacity"), &v.Alpha[k], 20, 100)
						actionButton(T("Move up")).Key("up").Label(Tf("Move up: %s", name)).Style(s.Width(88), s.Height(32)).Disabled(n == 0).OnClick(func() {
							if n > 0 {
								v.Order[n-1], v.Order[n] = v.Order[n], v.Order[n-1]
								save()
							}
						})
					})
				}
				row(func() {
					scope := T("Customize this song")
					if song {
						scope = T("Use global settings")
					}
					actionButton(scope).Key("scope").Label(scope).Disabled(tr.ID == "").OnClick(func() { a.saveLayers(tr, v, true, song) })
					ui.Spacer()
					pillButton(nil, T("Done"), p.text, p.bg).Key("done").Label(T("Done")).OnClick(func() { open.Set(false) })
				})
			})
		})
	})
}

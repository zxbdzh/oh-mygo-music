package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

func (a *app) findLyricsButton(tr *music.Track, ink s.Color) {
	if tr.ShowID != "" || a.inAudiobook() {
		return
	}
	pillButton(iconSearch, T("Change Lyrics"), ink.Alpha(0.12), ink).Key("find-lyrics").Label(T("Change Lyrics")).Style(s.AlignSelf(s.Center), s.Margin(10, 0, 0, 0)).OnClick(func() { a.openLyricMatch(tr) })
}

func (a *app) lyricMatchDialog() {
	open := ensureSignal(&a.lyricMatchOpen)
	ui.Watch(open.Get, func(show, _ bool) {
		if !show && a.lyricMatch != nil {
			if a.lyricMatch.cancel != nil {
				a.lyricMatch.cancel()
			}
			a.lyricMatch = nil
		}
	})
	p, c := a.pal, ui.Current()
	a.dialog(open, func(backdrop, panel ui.Element) {
		d := a.lyricMatch
		if d == nil {
			return
		}
		ui.Watch(a.ps.rev.Get, func(_, _ int) {
			if a.lyricMatch == d && !a.lyricMatchCurrent(d) {
				open.Set(false)
			}
		})
		if d.center != nil {
			backdrop.Style(s.Background(s.RGBA(0, 0, 0, .22)), s.PaddingLeft(func() float32 { return max(0, c.Size().Get().Width-480) }))
			fitWindowDialog(backdrop, panel, func() ui.Size {
				sz := c.Size().Get()
				return ui.Size{Width: min(448, sz.Width-32), Height: min(740, sz.Height-32)}
			})
		} else {
			backdrop.Style(s.Background(s.RGBA(0, 0, 0, .42)))
			fitWindowDialog(backdrop, panel, func() ui.Size {
				sz := c.Size().Get()
				return ui.Size{Width: min(720, sz.Width-32), Height: min(496, sz.Height-32)}
			})
		}
		panel.Label(T("Change Lyrics")).Style(s.Padding(18), s.Gap(12), s.Radius(14), s.Background(p.bg), s.TextColor(p.text), s.BorderWidth(1), s.BorderColor(p.hairline)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
				if d.center != nil {
					a.cover(d.track.Album.ImageURL, 120, 42, 7)
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
						ui.Text(d.track.Name).Style(s.FontSize(17), s.FontWeight(700), s.SingleLine(true)).TooltipTruncated()
						ui.Text(d.track.ArtistNames()).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
					})
				} else {
					ui.Text(T("Change Lyrics")).Style(s.FontSize(17), s.FontWeight(700))
					ui.Text(d.track.Name).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				}
				iconButton(iconX, 16, p.muted, T("Close")).Key("close-match").OnClick(func() { open.Set(false) })
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.DynamicOn(d.rev.Get, func(int) {
					label := "AMLL"
					if d.lib != nil {
						label = d.lib.name()
					}
					pillButton(iconDown, label, p.hover.Over(p.bg), p.text).Key("match-source").Label(Tf("Source: %s", label)).Style(s.MaxWidth(160)).Disabled(d.saving).PopoverMenuButton(func(menu *ui.Menu) {
						menu.Item("AMLL").Checked(d.lib == nil).OnClick(func() { d.reset(nil) })
						for _, lib := range a.libs {
							if canSearchKind(lib, music.SearchTracks) && lib.can("lyrics") {
								menu.Item(lib.name()).Checked(d.lib == lib).OnClick(func() { d.reset(lib) })
							}
						}
					})
				})
				a.filterField(p, 36).Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					filterInput(p, d.query, T("Song and artist"), nil, nil).OnSubmit(func() { a.searchLyrics(d) }).Key("match-query")
				})
				pillButton(nil, T("Search"), p.hover.Over(p.bg), p.text).Label(T("Search")).Key("match-search").Disabled(func() bool { d.rev.Get(); return d.saving || strings.TrimSpace(d.query.Get()) == "" }).OnClick(func() { a.searchLyrics(d) })
			})
			ui.DynamicOn(d.rev.Get, func(int) {
				a.lyricMatchContent(d, p)
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
					actionButton(T("Mark as instrumental")).Key("instrumental").Disabled(d.saving || a.betterLyricsOverrides.Instrumental(d.key)).OnClick(func() { a.saveLyricMatch(d, markInstrumental) })
					if a.betterLyricsOverrides.Has(d.key) {
						actionButton(T("Restore original")).Key("restore-lyrics").Disabled(d.saving).OnClick(func() { a.saveLyricMatch(d, restoreLyrics) })
					}
					ui.Spacer()
					pillButton(nil, T("Use these lyrics"), p.accent, p.onAccent).Label(T("Use these lyrics")).Key("apply-lyrics").Disabled(d.saving || d.preview == nil).OnClick(func() { a.saveLyricMatch(d, usePreview) })
				})
			})
		})
	})
}

func (a *app) lyricMatchContent(d *lyricMatchState, p palette) {
	status := d.status
	if len(d.lines) == 0 && len(d.tracks) == 0 && status == "" {
		status = T("Choose a source and search to preview lyrics.")
	}
	// Row 默认垂直居中，长列表会按内容高度越过搜索栏和操作栏。
	container := ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch), s.Gap(14))
	if d.center != nil {
		container.Style(s.Direction(s.Vertical), s.Gap(10))
	}
	container.Children(func() {
		if len(d.tracks) > 0 {
			list := ui.ScrollView().Key("lyric-matches").Style(s.Gap(3), s.MinHeight(0))
			if d.center != nil {
				list.Style(s.Height(min(120, float32(len(d.tracks))*60)))
			} else {
				list.Style(s.Width(260))
			}
			list.Children(func() {
				for i, tr := range d.tracks {
					row := ui.ButtonBase().Key(i).Label(tr.Name).Style(s.Direction(s.Vertical), s.Align(s.Start), s.Padding(10), s.Gap(4), s.Radius(7), s.Hover(s.Background(p.hover)))
					if i == d.selected {
						row.Style(s.Background(p.accent.Alpha(0.13)), s.TextColor(p.accent))
					}
					row.Children(func() {
						ui.Text(tr.Name).Style(s.FontWeight(600), s.FontSize(14), s.SingleLine(true))
						meta := []string{tr.ArtistNames()}
						if tr.Album.Name != "" {
							meta = append(meta, tr.Album.Name)
						}
						if tr.Duration > 0 {
							meta = append(meta, clock(tr.Length()))
						}
						info := strings.Join(meta, " · ")
						ui.Text(info).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).Tooltip(info)
					}).OnClick(func() { a.previewLyrics(d, i) })
				}
			})
			if d.center != nil {
				ui.Box().Style(s.Height(1), s.Background(p.hairline))
			} else {
				ui.Box().Style(s.Width(1), s.Background(p.hairline))
			}
		}
		if status != "" {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Text(status).Style(s.FontSize(13), s.TextColor(p.muted)) })
			return
		}
		lines := d.lines
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Gap(10)).Children(func() {
			title := T("Lyrics preview")
			if d.center != nil && d.selected < 0 {
				title = T("Current lyrics")
			}
			ui.Text(title+" · "+inspectLyricFeatures(lines).label()).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
			current := ui.NewMemo(func() int {
				if d.center != nil {
					return -1
				}
				a.ps.pos.Get()
				return lyrics.Index(lines, a.lyricPosition())
			})
			ui.ScrollView().Key("lyrics-preview").Style(s.MinHeight(0), s.Grow(1), s.Gap(12)).Children(func() {
				// 只在打开时定位一次，后续播放仅更新行高亮，不打断手动滚动。
				initial := current.Peek()
				for i, line := range lines {
					row := ui.Row().Key(i).Style(s.Gap(10), s.Align(s.Start))
					if i == initial {
						row.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center})
					}
					row.Children(func() {
						ui.Text(clock(line.At)).Style(s.FontSize(12), s.Width(44), s.TextColor(p.muted), s.PaddingTop(2))
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							ui.Text(line.Text).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(func() s.Color {
								if current.Get() == i {
									return p.accent
								}
								return p.text
							}))
							if line.Romanization != "" {
								ui.Text(line.Romanization).Style(s.FontSize(12), s.TextColor(p.muted))
							}
							if line.Translation != "" {
								ui.Text(line.Translation).Style(s.FontSize(12), s.TextColor(p.muted))
							}
						})
					})
				}
			})
		})
	})
}

package app

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/ai"
	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

func (a *app) organizerDialog() {
	d, p := &a.organizer, a.pal
	open := ensureSignal(&d.open)
	ui.Watch(open.Get, func(shown, was bool) {
		if was && !shown {
			d.stop()
		}
	})
	a.dialog(open, func(backdrop, panel ui.Element) {
		c := ui.Current()
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.36)))
		fitWindowDialog(backdrop, panel, func() ui.Size {
			size := c.Size().Get()
			return ui.Size{Width: min(630, size.Width-40), Height: min(620, size.Height-48)}
		})
		panel.Style(s.Background(p.bg), s.Radius(18), s.Padding(20), s.Gap(12), s.BorderWidth(1), s.BorderColor(p.hairline))
		ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(T("Playlist organization")).Style(s.FontSize(18), s.FontWeight(650), s.TextColor(p.text))
			ui.Text(d.playlist.Name).Style(s.FontSize(13), s.TextColor(p.muted), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
			iconButton(iconX, 16, p.muted, T("Close")).OnClick(func() { open.Set(false) })
		})
		ui.Dynamic(func() {
			d.rev.Get()
			a.pageRev.Get()
			if !d.current(a) {
				ui.Text(T("The playlist changed. Open it again."))
				return
			}
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				count := len(d.tracks)
				ui.Text(Tf("Loaded %d / %d songs", count, max(d.playlist.TrackCount, count))).Style(s.FontSize(12), s.TextColor(p.muted))
				if count > ai.OrganizeLimit {
					ui.Spacer()
					step := func(i int) {
						d.start += i * ai.OrganizeLimit
						d.plan, d.selected, d.tab, d.notice = nil, nil, 0, ""
						bump(d.rev)
					}
					iconButton(iconBack, 13, p.text, T("Previous batch")).Disabled(d.start == 0 || d.cancel != nil).OnClick(func() { step(-1) })
					ui.Text(Tf("Analyze %d–%d", d.start+1, d.start+len(d.batch()))).Style(s.FontSize(12), s.TextColor(p.text))
					iconButton(iconForward, 13, p.text, T("Next batch")).Disabled(d.start+len(d.batch()) >= count || d.cancel != nil).OnClick(func() { step(1) })
				}
			})
			if d.plan != nil && d.request == nil {
				ui.Row().Children(func() {
					segmented(&d.tab, func(i int) { d.tab = i; bump(d.rev) }, T("Versions"), T("Groups"), T("Play order"), T("Playlist info")).Key("organizer-tabs")
					ui.Spacer()
					iconButton(iconRefresh, 15, p.muted, T("Preview AI plan")).Tooltip(T("Preview AI plan")).OnClick(a.analyzePlaylist)
				})
			}
			ui.ScrollView().Key(fmt.Sprintf("organizer-%d-%d", d.start, d.tab)).Style(s.Grow(1), s.MinHeight(0), s.Padding(2, 10, 2, 0)).Children(func() {
				if d.request != nil {
					ui.Spinner().Style(s.FontSize(18), s.TextColor(p.accent))
					return
				}
				switch d.tab {
				case 0:
					ui.Text(T("Duplicates and possible versions")).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.text), s.MarginY(6))
					if !slices.ContainsFunc(d.pairs, func(pair songPair) bool { return pair.next >= d.start && pair.next < d.start+len(d.batch()) }) {
						ui.Text(T("No duplicates found in this batch.")).Style(s.TextColor(p.muted), s.FontSize(13))
					}
					for _, pair := range d.pairs {
						if pair.next < d.start || pair.next >= d.start+len(d.batch()) {
							continue
						}
						label := T("Possible version")
						if pair.duplicate {
							label = T("Repeated song")
						}
						ui.Text(Tf("%s · %d and %d", label, pair.first+1, pair.next+1)).Style(s.Margin(12, 0, 4, 0), s.TextColor(p.accent), s.FontSize(12), s.FontWeight(600))
						for _, i := range []int{pair.first, pair.next} {
							organizerSong(p, d.tracks[i], i+1, nil)
						}
					}
				case 1:
					for i, g := range d.plan.Groups {
						a.organizerGroup(d, g, i)
					}
				case 2:
					for i, id := range d.plan.Order {
						organizerSong(p, d.batch()[id-1], i+1, nil)
					}
				case 3:
					a.organizerDetails(d)
				}
			})
			if d.notice != "" {
				ui.Text(d.notice).Style(s.FontSize(13), s.TextColor(p.muted))
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
				hint := func(text string) {
					ui.Text(text).Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(p.muted), s.Grow(1), s.Basis(0), s.MinWidth(0))
				}
				switch {
				case d.request != nil:
					hint(T("Analyzing songs…"))
					pillButton(nil, T("Stop"), p.hover, p.text).OnClick(func() { d.stop(); bump(d.rev) })
				case d.plan == nil:
					hint(T("Send only song titles and artists to preview groups, a new name and play order."))
					if !a.settings.aiReady(a.settings.AIOrganizeModel) {
						pillButton(nil, T("Configure AI Connection"), p.accent, p.onAccent).OnClick(func() { open.Set(false); a.assistantSettings() })
					} else {
						pillButton(iconSparkles, T("Preview AI plan"), p.accent, p.onAccent).OnClick(a.analyzePlaylist)
					}
				case d.tab == 2:
					if a.inAudiobook() {
						hint(T("Leave audiobook playback before adding songs."))
						return
					}
					hint(T("Append playable songs in this order. The original playlist stays unchanged."))
					label, glyph := T("Append in this order"), iconEnqueue
					if a.pl.Current() == nil {
						label, glyph = T("Play in this order"), iconPlay
					}
					appendButton := pillButton(glyph, label, p.accent, p.onAccent).OnClick(func() {
						if !d.current(a) || a.inAudiobook() {
							return
						}
						var tracks []music.Track
						for _, id := range d.plan.Order {
							tr := d.batch()[id-1]
							if !tr.Unavailable && tr.ID != "" {
								tracks = append(tracks, tr)
							}
						}
						if len(tracks) == 0 {
							a.say(T("No playable songs in this playlist"))
							return
						}
						open.Set(false)
						a.pl.EnqueueAll(tracks)
						a.say(Tf("Added %s to queue", i18n.Songs(len(tracks))))
					})
					if a.pl.Current() != nil {
						a.enqueueHint(appendButton, false, d.batch()...)
					}
				default:
					hint(T("Preview only. No songs will be removed or moved."))
					pillButton(nil, T("Close"), p.hover, p.text).OnClick(func() { open.Set(false) })
				}
			})
		})
	})
}

func organizerSong(p palette, tr music.Track, n int, on *ui.Signal[bool]) {
	ui.Row().Style(s.Align(s.Center), s.Gap(10), s.PaddingY(5)).Children(func() {
		if on != nil {
			glassCheckbox(on, "").Label(Tf("Select song %d: %s", n, tr.Name))
		} else {
			ui.Text(fmt.Sprint(n)).Style(s.Width(28), s.TextColor(p.muted), s.FontSize(12))
		}
		ui.Text(tr.Name).Style(s.FontWeight(500), s.FontSize(14), s.TextColor(p.text), s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0)).TooltipTruncated()
		detail := tr.ArtistNames()
		if tr.Album.Name != "" {
			detail += " · " + tr.Album.Name
		}
		ui.Text(detail).Style(s.FontSize(12), s.TextColor(p.muted), s.MaxWidth(s.Percent(45)), s.SingleLine(true)).TooltipTruncated()
	})
}

func (a *app) organizerGroup(d *playlistOrganizer, g ai.SongGroup, index int) {
	p := a.pal
	ui.Column().Key(fmt.Sprint(index)).Style(s.Gap(4), s.Margin(0, 0, 18, 0)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(g.Name).Style(s.FontSize(16), s.FontWeight(600), s.TextColor(p.text), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).TooltipTruncated()
			if g.Outlier {
				ui.Text(T("Different style")).Style(s.TextColor(p.accent), s.FontSize(12))
			}
			if d.lib.can("addToPlaylist") && !d.lib.signedOut() {
				ui.Dynamic(func() {
					selected := d.selectedSongs(g.Songs)
					pillButton(iconPlus, Tf("Add %s…", i18n.Songs(len(selected))), p.hover, p.text).Label(Tf("Add selection from %s", g.Name)).Disabled(len(selected) == 0 || a.playlistBatchBusy).OnClick(func() {
						if d.request != nil || !d.current(a) || a.playlistBatchBusy {
							return
						}
						d.open.Set(false)
						a.openPlaylistPick(d.lib, d.playlist.ID, selected...)
						a.playlistPick.groupName = g.Name
						a.playlistPick.valid = func() bool {
							return d.current(a) && !a.playlistBatchBusy && d.lib.can("addToPlaylist") && !d.lib.signedOut()
						}
					})
				})
			}
		})
		ui.Text(g.Reason).Style(s.FontSize(13), s.TextColor(p.muted), s.LineHeight(1.5), s.Margin(0, 0, 4, 0))
		for _, id := range g.Songs {
			organizerSong(p, d.batch()[id-1], d.start+id, d.selected[id-1])
		}
	})
}

func (a *app) organizerDetails(d *playlistOrganizer) {
	p := a.pal
	ui.Text(d.plan.Title).Style(s.FontSize(22), s.FontWeight(600), s.TextColor(p.text), s.MarginY(8))
	ui.Text(d.plan.Description).Style(s.FontSize(14), s.LineHeight(1.5), s.TextColor(p.muted))
	ui.Row().Style(s.Wrap(true), s.Gap(8), s.MarginY(14)).Children(func() {
		for _, item := range []struct{ label, value string }{{T("Copy name"), d.plan.Title}, {T("Copy description"), d.plan.Description}} {
			pillButton(iconCopy, item.label, p.hover, p.text).Key(item.label).OnClick(func() {
				if copyText(item.value) != nil {
					d.notice = T("Copy failed")
				} else {
					d.notice = T("Copied")
				}
				bump(d.rev)
			})
		}
		if a.can("renamePlaylist") && a.editable(d.playlist.ID) != nil && !a.signedOut() {
			pillButton(nil, T("Rename…"), p.accent, p.onAccent).OnClick(func() {
				if !d.current(a) {
					return
				}
				d.open.Set(false)
				a.startRename(d.playlist)
				a.naming.name = d.plan.Title
				a.naming.valid = func() bool {
					return d.current(a) && a.editable(d.playlist.ID) != nil && a.can("renamePlaylist") && !a.signedOut()
				}
			})
		}
	})
}

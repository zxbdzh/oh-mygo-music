package app

import (
	"cmp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

type collectionEditor struct {
	open          *ui.Signal[bool]
	lib           *library
	account       string
	history       bool
	query         string
	editing       *playlistProfile
	name, artists string
}

func (a *app) manageCollection(history bool) {
	a.aiProfiles = collectionEditor{open: ensureSignal(&a.aiProfiles.open), lib: a.library, account: a.library.listener(), history: history}
	a.aiProfiles.open.Set(true)
}

func (a *app) collectionSettings(row settingsRow) {
	cfg := &a.settings
	row(T("Smart collection"), T("Rank writable playlists locally. Send up to six profiles and three samples per playlist to your model."), func() {
		switchSetting(&cfg.AISmartCollection, "", a.changed).Key("smart").Label(T("Smart collection"))
	})
	if !cfg.AISmartCollection || a.library == nil || a.aiPrefs == nil {
		return
	}
	row(T("Playlist profiles"), T("Set the style, mood and requirements for each playlist."), func() {
		actionButton(T("Edit profiles")).Key("profiles").OnClick(func() { a.manageCollection(false) })
	})
	row(T("Learn from choices"), T("Use successful additions and undos for this account. Turning this off pauses learning and ignores the choice history."), func() {
		on := ui.NewSignal(!cfg.AIStopLearning)
		glassSwitch(on, "").Key("learn").Label(T("Learn from choices")).OnChange(func() {
			cfg.AIStopLearning = !on.Peek()
			a.changed()
		})
	})
	row(T("Choice history"), Tf("Keep the last %d choices locally for this source and account.", choiceLimit), func() {
		actionButton(T("View choices")).Key("history").OnClick(func() { a.manageCollection(true) })
	})
}

// 只汇总已载入的曲目和主动记住的选择，不猜测风格或语种，不把统计自动写进用户字段。
func (a *app) profileArtists(lib *library, pl music.Playlist) string {
	if full := lib.playlists[pl.ID]; full != nil {
		pl = *full
	}
	counts := map[string]int{}
	seen := map[string]bool{}
	for _, t := range pl.Tracks[:min(100, len(pl.Tracks))] {
		seen[t.ID] = true
		for _, artist := range t.Artists {
			if artist.Name != "" {
				counts[artist.Name]++
			}
		}
	}
	if !a.settings.AIStopLearning {
		for _, c := range a.aiPrefs.choicesFor(lib) {
			if c.PlaylistID == pl.ID && !c.Rejected && !seen[c.TrackID] && c.Artists != "" {
				counts[c.Artists]++
			}
		}
	}
	var names []string
	for artist := range counts {
		names = append(names, artist)
	}
	slices.SortFunc(names, func(x, y string) int { return cmp.Or(cmp.Compare(counts[y], counts[x]), cmp.Compare(x, y)) })
	return strings.Join(names[:min(3, len(names))], ", ")
}

func (a *app) collectionDialog(p palette) {
	d := &a.aiProfiles
	open := ensureSignal(&d.open)
	a.dialogWith(open, p, func(backdrop, panel ui.Element) {
		c := ui.Current()
		fitWindowDialog(backdrop, panel, func() ui.Size {
			size := c.Size().Get()
			return ui.Size{Width: min(486, size.Width-32), Height: min(444, size.Height-58)}
		})
		panel.Style(s.Padding(20), s.Gap(12), s.Radius(18), s.Align(s.Stretch), s.Background(p.bg))
		panel.Children(func() {
			ui.DynamicOn(a.settingsRev.Get, func(int) {
				title := T("Playlist profiles")
				if d.history {
					title = T("Choice history")
				} else if d.editing != nil {
					title = d.name
				}
				header := func() {
					if d.editing != nil {
						iconButton(iconBack, 16, p.muted, T("Back")).Key("back").OnClick(func() { d.editing = nil; bump(a.settingsRev) })
					}
					ui.Text(title).Style(s.FontSize(17), s.FontWeight(600), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
					iconButton(iconX, 15, p.muted, T("Close")).Key("close").OnClick(func() { open.Set(false) })
				}
				if d.lib == nil || d.lib != a.library || d.account != d.lib.listener() {
					actionButton(T("Close")).OnClick(func() { open.Set(false) })
					return
				}
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(header)
				switch {
				case d.history:
					a.choiceHistory(p, d)
				case d.editing != nil:
					a.editProfile(p, d)
				default:
					input := ui.NewSignal(d.query)
					a.filterField(p, 34).Children(func() {
						filterInput(p, input, T("Search Playlists"), func() { d.query = input.Peek() }, nil).Key("search")
					})
					ui.ScrollView().Key("lists").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
						ui.DynamicOn(input.Get, func(q string) {
							shown := 0
							for _, pl := range playlistPickChoices(d.lib, strings.ToLower(strings.TrimSpace(q))) {
								if !pl.Mine {
									continue
								}
								shown++
								profile := a.aiPrefs.profile(d.lib, pl.ID)
								note := profile.Notes
								if note == "" {
									note = pl.Description
								}
								if note == "" {
									note = Tf("%d songs", pl.TrackCount)
								}
								a.coverChoice(p, iconPlaylist, pl.ImageURL, pl.Name, note).Key(pl.ID).Style(s.Hover(s.Background(p.hover))).OnClick(func() {
									d.editing = &profile
									d.name, d.artists = pl.Name, a.profileArtists(d.lib, pl)
									bump(a.settingsRev)
								})
							}
							if shown == 0 {
								ui.Text(T("No playlists match")).Style(s.FontSize(13), s.TextColor(p.muted))
							}
						})
					})
				}
			})
		})
	})
}

func (a *app) editProfile(p palette, d *collectionEditor) {
	profile := d.editing
	if d.artists != "" {
		ui.Text(Tf("Frequent artists in local samples: %s", d.artists)).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
	}
	ui.ScrollView().Key("profile").Style(s.Grow(1), s.MinHeight(0), s.Gap(10)).Children(func() {
		for _, field := range []struct {
			title, hint string
			value       *string
		}{
			{T("Music style"), T("Indie pop, folk"), &profile.Genre},
			{T("Mood"), T("Calm, uplifting"), &profile.Mood},
			{T("Song languages"), T("Any language"), &profile.Language},
			{T("Preferred artists"), T("Artist names"), &profile.Artists},
			{T("Collection preferences"), T("Skip live versions"), &profile.Notes},
		} {
			ui.Row().Key(field.title).Style(s.Gap(12), s.Align(s.Center), s.Height(38)).Children(func() {
				ui.Text(field.title).Style(s.Width(148), s.FontSize(13), s.TextColor(p.muted))
				draftInput(field.value).Placeholder(field.hint).Key("value").Label(field.title).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13))
			})
		}
		ui.Text(T("Saved requirements are shared with your model only when this playlist is a candidate.")).Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
	})
	ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
		pillButton(nil, T("Cancel"), p.hover, p.text).Key("cancel").OnClick(func() { d.editing = nil; bump(a.settingsRev) })
		pillButton(nil, T("Save"), p.accent, p.onAccent).Key("save").OnClick(func() {
			if d.lib != a.library || d.lib.listener() != d.account || !a.aiPrefs.setProfile(*profile) {
				a.say(T("Could not save AI preferences"))
				return
			}
			d.editing = nil
			bump(a.settingsRev)
		})
	})
}

func (a *app) choiceHistory(p palette, d *collectionEditor) {
	ui.ScrollView().Key("choices").Style(s.Grow(1), s.MinHeight(0), s.Gap(6)).Children(func() {
		items := a.aiPrefs.choicesFor(d.lib)
		if len(items) == 0 {
			ui.Text(T("No choices recorded for this account.")).Style(s.FontSize(13), s.TextColor(p.muted))
		}
		for i, c := range items {
			ui.Row().Key(i).Style(s.Height(50), s.Gap(10), s.Align(s.Center)).Children(func() {
				note := Tf("Added to %s", c.PlaylistName)
				if c.Rejected {
					note = Tf("Undid addition to %s", c.PlaylistName)
				}
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Text(c.TrackName).Style(s.FontSize(14), s.SingleLine(true)).TooltipTruncated()
					ui.Text(note).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
				})
				iconButton(iconTrash, 15, p.muted, Tf("Forget %s", c.TrackName)).Key("forget").Tooltip(T("Remove")).OnClick(func() {
					if d.lib != a.library || d.account != d.lib.listener() {
						return
					}
					if !a.aiPrefs.setChoice(c, true) {
						a.say(T("Could not save AI preferences"))
					}
					bump(a.settingsRev)
				})
			})
		}
	})
}

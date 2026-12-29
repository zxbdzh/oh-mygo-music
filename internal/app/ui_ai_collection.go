package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/ai"
)

// 歌单封面跟随推荐时的音源。理由允许换行，标题和添加状态保持在同一行。
func (a *app) collectionReason(p palette, lib *library, pick ai.Suggestion, name string, added bool) {
	var cover string
	if lib != nil {
		for _, pl := range lib.mine {
			if pl.ID == pick.PlaylistID {
				cover = lib.playlistDisplay(&pl).ImageURL
				break
			}
		}
	}
	ui.Row().Key(pick.PlaylistID).Style(style.Gap(10), style.Align(style.Start)).Children(func() {
		if cover != "" {
			a.coverWith(cover, 96, 38, 8, iconPlaylist).Style(style.NoShrink(true))
		} else {
			ui.Box().Style(style.Width(38), style.Height(38), style.NoShrink(true), style.Radius(8), style.Background(p.hover), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Icon(iconPlaylist).Style(style.Width(17), style.Height(17), style.TextColor(p.muted))
			})
		}
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2), style.Align(style.Stretch)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
				ui.Text(name).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true), style.MinWidth(0), style.Shrink(1)).TooltipTruncated()
				if added {
					ui.Icon(iconCheck).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(p.accent))
					ui.Text(T("Added")).Style(style.FontSize(12), style.TextColor(p.accent), style.NoShrink(true))
				}
			})
			if pick.Reason != "" {
				ui.Text(pick.Reason).Style(style.LineHeight(1.5), style.FontSize(13), style.TextColor(p.muted))
			}
		})
	})
}

// 播放页和手动弹窗共享操作区。理由向上展开，已加歌单保留原位和宽度。
func (a *app) collectionActions(p palette, o *collectionOffer, expanded *bool, manual bool) {
	pick := o.result.pick
	choices := append([]ai.Suggestion{pick}, pick.Alternatives...)
	hasReason := len(o.result.sources) > 0
	for _, item := range choices {
		hasReason = hasReason || item.Reason != ""
	}
	ui.Column().Key("collection-actions").Style(style.Gap(8), style.Align(style.Stretch)).Children(func() {
		if *expanded && hasReason {
			// 让长理由和网页共用一个滚动区，始终给下方的收藏操作留出空间。
			window := ui.Current().Size()
			height := func() float32 { return min(238, max(72, window.Get().Height-328)) }
			ui.ScrollView().Key("why").Style(style.MaxHeight(height), style.Gap(13), style.Padding(4, 15, 6, 0), style.Align(style.Stretch)).Children(func() {
				for _, item := range choices {
					if item.Reason != "" {
						name := o.result.nameOf(item.PlaylistID)
						if item.NewName != "" {
							name = Tf("New playlist: %s", item.NewName)
						}
						a.collectionReason(p, o.lib, item, name, o.added[item.PlaylistID])
					}
				}
				if len(o.result.sources) > 0 {
					query := a.aiBar.query
					if manual {
						query = a.aiSuggestion.query
					}
					suggestionSources(p, query, o.result.sources)
				}
			})
			ui.Box().Style(style.Height(1), style.Background(p.hairline))
		}
		ui.Row().Style(style.Height(38), style.Gap(8), style.Align(style.Center)).Children(func() {
			if o.track.Album.ImageURL != "" {
				a.cover(o.track.Album.ImageURL, 96, 36, 8).Style(style.NoShrink(true))
			}
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(o.track.Name).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true), style.TextColor(p.text)).TooltipTruncated()
				if artists := o.track.ArtistNames(); artists != "" {
					ui.Text(artists).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
				}
			})
			if hasReason {
				icon, tint := iconSparkles, p.text
				if *expanded {
					icon, tint = iconDown, p.accent
				}
				capsuleButton(icon, T("Why these?"), p.hover, tint).Key("why-toggle").Checked(*expanded).
					Style(style.Height(28), style.PaddingX(9), style.Gap(4)).OnClick(func() {
					*expanded = !*expanded
					bump(a.aiRev)
				})
			}
			if pick.PlaylistID != "" {
				capsuleButton(nil, T("Adjust"), style.Transparent, p.muted).Key("adjust").
					Style(style.Height(28), style.PaddingX(6)).OnClick(func() {
					a.openAIRefineFrom(o.track, o.lib, pick, o.result.name, o)
				})
			}
			if !manual {
				iconButton(iconX, 14, p.muted, T("Close")).Key("dismiss").OnClick(func() { a.dismissOffer(o) })
			}
		})
		ui.Row().Style(style.Height(34), style.Gap(6), style.Align(style.Stretch)).Children(func() {
			if pick.NewName != "" {
				a.collectionButton(p, Tf("New playlist: %s", pick.NewName), "new", true, false, !o.valid() || a.library != o.lib, a.proposePlaylist, o)
				return
			}
			if pick.PlaylistID == "" {
				return
			}
			for i, item := range choices {
				id := item.PlaylistID
				name := o.result.nameOf(id)
				a.collectionButton(p, name, id, i == 0, o.added[id], !o.canAdd(id),
					func(o *collectionOffer) { a.addChoice(o, id) }, o)
			}
		})
		ui.Row().Style(style.Height(26), style.Align(style.Center), style.Gap(6)).Children(func() {
			if !a.settings.AIStopLearning {
				value := ui.NewSignal(o.remember)
				glassCheckbox(value, T("Remember this choice")).Key("remember").Style(style.FontSize(12), style.TextColor(p.muted)).
					OnChange(func() { o.remember = value.Peek() })
			}
			ui.Box().Style(style.Grow(1))
			capsuleButton(nil, T("Other playlists"), style.Transparent, p.muted).Key("other").Disabled(!o.valid()).
				Style(style.Height(26), style.PaddingX(6)).OnClick(func() { a.chooseOtherPlaylist(o) })
		})
	})
}

func (a *app) collectionButton(p palette, name, id string, primary, added, disabled bool, action func(*collectionOffer), o *collectionOffer) {
	fill, ink, icon := p.hover, p.text, iconPlus
	if added {
		icon, ink = iconCheck, p.text
	} else if primary {
		fill, ink = p.accent, p.onAccent
	}
	label := Tf("Add to %s", name)
	if added {
		label = Tf("Added to %s", name)
	}
	j := a.collectionJob(o.lib, o.track.ID, id)
	spinning := false
	if j != nil && j.state != collectDone {
		label = name + " · " + j.status()
		disabled = true
		switch {
		case j.state == collectFailed || j.paused:
			icon, disabled = iconRefresh, !o.valid()
			action = func(*collectionOffer) { a.retryCollection(j) }
		case j.state == collectWaiting:
			icon = iconHistory
		default:
			spinning = true
		}
	}
	pressGlass(ui.ButtonBase(), 12).Key(id).Label(label).Disabled(added || disabled).Checked(added).Tooltip(label).
		Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(4), style.Justify(style.Center), style.Align(style.Center),
			style.PaddingX(8), style.Radius(12), style.Background(fill), style.Disabled(style.Opacity(0.85)), style.Hover(style.Background(pillHoverColor(fill)))).
		OnClick(func() { action(o) }).Children(func() {
		if spinning {
			ui.Spinner().Style(style.Width(14), style.Height(14), style.FontSize(13), style.TextColor(ink))
		} else {
			ui.Icon(icon).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(ink))
		}
		ui.Text(name).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
	})
}

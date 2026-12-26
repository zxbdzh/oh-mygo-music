package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/ai"
)

// 播放页和手动弹窗共享操作区。理由向上展开，已加歌单保留原位和宽度。
func (a *app) collectionActions(p palette, o *collectionOffer, expanded *bool, manual bool) {
	pick := o.result.pick
	ui.Column().Key("collection-actions").Style(style.Gap(8), style.Align(style.Stretch)).Children(func() {
		if *expanded {
			ui.ScrollView().Key("why").Style(style.MaxHeight(118), style.Gap(6), style.Padding(4, 2)).Children(func() {
				for _, item := range append([]ai.Suggestion{pick}, pick.Alternatives...) {
					if item.Reason != "" {
						ui.Text(o.result.nameOf(item.PlaylistID)+"  "+item.Reason).Key(item.PlaylistID).Style(style.LineHeight(1.4), style.FontSize(12), style.TextColor(p.muted))
					}
				}
				if len(o.result.sources) > 0 {
					if manual {
						a.aiSuggestionEvidence(p)
					} else {
						a.evidencePanel(p, 100)
					}
				}
			})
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
			if pick.PlaylistID != "" {
				if pick.Reason != "" || len(o.result.sources) > 0 || len(pick.Alternatives) > 0 {
					capsuleButton(iconSparkles, T("Why these?"), p.hover, p.text).Key("why-toggle").Checked(*expanded).
						Style(style.Height(28), style.PaddingX(9), style.Gap(4)).OnClick(func() {
						*expanded = !*expanded
						bump(a.aiRev)
					})
				}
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
			for i, item := range append([]ai.Suggestion{pick}, pick.Alternatives...) {
				id := item.PlaylistID
				name := o.result.nameOf(id)
				if o.pending[id] {
					name = T("Adding…")
				}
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
	pressGlass(ui.ButtonBase(), 12).Key(id).Label(label).Disabled(added || disabled).Checked(added).Tooltip(name).
		Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(4), style.Justify(style.Center), style.Align(style.Center),
			style.PaddingX(8), style.Radius(12), style.Background(fill), style.Disabled(style.Opacity(0.85)), style.Hover(style.Background(pillHoverColor(fill)))).
		OnClick(func() { action(o) }).Children(func() {
		ui.Icon(icon).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(ink))
		ui.Text(name).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
	})
}

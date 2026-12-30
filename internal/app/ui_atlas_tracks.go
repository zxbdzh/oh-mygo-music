package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 合作作品只在用户确认目标歌单后交给原有批量写入路径。
func (a *app) atlasReview(lib *library) func(string, []music.Track) {
	open := ui.NewSignal(false)
	epoch, account := lib.pageEpoch, lib.listener()
	var tracks []music.Track
	var title string
	valid := func() bool {
		return a.library == lib && a.libraryCurrent(lib, epoch) && lib.listener() == account && lib.can("addToPlaylist") && !lib.signedOut()
	}
	ui.Show(open, func() {
		p := a.pal
		a.dialog(open, func(backdrop, panel ui.Element) {
			c := ui.Current()
			backdrop.Style(s.Background(s.RGBA(0, 0, 0, .35)))
			fitWindowDialog(backdrop, panel, func() ui.Size {
				size := c.Size().Get()
				return ui.Size{Width: min(520, size.Width-40), Height: min(136+float32(len(tracks))*36, size.Height-64)}
			})
			panel.Style(s.Padding(18), s.Gap(12), s.Radius(16), s.Background(p.sidebar), s.BorderWidth(1), s.BorderColor(p.hairline))
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Text(title).Style(s.FontSize(17), s.FontWeight(600), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
				iconButton(iconX, 14, p.muted, T("Close")).OnClick(func() { open.Set(false) })
			})
			selected := make([]*ui.Signal[bool], len(tracks))
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(2, 8, 2, 0)).Children(func() {
				for i, tr := range tracks {
					selected[i] = ui.NewSignal(true)
					organizerSong(p, tr, i+1, selected[i])
				}
			})
			ui.Dynamic(func() {
				var chosen []music.Track
				for i, on := range selected {
					if on.Get() {
						chosen = append(chosen, tracks[i])
					}
				}
				ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
					all := len(chosen) == len(tracks)
					label := T("Select All")
					if all {
						label = T("Deselect All")
					}
					actionButton(label).OnClick(func() {
						for _, on := range selected {
							on.Set(!all)
						}
					})
					ui.Spacer()
					primaryButton(Tf("Add %s…", i18n.Songs(len(chosen)))).Disabled(len(chosen) == 0 || a.playlistBatchBusy).OnClick(func() {
						open.Set(false)
						if !valid() || a.playlistBatchBusy {
							a.say(T("The playlist changed. Open it again."))
							return
						}
						a.openPlaylistPick(lib, "", chosen...)
						a.playlistPick.groupName, a.playlistPick.valid = title, valid
					})
				})
			})
		})
	})
	return func(name string, rows []music.Track) {
		if lib.signedOut() {
			a.promptSignIn(lib)
			return
		}
		if !valid() {
			return
		}
		tracks, title = atlasTracks(lib.id, rows), name
		if len(tracks) == 0 {
			a.say(T("No playable songs in this selection"))
			return
		}
		open.Set(true)
	}
}

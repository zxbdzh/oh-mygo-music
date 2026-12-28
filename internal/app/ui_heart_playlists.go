package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 写入后详情缓存会失效。只记音源已确认的归属，账号换代时随页面一起清空。
func (lib *library) setMember(pid, id string, added bool) {
	if !added {
		delete(lib.plMembers[pid], id)
		return
	}
	if lib.plMembers[pid] == nil {
		lib.plMembers[pid] = make(map[string]bool)
	}
	lib.plMembers[pid][id] = true
}

func (lib *library) reconcileMembers(pl *music.Playlist) {
	// 只拿到首屏时不能据此判定后面的歌曲已移除。
	if len(pl.Tracks) >= pl.TrackCount {
		delete(lib.plMembers, pl.ID)
	}
}

func (a *app) heartPlaylists(b ui.Element, lib *library, tr *music.Track) {
	if tr.ShowID != "" || !lib.can("addToPlaylist") || tr.Source != "" && tr.Source != lib.id {
		return
	}
	hot, rest := rowRest()
	b.OnHover(rest).ContextMenu(func(_ *ui.Menu) {
		if lib.signedOut() {
			a.promptSignIn(lib)
			return
		}
		if lib != a.libOf(lib.id) {
			return
		}
		// 右键直接进入选择器，空菜单不会再显示一层弹出项。
		hot.Set(false)
		a.openPlaylistPick(lib, "", *tr)
	})
	ui.Dynamic(func() {
		if !hot.Get() || ensureSignal(&a.playlistPick.open).Get() {
			return
		}
		a.pageRev.Get()
		lib.membersRev.Get()
		if lib.signedOut() {
			return
		}
		var known []music.Playlist
		for _, pl := range lib.mine {
			if !pl.Fixed && playlistHasTracks(lib, pl, []music.Track{*tr}) {
				known = append(known, pl)
			}
		}
		a.aiRev.Get()
		p := a.pal
		ui.AttachTo(b, ui.Placement{Side: ui.SideTop, Align: s.Center, Offset: 6}, func(panel ui.Element) {
			panel.PassThrough(true).Style(s.Width(202), s.Direction(s.Vertical), s.Align(s.Stretch), s.Padding(12, 14), s.Gap(8), s.Radius(13), s.Background(p.sidebar), s.BorderWidth(1), s.BorderColor(p.hairline), s.Shadow(s.BoxShadow{Y: 6, Blur: 18, Color: s.RGBA(0, 0, 0, 0.18)}))
			if n := a.collectionCount(); n > 0 {
				ui.Text(Tf("Collection queue: %d", n)).Style(s.FontSize(12), s.TextColor(p.accent)).PassThrough(true)
			}
			if len(known) > 0 {
				ui.Text(Tf("In playlists: %d", len(known))).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.muted)).PassThrough(true)
				for _, pl := range known[:min(3, len(known))] {
					ui.Row().Style(s.Gap(9), s.Align(s.Center)).PassThrough(true).Children(func() {
						if pl.ImageURL != "" {
							a.cover(pl.ImageURL, 64, 28, 6).PassThrough(true)
						} else {
							ui.Icon(iconPlaylist).Style(s.Width(20), s.Height(20), s.TextColor(p.muted)).PassThrough(true)
						}
						ui.Text(pl.Name).Style(s.FontSize(13), s.TextColor(p.text), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).PassThrough(true)
					})
				}
			}
			ui.Text(T("Right-click to manage playlists")).Style(s.FontSize(12), s.TextColor(p.muted)).PassThrough(true)
		})
	})
}

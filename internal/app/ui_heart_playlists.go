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

func (a *app) heartPlaylists(b ui.Element, lib *library, tr *music.Track, label func() string) {
	manage := tr.ShowID == "" && lib.can("addToPlaylist") && (tr.Source == "" || tr.Source == lib.id)
	if manage {
		b.ContextMenu(func(_ *ui.Menu) {
			if lib.signedOut() {
				a.promptSignIn(lib)
				return
			}
			if lib != a.libOf(lib.id) {
				return
			}
			// 右键直接进入选择器，空菜单不会再显示一层弹出项。
			a.openPlaylistPick(lib, "", *tr)
		})
	}
	hoverTip(a, b, label, func(panel ui.Element) {
		if lib.signedOut() || lib != a.libOf(lib.id) || ensureSignal(&a.playlistPick.open).Peek() {
			return
		}
		a.previewPanel(panel)
		p := darkPalette
		if key := a.registeredHint(shortcutLike); key != "" && sameTrack(a.pl.Current(), tr) {
			hintKeys(ui.Untrack(label), key)
		} else {
			ui.Text(label).Style(s.FontSize(13), s.FontWeight(600))
		}
		ui.Dynamic(func() {
			a.pageRev.Get()
			a.likesRev.Get()
			hintLine(lib.name())
			if at := lib.likedCache.likedAt[tr.ID]; a.favoriteTarget(lib, tr) != (favoriteTarget{}) {
				hintLine(a.favoriteLabel(lib))
			} else if lib.liked[tr.ID] && !at.IsZero() {
				hintLine(Tf("Liked here on %s", at.Local().Format("2006-01-02")))
			}
			if at := a.recentAt[trackKey{lib.id, tr.ID}]; !at.IsZero() {
				hintLine(T("Last played") + "  ·  " + at.Local().Format("01-02 15:04"))
			}
			if !manage {
				return
			}
			lib.membersRev.Get()
			a.aiRev.Get()
			// 只查已知归属，长列表也只保留前三张封面。
			var shown []music.Playlist
			count := 0
			for _, pl := range lib.mine {
				if !pl.Fixed && playlistHasTracks(lib, pl, []music.Track{*tr}) {
					count++
					if count <= hintRows() {
						shown = append(shown, *lib.playlistDisplay(&pl))
					}
				}
			}
			if n := a.collectionCount(); n > 0 {
				ui.Text(Tf("Collection queue: %d", n)).Style(s.FontSize(12), s.TextColor(p.accent))
			}
			if count > 0 {
				ui.Text(Tf("In playlists: %d", count)).Style(s.FontSize(12), s.TextColor(p.muted))
				for _, pl := range shown {
					ui.Row().Style(s.Width(hintWidth(196)), s.Gap(8), s.Align(s.Center)).Children(func() {
						if pl.ImageURL != "" {
							a.cover(pl.ImageURL, 64, 26, 5)
						} else {
							ui.Box().Style(s.Width(26), s.Height(26), s.Radius(5), s.Background(p.hover), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								ui.Icon(iconPlaylist).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
							})
						}
						ui.Text(pl.Name).Style(s.FontSize(13), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
					})
				}
			}
		})
		if manage {
			ui.Text(T("Right-click to manage playlists")).Style(s.FontSize(12), s.TextColor(p.muted))
		}
	})
}

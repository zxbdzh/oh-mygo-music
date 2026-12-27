package app

import (
	"slices"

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
		a.playlistPick.heart = true
		if !lib.mineLoaded && len(lib.mine) == 0 {
			a.loadMine(lib)
		}
	})
	ui.Dynamic(func() {
		if !hot.Get() || ensureSignal(&a.playlistPick.open).Get() {
			return
		}
		a.pageRev.Get()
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

// 悬停不向音源发请求。用户主动检查时逐个读取，关窗、换账号或再次打开选择器后不再续查。
func (a *app) checkHeartPlaylists(busy *ui.Signal[bool]) {
	d := a.playlistPick
	lib := d.lib
	if busy.Peek() || len(d.tracks) != 1 || !d.current(a) {
		return
	}
	busy.Set(true)
	active := func() bool {
		return d.open.Peek() && d.current(a) && len(a.playlistPick.tracks) > 0 && &d.tracks[0] == &a.playlistPick.tracks[0]
	}
	lists := playlistPickChoices(lib, "")
	pager, paged := lib.src.(music.PlaylistPager)
	paged = paged && lib.can("playlistTracks")
	id := d.tracks[0].ID
	failed := 0
	// 一页一页确认，找到即停；关窗或切换账号后，不再为旧请求翻页。
	rev := lib.mineRev
	var next func(offset, total int)
	next = func(offset, total int) {
		if !active() {
			busy.Set(false)
			return
		}
		for len(lists) > 0 && playlistHasTracks(lib, lists[0], d.tracks) {
			lists = lists[1:]
			offset, total = 0, 0
		}
		if len(lists) > 0 && rev == lib.mineRev {
			pid := lists[0].ID
			go func() {
				var tracks []music.Track
				var err error
				more := false
				if total == 0 {
					var detail *music.Playlist
					detail, err = answered(lib.src.Playlist(pid))
					if err == nil && detail.ID != "" && detail.ID != pid {
						err = errNoAnswer
					}
					if err == nil {
						tracks, total = detail.Tracks, detail.TrackCount
						more = len(tracks) < total
					}
				} else {
					var page *music.Page
					page, err = answered(pager.PlaylistTracks(pid, offset))
					if err == nil {
						tracks, more = page.Tracks, page.More && offset+len(page.Tracks) < total
						if more && len(tracks) == 0 {
							err = errNoAnswer
						}
					}
				}
				found := slices.ContainsFunc(tracks, func(t music.Track) bool { return t.ID == id && (t.Source == "" || t.Source == lib.id) })
				a.post(func() {
					if !active() || rev != lib.mineRev {
						next(0, 0)
						return
					}
					switch {
					case err != nil:
						failed++
					case found:
						lib.setMember(pid, id, true)
					case more && paged:
						next(offset+len(tracks), total)
						return
					case more:
						failed++
					}
					lists = lists[1:]
					next(0, 0)
				})
			}()
			return
		}
		failed += len(lists)
		busy.Set(false)
		if failed > 0 {
			a.say(Tf("Could not check %d playlists", failed))
		} else {
			a.say(T("Playlist check complete"))
		}
	}
	next(0, 0)
}

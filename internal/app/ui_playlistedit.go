package app

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// The listener's own playlists: making them, renaming them, deleting them,
// and adding songs to them, taking songs out or moving them; and saving
// others'. What a source can't do isn't offered.

// nameDialog asks for a playlist's name: a new one's, or one's new name.
type nameDialog struct {
	open   bool
	name   string
	rename string       // the playlist renamed, or "" to make one
	add    *music.Track // the song to add to the playlist made, if any
	busy   bool         // the source is making the playlist
}

// deleteDialog asks whether to delete one of the listener's playlists.
type deleteDialog struct {
	open bool
	id   string
	name string
}

// editable returns the listener's playlist id if they may edit its songs
// and name, or nil: not one the source keeps itself.
func (a *app) editable(id string) *music.Playlist {
	for i := range a.mine {
		if a.mine[i].ID == id && !a.mine[i].Fixed {
			return &a.mine[i]
		}
	}
	return nil
}

// isSaved reports whether the listener saved playlist pl, as its page or
// the sidebar says.
func (a *app) isSaved(pl *music.Playlist) bool {
	return pl.Saved || slices.ContainsFunc(a.saved, func(s music.Playlist) bool { return s.ID == pl.ID })
}

// savable reports whether the listener may save playlist pl: anyone's but
// their own, with a source that keeps saved playlists.
func (a *app) savable(pl *music.Playlist) bool {
	return a.can("savePlaylist") && !pl.Mine && !slices.ContainsFunc(a.mine, func(m music.Playlist) bool { return m.ID == pl.ID })
}

// toggleSaved saves playlist pl for the listener, or unsaves it, at once
// in the app and then with the source, going back if it refuses. Signed
// out, it asks the listener to sign in.
func (a *app) toggleSaved(pl music.Playlist) {
	lib := a.library
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	id := pl.ID
	if lib.savingPl[id] {
		return
	}
	if lib.savingPl == nil {
		lib.savingPl = map[string]bool{}
	}
	lib.savingPl[id] = true
	save := !a.isSaved(&pl)
	at := lib.setSaved(pl, save, 0)
	go func() {
		err := lib.src.SavePlaylist(id, save)
		a.post(func() {
			delete(lib.savingPl, id)
			if err != nil {
				lib.setSaved(pl, !save, max(at, 0))
				a.actionFailed(lib, err, T("That didn't work. Try again later."), "Save Playlist")
				return
			}
			a.sourceResult(lib, "Save Playlist", nil)
			if save {
				a.toast = T("Saved")
			} else {
				a.toast = T("Removed from Saved")
			}
		})
	}()
}

// setSaved marks playlist pl saved or not, on its page and in the sidebar,
// where a saved one goes at index at, and returns where it was there, or
// -1.
func (l *library) setSaved(pl music.Playlist, save bool, at int) int {
	if loaded := l.playlists[pl.ID]; loaded != nil {
		loaded.Saved = save
	}
	// A new slice, not shifting the one the sidebar may be listing.
	saved := slices.Clone(l.saved)
	was := slices.IndexFunc(saved, func(s music.Playlist) bool { return s.ID == pl.ID })
	if was >= 0 {
		saved = slices.Delete(saved, was, was+1)
	}
	if save {
		pl.Saved = true
		pl.Tracks = nil
		saved = slices.Insert(saved, min(at, len(saved)), pl)
	}
	l.saved = saved
	return was
}

// loadMine loads the playlists the listener made and saved.
func (a *app) loadMine(lib *library) {
	if !lib.can("playlists") {
		return
	}
	lib.mineAt = time.Now()
	epoch := lib.pageEpoch
	go func() {
		lists, err := lib.src.Playlists()
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) {
				return
			}
			if err != nil {
				a.problem(lib, err, T("Couldn't load your playlists"), "Playlists")
				return
			}
			a.sourceResult(lib, "Playlists", err)
			lib.mine, lib.saved = nil, nil
			for _, pl := range lists {
				if pl.Mine {
					lib.mine = append(lib.mine, pl)
				} else {
					lib.saved = append(lib.saved, pl)
				}
			}
		})
	}()
}

// playlistChanged forgets what was loaded of playlist id, which its source
// changed: loaded anew if shown, and the sidebar's covers with it.
func (a *app) playlistChanged(lib *library, id string) {
	delete(lib.playlists, id)
	if a.route.page == pagePlaylist && a.route.src == lib.id && a.route.id == id {
		a.loadPlaylist(lib, id, false)
	}
	a.loadMine(lib)
}

// newPlaylist asks for the name of a playlist to make, then adds tr to it
// if set. Signed out, it asks the listener to sign in.
func (a *app) newPlaylist(tr *music.Track) {
	if a.library.signedOut() {
		a.promptSignIn(a.library)
		return
	}
	if !a.can("createPlaylist") {
		return
	}
	a.naming = nameDialog{open: true, add: tr}
}

// startRename asks for a new name for the listener's playlist pl.
func (a *app) startRename(pl *music.Playlist) {
	a.naming = nameDialog{open: true, name: pl.Name, rename: pl.ID}
}

// submitName makes the playlist named, or renames one: at once in the app,
// as its source may refuse, when renaming.
func (a *app) submitName() {
	d := &a.naming
	name := strings.TrimSpace(d.name)
	lib := a.library
	if name == "" || d.busy {
		return
	}
	if d.rename != "" {
		id := d.rename
		d.open = false
		pl := a.editable(id)
		if pl == nil || pl.Name == name {
			return
		}
		old := pl.Name
		lib.setPlaylistName(id, name)
		go func() {
			err := lib.src.RenamePlaylist(id, name)
			a.post(func() {
				if err != nil {
					lib.setPlaylistName(id, old)
					a.actionFailed(lib, err, T("Couldn't rename the playlist. Try again later."), "Rename Playlist")
				} else {
					a.sourceResult(lib, "Rename Playlist", nil)
				}
			})
		}()
		return
	}
	d.busy = true
	add := d.add
	go func() {
		pl, err := answered(lib.src.CreatePlaylist(name))
		a.post(func() {
			a.naming.busy = false
			if err != nil {
				a.actionFailed(lib, err, T("Couldn't create the playlist. Try again later."), "Create Playlist")
				return
			}
			a.sourceResult(lib, "Create Playlist", err)
			a.naming.open = false
			pl.Mine = true
			lib.mine = slices.Insert(slices.Clone(lib.mine), 0, *pl)
			pl.Tracks = nil
			lib.playlists[pl.ID] = pl
			a.open(route{page: pagePlaylist, src: lib.id, id: pl.ID})
			if add != nil {
				a.addTo(lib, pl.ID, add)
			}
		})
	}()
}

// confirmDelete asks whether to delete the listener's playlist pl.
func (a *app) confirmDelete(pl *music.Playlist) {
	a.deleting = deleteDialog{open: true, id: pl.ID, name: pl.Name}
}

// deleteChosen deletes the playlist the dialog asked about: at once from
// the sidebar, leaving its page, and then with its source, which may refuse:
// it comes back then.
func (a *app) deleteChosen() {
	id := a.deleting.id
	lib := a.library
	a.deleting.open = false
	i := slices.IndexFunc(lib.mine, func(pl music.Playlist) bool { return pl.ID == id })
	if i < 0 {
		return
	}
	pl := lib.mine[i]
	lib.mine = slices.Delete(slices.Clone(lib.mine), i, i+1)
	// Leave no way back to its page, and leave it for the page before.
	gone := func(r route) bool { return r.page == pagePlaylist && r.src == lib.id && r.id == id }
	a.history = slices.DeleteFunc(a.history, gone)
	a.forward = slices.DeleteFunc(a.forward, gone)
	if gone(a.route) {
		r := route{page: pageHome, src: lib.id}
		if n := len(a.history); n > 0 {
			r, a.history = a.history[n-1], a.history[:n-1]
		}
		a.show(r)
	}
	go func() {
		err := lib.src.DeletePlaylist(id)
		a.post(func() {
			if err != nil {
				lib.mine = slices.Insert(slices.Clone(lib.mine), min(i, len(lib.mine)), pl)
				a.actionFailed(lib, err, T("Couldn't delete the playlist. Try again later."), "Delete Playlist")
				return
			}
			a.sourceResult(lib, "Delete Playlist", err)
			delete(lib.playlists, id)
			a.toast = T("Playlist deleted")
		})
	}()
}

func (l *library) setPlaylistName(id, name string) {
	for i := range l.mine {
		if l.mine[i].ID == id {
			l.mine[i].Name = name
		}
	}
	if pl := l.playlists[id]; pl != nil {
		pl.Name = name
	}
}

// addTo adds tr to the listener's playlist pid; a toast says how it went.
func (a *app) addTo(lib *library, pid string, tr *music.Track) {
	a.addToThen(lib, pid, tr, nil)
}

// addToThen adds tr and lets done say how it went instead of the default toast.
func (a *app) addToThen(lib *library, pid string, tr *music.Track, done func(error)) {
	id := tr.ID
	go func() {
		err := lib.src.AddToPlaylist(pid, []string{id})
		a.post(func() {
			if done != nil {
				done(err)
			}
			if err != nil {
				a.actionFailed(lib, err, T("Couldn't add it to the playlist. Try again later."), "Add to Playlist")
				return
			}
			a.sourceResult(lib, "Add to Playlist", err)
			if done == nil {
				a.toast = T("Added to the playlist")
			}
			a.playlistChanged(lib, pid)
		})
	}()
}

// removeFrom takes tr out of the listener's playlist pid, at once in the
// app and then with its source, which may refuse: the song comes back then.
func (a *app) removeFrom(lib *library, pid string, tr *music.Track) {
	id := tr.ID
	pl := lib.playlists[pid]
	var before []music.Track
	if pl != nil {
		// A new list: the player may be playing the old one.
		before = pl.Tracks
		pl.Tracks = slices.DeleteFunc(slices.Clone(before), func(t music.Track) bool { return t.ID == id })
	}
	go func() {
		err := lib.src.RemoveFromPlaylist(pid, []string{id})
		a.post(func() {
			if err != nil {
				if pl != nil && lib.playlists[pid] == pl {
					pl.Tracks = before
				}
				a.actionFailed(lib, err, T("Couldn't remove it from the playlist. Try again later."), "Remove from Playlist")
				return
			}
			a.sourceResult(lib, "Remove from Playlist", err)
			// The songs listed are right: only the sidebar's covers may
			// have changed.
			a.loadMine(lib)
		})
	}()
}

func (a *app) batchAddButton(tracks []music.Track) {
	lib := a.library
	pid := ""
	if a.route.page == pagePlaylist {
		pid = a.route.id
	}
	hasTarget := slices.ContainsFunc(lib.mine, func(pl music.Playlist) bool { return !pl.Fixed && pl.ID != pid })
	ui.Button(T("Add to Playlist")).Style(style.FontSize(12), style.Padding(5, 10)).
		Disabled(len(tracks) == 0 || !hasTarget || a.playlistBatchBusy || !lib.can("addToPlaylist") || lib.signedOut()).
		OnClick(func() { a.openPlaylistPick(lib, pid, tracks...) })
}

// 插件只返回整次调用的错误，逐首提交才能准确报告部分成功，且避免无限并发请求。
func (a *app) batchPlaylistTracks(lib *library, pid string, tracks []music.Track, remove bool) {
	capability := "addToPlaylist"
	if remove {
		capability = "removeFromPlaylist"
	}
	if len(tracks) == 0 || a.playlistBatchBusy || !lib.can(capability) || lib.signedOut() || lib != a.library || a.editable(pid) == nil {
		return
	}
	a.playlistBatchBusy = true
	a.exitTrackSelect()
	tracks = slices.Clone(tracks)
	epoch, listener := lib.pageEpoch, lib.listener()
	at, succeeded, failed := 0, 0, 0
	removed := map[string]bool{}
	var firstErr error
	var next func()
	next = func() {
		current := a.libraryCurrent(lib, epoch) && lib.listener() == listener
		if !current {
			// 退出账号或停用来源后，不把剩余曲目写入新的账号。
			failed += len(tracks) - at
			at = len(tracks)
		}
		if at == len(tracks) {
			a.playlistBatchBusy = false
			if succeeded > 0 && current {
				if remove {
					// 只删除服务端确认成功的项，失败项保持原位，不用旧快照覆盖后来编辑。
					if pl := lib.playlists[pid]; pl != nil {
						pl.Tracks = slices.DeleteFunc(slices.Clone(pl.Tracks), func(tr music.Track) bool { return removed[tr.ID] })
					}
					a.loadMine(lib)
				} else {
					a.playlistChanged(lib, pid)
				}
			}
			message := Tf("Added to playlist: %d succeeded, %d failed", succeeded, failed)
			if remove {
				message = Tf("Removed from playlist: %d succeeded, %d failed", succeeded, failed)
			}
			if firstErr != nil && current {
				a.problem(lib, firstErr, message)
			}
			a.toast = message
			return
		}
		tr := tracks[at]
		go func() {
			var err error
			// 曲目 ID 只在各自来源内有效，跨来源曲目不能直接写入目标歌单。
			if tr.Source != "" && tr.Source != lib.id {
				err = music.ErrUnsupported
			} else if remove {
				err = lib.src.RemoveFromPlaylist(pid, []string{tr.ID})
			} else {
				err = lib.src.AddToPlaylist(pid, []string{tr.ID})
			}
			a.post(func() {
				at++
				if err != nil {
					failed++
					if firstErr == nil {
						firstErr = err
					}
				} else {
					succeeded++
					removed[tr.ID] = true
				}
				next()
			})
		}()
	}
	next()
}

// moveTrack moves tr up or down the listener's playlist pid, at once in the
// app and then with its source, which may refuse: it goes back then.
func (a *app) moveTrack(lib *library, pid string, tr *music.Track, by int) {
	pl := lib.playlists[pid]
	if pl == nil {
		return
	}
	from := slices.IndexFunc(pl.Tracks, func(t music.Track) bool { return t.ID == tr.ID })
	to := from + by
	if from < 0 || to < 0 || to >= len(pl.Tracks) {
		return
	}
	before := pl.Tracks
	moved := slices.Clone(before)
	moved[from], moved[to] = moved[to], moved[from]
	pl.Tracks = moved
	go func() {
		err := lib.src.MovePlaylistTrack(pid, from, to)
		a.post(func() {
			if err != nil {
				if lib.playlists[pid] == pl {
					pl.Tracks = before
				}
				a.actionFailed(lib, err, T("Couldn't move the song. Try again later."), "Move Playlist Track")
			} else {
				a.sourceResult(lib, "Move Playlist Track", nil)
			}
		})
	}()
}

// playlistItems are the items of a song's menu that put it in the
// listener's playlists, or take it out of pid or move it there, the one it is
// listed in, if set.
func (a *app) playlistItems(m *ui.Menu, tr *music.Track, pid string) {
	lib := a.trackLib(tr)
	if lib.signedOut() || !lib.can("addToPlaylist") && pid == "" {
		return
	}
	mine := lib.playlists[pid]
	editing := pid != "" && lib == a.library && a.editable(pid) != nil
	if lib.can("addToPlaylist") {
		m.Separator()
		m.Item(T("Add to Playlist…")).Icon(menuIcon(iconPlaylist)).OnClick(func() {
			a.openPlaylistPick(lib, pid, *tr)
		})
	}
	if !editing {
		return
	}
	// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
	if lib.can("removeFromPlaylist") && m.Item(T("Remove from Playlist")).Icon(menuIcon(iconTrash)).Chosen() {
		a.removeFrom(lib, pid, tr)
	}
	if lib.can("movePlaylistTrack") {
		up, down := playlistTrackMoves(mine, tr.ID)
		// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
		if up && m.Item(T("Move Up")).Icon(menuIcon(iconUpDown)).Chosen() {
			a.moveTrack(lib, pid, tr, -1)
		}
		// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
		if down && m.Item(T("Move Down")).Icon(menuIcon(iconUpDown)).Chosen() {
			a.moveTrack(lib, pid, tr, 1)
		}
	}
}

func playlistTrackMoves(pl *music.Playlist, id string) (up, down bool) {
	if pl == nil {
		return false, false
	}
	at := slices.IndexFunc(pl.Tracks, func(t music.Track) bool { return t.ID == id })
	return at > 0, at >= 0 && at+1 < len(pl.Tracks)
}

// addToPlaylistItems 已由可搜索的歌单选择面板取代：子菜单在歌单多时会超出屏幕。

// playlistNameDialog asks for the name of a playlist to make, or a new
// name for one.
func (a *app) playlistNameDialog() {
	c := ui.Current()
	p := a.pal
	d := &a.naming
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep d.open in a *ui.Signal and pass it
	ui.DialogBase(&d.open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		panel.Style(style.Width(360)).Padding(24).Radius(18).Gap(16).
			Background(p.bg).Border(1, p.hairline).Shadow(0, 24, 60, -12, style.RGBA(0, 0, 0, 0.4)).
			Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.94}, Exit: &ui.Motion{Scale: 0.96}})
		title, action := T("New Playlist"), T("Create")
		if d.rename != "" {
			title, action = T("Rename Playlist"), T("Save")
		}
		if d.busy {
			action = T("Creating…")
		}
		ui.Text(title).Style(style.FontSize(17), style.FontWeight(700))
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.name in a *ui.Signal and pass it
		in := ui.TextInput(&d.name).Placeholder(T("Playlist Name")).Key("name").Label(T("Playlist Name")).Style(style.FontSize(14)).AutoFocus()
		in.OnSubmit(func() {
			a.submitName()
		})
		ui.Row().Style(style.Gap(10), style.Justify(style.End)).Children(func() {
			// TODO(mygo 1.0): this handler changes d.open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			pillButton(nil, T("Cancel"), p.hover.Over(p.bg), p.text).Key("cancel").OnClick(func() {
				d.open = false
			})
			ok := pillButton(nil, action, p.accent, p.onAccent).Key("ok")
			if strings.TrimSpace(d.name) == "" {
				// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
				ok.Disabled(true).Style(ui.LiveOpacity(0.5))
			}
			ok.OnClick(func() {
				a.submitName()
			})
		})
	}).Key("playlist-name")

}

// deletePlaylistDialog asks whether to delete a playlist, which can't be
// undone.
func (a *app) deletePlaylistDialog() {
	c := ui.Current()
	p := a.pal
	d := &a.deleting
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep d.open in a *ui.Signal and pass it
	ui.DialogBase(&d.open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		panel.Style(style.Width(360)).Padding(24).Radius(18).Gap(8).
			Background(p.bg).Border(1, p.hairline).Shadow(0, 24, 60, -12, style.RGBA(0, 0, 0, 0.4)).
			Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.94}, Exit: &ui.Motion{Scale: 0.96}})
		ui.Text(T("Delete Playlist")).Style(style.FontSize(17), style.FontWeight(700))
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(Tf("Delete the playlist “%s”? This can't be undone.", d.name)).Style(style.FontSize(13), style.TextColor(p.muted), style.LineHeight(1.45))
		ui.Row().Style(style.Gap(10), style.Justify(style.End), style.Margin(8, 0, 0, 0)).Children(func() {
			// TODO(mygo 1.0): this handler changes d.open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			pillButton(nil, T("Cancel"), p.hover.Over(p.bg), p.text).Key("cancel").OnClick(func() {
				d.open = false
			})
			pillButton(nil, T("Delete"), p.accent, p.onAccent).Key("ok").OnClick(func() {
				a.deleteChosen()
			})
		})
	}).Key("playlist-delete")

}

package app

import (
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// The listener's own playlists: making them, renaming them, deleting them,
// and adding songs to them, taking songs out or moving them; and saving
// others'. What a source can't do isn't offered.

// nameDialog asks for a playlist's name: a new one's, or one's new name.
type nameDialog struct {
	open   *ui.Signal[bool]
	name   string
	rename string           // the playlist renamed, or "" to make one
	add    *music.Track     // the song to add to the playlist made, if any
	busy   *ui.Signal[bool] // the source is making the playlist
	offer  *collectionOffer
	batch  []music.Track
	valid  func() bool
}

// deleteDialog asks whether to delete one of the listener's playlists.
type deleteDialog struct {
	open *ui.Signal[bool]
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

// 完整的账号歌单优先，旧详情的 Saved 不能让已取消的收藏重新出现。
func (a *app) isSaved(pl *music.Playlist) bool {
	return (!a.mineLoaded && pl.Saved) || slices.ContainsFunc(a.saved, func(s music.Playlist) bool { return s.ID == pl.ID })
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
	if old := a.collectionJob(lib, "", id); old != nil && (old.state == collectChecking || old.state == collectWriting || old.state == collectWaiting && !old.paused) {
		return
	}
	if lib.savingPl[id] {
		return
	}
	if lib.savingPl == nil {
		lib.savingPl = map[string]bool{}
	}
	lib.savingPl[id] = true
	epoch := lib.pageEpoch
	lib.mineRev++
	save := !a.isSaved(&pl)
	at := lib.setSaved(pl, save, 0)
	bump(a.pageRev)
	finish := func(err error) {
		if !a.libraryCurrent(lib, epoch) {
			return
		}
		lib.mineRev++
		delete(lib.savingPl, id)
		if err != nil {
			lib.setSaved(pl, !save, max(at, 0))
			bump(a.pageRev)
			a.actionFailed(lib, err, T("That didn't work. Try again later."), "Save Playlist")
			return
		}
		if !save {
			if j := a.collectionJob(lib, "", id); j != nil {
				j.row.jobs = nil
				bump(a.aiRev)
			}
		}
		if save && !slices.ContainsFunc(lib.saved, func(item music.Playlist) bool { return item.ID == id }) {
			lib.setSaved(pl, true, 0)
			bump(a.pageRev)
		}
		a.sourceResult(lib, "Save Playlist", nil)
	}
	if save {
		r := a.collectionRow(lib, music.Track{}, pl)
		if old := a.collectionJob(lib, "", id); old != nil && (old.state == collectFailed || old.paused) {
			old.finish = finish
			a.retryCollection(old)
			return
		}
		a.enqueueCollection(&collectionWrite{row: r, pid: id, name: pl.Name, perform: func() error { return lib.src.SavePlaylist(id, true) }, finish: finish})
		return
	}
	go func() { err := lib.src.SavePlaylist(id, false); a.post(func() { finish(err) }) }()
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
	lib.mineRev++
	rev := lib.mineRev
	epoch := lib.pageEpoch
	go func() {
		lists, err := lib.src.Playlists()
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) || lib.mineRev != rev || len(lib.savingPl) != 0 {
				return
			}
			if err != nil {
				a.problem(lib, err, T("Couldn't load your playlists"), "Playlists")
				// 已有列表留着，提示里给重试入口。
				if len(lib.mine)+len(lib.saved) > 0 {
					a.refreshFailed(a.route, T("Couldn't refresh your playlists"), func() { a.loadMine(lib) })
				}
				return
			}
			a.sourceResult(lib, "Playlists", err)
			var mine, saved []music.Playlist
			for _, pl := range lists {
				if pl.Mine {
					mine = append(mine, pl)
				} else {
					saved = append(saved, pl)
				}
			}
			// 音源说的和眼前的一样：侧栏不动。
			if lib.mineLoaded && reflect.DeepEqual(lib.mine, mine) && reflect.DeepEqual(lib.saved, saved) {
				return
			}
			lib.mineLoaded = true
			lib.mine, lib.saved = mine, saved
			a.syncPlaylistIndex(lib)
			a.checkLikedCounts(lib)
			// 首页和歌单独立返回，不能依赖首页恰好最后刷新侧栏。
			if lib == a.library || a.inSettings() {
				bump(a.pageRev)
			}
		})
	}()
}

// 已有完整资料只核对云端顺序，缺少资料的歌单沿用原回源路径。
func (a *app) finishPlaylistEdit(lib *library, id string, added bool) {
	if row := lib.membership(id); row.complete() && row.hasTracks() {
		if lib.orderSource() != nil {
			lib.locations.opened[id] = true
			a.checkPlaylistIndex(lib, false)
		}
		bump(a.pageRev)
	} else if added {
		a.playlistChanged(lib, id)
	} else {
		a.loadMine(lib)
	}
}

// playlistChanged forgets what was loaded of playlist id, which its source
// changed: loaded anew if shown, and the sidebar's covers with it.
func (a *app) playlistChanged(lib *library, id string) {
	// 未知曲目集合的外部写入不能再从旧详情恢复。
	if lib.membership(id) != nil {
		a.saveMembership(lib, id, &playlistMembership{Total: -1})
	}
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
	open := ensureSignal(&a.naming.open)
	a.naming = nameDialog{open: open, add: tr}
	open.Set(true)
}

// startRename asks for a new name for the listener's playlist pl.
func (a *app) startRename(pl *music.Playlist) {
	open := ensureSignal(&a.naming.open)
	a.naming = nameDialog{open: open, name: pl.Name, rename: pl.ID}
	open.Set(true)
}

// submitName makes the playlist named, or renames one: at once in the app,
// as its source may refuse, when renaming.
func (a *app) submitName() {
	d := &a.naming
	name := strings.TrimSpace(d.name)
	lib := a.library
	busy := ensureSignal(&d.busy)
	if d.valid != nil && !d.valid() {
		d.open.Set(false)
		a.say(T("The playlist changed. Open it again."))
		return
	}
	if name == "" || busy.Peek() {
		return
	}
	if d.rename != "" {
		id := d.rename
		ensureSignal(&d.open).Set(false)
		pl := a.editable(id)
		if pl == nil || pl.Name == name {
			return
		}
		old := pl.Name
		lib.setPlaylistName(id, name)
		bump(a.pageRev)
		go func() {
			err := lib.src.RenamePlaylist(id, name)
			a.post(func() {
				if err != nil {
					lib.setPlaylistName(id, old)
					bump(a.pageRev)
					a.actionFailed(lib, err, T("Couldn't rename the playlist. Try again later."), "Rename Playlist")
				} else {
					a.sourceResult(lib, "Rename Playlist", nil)
				}
			})
		}()
		return
	}
	busy.Set(true)
	add, offer, account := d.add, d.offer, lib.listener()
	batch, epoch := d.batch, lib.pageEpoch
	if offer != nil && (lib != offer.lib || !offer.valid()) {
		busy.Set(false)
		return
	}
	go func() {
		pl, err := answered(lib.src.CreatePlaylist(name))
		a.post(func() {
			busy.Set(false)
			if lib.listener() != account || len(batch) > 0 && (lib != a.library || !a.libraryCurrent(lib, epoch)) {
				return
			}
			if err != nil {
				a.actionFailed(lib, err, T("Couldn't create the playlist. Try again later."), "Create Playlist")
				return
			}
			a.sourceResult(lib, "Create Playlist", err)
			ensureSignal(&a.naming.open).Set(false)
			pl.Mine = true
			lib.mine = slices.Insert(slices.Clone(lib.mine), 0, *pl)
			pl.Tracks = nil
			lib.playlists[pl.ID] = pl
			a.open(route{page: pagePlaylist, src: lib.id, id: pl.ID})
			if len(batch) > 0 {
				a.batchPlaylistTracks(lib, pl.ID, batch, false)
			} else if add != nil {
				a.addToWithLearning(lib, pl.ID, add, offer == nil || offer.remember)
			}
		})
	}()
}

// confirmDelete asks whether to delete the listener's playlist pl.
func (a *app) confirmDelete(pl *music.Playlist) {
	open := ensureSignal(&a.deleting.open)
	a.deleting = deleteDialog{open: open, id: pl.ID, name: pl.Name}
	open.Set(true)
}

// deleteChosen deletes the playlist the dialog asked about: at once from
// the sidebar, leaving its page, and then with its source, which may refuse:
// it comes back then.
func (a *app) deleteChosen() {
	id := a.deleting.id
	lib := a.library
	ensureSignal(&a.deleting.open).Set(false)
	i := slices.IndexFunc(lib.mine, func(pl music.Playlist) bool { return pl.ID == id })
	if i < 0 {
		return
	}
	pl := lib.mine[i]
	lib.mine = slices.Delete(slices.Clone(lib.mine), i, i+1)
	bump(a.pageRev)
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
	epoch, listener := lib.pageEpoch, lib.listener()
	go func() {
		err := lib.src.DeletePlaylist(id)
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) || lib.listener() != listener {
				return
			}
			if err != nil {
				lib.mine = slices.Insert(slices.Clone(lib.mine), min(i, len(lib.mine)), pl)
				bump(a.pageRev)
				a.actionFailed(lib, err, T("Couldn't delete the playlist. Try again later."), "Delete Playlist")
				return
			}
			a.sourceResult(lib, "Delete Playlist", err)
			delete(lib.playlists, id)
			delete(lib.plMembers, id)
			if lib.locations != nil && lib.locations.listener == lib.listener() {
				a.saveMembership(lib, id, nil)
			}
			a.say(T("Playlist deleted"))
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
	a.addToWithLearning(lib, pid, tr, true)
}

func (a *app) addToWithLearning(lib *library, pid string, tr *music.Track, remember bool) {
	if !remember || !a.settings.AIEnabled || !a.settings.AISmartCollection || a.settings.AIStopLearning {
		a.addToThen(lib, pid, tr, nil)
		return
	}
	listener, track, name := lib.listener(), *tr, pid
	for _, pl := range lib.mine {
		if pl.ID == pid {
			name = pl.Name
			break
		}
	}
	a.addToThen(lib, pid, tr, func(err error) {
		if err == nil && lib.listener() == listener {
			a.rememberChoice(lib, track, pid, name, false)
			a.say(T("Added to the playlist"))
		}
	})
}

// addToThen adds tr and lets done say how it went instead of the default toast.
func (a *app) addToThen(lib *library, pid string, tr *music.Track, done func(error)) {
	a.enqueueSong(lib, pid, tr, false, done)
}

func (a *app) enqueueSong(lib *library, pid string, tr *music.Track, check bool, done func(error)) {
	track := *tr
	if !lib.can("addToPlaylist") || lib.signedOut() || track.Source != "" && track.Source != lib.id {
		if done != nil {
			done(music.ErrUnsupported)
		}
		return
	}
	if old := a.collectionJob(lib, track.ID, pid); old != nil && old.state != collectDone {
		if old.state == collectFailed || old.paused {
			a.retryCollection(old)
		}
		return
	}
	if playlistHasTracks(lib, music.Playlist{ID: pid}, []music.Track{track}) {
		if done != nil {
			done(nil)
		}
		return
	}
	name := pid
	for _, pl := range lib.mine {
		if pl.ID == pid {
			name = pl.Name
			break
		}
	}
	r := a.collectionRow(lib, track, music.Playlist{})
	j := &collectionWrite{row: r, check: check, pid: pid, name: name, perform: func() error { return lib.src.AddToPlaylist(pid, []string{track.ID}) }}
	j.finish = func(err error) {
		if err == nil {
			a.sourceResult(lib, "Add to Playlist", nil)
			a.confirmPlaylistMembers(lib, pid, map[string]bool{track.ID: true}, true, track)
			a.rememberPlaylistAdd(lib, pid)
			a.finishPlaylistEdit(lib, pid, true)
		} else if j.unconfirmed {
			a.actionFailed(lib, err, T("Couldn't verify the playlist. Check the collection queue."), "Check Playlist")
		} else {
			a.actionFailed(lib, err, T("Couldn't add it to the playlist. Try again later."), "Add to Playlist")
		}
		if done != nil {
			done(err)
		} else if err == nil {
			a.say(T("Added to the playlist"))
		}
	}
	a.enqueueCollection(j)
}

// removeFrom takes tr out of the listener's playlist pid, at once in the
// app and then with its source, which may refuse: the song comes back then.
func (a *app) removeFrom(lib *library, pid string, tr *music.Track) {
	a.removeFromThen(lib, pid, tr, nil)
}

func (a *app) removeFromThen(lib *library, pid string, tr *music.Track, removed func()) {
	id, epoch := tr.ID, lib.pageEpoch
	pl := lib.playlists[pid]
	var before []music.Track
	var beforeCount int
	if pl != nil {
		// A new list: the player may be playing the old one.
		before, beforeCount = pl.Tracks, pl.TrackCount
		pl.Tracks = slices.DeleteFunc(slices.Clone(before), func(t music.Track) bool { return t.ID == id })
		pl.TrackCount = max(beforeCount, len(before)) - (len(before) - len(pl.Tracks))
		bump(a.pageRev)
	}
	go func() {
		err := lib.src.RemoveFromPlaylist(pid, []string{id})
		a.post(func() {
			if err != nil {
				if pl != nil && lib.playlists[pid] == pl {
					pl.Tracks, pl.TrackCount = before, beforeCount
					bump(a.pageRev)
				}
				a.actionFailed(lib, err, T("Couldn't remove it from the playlist. Try again later."), "Remove from Playlist")
				return
			}
			a.sourceResult(lib, "Remove from Playlist", err)
			if a.libraryCurrent(lib, epoch) {
				a.confirmPlaylistMember(lib, pid, id, false)
				if j := a.collectionJob(lib, id, pid); j != nil && j.state == collectDone {
					j.row.jobs = slices.DeleteFunc(j.row.jobs, func(v *collectionWrite) bool { return v == j })
					bump(a.aiRev)
				}
			}
			if removed != nil {
				removed()
			}
			a.finishPlaylistEdit(lib, pid, false)
		})
	}()
}

func (a *app) batchAddButton(button ui.Element, tracks []music.Track) {
	lib := a.library
	pid := ""
	if a.route.page == pagePlaylist {
		pid = a.route.id
	}
	hasTarget := slices.ContainsFunc(lib.mine, func(pl music.Playlist) bool { return !pl.Fixed && pl.ID != pid })
	button.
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
	changed := map[string]bool{}
	var firstErr error
	var retry []music.Track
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
			a.collections.batchLib = nil
			defer a.pumpCollections()
			if succeeded > 0 && current {
				a.confirmPlaylistMembers(lib, pid, changed, !remove, tracks...)
				if remove {
					// 只删除服务端确认成功的项，失败项保持原位，不用旧快照覆盖后来编辑。
					if pl := lib.playlists[pid]; pl != nil {
						before := len(pl.Tracks)
						pl.Tracks = slices.DeleteFunc(slices.Clone(pl.Tracks), func(tr music.Track) bool { return changed[tr.ID] })
						pl.TrackCount = max(pl.TrackCount, before) - (before - len(pl.Tracks))
						bump(a.pageRev)
					}
				} else {
					a.rememberPlaylistAdd(lib, pid)
				}
				a.finishPlaylistEdit(lib, pid, !remove)
			}
			message := Tf("Added to playlist: %d succeeded, %d failed", succeeded, failed)
			if remove {
				message = Tf("Removed from playlist: %d succeeded, %d failed", succeeded, failed)
			}
			if firstErr != nil && current {
				a.problem(lib, firstErr, message)
				if len(retry) > 0 {
					// 仅由用户重试未确认成功的添加；切换账号后旧提示不能再写入。
					a.playlistRetry = &ui.Toast{Title: message, Action: T("Retry failed songs"), Timeout: 10 * time.Second, OnAction: func() {
						if !a.libraryCurrent(lib, epoch) || lib.listener() != listener || lib != a.library || a.editable(pid) == nil {
							a.say(T("The playlist changed. Open it again."))
							return
						}
						a.batchPlaylistTracks(lib, pid, retry, false)
					}}
					bump(a.toastRev)
					return
				}
			}
			a.say(message)
			return
		}
		// 排队时可能已经由单曲入口成功添加。跳过已确认的项，不重复提交。
		for !remove && at < len(tracks) && playlistHasTracks(lib, music.Playlist{ID: pid}, tracks[at:at+1]) {
			at++
			succeeded++
		}
		if at == len(tracks) {
			next()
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
					if !remove && (tr.Source == "" || tr.Source == lib.id) {
						retry = append(retry, tr)
					}
					if firstErr == nil {
						firstErr = err
					}
				} else {
					succeeded++
					changed[tr.ID] = true
					if a.libraryCurrent(lib, epoch) && lib.listener() == listener {
						lib.setMember(pid, tr.ID, !remove)
					}
				}
				next()
			})
		}()
	}
	a.collections.batchLib, a.collections.startBatch = lib, next
	a.pumpCollections()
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
	bump(a.pageRev)
	go func() {
		err := lib.src.MovePlaylistTrack(pid, from, to)
		a.post(func() {
			if err != nil {
				if lib.playlists[pid] == pl {
					pl.Tracks = before
					bump(a.pageRev)
				}
				a.actionFailed(lib, err, T("Couldn't move the song. Try again later."), "Move Playlist Track")
			} else {
				a.sourceResult(lib, "Move Playlist Track", nil)
				if lib.playlists[pid] == pl && sameList(pl.Tracks, moved) {
					a.indexPlaylistDetail(lib, pl)
					if lib.orderSource() != nil && lib.membership(pid) != nil {
						lib.locations.opened[pid], lib.locations.refresh[pid] = true, true
						a.checkPlaylistIndex(lib, false)
					}
				}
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
	if lib.can("removeFromPlaylist") {
		m.Item(T("Remove from Playlist")).Icon(menuIcon(iconTrash)).OnClick(func() {
			a.removeFrom(lib, pid, tr)
		})
	}
	if lib.can("movePlaylistTrack") {
		up, down := playlistTrackMoves(mine, tr.ID)
		if up {
			m.Item(T("Move Up")).Icon(menuIcon(iconUpDown)).OnClick(func() {
				a.moveTrack(lib, pid, tr, -1)
			})
		}
		if down {
			m.Item(T("Move Down")).Icon(menuIcon(iconUpDown)).OnClick(func() {
				a.moveTrack(lib, pid, tr, 1)
			})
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
	p := a.pal
	d := &a.naming
	a.dialog(ensureSignal(&d.open), func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		panel.Style(style.Width(360), style.Padding(24), style.Radius(18), style.Gap(16),
			style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline), style.Shadow(style.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: style.RGBA(0, 0, 0, 0.4)})).Style(style.Enter(style.Scale(0.94)), style.Exit(style.Scale(0.96)), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
		title, action := T("New Playlist"), T("Create")
		if len(d.batch) > 0 {
			action = Tf("Create and add %s", i18n.Songs(len(d.batch)))
		}
		if d.rename != "" {
			title, action = T("Rename Playlist"), T("Save")
		}
		busy := ensureSignal(&d.busy)
		ui.Text(title).Style(style.FontSize(17), style.FontWeight(700))
		name := ui.NewSignal(d.name)
		in := ui.TextInput(name).OnChange(func() { d.name = name.Peek() })
		in.Placeholder(T("Playlist Name")).Key("name").Label(T("Playlist Name")).Style(style.FontSize(14)).AutoFocus()
		in.OnSubmit(func() {
			a.submitName()
		})
		ui.Row().Style(style.Gap(10), style.Justify(style.End)).Children(func() {
			pillButton(nil, T("Cancel"), p.hover.Over(p.bg), p.text).Key("cancel").OnClick(func() {
				ensureSignal(&d.open).Set(false)
			})
			ok := pillButtonDyn(nil, func() string {
				if busy.Get() {
					return T("Creating…")
				}
				return action
			}, p.accent, p.onAccent).Key("ok")
			disabled := func() bool { return strings.TrimSpace(name.Get()) == "" || busy.Get() }
			ok.Disabled(disabled).Style(style.Disabled(style.Opacity(0.5)))
			ok.OnClick(func() {
				a.submitName()
			})
		})
	})

}

// deletePlaylistDialog asks whether to delete a playlist, which can't be
// undone.
func (a *app) deletePlaylistDialog() {
	p := a.pal
	d := &a.deleting
	a.dialog(ensureSignal(&d.open), func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		panel.Style(style.Width(360), style.Padding(24), style.Radius(18), style.Gap(8),
			style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline), style.Shadow(style.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: style.RGBA(0, 0, 0, 0.4)})).Style(style.Enter(style.Scale(0.94)), style.Exit(style.Scale(0.96)), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
		ui.Text(T("Delete Playlist")).Style(style.FontSize(17), style.FontWeight(700))
		ui.Text(Tf("Delete the playlist “%s”? This can't be undone.", d.name)).Style(style.FontSize(13), style.TextColor(p.muted), style.LineHeight(1.45))
		ui.Row().Style(style.Gap(10), style.Justify(style.End), style.Margin(8, 0, 0, 0)).Children(func() {
			pillButton(nil, T("Cancel"), p.hover.Over(p.bg), p.text).Key("cancel").OnClick(func() {
				ensureSignal(&d.open).Set(false)
			})
			pillButton(nil, T("Delete"), p.accent, p.onAccent).Key("ok").Tooltip(Tf("Delete the playlist “%s”? This can't be undone.", d.name)).OnClick(func() {
				a.deleteChosen()
			})
		})
	})

}

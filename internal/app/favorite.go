package app

import (
	"context"
	"maps"
	"slices"
	"strings"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// 零值沿用音源的喜欢接口。指定歌单只能由选择它的账号使用，换号不降级。
type favoriteTarget struct {
	AppOnly  bool   `json:"appOnly,omitempty"`
	Playlist string `json:"playlist,omitempty"`
	Account  string `json:"account,omitempty"`
}

func (a *app) favoriteTarget(lib *library, tr *music.Track) favoriteTarget {
	if lib == nil || lib.id == local.ID || isBooks(lib) || tr.ShowID != "" {
		return favoriteTarget{}
	}
	return a.settings.FavoriteTargets[lib.id]
}

// 队列的 Source 和 ID 是原曲身份。只有未标来源的页面曲目才沿用当前库。
func (a *app) favoriteLib(tr *music.Track) *library {
	if tr == nil || strings.TrimSpace(tr.ID) == "" {
		return nil
	}
	if tr.Source == "" {
		return a.library
	}
	return a.libOf(tr.Source)
}

func (a *app) canFavorite(lib *library, tr *music.Track) bool {
	return lib != nil && (lib.canLike(tr) || a.favoriteTarget(lib, tr) != (favoriteTarget{}))
}

func (lib *library) favoriteScope() string { return lib.id + "\x00" + lib.listener() }

func (a *app) favoriteStatus(lib *library, tr *music.Track) (bool, bool) {
	if lib == nil {
		return false, false
	}
	target := a.favoriteTarget(lib, tr)
	if target.AppOnly {
		_, ok := a.settings.AppFavorites[lib.favoriteScope()][tr.ID]
		return ok, !lib.accountUnknown()
	}
	if pid := target.Playlist; pid != "" {
		lib.membersRev.Get()
		if target.Account == "" || target.Account != lib.listener() {
			return false, false
		}
		if w := lib.favoriteWrites[tr.ID]; w != nil && w.target == target {
			return w.on, true
		}
		found := playlistHasTracks(lib, music.Playlist{ID: pid}, []music.Track{*tr})
		return found, found || lib.membership(pid).complete()
	}
	liked, known := lib.liked[tr.ID]
	return liked, (known || lib.likedComplete()) && !lib.likesPending[tr.ID] && !lib.likesFailed[tr.ID]
}

func (lib *library) favoriteAccountReady() bool {
	if lib.id == local.ID {
		return true
	}
	return !lib.accountBusy && !lib.accountFailed && !lib.accountUnknown() && !lib.needsSetup && !lib.needsSignIn && !lib.signedOut() && (!lib.can("account") || lib.listener() != "")
}

func (lib *library) supportsFavoritePlaylist() bool {
	return lib.can("playlists") && lib.can("playlist") && lib.can("addToPlaylist") && lib.can("removeFromPlaylist") && lib.can("account")
}

func favoriteWritable(lists []music.Playlist, pid string) bool {
	return strings.TrimSpace(pid) != "" && slices.ContainsFunc(lists, func(pl music.Playlist) bool { return pl.ID == pid && pl.Mine && !pl.Fixed })
}

func (lib *library) favoritePlaylistReady(target favoriteTarget) bool {
	return lib.supportsFavoritePlaylist() && lib.favoriteAccountReady() && target.Account != "" && target.Account == lib.listener() && strings.TrimSpace(target.Playlist) != "" && ((!lib.mineLoaded && len(lib.mine) == 0) || favoriteWritable(lib.mine, target.Playlist))
}

func (a *app) saveAppFavorite(lib *library, tr music.Track, on bool) error {
	next := a.settings
	scope := lib.favoriteScope()
	next.AppFavorites = maps.Clone(next.AppFavorites)
	if next.AppFavorites == nil {
		next.AppFavorites = make(map[string]map[string]music.Track)
	}
	songs := maps.Clone(next.AppFavorites[scope])
	if songs == nil {
		songs = make(map[string]music.Track)
	}
	if on {
		tr.Source, tr.PlaybackID = lib.id, ""
		songs[tr.ID] = tr
	} else {
		delete(songs, tr.ID)
	}
	next.AppFavorites[scope] = songs
	if err := next.save(); err != nil {
		return err
	}
	a.settings.AppFavorites = next.AppFavorites
	bump(a.likesRev)
	if a.route.page == pageAppFavorites && a.library == lib {
		bump(a.pageRev)
	}
	return nil
}

// 同曲只保留最后的意图。每轮写前重新核实成员、歌单权限和账号，失败不补写。
type favoriteWrite struct {
	target favoriteTarget
	on     bool
	// 首次核实前取消添加，不能删除本来就存在的曲目。
	adding bool
	done   func(error)
}

func (a *app) toggleFavorite(lib *library, tr music.Track, quiet bool) {
	liked, _ := a.favoriteStatus(lib, &tr)
	a.writeFavorite(lib, tr, !liked, func(err error) {
		if err != nil && err != context.Canceled && !quiet {
			a.say(T("Couldn't save this favorite. Check your account and favorite destination."))
		}
	})
}

func (a *app) writeFavorite(lib *library, tr music.Track, on bool, done func(error)) {
	target := a.favoriteTarget(lib, &tr)
	if a.favoriteLib(&tr) != lib || lib.accountBusy || lib.accountUnknown() || lib.accountFailed || lib.likeWrites[tr.ID] != nil {
		done(music.ErrUnsupported)
		return
	}
	tr.Source, tr.PlaybackID = lib.id, ""
	if target.AppOnly {
		done(a.saveAppFavorite(lib, tr, on))
		return
	}
	if !lib.favoritePlaylistReady(target) {
		done(music.ErrUnsupported)
		return
	}
	if pending := lib.favoriteWrites[tr.ID]; pending != nil {
		if pending.target != target {
			done(music.ErrUnsupported)
			return
		}
		old := pending.done
		pending.on, pending.done = on, done
		old(context.Canceled)
		bump(a.likesRev)
		return
	}
	w := &favoriteWrite{target: target, on: on, adding: on, done: done}
	lib.favoriteWrites[tr.ID] = w
	bump(a.likesRev)
	a.sendFavorite(lib, tr, w)
}

func (a *app) sendFavorite(lib *library, tr music.Track, w *favoriteWrite) {
	id, pid, epoch := tr.ID, w.target.Playlist, lib.pageEpoch
	current := func() bool {
		if a.quitting || !a.libraryCurrent(lib, epoch) || lib.favoriteWrites[id] != w || a.favoriteTarget(lib, &tr) != w.target || !lib.favoritePlaylistReady(w.target) {
			return false
		}
		job := a.collectionJob(lib, id, pid)
		return job == nil || job.state == collectDone
	}
	finish := func(err error) {
		if lib.favoriteWrites[id] == w {
			delete(lib.favoriteWrites, id)
			bump(a.likesRev)
		}
		w.done(err)
	}
	if !current() {
		finish(music.ErrUnsupported)
		return
	}
	paged := lib.can("playlistTracks")
	src := lib.src
	go func() {
		job := collectionWrite{row: &collectionRow{lib: lib, track: tr}, pid: pid}
		present, err := job.verify(paged)
		if err == nil {
			var lists []music.Playlist
			lists, err = src.Playlists()
			if err == nil && !favoriteWritable(lists, pid) {
				err = music.ErrUnsupported
			}
		}
		if err == nil {
			var acc *music.Account
			acc, err = src.Account()
			if err == nil && (acc == nil || acc.ID != w.target.Account) {
				err = music.ErrSignIn
			}
		}
		a.post(func() {
			if err != nil {
				finish(err)
				return
			}
			if !current() {
				finish(music.ErrUnsupported)
				return
			}
			on := w.on
			if w.adding && !on && present {
				a.confirmPlaylistMembers(lib, pid, map[string]bool{id: true}, true, tr)
				finish(nil)
				return
			}
			w.adding = false
			settle := func(err error) {
				if err != nil {
					finish(err)
					return
				}
				if !current() {
					finish(music.ErrUnsupported)
					return
				}
				a.confirmPlaylistMembers(lib, pid, map[string]bool{id: true}, on, tr)
				if !on {
					// 之前 AI 添加留下的撤销回执不能再删除日后重新收藏的歌曲。
					if j := a.collectionJob(lib, id, pid); j != nil && j.state == collectDone {
						j.row.jobs = slices.DeleteFunc(j.row.jobs, func(v *collectionWrite) bool { return v == j })
						bump(a.aiRev)
					}
					if row := lib.membership(pid); row.hasTracks() {
						a.showIndexedPlaylist(lib, pid, row)
					}
				}
				if present != on {
					a.finishPlaylistEdit(lib, pid, on)
				}
				if w.on != on {
					a.sendFavorite(lib, tr, w)
					return
				}
				finish(nil)
				if on && !present {
					a.autoSuggestPlaylist(lib, tr)
				}
			}
			if on == present {
				settle(nil)
				return
			}
			send := src.AddToPlaylist
			if !on {
				send = src.RemoveFromPlaylist
			}
			go func() { err := send(pid, []string{id}); a.post(func() { settle(err) }) }()
		})
	}()
}

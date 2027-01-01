package app

import "mygo-music/internal/music"

var iconHeartChecking = strokeIcon(`<path d="M19 14c1.5-1.5 3-3.2 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.8 0-3 .5-4.5 2-1.5-1.5-2.7-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4 3 5.5l7 7zM8 11h.1M12 11h.1M16 11h.1"/>`)

// 扫描尚未覆盖当前歌时，未核实的空心不是取消或添加的依据。
func (a *app) heartUnconfirmed(lib *library, tr *music.Track) bool {
	if a.favoriteTarget(lib, tr) != (favoriteTarget{}) {
		return false
	}
	if tr.ShowID != "" || !lib.can("isLiked") || lib.signedOut() || lib.likeWrites[tr.ID] != nil || !sameTrack(tr, a.pl.Current()) {
		return false
	}
	c := &lib.likedCache
	if !c.reading && !c.ready && !lib.likedPaged.loading && !c.scanActive && !c.scanPaused && c.scanErr == nil && !lib.accountBusy {
		return false
	}
	if lib.likedComplete() {
		return false
	}
	if lib.likedCache.reading || lib.accountUnknown() {
		return true
	}
	_, known := lib.liked[tr.ID]
	return !known || lib.likesPending[tr.ID] || lib.likesFailed[tr.ID]
}

// 每次只为当前播放项留一个待核实的点击；失败或换歌都不自动补写。
func (a *app) deferHeartClick(lib *library, tr *music.Track) bool {
	if !a.heartUnconfirmed(lib, tr) {
		return false
	}
	if lib.accountUnknown() {
		a.say(T("Checking…"))
		return true
	}
	copyTrack := *tr
	lib.pendingHeart = &copyTrack
	if lib.likedCache.reading {
		// 账号已确认，等磁盘读取完成再决定是否需要单独问音源。
		return true
	}
	if lib.likesFailed[tr.ID] {
		delete(lib.liked, tr.ID)
		delete(lib.likesFailed, tr.ID)
	}
	a.askLiked(lib, []string{tr.ID})
	return true
}

func (a *app) finishHeartClick(lib *library, id string, success bool) {
	tr := lib.pendingHeart
	if tr == nil || tr.ID != id {
		return
	}
	lib.pendingHeart = nil
	if !success {
		a.say(T("Could not confirm like status"))
		return
	}
	if !a.quitting && sameTrack(tr, a.pl.Current()) && a.libOf(lib.id) == lib && lib.canLike(tr) && !lib.signedOut() && lib.likeWrites[id] == nil {
		a.setLike(lib, *tr, !lib.liked[id], false)
	}
}

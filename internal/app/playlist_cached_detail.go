package app

import (
	"slices"
	"time"

	"mygo-music/internal/music"
)

func (lib *library) playlistSummary(id string) *music.Playlist {
	for _, lists := range [][]music.Playlist{lib.mine, lib.saved} {
		for i := range lists {
			if lists[i].ID == id && !lists[i].Fixed {
				return &lists[i]
			}
		}
	}
	return nil
}

// 兼容早期只有归属 ID 的缓存。旧索引仍用于判断收藏，但不能冒充可展示的歌曲列表。
func (row *playlistMembership) hasTracks() bool {
	return row != nil && row.Total >= 0 && len(row.Tracks) == len(row.IDs) && (row.Offset == 0 || len(row.Tracks) > 0)
}

func (idx *playlistIndex) targets(lib *library) []music.Playlist {
	var out []music.Playlist
	for _, list := range [][]music.Playlist{lib.mine, lib.saved} {
		for _, pl := range list {
			if pl.ID != "" && !pl.Fixed && (idx.opened[pl.ID] || lib.indexWanted && pl.Mine) {
				out = append(out, pl)
			}
		}
	}
	return out
}

// 详情、收藏核对和播放共用同一份快照。展示用副本，避免乐观移除修改正在落盘的切片。
func (a *app) showIndexedPlaylist(lib *library, pid string, row *playlistMembership) {
	idx := lib.locations
	if !row.hasTracks() || !idx.opened[pid] {
		return
	}
	summary := lib.playlistSummary(pid)
	if summary == nil {
		return
	}
	pl := lib.playlists[pid]
	if pl == nil {
		copy := *summary
		pl = &copy
		lib.playlists[pid] = pl
	}
	// 页内搜索和推荐区持有详情指针；保持对象不变，只替换曲目切片。
	pl.Tracks, pl.TrackCount = slices.Clone(row.Tracks), row.Total
	lib.plAt[pid] = time.Now()
	delete(lib.loadingPl, pid)
	delete(lib.plErr, pid)
	if play, waiting := idx.deferred[pid]; waiting {
		delete(idx.deferred, pid)
		if play && len(pl.Tracks) > 0 {
			a.playQueueFromRoute(route{page: pagePlaylist, src: lib.id, id: pid}, pl.Name, pl.Tracks, firstPlayable(pl.Tracks))
		}
	}
	if a.library == lib && a.route.page == pagePlaylist && a.route.id == pid {
		if s := &a.localSearch; s.playlist == pl {
			s.nextOffset, s.noMore, s.moreErr = 0, row.complete(), ""
			bump(s.results)
		}
		bump(a.pageRev)
	}
}

// 只主动读用户进入的自建或已收藏歌单；公开搜索结果不常驻本机。
func (a *app) openIndexedPlaylist(lib *library, id string, play bool) bool {
	if lib.listener() == "" || lib.signedOut() || lib.accountUnknown() || lib.playlistSummary(id) == nil || !lib.can("playlist") {
		return false
	}
	started := time.Now()
	idx := a.preparePlaylistIndex(lib)
	idx.opened[id] = true
	row := idx.rows[id]
	if !idx.loading && !row.hasTracks() && lib.playlists[id] != nil && lib.playlists[id].TrackCount > len(lib.playlists[id].Tracks) {
		a.indexPlaylistDetail(lib, lib.playlists[id])
		row = idx.rows[id]
	}
	if idx.loading || idx.fetching == id && !row.hasTracks() {
		idx.deferred[id] = idx.deferred[id] || play
		lib.loadingPl[id] = true
		return true
	}
	if !row.hasTracks() {
		return false
	}
	if lib.playlists[id] == nil {
		a.showIndexedPlaylist(lib, id, row)
	}
	traceCollection(lib, "playlist.page", "memory", 0, len(row.Tracks), started, true)
	if needsArtworkRepair(lib, row.Artwork, row.Tracks) && (row.Pending == nil || !row.Pending.Artwork) && idx.fetching != id {
		// 只在进入该歌单时修复，不因打开收藏位置而重查所有歌单。
		idx.refresh[id], idx.full[id] = true, true
	}
	if row.complete() && lib.orderSource() != nil && (row.Order != orderKey(lib.playlistSummary(id)) || len(row.Edits) > 0) {
		idx.refresh[id] = true
	}
	if !row.complete() || idx.refresh[id] || row.Pending != nil {
		if !idx.busy && idx.err == nil {
			a.checkPlaylistIndex(lib, false)
		}
	}
	if play {
		pl := lib.playlists[id]
		a.playQueueFromRoute(route{page: pagePlaylist, src: lib.id, id: id}, pl.Name, pl.Tracks, firstPlayable(pl.Tracks))
	}
	return true
}

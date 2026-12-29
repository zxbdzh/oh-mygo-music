package app

import (
	"time"

	"mygo-music/internal/music"
)

func (lib *library) orderSource() music.PlaylistOrderSource {
	if !lib.can("playlistOrder") || lib.listener() == "" || lib.signedOut() || lib.accountUnknown() {
		return nil
	}
	source, _ := lib.src.(music.PlaylistOrderSource)
	return source
}

func (lib *library) likedOrderList() *music.Playlist {
	if lib.orderSource() != nil {
		for i := range lib.mine {
			if lib.mine[i].Fixed && lib.neteaseLikedPlaylist(lib.mine[i].ID) {
				return &lib.mine[i]
			}
		}
	}
	return nil
}

// 没有版本号的音源仍记住已核对过的列表，避免每次打开都取一遍详情。
func orderKey(pl *music.Playlist) string {
	return pl.ID + "\x00" + pl.OrderRevision
}

// 只用云端有序 ID 决定位置。旧曲复用本机资料；缺曲、重复、跨音源或不完整回包都不能发布。
func (lib *library) orderedTracks(source music.PlaylistOrderSource, pid string, old []music.Track, liked bool) ([]music.Track, error) {
	byID := make(map[string]music.Track, len(old))
	known := make([]string, 0, len(old))
	for _, tr := range old {
		if tr.ID != "" && (tr.Source == "" || tr.Source == lib.id) {
			known = append(known, tr.ID)
			byID[tr.ID] = tr
		}
	}
	start := time.Now()
	order, err := answered(source.PlaylistOrder(pid, known, liked))
	if err != nil {
		traceCollection(lib, "playlist.order", "plugin", 0, 0, start, false)
		return nil, err
	}
	if order.IDs == nil {
		return nil, errNoAnswer
	}
	for _, tr := range order.Tracks {
		if tr.ID == "" || tr.Source != "" && tr.Source != lib.id {
			return nil, errNoAnswer
		}
		byID[tr.ID] = tr
	}
	out := make([]music.Track, 0, len(order.IDs))
	for _, id := range order.IDs {
		tr, ok := byID[id]
		if !ok {
			return nil, errNoAnswer
		}
		out = append(out, tr)
		delete(byID, id)
	}
	traceCollection(lib, "playlist.order", "plugin", 0, len(order.Tracks), start, true)
	return out, nil
}

// 有变更标记时即使总数相同也要重排；旧版缓存首次打开时校正一次。
func (a *app) checkLikedOrder(lib *library) {
	pl := lib.likedOrderList()
	c := &lib.likedCache
	if pl == nil || !c.ready || c.order == orderKey(pl) || c.refreshPending || lib.likedPaged.more {
		return
	}
	c.stale, c.growthTotal = true, 0
	if a.library == lib && a.route.page == pageLiked && c.scanErr == nil {
		a.freshenLiked(lib)
	}
}

func orderReflectsEdits(tracks []music.Track, edits map[string]likedOverride) bool {
	if len(edits) == 0 {
		return true
	}
	seen := make(map[string]bool, len(tracks))
	for _, tr := range tracks {
		seen[tr.ID] = true
	}
	for id, edit := range edits {
		if seen[id] != edit.Liked {
			return false
		}
	}
	return true
}

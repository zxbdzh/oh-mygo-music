package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"

	"mygo-music/internal/music"
)

// Offset 是音源已返回的行数，不是去重后的 ID 数。只在读完后才能确认某首歌不在歌单里。
type playlistMembership struct {
	IDs           map[string]bool
	Offset, Total int
	Summary       int // 上次侧栏给出的数量；有些音源不给或与详情统计口径不同。
}

func (m *playlistMembership) complete() bool { return m != nil && m.Offset == m.Total }

type playlistIndex struct {
	listener string
	rows     map[string]*playlistMembership
	loading  bool
	busy     bool
	failed   map[string]bool
}

func (lib *library) membership(pid string) *playlistMembership {
	if idx := lib.locations; idx != nil && idx.listener == lib.listener() {
		return idx.rows[pid]
	}
	return nil
}

func (a *app) playlistIndexDir(lib *library) string {
	// 账号未确认时不读写共享目录，音源和账号共同决定缓存归属。
	if a.settings.path == "" || lib.listener() == "" {
		return ""
	}
	key := sha256.Sum256([]byte(lib.id + "\x00" + lib.listener()))
	return filepath.Join(filepath.Dir(a.settings.path), "playlist-members-v1", fmt.Sprintf("%x", key))
}

func membershipPath(dir, pid string) string {
	return filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(pid))))
}

// 每次只写变化的歌单。与歌词收藏一样串行落盘，快速增删时旧结果不能覆盖新结果。
func (a *app) saveMembership(lib *library, pid string, row *playlistMembership) {
	lib.locations.rows[pid] = row
	dir := a.playlistIndexDir(lib)
	if dir == "" {
		return
	}
	a.writePlaylistCache(membershipPath(dir, pid), func() ([]byte, error) { return json.Marshal(row) })
}

func (a *app) writePlaylistCache(path string, encode func() ([]byte, error)) {
	prev, done := a.playlistWriting, make(chan struct{})
	a.playlistWriting = done
	go func() {
		defer close(done)
		if prev != nil {
			<-prev
		}
		data, err := encode()
		if err == nil {
			err = atomicWrite(path, data)
		}
		if err != nil {
			log.Printf("playlist cache: %v", err)
		}
	}()
}

// 歌单列表和账号可按任意顺序返回。预热只读本机；首次打开单曲选择器才补查音源。
func (a *app) preparePlaylistIndex(lib *library) *playlistIndex {
	if idx := lib.locations; idx != nil && idx.listener == lib.listener() {
		return idx
	}
	idx := &playlistIndex{listener: lib.listener(), rows: make(map[string]*playlistMembership)}
	lib.locations = idx
	dir := a.playlistIndexDir(lib)
	if dir == "" || len(lib.mine) == 0 {
		return idx
	}
	var ids []string
	for _, pl := range lib.mine {
		if !pl.Fixed {
			ids = append(ids, pl.ID)
		}
	}
	idx.loading = true
	prev := a.playlistWriting
	go func() {
		if prev != nil {
			<-prev
		}
		rows := make(map[string]*playlistMembership)
		for _, pid := range ids {
			data, err := os.ReadFile(membershipPath(dir, pid))
			var row playlistMembership
			if err == nil && json.Unmarshal(data, &row) == nil && row.IDs != nil && row.Offset >= len(row.IDs) && row.Total >= row.Offset {
				rows[pid] = &row
			}
		}
		a.post(func() {
			if lib.locations != idx || idx.listener != lib.listener() || a.quitting {
				return
			}
			idx.loading = false
			for pid, row := range rows {
				// 本机读取期间已经返回的详情、增删或删除结果优先。
				if _, changed := idx.rows[pid]; !changed {
					idx.rows[pid] = row
				}
			}
			a.syncPlaylistIndex(lib)
			bump(lib.membersRev)
		})
	}()
	return idx
}

func (a *app) syncPlaylistIndex(lib *library) {
	if !lib.can("playlist") || !lib.can("addToPlaylist") || lib.signedOut() || lib.accountUnknown() || !lib.mineLoaded && len(lib.mine) == 0 {
		return
	}
	idx := a.preparePlaylistIndex(lib)
	for _, pl := range lib.mine {
		row := idx.rows[pl.ID]
		if row != nil && row.Total == pl.TrackCount && row.Summary != pl.TrackCount {
			updated := *row
			updated.Summary = pl.TrackCount
			a.saveMembership(lib, pl.ID, &updated)
		}
		if row != nil && row.Total >= 0 && row.Summary != pl.TrackCount && row.Total != pl.TrackCount {
			// 摘要变化后旧偏移和旧详情都不再可信，只重查这一张。
			a.saveMembership(lib, pl.ID, &playlistMembership{Total: -1})
			delete(lib.plMembers, pl.ID)
		}
	}
	if lib.indexWanted && !idx.loading && !idx.busy {
		a.checkPlaylistIndex(lib, false)
	}
}

func (a *app) confirmPlaylistMember(lib *library, pid, id string, added bool) {
	a.confirmPlaylistMembers(lib, pid, map[string]bool{id: true}, added)
}

// 一批只复制和写入一次，避免每成功一首就重写整个大歌单。
func (a *app) confirmPlaylistMembers(lib *library, pid string, ids map[string]bool, added bool) {
	if len(ids) == 0 {
		return
	}
	for id := range ids {
		lib.setMember(pid, id, added)
	}
	bump(lib.membersRev)
	a.preparePlaylistIndex(lib)
	row := lib.membership(pid)
	if !row.complete() {
		// 增删会移动未读页的起点，不能拿旧偏移续查。
		a.saveMembership(lib, pid, &playlistMembership{Total: -1})
		return
	}
	next := *row
	next.IDs = maps.Clone(row.IDs)
	for id := range ids {
		if added && !next.IDs[id] {
			next.IDs[id] = true
			next.Total++
		} else if !added && next.IDs[id] {
			delete(next.IDs, id)
			next.Total--
		}
	}
	next.Offset = next.Total
	a.saveMembership(lib, pid, &next)
}

// 已发布给磁盘线程的行不再修改；翻页和本机增删都创建下一份快照。
func membershipPage(lib *library, before *playlistMembership, tracks []music.Track, total, summary int) *playlistMembership {
	row := &playlistMembership{IDs: make(map[string]bool, len(tracks)), Total: total, Summary: summary}
	if before != nil {
		row.IDs = maps.Clone(before.IDs)
		row.Offset = before.Offset
	}
	row.Offset += len(tracks)
	for _, tr := range tracks {
		if tr.ID != "" && (tr.Source == "" || tr.Source == lib.id) {
			row.IDs[tr.ID] = true
		}
	}
	return row
}

// 看过的歌单详情也可直接供选择器使用，不能用一张旧首屏盖掉已读完的后续页。
func (a *app) indexPlaylistDetail(lib *library, pl *music.Playlist) {
	lib.reconcileMembers(pl)
	for _, item := range lib.mine {
		if item.ID != pl.ID || item.Fixed {
			continue
		}
		a.preparePlaylistIndex(lib)
		total := max(len(pl.Tracks), pl.TrackCount)
		old := lib.membership(pl.ID)
		if len(pl.Tracks) < total && old != nil && old.Total == total && old.Offset >= len(pl.Tracks) {
			match := true
			for _, tr := range pl.Tracks {
				if !old.IDs[tr.ID] {
					match = false
					break
				}
			}
			if match {
				return
			}
		}
		a.saveMembership(lib, pl.ID, membershipPage(lib, nil, pl.Tracks, total, item.TrackCount))
		return
	}
}

// 一次只向同一音源取一页。任务属于账号，不属于某次弹窗；换歌和关窗不重启它。
func (a *app) checkPlaylistIndex(lib *library, force bool) {
	idx := a.preparePlaylistIndex(lib)
	if idx.loading || idx.busy || lib.signedOut() || !lib.can("playlist") {
		return
	}
	failed := make(map[string]bool)
	var lists []music.Playlist
	for _, pl := range lib.mine {
		if pl.Fixed || pl.ID == "" {
			continue
		}
		if !force && idx.rows[pl.ID] == nil {
			if detail := lib.playlists[pl.ID]; detail != nil && (pl.TrackCount == 0 || pl.TrackCount == max(detail.TrackCount, len(detail.Tracks))) {
				a.indexPlaylistDetail(lib, detail)
			}
		}
		if force || idx.failed[pl.ID] || !idx.rows[pl.ID].complete() {
			lists = append(lists, pl)
		}
	}
	if len(lists) == 0 {
		idx.failed = nil
		return
	}
	idx.busy = true
	bump(lib.membersRev)
	pager, paged := lib.src.(music.PlaylistPager)
	paged = paged && lib.can("playlistTracks")
	epoch := lib.pageEpoch
	active := func() bool {
		return !a.quitting && lib.locations == idx && a.libraryCurrent(lib, epoch) && lib.listener() == idx.listener && !lib.signedOut()
	}
	var next func(first bool)
	next = func(first bool) {
		if !active() {
			idx.busy = false
			return
		}
		if len(lists) == 0 {
			idx.busy = false
			idx.failed = failed
			bump(lib.membersRev)
			if force && len(failed) > 0 {
				a.say(Tf("Could not check %d playlists", len(failed)))
			}
			return
		}
		pl := lists[0]
		pid := pl.ID
		previous := idx.rows[pid]
		before := previous
		// 强制刷新失败后仍显示旧版，重试须从首屏开始。
		restart := force || idx.failed[pid] && before.complete()
		if first && restart || before != nil && before.Total < 0 {
			before = nil
		}
		if !writableTarget(lib, pid) || before.complete() || before != nil && !paged {
			if before != nil && !before.complete() && !paged {
				failed[pid] = true
			}
			lists = lists[1:]
			next(true)
			return
		}
		go func() {
			var row *playlistMembership
			more := true
			if before == nil {
				detail, err := answered(lib.src.Playlist(pid))
				if err == nil && (detail.ID == "" || detail.ID == pid) {
					total := max(detail.TrackCount, len(detail.Tracks))
					row = membershipPage(lib, nil, detail.Tracks, total, pl.TrackCount)
				}
			} else {
				page, err := answered(pager.PlaylistTracks(pid, before.Offset))
				if err == nil && len(page.Tracks) > 0 && before.Offset+len(page.Tracks) <= before.Total {
					row = membershipPage(lib, before, page.Tracks, before.Total, pl.TrackCount)
					more = page.More
				}
			}
			a.post(func() {
				// 请求在途时发生了写入、刷新或换号，不能让旧的一页恢复旧归属。
				if active() && writableTarget(lib, pid) && previous == idx.rows[pid] {
					if row != nil {
						a.saveMembership(lib, pid, row)
						bump(lib.membersRev)
					}
					switch {
					case row.complete():
						delete(lib.plMembers, pid)
					case row == nil || !more || !paged:
						// 翻页中断时只保留已经查到的归属，不能把未查到当作没有。
						failed[pid] = true
					default:
						next(false)
						return
					}
				}
				lists = lists[1:]
				next(true)
			})
		}()
	}
	next(true)
}

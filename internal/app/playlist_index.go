package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// Offset 是音源已返回的行数，不是去重后的 ID 数。只在读完后才能确认某首歌不在歌单里。
type playlistMembership struct {
	Pending       *playlistMembership `json:"pending,omitempty"`
	Tracks        []music.Track       `json:"tracks,omitempty"`
	Artwork       bool                `json:"artwork"`
	Order         string              `json:"order,omitempty"`
	CoverKey      string              `json:"coverKey,omitempty"`
	AutoCover     bool                `json:"autoCover,omitempty"`
	Edits         map[string]bool     `json:"edits,omitempty"`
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
	refresh  map[string]bool
	opened   map[string]bool // 用户打开过的歌单才主动补齐详情，包括收藏的歌单。
	full     map[string]bool // 手动刷新不能提前拼接旧页。
	deferred map[string]bool // 正在读盘的歌单：是否需要在读取完成后播放。
	fetching string
	pending  []playlistCheck
	err      error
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
	if row != nil {
		if pl := lib.playlistSummary(pid); pl != nil {
			row.checkCover(pl.ImageURL, lib.membership(pid))
		}
	}
	lib.locations.rows[pid] = row
	dir := a.playlistIndexDir(lib)
	if dir == "" {
		return
	}
	a.writePlaylistCache(membershipPath(dir, pid), func() ([]byte, error) {
		if row == nil {
			return json.Marshal(nil)
		}
		snapshot := *row
		snapshot.Tracks = cachedTracks(row.Tracks)
		if row.Pending != nil {
			pending := *row.Pending
			pending.Tracks = cachedTracks(pending.Tracks)
			snapshot.Pending = &pending
		}
		return json.Marshal(snapshot)
	})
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
	idx := &playlistIndex{
		listener: lib.listener(), rows: make(map[string]*playlistMembership),
		opened: make(map[string]bool), full: make(map[string]bool), deferred: make(map[string]bool),
		refresh: make(map[string]bool),
	}
	lib.locations = idx
	dir := a.playlistIndexDir(lib)
	if dir == "" || len(lib.mine)+len(lib.saved) == 0 {
		return idx
	}
	covers := make(map[string]string)
	for _, pl := range slices.Concat(lib.mine, lib.saved) {
		if !pl.Fixed {
			covers[pl.ID] = pl.ImageURL
		}
	}
	idx.loading = true
	prev := a.playlistWriting
	started := time.Now()
	go func() {
		if prev != nil {
			<-prev
		}
		rows := make(map[string]*playlistMembership)
		for pid, cover := range covers {
			data, err := os.ReadFile(membershipPath(dir, pid))
			var row playlistMembership
			if err == nil && json.Unmarshal(data, &row) == nil && row.IDs != nil && row.Offset >= len(row.IDs) && row.Total >= row.Offset {
				if p := row.Pending; p != nil && (p.Pending != nil || p.IDs == nil || p.Offset < len(p.IDs) || p.Offset >= p.Total || !row.complete()) {
					continue
				}
				// 旧快照在读取线程补判，避免回到界面线程后逐曲解析图片地址。
				if row.CoverKey != playlistArtKey(cover) {
					row.checkCover(cover, nil)
				}
				rows[pid] = &row
			}
		}
		a.post(func() {
			if lib.locations != idx || idx.listener != lib.listener() || a.quitting {
				return
			}
			idx.loading = false
			traceCollection(lib, "playlist.index", "disk", 0, len(rows), started, true)
			for pid, row := range rows {
				// 本机读取期间已经返回的详情、增删或删除结果优先。
				if _, changed := idx.rows[pid]; !changed {
					idx.rows[pid] = row
				}
			}
			for pid, play := range idx.deferred {
				delete(idx.deferred, pid)
				delete(lib.loadingPl, pid)
				if lib.playlistSummary(pid) != nil {
					a.loadPlaylist(lib, pid, play)
				}
			}
			a.syncPlaylistIndex(lib)
			bump(lib.membersRev)
			if lib == a.library && len(rows) > 0 {
				bump(a.pageRev)
			}
		})
	}()
	return idx
}

func (a *app) syncPlaylistIndex(lib *library) {
	if !lib.can("playlist") || lib.signedOut() || lib.accountUnknown() || !lib.mineLoaded && len(lib.mine)+len(lib.saved) == 0 {
		return
	}
	idx := a.preparePlaylistIndex(lib)
	if target := a.settings.FavoriteTargets[lib.id]; target.Playlist != "" && lib.favoritePlaylistReady(target) {
		idx.opened[target.Playlist] = true
	}
	for _, pl := range slices.Concat(lib.mine, lib.saved) {
		row := idx.rows[pl.ID]
		if pl.Fixed {
			continue
		}
		if row.complete() && lib.orderSource() != nil && row.Order != "" && row.Order != orderKey(&pl) {
			idx.refresh[pl.ID] = true
		}
		if row != nil && (row.CoverKey != playlistArtKey(pl.ImageURL) || row.Total == pl.TrackCount && row.Summary != pl.TrackCount) {
			// 单独换封面不影响曲序，也不应发起曲目查询。
			updated := *row
			if row.Total == pl.TrackCount {
				updated.Summary = pl.TrackCount
			}
			a.saveMembership(lib, pl.ID, &updated)
		}
		if row != nil && row.Total >= 0 && row.Summary != pl.TrackCount && row.Total != pl.TrackCount {
			// 数量变化先标记过期，完整旧版继续展示，新一轮从首屏开始。
			if row.Pending == nil || row.Pending.Summary != pl.TrackCount {
				idx.refresh[pl.ID] = true
			}
		}
	}
	if (lib.indexWanted || len(idx.opened) > 0) && !idx.loading && !idx.busy && idx.err == nil {
		a.checkPlaylistIndex(lib, false)
	}
}

func (a *app) confirmPlaylistMember(lib *library, pid, id string, added bool) {
	a.confirmPlaylistMembers(lib, pid, map[string]bool{id: true}, added)
}

// 一批只复制和写入一次，避免每成功一首就重写整个大歌单。
func (a *app) confirmPlaylistMembers(lib *library, pid string, ids map[string]bool, added bool, tracks ...music.Track) {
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
	if lib.orderSource() != nil {
		// 服务端确认增删不代表返回了插入位置。保留变更，等待云端顺序回包核对。
		next.Edits = maps.Clone(row.Edits)
		if next.Edits == nil {
			next.Edits = make(map[string]bool)
		}
		for id := range ids {
			next.Edits[id] = added
		}
		lib.locations.refresh[pid] = true
	}
	if row.Pending != nil || lib.locations.refresh[pid] {
		// 本机操作使暂存偏移失效，禁止旧页覆盖新写入。
		lib.locations.refresh[pid] = true
	}
	next.Pending = nil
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
	if row.hasTracks() {
		next.Tracks = slices.Clone(row.Tracks)
		if added {
			seen := maps.Clone(row.IDs)
			for _, tr := range tracks {
				if ids[tr.ID] && !seen[tr.ID] {
					next.Tracks = append(next.Tracks, tr)
					seen[tr.ID] = true
				}
			}
		} else {
			next.Tracks = slices.DeleteFunc(next.Tracks, func(tr music.Track) bool { return ids[tr.ID] })
		}
	}
	// 侧栏可能尚未返回本次写入；Total 是预期值，Summary 保留上次云端值直至回执追上。
	if item := lib.playlistSummary(pid); item != nil && item.TrackCount == row.Total {
		item.TrackCount = next.Total
	}
	next.Offset = next.Total
	a.saveMembership(lib, pid, &next)
	if added && lib.playlists[pid] != nil && next.hasTracks() {
		lib.locations.opened[pid] = true
		a.showIndexedPlaylist(lib, pid, &next)
	}
}

// 已发布给磁盘线程的行不再修改；翻页和本机增删都创建下一份快照。
func membershipPage(lib *library, before *playlistMembership, tracks []music.Track, total, summary int) *playlistMembership {
	row := &playlistMembership{IDs: make(map[string]bool, len(tracks)), Total: total, Summary: summary, Artwork: true}
	if before != nil {
		row.IDs = maps.Clone(before.IDs)
		row.Tracks = slices.Clone(before.Tracks)
		row.Offset = before.Offset
	}
	row.Offset += len(tracks)
	for _, tr := range tracks {
		if tr.ID != "" && (tr.Source == "" || tr.Source == lib.id) {
			if !row.IDs[tr.ID] {
				row.Tracks = append(row.Tracks, tr)
			}
			row.IDs[tr.ID] = true
		}
	}
	return row
}

// 看过的歌单详情也可直接供选择器使用，不能用一张旧首屏盖掉已读完的后续页。
func (a *app) indexPlaylistDetail(lib *library, pl *music.Playlist) {
	lib.reconcileMembers(pl)
	for _, item := range slices.Concat(lib.mine, lib.saved) {
		if item.ID != pl.ID || item.Fixed {
			continue
		}
		a.preparePlaylistIndex(lib)
		total := max(len(pl.Tracks), pl.TrackCount)
		old := lib.membership(pl.ID)
		if len(pl.Tracks) < total && old.hasTracks() && old.Total == total && old.Offset >= len(pl.Tracks) {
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
		row := membershipPage(lib, nil, pl.Tracks, total, item.TrackCount)
		row.Order = orderKey(&item)
		a.saveMembership(lib, pl.ID, row)
		return
	}
}

// 歌单选择器关掉后只保留这次点击需要的数据，不保存元素或自动写入意图到磁盘。
type playlistCheck struct {
	pid         string
	track       music.Track
	remember    bool
	valid       func() bool
	interrupted bool
}

func (a *app) pickCheckedPlaylist(d playlistPickState, pid string) {
	lib, tr := d.lib, d.tracks[0]
	remember := d.offer == nil || d.offer.remember
	if !lib.can("playlist") {
		a.addToWithLearning(lib, pid, &tr, remember)
		return
	}
	idx := a.preparePlaylistIndex(lib)
	for _, q := range idx.pending {
		if q.pid == pid && q.track.ID == tr.ID {
			return
		}
	}
	valid, offer := d.valid, d.offer
	listener, epoch := d.listener, d.epoch
	idx.pending = append(idx.pending, playlistCheck{pid: pid, track: tr, remember: remember, valid: func() bool {
		return !a.quitting && a.libraryCurrent(lib, epoch) && lib.listener() == listener && !lib.signedOut() && !lib.accountUnknown() && writableTarget(lib, pid) && (valid == nil || valid()) && (offer == nil || offer.canChoose(pid))
	}})
	if idx.loading || idx.busy {
		return
	}
	a.checkPlaylistIndex(lib, false)
}

func (a *app) finishPlaylistChecks(lib *library, pid string) {
	idx := lib.locations
	row := idx.rows[pid]
	var ready []playlistCheck
	idx.pending = slices.DeleteFunc(idx.pending, func(q playlistCheck) bool {
		if q.pid != pid {
			return false
		}
		if row.complete() && row.Pending == nil || row != nil && row.IDs[q.track.ID] {
			ready = append(ready, q)
			return true
		}
		return false
	})
	for _, q := range ready {
		if row.IDs[q.track.ID] || lib.plMembers[pid][q.track.ID] {
			a.say(T("Already added"))
			continue
		}
		add := func() {
			if q.valid() && idx.rows[pid].complete() && !playlistHasTracks(lib, music.Playlist{ID: pid}, []music.Track{q.track}) {
				a.addToWithLearning(lib, pid, &q.track, q.remember)
			}
		}
		if q.interrupted {
			a.playlistRetry = &ui.Toast{Title: Tf("Not yet added: %s", q.track.Name), Action: T("Add"), Timeout: 10 * time.Second, OnAction: add}
			bump(a.toastRev)
		} else {
			add()
		}
	}
}

func (a *app) playlistScanStatus(lib *library) {
	idx := lib.locations
	if idx == nil {
		return
	}
	done, total := 0, 0
	for _, pl := range idx.targets(lib) {
		if !pl.Fixed {
			total++
			if row := idx.rows[pl.ID]; row.complete() && row.Pending == nil && !idx.failed[pl.ID] && !idx.refresh[pl.ID] {
				done++
			}
		}
	}
	err := idx.err
	if idx.busy {
		err = nil
	}
	a.scanStatus(lib, scanPlaylists, done, total, !idx.busy && len(idx.failed) == 0, err)
}

// 一次只取一页；每页完成都重新选择目标，因此用户点击可以插队而不重复请求。
func (a *app) checkPlaylistIndex(lib *library, force bool) {
	idx := a.preparePlaylistIndex(lib)
	if idx.loading || idx.busy || lib.signedOut() || lib.accountUnknown() || !lib.can("playlist") {
		return
	}
	if force {
		lib.indexWanted = true
		lib.scans[scanPlaylists].retried = false
	}
	for _, pl := range idx.targets(lib) {
		if pl.Fixed || pl.ID == "" {
			continue
		}
		if force {
			idx.refresh[pl.ID] = true
			idx.full[pl.ID] = true
		} else if idx.rows[pl.ID] == nil {
			if detail := lib.playlists[pl.ID]; detail != nil && (pl.TrackCount == 0 || pl.TrackCount == max(detail.TrackCount, len(detail.Tracks))) {
				a.indexPlaylistDetail(lib, detail)
			}
		}
	}
	started := time.Now()
	idx.busy = true
	idx.failed, idx.err = make(map[string]bool), nil
	a.nextPlaylistCheck(lib)
	if !idx.busy && !force && len(idx.failed) == 0 && !a.scanPaused(lib, scanPlaylists) {
		traceCollection(lib, "playlist.index", "memory", 0, len(idx.rows), started, true)
	}
}

func (a *app) nextPlaylistCheck(lib *library) {
	idx := lib.locations
	var target *music.Playlist
	for _, q := range slices.Clone(idx.pending) {
		if idx.failed[q.pid] || lib.loadingPl[q.pid] {
			continue
		}
		if !writableTarget(lib, q.pid) {
			idx.pending = slices.DeleteFunc(idx.pending, func(p playlistCheck) bool { return p.pid == q.pid })
			continue
		}
		row := idx.rows[q.pid]
		if !idx.refresh[q.pid] && (row.complete() && row.Pending == nil || row != nil && row.IDs[q.track.ID]) {
			a.finishPlaylistChecks(lib, q.pid)
			continue
		}
		for i := range lib.mine {
			if lib.mine[i].ID == q.pid {
				target = &lib.mine[i]
				break
			}
		}
		if target != nil {
			break
		}
	}
	if target == nil && !a.scanPaused(lib, scanPlaylists) {
		for _, item := range idx.targets(lib) {
			pl := &item
			row := idx.rows[pl.ID]
			if !lib.loadingPl[pl.ID] && !idx.failed[pl.ID] && (idx.refresh[pl.ID] || !row.complete() || row.Pending != nil) {
				target = pl
				break
			}
		}
	}

	idx.busy = target != nil
	idx.fetching = ""
	// 信号可能同步重建选择器，必须先结算 busy 才能恢复刷新按钮。
	bump(lib.membersRev)
	a.playlistScanStatus(lib)
	if target == nil {
		return
	}
	pid, summary, epoch := target.ID, target.TrackCount, lib.pageEpoch
	idx.fetching = pid
	automatic := !idx.full[pid]
	previous := idx.rows[pid]
	before := previous
	if idx.refresh[pid] || before != nil && before.Total < 0 {
		before = nil
	} else if before != nil && before.Pending != nil {
		before = before.Pending
	}
	pager, paged := lib.src.(music.PlaylistPager)
	paged = paged && lib.can("playlistTracks")
	version := orderKey(target)
	ordered := lib.orderSource()
	useOrder := ordered != nil && before == nil && previous.complete() && previous.hasTracks() && !needsArtworkRepair(lib, previous.Artwork, previous.Tracks)
	go func() {
		var row *playlistMembership
		var err error
		more := true
		switch {
		case useOrder:
			var tracks []music.Track
			tracks, err = lib.orderedTracks(ordered, pid, previous.Tracks, false)
			if err == nil {
				row = membershipPage(lib, nil, tracks, len(tracks), summary)
				for id, added := range previous.Edits {
					if row.IDs[id] != added {
						row, err = nil, errNoAnswer
						break
					}
				}
			}
		case before == nil:
			var detail *music.Playlist
			detail, err = answered(lib.src.Playlist(pid))
			if err == nil && (detail.ID == "" || detail.ID == pid) {
				row = membershipPage(lib, nil, detail.Tracks, max(detail.TrackCount, len(detail.Tracks)), summary)
			}
		case paged:
			var page *music.Page
			page, err = answered(pager.PlaylistTracks(pid, before.Offset))
			if err == nil && len(page.Tracks) > 0 && before.Offset+len(page.Tracks) <= before.Total {
				row = membershipPage(lib, before, page.Tracks, before.Total, summary)
				more = page.More
			}
		}
		if row != nil && before != nil && len(row.IDs) == len(before.IDs) {
			row = nil // 音源重复返回同一页时不能越过未检查的偏移。
		}
		if ordered == nil && automatic && previous.complete() && previous.hasTracks() && row != nil && !row.complete() && row.Total == summary && row.Total > previous.Total && row.Offset == len(row.Tracks) && more {
			merged := mergePlaylistGrowth(previous.Tracks, row.Tracks, summary)
			if merged == nil && before == nil && paged {
				merged = playlistTailGrowth(pager, pid, previous.Tracks, row.Tracks, summary)
			}
			if merged != nil {
				row = membershipPage(lib, nil, merged, summary, summary)
				more = false
			}
		}
		if before != nil && row.complete() && more {
			// 总数比实际分页小，不能用冲突的结果证明未收藏。
			row = nil
		}
		if row == nil || !row.complete() && (!more || !paged) {
			if err == nil {
				err = errNoAnswer
			}
		}
		a.post(func() {
			if a.quitting || lib.locations != idx || !a.libraryCurrent(lib, epoch) || lib.listener() != idx.listener || lib.signedOut() || lib.accountUnknown() {
				idx.busy = false
				return
			}
			if current := lib.playlistSummary(pid); current != nil && orderKey(current) == version && previous == idx.rows[pid] && !(automatic && idx.full[pid]) {
				if row != nil {
					row.Order = version
					delete(idx.refresh, pid)
					if previous.complete() && !row.complete() {
						// 只将刷新进度写入候选区，完整后才一次替换旧版。
						old := *previous
						old.Pending = row
						a.saveMembership(lib, pid, &old)
					} else {
						a.saveMembership(lib, pid, row)
						a.showIndexedPlaylist(lib, pid, row)
					}
				}
				if row.complete() {
					delete(idx.full, pid)
					if a.library == lib && (!idx.opened[pid] || a.route.page != pagePlaylist || a.route.id != pid) {
						bump(a.pageRev)
					}
					delete(lib.plMembers, pid)
				}
				if err != nil {
					if _, waiting := idx.deferred[pid]; waiting {
						delete(idx.deferred, pid)
						delete(lib.loadingPl, pid)
						lib.plErr[pid] = T("Couldn't load this playlist")
						bump(a.pageRev)
					}
					idx.failed[pid] = true
					if idx.err == nil || collectionOffline(err) {
						idx.err = err
					}
					for i := range idx.pending {
						if idx.pending[i].pid == pid || collectionOffline(err) {
							idx.pending[i].interrupted = true
						}
					}
					if collectionOffline(err) {
						idx.busy = false
						idx.fetching = ""
						bump(lib.membersRev)
						a.playlistScanStatus(lib)
						return
					}
				}
			}
			a.nextPlaylistCheck(lib)
		})
	}()
}

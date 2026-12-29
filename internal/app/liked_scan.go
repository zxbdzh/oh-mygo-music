package app

import (
	"errors"
	"time"

	"mygo-music/internal/music"
)

var (
	errLikedPageEmpty    = errors.New("source returned an empty page with more pages")
	errLikedPageRepeated = errors.New("source repeated a liked songs page")
	errLikedTrackID      = errors.New("source returned a liked song without an ID")
)

// likedProgress is the small hand-off surface for the shared background-task UI.
type likedProgress struct {
	Running, Paused, Refreshing bool
	Loaded, Total               int
	Err                         error
}

func (a *app) likedScanProgress(lib *library) likedProgress {
	c := &lib.likedCache
	p := likedProgress{Running: c.scanActive, Paused: c.scanPaused, Refreshing: c.refreshPending, Loaded: len(lib.likedList), Total: lib.likedPaged.total, Err: c.scanErr}
	if c.refreshPending {
		p.Loaded, p.Total = len(c.refreshTracks), c.refreshTotal
	}
	return p
}

// 后台卡只展示数量和操作，不暴露原始网络错误。
func (a *app) publishLikedScanProgress(lib *library) {
	p := a.likedScanProgress(lib)
	a.scanStatus(lib, scanLikes, p.Loaded, p.Total, !p.Running && !p.Paused && p.Err == nil, p.Err)
	if a.library == lib && (a.route.page == pageLiked || !p.Running && lib.likedOrderList() != nil) {
		bump(a.pageRev)
	}
}

// pauseLikedScan asks the current page to finish, then holds before the next one.
func (a *app) pauseLikedScan(lib *library) {
	c := &lib.likedCache
	c.scanPauseRequested = true
	if !lib.likedPaged.loading {
		c.scanPauseRequested, c.scanPaused, c.scanActive = false, true, false
	}
	a.publishLikedScanProgress(lib)
}

// continueLikedScan clears a requested pause and carries on from the saved offset.
func (a *app) continueLikedScan(lib *library) {
	c := &lib.likedCache
	if c.scanErr != nil {
		return
	}
	c.scanPauseRequested, c.scanPaused = false, false
	if c.refreshPending {
		c.scanActive = true
		a.loadLikedRefreshPage(lib)
	} else if c.refreshRequested || c.stale {
		c.refreshRequested = false
		a.freshenLiked(lib)
	} else {
		a.startLikedScan(lib)
	}
	a.publishLikedScanProgress(lib)
}

// retryLikedScan retries the exact uncommitted page or refresh page after an error.
func (a *app) retryLikedScan(lib *library) {
	c := &lib.likedCache
	if lib.likedPaged.loading || c.reading {
		return
	}
	c.scanErr, c.scanPauseRequested, c.scanPaused = nil, false, false
	lib.likedPaged.err = ""
	c.scanActive = true
	a.publishLikedScanProgress(lib)
	if c.refreshPending {
		a.loadLikedRefreshPage(lib)
	} else {
		a.loadLikedPage(lib)
	}
}

func (a *app) startLikedScan(lib *library) {
	c := &lib.likedCache
	if c.scanPaused || c.scanPauseRequested || lib.likedPaged.loading || lib.likedFresh {
		return
	}
	if c.refreshPending {
		a.loadLikedRefreshPage(lib)
		return
	}
	if lib.likedPaged.loaded && !lib.likedPaged.more {
		c.scanActive = false
		return
	}
	c.scanActive, c.scanErr = true, nil
	a.loadLikedPage(lib)
}

func (a *app) loadLikedPageRequest(lib *library) {
	c := &lib.likedCache
	if c.refreshPending {
		a.loadLikedRefreshPage(lib)
		return
	}
	if lib.likedPaged.loading || lib.likedFresh || lib.likedPaged.loaded && !lib.likedPaged.more || c.scanPaused || c.scanPauseRequested {
		return
	}
	if !lib.likedPaged.loaded {
		a.restoreLikedCache(lib)
		if c.reading || lib.accountBusy && lib.listener() == "" {
			c.requested = true
			return
		}
	}
	lib.likedPaged.loading, lib.likedPaged.err = true, ""
	c.scanActive, c.scanErr = true, nil
	a.publishLikedScanProgress(lib)
	was, rev := lib.likedList, lib.likedListRev
	offset := c.scanOffset
	if !lib.likedPaged.loaded {
		offset = 0
		lib.likedAt = time.Now()
	}
	epoch, who := lib.pageEpoch, lib.listener()
	go func() {
		page, err := lib.readLikedPage(offset)
		a.post(func() {
			if a.quitting || !a.libraryCurrent(lib, epoch) || lib.listener() != who {
				return
			}
			lib.likedPaged.loading = false
			if lib.likedListRev != rev {
				// 手动喜欢优先；从头建立暂存快照，避免列表变化造成 offset 跳页。
				c.stale, c.refreshRequested, c.scanActive = true, true, false
				a.finishLikedPage(lib, c.refreshPending)
				return
			}
			if err != nil {
				a.failLikedScan(lib, err, false)
				return
			}
			a.sourceResult(lib, "Liked Songs", nil)
			if page.More && len(page.Tracks) == 0 {
				a.failLikedScan(lib, errLikedPageEmpty, false)
				return
			}
			total := page.Total
			if total == 0 && offset > 0 {
				total = lib.likedPaged.total
			}
			if !page.More && offset+len(page.Tracks) < total {
				a.failLikedScan(lib, errNoAnswer, false)
				return
			}
			base := was
			if offset == 0 {
				base = nil
			}
			list, added, err := appendLikedPage(base, page.Tracks)
			if err != nil {
				a.failLikedScan(lib, err, false)
				return
			}
			if offset > 0 && len(page.Tracks) > 0 && added == 0 {
				a.failLikedScan(lib, errLikedPageRepeated, false)
				return
			}
			if offset == 0 {
				lib.likedList = list
				a.syncLikedPage(lib, list, was)
			} else {
				lib.likedList = list
				a.syncLikedPage(lib, page.Tracks, nil)
			}
			lib.likedPaged.loaded = true
			lib.likedPaged.more = page.More && len(page.Tracks) > 0
			lib.likedPaged.total = total
			c.scanOffset = offset + len(page.Tracks)
			a.rememberLikedPage(lib, offset == 0)
			a.finishLikedPage(lib, lib.likedPaged.more)
		})
	}()
}

func appendLikedPage(existing, incoming []music.Track) ([]music.Track, int, error) {
	seen := make(map[string]bool, len(existing)+len(incoming))
	out := append([]music.Track(nil), existing...)
	for _, tr := range existing {
		seen[tr.ID] = true
	}
	added := 0
	for _, tr := range incoming {
		if tr.ID == "" {
			return nil, 0, errLikedTrackID
		}
		if seen[tr.ID] {
			continue
		}
		seen[tr.ID] = true
		out = append(out, tr)
		added++
	}
	return out, added, nil
}

func (a *app) finishLikedPage(lib *library, more bool) {
	c := &lib.likedCache
	if c.scanPauseRequested {
		c.scanPauseRequested, c.scanPaused, c.scanActive = false, true, false
		if c.refreshPending {
			a.endRefresh("liked:" + lib.id)
		}
		a.publishLikedScanProgress(lib)
		return
	}
	if c.refreshPending {
		if more {
			c.scanActive = true
			a.publishLikedScanProgress(lib)
			a.loadLikedRefreshPage(lib)
		}
		return
	}
	if c.refreshRequested || c.stale {
		c.refreshRequested = false
		c.scanActive = false
		a.freshenLiked(lib)
		return
	}
	if more {
		c.scanActive = true
		a.loadLikedPage(lib)
		return
	}
	c.scanActive, c.scanPaused = false, false
	a.publishLikedScanProgress(lib)
}

func (a *app) failLikedScan(lib *library, err error, refreshing bool) {
	c := &lib.likedCache
	c.scanErr, c.scanActive = err, false
	if c.scanPauseRequested {
		c.scanPauseRequested, c.scanPaused = false, true
	}
	if refreshing {
		lib.likedFresh = false
		a.endRefresh("liked:" + lib.id)
		a.refreshFailed(route{page: pageLiked, src: lib.id}, T("Couldn't refresh your liked songs"), func() { a.retryLikedScan(lib) })
	} else if a.library == lib && a.route.page == pageLiked && !lib.likedPaged.loaded {
		// 只有当前页首次加载失败才展示音源原因，后台续查不能弹出登录或设置。
		lib.likedPaged.err = a.problem(lib, err, T("Couldn't load your liked songs"), "Liked Songs")
	} else {
		lib.likedPaged.err = T("Couldn't load your liked songs")
	}
	a.publishLikedScanProgress(lib)
}

func (a *app) startLikedRefresh(lib *library) {
	c := &lib.likedCache
	if lib.likedFresh {
		return
	}
	if !c.refreshPending && !c.stale && c.scanErr == nil && time.Since(lib.likedAt) <= listsFresh {
		return
	}
	if lib.likedPaged.loading {
		c.stale, c.refreshRequested = true, true
		return
	}
	if c.scanPaused || c.scanPauseRequested {
		c.stale, c.refreshRequested = true, true
		return
	}
	if !c.refreshPending {
		c.refreshPending = true
		c.refreshTracks = nil
		c.refreshOffset, c.refreshTotal = 0, 0
		c.refreshOverrides = nil
	}
	lib.likedFresh = true
	lib.likedAt = time.Now()
	lib.likedPaged.err = ""
	c.scanActive, c.scanErr = true, nil
	a.publishLikedScanProgress(lib)
	a.loadLikedRefreshPage(lib)
}

func (a *app) loadLikedRefreshPage(lib *library) {
	c := &lib.likedCache
	if !c.refreshPending || lib.likedPaged.loading || c.scanPaused || c.scanPauseRequested {
		return
	}
	lib.likedPaged.loading = true
	lib.likedFresh = true
	offset, epoch, who := c.refreshOffset, lib.pageEpoch, lib.listener()
	rev := lib.likedListRev
	var ordered music.PlaylistOrderSource
	var pid, version string
	oldTracks := lib.likedList
	if pl := lib.likedOrderList(); pl != nil && offset == 0 && lib.likedPaged.loaded && !lib.likedPaged.more && !c.repairArtwork {
		ordered, pid, version = lib.orderSource(), pl.ID, orderKey(pl)
	}
	go func() {
		var page *music.Page
		var err error
		if ordered != nil {
			var tracks []music.Track
			tracks, err = lib.orderedTracks(ordered, pid, oldTracks, true)
			page = &music.Page{Tracks: tracks, Total: len(tracks)}
		} else {
			page, err = lib.readLikedPage(offset)
		}
		a.post(func() {
			if a.quitting || !a.libraryCurrent(lib, epoch) || lib.listener() != who {
				return
			}
			lib.likedPaged.loading = false
			current := lib.likedOrderList()
			if lib.likedListRev != rev || ordered != nil && (current == nil || orderKey(current) != version) {
				a.finishLikedPage(lib, true)
				return
			}
			if err != nil {
				a.failLikedScan(lib, err, true)
				return
			}
			if ordered != nil {
				// 云端尚未反映已确认的写入时，不用旧顺序覆盖新收藏，也不盲目补写。
				if !orderReflectsEdits(page.Tracks, c.refreshOverrides) {
					a.failLikedScan(lib, errNoAnswer, true)
					return
				}
				c.refreshOverrides = nil
			}
			a.sourceResult(lib, "Liked Songs", nil)
			if page.More && len(page.Tracks) == 0 {
				a.failLikedScan(lib, errLikedPageEmpty, true)
				return
			}
			total := page.Total
			if total == 0 {
				total = c.refreshTotal
			}
			if !page.More && offset+len(page.Tracks) < total {
				a.failLikedScan(lib, errNoAnswer, true)
				return
			}
			tracks, added, err := appendLikedPage(c.refreshTracks, page.Tracks)
			if err != nil {
				a.failLikedScan(lib, err, true)
				return
			}
			if offset > 0 && len(page.Tracks) > 0 && added == 0 {
				a.failLikedScan(lib, errLikedPageRepeated, true)
				return
			}
			c.refreshTracks = tracks
			c.refreshOffset = offset + len(page.Tracks)
			if page.Total > 0 || offset == 0 {
				c.refreshTotal = page.Total
			}
			more := page.More && len(page.Tracks) > 0
			// 仅自动增量刷新可以提前结束；顺序、总数或账号不匹配就沿用原来的完整扫描。
			if more && c.growthTotal > 0 && (total == 0 || total == c.growthTotal) && len(c.refreshOverrides) == 0 {
				if merged := mergePlaylistGrowth(lib.likedList, tracks, c.growthTotal); merged != nil {
					c.refreshTracks, more = merged, false
				}
			}
			if more {
				a.saveLikedCache(lib)
				a.finishLikedPage(lib, true)
				return
			}
			a.endRefresh("liked:" + lib.id)
			c.growthTotal = 0
			c.repairArtwork = false
			old := lib.likedList
			lib.likedList = applyLikedOverrides(old, c.refreshTracks, c.refreshOverrides)
			lib.likedPaged = paged{loaded: true, total: len(lib.likedList)}
			lib.likedAt, lib.likedFresh = time.Now(), false
			c.refreshPending, c.refreshTracks = false, nil
			c.refreshOffset, c.refreshOverrides = 0, nil
			c.stale, c.scanErr, c.scanActive = false, nil, false
			c.refreshRequested, c.scanOffset = false, len(lib.likedList)
			c.ready, c.fixed = true, lib.fixedCounts()
			a.syncLikedPage(lib, lib.likedList, old)
			a.rememberLikedPage(lib, true)
			a.publishLikedScanProgress(lib)
		})
	}()
}

func applyLikedOverrides(old, refreshed []music.Track, overrides map[string]likedOverride) []music.Track {
	if len(overrides) == 0 {
		return refreshed
	}
	// 本机确认的新喜欢已经按点击顺序排在旧列表头部；来自分页的同 ID 不能重复插入。
	out := make([]music.Track, 0, len(refreshed)+len(overrides))
	for _, tr := range old {
		if overrides[tr.ID].Liked {
			out = append(out, tr)
		}
	}
	for _, tr := range refreshed {
		if _, changed := overrides[tr.ID]; !changed {
			out = append(out, tr)
		}
	}
	return out
}

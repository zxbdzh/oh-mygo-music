package app

import (
	"errors"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/music"
)

// 推荐按喜欢顺序保留；写入按实际点击顺序排队。两者都只在主线程修改。
type collectionQueue struct {
	rows   []*collectionRow
	writes []*collectionWrite
	// 多曲批处理仍由原来的统计器结算，但与单曲添加共用音源写入通道。
	batchLib    *library
	startBatch  func()
	slots       chan struct{}
	hovered     bool
	swipe, tabs pagerGesture
	hold        bool
	open        *ui.Signal[bool]
	tab         int
	path        string
	saved       []pendingCollection
}

type collectionRow struct {
	lib              *library
	epoch            uint64
	account          string
	track            music.Track
	list             music.Playlist
	bar              *aiBarState
	task             *backgroundTask
	later, askFailed bool
	jobs             []*collectionWrite
}

type collectionStatus int

const (
	collectWaiting collectionStatus = iota
	collectWriting
	collectFailed
	collectDone
	collectChecking
)

type collectionWrite struct {
	row           *collectionRow
	pid, name     string
	state         collectionStatus
	check, paused bool
	unconfirmed   bool
	perform       func() error
	finish        func(error)
}

func (r *collectionRow) valid(a *app) bool {
	return a.libraryCurrent(r.lib, r.epoch) && r.lib.listener() == r.account && !r.lib.signedOut()
}

func (a *app) collectionRow(lib *library, tr music.Track, pl music.Playlist) *collectionRow {
	// 不让已完成记录和回调随播放时长无限增长，待处理的推荐不淘汰。
	q := &a.collections
	if len(q.rows) >= 100 {
		left := len(q.rows) - 99
		q.rows = slices.DeleteFunc(q.rows, func(r *collectionRow) bool {
			if left > 0 && r != a.aiBar.row && (r.section() == 2 || r.section() < 0) {
				left--
				return true
			}
			return false
		})
	}
	for _, r := range a.collections.rows {
		if r.lib == lib && r.track.ID == tr.ID && r.list.ID == pl.ID && r.valid(a) {
			return r
		}
	}
	pl.Tracks = nil
	r := &collectionRow{lib: lib, account: lib.listener(), epoch: lib.pageEpoch, track: tr, list: pl}
	a.collections.rows = append(a.collections.rows, r)
	return r
}

func (r *collectionRow) counts() (done, failed, active int) {
	for _, j := range r.jobs {
		switch j.state {
		case collectDone:
			done++
		case collectFailed:
			failed++
		default:
			active++
		}
	}
	return
}
func (r *collectionRow) section() int {
	done, failed, active := r.counts()
	switch {
	case r.task != nil || active > 0:
		return 1
	case r.bar != nil || r.askFailed || failed > 0:
		return 0
	case done > 0:
		return 2
	}
	return -1
}

func (a *app) collectionCount() int {
	n := 0
	for _, r := range a.collections.rows {
		if r.valid(a) && (r.section() == 0 || r.section() == 1) {
			n++
		}
	}
	return n
}

func (a *app) readyCollections() []*collectionRow {
	var rows []*collectionRow
	for _, r := range a.collections.rows {
		if r.bar != nil && r.valid(a) && !r.bar.busy {
			rows = append(rows, r)
		}
	}
	return rows
}

func (a *app) showCollection(r *collectionRow) {
	if r.bar == nil || !r.valid(a) {
		return
	}
	r.later = false
	a.collections.hold = false
	open := ensureSignal(&a.aiBar.open)
	a.aiBar = *r.bar
	a.aiBar.open = open
	open.Set(true)
	bump(a.aiRev)
}

func (a *app) advanceCollection() {
	if a.collections.hold || ensureSignal(&a.aiBar.open).Peek() {
		return
	}
	for _, r := range a.collections.rows {
		if r.later || !r.valid(a) {
			continue
		}
		// 先返回的第二首不能抢走仍在分析的第一首。
		if r.task != nil {
			return
		}
		if r.bar != nil {
			a.showCollection(r)
			return
		}
	}
}

func (a *app) finishCollection(r *collectionRow, later bool) {
	if r == nil {
		return
	}
	if later {
		r.later = true
	} else {
		r.bar = nil
	}
	if a.aiBar.row == r {
		// 只有自动完成才留住卡片；显式关闭或稍后总是立即响应。
		o := a.aiBar.offer
		if a.collections.hovered && !later && !a.collections.hold && a.collectionCount() > 0 && o != nil && len(o.added) == 1+len(o.result.pick.Alternatives) {
			a.collections.hold = true
		} else {
			a.collections.hold = false
			a.aiBar.open.Set(false)
			a.aiBar = aiBarState{open: a.aiBar.open}
			a.advanceCollection()
		}
	}
	bump(a.aiRev)
}

func (a *app) collectionJob(lib *library, trackID, pid string) *collectionWrite {
	for _, r := range a.collections.rows {
		if r.lib != lib || r.track.ID != trackID || !r.valid(a) {
			continue
		}
		for _, j := range r.jobs {
			if j.pid == pid {
				return j
			}
		}
	}
	return nil
}

func (a *app) enqueueCollection(j *collectionWrite) {
	r := j.row
	if !r.valid(a) {
		return
	}
	if old := a.collectionJob(r.lib, r.track.ID, j.pid); old != nil {
		if old.state != collectDone {
			return
		}
		r.jobs = slices.DeleteFunc(r.jobs, func(v *collectionWrite) bool { return v == old })
	}
	r.jobs = append(r.jobs, j)
	a.collections.writes = append(a.collections.writes, j)
	a.pumpCollections()
}

func (a *app) retryCollection(j *collectionWrite) {
	if !j.row.valid(a) {
		return
	}
	if j.paused {
		j.paused = false
	} else if j.state == collectFailed {
		j.state = collectWaiting
		a.collections.writes = append(a.collections.writes, j)
	} else {
		return
	}
	a.pumpCollections()
}

// 网络错误可能发生在服务端写入之后；分页不完整时也不能按「未添加」重发。
func (j *collectionWrite) verify(paged bool) (bool, error) {
	r := j.row
	if r.list.ID != "" {
		lists, err := r.lib.src.Playlists()
		if err != nil {
			return false, err
		}
		return slices.ContainsFunc(lists, func(pl music.Playlist) bool { return pl.ID == j.pid && !pl.Mine }), nil
	}
	pl, err := answered(r.lib.src.Playlist(j.pid))
	if err != nil {
		return false, err
	}
	if pl.ID != "" && pl.ID != j.pid {
		return false, errNoAnswer
	}
	// 跨页只找这首歌，已命中就不再让后面页的失败推翻结果。
	matches := func(tr music.Track) bool {
		return tr.ID == r.track.ID && (tr.Source == "" || tr.Source == r.lib.id)
	}
	if slices.ContainsFunc(pl.Tracks, matches) {
		return true, nil
	}
	pager, ok := r.lib.src.(music.PlaylistPager)
	for offset := len(pl.Tracks); offset < pl.TrackCount; {
		if !ok || !paged {
			return false, errNoAnswer
		}
		page, err := answered(pager.PlaylistTracks(j.pid, offset))
		if err != nil {
			return false, err
		}
		if slices.ContainsFunc(page.Tracks, matches) {
			return true, nil
		}
		if len(page.Tracks) == 0 || !page.More && offset+len(page.Tracks) < pl.TrackCount {
			return false, errNoAnswer
		}
		offset += len(page.Tracks)
	}
	return false, nil
}

func collectionOffline(err error) bool {
	var n net.Error
	if errors.As(err, &n) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, s := range []string{"network", "timeout", "timed out", "connection reset", "connection refused", "no such host", "offline", "unexpected eof"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// 写入报错后的核对只读，不自行补写；重试前核对则只有确认未收录才能继续写入。
func (a *app) checkCollection(j *collectionWrite, writeErr error) {
	j.state, j.check = collectChecking, true
	paged := j.row.lib.can("playlistTracks")
	go func() {
		found, err := j.verify(paged)
		a.post(func() {
			j.unconfirmed = err != nil && j.row.track.ID != ""
			switch {
			case err != nil || found || !j.row.valid(a):
				a.endCollectionWrite(j, err)
			case writeErr != nil:
				a.endCollectionWrite(j, writeErr)
			default:
				j.check, j.state = false, collectWaiting
				a.pumpCollections()
			}
		})
	}()
}

func (a *app) pumpCollections() {
	defer bump(a.aiRev)
	if a.quitting {
		return
	}
	q := &a.collections
	// 按音源做单通道调度；更换账号后丢弃未发出的旧写入。
	q.writes = slices.DeleteFunc(q.writes, func(j *collectionWrite) bool { return !j.row.valid(a) && j.state == collectWaiting })
	seen := map[*library]bool{}
	if q.batchLib != nil && q.startBatch == nil {
		seen[q.batchLib] = true
	}
	for _, j := range q.writes {
		lib := j.row.lib
		if seen[lib] {
			continue
		}
		seen[lib] = true
		if j.state != collectWaiting || j.paused {
			continue
		}
		if j.check {
			a.checkCollection(j, nil)
			continue
		}
		j.state = collectWriting
		if j.row.track.ID != "" && (!writableTarget(lib, j.pid) || !lib.can("addToPlaylist")) {
			a.endCollectionWrite(j, music.ErrUnsupported)
			return
		}
		// 等待期间，批量操作可能已经写入同一首。核实命中不计入本次可撤销目标。
		if j.row.track.ID != "" && playlistHasTracks(lib, music.Playlist{ID: j.pid}, []music.Track{j.row.track}) {
			j.check = true
			a.endCollectionWrite(j, nil)
			return
		}
		go func() { err := j.perform(); a.post(func() { a.endCollectionWrite(j, err) }) }()
	}
	if q.startBatch != nil && !seen[q.batchLib] {
		start := q.startBatch
		q.startBatch = nil
		start()
	}
}

// 一组推荐只出一张回执，撤销只作用于本组确认写入的歌单。
func (a *app) collectionReceipt(o *collectionOffer, name string) {
	jobs := o.written
	var undo func()
	if len(jobs) > 0 && o.lib.can("removeFromPlaylist") {
		undo = func() {
			var next func()
			next = func() {
				if len(jobs) == 0 {
					return
				}
				j := jobs[0]
				jobs = jobs[1:]
				if !j.row.valid(a) || a.collectionJob(o.lib, o.track.ID, j.pid) != j {
					return
				}
				a.removeFromThen(o.lib, j.pid, &o.track, func() {
					delete(o.added, j.pid)
					bump(a.aiRev)
					next()
				})
			}
			next()
		}
	}
	title := Tf("Added to %s", name)
	if len(o.added) > 1 {
		title = Tf("Added to %d playlists", len(o.added))
	}
	a.showCollectionReceipt(o.track, title, undo, "ai-collection")
}

func (a *app) endCollectionWrite(j *collectionWrite, err error) {
	q := &a.collections
	r := j.row
	if r.valid(a) && err != nil && !j.unconfirmed && collectionOffline(err) {
		if r.list.ID != "" && !j.check {
			j.finish(err)
		}
		j.paused = true
		j.check = true
		j.state = collectWaiting
		bump(a.aiRev)
		// 仅探测上次请求的实际结果。没有明确答复时保留暂停，不盲重发。
		time.AfterFunc(12*time.Second, func() {
			a.post(func() {
				if j.paused && r.valid(a) && !a.quitting {
					a.retryCollection(j)
				}
			})
		})
		return
	}
	// 插件可能在平台已收录后才报回执解析错误。明确的权限或配置错误仍走原提示。
	if err != nil && !j.check && r.track.ID != "" && r.valid(a) && !a.quitting &&
		!errors.Is(err, music.ErrSignIn) && !errors.Is(err, music.ErrSetup) && !errors.Is(err, music.ErrUnsupported) {
		a.checkCollection(j, err)
		bump(a.aiRev)
		return
	}
	q.writes = slices.DeleteFunc(q.writes, func(v *collectionWrite) bool { return v == j })
	if r.valid(a) {
		j.state = collectDone
		if err != nil {
			j.state = collectFailed
			j.check = true
		}
		j.finish(err)
		if err == nil {
			j.finish = nil
			j.perform = nil
		}
	}
	a.pumpCollections()
}

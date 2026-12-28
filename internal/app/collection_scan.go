package app

import "time"

type collectionScanKind int

const (
	scanPlaylists collectionScanKind = iota
	scanLikes
)

// 每个账号、每类检查共用一张卡。后台任务不持有任何云端写入回调。
type collectionScan struct {
	task             *backgroundTask
	waiting, retried bool
	probe            *time.Timer
}

func scanKey(lib *library, kind collectionScanKind) string {
	return [...]string{"playlists", "liked"}[kind] + "\x00" + lib.id + "\x00" + lib.listener()
}

func (a *app) scanPaused(lib *library, kind collectionScanKind) bool {
	return a.settings.PausedCollectionScans[scanKey(lib, kind)]
}

func (a *app) setScanPaused(lib *library, kind collectionScanKind, paused bool) {
	key := scanKey(lib, kind)
	if paused {
		if a.settings.PausedCollectionScans == nil {
			a.settings.PausedCollectionScans = map[string]bool{}
		}
		a.settings.PausedCollectionScans[key] = true
	} else {
		delete(a.settings.PausedCollectionScans, key)
	}
	if err := a.settings.save(); err != nil {
		a.say(T("Could not save display preferences"))
	}
	a.controlCollectionScan(lib, kind, paused)
}

func (a *app) controlCollectionScan(lib *library, kind collectionScanKind, paused bool) {
	if kind == scanPlaylists {
		if lib.locations == nil || len(lib.locations.opened) == 0 {
			lib.indexWanted = true
		}
		if paused {
			a.playlistScanStatus(lib)
		} else {
			a.checkPlaylistIndex(lib, false)
		}
		bump(lib.membersRev)
		return
	}
	switch {
	case paused:
		a.pauseLikedScan(lib)
	case lib.likedCache.scanErr != nil:
		a.retryLikedScan(lib)
	default:
		a.continueLikedScan(lib)
	}
}

// 只把同一音源恢复成功当成联网信号。每轮最多自动续查一次，失败后等用户明确重试。
func (a *app) resumeCollectionScans(lib *library) {
	for kind := range lib.scans {
		s := &lib.scans[kind]
		if !s.waiting || s.retried || s.task == nil || s.task.removed || !s.task.scanValid() || a.scanPaused(lib, collectionScanKind(kind)) {
			continue
		}
		s.waiting, s.retried = false, true
		a.controlCollectionScan(lib, collectionScanKind(kind), false)
	}
}

func (a *app) scanStatus(lib *library, kind collectionScanKind, done, total int, complete bool, err error) {
	s := &lib.scans[kind]
	paused := a.scanPaused(lib, kind)
	if complete && !paused && (s.task == nil || s.task.removed || s.task.state == backgroundTaskSucceeded) {
		return
	}
	if s.task == nil || s.task.removed {
		title := T("Playlist locations")
		if kind == scanLikes {
			title = T("Liked Songs")
		}
		s.task = a.newQuietBackgroundTask(title, lib.name())
		epoch, who := lib.pageEpoch, lib.listener()
		s.task.scanValid = func() bool {
			return !a.quitting && a.libraryCurrent(lib, epoch) && lib.listener() == who && !lib.signedOut() && !lib.accountUnknown()
		}
	}
	t := s.task
	if s.probe != nil {
		s.probe.Stop()
		s.probe = nil
	}
	t.state, t.progress, t.scanAction = backgroundTaskRunning, nil, nil
	t.status = Tf("Checked %d", done)
	if total > 0 {
		t.status = Tf("Checked %d / %d", done, total)
		fraction := float64(done) / float64(total)
		t.progress = &fraction
	}
	s.waiting = err != nil && collectionOffline(err) && !s.retried && !paused
	label := T("Pause check")
	switch {
	case paused:
		t.status = T("Paused") + " · " + t.status
		label = T("Continue")
	case err != nil:
		t.state = backgroundTaskFailed
		t.status = T("Check failed") + " · " + t.status
		if s.waiting {
			t.status = T("Waiting for connection")
			a.waitForScanConnection(lib, kind)
		}
		label = T("Retry")
	case complete:
		t.state = backgroundTaskSucceeded
		s.retried = false
		if _, count := a.backgroundTaskCounts(); count == 0 {
			a.backgroundTasksOpen = false
		}
		bump(a.tasksRev)
		return
	}
	t.scanAction = &backgroundTaskAction{label: label, run: func() {
		if !t.removed && t.scanValid() {
			s.retried, s.waiting = false, false
			a.setScanPaused(lib, kind, !paused && err == nil)
		}
	}}
	bump(a.tasksRev)
}

// 空闲时没有播放等成功回包可用，低频复查账号，只有同一账号恢复后才消费一次续查机会。
func (a *app) waitForScanConnection(lib *library, kind collectionScanKind) {
	s := &lib.scans[kind]
	if a.win == nil || !lib.can("account") || lib.listener() == "" || s.probe != nil {
		return
	}
	task, who := s.task, lib.listener()
	active := func() bool {
		return s.waiting && s.task == task && !task.removed && task.scanValid() && !a.scanPaused(lib, kind)
	}
	s.probe = time.AfterFunc(30*time.Second, func() {
		a.post(func() {
			if !active() {
				return
			}
			s.probe = nil
			go func() {
				acc, err := lib.src.Account()
				a.post(func() {
					if !active() {
						return
					}
					if err == nil && acc != nil && acc.ID == who {
						a.resumeCollectionScans(lib)
					} else if err != nil && collectionOffline(err) {
						a.waitForScanConnection(lib, kind)
					}
				})
			}()
		})
	})
}
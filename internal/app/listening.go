package app

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/listening"
	"mygo-music/internal/music"
)

type listeningView struct {
	session             *listening.Session
	status              listening.Result
	epoch, intent       int
	busy, again, saving bool
	retry               *time.Timer
	message             string
	open                *ui.Signal[bool]
	rev                 *ui.Signal[int]
	draft               listening.Config
	password, book      string
	resume              func()
	local               *listening.Session
	cancel              context.CancelFunc
	onReady             func()
	problem             *bookProblem
	prompt              *ui.Signal[bool]
}

func isBooks(lib *library) bool {
	return lib != nil && lib.id == listening.Source && lib.src.Can("listening")
}

func (a *app) setupListening() {
	a.pl.BeforeResume = a.resumeBook
	a.pl.Checkpoint = a.bookCheckpoint
	a.pl.BeforePick = a.beforePick
	a.pl.CancelPending = a.cancelBook
	a.pl.ChapterFailed = func(tr music.Track, err error) {
		tr.StartAt = a.pl.Position().Milliseconds()
		a.bookError(bookPick{Point: listening.Point{Track: tr}}, err.Error())
	}
	a.listeningAccount(a.libOf(listening.Source), true)
}

func (v *listeningView) reset() {
	if v.local != nil {
		v.local.Close()
	}
	if v.cancel != nil {
		v.cancel()
	}
	if v.prompt != nil {
		v.prompt.Set(false)
	}
	if v.session != nil {
		v.session.Close()
	}
	if v.retry != nil {
		v.retry.Stop()
	}
	if v.open != nil {
		v.open.Set(false)
	}
	*v = listeningView{epoch: v.epoch + 1, open: v.open, rev: v.rev, prompt: v.prompt}
	bump(v.rev)
}

func (a *app) listeningAccount(lib *library, on bool) {
	if !isBooks(lib) {
		return
	}
	v := &a.books
	if !on {
		a.leaveBookProfile()
		v.reset()
		return
	}
	if !canResumeBooks(lib) && a.settings.Listening == nil && (v.open == nil || !v.open.Peek()) {
		return
	}
	a.readListener(lib)
}

func (a *app) readListener(lib *library) {
	p, ok := lib.src.(listening.Plugin)
	if !ok {
		return
	}
	v := &a.books
	if v.saving {
		return
	}
	v.epoch++
	epoch := v.epoch
	go func() {
		status := p.Listening(context.Background(), listening.Request{"op": "status"})
		a.post(func() {
			if v.epoch != epoch || a.libOf(lib.id) != lib {
				return
			}
			if ready := v.onReady; ready != nil {
				v.onReady = nil
				defer ready()
			}
			if status.Err != nil {
				v.message = status.Err.Error()
				bump(v.rev)
				return
			}
			if v.status.User != "" && v.status.User != status.User || v.session != nil && (status.User != v.session.User || status.Binding != v.session.Config.Binding()) {
				a.leaveBookProfile()
				v.reset()
			}
			if status.User == "" {
				v.message = T("Could not confirm the Tomato login, please sign in again")
			} else if v.session == nil {
				v.message = ""
			}
			if v.local != nil && status.Binding != v.status.Binding {
				v.local.Close()
				v.local = nil
			}
			v.status = status
			if c := a.settings.Listening; c != nil && status.Binding != "" && status.Binding == c.Binding() && v.session == nil {
				v.session = listening.New(p, *c, status)
				a.syncListening(false)
			} else if status.Binding != "" && v.session == nil {
				v.message = T("The WebDAV location changed, please confirm again")
			}
			if canResumeBooks(lib) && status.User != "" && v.writer() == nil {
				v.local = listening.New(p, listening.Config{}, status)
			}
			a.restoreBook()
			bump(v.rev)
		})
	}()
}

func (a *app) syncListening(again bool) {
	v := &a.books
	s := v.session
	if s == nil {
		return
	}
	if v.busy {
		v.again = v.again || again
		return
	}
	if v.retry != nil {
		v.retry.Stop()
	}
	v.busy = true
	bump(v.rev)
	speed := a.bookSpeed(s.User)
	go func() {
		result := s.SyncWithSpeed(speed)
		a.post(func() {
			if v.session != s {
				return
			}
			v.busy = false
			a.listeningResult(result)
			if result.Err != nil {
				v.retry = time.AfterFunc(time.Minute, func() {
					a.post(func() {
						if v.session == s {
							a.syncListening(false)
						}
					})
				})
			} else if lib := a.libOf(listening.Source); lib != nil {
				lib.homeAt = time.Time{}
				if d := lib.browses["history"]; d != nil {
					d.at = time.Time{}
				}
				if a.route.src == lib.id && !a.pl.Playing() {
					switch a.route.page {
					case pageHome:
						if !lib.homeLoading {
							a.loadHome(lib)
						}
					case pageBrowse:
						if a.route.id == "history" {
							a.loadBrowse(lib, "history", true)
						}
					case pageShow:
						a.refreshShow(lib, a.route.id)
					}
				}
			}
			if v.again {
				v.again = false
				a.syncListening(false)
			}
		})
	}()
}

func (a *app) listeningResult(r listening.Result) {
	v := &a.books
	if r.User != "" {
		v.status = r
		if a.rememberBookSpeed(r.User, r.Speed) {
			// 只改下次续听用的值，不重建正在朗读的音频。
			if err := a.settings.save(); err != nil {
				a.say(err.Error())
			}
		}
	}
	v.message = ""
	if r.Err != nil {
		v.message = r.Err.Error()
	}
	if r.Follow != nil {
		a.followListening(*r.Follow)
	}
	bump(v.rev)
}

// 另一台设备重听了也跟随：同章直接定位，换章按新落点重建队列；没在播这本书就只记下进度。
func (a *app) followListening(f listening.Follow) {
	cur := a.pl.Current()
	if cur == nil || cur.Source != listening.Source || cur.ShowID != f.Book || !a.pl.Playing() {
		return
	}
	if cur.ID == f.Book+"-"+f.Mark.Chapter {
		a.pl.Seek(time.Duration(f.Mark.Position) * time.Millisecond)
	} else if a.inAudiobook() {
		tr := *cur
		tr.ID, tr.StartAt = f.Book+"-"+f.Mark.Chapter, f.Mark.Position
		a.startBook(bookPick{Point: listening.Point{Track: tr, Tone: f.Mark.Tone, Finished: f.Mark.Duration > 0 && f.Mark.Position >= f.Mark.Duration}, follow: true})
		return
	} else {
		a.resumeBookFollow(*cur)
	}
	a.playNotice(T("Followed the latest position"))
}
func (a *app) bookCheckpoint(track music.Track, pos, duration time.Duration, reason string) {
	v := &a.books
	s := v.writer()
	if s == nil || track.Source != listening.Source || track.ShowID == "" {
		return
	}
	v.intent++
	if reason == "finish" && a.bookMode != nil {
		if order, at := a.pl.PlayOrder(); at+1 == len(order) {
			a.bookEnd(a.bookMode.Complete)
		}
	}
	if reason == "start" || reason == "tick" || reason == "seek" && a.pl.Playing() {
		s.Playing(track.ShowID)
	} else {
		s.Playing("")
	}
	req := checkpoint(track, pos, duration, reason)
	req["report"] = a.playReportOn(track.Source)
	saved := s.Local(req)
	go func() {
		r := <-saved
		a.post(func() {
			if v.writer() != s {
				return
			}
			if r.Err != nil {
				a.listeningResult(r)
				return
			}
			if r.Fallback && sameTrack(a.pl.Current(), &track) {
				a.say(T("Last voice unavailable, using the default one and an estimated position"))
				if r.Position != pos.Milliseconds() {
					a.pl.Seek(time.Duration(r.Position) * time.Millisecond)
				}
			}
			if r.User == s.User && canResumeBooks(a.libOf(track.Source)) {
				v.status.Latest = r.Latest
				bump(v.rev)
				if reason != "tick" {
					a.homeStale(track.Source)
					a.refreshShowOf(track)
				}
			}
			a.syncListening(true)
		})
	}()
}

func checkpoint(track music.Track, pos, duration time.Duration, reason string) listening.Request {
	return listening.Request{"op": "checkpoint", "id": track.ID, "position": pos.Milliseconds(), "duration": duration.Milliseconds(),
		"reason": reason, "name": track.Name, "album": track.Album.Name}
}

// 退出不依赖下一次界面刷新。先等本机写入，再给最后一次上传有限的时间。
func (a *app) finishListening() {
	s := a.books.writer()
	if s == nil {
		return
	}
	defer s.Close()
	tr := a.pl.Current()
	var saved <-chan listening.Result
	if tr != nil && tr.Source == listening.Source && a.pl.Playing() && !a.pl.Loading() {
		saved = s.Local(checkpoint(*tr, a.pl.Position(), 0, "quit"))
	}
	syncEnabled := s == a.books.session
	done := make(chan struct{})
	go func() {
		defer close(done)
		if saved != nil {
			<-saved
		}
		if syncEnabled {
			s.Sync()
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

// 恢复是一次有时限的用户操作。切歌、拖动、换账号后，迟到的结果只能留给下一次。
func (a *app) resumeBook(track music.Track, local func()) bool {
	if isChapter(&track) && canResumeBooks(a.libOf(track.Source)) {
		if sameTrack(&track, a.pl.Current()) {
			track.StartAt = a.pl.Position().Milliseconds()
		}
		a.startBook(bookPick{Point: listening.Point{Track: track}, resume: true})
		return true
	}
	return a.resumeBookAt(track, local, false)
}

// 跟随远端进度重来一次：同一本书正在播也允许停下重新定位。
func (a *app) resumeBookFollow(track music.Track) bool {
	return a.resumeBookAt(track, func() {}, true)
}

func (a *app) resumeBookAt(track music.Track, local func(), force bool) bool {
	v := &a.books
	s := v.session
	if s == nil || track.Source != listening.Source || track.ShowID == "" {
		return false
	}
	previous := a.pl.Current()
	if !force && a.pl.Playing() && previous != nil && previous.Source == track.Source && previous.ShowID == track.ShowID {
		return false
	}
	v.intent++
	intent := v.intent
	go func() {
		// 断网时仍采用插件最后落盘的位置，包括刚刚跟随到的章节。
		cached := make(chan listening.Result, 1)
		ready := make(chan listening.Result, 1)
		go func() {
			cached <- s.Resume(track.ID)
			r := s.Sync()
			if r.Err == nil {
				r = s.Resume(track.ID)
			}
			ready <- r
		}()
		var r listening.Result
		select {
		case r = <-ready:
		case <-time.After(2 * time.Second):
			r.Err = context.DeadlineExceeded
		}
		offline := r.Err != nil
		if offline {
			select {
			case r = <-cached:
			default:
			}
		}
		a.post(func() {
			if v.session != s || v.intent != intent || a.pl.Current() != previous {
				return
			}
			if r.Err == nil {
				a.listeningResult(r)
			}
			if r.Missing {
				a.say(T("Chapter not found in the catalog, please pick another"))
				return
			}
			if offline {
				a.say(T("Using the local position until the sync is back"))
				a.syncListening(true)
			}
			s.Playing(track.ShowID)
			if r.Err != nil || len(r.Queue) == 0 {
				local()
				return
			}
			lib := a.libOf(track.Source)
			if lib == nil {
				return
			}
			// 书级音色与播放页抽屉共用同一个设置，不改变全局音色或倍速。
			value := r.Tone
			if value == "0" {
				value = "auto"
			}
			key := toneKey(track.ShowID)
			if lib.src.Setting(key) != value {
				if err := lib.src.SetSetting(key, value); err != nil {
					a.say(T("Could not switch the voice, try again"))
					return
				}
				a.pl.InvalidateSource(lib.id)
			}
			// 热缓存里已有目录时沿用整套章节，避免用单条历史截断下一章。
			tracks := r.Queue
			index := 0
			if d := lib.shows[track.ShowID]; d != nil {
				for i := range d.episodes {
					if sameTrack(&d.episodes[i], &tracks[0]) {
						tracks = append([]music.Track(nil), d.episodes...)
						for j := range tracks {
							tracks[j].StartAt = 0
							tracks[j].Resume = false
						}
						tracks[i].StartAt = r.Queue[0].StartAt
						index = i
						break
					}
				}
			}
			a.pl.PlayTrackInOrder(tracks, index)
		})
	}()
	return true
}

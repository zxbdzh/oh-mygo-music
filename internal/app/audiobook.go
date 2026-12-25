package app

import (
	"context"
	"strings"
	"time"

	"mygo-music/internal/listening"
	"mygo-music/internal/music"
)

// 空目标表示一键续听；指定书只查这本书，点目录则固定到该章章首。
type bookPick struct {
	listening.Point
	resume, follow, home bool
}

type bookProblem struct {
	pick    bookPick
	message string
	claim   bool
}

func (a *app) beforePick(tr music.Track) bool {
	if isChapter(&tr) && canResumeBooks(a.libOf(tr.Source)) {
		// 详情页的续听按钮另走 resumeBook；显式点章要能从头重听已听完的末章。
		if a.route.page == pageShow {
			tr.StartAt = 0
		}
		a.startBook(bookPick{Point: listening.Point{Track: tr}, resume: tr.Resume && a.route.page != pageShow})
		return true
	}
	if a.waitingBook != nil {
		a.waitingBook = nil
		a.splitSpeed(false, "")
	}
	if m := a.bookMode; m != nil {
		a.restoreMusic(m, false, true)
	}
	return false
}

func (a *app) cancelBook() {
	v := &a.books
	if v.cancel != nil {
		v.cancel()
		v.cancel = nil
		v.onReady = nil
		bump(v.rev)
	}
}

func (a *app) bookError(q bookPick, message string) {
	a.cancelBook()
	a.books.problem = &bookProblem{pick: q, message: message}
	ensureSignal(&a.books.prompt).Set(true)
}

// 确认归属只改插件本机记录；不隐式打开同步，也不把确认前的旧会话发布到界面。
func (a *app) claimBooks(q bookPick, choice string) {
	lib := a.libOf(listening.Source)
	if !canResumeBooks(lib) {
		return
	}
	v := &a.books
	p, ok := lib.src.(listening.Plugin)
	if !ok || v.saving {
		return
	}
	user := v.status.User
	ctx, cancel := context.WithCancel(context.Background())
	v.cancel = cancel
	bump(v.rev)
	go func() {
		r := p.Listening(ctx, listening.Request{"op": "claim", "legacy": choice, "user": user})
		a.post(func() {
			if ctx.Err() != nil || v.status.User != user || a.libOf(lib.id) != lib {
				return
			}
			if r.Err != nil || r.User != user || r.Legacy != 0 {
				a.bookError(q, T("Could not read the audiobook progress: check the Tomato plugin version and login"))
				return
			}
			if a.waitingBook != nil && a.waitingBook.Music == nil {
				a.waitingBook = nil
				a.splitSpeed(true, user)
			}
			a.listeningResult(r)
			a.startBook(q)
		})
	}()
}

func (v *listeningView) writer() *listening.Session {
	if v.session != nil {
		return v.session
	}
	return v.local
}

func (a *app) startBook(q bookPick) {
	lib := a.libOf(listening.Source)
	if !canResumeBooks(lib) {
		return
	}
	a.cancelBook()
	v := &a.books
	ctx, cancel := context.WithCancel(context.Background())
	v.cancel = cancel
	bump(v.rev)
	p, ok := lib.src.(listening.Plugin)
	if !ok || v.saving {
		a.bookError(q, T("Could not read the audiobook progress: check the Tomato plugin version and login"))
		return
	}
	if v.status.User == "" {
		// 插件刚启动时也允许一次点击，不借用未确认身份的缓存。
		v.onReady = func() {
			if ctx.Err() == nil {
				if v.status.User == "" {
					a.bookError(q, T("Could not confirm the Tomato login, please sign in again"))
				} else {
					a.startBook(q)
				}
			}
		}
		a.readListener(lib)
		return
	}
	if v.status.Legacy > 0 {
		a.cancelBook()
		v.problem = &bookProblem{pick: q, claim: true}
		ensureSignal(&v.prompt).Set(true)
		return
	}
	if v.writer() == nil {
		v.local = listening.New(p, listening.Config{}, v.status)
	}
	user := v.status.User
	s, writer, speed := v.session, v.writer(), a.bookSpeed(user)
	cached := v.status
	latest := q.ID == ""
	q.home = q.home || latest
	go func() {
		point := q.Point
		var r listening.Result
		offline := false
		if latest || q.resume {
			// 本机读取排在暂停写入之后，网络和本机共用两秒预算。迟到结果不再参与此次选择。
			local := writer.Local(listening.Request{"op": "status"})
			var remote chan listening.Result
			if s != nil {
				remote = make(chan listening.Result, 1)
				go func(out chan<- listening.Result) { out <- s.SyncWithSpeed(speed) }(remote)
			}
			deadline := time.After(2 * time.Second)
			r = cached
			for local != nil || remote != nil {
				select {
				case r = <-local:
					local = nil
				case synced := <-remote:
					remote = nil
					if synced.Err == nil {
						r, local = synced, nil
					} else {
						offline = true
					}
				case <-deadline:
					offline, local, remote = true, nil, nil
				case <-ctx.Done():
					return
				}
			}
			if r.User == user && r.Err == nil {
				if r.Latest != nil && (latest || r.Latest.ShowID == q.ShowID) {
					point = *r.Latest
				} else if m, ok := r.Marks[q.ShowID]; ok {
					point.ID, point.StartAt, point.Tone = q.ShowID+"-"+m.Chapter, m.Position, m.Tone
					point.Finished = m.Duration > 0 && m.Position >= m.Duration
				}
			}
		}
		var cat listening.Result
		if point.ID != "" && ctx.Err() == nil && r.Err == nil {
			cat = p.Listening(ctx, listening.Request{"op": "catalog", "user": user, "id": point.ID, "finished": point.Finished})
		}
		a.post(func() {
			if ctx.Err() != nil || v.status.User != user || a.libOf(lib.id) != lib {
				return
			}
			if r.Err != nil || (latest || q.resume) && r.User != user || offline && point.ID == "" {
				a.bookError(q, T("Could not read the audiobook progress: check the Tomato plugin version and login"))
				return
			}
			if r.User != "" {
				r.Follow = nil // 此次用户操作已选好目标，不能再触发第二轮跟随。
				a.listeningResult(r)
			}
			if offline {
				a.say(T("Using the local position until the sync is back"))
			}
			if point.ID == "" {
				a.cancelBook()
				a.bookHome(false)
				return
			}
			if cat.Err != nil || cat.User != user || !validChapters(cat, point) {
				q.Point, q.resume = point, false
				message := T("Chapter not found in the catalog, please pick another")
				if cat.Err != nil {
					message = cat.Err.Error()
				}
				a.bookError(q, message)
				return
			}
			if cat.End {
				a.cancelBook()
				a.open(route{src: lib.id, page: pageShow, id: point.ShowID})
				a.bookEnd(cat.Complete)
				return
			}
			if point.Finished {
				point.StartAt = 0
			}
			if point.Tone != "" && !a.applyBookTone(lib, point.ShowID, point.Tone) {
				a.bookError(q, T("Could not switch the voice, try again"))
				return
			}
			rate := a.bookSpeed(user).Value
			if a.inAudiobook() && !q.resume {
				rate = a.pl.Speed()
			}
			a.pl.PrepareChapters(ctx, cat.Queue, cat.Index, time.Duration(point.StartAt)*time.Millisecond, rate, func() {
				a.cancelBook()
				a.enterBook(q.home, cat.Complete)
				if q.follow {
					a.playNotice(T("Followed the latest position"))
				}
			}, func(err error) {
				q.Point, q.resume = point, false
				a.bookError(q, err.Error())
			})
		})
	}()
}

// 不信任脚本返回的序号或音源，特别是同名书的不同朗读版本。
func validChapters(cat listening.Result, point listening.Point) bool {
	if cat.Missing || cat.Index < 0 || cat.Index >= len(cat.Queue) || point.ShowID == "" || point.StartAt < 0 || point.StartAt > 86400000 {
		return false
	}
	at := cat.Index
	if point.Finished && !cat.End {
		at--
	}
	if at < 0 || cat.Queue[at].ID != point.ID || cat.End && (!point.Finished || at != len(cat.Queue)-1) {
		return false
	}
	for i := range cat.Queue {
		t := &cat.Queue[i]
		book, chapter, ok := strings.Cut(t.ID, "-")
		if !ok || chapter == "" || book != point.ShowID || t.ShowID != book {
			return false
		}
		t.Source, t.StartAt, t.Resume = listening.Source, 0, false
	}
	return true
}

func (a *app) applyBookTone(lib *library, book, value string) bool {
	if value == "0" {
		value = "auto"
	}
	key := toneKey(book)
	return lib.src.Setting(key) == value || lib.src.SetSetting(key, value) == nil
}

func (a *app) bookEnd(complete bool) {
	if complete {
		a.playNotice(T("Book finished"))
	} else {
		a.playNotice(T("Caught up to the latest chapter"))
	}
}

// 一键进入只查番茄，保留音乐音源自己的搜索范围。
func (a *app) bookHome(keepPlayingPage bool) {
	lib := a.libOf(listening.Source)
	lib.lastSearchAll = false
	if a.library == lib {
		a.settings.SearchAll = false
	}
	r := route{src: lib.id, page: pageHome}
	if keepPlayingPage {
		a.show(r)
	} else {
		a.open(r)
	}
}

func (a *app) enterBook(home, complete bool) {
	if a.bookMode == nil {
		s, _ := a.pl.Session()
		m := &musicScene{Session: s, Playing: a.pl.Playing(), Profile: listening.Profile(a.books.status.User), origin: a.playSource}
		if a.route.src != listening.Source {
			m.page = a.currentPageIdentity()
		} else {
			for i := len(a.history) - 1; i >= 0; i-- {
				r := a.history[i]
				if l := a.libOf(r.src); l != nil && r.src != listening.Source {
					m.page = pageIdentity{r, l, l.listener()}
					break
				}
			}
		}
		m.Source = m.page.src
		if tr := s.Current(); tr != nil && m.Source == "" {
			m.Source = tr.Source
		}
		a.bookMode = m
		a.playSource = nil
		a.queueOpen.Set(false)
		a.closeNowPlayingDrawer()
		a.npPane.Set(paneLyrics)
	}
	a.bookMode.Complete = complete
	if home {
		a.bookHome(true)
	}
}

func (a *app) restoreMusic(m *musicScene, play, picking bool) {
	a.bookMode = nil
	a.queueOpen.Set(false)
	a.closeNowPlayingDrawer()
	if a.playSource == nil {
		a.playSource = m.origin
	}
	a.pl.ReturnMusic(m.Session, a.settings.PlaybackSpeed, play, picking)
	if m.Radio != "" && a.pl.Current() != nil {
		a.pl.AttachRadio(m.Radio, a.radioFeed(m.Radio))
	}
}

func (a *app) leaveBookProfile() {
	a.cancelBook()
	if m := a.bookMode; m != nil {
		a.restoreMusic(m, false, false)
	}
}

func (a *app) returnMusic() {
	m := a.bookMode
	if m == nil {
		return
	}
	if t := m.Current(); t != nil && t.Source != "" && a.libOf(t.Source) == nil {
		a.say(T("The plugin of this song is gone"))
		return
	}
	a.restoreMusic(m, m.Playing, false)
	if a.pl.Current() == nil {
		a.nowPlaying.Set(false)
	}
	r := m.page.route
	if lib := a.libOf(m.Source); lib != nil && lib == m.page.owner && lib.listener() == m.page.listener {
		a.show(r)
		return
	}
	src := m.Source
	if a.libOf(src) == nil {
		for _, lib := range a.libs {
			if lib.id != listening.Source {
				src = lib.id
				break
			}
		}
	}
	a.show(route{page: pageHome, src: src})
}

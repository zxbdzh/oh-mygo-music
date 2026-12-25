package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"

	"mygo-music/internal/listening"
	"mygo-music/internal/player"
)

// Where playback was left is kept in session.json in the user data
// directory: on quitting, and every little while as it plays, in case the
// app does not get to quit.

func sessionPath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "session.json"), nil
}

// 当前现场沿用旧字段，旧版仍能读取；只有听书时才附带返回音乐所需的数据。
type savedPlayback struct {
	player.Session
	Music *musicScene `json:"music,omitempty"`
}

type musicScene struct {
	player.Session
	Playing  bool   `json:"playing"`
	Source   string `json:"source"`
	Profile  string `json:"profile"`
	Complete bool   `json:"complete"`
	page     pageIdentity
	origin   *playSource
}

// saveSession keeps where playback is, if it moved on since last kept.
func (a *app) saveSession() {
	if a.waitingBook != nil {
		return
	}
	s, ok := a.pl.Session()
	if !ok {
		if a.savedSession == "" {
			return
		}
		// 空队列也覆盖旧快照，避免最后一项被移除后在下次启动复活。
		s = player.Session{At: -1}
	}
	b, err := json.Marshal(savedPlayback{s, a.bookMode})
	if err != nil || string(b) == a.savedSession {
		return
	}
	path, err := sessionPath()
	if err != nil {
		return
	}
	if os.WriteFile(path+".part", b, 0o600) == nil && os.Rename(path+".part", path) == nil {
		a.savedSession = string(b)
	}
}

// sessionEvery is how long after playback changed, and how often as it
// plays, the session is kept.
const sessionEvery = 30 * time.Second

// keepSession saves the session a while after playback changed, and every
// while again as it plays. Paused, nothing is due, and the app sleeps.
func (a *app) keepSession() {
	if a.sessionDue {
		return
	}
	a.sessionDue = true
	sessionAfter(sessionEvery, func() {
		a.sessionDue = false
		a.saveSession()
		if a.pl.Playing() {
			a.keepSession()
		}
	})
}

// sessionAfter runs fn on the main thread after d, without redrawing a
// window as Update would.
var sessionAfter = func(d time.Duration, fn func()) {
	time.AfterFunc(d, func() { mygo.RunOnMain(fn) })
}

// restoreSession picks up playback where it was left, paused, and the station
// it played, whose source goes on with it.
func (a *app) restoreSession() {
	if a.restored {
		return
	}
	a.restored = true
	// 首次启动没有旧会话时，旧倍速归音乐，不能等到首次听书才迁移。
	defer func() {
		if a.waitingBook == nil && !a.inAudiobook() {
			a.splitSpeed(false, "")
		}
	}()
	path, err := sessionPath()
	if err != nil {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var s savedPlayback
	if json.Unmarshal(b, &s) != nil {
		return
	}
	a.savedSession = string(b)
	if isChapter(s.Current()) && (s.Music != nil || canResumeBooks(a.libOf(listening.Source))) {
		a.waitingBook = &s
		a.restoreBook()
		return
	}
	a.pl.Restore(s.Session)
	if s.Radio != "" && a.pl.Current() != nil {
		a.pl.AttachRadio(s.Radio, a.radioFeed(s.Radio))
	}
}

// 身份未确认时连书名也不发布；换号或插件不可用时只能恢复原来的音乐，且暂停。
func (a *app) restoreBook() {
	s := a.waitingBook
	if s == nil {
		return
	}
	user := a.books.status.User
	enabled := canResumeBooks(a.libOf(listening.Source))
	if enabled && user == "" {
		return
	}
	a.waitingBook = nil
	if !enabled || s.Music != nil && s.Music.Profile != listening.Profile(user) {
		if s.Music != nil {
			a.restoreMusic(s.Music, false, false)
		}
		return
	}
	if s.Music == nil {
		// 旧会话未绑定身份，必须先确认记录归属。
		if a.books.status.Legacy > 0 {
			a.waitingBook = s
			return
		}
		a.splitSpeed(true, user)
		if last := a.books.status.Latest; last == nil || last.ShowID != s.Current().ShowID {
			return
		}
		s.Music = &musicScene{Profile: listening.Profile(user)}
	}
	a.splitSpeed(true, user)
	a.bookMode = s.Music
	a.pl.RestoreChapters(s.Session, a.bookSpeed(user).Value)
}

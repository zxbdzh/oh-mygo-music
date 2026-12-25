package app

import (
	"mygo-music/internal/listening"
	"mygo-music/internal/music"
)

func canResumeBooks(lib *library) bool {
	return isBooks(lib) && lib.src.Can("audiobook")
}

func isChapter(tr *music.Track) bool {
	return tr != nil && tr.Source == listening.Source && tr.ShowID != ""
}

func (a *app) inAudiobook() bool {
	return a.pl != nil && isChapter(a.pl.Current()) && canResumeBooks(a.libOf(listening.Source))
}

func (a *app) bookSpeed(user string) listening.Speed {
	if v := a.settings.BookSpeeds[listening.Profile(user)]; user != "" && v.Value >= 0.5 && v.Value <= 3 {
		return v
	}
	return listening.Speed{Value: 1}
}

func (a *app) rememberBookSpeed(user string, v listening.Speed) bool {
	if user == "" || !v.Newer(a.bookSpeed(user)) {
		return false
	}
	if a.settings.BookSpeeds == nil {
		a.settings.BookSpeeds = make(map[string]listening.Speed)
	}
	a.settings.BookSpeeds[listening.Profile(user)] = v
	return true
}

// 旧值只迁移一次。没有主动调速时间的旧值不能压过另一台设备的选择。
func (a *app) splitSpeed(wasBook bool, user string) {
	if a.settings.SplitSpeed {
		return
	}
	if wasBook && user != "" {
		a.rememberBookSpeed(user, listening.Speed{Value: a.settings.PlaybackSpeed, Updated: 1})
		a.settings.PlaybackSpeed = 1
	}
	a.settings.SplitSpeed = true
	if err := a.settings.save(); err != nil {
		a.say(err.Error())
	}
}

package app

import (
	"slices"
	"time"

	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// homeStale 让某个音源的首页在下次显示时重新加载：插件本地记录的续播位置
// 只在 played/stopped 后变化，不能让旧首页缓存挡一小时。
func (a *app) homeStale(source string) {
	a.post(func() {
		for _, lib := range a.libs {
			if lib.id == source {
				lib.homeAt = time.Time{}
			}
		}
	})
}

func (a *app) playReportOn(source string) bool {
	return !a.settings.PlayReportOff && !slices.Contains(a.settings.PlayReportOffSources, source)
}

// setupPlayReport 把一次播放的结束交给音源回传平台（听歌打卡）。
// 总开关和按源关闭都在这里判一次，player 只负责计时和结算。
func (a *app) setupPlayReport() {
	a.pl.PlayedDone = func(track music.Track) { a.refreshShowOf(track) }
	a.pl.Record = func(source string) bool {
		// 新版听书由串行 checkpoint 同时负责落盘和回传，避免旧回调晚到覆盖新章。
		if canResumeBooks(a.libOf(source)) {
			return false
		}
		on := a.playReportOn(source)
		if on {
			a.homeStale(source)
		}
		return on
	}
	a.pl.Reported = func(end player.PlayEnd) {
		reporter, ok := a.sourceByID(end.Track.Source).(music.PlayReporter)
		if !ok {
			return
		}
		// 插件要等网络，不能挡播放器所在的主线程。
		go func() {
			reporter.Stopped(end.Track, end.Heard, end.Duration, end.Position, end.Finished)
			a.homeStale(end.Track.Source)
			a.refreshShowOf(end.Track)
		}()
	}
	a.pl.Progress = func(track music.Track, position time.Duration) {
		if isChapter(&track) && canResumeBooks(a.libOf(track.Source)) {
			return
		}
		progress, ok := a.sourceByID(track.Source).(music.PlayProgress)
		if !ok {
			return
		}
		// 同上：插件回传走网络，放到后台，首页缓存随后标脏。
		go func() {
			progress.Progress(track, position)
			a.homeStale(track.Source)
		}()
	}
}

// canReportPlay 报告是否有源会上报播放；都没有时设置页不显示这一节。
// 直接问插件是否导出函数，不经过只缓存了常用能力的 caps。
func (a *app) canReportPlay() bool {
	for _, lib := range a.libs {
		if lib.src.Can("played") || lib.src.Can("stopped") {
			return true
		}
	}
	return false
}

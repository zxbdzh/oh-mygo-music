package app

import (
	"testing"

	"mygo-music/internal/listening"
	"mygo-music/internal/music"
)

// 只有上次退出时正在听书才带走旧倍速，重新启动和远端进度不能覆盖手动选择。
func TestBookSpeedMigration(t *testing.T) {
	a, src := newDAVBookApp()
	src.caps["audiobook"] = true
	a.books.status = src.result
	a.settings.PlaybackSpeed = 1.5
	a.splitSpeed(true, "guest")
	if a.settings.PlaybackSpeed != 1 || a.bookSpeed("guest").Value != 1.5 || a.bookSpeed("42").Value != 1 {
		t.Fatal("旧值归属错误")
	}
	a.pl.Cue([]music.Track{{Source: listening.Source, ID: "9-8", ShowID: "9"}})
	a.setPlaybackSpeed(1.25)
	r := src.result
	r.Speed = listening.Speed{Updated: a.bookSpeed("guest").Updated + 1, Value: 1.75}
	a.listeningResult(r)
	a.splitSpeed(true, "guest")
	if a.currentSpeed() != 1.25 || a.bookSpeed("guest").Value != 1.75 || a.settings.PlaybackSpeed != 1 {
		t.Fatal("远端语速抢占当前播放，或没有留给下次续听")
	}
	b := newTestApp()
	b.settings.PlaybackSpeed = 1.25
	b.splitSpeed(false, "guest")
	if b.settings.PlaybackSpeed != 1.25 || b.bookSpeed("guest").Value != 1 {
		t.Fatal("退出前的音乐倍速被带入听书")
	}
}

package player

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"mygo-music/internal/music"
)

// 候选未读到目标样本前不能改变原输出，取消或失败也不能抢播。
func TestChapterHandoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, posted, src := transitionPlayerFixture(t)
		p.Source = func(string) music.Source { return switchTestSource{recordingSource{src}} }
		pump := func() {
			synctest.Wait()
			pumpTransitionPosts(posted)
		}
		p.Restore(Session{Queue: []music.Track{{ID: "song", Source: "test"}}, Order: []int{0}, Shuffle: true, Repeat: RepeatOne, Position: 1000})
		pump()
		p.TogglePlay()
		pump()
		original := p.out
		var song Session
		var failure error
		chapters := []music.Track{{ID: "first", Source: "book"}, {ID: "second", Source: "book"}, {ID: "third", Source: "book"}}
		start := func(from time.Duration) {
			ctx, cancel := context.WithCancel(context.Background())
			p.CancelPending = cancel
			p.PrepareChapters(ctx, chapters, 0, from, 1.75, func() { song, _ = p.Session() }, func(err error) { failure = err })
		}
		start(9 * time.Second)
		pump()
		if failure == nil || p.out != original || !p.Playing() || p.Speed() != 1 || song.Queue != nil {
			t.Fatal("bad position changed playback")
		}
		failure = nil
		start(time.Second)
		synctest.Wait()
		p.TogglePlay()
		pump()
		if p.out != original || p.Playing() || song.Queue != nil || failure != nil {
			t.Fatal("late chapter stole playback after pause")
		}
		start(2 * time.Second)
		pump()
		if p.Current().ID != "first" || !p.Playing() || p.Speed() != 1.75 || p.Position() != 2*time.Second || !song.Shuffle || song.Repeat != RepeatOne || song.Position != 1000 {
			t.Fatalf("handoff: %v %v %v %+v", failure, p.Current(), p.Position(), song)
		}
		p.ToggleShuffle()
		p.CycleRepeat()
		p.Prev()
		if p.Shuffle() || p.Repeat() != RepeatOff || p.Current().ID != "first" {
			t.Fatal("chapter order changed")
		}
		pump()
		src.fail = "second"
		p.dropAhead()
		p.ended()
		pump()
		if p.Current().ID != "second" || p.Playing() || p.Err() == "" {
			t.Fatal("skipped failed chapter")
		}
		p.ReturnMusic(song, 1, false, false)
		pump()
		if p.Playing() || p.Current().ID != "song" || p.Speed() != 1 || !p.Shuffle() || p.Repeat() != RepeatOne || p.Position() != time.Second {
			t.Fatal("lost paused music scene")
		}
		p.stop()
		time.Sleep(200 * time.Millisecond)
		pump()
	})
}

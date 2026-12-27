package player

import (
	"testing"
	"testing/synctest"
	"time"

	"mygo-music/internal/music"
)

// 区间内重用解码流，不提前混入下一首；暂停、越界定位后旧定时器不能拉回播放头。
func TestLineLoopPlayback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, posted, _ := transitionPlayerFixture(t)
		p.PlayQueue([]music.Track{{ID: "one", Source: "test", Duration: 4000}, {ID: "two", Source: "test", Duration: 4000}}, 0)
		advance := func(n int) {
			for range n {
				synctest.Wait()
				pumpTransitionPosts(posted)
				advanceTransitionPlayer(p, posted, 480)
			}
		}
		advance(12)
		if !p.LoopLines(LineLoop{Start: 2 * time.Second, End: 3500 * time.Millisecond, Lines: 2}) {
			t.Fatal("could not loop")
		}
		advance(25)
		out := p.out
		advance(150)
		if p.Current().ID != "one" || p.Position() < 2*time.Second || p.Position() > 2400*time.Millisecond || out == nil || p.out != out {
			t.Fatalf("loop failed: %v at %v", p.Current(), p.Position())
		}
		p.TogglePlay()
		paused := p.Position()
		advance(170)
		if p.Position() != paused || p.Playing() {
			t.Fatal("loop unpaused")
		}
		p.TogglePlay()
		p.Seek(time.Second)
		advance(160)
		if p.LineLoop().Lines != 0 || p.Position() < 2400*time.Millisecond || p.Current().ID != "one" {
			t.Fatalf("outside seek: %v %v", p.Position(), p.LineLoop())
		}
		if !p.LoopLines(LineLoop{Start: 3 * time.Second, End: 4 * time.Second, Lines: 1}) {
			t.Fatal("last line")
		}
		advance(130)
		if p.Current().ID != "one" || p.Position() < 3*time.Second || p.Position() > 3400*time.Millisecond {
			t.Fatalf("end: %v, %v", p.Current(), p.Position())
		}
		p.Next()
		advance(20)
		if p.Current().ID != "two" || p.LineLoop().Lines != 0 {
			t.Fatal("loop survived next")
		}
		p.stop()
		time.Sleep(time.Second)
		pumpTransitionPosts(posted)
	})
}

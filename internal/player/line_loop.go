package player

import "time"

// LineLoop is scoped to a single play, independent of queue repeat and shuffle.
type LineLoop struct {
	Start, End time.Duration
	Lines      int
}

func (p *Player) LineLoop() LineLoop { return p.lineLoop }

func (p *Player) LoopLines(loop LineLoop) bool {
	if p.track == nil || p.Remote() || p.chapters || p.track.ShowID != "" || loop.Lines < 1 || loop.Start < 0 || loop.End > p.Duration() || loop.End-loop.Start < 200*time.Millisecond {
		return false
	}
	p.lineLoop = loop
	p.Seek(loop.Start)
	if !p.Playing() {
		p.TogglePlay()
	}
	return true
}

func (p *Player) StopLineLoop() {
	if p.lineLoop.Lines == 0 {
		return
	}
	p.lineLoop = LineLoop{}
	p.cancelLineTimer()
	p.sync()
}

func (p *Player) cancelLineTimer() {
	if p.lineTimer != nil {
		p.lineTimer.Stop()
		p.lineTimer = nil
	}
}

// 用实际音频进度校准每次回跳。暂停、缓冲和变速都不能靠墙钟推断播到了哪句。
func (p *Player) scheduleLineLoop() {
	p.cancelLineTimer()
	if p.lineLoop.Lines == 0 || p.out == nil || !p.playing || p.seeking {
		return
	}
	wait := time.Duration(float64(p.lineLoop.End-p.Position()) / p.speed)
	var timer *time.Timer
	timer = time.AfterFunc(max(wait, 10*time.Millisecond), func() {
		p.post(func() {
			if timer != p.lineTimer || !p.playing || p.out == nil {
				return
			}
			if p.Position() < p.lineLoop.End {
				p.scheduleLineLoop()
				return
			}
			p.restartLineLoop()
		})
	})
	p.lineTimer = timer
}

func (p *Player) restartLineLoop() {
	// 已有同一首的解码流，按单曲循环的方式回跳；每次都重新解析会导致网络歌反复加载。
	p.checkpoint("seek", p.lineLoop.Start)
	p.invalidateStageTempo()
	p.seekGen++
	p.out.Seek(p.lineLoop.Start)
	p.out.Play()
	p.sync()
}

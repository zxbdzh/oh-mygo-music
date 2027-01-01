package player

import (
	"context"
	"time"

	"mygo-music/internal/music"
)

func (p *Player) cancelPending() {
	if p.CancelPending != nil {
		p.CancelPending()
	}
}

func (p *Player) intercept(tracks []music.Track, at int) bool {
	if len(tracks) == 0 || p.BeforePick == nil {
		return false
	}
	p.cancelPending()
	return p.BeforePick(tracks[max(0, min(at, len(tracks)-1))])
}

// PrepareChapters 在原输出继续播放时预读目标章。交接回调在主线程截取原队列的最终位置。
func (p *Player) PrepareChapters(ctx context.Context, tracks []music.Track, at int, from time.Duration, speed float64, commit func(), failed func(error)) {
	if at < 0 || at >= len(tracks) || tracks[at].Unavailable {
		failed(music.ErrUnavailable)
		return
	}
	track := tracks[at]
	src := p.sourceOf(&track)
	if src == nil || !src.Can("stream") || src.Info().Playback == music.PlaybackRemote {
		failed(errNoSource)
		return
	}
	p.prepareSwitch(ctx, src, track, func() time.Duration { return from }, p.defaultQuality(), func() bool { return true }, func() int {
		commit()
		p.endRadio()
		p.dropAhead()
		p.chapters, p.speed = true, speed
		p.setQueue(tracks)
		p.shuffle, p.repeat = false, RepeatOff
		return at
	}, failed)
}

// RestoreChapters 启动时不自动出声，旧会话的随机和循环也不能传给章节。
func (p *Player) RestoreChapters(s Session, speed float64) {
	if s.Current() == nil {
		return
	}
	p.chapters, p.speed = true, speed
	s.At = s.Order[s.At]
	s.Shuffle, s.Repeat = false, RepeatOff
	for i := range s.Order {
		s.Order[i] = i
	}
	p.Restore(s)
}

// ReturnMusic 在主动点歌时仅放回原队列，插播沿用其顺序，不请求也不播放原曲。
func (p *Player) ReturnMusic(s Session, speed float64, play, picking bool) {
	p.chapters, p.speed = false, speed
	track := s.Current()
	if track == nil {
		if p.playing && p.out != nil {
			p.checkpoint("switch", p.Position())
		}
		p.settleReport(false)
		p.clearQueue()
		return
	}
	p.installQueue(s)
	from := time.Duration(s.Position) * time.Millisecond
	if picking {
		p.beginPlayback(s.At, false, from, &playbackAttempt{dir: stay}, *track, p.sourceOf(track))
		p.loading = false
		return
	}
	p.loadSkipping(s.At, 0, stay, play, from)
}

package player

import (
	"time"

	"mygo-music/internal/music"
)

// playReport 跟随一次播放，累计真正听到的时长，交给音源回传平台。
// 只接受外部喂进来的位置，不读音频输出，便于无设备地测试。
type playReport struct {
	track    music.Track
	duration time.Duration // 整首的长度，随曲目一起记下
	last     time.Duration // 上一次采样的位置
	heard    time.Duration // 本次播放实际听到的时长
	done     bool          // 已经结算过，一首只回传一次
}

// follow 开始跟随一首歌，pos 是它起播的位置。
func (r *playReport) follow(track music.Track, pos time.Duration) {
	r.track, r.duration, r.last, r.heard = track, track.Length(), pos, 0
	r.done = false
}

// reportTick 是采样间隔，也是单帧最多计入的时长：两者对齐，正常播放的增量
// 刚好一秒不会被截；拖动进度条或系统休眠造成的大跳变只算一秒。
const reportTick = time.Second

// PlayEnd 是一次播放的结算，交给音源回传平台。
type PlayEnd struct {
	Track    music.Track
	Heard    time.Duration // 实际听到的时长
	Duration time.Duration // 整首的长度
	// Position is where playback stood when it ended, unlike Heard, which
	// leaves out what was skipped and what an earlier play got through.
	Position time.Duration
	Finished bool // 是否自然放到结尾
}

// settle 结束本次播放，返回要回传的内容；一秒都没真听过就不返回。
func (r *playReport) settle(finished bool) *PlayEnd {
	if r.done || r.heard <= 0 {
		return nil
	}
	r.done = true
	return &PlayEnd{Track: r.track, Heard: r.heard, Duration: r.duration, Position: r.last, Finished: finished}
}

// progressEvery 是向音源回传位置的间隔：播放中官方进度也能跟着走，
// 不用等暂停或切歌。
const progressEvery = 30 * time.Second

// beginReport 开始跟随正在播放的歌，先把上一次播放结算掉。
func (p *Player) beginReport() {
	p.settleReport(false)
	p.progressAt = 0
	if p.track == nil {
		return
	}
	// 起播瞬间输出还停在定位前，报告的位置不能低于这次播放的起点。
	pos := p.Position()
	if pos < p.playFrom {
		pos = p.playFrom
	}
	p.report.follow(*p.track, pos)
	p.sampleReport()
}

// settleReport 结算当前这次播放；没真听过，或听众关了这个源，就不报。
// 本机统计（Listened）先收一份，不受源开关影响。
func (p *Player) settleReport(finished bool) {
	end := p.report.settle(finished)
	if end == nil {
		return
	}
	if p.Listened != nil {
		p.Listened(*end)
	}
	if p.Reported == nil {
		return
	}
	if p.Record != nil && !p.Record(end.Track.Source) {
		return
	}
	p.Reported(*end)
}

// sampleReport 每秒取一次位置交给计时；暂停后链停，恢复播放再由 sync 启动。
// 采样间隔与 reportTick 对齐，正常播放的增量刚好一秒。
func (p *Player) sampleReport() {
	// 没人关心结算或位置就不必计时，也让不设回调的测试完全不碰到定时器。
	if p.after == nil || p.sampling || !p.playing || (p.Reported == nil && p.Progress == nil && p.Listened == nil) {
		return
	}
	quiet := p.Quiet
	if quiet == nil {
		quiet = p.post
	}
	if quiet == nil {
		return
	}
	p.sampling = true
	p.after(reportTick, func() {
		quiet(func() {
			p.sampling = false
			pos := p.Position()
			p.report.tick(pos, p.playing)
			if p.playing && p.Progress != nil && p.track != nil {
				p.progressAt += reportTick
				if p.progressAt >= progressEvery {
					p.progressAt = 0
					// 回传可能等网络，不能挡住播放器所在的采样链。
					track := *p.track
					go p.Progress(track, pos)
				}
			}
			p.sampleReport()
		})
	})
}

func (r *playReport) tick(pos time.Duration, playing bool) {
	if !playing {
		// 暂停里位置可能被拖动或被远端同步，先对齐，恢复后不会把它算成收听。
		r.last = pos
		return
	}
	if delta := pos - r.last; delta > 0 {
		r.heard += min(delta, reportTick)
	}
	r.last = pos
}

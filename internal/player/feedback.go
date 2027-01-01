package player

import "slices"

// PlaybackFeedback 只提供已知阶段和错误分类，不把插件的原始错误交给界面。
type PlaybackFeedback struct {
	Attempt     int
	Source      string
	Stage       string
	Failure     string
	Tried       int
	PausedAfter int
	target      failureTarget
}

// FailedAhead 区分曲尾准备失败和当前曲目本身的失败。
func (f PlaybackFeedback) FailedAhead() bool {
	return f.Failure != "" && f.target.entry != 0 && f.target.playback == 0
}

// 队列 ID 区分重复入队，播放 ID 区分同一位置的不同播放实例。
type failureTarget struct {
	entry, playback uint64
}

func (p *Player) currentFailureTarget() failureTarget {
	if p.track == nil || p.at < 0 || p.at >= len(p.order) {
		return failureTarget{}
	}
	return failureTarget{p.QueueEntryID(p.order[p.at]), p.stagePlaybackID}
}

func (p *Player) setLiveFeedback(gen int, stage string, tried int) {
	p.liveMu.Lock()
	p.liveGen = gen
	p.liveStage = stage
	p.liveTried = tried
	p.liveMu.Unlock()
}

func (p *Player) setLiveStage(gen int, stage string) {
	p.liveMu.Lock()
	if p.liveGen == gen && p.liveStage != "recovering" {
		p.liveStage = stage
	}
	p.liveMu.Unlock()
}

func (p *Player) Feedback() PlaybackFeedback {
	if p.track == nil {
		return PlaybackFeedback{}
	}
	f := p.feedback
	f.Attempt = p.gen
	if f.Source == "" {
		f.Source = p.AudioTrack().Source
	}
	if p.loading {
		p.liveMu.Lock()
		if p.liveGen == p.gen {
			if p.liveStage != "" {
				f.Stage = p.liveStage
			}
			if p.liveTried > f.Tried {
				f.Tried = p.liveTried
			}
		}
		p.liveMu.Unlock()
	}
	if p.err == "" {
		f.Failure = ""
		if !p.loading {
			f.Stage = ""
			if p.Loading() && (p.remote == nil || !p.remote.started) {
				f.Stage = "buffering"
			}
		}
	} else if f.Failure == "" {
		f.Failure = "failed"
	}
	return f
}

func (p *Player) setFailure(source string, err error, target failureTarget) {
	p.liveMu.Lock()
	if p.liveGen == p.gen && (target.entry == 0 || target.playback != 0) {
		if p.liveStage != "" {
			p.feedback.Stage = p.liveStage
		}
		if p.liveTried > p.feedback.Tried {
			p.feedback.Tried = p.liveTried
		}
	}
	p.liveMu.Unlock()
	p.err = errorText(err)
	p.feedback.Source = source
	p.feedback.target = target
	p.feedback.Failure = failureCategory(err)
	if p.feedback.Failure == "" {
		p.feedback.Failure = "failed"
	}
}

// RetryCurrent 只重试按钮所属的一次失败，保留队列与当前位置。
func (p *Player) RetryCurrent(attempt int) {
	if attempt != p.gen || p.loading || p.err == "" || p.at < 0 || p.track == nil {
		return
	}
	if p.feedback.FailedAhead() {
		// 按原队列位置重试，不能重播已经结束的歌曲或误选同名项。
		index := p.queuedIndex(p.feedback.target.entry)
		if index >= 0 && p.sourceOf(&p.queue[index]) != nil {
			if at := slices.Index(p.order, index); at >= 0 {
				p.loadSkipping(at, 0, stay, true, 0)
			}
		}
		return
	}
	if p.sourceOf(p.track) != nil {
		p.loadSkipping(p.at, 0, stay, true, p.Position())
	}
}

// InvalidateSource 隔离退出账号、停用或替换之前发出的回调，同时保留队列。
func (p *Player) InvalidateSource(id string) {
	if pending := p.sourceSwitch; pending != nil && pending.source == id {
		pending.cancel()
		p.sourceSwitch = nil
	}
	if p.track == nil || p.track.Source != id && p.AudioTrack().Source != id {
		// 下个位置可能来自被切换的来源，不能从旧的预取直接交接。
		p.dropAhead()
		p.cancelTransitionPreparation()
		if p.feedback.FailedAhead() && p.feedback.Source == id {
			p.err, p.feedback = "", PlaybackFeedback{}
			p.sync()
		}
		return
	}
	from := p.Position()
	p.stopForFeed()
	if p.playback != nil {
		p.playback.audio, p.playback.quality, p.playback.rejected = nil, "", nil
		p.playback.reopenQuality = ""
	}
	p.gen++
	p.pending = from
	p.loading, p.playing, p.err = false, false, ""
	p.feedback = PlaybackFeedback{}
	p.clearLyrics()
	p.sync()
}

package player

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"mygo-music/internal/music"
)

type transitionPreparation struct {
	id             uint64
	index          int
	track          music.Track
	info           *music.Stream
	stream         stream
	watch          *watched
	playback       *playbackAttempt
	cancel         context.CancelFunc
	ready          bool
	failed         map[int]bool
	blocked        error
	context        context.Context
	lyrics         *lyricResult
	lyricsCancel   context.CancelFunc
	lyricsRevision uint64
	handoff        *transitionEvent
	switchFrame    int64
}

// RefreshTransitions 让尚未开始的过渡使用新设置，已经输出首帧的交叉保留原快照。
func (p *Player) RefreshTransitions() {
	p.commitTransitions()
	if p.transition != nil && p.transitionNext != nil && p.transition.startedID(p.transitionNext.id) {
		// 解码器可能已把当前过渡填入输出缓冲；参数变化只影响下一次过渡。
		return
	}
	p.cancelTransitionPreparation()
	p.prepareTransition()
}

func (p *Player) transitionSettings() TransitionSettings {
	if p.Transitions == nil {
		return DefaultTransitionSettings()
	}
	return p.Transitions()
}

func (p *Player) pauseFadeDuration() time.Duration {
	settings := p.transitionSettings()
	if !settings.PlaybackFade {
		return 0
	}
	return settings.PauseFadeOut
}
func (p *Player) playFadeDuration() time.Duration {
	settings := p.transitionSettings()
	if !settings.PlaybackFade {
		return 0
	}
	return settings.PlayFadeIn
}

func (p *Player) cancelTransitionPreparation() {
	if p.transitionCancel != nil {
		p.transitionCancel()
		p.transitionCancel = nil
	}
	if p.transitionNext != nil && p.transitionNext.cancel != nil {
		p.transitionNext.cancel()
	}
	if p.transition != nil {
		if p.out != nil && !p.transition.startedID(p.transitionID) {
			// 新曲可能只存在于提前解码的缓冲；用当前可听曲及位置重新加载以撤销它。
			position := p.Position()
			p.transitionNext = nil
			p.loadPlayback(p.at, 0, stay, p.playing, position, p.playback)
			return
		} else {
			p.transition.cancelNext()
		}
	}
	p.transitionNext = nil
}

func (p *Player) followingIndex(at int) int {
	if at < 0 || at >= len(p.order) {
		return -1
	}
	if p.repeat == RepeatOne {
		return at
	}
	if at+1 < len(p.order) {
		return at + 1
	}
	if p.repeat == RepeatAll && p.feed == nil {
		return 0
	}
	return -1
}

func consecutiveAlbumTracks(a, b music.Track, shuffle bool) bool {
	if a.Source != b.Source || strings.TrimSpace(a.Album.ID) == "" || a.Album.ID != b.Album.ID ||
		a.ID == b.ID || a.ShowID != "" || b.ShowID != "" || max(a.DiscNumber, 1) != max(b.DiscNumber, 1) {
		return false
	}
	if a.TrackNumber > 0 && b.TrackNumber > 0 {
		return b.TrackNumber == a.TrackNumber+1
	}
	// 随机碰上有明确轨号的相邻曲仍保留原衔接。缺号时只信专辑返回的原始顺序。
	return !shuffle && a.AlbumPosition > 0 && b.AlbumPosition == a.AlbumPosition+1
}

func (p *Player) continuousAfter(at int) bool {
	next := p.followingIndex(at)
	return next >= 0 && next != at && consecutiveAlbumTracks(p.queue[p.order[at]], p.queue[p.order[next]], p.shuffle)
}

func (p *Player) prepareTransition() {
	if p.chapters || p.track == nil || p.track.ShowID != "" || p.stopAfterTrack || p.transition == nil || p.out == nil || p.transitionNext != nil || !p.playing {
		return
	}
	if p.transition.hasTail() {
		return
	}
	index := p.followingIndex(p.at)
	if index < 0 || (!p.transitionSettings().Crossfade && !p.continuousAfter(p.at)) {
		return
	}
	// 单曲循环切过源或档位时，曲尾走原项重播，避免预读原平台覆盖手选音频。
	if index == p.at && p.playback != nil && p.playback.audio != nil {
		return
	}
	p.prepareTransitionAt(index, make(map[int]bool))
}

func (p *Player) prepareTransitionAt(index int, failed map[int]bool) {
	if p.transition == nil || index < 0 || index >= len(p.order) {
		return
	}
	track := p.queue[p.order[index]]
	if track.ShowID != "" {
		return
	}
	continuous := len(failed) == 0 && consecutiveAlbumTracks(*p.track, track, p.shuffle)
	preserveEnd := p.continuousAfter(index)
	trim := p.transitionSettings().Crossfade
	source := p.sourceOf(&track)
	if source != nil && source.Info().Playback == music.PlaybackRemote {
		return
	}
	p.transitionSequence++
	ctx, cancel := context.WithCancel(context.Background())
	preparation := &transitionPreparation{
		id: p.transitionSequence, index: p.order[index], track: track,
		playback: &playbackAttempt{dir: forward, preserveStart: continuous},
		cancel:   cancel, failed: failed, context: ctx,
	}
	p.transitionNext, p.transitionCancel = preparation, cancel
	quality := music.Qualities[len(music.Qualities)/2]
	if p.Quality != nil {
		quality = p.Quality()
	}
	pre := p.takeAhead(track, quality)
	generation := p.gen
	install := func(attempt context.Context, info *music.Stream, decoded stream, policy playbackPolicy, admit func(func() error) error) error {
		if trim {
			var failure error
			decoded, failure = trimSilenceStream(decoded, continuous, preserveEnd)
			if failure != nil {
				return failure
			}
		}
		prepared, failure := prepareStream(attempt, decoded, 0)
		if failure != nil {
			return failure
		}
		installed := make(chan error, 1)
		var accepted <-chan error
		var acknowledge chan error
		if admit != nil {
			acknowledge = make(chan error, 1)
			accepted = acknowledge
		}
		p.post(func() {
			if attempt.Err() != nil || p.gen != generation || p.transitionNext != preparation || p.transition == nil {
				installed <- context.Canceled
				return
			}
			preparation.info, preparation.stream = info, prepared
			setStreamTempoEnabled(prepared, p.stageTempoEnabled)
			preparation.playback.policy = policy
			preparation.watch = &watched{stream: prepared, now: p.now, ended: func() {}, failed: make(chan error, 1)}
			settings := p.transitionSettings()
			settings.continuous = continuous
			if preparation.index == p.order[p.at] {
				settings.Crossfade = false
			}
			gain := 1.0
			if p.Normalize != nil && p.Normalize() {
				gain = normGain(info)
			}
			var admission func() error
			var rejection func(error)
			if admit != nil {
				rejection = func(err error) {
					select {
					case acknowledge <- err:
					default:
					}
				}
				admission = func() error {
					err := admit(func() error { return attempt.Err() })
					if err == nil {
						rejection(nil)
					}
					return err
				}
			}
			buffer := newTransitionBuffer(newTransitionDecoder(preparation.watch))
			p.transition.queueConfigured(buffer, settings, preparation.id, gain, admission, rejection)
			// 原样接续没有交叠区间，无需为判断切换时刻提前请求歌词。
			if settings.Crossfade && !continuous && (settings.AutoMix || settings.CrossfadeDuration > 0) {
				if info != nil && info.PlaybackID != "" {
					preparation.track.PlaybackID = info.PlaybackID
				}
				p.prefetchTransitionLyrics(preparation, source)
			}
			preparation.ready = true
			installed <- nil
		})
		select {
		case failure = <-installed:
		case <-attempt.Done():
			return attempt.Err()
		}
		if failure != nil {
			return failure
		}
		if accepted != nil {
			select {
			case failure = <-accepted:
				return failure
			case <-attempt.Done():
				return attempt.Err()
			}
		}
		return nil
	}
	go func() {
		var failure error
		var info *music.Stream
		var decoded stream
		if pre != nil {
			select {
			case <-pre.done:
				failure = pre.err
			case <-ctx.Done():
				failure = ctx.Err()
			}
		}
		if failure == nil {
			info, decoded, failure = p.open(source, track, quality, pre)
		}
		if failure == nil {
			download, _ := decoded.source()
			stop := context.AfterFunc(ctx, func() { download.Close() })
			failure = install(ctx, info, decoded, playbackPolicy{}, nil)
			stop()
			if failure != nil {
				decoded.Close()
			}
		}
		if failure != nil {
			p.post(func() {
				if generation == p.gen && p.transitionNext == preparation {
					p.transitionPreparationFailed(preparation, failure)
				}
			})
		}
	}()
}

func (p *Player) transitionPreparationFailed(preparation *transitionPreparation, failure error) {
	if p.transitionNext != preparation {
		return
	}
	if preparation.blocked != nil {
		return
	}
	if p.transition != nil {
		p.transition.cancelNext()
	}
	preparation.cancel()
	// 准备失败不修改 A 的 current、音量或播放历史；不可跳过错误留到真实曲尾再处理。
	if errors.Is(failure, music.ErrSignIn) || errors.Is(failure, music.ErrSetup) {
		preparation.blocked = failure
		preparation.ready = false
		return
	}
	preparation.failed[preparation.index] = true
	limit := min(len(p.order), maxConsecutiveFailures)
	if len(preparation.failed) >= limit || p.repeat == RepeatOne {
		preparation.blocked = failure
		preparation.ready = false
		return
	}
	start := -1
	for position, index := range p.order {
		if index == preparation.index {
			start = position
			break
		}
	}
	for step := 1; step < len(p.order); step++ {
		position := (start + step) % len(p.order)
		if position <= p.at && p.repeat != RepeatAll {
			break
		}
		index := p.order[position]
		if index != p.order[p.at] && !preparation.failed[index] {
			p.transitionNext = nil
			p.prepareTransitionAt(position, preparation.failed)
			return
		}
	}
	preparation.blocked = failure
	preparation.ready = false
}

func (p *Player) watchTransitions(generation int, out audioOutput) {
	if p.transitionDone != nil {
		close(p.transitionDone)
	}
	done := make(chan struct{})
	p.transitionDone = done
	post := p.post
	if p.Quiet != nil {
		post = p.Quiet
	}
	go func() {
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				post(func() {
					if p.gen == generation && p.out == out && p.playing {
						p.commitTransitions()
						p.prepareTransition()
					}
				})
			}
		}
	}()
}

func (p *Player) commitTransitions() {
	// 暂停淡出可能碰到曲尾；先保留事件，恢复播放后再推进，避免 EOF 覆盖暂停意图。
	if p.transition == nil || p.out == nil || !p.playing {
		return
	}
	frame := int64(math.Round(p.out.Position().Seconds() * 48000))
	events := p.transition.eventsAt(frame)
	if prep := p.transitionNext; prep != nil && prep.handoff != nil {
		// 新曲提前结束或失败时先交接再处理终点，不能把结束事件留在旧曲上。
		if frame < prep.switchFrame && len(events) == 0 {
			return
		}
		events = append([]transitionEvent{*prep.handoff}, events...)
		prep.handoff = nil
	}
	for i, event := range events {
		if event.ended {
			if event.id != p.transitionID {
				continue
			}
			if event.failed != nil {
				if p.playback != nil && p.playback.policy.candidate > 0 {
					continue
				}
				source, from := p.AudioTrack().Source, p.Position()
				p.stop()
				p.pending = from
				p.feedback.Stage = "buffering"
				p.loadFailed(source, event.failed, 0, forward)
			} else {
				p.ended()
			}
			return
		}
		if event.id == 0 {
			if event.failed == nil {
				wanted := p.playing
				p.playing = true
				p.record()
				p.playing = wanted
			}
			continue
		}
		preparation := p.transitionNext
		if preparation == nil || preparation.id != event.id {
			continue
		}
		if event.failed != nil {
			p.transitionPreparationFailed(preparation, event.failed)
			continue
		}
		if event.crossfade && preparation.switchFrame == 0 && i == len(events)-1 {
			preparation.switchFrame = p.lyricSwitchFrame(event, preparation)
			if frame < preparation.switchFrame {
				preparation.handoff = &event
				return
			}
		}
		position := -1
		for order, index := range p.order {
			if index == preparation.index {
				position = order
				break
			}
		}
		if position < 0 {
			continue
		}
		p.transitionNext, p.transitionCancel = nil, nil
		p.at = position
		p.track = &preparation.track
		p.info, p.stream, p.watch = preparation.info, preparation.stream, preparation.watch
		p.stagePlaybackID++
		p.playback = preparation.playback
		p.gain = normGain(p.info)
		p.transitionStart = event.frame
		p.transitionOffset = silenceTrimOffset(preparation.stream)
		p.transitionID = event.id
		p.applyGain()
		p.pending = 0
		p.recorded = ""
		p.err = ""
		p.feedback = PlaybackFeedback{}
		p.loading = false
		p.clearLyrics()
		if p.info != nil && p.info.PlaybackID != "" {
			p.track.PlaybackID = p.info.PlaybackID
			p.queue[preparation.index].PlaybackID = p.info.PlaybackID
		}
		wanted := p.playing
		p.playing = true
		p.record()
		p.playing = wanted
		p.loadCover(p.gen, p.track)
		p.handoffLyrics(preparation)
		if p.playback.policy.candidate > 0 {
			p.monitorDownload(p.gen, p.out, p.stream)
		}
		p.sync()
		p.refill()
		p.prepareTransition()
	}
}

func (output *transitionOutput) discardTail() {
	output.mu.Lock()
	defer output.mu.Unlock()
	if output.tail != nil {
		output.retired = append(output.retired, output.tail)
		output.tail = nil
	}
	output.overlap, output.progress = 0, 0
}

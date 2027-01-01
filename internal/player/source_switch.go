package player

import (
	"context"
	"errors"
	"io"
	"slices"
	"time"

	"mygo-music/internal/music"
)

type sourceSwitch struct {
	source string
	cancel context.CancelFunc
}

// CanSwitchSource 确认提示仍属于当前播放实例，而不是另一队列位置或下一次播放。
func (p *Player) CanSwitchSource(fb PlaybackFeedback) bool {
	if p.track == nil || p.chapters || p.track.ShowID != "" || p.Loading() || fb != p.Feedback() {
		return false
	}
	if fb.Failure == "" {
		return p.info != nil || p.Ready()
	}
	return fb.target.entry != 0 && fb.target.playback != 0 && fb.target == p.currentFailureTarget()
}

// AudioTrack 是解码和重新取流的目标。喜欢、队列、播放记录仍使用 Current。
func (p *Player) AudioTrack() *music.Track {
	if p.playback != nil && p.playback.audio != nil {
		return p.playback.audio
	}
	return p.track
}

func (p *Player) defaultQuality() string {
	if p.Quality != nil {
		return p.Quality()
	}
	return music.Qualities[len(music.Qualities)/2]
}

func (p *Player) RequestedQuality() string {
	if p.playback != nil && p.playback.quality != "" {
		return p.playback.quality
	}
	return p.defaultQuality()
}

// 单曲循环沿用该项的取流选择，但新一遍允许重新尝试曾失败的候选。
func (p *Player) replayAttempt() *playbackAttempt {
	if p.playback == nil {
		return nil
	}
	return &playbackAttempt{dir: stay, policy: p.playback.policy, audio: p.playback.audio, quality: p.playback.quality, reopenQuality: p.playback.reopenQuality}
}

func (p *Player) rejectAudio(track music.Track) {
	if p.playback.rejected == nil {
		p.playback.rejected = make(map[[2]string]bool)
	}
	p.playback.rejected[[2]string{track.Source, track.ID}] = true
}

func (p *Player) AudioRejected(track music.Track) bool {
	return p.playback != nil && p.playback.rejected[[2]string{track.Source, track.ID}]
}

func (p *Player) RejectCandidate(fb PlaybackFeedback, track music.Track) {
	if p.playback != nil && p.CanSwitchSource(fb) {
		p.rejectAudio(track)
	}
}

func (p *Player) CancelSourceSwitch() {
	if p.sourceSwitch != nil {
		p.sourceSwitch.cancel()
		p.sourceSwitch = nil
	}
}

// ErrSourceSwitchRemoteNotStopped 表示未能确认原远端播放器已停播。
var ErrSourceSwitchRemoteNotStopped = errors.New("source switch: remote playback not confirmed stopped")

// 未确认同录音的版本只允许手选，从头播放。
func (p *Player) SwitchSource(fb PlaybackFeedback, track music.Track, failed func(error)) bool {
	return p.switchAudio(fb, track, nil, p.RequestedQuality(), false, failed)
}

// ResumeSource 只供宿主通过同录音校验后使用。
func (p *Player) ResumeSource(fb PlaybackFeedback, track music.Track, failed func(error)) bool {
	return p.switchAudio(fb, track, p.Position, p.RequestedQuality(), false, failed)
}

func (p *Player) SwitchQuality(fb PlaybackFeedback, quality string, failed func(error)) bool {
	if p.track == nil || p.info == nil || fb.Failure != "" || !slices.Contains(music.Qualities, quality) {
		return false
	}
	return p.switchAudio(fb, *p.AudioTrack(), p.Position, quality, true, failed)
}

func (p *Player) switchAudio(fb PlaybackFeedback, track music.Track, position func() time.Duration, quality string, sameSource bool, failed func(error)) bool {
	target, seek := p.currentFailureTarget(), p.seekGen
	p.commitTransitions()
	if target != p.currentFailureTarget() || !p.CanSwitchSource(fb) || track.ID == "" || track.Source == "" || track.Unavailable || track.Preview || track.ShowID != "" ||
		!sameSource && (track.Source == p.AudioTrack().Source && track.ID == p.AudioTrack().ID || p.AudioRejected(track)) {
		return false
	}
	src := p.sourceOf(&track)
	if src == nil || !src.Can("stream") || src.Info().Playback == music.PlaybackRemote {
		return false
	}
	p.prepareSwitch(context.Background(), src, track, position, quality, func() bool {
		return target == p.currentFailureTarget() && seek == p.seekGen && p.CanSwitchSource(fb)
	}, nil, func(err error) {
		if !sameSource && p.playback != nil && !errors.Is(err, ErrSourceSwitchRemoteNotStopped) {
			p.rejectAudio(track)
		}
		if failed != nil {
			failed(err)
		}
	})
	return true
}

// 先验证目标位置有可读样本，必要时确认远端停播。只有主线程的 install 能交接队列。
func (p *Player) prepareSwitch(parent context.Context, src music.Source, track music.Track, position func() time.Duration, quality string, valid func() bool, install func() int, failed func(error)) {
	var from time.Duration
	if position != nil {
		from = position()
	}
	if p.sourceSwitch != nil {
		p.sourceSwitch.cancel()
	}
	// 插件自身有调用时限，媒体响应和首批样本也必须有等待上限。
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	pending := &sourceSwitch{source: track.Source, cancel: cancel}
	p.sourceSwitch = pending
	go func() {
		info, s, err := p.openWithFeedback(ctx, src, track, quality, nil, nil, nil, install == nil)
		if err == nil && install == nil && shortSample(track, s) {
			s.Close()
			s, err = nil, music.ErrUnavailable
		}
		if err == nil {
			dl, _ := s.source()
			stop := context.AfterFunc(ctx, dl.Close)
			prepared, failure := prepareStream(ctx, s, from)
			stop()
			if failure != nil {
				s.Close()
				s, err = nil, failure
			} else {
				s = prepared
			}
		}
		current := func() bool {
			p.commitTransitions()
			return p.sourceSwitch == pending && parent.Err() == nil && valid()
		}
		finished := false
		var stopWaiting func() bool
		finish := func(err error) {
			if finished {
				return
			}
			finished = true
			if stopWaiting != nil {
				stopWaiting()
			}
			defer cancel()
			valid := current()
			if p.sourceSwitch == pending {
				p.sourceSwitch = nil
			}
			if err == nil {
				err = ctx.Err()
			}
			if !valid || err != nil {
				if s != nil {
					s.Close()
				}
				if valid {
					failed(err)
				}
				return
			}

			at, original, play := p.at, track, true
			attempt := &playbackAttempt{dir: stay}
			if install != nil {
				at = install()
			} else {
				// 等待期间可以暂停。仅失败后的主动换源或自动恢复需要重新起播。
				original, play = *p.track, p.playing || p.err != ""
				attempt.audio, attempt.quality = &track, quality
				if p.playback != nil {
					attempt.rejected, attempt.recorded = p.playback.rejected, p.playback.recorded
					// 同一录音续播或切档后再定位，仍保留专辑接缝的曲首静音。
					attempt.preserveStart = position != nil && p.playback.preserveStart
				}
				// 已确认原远端停止，避免 beginPlayback 再发一次暂停。
				p.remote = nil
			}
			gen := p.beginPlayback(at, play, from, attempt, original, src)
			p.publishTrack(gen, p.sourceOf(p.track), p.track)
			p.loading = false
			if err := p.startLoaded(context.Background(), gen, s, info, quality, nil); err != nil {
				s.Close()
				p.stop()
				p.loadFailed(track.Source, err, 0, stay)
			}
		}
		var ready func(error)
		ready = func(err error) {
			if err == nil && ctx.Err() == nil && current() {
				// 取流期间旧输出仍在播放。只在主线程读取进度，跨出预读区才回后台补读。
				if position != nil && install == nil {
					from = max(from, position())
					prepared := s.(*preparedStream)
					frame := int64(from) * int64(s.SampleRate()) / int64(time.Second)
					skip := (frame - prepared.frame) * int64(s.Channels())
					if skip >= int64(len(prepared.first)) {
						go func() {
							failure := prepared.catchUp(ctx, frame)
							p.post(func() { ready(failure) })
						}()
						return
					}
					prepared.first = prepared.first[skip:]
					prepared.frame, prepared.active = frame, from == 0
				}
				var old music.Source
				if p.track != nil {
					old = p.sourceOf(p.AudioTrack())
				}
				if p.remote != nil {
					old = p.remote.src
				}
				if old != nil && old.Info().Playback == music.PlaybackRemote {
					// 原生远端接口不能中断调用；到期先释放候选，迟到确认只清理一次。
					stopWaiting = context.AfterFunc(ctx, func() {
						p.post(func() { finish(ErrSourceSwitchRemoteNotStopped) })
					})
					// 沿用远端命令队列。用户后续恢复或重试，不会被已经发出的暂停反向覆盖。
					p.cmds.add(func() {
						err := confirmRemoteStopped(ctx, old)
						p.post(func() { finish(err) })
					})
					return
				}
			}
			finish(err)
		}
		p.post(func() { ready(err) })
	}()
}

// 从已解码处向前追，不对流式 MP3 再做按字节估算的跳转。
func (s *preparedStream) catchUp(ctx context.Context, frame int64) error {
	dl, _ := s.source()
	stop := context.AfterFunc(ctx, dl.Close)
	defer stop()
	channels := int64(s.Channels())
	for (frame-s.frame)*channels >= int64(len(s.first)) {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.frame += int64(len(s.first)) / channels
		n, err := s.stream.Read(s.first[:cap(s.first)])
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if n == 0 {
			return io.ErrNoProgress
		}
		s.first = s.first[:n]
	}
	return nil
}

// 有些插件只给试听地址，不提供标志。只在已知长度显著短于歌曲时拦截。
func shortSample(track music.Track, s stream) bool {
	frames := trustedStreamLength(s)
	if frames <= 0 || s.SampleRate() <= 0 {
		return false
	}
	duration := time.Duration(frames) * time.Second / time.Duration(s.SampleRate())
	return duration <= 90*time.Second && duration+10*time.Second < track.Length()
}

func confirmRemoteStopped(ctx context.Context, src music.Source) error {
	if ctx.Err() != nil {
		return ErrSourceSwitchRemoteNotStopped
	}
	state, err := src.RemoteState()
	if err == nil && (state == nil || !state.Playing) {
		return nil
	}
	// 查询失败时远端可能还在播。暂停命令成功也可能早于实际停播，必须再查一次。
	if ctx.Err() != nil || src.RemotePause() != nil || ctx.Err() != nil {
		return ErrSourceSwitchRemoteNotStopped
	}
	state, err = src.RemoteState()
	if err != nil || state != nil && state.Playing || ctx.Err() != nil {
		return ErrSourceSwitchRemoteNotStopped
	}
	return nil
}

package player

import (
	"context"
	"errors"
	"time"

	"mygo-music/internal/music"
)

type sourceSwitch struct {
	source string
	cancel context.CancelFunc
}

// CanSwitchSource 确认提示仍属于当前播放实例，而不是另一队列位置或下一次播放。
func (p *Player) CanSwitchSource(fb PlaybackFeedback) bool {
	return fb.Failure != "" && fb.target.entry != 0 && fb.target.playback != 0 &&
		!p.Loading() && fb == p.Feedback() && fb.target == p.currentFailureTarget()
}

// ErrSourceSwitchRemoteNotStopped 表示未能确认原远端播放器已停播。
var ErrSourceSwitchRemoteNotStopped = errors.New("source switch: remote playback not confirmed stopped")

// SwitchSource 验证备用音频可读且原远端已停播后，才替换失败的队列位置并从头开播。
func (p *Player) SwitchSource(fb PlaybackFeedback, track music.Track, failed func(error)) bool {
	p.commitTransitions()
	if !p.CanSwitchSource(fb) ||
		track.ID == "" || track.Source == p.track.Source || track.Unavailable {
		return false
	}
	src := p.sourceOf(&track)
	if src == nil || !src.Can("stream") || src.Info().Playback == music.PlaybackRemote {
		return false
	}
	track.PlaybackID = ""
	p.prepareSwitch(context.Background(), src, track, 0, func() bool { return p.CanSwitchSource(fb) }, func() int {
		// 只换本队列项，保留队列 ID、随机顺序和电台续播状态。
		p.queue[p.order[p.at]] = track
		return p.at
	}, failed)
	return true
}

// 先验证目标位置有可读样本，必要时确认远端停播。只有主线程的 install 能交接队列。
func (p *Player) prepareSwitch(parent context.Context, src music.Source, track music.Track, from time.Duration, valid func() bool, install func() int, failed func(error)) {
	if p.sourceSwitch != nil {
		p.sourceSwitch.cancel()
	}
	// 插件自身有调用时限，媒体响应和首批样本也必须有等待上限。
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	pending := &sourceSwitch{source: track.Source, cancel: cancel}
	p.sourceSwitch = pending
	quality := music.Qualities[len(music.Qualities)/2]
	if p.Quality != nil {
		quality = p.Quality()
	}
	go func() {
		info, s, err := p.openWithFeedback(ctx, src, track, quality, nil, nil, nil)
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

			at := install()
			gen := p.beginPlayback(at, true, from, &playbackAttempt{dir: stay}, track, src)
			p.publishTrack(gen, src, p.track)
			p.loading = false
			if err := p.startLoaded(context.Background(), gen, s, info, quality, nil); err != nil {
				s.Close()
				p.stop()
				p.loadFailed(track.Source, err, 0, stay)
			}
		}
		p.post(func() {
			if err == nil && ctx.Err() == nil && current() {
				var old music.Source
				if p.track != nil {
					old = p.sourceOf(p.track)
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
		})
	}()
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

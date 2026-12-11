package player

import (
	"context"
	"time"

	"github.com/egoist/mygo"

	"mygo-music/internal/music"
)

type mediaControls interface {
	OnCommand(func(mygo.MediaCommand, time.Duration)) func()
	Set(mygo.NowPlayingInfo)
	SetPlayback(mygo.PlaybackState, time.Duration)
	Clear()
}

type systemMedia struct {
	controls mediaControls
	off      func()
	track    *music.Track
	artwork  []byte
	duration time.Duration
	commands mygo.MediaCommand
}

// StartSystemMedia 把桌面播放器接到 MyGo 自带的系统会话，不再注册硬件媒体键。
func (p *Player) StartSystemMedia() { p.startSystemMedia(mygo.NowPlaying) }

func (p *Player) startSystemMedia(controls mediaControls) {
	if p.media != nil {
		return
	}
	m := &systemMedia{controls: controls}
	p.media = m
	m.off = controls.OnCommand(func(cmd mygo.MediaCommand, position time.Duration) {
		// 宿主已把原生事件转到主线程；再排队是为了与窗口更新走同一路。
		track, gen, playbackID := m.track, p.gen, p.stagePlaybackID
		p.post(func() {
			if p.media != m || track == nil {
				return
			}
			p.commitTransitions()
			if p.track != track || p.gen != gen || p.stagePlaybackID != playbackID || cmd&m.commands == 0 {
				return
			}
			switch cmd {
			case mygo.MediaPlay, mygo.MediaPause:
				// 加载时也沿用控件的播放意图；重复请求只校正系统状态，不重开流或反向切换。
				if (cmd == mygo.MediaPlay) != p.playing {
					p.TogglePlay()
				} else {
					p.syncSystemMedia()
				}
			case mygo.MediaNext:
				p.Next()
			case mygo.MediaPrevious:
				p.Prev()
			case mygo.MediaSeek:
				if duration := p.Duration(); duration > 0 && p.canSystemSeek() {
					p.Seek(min(max(0, position), duration))
				}
			}
		})
	})
	p.syncSystemMedia()
}

// StopSystemMedia 先撤掉订阅再清空系统会话；延迟结果不能在退出时重新发布。
func (p *Player) StopSystemMedia() {
	if m := p.media; m != nil {
		p.media = nil
		if p.coverCancel != nil {
			p.coverCancel()
			p.coverCancel = nil
		}
		m.off()
		m.controls.Clear()
	}
}

func (p *Player) canSystemSeek() bool {
	return p.out != nil || p.remote != nil && p.remote.started && p.remote.src.Can("remoteSeek")
}

func (p *Player) syncSystemMedia() { p.publishSystemMedia(false) }

func (p *Player) publishSystemMedia(artworkChanged bool) {
	m := p.media
	if m == nil {
		return
	}
	t := p.track
	if t == nil {
		if m.track != nil {
			m.track, m.artwork = nil, nil
			m.controls.Clear()
		}
		return
	}
	duration := max(0, p.Duration())
	position := max(0, p.Position())
	if duration > 0 {
		position = min(position, duration)
	}
	state := mygo.PlaybackPaused
	switch {
	case p.playing && !p.loading && p.Ready() && !p.awaiting:
		// MyGo 无加载态且 Rate=0 按 1 外推；加载期间保持 Paused 冻结位置，不改变播放意图。
		state = mygo.PlaybackPlaying
	case !p.playing && (p.err != "" || p.playback != nil && p.playback.completed):
		state = mygo.PlaybackStopped
	}
	commands := mygo.MediaPlay | mygo.MediaPause
	// 手动上一首/下一首沿用队列环绕；电台到尾部仍可获取下一首。
	if len(p.order) > 1 {
		commands |= mygo.MediaPrevious | mygo.MediaNext
	}
	if p.feed != nil && !p.awaiting {
		commands |= mygo.MediaNext
	}
	if duration > 0 && p.canSystemSeek() {
		commands |= mygo.MediaSeek
	}
	changedTrack := m.track != t
	if changedTrack {
		m.artwork = nil
	}
	if changedTrack || artworkChanged || m.duration != duration || m.commands != commands {
		m.track, m.duration, m.commands = t, duration, commands
		m.controls.Set(mygo.NowPlayingInfo{
			Title: t.Name, Artist: t.ArtistNames(), Album: t.Album.Name, Artwork: m.artwork,
			Duration: duration, Position: position, State: state, Commands: commands,
		})
	} else {
		m.controls.SetPlayback(state, position)
	}
}

// SystemArtwork, when set, turns the bytes of a cover into ones the system
// media session can show other apps, such as a JPEG of a HEIC cover.
var SystemArtwork func([]byte) []byte

// loadCover 沿用音源封面的请求规则，只把仍属于当前会话的结果交给系统。
func (p *Player) loadCover(gen int, t *music.Track) {
	if p.coverCancel != nil {
		p.coverCancel()
		p.coverCancel = nil
	}
	m, coverURL := p.media, t.Album.ImageURL
	if m == nil || coverURL == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.coverCancel = cancel
	go func() {
		cover, err := music.FetchContext(ctx, music.SizedImage(coverURL, 600))
		if err == nil && SystemArtwork != nil {
			cover = SystemArtwork(cover)
		}
		if err == nil {
			p.post(func() {
				if p.media == m && p.track == t && p.gen == gen {
					m.artwork = cover
					p.publishSystemMedia(true)
				}
			})
		}
	}()
}

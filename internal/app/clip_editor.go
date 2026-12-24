package app

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// 一次精剪独占时间线和试听，不把拖动中的值写进分享快照或作品版本。
type clipEditor struct {
	t        *clipTimeline
	track    music.Track
	share    *shareDraft
	video    *videoPreview
	original clipEdit
	list     *ui.ScrollState

	ctx             context.Context
	cancel          context.CancelFunc
	audio           *player.ClipPreview
	opening         bool
	from, to        time.Duration
	path, recording string
	tempDir         string
	pending         atomic.Pointer[preparedClip]
	playback        previewPlayback
	resume          bool
	beforeHead      float64
	leave           func()
	ask             *ui.Signal[bool]
}

func (d *shareDraft) clipPadding() (time.Duration, time.Duration) {
	if !d.clipPaddingSet {
		return time.Second, time.Second
	}
	return d.clipLead, d.clipTail
}

func (d *shareDraft) followRange(lead, tail time.Duration) (time.Duration, time.Duration, bool) {
	duration := d.track.Length()
	// 先复用发布入口的真实时间校验；不能从已截到曲首曲尾的默认区间倒推留白。
	if _, _, ok := shareClipRange(d.lines, d.selected, duration, d.timingReliable); !ok {
		return 0, 0, false
	}
	first, last := duration, time.Duration(0)
	for i, on := range d.selected {
		if on {
			first = min(first, d.lines[i].At)
			last = max(last, lyricSourceEnd(d.lines, i, duration))
		}
	}
	return max(0, first-lead), min(duration, last+tail), true
}

func (a *app) beginShareClip(d *shareDraft) {
	if d == nil || a.sharing != d || d.clipEditor != nil || d.inShareTrial() || d.onlinePublishing || d.exporting {
		return
	}
	lead, tail := d.clipPadding()
	start, end, ok := d.followRange(lead, tail)
	if !ok {
		d.status = T("Clip mode requires selected lyrics with reliable timing")
		a.shareChanged(d)
		return
	}
	if p := a.videoPreview; p != nil {
		if p.editor != nil {
			p.editor.pause(a)
		} else if p.active() {
			p.pause(a, true)
		}
	}
	manual := d.clipEnd > d.clipStart
	if manual {
		start, end = d.clipStart, d.clipEnd
	}
	t := &clipTimeline{start: start, end: end, head: start, lines: d.lines, reliable: d.timingReliable,
		manual: manual, lead: lead, tail: tail, fadeInMs: d.fadeInMs, fadeOutMs: d.fadeOutMs}
	if d.clipHead >= start && d.clipHead < end {
		t.head = d.clipHead
	}
	e := &clipEditor{t: t, track: d.track, share: d}
	d.clipEditor = e
	t.onFollow = func() {
		t.start, t.end, _ = d.followRange(t.lead, t.tail)
		t.head = t.start
		t.reveal(t.head)
	}
	t.onCancel = func() {
		if d.clipEditor == e {
			a.closeShareClip(d)
		}
	}
	t.onDone = func() {
		if !e.current(a) {
			return
		}
		// 不在原草稿上试写，否则校验失败也会改变下次发布的参数。
		check := *d
		check.fadeInMs, check.fadeOutMs = t.fadeInMs, t.fadeOutMs
		if err := check.checkShareClip(t.start.Milliseconds(), t.end.Milliseconds()); err != nil {
			t.warn(err.Error())
			return
		}
		lo, hi, _ := d.clipRange()
		changed := lo != t.start || hi != t.end || d.fadeInMs != t.fadeInMs || d.fadeOutMs != t.fadeOutMs
		if e.recording != "" && d.track.PlaybackID != e.recording {
			d.track.PlaybackID, changed = e.recording, true
		}
		d.clipStart, d.clipEnd = 0, 0
		if t.manual {
			d.clipStart, d.clipEnd = t.start, t.end
		}
		d.clipLead, d.clipTail, d.clipPaddingSet = t.lead, t.tail, true
		d.fadeInMs, d.fadeOutMs, d.clipHead = t.fadeInMs, t.fadeOutMs, t.head
		a.closeShareClip(d)
		if changed {
			d.onlineRevision++
			a.requestShareRenderFor(d)
		}
	}
	e.bind(a)
	a.shareChanged(d)
}

func (a *app) leaveShareClip(next func()) bool {
	return a.sharing != nil && a.sharing.clipEditor.confirmLeave(next)
}

// 在改动路由、历史或当前草稿之前询问；只有导航成功才消费离开动作。
func (e *clipEditor) confirmLeave(next func()) bool {
	if e == nil {
		return false
	}
	if e.t.edit() == e.original {
		e.t.onCancel()
		return false
	}
	if !e.ask.Peek() {
		e.leave = next
		e.ask.Set(true)
	}
	return true
}
func (a *app) closeShareClip(d *shareDraft) {
	if e := d.clipEditor; e != nil {
		d.clipEditor = nil
		e.close(a)
		a.shareChanged(d)
	}
}

func (a *app) shareClipWorkspace(d *shareDraft, width, height float32) {
	e := d.clipEditor
	if e == nil {
		return
	}
	ui.Column().Key("share-clip-workspace").Style(s.Width(width), s.Height(height)).Children(func() {
		ui.Row().Style(s.Height(44), s.NoShrink(true), s.PaddingX(14), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(d.track.Name+" · "+d.track.ArtistNames()).Style(s.Grow(1), s.MinWidth(0), s.FontSize(14), s.FontWeight(600), s.SingleLine(true)).TooltipTruncated()
			ui.Text(T("Listening Link")+" / "+T("Edit Clip")).Style(s.FontSize(14), s.FontWeight(650))
			if q, ok := qualityLabel(qualityLevels, d.onlineQuality); ok {
				ui.Text(q).Style(s.FontSize(12), s.TextColor(a.pal.muted))
			}
		})
		e.workspace(a, width, height-44, func(w, h float32) {
			cardWidth := min(w*.48, h)
			e.lyricList(a, w-cardWidth, h)
			ui.Box().Style(s.Width(cardWidth), s.Height(h), s.Padding(8), s.Background(a.pal.sidebar)).Children(func() {
				if d.preview != nil {
					ui.Image(d.preview).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill)).Label(T("Card Preview"))
				} else {
					ui.Text(T("Card Preview")).Style(s.TextColor(a.pal.muted))
				}
			})
		})
	})
}

func (e *clipEditor) lyricList(a *app, width, height float32) {
	t, p, c := e.t, a.pal, ui.Current()
	index := ui.NewMemo(func() int { t.rev.Get(); return t.lineAt(t.head) })
	ui.ScrollView().Key("clip-lyrics").TrackScroll(e.list).Style(s.Width(width), s.Height(height), s.Padding(4, 8)).Children(func() {
		for i, line := range t.lines {
			_, _, ok := t.lineTime(i)
			row := ui.ButtonBase().Key(i).Label(line.Text).Disabled(!ok).Style(s.Height(40), s.NoShrink(true), s.Align(s.Center), s.PaddingX(8), s.Radius(6),
				s.Hover(s.Background(p.hover)), s.Checked(s.Background(p.selectedTint()))).Checked(func() bool { return index.Get() == i })
			row.OnClick(func() { t.locateLine(i, c.Modifiers()&ui.Shift != 0) }).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					if ok {
						ui.Text(shareClipTime(line.At)).Style(s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(p.muted), s.NoShrink(true))
					}
					ui.Text(line.Text).Style(s.FontSize(13), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).TooltipTruncated()
				})
			})
		}
	})
	ui.Watch(index.Get, func(i, _ int) {
		if i < 0 {
			i = max(0, lyrics.Index(t.lines, t.head))
		}
		e.list.ScrollTo(0, max(0, float32(i)*40+20-height/2))
	})
}

func (e *clipEditor) workspace(a *app, width, height float32, preview func(float32, float32)) {
	t := e.t
	// 拖动和试听只重画轨道；改变放大状态才重新分配上下两区，保留同一份时间线。
	ui.DynamicOn(func() bool { t.rev.Get(); return t.expanded }, func(expanded bool) {
		track := min(height-113, max(218, height*.4))
		if expanded {
			track = min(height-113, max(290, height*.62))
		}
		top, panel := height-track-1, min(380, max(290, width*.34))
		ui.Row().Style(s.Width(width), s.Height(top), s.Overflow(s.Clip)).Children(func() {
			preview(width-panel-1, top)
			ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(a.pal.hairline))
			a.clipInspector(t, panel, top)
		})
		ui.Box().Style(s.Height(1), s.Background(a.pal.hairline))
		a.clipTimelineView(t, width, track)
	})
	a.dialog(e.ask, func(back, panel ui.Element) {
		back.Style(s.Background(s.RGBA(0, 0, 0, .45)))
		panel.Style(s.Width(420), s.Padding(20), s.Gap(16), s.Radius(16), s.Background(a.pal.bg))
		ui.Text(T("Finish this clip before leaving?")).Style(s.FontSize(16), s.FontWeight(650))
		ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Wrap(true)).Children(func() {
			finish := func(action func()) {
				if !e.current(a) {
					return
				}
				e.ask.Set(false)
				action()
				// 越界封面或无效淡化会留在剪辑页，用户修正前不得继续跳转。
				if e.ctx.Err() != nil && e.leave != nil {
					e.leave()
				}
			}
			actionButton(T("Continue Editing")).AutoFocus().OnClick(func() { e.ask.Set(false) })
			actionButton(T("Discard changes")).OnClick(func() { finish(t.onCancel) })
			primaryButton(T("Finish and leave")).OnClick(func() { finish(t.done) })
		})
	})
	watchTimer(func() bool { t.rev.Get(); return t.playing && e.audio != nil }, func(running bool) time.Duration {
		if !running {
			return 0
		}
		e.tick(a)
		return time.Second / stageVideoFPS
	})
}

func (e *clipEditor) bind(a *app) {
	t := e.t
	e.ctx, e.cancel = context.WithCancel(context.Background())
	e.original, e.list, e.ask = t.edit(), ui.NewScrollState(), ui.NewSignal(false)
	t.duration, t.fadeSupported, t.rev = e.track.Length(), true, ui.NewSignal(0)
	t.onRetryWave = func() { e.loadWave(a) }
	t.onPlay = func(from, to time.Duration) { e.listen(a, from, to) }
	t.onStop = func() { e.pause(a) }
	t.onSeek = func(at time.Duration) {
		if t.playing {
			if at < e.from || at >= e.to {
				e.pause(a)
			} else if e.audio != nil {
				e.audio.Seek(at)
			}
		}
		e.position(at)
	}
	e.loadWave(a)
}

func (e *clipEditor) current(a *app) bool {
	if e.ctx.Err() != nil || a.quitting {
		return false
	}
	if d := e.share; d != nil {
		return a.sharing == d && d.clipEditor == e && d.open != nil && d.open.Peek() && e.track.Source == d.track.Source && e.track.ID == d.track.ID && e.track.PlaybackID == d.track.PlaybackID
	}
	return a.videoPreview == e.video && e.video.editor == e
}

// 分析和打开解码器串行进行，最多有一份结果等主线程领取。
// 退出时窗口可能丢弃已投递的回调，关页与后台任务都要能回收尚未领取的资源。
type preparedClip struct {
	audio   *player.ClipPreview
	tempDir string
}

func (p *preparedClip) release() {
	if p.audio != nil {
		p.audio.Close()
	}
	if p.tempDir != "" {
		os.RemoveAll(p.tempDir)
	}
}

func (e *clipEditor) releasePending() {
	if p := e.pending.Swap(nil); p != nil {
		p.release()
	}
}

func (e *clipEditor) postPrepared(a *app, p *preparedClip, apply func()) {
	e.pending.Store(p)
	if e.ctx.Err() != nil {
		e.releasePending()
	}
	a.post(func() {
		if !e.pending.CompareAndSwap(p, nil) {
			return
		}
		if !e.current(a) {
			p.release()
			return
		}
		apply()
	})
}

// 分析与试听共用已确认的同一份本地文件。远程地址不能交给波形解码器。
func (e *clipEditor) loadWave(a *app) {
	t := e.t
	if t.loading || !e.current(a) {
		return
	}
	path, recording := e.path, e.recording
	var src music.Source
	var quality string
	if p := e.video; p != nil {
		src, quality = p.job.src, p.job.quality
		if p.job.audioPath != "" {
			path, recording = p.job.audioPath, p.job.track.PlaybackID
		}
	} else if lib := a.trackLib(&e.track); lib != nil {
		src, quality = lib.src, e.share.onlineQuality
	}
	if path == "" && e.track.Source == local.ID && a.local != nil {
		path, recording = a.local.TrackPath(e.track.ID), e.track.PlaybackID
	}
	pl, tr := a.pl, e.track
	// 仅沿用这份已连接曲库的试听权限，失联时不向当前浏览的其他音源索取同名 ID。
	if src != nil && tr.Source != "" && src.Info().ID != tr.Source {
		src = nil
	}
	canPrepare := src != nil && a.canDownload(&tr)
	t.loading, t.waveError = true, ""
	t.redraw()
	go func() {
		var tempDir string
		if path == "" {
			path, recording = pl.Cache.CachedClipPath(tr, quality)
		}
		if path == "" && src != nil && e.ctx.Err() == nil {
			var st *music.Stream
			var err error
			if s, ok := src.(interface {
				StreamContext(context.Context, string, string) (*music.Stream, error)
			}); ok {
				st, err = s.StreamContext(e.ctx, tr.ID, quality)
			} else {
				st, err = src.Stream(tr.ID, quality)
			}
			if err == nil && st != nil && e.ctx.Err() == nil && (tr.PlaybackID == "" || st.PlaybackID == tr.PlaybackID) {
				if file, ok := music.PathOf(st.URL); ok {
					path, recording = file, st.PlaybackID
				} else if canPrepare && e.ctx.Err() == nil {
					// 波形与试听共用同一份临时文件，不重新解析可能换版本的流。
					tr.PlaybackID = st.PlaybackID
					if song, err := pl.FindSongWithStream(src, tr, quality, st); err == nil {
						if path, err = savePreviewAudio(e.ctx, song); err == nil {
							recording, tempDir = song.PlaybackID, filepath.Dir(path)
						}
					}
				}
			}
		}
		wave, err := player.AnalyzeClip(e.ctx, path)
		if tempDir != "" && (err != nil || len(wave) == 0 || e.ctx.Err() != nil) {
			os.RemoveAll(tempDir)
			tempDir = ""
		}
		e.postPrepared(a, &preparedClip{tempDir: tempDir}, func() {
			t.loading = false
			if err != nil || len(wave) == 0 {
				t.waveError = T("Waveform unavailable for this recording")
			} else {
				t.wave = wave
				e.path, e.recording, e.tempDir = path, recording, tempDir
			}
			t.redraw()
			if t.playing && e.audio == nil {
				e.openAudio(a)
			}
		})
	}()
}

func (e *clipEditor) position(at time.Duration) {
	e.t.head = at
	if e.video != nil {
		e.video.position.Set(at.Seconds())
	}
	e.t.redraw()
}

func (e *clipEditor) listen(a *app, from, to time.Duration) {
	if !e.current(a) {
		return
	}
	t := e.t
	e.from, e.to = from, to
	e.position(t.head)
	if t.playing && e.audio == nil {
		return // 准备中改听另一端，沿用请求，回调读取最后一次范围。
	}
	if !t.playing {
		e.playback = previewPlaybackOf(a.pl)
	}
	t.playing, t.playError = true, ""
	if e.audio != nil {
		e.play(a)
		return
	}
	t.playError = T("Preparing clip preview…")
	t.redraw()
	if !t.loading {
		e.openAudio(a)
	}
}

func (e *clipEditor) openAudio(a *app) {
	t, path, from, to := e.t, e.path, e.from, e.to
	if path == "" || a.pl.Remote() && a.pl.Playing() || e.playback != previewPlaybackOf(a.pl) {
		t.playing, t.playError = false, T("Could not preview clip")
		t.redraw()
		return
	}
	// 同一编辑器只打开一次文件。停止后又试听时，复用在途解码器，play 按最新范围定位。
	if e.opening {
		return
	}
	e.opening = true
	tempDir := e.tempDir
	go func() {
		audio, err := player.OpenClipPreview(path, from, to)
		e.postPrepared(a, &preparedClip{audio: audio, tempDir: tempDir}, func() {
			e.opening = false
			if !t.playing {
				if audio != nil {
					audio.Close()
				}
				return
			}
			if err != nil {
				// 旧范围定位失败时，新选段仍可能正常打开；范围未变时直接报错，避免循环重试。
				if from != e.from || to != e.to {
					e.openAudio(a)
					return
				}
				t.playing, t.playError = false, T("Could not preview clip")
				t.redraw()
				return
			}
			e.audio = audio
			e.play(a)
		})
	}()
}

func (e *clipEditor) play(a *app) {
	if e.playback != previewPlaybackOf(a.pl) || a.pl.Remote() && a.pl.Playing() {
		e.pause(a)
		return
	}
	t := e.t
	e.audio.SetRange(e.from, e.to, t.head)
	e.audio.SetFadeRange(t.start, t.end, time.Duration(t.fadeInMs)*time.Millisecond, time.Duration(t.fadeOutMs)*time.Millisecond)
	e.audio.SetVolume(a.volume, a.settings.Normalize)
	if a.pl.Playing() {
		e.resume = true
		a.pl.PauseForPreview()
		e.playback = previewPlaybackOf(a.pl)
	}
	e.audio.Play()
	t.playError = ""
	t.redraw()
}

func (e *clipEditor) tick(a *app) {
	if !e.current(a) || e.playback != previewPlaybackOf(a.pl) {
		e.pause(a)
		return
	}
	if at := e.audio.Position(); at < e.to && e.audio.Playing() {
		e.position(max(e.from, at))
	} else if e.t.loop {
		e.position(e.from)
		e.audio.Seek(e.from)
		e.audio.Play()
	} else {
		e.position(e.to)
		e.pause(a)
	}
}

func (e *clipEditor) pause(a *app) {
	if e.audio != nil {
		e.audio.Pause()
	}
	e.t.playing, e.t.playError = false, ""
	e.t.redraw()
	// 同一首歌重新入队也视作手动切歌，不能用歌曲 ID 判断是否续播。
	resume := e.resume && !a.quitting && e.playback == previewPlaybackOf(a.pl) && !a.pl.Playing()
	e.resume = false
	if resume {
		a.pl.TogglePlay()
	}
}

func (e *clipEditor) close(a *app) {
	e.cancel()
	e.releasePending()
	e.pause(a)
	if e.audio != nil {
		e.audio.Close()
		e.audio = nil
	}
	if e.tempDir != "" {
		os.RemoveAll(e.tempDir)
	}
}

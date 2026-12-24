package app

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/player"
)

// 编辑器拥有自己的试听和舞台。重排控件、改样式或选择封面都不重置它们。
type videoPreview struct {
	job       stageVideoJob
	view      *ui.Signal[*mygo.WebView]
	position  *ui.Signal[float64]
	revision  *ui.Signal[int]
	state     *ui.Signal[previewState]
	lines     []lyrics.Line
	start     time.Duration
	end       time.Duration
	loop      bool
	lyricFail bool
	editor    *clipEditor

	audio    *player.ClipPreview
	loading  context.CancelFunc
	request  int
	original previewPlayback
	resume   bool
}

type previewState int

const (
	previewIdle previewState = iota
	previewLoading
	previewPlaying
	previewFailed
)

// 记录队列项而非歌名，重复入队的同一首也不能被旧的预览续播。
type previewPlayback struct {
	entry, playback uint64
	seek            uint64
	playing         bool
}

func previewPlaybackOf(pl *player.Player) previewPlayback {
	order, at := pl.PlayOrder()
	var entry uint64
	if at >= 0 && at < len(order) {
		entry = pl.QueueEntryID(order[at])
	}
	// 暂停状态下直接定位不会改变 SeekRev，节奏版本仍会更新。
	return previewPlayback{entry, pl.StagePlaybackID(), pl.StageTempoRevision(), pl.Playing()}
}

func (p *videoPreview) active() bool {
	return p.state.Peek() == previewLoading || p.state.Peek() == previewPlaying
}

func (p *videoPreview) samePlayback(pl *player.Player) bool {
	return p.original == previewPlaybackOf(pl)
}

func (a *app) beginVideoClip(d *stageVideoDraft, p *videoPreview, choices *ui.Signal[int]) {
	if p != a.videoPreview || p.editor != nil || d.work.busy() || d.track.Length() <= 0 {
		return
	}
	p.pause(a, true)
	start, end := d.clipStart, d.clipEnd
	if end <= start {
		start, end = 0, d.track.Length()
	}
	t := &clipTimeline{video: true, manual: true, loop: true, start: start, end: end, head: clipSliderTime(p.position.Peek()),
		lead: time.Second, tail: time.Second, fadeInMs: d.fadeInMs, fadeOutMs: d.fadeOutMs, coverAt: d.coverAt, coverSet: d.cover == "frame"}
	e := &clipEditor{t: t, track: d.track, video: p, beforeHead: p.position.Peek()}
	p.editor = e
	e.bind(a)
	e.videoLyrics()
	work, portrait := d.work, d.portrait
	finish := func(commit bool) {
		if !e.current(a) || d.work != work || d.portrait != portrait {
			return
		}
		if commit {
			if work.busy() {
				t.warn(T("Task in progress"))
				return
			}
			// 两个画幅分存切点，但必须与试听、导出的录音一致。
			if id := e.recording; id != "" {
				d.track.PlaybackID, work.Track.PlaybackID, p.job.track.PlaybackID = id, id, id
			}
			d.clip, d.clipStart, d.clipEnd = true, t.start, t.end
			d.fadeInMs, d.fadeOutMs = t.fadeInMs, t.fadeOutMs
			if t.coverSet {
				d.cover, d.coverAt = "frame", t.coverAt
			} else if d.cover == "frame" {
				d.cover, d.coverAt = "", 0
			}
			a.saveVideoEditorDraft(d)
		} else {
			p.position.Set(e.beforeHead)
		}
		p.editor = nil
		e.close(a)
		bump(choices)
	}
	t.onCancel = func() { finish(false) }
	t.onDone = func() { finish(true) }
	bump(choices)
}

// 舞台时钟用原曲时间减去本曲校准，时间线则把来源时间加回该偏移，避免两边错帧。
func (e *clipEditor) videoLyrics() {
	t, job := e.t, &e.video.job
	t.lines = append([]lyrics.Line(nil), job.lines...)
	t.reliable = false
	for i := range t.lines {
		line := &t.lines[i]
		if line.AtSource {
			line.At = max(0, line.At+job.lyricDelay)
			t.reliable = true
		}
		if line.EndSource {
			line.End += job.lyricDelay
		}
	}
	t.redraw()
}

// 返回 true 表示待用户处理未确认的剪辑，原导航此时不能继续。
func (a *app) leaveVideoClip(next func()) bool {
	return a.videoPreview != nil && a.videoPreview.editor.confirmLeave(next)
}

func (d *stageVideoDraft) previewRange() (time.Duration, time.Duration) {
	if d.clip {
		return d.clipStart, d.clipEnd
	}
	return 0, d.track.Length()
}

func (a *app) mountVideoPreview(d *stageVideoDraft, choices *ui.Signal[int]) *videoPreview {
	start, end := d.previewRange()
	p := &videoPreview{
		job:      stageVideoJob{track: d.track, instance: 1, epoch: 1},
		view:     ui.NewSignal[*mygo.WebView](nil),
		position: ui.NewSignal(max(start, min(end, d.coverAt)).Seconds()),
		revision: ui.NewSignal(0),
		state:    ui.NewSignal(previewIdle),
		start:    start,
		end:      end,
	}
	p.job.ctx, p.job.cancel = context.WithCancel(context.Background())
	a.initVideoTrack(&p.job)
	a.videoPreview = p
	ui.OnCleanup(func() { p.close(a) })
	if !p.job.linesLoaded {
		p.loadLyrics(a)
	}
	if a.win != nil && !a.stageWeb.failed {
		a.win.Update(func() {
			if a.videoPreview == p && !a.quitting {
				a.openPreviewView(p)
			}
		})
	}
	ui.Watch(choices.Get, func(_, _ int) {
		if p.editor != nil {
			return
		}
		p.loop = d.clip
		if lo, hi := d.previewRange(); lo != p.start || hi != p.end {
			p.start, p.end = lo, hi
			at := clipSliderTime(p.position.Peek())
			if at < lo || at >= hi {
				at = lo
			}
			p.position.Set(at.Seconds())
			if p.audio != nil {
				p.audio.SetRange(lo, hi, at)
			}
		}
		p.job.options = stageVideoOptionsOf(*d)
		if p.audio != nil {
			p.applyFades()
		}
		p.job.look = a.stageVideoLookFor(p.job.track, p.job.options)
		p.updateScene(a)
	})
	if url := d.track.Album.ImageURL; url != "" {
		ui.Watch(func() *artwork { return a.art.watch(sized(url, 600), true) }, func(art, _ *artwork) {
			if art != nil {
				p.job.cover = art.stageJPEG
				a.saveVideoAlbum(d.work, art.stageJPEG)
				p.updateScene(a)
			}
		})
	}
	c := ui.Current()
	ui.Watch(func() bool { return c.WindowHidden().Get() || a.nowPlaying.Get() }, func(hidden, _ bool) {
		if hidden && p.editor != nil {
			p.editor.pause(a)
		}
		if hidden && p.active() {
			p.pause(a, true)
		}
	})
	watchTimer(func() bool { return p.state.Get() == previewPlaying }, func(playing bool) time.Duration {
		if !playing {
			return 0
		}
		p.tick(a)
		return time.Second / stageVideoFPS
	})
	// 只有音频进度在走时才推时钟，暂停拖动也能直接定位到目标帧。
	ui.Watch(func() stageWebClockKey { return stageWebClockKey{p.position.Get(), p.state.Get()} }, func(_, _ stageWebClockKey) {
		p.send(nil)
	})
	return p
}

type stageWebClockKey struct {
	position float64
	state    previewState
}

func (p *videoPreview) loadLyrics(a *app) {
	job := &p.job
	p.lyricFail = false
	if job.src == nil || !job.src.Can("lyrics") {
		job.linesLoaded = true
		return
	}
	job.linesLoaded = false
	ctx, src, id := job.ctx, job.src, job.track.ID
	go func() {
		answer := sourceLyrics(ctx, src, id)
		var lines []lyrics.Line
		if answer != nil {
			lines = lyrics.FromSource(answer)
		}
		a.post(func() {
			if a.videoPreview == p {
				job.lines, job.linesLoaded, p.lyricFail = lines, true, answer == nil
				if p.editor != nil {
					p.editor.videoLyrics()
				}
				p.updateScene(a)
			}
		})
	}()
}

// 预览内嵌页和原生控件都用空格控制当前画面，底栏按钮仍然只操作原队列。
func (a *app) toggleSpacePlayback() {
	if p := a.videoPreview; p != nil && !a.nowPlaying.Peek() && p.end > p.start {
		p.toggle(a)
		return
	}
	a.pl.TogglePlay()
}

func (p *videoPreview) toggle(a *app) {
	if p.editor != nil {
		p.editor.t.listen(0)
		return
	}
	if p.active() {
		p.pause(a, true)
		return
	}
	if p.end <= p.start || p.job.src == nil || a.pl.Remote() && a.pl.Playing() {
		p.state.Set(previewFailed)
		return
	}
	if p.audio != nil {
		p.play(a)
		return
	}
	// 先拿到可解码的音频再停原曲。准备期间改过选段、位置时，以最新值为准。
	p.original = previewPlaybackOf(a.pl)
	p.state.Set(previewLoading)
	ctx, cancel := context.WithTimeout(p.job.ctx, 5*time.Minute)
	p.loading = cancel
	request, pl, src, tr, quality, start, end := p.request, a.pl, p.job.src, p.job.track, p.job.quality, p.start, p.end
	go func() {
		defer cancel()
		clip, path, recording, err := openAudioPreview(ctx, pl, src, tr, quality, start, end)
		cancelled := ctx.Err() != nil
		a.post(func() {
			if a.videoPreview != p || request != p.request || a.quitting || err != nil || cancelled || !p.samePlayback(a.pl) {
				if clip != nil {
					clip.Close()
					os.RemoveAll(filepath.Dir(path))
				}
				if a.videoPreview == p && request == p.request {
					p.loading = nil
					p.state.Set(previewFailed)
				}
				return
			}
			p.loading, p.audio, p.job.audioPath = nil, clip, path
			p.job.track.PlaybackID = recording
			p.play(a)
			p.analyze(a, path)
		})
	}()
}

func (p *videoPreview) analyze(a *app, path string) {
	if p.view.Peek() == nil {
		return
	}
	duration := p.job.duration
	go func() {
		levels, err := player.AnalyzeStageLevels(path, stageVideoFPS, duration)
		if p.job.ctx.Err() != nil {
			// Windows 可能因分析仍占用音频而没能在退出制作页时清理临时目录。
			os.RemoveAll(filepath.Dir(path))
			return
		}
		if err == nil {
			a.post(func() {
				if a.videoPreview == p {
					p.job.levels = levels
					p.updateScene(a)
				}
			})
		}
	}()
}

func (p *videoPreview) applyFades() {
	o := p.job.options
	p.audio.SetFadeRange(p.start, p.end, time.Duration(o.fadeInMs)*time.Millisecond, time.Duration(o.fadeOutMs)*time.Millisecond)
}

func (p *videoPreview) play(a *app) {
	at := clipSliderTime(p.position.Peek())
	if at >= p.end {
		at = p.start
		p.position.Set(at.Seconds())
	}
	p.audio.SetRange(p.start, p.end, at)
	p.applyFades()
	p.audio.SetVolume(a.volume, a.settings.Normalize)
	if draft := a.sharing; draft != nil && draft.clipEditor != nil {
		draft.clipEditor.pause(a)
	}
	p.resume = a.pl.Playing()
	// PauseForPreview 会同步通知播放器观察者，先退出准备状态，防止把自己的暂停当成手动操作。
	p.state.Set(previewIdle)
	a.pl.PauseForPreview()
	p.original = previewPlaybackOf(a.pl)
	p.audio.Play()
	p.state.Set(previewPlaying)
}

func (p *videoPreview) seek(a *app, at time.Duration) {
	if p.editor != nil {
		p.editor.t.seek(at)
		return
	}
	at = max(p.start, min(p.end, at))
	p.position.Set(at.Seconds())
	if p.audio != nil {
		p.audio.Seek(at)
	}
	if at == p.end && p.active() {
		p.pause(a, true)
	}
}

func (p *videoPreview) tick(a *app) {
	at := p.audio.Position()
	if at < p.end && p.audio.Playing() {
		p.position.Set(max(p.start, at).Seconds())
		return
	}
	if p.loop {
		p.position.Set(p.start.Seconds())
		p.audio.Seek(p.start)
		p.audio.Play()
		return
	}
	p.position.Set(p.end.Seconds())
	p.pause(a, true)
}

func (p *videoPreview) pause(a *app, restore bool) {
	p.request++
	if p.loading != nil {
		p.loading()
		p.loading = nil
	}
	if p.audio != nil {
		p.audio.Pause()
	}
	p.state.Set(previewIdle)
	resume := restore && p.resume && !a.quitting && p.samePlayback(a.pl) && !a.pl.Playing()
	p.resume = false
	if resume {
		a.pl.TogglePlay()
	}
}

func (p *videoPreview) close(a *app) {
	if p.job.ctx.Err() != nil {
		return
	}
	if p.editor != nil {
		p.editor.close(a)
		p.editor = nil
	}
	p.job.cancel()
	if a.videoPreview == p {
		a.videoPreview = nil
		a.stageWeb.beats.preview.Store(nil)
	}
	p.pause(a, true)
	if p.job.deadline != nil {
		p.job.deadline.Stop()
	}
	if view := p.view.Peek(); view != nil {
		view.Destroy()
	}
	if p.audio != nil {
		p.audio.Close()
		os.RemoveAll(filepath.Dir(p.job.audioPath))
	}
}

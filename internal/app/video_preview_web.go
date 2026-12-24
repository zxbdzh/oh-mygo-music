package app

import (
	"encoding/json"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
)

// 屏内预览复用导出页的协议和场景，不占后台导出任务，也不触发编码器下载。
func (a *app) openPreviewView(p *videoPreview) {
	if !mygo.WebViewAvailable() {
		return
	}
	token, err := stageVideoToken()
	if err != nil {
		return
	}
	view, err := a.newStageView()
	if err != nil || view == nil {
		return
	}
	p.view.Set(view)
	a.connectPreviewPage(p, view.Page(), token)
}

func (a *app) connectPreviewPage(p *videoPreview, page *mygo.Page, token string) {
	job := &p.job
	job.token, job.page = token, page
	job.out = make(chan stageWebUpdate, 1)
	if err := loadStagePage(job.page, job.instance, token); err != nil {
		a.previewViewFailed(p)
		return
	}
	job.deadline = time.AfterFunc(20*time.Second, func() {
		a.post(func() {
			if a.videoPreview == p && !job.presented {
				a.previewViewFailed(p)
			}
		})
	})
	go a.runStageVideoUpdates(job)
}

func (a *app) previewViewFailed(p *videoPreview) {
	p.job.ready = false
	if view := p.view.Peek(); view != nil {
		p.view.Set(nil)
		view.Destroy()
	}
	a.stageWeb.beats.preview.Store(nil)
}

func (a *app) previewAction(p *videoPreview, action string, epoch uint64, value json.RawMessage) {
	job := &p.job
	if p.view.Peek() == nil || epoch != 0 && epoch != job.epoch {
		return
	}
	switch action {
	case "ready":
		job.ready = true
		p.updateScene(a)
	case "presented":
		job.presented = true
		job.deadline.Stop()
	case "error":
		a.previewViewFailed(p)
	case "seek":
		var seconds float64
		if json.Unmarshal(value, &seconds) == nil && seconds >= 0 && seconds <= job.duration.Seconds() {
			p.seek(a, clipSliderTime(seconds)+job.lyricDelay)
		}
	case "toggle":
		p.toggle(a)
	case "back":
		a.back()
	case "events":
		a.saveStageVideoEvents(job, value)
	}
}

func (p *videoPreview) updateScene(a *app) {
	var audio *stageAudioFile
	p.lines, audio = a.videoScene(&p.job)
	bump(p.revision)
	if p.job.ready {
		a.stageWeb.beats.preview.Store(audio)
		p.send(p.job.scene)
	}
}

// 预览只排队一帧。连续拖动要保留尚未送出的样式和歌词，只覆盖旧时间。
func (p *videoPreview) send(scene map[string]any) {
	job := &p.job
	if !job.ready {
		return
	}
	pos := p.position.Peek()
	clock := job.clockAt(pos, int(pos*stageVideoFPS))
	clock.Playing = p.state.Peek() == previewPlaying
	clock.Rate = 1
	select {
	case old := <-job.out:
		if scene == nil {
			scene = old.scene
		}
	default:
	}
	job.out <- stageWebUpdate{scene: scene, clock: clock}
}

func (p *videoPreview) line() string {
	p.revision.Get()
	at := clipSliderTime(p.position.Get()) - p.job.lyricDelay
	if i := lyrics.Index(p.lines, at); i >= 0 {
		line := p.lines[i]
		if line.Translation != "" {
			return line.Text + " · " + line.Translation
		}
		return line.Text
	}
	if p.job.options.lyrics && !p.job.linesLoaded {
		return T("Loading lyrics…")
	}
	return p.job.track.Name
}

func (p *videoPreview) canvas(a *app, width float32, portrait bool) {
	if portrait && p.job.track.Album.ImageURL != "" {
		if art := a.art.watch(sized(p.job.track.Album.ImageURL, 600), false); art != nil {
			ui.Image(art.bmp).Fit(ui.Cover).Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.Opacity(.28))
		}
	}
	// 竖屏导出仍在正中放完整的横画面，不能把舞台拉伸成竖排。
	ui.Box().Style(s.Width(width), s.Height(width*9/16), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.DynamicOn(p.view.Get, func(view *mygo.WebView) {
			if view != nil {
				ui.WebView(view).Key("video-preview").Style(s.Width(s.Fill), s.Height(s.Fill))
				return
			}
			// 无 WebView 时也用本曲的真实时间和歌词，绝不拿样式库样图代替成片。
			ui.DynamicOn(p.revision.Get, func(int) {
				ink, _ := stageThemeInk(p.job.last, p.job.look.Entry)
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(ink.bg), s.Padding(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					if p.job.look.Style == "mod:blank:blank" || !p.job.options.lyrics {
						return
					}
					ui.Text(p.line).Style(s.FontSize(max(12, width*.045*p.job.look.FontScale)), s.FontWeight(650), s.TextAlign(s.Center), s.TextColor(ink.primary))
				})
			})
		})
	})
}

func (p *videoPreview) timeline(a *app) {
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.DynamicOn(p.state.Get, func(state previewState) {
			icon, label := iconPlay, T("Play preview")
			switch state {
			case previewPlaying:
				icon, label = iconPause, T("Pause preview")
			case previewLoading:
				icon, label = iconPause, T("Stop Preview")
			}
			iconButton(icon, 15, a.pal.text, label).OnClick(func() { p.toggle(a) })
		})
		ui.Text(func() string {
			switch p.state.Get() {
			case previewLoading:
				return T("Preparing audio…")
			case previewFailed:
				return T("Preview audio unavailable · Retry")
			}
			return p.line()
		}).Style(s.TextColor(a.pal.muted), s.FontSize(12), s.MinWidth(0), s.Grow(1), s.SingleLine(true))
		ui.Show(func() bool { p.revision.Get(); return p.lyricFail && p.job.options.lyrics }, func() {
			actionButton(T("Lyrics unavailable · Retry")).OnClick(func() {
				p.loadLyrics(a)
				p.updateScene(a)
			})
		})
		ui.Show(func() bool { return p.view.Get() == nil }, func() {
			ui.Text(T("Basic preview")).Style(s.TextColor(a.pal.muted), s.FontSize(12))
		})
	})
}

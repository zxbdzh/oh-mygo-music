package app

import (
	"log"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/stagevideo"
)

// stageVideoPending 是一次等用户确认下载编码器的导出。
type stageVideoPending struct {
	draft  stageVideoDraft
	output string
}

// findStageVideoFFmpeg 可被 UI 测试替换，避免测试环境真的查系统 ffmpeg。
var findStageVideoFFmpeg = stagevideo.FindFFmpeg

// stageVideoDraft 是导出面板里正在选的值；开始导出前不写回任何全局设置。
type stageVideoDraft struct {
	open      bool
	track     music.Track
	style     string
	bg        string
	intensity string
	language  string
	beats     bool
	lyrics    bool
	height    int
	// portrait 为真时输出竖屏 9:16；舞台仍按横屏渲染，编码时上下补虚化背景。
	portrait bool
	// targets 是这次导出后要投稿的平台，空表示只导出不上传。
	targets []string
}

func (a *app) openStageVideoExport(tr music.Track) {
	if a.stageVideo != nil {
		a.toast = T("A stage video is already exporting")
		return
	}
	a.stageVideoDraft = a.stageVideoDraftFor(tr, false)
}

// stageVideoDraftFor 取当前舞台的设置做导出草稿。直接导出（followStage）
// 的语言和强度都跟随舞台，不沿用上次导出面板里的选择。
func (a *app) stageVideoDraftFor(tr music.Track, followStage bool) stageVideoDraft {
	intensity := a.settings.StageIntensity
	if !followStage && (intensity == "" || intensity == "standard") {
		intensity = "lively"
	}
	language := a.settings.StageLanguage
	if !followStage {
		if stored := a.settings.StageVideoLanguage; stored != "" {
			language = stageVideoLanguage(stored)
		}
	}
	return stageVideoDraft{
		open: !followStage, track: tr,
		style:     stageStyleID(a.stageStyleFor(&tr)),
		bg:        a.stageBackgroundFor(&tr),
		intensity: intensity,
		language:  language,
		beats:     a.settings.StageBeatMode == "on",
		lyrics:    true,
		height:    1080,
		targets:   a.uploadTargets(),
	}
}

// exportStageVideoNow 按当前舞台直接导出当前歌，不打开选项面板。
func (a *app) exportStageVideoNow() {
	tr := a.pl.Current()
	if tr == nil || tr.ShowID != "" {
		a.toast = T("No song to export")
		return
	}
	if a.stageVideo != nil {
		a.toast = T("A stage video is already exporting")
		return
	}
	a.beginStageVideoExport(a.stageVideoDraftFor(*tr, true))
}

func stageVideoLanguage(id string) string {
	if id == "bilingual" {
		return ""
	}
	return id
}

func stageVideoLanguageID(language string) string {
	if language == "" {
		return "bilingual"
	}
	return language
}

func stageVideoLanguageLabel(language string) string {
	for _, option := range stageLanguages {
		if option.id == language {
			return T(option.label)
		}
	}
	return T("Bilingual")
}

func (a *app) stageVideoBackgroundButton(d *stageVideoDraft) ui.Element {
	c := ui.Current()
	bg := d.bg
	if bg == "" {
		bg = "latent"
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	return pillButton(iconDown, stageBackgroundLabel(bg), a.pal.sidebar, a.pal.text).Key("video-bg").
		Label(T("Stage background")).
		Menu(func(m *ui.Menu) {
			for _, item := range stageBackgrounds {
				// TODO(mygo 1.0): this handler changes d.bg, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				m.Item(T(item.label)).Radio(item.id == bg).OnClick(func() {
					d.bg = item.id
				})
			}
		})
}

func (a *app) stageVideoDialog() {
	c := ui.Current()
	d := &a.stageVideoDraft
	if !d.open {
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, h := sz.Width, sz.Height
	width := min(816, w-32)
	p := a.pal
	open := d.open
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	ui.DialogBase(&open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.5)))
		panel.Style(s.Width(width)).Height(min(620, h-32)).Padding(16, 20).Gap(12).
			Radius(16).Background(p.bg).Border(1, p.hairline).TextColor(p.text)
		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(T("Export Stage Video")).Style(s.FontSize(20), s.FontWeight(700))
				label := d.track.Name
				if artists := d.track.ArtistNames(); artists != "" {
					label += " · " + artists
				}
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(label).Style(s.FontSize(12.5), s.TextColor(p.muted), s.SingleLine(true))
			})
			// TODO(mygo 1.0): this handler changes open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			iconButton(iconX, 18, p.muted, T("Close")).Key("close").OnClick(func() {
				open = false
			})
		})
		// 和律动设置用同一个带预览、可折叠分组的样式网格。
		a.stageStyleGrid("video-styles", width, d.style, false, func(id string) {
			d.style = id
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			a.stageVideoBackgroundButton(d)
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Motion")).Style(s.FontSize(12.5), s.TextColor(p.muted))
			for _, option := range []struct{ id, label string }{
				{"gentle", "Gentle"}, {"lively", "Lively"}, {"", "Off"},
			} {
				button := pillButton(nil, T(option.label), p.sidebar, p.text).Key("video-motion-" + option.label).
					Label(T(option.label))
				if d.intensity == option.id {
					// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
					button.Style(s.BorderWidth(1), s.BorderColor(p.accent))
				}
				// TODO(mygo 1.0): this handler changes d.intensity, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				button.OnClick(func() {
					d.intensity = option.id
				})
			}
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
			// Switch 的 Label 只给辅助技术，视觉文字要自己排。
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Beat effects")).Style(s.FontSize(12.5), s.TextColor(p.muted))
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep d.beats in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				ui.Switch(&d.beats).Key("video-beats")
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Lyrics")).Style(s.FontSize(12.5), s.TextColor(p.muted))
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep d.lyrics in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				ui.Switch(&d.lyrics).Key("video-lyrics")
			})
			language := pillButton(iconDown, stageVideoLanguageLabel(d.language), p.sidebar, p.text).Key("video-language").
				Label(T("Stage Language")).Disabled(!d.lyrics)
			language.Menu(func(m *ui.Menu) {
				for _, option := range stageLanguages {
					item := m.Item(T(option.label)).Radio(stageVideoLanguageID(d.language) == stageVideoLanguageID(option.id))
					if option.id == "translation" {
						item.Subtitle(T("Use original lyrics when a translation is missing"))
					}
					if item.Chosen() {
						d.language = option.id
					}
				}
			})
			ui.Box().Style(s.Grow(1))
			// 画幅先选：竖屏仍按横屏渲染，编码时再补成 9:16。
			for _, option := range []struct {
				portrait bool
				label    string
			}{{false, "Landscape"}, {true, "Portrait"}} {
				label := T(option.label)
				button := pillButton(nil, label, p.sidebar, p.text).Key("video-frame-" + option.label).
					Label(label)
				if d.portrait == option.portrait {
					// TODO(mygo 1.0): .Border is an attribute now: see the size pills below
					button.Style(s.BorderWidth(1), s.BorderColor(p.accent))
				}
				portrait := option.portrait
				// TODO(mygo 1.0): this handler changes d.portrait, which the view now reads once
				button.OnClick(func() {
					d.portrait = portrait
				})
			}
			for _, option := range []struct {
				height int
				label  string
			}{{1080, "1080p"}, {720, "720p"}} {
				button := pillButton(nil, option.label, p.sidebar, p.text).Key("video-size-" + option.label).
					Label(option.label)
				if d.height == option.height {
					// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
					button.Style(s.BorderWidth(1), s.BorderColor(p.accent))
				}
				// TODO(mygo 1.0): this handler changes d.height, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				button.OnClick(func() {
					d.height = option.height
				})
			}
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Upload to")).Style(s.FontSize(12.5), s.TextColor(p.muted))
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, platform := range uploadPlatforms {
				id := platform.id
				checked := uploadTargetChosen(d.targets, id)
				// TODO(mygo 1.0): this handler changes d.targets, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep checked in a *ui.Signal and pass it
				ui.Checkbox(&checked, platform.name).Key("video-upload-" + id).OnClick(func() {
					d.targets = toggleUploadTarget(d.targets, id)
				})
			}
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("You can keep listening while it exports")).Style(s.FontSize(11.5), s.TextColor(p.muted), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			ui.Button(T("Cancel")).Key("cancel").OnClick(func() {
				open = false
			})
			ui.Button(T("Export")).Key("start").OnClick(func() {
				a.beginStageVideoExport(*d)
				open = false
			})
		})
	}).Key("stage-video")

	d.open = open
}

// beginStageVideoExport 先让听众选保存位置，再把任务挂到后台；导出期间
// 主播放器完全不被占用。
func (a *app) beginStageVideoExport(d stageVideoDraft) {
	a.stageVideoDraft.open = false
	// 勾了投稿平台就先确认一次公开投递，用户可以在对话框里关掉以后的询问。
	if len(d.targets) > 0 && !a.settings.UploadSkipPublicConfirm {
		a.uploadAsk = &uploadAsk{track: d.track, targets: d.targets, run: func(targets []string) {
			d.targets = targets
			a.exportStageVideoDraft(d)
		}}
		return
	}
	a.exportStageVideoDraft(d)
}

// exportStageVideoDraft 让听众选保存位置，再把任务挂到后台；导出期间
// 主播放器完全不被占用。确认过公开投稿的调用也走到这里。
func (a *app) exportStageVideoDraft(d stageVideoDraft) {
	// 记住这次勾的平台，下次导出面板默认沿用。
	a.setUploadTargets(d.targets)
	output, err := a.pickStageVideoOutput(d.track)
	if err != nil {
		a.toast = T("Could not choose where to save")
		return
	}
	if output == "" {
		return
	}
	a.settings.StageVideoLanguage = stageVideoLanguageID(d.language)
	if err := a.settings.save(); err != nil {
		log.Printf("stage video: saving the language: %v", err)
	}
	a.startStageVideoTask(d, output)
}

func stageVideoOptionsOf(d stageVideoDraft) stageVideoOptions {
	return stageVideoOptions{
		style: d.style, bg: d.bg, intensity: d.intensity,
		language: d.language, beats: d.beats, lyrics: d.lyrics, height: d.height,
		targets: d.targets, portrait: d.portrait,
	}
}

// startStageVideoFunc 可被 UI 测试替换，避免在无窗口的测试里创建 WebView。
var startStageVideoFunc func(a *app, tr music.Track, output string, options stageVideoOptions) (*stageVideoJob, error)

func init() {
	startStageVideoFunc = func(a *app, tr music.Track, output string, options stageVideoOptions) (*stageVideoJob, error) {
		return a.startStageVideo(tr, output, options)
	}
}

func (a *app) startStageVideoTask(d stageVideoDraft, output string) {
	// 编码器要下载时先问用户，不在后台悄悄拉 80MB。
	if output != "" && !a.stageVideoFFmpegReady() {
		a.stageVideoDownload = &stageVideoPending{draft: d, output: output}
		return
	}
	a.beginStageVideoTask(d, output)
}

// stageVideoFFmpegReady 报告系统或已下载的位置有没有可用的 ffmpeg。
func (a *app) stageVideoFFmpegReady() bool {
	base, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return false
	}
	_, ok := findStageVideoFFmpeg(base)
	return ok
}

func (a *app) beginStageVideoTask(d stageVideoDraft, output string) {
	task := a.newBackgroundTask(d.track.Name, T("Stage video"))
	task.status = T("Preparing…")
	job, err := startStageVideoFunc(a, d.track, output, stageVideoOptionsOf(d))
	if err != nil {
		task.update(task.generation, backgroundTaskFailed, T("Could not start the export"))
		task.retry = func() { a.startStageVideoTask(d, output) }
		a.toast = T("Could not start the export")
		return
	}
	job.task = task
	task.status = job.status
	task.cancel = func() {
		if task.update(task.generation, backgroundTaskCanceled, T("Canceled")) {
			a.stopStageVideo(job)
		}
	}
	task.actions = []backgroundTaskAction{
		{label: T("Open"), run: func() { _ = mygo.Shell.OpenPath(output) }},
		{label: T("Show in Folder"), run: func() { showDownloadedFile(output) }},
		// 导出时没勾投稿，也能在这里补传本次结果。
		{label: T("Upload"), run: func() { a.requestStageVideoUpload(job) }},
	}
}

func (a *app) updateStageVideoTask(job *stageVideoJob) {
	if job.task == nil || job.task.state != backgroundTaskRunning {
		return
	}
	if job.recordErr != nil {
		job.task.update(job.task.generation, backgroundTaskFailed, T("Could not export the video"))
		job.task.retry = func() { a.restartStageVideo(job) }
		return
	}
	if job.recordDone != nil {
		job.task.status = job.status
		return
	}
	// 导出成功后如果勾了投稿平台，同一张卡接着传；传完才结案。
	if job.uploading {
		job.task.status = job.uploadStatus
		return
	}
	if !job.uploaded && len(job.options.targets) > 0 {
		a.beginStageVideoUpload(job, job.options.targets)
		return
	}
	if job.uploaded {
		job.task.update(job.task.generation, backgroundTaskSucceeded, job.uploadStatus)
		return
	}
	job.task.update(job.task.generation, backgroundTaskSucceeded, T("Video exported"))
}

func (a *app) restartStageVideo(job *stageVideoJob) {
	d := stageVideoDraft{
		track: job.track, style: job.options.style, bg: job.options.bg,
		intensity: job.options.intensity, language: job.options.language,
		beats: job.options.beats, lyrics: job.options.lyrics, height: job.options.height,
		targets: job.options.targets, portrait: job.options.portrait,
	}
	a.startStageVideoTask(d, job.outputPath)
}

// stageVideoDownloadDialog 在下载编码器前问用户一次，说明大小和来源。
func (a *app) stageVideoDownloadDialog() {
	c := ui.Current()
	pending := a.stageVideoDownload
	if pending == nil {
		return
	}
	p := a.pal
	open := true
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	ui.DialogBase(&open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		panel.Style(s.Width(400)).Padding(24).Radius(18).Gap(12).
			Background(p.bg).Border(1, p.hairline).Shadow(0, 24, 60, -12, s.RGBA(0, 0, 0, 0.4)).
			Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.94}, Exit: &ui.Motion{Scale: 0.96}})
		ui.Text(T("Download the video encoder?")).Style(s.FontSize(17), s.FontWeight(700))
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Exporting a stage video needs ffmpeg (about 80 MB). It is downloaded once and stays on this computer.")).Style(s.FontSize(13), s.TextColor(p.muted), s.LineHeight(1.45))
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Downloads from a mirror when one answers, and checks the file with SHA-256.")).Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
		ui.Row().Style(s.Gap(10), s.Justify(s.End), s.Margin(8, 0, 0, 0)).Children(func() {
			// TODO(mygo 1.0): this handler changes a.stageVideoDownload, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			pillButton(nil, T("Cancel"), p.hover.Over(p.bg), p.text).Key("cancel").OnClick(func() {
				a.stageVideoDownload = nil
			})
			pillButton(nil, T("Download and Export"), p.accent, p.onAccent).Key("download").OnClick(func() {
				d, out := pending.draft, pending.output
				a.stageVideoDownload = nil
				a.beginStageVideoTask(d, out)
			})
		})
	}).Key("stagevideo-ffmpeg-dialog")

	if !open {
		a.stageVideoDownload = nil
	}
}

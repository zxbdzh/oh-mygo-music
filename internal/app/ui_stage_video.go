package app

import (
	"os"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/stagevideo"
)

// stageVideoPending 固定排队时的版本和输出位置。
type stageVideoPending struct {
	draft    stageVideoDraft
	output   string
	previous os.FileInfo
}

// findStageVideoFFmpeg 可被 UI 测试替换，避免测试环境真的查系统 ffmpeg。
var findStageVideoFFmpeg = stagevideo.FindFFmpeg

// stageVideoDraft 是导出面板里正在选的值；开始导出前不写回任何全局设置。
type stageVideoDraft struct {
	track     music.Track
	style     string
	bg        string
	intensity string
	language  string
	snapshot  stageVideoLook
	beats     bool
	lyrics    bool
	height    int
	// portrait 为真时输出竖屏 9:16；舞台仍按横屏渲染，编码时上下补虚化背景。
	portrait bool
	// targets 是这次导出后要投稿的平台；空表示只导出不上传。
	targets             []string
	posts               map[string]uploadPostFields
	clip                bool
	clipStart, clipEnd  time.Duration
	fadeInMs, fadeOutMs int
	coverAt             time.Duration
	cover               string
	work                *videoWork
	retryTask           *backgroundTask // 经过编码器下载确认后仍复用原卡。
}

func (a *app) openStageVideoExport(tr music.Track) {
	if a.leaveVideoClip(func() { a.openStageVideoExport(tr) }) {
		return
	}
	a.editVideoWork(a.newVideoWork(a.stageVideoDraftFor(tr, false)), false)
}

// stageVideoDraftFor 取当前舞台的设置做导出草稿。直接导出（followStage）
// 的语言和强度都跟随舞台，不沿用上次导出面板里的选择。
func (a *app) stageVideoDraftFor(tr music.Track, followStage bool) stageVideoDraft {
	// 仅在新建作品时认领正在播放的录音；重开老作品不能随主播放器换版。
	if current := a.pl.Current(); tr.PlaybackID == "" && sameTrack(current, &tr) {
		tr.PlaybackID = current.PlaybackID
	}
	return a.stageVideoDraftForRecording(tr, followStage)
}

// 分享任务已确定录音，即使没有版本号也不能改用后来播放的同曲版本。
func (a *app) stageVideoDraftForRecording(tr music.Track, followStage bool) stageVideoDraft {
	track := a.stageVideoTrack(&tr)
	look := a.stageLookFor(track)
	if !followStage && !a.tryingStage(a.stageSong(track)) {
		if look.Intensity == "" || look.Intensity == "standard" {
			look.Intensity = "lively"
		}
		if stored := a.settings.StageVideoLanguage; stored != "" {
			look.Language = stageVideoLanguage(stored)
		}
	}
	return stageVideoDraft{
		track: tr,
		style: look.Style, bg: look.Background, intensity: look.Intensity, language: look.Language,
		snapshot: a.stageVideoLookFor(tr, stageVideoOptions{intensity: look.Intensity, language: look.Language}),
		beats:    a.settings.StageBeatMode == "on",
		lyrics:   true,
		height:   1080,
	}
}

// exportStageVideoNow 按当前舞台直接导出当前歌，不打开选项面板。
func (a *app) exportStageVideoNow() {
	tr := a.pl.Current()
	if tr == nil || tr.ShowID != "" {
		a.say(T("No song to export"))
		return
	}
	if a.stageVideo != nil || a.stageVideoDownload != nil {
		a.say(T("A stage video is already exporting"))
		return
	}
	d := a.stageVideoDraftFor(*tr, true)
	output, err := a.pickStageVideoOutput(*tr, "")
	if err != nil {
		a.say(T("Could not choose where to save"))
		return
	}
	if output == "" {
		return
	}
	if a.videoPathBusy(output) {
		a.say(T("Choose a different file for each version"))
		return
	}
	// 快速导出只保存本地，既不读取旧平台，也不改制作页的语言偏好。
	d.work = a.newVideoWork(d)
	a.startStageVideoTask(d, output)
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

func (a *app) beginStageVideoExport(d stageVideoDraft) {
	a.reviewStageVideoExport(d, "")
}

// 任务卡只写着「重试」，不能凭这次点击直接公开发布。确认时固定本次预览过的内容。
func (a *app) reviewStageVideoExport(d stageVideoDraft, output string) {
	run := func(targets []string) {
		d.targets = targets
		d.posts = a.uploadPostsFor(d.track, targets)
		a.exportStageVideoDraft(d, output)
	}
	if len(d.targets) > 0 {
		defer bump(a.exportRev)
		a.uploadAsk = &uploadAsk{track: d.track, targets: d.targets, run: run}
		return
	}
	run(d.targets)
}

func (a *app) exportStageVideoDraft(d stageVideoDraft, previousOutput string) {
	// 重试可以沿用空闲路径。如果已有其他成片占用，重新选择，不能静默覆盖。
	if previousOutput != "" {
		if _, err := os.Stat(previousOutput); os.IsNotExist(err) {
			a.startStageVideoTask(d, previousOutput)
			return
		}
	}
	output, err := a.pickStageVideoOutput(d.track, "")
	if err != nil {
		a.say(T("Could not choose where to save"))
		return
	}
	if output == "" {
		return
	}
	a.startStageVideoTask(d, output)
}

func stageVideoOptionsOf(d stageVideoDraft) stageVideoOptions {
	o := stageVideoOptions{style: d.style, bg: d.bg, intensity: d.intensity, language: d.language, snapshot: d.snapshot, beats: d.beats, lyrics: d.lyrics, height: d.height,
		portrait: d.portrait, work: d.work, cover: d.cover, coverAt: d.coverAt}
	if d.clip {
		o.clipStart, o.clipEnd = d.clipStart, d.clipEnd
		o.fadeInMs, o.fadeOutMs = d.fadeInMs, d.fadeOutMs
	}
	if d.work == nil {
		o.targets, o.posts = d.targets, d.posts
	}
	return o
}

// startStageVideoFunc 可被 UI 测试替换，避免在无窗口的测试里创建 WebView。
var startStageVideoFunc func(a *app, tr music.Track, output string, options stageVideoOptions) (*stageVideoJob, error)

func init() {
	startStageVideoFunc = func(a *app, tr music.Track, output string, options stageVideoOptions) (*stageVideoJob, error) {
		return a.startStageVideo(tr, output, options)
	}
}

func (a *app) startStageVideoTask(d stageVideoDraft, output string) {
	if a.quitting || a.videoPathBusy(output) {
		return
	}
	if d.work != nil {
		v := &d.work.Versions[videoVersionIndex(d.portrait)]
		v.State = videoQueued
		a.saveVideoWorks()
		bump(a.tasksRev)
	}
	previous, _ := os.Lstat(output)
	a.stageVideoQueue = append(a.stageVideoQueue, stageVideoPending{draft: d, output: output, previous: previous})
	a.startNextStageVideo()
}

func (a *app) startNextStageVideo() {
	for !a.quitting && a.stageVideo == nil && a.stageVideoDownload == nil && len(a.stageVideoQueue) > 0 {
		next := a.stageVideoQueue[0]
		a.stageVideoQueue = a.stageVideoQueue[1:]
		if task := next.draft.retryTask; task != nil && task.removed {
			a.cancelPendingVideo(next)
			continue
		}
		// 编码器下载也占用串行槽位，避免后一个版本覆盖正在确认的版本。
		if next.output != "" && !a.stageVideoFFmpegReady() {
			a.stageVideoDownload = &next
			bump(a.exportRev)
			return
		}
		a.startPendingVideo(next)
	}
}

// 排队与编码器确认可能持续很久，期间出现或换过的文件不能按旧授权覆盖。
func (a *app) startPendingVideo(item stageVideoPending) {
	info, err := os.Lstat(item.output)
	if !os.IsNotExist(err) && (err != nil || item.previous == nil || !info.Mode().IsRegular() || !os.SameFile(info, item.previous) || info.Size() != item.previous.Size() || info.ModTime() != item.previous.ModTime()) {
		a.cancelPendingVideo(item)
		a.say(T("The output file changed. Export again."))
		return
	}
	a.beginStageVideoTask(item.draft, item.output)
}

func (a *app) cancelPendingVideo(item stageVideoPending) {
	if w := item.draft.work; w != nil {
		w.Versions[videoVersionIndex(item.draft.portrait)].State = videoCanceled
		a.saveVideoWorks()
		bump(a.tasksRev)
	}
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
	defer bump(a.tasksRev)
	if a.stageVideo != nil {
		a.say(T("A stage video is already exporting"))
		return
	}
	task := d.retryTask
	if task == nil {
		task = a.newBackgroundTask(d.track.Name, T("Stage video"))
		d.retryTask = task
	} else {
		if task.removed || task.state != backgroundTaskFailed || task.upload != nil {
			return
		}
		task.generation++
		task.state, task.retry = backgroundTaskRunning, nil
	}
	generation := task.generation
	task.status = T("Preparing…")
	job, err := startStageVideoFunc(a, d.track, output, stageVideoOptionsOf(d))
	if err != nil {
		a.failStageVideoTask(d, output, T("Could not start the export"))
		a.say(T("Could not start the export"))
		return
	}
	a.stageVideo = job
	job.task = task
	if d.work != nil {
		version := &d.work.Versions[videoVersionIndex(d.portrait)]
		version.task, version.State = task, videoRunning
		task.summary = T("Stage video") + " · " + videoShape(d.portrait)
		a.saveVideoWorks()
	}
	if job.status == "" {
		job.status = T("Preparing…")
	}
	task.status = job.status
	task.cancel = func() {
		if task.update(generation, backgroundTaskCanceled, T("Canceled")) {
			a.stopStageVideo(job)
			a.cancelPendingVideo(stageVideoPending{draft: d})
			a.startNextStageVideo()
		}
	}
}

func (a *app) updateStageVideoTask(job *stageVideoJob) {
	if job.task == nil || job.task.state != backgroundTaskRunning || job.task.removed || job.task.upload != nil {
		return
	}
	if job.recordErr != nil {
		// 只保留导出配置，避免失败的卡片一直持有歌词、封面和整首频谱。
		a.failStageVideoTask(retryStageVideoDraft(job), job.outputPath, T("Could not export the video"))
		return
	}
	if job.recordDone != nil {
		job.task.status = job.status
		bump(a.tasksRev)
		return
	}
	// 从这里起不再持有舞台场景和音频。补投和重试只使用导出的 MP4。
	u := a.attachVideoUpload(job.task, job.track, job.outputPath, job.cover)
	if w := job.options.work; w != nil {
		u.work = w
		v := &w.Versions[videoVersionIndex(job.options.portrait)]
		v.State, v.Output, v.Size, v.Modified = videoReady, u.video, u.size, u.modified
		v.task = nil
		v.HasCover = len(job.cover) > 0
		if v.HasCover && a.videoWorkPath != "" {
			if err := atomicWrite(a.videoCoverPath(w, job.options.portrait), job.cover); err != nil {
				v.HasCover = false
				a.say(T("Could not save cover"))
			}
		}
		a.saveVideoWorks()
	}
	if job.options.work != nil || len(job.options.targets) == 0 {
		job.task.update(job.task.generation, backgroundTaskSucceeded, T("Video exported"))
		return
	}
	a.queueUpload(u, job.options.targets, job.options.posts)
}

func (a *app) failStageVideoTask(d stageVideoDraft, output, status string) {
	defer bump(a.tasksRev)
	task := d.retryTask
	generation := task.generation
	task.update(generation, backgroundTaskFailed, status)
	if d.work != nil {
		v := &d.work.Versions[videoVersionIndex(d.portrait)]
		v.State, v.task = videoFailed, task
		a.saveVideoWorks()
	}
	task.retry = func() {
		if task.removed || task.generation != generation || task.state != backgroundTaskFailed || a.uploadAsk != nil {
			return
		}
		if d.work != nil {
			v := &d.work.Versions[videoVersionIndex(d.portrait)]
			if v.task != task || d.work.busy() {
				a.say(T("Export again from Video Projects"))
				return
			}
		}
		a.reviewStageVideoExport(d, output)
	}
}

func retryStageVideoDraft(job *stageVideoJob) stageVideoDraft {
	o := job.options
	return stageVideoDraft{track: job.track, style: o.style, bg: o.bg, intensity: o.intensity,
		language: o.language, snapshot: o.snapshot, beats: o.beats, lyrics: o.lyrics, height: o.height, portrait: o.portrait,
		fadeInMs: o.fadeInMs, fadeOutMs: o.fadeOutMs,
		clip: o.clipEnd > 0, clipStart: o.clipStart, clipEnd: o.clipEnd, cover: o.cover, coverAt: o.coverAt, work: o.work, targets: o.targets, retryTask: job.task}
}

// stageVideoDownloadDialog 在下载编码器前问用户一次，说明大小和来源。
func (a *app) stageVideoDownloadDialog() {
	pending := a.stageVideoDownload
	if pending == nil {
		return
	}
	p := a.pal
	open := ui.NewSignal(true)
	a.dialog(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		panel.Style(s.Width(400), s.Padding(24), s.Radius(18), s.Gap(12), s.Background(p.bg),
			s.BorderWidth(1), s.BorderColor(p.hairline), s.Shadow(s.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: s.RGBA(0, 0, 0, 0.4)}),
			s.Enter(s.Scale(0.94)), s.Exit(s.Scale(0.96)), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
		ui.Text(T("Download the video encoder?")).Style(s.FontSize(17), s.FontWeight(700))
		ui.Text(T("Exporting a stage video needs ffmpeg (about 80 MB). It is downloaded once and stays on this computer.")).Style(s.FontSize(13), s.TextColor(p.muted), s.LineHeight(1.45))
		ui.Text(T("Downloads from a mirror when one answers, and checks the file with SHA-256.")).Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
		ui.Row().Style(s.Gap(10), s.Justify(s.End), s.Margin(8, 0, 0, 0)).Children(func() {
			pillButton(nil, T("Cancel"), p.hover.Over(p.bg), p.text).Key("cancel").OnClick(func() {
				open.Set(false)
			})
			pillButton(nil, T("Download and Export"), p.accent, p.onAccent).Key("download").OnClick(func() {
				if a.stageVideoDownload != pending || !open.Peek() {
					return
				}
				a.stageVideoDownload = nil
				open.Set(false)
				a.startPendingVideo(*pending)
				a.startNextStageVideo()
			})
		})
	})

	ui.Watch(open.Get, func(shown, _ bool) {
		if !shown && a.stageVideoDownload == pending {
			a.stageVideoDownload = nil
			a.cancelPendingVideo(*pending)
			// 同一批只问一次，取消后不能再因第二个版本弹出相同下载请求。
			for len(a.stageVideoQueue) > 0 && a.stageVideoQueue[0].draft.work == pending.draft.work {
				a.cancelPendingVideo(a.stageVideoQueue[0])
				a.stageVideoQueue = a.stageVideoQueue[1:]
			}
			a.startNextStageVideo()
		}
	})
}

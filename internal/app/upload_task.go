package app

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/upload"
)

// errUploadFailed 表示所有平台都没传上去，导出文件本身不受影响。
var errUploadFailed = errors.New("upload: every platform failed")

// uploadAsk 是一次等用户确认公开投稿的上传；确认后才真正开始。
type uploadAsk struct {
	track   music.Track
	targets []string
	run     func(targets []string)
}

// stageVideoUploadTitle 是两个平台共用的稿件标题：歌手 - 歌名。
func stageVideoUploadTitle(tr music.Track) string {
	if artists := tr.ArtistNames(); artists != "" {
		return artists + " - " + tr.Name
	}
	return tr.Name
}

// uploadTargets 读出上次勾选的平台；没记录时退回已登录的平台。
func (a *app) uploadTargets() []string {
	stored := strings.TrimSpace(a.settings.UploadTargets)
	// 「none」表示用户明确选了不投稿，和从未选过区分开。
	if stored == "none" {
		return nil
	}
	if stored != "" {
		return strings.Split(stored, ",")
	}
	var ids []string
	for _, platform := range uploadPlatforms {
		if a.settings.UploadSignedIn[platform.id] {
			ids = append(ids, platform.id)
		}
	}
	return ids
}

// uploadTargetChosen 报告某个平台在这轮导出里是否被勾选。
func uploadTargetChosen(ids []string, id string) bool {
	for _, have := range ids {
		if have == id {
			return true
		}
	}
	return false
}

// toggleUploadTarget 勾上或取消一个平台，顺序沿用 uploadPlatforms。
func toggleUploadTarget(ids []string, id string) []string {
	var out []string
	for _, platform := range uploadPlatforms {
		chosen := uploadTargetChosen(ids, platform.id)
		if platform.id == id {
			chosen = !chosen
		}
		if chosen {
			out = append(out, platform.id)
		}
	}
	return out
}

func (a *app) setUploadTargets(ids []string) {
	value := strings.Join(ids, ",")
	if value == "" {
		value = "none"
	}
	if a.settings.UploadTargets == value {
		return
	}
	a.settings.UploadTargets = value
	a.changed()
}

// uploadFileFunc 可被 UI 测试替换，避免无窗口的测试里去开 WebView。
var uploadFileFunc = uploadExportedVideo

// uploadExportedVideo 用一个隐藏窗口把导出的视频发到各平台。
// 每个平台独立成败：一个失败不影响另一个，也都不影响已经导出的文件。
func uploadExportedVideo(video, title, tag string, cover []byte, targets []string) (done, failed []string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()
	coverPath := ""
	if len(cover) > 0 {
		path := filepath.Join(os.TempDir(), "mygo-upload-cover.png")
		if writeErr := os.WriteFile(path, cover, 0o600); writeErr != nil {
			log.Printf("upload: writing the cover: %v", writeErr)
		} else {
			coverPath = path
			defer os.Remove(path)
		}
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Hidden: true, Width: 1180, Height: 900, UseContentSize: true,
		Page: mygo.PageOptions{BackgroundThrottling: mygo.ThrottlingOff},
	})
	defer w.Destroy()
	for _, target := range targets {
		switch target {
		case "bilibili":
			post := upload.BilibiliPost{Video: video, Title: title, Tag: tag, Cover: coverPath}
			if pubErr := upload.PublishBilibili(ctx, w, post); pubErr != nil {
				log.Printf("upload: bilibili: %v", pubErr)
				failed = append(failed, platformName(target))
				continue
			}
		case "douyin":
			post := upload.Post{Title: title}
			if pubErr := upload.PublishDouyin(ctx, w, video, post); pubErr != nil {
				log.Printf("upload: douyin: %v", pubErr)
				failed = append(failed, platformName(target))
				continue
			}
		default:
			continue
		}
		done = append(done, platformName(target))
	}
	if len(done) == 0 && len(failed) > 0 {
		return nil, failed, errUploadFailed
	}
	return done, failed, nil
}

func platformName(id string) string {
	for _, platform := range uploadPlatforms {
		if platform.id == id {
			return platform.name
		}
	}
	return id
}

// platformNames 把平台 id 变成界面上的名字，用逗号连起来。
func platformNames(ids []string) string {
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		names = append(names, T(platformName(id)))
	}
	return strings.Join(names, ", ")
}

// uploadResultText 是任务卡结案时的一句话：传到哪了、哪个失败了。
func uploadResultText(done, failed []string) string {
	if len(done) == 0 && len(failed) == 0 {
		return T("Video exported")
	}
	if len(failed) == 0 {
		return Tf("Uploaded to %s", platformNames(done))
	}
	if len(done) == 0 {
		return Tf("Could not upload to %s", platformNames(failed))
	}
	return Tf("Uploaded to %s, but not %s", platformNames(done), platformNames(failed))
}

// requestStageVideoUpload 是完成卡上的「上传」：给本次导出补一次投稿。
func (a *app) requestStageVideoUpload(job *stageVideoJob) {
	targets := a.uploadTargets()
	if len(targets) == 0 {
		a.toast = T("Choose where to upload in the settings first")
		return
	}
	start := func(chosen []string) { a.startUploadTask(job, chosen) }
	if a.settings.UploadSkipPublicConfirm {
		start(targets)
		return
	}
	a.uploadAsk = &uploadAsk{track: job.track, targets: targets, run: start}
}

// beginStageVideoUpload 把已导出的视频交给后台上传，并让同一张任务卡继续显示进度。
func (a *app) beginStageVideoUpload(job *stageVideoJob, targets []string) {
	job.uploading = true
	job.uploadStatus = T("Uploading…")
	if job.task != nil {
		job.task.status = job.uploadStatus
	}
	video, title, tag := job.outputPath, stageVideoUploadTitle(job.track), job.track.Name
	cover := job.cover
	go func() {
		done, failed, err := uploadFileFunc(video, title, tag, cover, targets)
		if err != nil {
			log.Printf("upload: %v", err)
		}
		a.post(func() {
			job.uploading, job.uploaded = false, true
			job.uploadStatus = uploadResultText(done, failed)
			a.updateStageVideoTask(job)
		})
	}()
}

// startUploadTask 为单独补传开一张新任务卡，不依赖导出卡还在不在。
func (a *app) startUploadTask(job *stageVideoJob, targets []string) {
	task := a.newBackgroundTask(job.track.Name, T("Upload"))
	task.status = T("Uploading…")
	video, title, tag := job.outputPath, stageVideoUploadTitle(job.track), job.track.Name
	cover := job.cover
	go func() {
		done, failed, err := uploadFileFunc(video, title, tag, cover, targets)
		if err != nil {
			log.Printf("upload: %v", err)
		}
		a.post(func() {
			status := uploadResultText(done, failed)
			if len(done) == 0 && len(failed) > 0 {
				task.update(task.generation, backgroundTaskFailed, status)
				return
			}
			task.update(task.generation, backgroundTaskSucceeded, status)
		})
	}()
}

// uploadAskDialog 在公开投稿前问一次，用户可以顺手关掉以后的询问。
func (a *app) uploadAskDialog() {
	ask := a.uploadAsk
	if ask == nil {
		return
	}
	p := a.pal
	remember := false
	names := make([]string, 0, len(ask.targets))
	for _, id := range ask.targets {
		names = append(names, T(platformName(id)))
	}
	open := true
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	ui.DialogBase(&open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.5)))
		panel.Style(s.Width(420)).Padding(18, 20).Gap(12).Radius(16).
			Background(p.bg).Border(1, p.hairline).TextColor(p.text)
		ui.Text(T("Publish this video?")).Style(s.FontSize(17), s.FontWeight(700))
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(Tf("The video will be public on %s straight away.", strings.Join(names, ", "))).
			Style(s.FontSize(12.5), s.TextColor(p.muted), s.LineHeight(1.5))
		// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep remember in a *ui.Signal and pass it
		ui.Checkbox(&remember, T("Don't ask again")).Key("upload-ask-remember").
			Style(s.FontSize(12.5))
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			// TODO(mygo 1.0): this handler changes open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button(T("Cancel")).Key("upload-ask-cancel").OnClick(func() {
				open = false
			})
			// TODO(mygo 1.0): this handler changes a.settings.UploadSkipPublicConfirm, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button(T("Publish")).Key("upload-ask-go").OnClick(func() {
				if remember {
					a.settings.UploadSkipPublicConfirm = true
					a.changed()
				}
				ask.run(ask.targets)
				open = false
			})
		})
	}).Key("upload-ask")

	if !open {
		a.uploadAsk = nil
	}
}

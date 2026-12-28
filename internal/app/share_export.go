package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// errShareUnavailable 表示服务端已找不到草稿对应的分享，可安全地重新发布。
var errShareUnavailable = errors.New("share is no longer available")

// 领取结果仍校验服务端有效性；只有这次明确点击允许后续剪贴板或文件操作。
func (a *app) deliverBackgroundShare(draft *shareDraft, output shareOutput) {
	task := draft.backgroundTask
	if draft.exporting || a.quitting || !a.shareLinkReady(draft) || (!output.linkOutput() && !a.shareImageReady(draft)) {
		return
	}
	// 结果回到主线程时已不在窗口的处理里，按钮反馈只能带着点击那一刻的上下文做。
	ctx := ui.Current()
	draft.exporting = true
	defer a.shareChanged(draft)
	task.status = T("Checking existing shares…")
	draft.status = task.status
	client, metadata, cover, generation := draft.shareClient, *draft.metadata, draft.shareCover, task.generation
	if draft.cardSnapshot == nil {
		// 改回已发布内容时，当前稿可能仍保留上次失败提交的 metadata，不能拿它查复用。
		var err error
		metadata, err = a.onlineShareMetadata(draft)
		if err != nil {
			draft.exporting, draft.onlineError = false, err
			draft.status = shareFailureStatus(err, T("Could not prepare online share"))
			return
		}
	}
	go func() {
		request, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		result, err := retryShareRequest(request, func() (*shareResult, error) {
			return client.reuse(request, metadata, cover)
		})
		a.post(func() {
			draft.exporting = false
			defer a.shareChanged(draft)
			if a.quitting || task.removed || task.generation != generation {
				return
			}
			if err == nil && (result == nil || result.URL != draft.onlineURL) {
				err = errShareUnavailable
			}
			if err != nil {
				task.state, task.status = backgroundTaskFailed, shareFailureStatus(err, T("Could not verify share. Retry or open to edit."))
				if a.quickShare == draft {
					a.say(task.status)
				}
				draft.status = task.status
				// 图片不能触发上传。仅保留编辑器明确请求听歌链接时重建失效链接的行为。
				if output.linkOutput() && errors.Is(err, errShareUnavailable) && ensureSignal(&draft.open).Get() {
					a.retryBackgroundShare(draft)
					return
				}
				draft.onlineError = err
				// 面板让出位置，失败任务卡和重试入口不被遮住。
				draft.closeSheet()
				return
			}
			task.status = T("Online link ready")
			draft.onlineError, draft.status = nil, task.status
			// 两条链接输出复制成功才给对勾；任务卡上的快速复制和已关面板没有按钮可给。
			copied := false
			switch output {
			case shareOutputCopyLink:
				copied = a.copyPublishedShareLink(draft)
			case shareOutputCopyTitleAndLink:
				copied = a.copyShareLinkText(draft, shareTitleAndLink(draft))
			case shareOutputCopyImage:
				a.copyPreparedShareImage(draft)
			case shareOutputSaveImage:
				a.savePreparedShareImage(draft)
			}
			if copied && a.quickShare == draft {
				a.markDoneIn(a.winCtx, "quick-link")
			}
			if copied && a.sharing == draft && ensureSignal(&draft.open).Get() {
				a.markDoneIn(ctx, doneKeyOf(output))
			}
		})
	}()
}

// 系统写入边界可替换，自动验收不接触用户的剪贴板。
var copyImage = func(data []byte) error {
	return mygo.Clipboard.Write(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
}

var saveCardAs = func(a *app, name, directory string) (string, error) {
	if directory == "" {
		directory, _ = mygo.App.Path(mygo.PathDownloads)
	}
	return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: T("Save PNG"), DefaultPath: filepath.Join(directory, name),
		Filters: []mygo.FileFilter{{Name: "PNG", Extensions: []string{"png"}}}, CreateDirectories: true})
}

type shareOutput uint8

const (
	shareOutputCopyImage shareOutput = iota
	shareOutputSaveImage
	shareOutputCopyLink
	shareOutputCopyTitleAndLink
)

// linkOutput 报告这个输出是否只要一条收听链接，不需要卡片图片。
func (output shareOutput) linkOutput() bool {
	return output == shareOutputCopyLink || output == shareOutputCopyTitleAndLink
}

// doneKeyOf 是这个输出成功后按钮上的对勾键；图片和保存仍只在触发处反馈。
func doneKeyOf(output shareOutput) string {
	switch output {
	case shareOutputCopyLink:
		return "share-copy-link"
	case shareOutputCopyTitleAndLink:
		return "share-copy-title-link"
	}
	return ""
}

// 预览可能还没有听歌码，也可能属于旧排版。只有当前成品才能交付。
func (a *app) shareImageReady(d *shareDraft) bool {
	if d.loading || d.coverLoading || d.rendering || d.renderError != nil || len(d.png) == 0 {
		return false
	}
	if !d.cardOnline {
		return d.pngURL == d.track.URL
	}
	return d.qrRectOK && d.pngURL == d.onlineURL && a.shareLinkReady(d)
}

func (a *app) shareLinkReady(d *shareDraft) bool {
	t := d.backgroundTask
	return t != nil && !t.removed && t.state == backgroundTaskSucceeded && !d.onlinePublishing &&
		d.metadata != nil && d.shareClient != nil && a.onlineLinkMatchesDraft(d)
}

func (a *app) prepareOnlineCardOutput(draft *shareDraft, output shareOutput) bool {
	// 禁止从快捷键绕过试排与剪辑的确认；后台任务使用独立的提交快照。
	if draft.inShareTrial() || draft.hasShareInput() || draft.clipEditor != nil {
		return true
	}
	if !output.linkOutput() {
		if !a.shareImageReady(draft) {
			return true
		}
		if !draft.cardOnline {
			return false
		}
	}
	if a.shareLinkReady(draft) {
		a.deliverBackgroundShare(draft, output)
	} else if output.linkOutput() && !draft.onlinePublishing && !draft.exporting {
		a.publishOnlineShare(draft)
	}
	return true
}

func (a *app) saveShareImage(draft *shareDraft) {
	if a.prepareOnlineCardOutput(draft, shareOutputSaveImage) {
		return
	}
	a.savePreparedShareImage(draft)
}

func (a *app) savePreparedShareImage(draft *shareDraft) {
	if len(draft.png) == 0 || draft.exporting {
		return
	}
	data, name, directory := slices.Clone(draft.png), songFileName(&draft.track, "png"), a.settings.CardDirectory
	pick := saveCardAs
	draft.exporting, draft.status = true, ""
	defer a.shareChanged(draft)
	go func() {
		path, err := pick(a, name, directory)
		if err == nil && path != "" {
			err = writeCardPNG(path, data)
		}
		a.post(func() {
			if err == nil && path != "" {
				a.settings.CardDirectory = filepath.Dir(path)
				if saveErr := a.settings.save(); saveErr != nil {
					a.say(T("Could not save display preferences"))
				}
			}
			draft.exporting = false
			if a.sharing != draft && draft.backgroundTask == nil {
				return
			}
			defer a.shareChanged(draft)
			switch {
			case err != nil:
				draft.status = T("Could not save image")
			case path == "":
				draft.status = T("Save canceled")
			default:
				draft.status = T("Image saved")
			}
			if draft.backgroundTask != nil {
				draft.backgroundTask.status = draft.status
			}
		})
	}()
}

func writeCardPNG(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".mygo-card-*.png")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	closed := file.Close()
	if err != nil {
		return err
	}
	if closed != nil {
		return closed
	}
	// 完整编码并落盘后才替换目标，失败不会截断用户已有图片。
	return os.Rename(file.Name(), path)
}

func (a *app) copyShareImage(draft *shareDraft) {
	if a.prepareOnlineCardOutput(draft, shareOutputCopyImage) {
		return
	}
	a.copyPreparedShareImage(draft)
}

func (a *app) copyPreparedShareImage(draft *shareDraft) {
	if len(draft.png) == 0 || draft.exporting {
		return
	}
	data := slices.Clone(draft.png)
	draft.exporting, draft.status = true, ""
	defer a.shareChanged(draft)
	copy := copyImage
	go func() {
		err := copy(data)
		a.post(func() {
			draft.exporting = false
			if a.sharing != draft && a.quickShare != draft && draft.backgroundTask == nil {
				return
			}
			defer a.shareChanged(draft)
			draft.status = T("Image copied")
			if err != nil {
				draft.status = T("Could not copy image")
			}
			if draft.backgroundTask != nil {
				draft.backgroundTask.status = draft.status
			}
			if a.quickShare == draft {
				if err != nil {
					a.say(draft.status)
				} else {
					a.markDoneIn(a.winCtx, "quick-card")
				}
			}
		})
	}()
}

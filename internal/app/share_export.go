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
	if task == nil || task.removed || task.state != backgroundTaskSucceeded || draft.exporting || a.quitting {
		return
	}
	// 结果回到主线程时已不在窗口的处理里，按钮反馈只能带着点击那一刻的上下文做。
	ctx := ui.Current()
	draft.exporting = true
	defer a.shareChanged(draft)
	task.status = T("Checking existing shares…")
	client, metadata, cover, generation := draft.shareClient, *draft.metadata, draft.shareCover, task.generation
	go func() {
		request, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		result, err := client.reuse(request, metadata, cover)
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
				task.state, task.status = backgroundTaskFailed, T("Could not verify share. Retry or open to edit.")
				// 编辑页里发现分享已在服务端消失时直接按当前草稿重新准备；
				// 任务卡上的快速复制只报告失败，避免用户没看到界面就重新上传。
				if errors.Is(err, errShareUnavailable) && ensureSignal(&draft.open).Get() {
					a.retryBackgroundShare(draft)
					return
				}
				draft.onlineError = err
				// 面板让出位置，失败任务卡和重试入口不被遮住。
				draft.closeSheet()
				return
			}
			task.status = T("Online link ready")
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

func (a *app) prepareOnlineCardOutput(draft *shareDraft, output shareOutput) bool {
	// 禁止从快捷键绕过试排与剪辑的确认；后台任务使用独立的提交快照。
	if draft.inShareTrial() || draft.clipEditor != nil {
		return true
	}
	if !draft.cardOnline && !output.linkOutput() {
		return false
	}
	// 当前草稿已有成功发布的结果时，复制或保存直接交给该任务完成：
	// 既会重新校验服务端有效性，也不会为一次点击重新发布并多出一条后台任务。
	if a.onlineLinkMatchesDraft(draft) && draft.backgroundTask != nil &&
		draft.backgroundTask.state == backgroundTaskSucceeded && draft.metadata != nil && draft.shareClient != nil {
		if output.linkOutput() || len(draft.png) > 0 && draft.pngURL == a.shareCardURL(draft) {
			a.deliverBackgroundShare(draft, output)
			return true
		}
		return true
	}
	if draft.onlinePublishing || draft.exporting {
		return true
	}
	// 每次导出重新确认服务端有效期与撤销状态，不能仅凭本地 URL 判断。
	a.publishOnlineShare(draft)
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
			if a.sharing != draft && draft.backgroundTask == nil {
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
		})
	}()
}

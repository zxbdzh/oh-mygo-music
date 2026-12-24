package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
	"mygo-music/internal/sharecard"
)

func (a *app) publishOnlineShare(draft *shareDraft) {
	defer a.shareChanged(draft)
	if draft.onlinePublishing || a.quitting {
		return
	}
	a.stopSharePreview(draft)
	client, err := a.shareClientForSettings()
	if draft.backgroundTask != nil && !draft.backgroundTask.removed && draft.shareClient != nil {
		client, err = draft.shareClient, nil
	}
	if err != nil {
		draft.onlineError = err
		draft.status = T("Could not connect to share service")
		return
	}
	// 任务重试沿用当时的图片和歌曲信息，只有编辑稿需要按新选项重建快照。
	if draft.cardSnapshot == nil && !a.onlineLinkMatchesDraft(draft) {
		draft.metadata, draft.shareCover = nil, nil
	}
	metadata, err := a.onlineShareMetadata(draft)
	if err != nil {
		draft.onlineError = err
		draft.status = err.Error()
		return
	}
	cover, err := encodeShareCover(draft.cover)
	if err != nil {
		draft.onlineError = err
		draft.status = T("Could not prepare cover")
		return
	}
	lib := a.trackLib(&draft.track)
	var source music.Source
	if lib != nil {
		source = lib.src
	}
	canDownload := a.canDownload(&draft.track)
	requestSnapshot, err := shareRequestSnapshot(metadata, cover)
	if err != nil {
		draft.onlineError = err
		draft.status = T("Could not prepare online share")
		return
	}
	// 同一服务和凭据下重复提交相同快照，复用在途任务，避免并行重复下载与上传。
	taskKey := fmt.Sprintf("%s:%x:%s", client.baseURL, sha256.Sum256([]byte(client.token)), requestSnapshot)
	for _, existing := range a.backgroundTasks {
		if existing != draft.backgroundTask && existing.key == taskKey &&
			existing.state == backgroundTaskRunning && !existing.removed && existing.open != nil {
			// 同一份线上数据可以对应多张不同的图片，不用旧任务替换当前编辑器。
			existing.hidden = false
			a.say(T("This link is already being prepared in Background Tasks."))
			bump(a.tasksRev)
			return
		}
	}
	idempotencyKey := draft.onlineRequestKey
	previousID := ""
	if draft.onlineURL != "" || idempotencyKey == "" || draft.onlineRequestSnapshot != requestSnapshot {
		if draft.onlineURL == "" && draft.onlineID != "" && draft.onlineRequestSnapshot != requestSnapshot {
			previousID = draft.onlineID
		}
		idempotencyKey, err = newShareIdempotencyKey()
		if err != nil {
			draft.onlineError = err
			draft.status = T("Could not prepare online share")
			return
		}
		draft.onlineRequestKey = idempotencyKey
		draft.onlineRequestSnapshot = requestSnapshot
	}

	// 后台只读本次发布快照，不能在用户切换来源或关闭面板后读取可变草稿。
	track, quality, player := draft.track, draft.onlineQuality, a.pl
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	draft.onlinePublishing, draft.onlineError, draft.status = true, nil, T("Checking existing shares…")
	task := draft.backgroundTask
	// 已成功的任务仍可领取原图；只有失败或取消后的重试才复用任务行。
	if task == nil || task.removed || task.state == backgroundTaskSucceeded {
		summary := T("Online Sharing")
		if artists := draft.track.ArtistNames(); artists != "" {
			summary += " · " + artists
		}
		task = a.newBackgroundTask(draft.track.Name, summary)
		task.kind = backgroundTaskShare
		draft.backgroundTask = task
	}
	task.open = func() { a.openBackgroundShare(draft) }
	task.key = taskKey
	task.state, task.status, task.hidden = backgroundTaskRunning, draft.status, false
	// 检查、准备和服务端处理都没有真实比例，先给长度未知的活动条；上传时才换成字节进度。
	task.progress = shareIndeterminateProgress()
	task.generation++
	task.retry = nil
	draft.shareClient = client
	draft.metadata = &metadata
	draft.shareCover = cover
	if draft.cardSnapshot == nil {
		card := a.shareImageCard(draft)
		draft.cardSnapshot = &card
	}
	generation := task.generation
	task.cancel = func() {
		cancel()
		if !task.update(generation, backgroundTaskCanceled, T("Stopped waiting; uploaded shares may continue")) {
			return
		}
		// 只停止本机处理和等待，不能把已交给服务端的分享冒充为已撤销。
		draft.onlinePublishing = false
		defer a.sharePublishFinished(draft)
		draft.onlineError, draft.status = context.Canceled, task.status
		task.retry = func() { a.retryBackgroundShare(draft) }
	}
	task.actions = []backgroundTaskAction{
		{label: T("Copy Listen Link"), icon: iconLink, run: func() { a.deliverBackgroundShare(draft, shareOutputCopyLink) }, disabled: func() bool {
			return draft.exporting
		}},
		{label: T("Copy Image"), icon: iconCopyImage, run: func() { a.deliverBackgroundShare(draft, shareOutputCopyImage) }, disabled: func() bool {
			return draft.exporting || len(draft.png) == 0 || draft.pngURL != a.shareCardURL(draft)
		}},
		{label: T("Save PNG"), icon: iconDownload, run: func() { a.deliverBackgroundShare(draft, shareOutputSaveImage) }, disabled: func() bool {
			return draft.exporting || len(draft.png) == 0 || draft.pngURL != a.shareCardURL(draft)
		}},
	}
	draft.closeSheet()
	go func() {
		defer cancel()
		// 查询放在下载之前，重新打开面板或重启应用也能直接复用服务端的有效快照。
		reused, err := client.reuse(ctx, metadata, cover)
		if err != nil {
			// 查询失败不能盲目再传一份，但网络抖动经常只影响第一次：重试一次再判失败。
			reused, err = client.reuse(ctx, metadata, cover)
		}
		if err != nil || reused != nil {
			a.finishOnlineShare(draft, reused, err, generation, requestSnapshot)
			return
		}
		// 历史分享命中时无需原音源仍可下载；只有新建才检查当前来源能力。
		if source == nil || !canDownload {
			a.finishOnlineShare(draft, nil, music.ErrUnavailable, generation, requestSnapshot)
			return
		}
		a.post(func() {
			if !a.quitting && task.update(generation, backgroundTaskRunning, T("Preparing online share…")) {
				draft.onlineURL = ""
				draft.status = T("Preparing online share…")
				task.status = draft.status
				if a.sharing == draft {
					bump(a.shareRev)
				}
			}
		})
		tempDir, err := os.MkdirTemp("", "mygo-share-")
		if err != nil {
			a.finishOnlineShare(draft, nil, err, generation, requestSnapshot)
			return
		}
		defer os.RemoveAll(tempDir)

		if previousID != "" {
			if err := client.revoke(ctx, previousID); err != nil {
				a.finishOnlineShare(draft, nil, fmt.Errorf("could not replace unfinished share: %w", err), generation, requestSnapshot)
				return
			}
		}
		// 优先只发解析后的直链，让服务端自行下载；本地音乐库等没有直链的源仍走上传。
		var remote *shareRemoteAudio
		var resolved *music.Stream
		if stream, streamErr := source.Stream(track.ID, quality); streamErr == nil {
			// 本地文件没有可代下的地址，但解析结果可以留给上传路径，避免重复解析。
			if _, local := music.PathOf(stream.URL); local {
				resolved = stream
			}
			remote = shareRemoteAudioFromStream(track, stream)
		}
		// 只有服务端代下失败（直链过期、CDN 拒绝）才准备音频；闭包写到上面创建的临时目录。
		prepareAudio := func(prepareCtx context.Context) (string, error) {
			if err := prepareCtx.Err(); err != nil {
				return "", err
			}
			song, err := player.FindSongWithStream(source, track, quality, resolved)
			if err != nil {
				return "", err
			}
			// SaveToContext 自己关闭歌曲，失败路径也一样。
			audioPath := filepath.Join(tempDir, songFileName(&track, song.Type))
			if err := song.SaveToContext(prepareCtx, audioPath); err != nil {
				return "", err
			}
			return audioPath, nil
		}
		a.post(func() {
			if a.quitting {
				return
			}
			status := T("Uploading online share…")
			if remote != nil {
				status = T("Preparing online share…")
			}
			if task.update(generation, backgroundTaskRunning, status) {
				draft.status = task.status
				if a.sharing == draft {
					bump(a.shareRev)
				}
			}
		})

		uploadProgress := a.shareUploadProgress(task, generation)
		result, err := client.create(ctx, idempotencyKey, metadata, cover, "image/png", remote, prepareAudio, uploadProgress)
		if err == nil {
			shareID := result.ID
			a.post(func() {
				if !a.quitting && !task.removed && task.generation == generation && task.state == backgroundTaskRunning {
					draft.onlineID = shareID
					// 服务端接管后不再有客户端字节进度，换回长度未知的活动条。
					task.progress = shareIndeterminateProgress()
				}
			})
		}
		if err == nil && result.URL == "" && result.Status != "failed" && result.Status != "revoked" {
			a.post(func() {
				if !a.quitting && task.update(generation, backgroundTaskRunning, T("Processing online share…")) {
					draft.status = T("Processing online share…")
					task.status = draft.status
					if a.sharing == draft {
						bump(a.shareRev)
					}
				}
			})
			fallbackUploaded := false
			for result.URL == "" && result.Status != "failed" && result.Status != "revoked" {
				select {
				case <-ctx.Done():
					err = ctx.Err()
				case <-time.After(750 * time.Millisecond):
				}
				if err != nil {
					break
				}
				updated, pollErr := client.get(ctx, result.ID)
				if pollErr != nil {
					err = pollErr
					break
				}
				result = updated
				// 服务端代下失败会退回 awaiting_upload；这里补一次上传，不把直链问题暴露给用户。
				if result.Status == "awaiting_upload" && remote != nil && !fallbackUploaded {
					fallbackUploaded = true
					a.post(func() {
						if !a.quitting && task.update(generation, backgroundTaskRunning, T("Uploading online share…")) {
							draft.status = task.status
							if a.sharing == draft {
								bump(a.shareRev)
							}
						}
					})
					uploaded, uploadErr := client.uploadAudioFor(ctx, result.ID, prepareAudio, uploadProgress)
					if uploadErr != nil {
						err = uploadErr
						break
					}
					result = uploaded
				}
			}
		}
		if err != nil {
			a.finishOnlineShare(draft, result, err, generation, requestSnapshot)
			return
		}
		if result.URL == "" {
			a.finishOnlineShare(draft, result, errors.New("share service did not publish a link"), generation, requestSnapshot)
			return
		}
		a.finishOnlineShare(draft, result, nil, generation, requestSnapshot)
	}()
}

func (a *app) stopSharePreview(draft *shareDraft) {
	draft.clipPreviewSerial++
	if draft.clipPreviewCancel != nil {
		draft.clipPreviewCancel()
		draft.clipPreviewCancel = nil
	}
	draft.clipPreview = nil
	if draft.clipPreviewLoading && draft.status == T("Preparing clip preview…") {
		draft.status = ""
	}
	draft.clipPreviewLoading, draft.clipPreviewActive = false, false
}

func (a *app) previewShareClip(draft *shareDraft) {
	defer a.shareChanged(draft)
	if draft.clipPreviewLoading {
		return
	}
	if draft.clipPreview != nil {
		a.playSharePreview(draft)
		return
	}
	start, end, ok := draft.clipRange()
	lib := a.trackLib(&draft.track)
	if !ok || lib == nil || lib.src == nil {
		draft.status = T("Could not preview clip")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	draft.clipPreviewCancel, draft.clipPreviewLoading = cancel, true
	draft.status = T("Preparing clip preview…")
	serial, track, quality, source, currentPlayer := draft.clipPreviewSerial, draft.track, draft.onlineQuality, lib.src, a.pl
	go func() {
		defer cancel()
		preview, path, err := openAudioPreview(ctx, currentPlayer, source, track, quality, start, end)
		workerErr := ctx.Err()
		a.post(func() {
			// 被取消的试听不能改动主播放器，当前请求则使用载入期间调整过的边界。
			if a.quitting || a.sharing != draft || !ensureSignal(&draft.open).Get() || serial != draft.clipPreviewSerial || err != nil || workerErr != nil {
				if a.sharing == draft && ensureSignal(&draft.open).Get() && serial == draft.clipPreviewSerial {
					defer a.shareChanged(draft)
					draft.clipPreviewLoading = false
					draft.clipPreviewCancel = nil
					draft.status = T("Could not preview clip")
				}
				if preview != nil {
					preview.Close()
				}
				if path != "" {
					os.RemoveAll(filepath.Dir(path))
				}
				return
			}
			defer a.shareChanged(draft)
			draft.clipPreviewLoading = false
			draft.status = ""
			draft.clipPreview = preview
			draft.clipPreviewCancel = func() { preview.Close(); os.RemoveAll(filepath.Dir(path)) }
			a.playSharePreview(draft)
		})
	}()
}

// 分享与制作页共用独立解码器。仅成功时把临时文件的释放责任交给调用方。
func openAudioPreview(ctx context.Context, pl *player.Player, src music.Source, tr music.Track, quality string, start, end time.Duration) (*player.ClipPreview, string, error) {
	dir, err := os.MkdirTemp("", "mygo-clip-preview-")
	if err != nil {
		return nil, "", err
	}
	song, err := pl.FindSongContext(ctx, src, tr, quality)
	if err == nil {
		path := filepath.Join(dir, "preview."+song.Type)
		if err = song.SaveToContext(ctx, path); err == nil {
			var clip *player.ClipPreview
			if clip, err = song.OpenClipPreview(path, start, end); err == nil {
				return clip, path, nil
			}
		}
	}
	os.RemoveAll(dir)
	return nil, "", err
}

func (a *app) playSharePreview(draft *shareDraft) {
	start, end, _ := draft.clipRange()
	if draft.clipHead < start || draft.clipHead >= end {
		draft.clipHead = start
	}
	if p := a.videoPreview; p != nil && p.active() {
		p.pause(a, false)
	}
	a.pl.PauseForPreview()
	draft.clipPreview.SetRange(start, end, draft.clipHead)
	draft.clipPreview.SetVolume(a.volume, a.settings.Normalize)
	draft.clipPreview.Play()
	draft.clipPreviewActive = true
}

// shareIndeterminateProgress 表示长度未知：ui.Progress 用负值画活动动画。
func shareIndeterminateProgress() *float64 {
	value := -1.0
	return &value
}

// shareUploadProgress 把上传字节节流到 1% 再更新任务，避免每个数据块都刷新界面。
func (a *app) shareUploadProgress(task *backgroundTask, generation uint64) func(written, total int64) {
	lastPercent := -1
	return func(written, total int64) {
		if total <= 0 || written <= 0 {
			return
		}
		percent := int(written * 100 / total)
		if percent == lastPercent {
			return
		}
		lastPercent = percent
		value := float64(written) / float64(total)
		a.post(func() {
			if !a.quitting && task.generation == generation && task.state == backgroundTaskRunning {
				task.progress = &value
				bump(a.tasksRev)
			}
		})
	}
}

// 发布中途重开的是只读任务；解锁前切到副本，以免下一次修改仍在渲染已提交的旧图。
func (a *app) sharePublishFinished(draft *shareDraft) {
	a.shareChanged(draft)
	// 重试用原任务的快照；只把发布状态同步给后来改过的草稿，不用旧图覆盖它。
	if editor := a.findShareDraft(draft.track, draft.backgroundTask); editor != nil {
		editor.onlinePublishing, editor.onlineError, editor.status = false, draft.onlineError, draft.status
		editor.onlineURL, editor.onlineID = draft.onlineURL, draft.onlineID
		editor.onlinePublishedRevision, editor.onlinePublishedSnapshot = draft.onlinePublishedRevision, draft.onlinePublishedSnapshot
		editor.onlineRequestKey, editor.onlineRequestSnapshot = draft.onlineRequestKey, draft.onlineRequestSnapshot
		if a.sharing == editor && ensureSignal(&editor.open).Peek() {
			a.requestShareRender()
		}
	}
	if a.sharing == draft && ensureSignal(&draft.open).Peek() {
		a.openBackgroundShare(draft)
	}
}

func (a *app) finishOnlineShare(draft *shareDraft, result *shareResult, err error, generation uint64, snapshot string) {
	a.post(func() {
		task := draft.backgroundTask
		if task == nil || task.removed || task.generation != generation || task.state != backgroundTaskRunning || a.quitting {
			return
		}
		defer a.sharePublishFinished(draft)
		draft.onlinePublishing = false
		draft.onlineError = err
		if err != nil {
			// 失败原因只在界面上给一句通用文案；打出来才能在 dev 日志里定位是哪一步。
			fmt.Printf("share publish failed: %v\n", err)
			draft.status = T("Could not publish online share")
			if errors.Is(err, context.Canceled) {
				draft.status = T("Online sharing cancelled")
			}
			if result != nil {
				draft.onlineID = result.ID
			}
			if task != nil {
				state := backgroundTaskFailed
				if errors.Is(err, context.Canceled) {
					state = backgroundTaskCanceled
				}
				task.update(generation, state, draft.status)
				task.retry = func() { a.retryBackgroundShare(draft) }
			}
			return
		}
		draft.onlineURL = result.URL
		draft.onlineID = result.ID
		draft.onlinePublishedSnapshot = snapshot
		draft.onlinePublishedRevision = draft.onlineRevision
		draft.onlineRequestKey = ""
		draft.status = T("Online link ready")
		if task != nil {
			task.update(generation, backgroundTaskSucceeded, draft.status)
		}
		a.requestShareRenderFor(draft)
	})
}

func (a *app) retryBackgroundShare(draft *shareDraft) {
	if draft == nil || draft.onlinePublishing {
		return
	}
	draft.onlineError = nil
	draft.onlineURL = ""
	draft.onlinePublishedSnapshot = ""
	// 通过重复检查、真正发起发布后才能标为运行中，否则原任务将无法再重试。
	a.publishOnlineShare(draft)
	// 已有编辑稿时，重试期间继续显示这份草稿，但锁定编辑，避免并发提交到同一任务。
	if draft.onlinePublishing {
		if editor := a.findShareDraft(draft.track, draft.backgroundTask); editor != nil {
			editor.onlinePublishing, editor.status = true, draft.status
			a.shareChanged(editor)
		}
	}
}

func (a *app) onlineShareMetadata(draft *shareDraft) (shareMetadata, error) {
	if draft.metadata != nil {
		return *draft.metadata, nil
	}
	lines := a.shareLines(draft)
	presentation := a.sharePresentation(draft)
	template := presentation.template
	if template == "" {
		template = "minimal"
	}
	metadata := shareMetadata{
		Title:               draft.track.Name,
		Artists:             draft.track.ArtistNames(),
		SourceID:            draft.track.Source,
		TrackID:             draft.track.ID,
		PlaybackID:          draft.track.PlaybackID,
		Quality:             draft.onlineQuality,
		Template:            template,
		CardSquare:          presentation.square,
		Mode:                draft.onlineMode,
		DurationMs:          draft.track.Length().Milliseconds(),
		SelectedLineIndexes: selectedIndexes(draft.selected),
		SourceURL:           sharecard.PageURL(draft.track.URL),
		Lyrics:              []shareLyricLine{},
	}
	// 舞台外观跟着作品走：听众在桌面调好的样式、配色和参数，分享页照同一份复现。
	stage := a.shareStageFor(&draft.track)
	metadata.StageStyle, metadata.StageAppearance, metadata.StageBg = stage.Style, stage.Appearance, stage.Bg
	metadata.StageTheme, metadata.StageTuning, metadata.StageBgTuning = stage.Theme, stage.Tuning, stage.BgTuning
	// 只附带本曲已加载且用户启用的真实热评，不能把上一首的评论写入分享快照。
	if a.settings.HotComments && a.comments.track == draft.track.Source+"\x00"+draft.track.ID {
		for _, comment := range a.comments.topComments() {
			if utf8.RuneCountInString(comment.Text) <= quietRunes && strings.TrimSpace(comment.Text) != "" && len(comment.Author) <= 128 {
				metadata.HotComments = append(metadata.HotComments, shareHotComment{
					Text: comment.Text, Author: comment.Author, Likes: comment.Likes,
				})
			}
		}
	}
	for index, line := range lines {
		end := line.End
		if metadata.DurationMs > 0 && index < len(draft.lines) {
			end = lyricSourceEnd(draft.lines, index, time.Duration(metadata.DurationMs)*time.Millisecond)
		}
		shared := shareLyricLine{
			Text: line.Text, Translation: line.Translation,
			AtMs: line.At.Milliseconds(), EndMs: end.Milliseconds(),
		}
		if stageEnd := min(shared.EndMs, line.End.Milliseconds()); stageEnd > shared.AtMs {
			// 裁剪用的可靠区间可能延伸到下一句，律动仍需原显示终点识别真实间奏。
			shared.StageEndMs = stageEnd
		}
		for _, word := range line.Words {
			startMs := max(shared.AtMs, word.Start.Milliseconds())
			endMs := min(shared.EndMs, word.End.Milliseconds())
			// 毫秒舍入或来源异常不能产生越界、倒序时间；没有有效词时网页按整行做显示降级。
			if strings.TrimSpace(word.Text) == "" || endMs <= startMs ||
				len(shared.Words) > 0 && startMs < shared.Words[len(shared.Words)-1].StartMs {
				continue
			}
			shared.Words = append(shared.Words, shareLyricWord{Text: word.Text, StartMs: startMs, EndMs: endMs})
		}
		metadata.Lyrics = append(metadata.Lyrics, shared)
	}
	if metadata.DurationMs <= 0 && metadata.Mode == "clip" {
		return shareMetadata{}, errors.New(T("Song duration is unavailable"))
	}
	if metadata.Mode == "clip" {
		start, end, ok := draft.clipRange()
		if !ok {
			return shareMetadata{}, errors.New(T("Selected lyrics have no reliable timing"))
		}
		metadata.ClipStartMs, metadata.ClipEndMs = start.Milliseconds(), end.Milliseconds()
	}
	return metadata, nil
}

func shareRequestSnapshot(metadata shareMetadata, cover []byte) (string, error) {
	if len(cover) > 0 {
		coverHash := sha256.Sum256(cover)
		metadata.CoverHash = fmt.Sprintf("%x", coverHash[:])
	}
	data, err := json.Marshal(metadata)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func (a *app) onlineLinkMatchesDraft(draft *shareDraft) bool {
	return draft.onlineURL != "" && draft.onlineRevision == draft.onlinePublishedRevision
}

func selectedIndexes(selected map[int]bool) []int {
	indexes := make([]int, 0, len(selected))
	for index, on := range selected {
		if on {
			indexes = append(indexes, index)
		}
	}
	slices.Sort(indexes)
	return indexes
}

func reliableShareTiming(answer *music.Lyrics, lines []lyrics.Line) bool {
	if answer == nil || len(lines) == 0 {
		return false
	}
	if len(answer.Lines) == 0 {
		// Build only returns LRC lines when they carry real source timestamps.
		return strings.TrimSpace(answer.LRC) != ""
	}
	for _, line := range answer.Lines {
		if line.Start > 0 || line.End > line.Start {
			return true
		}
		for _, word := range line.Words {
			if word.Start > 0 || word.End > word.Start {
				return true
			}
		}
	}
	return false
}

func encodeShareCover(cover image.Image) ([]byte, error) {
	if cover == nil {
		return nil, nil
	}
	var data bytes.Buffer
	if err := png.Encode(&data, cover); err != nil {
		return nil, fmt.Errorf("encode cover: %w", err)
	}
	return data.Bytes(), nil
}

// copyOnlineShareLink 复制已发布的收听链接；链接还没准备好时交给后台任务，成功返回 false。
func (a *app) copyOnlineShareLink(draft *shareDraft) bool {
	if a.prepareOnlineCardOutput(draft, shareOutputCopyLink) {
		return false
	}
	return a.copyPublishedShareLink(draft)
}

// copyPublishedShareLink 复制已发布的收听链接，成功返回 true；后台任务里的那份只更新任务行。
func (a *app) copyPublishedShareLink(draft *shareDraft) bool {
	return a.copyShareLinkText(draft, draft.onlineURL)
}

// copyOnlineShareTitleAndLink 复制带歌名的收听链接；链接还没准备好时交给后台任务，成功返回 false。
func (a *app) copyOnlineShareTitleAndLink(draft *shareDraft) bool {
	if a.prepareOnlineCardOutput(draft, shareOutputCopyTitleAndLink) {
		return false
	}
	return a.copyShareLinkText(draft, shareTitleAndLink(draft))
}

// shareTitleAndLink 是「复制歌名和链接」写入剪贴板的一行文本。
func shareTitleAndLink(draft *shareDraft) string {
	text := "《" + draft.track.Name + "》"
	if artists := draft.track.ArtistNames(); artists != "" {
		text += "- " + artists
	}
	return text + " " + draft.onlineURL
}

// copyShareLinkText 复制一条收听链接文本，成功返回 true；后台任务里的那份只更新任务行。
func (a *app) copyShareLinkText(draft *shareDraft, text string) bool {
	if err := copyText(text); err != nil {
		a.say(T("Could not copy link"))
		if draft.backgroundTask != nil {
			draft.backgroundTask.status = T("Could not copy link")
		}
		return false
	}
	if draft.backgroundTask != nil {
		draft.backgroundTask.status = T("Link copied")
	}
	return true
}

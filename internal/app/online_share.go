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

// 只补一次短暂故障。已有结果说明请求已经进入上传阶段，不能重放音频。
func retryShareRequest(ctx context.Context, request func() (*shareResult, error)) (*shareResult, error) {
	result, err := request()
	if result != nil || !retryableShareError(err) {
		return result, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(350 * time.Millisecond):
		return request()
	}
}

func (a *app) publishOnlineShare(draft *shareDraft) {
	defer a.shareChanged(draft)
	if draft.inShareTrial() || draft.hasShareInput() || draft.clipEditor != nil || draft.onlinePublishing || a.quitting {
		return
	}
	client, err := a.shareClientForSettings()
	if draft.backgroundTask != nil && !draft.backgroundTask.removed && draft.shareClient != nil {
		client, err = draft.shareClient, nil
	}
	if err != nil {
		draft.onlineError = err
		draft.status = T("Could not connect to share service")
		return
	}
	// 原任务重试使用冻结的元数据；编辑稿每次都按当前内容重新生成。
	metadata, err := a.onlineShareMetadata(draft)
	if err != nil {
		draft.onlineError = err
		draft.status = err.Error()
		return
	}
	cover := draft.shareCover
	if draft.cover != draft.shareCoverImage {
		cover, err = encodeShareCover(draft.cover)
		if err != nil {
			draft.onlineError = err
			draft.status = T("Could not prepare cover")
			return
		}
	}
	lib := a.trackLib(&draft.track)
	var source music.Source
	// 允许服务端复用已有快照，但不能向当前浏览的另一曲库索取同编号录音。
	if lib != nil && (draft.track.Source == "" || lib.id == draft.track.Source) {
		source = lib.src
	}
	canDownload := a.canDownload(&draft.track)
	album := draft.album
	if album != nil {
		canDownload = album.available(a)
	}
	metadata.CoverHash = ""
	if len(cover) > 0 {
		metadata.CoverHash = fmt.Sprintf("%x", sha256.Sum256(cover))
	}
	requestSnapshot, err := shareRequestSnapshot(metadata, nil)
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
	// 上一版成功的 URL 与当前在途键独立。改稿失败重试仍需沿用本轮的键。
	if idempotencyKey == "" || draft.onlineRequestSnapshot != requestSnapshot {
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
	// 只有原提交自己的重试能复用任务行；从失败或取消任务打开的编辑稿也必须另存。
	if task == nil || task.removed || draft.cardSnapshot == nil || task.state == backgroundTaskSucceeded {
		summary := T("Online Sharing")
		if artists := draft.track.ArtistNames(); artists != "" {
			summary += " · " + artists
		}
		if a.quickShare == draft {
			task = a.newQuietBackgroundTask(draft.track.Name, summary)
		} else {
			task = a.newBackgroundTask(draft.track.Name, summary)
		}
		task.kind = backgroundTaskShare
		draft.backgroundTask = task
	}
	task.open = func() { a.openBackgroundShare(draft) }
	task.key = taskKey
	task.state, task.status, task.hidden = backgroundTaskRunning, draft.status, false
	task.generation++
	task.shareSteps = nil
	task.shareDetailsOpen = true
	task.updateShareStep(task.generation, T("Checking existing shares…"), T("Checking whether a reusable listening link already exists."))
	// 只绑定一次原图，编辑器复用链接时校验失败也不能改写它。
	task.retry = func() { a.retryBackgroundShare(draft) }
	draft.shareClient = client
	draft.metadata = &metadata
	draft.shareCover, draft.shareCoverImage = cover, draft.cover
	draft.shareCoverHash = metadata.CoverHash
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
	}
	task.actions = []backgroundTaskAction{
		{label: T("Copy Listen Link"), icon: iconLink, run: func() { a.deliverBackgroundShare(draft, shareOutputCopyLink) }, disabled: func() bool {
			return draft.exporting
		}},
		{label: T("Copy Image"), icon: iconCopyImage, run: func() { a.deliverBackgroundShare(draft, shareOutputCopyImage) }, disabled: func() bool {
			return draft.exporting || !a.shareImageReady(draft)
		}},
		{label: T("Copy Title and Link"), icon: iconCopy, run: func() { a.deliverBackgroundShare(draft, shareOutputCopyTitleAndLink) }, disabled: func() bool {
			return draft.exporting
		}},
		{label: T("Save PNG"), icon: iconDownload, run: func() { a.deliverBackgroundShare(draft, shareOutputSaveImage) }, disabled: func() bool {
			return draft.exporting || !a.shareImageReady(draft)
		}},
	}
	if album == nil {
		task.actions = append(task.actions, backgroundTaskAction{label: T("Export to Stage Video"), icon: iconVideo, run: func() {
			a.openShareVideoPublish(task, track, &metadata)
		}})
	}
	draft.closeSheet()
	go a.trackBackgroundShareElapsed(ctx, task, generation)
	go func() {
		defer cancel()
		// 查询放在下载之前，重新打开面板或重启应用也能直接复用服务端的有效快照。
		reused, err := retryShareRequest(ctx, func() (*shareResult, error) {
			return client.reuse(ctx, metadata, cover)
		})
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
			if !a.quitting && a.updateBackgroundShareStep(draft, generation, T("No matching share; preparing audio…"), T("Preparing the audio source and share request.")) {
				// 只有同一份已发布快照被服务端判为不可复用，才让旧二维码失效。
				if draft.onlinePublishedSnapshot == requestSnapshot {
					draft.onlineURL, draft.onlinePublishedSnapshot = "", ""
				}
			}
		})
		if album != nil {
			result, err := a.uploadAlbum(ctx, album, client, idempotencyKey, metadata, cover, task, generation)
			a.finishOnlineShare(draft, result, err, generation, requestSnapshot)
			return
		}
		tempDir, err := os.MkdirTemp("", "mygo-share-")
		if err != nil {
			a.finishOnlineShare(draft, nil, err, generation, requestSnapshot)
			return
		}
		defer os.RemoveAll(tempDir)

		// 停止等待只影响本机。旧任务此时可能已经成功，改稿绝不能代替用户撤销它。
		// 优先只发解析后的直链，让服务端自行下载；本地音乐库等没有直链的源仍走上传。
		var remote *shareRemoteAudio
		var resolved *music.Stream
		if stream, streamErr := source.Stream(track.ID, quality); streamErr == nil && stream != nil {
			// 本地文件没有可代下的地址，但解析结果可以留给上传路径，避免重复解析。
			if _, local := music.PathOf(stream.URL); local {
				resolved = stream
			}
			remote = shareRemoteAudioFromStream(track, stream)
		}
		report := func(label, detail string) {
			a.post(func() {
				if !a.quitting {
					a.updateBackgroundShareStep(draft, generation, label, detail)
				}
			})
		}
		// 本地音源和服务端代下失败后的补传共用准备流程，仅在真正需要上传时执行。
		prepareAudio := func(prepareCtx context.Context) (string, error) {
			if err := prepareCtx.Err(); err != nil {
				return "", err
			}
			report(T("Preparing audio for upload…"), T("Preparing local audio for upload."))
			song, err := player.FindSongWithStream(source, track, quality, resolved)
			if err != nil {
				return "", err
			}
			// SaveToContext 自己关闭歌曲，失败路径也一样。
			audioPath := filepath.Join(tempDir, songFileName(&track, song.Type))
			if err := song.SaveToContext(prepareCtx, audioPath); err != nil {
				return "", err
			}
			report(T("Uploading online share…"), T("Uploading audio…"))
			return audioPath, nil
		}
		submissionDetail := T("Submitting share details…")
		if remote != nil {
			submissionDetail = T("The service will try to fetch the audio directly from its source.")
		}
		report(T("Submitting share details…"), submissionDetail)

		uploadProgress := a.shareUploadProgress(task, generation)
		// 使用同一个请求键，服务端即使已收到首次提交也不会另建分享。
		result, err := retryShareRequest(ctx, func() (*shareResult, error) {
			return client.create(ctx, idempotencyKey, metadata, cover, "image/png", remote, prepareAudio, uploadProgress)
		})
		if err == nil {
			shareID := result.ID
			a.post(func() {
				if !a.quitting && !task.removed && task.generation == generation && task.state == backgroundTaskRunning {
					draft.onlineID = shareID
				}
			})
		}
		if err == nil && result.URL == "" && result.Status != "failed" && !result.gone() {
			fallbackUploaded := false
			lastServiceStatus := ""
			for result.URL == "" && result.Status != "failed" && !result.gone() {
				// 首次提交与回退上传共用这个入口，终态不再误报一次“处理中”。
				if result.Status != lastServiceStatus {
					lastServiceStatus = result.Status
					label := T("Processing online share…")
					if result.Status == "fetching" {
						label = T("Share service is downloading audio…")
					}
					report(label, onlineShareProcessingDetail(result.Status))
				}
				select {
				case <-ctx.Done():
					err = ctx.Err()
				case <-time.After(750 * time.Millisecond):
				}
				if err != nil {
					break
				}
				updated, pollErr := retryShareRequest(ctx, func() (*shareResult, error) {
					return client.status(ctx, result.ID, metadata.CardLayout != nil)
				})
				if pollErr != nil {
					err = pollErr
					break
				}
				result = updated
				// 服务端代下失败会退回 awaiting_upload；这里补一次上传，不把直链问题暴露给用户。
				if result.Status == "awaiting_upload" && remote != nil && !fallbackUploaded {
					fallbackUploaded = true
					lastServiceStatus = ""
					uploaded, uploadErr := client.uploadAudioFor(ctx, result.ID, prepareAudio, a.shareUploadProgress(task, generation))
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

// 制作页试听在成功后才接管临时文件的释放责任。
func openAudioPreview(ctx context.Context, pl *player.Player, src music.Source, tr music.Track, quality string, start, end time.Duration) (*player.ClipPreview, string, string, error) {
	song, err := pl.FindSongContext(ctx, src, tr, quality)
	if err != nil {
		return nil, "", "", err
	}
	path, err := savePreviewAudio(ctx, song)
	if err != nil {
		return nil, "", "", err
	}
	clip, err := song.OpenClipPreview(path, start, end)
	if err != nil {
		os.RemoveAll(filepath.Dir(path))
		return nil, "", "", err
	}
	return clip, path, song.PlaybackID, nil
}

// 仅返回本次试听独占的临时副本；调用方关闭解码器后负责释放目录。
func savePreviewAudio(ctx context.Context, song *player.Song) (string, error) {
	dir, err := os.MkdirTemp("", "mygo-clip-preview-")
	if err != nil {
		song.Close()
		return "", err
	}
	path := filepath.Join(dir, "preview."+song.Type)
	if err := song.SaveToContext(ctx, path); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return path, nil
}

func (a *app) trackBackgroundShareElapsed(ctx context.Context, task *backgroundTask, generation uint64) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			a.post(func() {
				if !a.quitting {
					task.updateShareStepElapsed(generation, now)
				}
			})
		}
	}
}

func (a *app) updateBackgroundShareStep(draft *shareDraft, generation uint64, label, detail string) bool {
	if draft == nil || draft.backgroundTask == nil || !draft.backgroundTask.updateShareStep(generation, label, detail) {
		return false
	}
	draft.status = draft.backgroundTask.status
	a.shareChanged(draft)
	return true
}

func onlineShareProcessingDetail(status string) string {
	switch status {
	case "fetching":
		return T("The service is fetching audio from the source.")
	case "awaiting_upload":
		return T("The service needs an audio upload from this device.")
	case "processing":
		return T("The service is processing audio and creating a listening link.")
	default:
		return T("The service is preparing the listening link.")
	}
}

// 非上传阶段没有字节比例，负值表示只显示任务的进行中图标。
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
			if a.quitting || !task.updateShareStep(generation, T("Uploading online share…"), Tf("Uploaded audio: %d%%.", percent)) {
				return
			}
			task.progress = &value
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
		if draft.album != nil {
			editor.cardOnline = draft.cardOnline
		}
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
			// 只显示安全的错误分类，服务错误正文可能回显凭据或请求内容。
			draft.status = shareFailureStatus(err, T("Could not publish online share"))
			if result != nil {
				draft.onlineID = result.ID
				if result.gone() {
					// 只在确认过期/撤销后换键；网络超时仍沿用原键，避免重复创建。
					draft.onlineRequestKey = ""
				}
			}
			if task != nil {
				state := backgroundTaskFailed
				if errors.Is(err, context.Canceled) {
					state = backgroundTaskCanceled
				}
				task.update(generation, state, draft.status)
			}
			return
		}
		if draft.album != nil {
			draft.cardOnline = true
		}
		draft.onlineURL = result.URL
		draft.onlineID = result.ID
		draft.onlinePublishedSnapshot = snapshot
		draft.onlinePublishedRevision = draft.onlineRevision
		draft.onlineRequestKey = ""
		draft.status = T("Online link ready")
		if result.reused {
			draft.status = T("Existing link reused; no audio upload needed")
		}
		if task != nil {
			task.updateShareStep(generation, T("Online link ready"), T("The listening link is ready to open or copy."))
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

// 剪辑完成、AI 选句和发布都用服务端实际收到的毫秒时间，包括显示终点与过滤后的逐词区间。
func (draft *shareDraft) publicLyric(index int, line lyrics.Line) shareLyricLine {
	end := line.End
	if draft.track.Length() > 0 && index < len(draft.lines) {
		end = lyricSourceEnd(draft.lines, index, draft.track.Length())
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
	return shared
}

func (draft *shareDraft) lineInClip(index int, start, end int64) bool {
	line := draft.publicLyric(index, draft.lines[index])
	until := line.StageEndMs
	if until == 0 {
		until = line.EndMs
	}
	return line.AtMs < end && until > start && (len(line.Words) == 0 || slices.ContainsFunc(line.Words, func(w shareLyricWord) bool {
		return w.StartMs < end && w.EndMs > start
	}))
}

func (a *app) onlineShareMetadata(draft *shareDraft) (shareMetadata, error) {
	if draft.metadata != nil && draft.cardSnapshot != nil {
		return *draft.metadata, nil
	}
	if draft.album != nil {
		return draft.album.metadata, nil
	}
	presentation := a.sharePresentation(draft)
	lines := a.shareLines(draft)
	template, variant, _ := strings.Cut(presentation.template, ":")
	if template == "" {
		template = "minimal"
	}
	selected := selectedIndexes(draft.selected)
	layout, err := publicCardLayout(draft, lines, selected, variant)
	if err != nil {
		return shareMetadata{}, err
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
		CardLayout:          layout,
		Mode:                draft.onlineMode,
		DurationMs:          draft.track.Length().Milliseconds(),
		SelectedLineIndexes: selected,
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
		metadata.Lyrics = append(metadata.Lyrics, draft.publicLyric(index, line))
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
		if err := draft.checkShareClip(metadata.ClipStartMs, metadata.ClipEndMs); err != nil {
			return shareMetadata{}, err
		}
		metadata.FadeInMs, metadata.FadeOutMs = draft.fadeInMs, draft.fadeOutMs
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
	if draft.onlineURL == "" || draft.onlinePublishedSnapshot == "" || draft.loading || draft.coverLoading || draft.cover != draft.shareCoverImage {
		return false
	}
	metadata, err := a.onlineShareMetadata(draft)
	if err != nil {
		return false
	}
	// 修订数只能判断操作发生过，实际内容才决定改回原样后能否复用。
	metadata.CoverHash = draft.shareCoverHash
	snapshot, err := shareRequestSnapshot(metadata, nil)
	return err == nil && snapshot == draft.onlinePublishedSnapshot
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

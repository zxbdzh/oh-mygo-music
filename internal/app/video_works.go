package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"mygo-music/internal/music"
	"mygo-music/internal/upload"
)

// 两个版本只共享歌曲和投稿记录。同一平台换画幅也不能绕过待核对状态。
type videoWork struct {
	ID                 uint64
	Track              music.Track
	Versions           [2]videoWorkVersion
	Linked, AlbumSaved bool
	Posts              map[string]*videoWorkPost
	Results            map[string]*uploadResult
}

type videoWorkPost struct {
	Title, Description, Tags string
	Portrait                 bool
}

func (p videoWorkPost) fields() uploadPostFields {
	return uploadPostFields{title: strings.TrimSpace(p.Title), description: p.Description, tags: uploadPresetTags(p.Tags)}
}

type videoWorkVersion struct {
	Style, Background, Intensity, Language string
	Snapshot                               *stageVideoLook
	Lyrics, Beats                          bool
	Height                                 int
	Clip                                   bool
	ClipStart, ClipEnd                     time.Duration
	FadeInMs, FadeOutMs                    int
	Cover                                  string
	CoverAt                                time.Duration
	State, Output                          string
	Size, Modified                         int64
	HasCover                               bool
	task                                   *backgroundTask
}

const (
	videoDraft       = "Draft"
	videoQueued      = "Queued"
	videoRunning     = "Exporting"
	videoReady       = "Exported"
	videoFailed      = "Export failed"
	videoCanceled    = "Canceled"
	videoInterrupted = "Interrupted"
)

func videoVersionIndex(portrait bool) int {
	if portrait {
		return 1
	}
	return 0
}

func (w *videoWork) id() string { return strconv.FormatUint(w.ID, 10) }

func (a *app) findVideoWork(id string) *videoWork {
	for _, w := range a.videoWorks {
		if w.id() == id {
			return w
		}
	}
	return nil
}

func (w *videoWork) busy() bool {
	for _, v := range w.Versions {
		if v.State == videoRunning || v.State == videoQueued {
			return true
		}
	}
	for _, r := range w.Results {
		if r.State == uploadQueued || r.State == uploadActive {
			return true
		}
	}
	return false
}

func (a *app) newVideoWork(d stageVideoDraft) *videoWork {
	a.nextVideoWork++
	if d.track.Source == "" && a.library != nil {
		d.track.Source = a.library.id
	}
	w := &videoWork{ID: a.nextVideoWork, Track: d.track, Linked: true, Posts: map[string]*videoWorkPost{}, Results: map[string]*uploadResult{}}
	for i := range w.Versions {
		w.Versions[i] = videoWorkVersion{Snapshot: &d.snapshot, Style: d.style, Background: d.bg, Height: d.height, Intensity: d.intensity, Language: d.language, Beats: d.beats, Lyrics: d.lyrics, ClipEnd: d.track.Length(), State: videoDraft}
		if d.clip {
			v := &w.Versions[i]
			v.Clip, v.ClipStart, v.ClipEnd = true, d.clipStart, d.clipEnd
			v.FadeInMs, v.FadeOutMs = d.fadeInMs, d.fadeOutMs
		}
	}
	for _, p := range uploadPlatforms {
		fields := a.uploadFieldsFor(p.id, d.track)
		w.Posts[p.id] = &videoWorkPost{Title: fields.title, Description: fields.description, Tags: strings.Join(fields.tags, "，"), Portrait: p.id == "douyin"}
	}
	a.videoWorks = append([]*videoWork{w}, a.videoWorks...)
	a.saveVideoWorks()
	return w
}

func (a *app) restoreVideoWorks(path string) {
	a.videoWorkPath = path
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var works []*videoWork
	if err == nil {
		err = json.Unmarshal(data, &works)
	}
	if err != nil {
		log.Printf("video works: restoring: %v", err)
		return
	}
	for _, w := range works {
		if w == nil || w.ID == 0 || w.Track.Name == "" || w.Track.ShowID != "" || a.findVideoWork(w.id()) != nil {
			continue
		}
		for i := range w.Versions {
			v := &w.Versions[i]
			if v.Height != 720 {
				v.Height = 1080
			}
			v.Style = stageStyleID(stageStyleChoice(v.Style).id)
			if v.State == videoRunning || v.State == videoQueued {
				v.State = videoInterrupted
			}
			if v.State == videoReady && (!filepath.IsAbs(v.Output) || !strings.EqualFold(filepath.Ext(v.Output), ".mp4") || v.Size <= 0) {
				v.State = videoInterrupted
			}
			if v.ClipStart < 0 || v.ClipEnd <= v.ClipStart || v.ClipEnd > w.Track.Length() {
				v.Clip, v.ClipStart, v.ClipEnd = false, 0, w.Track.Length()
			}
			if v.Cover == "frame" && (v.CoverAt < 0 || v.CoverAt >= w.Track.Length() || v.Clip && (v.CoverAt < v.ClipStart || v.CoverAt >= v.ClipEnd)) {
				v.Cover = ""
			}
		}
		w.Track.Album.ImageURL = ""
		if w.AlbumSaved {
			w.Track.Album.ImageURL = music.FileURL(a.videoAlbumPath(w))
		}
		if w.Posts == nil {
			w.Posts = map[string]*videoWorkPost{}
		}
		if w.Results == nil {
			w.Results = map[string]*uploadResult{}
		}
		for id, result := range w.Results {
			if result == nil {
				delete(w.Results, id)
				continue
			}
			restoreUploadResult(result)
		}
		for _, p := range uploadPlatforms {
			if w.Posts[p.id] == nil {
				w.Posts[p.id] = &videoWorkPost{}
			}
		}
		a.videoWorks = append(a.videoWorks, w)
		a.nextVideoWork = max(a.nextVideoWork, w.ID)
	}
}

func (a *app) saveVideoWorks() bool {
	if a.videoWorkPath == "" {
		return true
	}
	works := make([]videoWork, 0, len(a.videoWorks))
	for _, w := range a.videoWorks {
		copyWork := *w
		// 不把音源分享链接、带签名的图片地址或浏览器凭据写入草稿。
		copyWork.Track.URL, copyWork.Track.Album.ImageURL, copyWork.Track.Album.Artists = "", "", nil
		copyWork.Track.Artists = slices.Clone(w.Track.Artists)
		for i := range copyWork.Track.Artists {
			copyWork.Track.Artists[i].ImageURL = ""
		}
		works = append(works, copyWork)
	}
	data, err := json.Marshal(works)
	if err == nil {
		err = atomicWrite(a.videoWorkPath, data)
	}
	if err != nil {
		log.Printf("video works: saving: %v", err)
		a.say(T("Cannot save progress · check disk space"))
		return false
	}
	return true
}

// 封面单独存放，修改文案时不重写整套作品的图片。
func (a *app) videoCoverPath(w *videoWork, portrait bool) string {
	return filepath.Join(filepath.Dir(a.videoWorkPath), "video-covers", fmt.Sprintf("%d-%d.jpg", w.ID, videoVersionIndex(portrait)))
}

func (a *app) videoAlbumPath(w *videoWork) string {
	return filepath.Join(filepath.Dir(a.videoWorkPath), "video-covers", w.id()+"-album.jpg")
}

func (a *app) saveVideoAlbum(w *videoWork, cover []byte) {
	if w.AlbumSaved || a.videoWorkPath == "" || len(cover) == 0 {
		return
	}
	if err := atomicWrite(a.videoAlbumPath(w), cover); err != nil {
		log.Printf("video works: album cover: %v", err)
		return
	}
	w.AlbumSaved = true
	a.saveVideoWorks()
}

func (w *videoWork) draft(portrait bool) stageVideoDraft {
	v := w.Versions[videoVersionIndex(portrait)]
	d := stageVideoDraft{work: w, track: w.Track, portrait: portrait, style: v.Style, bg: v.Background, height: v.Height,
		fadeInMs: v.FadeInMs, fadeOutMs: v.FadeOutMs,
		intensity: v.Intensity, language: v.Language, lyrics: v.Lyrics, beats: v.Beats, clip: v.Clip, clipStart: v.ClipStart, clipEnd: v.ClipEnd, cover: v.Cover, coverAt: v.CoverAt}
	if v.Snapshot != nil {
		d.snapshot = *v.Snapshot
	}
	return d
}

func (a *app) editVideoWork(w *videoWork, portrait bool) {
	if a.leaveVideoClip(func() { a.editVideoWork(w, portrait) }) {
		return
	}
	a.stageVideoDraft = w.draft(portrait)
	a.open(route{page: pageVideoEditor, id: w.id()})
}

func (a *app) saveVideoEditorDraft(d *stageVideoDraft) {
	w, i := d.work, videoVersionIndex(d.portrait)
	v := &w.Versions[i]
	before := *v
	// 切换样式或背景时只更新相关参数，排队、切歌和重开都沿用编辑时的画面。
	if v.Style != d.style || v.Background != d.bg {
		look := a.stageVideoLookFor(w.Track, stageVideoOptionsOf(*d))
		if d.bg == "url" && look.url == "" {
			look.url = a.settings.StageBackgroundURL
		}
		d.snapshot, v.Snapshot = look, &look
	}
	v.Style, v.Background, v.Intensity, v.Language, v.Lyrics, v.Beats = d.style, d.bg, d.intensity, d.language, d.lyrics, d.beats
	v.Height, v.Clip, v.ClipStart, v.ClipEnd, v.Cover, v.CoverAt = d.height, d.clip, d.clipStart, d.clipEnd, d.cover, d.coverAt
	v.FadeInMs, v.FadeOutMs = d.fadeInMs, d.fadeOutMs
	if before != *v {
		v.State, v.task = videoDraft, nil
	}
	if w.Linked {
		other := &w.Versions[1-i]
		old := *other
		other.Style, other.Background, other.Intensity, other.Language, other.Lyrics, other.Beats = v.Style, v.Background, v.Intensity, v.Language, v.Lyrics, v.Beats
		if old.Style != v.Style || old.Background != v.Background {
			other.Snapshot = v.Snapshot
		}
		if old != *other {
			other.State, other.task = videoDraft, nil
		}
	}
	a.saveVideoWorks()
}

func (a *app) exportVideoWork(d *stageVideoDraft, version int) {
	w := d.work
	if p := a.videoPreview; p != nil && p.editor != nil {
		return
	}
	if w.busy() || a.stageVideoDownload != nil {
		a.say(T("A stage video is already exporting"))
		return
	}
	a.saveVideoEditorDraft(d)
	// 先选完两个互不覆盖的路径，第二次取消时第一版也不入队。
	var batch []stageVideoPending
	for i := range w.Versions {
		if version >= 0 && i != version {
			continue
		}
		draft := w.draft(i == 1)
		if draft.bg == "url" && draft.snapshot.url == "" {
			a.say(T("Select the web background again before exporting"))
			return
		}
		path, err := a.pickStageVideoOutput(d.track, videoShape(i == 1))
		if err != nil {
			a.say(T("Could not choose where to save"))
			return
		}
		if path == "" {
			return
		}
		other := w.Versions[1-i]
		if (len(batch) > 0 && strings.EqualFold(filepath.Clean(path), filepath.Clean(batch[0].output))) || (other.State == videoReady && strings.EqualFold(filepath.Clean(path), filepath.Clean(other.Output))) || a.videoPathBusy(path) {
			a.say(T("Choose a different file for each version"))
			return
		}
		batch = append(batch, stageVideoPending{draft: draft, output: path})
	}
	a.settings.StageVideoLanguage = stageVideoLanguageID(d.language)
	if err := a.settings.save(); err != nil {
		log.Printf("stage video: saving the language: %v", err)
	}
	for _, pending := range batch {
		a.startStageVideoTask(pending.draft, pending.output)
	}
}

func (a *app) videoPathBusy(path string) bool {
	if a.stageVideoDownload != nil && strings.EqualFold(filepath.Clean(a.stageVideoDownload.output), filepath.Clean(path)) {
		return true
	}
	if a.stageVideo != nil && strings.EqualFold(filepath.Clean(a.stageVideo.outputPath), filepath.Clean(path)) {
		return true
	}
	for _, item := range a.stageVideoQueue {
		if strings.EqualFold(filepath.Clean(item.output), filepath.Clean(path)) {
			return true
		}
	}
	for _, u := range a.uploadQueue {
		if strings.EqualFold(filepath.Clean(u.video), filepath.Clean(path)) {
			return true
		}
	}
	return false
}

func (v *videoWorkVersion) fileReady() bool {
	if v.State != videoReady || !strings.EqualFold(filepath.Ext(v.Output), ".mp4") {
		return false
	}
	info, err := os.Stat(v.Output)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0 && info.Size() == v.Size && info.ModTime().UnixNano() == v.Modified
}

// 从作品列表进入时先核对可能已提交的稿件，其次显示可以补记结果的旧稿，最后才是普通失败。
func (w *videoWork) publishTarget() (target uploadPlatform, review bool) {
	for _, p := range uploadPlatforms {
		r := w.Results[p.id]
		if r == nil {
			continue
		}
		if r.State == uploadUncertain {
			return p, true
		}
		if r.canReview() && !review {
			target, review = p, true
		} else if r.State == uploadFailed && target.id == "" {
			target = p
		}
	}
	return target, review
}

// 每个分享任务只在首次进入时带入已发布片段，之后保留作品里各画幅的独立修改。
func (a *app) openShareVideoPublish(task *backgroundTask, track music.Track, metadata *shareMetadata) {
	resume := func() { a.openShareVideoPublish(task, track, metadata) }
	if a.leaveShareClip(resume) || a.leaveVideoClip(resume) {
		return
	}
	if a.sharing != nil && ensureSignal(&a.sharing.open).Peek() {
		a.sharing.closeSheet()
	}
	w := a.findVideoWork(task.shareVideoID)
	if w == nil {
		d := a.stageVideoDraftForRecording(track, false)
		if metadata.Mode == "clip" {
			d.clip = true
			d.clipStart = time.Duration(metadata.ClipStartMs) * time.Millisecond
			d.clipEnd = time.Duration(metadata.ClipEndMs) * time.Millisecond
			d.fadeInMs, d.fadeOutMs = metadata.FadeInMs, metadata.FadeOutMs
		}
		w = a.newVideoWork(d)
		task.shareVideoID = w.id()
	}
	a.openVideoPublish(w)
}

func (a *app) openVideoPublish(w *videoWork) {
	target, _ := w.publishTarget()
	a.openVideoPost(w, target.id)
}

func (a *app) openVideoPost(w *videoWork, platform string) {
	a.backgroundTasksOpen = false
	bump(a.tasksRev)
	a.open(route{page: pageVideoPublish, id: w.id(), query: platform})
}

func (a *app) videoWorkCover(w *videoWork, portrait bool) []byte {
	v := &w.Versions[videoVersionIndex(portrait)]
	if !v.HasCover {
		return nil
	}
	for _, task := range a.backgroundTasks {
		if u := task.upload; u != nil && u.work == w && u.video == v.Output && u.size == v.Size && u.modified == v.Modified && len(u.cover) > 0 {
			return u.cover
		}
	}
	if a.videoWorkPath == "" {
		return nil
	}
	data, err := os.ReadFile(a.videoCoverPath(w, portrait))
	if err != nil {
		return nil
	}
	return data
}

// 预览、勾选与最终入队共用同一份稿件和成片身份，确认后仍需复核文件和平台锁。
func (a *app) confirmVideoWorkUpload(w *videoWork, p uploadPlatform) {
	if a.uploadAsk != nil || w.busy() {
		return
	}
	post := *w.Posts[p.id]
	fields := post.fields()
	v := w.Versions[videoVersionIndex(post.Portrait)]
	ready := func() bool {
		r := w.Results[p.id]
		acc := a.uploadAccount(p.id)
		if a.quitting || w.busy() || (r != nil && !r.retryable()) || acc.checking || acc.message != "" || !a.settings.UploadSignedIn[p.id] {
			return false
		}
		if p.id == "douyin" && upload.DouyinTitleLength(fields.title) > upload.DouyinTitleLimit {
			return false
		}
		if fields.title == "" || p.id == "bilibili" && len(fields.tags) == 0 {
			return false
		}
		return *w.Posts[p.id] == post && w.Versions[videoVersionIndex(post.Portrait)] == v
	}
	if !ready() {
		return
	}
	if !v.fileReady() || a.videoPathBusy(v.Output) {
		a.say(uploadProblem(errUploadFile, ""))
		return
	}
	cover := a.videoWorkCover(w, post.Portrait)
	if p.id == "bilibili" && v.Cover != "" && len(cover) == 0 {
		a.say(T("The cover is missing. Export the video again."))
		return
	}
	coverLabel := videoCoverLabel(v)
	if p.id == "douyin" {
		coverLabel = T("Selected by platform")
	}
	ask := &uploadAsk{track: w.Track, targets: []string{p.id}, post: &post, version: videoShape(post.Portrait) + " · " + filepath.Base(v.Output) + " · " + coverLabel}
	ask.run = func(targets []string) {
		if !slices.Equal(targets, []string{p.id}) || !ready() {
			return
		}
		if !v.fileReady() || a.videoPathBusy(v.Output) {
			a.say(uploadProblem(errUploadFile, ""))
			return
		}
		task := a.newBackgroundTask(w.Track.Name, T("Stage video"))
		u := a.attachVideoUpload(task, w.Track, v.Output, cover)
		u.work, u.size, u.modified = w, v.Size, v.Modified
		a.queueUpload(u, []string{p.id}, map[string]uploadPostFields{p.id: fields})
	}
	a.uploadAsk = ask
	bump(a.exportRev)
}

func (a *app) reviewVideoWorkUpload(w *videoWork, p uploadPlatform) {
	r := w.Results[p.id]
	if a.uploadAsk != nil || r == nil || !r.canReview() {
		return
	}
	var u *videoUpload
	for _, task := range a.backgroundTasks {
		if task.upload != nil && task.upload.work == w && task.upload.results[p.id] == r {
			u = task.upload
			break
		}
	}
	if u == nil {
		task := a.newQuietBackgroundTask(w.Track.Name, T("Stage video"))
		portrait := w.Posts[p.id].Portrait
		u = a.attachVideoUpload(task, w.Track, w.Versions[videoVersionIndex(portrait)].Output, nil)
		u.work, u.results[p.id] = w, r
		a.setUploadOutcome(u)
	}
	a.uploadAsk = &uploadAsk{track: w.Track, upload: u, review: &p}
	bump(a.exportRev)
}

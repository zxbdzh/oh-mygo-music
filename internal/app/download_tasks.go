package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"mygo-music/internal/downloadtag"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

var showDownloadedFile = mygo.Shell.ShowItemInFolder

type downloadCenter struct {
	pending      []*downloadTask
	active       *downloadTask
	attempt      *downloadAttempt
	tasks        []*downloadTask
	history      bool
	grouping     bool // 批量修改结束后只写一次历史，避免每加一首都重写整份歌单。
	groupBy      int
	records      recordView
	tab          int
	filter       int
	query        string
	taskQuery    string
	origin       int
	expanded     map[string]bool
	localFiles   map[string]music.Track
	localLoading bool
	localDirty   bool
	archived     []*downloadTask
	epochs       map[string]uint64 // 保存对话框跨越账号或启停变化后，旧结果不再有效。
}

type downloadTask struct {
	card          *backgroundTask
	track         music.Track
	artists       string
	batchID       string
	batchName     string
	playlists     []offlineEntry
	paused        bool
	quality       string
	actualQuality string
	fileType      string
	path          string
	dir           string // 批量与弹窗目录下载在解析音频格式前只持有已校验的目标文件夹。
	customName    string // 手填名称遇到同格式目标会失败，其他同 stem 冲突可编号避让。
	baseName      string // 自动命名在入队时固定，重启或更改设置均不影响重试。
	accountID     string
	tempPart      string

	lyricsNotSaved bool
}

var downloadPublishMu sync.Mutex

func (d *downloadTask) targetBaseName() string {
	if d.customName != "" {
		return sanitizeDownloadBaseName(d.customName)
	}
	if d.baseName != "" {
		return sanitizeDownloadBaseName(d.baseName)
	}
	// 旧历史没有保存自动名称，但单独存了歌手署名。
	return downloadBaseName(d.track.Name, d.artists, "")
}

var downloadHistoryPath = func() string { return userDataDir("downloads.json") }

type downloadRecord struct {
	BatchID       string              `json:"batchId,omitempty"`
	BatchName     string              `json:"batchName,omitempty"`
	Playlists     []offlineEntry      `json:"playlists,omitempty"`
	Paused        bool                `json:"paused,omitempty"`
	TrackID       string              `json:"trackId"`
	Source        string              `json:"source"`
	Name          string              `json:"name"`
	Artists       string              `json:"artists,omitempty"`
	Album         string              `json:"album,omitempty"`
	AlbumImage    string              `json:"albumImage,omitempty"`
	PlaybackID    string              `json:"playbackId,omitempty"`
	AccountID     string              `json:"accountId,omitempty"`
	Quality       string              `json:"quality"`
	ActualQuality string              `json:"actualQuality,omitempty"`
	Archived      bool                `json:"archived,omitempty"`
	FileType      string              `json:"fileType,omitempty"`
	Path          string              `json:"path,omitempty"`
	Dir           string              `json:"dir,omitempty"`
	CustomName    string              `json:"customName,omitempty"`
	BaseName      string              `json:"baseName,omitempty"`
	TempPart      string              `json:"tempPart,omitempty"`
	State         backgroundTaskState `json:"state"`

	LyricsNotSaved bool `json:"lyricsNotSaved,omitempty"`
}

// 离线清单保留下载时的顺序和分母，同一文件可同时属于多张清单。
type offlineEntry struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Position int    `json:"position"`
	Total    int    `json:"total"`
}

func (a *app) saveDownloads() {
	if !a.downloads.history || a.downloads.grouping {
		return
	}
	tasks := slices.Concat(a.downloads.archived, a.downloads.tasks)
	records := make([]downloadRecord, 0, len(tasks))
	for _, d := range tasks {
		if d.card.removed && d.card.state != backgroundTaskSucceeded {
			continue
		}
		records = append(records, downloadRecord{
			Archived: d.card.removed, Paused: d.paused, State: d.card.state,
			BatchID: d.batchID, BatchName: d.batchName, Playlists: d.playlists,
			TrackID: d.track.ID, Source: d.track.Source, Name: d.track.Name, Artists: d.artists,
			Album: d.track.Album.Name, AlbumImage: d.track.Album.ImageURL,
			PlaybackID: d.track.PlaybackID, AccountID: d.accountID,
			Quality: d.quality, ActualQuality: d.actualQuality, FileType: d.fileType,
			Path: d.path, Dir: d.dir, CustomName: d.customName, BaseName: d.baseName,
			TempPart: d.tempPart, LyricsNotSaved: d.lyricsNotSaved,
		})
	}
	data, err := json.Marshal(records)
	if err != nil {
		a.say(T("Couldn't save download history"))
		return
	}
	path := downloadHistoryPath()
	if os.MkdirAll(filepath.Dir(path), 0700) != nil {
		a.say(T("Couldn't save download history"))
		return
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".downloads-*.tmp")
	if err != nil {
		a.say(T("Couldn't save download history"))
		return
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		a.say(T("Couldn't save download history"))
	}
}

func (a *app) restoreDownloads() {
	a.downloads.history = true
	data, err := os.ReadFile(downloadHistoryPath())
	if err != nil {
		return
	}
	var records []downloadRecord
	if json.Unmarshal(data, &records) != nil {
		return
	}
	for i := range records {
		r := records[i]
		if r.TrackID == "" || r.Source == "" || (r.Path == "" && r.Dir == "") {
			continue
		}
		d := &downloadTask{
			batchID: r.BatchID, batchName: r.BatchName, playlists: r.Playlists,
			paused: r.Paused && r.State == backgroundTaskCanceled, accountID: r.AccountID,
			track: music.Track{ID: r.TrackID, Source: r.Source, Name: r.Name,
				Album: music.Album{Name: r.Album, ImageURL: r.AlbumImage}, PlaybackID: r.PlaybackID},
			artists: r.Artists, quality: r.Quality, actualQuality: r.ActualQuality, fileType: r.FileType,
			path: r.Path, dir: r.Dir, customName: r.CustomName, baseName: r.BaseName, lyricsNotSaved: r.LyricsNotSaved,
		}
		a.attachDownload(d)
		d.card.state = r.State
		switch r.State {
		case backgroundTaskSucceeded:
			d.card.status = downloadCompletedStatus(d.lyricsNotSaved)
			if r.Archived {
				d.card.removed = true
				a.downloads.archived = append(a.downloads.archived, d)
				a.downloads.tasks = a.downloads.tasks[:len(a.downloads.tasks)-1]
				a.backgroundTasks = a.backgroundTasks[1:]
			}
		case backgroundTaskCanceled:
			d.card.status = T("Canceled")
			if d.paused {
				d.card.status = T("Paused")
			}
		case backgroundTaskFailed:
			d.card.status = T("Couldn't download this song")
		default:
			d.card.state, d.card.status = backgroundTaskFailed, T("Interrupted")
		}
		// 历史仅登记音频暂存名；派生路径可能在暂存创建前已被外部程序占用。
		cleanOwnedDownloadTemp(r.Path, r.Dir, r.TempPart)
	}
	if len(records) > 0 {
		a.backgroundTasksOpen = false
	}
}

func validDownloadTemp(name string) bool {
	return strings.HasPrefix(name, ".mygo-download-") && strings.HasSuffix(name, ".part") && !strings.ContainsAny(name, `/\:`)
}

// cleanOwnedDownloadTemp 只清理历史明确登记过的应用临时文件，绝不碰用户原有文件或符号链接。
func cleanOwnedDownloadTemp(targetPath, dir, tempPart string) {
	if !validDownloadTemp(tempPart) {
		return
	}
	baseDir := dir
	if targetPath != "" {
		baseDir = filepath.Dir(targetPath)
	}
	if baseDir == "" {
		return
	}
	candidate := filepath.Join(baseDir, tempPart)
	info, err := os.Lstat(candidate)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	if targetPath != "" {
		if targetInfo, err := os.Lstat(targetPath); err == nil && os.SameFile(info, targetInfo) {
			return
		}
	}
	_ = os.Remove(candidate)
}

func checkNewDownloadTarget(path string) error {
	_, err := os.Lstat(path)
	switch {
	case err == nil:
		return errDownloadKept
	case os.IsNotExist(err):
		return nil
	default:
		return err
	}
}

func checkDownloadLyricsAvailable(path string) error {
	lrcPath := downloadLRCPath(path)
	if err := checkNewDownloadTarget(lrcPath); err != nil {
		return err
	}
	// 本地播放也会查找大写 .LRC，区分大小写的磁盘上需要分别检查。
	return checkNewDownloadTarget(strings.TrimSuffix(lrcPath, ".lrc") + ".LRC")
}

func checkDownloadStemAvailable(path string) error {
	if err := checkNewDownloadTarget(path); err != nil {
		return err
	}
	return checkDownloadCompanionPaths(path)
}

func checkDownloadCompanionPaths(path string) error {
	if err := checkDownloadLyricsAvailable(path); err != nil {
		return err
	}
	return checkOtherDownloadFormats(path)
}

func checkOtherDownloadFormats(path string) error {
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	for _, suffix := range [...]string{".mp3", ".flac", ".m4a", ".aac", ".wav", ".ogg"} {
		if sameDownloadBaseName(suffix, ext) {
			continue
		}
		if err := checkNewDownloadTarget(stem + suffix); err != nil {
			return err
		}
	}
	return nil
}

func publishNumberedDownload(ctx context.Context, path string, keepExact bool, publish func(string) error) (string, error) {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for n := 1; n <= 10000; n++ {
		if err := ctx.Err(); err != nil {
			return path, err
		}
		candidate := path
		if n > 1 {
			candidate = fmt.Sprintf("%s (%d)%s", base, n, ext)
		}
		if keepExact && n == 1 {
			if err := checkNewDownloadTarget(path); err != nil {
				return path, err
			}
		}
		err := checkDownloadStemAvailable(candidate)
		if err == nil {
			err = publish(candidate)
		}
		if err == nil {
			return candidate, nil
		}
		if err != errDownloadKept && !errors.Is(err, os.ErrExist) {
			return path, err
		}
		// 精确音频可能在冲突检查后才出现，手填任务仍须提示换名。
		if keepExact && n == 1 {
			if err := checkNewDownloadTarget(path); err != nil {
				return path, err
			}
		}
	}
	return path, errDownloadKept
}

func downloadCompletedStatus(lyricsNotSaved bool) string {
	if lyricsNotSaved {
		return T("Audio saved, lyrics not saved")
	}
	return T("Completed")
}

func downloadLocationFeedback(err error) string {
	if errors.Is(err, errDownloadKept) || errors.Is(err, os.ErrExist) {
		return T("File already exists; choose a different name")
	}
	return T("Check the download location")
}

var (
	errDownloadLocation = errors.New("download location changed or unavailable")
	errDownloadKept     = errors.New("existing download target kept")
	errDownloadType     = errors.New("download audio format changed")
)

type downloadAttempt struct {
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex // 取消与最终发布按获取同一把锁的顺序生效。
	saved  bool
	// 进度回调在主线程写入，重试会分配新 attempt，不能沿用旧传输速率。
	rate      int64
	rateAt    time.Time
	rateBytes int64
}

// 只在当前 attempt 的主线程回调里计算速度。过短的采样间隔会把首个缓冲块误算成峰值。
func (at *downloadAttempt) sampleRate(written int64, now time.Time) {
	if at.rateAt.IsZero() || written < at.rateBytes {
		at.rate = 0
	} else if elapsed := now.Sub(at.rateAt); elapsed < 500*time.Millisecond {
		return
	} else {
		at.rate = int64(float64(written-at.rateBytes) / elapsed.Seconds())
	}
	at.rateAt, at.rateBytes = now, written
}

func (at *downloadAttempt) stop() bool {
	at.mu.Lock()
	defer at.mu.Unlock()
	if at.saved {
		return false
	}
	at.cancel()
	return true
}

func downloadPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	// 解析父目录别名，但不跟随目标文件自身的符号链接，以免把写入转向别处。
	parent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(abs)), nil
}

// downloadDir 校验批量下载文件夹存在且可作为目录解析真实路径。
func downloadDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", errDownloadLocation
	}
	return resolved, nil
}

func sameDownloadPath(x, y string) bool {
	if x == "" || y == "" {
		return false
	}
	if x == y || (runtime.GOOS == "windows" || runtime.GOOS == "darwin") && strings.EqualFold(x, y) {
		return true
	}
	// 文件身份覆盖已存在目标的短路径及其他文件系统别名。
	fi, e1 := os.Lstat(x)
	fj, e2 := os.Lstat(y)
	return e1 == nil && e2 == nil && os.SameFile(fi, fj)
}

func (a *app) downloadTargetInUse(d *downloadTask, path string) bool {
	if path == "" {
		return false
	}
	if active := a.downloads.active; active != nil && active != d && sameDownloadPath(active.path, path) {
		return true
	}
	for _, other := range a.downloads.pending {
		if other != d && other.card.waiting && sameDownloadPath(other.path, path) {
			return true
		}
	}
	return false
}

func sameDownloadBaseName(x, y string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(x, y)
	}
	return x == y
}

func (a *app) downloadNameInUse(dir, baseName string) bool {
	sameBatch := func(other *downloadTask) bool {
		if other.path != "" {
			otherBase := strings.TrimSuffix(filepath.Base(other.path), filepath.Ext(other.path))
			return sameDownloadPath(filepath.Dir(other.path), dir) && sameDownloadBaseName(otherBase, baseName)
		}
		if other.dir != "" {
			return sameDownloadPath(other.dir, dir) && sameDownloadBaseName(other.targetBaseName(), baseName)
		}
		return false
	}
	if active := a.downloads.active; active != nil && sameBatch(active) {
		return true
	}
	for _, other := range a.downloads.pending {
		if other.card.waiting && sameBatch(other) {
			return true
		}
	}
	return false
}

type batchAddResult uint8

const (
	batchAddQueued batchAddResult = iota
	batchAddDuplicate
	batchAddSkipped
)

func (a *app) addDownload(track music.Track, lib *library, quality, fileType, path, accountID string) {
	if a.quitting {
		return
	}
	if a.downloadTargetInUse(nil, path) {
		a.say(T("Another download is using this file"))
		return
	}
	track.Source = lib.id
	d := &downloadTask{track: track, artists: track.ArtistNames(), quality: quality, fileType: fileType, path: path, accountID: accountID}
	a.attachDownload(d)
	a.enqueueDownload(d)
}

func (a *app) addDirDownload(track music.Track, lib *library, quality, dir, naming, customName, accountID string, entry offlineEntry) batchAddResult {
	if a.quitting || lib == nil || dir == "" {
		return batchAddSkipped
	}
	track.Source = lib.id
	artists := track.ArtistNames()
	if customName != "" && a.downloadNameInUse(dir, customName) {
		return batchAddDuplicate
	}
	d := &downloadTask{batchID: entry.ID, batchName: entry.Name, track: track, artists: artists, quality: quality, dir: dir, customName: customName, accountID: accountID}
	if entry.ID != "" {
		d.playlists = []offlineEntry{entry}
	}
	if customName == "" {
		d.baseName = downloadBaseName(track.Name, artists, naming)
	}
	a.attachDownload(d)
	a.enqueueDownload(d)
	return batchAddQueued
}

func (a *app) attachDownload(d *downloadTask) {
	summary := T("Download")
	if d.artists != "" {
		summary += " · " + d.artists
	}
	d.card = a.newQuietBackgroundTask(d.track.Name, summary)
	d.card.kind = backgroundTaskDownload
	d.card.retryLabel = Tf("Retry download: %s", d.track.Name)
	a.downloads.tasks = append(a.downloads.tasks, d)
	d.card.retry = func() { a.enqueueDownload(d) }
	d.card.actions = []backgroundTaskAction{{label: T("Show in Folder"), run: func() {
		if d.path == "" {
			d.card.status = T("Downloaded file is missing")
			bump(a.tasksRev)
			return
		}
		if _, err := os.Stat(d.path); err != nil {
			d.card.status = T("Downloaded file is missing")
			bump(a.tasksRev)
			return
		}
		showDownloadedFile(d.path)
	}}}
}

// 入队和真正执行都核对固定来源，排队期间不能因当前页面变化而换源。
func (a *app) downloadLibrary(d *downloadTask) (*library, string, *backgroundTaskAction) {
	lib := a.libOf(d.track.Source)
	if lib == nil || !lib.can("stream") || lib.src.Info().Playback != music.PlaybackStream {
		return nil, T("Download source is unavailable"), &backgroundTaskAction{label: T("Open Plugins"), run: a.openPlugins}
	}
	if g, ok := lib.src.(guarded); ok && len(g.Permissions().Process) > 0 && !g.Granted() || lib.needsSetup {
		return nil, T("Source needs setup or permission"), &backgroundTaskAction{label: T("Open Plugins"), run: a.openPlugins}
	}
	if lib.accountUnknown() {
		a.loadAccount(lib)
		return nil, T("Checking account status; try again"), nil
	}
	if d.accountID != "" && (lib.account == nil || lib.account.ID != d.accountID) {
		var guide *backgroundTaskAction
		if lib.can("signIn") {
			guide = &backgroundTaskAction{label: T("Sign In"), run: func() { a.promptSignIn(lib) }}
		}
		return nil, T("Sign in to the original account to retry"), guide
	}
	return lib, "", nil
}

func (a *app) downloadStartFailed(lib *library, err error) {
	switch {
	case errors.Is(err, music.ErrSignIn):
		a.promptSignIn(lib)
	case errors.Is(err, music.ErrSetup):
		lib.needsSetup, lib.setupReason = true, music.Reason(err)
		a.openPluginDetails(lib)
	case errors.Is(err, music.ErrUnavailable):
		a.say(T("Song unavailable from this source"))
	case errors.Is(err, context.DeadlineExceeded):
		a.say(T("Download timed out; check your network and retry"))
	default:
		a.say(T("Couldn't download this song"))
	}
}

func (a *app) downloadFailureDetails(d *downloadTask, err error) (string, *backgroundTaskAction) {
	lib := a.libOf(d.track.Source)
	switch {
	case errors.Is(err, music.ErrSignIn):
		var guide *backgroundTaskAction
		if lib != nil && lib.can("signIn") {
			guide = &backgroundTaskAction{label: T("Sign In"), run: func() { a.promptSignIn(lib) }}
		}
		return T("Sign in required to download"), guide
	case errors.Is(err, music.ErrSetup):
		if lib != nil {
			lib.needsSetup, lib.setupReason = true, music.Reason(err)
		}
		return T("Source needs setup or permission"), &backgroundTaskAction{label: T("Open Plugins"), run: a.openPlugins}
	case errors.Is(err, music.ErrUnavailable):
		return T("Song unavailable from this source"), nil
	case errors.Is(err, context.DeadlineExceeded):
		return T("Download timed out; check your network and retry"), nil
	case errors.Is(err, errDownloadType):
		return T("Audio format changed; choose Download again"), nil
	case errors.Is(err, errDownloadLocation):
		return downloadLocationFeedback(err), nil
	default:
		return T("Couldn't download this song"), nil
	}
}

func (a *app) enqueueDownload(d *downloadTask) {
	card := d.card
	if card.removed || card.waiting || a.downloads.active == d {
		return
	}
	if _, status, guide := a.downloadLibrary(d); status != "" {
		d.paused = false
		card.state, card.status, card.failureAction = backgroundTaskFailed, status, guide
		bump(a.tasksRev)
		a.saveDownloads()
		return
	}
	if a.downloadTargetInUse(d, d.path) {
		a.say(T("Another download is using this file"))
		return
	}
	d.paused = false
	defer bump(a.tasksRev)
	card.generation++
	card.state, card.status, card.waiting, card.failureAction = backgroundTaskRunning, T("Queued"), true, nil
	card.cancelLabel = Tf("Cancel download: %s", d.track.Name)
	card.retry = func() { a.enqueueDownload(d) }
	card.cancel = func() {
		// 移除旧队列项，避免重试后旧位置让任务插队。
		for i, pending := range a.downloads.pending {
			if pending == d {
				a.downloads.pending = append(a.downloads.pending[:i], a.downloads.pending[i+1:]...)
				break
			}
		}
		card.waiting = false
		card.update(card.generation, backgroundTaskCanceled, T("Canceled"))
		a.saveDownloads()
	}
	// 单曲占下一个空位，多次点歌时保持先后顺序。
	at := len(a.downloads.pending)
	if d.batchID == "" {
		for i, pending := range a.downloads.pending {
			if pending.batchID != "" {
				at = i
				break
			}
		}
	}
	a.downloads.pending = slices.Insert(a.downloads.pending, at, d)
	a.saveDownloads()
	a.startNextDownload()
}

func (a *app) writeDownload(at *downloadAttempt, d *downloadTask, generation uint64, tempPart string, targetPath *string, expectedType string, numbered bool, song *player.Song, src music.Source, track music.Track, withLyrics, withCover bool) (bool, error) {
	ctx := at.ctx
	defer song.Close()
	if expectedType != "" && song.Type != expectedType {
		// 类型改变后原扩展名已不可信，必须重新走保存对话框。
		return false, errDownloadType
	}
	keepExact := !numbered || d.customName != ""
	if keepExact {
		if err := checkNewDownloadTarget(*targetPath); err != nil {
			return false, errors.Join(errDownloadLocation, err)
		}
	}
	partPath := filepath.Join(filepath.Dir(*targetPath), tempPart)
	part, err := os.OpenFile(partPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return false, errors.Join(errDownloadLocation, err)
	}
	defer os.Remove(part.Name())
	var last time.Time
	err = song.WriteDownload(ctx, part, func(written, total int64) {
		if time.Since(last) < 150*time.Millisecond {
			return
		}
		last = time.Now()
		sampled := last
		a.post(func() {
			if a.downloads.attempt != at {
				return
			}
			// update 会立即通知侧栏和列表，先写入这一帧对应的进度。
			at.sampleRate(written, sampled)
			d.card.progress = nil
			status := T("Downloading (size unknown)…")
			if total > 0 {
				progress := min(0.99, float64(written)/float64(total))
				d.card.progress = &progress
				status = T("Downloading…") + fmt.Sprintf(" %d%%", int(progress*100))
			}
			d.card.update(generation, backgroundTaskRunning, status)
		})
	})
	if closeErr := part.Close(); err == nil && closeErr != nil {
		err = errors.Join(errDownloadLocation, closeErr)
	}
	if err != nil {
		var pathErr *os.PathError
		if errors.As(err, &pathErr) && pathErr.Path == part.Name() {
			return false, errors.Join(errDownloadLocation, err)
		}
		return false, err
	}
	taggedPath := ""
	if downloadtag.Supports(song.Type) {
		_, fromLocal := src.(*local.Source)
		fields := downloadtag.Fields{Title: track.Name, Artist: d.artists, Album: track.Album.Name,
			Cover: loadDownloadCover(ctx, track.Album.ImageURL, fromLocal)}
		if candidate := partPath + ".tags.part"; stageDownloadTags(ctx, candidate, partPath, song.Type, fields) {
			taggedPath = candidate
			defer os.Remove(taggedPath)
		}
	}
	lrcPart := ""
	lyricsNotSaved := false
	if withLyrics && ctx.Err() == nil {
		if lrc := loadDownloadLyrics(ctx, src, track.ID); lrc != "" {
			candidate := partPath + ".lrc.part"
			if err := stageDownloadExtra(candidate, func(f *os.File) error {
				_, err := f.WriteString(lrc)
				return err
			}); err != nil {
				// 可选歌词暂存失败仍尝试发布音频，同名检查会保护旧歌词。
				lyricsNotSaved = true
			} else {
				lrcPart = candidate
				defer os.Remove(lrcPart)
			}
		}
	}
	// 下载和暂存无需排他；候选名称检查及发布必须共用一把锁，避免不同格式抢到同一组名称。
	downloadPublishMu.Lock()
	defer downloadPublishMu.Unlock()
	publish := func(path string) error {
		at.mu.Lock()
		defer at.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := publishDownloadFiles(path, partPath, taggedPath, lrcPart); err != nil {
			return err
		}
		at.saved = true
		return nil
	}
	if numbered {
		*targetPath, err = publishNumberedDownload(ctx, *targetPath, keepExact, publish)
	} else if err = checkDownloadStemAvailable(*targetPath); err == nil {
		err = publish(*targetPath)
	}
	if err != nil {
		return false, errors.Join(errDownloadLocation, err)
	}
	// 封面跟在音频之后写，失败不影响这次下载；旧封面由 writeCoverFile 保留。
	if withCover {
		_, fromLocal := src.(*local.Source)
		saveDownloadCover(ctx, *targetPath, track.Album.ImageURL, fromLocal)
	}
	return lyricsNotSaved, nil
}

var linkDownloadLyrics = os.Link

// 音频无法落盘时不写歌词；歌词落盘失败时只撤销本次新建的音频链接。
func publishDownloadFiles(path, part, tagged, lrcPart string) error {
	audio := tagged
	// 标签副本无法发布时，仍用已完整下载的原件试一次。
	if tagged == "" || os.Link(tagged, path) != nil {
		audio = part
		if err := os.Link(part, path); err != nil {
			return downloadLinkError(err, path)
		}
	}
	// 音频链接成功后再查同名配对，外部程序不会遵守本应用的发布锁。
	err := checkDownloadCompanionPaths(path)
	if err == nil && lrcPart != "" {
		err = publishDownloadLyrics(path, lrcPart)
	}
	if err == nil {
		return nil
	}
	if cleanupErr := rollbackDownloadLink(audio, path); cleanupErr != nil {
		return fmt.Errorf("undoing audio publish after %v: %v", err, cleanupErr)
	}
	return err
}

func publishDownloadLyrics(path, part string) error {
	// 先保护暂存文件，最终硬链接从出现的第一刻就受同一个 Windows 句柄保护。
	release, err := guardDownloadLyrics(part)
	if err != nil {
		return err
	}
	defer release()
	lrcPath := downloadLRCPath(path)
	if err := linkDownloadLyrics(part, lrcPath); err != nil {
		return downloadLinkError(err, lrcPath)
	}
	if err := checkOtherDownloadFormats(path); err != nil {
		if cleanupErr := rollbackDownloadLink(part, lrcPath); cleanupErr != nil {
			return fmt.Errorf("undoing lyrics publish after %v: %v", err, cleanupErr)
		}
		return err
	}
	return nil
}

func rollbackDownloadLink(part, path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	owned, err := os.Lstat(part)
	if err != nil {
		return err
	}
	// 外部程序可能已替换音频路径，只撤销仍指向本次暂存文件的链接。
	if os.SameFile(info, owned) {
		return os.Remove(path)
	}
	return nil
}

func downloadLinkError(err error, path string) error {
	// Windows 对已占用的目录或被锁文件也可能返回拒绝访问。
	if errors.Is(err, os.ErrExist) || checkNewDownloadTarget(path) == errDownloadKept {
		return errDownloadKept
	}
	return err
}

// 先撤销当前结果中的等待项，再中止活动项，避免它释放队列时拉起下一首。
func (a *app) cancelAllDownloads() {
	defer a.groupDownloadChanges()()
	for i := len(a.downloads.pending) - 1; i >= 0; i-- {
		d := a.downloads.pending[i]
		if d.card.cancel != nil && a.matchesDownloadFilter(d) {
			d.card.cancel()
		}
	}
	if d := a.downloads.active; d != nil && d.card.cancel != nil && a.matchesDownloadFilter(d) {
		d.card.cancel()
	}
}

// retryFailedDownloads 仅重试当前处于失败/中断状态的下载记录。
func (a *app) retryFailedDownloads() {
	defer a.groupDownloadChanges()()
	snapshot := append([]*downloadTask(nil), a.downloads.tasks...)
	for _, d := range snapshot {
		if d.card.state == backgroundTaskFailed && d.card.retry != nil && a.matchesDownloadFilter(d) {
			d.card.retry()
		}
	}
}

// 来源身份或启用状态变化后，阻止旧尝试继续提交。
func (a *app) invalidateDownloads(source string) {
	if a.downloads.epochs == nil {
		a.downloads.epochs = make(map[string]uint64)
	}
	a.downloads.epochs[source]++
	// 先取消排队项，避免释放活动任务时启动同一失效来源的下一项。
	for i := len(a.downloads.pending) - 1; i >= 0; i-- {
		d := a.downloads.pending[i]
		if d.track.Source == source && d.card.cancel != nil {
			d.card.cancel()
		}
	}
	if d := a.downloads.active; d != nil && d.track.Source == source && d.card.cancel != nil {
		d.card.cancel()
	}
}

func (a *app) startNextDownload() {
	if a.downloads.active != nil || a.quitting {
		return
	}
	for len(a.downloads.pending) > 0 {
		d := a.downloads.pending[0]
		a.downloads.pending[0] = nil
		a.downloads.pending = a.downloads.pending[1:]
		card := d.card
		if !card.waiting {
			continue
		}
		card.waiting = false
		card.status = T("Downloading…")
		card.progress = nil
		deleteGeneration := card.generation
		lib, status, guide := a.downloadLibrary(d)
		if status != "" {
			card.failureAction = guide
			card.update(deleteGeneration, backgroundTaskFailed, status)
			a.saveDownloads()
			continue
		}
		src, track, quality := lib.src, d.track, d.quality
		withLyrics := a.settings.DownloadLyrics && lib.can("lyrics")
		withCover := !a.settings.DownloadCoverOff
		ctx, cancel := context.WithCancel(context.Background())
		attempt := &downloadAttempt{ctx: ctx, cancel: cancel}
		card.retryLabel = Tf("Retry download: %s", d.track.Name)
		card.cancelLabel = Tf("Cancel download: %s", d.track.Name)
		a.downloads.active = d
		a.downloads.attempt = attempt
		// 不同下载中心的任务编号可相同，系统时钟也可能返回同一值；用独立随机名再排他创建。
		tempPart := ".mygo-download-" + rand.Text() + "-extra.part"
		d.tempPart = tempPart
		a.saveDownloads()
		card.cancel = func() {
			if attempt.stop() {
				d.tempPart = ""
				a.downloads.active, a.downloads.attempt = nil, nil
				card.update(deleteGeneration, backgroundTaskCanceled, T("Canceled"))
				a.saveDownloads()
				a.startNextDownload()
			}
		}
		bump(a.tasksRev)
		targetPath, expectedType, targetDir, baseName := d.path, d.fileType, d.dir, d.targetBaseName()
		// 仅目录下载可避让；没有命名字段的旧记录仍保留原有固定路径语义。
		numbered := targetPath == "" && targetDir != "" && (d.customName != "" || d.baseName != "")
		go func() {
			defer cancel()
			song, err := a.pl.FindSongContext(ctx, src, track, quality)
			lyricsNotSaved := false
			var resolvedPath, resolvedType, resolvedPlaybackID, actualQuality string
			if err == nil {
				// 音质以音源实际返回为准，缺少标记时不能借用请求档位。
				resolvedType = song.Type
				if slices.Contains(music.Qualities, song.Quality) {
					actualQuality = song.Quality
				}
				resolvedPlaybackID = song.PlaybackID
				if targetPath != "" {
					resolvedPath = targetPath
				} else if targetDir != "" {
					resolvedPath = filepath.Join(targetDir, baseName+"."+song.Type)
				}
				if resolvedPath == "" {
					song.Close()
					err = errDownloadLocation
				} else {
					lyricsNotSaved, err = a.writeDownload(attempt, d, deleteGeneration, tempPart, &resolvedPath, expectedType, numbered, song, src, track, withLyrics, withCover)
				}
			}
			a.post(func() {
				// 已取消的旧尝试可能晚于新任务返回，不能释放新任务的执行槽。
				if a.downloads.attempt != attempt {
					return
				}
				a.downloads.active, a.downloads.attempt = nil, nil
				d.tempPart = ""
				if resolvedPath != "" && d.path == "" && (err == nil || !numbered) {
					d.path = resolvedPath
				}
				if resolvedType != "" && d.fileType == "" && (err == nil || !numbered) {
					d.fileType = resolvedType
				}
				if resolvedPlaybackID != "" && d.track.PlaybackID == "" {
					d.track.PlaybackID = resolvedPlaybackID
				}
				switch {
				case err == nil:
					d.lyricsNotSaved = lyricsNotSaved
					d.actualQuality = actualQuality
					// 单曲下载完成只由任务行说明，不再弹提示；整批结束时才有一次汇总。
					card.update(deleteGeneration, backgroundTaskSucceeded, downloadCompletedStatus(lyricsNotSaved))
				case ctx.Err() != nil && errors.Is(err, context.Canceled):
					card.update(deleteGeneration, backgroundTaskCanceled, T("Canceled"))
				default:
					status, guide := a.downloadFailureDetails(d, err)
					card.failureAction = guide
					card.update(deleteGeneration, backgroundTaskFailed, status)
				}
				a.saveDownloads()
				a.startNextDownload()
				if err == nil && (d.batchID == "" || a.downloads.tab == 1) {
					a.refreshDownloadedFiles()
				}
				if d.batchID != "" && !slices.ContainsFunc(a.downloads.pending, func(next *downloadTask) bool {
					return next.batchID == d.batchID
				}) && (a.downloads.active == nil || a.downloads.active.batchID != d.batchID) {
					// 最后一首失败也要登记前面成功的歌。
					saved, total := 0, 0
					for _, other := range a.downloads.tasks {
						if other.batchID == d.batchID {
							total++
							if other.card.state == backgroundTaskSucceeded {
								saved++
							}
						}
					}
					a.say(d.batchName + " · " + Tf("Saved %d / %d songs", saved, total))
					if a.downloads.tab != 1 && saved > 0 {
						a.refreshDownloadedFiles()
					}
				}
			})
		}()
		return
	}
}

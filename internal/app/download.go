package app

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// pickDownloadFolder 询问目标目录，测试可替换该函数以跳过原生对话框。
var pickDownloadFolder = func(a *app) string {
	dir := a.downloadFolder()
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:            a.win,
		Title:             T("Choose Download Folder"),
		DefaultPath:       dir,
		ButtonLabel:       T("Download"),
		Directory:         true,
		Multiple:          false,
		CreateDirectories: true,
	})
	if err != nil || len(paths) == 0 {
		return ""
	}
	return paths[0]
}

// trackSelectState 只绑定在当前浏览路由上，切页后自动退出，避免跨列表误操作。
type trackSelectState struct {
	active   bool
	route    route
	selected map[string]bool
}

func (a *app) trackSelectionKey(tr *music.Track) string {
	src := tr.Source
	if src == "" {
		if lib := a.trackLib(tr); lib != nil {
			src = lib.id
		}
	}
	return src + "\x00" + tr.ID
}

func (a *app) trackSelectActive() bool {
	return a.trackSelect.active && a.trackSelect.route == a.route
}

func (a *app) enterTrackSelect() {
	a.trackSelect = trackSelectState{
		active:   true,
		route:    a.route,
		selected: make(map[string]bool),
	}
	bump(a.pageRev)
}

func (a *app) exitTrackSelect() {
	if a.trackSelect.active {
		a.trackSelect = trackSelectState{}
		bump(a.pageRev)
	}
}

func (a *app) isTrackSelected(tr *music.Track) bool {
	if !a.trackSelectActive() || a.trackSelect.selected == nil {
		return false
	}
	return a.trackSelect.selected[a.trackSelectionKey(tr)]
}

func (a *app) toggleTrackSelected(tr *music.Track) {
	if !a.trackSelectActive() {
		a.enterTrackSelect()
	}
	key := a.trackSelectionKey(tr)
	if a.trackSelect.selected[key] {
		delete(a.trackSelect.selected, key)
	} else {
		a.trackSelect.selected[key] = true
	}
	bump(a.pageRev)
}

func (a *app) selectAllTracks(tracks []music.Track) {
	if !a.trackSelectActive() {
		a.enterTrackSelect()
	}
	for i := range tracks {
		a.trackSelect.selected[a.trackSelectionKey(&tracks[i])] = true
	}
	bump(a.pageRev)
}

func (a *app) clearTrackSelection() {
	if a.trackSelectActive() {
		a.trackSelect.selected = make(map[string]bool)
		bump(a.pageRev)
	}
}

// 按列表顺序收集并去重，复制清单和批量写入不能依赖 map 的遍历顺序。
func (a *app) selectedTracks(tracks []music.Track) []music.Track {
	if !a.trackSelectActive() {
		return nil
	}
	var out []music.Track
	seen := make(map[string]bool)
	for i := range tracks {
		tr := &tracks[i]
		key := a.trackSelectionKey(tr)
		if a.trackSelect.selected[key] && !seen[key] {
			seen[key] = true
			out = append(out, *tr)
		}
	}
	return out
}

func (a *app) selectedDownloadableTracks(tracks []music.Track) []music.Track {
	var out []music.Track
	for _, tr := range a.selectedTracks(tracks) {
		if a.canDownload(&tr) {
			out = append(out, tr)
		}
	}
	return out
}

func (a *app) countDownloadable(tracks []music.Track) int {
	n := 0
	for i := range tracks {
		if a.canDownload(&tracks[i]) {
			n++
		}
	}
	return n
}

// canDownload reports whether tr can be saved to a file of the listener's: a
// song its source streams for the app to play, rather than one already on disk
// or one that plays elsewhere.
func (a *app) canDownload(tr *music.Track) bool {
	lib := a.trackLib(tr)
	return lib != nil && lib.id != local.ID && lib.can("stream") &&
		lib.src.Info().Playback == music.PlaybackStream && !tr.Unavailable
}

type downloadPromptItem struct {
	track     music.Track
	lib       *library
	epoch     uint64
	accountID string
	position  int
	included  bool
	copies    []downloadCopy
}

// downloadPromptState 保存单曲或批量下载前确认弹窗的临时状态。
type downloadPromptState struct {
	open          *ui.Signal[bool]
	generation    uint64
	rev           *ui.Signal[int]
	batch         bool
	items         []downloadPromptItem
	tracks        []music.Track
	skipped       int
	existing      int
	checking      bool
	batchName     string
	folder        string
	fileName      string
	defaultName   string
	naming        string
	quality       string
	saveAsDefault bool
	dontAskAgain  bool
	errorText     string
}

func (a *app) collectDownloadPromptItems(tracks []music.Track) ([]downloadPromptItem, int) {
	var items []downloadPromptItem
	skipped := 0
	for i, tr := range tracks {
		lib := a.trackLib(&tr)
		if lib == nil || (tr.Source != "" && tr.Source != lib.id) || !a.canDownload(&tr) {
			skipped++
			continue
		}
		tr.Source = lib.id
		accountID := ""
		if lib.account != nil {
			accountID = lib.account.ID
		}
		items = append(items, downloadPromptItem{
			position:  i,
			included:  true,
			track:     tr,
			lib:       lib,
			epoch:     a.downloads.epochs[lib.id],
			accountID: accountID,
		})
	}
	return items, skipped
}

func (a *app) resolveAndEnsureDownloadDir(rawDir string, allowCreateDefault bool) (string, error) {
	rawDir = strings.TrimSpace(rawDir)
	if rawDir == "" {
		return "", errDownloadLocation
	}
	if allowCreateDefault && rawDir == defaultSystemDownloadDir() {
		if err := os.MkdirAll(rawDir, 0o755); err != nil {
			return "", err
		}
	}
	return downloadDir(rawDir)
}

func (a *app) openDownloadPrompt(items []downloadPromptItem, skipped int, batch bool) {
	naming := a.settings.DownloadName
	fileName := ""
	if !batch && len(items) == 1 {
		fileName = downloadBaseName(items[0].track.Name, items[0].track.ArtistNames(), naming)
	}
	open := ensureSignal(&a.downloadPrompt.open)
	a.downloadPrompt = downloadPromptState{
		open:         open,
		generation:   a.downloadPrompt.generation + 1,
		rev:          ui.NewSignal(0),
		dontAskAgain: !a.settings.PromptDownload,
		batch:        batch,
		items:        items,
		skipped:      skipped,
		batchName:    a.downloadBatchName(),
		folder:       a.downloadFolder(),
		fileName:     fileName,
		defaultName:  fileName,
		naming:       naming,
		quality:      a.downloadQualitySelection(),
	}
	open.Set(true)
	if batch {
		a.checkPromptExisting()
	}
}

func (a *app) browseDownloadPromptFolder() {
	if !ensureSignal(&a.downloadPrompt.open).Get() || a.quitting {
		return
	}
	gen := a.downloadPrompt.generation
	go func() {
		picked := pickDownloadFolder(a)
		if picked == "" {
			return
		}
		dir, err := downloadDir(picked)
		a.post(func() {
			if a.quitting || !ensureSignal(&a.downloadPrompt.open).Get() || a.downloadPrompt.generation != gen {
				return
			}
			if err != nil {
				a.downloadPrompt.errorText = T("Check the download location")
				bump(a.downloadPrompt.rev)
				return
			}
			a.downloadPrompt.folder = dir
			a.downloadPrompt.errorText = ""
			bump(a.downloadPrompt.rev)
		})
	}()
}

func (a *app) confirmDownloadPrompt() {
	if !ensureSignal(&a.downloadPrompt.open).Get() || a.quitting {
		return
	}
	p := a.downloadPrompt
	if p.checking {
		return
	}
	dir, err := a.resolveAndEnsureDownloadDir(p.folder, strings.TrimSpace(p.folder) == defaultSystemDownloadDir())
	if err != nil {
		a.downloadPrompt.errorText = T("Check the download location")
		bump(a.downloadPrompt.rev)
		return
	}
	// 仅接收受支持的音质档位（含空字符串表示跟随播放音质）。
	qualitySelection := ""
	for _, q := range downloadQualityLevels {
		if q.level == p.quality {
			qualitySelection = q.level
			break
		}
	}
	quality := a.resolveDownloadQuality(qualitySelection)
	if p.saveAsDefault || p.dontAskAgain == a.settings.PromptDownload {
		if p.saveAsDefault {
			a.settings.DownloadDirectory = dir
			a.settings.DownloadQuality = qualitySelection
		}
		a.settings.PromptDownload = !p.dontAskAgain
		a.changed()
	}
	customName := ""
	if !p.batch && p.fileName != p.defaultName {
		customName = customDownloadName(p.fileName)
	}
	ensureSignal(&a.downloadPrompt.open).Set(false)
	a.enqueuePromptItems(p.items, p.skipped, p.batch, dir, quality, p.naming, customName, p.batchName)
}

func (a *app) enqueuePromptItems(items []downloadPromptItem, skipped int, batch bool, dir, quality, naming, customName, batchName string) int {
	added := 0
	changed := false
	duplicate := false
	batchID := ""
	if batch {
		batchID = rand.Text()
		defer a.groupDownloadChanges()()
	}
	reused := 0
	total := skipped
	for _, item := range items {
		if item.included {
			total++
		}
	}
	for _, item := range items {
		if !item.included {
			continue
		}
		// 跨弹窗或目录选择期间账号或音源可能变化，逐项核对当时的代次再入队。
		if a.libOf(item.lib.id) != item.lib || a.downloads.epochs[item.lib.id] != item.epoch {
			changed = true
			continue
		}
		entry := offlineEntry{ID: batchID, Name: batchName, Position: item.position, Total: total}
		if saved := item.reusable(dir, quality); batch && saved != nil {
			saved.playlists = append(saved.playlists, entry)
			reused++
			continue
		}
		name := ""
		if !batch {
			name = customName
		}
		switch a.addDirDownload(item.track, item.lib, quality, dir, naming, name, item.accountID, entry) {
		case batchAddQueued:
			added++
		case batchAddDuplicate:
			duplicate = true
		}
	}
	switch {
	case reused > 0:
		a.exitTrackSelect()
		a.say(Tf("Queued %d · Reused %d · Unavailable %d", added, reused, skipped))
	case batch && added > 0 && skipped > 0:
		a.exitTrackSelect()
		a.say(Tf("Queued %d songs (%d skipped)", added, skipped))
	case batch && added > 0:
		a.exitTrackSelect()
		a.say(Tf("Queued %d songs for download", added))
	case changed && added == 0:
		a.say(T("Download source changed; choose Download again"))
	case duplicate && added == 0:
		a.say(T("Another download is using this file"))
	}
	return added
}

// download 按设置决定弹出确认框或直接按默认目录和音质开始单曲下载。
func (a *app) download(tr music.Track) {
	if a.quitting {
		return
	}
	items, _ := a.collectDownloadPromptItems([]music.Track{tr})
	if len(items) == 0 {
		a.say(T("Download source is unavailable"))
		return
	}
	if a.settings.PromptDownload {
		a.openDownloadPrompt(items, 0, false)
		return
	}
	dir, err := a.resolveAndEnsureDownloadDir(a.downloadFolder(), strings.TrimSpace(a.settings.DownloadDirectory) == "")
	if err != nil {
		a.say(T("Check the download location"))
		return
	}
	a.enqueuePromptItems(items, 0, false, dir, a.downloadQuality(), a.settings.DownloadName, "", "")
}

// 批量操作总是列出范围和复用数量，跳过确认仅适用于单曲。
func (a *app) downloadBatch(tracks []music.Track) {
	if a.quitting {
		return
	}
	items, skipped := a.collectDownloadPromptItems(tracks)
	if len(items) == 0 {
		a.say(T("No downloadable songs"))
		return
	}
	a.openDownloadPrompt(items, skipped, true)
	a.downloadPrompt.tracks = append([]music.Track(nil), tracks...)
}

// sanitizeDownloadBaseName 清洗用户或元数据提供的基础文件名，移除路径分隔符与非法字符。
func sanitizeDownloadBaseName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	// Most systems take 255 bytes, with room left for the extension.
	for len(name) > 200 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	// Windows drops a trailing dot or space, and a leading dot hides the file.
	name = strings.Trim(name, ". ")
	if name == "" {
		name = T("Song")
	}
	// Windows 设备名即使带扩展名也不可用，COM/LPT 还保留了上标数字。
	prefix, _, _ := strings.Cut(name, ".")
	switch strings.ToUpper(strings.TrimRight(prefix, " ")) {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "COM¹", "COM²", "COM³",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9", "LPT¹", "LPT²", "LPT³":
		name = "_" + name
	}
	if len(name) > 200 {
		name = strings.TrimRight(strings.ToValidUTF8(name[:200], ""), ". ")
	}
	return name
}

const (
	downloadNameTitleArtist = "title-artist"
	downloadNameTitleOnly   = "title"
)

func downloadBaseName(title, artist, naming string) string {
	title = strings.TrimSpace(title)
	artist = strings.TrimSpace(artist)
	switch {
	case artist == "" || naming == downloadNameTitleOnly:
		return sanitizeDownloadBaseName(title)
	case title == "":
		return sanitizeDownloadBaseName(artist)
	case naming == downloadNameTitleArtist:
		return sanitizeDownloadBaseName(title + " - " + artist)
	default:
		return sanitizeDownloadBaseName(artist + " - " + title)
	}
}

func customDownloadName(name string) string {
	name = strings.Trim(strings.TrimSpace(name), ". ")
	if name == "" {
		return ""
	}
	// 手填的常见音频后缀不是格式请求；最终扩展名由音源实际返回的格式决定。
	ext := filepath.Ext(name)
	if player.IsSongType(strings.ToLower(strings.TrimPrefix(ext, "."))) {
		name = strings.TrimSuffix(name, ext)
	}
	return sanitizeDownloadBaseName(name)
}

func songFileBaseName(tr *music.Track) string {
	return downloadBaseName(tr.Name, tr.ArtistNames(), "")
}

// songFileName names the file of a song of type ext as its credits read,
// "Artists - Title.ext", with what no file name may hold taken out.
func songFileName(tr *music.Track, ext string) string {
	return songFileBaseName(tr) + "." + ext
}

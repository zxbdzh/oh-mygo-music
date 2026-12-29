package app

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

type downloadGroup struct {
	id, name string
	tasks    []*downloadTask
}

func (a *app) downloadStatus() string {
	value := ""
	if d := a.downloads.active; d != nil {
		if d.card.progress != nil {
			value = fmt.Sprintf("%d%%", int(*d.card.progress*100))
		} else {
			value = T("Downloading…")
		}
	} else {
		for _, d := range a.downloads.tasks {
			if d.card.state == backgroundTaskFailed {
				value = T("Needs attention")
				break
			}
			if d.paused {
				value = T("Paused")
			}
		}
	}
	return value
}

// 更新进度而不卸载按钮，避免下载时悬停计时反复归零。
func (a *app) downloadIndicator() {
	value := ui.NewMemo(func() string { a.tasksRev.Get(); return a.downloadStatus() })
	ui.Show(func() bool { return value.Get() != "" }, func() {
		button := ui.ButtonBase().Label(func() string { return T("Downloads") + " · " + value.Get() }).OnClick(func() { a.open(route{page: pageDownloads}) }).
			Style(s.Height(26), s.Align(s.Center), s.Gap(6), s.Radius(6), s.PaddingX(8), s.Hover(s.Background(a.pal.hover))).Children(func() {
			ui.Text(T("Downloads")).Style(s.FontSize(12), s.TextColor(a.pal.muted), s.SingleLine(true))
			ui.Spacer()
			ui.Text(value.Get).Style(s.FontSize(12), s.TextColor(a.pal.accent), s.MinWidth(0), s.Shrink(1), s.SingleLine(true)).TooltipTruncated()
		})
		a.downloadHint(button)
	})
}

func (a *app) downloadBatchName() string {
	if a.route.page == pagePlaylist {
		if lib := a.libOf(a.route.src); lib != nil && lib.playlists[a.route.id] != nil {
			return lib.playlists[a.route.id].Name
		}
	}
	return T("Batch Download")
}

// 同一事件内的队列修改在退出时一次性落盘，包括同步失败或全部复用的批次。
func (a *app) groupDownloadChanges() func() {
	previous := a.downloads.grouping
	a.downloads.grouping = true
	return func() {
		a.downloads.grouping = previous
		a.saveDownloads()
	}
}

func (a *app) pauseDownloads(tasks []*downloadTask) {
	defer a.groupDownloadChanges()()
	// 先暂停所有等待项，否则取消活动项会立即启动下一首。
	for _, d := range tasks {
		if d != a.downloads.active && d.card.state == backgroundTaskRunning && d.card.cancel != nil {
			d.card.cancel()
			d.paused, d.card.status = true, T("Paused")
		}
	}
	for _, d := range tasks {
		if d == a.downloads.active && d.card.cancel != nil {
			d.card.cancel()
			if d.card.state == backgroundTaskCanceled {
				d.paused, d.card.status = true, T("Paused")
			}
		}
	}
	bump(a.tasksRev)
}

func (a *app) resumeDownloads(tasks []*downloadTask) {
	defer a.groupDownloadChanges()()
	for _, d := range tasks {
		if d.paused {
			a.enqueueDownload(d)
		}
	}
	bump(a.tasksRev)
}

func (a *app) clearDownloadFilter() {
	defer a.groupDownloadChanges()()
	for _, d := range append([]*downloadTask(nil), a.downloads.tasks...) {
		if (a.downloads.filter == 3 || a.downloads.filter == 4) && a.matchesDownloadFilter(d) {
			a.removeBackgroundTask(d.card)
		}
	}
}

func (a *app) matchesDownloadFilter(d *downloadTask) bool {
	// 列表、分组和批量命令使用同一个条件，包括同一批次中被关键词隐藏的歌曲。
	if d.card.removed {
		return false
	}
	if q := a.downloads.taskQuery; q != "" && !playlistMatch(q, d.track.Name+" "+d.artists+" "+d.track.Album.Name+" "+d.batchName+" "+a.downloadSourceName(d.track.Source)) {
		return false
	}
	switch a.downloads.filter {
	case 1:
		return d.card.state == backgroundTaskRunning || d.paused
	case 2:
		return d.card.state == backgroundTaskFailed
	case 3:
		return d.card.state == backgroundTaskSucceeded
	case 4:
		return d.card.state == backgroundTaskCanceled && !d.paused
	default:
		return true
	}
}

func (a *app) visibleDownloads() []*downloadTask {
	var tasks []*downloadTask
	for _, d := range a.downloads.tasks {
		if a.matchesDownloadFilter(d) {
			tasks = append(tasks, d)
		}
	}
	return tasks
}

func downloadGroups(tasks []*downloadTask) []downloadGroup {
	var groups []downloadGroup
	positions := map[string]int{}
	for i := len(tasks) - 1; i >= 0; i-- {
		d := tasks[i]
		id, name := d.batchID, d.batchName
		if id == "" {
			id, name = fmt.Sprintf("single-%d", d.card.id), d.track.Name
		}
		at, ok := positions[id]
		if !ok {
			at = len(groups)
			positions[id] = at
			groups = append(groups, downloadGroup{id: id, name: name})
		}
		groups[at].tasks = append(groups[at].tasks, d)
	}
	for _, group := range groups {
		slices.Reverse(group.tasks)
	}
	return groups
}

func (a *app) downloadGroupCard(g downloadGroup, p palette) {
	if len(g.tasks) == 1 && g.tasks[0].batchID == "" {
		a.downloadDetailCard(g.tasks[0], p)
		return
	}
	if a.downloads.expanded == nil {
		a.downloads.expanded = make(map[string]bool)
	}
	open := a.downloads.expanded[g.id]
	var done, running, paused int
	var progress float64
	for _, d := range g.tasks {
		if d.card.state == backgroundTaskSucceeded {
			done++
			progress++
		}
		if d.card.state == backgroundTaskRunning {
			running++
			if d.card.progress != nil {
				progress += *d.card.progress
			}
		}
		if d.paused {
			paused++
		}
	}
	ui.Column().Key(g.id).Style(s.Padding(12, 0), s.Gap(8), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.hairline)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			label := Tf("Expand %s", g.name)
			if open {
				label = Tf("Collapse %s", g.name)
			}
			icon := iconForward
			if open {
				icon = iconDown
			}
			iconButton(icon, 16, p.muted, label).Key("expand").OnClick(func() { a.downloads.expanded[g.id] = !open; bump(a.tasksRev) })
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(g.name).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(p.text), s.SingleLine(true))
				ui.Text(Tf("Saved %d / %d songs", done, len(g.tasks))).Style(s.FontSize(12), s.TextColor(p.muted))
			})
			ui.ProgressBar(progress / float64(len(g.tasks))).Style(s.Width(110)).Label(fmt.Sprintf("%d%%", int(progress/float64(len(g.tasks))*100)))
			if running > 0 {
				actionButton(T("Pause transfer")).Label(Tf("Pause batch: %s", g.name)).OnClick(func() { a.pauseDownloads(g.tasks) })
			} else if paused > 0 {
				actionButton(T("Resume transfer")).Label(Tf("Resume batch: %s", g.name)).OnClick(func() { a.resumeDownloads(g.tasks) })
			}
		})
		if open {
			ui.Column().Style(s.Padding(8), s.Gap(6), s.Radius(8), s.Background(p.sidebar)).Children(func() {
				for _, d := range g.tasks {
					a.downloadDetailCard(d, p)
				}
			})
		}
	})
}

// 只在进入页面时选择页签，后台完成不能打断正在看的列表。
func (a *app) enterDownloads() {
	a.downloads.tab, a.downloads.filter = 0, 0
	a.downloads.taskQuery = ""
	saved := len(a.downloads.archived) > 0
	for _, d := range a.downloads.tasks {
		if d.card.state == backgroundTaskRunning || d.card.state == backgroundTaskFailed || d.paused {
			return
		}
		saved = saved || d.card.state == backgroundTaskSucceeded
	}
	if saved {
		a.downloads.tab = 1
		a.refreshDownloadedFiles()
	}
}

// 后台读文件，只向工作协程传路径快照，合并读取期间到达的完成通知。
func (a *app) refreshDownloadedFiles() {
	dc, src := &a.downloads, a.local
	if src == nil || a.quitting {
		a.endRefresh("downloads")
		return
	}
	if dc.localLoading {
		dc.localDirty = true
		return
	}
	var paths []string
	for _, d := range slices.Concat(dc.archived, dc.tasks) {
		if d.card.state == backgroundTaskSucceeded && d.path != "" {
			paths = append(paths, d.path)
		}
	}
	dc.localLoading = true
	go func() {
		files, err := src.RegisterDownloads(paths)
		a.post(func() {
			dc.localLoading = false
			a.endRefresh("downloads")
			if a.quitting || a.local != src {
				return
			}
			dc.localFiles = files
			if err != nil {
				a.say(T("Couldn't save local library"))
			}
			bump(a.tasksRev)
			if dc.localDirty {
				dc.localDirty = false
				a.refreshDownloadedFiles()
			}
		})
	}()
}

func (a *app) downloadedPage() {
	p := a.pal
	query := ui.NewSignal(a.downloads.query)
	sources := []string{""}
	labels := []string{T("All Sources")}
	all := slices.Concat(a.downloads.archived, a.downloads.tasks)
	ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Margin(14, 0, 10, 0)).Children(func() {
		a.browseTabs(&a.downloads.groupBy, func(i int) {
			a.downloads.groupBy = i
			bump(a.tasksRev)
		}, T("Songs"), T("By playlist"), T("Record shelf"), T("Coverflow")).Key("downloaded-group")
		ui.Spacer()
		iconButtonWith(func() { refreshIcon(16, a.refreshing("downloads")) }, 16, p.muted, T("Refresh")).Disabled(a.refreshing("downloads")).OnClick(func() {
			if a.beginRefresh("downloads") {
				a.refreshDownloadedFiles()
			}
		})
	})
	if a.downloads.groupBy == 1 {
		a.offlinePlaylists(all)
		return
	}
	missing := 0
	for _, d := range all {
		if d.card.state != backgroundTaskSucceeded {
			continue
		}
		if _, ok := a.downloads.localFiles[d.path]; !ok {
			missing++
			continue
		}
		if !slices.Contains(sources, d.track.Source) {
			sources = append(sources, d.track.Source)
			labels = append(labels, a.downloadSourceName(d.track.Source))
		}
	}
	if a.downloads.origin >= len(sources) {
		a.downloads.origin = 0
	}
	ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Margin(2, 0, 12, 0)).Children(func() {
		a.filterField(p, 32).Style(s.Grow(1)).Children(func() {
			filterInput(p, query, T("Search downloaded songs"), func() { a.downloads.query = query.Peek() }, nil).Key("downloaded-search")
		})
		choice("downloaded-source", T("Source"), labels, a.downloads.origin, func(i int) { a.downloads.origin = i; bump(a.tasksRev) })
	})
	if missing > 0 && !a.downloads.localLoading {
		ui.Text(Tf("%d files unavailable", missing)).Style(s.TextColor(p.muted), s.FontSize(12))
	}
	ui.Dynamic(func() {
		text := strings.ToLower(strings.TrimSpace(query.Get()))
		var tracks []music.Track
		var tasks []*downloadTask
		for i := len(all) - 1; i >= 0; i-- {
			d := all[i]
			tr, ok := a.downloads.localFiles[d.path]
			if !ok || d.card.state != backgroundTaskSucceeded || (a.downloads.origin > 0 && d.track.Source != sources[a.downloads.origin]) || !strings.Contains(strings.ToLower(d.track.Name+" "+d.artists+" "+d.track.Album.Name+" "+a.downloadSourceName(d.track.Source)), text) {
				continue
			}
			tracks = append(tracks, tr)
			tasks = append(tasks, d)
		}
		if len(tasks) == 0 {
			switch {
			case a.downloads.localLoading:
				a.empty(T("Loading…"))
			case len(all) == 0:
				// 一首都还没下载：说清是还没有下载，并给出找歌的入口。
				a.empty(T("No download tasks"), a.emptySearch("downloaded-empty-search"))
			default:
				a.empty(T("No matching songs"))
			}
			return
		}
		if a.downloads.groupBy >= 2 {
			a.trackRecords(&a.downloads.records, T("Downloaded"), tracks, a.downloads.groupBy-1)
			return
		}
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Margin(2, 0, 6, 0)).Children(func() {
			a.playAction(T("Play downloaded songs")).OnClick(func() { a.playQueueFrom(T("Downloaded"), tracks, 0) })
			pillButton(iconShuffle, T("Shuffle"), s.Transparent, p.muted).Style(s.Padding(0, 10)).OnClick(func() {
				a.playSource = &playSource{title: T("Downloaded"), r: a.route}
				a.pl.PlayShuffled(tracks)
			})
		})
		a.offlineRows(T("Downloaded"), tasks, tracks)
	})
}

func (a *app) offlineRows(title string, tasks []*downloadTask, tracks []music.Track) {
	p := a.pal
	for i, d := range tasks {
		tr := tracks[i]
		border := float32(1)
		if i == len(tasks)-1 {
			border = 0
		}
		ui.Row().Key(fmt.Sprintf("downloaded-%d-%d", d.card.id, i)).Style(s.Gap(12), s.Align(s.Center), s.Padding(8, 2), s.BorderColor(p.hairline), s.BorderWidth(0, 0, border, 0)).Children(func() {
			ui.ButtonBase().Label(Tf("Play %s", d.track.Name)).Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Justify(s.Start), s.Gap(10), s.Hover(s.Background(p.hover))).OnClick(func() {
				a.playQueueFrom(title, tracks, i)
			}).Children(func() {
				a.cover(tr.Album.ImageURL, 96, 36, 6).Style(s.NoShrink(true))
				ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Gap(2)).Children(func() {
					ui.Text(d.track.Name).Style(s.SingleLine(true), s.TextColor(p.text), s.FontSize(14), s.FontWeight(600))
					ui.Text(d.artists).Style(s.SingleLine(true), s.TextColor(p.muted), s.FontSize(12))
				})
				ui.Text(a.downloadSourceName(d.track.Source)).Style(s.SingleLine(true), s.TextColor(p.muted), s.FontSize(12))
				ui.Text(a.qualityDisplayName(d.actualQuality)+" · "+strings.ToUpper(d.fileType)).Style(s.Width(146), s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
			})
			iconButton(iconFolder, 16, p.muted, Tf("Show in Folder: %s", d.track.Name)).OnClick(d.card.actions[0].run)
		})
	}
}

// 同一首歌可被多张歌单复用。按下载时的位置排序，不能按下载完成或清理历史的时间排序。
func (a *app) offlinePlaylists(all []*downloadTask) {
	type member struct {
		entry offlineEntry
		task  *downloadTask
	}
	byID := make(map[string][]member)
	var ids []string
	for _, d := range all {
		if d.card.state != backgroundTaskSucceeded {
			continue
		}
		for _, entry := range d.playlists {
			if len(byID[entry.ID]) == 0 {
				ids = append(ids, entry.ID)
			}
			byID[entry.ID] = append(byID[entry.ID], member{entry, d})
		}
	}
	if len(ids) == 0 {
		a.empty(T("No offline playlists"))
		return
	}
	p := a.pal
	for _, id := range slices.Backward(ids) {
		members := byID[id]
		slices.SortFunc(members, func(x, y member) int { return cmp.Compare(x.entry.Position, y.entry.Position) })
		list := members[0].entry
		var tracks []music.Track
		var tasks []*downloadTask
		for _, m := range members {
			if tr, ok := a.downloads.localFiles[m.task.path]; ok {
				tracks = append(tracks, tr)
				tasks = append(tasks, m.task)
			}
		}
		key := "offline-" + id
		open := a.downloads.expanded[key]
		ui.Column().Key(key).Style(s.Gap(6), s.Padding(10, 0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.hairline)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				label := Tf("Expand %s", list.Name)
				if open {
					label = Tf("Collapse %s", list.Name)
				}
				iconButton(iconDown, 16, p.muted, label).OnClick(func() {
					if a.downloads.expanded == nil {
						a.downloads.expanded = make(map[string]bool)
					}
					a.downloads.expanded[key] = !open
					bump(a.tasksRev)
				})
				ui.Text(list.Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontWeight(600), s.FontSize(14), s.TextColor(p.text))
				ui.Text(Tf("%d / %d songs available", len(tracks), list.Total)).Style(s.TextColor(p.muted), s.FontSize(12))
				iconButton(iconPlay, 18, p.accent, Tf("Play %s", list.Name)).Disabled(len(tracks) == 0).OnClick(func() {
					a.playQueueFrom(list.Name, tracks, 0)
				})
			})
			if open {
				a.offlineRows(list.Name, tasks, tracks)
			}
		})
	}
}

type downloadCopy struct {
	path, quality string
	task          *downloadTask
}

func (item downloadPromptItem) reusable(dir, quality string) *downloadTask {
	want := slices.Index(music.Qualities, quality)
	for _, copy := range item.copies {
		if want >= 0 && slices.Index(music.Qualities, copy.quality) >= want && sameDownloadBaseName(filepath.Dir(copy.path), filepath.Clean(dir)) {
			return copy.task
		}
	}
	return nil
}

// 只按音源、歌曲和录音标识匹配。旧历史没有实际音质时仍另存，不能把请求档位当成结果。
func (a *app) checkPromptExisting() {
	p := &a.downloadPrompt
	type key struct{ source, track, recording, account string }
	candidates := make(map[key][]downloadCopy)
	for _, d := range slices.Concat(a.downloads.archived, a.downloads.tasks) {
		if d.card.state == backgroundTaskSucceeded && d.path != "" {
			k := key{d.track.Source, d.track.ID, d.track.PlaybackID, d.accountID}
			candidates[k] = append(candidates[k], downloadCopy{d.path, d.actualQuality, d})
		}
	}
	checks := make(map[int][]downloadCopy)
	for i, item := range p.items {
		k := key{item.track.Source, item.track.ID, item.track.PlaybackID, item.accountID}
		if copies := candidates[k]; len(copies) > 0 {
			checks[i] = copies
		}
	}
	if len(checks) == 0 {
		return
	}
	p.checking = true
	generation, folder := p.generation, p.folder
	go func() {
		// 入队时会解析真实目录。历史路径可能含系统短名或符号链接，每个目录只在后台解析一次。
		dirs := make(map[string]string)
		resolve := func(dir string) string {
			if real, ok := dirs[dir]; ok {
				return real
			}
			real, err := downloadDir(dir)
			if err != nil {
				real = dir
			}
			dirs[dir] = real
			return real
		}
		target := resolve(folder)
		for i, copies := range checks {
			var valid []downloadCopy
			for _, c := range copies {
				info, err := os.Lstat(c.path)
				if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
					c.path = filepath.Join(resolve(filepath.Dir(c.path)), filepath.Base(c.path))
					valid = append(valid, c)
				}
			}
			checks[i] = valid
		}
		a.post(func() {
			if p.generation != generation || !ensureSignal(&p.open).Get() {
				return
			}
			p.checking = false
			// 浏览目录也可先返回，不能用检查开始时的旧选择覆盖它。
			if p.folder == folder {
				p.folder = target
			}
			for i, copies := range checks {
				if len(copies) > 0 {
					p.items[i].copies = copies
					p.existing++
				}
			}
			bump(p.rev)
		})
	}()
}

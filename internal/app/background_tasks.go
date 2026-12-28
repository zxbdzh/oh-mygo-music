package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type backgroundTaskState uint8

const (
	backgroundTaskRunning backgroundTaskState = iota
	backgroundTaskSucceeded
	backgroundTaskFailed
	backgroundTaskCanceled
)

type backgroundTaskKind uint8

const (
	backgroundTaskOther backgroundTaskKind = iota
	backgroundTaskDownload
	backgroundTaskShare
	backgroundTaskAI
)

type backgroundTaskStep struct {
	label     string
	detail    string
	state     backgroundTaskState
	startedAt time.Time
	elapsed   time.Duration
}

type backgroundTask struct {
	rev              *ui.Signal[int]
	id               uint64
	key              string
	title            string
	summary          string
	status           string
	state            backgroundTaskState
	kind             backgroundTaskKind
	shareSteps       []backgroundTaskStep
	shareDetailsOpen bool
	shareVideoID     string
	scanAction       *backgroundTaskAction
	scanValid        func() bool
	hidden           bool
	progress         *float64
	waiting          bool // 排队仍可取消，但尚未占用传输资源。
	cancelLabel      string
	generation       uint64
	removed          bool
	open             func()
	cancel           func()
	retry            func()
	retryLabel       string // 为同屏多个重试按钮提供稳定的无头测试和辅助技术名称。
	upload           *videoUpload
	failureAction    *backgroundTaskAction
	actions          []backgroundTaskAction
}

type backgroundTaskAction struct {
	label    string
	icon     *ui.SVG
	run      func()
	disabled func() bool
	// accent 把这个操作画成实心强调色按钮，和别处同一功能的按钮一个样子。
	accent bool
}

// 任务数据只在主线程更新，工作协程通过 app.post 发布，组件不持有业务草稿或 UI Context。
func (a *app) newBackgroundTask(title, summary string) *backgroundTask {
	// 用户主动发起的分享等操作可以展开任务面板，手动收起后不再抢回视线。
	if !a.backgroundTasksPinned {
		a.backgroundTasksOpen = true
	}
	return a.addBackgroundTask(title, summary)
}

// newQuietBackgroundTask 加入任务但不展开面板，AI 建议在后台安静进行。
func (a *app) newQuietBackgroundTask(title, summary string) *backgroundTask {
	return a.addBackgroundTask(title, summary)
}

func (a *app) addBackgroundTask(title, summary string) *backgroundTask {
	a.nextBackgroundTask++
	defer bump(a.tasksRev)
	task := &backgroundTask{
		rev:        a.tasksRev,
		id:         a.nextBackgroundTask,
		title:      title,
		summary:    summary,
		state:      backgroundTaskRunning,
		generation: 1,
	}
	a.backgroundTasks = append([]*backgroundTask{task}, a.backgroundTasks...)
	return task
}

func (task *backgroundTask) update(generation uint64, state backgroundTaskState, status string) bool {
	if task.removed || task.generation != generation || task.state != backgroundTaskRunning {
		return false
	}
	defer bump(task.rev)
	task.state, task.status = state, status
	if state != backgroundTaskRunning {
		task.cancel = nil
		task.progress = nil
		if task.kind == backgroundTaskShare && len(task.shareSteps) > 0 {
			step := &task.shareSteps[len(task.shareSteps)-1]
			step.elapsed = max(step.elapsed, time.Since(step.startedAt).Truncate(time.Second))
			step.state = state
		}
	}
	if state == backgroundTaskSucceeded || state == backgroundTaskCanceled {
		task.failureAction = nil
	}
	return true
}

func (task *backgroundTask) updateShareStep(generation uint64, label, detail string) bool {
	if task.removed || task.generation != generation || task.state != backgroundTaskRunning || task.kind != backgroundTaskShare {
		return false
	}
	now := time.Now()
	if len(task.shareSteps) > 0 {
		current := &task.shareSteps[len(task.shareSteps)-1]
		current.elapsed = max(current.elapsed, now.Sub(current.startedAt).Truncate(time.Second))
		// 同一阶段的字节进度只更新一行，不重置计时。
		if current.label == label {
			current.detail = detail
			bump(task.rev)
			return true
		}
		current.state = backgroundTaskSucceeded
	}
	// 首次上传和回退上传之后都不能把客户端的 100% 带到服务端处理阶段。
	task.progress = shareIndeterminateProgress()
	task.status = label
	task.shareSteps = append(task.shareSteps, backgroundTaskStep{
		label: label, detail: detail, state: backgroundTaskRunning, startedAt: now,
	})
	bump(task.rev)
	return true
}

func (task *backgroundTask) updateShareStepElapsed(generation uint64, now time.Time) bool {
	if task.removed || task.generation != generation || task.state != backgroundTaskRunning || len(task.shareSteps) == 0 {
		return false
	}
	step := &task.shareSteps[len(task.shareSteps)-1]
	elapsed := now.Sub(step.startedAt).Truncate(time.Second)
	if elapsed <= step.elapsed {
		return false
	}
	step.elapsed = elapsed
	if task.shareDetailsOpen && !task.hidden {
		bump(task.rev)
	}
	return true
}

func (a *app) hideBackgroundTask(task *backgroundTask) {
	if task == nil {
		return
	}
	defer bump(a.tasksRev)
	task.hidden = true
	a.backgroundTasksOpen = false
}

func (a *app) removeBackgroundTask(task *backgroundTask) {
	for index, candidate := range a.backgroundTasks {
		if candidate != task {
			continue
		}
		if task.state == backgroundTaskRunning {
			return
		}
		defer bump(a.tasksRev)
		task.removed = true
		if task.kind == backgroundTaskShare {
			a.parkedShares = slices.DeleteFunc(a.parkedShares, func(d *shareDraft) bool { return d.backgroundTask == task })
		}
		copy(a.backgroundTasks[index:], a.backgroundTasks[index+1:])
		a.backgroundTasks[len(a.backgroundTasks)-1] = nil
		a.backgroundTasks = a.backgroundTasks[:len(a.backgroundTasks)-1]
		break
	}
	for index, d := range a.downloads.tasks {
		if d.card == task {
			// 清除完成记录只收起任务，保留「已下载」的歌曲和磁盘文件。
			if task.state == backgroundTaskSucceeded && d.path != "" {
				a.downloads.archived = append(a.downloads.archived, d)
			}
			copy(a.downloads.tasks[index:], a.downloads.tasks[index+1:])
			a.downloads.tasks[len(a.downloads.tasks)-1] = nil
			a.downloads.tasks = a.downloads.tasks[:len(a.downloads.tasks)-1]
			break
		}
	}
	a.saveDownloads()
	if task.upload != nil {
		a.saveUploads()
	}
	if len(a.backgroundTasks) == 0 {
		a.backgroundTasksOpen = false
	}
}

func (a *app) stopBackgroundTasks() {
	// 先保留运行中的快照；取消后的迟到回调不得把退出记录清成空列表。
	a.saveDownloads()
	a.downloads.history = false
	// 退出后不再启动下一项，磁盘保留最后一次提交前的记录。
	a.uploadQueue = nil
	a.stageVideoQueue, a.stageVideoDownload = nil, nil
	a.downloads.pending = nil
	for _, task := range a.backgroundTasks {
		task.removed = true
		if task.cancel != nil {
			task.cancel()
		}
	}
	a.backgroundTasks = nil
	a.backgroundTasksOpen = false
}

// 任务按状态分组：出错的最先看到，其次进行中、已完成、已取消。
var backgroundTaskGroupOrder = [...]backgroundTaskState{
	backgroundTaskFailed,
	backgroundTaskRunning,
	backgroundTaskSucceeded,
	backgroundTaskCanceled,
}

type backgroundTaskGroup struct {
	state backgroundTaskState
	tasks []*backgroundTask
}

// 快捷制卡在播放页原位领取。切歌、退出播放页或隐藏制卡入口后，仍能从任务列表找回。
func (a *app) showBackgroundTask(task *backgroundTask) bool {
	// 自动检查成功后静默收起，不能让完成胶囊常驻遮住列表。
	if task.scanValid != nil && (task.state == backgroundTaskSucceeded || !task.scanValid()) {
		return false
	}
	if task.kind == backgroundTaskDownload {
		return false
	}
	d := a.quickShare
	if d == nil || d.backgroundTask != task || !a.nowPlaying.Get() || !regularPlayingPane(a.npPane.Get()) {
		return true
	}
	tr := a.ps.track.Get()
	return tr == nil || !sameTrack(&d.track, tr) || d.track.PlaybackID != tr.PlaybackID || tr.Unavailable || a.inAudiobook()
}

func (a *app) backgroundTaskGroups() []backgroundTaskGroup {
	groups := make([]backgroundTaskGroup, 0, len(backgroundTaskGroupOrder))
	for _, state := range backgroundTaskGroupOrder {
		var tasks []*backgroundTask
		for _, task := range a.backgroundTasks {
			if a.showBackgroundTask(task) && task.state == state {
				tasks = append(tasks, task)
			}
		}
		if len(tasks) > 0 {
			groups = append(groups, backgroundTaskGroup{state: state, tasks: tasks})
		}
	}
	return groups
}

func backgroundTaskStateLabel(state backgroundTaskState) string {
	switch state {
	case backgroundTaskFailed:
		return T("Failed")
	case backgroundTaskRunning:
		return T("In progress")
	case backgroundTaskSucceeded:
		return T("Completed")
	default:
		return T("Canceled")
	}
}

func (a *app) backgroundTaskCounts() (counts [4]int, total int) {
	for _, task := range a.backgroundTasks {
		if !a.showBackgroundTask(task) {
			continue
		}
		counts[task.state]++
		total++
	}
	return counts, total
}

// backgroundTaskCountSummary 是收起胶囊第二行：只列出现的状态，避免四个零。
func backgroundTaskCountSummary(counts [4]int) string {
	parts := make([]string, 0, 4)
	if counts[backgroundTaskFailed] > 0 {
		parts = append(parts, Tf("%d failed", counts[backgroundTaskFailed]))
	}
	if counts[backgroundTaskRunning] > 0 {
		parts = append(parts, Tf("%d in progress", counts[backgroundTaskRunning]))
	}
	if counts[backgroundTaskSucceeded] > 0 {
		parts = append(parts, Tf("%d completed", counts[backgroundTaskSucceeded]))
	}
	if counts[backgroundTaskCanceled] > 0 {
		parts = append(parts, Tf("%d canceled", counts[backgroundTaskCanceled]))
	}
	return strings.Join(parts, " · ")
}

// 优先显示实际运行中的任务，避免后入队的卡片遮住当前平台的进度。
func (a *app) backgroundTaskRep() *backgroundTask {
	for _, state := range backgroundTaskGroupOrder {
		var waiting *backgroundTask
		for _, task := range a.backgroundTasks {
			if !a.showBackgroundTask(task) {
				continue
			}
			if task.state != state {
				continue
			}
			if !task.waiting {
				return task
			}
			waiting = task
		}
		if waiting != nil {
			return waiting
		}
	}
	return nil
}

func (a *app) toggleBackgroundTasks() {
	a.backgroundTasksOpen = !a.backgroundTasksOpen
	a.backgroundTasksPinned = !a.backgroundTasksOpen
	bump(a.tasksRev)
}

func (a *app) backgroundTasksLayer() {
	ui.Dynamic(func() {
		a.pageRev.Get()
		// 视频工作区自己承载任务，打开播放页后再切回全局浮窗。
		if !a.nowPlaying.Get() && (a.route.page == pageVideoPublish || a.route.page == pageVideoEditor) && a.findVideoWork(a.route.id) != nil {
			return
		}
		a.backgroundTasksView(false)
	})
}

func (a *app) backgroundTasksView(inPreview bool) {
	a.tasksRev.Get()
	if inPreview && (!a.backgroundTasksOpen || a.nowPlaying.Get()) {
		return
	}
	// 下载由侧栏和下载页承载，混合任务时也不能把它算进浮窗或随其他任务清掉。
	counts, total := a.backgroundTaskCounts()
	if total <= 0 {
		return
	}
	if a.taskScroll == nil {
		a.taskScroll = ui.NewScrollState()
	}
	sz := ui.Current().Size().Get()
	panelWidth := min(float32(360), max(1, sz.Width-32))
	// 没有底栏可让（舞台不画播控）时贴底，否则悬在半空。
	bottom := float32(18)
	if a.usesPlayerBar() {
		bottom = playerBarHeight + 18
		if a.nowPlaying.Get() {
			// 播放页的浮动控制栏含内外留白，需要比普通页面多留出垂直空间。
			bottom += 36
		}
	}
	available := max(float32(44), sz.Height-bottom-topBar()-14)
	// 播放页的制卡入口在右下方，任务浮层让开它，完成时仍能在原位复制。
	edge := s.Right(18)
	if a.nowPlaying.Get() && regularPlayingPane(a.npPane.Get()) && a.npDrawer.Get() == 0 && playingCoverVisible(sz.Width, sz.Height-playerBarHeight) {
		edge = s.Left(18)
	}
	label := fmt.Sprintf("%s (%d)", T("Background Tasks"), total)
	if !a.backgroundTasksOpen {
		panelWidth = min(panelWidth, 288)
		panelHeight := min(float32(60), available)
		pressGlass(ui.ButtonBase(), 20).Key("background-task-toggle").Style(s.Position(s.Absolute), edge, s.Bottom(bottom), s.Width(panelWidth), s.Height(panelHeight), s.Padding(9, 14), s.Direction(s.Vertical), s.Justify(s.Center), s.Gap(4), s.Align(s.Stretch), s.Radius(20), s.Background(a.pal.sidebar), s.BorderWidth(1), s.BorderColor(a.pal.hairline)).Label(label).
			OnClick(a.toggleBackgroundTasks).Children(func() {
			a.backgroundTaskCollapsedPill(counts, total)
		})
		return
	}

	groups := a.backgroundTaskGroups()
	contentHeight := float32(0)
	for _, group := range groups {
		contentHeight += 20
		for _, task := range group.tasks {
			contentHeight += 76
			if task.kind == backgroundTaskShare && task.state == backgroundTaskSucceeded {
				contentHeight += 30
			}
			if task.upload != nil {
				contentHeight += float32(8 + len(task.upload.results)*28)
			}
			// 只有确定进度的运行任务多一条进度条，估算高度要把它算进去，否则会被滚动区裁掉。
			if task.progress != nil && task.state == backgroundTaskRunning && *task.progress >= 0 {
				contentHeight += 10
			}
			if task.kind == backgroundTaskShare && len(task.shareSteps) > 0 {
				contentHeight += 24
				if task.shareDetailsOpen {
					contentHeight += float32(23 * len(task.shareSteps))
				}
			}
		}
	}
	// 没有可清理的记录或下载入口时，任务列表用满底部空间。
	terminal := counts[backgroundTaskSucceeded] + counts[backgroundTaskCanceled]
	showFooter := terminal > 0
	fixedHeight := float32(0)
	if !inPreview {
		fixedHeight += 47 // 标题和分隔线
	}
	if showFooter {
		fixedHeight += 41
	}
	panel := ui.Column().Key("background-tasks").Style(s.Position(s.Absolute), s.Align(s.Stretch), s.Radius(16), s.Background(a.pal.sidebar), s.BorderWidth(1), s.BorderColor(a.pal.hairline), s.Overflow(s.Clip))
	a.glassPanel(panel)
	if inPreview {
		// 只占用预览画布，按画布实际高度滚动，避开状态行、时间轴和投稿表单。
		panel.Style(s.Top(0), s.Right(0), s.MaxWidth(s.Fill), s.MaxHeight(s.Fill))
	} else {
		panel.Style(edge, s.Bottom(bottom))
	}
	panelHeight := min(available, 480, max(120, contentHeight+fixedHeight))
	panel.Style(s.Width(panelWidth), s.Height(panelHeight)).Children(func() {
		if !inPreview {
			pressGlass(ui.ButtonBase(), 16).Key("background-task-toggle").Style(s.Height(46), s.Padding(0, 16, 0, 16), s.Align(s.Center), s.Gap(10)).Label(label).OnClick(a.toggleBackgroundTasks).Children(func() {
				ui.Icon(iconQueue).Style(s.Width(15), s.Height(15), s.TextColor(a.pal.muted))
				ui.Text(T("Background Tasks")).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(a.pal.text))
				ui.Box().Style(s.Width(22), s.Height(22), s.Radius(11), s.Background(a.pal.hover), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(fmt.Sprint(total)).Style(s.FontSize(11), s.TextColor(a.pal.muted))
				})
				ui.Box().Style(s.Grow(1))
				ui.Icon(iconDown).Style(s.Width(14), s.Height(14), s.TextColor(a.pal.muted))
			})
			ui.Box().Style(s.Height(1), s.Background(a.pal.hairline))
		}
		ui.ScrollView().Key("background-task-list").TrackScroll(a.taskScroll).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			// 拉伸到面板宽度：进度条是没有内容宽度的盒子，父级不拉伸就会宽 0。
			ui.Column().Style(s.Align(s.Stretch)).Children(func() {
				for groupIndex, group := range groups {
					if groupIndex > 0 {
						ui.Box().Style(s.Height(1), s.Background(a.pal.hairline), s.Margin(0, 14))
					}
					ui.Row().Style(s.Height(20), s.Padding(0, 14, 0, 14), s.Align(s.Center), s.Gap(6)).Children(func() {
						label := backgroundTaskStateLabel(group.state)
						if group.state == backgroundTaskFailed {
							for _, t := range group.tasks {
								if t.upload != nil {
									label = T("Needs attention")
									break
								}
							}
						}
						ui.Text(label).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(a.pal.muted))
						ui.Text(fmt.Sprint(len(group.tasks))).Style(s.FontSize(10.5), s.TextColor(a.pal.faint))
					})
					for index, task := range group.tasks {
						if index > 0 {
							ui.Box().Style(s.Height(1), s.Background(a.pal.hairline), s.Margin(0, 14))
						}
						a.backgroundTaskCard(task)
					}
				}
			})
		})
		if showFooter {
			ui.Box().Style(s.Height(1), s.Background(a.pal.hairline))
			a.backgroundTaskFooter(terminal)
		}
	})
}

// 收起时用两行说明"哪件事最要紧 + 还剩多少"，点整块区域展开。
func (a *app) backgroundTaskCollapsedPill(counts [4]int, total int) {
	rep := a.backgroundTaskRep()
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		if rep != nil {
			a.backgroundTaskIcon(rep, 14)
			line := backgroundTaskStateLabel(rep.state)
			if rep.upload != nil && rep.state == backgroundTaskFailed {
				line = T("Needs attention")
			}
			if rep.title != "" {
				line += " · " + rep.title
			}
			ui.Text(line).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(a.pal.text), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		} else {
			ui.Box().Style(s.Grow(1))
		}
		ui.Box().Style(s.Width(22), s.Height(22), s.Radius(11), s.Background(a.pal.hover), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(fmt.Sprint(total)).Style(s.FontSize(11), s.TextColor(a.pal.muted))
		})
		ui.Icon(iconDown).Style(s.Width(13), s.Height(13), s.TextColor(a.pal.muted)).Style(s.Rotate(180))
	})
	summary := backgroundTaskCountSummary(counts)
	if rep != nil && rep.upload != nil {
		summary = rep.status
	}
	if summary != "" {
		ui.Text(summary).Style(s.FontSize(11.5), s.TextColor(a.pal.muted), s.SingleLine(true), s.PaddingStart(22), s.MinWidth(0))
	}
}

func (a *app) backgroundTaskFooter(terminal int) {
	ui.Row().Style(s.Height(40), s.Padding(0, 16, 0, 16), s.Align(s.Center)).Children(func() {
		if terminal > 0 {
			pressGlass(ui.ButtonBase(), 5).Key("clear-completed").
				Label(Tf("Clear completed (%d)", terminal)).Style(s.Padding(0)).OnClick(func() {
				a.clearCompletedTasks()
			}).Children(func() {
				ui.Text(Tf("Clear completed (%d)", terminal)).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(a.pal.text))
			})
		}
	})
}

// 清除已完成/已取消只删任务记录，运行中的工作保持不动。
func (a *app) clearCompletedTasks() {
	snapshot := append([]*backgroundTask(nil), a.backgroundTasks...)
	for _, task := range snapshot {
		if a.showBackgroundTask(task) && (task.state == backgroundTaskSucceeded || task.state == backgroundTaskCanceled) {
			a.removeBackgroundTask(task)
		}
	}
}

func (a *app) backgroundTaskIcon(task *backgroundTask, size float32) {
	switch {
	case task.waiting:
		ui.Icon(iconQueue).Style(s.Width(size), s.Height(size), s.TextColor(a.pal.muted))
	case task.state == backgroundTaskRunning:
		if task.progress != nil && *task.progress >= 0 {
			ui.Icon(iconQueue).Style(s.Width(size), s.Height(size), s.TextColor(a.pal.accent))
			return
		}
		ui.Spinner().Style(s.FontSize(size), s.TextColor(a.pal.accent)).Label(task.status)
	case task.state == backgroundTaskSucceeded:
		ui.Icon(iconCheck).Style(s.Width(size), s.Height(size), s.TextColor(a.pal.accent))
	case task.state == backgroundTaskFailed:
		if task.upload != nil {
			ui.Icon(iconQueue).Style(s.Width(size), s.Height(size), s.TextColor(a.pal.accent))
			return
		}
		ui.Icon(iconX).Style(s.Width(size), s.Height(size), s.TextColor(a.pal.accent))
	default:
		ui.Icon(iconX).Style(s.Width(size), s.Height(size), s.TextColor(a.pal.muted))
	}
}

func (a *app) backgroundTaskCard(task *backgroundTask) {
	ui.Column().Key(fmt.Sprintf("background-task-%d", task.id)).
		Style(s.Padding(8, 14), s.Gap(3), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Box().Style(s.Width(28), s.Height(28), s.Radius(8), s.Background(a.pal.hover), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				a.backgroundTaskIcon(task, 15)
			})
			ui.ButtonBase().Key("open").Style(s.Direction(s.Vertical), s.Gap(1), s.Padding(0), s.Align(s.Start), s.Grow(1), s.MinWidth(0)).Label(Tf("Open task: %s", task.title)).
				Disabled(task.open == nil).OnClick(task.open).Children(func() {
				ui.Text(task.title).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(a.pal.text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				ui.Text(task.summary).Style(s.FontSize(11.5), s.TextColor(a.pal.muted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			})
			if task.state != backgroundTaskRunning {
				pressGlass(ui.ButtonBase(), 6).Key("remove").Style(s.Width(20), s.Height(20), s.Align(s.Center), s.Justify(s.Center), s.Radius(6)).
					Label(T("Remove")).OnClick(func() {
					a.removeBackgroundTask(task)
				}).Children(func() {
					ui.Icon(iconX).Style(s.Width(11), s.Height(11), s.TextColor(a.pal.faint))
				})
			}
		})
		if task.upload != nil {
			a.uploadCard(task.upload)
			return
		}
		ui.Row().Style(s.Height(25), s.Padding(0, 38), s.Align(s.Center), s.Gap(6)).Children(func() {
			color := a.pal.muted
			if task.state == backgroundTaskFailed {
				color = a.pal.accent
			}
			ui.Text(task.status).Style(s.FontSize(11.5), s.TextColor(color), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			if task.kind != backgroundTaskShare || task.state != backgroundTaskSucceeded {
				a.backgroundTaskCardActions(task)
			}
		})
		if task.kind == backgroundTaskShare && task.state == backgroundTaskSucceeded {
			ui.Row().Style(s.Height(27), s.PaddingStart(38), s.Align(s.Center), s.Gap(6)).Children(func() {
				a.backgroundTaskCardActions(task)
			})
		}
		if task.progress != nil && task.state == backgroundTaskRunning && *task.progress >= 0 {
			value := max(0, min(1, *task.progress))
			ui.ProgressBar(value).Label(task.status)
		}
		if task.kind == backgroundTaskShare && len(task.shareSteps) > 0 {
			a.backgroundTaskShareDetails(task)
		}
	})
}

func (a *app) backgroundTaskShareDetails(task *backgroundTask) {
	label := T("Show details")
	accessibleLabel := Tf("Show share details: %s", task.title)
	if task.shareDetailsOpen {
		label = T("Hide details")
		accessibleLabel = Tf("Hide share details: %s", task.title)
	}
	pressGlass(ui.ButtonBase(), 4).Key("share-details").Style(s.Height(22), s.PaddingStart(38), s.Align(s.Center), s.Justify(s.Start), s.Gap(5)).
		Label(accessibleLabel).OnClick(func() {
		task.shareDetailsOpen = !task.shareDetailsOpen
		bump(task.rev)
	}).Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.TextColor(a.pal.muted))
		arrow := ui.Icon(iconDown).Style(s.Width(11), s.Height(11), s.TextColor(a.pal.muted))
		if task.shareDetailsOpen {
			arrow.Style(s.Rotate(180))
		}
	})
	if !task.shareDetailsOpen {
		return
	}
	ui.Column().Style(s.PaddingStart(38), s.Gap(3), s.Align(s.Stretch)).Children(func() {
		for _, step := range task.shareSteps {
			ui.Row().Style(s.Align(s.Center), s.MinHeight(20), s.Gap(7)).Children(func() {
				color := a.pal.muted
				elapsed := clock(step.elapsed)
				switch step.state {
				case backgroundTaskRunning:
					color = a.pal.accent
					elapsed = Tf("Elapsed %s", elapsed)
					ui.Box().Style(s.Width(7), s.Height(7), s.Margin(0, 2), s.Radius(4), s.Background(color))
				case backgroundTaskSucceeded:
					ui.Icon(iconCheck).Style(s.Width(11), s.Height(11), s.TextColor(color))
				default:
					ui.Icon(iconX).Style(s.Width(11), s.Height(11), s.TextColor(color))
				}
				ui.Text(step.detail).Style(s.FontSize(11), s.TextColor(color), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.MaxLines(2))
				ui.Text(elapsed).Style(s.FontSize(11), s.TextColor(color), s.NoShrink(true))
			})
		}
	})
}

func (a *app) backgroundTaskCardActions(task *backgroundTask) {
	if action := task.scanAction; action != nil {
		actionButton(action.label).Key("scan-action").Style(s.FontSize(12), s.Padding(4, 10)).OnClick(action.run)
		return
	}
	primary := (*backgroundTaskAction)(nil)
	primaryLabel := ""
	var more []backgroundTaskAction
	switch task.state {
	case backgroundTaskRunning:
		if task.cancel != nil {
			button := actionButton(T("Cancel")).Key("cancel").Style(s.FontSize(12), s.Padding(4, 10)).
				OnClick(task.cancel)
			if task.cancelLabel != "" {
				button.Label(task.cancelLabel)
			}
		}
		// 运行中只有取消，不提供会误删记录的入口。
		return
	case backgroundTaskFailed:
		primary = task.failureAction
		if task.retry != nil {
			retry := backgroundTaskAction{label: T("Retry"), run: task.retry}
			if primary == nil {
				primary, primaryLabel = &retry, task.retryLabel
			} else {
				more = append(more, retry)
			}
		}
	case backgroundTaskSucceeded:
		if len(task.actions) > 0 {
			primary = &task.actions[0]
			more = append(more, task.actions[1:]...)
		}
	case backgroundTaskCanceled:
		if task.retry != nil {
			primary = &backgroundTaskAction{label: T("Retry"), run: task.retry}
			primaryLabel = task.retryLabel
		}
	}
	if primary != nil {
		button := actionButton(primary.label).Key("primary").Style(s.FontSize(12), s.Padding(4, 10))
		if primary.accent {
			button.Style(s.Background(a.pal.accent), s.TextColor(a.pal.onAccent))
		}
		if primaryLabel == "" && primary.label == T("Retry") {
			// 与分享编辑页等处的“Retry”区分，辅助技术和无头测试都能定位到这张卡。
			primaryLabel = Tf("Retry task: %s", task.title)
		}
		if primaryLabel != "" {
			button.Label(primaryLabel)
		}
		button.Disabled(primary.disabled != nil && primary.disabled()).OnClick(primary.run)
	}
	if task.kind == backgroundTaskShare && task.state == backgroundTaskSucceeded && len(more) > 0 {
		image := more[0]
		actionButton(image.label).Key("copy-image").Style(s.FontSize(12), s.Padding(4, 10), s.Background(a.pal.accent), s.TextColor(a.pal.onAccent)).
			Disabled(image.disabled != nil && image.disabled()).OnClick(image.run)
		more = more[1:]
	}
	if len(more) > 0 {
		a.backgroundTaskMore(task, more)
	}
}

func (a *app) backgroundTaskMore(task *backgroundTask, actions []backgroundTaskAction) {
	more := pressGlass(ui.ButtonBase(), 7).Key("more").Style(s.Width(23), s.Height(23), s.Align(s.Center), s.Justify(s.Center), s.Radius(7), s.TextColor(a.pal.muted)).Label(Tf("More actions: %s", task.title))
	more.Children(func() {
		ui.Text("⋯").Style(s.FontSize(15), s.TextColor(a.pal.muted))
	})
	more.Menu(func(menu *ui.Menu) {
		for _, action := range actions {
			item := menu.Item(action.label)
			if action.disabled != nil && action.disabled() {
				item.Disabled(true)
			}
			item.OnClick(func() {
				action.run()
			})
		}
	})
}

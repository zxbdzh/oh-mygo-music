package app

import (
	"fmt"
	"strings"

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

type backgroundTask struct {
	id            uint64
	key           string
	title         string
	summary       string
	status        string
	state         backgroundTaskState
	kind          backgroundTaskKind
	hidden        bool
	progress      *float64
	waiting       bool // 排队仍可取消，但尚未占用传输资源。
	cancelLabel   string
	generation    uint64
	removed       bool
	open          func()
	cancel        func()
	retry         func()
	retryLabel    string // 为同屏多个重试按钮提供稳定的无头测试和辅助技术名称。
	failureAction *backgroundTaskAction
	actions       []backgroundTaskAction
}

type backgroundTaskAction struct {
	label    string
	icon     *ui.SVG
	run      func()
	disabled func() bool
}

// 任务数据只在主线程更新，工作协程通过 app.post 发布，组件不持有业务草稿或 UI Context。
func (a *app) newBackgroundTask(title, summary string) *backgroundTask {
	task := a.addBackgroundTask(title, summary)
	// 下载、分享这类用户主动发起的传输才自动展开；手动收起后不再抢回视线。
	if !a.backgroundTasksPinned {
		a.backgroundTasksOpen = true
	}
	return task
}

// newQuietBackgroundTask 加入任务但不展开面板，AI 建议在后台安静进行。
func (a *app) newQuietBackgroundTask(title, summary string) *backgroundTask {
	return a.addBackgroundTask(title, summary)
}

func (a *app) addBackgroundTask(title, summary string) *backgroundTask {
	a.nextBackgroundTask++
	task := &backgroundTask{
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
	task.state, task.status = state, status
	if state != backgroundTaskRunning {
		task.cancel = nil
		task.progress = nil
	}
	if state == backgroundTaskSucceeded || state == backgroundTaskCanceled {
		task.failureAction = nil
	}
	return true
}

func (a *app) hideBackgroundTask(task *backgroundTask) {
	if task == nil {
		return
	}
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
		task.removed = true
		copy(a.backgroundTasks[index:], a.backgroundTasks[index+1:])
		a.backgroundTasks[len(a.backgroundTasks)-1] = nil
		a.backgroundTasks = a.backgroundTasks[:len(a.backgroundTasks)-1]
		break
	}
	for index, d := range a.downloads.tasks {
		if d.card == task {
			copy(a.downloads.tasks[index:], a.downloads.tasks[index+1:])
			a.downloads.tasks[len(a.downloads.tasks)-1] = nil
			a.downloads.tasks = a.downloads.tasks[:len(a.downloads.tasks)-1]
			break
		}
	}
	a.saveDownloads()
	if len(a.backgroundTasks) == 0 {
		a.backgroundTasksOpen = false
	}
}

func (a *app) stopBackgroundTasks() {
	// 先保留运行中的快照；取消后的迟到回调不得把退出记录清成空列表。
	a.saveDownloads()
	a.downloads.history = false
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

func (a *app) backgroundTaskGroups() []backgroundTaskGroup {
	groups := make([]backgroundTaskGroup, 0, len(backgroundTaskGroupOrder))
	for _, state := range backgroundTaskGroupOrder {
		var tasks []*backgroundTask
		for _, task := range a.backgroundTasks {
			if task.state == state {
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

func (a *app) backgroundTaskCounts() [4]int {
	var counts [4]int
	for _, task := range a.backgroundTasks {
		counts[task.state]++
	}
	return counts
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

// backgroundTaskRep 挑一个最能说明情况的任务放进收起胶囊。
func (a *app) backgroundTaskRep() *backgroundTask {
	for _, state := range backgroundTaskGroupOrder {
		for _, task := range a.backgroundTasks {
			if task.state == state {
				return task
			}
		}
	}
	return nil
}

func (a *app) backgroundTasksLayer() {
	c := ui.Current()
	if len(a.backgroundTasks) == 0 {
		return
	}
	// 在下载详情页中隐藏仅含下载任务的浮窗，避免与详情列表重复或遮挡页面底部操作。
	if a.route.page == pageDownloads && !a.nowPlaying {
		hasOther := false
		for _, task := range a.backgroundTasks {
			if task.kind != backgroundTaskDownload {
				hasOther = true
				break
			}
		}
		if !hasOther {
			return
		}
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	width, height := sz.Width, sz.Height
	panelWidth := min(float32(360), max(1, width-32))
	if !a.backgroundTasksOpen {
		panelWidth = min(float32(288), max(1, width-32))
	}
	bottom := float32(playerBarHeight + 18)
	if a.nowPlaying {
		// 播放页的浮动控制栏含内外留白，需要比普通页面多留出垂直空间。
		bottom += 36
	}
	available := max(float32(44), height-bottom-topBar()-14)
	label := fmt.Sprintf("%s (%d)", T("Background Tasks"), len(a.backgroundTasks))
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !a.backgroundTasksOpen {
		panelHeight := min(float32(60), available)
		// TODO(mygo 1.0): .Width(panelWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Height(panelHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(a.pal.sidebar) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(a.pal.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
		ui.ButtonBase().Key("background-task-toggle").Style(s.Position(s.Absolute), s.Right(18), s.Bottom(bottom), s.Width(panelWidth), s.Height(panelHeight), s.Padding(9, 14), s.Direction(s.Vertical), s.Justify(s.Center), s.Gap(4), s.Align(s.Stretch), s.Radius(20), s.Background(a.pal.sidebar), s.BorderWidth(1), s.BorderColor(a.pal.hairline)).Label(label).
			OnClick(func() {
				a.backgroundTasksOpen = true
				a.backgroundTasksPinned = false
			}).Children(func() {
			a.backgroundTaskCollapsedPill()
		})
		return
	}

	groups := a.backgroundTaskGroups()
	contentHeight := float32(0)
	for _, group := range groups {
		contentHeight += 20
		for _, task := range group.tasks {
			contentHeight += 76
			// 运行中的分享多一条进度条，估算高度要把它算进去，否则会被滚动区裁掉。
			if task.progress != nil && task.state == backgroundTaskRunning {
				contentHeight += 10
			}
		}
	}
	panelHeight := min(float32(480), max(float32(120), contentHeight+86))
	panelHeight = min(panelHeight, available)
	// TODO(mygo 1.0): .Width(panelWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Height(panelHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(a.pal.sidebar) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(a.pal.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("background-tasks").Style(s.Position(s.Absolute), s.Right(18), s.Bottom(bottom), s.Width(panelWidth), s.Height(panelHeight), s.Align(s.Stretch), s.Radius(16), s.Background(a.pal.sidebar), s.BorderWidth(1), s.BorderColor(a.pal.hairline), s.Overflow(s.Clip)).Children(func() {
		ui.ButtonBase().Key("background-task-toggle").Style(s.Height(46), s.Padding(0, 16, 0, 16), s.Align(s.Center), s.Gap(10)).Label(label).OnClick(func() {
			a.backgroundTasksOpen = false
			a.backgroundTasksPinned = true
		}).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconQueue).Style(s.Width(15), s.Height(15), s.TextColor(a.pal.muted))
			// TODO(mygo 1.0): .TextColor(a.pal.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Background Tasks")).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(a.pal.text))
			// TODO(mygo 1.0): .Background(a.pal.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(22), s.Height(22), s.Radius(11), s.Background(a.pal.hover), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(fmt.Sprint(len(a.backgroundTasks))).Style(s.FontSize(11), s.TextColor(a.pal.muted))
			})
			ui.Box().Style(s.Grow(1))
			// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconDown).Style(s.Width(14), s.Height(14), s.TextColor(a.pal.muted))
		})
		// TODO(mygo 1.0): .Background(a.pal.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Height(1), s.Background(a.pal.hairline))
		// TODO(mygo 1.0): .Height(max(0, panelHeight-86)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Key("background-task-list").Style(s.Height(max(0, panelHeight-86))).Children(func() {
			// 拉伸到面板宽度：进度条是没有内容宽度的盒子，父级不拉伸就会宽 0。
			ui.Column().Style(s.Align(s.Stretch)).Children(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for groupIndex, group := range groups {
					if groupIndex > 0 {
						// TODO(mygo 1.0): .Background(a.pal.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Style(s.Height(1), s.Background(a.pal.hairline), s.Margin(0, 14))
					}
					ui.Row().Style(s.Height(20), s.Padding(0, 14, 0, 14), s.Align(s.Center), s.Gap(6)).Children(func() {
						// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(backgroundTaskStateLabel(group.state)).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(a.pal.muted))
						// TODO(mygo 1.0): .TextColor(a.pal.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(fmt.Sprint(len(group.tasks))).Style(s.FontSize(10.5), s.TextColor(a.pal.faint))
					})
					for index, task := range group.tasks {
						if index > 0 {
							// TODO(mygo 1.0): .Background(a.pal.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(s.Height(1), s.Background(a.pal.hairline), s.Margin(0, 14))
						}
						a.backgroundTaskCard(task)
					}
				}
			})
		})
		// TODO(mygo 1.0): .Background(a.pal.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Height(1), s.Background(a.pal.hairline))
		a.backgroundTaskFooter()
	})
}

// 收起时用两行说明"哪件事最要紧 + 还剩多少"，点整块区域展开。
func (a *app) backgroundTaskCollapsedPill() {
	counts := a.backgroundTaskCounts()
	rep := a.backgroundTaskRep()
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if rep != nil {
			a.backgroundTaskIcon(rep, 14)
			line := backgroundTaskStateLabel(rep.state)
			if rep.title != "" {
				line += " · " + rep.title
			}
			// TODO(mygo 1.0): .TextColor(a.pal.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(line).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(a.pal.text), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		} else {
			ui.Box().Style(s.Grow(1))
		}
		// TODO(mygo 1.0): .Background(a.pal.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Width(22), s.Height(22), s.Radius(11), s.Background(a.pal.hover), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(fmt.Sprint(len(a.backgroundTasks))).Style(s.FontSize(11), s.TextColor(a.pal.muted))
		})
		// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
		ui.Icon(iconDown).Style(s.Width(13), s.Height(13), s.TextColor(a.pal.muted)).Rotate(180)
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if summary := backgroundTaskCountSummary(counts); summary != "" {
		// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(summary).Style(s.FontSize(11.5), s.TextColor(a.pal.muted), s.SingleLine(true), s.PaddingStart(22), s.MinWidth(0))
	}
}

func (a *app) backgroundTaskFooter() {
	c := ui.Current()
	counts := a.backgroundTaskCounts()
	terminal := counts[backgroundTaskSucceeded] + counts[backgroundTaskCanceled]
	ui.Row().Style(s.Height(40), s.Padding(0, 16, 0, 16), s.Align(s.Center)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if terminal > 0 {
			ui.ButtonBase().Key("clear-completed").
				Label(Tf("Clear completed (%d)", terminal)).Style(s.Padding(0)).OnClick(func() {
				a.clearCompletedTasks()
			}).Children(func() {
				// TODO(mygo 1.0): .TextColor(a.pal.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(Tf("Clear completed (%d)", terminal)).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(a.pal.text))
			})
		}
		ui.Box().Style(s.Grow(1))
		if len(a.downloads.tasks) > 0 {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			iconButton(iconDownload, 15, a.pal.muted, T("Open Downloads")).Key("open-downloads").
				Tooltip(T("Open Downloads")).OnClick(func() {
				a.open(route{page: pageDownloads})
			})
		}
	})
}

// 清除已完成/已取消只删任务记录，运行中的工作保持不动。
func (a *app) clearCompletedTasks() {
	snapshot := append([]*backgroundTask(nil), a.backgroundTasks...)
	for _, task := range snapshot {
		if task.state != backgroundTaskRunning {
			a.removeBackgroundTask(task)
		}
	}
}

func (a *app) backgroundTaskIcon(task *backgroundTask, size float32) {
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch {
	case task.waiting:
		// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconQueue).Style(s.Width(size), s.Height(size), s.TextColor(a.pal.muted))
	case task.state == backgroundTaskRunning:
		// TODO(mygo 1.0): .TextColor(a.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Spinner().Style(s.FontSize(size), s.TextColor(a.pal.accent)).Label(task.status)
	case task.state == backgroundTaskSucceeded:
		// TODO(mygo 1.0): .TextColor(a.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconCheck).Style(s.Width(size), s.Height(size), s.TextColor(a.pal.accent))
	case task.state == backgroundTaskFailed:
		// TODO(mygo 1.0): .TextColor(a.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconX).Style(s.Width(size), s.Height(size), s.TextColor(a.pal.accent))
	default:
		// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconX).Style(s.Width(size), s.Height(size), s.TextColor(a.pal.muted))
	}
}

func (a *app) backgroundTaskCard(task *backgroundTask) {
	ui.Column().Key(fmt.Sprintf("background-task-%d", task.id)).
		Style(s.Padding(8, 14), s.Gap(3), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			// TODO(mygo 1.0): .Background(a.pal.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(28), s.Height(28), s.Radius(8), s.Background(a.pal.hover), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				a.backgroundTaskIcon(task, 15)
			})
			ui.ButtonBase().Key("open").Style(s.Direction(s.Vertical), s.Gap(1), s.Padding(0), s.Align(s.Start), s.Grow(1), s.MinWidth(0)).Label(Tf("Open task: %s", task.title)).
				Disabled(task.open == nil).OnClick(task.open).Children(func() {
				// TODO(mygo 1.0): .TextColor(a.pal.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(task.title).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(a.pal.text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(task.summary).Style(s.FontSize(11.5), s.TextColor(a.pal.muted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if task.state != backgroundTaskRunning {
				ui.ButtonBase().Key("remove").Style(s.Width(20), s.Height(20), s.Align(s.Center), s.Justify(s.Center), s.Radius(6)).
					Label(T("Remove")).OnClick(func() {
					a.removeBackgroundTask(task)
				}).Children(func() {
					// TODO(mygo 1.0): .TextColor(a.pal.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(iconX).Style(s.Width(11), s.Height(11), s.TextColor(a.pal.faint))
				})
			}
		})
		ui.Row().Style(s.Height(25), s.Padding(0, 38), s.Align(s.Center), s.Gap(6)).Children(func() {
			color := a.pal.muted
			if task.state == backgroundTaskFailed {
				color = a.pal.accent
			}
			// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(task.status).Style(s.FontSize(11.5), s.TextColor(color), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			a.backgroundTaskCardActions(task)
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if task.progress != nil && task.state == backgroundTaskRunning {
			value := *task.progress
			// 负值交给 Progress 显示长度未知的活动动画；确定值夹在 0..1。
			if value >= 0 {
				value = max(0, min(1, value))
			}
			ui.ProgressBar(value).Label(task.status)
		}
	})
}

func (a *app) backgroundTaskCardActions(task *backgroundTask) {
	primary := (*backgroundTaskAction)(nil)
	primaryLabel := ""
	var more []backgroundTaskAction
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch task.state {
	case backgroundTaskRunning:
		if task.cancel != nil {
			button := ui.Button(T("Cancel")).Key("cancel").Style(s.FontSize(12), s.Padding(4, 10)).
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
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if primary != nil {
		button := ui.Button(primary.label).Key("primary").Style(s.FontSize(12), s.Padding(4, 10))
		if primaryLabel == "" && primary.label == T("Retry") {
			// 与分享编辑页等处的“Retry”区分，辅助技术和无头测试都能定位到这张卡。
			primaryLabel = Tf("Retry task: %s", task.title)
		}
		if primaryLabel != "" {
			button.Label(primaryLabel)
		}
		button.Disabled(primary.disabled != nil && primary.disabled()).OnClick(primary.run)
	}
	if len(more) > 0 {
		a.backgroundTaskMore(task, more)
	}
}

func (a *app) backgroundTaskMore(task *backgroundTask, actions []backgroundTaskAction) {
	// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	more := ui.ButtonBase().Key("more").Style(s.Width(23), s.Height(23), s.Align(s.Center), s.Justify(s.Center), s.Radius(7), s.TextColor(a.pal.muted)).Label(Tf("More actions: %s", task.title))
	more.Children(func() {
		// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text("⋯").Style(s.FontSize(15), s.TextColor(a.pal.muted))
	})
	more.Menu(func(menu *ui.Menu) {
		for _, action := range actions {
			item := menu.Item(action.label)
			if action.disabled != nil && action.disabled() {
				item.Disabled(true)
			}
			if item.Chosen() {
				action.run()
			}
		}
	})
}

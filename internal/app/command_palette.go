package app

import (
	"runtime"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 命令面板：⌘K 打开，输入命令或队列里的歌，↑↓ 选择、Enter 执行、Esc 关闭。
// 命令标题按当前语言显示，匹配同时认英文、中文和拼音（textMatches）。

type commandPaletteState struct {
	open      *ui.Signal[bool]
	query     string
	at        int
	lastQuery string
	box       ui.Element
	focus     bool
	matches   []paletteItem
}

// paletteItem 是命令面板的一行：显示的文字、右侧提示和执行动作。
type paletteItem struct {
	title string
	hint  string
	run   func()
}

const (
	paletteLimit     = 9 // 面板一次最多显示的行数
	paletteSongLimit = 6 // 队列歌最多占几行，命令优先
)

func (a *app) openCommandPalette() {
	st := &a.commandPalette
	if ensureSignal(&st.open).Get() {
		return
	}
	ensureSignal(&st.open).Set(true)
	st.query, st.at, st.lastQuery = "", 0, ""
	st.focus = true
}

func (a *app) closeCommandPalette() {
	st := &a.commandPalette
	ensureSignal(&st.open).Set(false)
	st.matches, st.focus = nil, false
}

// paletteFade 让命令面板淡入淡出，开合不再是一帧跳出。
func paletteFade(e ui.Element) {
	e.Style(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}}))
}

// paletteCommands 是面板里的命令，随当前状态变化（没有歌就不列播控）。
func (a *app) paletteCommands() []paletteItem {
	var out []paletteItem
	if a.pl.Current() != nil {
		play := T("Play")
		if a.pl.Playing() {
			play = T("Pause")
		}
		out = append(out, paletteItem{play, "Space", a.pl.TogglePlay})
		out = append(out, paletteItem{T("Previous"), "", a.pl.Prev})
		out = append(out, paletteItem{T("Next"), "", a.pl.Next})
	}
	for _, n := range a.sidebarItems() {
		r := n.route
		out = append(out, paletteItem{title: n.label, run: func() { a.open(r) }})
	}
	out = append(out, paletteItem{T("Settings…"), paletteShortcut(","), a.openSettings})
	out = append(out, paletteItem{T("Search"), paletteShortcut("F"), func() { a.nowPlaying.Set(false); a.searchBox.Focus() }})
	if src := a.playSource; src != nil && src.title != "" {
		source := *src
		out = append(out, paletteItem{Tf("Playing from %s", source.title), T("Locate"), func() {
			a.open(source.r)
			a.locate = &locateRequest{r: source.r, row: source.row}
		}})
	}
	if a.pl.Current() != nil {
		for _, t := range a.npTabs() {
			pane := t.pane
			out = append(out, paletteItem{title: t.label, hint: T("Now Playing"), run: func() {
				a.nowPlaying.Set(true)
				a.choosePane(pane)
			}})
		}
	}
	return out
}

// paletteShortcut 写面板里的快捷键提示，按平台换前缀。
func paletteShortcut(key string) string {
	if runtime.GOOS == "darwin" {
		return "⌘" + key
	}
	return "Ctrl+" + key
}

// paletteMatches 按输入过滤命令和队列歌；空输入列出全部命令。
func (a *app) paletteMatches(query string) []paletteItem {
	words := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	if len(words) == 0 {
		commands := a.paletteCommands()
		return commands[:min(len(commands), paletteLimit)]
	}
	var out []paletteItem
	for _, cmd := range a.paletteCommands() {
		if paletteWordsMatch(words, cmd.title, cmd.hint) {
			out = append(out, cmd)
		}
	}
	out = append(out, a.paletteSongs(words)...)
	return out[:min(len(out), paletteLimit)]
}

// paletteWordsMatch 要求每个词都出现在标题或提示里，可以是拼音。
func paletteWordsMatch(words []string, fields ...string) bool {
	for _, word := range words {
		matched := false
		for _, field := range fields {
			if textMatches(word, field) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

// paletteSongs 是队列里匹配的歌，点了就跳到那一项播放。
func (a *app) paletteSongs(words []string) []paletteItem {
	queue := a.pl.Queue()
	order, _ := a.pl.PlayOrder()
	var out []paletteItem
	for _, qidx := range order {
		if qidx < 0 || qidx >= len(queue) {
			continue
		}
		tr := &queue[qidx]
		if !trackMatches(words, tr) {
			continue
		}
		entry := a.pl.QueueEntryID(qidx)
		out = append(out, paletteItem{title: tr.Name, hint: tr.ArtistNames(), run: func() {
			a.pl.JumpQueued(entry)
		}})
		if len(out) >= paletteSongLimit {
			break
		}
	}
	return out
}

// runCommandAt 执行当前选中的行；先关面板，命令自己打开页面或窗口。
func (a *app) runCommandAt(i int) {
	st := &a.commandPalette
	if i < 0 || i >= len(st.matches) {
		return
	}
	run := st.matches[i].run
	a.closeCommandPalette()
	if run != nil {
		run()
	}
}

// commandPaletteView 把面板画在所有页面之上。
func (a *app) commandPaletteView() {
	c := ui.Current()
	st := &a.commandPalette
	p := a.pal
	size := c.Size()
	query := ui.NewSignal(st.query)
	selection := ui.NewSignal(0)
	// 遮罩吃掉指针，点空白处关闭面板。
	overlay := ui.Box().Key("command-overlay").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Background(s.RGBA(0, 0, 0, 0.45)))
	paletteFade(overlay)
	overlay.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress {
			a.closeCommandPalette()
		}
	})
	panelW := func() float32 { return min(560, size.Get().Width-80) }
	// 面板对齐内容区中轴：有侧栏时让开侧栏，播放页、设置这类整窗页面按整窗居中。
	left := func() float32 {
		w := size.Get().Width
		side := float32(0)
		if !a.nowPlaying.Get() && !a.inSettings() && a.route.page != pageVideoEditor && a.route.page != pageVideoPublish {
			side = a.sidebarWidth(w)
		}
		return side + (w-side-panelW())/2
	}
	panel := ui.Column().Key("command-panel").Style(s.Position(s.Absolute), s.Top(func() float32 { return min(96, size.Get().Height*0.14) }), s.Left(left), s.Width(panelW), s.Radius(14), s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.hairline), s.Shadow(s.BoxShadow{X: 0, Y: 18, Blur: 48, Spread: -8, Color: s.RGBA(0, 0, 0, 0.45)}), s.Overflow(s.Clip)).OnPointer(func(ui.PointerEvent) {})
	a.glassPanel(panel)
	paletteFade(panel)
	panel.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind != ui.InputKeyDown {
			return
		}
		switch ev.Key {
		case ui.KeyUp:
			st.at = max(0, st.at-1)
			bump(selection)
		case ui.KeyDown:
			st.at = min(max(0, len(st.matches)-1), st.at+1)
			bump(selection)
		case ui.KeyEnter:
			if !ev.Repeat {
				a.runCommandAt(st.at)
			}
		case ui.KeyEscape:
			a.closeCommandPalette()
		}
	})
	panel.Children(func() {
		ui.Row().Style(s.Height(52), s.Padding(0, 16), s.Align(s.Center), s.Background(p.hover)).Children(func() {
			ui.Icon(iconSearch).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
			ui.TextInputBase(query).
				Placeholder(T("Type a command or song")).Key("command-query").Ref(&st.box).Style(s.Grow(1), s.MinWidth(0), s.FontSize(16), s.PaddingStart(10)).Label(T("Search"))
			if st.focus {
				st.box.Focus()
				st.focus = false
			}
		})
		ui.Box().Style(s.Height(1), s.Margin(0, 4), s.Background(p.hairline))
		// 只更新候选列表，输入框保留焦点和输入法状态。
		ui.Dynamic(func() {
			selection.Get()
			st.query = query.Get()
			if st.query != st.lastQuery {
				st.at, st.lastQuery = 0, st.query
			}
			st.matches = a.paletteMatches(st.query)
			st.at = min(st.at, max(0, len(st.matches)-1))
			if len(st.matches) == 0 {
				ui.Row().Style(s.Height(64), s.Padding(0, 16), s.Align(s.Center)).Children(func() {
					ui.Text(T("Nothing found")).Style(s.FontSize(13), s.TextColor(p.muted))
				})
			}
			for i, item := range st.matches {
				index := i
				row := choiceGlass(ui.ButtonBase(), 6, func() bool { return index == st.at }).Key("command-"+item.title).Style(s.Direction(s.Horizontal), s.Gap(10), s.Height(38), s.Padding(0, 16), s.Align(s.Center)).FocusRing(false).Label(item.title)
				if i == st.at {
					row.Style(s.Radius(6), s.Background(p.accent.Alpha(0.14)))
				} else {
					row.Style(s.Hover(s.Background(p.hover)))
				}
				row.Children(func() {
					ui.Text(item.title).Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(p.text), s.SingleLine(true), s.Grow(1))
					if item.hint != "" {
						ui.Text(item.hint).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(p.muted), s.SingleLine(true))
					}
				})
				row.OnClick(func() {
					a.runCommandAt(index)
				})
			}
		})
		ui.Box().Style(s.Height(1), s.Margin(0, 4), s.Background(p.hairline))
		ui.Row().Style(s.Height(32), s.Padding(0, 16), s.Align(s.Center)).Children(func() {
			ui.Text(T("↑↓ to choose · ↵ to run · Esc to close")).Style(s.FontSize(11.5), s.TextColor(p.muted))
		})
	})
}

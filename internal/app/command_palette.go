package app

import (
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 命令面板：⌘K 打开，输入命令或队列里的歌，↑↓ 选择、Enter 执行、Esc 关闭。
// 命令标题按当前语言显示，匹配同时认英文、中文和拼音（textMatches）。

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type commandPaletteState struct {
	open      bool
	query     string
	at        int
	lastQuery string
	box       ui.Handle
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
	if st.open {
		return
	}
	st.open, st.query, st.at, st.lastQuery = true, "", 0, ""
	st.focus = true
}

func (a *app) closeCommandPalette() {
	st := &a.commandPalette
	st.open, st.matches, st.focus = false, nil, false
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
	out = append(out, paletteItem{T("Search"), paletteShortcut("F"), func() { a.wantSearchFocus = true }})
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
				a.nowPlaying = true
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
	if !st.open {
		return
	}
	p := a.pal
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, h := sz.Width, sz.Height
	if st.query != st.lastQuery {
		st.at, st.lastQuery = 0, st.query
	}
	st.matches = a.paletteMatches(st.query)
	if st.at >= len(st.matches) {
		st.at = max(0, len(st.matches)-1)
	}
	// 遮罩吃掉指针，点空白处关闭面板。
	// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
	ui.Box().Key("command-overlay").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Background(s.RGBA(0, 0, 0, 0.45))).
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown {
				a.closeCommandPalette()
			}
			return true
		})
	panelW := min(float32(560), w-80)
	// TODO(mygo 1.0): .Top(min(float32(96), h*0.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Left((w - panelW) / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Width(panelW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(p.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(p.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
	panel := ui.Column().Key("command-panel").Style(s.Position(s.Absolute), s.Top(min(float32(96), h*0.14)), s.Left((w-panelW)/2), s.Width(panelW), s.Radius(14), s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.hairline), s.Shadow(s.BoxShadow{X: 0, Y: 18, Blur: 48, Spread: -8, Color: s.RGBA(0, 0, 0, 0.45)}), s.Overflow(s.Clip)).HandleInput(func(ui.InputEvent) bool { return true })
	panel.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind != ui.InputKeyDown {
			return
		}
		switch ev.Key {
		case ui.KeyUp:
			st.at = max(0, st.at-1)
		case ui.KeyDown:
			st.at = min(max(0, len(st.matches)-1), st.at+1)
		case ui.KeyEnter:
			if !ev.Repeat {
				a.runCommandAt(st.at)
			}
		case ui.KeyEscape:
			a.closeCommandPalette()
		}
	})
	panel.Children(func() {
		// TODO(mygo 1.0): .Background(p.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Height(52), s.Padding(0, 16), s.Align(s.Center), s.Background(p.hover)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconSearch).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
			// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep st.query in a *ui.Signal and pass it
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			ui.TextInputBase(&st.query).
				Placeholder(T("Type a command or song")).Key("command-query").Bind(&st.box).Style(s.Grow(1), s.MinWidth(0), s.FontSize(16), s.PaddingStart(10)).Label(T("Search"))
			if st.focus {
				st.box.Focus()
				st.focus = false
			}
		})
		// TODO(mygo 1.0): .Background(p.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Height(1), s.Margin(0, 4), s.Background(p.hairline))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(st.matches) == 0 {
			ui.Row().Style(s.Height(64), s.Padding(0, 16), s.Align(s.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Nothing found")).Style(s.FontSize(13), s.TextColor(p.muted))
			})
		}
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, item := range st.matches {
			index := i
			row := ui.ButtonBase().Key("command-"+item.title).Style(s.Direction(s.Horizontal), s.Gap(10), s.Height(38), s.Padding(0, 16), s.Align(s.Center)).FocusRing(false).Label(item.title)
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			switch {
			case i == st.at:
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				row.Style(s.Background(p.accent.Alpha(0.14)))
			case row.Hovered():
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				row.Style(s.Background(p.hover))
			}
			row.Children(func() {
				// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(item.title).Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(p.text), s.SingleLine(true), s.Grow(1))
				if item.hint != "" {
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(item.hint).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(p.muted), s.SingleLine(true))
				}
			})
			row.OnClick(func() {
				a.runCommandAt(index)
			})
		}
		// TODO(mygo 1.0): .Background(p.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Height(1), s.Margin(0, 4), s.Background(p.hairline))
		ui.Row().Style(s.Height(32), s.Padding(0, 16), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("↑↓ to choose · ↵ to run · Esc to close")).Style(s.FontSize(11.5), s.TextColor(p.muted))
		})
	})
}

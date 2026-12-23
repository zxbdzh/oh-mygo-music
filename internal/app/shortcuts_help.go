package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// shortcutsHelpState 是 ? 打开的快捷键说明面板。
type shortcutsHelpState struct {
	open *ui.Signal[bool]
}

func (a *app) openShortcutsHelp() {
	ensureSignal(&a.shortcutsHelp.open).Set(true)
}

func (a *app) closeShortcutsHelp() {
	ensureSignal(&a.shortcutsHelp.open).Set(false)
}

// shortcutHelpEntry 是说明面板的一行：按键和它做的事。
type shortcutHelpEntry struct {
	keys  string
	label string
}

// appShortcutHelp 只列代码里注册过的按键；只在某些页面生效的标在标签里。
func appShortcutHelp() []shortcutHelpEntry {
	return []shortcutHelpEntry{
		{paletteShortcut("K"), T("Command Palette")},
		{paletteShortcut("F"), T("Search")},
		{paletteShortcut("[") + " / " + paletteShortcut("]"), T("Back / Forward")},
		{paletteShortcut("1") + "–9", T("Now Playing Tabs")},
		{paletteShortcut(","), T("Settings…")},
		{"Space", T("Play / Pause")},
		{"F11", T("Stage Full Screen")},
		{"← ↑ ↓ → · Enter", T("Cover Wall")},
		{"Esc", T("Back / Close")},
		{"?", T("Shortcut Help")},
	}
}

// globalShortcutHelp 列当前登记的全局快捷键，关闭的键位也标出来。
func (a *app) globalShortcutHelp() []shortcutHelpEntry {
	if a.globalShortcuts == nil {
		return nil
	}
	cfg := a.globalShortcuts.config
	rows := make([]shortcutHelpEntry, 0, len(shortcutDefaults))
	for _, def := range shortcutDefaults {
		binding := cfg.Bindings[def.id]
		label := T(def.label)
		if !binding.Enabled {
			label += " · " + T("Disabled")
		}
		rows = append(rows, shortcutHelpEntry{shortcutDisplay(binding.Key), label})
	}
	return rows
}

// shortcutsHelpView 是 ? 打开的快捷键说明：先列应用内的按键，再列全局快捷键。
// 面板里再按 ?、Esc 或点关闭都能收起。
func (a *app) shortcutsHelpView() {
	p := a.pal
	d := &a.shortcutsHelp
	a.dialog(ensureSignal(&d.open), func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		panel.Style(s.Width(460), s.MaxHeight(560), s.Padding(22), s.Radius(18), s.Gap(10),
			s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.hairline),
			s.Shadow(s.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: s.RGBA(0, 0, 0, 0.4)})).
			Style(s.Enter(s.Scale(0.94)), s.Exit(s.Scale(0.96)), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
		ui.Shortcut(ui.Shift, ui.KeySlash, a.closeShortcutsHelp)
		ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(T("Shortcut Help")).Style(s.FontSize(17), s.FontWeight(700), s.Grow(1))
			iconButton(iconX, 13, p.muted, T("Close Shortcut Help")).Key("close").OnClick(a.closeShortcutsHelp)
		})
		ui.ScrollView().Style(s.Grow(1), s.MaxHeight(440)).Children(func() {
			section := func(title string, rows []shortcutHelpEntry) {
				if len(rows) == 0 {
					return
				}
				ui.Text(title).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.muted), s.Margin(4, 0, 2, 0))
				for _, row := range rows {
					ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Padding(3, 0)).Children(func() {
						ui.Text(row.keys).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(p.text),
							s.Padding(2, 6), s.Radius(5), s.MinWidth(84), s.TextAlign(s.Center),
							s.Background(p.subtle), s.BorderWidth(1), s.BorderColor(p.hairline))
						ui.Text(row.label).Style(s.FontSize(12.5), s.TextColor(p.text))
					})
				}
			}
			section(T("Shortcuts"), appShortcutHelp())
			section(T("Global Shortcuts"), a.globalShortcutHelp())
			if a.globalShortcuts != nil && !a.globalShortcuts.config.Enabled {
				ui.Text(T("Global shortcuts are off")).Style(s.FontSize(11.5), s.TextColor(p.muted))
			}
			ui.Text(shortcutHelpText()).Style(s.FontSize(11.5), s.TextColor(p.muted), s.Margin(4, 0, 0, 0))
		})
	})
}

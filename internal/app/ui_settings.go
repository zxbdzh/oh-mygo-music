package app

import (
	"log"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
	"mygo-music/internal/mv"
	"mygo-music/internal/plugin"
)

// openSettings shows the settings window, opening it the first time.
func (a *app) openSettings() {
	if a.win == nil {
		return // no app to show a window in, as in tests
	}
	if a.settingsWin != nil {
		a.settingsWin.Show()
		a.settingsWin.Focus()
		a.measureCache()
		return
	}
	a.measureCache()
	a.settingsWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     T("Settings"),
		Width:     780,
		Height:    640,
		MinWidth:  640,
		MinHeight: 420,
		// Its sidebar reaches up under the window buttons, as the main window's does.
		TitleBarStyle:        mygo.TitleBarHidden,
		TitleBarHeight:       buttonsHeight,
		TrafficLightPosition: &mygo.Point{X: 20, Y: 20},
		// A new key: the size kept for the old, narrower window doesn't fit this.
		StateKey:        "settings-pages",
		DisableMaximize: true,
		DisableMinimize: true,
		// The app's menu has nothing for this window: on Linux and
		// Windows it stays out of sight until Alt shows it.
		AutoHideMenuBar: true,
		BackgroundColor: "light-dark(#f4f4f6, #1c1c1f)",
		Content:         ui.View(a.settingsView),
	})
	a.settingsWin.OnClosed(func() {
		a.endShortcutRecording()
		a.shortcutEdit.confirm = false
		a.settingsWin = nil
		a.syncDock()
	})
	a.settingsWin.OnBlur(a.endShortcutRecording)
	a.syncDock()
}

// openPlugins shows the Plugins page in the main window, on its Installed tab,
// where plugins are set up.
func (a *app) openPlugins() {
	a.showMain()
	a.open(route{page: pagePlugins})
}

// changed applies the settings everywhere and keeps them.
func (a *app) changed() {
	a.settings.save()
	a.settings.applyAppearance()
	if a.notch != nil {
		a.notch.setEnabled(a.settings.Notch)
	}
	a.redraw()
}

func (a *app) coverBackdropSlider(key, label string, value *float64, disabled bool) {
	ui.Row().Key(key).Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
		slider := ui.Slider(value, 0, 100).Key("slider").Step(5).Style(mygostyle.Width(112)).Label(label).Disabled(disabled)
		// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
		dirty := ui.Local(slider, "pending-save", func() bool { return false })
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if slider.Changed() {
			*dirty = true
			a.redraw()
		}
		// 拖动时只刷新预览，松开时再写盘，键盘调整则立即保存。
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if *dirty && !slider.Pressed() {
			*dirty = false
			a.settings.save()
		}
		ui.Text(strconv.Itoa(int(*value+0.5))+"%").Style(mygostyle.Width(36), mygostyle.FontSize(12), mygostyle.TextAlign(mygostyle.End))
	})
}

func (a *app) mvSettingSlider(key, label string, value *float64, low, high float64) {
	ui.Row().Key(key).Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
		slider := ui.Slider(value, low, high).Key("slider").Step(1).Style(mygostyle.Width(150)).Label(label)
		// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
		dirty := ui.Local(slider, "pending-save", func() bool { return false })
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if slider.Changed() {
			*dirty = true
			a.redraw()
		}
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if *dirty && !slider.Pressed() {
			*dirty = false
			if err := a.settings.save(); err != nil {
				a.toast = T("Could not save display preferences")
			}
		}
		ui.Text(strconv.Itoa(int(*value+0.5))).Style(mygostyle.Width(34), mygostyle.FontSize(12), mygostyle.TextAlign(mygostyle.End))
	})
}

// intSettingSlider 把整数设置接到滑块上：拖动时只更新数字，松开后再写盘，
// 键盘调整则立即保存。
func (a *app) intSettingSlider(key, label string, value *int, low, high, step float64) {
	ui.Row().Key(key).Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
		v := float64(*value)
		// TODO(mygo 1.0): ui.Slider takes a signal in 1.0, not a pointer: keep v in a *ui.Signal and pass it
		slider := ui.Slider(&v, low, high).Key("slider").Step(step).Style(mygostyle.Width(150)).Label(label)
		// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
		dirty := ui.Local(slider, "pending-save", func() bool { return false })
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if slider.Changed() {
			*value = int(v + 0.5)
			*dirty = true
			a.redraw()
		}
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if *dirty && !slider.Pressed() {
			*dirty = false
			if err := a.settings.save(); err != nil {
				a.toast = T("Could not save display preferences")
			}
		}
		ui.Text(strconv.Itoa(*value)).Style(mygostyle.Width(34), mygostyle.FontSize(12), mygostyle.TextAlign(mygostyle.End))
	})
}

// systemLanguages are the languages the system prefers; tests replace it.
var systemLanguages = func() []string { return mygo.App.PreferredLanguages() }

// 自启由系统持有状态，避免本地设置覆盖用户在系统设置里的选择。
var (
	openAtLogin = func() bool {
		// 无头视图没有原生事件循环，应用就绪后才能同步读取系统状态。
		return mygo.App.IsReady() && mygo.App.OpenAtLogin()
	}
	setOpenAtLogin = mygo.App.SetOpenAtLogin
)

// setLanguage speaks another language from now on: the views say it as they
// redraw; the menus, and what the sources wrote out in it, are made anew.
func (a *app) setLanguage(code string) {
	a.settings.Language = code
	i18n.SetLanguage(i18n.Resolve(code, systemLanguages()))
	a.changed()
	if a.win != nil {
		a.setMenu()
		a.refreshTray()
	}
	if a.settingsWin != nil {
		a.settingsWin.SetTitle(T("Settings"))
	}
	if lib := a.libOf(local.ID); lib != nil {
		a.libraryChanged(lib)
	}
	// A plugin's pages are in the language it was asked in.
	if lib := a.library; pluginOf(lib) != nil {
		a.libraryChanged(lib)
	}
}

// choice is a select of labels, to translate, reporting the index of the one
// chosen once it changes.
func choice(key, label string, labels []string, at int) (int, bool) {
	names := make([]string, len(labels))
	for i, l := range labels {
		names[i] = T(l)
	}
	chosen := names[max(at, 0)]
	// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if ui.Select(&chosen, names).Key(key).Label(label).Style(mygostyle.Width(170)).Changed() {
		for i, n := range names {
			if n == chosen {
				return i, true
			}
		}
	}
	return at, false
}

// settingsRow is a setting of the settings window: what it is, what it means,
// and its control. It shows if a search finds it.
type settingsRow func(label, desc string, control func())

// settingsBlock is anything else in the settings, which a search finds by text.
// A heading says so with the flag, for the page's table of contents.
type settingsBlock func(text string, draw func(), heading ...bool)

// settingsSection is a page of the settings. Its build only says what it has
// through row and block, for a search to go through them without drawing.
type settingsSection struct {
	id, title string
	icon      *ui.SVG
	group     int
	build     func(row settingsRow, block settingsBlock)
}

// settingsMatch reports whether a search, lower case, finds any of the texts.
func settingsMatch(query string, texts ...string) bool {
	for _, t := range texts {
		if strings.Contains(strings.ToLower(t), query) {
			return true
		}
	}
	return false
}

func (a *app) settingsView() {
	c := ui.Current()
	t := *c.Theme()
	p := paletteFor(&t)
	useAccent(&t, p)
	c.SetTheme(&t)
	// TODO(mygo 1.0): .Background(p.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	c.Root().Style(mygostyle.Background(p.bg))
	// TODO(mygo 1.0): c.WindowActive() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	if a.shortcutEdit.recording != "" && (!c.WindowActive() || a.shortcutEdit.hadFocus && !a.shortcutEdit.handle.Focused()) {
		a.endShortcutRecording()
	}
	if a.shortcutEdit.recording == "" {
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		c.OnShortcut(ui.Cmd, ui.KeyW, func() {
			if a.settingsWin != nil {
				a.settingsWin.Close()
			}
		})
		c.OnShortcut(ui.Cmd, ui.KeyF, func() { a.settingsSearchBox.Focus() })
	}

	sections := a.settingsSections(p)
	current := sections[0]
	for _, sec := range sections {
		if sec.id == a.settingsPage {
			current = sec
		}
	}
	query := strings.ToLower(strings.TrimSpace(a.settingsQuery))
	// 页内章节作为侧栏第三级；只有长到需要导航的页面才列出来，
	// 三节以内的页面一屏就看全了，列出来只会挤占导航。
	var toc []string
	if query == "" {
		toc = a.settingsHeadings(current)
		if len(toc) < 4 {
			toc = nil
		}
	}

	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Align(mygostyle.Stretch)).Children(func() {
		// Under the window buttons where they sit over the sidebar. Where nothing
		// takes the press, it moves the window, as the title bar it reaches into would.
		top := float32(14)
		if c.TitleBar().Left > 0 {
			top = topBar() + 4
		}
		// TODO(mygo 1.0): .Background(p.sidebar) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(mygostyle.Width(settingsSidebarWidth), mygostyle.NoShrink(true), mygostyle.Padding(top, 12, 14, 12), mygostyle.Gap(2), mygostyle.Background(p.sidebar)).DragWindow().Children(func() {
			a.settingsSearch(p)
			ui.ScrollView().Key("settings-navigation").Style(mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.Gap(2)).Children(func() {
				groups := []string{T("Listening Experience"), T("Sources and Sharing"), T("Application")}
				previous := -1
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for _, sec := range sections {
					if sec.group != previous {
						spacing := float32(14)
						if previous < 0 {
							spacing = 0
						}
						// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(groups[sec.group]).Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.TextColor(p.muted), mygostyle.Margin(spacing, 9, 6, 9))
						previous = sec.group
					}
					a.settingsNavItem(p, sec, query == "" && sec.id == current.id)
					if query == "" && sec.id == current.id {
						a.settingsTOC(p, toc)
					}
				}
			})
		})
		// TODO(mygo 1.0): .Background(p.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(mygostyle.Width(1), mygostyle.NoShrink(true), mygostyle.Background(p.hairline))
		// The page's title is in the header, the strip the window buttons leave. What
		// scrolls goes under a hard edge there, showing only once there's something under it.
		pad := max(24, topBar()+6)
		a.settingsTop = pad
		ui.Box().Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
			// 目录跳转直接写滚动位置，比 ScrollIntoView 的 ScrollStart 精确：
			// 后者会把标题顶到窗口最上沿，被悬浮标题栏盖住。
			ui.ScrollView().Key(current.id+"\x00"+query).TrackScroll(&a.settingsScroll).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Padding(pad, 28, 32, 28), mygostyle.Gap(8)).Children(func() {
				mark := ui.Box().Key("start-mark").Style(mygostyle.Height(0)).Bounds()
				if mark.W > 0 {
					a.settingsUnderTop = mark.Y < pad-0.5
				}
				if query == "" {
					a.settingsTOCAt = "" // 本帧重新判定，滚过标题时再填
					a.settingsGroup(p, current, "", "")
					return
				}
				found := false
				for _, sec := range sections {
					if a.settingsFinds(sec, query) {
						found = true
						a.settingsGroup(p, sec, sec.title, query)
					}
				}
				if !found {
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(T("No settings found")).Style(mygostyle.FontSize(13.5), mygostyle.TextColor(p.muted), mygostyle.Margin(8, 4, 0, 4))
				}
			})
			edge := ui.Box().Key("top-edge").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Height(topBar())).DragWindow().
				Material(glass.ScrollEdge{Hard: true, Background: p.bg})
			title := current.title
			if query != "" {
				title = T("Search Results")
			}
			// The + keeps clear of the window buttons where they sit at the
			// right (Linux, Windows).
			right := max(32, c.TitleBar().Right+12)
			// TODO(mygo 1.0): .Padding(right) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			header := ui.Row().Key("header").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Height(topBar()), mygostyle.Padding(0, right, 0, 32), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).DragWindow()
			header.Children(func() {
				glyph := current.icon
				if query != "" {
					glyph = iconSearch
				}
				// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(glyph).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(p.accent)).IgnoreInput(true)
				ui.Text(title).Style(mygostyle.FontSize(15), mygostyle.FontWeight(700), mygostyle.SingleLine(true), mygostyle.Shrink(1), mygostyle.MinWidth(0))
			})
			// The pointer over it brings the edge up too, as AppKit's does.
			// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			edge.Style(ui.LiveOpacity(edgeShown(edge, a.settingsUnderTop || header.Hovered())))
		})
	})
}

// settingsSidebarWidth is the width of the list of the settings' pages.
const settingsSidebarWidth = 200

// settingsSearch is the field that finds settings across all the pages.
func (a *app) settingsSearch(p palette) {
	c := ui.Current()
	field := ui.Row().Style(mygostyle.Height(30), mygostyle.Radius(8), mygostyle.Align(mygostyle.Stretch), mygostyle.Margin(0, 0, 10, 0))
	// TODO(mygo 1.0): c.Focused(h) is gone: el.Focused() in a binding, or .OnFocus(fn), on the ui.Element itself
	if c.Focused(a.settingsSearchBox) {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		field.Background(p.bg).Shadow(0, 0, 0, 3, p.accent.Alpha(0.25)).Border(1, p.accent)
	} else {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		field.Background(p.hover).Border(1, p.hairline)
	}
	field.Children(func() {
		// The input fills the field, under its icon, so a click anywhere on
		// the field focuses it.
		// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep a.settingsQuery in a *ui.Signal and pass it
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		input := ui.TextInputBase(&a.settingsQuery).
			Placeholder(T("Search")).Key("search").Bind(&a.settingsSearchBox).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.PaddingStart(29), mygostyle.PaddingEnd(9), mygostyle.FontSize(13)).Label(T("Search Settings"))
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if input.Changed() {
			a.settingsScroll.Y = 0 // 新结果从顶部看起
		}
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconSearch).Style(mygostyle.Width(13), mygostyle.Height(13), mygostyle.TextColor(p.muted), mygostyle.Position(mygostyle.Absolute), mygostyle.Left(9), mygostyle.Top(7.5)).IgnoreInput(true)
	})
}

// settingsNavItem opens a page of the settings, leaving a search.
func (a *app) settingsNavItem(p palette, sec settingsSection, selected bool) {
	b := ui.ButtonBase().Key(sec.id).Style(mygostyle.Height(32), mygostyle.Padding(0, 9, 0, 9), mygostyle.Gap(9), mygostyle.Radius(8), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start)).
		FocusRing(false).Label(sec.title)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	switch {
	case selected:
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.press)
	case b.Hovered():
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(p.hover)
	}
	color := p.muted
	if selected {
		color = p.accent
	}
	b.Children(func() {
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(sec.icon).Style(mygostyle.Width(15), mygostyle.Height(15), mygostyle.TextColor(color))
		ui.Text(sec.title).Style(mygostyle.FontSize(13), mygostyle.FontWeight(500), mygostyle.SingleLine(true), mygostyle.Shrink(1), mygostyle.MinWidth(0))
	})
	// TODO(mygo 1.0): this handler changes a.shortcutEdit.confirm, a.settingsPage, a.settingsQuery, a.settingsScroll.Y, a.settingsTOCAt, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	b.OnClick(func() {
		a.endShortcutRecording()
		a.shortcutEdit.confirm = false
		a.settingsPage, a.settingsQuery = sec.id, ""
		a.settingsScroll.Y = 0
		a.settingsTOCAt = ""
	})
}

// settingsFinds reports whether a search finds anything in a section: all of it,
// if it's what the section is called.
func (a *app) settingsFinds(sec settingsSection, query string) bool {
	if settingsMatch(query, sec.title) {
		return true
	}
	found := false
	sec.build(func(label, desc string, _ func()) {
		found = found || settingsMatch(query, label, desc)
	}, func(text string, _ func(), _ ...bool) {
		found = found || settingsMatch(query, text)
	})
	return found
}

// settingsGroup draws a section's rows, those a search finds if there is one,
// under its title if it has one.
func (a *app) settingsGroup(p palette, sec settingsSection, title, query string) {
	if title != "" {
		ui.Row().Style(mygostyle.Gap(7), mygostyle.Align(mygostyle.Center), mygostyle.Margin(14, 4, 4, 4)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(sec.icon).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(p.muted)).IgnoreInput(true)
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(title).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(p.muted))
		})
	}
	all := query == "" || settingsMatch(query, sec.title)
	// TODO(mygo 1.0): .Background(p.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(p.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key(sec.id).Style(mygostyle.Radius(12), mygostyle.Background(p.bg), mygostyle.BorderWidth(1), mygostyle.BorderColor(p.hairline)).Dividers(mygostyle.Rule{Width: 1, Color: p.hairline}).Children(func() {
		sec.build(func(label, desc string, control func()) {
			if all || settingsMatch(query, label, desc) {
				settingsRowView(p, label, desc, control)
			}
		}, func(text string, draw func(), heading ...bool) {
			if !(all || settingsMatch(query, text)) {
				return
			}
			if len(heading) == 0 || !heading[0] || query != "" {
				draw()
				return
			}
			// 包一层容器，记下标题位置：滚过分页顶部的最后一个标题就是当前章节；
			// 目录点击后在这里把标题对齐到内容顶部一次，避免每帧都拉回用户。
			el := ui.Column().Children(draw)
			if el.Bounds().W <= 0 {
				return
			}
			if a.settingsJump == text {
				a.settingsJump = ""
				a.settingsScroll.Y = max(0, a.settingsScroll.Y+el.Bounds().Y-a.settingsTop)
			}
			if el.Bounds().Y <= a.settingsTop {
				a.settingsTOCAt = text
			}
		})
	})
}

// settingsHeadings are the sections a page is split into, without drawing them:
// the page's table of contents. The build is the one a search goes through.
func (a *app) settingsHeadings(sec settingsSection) []string {
	var titles []string
	sec.build(func(string, string, func()) {}, func(text string, _ func(), heading ...bool) {
		if len(heading) > 0 && heading[0] {
			titles = append(titles, text)
		}
	})
	return titles
}

// settingsTOC lists the sections of the page under it in the sidebar, marking
// the one showing.
func (a *app) settingsTOC(p palette, titles []string) {
	for _, title := range titles {
		active := title == a.settingsTOCAt
		if a.settingsTOCAt == "" {
			active = title == titles[0] // 还没滚过任何标题时，第一段就是当前章节
		}
		b := ui.ButtonBase().Key("toc-"+title).Style(mygostyle.Height(26), mygostyle.PaddingStart(30), mygostyle.PaddingEnd(9), mygostyle.Radius(7), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start)).FocusRing(false).Label(title)
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if b.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(p.hover)
		} else if active {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(p.press)
		}
		color := p.muted
		if active {
			color = p.accent
		}
		b.Children(func() {
			// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(title).Style(mygostyle.FontSize(12), mygostyle.TextColor(color), mygostyle.SingleLine(true), mygostyle.Shrink(1), mygostyle.MinWidth(0))
		})
		// TODO(mygo 1.0): this handler changes a.settingsJump, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		b.OnClick(func() {
			a.settingsJump = title
		})
	}
}

func settingsHeading(block settingsBlock, title string, glyph *ui.SVG) {
	c := ui.Current()
	block(title, func() {
		theme := *c.Theme()
		colors := paletteFor(&theme)
		// TODO(mygo 1.0): .Background(colors.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(mygostyle.Padding(10, 16), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Background(colors.hover)).Children(func() {
			// TODO(mygo 1.0): .TextColor(colors.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(glyph).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(colors.muted)).IgnoreInput(true)
			// TODO(mygo 1.0): .TextColor(colors.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(title).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(colors.muted))
		})
	}, true)
}

// settingsRowView is a row of the settings: what it is, said under it, and its
// control at the end.
func settingsRowView(p palette, label, desc string, control func()) {
	ui.Row().Style(mygostyle.Padding(12, 16), mygostyle.Gap(16), mygostyle.Align(mygostyle.Center), mygostyle.MinHeight(48)).Children(func() {
		ui.Column().Style(mygostyle.Grow(1), mygostyle.Shrink(1), mygostyle.MinWidth(0), mygostyle.Gap(3)).Children(func() {
			ui.Text(label).Style(mygostyle.FontSize(13.5), mygostyle.FontWeight(500))
			if desc != "" {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(desc).Style(mygostyle.FontSize(12), mygostyle.TextColor(p.muted), mygostyle.LineHeight(1.4))
			}
		})
		control()
	})
}

// settingsSections are the pages of the settings, those that apply here.
func (a *app) settingsSections(p palette) []settingsSection {
	c := ui.Current()
	s := &a.settings
	var sections []settingsSection
	add := func(id, title string, icon *ui.SVG, build func(row settingsRow, block settingsBlock)) {
		group := 0
		switch id {
		case "plugins", "shares", "podcasts":
			group = 1
		case "cache", "experiments", "updates":
			group = 2
		}
		sections = append(sections, settingsSection{id: id, title: title, icon: icon, group: group, build: build})
	}

	add("general", T("General"), iconSettings, func(row settingsRow, block settingsBlock) {
		settingsHeading(block, T("Language and Appearance"), iconSettings)
		row(T("Language"), "", func() {
			follow := T("Follow System")
			names := []string{follow}
			chosen := follow
			for _, l := range i18n.Languages {
				names = append(names, l.Name)
				if l.Code == s.Language {
					chosen = l.Name
				}
			}
			// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Select(&chosen, names).Key("language").Label(T("Language")).Style(mygostyle.Width(170)).Changed() {
				code := i18n.System
				for _, l := range i18n.Languages {
					if l.Name == chosen {
						code = l.Code
					}
				}
				a.setLanguage(code)
			}
		})
		row(T("Appearance"), "", func() {
			modes := []string{"system", "light", "dark"}
			i := 0
			for k, m := range modes {
				if m == s.Appearance {
					i = k
				}
			}
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			if segmented(c.Key("appearance"), &i, T("System"), T("Light"), T("Dark")) {
				s.Appearance = modes[i]
				a.changed()
			}
		})
		row(T("Cover Backdrop"), T("Add a cover glow to browsing and show the full cover behind Now Playing"), func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.CoverBackdrop in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&s.CoverBackdrop).Key("cover-backdrop").Label(T("Cover Backdrop")).Changed() {
				a.changed()
			}
		})
		coverStyleDisabled := !s.CoverBackdrop || s.Fog
		presetHint := T("For Now Playing")
		if s.Fog && s.CoverBackdrop {
			presetHint = T("Turn off Fog Backdrop to adjust the cover")
		}
		row(T("Backdrop Presets"), presetHint, func() {
			ui.Row().Key("backdrop-presets").Style(mygostyle.Gap(5), mygostyle.Align(mygostyle.Center)).Children(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for _, preset := range []struct {
					key, label string
					style      coverBackdropStyle
				}{
					{"crisp", T("Crisp"), coverBackdropStyle{Blur: 10, Shade: 30}},
					{"soft", T("Soft"), coverBackdropStyle{Blur: 85, Shade: 50}},
					{"dark", T("Dark"), coverBackdropStyle{Blur: 70, Shade: 80}},
					{"reset", T("Reset"), defaultCoverBackdropStyle()},
				} {
					button := ui.Button(preset.label).Key(preset.key).Style(mygostyle.Height(28), mygostyle.Padding(0, 8, 0, 8)).Disabled(coverStyleDisabled)
					if preset.key != "reset" && s.CoverBackdropStyle == preset.style {
						// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
						button.Background(p.press)
					}
					// TODO(mygo 1.0): this handler changes s.CoverBackdropStyle, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
					button.OnClick(func() {
						s.CoverBackdropStyle = preset.style
						a.changed()
					})
				}
			})
		})
		row(T("Backdrop Blur"), "", func() {
			a.coverBackdropSlider("backdrop-blur", T("Backdrop Blur"), &s.CoverBackdropStyle.Blur, coverStyleDisabled)
		})
		row(T("Backdrop Shade"), "", func() {
			a.coverBackdropSlider("backdrop-shade", T("Backdrop Shade"), &s.CoverBackdropStyle.Shade, coverStyleDisabled)
		})
		settingsHeading(block, T("Playback Display"), iconLyrics)
		row(T("Default Lyric Timing"), T("Used unless this song version has its own timing. Audio and MV stay unchanged."), func() {
			ui.Column().Style(mygostyle.Gap(6)).Children(func() {
				ui.Text(lyricOffsetLabel(s.LyricsOffsetMs)).Style(mygostyle.FontSize(12))
				a.lyricTimingControls(nil, true)
			})
		})
		row(T("Chinese Lyrics"), T("Use the same text in lyrics, visualizers and share cards"), func() {
			labels, selected := make([]string, len(lyricScripts)), 0
			for index, option := range lyricScripts {
				labels[index] = option.label
				if s.LyricsScript == option.id {
					selected = index
				}
			}
			if index, changed := choice("lyrics-script", T("Chinese Lyrics"), labels, selected); changed {
				s.LyricsScript = lyricScripts[index].id
				a.saveLyricChoices()
			}
		})
		row(T("Now Playing Style"), T("Show the song playing as its cover, or as a record or a cassette turning as it plays"), func() {
			labels := make([]string, len(playerStyles))
			at := 0
			for i, ps := range playerStyles {
				labels[i] = ps.label
				if ps.id == s.PlayerStyle {
					at = i
				}
			}
			if i, ok := choice("player-style", T("Now Playing Style"), labels, at); ok {
				s.PlayerStyle = playerStyles[i].id
				a.changed()
				go retroBitmaps() // rendered before Now Playing shows them
			}
		})
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			settingsHeading(block, T("Desktop"), iconLaptop)
			label := T("Launch at login")
			startupEnabled := openAtLogin()
			row(label, "", func() {
				enabled := startupEnabled
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep enabled in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				ui.Switch(&enabled).Key("open-at-login").Label(label).OnClick(func() {
					err := setOpenAtLogin(enabled)
					a.startupFailed = err != nil
					if err != nil {
						log.Printf("launch at login: %v", err)
					}
					a.redraw()
				})
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.startupFailed {
				// 搜索结果按开关名称保留提示，且不会依赖系统错误的语言。
				block(label, func() {
					message := T("Could not change launch at login. Check Settings > Apps > Startup.")
					if runtime.GOOS == "darwin" {
						message = T("Could not change launch at login. Check System Settings > General > Login Items.")
					}
					ui.Text(message).Key("startup-error").Role(ui.RoleAlert).Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.RGB(184, 54, 54)), mygostyle.Margin(8, 16, 8, 16))
				})
			}
			row(T("Start in background at login"), T("Do not open the main window when the app starts at login"), func() {
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.LaunchAtLoginBackground in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				ui.Switch(&s.LaunchAtLoginBackground).Key("open-at-login-background").
					Label(T("Start in background at login")).Disabled(!startupEnabled).OnClick(func() {
					err := s.save()
					a.startupBackgroundFailed = err != nil
					if err != nil {
						s.LaunchAtLoginBackground = !s.LaunchAtLoginBackground
						log.Printf("save background startup setting: %v", err)
					}
					a.redraw()
				})
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.startupBackgroundFailed {
				block(T("Start in background at login"), func() {
					ui.Text(T("Could not save background startup setting. Try again.")).Key("startup-background-error").
						Role(ui.RoleAlert).Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.RGB(184, 54, 54)), mygostyle.Margin(8, 16, 8, 16))
				})
			}
		}
		// Only on macOS: elsewhere the icon is always in the notification
		// area.
		if runtime.GOOS == "darwin" {
			row(T("App Icon"), T("Shown in the menu bar, it opens the window again after you close it"), func() {
				labels := make([]string, len(appIcons))
				at := 0
				for i, ic := range appIcons {
					labels[i] = ic.label
					if ic.id == s.AppIcon {
						at = i
					}
				}
				if i, ok := choice("app-icon", T("App Icon"), labels, at); ok {
					s.AppIcon = appIcons[i].id
					a.changed()
					a.changeAppIcon()
				}
			})
		}
	})

	if (runtime.GOOS == "windows" || runtime.GOOS == "darwin") && a.globalShortcuts != nil {
		add("shortcuts", T("Shortcuts"), iconKeyboard, func(row settingsRow, block settingsBlock) {
			a.shortcutSettings(p, row, block)
		})
	}

	add("shares", T("Online Sharing"), iconLink, func(row settingsRow, block settingsBlock) {
		a.onlineShareSettings(p, row, block)
	})
	add("upload", T("Accounts & Upload"), iconVideo, func(row settingsRow, block settingsBlock) {
		a.uploadSettings(p, row, block)
	})
	// Only on macOS, the one with a notch player.
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.notch != nil {
		add("notch", T("Notch Player"), iconLaptop, func(row settingsRow, block settingsBlock) {
			row(T("Show the Notch Player"), T("A small player at the notch on top of the screen, which opens as the pointer rests on it"), func() {
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.Notch in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				if ui.Switch(&s.Notch).Key("notch").Label(T("Show the Notch Player")).Changed() {
					a.changed()
				}
			})
			row(T("Show Activity While Playing"), T("The cover and levels beside the notch, which can cover menu bar icons there"), func() {
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.NotchActivity in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				if ui.Switch(&s.NotchActivity).Key("activity").Label(T("Show Activity While Playing")).Disabled(!s.Notch).Changed() {
					a.changed()
				}
			})
			row(T("Keep It Showing Without a Notch"), T("When off, move the pointer to the top center of the screen to bring it up, without covering the menu bar"), func() {
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.NotchVirtual in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				if ui.Switch(&s.NotchVirtual).Key("virtual").Label(T("Keep It Showing Without a Notch")).Disabled(!s.Notch).Changed() {
					a.changed()
				}
			})
		})
	}

	add("playback", T("Playback"), iconVolume, func(row settingsRow, block settingsBlock) {
		settingsHeading(block, T("Sound and Quality"), iconVolume)
		row(T("Quality"), T("What's asked of plugins that have a choice, from the next song on"), func() {
			labels := make([]string, len(qualityLevels))
			at := 1
			for i, q := range qualityLevels {
				labels[i] = q.label
				if q.level == s.Quality {
					at = i
				}
			}
			if i, ok := choice("quality", T("Quality"), labels, at); ok {
				s.Quality = qualityLevels[i].level
				a.changed()
			}
		})
		row(T("Download Quality"), T("Default quality requested from plugins when downloading songs"), func() {
			labels := make([]string, len(downloadQualityLevels))
			at := 0
			for i, q := range downloadQualityLevels {
				labels[i] = q.label
				if q.level == s.DownloadQuality {
					at = i
				}
			}
			if i, ok := choice("download-quality", T("Download Quality"), labels, at); ok {
				s.DownloadQuality = downloadQualityLevels[i].level
				a.changed()
			}
		})
		folderDesc := strings.TrimSpace(s.DownloadDirectory)
		if folderDesc == "" {
			if sysDir := defaultSystemDownloadDir(); sysDir != "" {
				folderDesc = Tf("Default: %s", sysDir)
			} else {
				folderDesc = T("System downloads folder")
			}
		}
		row(T("Download Folder"), folderDesc, func() {
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if s.DownloadDirectory != "" && ui.Button(T("Reset")).Key("reset-download-folder").Clicked() {
					s.DownloadDirectory = ""
					a.changed()
				}
				ui.Button(T("Browse…")).Key("choose-download-folder").OnClick(func() {
					go func() {
						picked := pickDownloadFolder(a)
						if picked == "" {
							return
						}
						dir, err := downloadDir(picked)
						a.post(func() {
							if a.quitting {
								return
							}
							if err != nil {
								a.toast = T("Check the download location")
								return
							}
							s.DownloadDirectory = dir
							a.changed()
						})
					}()
				})
			})
		})
		row(T("Ask Before Downloading"), T("Choose folder and quality before each download; turn off to start immediately using defaults"), func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.PromptDownload in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&s.PromptDownload).Key("prompt-download").Label(T("Ask Before Downloading")).Changed() {
				a.changed()
			}
		})
		row(T("Download File Name"), T("Naming used for new single and batch downloads"), func() {
			labels := []string{"Artist - Title", "Title - Artist", "Title Only"}
			values := []string{"", downloadNameTitleArtist, downloadNameTitleOnly}
			at := 0
			for i, value := range values {
				if s.DownloadName == value {
					at = i
				}
			}
			if i, ok := choice("download-name", T("Download File Name"), labels, at); ok {
				s.DownloadName = values[i]
				a.changed()
			}
		})
		row(T("Save Lyrics With Downloads"), T("Save a matching LRC when available, using the source's timestamps"), func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.DownloadLyrics in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&s.DownloadLyrics).Key("download-lyrics").Label(T("Save Lyrics With Downloads")).Changed() {
				a.changed()
			}
		})
		row(T("Save Cover With Downloads"), T("Write the cover beside each download, named after the song and keeping the source's format"), func() {
			on := !s.DownloadCoverOff
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&on).Key("download-cover").Label(T("Save Cover With Downloads")).Changed() {
				s.DownloadCoverOff = !on
				a.changed()
			}
		})
		row(T("Download Tags"), T("MP3 and FLAC support song, artist, album and cover tags. Other formats keep their original tags."), func() {})
		row(T("Even Out Loudness"), T("Adjust each song's volume by what its plugin measured of it, for them to sound as loud as each other"), func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.Normalize in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&s.Normalize).Key("normalize").Label(T("Even Out Loudness")).Changed() {
				a.setPlayerVolume(a.volume)
				a.changed()
			}
		})
		a.playbackTransitionSettings(row, block)
		betterLyricsDescription := T("Share the current track, position and source lyrics on this computer")
		if a.betterLyricsStatus != "" {
			betterLyricsDescription = a.betterLyricsStatus
		}
		row(T("Share with BetterLyrics"), betterLyricsDescription, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.BetterLyricsIntegration in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&s.BetterLyricsIntegration).Key("betterlyrics").Label(T("Share with BetterLyrics")).Changed() {
				a.changed()
				a.setBetterLyricsIntegration()
			}
		})
		row(T("Allow BetterLyrics to Change Lyrics"), T("Save manually selected lyrics on this computer"), func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.BetterLyricsLyricsWrite in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&s.BetterLyricsLyricsWrite).Key("betterlyrics-write").
				Label(T("Allow BetterLyrics to Change Lyrics")).Disabled(!s.BetterLyricsIntegration).Changed() {
				a.changed()
				a.setBetterLyricsIntegration()
			}
		})
		row(T("Restore Current Song Lyrics"), T("Clear the manual choice and use the original source"), func() {
			hasOverride := a.betterLyricsOverrides != nil && a.pl != nil && a.pl.Current() != nil &&
				a.betterLyricsOverrides.Has(a.betterLyricsSongKey(*a.pl.Current()))
			ui.Button(T("Restore Current Song Lyrics")).Key("betterlyrics-clear").Disabled(!hasOverride).OnClick(func() {
				a.clearBetterLyricsOverride()
			})
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.anyCan("comments") {
			settingsHeading(block, T("Playback Content"), iconComment)
			row(T("Top Comments in Quiet Parts"), T("In intros, breaks and outros, a song's top comments show in place of the lyrics"), func() {
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.HotComments in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				if ui.Switch(&s.HotComments).Key("hot-comments").Label(T("Top Comments in Quiet Parts")).Changed() {
					a.changed()
				}
			})
		}
		settingsHeading(block, T("MV"), iconVideo)
		row(T("MV Background"), T("Show video in the MV tab. Reduce Motion keeps the lyrics and stops video loading."), func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.MVBackground in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&s.MVBackground).Key("mv-background").Label(T("MV Background")).Changed() {
				if !s.MVBackground {
					a.closeMV()
				}
				a.changed()
			}
		})
		row(T("Preferred MV Source"), T("Search and automatic matching try this source first; the other is the fallback when it has nothing playable."), func() {
			values := []string{string(mv.SourceNetease), string(mv.SourceBilibili)}
			labels := []string{T("NetEase Cloud Music"), T("Bilibili")}
			preferred := s.MVSource
			if preferred == "" {
				preferred = string(mv.SourceNetease)
			}
			at := slices.Index(values, preferred)
			if selected, ok := choice("mv-source", T("Preferred MV Source"), labels, at); ok {
				s.MVSource = values[selected]
				a.closeMV()
				a.changed()
			}
		})
		row(T("Find MVs Automatically"), T("When a song's MV page opens without an MV yet, pick the best match that agrees on title and length, or the first result of a search by song name. Uses the network."), func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.MVAutoMatch in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&s.MVAutoMatch).Key("mv-auto-match").Label(T("Find MVs Automatically")).Changed() {
				a.changed()
			}
		})
		account := T("Sign in to get higher quality MV streams.")
		if a.mvFromPlugin {
			account = T("Using the Bilibili plugin's sign-in.")
		} else if a.mvCredential != "" {
			account = T("Signed in.")
			if a.mvAccount != "" {
				account = Tf("Signed in as %s", a.mvAccount)
			}
		} else if a.mvPluginAvailable {
			account = T("The Bilibili plugin is signed in.")
		}
		row(T("Bilibili Account"), account, func() {
			if a.mvCredential != "" {
				pillButton(c.Key("mv-account-out"), nil, T("Sign Out"), p.hover.Over(p.bg), p.text).OnClick(func() {
					a.signOutMV()
				})
				return
			}
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				// 插件登录只作建议，用户点了才复用。
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				if a.mvPluginAvailable && pillButton(c.Key("mv-account-plugin"), nil, T("Use the plugin's sign-in"), p.hover.Over(p.bg), p.text).Clicked() {
					a.useMVPluginLogin()
				}
				pillButton(c.Key("mv-account-in"), nil, T("Sign In"), p.accent, p.onAccent).OnClick(func() {
					a.openMVLoginInline()
				})
			})
		})
		// 设置是独立窗口，登录内容在分组里展开，主窗口的弹窗看不到这里。
		block(T("Bilibili Account"), func() {
			if !a.mvLogin.open || !a.mvLogin.inline {
				return
			}
			ui.Column().Style(mygostyle.Padding(12, 16), mygostyle.Gap(10)).Children(func() {
				a.mvLoginBody(p, T("Done"), func() {
					a.mvLogin.open, a.mvLogin.inline = false, false
				})
			})
		})
		row(T("MV Quality Limit"), T("Actual quality depends on the video and your sign-in status."), func() {
			levels := []int{480, 720, 1080}
			labels := []string{"480p", "720p", "1080p"}
			at := slices.Index(levels, a.mvQualityOptions().Limit())
			if selected, ok := choice("mv-quality", T("MV Quality Limit"), labels, at); ok {
				s.MVQuality = levels[selected]
				a.closeMV()
				a.changed()
			}
		})
		row(T("Prefer 60 fps for MV"), T("Choose the higher frame rate when the same resolution offers both."), func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.MV60FPS in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&s.MV60FPS).Key("mv-60fps").Label(T("Prefer 60 fps for MV")).Changed() {
				a.closeMV()
				a.changed()
			}
		})
		row(T("MV Scale"), T("Zoom the MV background. Drag the video to reposition it."), func() {
			a.mvSettingSlider("mv-scale", T("MV Scale"), &s.MVScale, 100, 220)
		})
		row(T("MV Blur"), T("Soften the moving background."), func() {
			a.mvSettingSlider("mv-blur", T("MV Blur"), &s.MVBlur, 0, 16)
		})
		row(T("MV Brightness"), T("Adjust the MV background brightness."), func() {
			a.mvSettingSlider("mv-brightness", T("MV Brightness"), &s.MVBrightness, 60, 140)
		})
		row(T("MV Overlay"), T("Darken the MV background behind its controls."), func() {
			a.mvSettingSlider("mv-overlay", T("MV Overlay"), &s.MVOverlay, 0, 60)
		})
		row(T("Hide MV Lyrics"), T("Show the video without lyrics on the MV page."), func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.MVHideLyrics in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&s.MVHideLyrics).Key("mv-hide-lyrics").Label(T("Hide MV Lyrics")).Changed() {
				a.changed()
			}
		})
		row(T("Reset MV Position"), T("Return the MV background to the center."), func() {
			// TODO(mygo 1.0): this handler changes s.MVPanX, s.MVPanY, a.mv.pan, a.mv.panKey, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button(T("Reset")).Key("reset-mv-position").OnClick(func() {
				s.MVPanX, s.MVPanY = 0, 0
				a.mv.pan = ui.Point{}
				a.mv.panKey = a.mv.key
				a.changed()
			})
		})
	})

	add("ai", T("AI"), iconSparkles, func(row settingsRow, block settingsBlock) {
		a.aiSettings(p, s, row, block)
	})

	add("cache", T("Cache"), iconDatabase, func(row settingsRow, block settingsBlock) {
		row(T("Song Cache"), Tf("Songs from elsewhere are kept here to play again at once, without the network. %s", a.cacheUsage()), func() {
			labels := make([]string, len(cacheLimits))
			at := 2
			for i, l := range cacheLimits {
				labels[i] = l.label
				if l.mb == s.CacheMB {
					at = i
				}
			}
			if i, ok := choice("cache", T("Song Cache"), labels, at); ok {
				s.CacheMB = cacheLimits[i].mb
				a.changed()
				a.applyCacheLimit()
			}
		})
		row(T("Clear the Cache"), T("Delete all the songs kept here"), func() {
			ui.Button(T("Clear")).Key("clear-cache").Disabled(a.cacheUsed <= 0).OnClick(func() {
				a.clearCache()
			})
		})
	})

	if a.captionsShown() && a.anyCan("shows") {
		add("podcasts", T("Podcasts"), iconPodcast, func(row settingsRow, block settingsBlock) { a.captionSettings(row) })
	}

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.canReportPlay() {
		add("playreport", T("Playback Reporting"), iconGlobe, func(row settingsRow, block settingsBlock) {
			row(T("Report Plays to the Source"), T("Let a plugin tell its service how much of a song you heard, so it shows in your listening history there. What's sent is the track and how long it played."), func() {
				on := !s.PlayReportOff
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				if ui.Switch(&on).Key("play-report").Label(T("Report Plays to the Source")).Changed() {
					s.PlayReportOff = !on
					a.changed()
				}
			})
			for _, lib := range a.libs {
				if !lib.src.Can("played") && !lib.src.Can("stopped") {
					continue
				}
				name := lib.src.Info().Name
				row(name, T("Report plays from this source"), func() {
					on := !slices.Contains(s.PlayReportOffSources, lib.id)
					// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
					// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
					// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
					if ui.Switch(&on).Key("play-report-" + lib.id).Label(name).Disabled(s.PlayReportOff).Changed() {
						if on {
							s.PlayReportOffSources = slices.DeleteFunc(s.PlayReportOffSources, func(id string) bool { return id == lib.id })
						} else {
							s.PlayReportOffSources = append(s.PlayReportOffSources, lib.id)
						}
						a.changed()
					}
				})
			}
		})
	}

	add("playstats", T("Listening Stats"), iconCharts, func(row settingsRow, block settingsBlock) {
		row(T("Record Listening on This Device"), T("Keep a local record of what you play, for stats and export. It stays on this device and is never uploaded."), func() {
			on := !s.PlayStatsOff
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&on).Key("play-stats").Label(T("Record Listening on This Device")).Changed() {
				s.PlayStatsOff = !on
				a.changed()
			}
		})
		row(T("Export Listening Stats"), T("Save every play as JSON or CSV, or copy a prompt for an AI annual report."), func() {
			ui.Row().Style(mygostyle.Gap(8)).Children(func() {
				ui.Button(T("JSON")).Key("export-play-stats").OnClick(func() {
					a.exportPlayStats()
				})
				ui.Button(T("CSV")).Key("export-play-stats-csv").OnClick(func() {
					a.exportPlayStatsCSV()
				})
				ui.Button(T("Copy AI Prompt")).Key("copy-play-stats-prompt").OnClick(func() {
					a.copyStatsPrompt()
				})
			})
		})
		row(T("Clear Listening Stats"), T("Delete every play recorded on this device. This can't be undone."), func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.clearStatsConfirm {
				ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(T("Clear all listening history?")).Style(mygostyle.FontSize(12), mygostyle.TextColor(p.muted))
					ui.Button(T("Cancel")).Key("clear-stats-cancel").OnClick(func() {
						a.clearStatsConfirm = false
						a.redraw()
					})
					ui.Button(T("Clear")).Key("clear-stats-confirm").OnClick(func() {
						a.clearPlayStats()
					})
				})
				return
			}
			// TODO(mygo 1.0): this handler changes a.clearStatsConfirm, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button(T("Clear")).Key("clear-play-stats").OnClick(func() {
				a.clearStatsConfirm = true
				a.redraw()
			})
		})
	})

	add("experiments", T("Experiments"), iconFlask, func(row settingsRow, block settingsBlock) {
		row(T("Smoke on the Progress Bar"), T("The progress bar turns into a light trailing smoke, moving with the music. Uses a little more power."), func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.Smoke in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&s.Smoke).Key("smoke").Label(T("Smoke on the Progress Bar")).Changed() {
				a.changed()
			}
		})
		row(T("Fog Backdrop"), T("Now Playing's backdrop turns into fog in the cover's colors, rising with the bass. Still being polished; uses a little more power."), func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.Fog in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&s.Fog).Key("fog").Label(T("Fog Backdrop")).Changed() {
				a.changed()
			}
		})
		row(T("Grow From the Cover"), T("Now Playing opens out of the cover in the player bar and shrinks back into it, rather than sliding up from the bottom"), func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.GrowFromCover in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&s.GrowFromCover).Key("grow-from-cover").Label(T("Grow From the Cover")).Changed() {
				a.changed()
			}
		})
	})

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.updates {
		add("updates", T("Updates"), iconRefresh, func(row settingsRow, block settingsBlock) {
			desc := T("Check for a new version once a day")
			if t := lastUpdateCheck(); !t.IsZero() {
				desc = Tf("Check for a new version once a day. Last checked: %s", i18n.Ago(t, time.Now()))
			}
			row(T("Check for Updates Automatically"), desc, func() {
				on := updateChecks()
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				if ui.Switch(&on).Key("update-checks").Label(T("Check for Updates Automatically")).Changed() {
					setUpdateChecks(on)
				}
			})
			row(T("Download and Install Automatically"), T("Download new versions in the background, to take effect the next time the app opens"), func() {
				on := updateDownloads()
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				if ui.Switch(&on).Key("update-downloads").Label(T("Download and Install Automatically")).Disabled(!updateChecks()).Changed() {
					setUpdateDownloads(on)
				}
			})
			row(T("Update Plugins Automatically"), T("Install new versions of plugins from GitHub in the background. Updates wait for playback to stop, and ones that ask for new permissions wait for you."), func() {
				on := !s.PluginAutoUpdateOff
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				if ui.Switch(&on).Key("plugin-auto-update").Label(T("Update Plugins Automatically")).Changed() {
					s.PluginAutoUpdateOff = !on
					a.changed()
				}
			})
			row(Tf("Current Version %s", mygo.App.Version()), "", func() {
				ui.Button(T("Check for Updates")).Key("check-updates").OnClick(func() {
					checkForUpdates()
				})
			})
		})
	}
	// 分类只重排导航，页面和控件的稳定键保持不变，搜索结果也沿用同一顺序。
	slices.SortStableFunc(sections, func(first, second settingsSection) int { return first.group - second.group })
	return sections
}

// anyCan reports whether any source does what's named.
func (a *app) anyCan(what string) bool {
	for _, lib := range a.libs {
		if lib.can(what) {
			return true
		}
	}
	return false
}

// revealFolder shows a folder in the file manager, making it if need be;
// tests replace it.
var revealFolder = func(dir string) {
	os.MkdirAll(dir, 0o755)
	mygo.Shell.OpenPath(dir)
}

// setupNotice says what a plugin that needs setting up wants: what it said, or
// else the settings still empty, or else only that it does. A plugin may need
// something no field holds, such as a program installed or allowed, so the
// fields alone aren't the answer.
func setupNotice(lib *library, info music.Info) string {
	if lib.setupReason != "" {
		return lib.setupReason
	}
	var empty []string
	for _, st := range info.Settings {
		if strings.TrimSpace(lib.src.Setting(st.Key)) == "" {
			empty = append(empty, st.Label)
		}
	}
	if len(empty) > 0 {
		return Tf("Fill in %s for it to work", strings.Join(empty, ", "))
	}
	return Tf("%s needs setting up first", lib.name())
}

// pluginEnabled reports whether a plugin is on.
func (a *app) pluginEnabled(lib *library) bool { return slices.Contains(a.libs, lib) }

// pluginSwitch turns a plugin on or off; the last one on stays.
func (a *app) pluginSwitch(lib *library) {
	on := a.pluginEnabled(lib)
	last := on && len(a.libs) == 1
	// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if ui.Switch(&on).Key("enabled").Label(Tf("Enable %s", lib.name())).Disabled(last).Changed() {
		a.setPluginEnabled(lib, on)
	}
}

// guarded is a source with permissions: a plugin.
type guarded interface {
	Permissions() plugin.Permissions
	Granted() bool
	Grant(on bool) error
}

// programsWarning says which programs a plugin wants to start, before the
// listener lets it.
func programsWarning(programs plugin.Programs) string {
	if programs.Any() {
		return T("This plugin wants to start programs, which can do anything you can. Only allow it if you trust it.")
	}
	return Tf("This plugin wants to start %s, which can do anything you can. Only allow it if you trust it.", strings.Join(programs, ", "))
}

// grantPrograms changes the choice off the main thread, as the plugin starts
// over for it, and has the source load again with what it can do now.
func (a *app) grantPrograms(lib *library, g guarded, on bool) {
	go func() {
		err := g.Grant(on)
		a.post(func() {
			if err != nil {
				a.actionFailed(lib, err, T("Couldn't change that"), "Permissions")
				return
			}
			a.sourceResult(lib, "Permissions", err)
			// Starting programs may be what it needed setting up for.
			lib.needsSetup, lib.askedSetup, lib.setupReason = false, false, ""
			if a.pl != nil {
				a.pl.InvalidateSource(lib.id)
			}
			a.invalidateDownloads(lib.id)
			if a.pluginEnabled(lib) {
				a.libraryChanged(lib)
			} else {
				a.redraw()
			}
		})
	}()
}

// sourceSetting draws the control a source asks for, falling back to a text
// field saved on submission or blur for legacy or unsupported metadata.
func (a *app) sourceSetting(lib *library, st music.Setting, p palette) {
	if a.typedSourceSetting(lib, st, p) {
		return
	}
	key := lib.id + "\x00" + st.Key
	text := a.settingText[key]
	if text == nil {
		v := lib.src.Setting(st.Key)
		text = &v
		a.settingText[key] = text
	}
	ui.Column().Style(mygostyle.Gap(4)).Children(func() {
		ui.Text(st.Label).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(500))
		in := ui.TextInput(text).Key("value").Style(mygostyle.AlignSelf(mygostyle.Start), mygostyle.Width(320), mygostyle.MaxWidth(mygostyle.Percent(100)), mygostyle.FontSize(13)).Label(st.Label)
		// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
		if in.Submitted() || !in.Focused() && *text != a.pendingSetting(lib, st.Key) {
			a.keepSetting(lib, st.Key, *text)
		}
		if st.Help != "" {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(st.Help).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(p.muted), mygostyle.LineHeight(1.4))
		}
		if st.Link != "" {
			ui.RichText(func() { ui.Link(st.Link, st.Link) }).Style(mygostyle.FontSize(11.5))
		}
	})
}

// keepSetting gives a source a setting, off the main thread, and loads anew
// what it may now be able to show.
func (a *app) keepSetting(lib *library, key, value string) {
	a.saveSetting(lib, key, value, nil)
}

type settingWrite struct{ value string }

// pendingSetting includes a queued edit, even before the source starts saving it.
func (a *app) pendingSetting(lib *library, key string) string {
	if pending := a.settingPending[lib.id+"\x00"+key]; pending != nil {
		return pending.value
	}
	return lib.src.Setting(key)
}

// saveSetting runs completion on the main thread. Typed controls suppress
// duplicate writes themselves and must be able to retry a failed persistence
// or plugin callback even if SetSetting already changed the in-memory value.
func (a *app) saveSetting(lib *library, key, value string, done func(error)) {
	if done == nil && a.pendingSetting(lib, key) == value {
		return
	}
	if a.settingPending == nil {
		a.settingPending = map[string]*settingWrite{}
	}
	pendingKey := lib.id + "\x00" + key
	pending := &settingWrite{value: value}
	a.settingPending[pendingKey] = pending
	// SetSetting persists the whole source map. Keep UI writes in initiation
	// order so controls cannot race the same settings.json temporary file.
	if a.settingSaves == nil {
		a.settingSaves = map[*library]<-chan struct{}{}
	}
	previous := a.settingSaves[lib]
	finished := make(chan struct{})
	a.settingSaves[lib] = finished
	go func() {
		if previous != nil {
			<-previous
		}
		err := lib.src.SetSetting(key, value)
		close(finished)
		a.post(func() {
			if a.settingSaves[lib] == finished {
				delete(a.settingSaves, lib)
			}
			if a.settingPending[pendingKey] == pending {
				delete(a.settingPending, pendingKey)
			}
			if done != nil {
				done(err)
			}
			if err != nil {
				a.toast = Tf("Couldn't keep the setting: %s", err.Error())
				return
			}
			wasNeedsSetup := lib.needsSetup
			lib.needsSetup, lib.askedSetup, lib.setupReason = false, false, ""
			if wasNeedsSetup && a.pl != nil {
				a.pl.InvalidateSource(lib.id)
			}
			a.libraryChanged(lib)
			a.loadAccount(lib)
		})
	}()
}

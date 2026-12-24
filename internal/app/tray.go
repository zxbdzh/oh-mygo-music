package app

import (
	_ "embed"
	"log"
	"runtime"

	"github.com/egoist/mygo"
)

// The app's icon in the menu bar on macOS, as the settings choose
// (appIcons), and always in the notification area on Windows and Linux.
// While it shows, closing the window leaves the music playing there, until
// the listener quits; the icon opens the window again.

// macOS 菜单栏只用无底板的字形遮罩，由系统按明暗着色。
//
//go:embed tray/tray-template.png
var trayTemplate []byte

// 托盘、侧栏和回顾卡共用小尺寸版，避免缩小标准字形后丢失细线。
//
//go:embed tray/tray.png
var smallBrandPNG []byte

// appIcons are where the app's icon shows on macOS, with their names: the
// Dock and the menu bar, the Dock alone, or the menu bar alone.
var appIcons = []struct{ id, label string }{
	{"dock-and-menubar", N("Dock and Menu Bar")},
	{"dock", N("Dock Only")},
	{"menubar", N("Menu Bar Only")},
}

// showsTray tells whether the app's icon shows in the menu bar or the
// notification area.
func showsTray(s settings) bool {
	return runtime.GOOS != "darwin" || s.AppIcon != "dock"
}

// activationPolicy is macOS's for the settings: no Dock icon for the menu
// bar alone, unless a window is open, so the listener can switch to it
// with Command-Tab and the app's menu shows.
func activationPolicy(s settings, windowOpen bool) mygo.ActivationPolicy {
	if s.AppIcon == "menubar" && !windowOpen {
		return mygo.ActivationPolicyAccessory
	}
	return mygo.ActivationPolicyRegular
}

// 主窗口最小化时也算打开，刘海播放器不计入。
func (a *app) windowOpen() bool {
	return a.win != nil && (a.win.IsVisible() || a.win.IsMinimized())
}

// syncDock shows or hides the Dock icon, as the settings and the open
// windows say.
func (a *app) syncDock() {
	if runtime.GOOS == "darwin" {
		mygo.App.SetActivationPolicy(activationPolicy(a.settings, a.windowOpen()))
	}
}

// changeAppIcon shows the app's icon where the settings now say, as the
// listener chose another place for it.
func (a *app) changeAppIcon() {
	a.startupTray = false
	a.syncDock()
	a.applyTray()
}

// applyTray adds or removes the icon in the menu bar or notification area,
// as the settings say.
func (a *app) applyTray() {
	switch show := a.startupTray || showsTray(a.settings); {
	case show && a.tray == nil:
		icon, template := smallBrandPNG, false
		menu := a.trayMenu()
		if runtime.GOOS == "darwin" {
			icon, template = trayTemplate, true
			// macOS 绑定菜单后会拦截左键，菜单改由右键临时显示。
			menu = nil
		}
		t, err := mygo.NewTray(mygo.TrayOptions{ID: "mygo-music", Icon: icon, IconIsTemplate: template, ToolTip: mygo.App.Name(), Menu: menu})
		if err != nil {
			log.Println("tray:", err)
			return
		}
		t.OnClick(a.showMain)
		if runtime.GOOS == "darwin" {
			t.OnRightClick(func() {
				t.SetMenu(a.trayMenu())
				t.PopUpMenu()
				t.SetMenu(nil)
			})
		}
		a.tray = t
	case !show && a.tray != nil:
		a.tray.Destroy()
		a.tray = nil
	}
}

// refreshTray gives the icon its menu anew, as in another language.
func (a *app) refreshTray() {
	if a.tray != nil && runtime.GOOS != "darwin" {
		a.tray.SetMenu(a.trayMenu())
	}
}

// trayMenu is the icon's menu: the window, the player's controls,
// settings, updates, and quitting.
func (a *app) trayMenu() *mygo.Menu {
	run := func(fn func()) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) {
			fn()
			a.redraw()
		}
	}
	// In front, as from the menu bar alone, where the app may not be.
	front := func(fn func()) func() {
		return func() {
			mygo.App.Focus()
			fn()
		}
	}
	name := mygo.App.Name()
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: Tf("Open %s", name), Click: run(a.showMain)},
		mygo.Separator(),
		{Label: T("Play/Pause"), Click: run(func() { a.pl.TogglePlay() })},
		{Label: T("Next"), Click: run(func() { a.pl.Next() })},
		{Label: T("Previous"), Click: run(func() { a.pl.Prev() })},
		{Label: T("Like/Unlike"), Click: run(a.likeCurrent)},
		mygo.Separator(),
		{Label: T("Settings…"), Click: run(front(a.openSettings))},
		{Label: T("Check for Updates…"), Click: run(front(checkForUpdates))},
		mygo.Separator(),
		{Label: Tf("Quit %s", name), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
}

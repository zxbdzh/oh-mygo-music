package app

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

const stageControlsDelay = 2 * time.Second

type stageControlState struct {
	active, over, wake, shown bool
	keyboard, popup, overlay  bool
	fullScreen                bool
	x, y                      float32
	until, keyUntil           time.Time
}

func (a *app) stageControlTop() float32 {
	if a.stageControls.fullScreen {
		return 0
	}
	return topBar()
}

func (a *app) setStageFullScreen(full bool) {
	a.stageControls.fullScreen = full
	a.stageControls.wake = true
	if a.win != nil {
		a.win.SetFullScreen(full)
	}
}

func (a *app) toggleStageFullScreen() {
	a.setStageFullScreen(!a.stageControls.fullScreen)
}

func (a *app) stageBack() {
	switch {
	case a.stagePanelOpen:
		a.stagePanelOpen = false
	case a.stageWeb.settingsOpen:
		a.stageWeb.settingsOpen = false
	case a.stageControls.fullScreen:
		a.setStageFullScreen(false)
	default:
		a.nowPlaying = false
	}
	a.stageControls.wake = true
}

func (a *app) updateStageControls(root ui.Element) {
	c := ui.Current()
	s := &a.stageControls
	active := a.nowPlaying && a.npPane == paneStage && a.pl.Current() != nil
	overlay := a.stagePanelOpen || a.stageWeb.settingsOpen || a.volumeOpen || a.speedOpen || a.voiceOpen ||
		a.sleep.open || a.playbackDetailsOpen
	if s.overlay && !overlay {
		// 面板或弹出层关闭后，让仍停在控件附近的指针再获得一个完整展示周期。
		s.wake = true
	}
	s.overlay = overlay
	if !active {
		if s.fullScreen {
			a.setStageFullScreen(false)
		}
		*s = stageControlState{}
		return
	}
	if a.win != nil {
		s.fullScreen = a.win.IsFullScreen()
	}
	x, y, over := root.PointerPosition()
	if over && (!s.active || !s.over || x != s.x || y != s.y) {
		s.wake = true
		s.keyboard = false
	}
	s.active, s.over, s.x, s.y = true, over, x, y
	if s.wake {
		s.until = c.Now().Add(stageControlsDelay)
		s.wake = false
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	_, height := sz.Width, sz.Height
	// 控件和打开的浮层保留操作时间，歌词区的静止指针不阻止收起。
	hover := s.shown && over && (y < topBar()+npTabsHeight+16 || y > height-110)
	s.keyboard = s.keyboard && c.Now().Before(s.keyUntil)
	hold := hover || s.keyboard || s.popup || a.npScrub.held || a.npScrub.active ||
		a.stagePanelOpen || a.stageWeb.settingsOpen || a.volumeOpen || a.speedOpen || a.voiceOpen ||
		a.sleep.open || a.playbackDetailsOpen
	s.popup = false
	if hold {
		s.until = c.Now().Add(stageControlsDelay)
	}
	// TODO(mygo 1.0): c.WindowHidden() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	s.shown = !c.WindowHidden() && c.Now().Before(s.until)
	if s.shown && !hold {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(s.until.Sub(c.Now()))
	}
	root.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputPointerDown:
			s.wake, s.keyboard = true, false
		case ui.InputKeyDown:
			// 只让键盘导航延长控件显示，鼠标点进度条不锁定常显。
			if ev.Key == ui.KeyTab || ev.Key == ui.KeyUp || ev.Key == ui.KeyDown ||
				ev.Key == ui.KeyLeft || ev.Key == ui.KeyRight {
				s.keyboard = true
				s.keyUntil = c.Now().Add(stageControlsDelay)
				// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
				c.After(stageControlsDelay)
			}
		}
	})
}

func (a *app) stageControlMenu(button ui.Element, build func(*ui.Menu)) ui.Element {
	// 持有展开状态才能在菜单跨出控件区域时继续显示播控，并在关闭后恢复倒计时。
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	open := ui.Local(button, "stage-menu-open", func() bool { return false })
	p := a.pal
	button = button.PopoverMenuButton(build, ui.PopoverMenuButtonOptions{Open: open, Panel: func(panel ui.Element) {
		// 弹层用控件底色和比发丝线更清楚的描边，浅色外观下不再与白色面板同色、看不出边界；
		// 字距跟着收紧，和面板里标题的排版一致，标签不再显得松散。
		edge := p.muted.Alpha(.4)
		if p.dark {
			edge = p.muted.Alpha(.25)
		}
		panel.Style(style.Background(p.sidebar)).Border(1, edge).LetterSpacing(-0.3)
	}})
	if *open {
		a.stageControls.popup = true
	}
	return button
}

func stageControlFade(e ui.Element, shown bool) ui.Element {
	target := float32(0)
	if shown {
		target = 1
	}
	fade := e.AnimateTo("stage-controls", target, ui.Animation{Duration: 200 * time.Millisecond, NonMotion: true})
	e.Style(ui.LiveOpacity(fade))
	if fade <= 0.001 {
		e.Invisible()
	} else {
		// 淡入淡出期间保留原生命中区域，完全收起后再把操作交还网页。
		e.HandleInput(func(ui.InputEvent) bool { return false })
	}
	return e
}

func (a *app) stageControlLayers(tr *music.Track, art *artwork, accent style.Color, w float32) {
	c := ui.Current()
	shown := a.stageControls.shown
	bg := a.stagePalette.ink.bg
	if bg.A == 0 {
		bg = style.Hex("#0b0b0d")
	}
	controlTop := a.stageControlTop()
	height := controlTop + npTabsHeight + 24
	// TODO(mygo 1.0): .Height(height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	top := stageControlFade(ui.Column().Key("stage-controls-top").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(height)).PassThrough(true), shown)
	top.Draw(func(p *ui.Painter, r ui.Rect) {
		p.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: bg.Alpha(.97), At: 0}, {Color: bg.Alpha(.95), At: .78}, {Color: bg.Alpha(0), At: 1},
		}}, 0)
	}).Children(func() {
		if !a.stageControls.fullScreen {
			a.npClose(true, false)
		}
		npTabsRowAt(w, controlTop).Children(func() {
			a.paneTabs()
			a.stageStyleButton()
			a.stageLanguageButton()
			a.stageExportButton()
			a.lyricTimingButton(tr)
		})
		icon, label := iconFullScreen, T("Enter Full Screen")
		if a.stageControls.fullScreen {
			icon, label = iconExitFullScreen, T("Exit Full Screen")
		}
		left := float32(20)
		// TODO(mygo 1.0): c.TitleBar() returns a ui.Reader[ui.TitleBar] in 1.0: read it with Get in a binding to follow it
		if bar := c.TitleBar(); bar.Left > 0 {
			left = bar.Left + 12
		}
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		iconButton(icon, 18, a.stagePalette.ink.primary, label).Key("stage-fullscreen").
			Style(style.Position(style.Absolute), style.Top(max(4, (topBar()-32)/2)), style.Left(left), style.Width(32), style.Height(32)).Tooltip(label + " (F11)").
			OnClick(a.toggleStageFullScreen)
	})
	// 播控独立浮在画面上，容器本身接收原生输入，网页不能遮住按钮间的空隙。
	// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
	stageControlFade(ui.Column().Key("stage-controls-bottom").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0)), shown).
		HandleInput(func(ui.InputEvent) bool { return false }).
		Children(func() { a.stageBar(tr, art, accent) })
}

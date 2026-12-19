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
	popup, overlay            bool
	fullScreen                bool
	x, y                      float32
	until                     time.Time
}

func (a *app) playingToolsHeight() float32 {
	if a.stageControls.fullScreen {
		return 46
	}
	return max(topBar(), 62)
}

func (a *app) stageControlsReady() bool {
	return !a.stageWeb.open || a.stageWeb.failed || a.stageWeb.presented
}

func (a *app) setStageFullScreen(full bool) {
	a.stageControls.fullScreen = full
	bump(a.settingsRev)
	a.stageControls.wake = true
	if a.win != nil {
		a.win.SetFullScreen(full)
	}
}

func (a *app) toggleStageFullScreen() {
	a.setStageFullScreen(!a.stageControls.fullScreen)
}

func (a *app) stageBack() {
	if a.closeNowPlayingDrawer() {
		return
	}
	switch {
	case a.stagePanelOpen.Peek() && a.stageTrial != nil && a.stageTrial.expanded:
		a.stageTrial.expanded = false
		bump(a.stageTrialRev)
	case a.stagePanelOpen.Peek():
		a.stagePanelOpen.Set(false)
	case a.stageWeb.settingsOpen:
		a.stageWeb.settingsOpen = false
		bump(a.webStageRev)
	case a.stageControls.fullScreen:
		a.setStageFullScreen(false)
	default:
		a.nowPlaying.Set(false)
	}
	a.stageControls.wake = true
}

func (a *app) updateStageControls(root ui.Element) {
	c := ui.Current()
	s := &a.stageControls
	visible := ensureSignal(&a.controlsVisible)
	popup := ensureSignal(&a.controlsPopup)
	var cancel func()
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	ui.OnCleanup(func() {
		a.stageWeb.onPointer = nil
		stop()
	})
	// 弹层和进度拖动期间保留控件，离开控制区后重新计算隐藏时间。
	// 到点的回调里还要用它续期，所以先声明后赋值。
	var wake func()
	wake = func() {
		stop()
		s.wake = false
		s.until = c.Now().Add(stageControlsDelay)
		s.shown = !c.WindowHidden().Peek()
		visible.Set(s.shown)
		if !s.shown || s.over || popup.Peek() || s.overlay || ensureSignal(&a.barScrub.held).Peek() {
			return
		}
		cancel = c.After(stageControlsDelay, func() {
			// 进度条自己监听指针移动（预览歌词），舞台根节点收不到条上的移动：停在条上就不收起。
			if a.barScrub.over {
				wake()
				return
			}
			s.shown = false
			visible.Set(false)
		})
	}
	// WebView 自己接收指针，事件不会冒泡到原生根节点。每次移动都须续期。
	a.stageWeb.onPointer = func() {
		if s.active {
			s.over = false
			wake()
		}
	}
	overControls := func(y float32) bool {
		return y < a.playingToolsHeight()+16 || y > c.Size().Peek().Height-playerBarHeight-16
	}
	root.OnPointerMove(func(x, y float32) {
		if !s.active || x == s.x && y == s.y {
			return
		}
		s.x, s.y = x, y
		s.over = overControls(y)
		wake()
	}).OnHover(func(in bool) {
		if s.active && !in && s.over {
			s.over = false
			wake()
		}
	})
	root.ObserveInput(func(ev ui.InputEvent) {
		if !s.active {
			return
		}
		if ev.Kind == ui.InputPointerUp {
			// 拖动中指针由滑块捕获，松手时再核对是否仍在控件区。
			s.over = overControls(ev.Y)
		}
		if ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputPointerUp || ev.Kind == ui.InputKeyDown {
			wake()
		}
	})
	// 输入处理只绑定一次，退出舞台时再撤销预约，不在构建控件时改写可见性。
	type visibility struct{ active, overlay, held, hidden bool }
	ui.Watch(func() visibility {
		active := a.nowPlaying.Get() && a.npPane.Get() == paneStage && a.ps.track.Get() != nil
		if !active {
			return visibility{}
		}
		a.webStageRev.Get()
		overlay := a.stagePanelOpen.Get() || a.npDrawer.Get() != 0 || a.stageWeb.settingsOpen || a.volumeOpen.Get() || a.speedOpen.Get() || a.voiceOpen.Get() ||
			ensureSignal(&a.sleep.open).Get() || a.playbackDetailsOpen
		return visibility{true, overlay, popup.Get() || ensureSignal(&a.barScrub.held).Get(), c.WindowHidden().Get()}
	}, func(state, prev visibility) {
		if !state.active {
			stop()
			if s.fullScreen {
				a.setStageFullScreen(false)
			}
			*s = stageControlState{}
			visible.Set(false)
			return
		}
		if a.win != nil {
			s.fullScreen = a.win.IsFullScreen()
		}
		s.active, s.overlay = true, state.overlay
		// 初次进入等待指针移动，关掉弹窗或结束拖动后重新计时。
		if s.wake || s.shown || state.held || prev.held || prev.overlay || state.hidden || prev.hidden {
			wake()
		}
	})
}

func (a *app) stageControlMenu(button ui.Element, build func(*ui.Menu)) ui.Element {
	// 持有展开状态才能在菜单跨出控件区域时继续显示播控，并在关闭后恢复倒计时。
	open := ui.NewSignal(false)
	p := a.pal
	edge := p.muted.Alpha(.4)
	if p.dark {
		edge = p.muted.Alpha(.25)
	}
	button = button.PopoverMenuButton(build, ui.PopoverMenuButtonOptions{Open: open,
		Panel: style.Of(style.Background(p.sidebar), style.BorderWidth(1), style.BorderColor(edge), style.LetterSpacing(-0.3))})
	a.holdStageControls(open)
	return button
}

// 临时弹层随播放页卸载，换歌或切页时也必须解除对自动收起的阻止。
func (a *app) holdStageControls(open *ui.Signal[bool]) {
	if !a.nowPlaying.Peek() || a.npPane.Peek() != paneStage {
		return
	}
	ui.Watch(open.Get, func(on, _ bool) {
		if on {
			popup := ensureSignal(&a.controlsPopup)
			popup.Set(true)
			ui.OnCleanup(func() { popup.Set(false) })
		}
	})
}

func stageControlFade(e ui.Element) ui.Element {
	return e.Style(style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)), ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 200 * time.Millisecond, NonMotion: true}}))
}

func (a *app) stageControlLayers(tr *music.Track) {
	shown := ensureSignal(&a.controlsVisible)
	// 收起后卸载控件，避免透明按钮继续接收操作或出现在无障碍树中。
	ui.Show(shown, func() {
		bg := a.stagePalette.ink.bg
		if bg.A == 0 {
			bg = style.Hex("#0b0b0d")
		}
		height := a.playingToolsHeight() + 24
		top := stageControlFade(ui.Column().Key("stage-controls-top").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(height)).PassThrough(true))
		top.Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: bg.Alpha(.97), At: 0}, {Color: bg.Alpha(.95), At: .78}, {Color: bg.Alpha(0), At: 1},
			}}, 0)
		}).Children(func() {
			a.nowPlayingTools(tr, paneStage, false)
		})
	})
}

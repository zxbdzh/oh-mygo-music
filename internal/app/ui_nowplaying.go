package app

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

var white = mygostyle.RGB(255, 255, 255)

// readingInk 返回普通播放页正文的墨色：背景压暗后用白，压暗后仍偏亮时用深墨。舞台、MV 和封面墙始终用白。
func (a *app) readingInk() mygostyle.Color {
	if a.readingLight() {
		return mygostyle.RGB(20, 22, 26)
	}
	return white
}

// npSpring is how Now Playing comes and goes, sliding or growing out of the
// player bar's cover and shrinking back into it, and how it springs back
// from a pull too short to close it.
var npSpring = ui.SpringOptions{Duration: 320 * time.Millisecond}

// npFade is how Now Playing comes and goes while the desktop asks for less
// motion: it fades, in place.
var npFade = ui.Animation{Duration: 200 * time.Millisecond, NonMotion: true}

func (a *app) syncNPWindowButtons(open bool) {
	buttons := mygo.ThemeSystem
	if open {
		buttons = mygo.ThemeDark
		if a.stageChromeLight() {
			buttons = mygo.ThemeLight
		}
	}
	if a.win != nil && a.npWindowTheme != buttons {
		a.npWindowTheme = buttons
		a.win.SetWindowButtonsTheme(buttons)
	}
}

// npAtRest reports whether Now Playing showed at rest: all open, with
// nothing pulling on it, or all gone.
func (a *app) npAtRest(open bool) bool {
	if open {
		return a.npT.Get() >= 1 && a.npShift.Get() == 0 && !a.npHeld.Get()
	}
	return a.npT.Get() <= 0
}

type pullSample struct {
	at time.Time
	y  float32
}

// nowPlayingLayer holds Now Playing over the whole window. It slides up
// from below the window as it opens, as it is, and back down out of it as
// it closes; with less motion, it only fades. Growing out of the cover, an
// experiment the listener turns on, it grows out of the cover in the
// player bar as it opens, a card that takes the window, the cover flying
// out of the bar to its place, and shrinks back into it as it closes.
// Pulled down, it follows the pointer, growing out of the cover smaller and
// rounder the farther it goes, and let go far or fast enough it falls the
// rest of the way; otherwise it springs back. The layer stays on top all
// the way, rather than leaving as an exit transition would, under the rest
// of the window: that would show it going over the sidebar's material
// while the page above it hid it at once.
func (a *app) nowPlayingLayer(npOpen *ui.Memo[bool]) {
	c := ui.Current()
	size := c.Size()

	initT := float32(0)
	if npOpen.Peek() {
		initT = 1
	}
	openAnim := ui.NewAnimated(initT, ui.Animation{Spring: npSpring})
	pullAnim := ui.NewAnimated(0, ui.Animation{Spring: npSpring})

	// Mirror animated values into app signals for npMorph/npRise/bar cover.
	ui.Watch(openAnim.Get, func(v, _ float32) { a.npT.Set(v) })
	ui.Watch(pullAnim.Get, func(v, _ float32) { a.npShift.Set(v) })

	stillMemo := ui.NewMemo(func() bool {
		a.settingsRev.Get()
		return c.Preferences().ReduceMotion || !a.settings.GrowFromCover
	})
	ui.Watch(stillMemo.Get, func(v, _ bool) { a.npStill.Set(v) })

	var customClose bool
	ui.Watch(npOpen.Get, func(open, prev bool) {
		a.syncNPWindowButtons(open)
		if open == prev {
			return
		}
		if !open {
			a.npHistory = nil
		}
		if !open && customClose {
			customClose = false
			return
		}
		target := float32(0)
		if open {
			target = 1
		}
		if c.Preferences().ReduceMotion {
			openAnim.Animate(target, npFade)
		} else {
			openAnim.Animate(target, ui.Animation{Spring: npSpring})
		}
		if !open {
			a.npHeld.Set(false)
			a.npPull = 0
			pullAnim.Animate(0, ui.Animation{Spring: npSpring})
		}
	})

	visible := ui.NewMemo(func() bool {
		if a.ps.track.Get() == nil && a.wallBrowse == nil {
			return false
		}
		return npOpen.Get() || openAnim.Get() > 0 || !openAnim.Settled()
	})
	ui.Watch(visible.Get, func(vis, _ bool) {
		if !vis {
			a.npDrawer.Set(0)
			if a.mv.player != nil || a.mv.proxy != nil || a.mv.key != "" {
				a.closeMV()
			}
			if !a.nowPlaying.Peek() {
				a.wallBrowse = nil
			}
		}
	})

	// Pull-down gesture state on the layer.
	var (
		pressing bool
		startY   float32
		samples  [8]pullSample
		nsamp    int
	)
	record := func(now time.Time, y float32) {
		if nsamp < len(samples) {
			samples[nsamp] = pullSample{now, y}
			nsamp++
			return
		}
		copy(samples[:], samples[1:])
		samples[len(samples)-1] = pullSample{now, y}
	}
	velocity := func(now time.Time) float32 {
		if nsamp < 2 {
			return 0
		}
		last := samples[nsamp-1]
		if now.Sub(last.at) > 100*time.Millisecond {
			return 0
		}
		first := samples[0]
		for i := nsamp - 2; i >= 0; i-- {
			first = samples[i]
			if last.at.Sub(first.at) >= 60*time.Millisecond {
				break
			}
		}
		dt := last.at.Sub(first.at).Seconds()
		if dt <= 0.001 {
			return 0
		}
		return (last.y - first.y) / float32(dt)
	}

	layer := ui.Box().Key("now-playing-layer").Style(
		mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0),
		// 隐藏的手势层仍会占住原生网页的点击区域，收起后把它的高度也归零。
		mygostyle.Height(func() float32 {
			if !visible.Get() {
				return 0
			}
			return size.Get().Height
		}),
		mygostyle.Invisible(func() bool { return !visible.Get() }),
		mygostyle.ClipInset(func() mygostyle.Inset {
			if stillMemo.Get() {
				return mygostyle.Inset{}
			}
			t, shift := openAnim.Get(), pullAnim.Get()
			k := 1 - clamp01(t)
			if k == 0 && shift == 0 {
				return mygostyle.Inset{}
			}
			sz := size.Get()
			w, h := sz.Width, sz.Height
			from := a.npFromRect(w, h)
			radius := npFromRadius*k + 28*clamp01(shift/120)
			return mygostyle.Inset{
				Top:    from.Y * k,
				Right:  (w - from.X - from.W) * k,
				Bottom: (h - from.Y - from.H) * k,
				Left:   from.X * k,
				Radius: radius,
			}
		}),
		ui.LiveOpacity(func() float32 {
			if c.Preferences().ReduceMotion {
				if t := openAnim.Get(); t < 1 {
					return max(t, 0)
				}
			}
			return 1
		}),
		ui.LivePose(func() mygostyle.Transform {
			t, shift := openAnim.Get(), pullAnim.Get()
			reduce := c.Preferences().ReduceMotion
			still := stillMemo.Get()
			h := max(1, size.Get().Height)
			if still && !reduce {
				// Slide up/down and follow pull down.
				if k := 1 - clamp01(t); k > 0 || shift != 0 {
					return mygostyle.Transform{Y: h*k + shift}
				}
				return mygostyle.Transform{}
			}
			if !still && shift != 0 {
				pulled := clamp01(shift / h)
				sc := 1 - 0.12*pulled
				return mygostyle.Transform{
					OriginX: mygostyle.Frac(0.5),
					OriginY: mygostyle.Frac(0),
					Scale:   sc,
					Y:       shift,
				}
			}
			return mygostyle.Transform{}
		}),
	).IgnoreInput(func() bool {
		return !npOpen.Get()
	})

	layer.OnPointer(func(ev ui.PointerEvent) {
		h := max(1, size.Get().Height)
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 || !npOpen.Peek() || (a.npPane.Peek() == paneWall || a.npPane.Peek() == paneWallGrid) || a.npPane.Peek() == paneMV {
				return
			}
			pressing = true
			startY = ev.Window.Y
			nsamp = 0
			record(c.Now(), ev.Window.Y)
		case ui.PointerMove:
			if !pressing || !npOpen.Peek() {
				return
			}
			dy := ev.Window.Y - startY
			if !a.npHeld.Peek() && math.Abs(float64(dy)) < 3 {
				return
			}
			a.npHeld.Set(true)
			a.npPull = dy
			record(c.Now(), ev.Window.Y)
			// Pulled up, it gives less and less.
			pullAnim.Jump(ui.Rubberband(dy, 0, h, h))
		case ui.PointerRelease, ui.PointerCancel:
			if !pressing {
				return
			}
			pressing = false
			held := a.npHeld.Peek()
			pull := a.npPull
			a.npHeld.Set(false)
			a.npPull = 0
			if ev.Kind != ui.PointerCancel && held && npOpen.Peek() {
				vy := velocity(c.Now())
				if pull > h*0.2 || (pull > 24 && vy > 700) {
					// Let go far enough, or thrown: it falls the rest of the way
					// as fast as it was thrown.
					sp := npSpring
					sp.Velocity = -max(vy, 0) / h
					customClose = true
					a.nowPlaying.Set(false)
					if c.Preferences().ReduceMotion {
						openAnim.Animate(0, npFade)
					} else {
						openAnim.Animate(0, ui.Animation{Spring: sp})
					}
				}
			}
			pullAnim.Animate(0, ui.Animation{Spring: npSpring})
		}
	})

	layer.Children(func() {
		ui.Show(visible.Get, func() {
			// 切歌、切换页签或修改设置后校正一次，避免在绘制期间回写状态。
			type paneState struct{ selected, available int }
			ui.Watch(a.ps.track.Get, func(tr, _ *music.Track) {
				if tr != nil && !a.drawerAvailable(tr, a.npDrawer.Peek()) {
					a.setNowPlayingDrawer(paneQueue)
				}
			})
			ui.Watch(a.npPane.Get, func(pane, _ int) {
				if tr := a.pl.Current(); tr != nil && drawerPane(pane) {
					a.npPane.Set(a.songReadingPane(tr))
					if !a.drawerAvailable(tr, pane) {
						pane = paneQueue
					}
					a.setNowPlayingDrawer(pane)
				}
			})
			ui.Watch(func() paneState {
				a.settingsRev.Get()
				pane := a.npPane.Get()
				return paneState{pane, a.availablePane(a.ps.track.Get(), pane)}
			}, func(p, _ paneState) {
				if p.selected != p.available {
					a.npPane.Set(p.available)
				}
			})
			a.npMotion = a.paneMotion(a.npPane)
			// 解码器的开关属于页签生命周期，绘制和尺寸变化不应重新发起加载。
			type movie struct {
				track *music.Track
				rev   int
			}
			ui.Watch(func() movie {
				a.settingsRev.Get()
				tr := a.ps.track.Get()
				if a.mvShown() {
					return movie{tr, a.mvRev.Get()}
				}
				return movie{}
			}, func(m, _ movie) {
				if m.track != nil {
					a.openMV()
				} else if a.mv.player != nil || a.mv.proxy != nil || a.mv.key != "" {
					a.closeMV()
				}
			})
			ui.Dynamic(func() {
				tr := a.ps.track.Get()
				a.ps.stream.Get()
				a.settingsRev.Get()
				a.previewRev.Get()
				pane := a.npPane.Get()
				if pane == paneStage {
					a.webStageRev.Get()
					c.WindowHidden().Get()
					a.nowPlaying.Get()
				}
				video := false
				if pane == paneMV && a.mvShown() {
					a.mvRev.Get()
					if tr != nil && a.mv.key == bindingKeyOf(tr) {
						video = a.mv.frame != nil || a.mv.player != nil && a.mv.player.Ready()
					}
				}
				a.nowPlayingView(pane, video)
				// 页签或网页底色变化时播放页仍然打开，仅监听开关会漏掉按钮配色。
				a.syncNPWindowButtons(npOpen.Peek())
			})
			// 右栏左边缘的把手放在这一层：拖的时候右栏内容跟着重排，把手自己不重建，拖动不会断。
			a.railResize(func() float32 { return size.Get().Width })
		})
	})
}

// npFromRect follows the bar across resizes, including keyboard opens.
func (a *app) npFromRect(w, h float32) ui.Rect {
	b := a.barCover.LayoutBounds()
	if b.W > 0 && b.H > 0 && b.X >= 0 && b.X+b.W <= w && b.Y >= h-playerBarHeight && b.Y+b.H <= h {
		return b
	}
	// 底栏隐藏或尚未布局时，按当前窗口估算，不沿用上次点击的位置。
	return ui.Rect{X: 20, Y: h - (playerBarHeight+48)/2, W: 48, H: 48}
}

// npMorph moves e, a cover of Now Playing, out of the player bar's cover
// to its place as Now Playing opens, and back into it as it closes: the
// song in the bar grows into the view.
func (a *app) npMorph(e ui.Element) ui.Element {
	c := ui.Current()
	size := c.Size()
	return e.Style(ui.LivePose(func() mygostyle.Transform {
		t := a.npT.Get()
		if t >= 1 || a.npStill.Get() {
			return mygostyle.Transform{}
		}
		b := e.LayoutBounds()
		if b.W <= 0 {
			return mygostyle.Transform{}
		}
		sz := size.Get()
		from := a.npFromRect(sz.Width, sz.Height)
		k := 1 - t
		s := 1 + (from.W/b.W-1)*k
		return mygostyle.Transform{
			OriginX: mygostyle.Frac(0),
			OriginY: mygostyle.Frac(0),
			X:       (from.X - b.X) * k,
			Y:       (from.Y - b.Y) * k,
			Scale:   s,
		}
	}))
}

// npRadius is the corner radius, r at rest, of a cover size across that
// npMorph moves: its corners, shrinking with it, stay as round on screen
// as they are on its way to the bar's cover's, and are that round as it
// gets there, rather than going sharp and rounding at once as the bar's
// cover takes its place.
func (a *app) npRadius(r, size float32) float32 {
	c := ui.Current()
	t := a.npT.Get()
	if t >= 1 || a.npStill.Get() {
		return r
	}
	sz := c.Size().Get()
	k := 1 - clamp01(t)
	s := 1 + (a.npFromRect(sz.Width, sz.Height).W/max(1, size)-1)*k // as npMorph scales it
	return min(lerp(r, npFromRadius, k)/max(0.01, s), size/2)
}

// npFromRadius is the corner radius of the player bar's cover: 16 keeps it a
// rounded square that still fits inside the round end of the capsule it sits in.
const npFromRadius = 16

// npRise fades e in and lifts it into place as Now Playing opens, once the
// cover is on its way: the nth of the things that do, one after another,
// going again the other way as it closes.
func (a *app) npRise(e ui.Element, n int) ui.Element {
	from := 0.3 + 0.07*float32(n)
	return e.Style(
		ui.LiveOpacity(func() float32 {
			t := a.npT.Get()
			if t >= 1 || a.npStill.Get() {
				return 1
			}
			return smoothstep(from, from+0.4, t)
		}),
		ui.LivePose(func() mygostyle.Transform {
			t := a.npT.Get()
			if t >= 1 || a.npStill.Get() {
				return mygostyle.Transform{}
			}
			k := smoothstep(from, from+0.4, t)
			return mygostyle.Transform{Y: 24 * (1 - k)}
		}),
	)
}

func (a *app) nowPlayingView(pane int, video bool) {
	c := ui.Current()
	a.backdropCache.covered = ui.Rect{} // 只相信本次构建的舞台；切页、无歌词或尺寸变动时完整绘制。
	pl := a.pl
	tr := pl.Current()
	// 普通播放页用独立的模糊封面背景；其他页签不再持有它。
	reading := regularPlayingPane(pane) && a.settings.CoverBackdrop && !a.settings.Fog && tr != nil
	if !reading {
		a.readingBackdrop = readingBackdropCache{}
	}
	sz := c.Size().Get()
	w, h := sz.Width, sz.Height
	if tr == nil && a.wallBrowse == nil {
		return
	}
	if tr == nil {
		root := ui.Box().Key("now-playing").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(playerBarHeight), mygostyle.Background(mygostyle.Hex("#0b0b0d")), mygostyle.TextColor(white))
		pointerIn := ui.NewSignal(false)
		root.OnHover(pointerIn.Set)
		root.Children(func() { a.wallPane(nil, w, h-playerBarHeight, pointerIn) })
		return
	}
	art := a.art.watch(sized(tr.Album.ImageURL, 600), true)
	// The colors stay the last song's while its cover loads, rather than
	// going gray between the two.
	shown := art
	if art == nil && tr.Album.ImageURL != "" {
		shown = a.npArt
	}
	if (pane == paneStage || pane == paneWallGrid || regularPlayingPane(pane)) && (art == nil || art.failed) {
		// 封面刚切换时不要用上一首的强调色冒充本曲的本地配色。
		shown = nil
	}
	a.npArt = shown
	if pane == paneWallGrid {
		a.queueWall(w, h)
		return
	}
	tint := mygostyle.RGB(120, 120, 130)
	if shown != nil && !shown.failed {
		tint = shown.tint
	}
	accent := tint.Mix(white, 0.45)
	if pane == paneStage {
		a.stagePalette.ink = a.resolveStageInk(tr, accent)
		// 先更新色板，暂停时换歌或切配色也能在同一帧换底色和原生控件。
		if a.webStageVisible() && a.stageWeb.view != nil && !c.WindowHidden().Get() {
			// 时钟要按播放状态定期推给网页，用定时信号驱动，不再靠整帧重建。
			webTick := ui.NewSignal(0)
			ui.Dynamic(func() {
				webTick.Get()
				ensureSignal(&a.controlsVisible).Get()
				a.ps.lyricsRev.Get()
				a.ps.seekRev.Get()
				a.ps.playing.Get()
				if !a.webStageVisible() || a.stageWeb.view == nil || ui.Current().WindowHidden().Get() {
					return
				}
				scheduleIn(webTick, a.updateWebStage(tr, art))
			})
		}
		if a.webStageVisible() && a.stageWeb.ink.bg.A != 0 {
			a.stagePalette.ink = a.stageWeb.ink
		}
		accent = a.stagePalette.ink.accent
	}

	if regularPlayingPane(pane) {
		// 普通播放页的强调色取主题：播放页打开时主题已换成封面那一档颜色。
		accent = a.readingPal().accent
	}

	// Near the bar, the card is only its cover, the rest gone clear.
	bg := mygostyle.Hex("#0b0b0d")
	bottom := float32(0)
	regular := regularPlayingPane(pane)
	if regular || pane == paneWall {
		bottom = playerBarHeight
		h -= bottom
	}
	// 玻璃底栏是透明的：普通播放页的背景一路铺到窗口底部，底栏胶囊浮在它上面。
	underBar := regular && a.glassOn(c)
	if underBar {
		bottom = 0
	}
	if regular {
		// 普通播放页的底色始终是深色：背景压暗，文字用白；舞台、MV 和封面墙也是。
		bg = mygostyle.Hex("#141618")
	}
	readingStage := pane == paneStage && (a.stageStyleFor(tr) == "fume" || a.stageStyleFor(tr) == "cadenza") && !a.settings.Fog
	if readingStage {
		bg = tint.Mix(bg, 0.84)
	}
	if pane == paneStage && a.stagePalette.ink.bg.A != 0 {
		bg = a.stagePalette.ink.bg
	}
	background := func() mygostyle.Color {
		if t := a.npT.Get(); t < 1 && !a.npStill.Get() {
			return bg.Alpha(smoothstep(0, 0.35, t))
		}
		return bg
	}
	root := ui.Box().Key("now-playing").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(bottom), mygostyle.Background(background), mygostyle.TextColor(a.readingInk()))
	// The pointer is over the view whenever it is in the window.
	pointerIn := ui.NewSignal(false)
	root.OnHover(pointerIn.Set)
	root.Children(func() {
		// 在线 MV 背景：歌有绑定且当前视图该显示时，静音视频铺在最底层。
		// 无绑定或关闭时保持原封面背景，不占解码器。
		if a.mvShown() {
			a.mvLayer(tr, w, h)
		}
		// Its colors bloom out of the bar's cover as it opens.
		bloom := ui.Box().Key("bloom").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0)).PassThrough(true)
		bloom.Style(ui.LiveOpacity(func() float32 {
			opacity := float32(1)
			if regular {
				opacity = 0.36
				if a.settings.CoverBackdrop && !a.settings.Fog && shown != nil && !shown.failed {
					opacity = 0.88
				}
			}
			if a.npStill.Get() {
				return opacity
			}
			return opacity * smoothstep(0.05, 0.55, a.npT.Get())
		}),
			ui.LivePose(func() mygostyle.Transform {
				t := a.npT.Get()
				if t >= 1 || a.npStill.Get() {
					return mygostyle.Transform{}
				}
				// 底栏封面在窗口坐标里，校验要按窗口高度来。
				from := a.npFromRect(w, sz.Height)
				return mygostyle.Transform{OriginX: mygostyle.Frac((from.X + from.W/2) / max(1, w)), OriginY: mygostyle.Frac((from.Y + from.H/2) / max(1, h)), Scale: 1 + 0.3*(1-clamp01(t))}
			}))
		bloom.Children(func() {
			if a.webStageVisible() {
				return
			}
			if pane == paneStage && a.stagePalette.ink.bg.A != 0 {
				// 无视频时根节点已经铺好实底，省去一遍全屏混合。
				if video {
					ui.Box().Key("song-stage-color").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Bottom(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Background(bg.Alpha(0.90))).PassThrough(true)
					return
				}
			}
			if readingStage {
				if shown != nil && a.settings.CoverBackdrop {
					// 用缓存的小图直接采样；调低模糊时渐显清晰封面。暗度合并进贴图，省去整屏柔焦和蒙层。
					style := a.settings.CoverBackdropStyle
					level := uint8(255 * (0.50 - 0.24*clamp01(float32(style.Shade/100))))
					shade := mygostyle.RGB(level, level, level)
					soft := clamp01(float32(style.Blur / 50))
					ui.Box().Key("stage-cover-wash").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Bottom(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Overflow(mygostyle.Clip)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
						if (soft < 1 || shown.backdrop == nil) && shown.bmp != nil {
							bw, bh := shown.bmp.Size()
							if bw > 0 && bh > 0 {
								p.ImageRegion(shown.bmp, ui.Rect{}, coverRect(r, float32(bw), float32(bh)), ui.ImageOptions{Tint: shade})
							}
						}
						if soft > 0 && shown.backdrop != nil {
							p.ImageRegion(shown.backdrop, ui.Rect{}, coverRect(r, 48, 48), ui.ImageOptions{Tint: shade.Alpha(soft)})
						}
					})
				}
				return
			}
			// 减少透明度时，模糊材质会填充系统主题底色，盖掉沉浸页的深色封面背景。
			useMaterial := !regular && !c.Preferences().ReduceTransparency && pane != paneWall
			if pane == paneStage && a.settings.CoverBackdrop {
				// 舞台每拍都要重绘，用封面缓存里的模糊图；无封面的渐变本身就是平滑的。
				useMaterial = false
			}
			// MV 已经是背景了，封面背景不再画，免得把视频盖住。
			if !video {
				if reading {
					a.readingBackdropView(art, tr.Album.ImageURL != "")
				} else {
					a.backdrop(shown, tint, useMaterial, regular)
				}
			}
			style := a.settings.CoverBackdropStyle
			if a.settings.Fog {
				style = defaultCoverBackdropStyle()
			}
			radius := 80 * clamp01(float32(style.Blur/100))
			blur := a.settings.CoverBackdrop && useMaterial && radius > 0
			switch {
			case pane == paneStage && a.settings.CoverBackdrop:
				// 律动舞台无左侧卡片，轻柔模糊底层封面并压低亮度，避免封面细节与大字歌词争夺视线。
				shade := ui.Box().Key("np-stage-blur").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Background(mygostyle.RGBA(8, 9, 13, 0.24*style.shadeScale()))).PassThrough(true)

				if blur {
					shade.Material(glass.Blur{Radius: radius * 0.65})
				}
			case blur && !video:
				// blur.go 只读取 Mask.From/To 端点透明度；从窗口 26% 处向右侧歌词区渐进模糊，保留左侧清晰封面光影。
				ui.Box().Key("np-pane-blur").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(w*0.26), mygostyle.Right(0), mygostyle.Bottom(0)).PassThrough(true).
					Material(glass.Blur{Radius: radius, Mask: &ui.LinearGradient{From: mygostyle.Transparent, To: mygostyle.RGB(0, 0, 0), Angle: 90}})
			}
		})
		// Over the backdrop, which is positioned too: positioned elements
		// paint over those in the flow.
		bodyBottom := float32(0)
		if underBar {
			// 正文仍按原来的高度排版，底栏下面的那截只留给背景。
			bodyBottom = playerBarHeight
		}
		body := ui.Column().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(bodyBottom))
		if video {
			// 正文的空白区要把指针事件交给画面，歌词和按钮仍可操作。
			body.PassThrough(true)
		}
		body.Children(func() { a.nowPlayingBody(pane, video, tr, art, accent, w, h, pointerIn) })
		if a.mvShown() {
			if label := a.mvFailureLabel(tr); label != "" {
				right := func() float32 { return 24 + a.playingDrawerInset(w) }
				ui.Row().Key("mv-failure").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Right(right), mygostyle.Bottom(playerBarHeight+8), mygostyle.Height(36)).Children(func() {
					pillButton(iconVideo, label, mygostyle.RGBA(8, 11, 16, 0.72), white.Alpha(0.9)).Key("mv-failure-open").Label(label).OnClick(func() {
						a.openMVDialog(tr)
					})
				})
			}
		}
	})
}

// mvLayer 画 MV 背景与暗色遮罩，遮罩的形状照 ECHO：
// 横向两边重、中间轻，纵向从上到下渐深，让歌词落在画面较暗的区域上。
func (a *app) mvLayer(tr *music.Track, w, h float32) {
	a.watchMV(tr)
	if a.mv.player == nil && a.mv.frame == nil {
		return
	}
	if a.mv.panKey != a.mv.key || a.mv.panSize.X != w || a.mv.panSize.Y != h {
		a.mv.panKey = a.mv.key
		a.mv.panSize = ui.Point{X: w, Y: h}
		a.mv.pan = ui.Point{X: float32(a.settings.MVPanX) * w / 100, Y: float32(a.settings.MVPanY) * h / 100}
	}
	scale := float32(a.settings.MVScale / 100)
	// 只允许在放大后多出的范围内移动，避免拖出空边。
	bounds := &ui.Rect{X: -w * (scale - 1) / 2, Y: -h * (scale - 1) / 2, W: w * (scale - 1), H: h * (scale - 1)}
	ui.Box().Key("mv-background").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Overflow(mygostyle.Clip)).Children(func() {
		var picture ui.Element
		if a.mv.player != nil {
			picture = ui.Video(a.mv.player).Fit(ui.Cover).Key("mv-picture")
		} else {
			picture = ui.Image(a.mv.frame).Fit(ui.Cover).Key("mv-picture")
		}
		pan := ui.NewSignal(a.mv.pan)
		picture.Label(T("MV picture")).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Blur(float32(a.settings.MVBlur)), mygostyle.Scale(scale)).
			Draggable(pan, ui.DraggableOptions{Bounds: bounds, Rigid: true, OnDragEnd: func(ui.Point) {
				if w <= 0 || h <= 0 {
					return
				}
				a.mv.pan = pan.Peek()
				panX, panY := float64(a.mv.pan.X/w*100), float64(a.mv.pan.Y/h*100)
				if panX != a.settings.MVPanX || panY != a.settings.MVPanY {
					a.settings.MVPanX, a.settings.MVPanY = panX, panY
					if err := a.settings.save(); err != nil {
						a.say(T("Could not save display preferences"))
					}
				}
			}})
	})
	if brightness := float32(a.settings.MVBrightness); brightness != 100 {
		// shortcut: 叠层近似亮度，MyGo 提供视频色彩滤镜后可改为逐像素调节。
		tint, opacity := mygostyle.RGB(0, 0, 0), (100-brightness)/100
		if opacity < 0 {
			tint, opacity = white, -opacity*0.75
		}
		ui.Box().Key("mv-brightness").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Background(tint.Alpha(opacity))).PassThrough(true)
	}
	// 遮罩画在视频上、正文下：0.42 只是暗色主题的下限，不是整体盖一层灰。
	ui.Box().Key("mv-shade").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0)).PassThrough(true).
		Draw(func(p *ui.Painter, r ui.Rect) {
			// ECHO 的横向遮罩是 0.72/0.42/0.62，但它在浏览器里是两层叠加后的
			// 透明度合成。MyGo 里两层叠画会更重，直接按合成后的单层画。
			p.FillGradient(r, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
				{Color: mygostyle.RGBA(8, 11, 16, 0.42), At: 0},
				{Color: mygostyle.RGBA(8, 11, 16, 0.18), At: 0.48},
				{Color: mygostyle.RGBA(8, 11, 16, 0.3), At: 1},
			}}, 0)
			p.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: mygostyle.RGBA(8, 11, 16, 0.12), At: 0},
				{Color: mygostyle.RGBA(8, 11, 16, 0.4), At: 1},
			}}, 0)
		})
	if a.settings.MVOverlay > 0 {
		ui.Box().Key("mv-overlay").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Background(mygostyle.RGBA(0, 0, 0, float32(a.settings.MVOverlay/100)))).PassThrough(true)

	}
}

// 歌曲与播客能打开的页签不同。先确定可用页签，再让背景、按钮和正文共用同一结果。
func (a *app) availablePane(tr *music.Track, pane int) int {
	if tr == nil {
		return pane
	}
	episode := tr.ShowID != ""
	if pane == paneMV && (!a.settings.MVBackground || episode) {
		pane = a.lyricsPaneChosen()
	}
	if !episode {
		if pane == paneShow || pane == paneCaptions {
			return a.lyricsPaneChosen()
		}
		return pane
	}
	switch {
	case pane == paneWall || pane == paneWallGrid:
		return paneShow
	case pane == paneStage || pane == paneLyrics && !a.trackLib(tr).can("lyrics"):
		if a.captionsOn() && a.captionsShown() {
			return paneCaptions
		}
		return paneShow
	case pane == paneCaptions && !a.captionsShown():
		return paneShow
	}
	return pane
}

func regularPlayingPane(pane int) bool {
	return pane != paneStage && pane != paneMV && pane != paneWall && pane != paneWallGrid
}

// 律动与 MV 只改变公共底栏的可见性，观看模式下不留下可点击的透明按钮。
func (a *app) usesPlayerBar() bool {
	if !a.nowPlaying.Get() || a.ps.track.Get() == nil {
		return true
	}
	switch a.npPane.Get() {
	case paneStage:
		return ensureSignal(&a.controlsVisible).Get()
	case paneMV:
		return a.mvControlsVisible()
	}
	return true
}

func (a *app) nowPlayingBody(pane int, video bool, tr *music.Track, art *artwork, accent mygostyle.Color, w, h float32, pointerIn *ui.Signal[bool]) {
	a.commentsFor(tr)
	if pane != paneWall {
		ws := &a.wallState
		ws.expanded, ws.drag, ws.hover = false, nil, wallRef{}
		ws.anims, ws.followNow, ws.last = nil, false, time.Time{}
		ws.followAt, ws.cardAt = time.Time{}, time.Time{}
		ws.lyricAt, ws.lyricSeen, ws.exits = time.Time{}, false, nil
		ws.lyricCur, ws.lyricPrev = -1, -1
	}
	switch pane {
	case paneMV:
		a.mvBody(tr, w, h, pointerIn, video)
	case paneStage:
		if !a.mountWebStage(tr, w) {
			a.nativeStage(tr, accent)
		}
		a.stageControlLayers(tr)
	case paneWall:
		a.wallPane(tr, w, h, pointerIn)
	default:
		a.songPlayingView(pane, tr, art, accent, w, h)
	}
	if pane == paneMV || pane == paneStage {
		ui.Show(func() bool { return a.npDrawer.Get() != 0 }, func() { a.nowPlayingDrawer(tr, w) })
	}
}

// 播放模式共用左右两端，专属工具只占中间的空位，切页时不挪收起、页签和评论。
func (a *app) nowPlayingTools(tr *music.Track, pane int, video bool) ui.Element {
	bar := ui.Current().TitleBar()
	full := pane == paneStage && a.stageControls.fullScreen
	left := func() float32 { return max(20, bar.Get().Left+12) }
	right := func() float32 { return max(20, bar.Get().Right+12) }
	fg := white
	if regularPlayingPane(pane) {
		fg = a.readingInk()
	}
	if pane == paneStage && a.stageChromeLight() {
		fg = a.stagePalette.ink.primary
	}
	// 封面墙独立于数字快捷键的页签顺序，保留原来的待播和评论快捷键。
	row := ui.Row().Key("np-tools").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Height(a.playingToolsHeight()), mygostyle.PaddingLeft(left), mygostyle.PaddingRight(right), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6))
	if !full {
		row.DragWindow()
	}
	row.Children(func() {
		if !full {
			iconButton(iconDown, 19, fg.Alpha(0.86), T("Close")).Key("close").OnClick(func() { a.nowPlaying.Set(false) })
		}
		ui.Spacer()
		a.playingViewTabs(fg)
		if a.drawerAvailable(tr, paneAssistant) {
			label := T("Music assistant")
			iconButton(iconSparkles, 18, fg.Alpha(0.86), label).Key("assistant").Tooltip(label).Checked(func() bool {
				return a.npDrawer.Get() == paneAssistant
			}).OnClick(func() { a.choosePane(paneAssistant) })
		}
		a.nowPlayingMore(tr, pane, video, fg, full)
	})
	return row
}

// npDarkGlass 让播放页里按深色设计的弹窗在玻璃开启时也保持深色：底色是压暗的封面，白字才读得清。
func (a *app) npDarkGlass(panel ui.Element) {
	if a.glassOn(ui.Current()) {
		panel.Material(glass.Glass{Tint: mygostyle.RGBA(18, 18, 22, 0.92)})
	}
}

// nowPlayingMore 是顶栏的 ⋯：右栏入口、来源和原来排在顶栏的工具都在里面。
func (a *app) nowPlayingMore(tr *music.Track, pane int, video bool, fg mygostyle.Color, full bool) {
	more := iconButton(iconMore, 19, fg.Alpha(0.86), T("More")).Key("np-more").Tooltip(T("More"))
	open := ui.NewSignal(false)
	more.OnClick(func() { open.Set(!open.Peek()) })
	// 律动页展开 ⋯ 期间不让播控自动收起。
	a.holdStageControls(open)
	a.popover(more, open, func(panel ui.Element) {
		pop := popoverColors(true)
		ink, muted, hover := a.pal.text, a.pal.muted, a.pal.hover
		if !a.pal.dark {
			ink = mygostyle.Hex("#f5f5f7")
			muted = mygostyle.RGBA(235, 235, 245, 0.56)
			hover = mygostyle.RGBA(255, 255, 255, 0.08)
		}
		panel.Key("np-more-popover").Style(mygostyle.Margin(0, 0, 10, 0), mygostyle.Width(264), mygostyle.Padding(8), mygostyle.Gap(2), mygostyle.Radius(14), mygostyle.Background(pop.fill), mygostyle.BorderWidth(0.5), mygostyle.BorderColor(pop.edge), mygostyle.Shadow(mygostyle.BoxShadow{Y: 8, Blur: 28, Spread: -4, Color: mygostyle.RGBA(0, 0, 0, 0.24)}), mygostyle.TextColor(ink))
		a.npDarkGlass(panel)
		// 右栏已经打开时页签就在眼前，这里不再重复。
		if a.npDrawer.Peek() == 0 {
			for _, tab := range a.drawerTabs(tr) {
				if tab.pane == paneAssistant {
					continue // 顶栏有直接入口。
				}
				entry := pressGlass(ui.ButtonBase(), 8).Key(tab.pane).Label(tab.label).Style(mygostyle.Height(34), mygostyle.Padding(0, 10), mygostyle.Radius(8), mygostyle.Align(mygostyle.Center), mygostyle.Gap(8), mygostyle.TextColor(ink), mygostyle.Hover(mygostyle.Background(hover))).Children(func() {
					ui.Icon(drawerIcon(tab.pane)).Style(mygostyle.Width(16), mygostyle.Height(16))
					ui.Text(tab.label).Style(mygostyle.FontSize(13), mygostyle.FontWeight(600), mygostyle.Grow(1), mygostyle.SingleLine(true))
					if tab.pane == paneComments {
						a.commentBadge(ink)
					}
				}).OnClick(func() {
					open.Set(false)
					a.choosePane(tab.pane)
				})
				if tab.pane == paneSimilar {
					a.similarHint(entry, tr, func() string { return tab.label })
				}
			}
		}
		a.sourceLink(ink.Alpha(0.85), true, false)
		row := func(label string, trigger func()) {
			ui.Row().Style(mygostyle.Height(34), mygostyle.Gap(10), mygostyle.Align(mygostyle.Center), mygostyle.Padding(0, 10)).Children(func() {
				ui.Text(label).Style(mygostyle.FontSize(13), mygostyle.FontWeight(550), mygostyle.Grow(1), mygostyle.SingleLine(true), mygostyle.TextColor(muted))
				trigger()
			})
		}
		fb, stream := a.pl.Feedback(), a.pl.Stream()
		if fb.Failure == "" && stream != nil {
			a.playbackDetailsTrigger("np", tr, fb, ink.Alpha(0.85), mygostyle.RGBA(255, 255, 255, 0.08), a.playbackOutcomeText(tr, stream, fb), true, true, false)
		}
		if setting, _, _, ok := a.voiceSetting(); ok {
			row(setting.Label, func() { a.voiceButton("np", ink.Alpha(0.85), true, false) })
		}
		if pane == paneLyrics || pane == paneMV {
			row(T("Lyrics Display"), func() { a.lyricDisplayButton(tr, ink) })
		}
		if tr != nil && tr.ShowID == "" && !a.inAudiobook() && (pane == paneLyrics || pane == paneMV || pane == paneStage) {
			pressGlass(ui.ButtonBase(), 8).Key("change-lyrics").Label(T("Change Lyrics")).Style(mygostyle.Height(34), mygostyle.Padding(0, 10), mygostyle.Align(mygostyle.Center), mygostyle.TextColor(ink), mygostyle.Hover(mygostyle.Background(hover))).Children(func() {
				ui.Text(T("Change Lyrics")).Style(mygostyle.FontSize(13), mygostyle.FontWeight(550), mygostyle.Grow(1))
				ui.Icon(iconSearch).Style(mygostyle.Width(16), mygostyle.Height(16))
			}).OnClick(func() {
				open.Set(false)
				a.openLyricMatch(tr)
			})
		}
		switch pane {
		case paneStage:
			row(T("Stage Style"), func() { a.stageStyleButton(false, func() { open.Set(false) }) })
			row(T("Stage Language"), func() { a.stageLanguageButton(false) })
			row(T("Lyric Timing"), func() { a.lyricTimingButton(tr, false) })
			row(T("Export Stage Video Now"), func() { a.stageExportButton(func() { open.Set(false) }) })
			icon, label := iconFullScreen, T("Enter Full Screen")
			if full {
				icon, label = iconExitFullScreen, T("Exit Full Screen")
			}
			row(label, func() {
				iconButton(icon, 17, ink.Alpha(0.85), label).Key("stage-fullscreen").Tooltip(label + " (F11)").OnClick(func() {
					open.Set(false)
					a.toggleStageFullScreen()
				})
			})
		case paneMV:
			a.mvButton(tr, video)
		}
	}, popoverPlace(ui.SideBottom, popoverAlign(false)))
}

func playingCoverVisible(w, h float32) bool {
	return w >= 720 && h >= 310
}

func (a *app) songPlayingView(pane int, tr *music.Track, art *artwork, accent mygostyle.Color, w, h float32) {
	// 歌词留在左侧，右侧同一个位置在唱片和待播、评论之间切换。
	withCover := playingCoverVisible(w, h)
	drawerMix := ui.AnimateTo(func() float32 {
		if a.npDrawer.Get() != 0 {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseInOut})
	coverMix := func() float32 { return 1 - drawerMix.Get() }
	top := a.playingToolsHeight()
	bodyPane := pane
	if drawerPane(pane) {
		bodyPane = a.songReadingPane(tr)
	}
	reading := ui.Row().Key("np-reading").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(top), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Align(mygostyle.Stretch))
	a.npMotion.apply(reading).Children(func() {
		// 只有确认无词后才把曲目信息移到歌词位置。请求失败和间奏热评仍需要原来的歌词区。
		recordOnly := ui.NewMemo(func() bool {
			a.ps.lyricsRev.Get()
			return bodyPane == paneLyrics && a.ps.noLyricsLayout && !a.settings.HotComments && !a.inAudiobook()
		})
		pad := max(w*0.095, (w-npMaxWidth)/2)
		gap := min(64, w*0.04)
		content := ui.Column().Key("pane").Style(mygostyle.Grow(1), mygostyle.Basis(0), mygostyle.MinWidth(0), mygostyle.Overflow(mygostyle.Clip), mygostyle.PaddingRight(gap), mygostyle.PaddingLeft(func() float32 {
			// 封面列已留足右侧空间。歌词两边用相同间距，才会落在窗口左缘和封面或右栏之间的中线。
			if bodyPane == paneLyrics && !recordOnly.Get() {
				return gap
			}
			available := w - a.railWidth(w)
			return lerp(pad, max(min(pad, available*0.14), (available-820)/2), drawerMix.Get())
		}))
		a.npRise(content, 2).Children(func() {
			ui.Show(func() bool { return !recordOnly.Get() && (!withCover || a.npDrawer.Get() != 0) }, func() {
				ui.DynamicOn(a.ps.radio.Get, func(r string) {
					if r != "" {
						a.radioChip(r)
					}
				})
			})
			switch bodyPane {
			case paneShow:
				a.showPane(tr)
			case paneCaptions:
				a.captionsPane(tr, h-top)
			default:
				if a.inAudiobook() {
					// 有字幕能力也可能缺某一章，缺词时显示本书简介。
					ui.DynamicOn(func() bool { a.ps.lyricsRev.Get(); return a.ps.noLyricsLayout }, func(empty bool) {
						if empty {
							a.showPane(tr)
						} else {
							a.lyricsPane(tr, h-top)
						}
					})
					return
				}
				ui.DynamicOn(recordOnly.Get, func(record bool) {
					if !record {
						a.lyricsPane(tr, h-top)
						return
					}
					ui.Column().Style(mygostyle.Grow(1), mygostyle.MaxWidth(480), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(8), mygostyle.Padding(0, 24, 20, 0)).Children(func() {
						a.playingCredits(tr, min(42, w*0.036), accent)
						ui.DynamicOn(a.ps.lyricsRev.Get, func(int) {
							if _, loaded := a.pl.Lyrics(); loaded {
								ui.Text(a.emptyLyricsLabel(tr)).Style(mygostyle.FontSize(14), mygostyle.TextColor(a.readingInk().Alpha(0.65)), mygostyle.Margin(12, 0, 0, 0))
								a.findLyricsButton(tr, a.readingInk())
							}
						})
					})
				})
			}
		})
		// 只给封面和右栏预留一次宽度。开合时不重建歌词，也不让两列同时挤压它。
		ui.DynamicOn(recordOnly.Get, func(record bool) {
			size := min(w*0.315, (h-top)*0.61, 454)
			if record {
				size = min(w*0.37, (h-top)*0.8, 512)
			}
			closed := size + pad
			if !withCover {
				closed = 0
			}
			width := func() float32 { return lerp(closed, a.railWidth(w), drawerMix.Get()) }
			artSize := func() float32 { return size * coverMix() }
			ui.Column().Key("np-cover-column").Style(mygostyle.Width(width), mygostyle.NoShrink(true), mygostyle.PaddingBottom(20), mygostyle.Justify(mygostyle.Center), ui.LiveOpacity(coverMix)).PassThrough(true).Children(func() {
				// 动画完成后移除收起的控件，避免 Tab 焦点停在看不见的收藏或歌手链接上。
				ui.Show(func() bool { return withCover && coverMix() > 0 }, func() {
					a.npMorph(ui.Box().Key("cover-morph").Style(mygostyle.Width(artSize), mygostyle.Height(artSize))).Children(func() {
						a.npCover(func() *artwork { return art }, artSize, func() mygostyle.Color { return accent })
					})
					if !record {
						a.npRise(ui.Column().Key("np-credit").Style(mygostyle.Width(size), mygostyle.Gap(4), mygostyle.Margin(20, 0, 0, 0)), 1).Children(func() {
							a.playingCredits(tr, min(28, size/11), accent)
						})
					}
				})
			})
		})
		ui.Show(func() bool { return a.npDrawer.Get() != 0 }, func() { a.nowPlayingDrawer(tr, w) })
	})
	a.nowPlayingTools(tr, bodyPane, false)
}

func (a *app) playingCredits(tr *music.Track, titleSize float32, accent mygostyle.Color) {
	ui.DynamicOn(a.ps.radio.Get, func(r string) {
		if r != "" {
			a.radioChip(r)
		}
	})
	a.playbackTitleRow(tr, titleSize, 2, a.readingInk(), a.readingPal())
	ui.Row().Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(8)).Children(func() {
		a.artistLinks(tr, a.readingInk().Alpha(0.8), a.readingInk(), true).Style(mygostyle.FontSize(15), mygostyle.SingleLine(true), mygostyle.MinWidth(0), mygostyle.Grow(1), mygostyle.Shrink(1))
		if tr.ShowID != "" || a.inAudiobook() {
			a.likeButton(tr, 21, accent, accent).Style(mygostyle.NoShrink(true))
		}
	})
	if tr.ShowID != "" || a.inAudiobook() {
		return
	}
	ui.Row().Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(4), mygostyle.Margin(6, 0, 0, 0)).Children(func() {
		a.quickShareButton(tr, a.readingPal(), false)
		ui.Box().Style(mygostyle.Grow(1))
		a.likeButton(tr, 19, accent, accent).Style(mygostyle.NoShrink(true))
		a.playingSongMenu(tr, a.readingPal())
	})
}

func (a *app) songReadingPane(tr *music.Track) int {
	if tr.ShowID != "" {
		return a.availablePane(tr, paneLyrics)
	}
	return paneLyrics
}

func (a *app) playingDrawerInset(w float32) float32 {
	if a.npDrawer.Get() != 0 {
		return a.railWidth(w)
	}
	return 0
}

func (a *app) mvControlsVisible() bool {
	a.mvRev.Get()
	return !a.mv.watching || a.mv.controls || a.npDrawer.Get() != 0
}

// MV 观看模式下点画面先收起右栏，再次点击才切换播控。
func (a *app) mvBody(tr *music.Track, w, h float32, pointerIn *ui.Signal[bool], video bool) {
	if a.mv.watching {
		ui.Box().Key("mv-watch-toggle").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0)).
			OnClick(func() {
				if !a.closeNowPlayingDrawer() {
					a.mv.controls = !a.mv.controls
					bump(a.mvRev)
				}
			})
	}
	ui.Show(a.mvControlsVisible, func() {
		row := a.nowPlayingTools(tr, paneMV, video)
		if !a.mv.watching {
			reveal(row, pointerIn)
		}
		a.npRise(row, 0)
	})
	// 仅给歌词让位，保留视频画面的裁切、缩放和解码进度。
	if !a.mv.watching && (!a.settings.MVHideLyrics || !video) {
		top := a.playingToolsHeight()
		// 只更新歌词的可用宽度，展开右栏时保留当前行和手动翻词的位置。
		available := func() float32 { return w - a.playingDrawerInset(w) }
		left := func() float32 { return max((available()-620)/2, 24) }
		width := func() float32 { return min(available()-48, 620) }
		lyrics := ui.Column().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(top), mygostyle.Left(left), mygostyle.Width(width), mygostyle.Bottom(playerBarHeight))
		a.npMotion.apply(lyrics).Children(func() { a.lyricsPane(tr, h-top-playerBarHeight) })
	}
}

// npMaxWidth is how wide the cover and the pane beside it go, at most.
const npMaxWidth = 1280

// reveal fades e in while the pointer is in the window, and out when it
// leaves.
func reveal(e ui.Element, shown *ui.Signal[bool]) ui.Element {
	op := ui.AnimateTo(func() float32 {
		if shown.Get() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 200 * time.Millisecond, NonMotion: true})
	return e.Style(ui.LiveOpacity(op))
}

// lyricsPaneChosen is the pane of lyrics the listener chose last: what
// the app starts on, before the player is made. Now Playing shows what an
// episode is about in place of either.
func (a *app) lyricsPaneChosen() int {
	if a.settings.LyricsStage {
		return paneStage
	}
	return paneLyrics
}

// The panes of Now Playing.
const (
	paneLyrics = iota
	paneQueue
	paneStage
	paneComments
	paneShow
	paneCaptions
	paneWall
	paneMV
	paneWallGrid
	paneSimilar
	paneAssistant
	paneCollections
)

// npTab is a tab of Now Playing: its pane, and what it says.
type npTab struct {
	pane  int
	label string
}

// npTabs returns the tabs of Now Playing, in order, for what plays: ⌘1
// chooses the first, ⌘2 the second, and on.
func (a *app) npTabs() []npTab {
	return append(a.viewTabs(), a.drawerTabs(a.pl.Current())...)
}

func (a *app) viewTabs() []npTab {
	tr := a.pl.Current()
	var tabs []npTab
	if tr != nil && tr.ShowID != "" {
		tabs = []npTab{{paneShow, T("About")}}
		// 来源自己给了逐句歌词（如番茄听书），就多一个歌词页签；
		// 没有的来源维持原样，只显示简介与本地转写。
		if a.trackLib(tr).can("lyrics") {
			label := T("Lyrics")
			if a.inAudiobook() {
				label = T("Chapter text")
			}
			tabs = append(tabs, npTab{paneLyrics, label})
		}
		if a.captionsShown() {
			tabs = append(tabs, npTab{paneCaptions, T("Captions")})
		}
	} else {
		tabs = []npTab{{paneLyrics, T("Lyrics")}, {paneStage, T("Stage")}}
		if a.settings.MVBackground {
			tabs = append(tabs, npTab{paneMV, T("MV")})
		}
	}
	return tabs
}

// npGlassButton 给播放页顶部的单个按钮套一块玻璃；玻璃关掉时按钮保持原样。
func (a *app) npGlassButton(e ui.Element) ui.Element {
	if !a.glassOn(ui.Current()) {
		return e
	}
	return e.Style(mygostyle.Radius(999)).Material(glass.Glass{Interactive: true})
}

// npGlassControlDark 是浮在深色封面上的顶部按钮用的暗底胶囊，避免浅底发白。
func (a *app) npGlassControlDark(e ui.Element) ui.Element {
	if a.glassOn(ui.Current()) {
		return a.npGlassButton(e)
	}
	return e.Style(mygostyle.Radius(999)).
		Material(forcedGlass{interactive: true, dark: true}).
		Style(mygostyle.BorderWidth(1), mygostyle.BorderColor(white.Alpha(0.14)))
}

func (a *app) stageChromeLight() bool {
	bg := a.stagePalette.ink.bg
	return a.npPane.Get() == paneStage && bg.A != 0 && stageLuminance(bg) > 0.179
}

// stageChromeLightPeek 与 stageChromeLight 同一判据，但在构建体里读当前值，不留下信号依赖。
func (a *app) stageChromeLightPeek() bool {
	bg := a.stagePalette.ink.bg
	return a.npPane.Peek() == paneStage && bg.A != 0 && stageLuminance(bg) > 0.179
}

func (a *app) npStageGlassControl(e ui.Element) ui.Element {
	light := a.stageChromeLight()
	edge := white.Alpha(0.14)
	if light {
		edge = a.stagePalette.ink.primary.Alpha(0.16)
	}
	if a.glassOn(ui.Current()) {
		return e.Style(mygostyle.Height(32), mygostyle.Radius(8)).Material(glass.Glass{Interactive: true})
	}
	return e.Style(mygostyle.Height(32), mygostyle.Radius(8)).
		Material(forcedGlass{interactive: true, dark: !light}).
		Style(mygostyle.BorderWidth(1), mygostyle.BorderColor(edge))
}

// npStageControlText 是舞台控件的文字色：指针在上面时纯白，否则略淡。
func (a *app) npStageControlText(hot *ui.Signal[bool]) mygostyle.Color {
	if a.stageChromeLight() {
		return a.stagePalette.ink.primary
	}
	if hot.Get() {
		return white
	}
	return white.Alpha(0.82)
}

// 右栏沿用当前播放模式，避免看待播或评论时卸载律动和 MV。
func (a *app) choosePane(i int) {
	if drawerPane(i) {
		tr := a.pl.Current()
		if tr == nil || !a.drawerAvailable(tr, i) {
			return
		}
		if pane := a.npPane.Peek(); pane == paneWall || pane == paneWallGrid {
			a.npPane.Set(a.songReadingPane(tr))
		}
		a.toggleNowPlayingDrawer(i)
		return
	}
	// 直接切回到过的模式时截短历史，避免 Esc 在两个模式间来回跳。
	from := a.npPane.Peek()
	if from != i && a.nowPlaying.Peek() {
		if back := slices.Index(a.npHistory, i); back >= 0 {
			a.npHistory = a.npHistory[:back]
		} else if from != paneWall && from != paneWallGrid {
			a.npHistory = append(a.npHistory, from)
		}
	}
	a.selectPlayingMode(i)
}

func (a *app) previousPlayingMode() {
	tabs := a.viewTabs()
	for len(a.npHistory) > 0 {
		end := len(a.npHistory) - 1
		to := a.npHistory[end]
		a.npHistory = a.npHistory[:end]
		if to != a.npPane.Peek() && tabIndex(tabs, to) >= 0 {
			a.selectPlayingMode(to)
			return
		}
	}
	a.nowPlaying.Set(false)
}

func (a *app) selectPlayingMode(i int) {
	if i == paneStage {
		a.stageControls.wake = true
	}
	a.npDrawer.Set(0)
	a.npPane.Set(i)
	if (i == paneLyrics || i == paneStage) && a.settings.LyricsStage != (i == paneStage) {
		a.settings.LyricsStage = i == paneStage
		a.settings.save()
	}
}

// radioChip says which radio plays, over the title: a click on it, or on
// its cross, leaves the radio, playing on the song.
func (a *app) radioChip(name string) {
	exit := Tf("Leave %s", radioLabel(name))
	hot := ui.NewSignal(false)
	chip := pressGlass(ui.ButtonBase(), 999).Key("radio-chip").Style(mygostyle.Gap(5), mygostyle.Padding(3, 6, 3, 8), mygostyle.Margin(0, 0, 4, -8), mygostyle.Radius(999), mygostyle.Align(mygostyle.Center), mygostyle.AlignSelf(mygostyle.Start)).FocusRing(false).Label(exit).Tooltip(exit).OnHover(hot.Set)
	chip.Style(
		mygostyle.Background(ui.AnimateColorTo(func() mygostyle.Color {
			if hot.Get() {
				return a.readingInk().Alpha(0.12)
			}
			return mygostyle.Transparent
		}, ui.Animation{Duration: 120 * time.Millisecond}).Get),
		mygostyle.TextColor(func() mygostyle.Color {
			if hot.Get() {
				return a.readingInk().Alpha(0.85)
			}
			return a.readingInk().Alpha(0.6)
		}),
	)
	chip.Children(func() {
		ui.Icon(iconRadio).Style(mygostyle.Width(12), mygostyle.Height(12))
		ui.Text(radioLabel(name)).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(700), mygostyle.LetterSpacing(0.3))
		ui.Icon(iconX).Style(mygostyle.Width(11), mygostyle.Height(11), mygostyle.Opacity(func() float32 {
			if hot.Get() {
				return 1
			}
			return 0.5
		}))
	})
	chip.OnClick(func() {
		a.exitRadio()
	})
}

func lyricWordProgress(pos, start, end time.Duration) float32 {
	return clamp01(float32((pos - start).Seconds() / max(0.05, (end-start).Seconds())))
}

const amllGlowSteps = 12 // 辉光量化成几档：文字阴影只能在重建时给一个值。

// amllEmphasis 是一个长音的强调参数。取值照 AMLL（amll-dev/applemusic-like-lyrics，AGPL-3.0）的算法，
// 只借鉴参数，代码按 mygo 重写：没有强调的词是零值。
type amllEmphasis struct {
	start  time.Duration
	du     time.Duration // 强调动画的时长，句尾的词按 1.2 倍算
	scale  float32       // 峰值放大
	lift   float32       // 峰值上浮，单位 em
	glow   float32       // 峰值辉光不透明度
	radius float32       // 辉光半径，单位 em
}

// amllLineEmphasis 算出整行每个词的长音强调参数：唱满 1 秒才强调，拉丁词还要 2–7 个字符，句尾的词更重。
func amllLineEmphasis(words []lyrics.Word) []amllEmphasis {
	out := make([]amllEmphasis, len(words))
	for i, w := range words {
		if w.End-w.Start < time.Second {
			continue
		}
		runes := []rune(strings.TrimSpace(w.Text))
		cjk := false
		for _, r := range runes {
			if lyrics.IsCJK(r) {
				cjk = true
				break
			}
		}
		if !cjk && (len(runes) < 2 || len(runes) > 7) {
			continue
		}
		du := max(time.Second, w.End-w.Start)
		amount, blur := float64(du)/float64(2*time.Second), float64(du)/float64(3*time.Second)
		if amount > 1 {
			amount = math.Sqrt(amount)
		} else {
			amount = amount * amount * amount
		}
		if blur > 1 {
			blur = math.Sqrt(blur)
		} else {
			blur = blur * blur * blur
		}
		amount, blur = amount*0.6, blur*0.5
		if i == len(words)-1 {
			amount, blur, du = amount*1.6, blur*1.5, du*6/5
		}
		amount, blur = min(amount, 1.2), min(blur, 0.8)
		out[i] = amllEmphasis{start: w.Start, du: du, scale: float32(0.1 * amount), lift: float32(0.025 * amount), glow: float32(blur), radius: float32(min(0.3, blur*0.3))}
	}
	return out
}

// at 是唱到 pos 时强调的强度：前半段升上去，后半段落回来。
func (e amllEmphasis) at(pos time.Duration) float32 {
	if e.du <= 0 {
		return 0
	}
	x := clamp01(float32((pos - e.start).Seconds() / e.du.Seconds()))
	t := 2 * x
	if x >= 0.5 {
		t = 2*x - 1
		return 1 - t*t*(3-2*t)
	}
	return t * t * (3 - 2*t)
}

// step 是唱到 pos 时的辉光档位。
func (e amllEmphasis) step(pos time.Duration) int {
	return int(e.glow*e.at(pos)*amllGlowSteps + 0.5)
}

// pose 是唱到 pos 时这个词的位置和大小：唱到的词上浮 0.05em，长音再放大上浮。
func (e amllEmphasis) pose(w lyrics.Word, pos time.Duration, size float32) mygostyle.Transform {
	x := clamp01(float32((pos - w.Start).Seconds() / max(time.Second, w.End-w.Start).Seconds()))
	k := e.at(pos)
	return mygostyle.Transform{Y: -0.05*size*(1-(1-x)*(1-x)) - e.lift*size*k, Scale: 1 + e.scale*k}
}

// amllGlowKey 是唱到 pos 时整行各词辉光档位的组合键：任何一个词的档位变了它都会变，用来触发重建。
func amllGlowKey(emphas []amllEmphasis, pos time.Duration) int {
	key := 0
	for _, e := range emphas {
		key = key*16 + e.step(pos)
	}
	return key
}

// 间奏三个点的时间轴，照 AMLL 的 interlude-dots.ts（AGPL-3.0），只借鉴参数。
const (
	amllDotsExit1   = 750 * time.Millisecond // 退场先放大蓄力
	amllDotsExit2   = 250 * time.Millisecond // 再快速缩小，同时渐隐
	amllDotsEnter   = 180 * time.Millisecond // 整组淡入
	amllDotsFade    = 750 * time.Millisecond // 每颗点淡入
	amllDotsStagger = 80 * time.Millisecond  // 三颗点错峰
	amllDotsPeriod  = 4 * time.Second        // 一次呼吸的基准时长
	amllDotsMax     = 1.25                   // 呼吸和蓄力时放大到多少
	amllDotsMin     = 0.4                    // 缩到多小
)

var (
	amllDotsLight = ui.CubicBezier(0.56, 0.01, 0.45, 1)
	amllDotsIn    = ui.CubicBezier(0.59, 0.02, 0.07, 1)
	amllDotsOut1  = ui.CubicBezier(0.14, 0.06, 0.25, 1)
	amllDotsOut2  = ui.CubicBezier(0.29, 0.03, 1, 0.38)
	amllDotsOut   = ui.CubicBezier(0.43, 0.08, 0.83, 0.31)
)

// amllFrac 是 a 占 b 的比例：时长直接相除会取整，要先换成浮点。
func amllFrac(a, b time.Duration) float32 { return float32(a) / float32(b) }

// amllInterludeDots 是间奏三个点在 pos 时刻的样子：三个点各自的不透明度、整组的缩放和不透明度。
// start 到 end 是三个点的演出时间：先错峰淡入、依次点亮、呼吸缩放，退场时先放大再缩小并渐隐，
// 到 end 正好收完；放不下进退场的间奏不显示。主体不足 3 秒时三颗点常亮，不呼吸。
func amllInterludeDots(pos, start, end time.Duration) (dots [3]float32, scale, opacity float32) {
	body := end - start - amllDotsExit1 - amllDotsExit2
	elapsed := pos - start
	if body < 2*amllDotsStagger+amllDotsFade || elapsed < 0 || elapsed >= end-start {
		return
	}
	opacity = amllDotsIn(clamp01(amllFrac(elapsed, amllDotsEnter)))
	// 第三颗点只点亮一部分，剩下的在退场时补齐；主体太短就三颗都常亮。
	target := float32(1)
	segment, third, period := body, body, body
	if body >= 3*time.Second {
		cycles := max(1, int(body/amllDotsPeriod))
		period = body / time.Duration(cycles)
		segment = (body + amllDotsExit1) / 3
		third = body - 2*segment
		target = float32(third) / float32(segment)
	}
	var lit [3]float32
	switch {
	case elapsed >= body:
		out := elapsed - body
		opacity *= 1 - amllDotsOut(clamp01(amllFrac(out-amllDotsExit1, amllDotsExit2)))
		if out < amllDotsExit1 {
			scale = 1 + amllDotsOut1(amllFrac(out, amllDotsExit1))*(amllDotsMax-1)
		} else {
			scale = amllDotsMax - amllDotsOut2(clamp01(amllFrac(out-amllDotsExit1, amllDotsExit2)))*(amllDotsMax-amllDotsMin)
		}
		lit = [3]float32{1, 1, target + (1-target)*clamp01(amllFrac(out, amllDotsExit1))}
	case body < 3*time.Second:
		scale = 1
		lit = [3]float32{1, 1, 1}
	default:
		// 一次呼吸：前半段放大，后半段缩小。
		t := amllFrac(elapsed%period, period)
		angle := 4 * math.Pi * float64(t)
		s, c := math.Sin(angle), math.Cos(angle)
		progress := float32(float64(t) - 0.084*s + 0.008*(1-c) + 0.0046*s*(c-s))
		if progress <= 0.5 {
			scale = 1 + progress/0.5*(amllDotsMax-1)
		} else {
			scale = amllDotsMax - (progress-0.5)/0.5*(amllDotsMax-amllDotsMin)
		}
		light := func(delay, du time.Duration) float32 {
			if elapsed <= delay {
				return 0
			}
			return amllDotsLight(clamp01(amllFrac(elapsed-delay, du)))
		}
		lit = [3]float32{light(0, segment), light(segment, segment), light(2*segment, third) * target}
	}
	for i := range dots {
		t := clamp01(amllFrac(elapsed-time.Duration(i)*amllDotsStagger, amllDotsFade))
		dots[i] = (0.2 + 0.7*clamp01(lit[i])) * t * t
	}
	return
}

func wordNextWait(words []lyrics.Word, pos time.Duration) time.Duration {
	next := time.Duration(-1)
	for _, w := range words {
		end := max(w.End, w.Start+50*time.Millisecond)
		if pos >= w.Start && pos < end {
			return 50 * time.Millisecond
		}
		if pos < w.Start {
			d := w.Start - pos
			if next < 0 || d < next {
				next = d
			}
		}
	}
	return next
}

func (a *app) lyricsPane(tr *music.Track, h float32) {
	reading, activity := a.lyricReading, a.lyricReadActivity
	// 手动翻词后停下三秒，「回到当前句」的圆钮淡到半透明，指针移上去再变实。
	rest, hot := ui.NewSignal(false), ui.NewSignal(false)
	follow := ui.AnimateTo(func() float32 {
		if rest.Get() && !hot.Get() {
			return 0.45
		}
		return 1
	}, ui.Animation{Duration: 200 * time.Millisecond, NonMotion: true})
	type readingState struct {
		reading, playing bool
		activity         int
	}
	ui.Watch(func() readingState {
		return readingState{reading.Get(), a.ps.playing.Get(), activity.Get()}
	}, func(state, _ readingState) {
		rest.Set(false)
		if state.reading && state.playing {
			ui.OnCleanup(ui.Current().After(5*time.Second, func() { reading.Set(false) }))
		}
		if state.reading {
			ui.OnCleanup(ui.Current().After(3*time.Second, func() { rest.Set(true) }))
		}
	})
	// 换句会重建整栏。菜单打开期间延后刷新，关闭后直接跟上播放位置。
	type lyricUpdate struct {
		tick, seek, comments int
		playing              bool
	}
	tick := ui.NewSignal(0)
	menuOpen := ui.NewSignal(false)
	visible := ui.NewSignal(lyricUpdate{})
	ui.Watch(func() lyricUpdate {
		if menuOpen.Get() {
			return visible.Peek()
		}
		next := lyricUpdate{tick: tick.Get(), seek: a.ps.seekRev.Get(), playing: a.ps.playing.Get()}
		if a.settings.HotComments {
			next.comments = a.comments.rev.Get()
		}
		return next
	}, func(next, _ lyricUpdate) { visible.Set(next) })
	// 动画随歌词栏存活，和声边界、翻词和布局重建不能重复触发入场。
	voice := newContentMotion()
	previous := ""
	handoff := func(agent string, dx float32) contentMotion {
		if previous != "" && agent != previous && a.ps.playing.Peek() && !reading.Peek() {
			voice.enter(dx)
		}
		previous = agent
		return voice
	}
	ui.Dynamic(func() {
		visible.Get()
		a.ps.lyricsRev.Get()
		a.lyricsPaneView(tr, h, tick, follow, hot, menuOpen, handoff)
	})
}

// 只有明确标出的版本才当作纯音乐，不能从空结果或「钢琴版」推断。
func (a *app) emptyLyricsLabel(tr *music.Track) string {
	if a.betterLyricsOverrides != nil && a.betterLyricsOverrides.Instrumental(a.betterLyricsSongKey(*tr)) {
		return T("No lyrics. Enjoy the music.")
	}
	if a.pl.LyricsFailed() {
		return T("Couldn't load lyrics")
	}
	if instrumentalVersion(tr.Name) {
		return T("No lyrics. Enjoy the music.")
	}
	if a.pl.LyricsUnsupported() {
		return T("This source doesn't provide lyrics")
	}
	return T("No lyrics")
}

func (a *app) emptyLyricsView(tr *music.Track, ink mygostyle.Color) {
	ui.Text(a.emptyLyricsLabel(tr)).Style(mygostyle.FontSize(24), mygostyle.FontWeight(700), mygostyle.TextColor(ink))
	a.findLyricsButton(tr, ink)
	if a.pl.LyricsFailed() {
		ui.Text(T("You can keep listening and try again.")).Style(mygostyle.FontSize(13), mygostyle.TextColor(ink.Alpha(0.72)))
		pillButton(nil, T("Retry"), ink.Alpha(0.14), ink).Key("retry-lyrics").Label(T("Retry")).Style(mygostyle.Margin(12, 0, 0, 0)).OnClick(a.pl.ReloadLyrics)
		return
	}
	ui.Text(tr.Name).TooltipTruncated().Style(mygostyle.FontSize(13), mygostyle.TextColor(ink.Alpha(0.65)), mygostyle.SingleLine(true))
}

// lyricsPaneView 画出歌词栏；每次重建都会为下一句或下一条热评预约重建。
func (a *app) lyricsPaneView(tr *music.Track, h float32, tick *ui.Signal[int], follow *ui.Animated, hot, menuOpen *ui.Signal[bool], handoff func(string, float32) contentMotion) {
	pl := a.pl
	lines, loaded := pl.Lyrics()
	lines = a.displayedLyrics(tr, lines)
	if len(lines) == 0 {
		col := ui.Column().Style(mygostyle.Grow(1))
		if loaded {
			col.Style(mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
		}
		dim, _, quietWait := a.quietShown(tr, lines, loaded)
		scheduleIn(tick, quietWait)
		quietUnder(col, dim)
		col.Children(func() {
			if !loaded {
				lyricsSkeleton(a.readingShimmer())
				return
			}
			a.emptyLyricsView(tr, a.readingInk())
		})
		a.quietCard(dim, h*0.18)
		return
	}
	pos := a.lyricPosition()
	cur := lyrics.Index(lines, pos)
	if pl.Playing() {
		if wait := nextVocalBoundary(lines, pos); wait > 0 {
			scheduleIn(tick, time.Duration(float64(wait)/max(0.5, pl.Speed()))+time.Millisecond)
		}
	}
	if pl.Playing() && cur+1 < len(lines) {
		next := lines[cur+1].At
		if cur >= 0 && next-lines[cur].End > 4*time.Second && pos < lines[cur].End+time.Second {
			next = lines[cur].End + time.Second
		}
		scheduleIn(tick, time.Duration(float64(next-pos)/max(0.5, pl.Speed()))+20*time.Millisecond)
	}
	interlude := cur < 0 || cur+1 < len(lines) && pos >= lines[cur].End+time.Second && lines[cur+1].At-lines[cur].End > 4*time.Second
	if interlude {
		cur++
	}
	if key := tr.Source + "\x00" + tr.ID; a.lyricTrack != key {
		a.lyricTrack, a.lyricAt = key, -2
		a.lyricScroll = ui.NewScrollState()
	}
	reading := a.lyricReading
	mv := a.mvShown()
	scroll := ui.ScrollView().Key("lyrics").Style(mygostyle.Grow(1), mygostyle.MinHeight(0)).TrackScroll(a.lyricScroll).Label(T("Lyrics")).Focusable()
	if !mv {
		// 首尾也要留够半屏滚动空间，长句换行后仍能把整组原文和译文移到中间。
		scroll.Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxWidth(820), mygostyle.AlignSelf(mygostyle.Center), mygostyle.Padding(h/2, 4))
	} else {
		scroll.Style(mygostyle.Padding(h*0.32, 4, h*0.64, 4))
	}
	read := func() {
		a.lyricAt = -2
		reading.Set(true)
		bump(a.lyricReadActivity)
	}
	scroll.OnScroll(func(ev ui.ScrollEvent) bool {
		if ev.DY != 0 {
			read()
		}
		return false
	}).OnKey(func(ev ui.KeyEvent) bool {
		switch ev.Key {
		case ui.KeyUp, ui.KeyDown, ui.KeyPageUp, ui.KeyPageDown, ui.KeyHome, ui.KeyEnd:
			read()
		}
		return false
	})
	dim, quiet, quietWait := a.quietShown(tr, lines, loaded)
	scheduleIn(tick, quietWait)
	if dim > 0.98 {
		scroll.Style(mygostyle.Opacity(0)).IgnoreInput(true)
	}
	defer a.quietCard(dim, h*0.18)
	font := min(float32(36), max(24, ui.Current().Size().Get().Width*0.028))
	a.timedLines(scroll, func() []lyrics.Line { return lines }, func() int { return cur }, linesStyle{height: h, size: font, weight: 700, lineHeight: 1.25, shadow: mv, lyricTiming: true, centerLine: !mv, interlude: interlude, reading: reading, menuOpen: menuOpen, handoff: handoff}, func() bool { return quiet }, nil)
	ui.Show(reading.Get, func() {
		// 跟随按钮放在右下角，避免挡住歌词行首。
		label := T("Back to Current Line")
		ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Bottom(16), mygostyle.Right(18), ui.LiveOpacity(follow)).Children(func() {
			a.npGlassButton(iconButton(iconFollowLyrics, 16, a.readingInk(), label)).Key("follow-lyrics").Tooltip(label).OnHover(hot.Set).OnClick(func() { reading.Set(false) })
		})
	})
}

// linesStyle is how timedLines sets its lines: the size, weight and
// leading of their type; quiet nearly hides them, under a hot comment.
type linesStyle struct {
	height      float32
	size        float32
	weight      int
	lineHeight  float32
	quiet       bool
	shadow      bool
	lyricTiming bool // 播客字幕复用此视图，但不能套用歌曲歌词偏移。
	centerLine  bool
	handoff     func(string, float32) contentMotion
	interlude   bool
	reading     *ui.Signal[bool]
	menuOpen    *ui.Signal[bool]
}

// 只有当前句跟随右栏宽度变化。手动翻词时移除定位点，保留阅读位置。
func (a *app) followTimedLine(scroll, line ui.Element, index int, st linesStyle) {
	fraction := float32(0.355)
	if st.centerLine {
		fraction = 0.5
	}
	ui.Dynamic(func() {
		drawer := a.npDrawer.Get()
		if st.centerLine && drawer != 0 {
			// 拖动右栏会让前面的长句换行，即使暂停也要按新布局重新定位当前句。
			a.widthRev.Get()
		}
		smooth := a.lyricAt >= 0 && a.lyricAt != index
		a.lyricAt = index
		// 右栏开合或换面板时封面列有 200ms 过渡，歌词可用宽度逐帧变化：只在切换后的过渡里逐帧按实际视口高度对齐，稳定后不再请求帧。
		moved := a.lyricDrawerSeen != drawer
		a.lyricDrawerSeen = drawer
		if moved {
			lastW, lastH, still := float32(-1), float32(-1), 0
			follow := ui.OnFrame(func(ui.Frame) bool {
				box, lb := scroll.LayoutBounds(), line.LayoutBounds()
				if box.H <= 0 || lb.H <= 0 {
					return true
				}
				first := lastW < 0
				if first || box.W != lastW || lb.H != lastH {
					lastW, lastH, still = box.W, lb.H, 0
					// 平滑换句的首帧交给锚点做动画；其余情况直接对齐，锚点高度与视口不一致时也不会把当前句推到边缘。
					if !smooth || !first {
						a.lyricScroll.ScrollTo(0, lb.Y+lb.H/2-box.Y+a.lyricScroll.Y()-box.H*fraction)
					}
				} else if still++; still > 3 {
					return false
				}
				return true
			})
			ui.OnCleanup(follow.Stop)
		}
		// 入场时 ScrollIntoView 会算上整页的位移，改用首帧排版后不含动画的坐标。
		if !ui.Untrack(func() bool { return a.npAtRest(true) }) || a.npPane.Peek() == paneMV {
			loop := ui.OnFrame(func(ui.Frame) bool {
				box, lb := scroll.LayoutBounds(), line.LayoutBounds()
				if box.H <= 0 || lb.H <= 0 {
					return true
				}
				target := lb.Y + lb.H/2 - box.Y + a.lyricScroll.Y() - box.H*fraction
				if smooth {
					a.lyricScroll.ScrollTo(0, target, ui.Smooth)
				} else {
					a.lyricScroll.ScrollTo(0, target)
				}
				return false
			})
			ui.OnCleanup(loop.Stop)
			return
		}
		// 普通歌词直接对齐整行。播客字幕保留向下延伸的定位点，让当前句落在视口上部。
		anchor := line
		if !st.centerLine {
			anchor = ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(mygostyle.Percent(50)),
				mygostyle.Height(st.height*(1-2*fraction))).PassThrough(true)
		}
		opts := ui.ScrollIntoViewOptions{Align: mygostyle.Center}
		if smooth {
			opts.Animation = &ui.Smooth
		}
		anchor.ScrollIntoView(opts)
	})
}

// timedLines 跟随当前句，点击行可跳转。首句之前 cur 为 -1 时不高亮。
func (a *app) timedLines(scroll ui.Element, linesFn func() []lyrics.Line, curFn func() int, st linesStyle, quietFn func() bool, foot func()) {
	c := ui.Current()
	pl := a.pl

	indices := ui.NewMemoFunc(func() []int {
		n := len(linesFn())
		out := make([]int, n)
		for i := range n {
			out[i] = i
		}
		return out
	}, slices.Equal)

	follow := ui.NewMemo(func() int {
		if st.reading != nil && st.reading.Get() {
			return -2
		}
		return curFn()
	})
	ui.Watch(follow.Get, func(i, _ int) {
		if i == -1 {
			a.lyricAt = -1
			a.lyricScroll.ScrollTo(0, 0)
		}
	})

	layers := lyricLayers{Hidden: [3]bool{false, true, false}}.normalized()
	var left, right string
	var pos time.Duration
	if st.lyricTiming {
		layers, _ = a.playbackLayers(pl.Current())
		left, right = duetAgents(linesFn())
		pos = a.lyricPosition()
	}
	var incoming contentMotion
	if i := curFn(); left != "" && i >= 0 && i < len(linesFn()) && !st.interlude && st.handoff != nil {
		l := linesFn()[i]
		if !l.IsChorus && (l.AgentID == left || l.AgentID == right) && !lyrics.IsCredit(l.Text) {
			dx := float32(-7)
			if l.AgentID == right {
				dx = 7
			}
			incoming = st.handoff(l.AgentID, dx)
		}
	}

	black := mygostyle.RGB(0, 0, 0)
	scroll.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{Color: mygostyle.Transparent, At: 0}, {Color: black, At: 0.14}, {Color: black, At: 0.8}, {Color: mygostyle.Transparent, At: 1},
	}}})
	scroll.Children(func() {
		ui.Column().Style(mygostyle.Gap(6)).Children(func() {
			ui.For(indices, func(i int) int { return i }, func(i int) {
				lines := ui.Untrack(linesFn)
				if i >= len(lines) {
					return
				}
				l := lines[i]
				lang := lyrics.Lang(lines)
				hovered := ui.NewSignal(false)
				align := mygostyle.Start
				var backgrounds []lyrics.Line
				singing, harmony := false, false
				if st.lyricTiming {
					align = mygostyle.Center
					if left != "" && !l.IsChorus && !lyrics.IsCredit(l.Text) {
						switch l.AgentID {
						case left:
							align = mygostyle.Start
						case right:
							align = mygostyle.End
						}
					}
					singing = l.EndSource && l.At <= pos && pos < l.End
					for _, v := range l.BackgroundVocals {
						bg := vocalLine(v)
						backgrounds = append(backgrounds, bg)
						harmony = harmony || bg.At <= pos && pos < bg.End
					}
				}
				on := ui.NewMemo(func() bool { return curFn() == i || singing })

				// 歌词靠亮度区分主次；整句缩放会在跟随滚动时让字形反复跳动。
				var scale *ui.Animated
				if !st.lyricTiming {
					scale = ui.AnimateTo(func() float32 {
						if on.Get() {
							return 1
						}
						return 0.94
					}, ui.Animation{Spring: ui.SpringOptions{Duration: 600 * time.Millisecond, Bounce: 0.1}})
				}

				alpha := ui.AnimateTo(func() float32 {
					al := float32(0.36)
					if on.Get() || harmony {
						al = 1
						if st.interlude {
							al = 0.68
						}
					} else if hovered.Get() {
						al = 0.82
					} else if distance := abs32(float32(curFn() - i)); curFn() >= 0 && distance <= 2 {
						if distance == 1 {
							al = 0.55
						} else {
							al = 0.42
						}
					}
					if quietFn != nil && quietFn() {
						// Nearly gone under a hot comment.
						al *= quietFaded
					}
					return al
				}, ui.Animation{Duration: 240 * time.Millisecond, NonMotion: true})

				line := ui.ButtonBase().Key(i).Style(
					mygostyle.Direction(mygostyle.Vertical), mygostyle.Align(align),
					mygostyle.Padding(10, 12), mygostyle.Radius(12), mygostyle.Gap(6),
					mygostyle.Hover(mygostyle.Background(a.readingInk().Alpha(0.06))),
					mygostyle.Origin(0, 0.5),
				).FocusRing(false).Label(l.Text).OnHover(func(in bool) { hovered.Set(in) })
				if scale != nil {
					line.Style(ui.LivePose(ui.AnimatedPose{Scale: scale}))
				}
				if left != "" && align != mygostyle.Center && curFn() == i {
					incoming.apply(line)
				}

				line.Children(func() {
					ui.Show(func() bool { return follow.Get() == i }, func() {
						a.followTimedLine(scroll, line, i, st)
					})
					// The line fades at paint time without rebuilding styles.
					text := ui.Column().Style(
						mygostyle.Align(align), mygostyle.TextAlign(align), mygostyle.Gap(6),
						ui.LiveOpacity(alpha),
					)
					// 收在歌词栏中间，两位歌手沿内侧边沿对齐；合唱和未标声部的行仍共用中线。
					if left != "" && align != mygostyle.Center {
						text.Style(mygostyle.AlignSelf(mygostyle.Center), mygostyle.Width(mygostyle.Percent(66)), mygostyle.Gap(4))
					}
					// 当前句保持清晰，暂停、翻词或悬停时也清除模糊。
					var soft *ui.Animated
					if st.lyricTiming && !a.settings.ClearLyricNeighbors {
						soft = ui.AnimateTo(func() float32 {
							cur := curFn()
							if on.Get() || cur < 0 || hovered.Get() || !a.ps.playing.Get() || (st.reading != nil && st.reading.Get()) {
								return 0
							}
							// 双语长句换行后，视口可能只剩前后两句。相邻句轻微虚化，往外每句再加字号的 5%。
							distance := max(0, abs32(float32(i-cur))-0.3)
							return min(5, distance*st.size*0.05)
						}, ui.Animation{Duration: 220 * time.Millisecond, NonMotion: true})
					}
					soften := func(e ui.Element) ui.Element {
						if soft != nil {
							e.Style(mygostyle.Blur(func() float32 { return soft.Get() }))
						}
						return e
					}
					if st.shadow {
						text.Style(ui.TextShadow(0, 1, 4, mygostyle.RGBA(0, 0, 0, 0.65)))
					}
					text.Children(func() {
						// 和声和主句共用逐字时钟，但各按自己的时间区间点亮。
						vocal := func(l lyrics.Line, st linesStyle, active func() bool, opacity float32, background bool) {
							paint := func(e ui.Element) {
								e.Style(mygostyle.Opacity(opacity))
								if !background {
									soften(e)
								}
							}
							if len(l.Words) > 0 {
								ui.Show(active, func() {
									// The line sung lights up word by word as it is sung.
									wpos := ui.NewSignal(pl.Position()).OwnedWrite()
									wtick := ui.NewSignal(0).OwnedWrite()
									glowKey := ui.NewSignal(0).OwnedWrite()
									emphas := amllLineEmphasis(l.Words)
									type wordWatch struct {
										playing bool
										quiet   bool
										seek    int
										tick    int
									}
									ui.Watch(func() wordWatch {
										return wordWatch{
											playing: a.ps.playing.Get(),
											quiet:   quietFn != nil && quietFn(),
											seek:    a.ps.seekRev.Get(),
											tick:    wtick.Get(),
										}
									}, func(ws, _ wordWatch) {
										pos := pl.Position()
										if st.lyricTiming {
											pos = a.lyricPosition()
										}
										wpos.Set(pos)
										glowKey.Set(amllGlowKey(emphas, pos))
										if !ws.playing || ws.quiet {
											return
										}
										wait := wordNextWait(l.Words, pos)
										if wait < 0 {
											return
										}
										cancel := c.After(time.Duration(float64(wait)/max(0.5, pl.Speed()))+5*time.Millisecond, func() {
											wtick.Set(wtick.Peek() + 1)
										})
										ui.OnCleanup(cancel)
									})
									// 文字阴影不能跟着时间变，长音强调时按辉光档位重建整行词。
									ui.Dynamic(func() {
										glowKey.Get()
										paint(ui.RichText(func() {
											for wi, wd := range l.Words {
												w, e := wd, emphas[wi]
												step := ui.NewMemo(func() int {
													lit := clamp01(float32((wpos.Get() - w.Start).Seconds() / max(0.05, (w.End-w.Start).Seconds())))
													return int(lit*20 + 0.5)
												})
												attrs := []mygostyle.Attr{
													mygostyle.TextColor(func() mygostyle.Color {
														base := float32(.38)
														if left != "" && !background && align != mygostyle.Center {
															// 对唱交叠时，新声部的起音不能比上一句的译文还暗。
															base = .62
														}
														return a.readingInk().Alpha(base + (1-base)*float32(step.Get())/20)
													}),
													// 唱到的词上浮，长音再放大。
													ui.LivePose(func() mygostyle.Transform { return e.pose(w, wpos.Get(), st.size) }),
												}
												if g := e.step(wpos.Peek()); g > 0 {
													attrs = append(attrs, ui.TextShadow(0, 0, e.radius*st.size, a.readingInk().Alpha(e.glow*float32(g)/amllGlowSteps)))
												}
												ui.Text(w.Text).Key(wi).Style(attrs...)
											}
										}).Key("words").Lang(lang).Style(mygostyle.FontSize(st.size), mygostyle.FontWeight(mygostyle.Weight(st.weight)), mygostyle.LineHeight(st.lineHeight), mygostyle.LetterSpacing(-0.4)))
									})
								}, func() {
									paint(ui.Text(l.Text).Lang(lang).Style(mygostyle.FontSize(st.size), mygostyle.FontWeight(mygostyle.Weight(st.weight)), mygostyle.LineHeight(st.lineHeight), mygostyle.LetterSpacing(-0.4), mygostyle.TextColor(a.readingInk())))
								})
							} else {
								paint(ui.Text(l.Text).Lang(lang).Style(mygostyle.FontSize(st.size), mygostyle.FontWeight(mygostyle.Weight(st.weight)), mygostyle.LineHeight(st.lineHeight), mygostyle.LetterSpacing(-0.4), mygostyle.TextColor(a.readingInk())))
							}
						}
						values := [3]string{l.Text, l.Romanization, l.Translation}
						sizes := [3]float32{st.size, 14, 17}
						// 没有对应译文或注音的句子仍可读，不能留下可点击的空行。
						fallback := (values[1] == "" || layers.Hidden[1]) && (values[2] == "" || layers.Hidden[2])
						for _, k := range layers.Order {
							if values[k] == "" || layers.Hidden[k] && !(k == originalLayer && fallback) {
								continue
							}
							size := sizes[k] * float32(layers.Scale[k]) / 100
							alpha := float32(layers.Alpha[k]) / 100
							if k == originalLayer {
								main := st
								main.size = size
								vocal(l, main, on.Get, alpha, false)
								continue
							}
							weight := mygostyle.Weight(500)
							if k == romanLayer {
								weight = 400
							}
							label := ui.Text(values[k]).Style(mygostyle.FontSize(size), mygostyle.FontWeight(weight), mygostyle.TextColor(a.readingInk().Alpha(alpha)))
							if soft != nil {
								label.Style(mygostyle.Blur(func() float32 { return min(1, soft.Get()*0.4) }))
							}
						}
						if st.lyricTiming {
							for j, bg := range backgrounds {
								if bg.Text == "" {
									continue
								}
								live := bg.At <= pos && pos < bg.End
								opacity := float32(.38)
								if live {
									opacity = .78
								}
								small := st
								small.size = max(13, st.size*.58)
								small.weight = 450
								ui.Column().Key(j).Style(mygostyle.Align(align), mygostyle.TextAlign(align)).Children(func() {
									vocal(bg, small, func() bool { return live }, opacity, true)
								})
							}
						}
					})
					if st.lyricTiming && !a.inAudiobook() && !lyrics.IsCredit(l.Text) {
						if tr := pl.Current(); tr != nil && tr.ShowID == "" {
							a.lyricLineActions(line, hovered, st.menuOpen, tr, l, i)
						}
					}
				})
				line.OnClick(func() {
					if st.lyricTiming {
						a.lyricAt = -2
						st.reading.Set(false)
						if a.loopStart.Peek() != nil {
							a.finishLineLoop(i)
							return
						}
						a.seekLyric(l.At)
					} else {
						pl.Seek(l.At)
					}
				})
				if st.interlude && curFn() == i {
					// 间奏三个点：画在下一句上方的空隙里，不占布局。前奏从 0 开始；句间从上一句结束后 1.5 秒开始
					// （切到下一句后再等 0.5 秒让歌词滚到位），到这一句开始时正好收完。
					from := time.Duration(0)
					if i > 0 {
						from = lines[i-1].End + 1500*time.Millisecond
					}
					ink, dim := a.readingInk(), float32(1)
					if quietFn != nil && quietFn() {
						dim = quietFaded
					}
					line.Draw(func(p *ui.Painter, r ui.Rect) {
						dots, scale, opacity := amllInterludeDots(a.lyricPosition(), from, l.At)
						if opacity <= 0 {
							return
						}
						if p.ReduceMotion() {
							scale = 1
							p.RepaintAfter(100 * time.Millisecond)
						} else if pl.Playing() {
							p.AnimationFrameRate(30)
						}
						// 圆点直径 0.3em、间距 0.18em，整组以自己的中心缩放。
						d, gap := 0.3*st.size, 0.18*st.size
						cx, cy := r.X+r.W/2, r.Y-3
						for k, o := range dots {
							half := d * scale / 2
							x := cx + (float32(k)-1)*(d+gap)*scale
							p.Fill(ui.Rect{X: x - half, Y: cy - half, W: 2 * half, H: 2 * half}, ink.Alpha(o*opacity*dim), half)
						}
					})
				}
			})
		})
		if foot != nil {
			foot()
		}
	})
}

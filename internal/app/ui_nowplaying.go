package app

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

var white = mygostyle.RGB(255, 255, 255)

// npSpring is how Now Playing comes and goes, sliding or growing out of the
// player bar's cover and shrinking back into it, and how it springs back
// from a pull too short to close it.
var npSpring = ui.SpringOptions{Duration: 340 * time.Millisecond}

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
		return a.npT >= 1 && a.npShift == 0 && !a.npHeld
	}
	return a.npT <= 0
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
func (a *app) nowPlayingLayer(open, settled bool) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, h := sz.Width, sz.Height
	layer := ui.Box().Key("now-playing-layer").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0))
	// Unless it grows out of the cover, an experiment, it slides up, or
	// with less motion only fades.
	reduce := c.Preferences().ReduceMotion
	a.npStill = reduce || !a.settings.GrowFromCover
	slide := a.npStill && !reduce
	spring := npSpring
	// TODO(mygo 1.0): Dragged is gone: .OnPointer gets the moves of a press on the element (Kind ui.PointerMove, X and Y in its box) wherever the pointer goes; .Draggable(offset, ui.DraggableOptions{…}) moves it with a *ui.Signal[ui.Point]
	_, dy, held := layer.Dragged()
	held = held && open
	if held {
		a.npPull += dy
	}
	// TODO(mygo 1.0): DragEnded() is gone: use .OnDragging(func(bool) { … })
	if _, vy, ok := layer.DragEnded(); ok && open {
		if a.npPull > h*0.2 || a.npPull > 24 && vy > 700 {
			// Let go far enough, or thrown: it falls the rest of the way
			// as fast as it was thrown.
			a.nowPlaying, open = false, false
			spring.Velocity = -max(vy, 0) / h
		}
	}
	if !held {
		a.npPull = 0
	}
	a.npHeld = held

	target := float32(0)
	if open {
		target = 1
	}
	var t, shift float32
	if reduce {
		// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
		t = layer.AnimateTo("open", target, npFade)
	} else {
		t = layer.AnimateTo("open", target, ui.Animation{Spring: spring})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if held {
		// Pulled up, it gives less and less.
		// TODO(mygo 1.0): animations keyed on an element are gone: Jump, Velocity and Settled are methods of the *ui.Animated made once (see docs/ui/migration.md#animation)
		shift = layer.Jump("pull", ui.Rubberband(a.npPull, 0, h, h))
	} else {
		shift = layer.AnimateTo("pull", 0, ui.Animation{Spring: npSpring})
	}
	fresh, was := a.npT <= 0 && t > 0, a.npT
	a.npT, a.npShift = t, shift
	if a.npAtRest(open) != settled {
		// Another build, for the page under it to come or go, and the
		// bar's cover with it.
		// TODO(mygo 1.0): c.AnimationFrame is gone: an animated value (ui.NewAnimated, ui.Spring) or ui.OnFrame asks for frames while it moves; in a Draw, p.RepaintNext()
		c.AnimationFrame()
	}
	// Back in the bar, it shows a frame more, its cover over the bar's:
	// the bar, built before it, hid its own cover in this frame, and
	// shows it from the next.
	if t <= 0 && !open && was <= 0 || a.pl.Current() == nil && a.wallBrowse == nil {
		// Closed: nothing to paint or click.
		if a.mv.player != nil || a.mv.proxy != nil || a.mv.key != "" {
			a.closeMV()
		}
		// TODO(mygo 1.0): .Invisible is an attribute now: put s.Invisible(…) in the element's Style, given a signal or a function of the state
		layer.Invisible()
		a.queueAt = -1
		return
	}
	switch {
	case fresh:
		// Its first frame lays it out, for what flies to its place to know
		// where that is; it shows from the next.
		// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
		layer.Style(ui.LiveOpacity(0))
		c.AnimationFrame()
	case slide:
		// It follows a pull down, as it does growing out of the cover.
		if k := 1 - clamp01(t); k > 0 || shift != 0 {
			// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
			layer.Translate(0, h*k+shift)
		}
	case a.npStill:
		if t < 1 {
			// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
			layer.Style(ui.LiveOpacity(max(t, 0)))
		}
	default:
		a.npCard(layer, t, shift, w, h)
	}
	if !open {
		// On its way out, the window under it takes the clicks.
		layer.PassThrough()
	}
	layer.Children(func() { a.nowPlayingView() })
}

// npCard clips the layer to the card Now Playing is, t of the way open,
// from the player bar's cover to the window, and moves it shift down, a
// little smaller and rounder for it.
func (a *app) npCard(layer ui.Element, t, shift, w, h float32) {
	k := 1 - clamp01(t) // how near the bar's cover it is
	pulled := clamp01(shift / h)
	if k == 0 && shift == 0 {
		return
	}
	from := a.npFromRect(w, h)
	radius := npFromRadius*k + 28*clamp01(shift/120)
	layer.ClipInset(from.Y*k, (w-from.X-from.W)*k, (h-from.Y-from.H)*k, from.X*k, radius)
	if shift != 0 {
		s := 1 - 0.12*pulled
		layer.TransformOrigin(0.5, 0).Scale(s, s).Translate(0, shift)
	}
}

// npFromRect is the player bar's cover, in a window w by h, that Now
// Playing grows out of: where the bar last showed it, or where the bar
// would, before it has.
func (a *app) npFromRect(w, h float32) ui.Rect {
	if a.npFrom.W > 0 {
		return a.npFrom
	}
	// 对齐底部悬浮玻璃播放胶囊（Left:16, PaddingX:16, Bottom:12, Height:72）内小封面默认位置。
	return ui.Rect{X: sidebarWidth + 32, Y: h - 72, W: 48, H: 48}
}

// npMorph moves e, a cover of Now Playing, out of the player bar's cover
// to its place as Now Playing opens, and back into it as it closes: the
// song in the bar grows into the view.
func (a *app) npMorph(e ui.Element) ui.Element {
	c := ui.Current()
	if a.npT >= 1 || a.npStill {
		return e
	}
	b := e.LayoutBounds()
	if b.W <= 0 {
		// Not laid out yet: the next frame places it.
		// TODO(mygo 1.0): c.AnimationFrame is gone: an animated value (ui.NewAnimated, ui.Spring) or ui.OnFrame asks for frames while it moves; in a Draw, p.RepaintNext()
		c.AnimationFrame()
		return e.Style(ui.LiveOpacity(0))
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, h := sz.Width, sz.Height
	from := a.npFromRect(w, h)
	k := 1 - a.npT
	s := 1 + (from.W/b.W-1)*k
	return e.TransformOrigin(0, 0).Scale(s, s).Translate((from.X-b.X)*k, (from.Y-b.Y)*k)
}

// npBreathe scales e, a cover that breathes, to scale: there as a pose
// moves it, while Now Playing is open, and at once on its way to or from
// the bar, coming to its full size as it gets there, the size of the
// bar's cover it takes the place of.
func (a *app) npBreathe(e ui.Element, scale float32) {
	if a.npT < 1 && !a.npStill {
		s := lerp(1, scale, clamp01(a.npT))
		e.Scale(s, s)
		return
	}
	e.AnimatePose(mygostyle.Transform{Scale: scale}, ui.Animation{Spring: ui.SpringOptions{Duration: 600 * time.Millisecond, Bounce: 0.25}})
}

// npRadius is the corner radius, r at rest, of a cover size across that
// npMorph moves: its corners, shrinking with it, stay as round on screen
// as they are on its way to the bar's cover's, and are that round as it
// gets there, rather than going sharp and rounding at once as the bar's
// cover takes its place.
func (a *app) npRadius(r, size float32) float32 {
	c := ui.Current()
	if a.npT >= 1 || a.npStill {
		return r
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, h := sz.Width, sz.Height
	k := 1 - clamp01(a.npT)
	s := 1 + (a.npFromRect(w, h).W/size-1)*k // as npMorph scales it
	return min(lerp(r, npFromRadius, k)/s, size/2)
}

// npFromRadius is the corner radius of the player bar's cover.
const npFromRadius = 8

// npRise fades e in and lifts it into place as Now Playing opens, once the
// cover is on its way: the nth of the things that do, one after another,
// going again the other way as it closes.
func (a *app) npRise(e ui.Element, n int) ui.Element {
	if a.npT >= 1 || a.npStill {
		return e
	}
	from := 0.3 + 0.07*float32(n)
	k := smoothstep(from, from+0.4, a.npT)
	return e.Style(ui.LiveOpacity(k)).Translate(0, 24*(1-k))
}

// nowPlayingView fills the window with what plays: its cover over a slow
// drift of its own colors, the controls, and lyrics that follow the song.
func (a *app) nowPlayingView() {
	c := ui.Current()
	a.backdropCache.covered = ui.Rect{} // 只相信本次构建的舞台；切页、无歌词或尺寸变动时完整绘制。
	pl := a.pl
	tr := pl.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, h := sz.Width, sz.Height
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if tr == nil && a.wallBrowse != nil {
		// 还没在播放：浏览墙自己铺满，不画封面、页签和播控。
		root := ui.Box().Key("now-playing").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Background(mygostyle.Hex("#0b0b0d")), mygostyle.TextColor(white))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		pointerIn := root.Hovered()
		root.Children(func() { a.wallPane(nil, nil, white, w, h, pointerIn) })
		return
	}
	art := a.art.get(sized(tr.Album.ImageURL, 600), true)
	// The colors stay the last song's while its cover loads, rather than
	// going gray between the two.
	shown := art
	if art == nil && tr.Album.ImageURL != "" {
		shown = a.npArt
	}
	if a.npPane == paneStage && (art == nil || art.failed) {
		// 封面刚切换时不要用上一首的强调色冒充本曲的本地配色。
		shown = nil
	}
	a.npArt = shown
	tint := mygostyle.RGB(120, 120, 130)
	if shown != nil && !shown.failed {
		tint = shown.tint
	}
	accent := tint.Mix(white, 0.45)
	if a.npPane == paneStage {
		a.stagePalette.ink = a.resolveStageInk(tr, accent)
		// 先更新色板，暂停时换歌或切配色也能在同一帧换底色和原生控件。
		// TODO(mygo 1.0): c.WindowHidden() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
		if a.webStageVisible() && a.stageWeb.view != nil && !c.WindowHidden() {
			a.updateWebStage(tr, art)
		}
		if a.webStageVisible() && a.stageWeb.ink.bg.A != 0 {
			a.stagePalette.ink = a.stageWeb.ink
		}
		accent = a.stagePalette.ink.accent
	}

	// Near the bar, the card is only its cover, the rest gone clear.
	bg := mygostyle.Hex("#0b0b0d")
	readingStage := a.npPane == paneStage && (a.stageStyleFor(tr) == "fume" || a.stageStyleFor(tr) == "cadenza") && !a.settings.Fog
	if readingStage {
		bg = tint.Mix(bg, 0.84)
	}
	if a.npPane == paneStage && a.stagePalette.ink.bg.A != 0 {
		bg = a.stagePalette.ink.bg
	}
	if t := a.npT; t < 1 && !a.npStill {
		bg = bg.Alpha(smoothstep(0, 0.35, t))
	}
	root := ui.Box().Key("now-playing").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Background(bg), mygostyle.TextColor(white))
	// The pointer is over the view whenever it is in the window.
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	pointerIn := root.Hovered()
	root.Children(func() {
		// 在线 MV 背景：歌有绑定且当前视图该显示时，静音视频铺在最底层。
		// 无绑定或关闭时保持原封面背景，不占解码器。
		if a.mvShown() {
			a.openMV()
			a.mvLayer(tr, w, h)
		} else if a.mv.player != nil || a.mv.proxy != nil || a.mv.key != "" {
			// 离开 MV 页、减少动态效果或关掉 MV 时，不再让静音视频占用解码器。
			a.closeMV()
		}
		// Its colors bloom out of the bar's cover as it opens.
		bloom := ui.Box().Key("bloom").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0)).PassThrough(true)
		if t := a.npT; t < 1 && !a.npStill {
			from := a.npFromRect(w, h)
			s := 1 + 0.3*(1-clamp01(t))
			// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
			// TODO(mygo 1.0): a transform's origin is an attribute in 1.0 (s.Origin(x, y), fractions of the box, its center when not set)
			// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
			bloom.Style(ui.LiveOpacity(smoothstep(0.05, 0.55, t))).
				TransformOrigin((from.X+from.W/2)/w, (from.Y+from.H/2)/h).Scale(s, s)
		}
		bloom.Children(func() {
			if a.webStageVisible() {
				return
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.npPane == paneStage && a.stagePalette.ink.bg.A != 0 {
				// 无视频时根节点已经铺好实底，省去一遍全屏混合。
				if a.mvShown() && a.mv.hasPicture(tr) {
					// TODO(mygo 1.0): .Background(bg.Alpha(0.90)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Key("song-stage-color").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Bottom(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Background(bg.Alpha(0.90))).PassThrough(true)
					return
				}
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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
			useMaterial := !c.Preferences().ReduceTransparency && a.npPane != paneWall
			if a.npPane == paneStage && a.settings.CoverBackdrop {
				// 舞台每拍都要重绘，用封面缓存里的模糊图；无封面的渐变本身就是平滑的。
				useMaterial = false
			}
			// MV 已经是背景了，封面背景不再画，免得把视频盖住。
			if !a.mvShown() || !a.mv.hasPicture(tr) {
				a.backdrop(shown, tint, useMaterial)
			}
			style := a.settings.CoverBackdropStyle
			if a.settings.Fog {
				style = defaultCoverBackdropStyle()
			}
			radius := 80 * clamp01(float32(style.Blur/100))
			blur := a.settings.CoverBackdrop && useMaterial && radius > 0
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch {
			case a.npPane == paneStage && a.settings.CoverBackdrop:
				// 律动舞台无左侧卡片，轻柔模糊底层封面并压低亮度，避免封面细节与大字歌词争夺视线。
				// TODO(mygo 1.0): .Background(mygostyle.RGBA(8, 9, 13, 0.24*style.shadeScale())) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				shade := ui.Box().Key("np-stage-blur").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Background(mygostyle.RGBA(8, 9, 13, 0.24*style.shadeScale()))).PassThrough(true)

				if blur {
					shade.Material(glass.Blur{Radius: radius * 0.65})
				}
			case blur && !(a.mvShown() && a.mv.hasPicture(tr)):
				// blur.go 只读取 Mask.From/To 端点透明度；从窗口 26% 处向右侧歌词区渐进模糊，保留左侧清晰封面光影。
				// TODO(mygo 1.0): .Left(w * 0.26) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Key("np-pane-blur").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(w*0.26), mygostyle.Right(0), mygostyle.Bottom(0)).PassThrough(true).
					Material(glass.Blur{Radius: radius, Mask: &ui.LinearGradient{From: mygostyle.Transparent, To: mygostyle.RGB(0, 0, 0), Angle: 90}})
			}
		})
		// Over the backdrop, which is positioned too: positioned elements
		// paint over those in the flow.
		body := ui.Column().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0))
		if a.mvShown() && a.mv.hasPicture(tr) {
			// 正文的空白区要把指针事件交给画面，歌词和按钮仍可操作。
			body.PassThrough()
		}
		body.Children(func() { a.nowPlayingBody(tr, art, accent, w, h, pointerIn) })
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.mvShown() {
			if label := a.mvFailureLabel(tr); label != "" {
				ui.Row().Key("mv-failure").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Right(24), mygostyle.Bottom(84), mygostyle.Height(36)).Children(func() {
					// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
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
	a.mvSync(tr)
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
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.mv.player != nil {
			picture = ui.Video(a.mv.player).Key("mv-picture")
		} else {
			picture = ui.Image(a.mv.frame).Key("mv-picture")
		}
		picture.Fill().Fit(ui.Cover).Label(T("MV picture")).Blur(float32(a.settings.MVBlur)).Scale(scale, scale).
			Draggable(&a.mv.pan, ui.DraggableOptions{Bounds: bounds, Rigid: true})
		if _, _, ended := picture.DragEnded(); ended && w > 0 && h > 0 {
			panX, panY := float64(a.mv.pan.X/w*100), float64(a.mv.pan.Y/h*100)
			if panX != a.settings.MVPanX || panY != a.settings.MVPanY {
				a.settings.MVPanX, a.settings.MVPanY = panX, panY
				if err := a.settings.save(); err != nil {
					a.toast = T("Could not save display preferences")
				}
			}
		}
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if brightness := float32(a.settings.MVBrightness); brightness != 100 {
		// shortcut: 叠层近似亮度，MyGo 提供视频色彩滤镜后可改为逐像素调节。
		tint, opacity := mygostyle.RGB(0, 0, 0), (100-brightness)/100
		if opacity < 0 {
			tint, opacity = white, -opacity*0.75
		}
		// TODO(mygo 1.0): .Background(tint.Alpha(opacity)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.settings.MVOverlay > 0 {
		// TODO(mygo 1.0): .Background(mygostyle.RGBA(0, 0, 0, float32(a.settings.MVOverlay/100))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Key("mv-overlay").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Background(mygostyle.RGBA(0, 0, 0, float32(a.settings.MVOverlay/100)))).PassThrough(true)

	}
}

func (a *app) nowPlayingBody(tr *music.Track, art *artwork, accent mygostyle.Color, w, h float32, pointerIn bool) {
	pl := a.pl
	a.commentsFor(tr)
	// An episode has what it is about and its captions in place of lyrics; a
	// song, lyrics in place of those. Comments are for a source that has them.
	switch episode := tr.ShowID != ""; {
	case episode && a.npPane == paneWall:
		a.npPane = paneQueue
	case episode && a.npPane == paneStage:
		a.npPane = paneShow
		if a.captionsOn() {
			a.npPane = paneCaptions
		}
	// 播客单集：来源自己有逐句歌词就用它，没有才退回简介/本地转写。
	case episode && a.npPane == paneLyrics && !a.trackLib(tr).can("lyrics"):
		a.npPane = paneShow
		if a.captionsOn() {
			a.npPane = paneCaptions
		}
	case episode && a.npPane == paneCaptions && !a.captionsShown():
		a.npPane = paneShow
	case !episode && (a.npPane == paneShow || a.npPane == paneCaptions):
		a.npPane = a.lyricsPaneChosen()
	}
	if a.npPane == paneComments && !a.trackLib(tr).can("comments") {
		a.npPane = a.upNextPane()
	}
	if a.npPane == paneMV && (!a.settings.MVBackground || tr.ShowID != "") {
		a.npPane = a.lyricsPaneChosen()
	}
	if a.npPane != paneQueue {
		a.queueAt = -1
	}
	if a.npPane != paneWall {
		// 离开墙时收起大卡和未完成的动画，回来重新从当前歌铺开。
		// 帧时钟也归零，别把离开的时长当成一帧算进镜头。
		ws := &a.wallState
		ws.expanded, ws.drag, ws.hover = false, nil, wallRef{}
		ws.anims, ws.followNow, ws.last = nil, false, time.Time{}
		ws.followAt, ws.cardAt = time.Time{}, time.Time{}
		ws.lyricAt, ws.lyricSeen, ws.exits = time.Time{}, false, nil
		ws.lyricCur, ws.lyricPrev = -1, -1
	}
	// MV 是独立页签：只有选中它时，视频才成为主体。
	if a.npPane == paneMV {
		a.mvBody(tr, accent, w, h, pointerIn)
		return
	}
	{
		webStage := a.npPane == paneStage && a.mountWebStage(tr)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.npPane == paneStage {
			if !webStage {
				ui.Column().Key("native-stage").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0)).
					Children(func() { a.stage(tr, accent) })
			}
			// 首帧遮罩期间先不建播控，避免加载页后面的控件被无窗口测试和辅助技术先看到。
			if !a.stageWeb.open || a.stageWeb.failed || a.stageWeb.presented {
				a.stageControlLayers(tr, art, accent, w)
			}
			return
		}
		// 墙的关闭条在墙之后绘制，普通播放页保留顶部的布局占位。
		if a.npPane != paneWall {
			a.npClose(pointerIn, false)
		}
		if a.npPane == paneWall {
			// The wall takes the whole view too, under the song playing.
			a.wallPane(tr, art, accent, w, h, pointerIn)
			return
		}
		side := float32(math.Min(float64(w)*0.36, 440))
		// The cover leaves room above it for the tabs, starting as far
		// under them as the wall's song does.
		coverSize := min(side, h-436)
		// The column is as wide as the cover, for the cover, what plays
		// and the tabs over it to start at one edge, but wide enough for
		// the controls.
		side = max(coverSize, 280)
		padX := npSideX(w)
		a.npRise(reveal(npTabsRow(w), pointerIn), 0).Children(func() {
			a.paneTabs()
			if tr.ShowID == "" {
				a.lyricDisplayButton(tr)
				a.lyricTimingButton(tr)
			}
		})
		// TODO(mygo 1.0): .Padding(padX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(mygostyle.Grow(1), mygostyle.Padding(0, padX, 44, padX), mygostyle.Gap(72), mygostyle.Align(mygostyle.Stretch)).Children(func() {
			// TODO(mygo 1.0): .Width(side) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(mygostyle.Width(side), mygostyle.Gap(0)).Children(func() {
				// The column sits in the middle of its room, but never
				// closer to the tabs than npCoverTop: what shows only at
				// times, such as the radio's chip over the title, would
				// lift the cover up against them, so it pushes the
				// controls down into the room under them instead.
				ui.Box().Key("over-cover").Style(mygostyle.Grow(1), mygostyle.Basis(0), mygostyle.MinHeight(npCoverTop))
				// The cover flies out of the bar's as Now Playing opens.
				// TODO(mygo 1.0): .Size(coverSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(…), s.Height(…), or the style s.Dynamic(func() s.Attr {…})
				a.npMorph(ui.Box().Key("cover-morph").Style(mygostyle.Width(coverSize), mygostyle.Height(coverSize), mygostyle.AlignSelf(mygostyle.Start))).Children(func() {
					a.npCover(tr, art, coverSize)
				})

				// 保留左侧圆角艺术封面卡片，将下方曲目信息、进度、播控与音量收进紧凑圆角玻璃控制胶囊。
				// TODO(mygo 1.0): .Border(white.Alpha(0.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
				ctrl := a.npRise(ui.Column().Key("np-controls").Style(mygostyle.Margin(18, 0, 0, 0), mygostyle.Padding(14, 16), mygostyle.Radius(20), mygostyle.BorderWidth(1), mygostyle.BorderColor(white.Alpha(0.14)), mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: -8, Color: mygostyle.RGBA(0, 0, 0, 0.35)})).Material(forcedGlass{}),
					1)
				ctrl.Children(func() {
					ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Margin(0, 0, 12, 0)).Children(func() {
						ui.Column().Style(mygostyle.Grow(1), mygostyle.Shrink(1), mygostyle.MinWidth(0), mygostyle.Gap(4)).Children(func() {
							if r := pl.Radio(); r != "" {
								a.radioChip(r)
							}
							ui.Text(tr.Name).Style(mygostyle.FontSize(21), mygostyle.FontWeight(700), mygostyle.LetterSpacing(-0.3), mygostyle.SingleLine(true))
							a.artistLinks(tr, white.Alpha(0.65), white, true).Style(mygostyle.FontSize(14.5), mygostyle.SingleLine(true))
						})
						// TODO(mygo 1.0): likeButton no longer takes a context: give the key to the element it makes with .Key
						a.likeButton(tr, 21, white.Alpha(0.75))
						a.saveCoverButton("np-save-cover", tr, 21, white.Alpha(0.75))
						// TODO(mygo 1.0): songMenu no longer takes a context: give the key to the element it makes with .Key
						a.songMenu(tr, 21, white.Alpha(0.75)).Style(mygostyle.Margin(0, -8, 0, 0))
					})
					// TODO(mygo 1.0): scrubber no longer takes a context: give the key to the element it makes with .Key
					a.scrubber(&a.npScrub, white.Alpha(0.18), white.Alpha(0.9), 16, accent.Mix(white, 0.35))
					// As tall with the quality's badge as without it: the badge goes
					// while the next song loads, and the column would move with it.
					ui.Row().Style(mygostyle.Height(16), mygostyle.Align(mygostyle.Center)).Children(func() {
						// TODO(mygo 1.0): .TextColor(white.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(clock(pl.Position())).Style(mygostyle.FontSize(11), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(white.Alpha(0.55)))
						ui.Spacer()
						fb := pl.Feedback()
						a.syncPlaybackDetailsState(tr, fb)
						if fb.Failure != "" || fb.Stage != "" || pl.Loading() {
							sub, isErr := a.playbackStatusText(fb)
							fg, bg := white.Alpha(0.85), white.Alpha(0.12)
							if isErr {
								fg, bg = mygostyle.Hex("#f5d58a"), mygostyle.Hex("#f5d58a").Alpha(0.16)
							}
							a.playbackDetailsTrigger("np", tr, fb, fg, bg, sub, false, true, true)
							a.playbackSwitchButton(tr, fb, fg, bg)
							a.alternativeButton(tr, fb, fg, bg)
						} else if st := pl.Stream(); st != nil {
							if outcome := a.playbackOutcomeText(tr, st, fb); outcome != "" {
								fg, bg := white.Alpha(0.75), white.Alpha(0.1)
								if st.Quality == "lossless" || st.Type == "flac" || st.Type == "wav" {
									fg, bg = mygostyle.Hex("#f5d58a"), mygostyle.Transparent
								}
								a.playbackDetailsTrigger("np", tr, fb, fg, bg, outcome, false, true, true)
							}
						}
						ui.Spacer()
						status := "-" + clock(pl.Duration()-pl.Position())
						if pl.Loading() && fb.Stage == "" {
							status = T("Buffering…")
						}
						// TODO(mygo 1.0): .TextColor(white.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(status).Style(mygostyle.FontSize(11), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(white.Alpha(0.55)))
					})
					ui.Box().Style(mygostyle.Margin(10, 0, 12, 0)).Children(func() {
						a.transport(white, white.Alpha(0.45), accent, 27)
					})
					// 窄窗口下音量、倍速、音色、定时放不进一行：换行，别画到卡片外面。
					ui.Row().Style(mygostyle.Wrap(true), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center), mygostyle.Gap(8)).Children(func() {
						a.volumeSlider(white.Alpha(0.75), white.Alpha(0.18), min(168, side-72))
						a.speedButton("np", white.Alpha(0.75), true, true)
						a.voiceButton("np", white.Alpha(0.75), true, true)
						a.sleepTimerButton("np", white.Alpha(0.75), true, true)
					})
				})
				ui.Box().Key("under-controls").Style(mygostyle.Grow(1), mygostyle.Basis(0))
			})

			pane := ui.Column().Key("pane").Style(mygostyle.Grow(1), mygostyle.Basis(0), mygostyle.MinWidth(0))
			a.npRise(pane, 2)
			pane.Children(func() {
				// The pane starts where the cover does as tall as its room,
				// below the tabs, which start level with the pane's top: they
				// come and go with the pointer, so they sit out of the flow,
				// never over it. In a tall window, where the cover sinks into
				// the middle of its column, the pane stays up there: level
				// with the cover, it left the top of the window empty, cutting
				// off the lines before the one sung.
				ui.Box().Style(mygostyle.Height(npCoverTop))
				a.npZoomFusion(a.npPane, func() {
					switch a.npPane {
					case paneLyrics:
						a.lyricsPane(tr, h)
					case paneComments:
						a.commentsPane(tr)
					case paneShow:
						a.showPane(tr)
					case paneCaptions:
						a.captionsPane(tr, h)
					default:
						a.queuePane()
					}
				})
			})
		})
	}
}

// mvBody 是 MV 开启时的正文：歌词居中单列，底部一条纯色控制条。
// 不用玻璃模糊：视频逐帧变化，实时模糊会糊成噪点且更费。
func (a *app) mvBody(tr *music.Track, accent mygostyle.Color, w, h float32, pointerIn bool) {
	// 观看模式默认藏起所有控件和歌词；普通模式仍跟随指针进出窗口。
	c := ui.Current()
	controls := pointerIn
	if a.mv.watching {
		controls = a.mv.controls
	}
	// 点击层放在控件之前：点画面切换显隐，控件在上层仍可正常操作。
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.mv.watching {
		ui.Box().Key("mv-watch-toggle").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0)).
			OnClick(func() { a.mv.controls = !a.mv.controls })
	}
	showChrome := !a.mv.watching || a.mv.controls
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if showChrome {
		// 顶部保留关闭按钮，不另加标题行，让画面尽量干净。
		a.npRise(ui.Row().Style(mygostyle.Height(topBar()), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center)).DragWindow(), 0).Children(func() {
			reveal(ui.Box().Key("close-reveal"), controls).Children(func() {
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				closeBtn := iconButton(iconDown, 18, white.Alpha(0.8), T("Close")).Key("close")
				// TODO(mygo 1.0): this handler changes a.nowPlaying, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				closeBtn.OnClick(func() {
					a.nowPlaying = false
				})
			})
		})
		a.npRise(reveal(npTabsRow(w), controls), 0).Children(func() {
			a.paneTabs()
			a.mvButton(tr)
		})
	}
	showingVideo := a.mvShown() && a.mv.hasPicture(tr)
	// 观看模式强制隐藏歌词；退出后恢复用户自己的「隐藏 MV 歌词」设置。
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !a.mv.watching && (!a.settings.MVHideLyrics || !showingVideo) {
		// 歌词列居中，最大 620px；顶栏 72px，底部控制条 72px。
		ui.Column().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(72), mygostyle.Left(max((w-620)/2, 24)), mygostyle.Width(min(w-48, 620)), mygostyle.Bottom(72)).Children(func() {
			a.npZoomFusion(a.npPane, func() {
				a.lyricsPane(tr, h)
			})
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if showChrome {
		// 底部控制条：纯色暗调，歌名在左，播控在右，一条细白边分界。
		ui.Row().Key("mv-bar").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Height(72), mygostyle.Padding(0, 24), mygostyle.Align(mygostyle.Center), mygostyle.Gap(16), mygostyle.Background(mygostyle.RGBA(6, 8, 12, 0.5))).
			Children(func() {
				ui.Column().Style(mygostyle.Gap(2)).Children(func() {
					ui.Text(tr.Name).Style(mygostyle.FontSize(16), mygostyle.FontWeight(700), mygostyle.SingleLine(true))
					// TODO(mygo 1.0): .TextColor(white.Alpha(0.6)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr.ArtistNames()).Style(mygostyle.FontSize(12), mygostyle.TextColor(white.Alpha(0.6)), mygostyle.SingleLine(true))
				})
				ui.Spacer()
				a.transport(white, white.Alpha(0.5), accent, 24)
			})
	}
}

// npZoomFusion 让窗格切换有个过渡：画面型窗格缩放加模糊，列表型窗格短位移淡入。
// 这类进入/退出过渡由布局驱动，只在切换后的三四百毫秒内重建视图；
// 静止后不再请求帧。减少动效时直接切到目标。
func (a *app) npZoomFusion(pane int, fn func()) {
	c := ui.Current()
	prev := a.npPrevPane
	a.npPrevPane = pane

	// 外层容器保持同一个 key，只让内部窗格按 pane 换 key：
	// 这样旧窗格才能以退出动画离开，新窗格以入场动画进来。
	wrap := ui.Column().Style(mygostyle.Grow(1))
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if pane == prev || a.npT < 1 || c.Preferences().ReduceMotion {
		wrap.Children(func() { ui.Column().Key(pane).Style(mygostyle.Grow(1)).Children(fn) })
		return
	}

	// 画面型窗格（歌词、律动、照片墙）保留缩放与模糊；
	// 列表型窗格只做短位移与淡入，不把长列表拉糊。
	visual := func(p int) bool { return p == paneLyrics || p == paneStage || p == paneWall || p == paneMV }
	anim := ui.Animation{Spring: ui.SpringOptions{Duration: 450 * time.Millisecond, Bounce: 0.1}}
	// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
	enter := &ui.Motion{Scale: 0.95, Opacity: 0, Blur: 4}
	exit := &ui.Motion{Scale: 1.05, Opacity: 0, Blur: 4}
	if !visual(pane) || !visual(prev) {
		anim = ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseOut}
		enter = &ui.Motion{Y: 4, Opacity: 0}
		exit = &ui.Motion{Y: -4, Opacity: 0}
	}
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
	wrap.Transition(ui.ElementTransition{Animation: &anim, Enter: enter, Exit: exit})
	wrap.Children(func() { ui.Column().Key(pane).Style(mygostyle.Grow(1)).Children(fn) })
}

// npMaxWidth is how wide the cover and the pane beside it go, at most.
const npMaxWidth = 1280

// npSideX is how far in from the sides of a view w wide the cover and the
// pane beside it are: in a wide window they keep together in the middle,
// rather than the pane taking all the width the cover leaves.
func npSideX(w float32) float32 {
	return max(72, (w-npMaxWidth)/2)
}

// npTabsHeight is how tall the row of Now Playing's tabs is, for what is
// under it to start below it.
const npTabsHeight = 32

// npCoverTop is how far under the strip along the top Now Playing's cover
// starts, at the least, and the pane beside it: clear of the tabs over
// them. It is where the cover starts as tall as its room.
const npCoverTop = npTabsHeight + 22

// npTabsRow is the row of Now Playing's tabs, in the same place for every
// pane, so that they stay put going from one to another: at the top, level
// with the cover's left. They start from the left, so that only the last,
// the comments, moves as its count changes.
// npClose 是顶部的拖动条和关闭按钮：overlay 时绝对定位，浮在铺满整窗的
// 墙上面，不占布局；否则占住顶部一行，让下面的内容从它下面开始。
func (a *app) npClose(pointerIn, overlay bool) {
	c := ui.Current()
	row := ui.Row()
	if overlay {
		// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Top is an attribute now: put s.Top(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Absolute is an attribute now: put s.Position(s.Absolute) in the element's Style, given a signal or a function of the state
		row = row.Absolute().Top(0).Left(0).Right(0)
	}
	height := topBar()
	if a.npPane == paneStage {
		height = a.stageControlTop()
	}
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
	row = row.Style(mygostyle.Height(height)).Justify(mygostyle.Center).AlignItems(mygostyle.Center)
	if a.npPane != paneStage || !a.stageControls.fullScreen {
		row.DragWindow()
	}
	a.npRise(row, 0).Children(func() {
		reveal(ui.Box().Key("close-reveal"), pointerIn).Children(func() {
			fg := white.Alpha(0.85)
			light := a.stageChromeLight()
			if light {
				fg = a.stagePalette.ink.primary
			}
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			closeBtn := iconButton(iconDown, 18, fg, T("Close")).Key("close")
			if light {
				closeBtn = a.npStageGlassControl(closeBtn)
			} else {
				closeBtn = npGlassControlDark(closeBtn)
			}
			// TODO(mygo 1.0): this handler changes a.nowPlaying, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			closeBtn.OnClick(func() {
				a.nowPlaying = false
			})
		})
	})
}

func npTabsRow(w float32) ui.Element {
	return npTabsRowAt(w, topBar())
}

func npTabsRowAt(w, top float32) ui.Element {
	// 整行浮在正文之上：待播清单的二级菜单挂在页签下面，不能被后面的列表盖住。
	// TODO(mygo 1.0): .Left(npSideX(w)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Key("tabs").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(top), mygostyle.Left(npSideX(w)), mygostyle.Height(npTabsHeight), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center))
}

// reveal fades e in while the pointer is in the window, and out when it
// leaves.
func reveal(e ui.Element, shown bool) ui.Element {
	// TODO(mygo 1.0): style.Transform has no Fade: fade with s.Opacity(1 - fade) (Fade 1 was left out)
	pose := mygostyle.Transform{}
	if shown {
		pose = mygostyle.Transform{}
	}
	return e.AnimatePose(pose, ui.Animation{Duration: 200 * time.Millisecond})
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
)

// npTab is a tab of Now Playing: its pane, and what it says.
type npTab struct {
	pane  int
	label string
}

// npTabs returns the tabs of Now Playing, in order, for what plays: ⌘1
// chooses the first, ⌘2 the second, and on.
func (a *app) npTabs() []npTab {
	tr := a.pl.Current()
	var tabs []npTab
	if tr != nil && tr.ShowID != "" {
		tabs = []npTab{{paneShow, T("About")}}
		// 来源自己给了逐句歌词（如番茄听书），就多一个歌词页签；
		// 没有的来源维持原样，只显示简介与本地转写。
		if a.trackLib(tr).can("lyrics") {
			tabs = append(tabs, npTab{paneLyrics, T("Lyrics")})
		}
		if a.captionsShown() {
			tabs = append(tabs, npTab{paneCaptions, T("Captions")})
		}
		tabs = append(tabs, npTab{paneQueue, T("Up Next")})
	} else {
		tabs = []npTab{{paneLyrics, T("Lyrics")}, {paneStage, T("Stage")}}
		if a.settings.MVBackground {
			tabs = append(tabs, npTab{paneMV, T("MV")})
		}
		// 待播清单和海报墙合并成一个页签：墙是待播清单的第二种模式，
		// 不再单独占一格，页签数量也不随墙模式变化。
		tabs = append(tabs, npTab{paneQueue, T("Up Next")})
	}
	if tr != nil && a.trackLib(tr).can("comments") {
		tabs = append(tabs, npTab{paneComments, T("Comments")})
	}
	return tabs
}

// npGlassControl 是按钮型半透明胶囊：按下轻微生长，减少动效时 MyGo 直接跳到终态。
func npGlassControl(e ui.Element) ui.Element {
	return e.Style(mygostyle.Radius(999)).
		Material(forcedGlass{interactive: true}).
		Border(1, white.Alpha(0.14))
}

// npGlassControlDark 是浮在深色封面上的顶部按钮用的暗底胶囊，避免浅底发白。
func npGlassControlDark(e ui.Element) ui.Element {
	return e.Style(mygostyle.Radius(999)).
		Material(forcedGlass{interactive: true, dark: true}).
		Border(1, white.Alpha(0.14))
}

func (a *app) stageChromeLight() bool {
	bg := a.stagePalette.ink.bg
	return a.npPane == paneStage && bg.A != 0 && stageLuminance(bg) > 0.179
}

func (a *app) npStageGlassControl(e ui.Element) ui.Element {
	e = npGlassControl(e)
	if a.stageChromeLight() {
		e.Style(mygostyle.BorderWidth(1), mygostyle.BorderColor(a.stagePalette.ink.primary.Alpha(0.16)))
	}
	return e
}

func (a *app) npStageControlText(e ui.Element) mygostyle.Color {
	if a.stageChromeLight() {
		return a.stagePalette.ink.primary
	}
	if e.Hovered() {
		return white
	}
	return white.Alpha(0.82)
}

// paneTabs 照 ToolNest segmentedControl 做：等宽段 + 弹簧滑移的白色高亮胶囊。
// 高亮位置只由 npPane 的索引驱动，不绑定分段控件的可变选中值，避免二者打架。
func (a *app) paneTabs() {
	c := ui.Current()
	tabs := a.npTabs()
	selected := 0
	for i, t := range tabs {
		// 墙模式没有自己的页签，高亮仍停在待播清单那一格。
		if t.pane == a.npPane || (t.pane == paneQueue && a.npPane == paneWall) {
			selected = i
			break
		}
	}

	theme := c.Theme()
	lightStage := a.stageChromeLight()
	ink := a.stagePalette.ink
	size := float32(13)
	const inset = 2
	segW := float32(58)
	for _, t := range tabs {
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		w, _ := c.MeasureText(0, ui.Span{Text: t.label, Style: mygostyle.Of(mygostyle.FontSize(size), mygostyle.FontWeight(600))})
		segW = max(segW, w+22)
	}

	// TODO(mygo 1.0): .Width(segW*float32(len(tabs)) + 2*inset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(mygostyle.Hex("#ffffff").Alpha(0.1)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	track := ui.Row().Key("np-tabs-pill").Style(mygostyle.Width(segW*float32(len(tabs))+2*inset), mygostyle.Height(30), mygostyle.NoShrink(true), mygostyle.Gap(0), mygostyle.Padding(inset), mygostyle.Radius(15), mygostyle.Background(mygostyle.Hex("#ffffff").Alpha(0.1))).FocusRing(false)
	if lightStage {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		track.Style(mygostyle.Background(ink.primary.Alpha(0.08)))
	} else if theme.Dark {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		track.Style(mygostyle.Background(mygostyle.Hex("#000000").Alpha(0.16)))
	}
	// 胶囊位置用弹簧滑移，切换页签时从旧位置平滑滑到新位置。
	// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
	position := track.AnimateTo("np-seg-pos", float32(selected),
		ui.Animation{Spring: ui.SpringOptions{Duration: 220 * time.Millisecond}})
	track.Draw(func(p *ui.Painter, bounds ui.Rect) {
		pill := ui.Rect{X: bounds.X + inset + position*segW, Y: bounds.Y + inset,
			W: segW, H: bounds.H - 2*inset}
		fill := mygostyle.Hex("#ffffff").Alpha(0.92)
		if theme.Dark && !lightStage {
			fill = mygostyle.Hex("#ffffff").Alpha(0.22)
		}
		p.Fill(pill, fill, 13)
	})
	track.Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, t := range tabs {
			tab := t
			seg := ui.ButtonBase().Key(tab.pane).Style(mygostyle.Width(segW), mygostyle.Height(26), mygostyle.NoShrink(true), mygostyle.Radius(13), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).FocusRing(false)
			fg := white.Alpha(0.75)
			if lightStage {
				fg = ink.secondary
				if i == selected {
					fg = readableOn(white, ink.primary)
				}
			} else if i == selected {
				if theme.Dark {
					fg = white
				} else {
					fg = mygostyle.Hex("#282a30")
				}
			}
			seg.Children(func() {
				if tab.pane != paneComments {
					// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tab.label).Style(mygostyle.FontSize(size), mygostyle.FontWeight(600), mygostyle.TextColor(fg), mygostyle.SingleLine(true))
					return
				}
				n, text := a.commentCount(), ""
				if n > 0 {
					text = " " + count(n)
				}
				// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tab.label).Style(mygostyle.FontSize(size), mygostyle.FontWeight(600), mygostyle.TextColor(fg))
				rollCount(&a.tabCount, n, text, fg)
			})
			// 待播清单合并了墙：悬停这一格，在它下面浮出两种模式。
			if tab.pane == paneQueue {
				a.upNextModes(seg, segW)
			}
			seg.OnClick(func() {
				a.choosePane(tab.pane)
			})
		}
	})
}

// npModeKey keys a mode of the Up Next tab's menu.
type npModeKey int

// npModeMenuHeight is how tall the Up Next tab's menu is, for the pointer
// going off the tab onto it to keep it open.
const npModeMenuHeight = 2*28 + 2 + 8

// upNextModes floats the Up Next tab's two modes, the list and the wall,
// under it, the one showing checked. It goes over the pane as an overlay:
// the pane's own list would take the pointer after the tab and cover the
// menu. The menu counts as part of the tab, so the pointer going from one
// to the other keeps it open.
func (a *app) upNextModes(seg ui.Element, width float32) {
	c := ui.Current()
	open := seg.Hovered()
	if !open {
		// 页签和菜单之间只隔 2 DIP；指针越过这段、落在菜单范围内时仍算展开。
		if x, y, _ := seg.PointerPosition(); x >= -8 && x <= width+8 && y >= 24 && y <= 24+npModeMenuHeight {
			open = true
		}
	}
	if !open {
		return
	}
	at := seg.Bounds()
	// 菜单按两种模式里更长的文字取宽，别把「列表模式」截成「List mo…」。
	modeW := width
	for _, label := range []string{T("List mode"), T("Wall mode")} {
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		tw, _ := c.MeasureText(0, ui.Span{Text: label, Style: mygostyle.Of(mygostyle.FontSize(12.5), mygostyle.FontWeight(600))})
		modeW = max(modeW, tw+60) // 模式图标 14 + 两处间距 12 + 打勾 13 + 左右内边距 16，再留一点余量
	}
	ui.Overlay(func() {
		iconInk, textInk, checkInk := white.Alpha(0.7), white.Alpha(0.86), white
		edge, hover := white.Alpha(0.14), white.Alpha(0.14)
		// TODO(mygo 1.0): .Left(at.X - 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Top(at.Y + 24) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		menu := ui.Column().Key("np-modes").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(at.X-2), mygostyle.Top(at.Y+24), mygostyle.Width(modeW+8), mygostyle.Padding(4), mygostyle.Gap(1), mygostyle.Radius(12), mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 14, Blur: 34, Spread: -10, Color: mygostyle.RGBA(0, 0, 0, 0.45)}))
		if a.stageChromeLight() {
			ink := a.stagePalette.ink
			iconInk, textInk, checkInk = ink.secondary, ink.primary, ink.primary
			edge, hover = ink.primary.Alpha(0.14), ink.primary.Alpha(0.09)
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			menu.Style(mygostyle.Background(ink.bg))
		} else {
			menu.Material(forcedGlass{})
		}
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		menu.Style(mygostyle.BorderWidth(1), mygostyle.BorderColor(edge))
		menu.Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, m := range []struct {
				pane  int
				label string
				icon  *ui.SVG
			}{
				{paneQueue, T("List mode"), iconQueue},
				{paneWall, T("Wall mode"), iconWall},
			} {
				pane, label, icon := m.pane, m.label, m.icon
				row := ui.ButtonBase().Key(npModeKey(pane)).Style(mygostyle.Height(28), mygostyle.Padding(0, 8), mygostyle.Radius(8), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).FocusRing(false)
				bg := mygostyle.Transparent
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if row.Hovered() {
					bg = hover
				}
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): animations keyed on an element are gone: ui.AnimateColorTo(func() style.Color { … }, a) or ui.NewAnimatedColor, made once (see docs/ui/migration.md#animation)
				row.Style(mygostyle.Background(row.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond})))
				chosen := a.npPane == pane
				row.Children(func() {
					// 两种模式都带自己的图标；打勾留在选中项的右边。
					// TODO(mygo 1.0): .TextColor(iconInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(icon).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(iconInk))
					// TODO(mygo 1.0): .TextColor(textInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(label).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(600), mygostyle.TextColor(textInk), mygostyle.SingleLine(true))
					if chosen {
						ui.Icon(iconCheck).Style(mygostyle.Width(13), mygostyle.Height(13), mygostyle.TextColor(checkInk))
					}
				})
				row.OnClick(func() {
					a.chooseUpNext(pane)
				})
			}
		})
	})
}

// choosePane shows pane i in Now Playing, remembering lyrics or the stage,
// whichever was chosen, for the next song.
func (a *app) choosePane(i int) {
	// 待播清单按上次记下的模式打开：选过墙就直接进墙。
	if i == paneQueue {
		i = a.upNextPane()
	}
	a.npPane = i
	if (i == paneLyrics || i == paneStage) && a.settings.LyricsStage != (i == paneStage) {
		a.settings.LyricsStage = i == paneStage
		a.settings.save()
	}
}

// upNextPane 是「待播清单」该进的模式：记住上次选的墙或列表；播客没有
// 墙，只能看列表。
func (a *app) upNextPane() int {
	if a.settings.WallMode {
		if tr := a.pl.Current(); tr != nil && tr.ShowID == "" {
			return paneWall
		}
	}
	return paneQueue
}

// chooseUpNext 从二级菜单选待播清单的模式，并记住它：下次点页签照这个
// 模式打开。选列表也要记，否则关不掉墙的默认。
func (a *app) chooseUpNext(pane int) {
	if a.settings.WallMode != (pane == paneWall) {
		a.settings.WallMode = pane == paneWall
		a.settings.save()
	}
	a.npPane = pane
}

// radioChip says which radio plays, over the title: a click on it, or on
// its cross, leaves the radio, playing on the song.
func (a *app) radioChip(name string) {
	exit := Tf("Leave %s", radioLabel(name))
	chip := ui.ButtonBase().Key("radio-chip").Style(mygostyle.Gap(5), mygostyle.Padding(3, 6, 3, 8), mygostyle.Margin(0, 0, 4, -8), mygostyle.Radius(999), mygostyle.Align(mygostyle.Center), mygostyle.AlignSelf(mygostyle.Start)).FocusRing(false).Label(exit).Tooltip(exit)
	bg, fg, cross := mygostyle.Transparent, white.Alpha(0.6), float32(0.5)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if chip.Hovered() {
		bg, fg, cross = white.Alpha(0.12), white.Alpha(0.85), 1
	}
	// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): animations keyed on an element are gone: ui.AnimateColorTo(func() style.Color { … }, a) or ui.NewAnimatedColor, made once (see docs/ui/migration.md#animation)
	chip.Style(mygostyle.Background(chip.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))).TextColor(fg)
	chip.Children(func() {
		ui.Icon(iconRadio).Style(mygostyle.Width(12), mygostyle.Height(12))
		ui.Text(radioLabel(name)).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(700), mygostyle.LetterSpacing(0.3))
		ui.Icon(iconX).Style(mygostyle.Width(11), mygostyle.Height(11), mygostyle.Opacity(cross))
	})
	chip.OnClick(func() {
		a.exitRadio()
	})
}

// stageBar is the slim bar along the foot of the stage: what plays, where
// it is, and the controls.
func (a *app) stageBar(tr *music.Track, art *artwork, accent mygostyle.Color) {
	pl := a.pl
	ink := a.stagePalette.ink
	statusInk, outcomeInk, gold := white.Alpha(0.85), white.Alpha(0.75), mygostyle.Hex("#f5d58a")
	if a.stageChromeLight() {
		statusInk, outcomeInk, gold = ink.secondary, ink.secondary, readableOn(ink.bg, mygostyle.Hex("#875212"))
	}
	fill := white.Alpha(0.9)
	if ink.bg.A != 0 {
		fill = ink.accent
	}
	bg := ink.bg
	if bg.A == 0 {
		bg = mygostyle.Hex("#0b0b0d")
	}
	// 播控浮在正文上方，用实底挡住位于底部的译文，保持按钮和时间清晰。
	// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	bar := ui.Column().Style(mygostyle.Padding(0, 48, 28, 48), mygostyle.Gap(10), mygostyle.Background(bg))
	bar.Children(func() {
		// TODO(mygo 1.0): scrubber no longer takes a context: give the key to the element it makes with .Key
		a.npRise(a.scrubber(&a.npScrub, ink.primary.Alpha(0.18), fill, 14, accent.Mix(white, 0.35)), 2)
		ui.Row().Style(mygostyle.Gap(14), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Row().Style(mygostyle.Grow(1), mygostyle.Basis(0), mygostyle.MinWidth(0), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if bmp := bitmap(art); bmp != nil {
					cov := a.npMorph(ui.Box().Key(tr.ID).Style(mygostyle.Width(44), mygostyle.Height(44)))
					in := artIn(cov, bmp)
					cov.Children(func() { artImage(bmp, a.npRadius(8, 44), in) })
				}
				// All but the cover, which flies to the bar's, fade as the
				// rest of Now Playing does.
				a.npRise(ui.Row().Style(mygostyle.Shrink(1), mygostyle.MinWidth(0), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)), 3).Children(func() {
					ui.Column().Style(mygostyle.Shrink(1), mygostyle.MinWidth(0), mygostyle.Gap(2)).Children(func() {
						// TODO(mygo 1.0): .TextColor(ink.primary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(tr.Name).Style(mygostyle.FontSize(14), mygostyle.FontWeight(700), mygostyle.TextColor(ink.primary), mygostyle.SingleLine(true))
						a.artistLinks(tr, ink.secondary, ink.primary).Style(mygostyle.FontSize(12), mygostyle.SingleLine(true))
					})
					// TODO(mygo 1.0): likeButton no longer takes a context: give the key to the element it makes with .Key
					a.likeButton(tr, 17, ink.secondary)
					// TODO(mygo 1.0): songMenu no longer takes a context: give the key to the element it makes with .Key
					a.songMenu(tr, 17, ink.secondary).Style(mygostyle.Margin(0, 0, 0, -10))
				})
			})
			a.npRise(ui.Row(), 3).Children(func() { a.transport(ink.primary, ink.secondary, accent, 22) })
			a.npRise(ui.Row().Style(mygostyle.Grow(1), mygostyle.Basis(0), mygostyle.MinWidth(0), mygostyle.Justify(mygostyle.End), mygostyle.Align(mygostyle.Center), mygostyle.Gap(8)), 4).Children(func() {
				fb := pl.Feedback()
				a.syncPlaybackDetailsState(tr, fb)
				if fb.Failure != "" || fb.Stage != "" || pl.Loading() {
					sub, isErr := a.playbackStatusText(fb)
					fg, bg := statusInk, statusInk.Alpha(0.14)
					if isErr {
						fg, bg = gold, gold.Alpha(0.16)
					}
					a.playbackDetailsTrigger("stage", tr, fb, fg, bg, sub, false, true, true)
					a.playbackSwitchButton(tr, fb, fg, bg)
					a.alternativeButton(tr, fb, fg, bg)
				} else if st := pl.Stream(); st != nil {
					if outcome := a.playbackOutcomeText(tr, st, fb); outcome != "" {
						fg, bg := outcomeInk, outcomeInk.Alpha(0.13)
						if st.Quality == "lossless" || st.Type == "flac" || st.Type == "wav" {
							fg, bg = gold, mygostyle.Transparent
						}
						a.playbackDetailsTrigger("stage", tr, fb, fg, bg, outcome, false, true, true)
					}
				}
				// TODO(mygo 1.0): .TextColor(ink.secondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(clock(pl.Position())+" / "+clock(pl.Duration())).Style(mygostyle.FontSize(11.5), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(ink.secondary))
				a.speedButton("stage", ink.secondary, true, false)
				a.voiceButton("stage", ink.secondary, true, false)
				a.sleepTimerButton("stage", ink.secondary, true, false)
				a.volumeButton(ink.secondary)
			})
		})
	})
}

func lyricWordProgress(pos, start, end time.Duration) float32 {
	return clamp01(float32((pos - start).Seconds() / max(0.05, (end-start).Seconds())))
}

func (a *app) lyricsPane(tr *music.Track, h float32) {
	c := ui.Current()
	pl := a.pl
	lines, loaded := pl.Lyrics()
	lines = a.displayedLyrics(tr, lines)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(lines) == 0 {
		col := ui.Column().Style(mygostyle.Grow(1))
		if loaded {
			// TODO(mygo 1.0): .Center is an attribute now: put s.Align(s.Center), s.Justify(s.Center) in the element's Style, given a signal or a function of the state
			col.Center()
		}
		dim, _ := a.quietShown(col, tr, lines, loaded)
		quietUnder(col, dim)
		col.Children(func() {
			if !loaded {
				lyricsSkeleton(npShimmer())
				return
			}
			// TODO(mygo 1.0): .TextColor(white.Alpha(0.4)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("No lyrics. Enjoy the music.")).Style(mygostyle.FontSize(24), mygostyle.FontWeight(700), mygostyle.TextColor(white.Alpha(0.4)))
		})
		a.quietCard(dim, h*0.18)
		return
	}
	pos := a.lyricPosition()
	cur := lyrics.Index(lines, pos)
	// Redraw as the next line begins.
	if pl.Playing() && cur+1 < len(lines) {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(lines[cur+1].At - pos + 20*time.Millisecond)
	}
	if key := tr.Source + "\x00" + tr.ID; a.lyricTrack != key {
		a.lyricTrack, a.lyricAt = key, -2
		// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
		a.lyricScroll, a.lyricGlide = ui.ScrollState{}, lyricGlide{}
	}
	lag := a.lyricGlide.step(&a.lyricScroll)

	scroll := ui.ScrollView().Key("lyrics").Style(mygostyle.Grow(1), mygostyle.Padding(0, 8, h*0.5, 0)).TrackScroll(&a.lyricScroll)
	dim, quiet := a.quietShown(scroll, tr, lines, loaded)
	if dim > 0.98 {
		// Under the hot comment, gone, not drawn faint.
		// TODO(mygo 1.0): .Invisible is an attribute now: put s.Invisible(…) in the element's Style, given a signal or a function of the state
		scroll.Invisible()
	}
	defer a.quietCard(dim, h*0.18)
	a.timedLines(scroll, lines, pos, cur, lag, linesStyle{size: 30, weight: 800, lineHeight: 1.25, quiet: quiet, shadow: a.mvShown(), lyricTiming: true}, nil)
}

// linesStyle is how timedLines sets its lines: the size, weight and
// leading of their type; quiet nearly hides them, under a hot comment.
type linesStyle struct {
	size        float32
	weight      int
	lineHeight  float32
	quiet       bool
	shadow      bool
	lyricTiming bool // 播客字幕复用此视图，但不能套用歌曲歌词偏移。
}

// timedLines fills scroll with lines that follow the track playing at
// pos: the line at cur lit, and brought to a third of the way down once
// it changes, but none with cur -1 before the first; a click on one seeks
// to it. The lines are held back by lag, how far the glide to the line
// lit has still to go (lyricGlide). foot, if set, follows the lines.
func (a *app) timedLines(scroll ui.Element, lines []lyrics.Line, pos time.Duration, cur int, lag float32, st linesStyle, foot func()) {
	c := ui.Current()
	pl := a.pl
	var active ui.Element
	// Japanese lyrics are drawn in a Japanese font, kanji and kana alike;
	// their translations in the app's language.
	lang := lyrics.Lang(lines)
	// The list fades out at its top and bottom, so lines pass out of view
	// rather than being cut by the edge of the pane.
	black := mygostyle.RGB(0, 0, 0)
	scroll.MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{Color: mygostyle.Transparent, At: 0},
		{Color: black, At: 0.14},
		{Color: black, At: 0.8},
		{Color: mygostyle.Transparent, At: 1},
	}})
	scroll.Children(func() {
		// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
		ui.Column().Style(mygostyle.Gap(6)).Translate(0, -lag).Children(func() {
			for i, l := range lines {
				line := ui.ButtonBase().Key(i).Style(mygostyle.Direction(mygostyle.Vertical), mygostyle.Align(mygostyle.Start), mygostyle.Padding(10, 12), mygostyle.Radius(12), mygostyle.Gap(6)).FocusRing(false).Label(l.Text)
				on := i == cur
				// The lines nearest the one sung stay readable, the rest
				// recede: 1, 0.6, 0.38, then a faint 0.28. Before the first
				// line, none is lit.
				alpha := float32(0.28)
				if cur >= 0 {
					d := i - cur
					if d < 0 {
						d = -d
					}
					switch {
					case d == 0:
						alpha = 1
					case d == 1:
						alpha = 0.6
					case d == 2:
						alpha = 0.38
					}
				}
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if line.Hovered() {
					alpha = max(alpha, 0.55)
				}
				if st.quiet {
					// Nearly gone under a hot comment.
					alpha *= quietFaded
				}
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if line.Hovered() {
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					line.Style(mygostyle.Background(white.Alpha(0.06)))
				}
				// The lines are set at the size of the one sung and only
				// scaled down when they are not, so the list never reflows
				// as the line changes.
				scale := float32(0.9)
				if on {
					scale = 1
				}
				// TODO(mygo 1.0): a transform's origin is an attribute in 1.0 (s.Origin(x, y), fractions of the box, its center when not set)
				line.TransformOrigin(0, 0.5).AnimatePose(mygostyle.Transform{Scale: scale}, ui.Animation{Spring: ui.SpringOptions{Duration: 600 * time.Millisecond, Bounce: 0.1}})
				line.Children(func() {
					// The line fades as a pose, in frames that only paint, rather
					// than building the view at the display's rate as it does.
					text := ui.Column().Style(mygostyle.Align(mygostyle.Start), mygostyle.Gap(6))
					// TODO(mygo 1.0): style.Transform has no Fade: fade with s.Opacity(1 - fade) (Fade 1 - alpha was left out)
					text.AnimatePose(mygostyle.Transform{}, ui.Animation{Duration: 380 * time.Millisecond})
					if st.shadow {
						// MV 画面明暗会变，歌词加一层轻阴影保证浅色帧上也读得清。
						// TODO(mygo 1.0): .TextShadow is an attribute now: put ui.TextShadow(…) in the element's Style, given a signal or a function of the state
						text.TextShadow(0, 1, 4, mygostyle.RGBA(0, 0, 0, 0.65))
					}
					text.Children(func() {
						if on && len(l.Words) > 0 {
							// The line sung lights up word by word as it is sung.
							// It comes in lit and settles over its first moments,
							// so it never starts out darker than the line it
							// replaced.
							floor := float32(0.38)
							floor += (1 - floor) * (1 - clamp01(float32((pos-l.At).Seconds())/0.35))
							// TODO(mygo 1.0): .FontSize(st.size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .FontWeight(st.weight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontWeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .LineHeight(st.lineHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.LineHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.RichText(func() {
								for wi, wd := range l.Words {
									lit := lyricWordProgress(pos, wd.Start, wd.End)
									// TODO(mygo 1.0): .TextColor(white.Alpha(floor + (1-floor)*lit)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(wd.Text).Key(wi).Style(mygostyle.TextColor(white.Alpha(floor + (1-floor)*lit)))
								}
							}).Key("words").Lang(lang).Style(mygostyle.FontSize(st.size), mygostyle.FontWeight(mygostyle.Weight(st.weight)), mygostyle.LineHeight(st.lineHeight), mygostyle.LetterSpacing(-0.4))
							if pl.Playing() {
								// Words brighten smoothly enough at 25 frames a second.
								// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
								c.After(40 * time.Millisecond)
							}
						} else {
							// TODO(mygo 1.0): .FontSize(st.size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .FontWeight(st.weight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontWeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .LineHeight(st.lineHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.LineHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							lineText := ui.Text(l.Text).Lang(lang).Style(mygostyle.FontSize(st.size), mygostyle.FontWeight(mygostyle.Weight(st.weight)), mygostyle.LineHeight(st.lineHeight), mygostyle.LetterSpacing(-0.4), mygostyle.TextColor(white))
							if st.shadow {
								// TODO(mygo 1.0): .TextShadow is an attribute now: put ui.TextShadow(…) in the element's Style, given a signal or a function of the state
								lineText.TextShadow(0, 1, 4, mygostyle.RGBA(0, 0, 0, 0.65))
							}
						}
						if l.Translation != "" {
							// TODO(mygo 1.0): .TextColor(white.Alpha(0.7)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							trans := ui.Text(l.Translation).Style(mygostyle.FontSize(17), mygostyle.FontWeight(600), mygostyle.TextColor(white.Alpha(0.7)))
							if st.shadow {
								// TODO(mygo 1.0): .TextShadow is an attribute now: put ui.TextShadow(…) in the element's Style, given a signal or a function of the state
								trans.TextShadow(0, 1, 3, mygostyle.RGBA(0, 0, 0, 0.55))
							}
						}
					})
				})
				line.OnClick(func() {
					if st.lyricTiming {
						a.seekLyric(l.At)
					} else {
						pl.Seek(l.At)
					}
				})
				if on {
					active = line
				}
			}
		})
		if foot != nil {
			foot()
		}
	})
	// Bring the line sung to a third of the way down, once it changed.
	if cur != a.lyricAt {
		box := scroll.Bounds()
		target := float32(0)
		if active.Valid() {
			// Where the glide is going, without where it still is.
			if lb := active.LayoutBounds(); lb.H > 0 && box.H > 0 {
				target = lb.Y - box.Y + a.lyricScroll.Y - box.H*0.3
			} else {
				return // not laid out yet: the next frame scrolls
			}
		}
		a.lyricAt = cur
		a.lyricGlide.to(&a.lyricScroll, min(max(0, target), a.lyricScroll.MaxY))
	}
}

// lyricGlide scrolls the lyrics to the line sung, as a critically damped
// spring, as ScrollTo's would. ScrollTo moves the offset in every frame,
// and MyGo builds the view again in the frame after each that moved it,
// and its spring creeps over the last pixel for half a second: with a line
// following another every second or two, most of a song. So the offset
// goes to the line at once, in one frame, and the lines are held back by
// what the glide has still to go, its lag, which settles to nothing within
// half a pixel.
type lyricGlide struct {
	on bool
	// The lag t after start: (a + b·t)·e^(−ωt), in DIPs.
	a, b  float64
	start time.Time
	// The offset it goes to, set in the next frame (pending), with the lag
	// that holds the lines back from it: the layout of the frame that
	// chose it takes the offset too, the lines built without the lag.
	target  float32
	pending bool
	set     float32 // the offset it set
}

// lyricOmega is the spring's ω: a line or two away, it comes within half a
// pixel in about 800 ms.
const lyricOmega = 10

// at returns the lag at now, and how fast it changes, in DIPs a second.
func (g *lyricGlide) at(now time.Time) (lag, v float64) {
	if !g.on {
		return 0, 0
	}
	t := now.Sub(g.start).Seconds()
	e := math.Exp(-lyricOmega * t)
	return (g.a + g.b*t) * e, (g.b - lyricOmega*(g.a+g.b*t)) * e
}

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
// to scrolls s to target from the next frame, gliding from where it
// shows, at the speed it went if it was on its way.
func (g *lyricGlide) to(s *ui.ScrollState, target float32) {
	c := ui.Current()
	now := c.Now()
	lag, v := g.at(now)
	shown := float64(s.Y) + lag
	g.target, g.pending = target, true
	g.on = !c.Preferences().ReduceMotion
	g.start, g.a = now, shown-float64(target)
	g.b = v + lyricOmega*g.a
	// TODO(mygo 1.0): c.AnimationFrame is gone: an animated value (ui.NewAnimated, ui.Spring) or ui.OnFrame asks for frames while it moves; in a Draw, p.RepaintNext()
	c.AnimationFrame()
}

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
// step returns the lag of the lines in this frame, and asks for the next
// while there is one. The listener scrolling stops the glide where it
// shows.
func (g *lyricGlide) step(s *ui.ScrollState) float32 {
	c := ui.Current()
	if g.pending {
		s.Y, g.set, g.pending = g.target, g.target, false
	}
	if !g.on {
		return 0
	}
	lag, v := g.at(c.Now())
	if s.Y != g.set {
		// The listener took over: the offset takes what showed.
		s.Y, g.on = max(0, min(s.Y+float32(lag), s.MaxY)), false
		return 0
	}
	if math.Abs(lag) < 0.5 && math.Abs(v) < 20 {
		g.on = false
		return 0
	}
	// TODO(mygo 1.0): c.AnimationFrame is gone: an animated value (ui.NewAnimated, ui.Spring) or ui.OnFrame asks for frames while it moves; in a Draw, p.RepaintNext()
	c.AnimationFrame()
	return float32(lag)
}

// queuePane lists the whole queue in play order, the track playing marked
// among the others: a click plays one there, and the list stays as it is.
func (a *app) queuePane() {
	if a.queueAt < 0 {
		a.queuePaneView.current = 0
	}
	a.playSourceBar()
	a.queueRows(&a.queuePaneView, white)
	a.queueAt = 0
}

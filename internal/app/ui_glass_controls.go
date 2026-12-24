package app

import (
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 与玻璃插件用同一个应用覆盖值。跟随系统时，每次绘制都读当前窗口的偏好。
func controlGlass(p *ui.Painter) bool {
	prefs := p.Preferences()
	if prefs.HighContrast {
		return false
	}
	if off := glass.OverrideReduceTransparency; off != nil {
		return !*off
	}
	return !prefs.ReduceTransparency
}

// 在控件自身的底色上画反光，文字和图标仍由子元素绘制。只在交互时改变亮度。
func glassHighlight(p *ui.Painter, r ui.Rect, radius, light float32, at ui.Point) {
	if light < 0.01 || r.W <= 0 || r.H <= 0 {
		return
	}
	rad := min(radius, r.H/2, r.W/2)
	p.FillGradient(r, ui.LinearGradient{Angle: 169, Stops: []ui.GradientStop{
		{At: 0, Color: white.Alpha(0.18 * light)}, {At: 0.48, Color: white.Alpha(0.012 * light)}, {At: 1, Color: white.Alpha(0.09 * light)},
	}}, rad)
	p.FillRadialGradient(r, ui.RadialGradient{Center: at, Radius: r.H * 0.72,
		Stops: []ui.GradientStop{{At: 0, Color: white.Alpha(0.21 * light)}, {At: 1, Color: white.Alpha(0)}}}, rad)
	p.Border(r, white.Alpha(0.32*light), 0.85, rad)
	// 亮边收在圆角内，圆钮没有直线段。
	for _, sign := range []float32{-1, 1} {
		x, y := r.Center().X+sign*(r.W/2-rad), r.Center().Y+sign*(r.H/2-rad)
		d := sign * (rad - 0.6)
		var rim ui.Path
		rim.MoveTo(x+d, y).CubeTo(x+d, y+0.55*d, x+0.55*d, y+d, x, y+d)
		rim.LineTo(x-sign*min(rad*0.65, r.W/2-rad), y+d)
		p.StrokePathGradient(&rim, 1, ui.LinearGradient{Angle: 90 - 28*sign, Stops: []ui.GradientStop{
			{At: 0, Color: s.Transparent}, {At: 0.55, Color: white.Alpha(0.86 * light)}, {At: 1, Color: s.Transparent},
		}})
	}
}

// 不占用 OnPress 或改变按钮的命中范围，保留原有的点击、长按和键盘处理。
func pressGlass(b ui.Element, radius float32) ui.Element {
	return choiceGlass(b, radius, nil)
}

// 持续选中的控件只留轻微亮边，按压时才在指针下方加亮。
func choiceGlass(b ui.Element, radius float32, selected func() bool) ui.Element {
	var active bool
	if selected != nil {
		ui.Effect(func() {
			active = selected()
			b.Repaint()
		})
	}
	var light glassTween
	var point ui.Point
	b.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 {
			point = ui.Point{X: ev.X, Y: ev.Y}
		}
	})
	return b.Draw(func(p *ui.Painter, r ui.Rect) {
		if !controlGlass(p) || p.Disabled() {
			return
		}
		v := light.step(p, p.Pressed(), 120*time.Millisecond)
		if active && v < 0.42 {
			glassHighlight(p, r, radius, 0.42, ui.Point{X: 0.23, Y: 0.09})
			return
		}
		if v > 0 && r.W > 0 && r.H > 0 {
			glassHighlight(p, r, radius, v, ui.Point{X: clamp01(point.X / r.W), Y: clamp01(point.Y / r.H)})
		}
	})
}

// 保留框架原有的按钮语义、禁用态和弹出菜单处理。
func actionButton[V ui.StringValue](label V) ui.Element {
	return pressGlass(ui.Button(label), 6)
}

func primaryButton[V ui.StringValue](label V) ui.Element {
	return pressGlass(ui.PrimaryButton(label), 6)
}

// 反光只落在左侧（RTL 时为右侧）的 16px 勾选框内，保留原生焦点环和标签。
func glassCheckbox(checked *ui.Signal[bool], label string) ui.Element {
	return checkboxLight(ui.Checkbox(checked, label), checked.Peek)
}

func checkboxLight(b ui.Element, checked func() bool) ui.Element {
	rtl := ui.Current().Direction() == ui.RightToLeft
	return b.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !controlGlass(p) || p.Disabled() || !checked() {
			return
		}
		x := r.X
		if rtl {
			x += r.W - 16
		}
		glassHighlight(p, ui.Rect{X: x, Y: r.Center().Y - 8, W: 16, H: 16}, 4, 0.42, ui.Point{X: 0.25, Y: 0.12})
	})
}

func glassSelect[V ui.ListValue[string]](selected *ui.Signal[string], options V) ui.Element {
	return pressGlass(ui.Select(selected, options), 6)
}

// 拖动只预览，松手仍经 SwitchBase 的点击区提交，拖出或被滚动接管都取消。
func glassSwitch(on *ui.Signal[bool], label string) ui.Element {
	const width, height = 40, 22
	sw := ui.SwitchBase(on).Label(label).Style(s.Radius(height/2), s.Gap(8))
	if label == "" {
		sw.Style(s.Width(width), s.Height(height))
	} else {
		sw.Children(func() {
			ui.Box().Style(s.Width(width), s.Height(height), s.NoShrink(true))
			ui.Text(label)
		})
	}
	rtl := ui.Current().Direction() == ui.RightToLeft
	var start, preview float32
	var tracking, dragging, commit bool
	sw.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		x := ev.X
		if rtl {
			x = sw.Bounds().W - x
		}
		switch ev.Kind {
		case ui.PointerPress:
			tracking, start = x >= 0 && x <= width, x
			dragging, commit = false, false
		case ui.PointerMove:
			if tracking && (dragging || abs32(x-start) >= 3) {
				dragging = true
				preview = clamp01(b2f(on.Peek()) + (x-start)/(width-height))
				sw.Repaint()
			}
		case ui.PointerRelease, ui.PointerCancel:
			commit = dragging && ev.Kind == ui.PointerRelease && sw.Bounds().Contains(ev.Window)
			tracking, dragging = false, false
			sw.Repaint()
		}
	}).OnClick(func() {
		next := !on.Peek()
		if commit {
			next, commit = preview >= 0.5, false
		}
		if next != on.Peek() {
			on.Set(next)
			sw.SetChanged()
		}
	})
	initial := b2f(on.Peek())
	pos := glassTween{target: initial, value: initial}
	var held glassTween
	ui.Effect(func() { on.Get(); sw.Repaint() })
	return sw.Draw(func(p *ui.Painter, r ui.Rect) {
		x := r.X
		if rtl {
			x += r.W - width
		}
		track := ui.Rect{X: x, Y: r.Center().Y - height/2, W: width, H: height}
		t := p.Theme()
		k := preview
		if dragging {
			// 松手后才从预览位置回弹，静止拖住时不请求动画帧。
			pos = glassTween{value: k, target: -1}
		} else {
			k = pos.step(p, on.Peek(), 150*time.Millisecond)
		}
		off := t.Resolve(t.Border).Mix(t.Resolve(t.Text), 0.15)
		glassy := controlGlass(p)
		if glassy {
			// 封面墙和舞台可能是深底、浅色主题，关闭时的轨道也要在这两种底上可见。
			off = s.RGBA(128, 128, 128, 0.48)
		}
		p.Fill(track, off.Mix(t.Resolve(t.Accent), k), height/2)
		if rtl {
			k = 1 - k
		}
		w, h, face := float32(18), float32(18), white
		if glassy {
			press := held.step(p, p.Pressed(), 110*time.Millisecond)
			w, h, face = 20+5*press, 18+press, white.Alpha(0.83-0.45*press)
		}
		knob := ui.Rect{X: x + 2 + (width-w-4)*k, Y: track.Center().Y - h/2, W: w, H: h}
		drawSwitchKnob(p, knob, face)
	})
}

func drawSwitchKnob(p *ui.Painter, knob ui.Rect, face s.Color) {
	rad := knob.H / 2
	p.Shadow(knob, rad, 0, 1, 3, 0, s.RGBA(0, 0, 0, 0.25))
	p.Fill(knob, face, rad)
	if controlGlass(p) {
		glassHighlight(p, knob, rad, 1, ui.Point{X: 0.28, Y: 0.14})
	}
}

// 设置和短片预览沿用原生的步进、吸附和键盘处理，按当前透明偏好绘制按压效果。
func glassSlider(value *ui.Signal[float64], lo, hi float64) ui.Element {
	bar := ui.Slider(value, lo, hi)
	rtl := ui.Current().Direction() == ui.RightToLeft
	var held glassTween
	return bar.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if hi <= lo {
			return
		}
		if k := held.step(p, p.Pressed(), 150*time.Millisecond); k > 0 {
			f := clamp01(float32((value.Peek() - lo) / (hi - lo)))
			if rtl {
				f = 1 - f
			}
			// MyGo 的滑块为 20×16，两端各留半个滑块，按住时放大 35%。
			w, h := 20*(1+0.35*k), 16*(1+0.35*k)
			knob := ui.Rect{X: r.X + 10 + f*(r.W-20) - w/2, Y: r.Y + 10 - h/2, W: w, H: h}
			if !controlGlass(p) {
				// 原生滑块按下也会变透明，关掉玻璃或启用高对比度时保持实心。
				p.Fill(knob, white, h/2)
				return
			}
			glassHighlight(p, knob, h/2, k, ui.Point{X: 0.27, Y: 0.12})
		}
	})
}

type tabPreview struct {
	*ui.Signal[int]
	drift *ui.Signal[float32]
}

func newTabPreview() tabPreview {
	return tabPreview{ui.NewSignal(-1), ui.NewSignal(float32(0))}
}

// 选中块匹配前一帧的真实位置，页面重建、评论数或翻译长度变化时仍沿用按钮的宽度。
func (v tabPreview) indicator(mark ui.Element, key any, color s.Color) {
	_, playing := key.(playingSelector)
	mark.PassThrough(true).Style(s.ZIndex(-1), ui.Animate(&ui.Transition{Match: key,
		Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 280 * time.Millisecond, Bounce: 0.12}}}))
	ui.Effect(func() { v.Get(); v.drift.Get(); mark.Repaint() })
	mark.Draw(func(p *ui.Painter, r ui.Rect) {
		ink := p.Theme().Resolve(color)
		if !controlGlass(p) {
			if playing {
				p.Fill(ui.Rect{X: r.X + 6, Y: r.Y + r.H - 2, W: r.W - 12, H: 2}, ink, 1)
			} else {
				p.Fill(r, ink, r.H/2)
			}
			return
		}
		light := float32(0.54)
		if v.Peek() >= 0 {
			light = 0.95
			if !p.ReduceMotion() {
				d := v.drift.Peek() * min(9, r.W*0.18)
				r.X += min(d, 0)
				r.W += abs32(d)
			}
		}
		rad := r.H / 2
		if playing {
			ink = ink.Alpha(0.145)
		} else if p.Theme().Dark {
			ink = ink.Alpha(0.17)
		} else {
			ink = ink.Alpha(0.72)
			p.Shadow(r, rad, 0, 1, 3, 0, s.RGBA(0, 0, 0, 0.16))
		}
		p.Fill(r, ink, rad)
		glassHighlight(p, r, rad, light, ui.Point{X: 0.24, Y: 0.09})
	})
}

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
		if v > 0 && r.W > 0 && r.H > 0 {
			glassHighlight(p, r, radius, v, ui.Point{X: clamp01(point.X / r.W), Y: clamp01(point.Y / r.H)})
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
				p.Fill(r, ink, 5)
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

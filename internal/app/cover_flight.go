package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const coverFlightTime = 280 * time.Millisecond

// coverFlight 是一张从列表行飞向播放栏的封面。
type coverFlight struct {
	img   string
	from  ui.Rect
	to    ui.Rect
	start time.Time
}

// startCoverFlight 记下一次封面转场；播放栏当前不可见时不飞。
func (a *app) startCoverFlight(img string, from, to ui.Rect) {
	c := ui.Current()
	if img == "" || from.W <= 0 || to.W <= 0 || a.npT > 0 || c.Preferences().ReduceMotion {
		return
	}
	a.coverFlight = &coverFlight{img: img, from: from, to: to, start: c.Now()}
}

// coverFlightView 把飞行中的封面画在页面和播放栏之上，到达后停下。
func (a *app) coverFlightView() {
	c := ui.Current()
	f := a.coverFlight
	if f == nil {
		return
	}
	k := clamp01(float32(c.Now().Sub(f.start)) / float32(coverFlightTime))
	if k >= 1 {
		a.coverFlight = nil
		return
	}
	e := wallEaseOut(k)
	x, y := lerp(f.from.X, f.to.X, e), lerp(f.from.Y, f.to.Y, e)
	size := lerp(f.from.W, f.to.W, e)
	radius := lerp(6, npFromRadius, e)
	// TODO(mygo 1.0): .Left(x) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Top(y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(…), s.Height(…), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(a.pal.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	box := ui.Box().Key("cover-flight").Style(s.Position(s.Absolute), s.Left(x), s.Top(y), s.Width(size), s.Height(size), s.Radius(radius), s.Overflow(s.Clip), s.Background(a.pal.hover))
	box.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if bmp := bitmap(a.art.get(sized(f.img, 120), false)); bmp != nil {
			artImage(bmp, radius, 1)
		} else {
			// TODO(mygo 1.0): .Size(size * 0.3) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(…), s.Height(…), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(a.pal.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconNote).Style(s.Width(size*0.3), s.Height(size*0.3), s.Align(s.Center), s.Justify(s.Center), s.TextColor(a.pal.faint))
		}
	})
	// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
	c.Invalidate()
}

package app

import (
	"math"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// playbackSpeeds 是播客/有声书常用的变速档位；宿主播放器支持 0.5–3。
var playbackSpeeds = []float64{0.75, 1, 1.25, 1.5, 1.75, 2, 2.5, 3}

func speedText(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64) + "×"
}

func (a *app) currentSpeed() float64 {
	if a.pl == nil {
		return 1
	}
	return a.pl.Speed()
}

// setPlaybackSpeed 保存倍率并让播放器从当前位置重建解码器；不改动队列。
func (a *app) setPlaybackSpeed(v float64) {
	v = min(3, max(0.5, v))
	if a.settings.PlaybackSpeed == v {
		return
	}
	a.settings.PlaybackSpeed = v
	if err := a.settings.save(); err != nil {
		a.toast = err.Error()
	}
	if a.pl != nil {
		a.pl.SetSpeed(v)
	}
}

// speedButton 是播放页和底栏的倍率入口，弹层里点一下立刻生效。
func (a *app) speedButton(kind string, color s.Color, dark, centerAnchor bool) {
	speed := a.currentSpeed()
	active := math.Abs(speed-1) > 0.001
	var button ui.Element
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !active {
		button = ui.ButtonBase().Key("speed").Style(s.Height(28), s.Padding(0, 8, 0, 8), s.Radius(999), s.TextColor(color)).Label(T("Playback speed")).Tooltip(T("Playback speed"))
	} else {
		// TODO(mygo 1.0): .TextColor(a.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		button = ui.ButtonBase().Key("speed").Style(s.Height(28), s.Padding(0, 8, 0, 8), s.Radius(999), s.TextColor(a.pal.accent)).Label(T("Playback speed")).Tooltip(speedText(speed))
		bg := a.pal.accent.Alpha(0.14)
		if button.Hovered() {
			bg = a.pal.accent.Alpha(0.22)
		}
		button.Style(s.Background(button.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond})))
	}
	button.Children(func() {
		ui.Text(speedText(speed)).Style(s.FontSize(11.5), s.FontWeight(650), s.FontFeatures("tnum"), s.SingleLine(true))
	})
	if button.Clicked() {
		if a.speedOpen && a.speedAnchor == kind {
			a.speedOpen = false
		} else {
			a.speedOpen, a.speedAnchor = true, kind
		}
	}
	open := a.speedOpen && a.speedAnchor == kind
	wasOpen := open
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	ui.PopoverBase(button, &open, func(panel ui.Element) {
		a.speedPopover(panel, button, dark, centerAnchor)
	}).Key("speed-popover")

	if wasOpen && !open {
		a.speedOpen = false
	}
}

func (a *app) speedPopover(panel, anchor ui.Element, dark, centerAnchor bool) {
	pop := popoverColors(dark)
	ink, muted, hover := a.pal.text, a.pal.muted, a.pal.hover
	if dark && !a.pal.dark {
		ink = s.Hex("#f5f5f7")
		muted = s.RGBA(235, 235, 245, 0.56)
		hover = s.RGBA(255, 255, 255, 0.08)
	}
	if centerAnchor {
		panel.AttachTo(anchor, s.AnchorTop, s.AnchorBottom)
	} else {
		panel.AttachTo(anchor, s.AnchorTopEnd, s.AnchorBottomEnd)
	}
	panel.Style(s.Margin(0, 0, 10, 0)).Width(248).Padding(12).Gap(10).Radius(14).
		Background(pop.fill).Border(0.5, pop.edge).
		Shadow(0, 8, 28, -4, s.RGBA(0, 0, 0, 0.24)).
		TextColor(ink).Label(T("Playback speed"))

	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(T("Playback speed")).Style(s.FontSize(13), s.FontWeight(650), s.Grow(1))
		// TODO(mygo 1.0): .TextColor(a.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(speedText(a.currentSpeed())).Style(s.FontSize(12), s.FontWeight(650), s.FontFeatures("tnum"), s.TextColor(a.pal.accent))
	})
	current := a.currentSpeed()
	ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, v := range playbackSpeeds {
			selected := math.Abs(v-current) < 0.001
			btn := ui.ButtonBase().Key(v).Style(s.Height(30), s.Padding(0, 12, 0, 12), s.Radius(8)).Label(speedText(v))
			bg, fg := s.Transparent, muted
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			switch {
			case selected:
				bg, fg = a.pal.accent, a.pal.onAccent
			case btn.Hovered():
				bg, fg = hover, ink
			}
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			btn.Style(s.Background(bg)).TextColor(fg).Children(func() {
				ui.Text(speedText(v)).Style(s.FontSize(12.5), s.FontWeight(600), s.SingleLine(true))
			})
			// TODO(mygo 1.0): this handler changes a.speedOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			btn.OnClick(func() {
				a.setPlaybackSpeed(v)
				a.speedOpen = false
			})
		}
	})
}

package app

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Skeletons stand in for what is loading: gray blocks in its shape, which
// it takes the place of without moving anything, and over them a lighter
// band sweeping, across all the blocks of a view in step.

// shimmer is how the blocks of a skeleton look.
type shimmer struct {
	base, sheen style.Color
	span        float32 // the width the band crosses: the window's
	still       bool    // the desktop asks for less motion: no band
}

const (
	shimmerPeriod = 1600 * time.Millisecond
	shimmerSweep  = 1100 * time.Millisecond // of the period, the band crossing; then it rests
	shimmerBand   = 260                     // DIPs
)

// pageShimmer is the shimmer of the pages, on their background.
func (a *app) pageShimmer() shimmer {
	s := shimmer{base: style.RGBA(0, 0, 0, 0.06), sheen: style.RGBA(0, 0, 0, 0.022)}
	if a.pal.dark {
		s.base, s.sheen = white.Alpha(0.07), white.Alpha(0.13)
	}
	return s.in()
}

// npShimmer is the shimmer over the now playing view's backdrop.
func npShimmer() shimmer {
	return shimmer{base: white.Alpha(0.1), sheen: white.Alpha(0.2)}.in()
}

func (s shimmer) in() shimmer {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	s.span, _ = c.Size()
	s.still = c.Preferences().ReduceMotion
	return s
}

// paint fills r, its corners rounded by radius, as a block of the skeleton.
func (s shimmer) paint(p *ui.Painter, r ui.Rect, radius float32) {
	if s.still || r.W <= 0 {
		p.Fill(r, s.base, radius)
		return
	}
	at := time.Duration(p.Now().UnixNano() % int64(shimmerPeriod))
	if at >= shimmerSweep {
		p.Fill(r, s.base, radius)
		p.RepaintAfter(shimmerPeriod - at)
		return
	}
	p.AnimationFrameRate(60)
	t := float32(at) / float32(shimmerSweep)
	x := -shimmerBand/2 + t*(s.span+shimmerBand)
	if x+shimmerBand/2 < r.X || x-shimmerBand/2 > r.X+r.W {
		p.Fill(r, s.base, radius)
		return
	}
	// The band's place along the block, which it may lie partly beyond.
	along := func(x float32) float32 { return (x - r.X) / r.W }
	p.FillGradient(r, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
		{Color: s.base, At: along(x - shimmerBand/2)},
		{Color: s.sheen, At: along(x)},
		{Color: s.base, At: along(x + shimmerBand/2)},
	}}, radius)
}

// bone is a block of the skeleton, as big as it is laid out.
func (s shimmer) bone(radius float32) ui.Element {
	return ui.Box().Style(style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) { s.paint(p, r, radius) })
}

// text is a line of text at size, as tall as the line and as wide as it
// is laid out, its block the height of the letters.
func (s shimmer) text(size, lineHeight float32) ui.Element {
	return ui.Box().Style(style.NoShrink(true), style.Height(size*lineHeight)).Draw(func(p *ui.Painter, r ui.Rect) {
		h := size * 0.78
		s.paint(p, ui.Rect{X: r.X, Y: r.Y + (r.H-h)/2, W: r.W, H: h}, h*0.32)
	})
}

// boneWidths vary the lines of a skeleton, as the lengths of what they
// stand for do, as percentages.
var boneWidths = [...]float32{62, 44, 78, 53, 70, 38, 66, 49, 82, 57, 41, 73}

func boneWidth(i int) float32 { return boneWidths[i%len(boneWidths)] }

// Skeletons of the pages, shaped as homePage, trackRows and the cards they
// show.

// homeSkeleton is homePage's cards while they load, or with feature, as
// browseRows starts a source's own Home: the card of its first songs, then a
// row of cards under a title.
func (a *app) homeSkeleton(s shimmer, feature bool) {
	ui.Column().Key("home-skeleton").Style(style.Padding(0, 12, 0, 12)).Children(func() {
		if !feature {
			// TODO(mygo 1.0): playlistCardsSkeleton no longer takes a context: give the key to the element it makes with .Key
			a.playlistCardsSkeleton(s, a.columns(168)*2, 168, false)
			return
		}
		s.bone(dailyRadius).Style(style.Height(dailyHeight))
		ui.Box().Style(style.Margin(34, 0, 14, 0)).Children(func() { s.text(19, 1.3).Style(style.Width(120)) })
		// TODO(mygo 1.0): playlistCardsSkeleton no longer takes a context: give the key to the element it makes with .Key
		a.playlistCardsSkeleton(s, a.columns(156), 156, false)
	})
}

// playlistCardsSkeleton is n of playlistCard's cards, in columns at least
// min DIPs wide, with a line for how often they update if freq.
func (a *app) playlistCardsSkeleton(s shimmer, n int, min float32, freq bool) {
	// TODO(mygo 1.0): .Columns(a.columns(min)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(style.Columns(style.Repeat(a.columns(min), style.Fr(1))), style.GapX(20), style.GapY(28)).Children(func() {
		for i := range n {
			ui.Column().Key(i).Style(style.Gap(10), style.Align(style.Stretch)).Children(func() {
				s.bone(10).Style(style.AspectRatio(1))
				ui.Column().Style(style.Gap(0)).Children(func() {
					s.text(13, 1.35).Style(style.Width(style.Percent(92)))
					// TODO(mygo 1.0): .WidthPercent(boneWidth(i)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.WidthPercent(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					s.text(13, 1.35).Style(style.Width(style.Percent(boneWidth(i))))
				})
				if freq {
					s.text(12, 1.3).Style(style.Width(style.Percent(40)), style.Margin(-6, 0, 0, 0))
				}
			})
		}
	})
}

// trackSkeleton is trackRows while its tracks load: rows of blocks under
// the header, which may hold blocks of its own.
func (a *app) trackSkeleton(s shimmer, covers bool, header func()) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, h := sz.Width, sz.Height
	wide := w-sidebarWidth > 820
	top, bottom := a.insets()
	a.underTop, a.underBottom = false, true
	// TODO(mygo 1.0): .Padding(top + pageGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("skeleton").Style(style.Grow(1), style.Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12)).Children(func() {
		a.startMark()
		header()
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i := range max(8, int(h/54)) {
			ui.Row().Key(i).Style(style.Height(54), style.NoShrink(true), style.Padding(0, 12, 0, 12), style.Gap(14), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(26), style.Align(style.Center), style.Justify(style.Center)).Children(func() { s.text(13, 1.3).Style(style.Width(12)) })
				if covers {
					s.bone(6).Style(style.Width(38), style.Height(38))
				}
				ui.Column().Style(style.Grow(3), style.Basis(0), style.MinWidth(0), style.Gap(3)).Children(func() {
					// TODO(mygo 1.0): .WidthPercent(boneWidth(i) * 0.8) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.WidthPercent(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					s.text(14, 1.3).Style(style.Width(style.Percent(boneWidth(i) * 0.8)))
					// TODO(mygo 1.0): .WidthPercent(boneWidth(i+5) * 0.55) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.WidthPercent(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					s.text(12.5, 1.3).Style(style.Width(style.Percent(boneWidth(i+5) * 0.55)))
				})
				if wide {
					ui.Box().Style(style.Grow(2), style.Basis(0), style.MinWidth(0)).Children(func() {
						// TODO(mygo 1.0): .WidthPercent(boneWidth(i+3) * 0.8) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.WidthPercent(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						s.text(12.5, 1.3).Style(style.Width(style.Percent(boneWidth(i+3) * 0.8)))
					})
				}
				ui.Box().Style(style.Width(32), style.Height(32))
				ui.Row().Style(style.Width(44), style.Justify(style.End)).Children(func() { s.text(12.5, 1.3).Style(style.Width(30)) })
			})
		}
	})
}

// playlistHeaderSkeleton is playlistHeader while the playlist loads.
func (a *app) playlistHeaderSkeleton(s shimmer) {
	ui.Row().Style(style.Gap(28), style.Align(style.End), style.Padding(0, 0, 26, 0)).Children(func() {
		s.bone(14).Style(style.Width(212), style.Height(212))
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
			s.text(12, 1.3).Style(style.Width(36))
			s.text(30, 1.2).Style(style.Width(style.Percent(48)))
			s.text(13, 1.3).Style(style.Width(180))
			ui.Column().Style(style.Margin(2, 0, 0, 0)).Children(func() {
				s.text(12.5, 1.45).Style(style.Width(style.Percent(78)))
				s.text(12.5, 1.45).Style(style.Width(style.Percent(52)))
			})
			ui.Row().Style(style.Gap(10), style.Margin(10, 0, 0, 0)).Children(func() {
				s.bone(18).Style(style.Width(92), style.Height(36))
				s.bone(18).Style(style.Width(120), style.Height(36))
			})
		})
	})
}

// Skeletons of the now playing view.

// commentSkeleton is n of commentRow's comments.
func commentSkeleton(s shimmer, n int) {
	for i := range n {
		ui.Row().Key(i).Style(style.Padding(12), style.Gap(12), style.Align(style.Start)).Children(func() {
			s.bone(17).Style(style.Width(34), style.Height(34))
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(6)).Children(func() {
				// TODO(mygo 1.0): .Width(60 + boneWidth(i)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				s.text(13, 1.3).Style(style.Width(60 + boneWidth(i)))
				ui.Column().Children(func() {
					s.text(15, 1.55).Style(style.Width(style.Percent(94)))
					if i%3 != 2 {
						// TODO(mygo 1.0): .WidthPercent(boneWidth(i + 2)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.WidthPercent(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						s.text(15, 1.55).Style(style.Width(style.Percent(boneWidth(i + 2))))
					}
				})
				s.text(11.5, 1.3).Style(style.Width(96))
			})
		})
	}
}

// lyricsSkeleton is lyricsPane's lines while they load.
func lyricsSkeleton(s shimmer) {
	ui.Column().Style(style.Gap(6), style.Padding(0, 8, 0, 0)).Children(func() {
		for i := range 7 {
			ui.Box().Key(i).Style(style.Padding(10, 12)).Children(func() {
				// TODO(mygo 1.0): .WidthPercent(boneWidth(i+1) * 0.9) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.WidthPercent(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				s.text(30, 1.25).Style(style.Width(style.Percent(boneWidth(i+1) * 0.9)))
			})
		}
	})
}

// stageSkeleton is the stage's words while the lyrics load.
func stageSkeleton(s shimmer, f, w float32) {
	ui.Row().Style(style.Wrap(true), style.Justify(style.Center), style.Align(style.Center), style.Padding(0, w*0.1), style.Gap(f*0.35)).Children(func() {
		for i, n := range []float32{2.2, 1.3, 3.1, 1.8} {
			// TODO(mygo 1.0): bone no longer takes a context: give the key to the element it makes with .Key
			// TODO(mygo 1.0): .Size(f * n) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(…), s.Height(…), or the style s.Dynamic(func() s.Attr {…})
			s.bone(f*0.22).Style(style.Width(f*n), style.Height(f*0.85))
		}
	})
}

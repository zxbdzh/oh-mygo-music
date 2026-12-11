package app

import (
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

func (a *app) reportBlue() s.Color {
	if a.pal.dark {
		return s.Hex("#4E95DF")
	}
	return s.Hex("#286CBD")
}

func (a *app) reportRhythm(view *listenView, week, month *music.Section, shown bool) {
	c := ui.Current()
	a.reportPanel(func() {
		ui.Row().Style(s.Wrap(true), s.Gap(12), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			a.reportHeading(T("Listening rhythm"), T("Daily duration"))
			if week != nil && month != nil {
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				segmented(c.Key("period"), &view.period, T("This week"), T("This month"))
			}
		})
		sec := week
		if week == nil || (month != nil && view.period == 1) {
			sec = month
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if week == nil || month == nil {
			// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(sec.Title).Style(s.FontSize(13), s.TextColor(a.pal.muted))
		}
		ui.Column().Key(sec.Title).Children(func() { a.reportChart(sec.Bars, shown) })
	})
}

// 柱高只比较 Value；读数使用源端的 Text，年度的次数和时长不混用一把尺。
func (a *app) reportChart(bars []music.Bar, shown bool) {
	c := ui.Current()
	if len(bars) == 0 {
		a.empty(T("No records yet"))
		return
	}
	peak := 0
	for i, bar := range bars {
		if bar.Value > bars[peak].Value {
			peak = i
		}
	}
	chart := ui.Column().Key("chart").Style(s.Gap(6))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	selected := ui.Local(chart, "selection", func() int { return peak })
	*selected = min(*selected, len(bars)-1)
	preview := -1
	blue := a.reportBlue()
	const plotHeight = 84
	chart.Children(func() {
		plot := ui.Row().Style(s.Align(s.End))
		// 一个进度驱动整张图的错峰生长。切换周期时首次先落在基线，之后无需定时器。
		mounted := ui.Local(plot, "mounted", func() bool { return false })
		ready := shown && *mounted
		if !*mounted {
			*mounted = true
			// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
			c.Invalidate()
		}
		progress := float32(1)
		if !c.Preferences().ReduceMotion {
			// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
			progress = plot.AnimateTo("grow", b2f(ready), ui.Animation{Duration: 460 * time.Millisecond})
		}
		width := a.pageWidth() - 40
		labels := max(1, int(width/48))
		stride := (len(bars) + labels - 1) / labels
		plot.Draw(func(p *ui.Painter, r ui.Rect) {
			for _, y := range []float32{0, 0.5, 1} {
				p.Fill(ui.Rect{X: r.X, Y: r.Y + y*plotHeight, W: r.W, H: 1}, a.pal.hairline, 0)
			}
		}).Children(func() {
			for i, bar := range bars {
				text := bar.Text
				if text == "" {
					text = strconv.FormatFloat(bar.Value, 'f', -1, 64)
				}
				label := Tf("%s, %s", bar.Label, text)
				cell := ui.ButtonBase().Key(i).Label(label).Tooltip(label).Style(s.Direction(s.Vertical), s.Padding(0), s.Gap(5), s.Basis(0), s.Grow(1), s.MinWidth(0), s.Align(s.Stretch), s.Radius(4))
				// TODO(mygo 1.0): this handler changes *selected, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				cell.OnClick(func() {
					*selected = i
				})
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				hot := cell.Hovered() || cell.FocusVisible()
				if hot {
					preview = i
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					cell.Style(s.Background(blue.Alpha(0.12)))
				}
				cell.Children(func() {
					h := float32(0)
					if bar.Value > 0 && bars[peak].Value > 0 {
						h = plotHeight * float32(bar.Value/bars[peak].Value)
					}
					phase := clamp01(progress*1.35 - 0.35*float32(i)/float32(max(1, len(bars)-1)))
					fill := blue
					if *selected == i || hot {
						fill = blue.MixOklab(a.pal.text, 0.32)
					}
					ui.Column().Style(s.Height(plotHeight), s.Justify(s.End), s.Align(s.Center)).Children(func() {
						if h > 0 {
							// TODO(mygo 1.0): .Height(h * phase) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Background(fill) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(s.Width(s.Percent(66)), s.MaxWidth(32), s.Height(h*phase), s.Background(fill), s.Radius(4, 4, 0, 0))
						}
					})
					// 月底最多 31 个采样；刻度可跨柱占位，不能把两三个字挤进单柱宽度。
					ui.Box().Style(s.Height(16)).Children(func() {
						// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						if i%stride == 0 {
							// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							tick := ui.Text(bar.Label).Style(s.Position(s.Absolute), s.Top(0), s.Width(46), s.FontSize(11), s.TextColor(a.pal.muted), s.SingleLine(true))
							switch {
							case stride > 1 && i == 0:
								// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
								tick.Left(0)
							case stride > 1 && i == len(bars)-1:
								// TODO(mygo 1.0): .TextAlign is an attribute now: put s.TextAlign(…) in the element's Style, given a signal or a function of the state
								// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
								tick.Right(0).TextAlign(s.End)
							default:
								// TODO(mygo 1.0): .TextAlign is an attribute now: put s.TextAlign(…) in the element's Style, given a signal or a function of the state
								// TODO(mygo 1.0): transforms are attributes in 1.0 (s.TranslatePercent(x, y)), animated with ui.Animate(…)
								// TODO(mygo 1.0): .LeftPercent is an attribute now: put s.LeftPercent(…) in the element's Style, given a signal or a function of the state
								tick.LeftPercent(50).TranslatePercent(-50, 0).TextAlign(s.Center)
							}
						}
					})
				})
			}
		})
		// 点击固定读数，悬停或键盘焦点只作预览；移开恢复上次选择。
		if preview < 0 {
			preview = *selected
		}
		bar := bars[preview]
		text := bar.Text
		if text == "" {
			text = strconv.FormatFloat(bar.Value, 'f', -1, 64)
		}
		ui.Row().Style(s.Align(s.Baseline), s.Gap(9)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(bar.Label).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(a.pal.muted))
			ui.Text(text).Style(s.FontSize(16), s.FontWeight(650), s.FontFeatures("tnum"))
		})
	})
}

package app

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

func (a *app) reportBlue() ui.Color {
	if a.pal.dark {
		return ui.Hex("#4E95DF")
	}
	return ui.Hex("#286CBD")
}

func (a *app) reportRhythm(c *ui.Context, view *listenView, week, month *music.Section, shown bool) {
	a.reportPanel(c, func() {
		ui.Row(c).Wrap().Gap(12).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			a.reportHeading(c, T("Listening rhythm"), T("Daily listening time"))
			if week != nil && month != nil {
				segmented(c.Key("period"), &view.period, T("This week"), T("This month"))
			}
		})
		sec := week
		if week == nil || (month != nil && view.period == 1) {
			sec = month
		}
		if week == nil || month == nil {
			ui.Text(c, sec.Title).FontSize(13).TextColor(a.pal.muted)
		}
		ui.Column(c.Key(sec.Title)).Children(func() { a.reportChart(c, sec.Bars, shown) })
	})
}

// 柱高只比较 Value；读数使用源端的 Text，年度的次数和时长不混用一把尺。
func (a *app) reportChart(c *ui.Context, bars []music.Bar, shown bool) {
	if len(bars) == 0 {
		a.empty(c, T("No records yet"))
		return
	}
	peak := 0
	for i, bar := range bars {
		if bar.Value > bars[peak].Value {
			peak = i
		}
	}
	chart := ui.Column(c.Key("chart")).Gap(6)
	selected := ui.Local(chart, "selection", func() int { return peak })
	*selected = min(*selected, len(bars)-1)
	preview := -1
	blue := a.reportBlue()
	const plotHeight = 84
	chart.Children(func() {
		plot := ui.Row(c).AlignItems(ui.End)
		// 一个进度驱动整张图的错峰生长。切换周期时首次先落在基线，之后无需定时器。
		mounted := ui.Local(plot, "mounted", func() bool { return false })
		ready := shown && *mounted
		if !*mounted {
			*mounted = true
			c.Invalidate()
		}
		progress := float32(1)
		if !c.Preferences().ReduceMotion {
			progress = plot.AnimateTo("grow", b2f(ready), ui.Animation{Duration: 460 * time.Millisecond})
		}
		width := a.pageWidth(c) - 40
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
				label := bar.Label + "，" + text
				cell := ui.ButtonBase(c.Key(i)).Label(label).Tooltip(label).Column().Padding(0).Gap(5).Basis(0).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Radius(4)
				if cell.Clicked() {
					*selected = i
				}
				hot := cell.Hovered() || cell.FocusVisible()
				if hot {
					preview = i
					cell.Background(blue.Alpha(0.12))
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
					ui.Column(c).Height(plotHeight).Justify(ui.End).AlignItems(ui.Center).Children(func() {
						if h > 0 {
							ui.Box(c).WidthPercent(66).MaxWidth(32).Height(h*phase).Radius(4, 4, 0, 0).Background(fill)
						}
					})
					// 月底最多 31 个采样；刻度可跨柱占位，不能把两三个字挤进单柱宽度。
					ui.Box(c).Height(16).Children(func() {
						if i%stride == 0 {
							tick := ui.Text(c, bar.Label).Absolute().Top(0).Width(46).FontSize(11).TextColor(a.pal.muted).SingleLine()
							switch {
							case stride > 1 && i == 0:
								tick.Left(0)
							case stride > 1 && i == len(bars)-1:
								tick.Right(0).TextAlign(ui.End)
							default:
								tick.LeftPercent(50).TranslatePercent(-50, 0).TextAlign(ui.Center)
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
		ui.Row(c).AlignItems(ui.Baseline).Gap(9).Children(func() {
			ui.Text(c, bar.Label).FontSize(13).FontWeight(600).TextColor(a.pal.muted)
			ui.Text(c, text).FontSize(16).FontWeight(650).FontFeatures("tnum")
		})
	})
}

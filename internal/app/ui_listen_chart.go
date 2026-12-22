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
	period := ui.NewSignal(view.period)
	a.reportPanel(func() {
		ui.Row().Style(s.Wrap(true), s.Gap(12), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			a.reportHeading(T("Listening rhythm"), T("Daily duration"))
			if week != nil && month != nil {
				a.browseTabs(&view.period, func(i int) {
					view.period = i
					period.Set(i)
				}, T("This week"), T("This month")).Key("period")
			}
		})
		// 切换周期只替换图表，保留分段按钮的键盘焦点。
		ui.DynamicOn(period.Get, func(index int) {
			sec := week
			if week == nil || month != nil && index == 1 {
				sec = month
			}
			if week == nil || month == nil {
				ui.Text(sec.Title).Style(s.FontSize(13), s.TextColor(a.pal.muted))
			}
			ui.Column().Key(sec.Title).Children(func() { a.reportChart(sec.Bars, shown) })
		})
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
	selected := ui.NewSignal(peak)

	preview := ui.NewSignal(-1)
	blue := a.reportBlue()
	const plotHeight = 84
	chart.Children(func() {
		plot := ui.Row().Style(s.Align(s.End))
		// 一个进度驱动整张图的错峰生长。切换周期时首次先落在基线，之后无需定时器。
		progress := ui.NewAnimated(0, ui.Animation{Duration: 460 * time.Millisecond})
		visible := plot.InView(ui.InViewOptions{Amount: 0.1})
		ui.Watch(visible.Get, func(in, _ bool) {
			if c.Preferences().ReduceMotion {
				progress.Jump(1)
			} else if in || shown {
				progress.Set(1)
			}
		})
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
				cell.OnClick(func() {
					selected.Set(i)
				})
				mark := func(on bool) {
					if on {
						preview.Set(i)
					} else if preview.Peek() == i {
						preview.Set(-1)
					}
				}
				cell.OnHover(mark).OnFocus(mark).Style(s.Hover(s.Background(blue.Alpha(0.12))), s.FocusVisible(s.Background(blue.Alpha(0.12))))
				cell.Children(func() {
					h := float32(0)
					if bar.Value > 0 && bars[peak].Value > 0 {
						h = plotHeight * float32(bar.Value/bars[peak].Value)
					}
					fill := func() s.Color {
						if selected.Get() == i || preview.Get() == i {
							return blue.MixOklab(a.pal.text, 0.32)
						}
						return blue
					}
					ui.Column().Style(s.Height(plotHeight), s.Justify(s.End), s.Align(s.Center)).Children(func() {
						if h > 0 {
							ui.Box().Style(s.Width(s.Percent(66)), s.MaxWidth(32), s.Height(func() float32 { return h * clamp01(progress.Get()*1.35-0.35*float32(i)/float32(max(1, len(bars)-1))) }), s.Background(fill), s.Radius(4, 4, 0, 0))
						}
					})
					// 月底最多 31 个采样；刻度可跨柱占位，不能把两三个字挤进单柱宽度。
					ui.Box().Style(s.Height(16)).Children(func() {
						if i%stride == 0 {
							tick := ui.Text(bar.Label).Style(s.Position(s.Absolute), s.Top(0), s.Width(46), s.FontSize(11), s.TextColor(a.pal.muted), s.SingleLine(true))
							switch {
							case stride > 1 && i == 0:
								tick.Style(s.Left(0))
							case stride > 1 && i == len(bars)-1:
								tick.Style(s.Right(0), s.TextAlign(s.End))
							default:
								tick.Style(s.Left(s.Percent(50)), s.TranslatePercent(-50, 0), s.TextAlign(s.Center))
							}
						}
					})
				})
			}
		})
		// 点击固定读数，悬停或键盘焦点只作预览；移开恢复上次选择。
		// 读数只换文字，绑定在文本上，不重建结构：列表行离屏建好后再重建，
		// 整块读数会留在图表原点不排版。
		shown := func() music.Bar {
			i := preview.Get()
			if i < 0 {
				i = selected.Get()
			}
			return bars[i]
		}
		shownText := func() string {
			if text := shown().Text; text != "" {
				return text
			}
			return strconv.FormatFloat(shown().Value, 'f', -1, 64)
		}
		ui.Row().Style(s.Align(s.Baseline), s.Gap(9)).Children(func() {
			ui.Text(func() string { return shown().Label }).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(a.pal.muted))
			ui.Text(shownText).Style(s.FontSize(20), s.FontWeight(700), s.FontFeatures("tnum"))
		})
	})
}

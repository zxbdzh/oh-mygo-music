package app

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/sharecard"
	"mygo-music/resources"
)

// 分享图用安装包里的同一份图标，解码一次后重复使用。
var shareStatsLogo = sync.OnceValue(func() image.Image {
	logo, err := png.Decode(bytes.NewReader(resources.Icon))
	if err != nil {
		return nil
	}
	return logo
})

type statsRecapState struct {
	period playStatsPeriod
	data   playStatsRecap
	// 只记录真正读到的章节；重新打开另一份回顾时随内容一起重置。
	chapterDelay map[string]time.Duration
}

func (a *app) openStatsRecap(period playStatsPeriod) {
	all, _ := readPlayStats()
	from, to := playStatsRange(period, time.Now())
	a.statsRecap = statsRecapState{period: period, data: buildStatsRecap(all, from, to), chapterDelay: make(map[string]time.Duration)}
	src := a.route.src
	if src == "" {
		src = a.library.id
	}
	a.open(route{page: pageStatsRecap, src: src})
}

// 回顾页沿用故事页的独立配色，但跟随系统明暗外观，避免浅色应用里出现一整块突兀的黑底。
type statsRecapTheme struct {
	bg, surface, ink, dim, faint, accent, accentInk, hairline                           s.Color
	hover, coverFrom, coverTo, coverInk, coverDim, recordCenter, clockRing, clockGroove s.Color
}

func recapTheme(dark bool) statsRecapTheme {
	if dark {
		ink := s.Hex("#F6F1E8")
		return statsRecapTheme{
			bg:           s.Hex("#100C09"),
			surface:      s.RGBA(255, 244, 230, 0.06),
			ink:          ink,
			dim:          ink.Alpha(0.62),
			faint:        ink.Alpha(0.52),
			accent:       s.Hex("#F2B457"),
			accentInk:    s.Hex("#1B1206"),
			hairline:     ink.Alpha(0.1),
			hover:        s.Hex("#FFFFFF"),
			coverFrom:    s.Hex("#2A1E13"),
			coverTo:      s.Hex("#15100C"),
			coverInk:     ink,
			coverDim:     ink.Alpha(0.62),
			recordCenter: s.Hex("#120D09"),
			clockRing:    ink.Alpha(0.08),
			clockGroove:  ink.Alpha(0.06),
		}
	}

	// 纸面上的边框和文字都使用暖棕，既保留层次，也避免纯黑造成过硬的对比。
	ink := s.Hex("#3A2A20")
	return statsRecapTheme{
		bg:           s.Hex("#FBF7F1"),
		surface:      s.RGBA(255, 253, 249, 0.72),
		ink:          ink,
		dim:          ink.Alpha(0.68),
		faint:        ink.Alpha(0.5),
		accent:       s.Hex("#A85D12"),
		accentInk:    s.Hex("#FFF9F0"),
		hairline:     ink.Alpha(0.14),
		hover:        ink,
		coverFrom:    s.Hex("#F4D9B1"),
		coverTo:      s.Hex("#E5B878"),
		coverInk:     ink,
		coverDim:     ink.Alpha(0.68),
		recordCenter: s.Hex("#5A3518"),
		clockRing:    ink.Alpha(0.16),
		clockGroove:  ink.Alpha(0.1),
	}
}

// 故事按唱片内页的节奏铺开：封面、指标、人格、榜单、记忆、时段，最后才是分享。
func (a *app) statsRecapPage() {
	c := ui.Current()
	t := recapTheme(c.Theme().Dark)
	d := a.statsRecap.data
	top, bottom := a.insets()
	// 侧栏占掉一截，内容可能只剩四百多像素，窄时收紧外边距。
	inset := float32(28)
	if a.pageWidth() < 520 {
		inset = 18
	}
	// TODO(mygo 1.0): .Background(t.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(top + 20) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Key(a.route).TrackScroll(&a.pageScroll).Style(s.Grow(1), s.Background(t.bg), s.Padding(top+20, inset, bottom+36, inset)).Children(func() {
		ui.Column().Key("recap").Style(s.Width(s.Percent(100)), s.MaxWidth(820), s.AlignSelf(s.Center), s.Gap(26)).Children(func() {
			if d.Sum.Plays == 0 {
				a.recapEmpty(t)
				return
			}

			// 让同屏初见的段落略微错开；一次滚动跨过多章时不排长队。
			nextDelay := time.Duration(0)
			chapter := func(id string, body func()) {
				box := ui.Column().Key(id).Style(s.Gap(26))
				seen := a.statsRecap.chapterDelay
				delay, read := seen[id]
				// TODO(mygo 1.0): InViewAmount is gone: el.InView(ui.InViewOptions{Amount: …}), a ui.Reader[bool]
				if !read && box.InViewAmount(0.1, -top, 0, -bottom, 0) {
					read, delay = true, nextDelay
					seen[id] = delay
					nextDelay = min(nextDelay+45*time.Millisecond, 135*time.Millisecond)
				}
				// 减少动态效果时仍记住已读章节，关闭偏好后不补播。
				if !c.Preferences().ReduceMotion {
					// TODO(mygo 1.0): style.Transform has no Fade: fade with s.Opacity(1 - fade) (Fade 0.72 * b2f(!read) was left out)
					// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
					box.AnimatePose(s.Transform{}, ui.Animation{Duration: 280 * time.Millisecond, Delay: delay})
				}
				box.Children(body)
			}
			chapter("cover", func() {
				a.recapCover(t, a.statsRecapTitleFor(a.statsRecap.period), d)
				a.recapMetrics(t, d)
			})
			chapter("rhythm", func() {
				a.recapPersona(t, d)
				a.recapTrend(t, d)
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(d.Sum.TopSongs)+len(d.Sum.TopArtists) > 0 {
				chapter("favorites", func() {
					a.recapTop(t, T("Most Played"), a.recapSongs(d.Sum, 5))
					// 时长榜首不一定是播放次数最多的歌，两种读数分别呈现。
					best := playStatsTop{}
					for _, track := range d.Sum.TopSongs {
						if track.Plays > best.Plays {
							best = track
						}
					}
					if best.Plays > 0 {
						ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Baseline)).Children(func() {
							// TODO(mygo 1.0): .TextColor(t.dim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(T("Most Played Song")).Style(s.FontSize(12), s.TextColor(t.dim))
							// TODO(mygo 1.0): .TextColor(t.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(Tf("%s · %s", best.Name, pluralPlays(best.Plays))).Style(s.FontSize(14), s.FontWeight(650), s.TextColor(t.ink))
						})
					}
					a.recapTop(t, T("Top Artists"), a.recapArtists(d.Sum, 5))
				})
			}
			chapter("memories", func() {
				if first := d.FirstTrack; first != nil {
					a.recapFirstTrack(t, first)
				}
				a.recapHours(t, d.Sum.Hourly)
				if night := d.LatestNight; night != nil {
					a.recapNight(t, night)
				}
			})
			chapter("share", func() { a.recapActions(t, d) })
		})
	})
}

// 封面是一张唱片内页：暖色渐变上压一张黑胶，总时长直接印在封面上。
func (a *app) recapCover(t statsRecapTheme, title string, d playStatsRecap) {
	padding := float32(30)
	if a.pageWidth() < 520 {
		padding = 20
	}
	// 唱片中心贴榜首歌曲的封面；没有封面时退回琥珀唱标。
	var cover *ui.Bitmap
	if len(d.Sum.TopSongs) > 0 && d.Sum.TopSongs[0].Cover != "" {
		cover = bitmap(a.art.get(sized(d.Sum.TopSongs[0].Cover, 240), false))
	}
	ui.Column().Style(s.Radius(22), s.Overflow(s.Clip), s.Padding(padding), s.Gap(6)).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Clip(r, 22, func() {
			p.FillGradient(r, ui.LinearGradient{Angle: 116, From: t.coverFrom, To: t.coverTo}, 0)

			size := min(r.H*1.5, r.W*0.5)
			if size <= 0 {
				return
			}
			cx, cy := r.X+r.W-size*0.34, r.Y+r.H*0.5
			drawRecord(p, circle(cx, cy, size/2), cover, 0)
			if cover == nil {
				label := size * 0.19
				p.Fill(circle(cx, cy, label), t.accent.Alpha(0.95), label)
			}
			p.Fill(circle(cx, cy, 3), t.recordCenter, 3)
		})
	}).Children(func() {
		// TODO(mygo 1.0): .TextColor(t.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(title).Style(s.FontSize(12), s.FontWeight(650), s.TextColor(t.accent), s.LetterSpacing(1.2))
		a.recapNumber(d.Sum.TotalMs, t.coverInk)
		// TODO(mygo 1.0): .TextColor(t.coverDim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(Tf("%d plays · %d songs · %d artists", d.Sum.Plays, d.Sum.Songs, d.Sum.Artists)).
			Style(s.FontSize(13), s.TextColor(t.coverDim))
	})
}

// 四枚紧挨着的小指标：值在前、标签在后，一行读完，不和封面抢版面。
func (a *app) recapMetrics(t statsRecapTheme, d playStatsRecap) {
	metrics := []statsHeroMetric{
		{T("Active Days"), pluralDays(d.Sum.ActiveDays)},
		{T("Longest Streak"), pluralDays(d.LongestStreak)},
		{T("New to You"), Tf("%d songs", d.FirstTime)},
		{T("Peak Hour"), Tf("%d:00", recapPeakHour(d.Sum.Hourly))},
	}
	ui.Row().Style(s.Gap(8)).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, metric := range metrics {
			// TODO(mygo 1.0): .Background(t.surface) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Key(i).Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Padding(12), s.Radius(12), s.Background(t.surface), s.Gap(2)).Children(func() {
				// TODO(mygo 1.0): .TextColor(t.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(metric.value).Style(s.FontSize(16), s.FontWeight(700), s.TextColor(t.ink), s.FontFeatures("tnum"), s.SingleLine(true))
				// TODO(mygo 1.0): .TextColor(t.dim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(metric.label).Style(s.FontSize(10.5), s.TextColor(t.dim), s.SingleLine(true))
			})
		}
	})
}

// 人格卡用琥珀底把这一年的定性结论和数字分开，读完数字正好读它。
func (a *app) recapPersona(t statsRecapTheme, d playStatsRecap) {
	title, desc := a.statsPersona(d)
	// TODO(mygo 1.0): .Background(t.accent.Alpha(0.1)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(t.accent.Alpha(0.22)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Padding(20), s.Radius(16), s.Gap(6), s.Background(t.accent.Alpha(0.1)), s.BorderWidth(1), s.BorderColor(t.accent.Alpha(0.22))).Children(func() {
		// TODO(mygo 1.0): .TextColor(t.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(title).Style(s.FontSize(18), s.FontWeight(750), s.TextColor(t.accent))
		// TODO(mygo 1.0): .TextColor(t.ink.Alpha(0.78)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(desc).Style(s.FontSize(12.5), s.TextColor(t.ink.Alpha(0.78)), s.LineHeight(1.55))
	})
}

// 段落标题用一小截琥珀横线打头，每段开头一眼可辨。
func (a *app) recapHeading(t statsRecapTheme, title string) {
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		// TODO(mygo 1.0): .Background(t.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Width(16), s.Height(2), s.Radius(1), s.Background(t.accent))
		// TODO(mygo 1.0): .TextColor(t.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(title).Style(s.FontSize(15), s.FontWeight(700), s.TextColor(t.ink), s.LetterSpacing(-0.1))
	})
}

// 趋势图沿用统计页的柱子，只换成这套深色和琥珀。
func (a *app) recapTrend(t statsRecapTheme, d playStatsRecap) {
	values, labels, at := statsChartData(d.Sum, a.statsRecap.period, time.Now())
	if len(values) == 0 {
		return
	}
	ui.Column().Style(s.Gap(12)).Children(func() {
		header := ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center))
		note := statsPlot(values, labels, 110, at, t.accent, t.accent.Alpha(0.55), t.hairline, t.dim)
		if note == "" {
			note = Tf("Peak: %s", statsBarDuration(maxInt64(values)))
		}
		header.Children(func() {
			a.recapHeading(t, T("Listening Trend"))
			ui.Spacer()
			// TODO(mygo 1.0): .TextColor(t.dim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(note).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(t.dim))
		})
	})
}

// 榜单：名次用琥珀小字，歌名和歌手占左侧，次数与时长靠右，行间一条细线。
func (a *app) recapTop(t statsRecapTheme, title string, items []statsRowItem) {
	if len(items) == 0 {
		return
	}
	ui.Column().Style(s.Gap(10)).Children(func() {
		a.recapHeading(t, title)
		for i, item := range items {
			if i > 0 {
				// TODO(mygo 1.0): .Background(t.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(s.Height(1), s.Background(t.hairline))
			}
			row := ui.Row().Key(title+strconv.Itoa(i)).Style(s.Height(46), s.Gap(12), s.Align(s.Center))
			statsRankHover(row, t.surface)
			row.Children(func() {
				// TODO(mygo 1.0): .TextColor(t.accent.Alpha(0.8)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(strconv.Itoa(i+1)).Style(s.Width(16), s.FontSize(12), s.FontWeight(700), s.TextColor(t.accent.Alpha(0.8)), s.FontFeatures("tnum"))
				if item.Cover != "" {
					a.cover(item.Cover, 80, 42, 8)
				} else {
					// TODO(mygo 1.0): .Background(t.surface) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(t.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(s.Width(42), s.Height(42), s.Radius(21), s.Align(s.Center), s.Justify(s.Center), s.Background(t.surface), s.BorderWidth(1), s.BorderColor(t.hairline)).Children(func() {
						// TODO(mygo 1.0): .TextColor(t.accent.Alpha(0.85)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(initialLetter(item.Name)).Style(s.FontSize(16), s.FontWeight(700), s.TextColor(t.accent.Alpha(0.85)))
					})
				}
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					// TODO(mygo 1.0): .TextColor(t.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(item.Name).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(t.ink), s.SingleLine(true))
					if item.Artist != "" {
						// TODO(mygo 1.0): .TextColor(t.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(item.Artist).Style(s.FontSize(11), s.TextColor(t.faint), s.SingleLine(true))
					}
				})
				if item.Plays > 0 {
					// TODO(mygo 1.0): .TextColor(t.dim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(pluralPlays(item.Plays)).Style(s.FontSize(11.5), s.TextColor(t.dim), s.SingleLine(true))
				}
				if item.Ms > 0 {
					// TODO(mygo 1.0): .TextColor(t.ink.Alpha(0.8)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(formatListenDuration(item.Ms)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.ink.Alpha(0.8)), s.FontFeatures("tnum"), s.SingleLine(true))
				}
			})
		}
	})
}

// 记忆卡：这一段时间里第一次听到的那首歌，字比榜单大一号。
func (a *app) recapFirstTrack(t statsRecapTheme, track *playStatsNight) {
	detail := track.At.Format("2006-01-02")
	if track.Artist != "" {
		detail = Tf("%s · %s", track.Artist, detail)
	}
	// TODO(mygo 1.0): .Background(t.surface) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(t.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Padding(18), s.Radius(16), s.Gap(5), s.Background(t.surface), s.BorderWidth(1), s.BorderColor(t.hairline)).Children(func() {
		// TODO(mygo 1.0): .TextColor(t.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("First Time")).Style(s.FontSize(10.5), s.FontWeight(650), s.TextColor(t.accent), s.LetterSpacing(1))
		ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			if track.Cover != "" {
				a.cover(track.Cover, 96, 54, 10)
			}
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				// TODO(mygo 1.0): .TextColor(t.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(track.Title).Style(s.FontSize(19), s.FontWeight(700), s.TextColor(t.ink), s.SingleLine(true))
				// TODO(mygo 1.0): .TextColor(t.dim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(detail).Style(s.FontSize(11.5), s.TextColor(t.dim), s.SingleLine(true))
			})
		})
	})
}

// 时段图：一根线一个整点，绕一圈读完一天，最久的那根实色琥珀。
func (a *app) recapHours(t statsRecapTheme, hours []int64) {
	if len(hours) != 24 {
		return
	}
	peak := recapPeakHour(hours)
	ui.Column().Style(s.Gap(12)).Children(func() {
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			a.recapHeading(t, T("Time of Day"))
			ui.Spacer()
			// TODO(mygo 1.0): .TextColor(t.dim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(Tf("Peak at %d:00", peak)).Style(s.FontSize(11), s.TextColor(t.dim))
		})
		a.recapClock(t, hours, peak)
		// TODO(mygo 1.0): .TextColor(t.dim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Each spoke is an hour, longer means more listening")).Style(s.FontSize(11), s.TextColor(t.dim))
	})
}

// 记忆卡：凌晨最晚的一次，时间单独放大，像夹在年鉴里的一枚时间戳。
func (a *app) recapNight(t statsRecapTheme, track *playStatsNight) {
	// TODO(mygo 1.0): .Background(t.surface) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(t.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Padding(18), s.Radius(16), s.Gap(8), s.Background(t.surface), s.BorderWidth(1), s.BorderColor(t.hairline)).Children(func() {
		// TODO(mygo 1.0): .TextColor(t.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Latest Night")).Style(s.FontSize(10.5), s.FontWeight(650), s.TextColor(t.accent), s.LetterSpacing(1))
		ui.Row().Style(s.Align(s.Center), s.Gap(14)).Children(func() {
			// TODO(mygo 1.0): .TextColor(t.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(track.At.Format("15:04")).Style(s.FontSize(30), s.FontWeight(750), s.TextColor(t.accent), s.FontFeatures("tnum"))
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				// TODO(mygo 1.0): .TextColor(t.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(track.Title).Style(s.FontSize(15), s.FontWeight(650), s.TextColor(t.ink), s.SingleLine(true))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if track.Artist != "" {
					// TODO(mygo 1.0): .TextColor(t.dim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(track.Artist).Style(s.FontSize(11.5), s.TextColor(t.dim), s.SingleLine(true))
				}
				// TODO(mygo 1.0): .TextColor(t.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(track.At.Format("2006-01-02")).Style(s.FontSize(11), s.TextColor(t.faint))
			})
			if track.Cover != "" {
				a.cover(track.Cover, 96, 48, 8)
			}
		})
	})
}

// 分享按钮放在故事结尾：读完这一年，再决定要不要带走。
func (a *app) recapActions(t statsRecapTheme, d playStatsRecap) {
	ui.Column().Style(s.Gap(10), s.Margin(2, 0, 0, 0)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.Gap(10)).Children(func() {
			if a.recapButton("recap-share", T("Save Share Card"), t, true) {
				a.saveStatsShareCard(a.statsRecap.period, d)
			}
			if a.recapButton("recap-copy-image", T("Copy Share Card"), t, false) {
				a.copyStatsShareCard(a.statsRecap.period, d)
			}
			if a.recapButton("recap-copy", T("Copy Share Text"), t, false) {
				if err := copyText(a.statsShareText(a.statsRecap.period, d)); err != nil {
					a.toast = T("Could not copy the share text")
				} else {
					a.toast = T("Share text copied")
				}
			}
		})
		// TODO(mygo 1.0): .TextColor(t.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("On this device only")).Style(s.FontSize(11), s.TextColor(t.faint))
	})
}

// 主按钮用强调色承载动作，次按钮只留细边；悬停色也随明暗主题变化。
func (a *app) recapButton(key, label string, t statsRecapTheme, primary bool) bool {
	b := ui.ButtonBase().Key(key).Label(label).Style(s.Height(40), s.Padding(0, 20, 0, 20), s.Radius(999), s.Align(s.Center))
	fill, fg := t.surface, t.ink
	if primary {
		fill, fg = t.accent, t.accentInk
	}
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() {
		fill = fill.Mix(t.hover, 0.14)
	}
	// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	b.Style(s.Background(fill)).TextColor(fg)
	if !primary {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		b.Style(s.BorderWidth(1), s.BorderColor(t.hairline))
	}
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(13.5), s.FontWeight(650), s.SingleLine(true))
	})
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	return b.Clicked()
}

// 空状态也留一张唱片，页面不至于是一块空板。
func (a *app) recapEmpty(t statsRecapTheme) {
	// TODO(mygo 1.0): .Background(t.surface) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(t.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Radius(20), s.Padding(36), s.Gap(8), s.Align(s.Center), s.Background(t.surface), s.BorderWidth(1), s.BorderColor(t.hairline)).Children(func() {
		ui.Box().Style(s.Width(64), s.Height(64)).Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			drawRecord(p, circle(cx, cy, r.W/2), nil, 0)
			label := r.W * 0.19
			p.Fill(circle(cx, cy, label), t.accent.Alpha(0.9), label)
			p.Fill(circle(cx, cy, 2), t.recordCenter, 2)
		})
		// TODO(mygo 1.0): .TextColor(t.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("No listening history yet")).Style(s.FontSize(16), s.FontWeight(700), s.TextColor(t.ink), s.Margin(6, 0, 0, 0))
		// TODO(mygo 1.0): .TextColor(t.dim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Play a few songs and they will show up here")).Style(s.FontSize(12.5), s.TextColor(t.dim))
	})
}

// 分享图不依赖窗口：同一个卡片在无头测试里也能生成。
// 分享图只渲染一次，保存和复制共用同一份像素。
func (a *app) statsShareCardPNG(period playStatsPeriod, d playStatsRecap) ([]byte, error) {
	topSong, topDetail := "", ""
	if len(d.Sum.TopSongs) > 0 {
		top := d.Sum.TopSongs[0]
		topSong = top.Name
		if top.Plays > 0 {
			topDetail = pluralPlays(top.Plays)
		}
	}
	topArtist := ""
	if len(d.Sum.TopArtists) > 0 {
		topArtist = d.Sum.TopArtists[0].Name
	}
	peak := recapPeakHour(d.Sum.Hourly)
	nightLabel, nightTitle := "", ""
	if d.LatestNight != nil {
		nightLabel = Tf("Latest %s", d.LatestNight.At.Format("15:04"))
		nightTitle = d.LatestNight.Title
	}
	card := sharecard.StatsCard{
		Title:       a.statsRecapTitleFor(period),
		Logo:        shareStatsLogo(),
		BrandMark:   T("Note"),
		TopLabel:    T("Most Played"),
		ArtistLabel: T("Top Artists"),
		Total:       formatListenDuration(d.Sum.TotalMs),
		Meta:        Tf("%d plays · %d songs", d.Sum.Plays, d.Sum.Songs),
		Metrics: [][2]string{
			{T("Active Days"), pluralDays(d.Sum.ActiveDays)},
			{T("Longest Streak"), pluralDays(d.LongestStreak)},
			{T("New to You"), Tf("%d songs", d.FirstTime)},
		},
		TopSong:       topSong,
		TopSongDetail: topDetail,
		TopArtist:     topArtist,
		PeakLabel:     T("Peak Hour"),
		PeakHour:      strconv.Itoa(peak) + ":00",
		NightLabel:    nightLabel,
		NightTitle:    nightTitle,
		Footer:        T("On this device only"),
	}
	return sharecard.RenderStats(card)
}

func (a *app) saveStatsShareCard(period playStatsPeriod, d playStatsRecap) {
	data, err := a.statsShareCardPNG(period, d)
	if err != nil {
		a.toast = T("Could not save the share card")
		return
	}
	directory, _ := mygo.App.Path(mygo.PathDownloads)
	path, err := saveCardAs(a, "mygo-music-recap-"+time.Now().Format("2006-01-02")+".png", directory)
	if err != nil || path == "" {
		return
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		a.toast = T("Could not save the share card")
		return
	}
	a.toast = T("Share card saved")
}

func (a *app) copyStatsShareCard(period playStatsPeriod, d playStatsRecap) {
	data, err := a.statsShareCardPNG(period, d)
	if err != nil {
		a.toast = T("Could not copy the share card")
		return
	}
	if err := copyImage(data); err != nil {
		a.toast = T("Could not copy the share card")
		return
	}
	a.toast = T("Share card copied")
}

// 人格文案由听歌高峰、连续天数、最爱歌手占比决定，数据不够时给中性结论。
func (a *app) statsPersona(d playStatsRecap) (string, string) {
	peak := recapPeakHour(d.Sum.Hourly)
	topShare := float64(0)
	if d.Sum.Plays > 0 && len(d.Sum.TopArtists) > 0 {
		topShare = float64(d.Sum.TopArtists[0].Plays) / float64(d.Sum.Plays)
	}
	switch {
	case peak >= 23 || peak < 5:
		return T("Night Owl"), T("Your music mostly plays late at night, when things get quiet.")
	case d.LongestStreak >= 7:
		return T("Streak Keeper"), T("You kept listening day after day without a break.")
	case topShare >= 0.4:
		return T("Loyal Listener"), T("One artist takes up most of your listening time.")
	default:
		return T("All-Rounder"), T("A bit of everything, at an even pace.")
	}
}

func (a *app) statsShareText(period playStatsPeriod, d playStatsRecap) string {
	song := ""
	if len(d.Sum.TopSongs) > 0 {
		song = d.Sum.TopSongs[0].Name
	}
	return Tf("%s · %s · %d plays · %s", a.statsRecapTitleFor(period), formatListenDuration(d.Sum.TotalMs), d.Sum.Plays, song)
}

func (a *app) statsRecapTitleFor(period playStatsPeriod) string {
	switch period {
	case playStatsToday:
		return T("Today's review")
	case playStatsWeek:
		return T("This week's review")
	case playStatsMonth:
		return T("This month's review")
	case playStatsYear:
		return Tf("%d Year in Review", time.Now().Year())
	default:
		return T("Listening review")
	}
}

// recapPeakHour 是听得最久的小时；全零时也给 0，图表和文案共用同一个答案。
func recapPeakHour(hours []int64) int {
	peak := 0
	for i, ms := range hours {
		if ms > hours[peak] {
			peak = i
		}
	}
	return peak
}

func splitDurationTokens(ms int64) []string {
	return strings.Fields(formatListenDuration(ms))
}

func (a *app) recapNumber(ms int64, ink s.Color) {
	rich := ui.RichText(func() {}).Style(s.FontSize(54), s.FontWeight(780), s.TextColor(ink), s.FontFeatures("tnum"), s.LineHeight(1.15))
	rich.Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, token := range splitDurationTokens(ms) {
			text := ui.Text(token + " ")
			if _, err := strconv.Atoi(token); err != nil {
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
				text.FontSize(22).FontWeight(550).TextColor(ink.Alpha(0.7))
			}
		}
	})
}

func (a *app) recapSongs(sum playStatsSum, limit int) []statsRowItem {
	items := make([]statsRowItem, 0, len(sum.TopSongs))
	for _, item := range sum.TopSongs {
		if len(items) == limit {
			break
		}
		items = append(items, statsRowItem{Name: item.Name, Artist: item.Artist, Cover: item.Cover, Plays: item.Plays, Ms: item.Ms})
	}
	return items
}

func (a *app) recapArtists(sum playStatsSum, limit int) []statsRowItem {
	items := make([]statsRowItem, 0, len(sum.TopArtists))
	for _, item := range sum.TopArtists {
		if len(items) == limit {
			break
		}
		items = append(items, statsRowItem{Name: item.Name, Cover: item.Cover, Plays: item.Plays, Ms: item.Ms})
	}
	return items
}

// 24 小时时钟：每根放射线是一个小时，长度按时长，绕一圈读。
func (a *app) recapClock(t statsRecapTheme, hours []int64, peak int) {
	maxValue := maxInt64(hours)
	box := ui.Box().Style(s.Width(s.Percent(100)), s.MaxWidth(254), s.AlignSelf(s.Center), s.Height(248))
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		outer := min(r.W, r.H) * 0.44
		inner := outer * 0.46
		// 内圈把 24 根线收进同一个圆，中心留白给眼睛。
		p.Border(circle(cx, cy, inner), t.clockRing, 1, inner)
		for i, ms := range hours {
			length := inner * 0.1
			if maxValue > 0 && ms > 0 {
				length = max((outer-inner)*float32(ms)/float32(maxValue), inner*0.1)
			}
			spoke := t.accent.Alpha(0.55)
			if i == peak && ms > 0 {
				spoke = t.accent
			}
			p.Transform(ui.Rotation(float32(i)*15).Around(cx, cy), func() {
				p.Fill(ui.Rect{X: cx - 2.5, Y: cy - outer, W: 5, H: outer - inner}, t.clockGroove, 2.5)
				p.Fill(ui.Rect{X: cx - 2.5, Y: cy - inner - length, W: 5, H: length}, spoke, 2.5)
			})
		}
	})
	// 四个整点刻度标在圆外，先知道方向再看长短。
	box.Children(func() {
		// TODO(mygo 1.0): .TextColor(t.dim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): transforms are attributes in 1.0 (s.TranslatePercent(x, y)), animated with ui.Animate(…)
		ui.Text("0").Style(s.Position(s.Absolute), s.Top(0), s.Left(s.Percent(50)), s.FontSize(10), s.TextColor(t.dim)).TranslatePercent(-50, 0)

		// TODO(mygo 1.0): .TextColor(t.dim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text("12").Style(s.Position(s.Absolute), s.Bottom(0), s.Left(s.Percent(50)), s.FontSize(10), s.TextColor(t.dim)).TranslatePercent(-50, 0)

		// TODO(mygo 1.0): .TextColor(t.dim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text("18").Style(s.Position(s.Absolute), s.Left(0), s.Top(s.Percent(50)), s.FontSize(10), s.TextColor(t.dim)).TranslatePercent(0, -50)

		// TODO(mygo 1.0): .TextColor(t.dim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text("6").Style(s.Position(s.Absolute), s.Right(0), s.Top(s.Percent(50)), s.FontSize(10), s.TextColor(t.dim)).TranslatePercent(0, -50)

	})
}

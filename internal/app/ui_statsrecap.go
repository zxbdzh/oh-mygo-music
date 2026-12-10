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
	bg, surface, ink, dim, faint, accent, accentInk, hairline                           ui.Color
	hover, coverFrom, coverTo, coverInk, coverDim, recordCenter, clockRing, clockGroove ui.Color
}

func recapTheme(dark bool) statsRecapTheme {
	if dark {
		ink := ui.Hex("#F6F1E8")
		return statsRecapTheme{
			bg:           ui.Hex("#100C09"),
			surface:      ui.RGBA(255, 244, 230, 0.06),
			ink:          ink,
			dim:          ink.Alpha(0.62),
			faint:        ink.Alpha(0.52),
			accent:       ui.Hex("#F2B457"),
			accentInk:    ui.Hex("#1B1206"),
			hairline:     ink.Alpha(0.1),
			hover:        ui.Hex("#FFFFFF"),
			coverFrom:    ui.Hex("#2A1E13"),
			coverTo:      ui.Hex("#15100C"),
			coverInk:     ink,
			coverDim:     ink.Alpha(0.62),
			recordCenter: ui.Hex("#120D09"),
			clockRing:    ink.Alpha(0.08),
			clockGroove:  ink.Alpha(0.06),
		}
	}

	// 纸面上的边框和文字都使用暖棕，既保留层次，也避免纯黑造成过硬的对比。
	ink := ui.Hex("#3A2A20")
	return statsRecapTheme{
		bg:           ui.Hex("#FBF7F1"),
		surface:      ui.RGBA(255, 253, 249, 0.72),
		ink:          ink,
		dim:          ink.Alpha(0.68),
		faint:        ink.Alpha(0.5),
		accent:       ui.Hex("#A85D12"),
		accentInk:    ui.Hex("#FFF9F0"),
		hairline:     ink.Alpha(0.14),
		hover:        ink,
		coverFrom:    ui.Hex("#F4D9B1"),
		coverTo:      ui.Hex("#E5B878"),
		coverInk:     ink,
		coverDim:     ink.Alpha(0.68),
		recordCenter: ui.Hex("#5A3518"),
		clockRing:    ink.Alpha(0.16),
		clockGroove:  ink.Alpha(0.1),
	}
}

// 故事按唱片内页的节奏铺开：封面、指标、人格、榜单、记忆、时段，最后才是分享。
func (a *app) statsRecapPage(c *ui.Context) {
	t := recapTheme(c.Theme().Dark)
	d := a.statsRecap.data
	top, bottom := a.insets(c)
	// 侧栏占掉一截，内容可能只剩四百多像素，窄时收紧外边距。
	inset := float32(28)
	if a.pageWidth(c) < 520 {
		inset = 18
	}
	ui.Scroll(c.Key(a.route)).TrackScroll(&a.pageScroll).Grow(1).Background(t.bg).
		Padding(top+20, inset, bottom+36, inset).Children(func() {
		ui.Column(c.Key("recap")).WidthPercent(100).MaxWidth(820).AlignSelf(ui.Center).Gap(26).Children(func() {
			if d.Sum.Plays == 0 {
				a.recapEmpty(c, t)
				return
			}

			// 让同屏初见的段落略微错开；一次滚动跨过多章时不排长队。
			nextDelay := time.Duration(0)
			chapter := func(id string, body func()) {
				box := ui.Column(c.Key(id)).Gap(26)
				seen := a.statsRecap.chapterDelay
				delay, read := seen[id]
				if !read && box.InViewAmount(0.1, -top, 0, -bottom, 0) {
					read, delay = true, nextDelay
					seen[id] = delay
					nextDelay = min(nextDelay+45*time.Millisecond, 135*time.Millisecond)
				}
				// 减少动态效果时仍记住已读章节，关闭偏好后不补播。
				if !c.Preferences().ReduceMotion {
					box.AnimatePose(ui.Pose{Fade: 0.72 * b2f(!read)}, ui.Animation{Duration: 280 * time.Millisecond, Delay: delay})
				}
				box.Children(body)
			}
			chapter("cover", func() {
				a.recapCover(c, t, a.statsRecapTitleFor(a.statsRecap.period), d)
				a.recapMetrics(c, t, d)
			})
			chapter("rhythm", func() {
				a.recapPersona(c, t, d)
				a.recapTrend(c, t, d)
			})
			if len(d.Sum.TopSongs)+len(d.Sum.TopArtists) > 0 {
				chapter("favorites", func() {
					a.recapTop(c, t, T("Most Played"), a.recapSongs(d.Sum, 5))
					// 时长榜首不一定是播放次数最多的歌，两种读数分别呈现。
					best := playStatsTop{}
					for _, track := range d.Sum.TopSongs {
						if track.Plays > best.Plays {
							best = track
						}
					}
					if best.Plays > 0 {
						ui.Row(c).Wrap().Gap(8).AlignItems(ui.Baseline).Children(func() {
							ui.Text(c, T("Most Played Song")).FontSize(12).TextColor(t.dim)
							ui.Text(c, Tf("%s · %s", best.Name, pluralPlays(best.Plays))).FontSize(14).FontWeight(650).TextColor(t.ink)
						})
					}
					a.recapTop(c, t, T("Top Artists"), a.recapArtists(d.Sum, 5))
				})
			}
			chapter("memories", func() {
				if first := d.FirstTrack; first != nil {
					a.recapFirstTrack(c, t, first)
				}
				a.recapHours(c, t, d.Sum.Hourly)
				if night := d.LatestNight; night != nil {
					a.recapNight(c, t, night)
				}
			})
			chapter("share", func() { a.recapActions(c, t, d) })
		})
	})
}

// 封面是一张唱片内页：暖色渐变上压一张黑胶，总时长直接印在封面上。
func (a *app) recapCover(c *ui.Context, t statsRecapTheme, title string, d playStatsRecap) {
	padding := float32(30)
	if a.pageWidth(c) < 520 {
		padding = 20
	}
	// 唱片中心贴榜首歌曲的封面；没有封面时退回琥珀唱标。
	var cover *ui.Bitmap
	if len(d.Sum.TopSongs) > 0 && d.Sum.TopSongs[0].Cover != "" {
		cover = bitmap(a.art.get(sized(d.Sum.TopSongs[0].Cover, 240), false))
	}
	ui.Column(c).Radius(22).Clip().Draw(func(p *ui.Painter, r ui.Rect) {
		p.Clip(r, 22, func() {
			p.FillGradient(r, ui.LinearGradient{Angle: 116, From: t.coverFrom, To: t.coverTo}, 0)
			// 唱片从右侧露出来，上下和右边都被封面裁掉，像压在封套里的黑胶。
			size := min(r.H*1.5, r.W*0.5)
			if size <= 0 {
				return
			}
			cx, cy := r.X+r.W-size*0.34, r.Y+r.H*0.5
			drawRecord(p, circle(cx, cy, size/2), cover, 0)
			if cover == nil {
				// 黑胶自带的红标不合这套配色，盖一枚琥珀唱标。
				label := size * 0.19
				p.Fill(circle(cx, cy, label), t.accent.Alpha(0.95), label)
			}
			p.Fill(circle(cx, cy, 3), t.recordCenter, 3)
		})
	}).Padding(padding).Gap(6).Children(func() {
		ui.Text(c, title).FontSize(12).FontWeight(650).TextColor(t.accent).LetterSpacing(1.2)
		a.recapNumber(c, d.Sum.TotalMs, t.coverInk)
		ui.Text(c, Tf("%d plays · %d songs · %d artists", d.Sum.Plays, d.Sum.Songs, d.Sum.Artists)).
			FontSize(13).TextColor(t.coverDim)
	})
}

// 四枚紧挨着的小指标：值在前、标签在后，一行读完，不和封面抢版面。
func (a *app) recapMetrics(c *ui.Context, t statsRecapTheme, d playStatsRecap) {
	metrics := []statsHeroMetric{
		{T("Active Days"), pluralDays(d.Sum.ActiveDays)},
		{T("Longest Streak"), pluralDays(d.LongestStreak)},
		{T("New to You"), Tf("%d songs", d.FirstTime)},
		{T("Peak Hour"), Tf("%d:00", recapPeakHour(d.Sum.Hourly))},
	}
	ui.Row(c).Gap(8).Children(func() {
		for i, metric := range metrics {
			ui.Column(c.Key(i)).Basis(0).Grow(1).MinWidth(0).Padding(12).Radius(12).
				Background(t.surface).Gap(2).Children(func() {
				ui.Text(c, metric.value).FontSize(16).FontWeight(700).TextColor(t.ink).
					FontFeatures("tnum").SingleLine()
				ui.Text(c, metric.label).FontSize(10.5).TextColor(t.dim).SingleLine()
			})
		}
	})
}

// 人格卡用琥珀底把这一年的定性结论和数字分开，读完数字正好读它。
func (a *app) recapPersona(c *ui.Context, t statsRecapTheme, d playStatsRecap) {
	title, desc := a.statsPersona(d)
	ui.Column(c).Padding(20).Radius(16).Gap(6).
		Background(t.accent.Alpha(0.1)).Border(1, t.accent.Alpha(0.22)).Children(func() {
		ui.Text(c, title).FontSize(18).FontWeight(750).TextColor(t.accent)
		ui.Text(c, desc).FontSize(12.5).TextColor(t.ink.Alpha(0.78)).LineHeight(1.55)
	})
}

// 段落标题用一小截琥珀横线打头，每段开头一眼可辨。
func (a *app) recapHeading(c *ui.Context, t statsRecapTheme, title string) {
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Box(c).Width(16).Height(2).Radius(1).Background(t.accent)
		ui.Text(c, title).FontSize(15).FontWeight(700).TextColor(t.ink).LetterSpacing(-0.1)
	})
}

// 趋势图沿用统计页的柱子，只换成这套深色和琥珀。
func (a *app) recapTrend(c *ui.Context, t statsRecapTheme, d playStatsRecap) {
	values, labels, at := statsChartData(d.Sum, a.statsRecap.period, time.Now())
	if len(values) == 0 {
		return
	}
	ui.Column(c).Gap(12).Children(func() {
		header := ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center)
		note := statsPlot(c, values, labels, 110, at, t.accent, t.accent.Alpha(0.55), t.hairline, t.dim)
		if note == "" {
			note = Tf("Peak: %s", statsBarDuration(maxInt64(values)))
		}
		header.Children(func() {
			a.recapHeading(c, t, T("Listening Trend"))
			ui.Spacer(c)
			ui.Text(c, note).FontSize(12).FontFeatures("tnum").TextColor(t.dim)
		})
	})
}

// 榜单：名次用琥珀小字，歌名和歌手占左侧，次数与时长靠右，行间一条细线。
func (a *app) recapTop(c *ui.Context, t statsRecapTheme, title string, items []statsRowItem) {
	if len(items) == 0 {
		return
	}
	ui.Column(c).Gap(10).Children(func() {
		a.recapHeading(c, t, title)
		for i, item := range items {
			if i > 0 {
				ui.Box(c).Height(1).Background(t.hairline)
			}
			row := ui.Row(c.Key(title + strconv.Itoa(i))).Height(46).Gap(12).AlignItems(ui.Center)
			statsRankHover(c, row, t.surface)
			row.Children(func() {
				ui.Text(c, strconv.Itoa(i+1)).Width(16).FontSize(12).FontWeight(700).
					TextColor(t.accent.Alpha(0.8)).FontFeatures("tnum")
				if item.Cover != "" {
					a.cover(c, item.Cover, 80, 42, 8)
				} else {
					ui.Box(c).Size(42, 42).Radius(21).Center().Background(t.surface).
						Border(1, t.hairline).Children(func() {
						ui.Text(c, initialLetter(item.Name)).FontSize(16).FontWeight(700).TextColor(t.accent.Alpha(0.85))
					})
				}
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, item.Name).FontSize(14).FontWeight(600).TextColor(t.ink).SingleLine()
					if item.Artist != "" {
						ui.Text(c, item.Artist).FontSize(11).TextColor(t.faint).SingleLine()
					}
				})
				if item.Plays > 0 {
					ui.Text(c, pluralPlays(item.Plays)).FontSize(11.5).TextColor(t.dim).SingleLine()
				}
				if item.Ms > 0 {
					ui.Text(c, formatListenDuration(item.Ms)).FontSize(12).FontWeight(600).
						TextColor(t.ink.Alpha(0.8)).FontFeatures("tnum").SingleLine()
				}
			})
		}
	})
}

// 记忆卡：这一段时间里第一次听到的那首歌，字比榜单大一号。
func (a *app) recapFirstTrack(c *ui.Context, t statsRecapTheme, track *playStatsNight) {
	detail := track.At.Format("2006-01-02")
	if track.Artist != "" {
		detail = Tf("%s · %s", track.Artist, detail)
	}
	ui.Column(c).Padding(18).Radius(16).Gap(5).Background(t.surface).Border(1, t.hairline).Children(func() {
		ui.Text(c, T("First Time")).FontSize(10.5).FontWeight(650).TextColor(t.accent).LetterSpacing(1)
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			if track.Cover != "" {
				a.cover(c, track.Cover, 96, 54, 10)
			}
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, track.Title).FontSize(19).FontWeight(700).TextColor(t.ink).SingleLine()
				ui.Text(c, detail).FontSize(11.5).TextColor(t.dim).SingleLine()
			})
		})
	})
}

// 时段图：一根线一个整点，绕一圈读完一天，最久的那根实色琥珀。
func (a *app) recapHours(c *ui.Context, t statsRecapTheme, hours []int64) {
	if len(hours) != 24 {
		return
	}
	peak := recapPeakHour(hours)
	ui.Column(c).Gap(12).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			a.recapHeading(c, t, T("Time of Day"))
			ui.Spacer(c)
			ui.Text(c, Tf("Peak at %d:00", peak)).FontSize(11).TextColor(t.dim)
		})
		a.recapClock(c, t, hours, peak)
		ui.Text(c, T("Each spoke is an hour, longer means more listening")).FontSize(11).TextColor(t.dim)
	})
}

// 记忆卡：凌晨最晚的一次，时间单独放大，像夹在年鉴里的一枚时间戳。
func (a *app) recapNight(c *ui.Context, t statsRecapTheme, track *playStatsNight) {
	ui.Column(c).Padding(18).Radius(16).Gap(8).Background(t.surface).Border(1, t.hairline).Children(func() {
		ui.Text(c, T("Latest Night")).FontSize(10.5).FontWeight(650).TextColor(t.accent).LetterSpacing(1)
		ui.Row(c).AlignItems(ui.Center).Gap(14).Children(func() {
			ui.Text(c, track.At.Format("15:04")).FontSize(30).FontWeight(750).
				TextColor(t.accent).FontFeatures("tnum")
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, track.Title).FontSize(15).FontWeight(650).TextColor(t.ink).SingleLine()
				if track.Artist != "" {
					ui.Text(c, track.Artist).FontSize(11.5).TextColor(t.dim).SingleLine()
				}
				ui.Text(c, track.At.Format("2006-01-02")).FontSize(11).TextColor(t.faint)
			})
			if track.Cover != "" {
				a.cover(c, track.Cover, 96, 48, 8)
			}
		})
	})
}

// 分享按钮放在故事结尾：读完这一年，再决定要不要带走。
func (a *app) recapActions(c *ui.Context, t statsRecapTheme, d playStatsRecap) {
	ui.Column(c).Gap(10).Margin(2, 0, 0, 0).Children(func() {
		ui.Row(c).Wrap().Gap(10).Children(func() {
			if a.recapButton(c, "recap-share", T("Save Share Card"), t, true) {
				a.saveStatsShareCard(a.statsRecap.period, d)
			}
			if a.recapButton(c, "recap-copy-image", T("Copy Share Card"), t, false) {
				a.copyStatsShareCard(a.statsRecap.period, d)
			}
			if a.recapButton(c, "recap-copy", T("Copy Share Text"), t, false) {
				if err := copyText(a.statsShareText(a.statsRecap.period, d)); err != nil {
					a.toast = T("Could not copy the share text")
				} else {
					a.toast = T("Share text copied")
				}
			}
		})
		ui.Text(c, T("On this device only")).FontSize(11).TextColor(t.faint)
	})
}

// 主按钮用强调色承载动作，次按钮只留细边；悬停色也随明暗主题变化。
func (a *app) recapButton(c *ui.Context, key, label string, t statsRecapTheme, primary bool) bool {
	b := ui.ButtonBase(c.Key(key)).Label(label).Height(40).PaddingX(20).Radius(999).AlignItems(ui.Center)
	fill, fg := t.surface, t.ink
	if primary {
		fill, fg = t.accent, t.accentInk
	}
	if b.Hovered() {
		fill = fill.Mix(t.hover, 0.14)
	}
	b.Background(fill).TextColor(fg)
	if !primary {
		b.Border(1, t.hairline)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(13.5).FontWeight(650).SingleLine()
	})
	return b.Clicked()
}

// 空状态也留一张唱片，页面不至于是一块空板。
func (a *app) recapEmpty(c *ui.Context, t statsRecapTheme) {
	ui.Column(c).Radius(20).Padding(36).Gap(8).AlignItems(ui.Center).
		Background(t.surface).Border(1, t.hairline).Children(func() {
		ui.Box(c).Size(64, 64).Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			drawRecord(p, circle(cx, cy, r.W/2), nil, 0)
			label := r.W * 0.19
			p.Fill(circle(cx, cy, label), t.accent.Alpha(0.9), label)
			p.Fill(circle(cx, cy, 2), t.recordCenter, 2)
		})
		ui.Text(c, T("No listening history yet")).FontSize(16).FontWeight(700).
			TextColor(t.ink).Margin(6, 0, 0, 0)
		ui.Text(c, T("Play a few songs and they will show up here")).FontSize(12.5).TextColor(t.dim)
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

func (a *app) recapNumber(c *ui.Context, ms int64, ink ui.Color) {
	rich := ui.RichText(c).FontSize(54).FontWeight(780).TextColor(ink).FontFeatures("tnum").LineHeight(1.15)
	rich.Children(func() {
		for _, token := range splitDurationTokens(ms) {
			text := ui.Text(c, token+" ")
			if _, err := strconv.Atoi(token); err != nil {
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
func (a *app) recapClock(c *ui.Context, t statsRecapTheme, hours []int64, peak int) {
	maxValue := maxInt64(hours)
	box := ui.Box(c).WidthPercent(100).MaxWidth(254).AlignSelf(ui.Center).Height(248)
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		outer := min(r.W, r.H) * 0.44
		inner := outer * 0.46
		// 内圈把 24 根线收进同一个圆，中心留白给眼睛。
		p.Stroke(circle(cx, cy, inner), t.clockRing, inner, 1)
		for i, ms := range hours {
			length := inner * 0.1
			if maxValue > 0 && ms > 0 {
				length = max((outer-inner)*float32(ms)/float32(maxValue), inner*0.1)
			}
			spoke := t.accent.Alpha(0.55)
			if i == peak && ms > 0 {
				spoke = t.accent
			}
			p.Transform(ui.Rotation(float32(i)*15), cx, cy, func() {
				p.Fill(ui.Rect{X: cx - 2.5, Y: cy - outer, W: 5, H: outer - inner}, t.clockGroove, 2.5)
				p.Fill(ui.Rect{X: cx - 2.5, Y: cy - inner - length, W: 5, H: length}, spoke, 2.5)
			})
		}
	})
	// 四个整点刻度标在圆外，先知道方向再看长短。
	box.Children(func() {
		ui.Text(c, "0").Absolute().Top(0).LeftPercent(50).TranslatePercent(-50, 0).
			FontSize(10).TextColor(t.dim)
		ui.Text(c, "12").Absolute().Bottom(0).LeftPercent(50).TranslatePercent(-50, 0).
			FontSize(10).TextColor(t.dim)
		ui.Text(c, "18").Absolute().Left(0).TopPercent(50).TranslatePercent(0, -50).
			FontSize(10).TextColor(t.dim)
		ui.Text(c, "6").Absolute().Right(0).TopPercent(50).TranslatePercent(0, -50).
			FontSize(10).TextColor(t.dim)
	})
}

package app

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/sharecard"
)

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

// 首屏先给出这一期能直接回听的歌，再展开趋势、榜单和分享。
func (a *app) statsRecapPage() {
	c := ui.Current()
	t := a.pal
	d := a.statsRecap.data
	top, bottom := a.insets()
	// 侧栏占掉一截，内容可能只剩四百多像素，窄时收紧外边距。
	inset := float32(28)
	if a.pageWidth() < 520 {
		inset = 18
	}
	ui.ScrollView().Key(a.route).TrackScroll(a.pageScroll).Style(s.Grow(1), s.Background(t.bg), s.Padding(top+20, inset, bottom+36, inset)).Children(func() {
		ui.Column().Key("recap").Style(s.Width(s.Percent(100)), s.MaxWidth(980), s.AlignSelf(s.Center), s.Gap(26)).Children(func() {
			if d.Sum.Plays == 0 {
				a.recapEmpty(t)
				return
			}

			// 让同屏初见的段落略微错开；一次滚动跨过多章时不排长队。
			var nextDelay time.Duration
			var lastFrame time.Time
			chapter := func(id string, body func()) {
				box := ui.Column().Key(id).Style(s.Gap(26))
				seen := a.statsRecap.chapterDelay
				if _, read := seen[id]; !read {
					visible := box.InView(ui.InViewOptions{Amount: 0.1})
					fade := ui.NewAnimated(0, ui.Snappy)
					box.Style(ui.LiveOpacity(fade.Get))
					ui.Watch(visible.Get, func(in, _ bool) {
						if _, read := seen[id]; !in || read {
							return
						}
						if now := c.Now(); now != lastFrame {
							lastFrame, nextDelay = now, 0
						}
						// 减少动态效果时 MyGo 立即完成动画，仍记住已读章节。
						seen[id] = nextDelay
						fade.Animate(1, ui.Animation{Duration: 280 * time.Millisecond, Delay: nextDelay})
						nextDelay = min(nextDelay+45*time.Millisecond, 135*time.Millisecond)
					})
				}
				box.Children(body)
			}
			chapter("cover", func() {
				a.recapCover(t, a.statsRecapTitleFor(a.statsRecap.period), d.Sum)
				a.recapHighlights(t, d)
				a.recapMetrics(t, d)
			})
			chapter("rhythm", func() {
				a.recapPersona(t, d)
				a.recapTrend(t, d)
			})
			if len(d.Sum.TopSongs)+len(d.Sum.TopArtists) > 0 {
				chapter("favorites", func() {
					a.recapTop(t, T("Most Played"), d.Sum.TopSongs)
					a.recapTop(t, T("Top Artists"), d.Sum.TopArtists)
				})
			}
			chapter("hours", func() { a.recapHours(t, d.Sum.Hourly) })
			chapter("share", func() { a.recapActions(t, d) })
		})
	})
}

// 封面、次数和播放目标都取次数榜首；不能用时长榜第一首的封面代替。
func (a *app) recapCover(t palette, title string, sum playStatsSum) {
	best := sum.mostPlayed
	width := min(a.pageWidth(), 980)
	padding, gap := float32(24), float32(26)
	if width < 620 {
		padding, gap = 16, 14
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
		pageTitle(title).Style(s.TextColor(t.text), s.Shrink(1), s.SingleLine(true)).TooltipTruncated()
		ui.Spacer()
		capsuleButton(iconListeningStats, T("Listening Stats"), t.subtle, t.text).Key("stats").OnClick(a.back)
	})
	ui.Row().Style(s.Radius(16), s.Background(t.accent.Alpha(0.07)), s.Padding(padding), s.Gap(gap), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(7)).Children(func() {
			if best.Plays > 0 {
				ui.Text(Tf("%s · %s", T("Most Played Song"), pluralPlays(best.Plays))).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.accent))
				pageTitle(best.Name).Style(s.FontSize(min(34, width*0.045)), s.TextColor(t.text), s.SingleLine(true)).TooltipTruncated()
				if best.Artist != "" {
					ui.Text(best.Artist).Style(s.FontSize(14), s.TextColor(t.muted), s.SingleLine(true)).TooltipTruncated()
				}
			}
			ui.Text(Tf("%s · %s", formatListenDuration(sum.TotalMs), Tf("%d plays · %d songs · %d artists", sum.Plays, sum.Songs, sum.Artists))).Style(s.FontSize(12), s.TextColor(t.muted))
			if lib := a.libOf(best.Source); canPlayStatsSong(lib, best) {
				capsuleButton(iconPlay, T("Play again"), t.text, t.bg).Key("recap-replay").Label(Tf("Play %s", best.Name)).
					Style(s.MarginTop(8), s.AlignSelf(s.Start)).OnClick(func() { a.openStatsItem(lib, music.SearchTracks, best) })
			}
		})
		if width >= 410 && best.Plays > 0 {
			size := min(236, width*0.29)
			a.cover(best.Cover, 480, size, 10).Style(s.NoShrink(true))
		}
	})
}

// 四枚紧挨着的小指标：值在前、标签在后，一行读完，不和封面抢版面。
func (a *app) recapMetrics(t palette, d playStatsRecap) {
	metrics := []statsHeroMetric{
		{T("Active Days"), pluralDays(d.Sum.ActiveDays)},
		{T("Longest Streak"), pluralDays(d.LongestStreak)},
		{T("New to You"), Tf("%d songs", d.FirstTime)},
		{T("Peak Hour"), Tf("%d:00", recapPeakHour(d.Sum.Hourly))},
	}
	ui.Row().Style(s.Gap(8)).Children(func() {
		for i, metric := range metrics {
			ui.Column().Key(i).Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Padding(12), s.Radius(12), s.Background(t.subtle), s.Gap(2)).Children(func() {
				ui.Text(metric.value).Style(s.FontSize(16), s.FontWeight(700), s.TextColor(t.text), s.FontFeatures("tnum"), s.SingleLine(true))
				ui.Text(metric.label).Style(s.FontSize(10.5), s.TextColor(t.muted), s.SingleLine(true))
			})
		}
	})
}

func (a *app) recapPersona(t palette, d playStatsRecap) {
	title, desc := a.statsPersona(d)
	ui.Column().Style(s.Padding(20), s.Radius(16), s.Gap(6), s.Background(t.accent.Alpha(0.1)), s.BorderWidth(1), s.BorderColor(t.accent.Alpha(0.22))).Children(func() {
		ui.Text(title).Style(s.FontSize(18), s.FontWeight(750), s.TextColor(t.accent))
		ui.Text(desc).Style(s.FontSize(12.5), s.TextColor(t.text.Alpha(0.78)), s.LineHeight(1.55))
	})
}

func (a *app) recapHeading(t palette, title string) {
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Box().Style(s.Width(16), s.Height(2), s.Radius(1), s.Background(t.accent))
		ui.Text(title).Style(s.FontSize(15), s.FontWeight(700), s.TextColor(t.text), s.LetterSpacing(-0.1))
	})
}

func (a *app) recapTrend(t palette, d playStatsRecap) {
	values, labels, at := statsChartData(d.Sum, a.statsRecap.period, time.Now())
	if len(values) == 0 {
		return
	}
	ui.Column().Style(s.Gap(12)).Children(func() {
		header := ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center))
		note := statsPlot(values, labels, 110, at, t.accent, t.accent.Alpha(0.55), t.hairline, t.muted)
		label := func() string {
			if value := note(); value != "" {
				return value
			}
			return Tf("Peak: %s", statsBarDuration(maxInt64(values)))
		}
		header.Children(func() {
			a.recapHeading(t, T("Listening Trend"))
			ui.Spacer()
			ui.Text(label).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(t.muted))
		})
	})
}

func (a *app) recapTop(t palette, title string, items []playStatsTop) {
	if len(items) == 0 {
		return
	}
	ui.Column().Style(s.Gap(10)).Children(func() {
		a.recapHeading(t, title)
		for i, item := range items[:min(5, len(items))] {
			if i > 0 {
				ui.Box().Style(s.Height(1), s.Background(t.hairline))
			}
			row := ui.Row().Key(title+strconv.Itoa(i)).Style(s.Height(46), s.Gap(12), s.Align(s.Center))
			statsRankHover(row, t.subtle)
			row.Children(func() {
				ui.Text(strconv.Itoa(i+1)).Style(s.Width(16), s.FontSize(12), s.FontWeight(700), s.TextColor(t.accent.Alpha(0.8)), s.FontFeatures("tnum"))
				if item.Cover != "" {
					a.cover(item.Cover, 80, 42, 8)
				} else {
					ui.Box().Style(s.Width(42), s.Height(42), s.Radius(21), s.Align(s.Center), s.Justify(s.Center), s.Background(t.subtle), s.BorderWidth(1), s.BorderColor(t.hairline)).Children(func() {
						ui.Text(initialLetter(item.Name)).Style(s.FontSize(16), s.FontWeight(700), s.TextColor(t.accent.Alpha(0.85)))
					})
				}
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(item.Name).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(t.text), s.SingleLine(true))
					if item.Artist != "" {
						ui.Text(item.Artist).Style(s.FontSize(11), s.TextColor(t.faint), s.SingleLine(true))
					}
				})
				if item.Plays > 0 {
					ui.Text(pluralPlays(item.Plays)).Style(s.FontSize(11.5), s.TextColor(t.muted), s.SingleLine(true))
				}
				if item.Ms > 0 {
					ui.Text(formatListenDuration(item.Ms)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.text.Alpha(0.8)), s.FontFeatures("tnum"), s.SingleLine(true))
				}
			})
		}
	})
}

// 旧记录可能只有标题。照常展示，但不按名称猜测播放版本或专辑。
func (a *app) recapHighlights(t palette, d playStatsRecap) {
	if d.FirstTrack == nil && d.LatestNight == nil && len(d.Sum.TopAlbums) == 0 {
		return
	}
	wide := a.pageWidth() >= 690
	list := ui.Column().Style(s.Gap(12))
	if wide {
		list.Style(s.Direction(s.Horizontal))
	}
	list.Children(func() {
		highlight := func(label, detail string, kind music.SearchKind, item playStatsTop) {
			row := ui.Row().Key(label).Style(s.Gap(10), s.Align(s.Center), s.MinWidth(0), s.Padding(4), s.Radius(8))
			if wide {
				row.Style(s.Grow(1), s.Basis(0))
			}
			lib := a.libOf(item.Source)
			if kind == music.SearchTracks && canPlayStatsSong(lib, item) || kind == music.SearchAlbums && item.ID != "" && lib.can("album") {
				statsRankHover(row, t.subtle)
				row.Focusable().Role(ui.RoleButton).Label(Tf("%s · %s", label, item.Name)).OnClick(func() { a.openStatsItem(lib, kind, item) })
			}
			row.Children(func() {
				a.cover(item.Cover, 96, 46, 6).Style(s.NoShrink(true))
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(label).Style(s.FontSize(11), s.TextColor(t.accent), s.SingleLine(true))
					ui.Text(item.Name).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(t.text), s.SingleLine(true)).TooltipTruncated()
					ui.Text(detail).Style(s.FontSize(11.5), s.TextColor(t.muted), s.SingleLine(true)).TooltipTruncated()
				})
			})
		}
		song := func(label string, ev *playStatsEvent, layout string) {
			if ev == nil {
				return
			}
			item := playStatsTop{ID: ev.TrackID, Source: ev.Source, Name: ev.Title, Artist: strings.Join(ev.Artists, " / "), Cover: statsCoverURL(ev.Cover)}
			detail := ev.At.Local().Format(layout)
			if item.Artist != "" {
				detail = Tf("%s · %s", detail, item.Artist)
			}
			highlight(label, detail, music.SearchTracks, item)
		}
		song(T("First Time"), d.FirstTrack, "2006-01-02")
		song(T("Latest Night"), d.LatestNight, "2006-01-02 15:04")
		if len(d.Sum.TopAlbums) > 0 {
			album := d.Sum.TopAlbums[0]
			highlight(T("Top Albums"), formatListenDuration(album.Ms), music.SearchAlbums, album)
		}
	})
}

// 时段图里每根线代表一个整点，高峰时段单独着色。
func (a *app) recapHours(t palette, hours []int64) {
	if len(hours) != 24 {
		return
	}
	peak := recapPeakHour(hours)
	ui.Column().Style(s.Gap(12)).Children(func() {
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			a.recapHeading(t, T("Time of Day"))
			ui.Spacer()
			ui.Text(Tf("Peak at %d:00", peak)).Style(s.FontSize(11), s.TextColor(t.muted))
		})
		a.recapClock(t, hours, peak)
		ui.Text(T("Each spoke is an hour, longer means more listening")).Style(s.FontSize(11), s.TextColor(t.muted))
	})
}

// 分享按钮放在故事结尾：读完这一年，再决定要不要带走。
func (a *app) recapActions(t palette, d playStatsRecap) {
	ui.Column().Style(s.Gap(10), s.Margin(2, 0, 0, 0)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.Gap(10)).Children(func() {
			a.recapDoneButton("recap-share", T("Save Share Card"), t, true).OnClick(func() {
				if a.saveStatsShareCard(a.statsRecap.period, d) {
					a.markDone("recap-share")
				}
			})
			a.recapDoneButton("recap-copy-image", T("Copy Share Card"), t, false).OnClick(func() {
				if a.copyStatsShareCard(a.statsRecap.period, d) {
					a.markDone("recap-copy-image")
				}
			})
			a.recapDoneButton("recap-copy", T("Copy Share Text"), t, false).OnClick(func() {
				if err := copyText(a.statsShareText(a.statsRecap.period, d)); err != nil {
					a.say(T("Could not copy the share text"))
				} else {
					a.markDone("recap-copy")
				}
			})
		})
		ui.Text(T("On this device only")).Style(s.FontSize(11), s.TextColor(t.faint))
	})
}

// 主按钮用强调色承载动作，次按钮只留细边；悬停色也随明暗主题变化。
func (a *app) recapButton(key, label string, t palette, primary bool) ui.Element {
	b := pressGlass(ui.ButtonBase(), 999).Key(key).Label(label).Style(s.Height(40), s.Padding(0, 20, 0, 20), s.Radius(999), s.Align(s.Center))
	fill, fg := t.subtle, t.text
	if primary {
		fill, fg = t.accent, t.onAccent
	}
	b.Style(s.Background(fill), s.TextColor(fg), s.Hover(s.Background(pillHoverColor(fill))))
	if !primary {
		b.Style(s.BorderWidth(1), s.BorderColor(t.hairline))
	}
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(13.5), s.FontWeight(650), s.SingleLine(true))
	})
	return b
}

// 空状态也留一张唱片，页面不至于是一块空板。
func (a *app) recapEmpty(t palette) {
	ui.Column().Style(s.Radius(20), s.Padding(36), s.Gap(8), s.Align(s.Center), s.Background(t.subtle), s.BorderWidth(1), s.BorderColor(t.hairline)).Children(func() {
		ui.Box().Style(s.Width(64), s.Height(64)).Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			drawRecord(p, circle(cx, cy, r.W/2), nil, 0)
			label := r.W * 0.19
			p.Fill(circle(cx, cy, label), t.accent.Alpha(0.9), label)
			p.Fill(circle(cx, cy, 2), t.bg, 2)
		})
		ui.Text(T("No listening history yet")).Style(s.FontSize(16), s.FontWeight(700), s.TextColor(t.text), s.Margin(6, 0, 0, 0))
		ui.Text(T("Play a few songs and they will show up here")).Style(s.FontSize(12.5), s.TextColor(t.muted))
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
		nightLabel = Tf("Latest %s", d.LatestNight.At.Local().Format("15:04"))
		nightTitle = d.LatestNight.Title
	}
	card := sharecard.StatsCard{
		Title:       a.statsRecapTitleFor(period),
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

// saveStatsShareCard 把分享图存到用户选的位置，成功返回 true，由触发它的按钮显示对勾。
func (a *app) saveStatsShareCard(period playStatsPeriod, d playStatsRecap) bool {
	data, err := a.statsShareCardPNG(period, d)
	if err != nil {
		a.say(T("Could not save the share card"))
		return false
	}
	directory, _ := mygo.App.Path(mygo.PathDownloads)
	path, err := saveCardAs(a, "mygo-music-recap-"+time.Now().Format("2006-01-02")+".png", directory)
	if err != nil || path == "" {
		return false
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		a.say(T("Could not save the share card"))
		return false
	}
	return true
}

// copyStatsShareCard 把分享图复制到剪贴板，成功返回 true，由触发它的按钮显示对勾。
func (a *app) copyStatsShareCard(period playStatsPeriod, d playStatsRecap) bool {
	data, err := a.statsShareCardPNG(period, d)
	if err != nil {
		a.say(T("Could not copy the share card"))
		return false
	}
	if err := copyImage(data); err != nil {
		a.say(T("Could not copy the share card"))
		return false
	}
	return true
}

// recapDoneButton 是成功后在原地短暂显示对勾的 recapButton。
func (a *app) recapDoneButton(key, label string, t palette, primary bool) ui.Element {
	return a.recapButton(key, "", t, primary).Label(label).Children(func() {
		a.doneFace(key, label, s.FontSize(13.5), s.FontWeight(650))
	})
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

// 24 小时时钟：每根放射线是一个小时，长度按时长，绕一圈读。
func (a *app) recapClock(t palette, hours []int64, peak int) {
	maxValue := maxInt64(hours)
	box := ui.Box().Style(s.Width(s.Percent(100)), s.MaxWidth(254), s.AlignSelf(s.Center), s.Height(248))
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		outer := min(r.W, r.H) * 0.44
		inner := outer * 0.46
		// 内圈把 24 根线收进同一个圆，中心留白给眼睛。
		p.Border(circle(cx, cy, inner), t.hairline, 1, inner)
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
				p.Fill(ui.Rect{X: cx - 2.5, Y: cy - outer, W: 5, H: outer - inner}, t.hover, 2.5)
				p.Fill(ui.Rect{X: cx - 2.5, Y: cy - inner - length, W: 5, H: length}, spoke, 2.5)
			})
		}
	})
	// 四个整点刻度标在圆外，先知道方向再看长短。
	box.Children(func() {
		ui.Text("0").Style(s.Position(s.Absolute), s.Top(0), s.Left(s.Percent(50)), s.FontSize(10), s.TextColor(t.muted)).Style(s.TranslatePercent(-50, 0))

		ui.Text("12").Style(s.Position(s.Absolute), s.Bottom(0), s.Left(s.Percent(50)), s.FontSize(10), s.TextColor(t.muted)).Style(s.TranslatePercent(-50, 0))

		ui.Text("18").Style(s.Position(s.Absolute), s.Left(0), s.Top(s.Percent(50)), s.FontSize(10), s.TextColor(t.muted)).Style(s.TranslatePercent(0, -50))
		ui.Text("6").Style(s.Position(s.Absolute), s.Right(0), s.Top(s.Percent(50)), s.FontSize(10), s.TextColor(t.muted)).Style(s.TranslatePercent(0, -50))

	})
}

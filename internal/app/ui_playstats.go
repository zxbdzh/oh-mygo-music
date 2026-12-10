package app

import (
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
)

// playStatsPageState 是统计页的缓存：进页面读一次记录，切周期只重算，
// 不每帧读文件。
type playStatsPageState struct {
	loaded bool
	period playStatsPeriod
	events []playStatsEvent
}

func (a *app) playStatsPage(c *ui.Context) {
	if !a.statsPage.loaded {
		events, _ := readPlayStats()
		a.statsPage.events = events
		a.statsPage.loaded = true
	}
	now := time.Now()
	from, to := playStatsRange(a.statsPage.period, now)
	events := filterPlayStats(a.statsPage.events, from, to)
	sum := summarizePlayStats(events)

	top, bottom := a.insets(c)
	ui.Scroll(c.Key(a.route)).TrackScroll(&a.pageScroll).Grow(1).
		Padding(top+pageGap, pagePad, bottom+32, pagePad).ScrollbarInsets(top, 0, bottom, 0).Children(func() {
		a.startMark(c)
		defer a.endMark(c)

		a.heading(c, T("Listening Stats"), T("On this device only"))

		ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Margin(0, 0, 20, 0).Children(func() {
			segmented(c.Key("stats-period"), (*int)(&a.statsPage.period),
				T("Today"), T("This week"), T("This month"), T("This year"), T("All"))
			ui.Spacer(c)
			ui.Button(c.Key("stats-export"), T("Export")).OnClick(a.exportPlayStats)
		})

		if sum.Plays == 0 {
			a.empty(c, T("No listening history yet"))
			return
		}

		a.statsHero(c, sum)
		a.statsChart(c, sum, now)

		if len(sum.TopSongs) > 0 {
			a.section(c, T("Most Played"))
			for i, song := range sum.TopSongs {
				if i == 10 {
					break
				}
				a.statsTopRow(c, "song", i, song.Name, song.Plays, song.Ms)
			}
		}

		if len(sum.TopArtists) > 0 {
			a.section(c, T("Top Artists"))
			for i, artist := range sum.TopArtists {
				if i == 6 {
					break
				}
				a.statsTopRow(c, "artist", i, artist.Name, artist.Plays, artist.Ms)
			}
		}

		// 今天周期的趋势就是按小时，时段再画一遍只会重复。
		if a.statsPage.period != playStatsToday {
			a.section(c, T("Time of Day"))
			a.statsHours(c, sum)
		}

		if len(sum.Sources) > 0 {
			a.section(c, T("By Platform"))
			for _, source := range sum.Sources {
				a.statsSourceRow(c, source, sum.TotalMs)
			}
		}
	})
}

func (a *app) statsHero(c *ui.Context, sum playStatsSum) {
	ink := ui.Hex("#F7F9FF")
	maxDay := int64(0)
	for _, day := range sum.Daily {
		if day.Ms > maxDay {
			maxDay = day.Ms
		}
	}
	avg := int64(0)
	if sum.ActiveDays > 0 {
		avg = sum.TotalMs / int64(sum.ActiveDays)
	}
	ui.Column(c.Key("stats-hero")).Radius(18).Padding(20).Gap(6).Background(a.reportBlue()).Children(func() {
		ui.Text(c, T("Total listening")).FontSize(13).TextColor(ink.Alpha(0.8))
		ui.Text(c, formatListenDuration(sum.TotalMs)).FontSize(38).FontWeight(750).TextColor(ink).FontFeatures("tnum")
		ui.Text(c, Tf("%d plays · %d songs", sum.Plays, sum.Songs)).FontSize(13).TextColor(ink.Alpha(0.85))
		ui.Row(c).Wrap().Gap(26).Margin(12, 0, 0, 0).Children(func() {
			for i, pair := range [][2]string{
				{T("Active Days"), pluralDays(sum.ActiveDays)},
				{T("Daily Average"), formatListenDuration(avg)},
				{T("Longest Day"), formatListenDuration(maxDay)},
			} {
				ui.Column(c.Key(i)).Gap(2).Children(func() {
					ui.Text(c, pair[0]).FontSize(11).TextColor(ink.Alpha(0.75))
					ui.Text(c, pair[1]).FontSize(14).FontWeight(650).TextColor(ink)
				})
			}
		})
	})
}

// statsChart 按周期选一种时间轴：今天按小时，本周按天，本月按天，今年按月，
// 全部按月。高亮当前这一段。
func (a *app) statsChart(c *ui.Context, sum playStatsSum, now time.Time) {
	values, labels, at := statsChartData(sum, a.statsPage.period, now)
	a.section(c, T("Listening Trend"))
	a.statsBars(c, values, 96)
	if len(labels) > 0 && len(values) == len(labels) {
		ui.Row(c).Gap(10).AlignItems(ui.Baseline).Children(func() {
			ui.Text(c, labels[0]).FontSize(11).TextColor(a.pal.muted)
			ui.Spacer(c)
			// 高亮落在首尾时不再重复标一次。
			if at > 0 && at < len(labels)-1 {
				ui.Text(c, labels[at]).FontSize(11).TextColor(a.pal.muted)
			}
			ui.Spacer(c)
			ui.Text(c, labels[len(labels)-1]).FontSize(11).TextColor(a.pal.muted)
		})
	}
}

func statsChartData(sum playStatsSum, period playStatsPeriod, now time.Time) ([]int64, []string, int) {
	switch period {
	case playStatsToday:
		values := make([]int64, 24)
		copy(values, sum.Hourly)
		labels := make([]string, 24)
		for i := range labels {
			labels[i] = strconv.Itoa(i) + ":00"
		}
		return values, labels, now.Hour()
	case playStatsWeek:
		start := now.AddDate(0, 0, -((int(now.Weekday()) + 6) % 7))
		values := make([]int64, 7)
		labels := []string{T("Mon"), T("Tue"), T("Wed"), T("Thu"), T("Fri"), T("Sat"), T("Sun")}
		for i := range values {
			day := start.AddDate(0, 0, i).Format("2006-01-02")
			values[i] = dayMs(sum.Daily, day)
		}
		return values, labels, int(now.Weekday()+6) % 7
	case playStatsMonth:
		first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		last := first.AddDate(0, 1, -1)
		values := make([]int64, last.Day())
		labels := make([]string, last.Day())
		for i := range values {
			labels[i] = strconv.Itoa(i + 1)
			values[i] = dayMs(sum.Daily, first.AddDate(0, 0, i).Format("2006-01-02"))
		}
		return values, labels, now.Day() - 1
	case playStatsYear:
		values := make([]int64, 12)
		labels := make([]string, 12)
		for i := range values {
			labels[i] = strconv.Itoa(i + 1)
			values[i] = monthMs(sum.Daily, now.Year(), i+1)
		}
		return values, labels, int(now.Month()) - 1
	default:
		// 全部：按月汇总，最多保留最近 24 个月，避免柱子挤成一片。
		type month struct {
			key string
			ms  int64
		}
		months := map[string]int64{}
		for _, day := range sum.Daily {
			months[day.Date[:7]] += day.Ms
		}
		keys := make([]string, 0, len(months))
		for key := range months {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		if len(keys) > 24 {
			keys = keys[len(keys)-24:]
		}
		values := make([]int64, len(keys))
		for i, key := range keys {
			values[i] = months[key]
		}
		return values, keys, len(keys) - 1
	}
}

func dayMs(days []playStatsDay, day string) int64 {
	for _, d := range days {
		if d.Date == day {
			return d.Ms
		}
	}
	return 0
}

func monthMs(days []playStatsDay, year, month int) int64 {
	prefix := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.Local).Format("2006-01")
	var ms int64
	for _, d := range days {
		if len(d.Date) >= 7 && d.Date[:7] == prefix {
			ms += d.Ms
		}
	}
	return ms
}

// statsBars 是只读的柱状图：柱高按时长比较，悬停不改变读数，避免统计页
// 引入第二套交互状态。
func (a *app) statsBars(c *ui.Context, values []int64, height float32) {
	p := a.pal
	var maxV int64
	for _, v := range values {
		if v > maxV {
			maxV = v
		}
	}
	ui.Row(c).Height(height).AlignItems(ui.End).Gap(3).Margin(0, 0, 6, 0).Children(func() {
		for i, v := range values {
			h := float32(0)
			if maxV > 0 && v > 0 {
				h = height * float32(v) / float32(maxV)
				if h < 4 {
					h = 4
				}
			}
			ui.Column(c.Key(i)).Basis(0).Grow(1).MinWidth(0).Justify(ui.End).AlignItems(ui.Center).Children(func() {
				fill := p.accent.Alpha(0.42)
				if v == maxV {
					fill = p.accent
				}
				if h == 0 {
					// 没听的小时也留一条底线，时间轴不会只剩孤零零一根柱。
					ui.Box(c).WidthPercent(72).MaxWidth(30).Height(2).Radius(1).Background(p.hairline)
					return
				}
				ui.Box(c).WidthPercent(72).MaxWidth(30).Height(h).Radius(3, 3, 0, 0).Background(fill)
			})
		}
	})
}

func (a *app) statsTopRow(c *ui.Context, kind string, index int, name string, plays int, ms int64) {
	p := a.pal
	ui.Row(c.Key(kind + strconv.Itoa(index))).Height(34).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, strconv.Itoa(index+1)).Width(22).FontSize(12).FontWeight(650).TextColor(p.muted)
		ui.Text(c, name).Grow(1).Shrink(1).MinWidth(0).SingleLine().FontSize(13.5)
		ui.Text(c, pluralPlays(plays)).FontSize(12).TextColor(p.muted).SingleLine()
		ui.Text(c, formatListenDuration(ms)).FontSize(12).TextColor(p.muted).SingleLine()
	})
}

func (a *app) statsHours(c *ui.Context, sum playStatsSum) {
	peak := 0
	for i, ms := range sum.Hourly {
		if ms > sum.Hourly[peak] {
			peak = i
		}
	}
	ui.Row(c).Wrap().Gap(10).AlignItems(ui.Baseline).Margin(0, 0, 6, 0).Children(func() {
		ui.Text(c, Tf("Peak at %d:00", peak)).FontSize(12).TextColor(a.pal.muted)
	})
	a.statsBars(c, sum.Hourly, 64)
}

func (a *app) statsSourceRow(c *ui.Context, source playStatsTop, total int64) {
	p := a.pal
	frac := float32(0)
	if total > 0 {
		frac = float32(source.Ms) / float32(total)
	}
	name := a.downloadSourceName(source.Name)
	ui.Column(c.Key(source.Name)).Gap(4).Margin(0, 0, 12, 0).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, name).Grow(1).Shrink(1).MinWidth(0).SingleLine().FontSize(13)
			ui.Text(c, Tf("%d%% · %s", int(frac*100+0.5), formatListenDuration(source.Ms))).FontSize(12).TextColor(p.muted)
		})
		ui.Box(c).Height(5).Radius(3).Background(p.hover).Children(func() {
			ui.Box(c).WidthPercent(frac * 100).Height(5).Radius(3).Background(p.accent)
		})
	})
}

func pluralPlays(n int) string {
	if n == 1 {
		return Tf("%d play", n)
	}
	return Tf("%d plays", n)
}

func pluralDays(n int) string {
	if n == 1 {
		return Tf("%d day", n)
	}
	return Tf("%d days", n)
}

// formatListenDuration 把毫秒写成“12 小时 40 分”，不足一分钟单独说。
func formatListenDuration(ms int64) string {
	if ms < 60_000 {
		return T("Less than a minute")
	}
	minutes := ms / 60_000
	hours := minutes / 60
	rest := minutes % 60
	switch {
	case hours == 0:
		return Tf("%d min", rest)
	case rest == 0:
		return Tf("%d hr", hours)
	default:
		return Tf("%d hr %d min", hours, rest)
	}
}

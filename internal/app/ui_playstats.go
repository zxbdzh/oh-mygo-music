package app

import (
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// playStatsPageState 保留本机明细与平台的按来源/周期缓存，切换来源不重置播放器。
type playStatsPageState struct {
	loaded         bool
	period         playStatsPeriod // 本机周期，保留现有状态与测试契约。
	platformPeriod playStatsPeriod
	events         []playStatsEvent
	remote         map[string]map[string]remoteStatsEntry
	selectedTab    string
	lastRequest    uint64
}

type remoteStatsEntry struct {
	data    *music.Statistics
	err     string
	loading bool
	at      time.Time
	request uint64
}

func (s *playStatsPageState) selected() string {
	if s.selectedTab != "" {
		return s.selectedTab
	}
	return local.ID
}

func (a *app) statisticsLibraries() []*library {
	var libs []*library
	for _, lib := range a.libs {
		if lib == nil || !lib.can("statistics") {
			continue
		}
		for _, item := range lib.src.Info().Navigation {
			if item.Builtin == "" && item.Page == "listen" {
				libs = append(libs, lib)
				break
			}
		}
	}
	return libs
}

func (a *app) loadRemoteStatistics(lib *library, period string, retry bool) {
	if lib == nil || !lib.can("statistics") {
		return
	}
	// 先确认来源真的实现了统计接口，避免把缓存停在 loading 上。
	src, ok := lib.src.(music.StatisticsSource)
	if !ok {
		return
	}
	if a.statsPage.remote == nil {
		a.statsPage.remote = make(map[string]map[string]remoteStatsEntry)
	}
	byPeriod := a.statsPage.remote[lib.id]
	if byPeriod == nil {
		byPeriod = make(map[string]remoteStatsEntry)
		a.statsPage.remote[lib.id] = byPeriod
	}
	entry := byPeriod[period]
	if entry.loading || !retry && entry.data != nil && time.Since(entry.at) < 5*time.Minute {
		return
	}
	entry.loading, entry.err = true, ""
	a.statsPage.lastRequest++
	request := a.statsPage.lastRequest
	entry.request = request
	byPeriod[period] = entry
	go func() {
		stats, err := src.Statistics(period)
		a.post(func() {
			if a.libOf(lib.id) != lib {
				return
			}
			current := a.statsPage.remote[lib.id][period]
			// 同来源同周期的重试替换旧请求，不同来源/周期仍分别保留结果。
			if current.request != request {
				return
			}
			current.loading = false
			if err != nil {
				current.err = a.problem(lib, err, T("Couldn’t load listening stats"), "Statistics")
			} else {
				current.data, current.at, current.err = stats, time.Now(), ""
				a.sourceResult(lib, "Statistics", nil)
			}
			a.statsPage.remote[lib.id][period] = current
			if a.route.page == pagePlayStats && a.statsPage.selected() == lib.id {
				a.redraw()
			}
		})
	}()
}

func (a *app) setStatisticsTab(id string) {
	if a.statsPage.selectedTab == id {
		return
	}
	a.statsPage.selectedTab = id
	a.settings.StatisticsTab = id
	a.settings.save()
	if id != local.ID {
		if lib := a.libOf(id); lib != nil {
			a.loadRemoteStatistics(lib, statisticsPeriodName(a.statsPage.platformPeriod), false)
		}
	}
	a.redraw()
}

func statisticsPeriodName(period playStatsPeriod) string {
	switch period {
	case playStatsToday:
		return "today"
	case playStatsWeek:
		return "week"
	case playStatsMonth:
		return "month"
	case playStatsYear:
		return "year"
	default:
		return "all"
	}
}

func statisticsPeriod(value string) (playStatsPeriod, bool) {
	switch value {
	case "today":
		return playStatsToday, true
	case "week":
		return playStatsWeek, true
	case "month":
		return playStatsMonth, true
	case "year":
		return playStatsYear, true
	default:
		return 0, false
	}
}

func (a *app) playStatsPage(c *ui.Context) {
	if !a.statsPage.loaded {
		events, _ := readPlayStats()
		a.statsPage.events = events
		a.statsPage.loaded = true
		if a.statsPage.selectedTab == "" {
			a.statsPage.selectedTab = a.settings.StatisticsTab
		}
	}
	libraries := a.statisticsLibraries()
	selected := a.statsPage.selected()
	valid := selected == local.ID
	for _, lib := range libraries {
		if lib.id == selected {
			valid = true
			break
		}
	}
	if !valid {
		a.statsPage.selectedTab = local.ID
		a.settings.StatisticsTab = local.ID
		a.settings.save()
		selected = local.ID
	}

	now := time.Now()
	localSelected := selected == local.ID
	localPeriod := a.statsPage.period
	from, to := playStatsRange(localPeriod, now)
	events := filterPlayStats(a.statsPage.events, from, to)
	sum := summarizePlayStats(events)
	var active *library
	for _, lib := range libraries {
		if lib.id == selected {
			active = lib
			break
		}
	}
	periodName := statisticsPeriodName(a.statsPage.platformPeriod)
	remote := remoteStatsEntry{}
	if active != nil {
		byPeriod := a.statsPage.remote[active.id]
		remote = byPeriod[periodName]
		if !remote.loading && remote.err == "" && (remote.data == nil || time.Since(remote.at) >= 5*time.Minute) {
			a.loadRemoteStatistics(active, periodName, false)
			remote.loading = true
		}
	}

	top, bottom := a.insets(c)
	ui.Scroll(c.Key(a.route)).TrackScroll(&a.pageScroll).Grow(1).
		Padding(top+pageGap, pagePad, bottom+32, pagePad).ScrollbarInsets(top, 0, bottom, 0).Children(func() {
		a.startMark(c)
		defer a.endMark(c)

		a.heading(c, T("Listening Stats"), T("Platform stats and local listening history"))
		ui.Row(c).Wrap().Gap(4).AlignItems(ui.Center).Margin(0, 0, 16, 0).Children(func() {
			for _, lib := range libraries {
				selectedTab := selected == lib.id
				label := lib.name()
				button := ui.ButtonBase(c.Key("stats-tab-" + lib.id)).Height(32).PaddingX(10).Radius(6).Label(label)
				if selectedTab {
					button.Background(a.pal.press).TextColor(a.pal.text)
				} else {
					button.TextColor(a.pal.muted)
				}
				button.Children(func() {
					ui.Text(c, label).FontSize(13).FontWeight(500)
				})
				if button.Clicked() {
					a.setStatisticsTab(lib.id)
				}
			}
			localLabel := T("Local Stats")
			localActive := selected == local.ID
			localButton := ui.ButtonBase(c.Key("stats-tab-local")).Height(32).PaddingX(10).Radius(6).Label(localLabel)
			if localActive {
				localButton.Background(a.pal.press).TextColor(a.pal.text)
			} else {
				localButton.TextColor(a.pal.muted)
			}
			localButton.Children(func() {
				ui.Text(c, localLabel).FontSize(13).FontWeight(500)
			})
			if localButton.Clicked() {
				a.setStatisticsTab(local.ID)
			}
		})

		if localSelected {
			a.localStatisticsContent(c, sum, now, localPeriod)
			return
		}
		if active == nil {
			return
		}
		if remote.loading {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(12, 0).Children(func() {
				ui.Spinner(c).FontSize(16).TextColor(a.pal.accent).Label(T("Loading listening stats"))
			})
			return
		}
		if remote.err != "" {
			ui.Column(c.Key("stats-error")).Gap(10).Padding(12, 0).Children(func() {
				ui.Text(c, remote.err).FontSize(13).TextColor(a.pal.muted)
				ui.Button(c.Key("stats-retry"), T("Retry")).OnClick(func() {
					a.loadRemoteStatistics(active, periodName, true)
				})
			})
			return
		}
		if remote.data == nil {
			return
		}
		a.remoteStatisticsContent(c, active, remote.data)
	})
}

func (a *app) localStatisticsContent(c *ui.Context, sum playStatsSum, now time.Time, period playStatsPeriod) {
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
	a.statsChart(c, sum, now, period)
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
	if period != playStatsToday && len(sum.Hourly) == 24 {
		a.section(c, T("Time of Day"))
		a.statsHours(c, sum)
	}
	if len(sum.Sources) > 0 {
		a.section(c, T("By Platform"))
		for _, source := range sum.Sources {
			a.statsSourceRow(c, source, sum.TotalMs)
		}
	}
}

func (a *app) remoteStatisticsContent(c *ui.Context, lib *library, data *music.Statistics) {
	available := make([]string, 0, len(data.Periods))
	for _, period := range []string{"today", "week", "month", "year"} {
		if slices.Contains(data.Periods, period) {
			available = append(available, period)
		}
	}
	// 响应的周期列表才是有效范围；插件不支持的周期不出按钮。
	if !slices.Contains(data.Periods, statisticsPeriodName(a.statsPage.platformPeriod)) {
		selected := playStatsWeek
		if slices.Contains(data.Periods, "today") {
			selected = playStatsToday
		}
		for _, period := range available {
			if p, ok := statisticsPeriod(period); ok {
				selected = p
				break
			}
		}
		a.statsPage.platformPeriod = selected
		a.loadRemoteStatistics(lib, statisticsPeriodName(selected), false)
		return
	}
	ui.Row(c).Wrap().Gap(4).AlignItems(ui.Center).Margin(0, 0, 18, 0).Children(func() {
		labels := map[string]string{"today": T("Today"), "week": T("This week"), "month": T("This month"), "year": T("This year")}
		for _, period := range available {
			current, _ := statisticsPeriod(period)
			label := labels[period]
			button := ui.ButtonBase(c.Key("stats-period-" + period)).Height(30).PaddingX(9).Radius(6).Label(label)
			if current == a.statsPage.platformPeriod {
				button.Background(a.pal.press).TextColor(a.pal.text)
			} else {
				button.TextColor(a.pal.muted)
			}
			button.Children(func() {
				ui.Text(c, label).FontSize(12.5)
			})
			if button.Clicked() {
				a.statsPage.platformPeriod = current
				a.loadRemoteStatistics(lib, period, false)
				return
			}
		}
		ui.Spacer(c)
		ui.Text(c, Tf("Data from %s", lib.name())).FontSize(11).TextColor(a.pal.muted)
	})
	if data.TotalMs != nil || data.DailyAverageMs != nil || data.Plays != nil || data.Songs != nil || data.Artists != nil {
		a.remoteStatsHero(c, data)
	}
	if len(data.Daily) > 0 {
		a.section(c, T("Listening Trend"))
		values, labels := make([]int64, len(data.Daily)), make([]string, len(data.Daily))
		for i, day := range data.Daily {
			values[i], labels[i] = day.Ms, day.Date
		}
		a.statsBars(c, values, 96)
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			if len(labels) > 0 {
				ui.Text(c, labels[0]).FontSize(11).TextColor(a.pal.muted)
			}
			ui.Spacer(c)
			if len(labels) > 1 {
				ui.Text(c, labels[len(labels)-1]).FontSize(11).TextColor(a.pal.muted)
			}
		})
	}
	if len(data.TopSongs) > 0 {
		a.section(c, T("Most Played"))
		for i, item := range data.TopSongs {
			if i == 10 {
				break
			}
			a.remoteStatsRow(c, "song", i, item)
		}
	}
	if len(data.TopArtists) > 0 {
		a.section(c, T("Top Artists"))
		for i, item := range data.TopArtists {
			if i == 6 {
				break
			}
			a.remoteStatsRow(c, "artist", i, item)
		}
	}
	if len(data.Hourly) == 24 {
		a.section(c, T("Time of Day"))
		a.statsBars(c, data.Hourly, 64)
	}
	if data.TotalMs == nil && data.DailyAverageMs == nil && data.Plays == nil && data.Songs == nil && data.Artists == nil && len(data.Daily) == 0 && len(data.TopSongs) == 0 && len(data.TopArtists) == 0 && len(data.Hourly) == 0 {
		a.empty(c, T("No records yet"))
	}
}

func (a *app) remoteStatsHero(c *ui.Context, data *music.Statistics) {
	ink := ui.Hex("#F7F9FF")
	ui.Column(c.Key("remote-stats-hero")).Radius(12).Padding(18).Gap(6).Background(a.reportBlue()).Margin(0, 0, 18, 0).Children(func() {
		if data.TotalMs != nil {
			ui.Text(c, T("Total listening")).FontSize(12).TextColor(ink.Alpha(.8))
			ui.Text(c, formatListenDuration(*data.TotalMs)).FontSize(32).FontWeight(700).TextColor(ink).FontFeatures("tnum")
		}
		if data.DailyAverageMs != nil {
			ui.Text(c, T("Weekly daily average")).FontSize(12).TextColor(ink.Alpha(.8))
			ui.Text(c, formatListenDuration(*data.DailyAverageMs)).FontSize(24).FontWeight(650).TextColor(ink).FontFeatures("tnum")
		}
		ui.Row(c).Wrap().Gap(20).Margin(8, 0, 0, 0).Children(func() {
			if data.Plays != nil {
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, T("Plays")).FontSize(11).TextColor(ink.Alpha(.75))
					ui.Text(c, strconv.FormatInt(*data.Plays, 10)).FontSize(14).FontWeight(650).TextColor(ink)
				})
			}
			if data.Songs != nil {
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, T("Songs")).FontSize(11).TextColor(ink.Alpha(.75))
					ui.Text(c, strconv.FormatInt(*data.Songs, 10)).FontSize(14).FontWeight(650).TextColor(ink)
				})
			}
			if data.Artists != nil {
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, T("Artists")).FontSize(11).TextColor(ink.Alpha(.75))
					ui.Text(c, strconv.FormatInt(*data.Artists, 10)).FontSize(14).FontWeight(650).TextColor(ink)
				})
			}
			if data.ActiveDays != nil {
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, T("Active Days")).FontSize(11).TextColor(ink.Alpha(.75))
					ui.Text(c, pluralDays(int(*data.ActiveDays))).FontSize(14).FontWeight(650).TextColor(ink)
				})
			}
		})
	})
}

func (a *app) remoteStatsRow(c *ui.Context, kind string, index int, item music.StatisticsItem) {
	p := a.pal
	ui.Row(c.Key("remote-" + kind + strconv.Itoa(index))).Height(34).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, strconv.Itoa(index+1)).Width(22).FontSize(12).FontWeight(650).TextColor(p.muted)
		name := item.Name
		if item.Artist != "" {
			name += " · " + item.Artist
		}
		ui.Text(c, name).Grow(1).Shrink(1).MinWidth(0).SingleLine().FontSize(13.5)
		if item.Plays != nil {
			ui.Text(c, pluralPlays(int(*item.Plays))).FontSize(12).TextColor(p.muted).SingleLine()
		}
		if item.Ms != nil {
			ui.Text(c, formatListenDuration(*item.Ms)).FontSize(12).TextColor(p.muted).SingleLine()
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
func (a *app) statsChart(c *ui.Context, sum playStatsSum, now time.Time, period playStatsPeriod) {
	values, labels, at := statsChartData(sum, period, now)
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

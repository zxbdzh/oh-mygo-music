package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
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
	// 榜单排序只属于当前页面，不跨重启保存。
	sortByPlays bool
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
	sum := summarizePlayStats(filterPlayStats(a.statsPage.events, from, to))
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

		ui.Column(c.Key("stats-page")).MaxWidth(920).Gap(22).Children(func() {
			a.statsPageHeader(c, libraries, selected, localSelected)

			if localSelected {
				a.localStatisticsContent(c, sum, now, localPeriod)
				return
			}
			if active == nil {
				return
			}
			if remote.loading {
				a.statsLoadingPanel(c)
				return
			}
			if remote.err != "" {
				a.statsErrorPanel(c, remote.err, func() {
					a.loadRemoteStatistics(active, periodName, true)
				})
				return
			}
			if remote.data == nil {
				return
			}
			a.remoteStatisticsContent(c, active, remote.data)
		})
	})
}

func (a *app) statsPageHeader(c *ui.Context, libraries []*library, selected string, localSelected bool) {
	p := a.pal
	ui.Row(c).AlignItems(ui.End).Children(func() {
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			ui.Text(c, T("Listening Stats")).FontSize(30).FontWeight(700).LetterSpacing(-0.6)
			ui.Text(c, T("Platform stats and local listening history")).FontSize(12).FontWeight(600).TextColor(p.muted).LetterSpacing(0.2)
		})
		if localSelected {
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c.Key("stats-recap"), T("Open Review")).Clicked() {
					a.openStatsRecap(a.statsPage.period)
				}
				if ui.Button(c.Key("stats-share"), T("Save Share Card")).Clicked() {
					a.shareLocalStatistics()
				}
				ui.Button(c.Key("stats-export"), T("Export")).OnClick(a.exportPlayStats)
			})
		}
	})
	a.statsTabs(c, libraries, selected)
}

// Tab 用一条分段轨道，选中项浮在底色上，和页面其他分段控件同一套语言。
func (a *app) statsTabs(c *ui.Context, libraries []*library, selected string) {
	p := a.pal
	ui.Row(c).Children(func() {
		track := ui.Row(c.Key("stats-tabs")).Padding(3).Radius(10).Background(p.hover).Gap(2)
		track.Children(func() {
			add := func(id, label string) {
				active := selected == id
				b := ui.ButtonBase(c.Key("stats-tab-" + id)).Height(30).PaddingX(14).Radius(8).Label(label)
				if active {
					if p.dark {
						b.Background(p.press)
					} else {
						b.Background(p.bg)
						b.Border(1, p.hairline)
					}
				}
				color := p.muted
				if active {
					color = p.text
				}
				b.Children(func() {
					ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(color)
				})
				if b.Clicked() {
					a.setStatisticsTab(id)
				}
			}
			for _, lib := range libraries {
				add(lib.id, lib.name())
			}
			add(local.ID, T("Local Stats"))
		})
	})
}

// 统计页直接出图：用当前周期和已加载的记录，不必先进回顾页。
func (a *app) shareLocalStatistics() {
	from, to := playStatsRange(a.statsPage.period, time.Now())
	a.saveStatsShareCard(a.statsPage.period, buildStatsRecap(a.statsPage.events, from, to))
}

func (a *app) localStatisticsContent(c *ui.Context, sum playStatsSum, now time.Time, period playStatsPeriod) {
	ui.Row(c).Children(func() {
		segmented(c.Key("stats-period"), (*int)(&a.statsPage.period),
			T("Today"), T("This week"), T("This month"), T("This year"), T("All"))
	})
	if sum.Plays == 0 {
		a.statsEmptyPanel(c)
		return
	}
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
	a.statsHeroCard(c, "local-hero", T("Total listening"), &sum.TotalMs, nil,
		Tf("%d plays · %d songs", sum.Plays, sum.Songs),
		[]statsHeroMetric{
			{T("Active Days"), pluralDays(sum.ActiveDays)},
			{T("Daily Average"), formatListenDuration(avg)},
			{T("Longest Day"), formatListenDuration(maxDay)},
		})
	a.statsChartCard(c, sum, period, now)
	if period == playStatsYear {
		a.statsCalendarCard(c, sum.Daily, now.Year())
	}
	songs := make([]statsRowItem, 0, len(sum.TopSongs))
	for _, item := range sum.TopSongs {
		songs = append(songs, statsRowItem{Name: item.Name, Cover: item.Cover, Plays: item.Plays, Ms: item.Ms})
	}
	a.statsSongsCard(c, "local-songs", songs)
	artists := make([]statsRowItem, 0, len(sum.TopArtists))
	for _, item := range sum.TopArtists {
		artists = append(artists, statsRowItem{Name: item.Name, Plays: item.Plays, Ms: item.Ms})
	}
	a.statsArtistsCard(c, "local-artists", artists)
	if period != playStatsToday {
		a.statsHoursCard(c, sum.Hourly)
	}
	sources := make([]statsSourceItem, 0, len(sum.Sources))
	for _, item := range sum.Sources {
		sources = append(sources, statsSourceItem{Name: a.downloadSourceName(item.Name), Ms: item.Ms})
	}
	a.statsSourcesCard(c, sources, sum.TotalMs)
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
	labels := map[string]string{"today": T("Today"), "week": T("This week"), "month": T("This month"), "year": T("This year")}
	index := 0
	for i, period := range available {
		if period == statisticsPeriodName(a.statsPage.platformPeriod) {
			index = i
		}
	}
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		names := make([]string, len(available))
		for i, period := range available {
			names[i] = labels[period]
		}
		if segmented(c.Key("platform-period"), &index, names...) {
			next, _ := statisticsPeriod(available[index])
			a.statsPage.platformPeriod = next
			a.loadRemoteStatistics(lib, available[index], false)
		}
		ui.Spacer(c)
		ui.Text(c, Tf("Data from %s", lib.name())).FontSize(11).TextColor(a.pal.muted)
	})
	if data.TotalMs != nil || data.DailyAverageMs != nil || data.Plays != nil || data.Songs != nil || data.Artists != nil || data.ActiveDays != nil {
		metrics := make([]statsHeroMetric, 0, 4)
		if data.Plays != nil {
			metrics = append(metrics, statsHeroMetric{T("Plays"), strconv.FormatInt(*data.Plays, 10)})
		}
		if data.Songs != nil {
			metrics = append(metrics, statsHeroMetric{T("Songs"), strconv.FormatInt(*data.Songs, 10)})
		}
		if data.Artists != nil {
			metrics = append(metrics, statsHeroMetric{T("Artists"), strconv.FormatInt(*data.Artists, 10)})
		}
		if data.ActiveDays != nil {
			metrics = append(metrics, statsHeroMetric{T("Active Days"), pluralDays(int(*data.ActiveDays))})
		}
		a.statsHeroCard(c, "remote-hero", T("Total listening"), data.TotalMs, data.DailyAverageMs, "", metrics)
	}
	if len(data.Daily) > 0 {
		values, labels := make([]int64, len(data.Daily)), make([]string, len(data.Daily))
		for i, day := range data.Daily {
			values[i], labels[i] = day.Ms, day.Date
		}
		a.statsCard(c, "remote-chart", func() {
			a.statsCardTitle(c, T("Listening Trend"), formatListenDuration(maxInt64(values)))
			a.statsBars(c, values, 118)
			a.statsAxis(c, labels, -1)
		})
	}
	songs := make([]statsRowItem, 0, len(data.TopSongs))
	for _, item := range data.TopSongs {
		row := statsRowItem{Name: item.Name, Artist: item.Artist, Cover: item.Cover}
		if item.Plays != nil {
			row.Plays = int(*item.Plays)
		}
		if item.Ms != nil {
			row.Ms = *item.Ms
		}
		songs = append(songs, row)
	}
	a.statsSongsCard(c, "remote-songs", songs)
	artists := make([]statsRowItem, 0, len(data.TopArtists))
	for _, item := range data.TopArtists {
		row := statsRowItem{Name: item.Name, Artist: item.Artist}
		if item.Plays != nil {
			row.Plays = int(*item.Plays)
		}
		if item.Ms != nil {
			row.Ms = *item.Ms
		}
		artists = append(artists, row)
	}
	a.statsArtistsCard(c, "remote-artists", artists)
	if len(data.Hourly) == 24 {
		a.statsHoursCard(c, data.Hourly)
	}
	if data.TotalMs == nil && data.DailyAverageMs == nil && data.Plays == nil && data.Songs == nil && data.Artists == nil &&
		len(data.Daily) == 0 && len(data.TopSongs) == 0 && len(data.TopArtists) == 0 && len(data.Hourly) == 0 {
		a.statsEmptyPanel(c)
	}
}

type statsHeroMetric struct{ label, value string }

type statsRowItem struct {
	Name, Artist, Cover string
	Plays               int
	Ms                  int64
}

type statsSourceItem struct {
	Name string
	Ms   int64
}

// 卡片是页面唯一的容器样式：圆角、细边框、与底色差一档的表面。
func (a *app) statsCard(c *ui.Context, key string, body func()) {
	ui.Column(c.Key(key)).Radius(16).Padding(20).Gap(14).
		Border(1, a.pal.hairline).Background(a.pal.sidebar.Mix(a.pal.bg, 0.55)).Children(body)
}

func (a *app) statsCardTitle(c *ui.Context, title, note string) {
	a.statsCardTitleExtra(c, title, note, nil)
}

func (a *app) statsCardTitleExtra(c *ui.Context, title, note string, extra func()) {
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, title).FontSize(15).FontWeight(700).LetterSpacing(-0.2)
		ui.Spacer(c)
		if extra != nil {
			extra()
		}
		if note != "" {
			ui.Text(c, note).FontSize(11).TextColor(a.pal.muted)
		}
	})
}

// 榜单可按时长或次数排；缺失次数的平台数据排到最后。
func (a *app) statsSortChips(c *ui.Context) {
	for i, label := range []string{T("By time"), T("By plays")} {
		active := (i == 1) == a.statsPage.sortByPlays
		b := ui.ButtonBase(c.Key("stats-sort-" + strconv.Itoa(i))).Height(24).PaddingX(8).Radius(6).Label(label)
		if active {
			b.Background(a.pal.press)
		}
		color := a.pal.muted
		if active {
			color = a.pal.text
		}
		b.Children(func() {
			ui.Text(c, label).FontSize(11).TextColor(color)
		})
		if b.Clicked() {
			a.statsPage.sortByPlays = i == 1
			a.redraw()
		}
	}
}

func sortStatsRows(items []statsRowItem, byPlays bool) []statsRowItem {
	out := slices.Clone(items)
	slices.SortStableFunc(out, func(left, right statsRowItem) int {
		if byPlays {
			if left.Plays != right.Plays {
				return cmp.Compare(right.Plays, left.Plays)
			}
			return cmp.Compare(right.Ms, left.Ms)
		}
		if left.Ms != right.Ms {
			return cmp.Compare(right.Ms, left.Ms)
		}
		return cmp.Compare(right.Plays, left.Plays)
	})
	return out
}

func (a *app) statsHeroCard(c *ui.Context, key, title string, total, average *int64, meta string, metrics []statsHeroMetric) {
	ink := ui.Hex("#F7F9FF")
	ui.Column(c.Key(key)).Radius(20).Clip().Children(func() {
		ui.Column(c).Padding(24).Gap(4).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Clip(r, 0, func() {
				p.FillGradient(r, ui.LinearGradient{Angle: 112, From: ui.Hex("#13263D"), To: ui.Hex("#2E6597")}, 0)
				// 唱片只作背景层次，不抢数字。
				d := r.H * 1.12
				disc := ui.Rect{X: r.X + r.W - d*0.46, Y: r.Y + (r.H-d)*0.5, W: d, H: d}
				drawRecord(p, disc, nil, 0)
			})
		}).Children(func() {
			ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(ink.Alpha(0.72)).LetterSpacing(0.5)
			if total != nil {
				a.statsBigNumber(c, *total, ink)
			}
			if average != nil {
				ui.Text(c, T("Weekly daily average")).FontSize(12).TextColor(ink.Alpha(0.72)).Margin(4, 0, 0, 0)
				a.statsBigNumber(c, *average, ink)
			}
			if meta != "" {
				ui.Text(c, meta).FontSize(13).TextColor(ink.Alpha(0.82)).Margin(2, 0, 0, 0)
			}
			if len(metrics) > 0 {
				ui.Row(c).Wrap().AlignItems(ui.Center).Margin(14, 0, 0, 0).Children(func() {
					for i, metric := range metrics {
						if i > 0 {
							ui.Box(c).Width(1).Height(26).Background(ink.Alpha(0.16)).Margin(0, 16, 0, 16)
						}
						ui.Column(c.Key(i)).Gap(2).Children(func() {
							ui.Text(c, metric.value).FontSize(15).FontWeight(650).TextColor(ink)
							ui.Text(c, metric.label).FontSize(11).TextColor(ink.Alpha(0.68))
						})
					}
				})
			}
		})
	})
}

// 时长按 token 拆开：数字大、单位小，读起来是一个数而不是一句话。
func (a *app) statsBigNumber(c *ui.Context, ms int64, ink ui.Color) {
	rich := ui.RichText(c).FontSize(44).FontWeight(750).TextColor(ink).FontFeatures("tnum").LineHeight(1.18)
	rich.Children(func() {
		for _, token := range strings.Fields(formatListenDuration(ms)) {
			text := ui.Text(c, token+" ")
			if _, err := strconv.Atoi(token); err != nil {
				text.FontSize(18).FontWeight(550).TextColor(ink.Alpha(0.82))
			}
		}
	})
}

func (a *app) statsChartCard(c *ui.Context, sum playStatsSum, period playStatsPeriod, now time.Time) {
	values, labels, at := statsChartData(sum, period, now)
	a.statsCard(c, "stats-chart", func() {
		a.statsCardTitle(c, T("Listening Trend"), formatListenDuration(maxInt64(values)))
		a.statsBars(c, values, 118)
		a.statsAxis(c, labels, at)
	})
}

// 听歌日历：GitHub 贡献图式的全年热力图，周一起、按周分列。
func (a *app) statsCalendarCard(c *ui.Context, days []playStatsDay, year int) {
	if len(days) == 0 {
		return
	}
	values := make(map[string]int64, len(days))
	for _, day := range days {
		values[day.Date] = day.Ms
	}
	a.statsCard(c, "stats-calendar", func() {
		a.statsCardTitle(c, T("Listening Calendar"), strconv.Itoa(year))
		a.statsCalendarMonths(c, values, year)
		a.statsCalendar(c, values, year)
		ui.Row(c).AlignItems(ui.Center).Gap(4).Justify(ui.End).Children(func() {
			ui.Text(c, T("Less")).FontSize(10).TextColor(a.pal.muted)
			for level := 0; level < 5; level++ {
				ui.Box(c).Size(9, 9).Radius(2).Background(a.calendarFill(level))
			}
			ui.Text(c, T("More plays")).FontSize(10).TextColor(a.pal.muted)
		})
	})
}

// 每季度标一个月份，位置按当天所在周列算，窄窗口也不会挤在一起。
func (a *app) statsCalendarMonths(c *ui.Context, values map[string]int64, year int) {
	firstMonday, _, columns := calendarLayout(year)
	ui.Box(c).Height(14).Children(func() {
		for i, month := range []int{1, 4, 7, 10} {
			date := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.Local)
			col := int(date.Sub(firstMonday).Hours()/24) / 7
			left := float32(col) / float32(columns) * 100
			ui.Text(c, T([]string{"Jan", "Apr", "Jul", "Oct"}[i])).Absolute().LeftPercent(left).
				FontSize(10).TextColor(a.pal.muted)
		}
	})
}

func calendarLayout(year int) (firstMonday time.Time, total, columns int) {
	start := time.Date(year, 1, 1, 0, 0, 0, 0, time.Local)
	firstMonday = start.AddDate(0, 0, -((int(start.Weekday()) + 6) % 7))
	end := time.Date(year, 12, 31, 0, 0, 0, 0, time.Local)
	total = int(end.Sub(firstMonday).Hours()/24) + 1
	columns = (total + 6) / 7
	return firstMonday, total, columns
}

func (a *app) statsCalendar(c *ui.Context, values map[string]int64, year int) {
	firstMonday, total, columns := calendarLayout(year)
	maxDay := int64(0)
	for _, ms := range values {
		if ms > maxDay {
			maxDay = ms
		}
	}
	ui.Box(c).Height(96).Draw(func(p *ui.Painter, r ui.Rect) {
		gap := float32(2)
		cellH := (r.H - gap*6) / 7
		// 格子保持方形，整块水平居中，避免列宽有余时右侧空一截。
		size := min(cellH, (r.W-gap*float32(columns-1))/float32(columns))
		offsetX := (r.W - (size*float32(columns) + gap*float32(columns-1))) / 2
		for i := 0; i < total; i++ {
			date := firstMonday.AddDate(0, 0, i)
			if date.Year() != year {
				continue
			}
			level := 0
			if ms := values[date.Format("2006-01-02")]; ms > 0 && maxDay > 0 {
				switch {
				case ms >= maxDay*3/4:
					level = 4
				case ms >= maxDay/2:
					level = 3
				case ms >= maxDay/4:
					level = 2
				default:
					level = 1
				}
			}
			x := r.X + offsetX + float32(i/7)*(size+gap)
			y := r.Y + float32(i%7)*(size+gap)
			p.Fill(ui.Rect{X: x, Y: y, W: size, H: size}, a.calendarFill(level), 2)
		}
	})
}

func (a *app) calendarFill(level int) ui.Color {
	switch level {
	case 1:
		return a.pal.accent.Alpha(0.24)
	case 2:
		return a.pal.accent.Alpha(0.46)
	case 3:
		return a.pal.accent.Alpha(0.72)
	case 4:
		return a.pal.accent
	default:
		return a.pal.hairline
	}
}

func (a *app) statsHoursCard(c *ui.Context, hours []int64) {
	if len(hours) != 24 {
		return
	}
	peak := 0
	for i, ms := range hours {
		if ms > hours[peak] {
			peak = i
		}
	}
	a.statsCard(c, "stats-hours", func() {
		a.statsCardTitle(c, T("Time of Day"), Tf("Peak at %d:00", peak))
		a.statsBars(c, hours, 72)
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "0:00").FontSize(11).TextColor(a.pal.muted)
			ui.Spacer(c)
			ui.Text(c, "12:00").FontSize(11).TextColor(a.pal.muted)
			ui.Spacer(c)
			ui.Text(c, "23:00").FontSize(11).TextColor(a.pal.muted)
		})
	})
}

func (a *app) statsSongsCard(c *ui.Context, key string, items []statsRowItem) {
	if len(items) == 0 {
		return
	}
	a.statsCard(c, key, func() {
		a.statsCardTitleExtra(c, T("Most Played"), "", func() { a.statsSortChips(c) })
		items = sortStatsRows(items, a.statsPage.sortByPlays)
		for i, item := range items {
			if i == 10 {
				break
			}
			if i > 0 {
				ui.Box(c).Height(1).Background(a.pal.hairline)
			}
			a.statsSongRow(c, key+strconv.Itoa(i), i, item)
		}
	})
}

func (a *app) statsSongRow(c *ui.Context, key string, index int, item statsRowItem) {
	p := a.pal
	ui.Row(c.Key(key)).Height(48).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, strconv.Itoa(index+1)).Width(20).FontSize(12).FontWeight(650).TextColor(p.muted)
		a.cover(c, item.Cover, 80, 36, 6)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, item.Name).FontSize(13.5).FontWeight(600).SingleLine()
			if item.Artist != "" {
				ui.Text(c, item.Artist).FontSize(11.5).TextColor(p.muted).SingleLine()
			}
		})
		if item.Plays > 0 {
			ui.Text(c, pluralPlays(item.Plays)).FontSize(12).TextColor(p.muted).SingleLine()
		}
		if item.Ms > 0 {
			ui.Text(c, formatListenDuration(item.Ms)).FontSize(12).FontWeight(600).SingleLine()
		}
	})
}

func (a *app) statsArtistsCard(c *ui.Context, key string, items []statsRowItem) {
	if len(items) == 0 {
		return
	}
	a.statsCard(c, key, func() {
		a.statsCardTitle(c, T("Top Artists"), "")
		ui.Grid(c).Columns(3).Gap(10).Children(func() {
			for i, item := range items {
				if i == 6 {
					break
				}
				ui.Column(c.Key(i)).Padding(14).Radius(12).Gap(3).Border(1, a.pal.hairline).Background(a.pal.bg).Children(func() {
					ui.Text(c, item.Name).FontSize(13.5).FontWeight(650).SingleLine()
					ui.Text(c, formatListenDuration(item.Ms)).FontSize(12).TextColor(a.pal.muted)
					if item.Plays > 0 {
						ui.Text(c, pluralPlays(item.Plays)).FontSize(11).TextColor(a.pal.faint)
					}
				})
			}
		})
	})
}

func (a *app) statsSourcesCard(c *ui.Context, items []statsSourceItem, total int64) {
	if len(items) == 0 {
		return
	}
	a.statsCard(c, "stats-sources", func() {
		a.statsCardTitle(c, T("By Platform"), "")
		for _, item := range items {
			frac := float32(0)
			if total > 0 {
				frac = float32(item.Ms) / float32(total)
			}
			ui.Column(c.Key(item.Name)).Gap(5).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Text(c, item.Name).Grow(1).Shrink(1).MinWidth(0).SingleLine().FontSize(13)
					ui.Text(c, Tf("%d%% · %s", int(frac*100+0.5), formatListenDuration(item.Ms))).FontSize(12).TextColor(a.pal.muted)
				})
				ui.Box(c).Height(5).Radius(3).Background(a.pal.hover).Children(func() {
					ui.Box(c).WidthPercent(frac * 100).Height(5).Radius(3).Background(a.pal.accent)
				})
			})
		}
	})
}

func (a *app) statsEmptyPanel(c *ui.Context) {
	a.statsCard(c, "stats-empty", func() {
		ui.Column(c).Gap(6).Padding(24, 0).Center().Children(func() {
			ui.Icon(c, iconCharts).Size(28, 28).TextColor(a.pal.faint)
			ui.Text(c, T("No listening history yet")).FontSize(15).FontWeight(650).Margin(4, 0, 0, 0)
			ui.Text(c, T("Play a few songs and they will show up here")).FontSize(12).TextColor(a.pal.muted)
		})
	})
}

func (a *app) statsLoadingPanel(c *ui.Context) {
	a.statsCard(c, "stats-loading", func() {
		ui.Column(c).Gap(12).Padding(28, 0).Center().Children(func() {
			ui.Spinner(c).FontSize(18).TextColor(a.pal.accent).Label(T("Loading listening stats"))
			ui.Text(c, T("Loading listening stats")).FontSize(12).TextColor(a.pal.muted)
		})
	})
}

func (a *app) statsErrorPanel(c *ui.Context, message string, retry func()) {
	a.statsCard(c, "stats-error", func() {
		ui.Column(c).Gap(12).Padding(12, 0).Children(func() {
			ui.Text(c, message).FontSize(13).TextColor(a.pal.muted)
			ui.Button(c.Key("stats-retry"), T("Retry")).OnClick(retry)
		})
	})
}

func maxInt64(values []int64) int64 {
	max := int64(0)
	for _, value := range values {
		if value > max {
			max = value
		}
	}
	return max
}

func (a *app) statsBars(c *ui.Context, values []int64, height float32) {
	p := a.pal
	maxValue := maxInt64(values)
	ui.Box(c).Height(height).Margin(0, 0, 6, 0).Draw(func(painter *ui.Painter, r ui.Rect) {
		for _, at := range []float32{0, 0.5, 1} {
			painter.Fill(ui.Rect{X: r.X, Y: r.Y + at*height, W: r.W, H: 1}, p.hairline, 0)
		}
	}).Children(func() {
		ui.Row(c).Height(height).AlignItems(ui.End).Gap(3).Children(func() {
			for i, value := range values {
				bar := float32(0)
				if maxValue > 0 && value > 0 {
					bar = height * float32(value) / float32(maxValue)
					if bar < 4 {
						bar = 4
					}
				}
				ui.Column(c.Key(i)).Basis(0).Grow(1).MinWidth(0).Justify(ui.End).AlignItems(ui.Center).Children(func() {
					if bar == 0 {
						ui.Box(c).WidthPercent(62).MaxWidth(24).Height(2).Radius(1).Background(p.hairline)
						return
					}
					fill := p.accent.Alpha(0.32)
					if value == maxValue {
						fill = p.accent
					}
					ui.Box(c).WidthPercent(62).MaxWidth(24).Height(bar).Radius(4, 4, 0, 0).Background(fill)
				})
			}
		})
	})
}

func (a *app) statsAxis(c *ui.Context, labels []string, at int) {
	if len(labels) == 0 {
		return
	}
	ui.Row(c).Gap(10).AlignItems(ui.Baseline).Children(func() {
		ui.Text(c, labels[0]).FontSize(11).TextColor(a.pal.muted)
		ui.Spacer(c)
		// 高亮落在首尾时不再重复标一次。
		if at > 0 && at < len(labels)-1 {
			ui.Text(c, labels[at]).FontSize(11).TextColor(a.pal.muted)
			ui.Spacer(c)
		}
		ui.Text(c, labels[len(labels)-1]).FontSize(11).TextColor(a.pal.muted)
	})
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

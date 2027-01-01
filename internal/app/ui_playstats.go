package app

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// playStatsPageState 保留本机明细与平台的按来源/周期缓存，切换来源不重置播放器。
type playStatsPageState struct {
	qq             *qqReportPage
	loaded         bool
	period         playStatsPeriod // 本机周期，保留现有状态与测试契约。
	platformPeriod playStatsPeriod
	events         []playStatsEvent
	// 本机记录读取失败时留在这里，页面给重试入口，不把读不到当成没有记录。
	readErr error
	remote  map[string]map[string]remoteStatsEntry
	// 悬停和动画复用汇总，仅在区间、排序或原始记录变化时重算。
	summary                playStatsSum
	summaryFrom, summaryTo time.Time
	summaryReady           bool
	selectedTab            string
	lastRequest            uint64
	// 榜单排序只属于当前页面，不跨重启保存。
	sortByPlays bool
	rank        music.SearchKind
	lookup      uint64
}

type statsContentKey struct {
	source string
	period playStatsPeriod
}

type statsTabUnderline struct{}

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
		if lib != nil && (lib.can("statistics") || lib.id == "qqmusic") {
			libs = append(libs, lib)
		}
	}
	return libs
}

func (a *app) loadRemoteStatistics(lib *library, period string, retry bool) {
	if lib != nil && lib.id == "qqmusic" {
		a.qqReportFor(lib, period)
		return
	}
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
				bump(a.pageRev)
			}
		})
	}()
}

func (a *app) setStatisticsTab(id string) {
	if a.statsPage.selectedTab == id {
		return
	}
	a.leaveQQReport()
	a.statsPage.selectedTab = id
	a.settings.StatisticsTab = id
	a.settings.save()
	if id != local.ID {
		if lib := a.libOf(id); lib != nil {
			a.loadRemoteStatistics(lib, statisticsPeriodName(a.statsPage.platformPeriod), false)
		}
	}
	bump(a.pageRev)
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

func (a *app) playStatsPage() {
	if !a.statsPage.loaded {
		events, err := readPlayStats()
		a.statsPage.events, a.statsPage.readErr = events, err
		a.statsPage.summaryReady = false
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
		a.leaveQQReport()
		a.statsPage.selectedTab = local.ID
		a.settings.StatisticsTab = local.ID
		a.settings.save()
		selected = local.ID
	}

	now := time.Now()
	localSelected := selected == local.ID
	localPeriod := a.statsPage.period
	s := &a.statsPage
	if localSelected {
		from, to := playStatsRange(localPeriod, now)
		if !s.summaryReady || !s.summaryFrom.Equal(from) || !s.summaryTo.Equal(to) {
			s.summary = summarizePlayStatsBy(filterPlayStats(s.events, from, to), s.sortByPlays)
			s.summaryReady, s.summaryFrom, s.summaryTo = true, from, to
		}
	}
	var active *library
	for _, lib := range libraries {
		if lib.id == selected {
			active = lib
			break
		}
	}
	// 上个来源可能停在年报，QQ 只提供日、周、月。先归一再取数，避免首屏空白。
	if active != nil && active.id == "qqmusic" && a.statsPage.platformPeriod > playStatsMonth {
		a.statsPage.platformPeriod = playStatsToday
	}
	platformPeriod := a.statsPage.platformPeriod
	periodName := statisticsPeriodName(platformPeriod)
	remote := remoteStatsEntry{}
	var periodOptions *music.Statistics
	var qq *qqReportPage
	if active != nil && active.id == "qqmusic" {
		qq = a.qqReportFor(active, periodName)
		periodOptions = qq.report.Statistics
	} else if active != nil {
		byPeriod := a.statsPage.remote[active.id]
		remote = byPeriod[periodName]
		periodOptions = remote.data
		if periodOptions == nil {
			// 加载新周期时只沿用此来源最近的周期选项，绝不把旧读数当作新结果。
			var latest time.Time
			for _, entry := range byPeriod {
				if entry.data != nil && entry.at.After(latest) {
					periodOptions, latest = entry.data, entry.at
				}
			}
		}
		if !remote.loading && remote.err == "" && (remote.data == nil || time.Since(remote.at) >= 5*time.Minute) {
			a.loadRemoteStatistics(active, periodName, false)
			remote.loading = true
		}
	}

	top, bottom := a.insets()
	ui.ScrollView().Key(a.route).TrackScroll(a.pageScroll).Style(style.Grow(1), a.pagePadding(top+pageGap, pagePad, bottom+32)).ScrollbarInsets(style.Pad(top, 0, bottom, 0)).Children(func() {

		gap := float32(18)
		if a.pageWidth() < 700 {
			gap = 10
		}
		ui.Column().Key("stats-page").Style(style.Gap(gap)).Children(func() {
			a.statsPageHeader(localSelected)
			showRemote := false
			ui.Row().Style(style.Wrap(true), style.Gap(12), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				a.statsTabs(libraries, selected)
				if localSelected {
					a.browseTabs((*int)(&a.statsPage.period), func(i int) {
						a.statsPage.period = playStatsPeriod(i)
						bump(a.pageRev)
					},
						T("Today"), T("This week"), T("This month"), T("This year"), T("All")).Key("stats-period")
				} else if active != nil && periodOptions != nil {
					showRemote = a.remotePeriodSelector(active, periodOptions)
				}
			})

			// 只替换数据区；筛选器留在原位，键盘焦点和胶囊的行程都不会被打断。
			period := localPeriod
			if !localSelected {
				period = platformPeriod
			}
			body := ui.Column().Key(statsContentKey{selected, period}).Style(style.Gap(gap))
			body.Children(func() {
				switch {
				// 读不到本机记录时给重试，不把失败显示成「还没有听歌记录」。
				case localSelected && a.statsPage.readErr != nil:
					a.statsErrorPanel(T("Could not read the listening history"), func() {
						a.statsPage.loaded = false
						bump(a.pageRev)
					})
				case localSelected:
					a.localStatisticsContent(s.summary, now, localPeriod)
				case active == nil:
				case qq != nil:
					a.qqReportControls(qq)
					if showRemote && qq.report.Statistics != nil {
						a.remoteStatisticsContent(active, qq.report.Statistics)
					}
				case remote.loading:
					a.statsLoadingPanel()
				case remote.err != "":
					a.statsErrorPanel(remote.err, func() {
						a.loadRemoteStatistics(active, periodName, true)
						bump(a.pageRev)
					})
				case showRemote && remote.data != nil:
					a.remoteStatisticsContent(active, remote.data)
				}
			})
			a.statsPluginHint()
		})
	})
}

// statsPluginHint 说明统计页只覆盖已接入的平台：有插件等更新时出现，点进插件页处理。
// 检查更新在启动和每天各跑一次，这里只读结果，不再触发一次。
func (a *app) statsPluginHint() {
	ui.DynamicOn(ensureSignal(&a.installer.updateRev).Get, func(int) {
		if len(a.settings.PluginUpdates) == 0 {
			return
		}
		label := T("More platforms appear once their plugins are up to date")
		p := a.pal
		b := pressGlass(ui.ButtonBase(), 6).Key("stats-plugin-hint").Style(style.AlignSelf(style.Start), style.Padding(0, 2, 0, 2), style.Radius(6)).Label(label)
		b.Children(func() {
			ui.Text(label).Style(style.FontSize(12.5), style.TextColor(p.muted))
		})
		b.Style(style.Hover(style.Background(p.hover)))
		b.OnClick(func() { a.open(route{page: pagePlugins}) })
	})
}

func (a *app) statsPageHeader(localSelected bool) {
	p := a.pal
	ui.Row().Style(style.Wrap(true), style.Gap(12), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
		toolPageTitle(T("Listening Stats"))
		if !localSelected {
			return
		}
		ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			label := T("Open Review")
			capsuleButton(iconAlbum, label, p.text, p.bg).Key("stats-recap").Label(label).OnClick(func() {
				a.openStatsRecap(a.statsPage.period)
			})
			label = T("Save Share Card")
			a.doneIconButton("stats-share", iconCopyImage, 17, p.text, label).Key("stats-share").Tooltip(label).OnClick(func() {
				if a.shareLocalStatistics() {
					a.markDone("stats-share")
				}
			})
			label = T("Export")
			a.doneIconButton("stats-export", iconExportReport, 17, p.text, label).Key("stats-export").Tooltip(label).OnClick(func() {
				if a.exportPlayStatsFor(a.statsPage.period) {
					a.markDone("stats-export")
				}
			})
		})
	})
}

// 统计来源在玻璃模式下共用筛选底色，关闭时用下划线区分选中项。
func (a *app) statsTabs(libraries []*library, selected string) {
	if len(libraries) == 0 {
		ui.Text(T("Local Stats")).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(a.pal.muted))
		return
	}
	p := a.pal
	current := len(libraries)
	for i, lib := range libraries {
		if lib.id == selected {
			current = i
		}
	}
	row := ui.Row().Key("stats-tabs").Style(style.Wrap(true), style.Gap(12))
	a.filterTabs(row, len(libraries)+1, current, func(i int) {
		id := local.ID
		if i < len(libraries) {
			id = libraries[i].id
		}
		a.setStatisticsTab(id)
	}, func(i int, active func() bool) ui.Element {
		id, label := local.ID, T("Local Stats")
		if i < len(libraries) {
			id, label = libraries[i].id, libraries[i].name()
		}
		b := ui.ButtonBase().Key("stats-tab-"+id).Style(style.Height(32), style.Padding(0, 2), style.Align(style.Center), style.Justify(style.Center)).Label(T("Listening Stats") + " · " + label)
		b.Style(style.TextColor(p.muted), style.Hover(style.TextColor(p.text)), style.Checked(style.TextColor(p.text)))
		glassy := a.glassOn(ui.Current())
		if glassy {
			b.Style(style.PaddingX(8), style.Radius(6), style.Checked(style.Background(p.selectedTint())))
		}
		return b.Children(func() {
			ui.Text(label).Style(style.FontSize(14), style.FontWeight(650))
			if glassy {
				return
			}
			ui.Show(active, func() {
				ui.Box().Style(style.Position(style.Absolute), style.Bottom(0), style.Left(2), style.Right(2), style.Height(3), style.Radius(2), style.Background(p.accent),
					ui.Animate(&ui.Transition{Match: statsTabUnderline{}, Animation: contentEase})).PassThrough(true)
			})
		})
	})
}

// 统计页直接出图：用当前周期和已加载的记录，不必先进回顾页。
func (a *app) shareLocalStatistics() bool {
	from, to := playStatsRange(a.statsPage.period, time.Now())
	return a.saveStatsShareCard(a.statsPage.period, buildStatsRecap(a.statsPage.events, from, to))
}

func (a *app) localStatisticsContent(sum playStatsSum, now time.Time, period playStatsPeriod) {
	if sum.Plays == 0 {
		a.statsEmptyPanel()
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
	hero := func() {
		a.statsHero(&sum.TotalMs, nil, Tf("%d plays · %d songs", sum.Plays, sum.Songs), []statsHeroMetric{
			{T("Active Days"), pluralDays(sum.ActiveDays)},
			{T("Daily Average"), statsBarDuration(avg)},
			{T("Longest Day"), statsBarDuration(maxDay)},
		})
	}
	trend := func() {
		values, labels, at := statsChartData(sum, period, now)
		a.statsBars(T("Listening Trend"), Tf("Peak: %s", statsBarDuration(maxInt64(values))), values, labels, 82, at, a.trendHint(values, labels, period, now))
	}
	hours := sum.Hourly
	if period == playStatsToday {
		hours = nil // 当天的趋势已经按小时展示。
	}
	a.statsBreakdown(hero, trend, sum.TopSongs, sum.TopArtists, sum.TopAlbums, hours, sum.Sources, sum.TotalMs)
	if period == playStatsYear {
		a.statsCalendarCard(sum.Daily, now.Year())
	}
}

func (a *app) remotePeriodSelector(lib *library, data *music.Statistics) bool {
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
		return false
	}
	labels := map[string]string{"today": T("Today"), "week": T("This week"), "month": T("This month"), "year": T("This year")}
	index := 0
	for i, period := range available {
		if period == statisticsPeriodName(a.statsPage.platformPeriod) {
			index = i
		}
	}
	names := make([]string, len(available))
	for i, period := range available {
		names[i] = labels[period]
	}
	a.browseTabs(&index, func(i int) {
		index = i
		next, _ := statisticsPeriod(available[index])
		a.statsPage.platformPeriod = next
		a.loadRemoteStatistics(lib, available[index], false)
		bump(a.pageRev)
	}, names...).Key("platform-period")
	return true
}

func (a *app) remoteStatisticsContent(lib *library, data *music.Statistics) {
	hasMetrics := data.TotalMs != nil || data.DailyAverageMs != nil || data.Plays != nil || data.Songs != nil || data.Artists != nil || data.ActiveDays != nil
	qqFacts := lib.id == "qqmusic" && (data.PeakHour != nil || data.LongestStreakDays != nil)
	hasMetrics = hasMetrics || qqFacts
	hero := func() {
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
		if qqFacts {
			if data.PeakHour != nil {
				metrics = append(metrics, statsHeroMetric{T("Peak Hour"), fmt.Sprintf("%02d:00", *data.PeakHour)})
			}
			if data.LongestStreakDays != nil {
				metrics = append(metrics, statsHeroMetric{T("Listening streak"), pluralDays(int(*data.LongestStreakDays))})
			}
		}
		a.statsHero(data.TotalMs, data.DailyAverageMs, Tf("Data from %s", lib.name()), metrics)
	}
	if !hasMetrics {
		hero = nil
	}
	var trend func()
	if len(data.Daily) > 0 {
		trend = func() {
			values, labels := make([]int64, len(data.Daily)), make([]string, len(data.Daily))
			for i, day := range data.Daily {
				values[i], labels[i] = day.Ms, day.Date
			}
			a.statsBars(T("Listening Trend"), Tf("Peak: %s", statsBarDuration(maxInt64(values))), values, labels, 82, -1)
		}
	}
	byPlays := a.statsPage.sortByPlays
	a.statsBreakdown(hero, trend, platformRanks(data.TopSongs, lib.id, byPlays), platformRanks(data.TopArtists, lib.id, byPlays), nil, data.Hourly, nil, 0)
	if !hasMetrics &&
		len(data.Daily) == 0 && len(data.TopSongs) == 0 && len(data.TopArtists) == 0 && len(data.Hourly) == 0 {
		a.statsEmptyPanel()
	}
}

type statsHeroMetric struct{ label, value string }

// 保持图表和榜单的底色中性，强调色留给读数和当前选项。
func (a *app) statsCard(key string, body func()) {
	ui.Column().Key(key).Style(style.Radius(16), style.Padding(20), style.Gap(12), style.BorderWidth(1), style.BorderColor(a.pal.hairline), style.Background(a.pal.bg)).Children(body)
}

func (a *app) statsCardTitle(title, note string) {
	ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
		ui.Text(title).Style(style.FontSize(17), style.FontWeight(650))
		if note != "" {
			ui.Text(note).Style(style.FontSize(12), style.FontWeight(550), style.TextColor(a.pal.muted), style.FontFeatures("tnum"))
		}
	})
}

// 总量和走势共用一块底色，只有一组数据时不留空栏。
func (a *app) statsOverview(hero, trend func()) {
	if hero == nil && trend == nil {
		return
	}
	p := a.pal
	panel := ui.Column().Key("stats-overview").Style(style.Radius(16), style.Padding(16, 18), style.Gap(18),
		style.Background(p.accent.Alpha(0.075)))
	wide := hero != nil && trend != nil && a.pageWidth() >= 460
	if wide {
		panel.Style(style.Direction(style.Horizontal), style.Align(style.Center))
	}
	panel.Children(func() {
		if hero != nil {
			part := ui.Column().Style(style.MinWidth(0), style.Gap(6))
			if wide {
				part.Style(style.Grow(9), style.Basis(0))
			}
			part.Children(hero)
		}
		if trend != nil {
			part := ui.Column().Style(style.MinWidth(0), style.Gap(9))
			if wide {
				part.Style(style.Grow(11), style.Basis(0))
			}
			part.Children(trend)
		}
	})
}

// 平台有时只给出日均或计数。标题和大数字一起替换，缺少的数据不补零。
func (a *app) statsHero(total, average *int64, meta string, metrics []statsHeroMetric) {
	p := a.pal
	title, headline := T("Total listening"), ""
	switch {
	case total != nil:
		headline = statsBarDuration(*total)
		if average != nil {
			metrics = append(metrics, statsHeroMetric{T("Daily Average"), statsBarDuration(*average)})
		}
	case average != nil:
		title, headline = T("Daily Average"), statsBarDuration(*average)
	case len(metrics) > 0:
		title, headline, metrics = metrics[0].label, metrics[0].value, metrics[1:]
	}
	ui.Row().Style(style.Gap(10), style.Wrap(true), style.Align(style.Baseline)).Children(func() {
		ui.Text(title).Style(style.FontSize(14), style.FontWeight(650))
		ui.Text(meta).Style(style.FontSize(12), style.TextColor(p.muted))
	})
	size := float32(44)
	if a.pageWidth() < 800 {
		size = 34
	}
	ui.RichText(func() {
		for i, token := range strings.Fields(headline) {
			if i > 0 {
				ui.Text(" ").Style(style.FontSize(18))
			}
			txt := ui.Text(token)
			if _, err := strconv.Atoi(token); err != nil {
				txt.Style(style.FontSize(16), style.FontWeight(550), style.TextColor(p.muted))
			}
		}
	}).Style(style.FontSize(size), style.FontWeight(700), style.FontFeatures("tnum"), style.LineHeight(1.12))
	if len(metrics) > 0 {
		ui.Row().Style(style.Wrap(true), style.Gap(14), style.MarginTop(5)).Children(func() {
			for i, m := range metrics {
				ui.Column().Key(i).Style(style.Gap(3)).Children(func() {
					ui.Text(m.label).Style(style.FontSize(12), style.TextColor(p.muted))
					ui.Text(m.value).Style(style.FontSize(14), style.FontWeight(650), style.FontFeatures("tnum"))
				})
			}
		})
	}
}

// 全年热力图从周一开始，按周分列。
func (a *app) statsCalendarCard(days []playStatsDay, year int) {
	if len(days) == 0 {
		return
	}
	// 这里只排列当地日期标签，不比较时间戳；整日编号不受夏令时影响。
	jan := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	offset := (int(jan.Weekday()) + 6) % 7
	total := offset + jan.AddDate(1, 0, -1).YearDay()
	columns := (total + 6) / 7
	values := make([]int64, total)
	for _, day := range days {
		if date, err := time.Parse(time.DateOnly, day.Date); err == nil && date.Year() == year {
			values[offset+date.YearDay()-1] = day.Ms
		}
	}
	a.statsCard("stats-calendar", func() {
		header := ui.Column()
		note := strconv.Itoa(year)
		day := ui.NewSignal(-1)
		// 月份刻度和热力格共享同一列宽；宽窗不能只把格子居中。
		ui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(float32(columns*14-2)), style.AlignSelf(style.Center), style.Gap(6)).Children(func() {
			a.statsCalendarMonths(jan, offset, columns)
			a.statsCalendar(values, offset, columns, day)
		})
		header.Children(func() {
			ui.Dynamic(func() {
				label := note
				if i := day.Get(); i >= 0 {
					label = Tf("%s · %s", jan.AddDate(0, 0, i-offset).Format(time.DateOnly), statsBarDuration(values[i]))
				}
				a.statsCardTitle(T("Listening Calendar"), label)
			})
		})
		ui.Row().Style(style.Align(style.Center), style.Gap(4), style.Justify(style.End)).Children(func() {
			ui.Text(T("Less")).Style(style.FontSize(10), style.TextColor(a.pal.muted))
			for level := 0; level < 5; level++ {
				ui.Box().Style(style.Width(9), style.Height(9), style.Radius(2), style.Background(a.calendarFill(level)))
			}
			ui.Text(T("More plays")).Style(style.FontSize(10), style.TextColor(a.pal.muted))
		})
	})
}

// 每季度标一个月份，位置按当天所在周列算，窄窗口也不会挤在一起。
func (a *app) statsCalendarMonths(jan time.Time, offset, columns int) {
	ui.Box().Style(style.Height(14)).Children(func() {
		for i, month := range []int{1, 4, 7, 10} {
			day := jan.AddDate(0, int(month)-1, 0)
			col := (offset + day.YearDay() - 1) / 7
			left := float32(col) / float32(columns) * 100
			ui.Text(T([]string{"Jan", "Apr", "Jul", "Oct"}[i])).Style(style.Position(style.Absolute), style.Left(style.Percent(left)), style.FontSize(10), style.TextColor(a.pal.muted))
		}
	})
}

const statsDayGap float32 = 2

func calendarGeometry(r ui.Rect, columns int) (size, left float32) {
	size = min((r.H-6*statsDayGap)/7, (r.W-statsDayGap*float32(columns-1))/float32(columns))
	return size, (r.W - float32(columns)*(size+statsDayGap) + statsDayGap) / 2
}

func calendarDayAt(r ui.Rect, x, y float32, columns, first, end int) int {
	size, left := calendarGeometry(r, columns)
	x -= left
	if size <= 0 || x < 0 || y < 0 {
		return -1
	}
	step := size + statsDayGap
	col, row := int(x/step), int(y/step)
	i := col*7 + row
	// 格间留白和跨年填充格都不是日期，不吸附到相邻的日子。
	if col >= columns || row >= 7 || i < first || i >= end || x-float32(col)*step >= size || y-float32(row)*step >= size {
		return -1
	}
	return i
}

func (a *app) statsCalendar(values []int64, first, columns int, hot *ui.Signal[int]) {
	maxDay := maxInt64(values)
	grid := ui.Box().Style(style.Height(96)).Label(T("Daily duration"))
	grid.OnPointerMove(func(x, y float32) { hot.Set(calendarDayAt(grid.Bounds(), x, y, columns, first, len(values))) })
	grid.OnHover(func(in bool) {
		if !in {
			hot.Set(-1)
		}
	})
	ui.Effect(func() { hot.Get(); grid.Repaint() })
	grid.Draw(func(p *ui.Painter, r ui.Rect) {
		size, left := calendarGeometry(r, columns)
		if size <= 0 {
			return
		}
		for i := first; i < len(values); i++ {
			level := 0
			if ms := values[i]; ms > 0 {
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
			x := r.X + left + float32(i/7)*(size+statsDayGap)
			y := r.Y + float32(i%7)*(size+statsDayGap)
			cell := ui.Rect{X: x, Y: y, W: size, H: size}
			p.Fill(cell, a.calendarFill(level), 2)
			if i == hot.Peek() {
				p.Border(cell, a.pal.text, 1.75, 2)
			}
		}
	})
}

func (a *app) calendarFill(level int) style.Color {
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

func (a *app) statsHoursCard(hours []int64) {
	if len(hours) != 24 {
		return
	}
	peak := 0
	for i, ms := range hours {
		if ms > hours[peak] {
			peak = i
		}
	}
	a.statsCard("stats-hours", func() {
		labels := make([]string, len(hours))
		for i := range labels {
			labels[i] = Tf("%d:00", i)
		}
		note := ""
		if hours[peak] > 0 {
			note = Tf("Peak at %d:00", peak)
		}
		a.statsBars(T("Time of Day"), note, hours, labels, 72, 12)
	})
}

type statsRanking struct {
	kind  music.SearchKind
	label string
	items []playStatsTop
}

// 切到只有单一榜单的平台时先展示可用数据，返回时仍然选中先前的类别。
func (a *app) statsBreakdown(hero, trend func(), songs, artists, albums []playStatsTop, hours []int64, sources []playStatsTop, total int64) {
	var ranks []statsRanking
	var labels []string
	current := 0
	for _, r := range []statsRanking{
		{music.SearchTracks, T("Songs"), songs},
		{music.SearchArtists, T("Artists"), artists},
		{music.SearchAlbums, T("Albums"), albums},
	} {
		if len(r.items) == 0 {
			continue
		}
		if r.kind == a.statsPage.rank {
			current = len(ranks)
		}
		ranks = append(ranks, r)
		labels = append(labels, r.label)
	}
	hasSide := len(hours) == 24 || len(sources) > 0
	// 宽窗把榜单提到首屏，与总量和图表并排；少一组数据就让另一组占满。
	wide := a.pageWidth() >= 820 && len(ranks) > 0 && (hero != nil || trend != nil || hasSide)
	if !wide {
		a.statsOverview(hero, trend)
		if len(ranks) == 0 && !hasSide {
			return
		}
	}
	distribution := func() {
		a.statsHoursCard(hours)
		a.statsSourcesCard(sources, total)
	}
	layout := ui.Column().Key("stats-breakdown").Style(style.Gap(22))
	if wide {
		layout.Style(style.Direction(style.Horizontal), style.Align(style.Start), style.Gap(32))
	}
	layout.Children(func() {
		if wide {
			ui.Column().Style(style.MinWidth(0), style.Grow(4), style.Basis(0), style.Gap(22)).Children(func() {
				if hero != nil {
					ui.Column().Style(style.Gap(6)).Children(hero)
				}
				if trend != nil {
					ui.Column().Style(style.Gap(9)).Children(trend)
				}
				distribution()
			})
		}
		if len(ranks) > 0 {
			rank := ranks[current]
			list := ui.Column().Style(style.MinWidth(0), style.Gap(12))
			if wide {
				list.Style(style.Grow(5), style.Basis(0))
			}
			list.Children(func() {
				ui.Row().Style(style.Wrap(true), style.Gap(10), style.Align(style.Center)).Children(func() {
					ui.Text(T("Most Played")).Style(style.FontSize(18), style.FontWeight(650))
					if len(ranks) > 1 {
						segments(&current, func(i int) {
							a.statsPage.rank = ranks[i].kind
							bump(a.pageRev)
						}, &a.pageSwipe, labels...).Key("stats-kind")
					} else {
						ui.Text(rank.label).Style(style.FontSize(14), style.TextColor(a.pal.muted))
					}
					ui.Spacer()
					a.statsSortChips(rank.items)
				})
				ui.Column().Key(rank.kind).FocusGroup(ui.Vertical).Children(func() {
					for i, item := range rank.items[:min(10, len(rank.items))] {
						a.statsRankRow(i, rank.kind, item)
					}
				})
			})
		}
		if !wide && hasSide {
			distribution()
		}
	})
}

func (a *app) statsSortChips(items []playStatsTop) {
	if len(items) < 2 {
		return
	}
	canTime, canCount := false, false
	for _, v := range items {
		canTime = canTime || v.Ms >= 0
		canCount = canCount || v.Plays >= 0
	}
	if !canTime || !canCount {
		return
	}
	current := 0
	if a.statsPage.sortByPlays {
		current = 1
	}
	labels := []string{T("By time"), T("By plays")}
	segments(&current, func(i int) {
		a.statsPage.sortByPlays = i == 1
		a.statsPage.summaryReady = false
		bump(a.pageRev)
	}, &a.pageSwipe, labels...).Key("stats-sort")
}

// 平台未给某项数据时用负值区分真实的零，排序也把缺项放在最后。
func platformRanks(items []music.StatisticsItem, src string, byPlays bool) []playStatsTop {
	rows := make([]playStatsTop, 0, len(items))
	for _, v := range items {
		row := playStatsTop{Name: v.Name, Artist: v.Artist, Cover: v.Cover, Source: src, ID: v.ID, Ms: -1, Plays: -1}
		if v.Ms != nil {
			row.Ms = *v.Ms
		}
		if v.Plays != nil {
			row.Plays = int(*v.Plays)
		}
		rows = append(rows, row)
	}
	slices.SortStableFunc(rows, func(x, y playStatsTop) int {
		if byPlays && x.Plays != y.Plays {
			return cmp.Compare(y.Plays, x.Plays)
		}
		if x.Ms != y.Ms {
			return cmp.Compare(y.Ms, x.Ms)
		}
		return cmp.Compare(y.Plays, x.Plays)
	})
	return rows
}

// 回顾和榜单都只能播放有原始编号、且对应音源仍可用的歌曲。
func canPlayStatsSong(lib *library, item playStatsTop) bool {
	return lib != nil && item.ID != "" && (lib.id == local.ID || lib.can("stream") || lib.src.Info().Playback == music.PlaybackRemote)
}

func (a *app) statsRankRow(i int, kind music.SearchKind, item playStatsTop) {
	p := a.pal
	lib := a.libOf(item.Source)
	song := kind == music.SearchTracks
	canOpen := canPlayStatsSong(lib, item)
	if !song {
		capability := "artist"
		if kind == music.SearchAlbums {
			capability = "album"
		}
		canOpen = lib.can(capability) && (item.ID != "" || lib.can("search") && strings.TrimSpace(item.Name) != "")
	}
	row := ui.Row().Key(i).Style(style.Height(52), style.Gap(10), style.Align(style.Center), style.PaddingEnd(6))
	if canOpen {
		label := Tf("Open %s", item.Name)
		if song {
			label = Tf("Play %s", item.Name)
		}
		statsRankHover(row, p.hover)
		if kind == music.SearchArtists {
			a.artistHint(row, lib, music.Artist{ID: item.ID, Name: item.Name, ImageURL: item.Cover})
		}
		row.Focusable().Role(ui.RoleButton).Label(label).Style(style.Pressed(style.Background(p.press))).OnClick(func() {
			a.openStatsItem(lib, kind, item)
		})
	}
	row.Children(func() {
		rank := p.muted
		if i == 0 {
			rank = p.accent
		}
		ui.Text(Tf("%02d", i+1)).Style(style.Width(22), style.FontSize(13), style.FontWeight(650), style.FontFeatures("tnum"), style.TextColor(rank))
		switch {
		case kind != music.SearchArtists:
			a.cover(item.Cover, 80, 36, 7)
		case item.Cover != "":
			a.cover(item.Cover, 96, 36, 18)
		default:
			ui.Box().Style(style.Width(36), style.Height(36), style.Radius(18), style.Align(style.Center), style.Justify(style.Center), style.Background(p.hover)).Children(func() {
				ui.Text(initialLetter(item.Name)).Style(style.FontSize(15), style.FontWeight(650), style.TextColor(p.accent))
			})
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(item.Name).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true)).TooltipTruncated()
			detail := item.Artist
			if song && a.statsPage.selected() == local.ID && item.Source != "" && len(a.statsPage.summary.Sources) > 1 {
				if detail != "" {
					detail += "  ·  "
				}
				detail += a.downloadSourceName(item.Source)
			}
			if detail != "" {
				ui.Text(detail).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
			}
		})
		ui.Column().Style(style.Gap(2), style.Align(style.End), style.NoShrink(true)).Children(func() {
			var first, second string
			if item.Ms >= 0 {
				first = statsBarDuration(item.Ms)
			}
			if item.Plays >= 0 {
				second = pluralPlays(item.Plays)
			}
			if first == "" || a.statsPage.sortByPlays && second != "" {
				first, second = second, first
			}
			if first != "" {
				ui.Text(first).Style(style.FontSize(13), style.FontWeight(600), style.FontFeatures("tnum"))
			}
			if second != "" {
				ui.Text(second).Style(style.FontSize(11.5), style.TextColor(p.muted), style.FontFeatures("tnum"))
			}
		})
		if canOpen {
			icon := iconForward
			if song {
				icon = iconPlay
			}
			ui.Icon(icon).Style(style.Width(14), style.Height(14), style.TextColor(p.faint)).IgnoreInput(true)
		}
	})
}

func (a *app) openStatsItem(lib *library, kind music.SearchKind, item playStatsTop) {
	a.statsPage.lookup++
	if kind == music.SearchTracks {
		tr := music.Track{ID: item.ID, Source: lib.id, Name: item.Name, Album: music.Album{ImageURL: item.Cover}}
		if item.Artist != "" {
			tr.Artists = []music.Artist{{Name: item.Artist}}
		}
		title := T("Listening Stats")
		if a.route.page == pageStatsRecap {
			title = T("Listening review")
		}
		a.playTrackFrom(title, []music.Track{tr}, 0)
		return
	}
	target := route{page: pageArtist, src: lib.id, id: item.ID}
	if kind == music.SearchAlbums {
		target.page = pageAlbum
	}
	if item.ID != "" {
		a.open(target)
		return
	}
	// 旧记录只在原音源精确查名。离页、换榜或点击新行后，迟到的答复不能抢走当前页面。
	request, revision, epoch := a.statsPage.lookup, a.pageRev.Peek(), lib.pageEpoch
	name := strings.TrimSpace(item.Name)
	go func() {
		result, err := answered(lib.src.Search(name, kind, 0))
		a.post(func() {
			if a.route.page != pagePlayStats || revision != a.pageRev.Peek() || request != a.statsPage.lookup || !a.libraryCurrent(lib, epoch) {
				return
			}
			if err == nil {
				if kind == music.SearchArtists {
					for _, v := range result.Artists {
						if v.ID != "" && strings.EqualFold(strings.TrimSpace(v.Name), name) {
							target.id = v.ID
							break
						}
					}
				} else {
					for _, v := range result.Albums {
						if v.ID != "" && strings.EqualFold(strings.TrimSpace(v.Name), name) {
							target.id = v.ID
							break
						}
					}
				}
			}
			if target.id != "" {
				a.open(target)
			} else if kind == music.SearchArtists {
				a.say(T("Couldn't find this artist"))
			} else {
				a.say(T("Couldn't find this album"))
			}
		})
	}()
}

// 没有歌手图时用名字首字做头像，比统一图标更容易分辨。
func initialLetter(name string) string {
	for _, r := range name {
		return string(r)
	}
	return "?"
}

func (a *app) statsSourcesCard(items []playStatsTop, total int64) {
	if len(items) == 0 {
		return
	}
	a.statsCard("stats-sources", func() {
		a.statsCardTitle(T("By Platform"), "")
		for _, item := range items {
			frac := float32(0)
			if total > 0 {
				frac = float32(item.Ms) / float32(total)
			}
			ui.Column().Key(item.Name).Style(style.Gap(5)).Children(func() {
				ui.Row().Style(style.Align(style.Center)).Children(func() {
					ui.Text(a.downloadSourceName(item.Name)).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true), style.FontSize(13))
					ui.Text(Tf("%d%% · %s", int(frac*100+0.5), formatListenDuration(item.Ms))).Style(style.FontSize(12), style.TextColor(a.pal.muted))
				})
				ui.Box().Style(style.Height(5), style.Radius(3), style.Background(a.pal.hover)).Children(func() {
					ui.Box().Style(style.Width(style.Percent(frac*100)), style.Height(5), style.Radius(3), style.Background(a.pal.accent))
				})
			})
		}
	})
}

func (a *app) statsEmptyPanel() {
	a.statsCard("stats-empty", func() {
		ui.Column().Style(style.Gap(6), style.Padding(24, 0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(iconListeningStats).Style(style.Width(28), style.Height(28), style.TextColor(a.pal.faint))
			ui.Text(T("No listening history yet")).Style(style.FontSize(15), style.FontWeight(650), style.Margin(4, 0, 0, 0))
			ui.Text(T("Play a few songs and they will show up here")).Style(style.FontSize(12), style.TextColor(a.pal.muted))
		})
	})
}

func (a *app) statsLoadingPanel() {
	a.statsCard("stats-loading", func() {
		ui.Column().Style(style.Gap(12), style.Padding(28, 0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Spinner().Style(style.FontSize(18), style.TextColor(a.pal.accent)).Label(T("Loading listening stats"))
			ui.Text(T("Loading listening stats")).Style(style.FontSize(12), style.TextColor(a.pal.muted))
		})
	})
}

func (a *app) statsErrorPanel(message string, retry func()) {
	a.statsCard("stats-error", func() {
		ui.Column().Style(style.Gap(12), style.Padding(12, 0)).Children(func() {
			ui.Text(message).Style(style.FontSize(13), style.TextColor(a.pal.muted))
			actionButton(T("Retry")).Key("stats-retry").OnClick(retry)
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

// 空柱明确写零，和确实收听了几十秒的记录区分。
func statsBarDuration(ms int64) string {
	if ms == 0 {
		return Tf("%d min", 0)
	}
	return formatListenDuration(ms)
}

func (a *app) statsBars(title, note string, values []int64, labels []string, height float32, at int, hint ...func(ui.Element, int)) {
	p := a.pal
	header := ui.Column()
	hot := statsPlot(values, labels, height, at, p.accent, p.accent.Alpha(0.58), p.hairline, p.muted, hint...)
	header.Children(func() {
		ui.Dynamic(func() {
			label := hot()
			if label == "" {
				label = note
			}
			// 读数变长时让标题让位，不能把正在悬停的图表推离指针。
			ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Text(title).Style(style.FontSize(17), style.FontWeight(650), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
				ui.Text(label).Style(style.FontSize(12), style.FontWeight(550), style.FontFeatures("tnum"), style.TextColor(p.muted), style.SingleLine(true))
			})
		})
	})
}

func statsPlot(values []int64, labels []string, height float32, at int, strong, normal, grid, dim style.Color, hint ...func(ui.Element, int)) func() string {
	c := ui.Current()
	if len(values) == 0 {
		return func() string { return "" }
	}
	maxValue := maxInt64(values)
	plot := ui.Row().Style(style.Height(height)).FocusGroup(ui.Horizontal)
	visible := plot.InView(ui.InViewOptions{Amount: 0.1})
	progress := ui.NewAnimated(0, ui.Animation{Duration: 380 * time.Millisecond})
	ui.Watch(visible.Get, func(in, _ bool) {
		if c.Preferences().ReduceMotion {
			progress.Jump(1)
		} else if in {
			progress.Set(1)
		}
	})
	hot := ui.NewSignal(-1)
	plot.Draw(func(painter *ui.Painter, r ui.Rect) {
		for _, level := range []float32{0, 0.5, 1} {
			painter.Fill(ui.Rect{X: r.X, Y: r.Y + level*height, W: r.W, H: 1}, grid, 0)
		}
	}).Children(func() {
		for i, value := range values {
			h := float32(2)
			fill := grid
			if value > 0 {
				h = max(3, height*float32(value)/float32(maxValue))
				fill = normal
			}
			// 柱子可聚焦：键盘走到哪根，读数就跟到哪根，不只靠鼠标悬停。
			cell := ui.ButtonBase().Key(i).Style(style.Direction(style.Vertical), style.Padding(0), style.Height(height), style.Basis(0), style.Grow(1), style.MinWidth(0),
				style.Justify(style.End), style.Align(style.Center))
			mark := func(on bool) {
				if on {
					hot.Set(i)
				} else if hot.Peek() == i {
					hot.Set(-1)
				}
			}
			cell.OnHover(mark).OnFocus(mark).Style(style.Radius(4), style.Hover(style.Background(strong.Alpha(0.12))), style.FocusVisible(style.Background(strong.Alpha(0.12))))
			if len(hint) > 0 {
				hint[0](cell, i)
			}
			color := func() style.Color {
				if i == hot.Get() || hot.Get() < 0 && value > 0 && value == maxValue {
					return strong
				}
				return fill
			}
			cell.Label(Tf("%s · %s", labels[i], statsBarDuration(value))).Children(func() {
				ui.Box().Style(style.Width(style.Percent(62)), style.MaxWidth(30), style.Height(func() float32 {
					return 2 + (h-2)*clamp01(progress.Get()*1.3-0.3*float32(i)/float32(max(1, len(values)-1)))
				}), style.Background(color), style.Radius(4, 4, 0, 0))
			})
		}
	})
	// 刻度按采样格中心定位；靠近两端的额外刻度省略，不把当前小时画在正中。
	ui.Box().Style(style.Height(17)).Children(func() {
		for i, label := range labels {
			pos := (float32(i) + 0.5) * 100 / float32(len(labels))
			if i != 0 && i != len(labels)-1 && !(len(labels) <= 7 || i == at && pos > 18 && pos < 82) {
				continue
			}
			if len(labels) > 3 && len(label) >= 7 && i != 0 && i != len(labels)-1 {
				continue
			}
			tick := ui.Text(label).Style(style.Position(style.Absolute), style.FontSize(11), style.TextColor(dim), style.SingleLine(true))
			switch {
			case i == 0 && (len(labels) > 7 || len(labels) > 1 && len(label) >= 7):
				tick.Style(style.Left(0))
			case i == len(labels)-1 && (len(labels) > 7 || len(labels) > 1 && len(label) >= 7):
				tick.Style(style.Right(0))
			default:
				tick.Style(style.Left(style.Percent(pos))).Style(style.TranslatePercent(-50, 0))
			}
		}
	})
	return func() string {
		if i := hot.Get(); i >= 0 {
			return Tf("%s · %s", labels[i], statsBarDuration(values[i]))
		}
		return ""
	}
}

func statsChartData(sum playStatsSum, period playStatsPeriod, now time.Time) ([]int64, []string, int) {
	switch period {
	case playStatsToday:
		values := make([]int64, 24)
		copy(values, sum.Hourly)
		labels := make([]string, 24)
		for i := range labels {
			labels[i] = Tf("%d:00", i)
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
			labels[i] = T(time.Month(i + 1).String()[:3])
			values[i] = monthMs(sum.Daily, now.Year(), i+1)
		}
		return values, labels, int(now.Month()) - 1
	default:
		if len(sum.Daily) == 0 {
			return nil, nil, -1
		}
		// 汇总的日期已经升序。超过两年改用年度刻度，早期记录也计入“全部”。
		first, _ := time.Parse(time.DateOnly, sum.Daily[0].Date)
		last, _ := time.Parse(time.DateOnly, sum.Daily[len(sum.Daily)-1].Date)
		unit := 7
		if (last.Year()-first.Year())*12+int(last.Month()-first.Month()) >= 24 {
			unit = 4
		}
		var keys []string
		var values []int64
		for _, day := range sum.Daily {
			key := day.Date[:unit]
			if len(keys) == 0 || keys[len(keys)-1] != key {
				keys = append(keys, key)
				values = append(values, 0)
			}
			values[len(values)-1] += day.Ms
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

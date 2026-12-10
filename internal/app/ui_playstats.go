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
	// 悬停和动画会重绘页面；同一份本地记录只在日期区间变化时重新汇总。
	summary                playStatsSum
	summaryFrom, summaryTo time.Time
	summaryReady           bool
	selectedTab            string
	lastRequest            uint64
	// 榜单排序只属于当前页面，不跨重启保存。
	sortByPlays bool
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
		if lib != nil && lib.can("statistics") {
			libs = append(libs, lib)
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
			s.summary = summarizePlayStats(filterPlayStats(s.events, from, to))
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
	platformPeriod := a.statsPage.platformPeriod
	periodName := statisticsPeriodName(platformPeriod)
	remote := remoteStatsEntry{}
	var periodOptions *music.Statistics
	if active != nil {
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

	top, bottom := a.insets(c)
	ui.Scroll(c.Key(a.route)).TrackScroll(&a.pageScroll).Grow(1).
		Padding(top+pageGap, pagePad, bottom+32, pagePad).ScrollbarInsets(top, 0, bottom, 0).Children(func() {
		a.startMark(c)
		defer a.endMark(c)

		ui.Column(c.Key("stats-page")).MaxWidth(1040).Gap(18).Children(func() {
			a.statsPageHeader(c, localSelected)
			showRemote := false
			ui.Row(c).Wrap().Gap(12).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				a.statsTabs(c, libraries, selected)
				if localSelected {
					segmented(c.Key("stats-period"), (*int)(&a.statsPage.period),
						T("Today"), T("This week"), T("This month"), T("This year"), T("All"))
				} else if active != nil && periodOptions != nil {
					showRemote = a.remotePeriodSelector(c, active, periodOptions)
				}
			})

			// 只替换数据区；筛选器留在原位，键盘焦点和胶囊的行程都不会被打断。
			period := localPeriod
			if !localSelected {
				period = platformPeriod
			}
			body := ui.Column(c.Key(statsContentKey{selected, period})).Gap(18)
			if !c.Preferences().ReduceMotion {
				body.Transition(ui.ElementTransition{Duration: 170 * time.Millisecond, Colors: true, Enter: &ui.Motion{Opacity: 0.35}})
			}
			body.Children(func() {
				switch {
				case localSelected:
					a.localStatisticsContent(c, s.summary, now, localPeriod)
				case active == nil:
				case remote.loading:
					a.statsLoadingPanel(c)
				case remote.err != "":
					a.statsErrorPanel(c, remote.err, func() { a.loadRemoteStatistics(active, periodName, true) })
				case showRemote && remote.data != nil:
					a.remoteStatisticsContent(c, active, remote.data)
				}
			})
		})
	})
}

func (a *app) statsPageHeader(c *ui.Context, localSelected bool) {
	p := a.pal
	ui.Row(c).Wrap().Gap(12).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
		ui.Text(c, T("Listening Stats")).FontSize(32).FontWeight(750).LetterSpacing(-1)
		if !localSelected {
			return
		}
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			label := T("Open Review")
			if pillButton(c.Key("stats-recap"), iconAlbum, label, p.text, p.bg).Label(label).Clicked() {
				a.openStatsRecap(a.statsPage.period)
			}
			label = T("Save Share Card")
			if iconButton(c.Key("stats-share"), iconCopyImage, 17, p.text, label).Tooltip(label).Clicked() {
				a.shareLocalStatistics()
			}
			label = T("Export")
			if iconButton(c.Key("stats-export"), iconDownload, 17, p.text, label).Tooltip(label).Clicked() {
				a.exportPlayStatsFor(a.statsPage.period)
			}
		})
	})
}

// 来源和时间是两种筛选：来源用下划线导航，周期保留分段控件。
func (a *app) statsTabs(c *ui.Context, libraries []*library, selected string) {
	p := a.pal
	ui.Row(c.Key("stats-tabs")).Wrap().Gap(12).Children(func() {
		add := func(id, label string) {
			active := selected == id
			b := ui.ButtonBase(c.Key("stats-tab-" + id)).Height(32).PaddingX(2).Center().Label(label)
			b.Children(func() {
				ink := p.muted
				if active || b.Hovered() {
					ink = p.text
				}
				ui.Text(c, label).FontSize(14).FontWeight(650).TextColor(ink)
				if active {
					line := ui.Box(c).Absolute().Bottom(0).Left(2).Right(2).Height(3).Radius(2).Background(p.accent).PassThrough()
					if !c.Preferences().ReduceMotion {
						line.Transition(ui.ElementTransition{Match: statsTabUnderline{}, Duration: 190 * time.Millisecond})
					}
				}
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
}

// 统计页直接出图：用当前周期和已加载的记录，不必先进回顾页。
func (a *app) shareLocalStatistics() {
	from, to := playStatsRange(a.statsPage.period, time.Now())
	a.saveStatsShareCard(a.statsPage.period, buildStatsRecap(a.statsPage.events, from, to))
}

func (a *app) localStatisticsContent(c *ui.Context, sum playStatsSum, now time.Time, period playStatsPeriod) {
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
	a.statsOverview(c, func() {
		a.statsHeroCard(c, "local-hero", T("Total listening"), &sum.TotalMs, nil,
			Tf("%d plays · %d songs", sum.Plays, sum.Songs),
			[]statsHeroMetric{
				{T("Active Days"), pluralDays(sum.ActiveDays)},
				{T("Daily Average"), formatListenDuration(avg)},
				{T("Longest Day"), formatListenDuration(maxDay)},
			})
	}, func() {
		a.statsChartCard(c, sum, period, now)
	})
	if period == playStatsYear {
		a.statsCalendarCard(c, sum.Daily, now.Year())
	}
	songs := make([]statsRowItem, 0, len(sum.TopSongs))
	for _, item := range sum.TopSongs {
		songs = append(songs, statsRowItem{Name: item.Name, Artist: item.Artist, Cover: item.Cover, ID: item.ID, Source: item.Source, Plays: item.Plays, Ms: item.Ms})
	}
	a.statsSongsCard(c, "local-songs", songs)
	artists := make([]statsRowItem, 0, len(sum.TopArtists))
	for _, item := range sum.TopArtists {
		artists = append(artists, statsRowItem{Name: item.Name, Cover: item.Cover, ID: item.ID, Source: item.Source, Plays: item.Plays, Ms: item.Ms})
	}
	a.statsArtistsCard(c, "local-artists", artists)
	albums := make([]statsRowItem, 0, len(sum.TopAlbums))
	for _, item := range sum.TopAlbums {
		albums = append(albums, statsRowItem{Name: item.Name, Artist: item.Artist, Cover: item.Cover, ID: item.ID, Source: item.Source, Plays: item.Plays, Ms: item.Ms})
	}
	a.statsAlbumsCard(c, "local-albums", albums)
	if period != playStatsToday {
		a.statsHoursCard(c, sum.Hourly)
	}
	sources := make([]statsSourceItem, 0, len(sum.Sources))
	for _, item := range sum.Sources {
		sources = append(sources, statsSourceItem{Name: a.downloadSourceName(item.Name), Ms: item.Ms})
	}
	a.statsSourcesCard(c, sources, sum.TotalMs)
}

func (a *app) remotePeriodSelector(c *ui.Context, lib *library, data *music.Statistics) bool {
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
	if segmented(c.Key("platform-period"), &index, names...) {
		next, _ := statisticsPeriod(available[index])
		a.statsPage.platformPeriod = next
		a.loadRemoteStatistics(lib, available[index], false)
	}
	return true
}

func (a *app) remoteStatisticsContent(c *ui.Context, lib *library, data *music.Statistics) {
	hasMetrics := data.TotalMs != nil || data.DailyAverageMs != nil || data.Plays != nil || data.Songs != nil || data.Artists != nil || data.ActiveDays != nil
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
		a.statsHeroCard(c, "remote-hero", T("Total listening"), data.TotalMs, data.DailyAverageMs, Tf("Data from %s", lib.name()), metrics)
	}
	trend := func() {
		values, labels := make([]int64, len(data.Daily)), make([]string, len(data.Daily))
		for i, day := range data.Daily {
			values[i], labels[i] = day.Ms, day.Date
		}
		a.statsCard(c, "remote-chart", func() {
			a.statsBars(c, T("Listening Trend"), Tf("Peak: %s", statsBarDuration(maxInt64(values))), values, labels, 102, -1)
		})
	}
	switch {
	case hasMetrics && len(data.Daily) > 0:
		a.statsOverview(c, hero, trend)
	case hasMetrics:
		hero()
	case len(data.Daily) > 0:
		trend()
	}
	songs := make([]statsRowItem, 0, len(data.TopSongs))
	for _, item := range data.TopSongs {
		row := statsRowItem{Name: item.Name, Artist: item.Artist, Cover: item.Cover, ID: item.ID, Source: lib.id}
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
		row := statsRowItem{Name: item.Name, Artist: item.Artist, Cover: item.Cover, ID: item.ID, Source: lib.id}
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
	if !hasMetrics &&
		len(data.Daily) == 0 && len(data.TopSongs) == 0 && len(data.TopArtists) == 0 && len(data.Hourly) == 0 {
		a.statsEmptyPanel(c)
	}
}

type statsHeroMetric struct{ label, value string }

type statsRowItem struct {
	Name, Artist, Cover string
	ID, Source          string
	Plays               int
	Ms                  int64
}

type statsSourceItem struct {
	Name string
	Ms   int64
}

// 保持图表和榜单的底色中性，强调色留给读数和当前选项。
func (a *app) statsCard(c *ui.Context, key string, body func()) {
	ui.Column(c.Key(key)).Radius(16).Padding(20).Gap(12).
		Border(1, a.pal.hairline).Background(a.pal.bg).Children(body)
}

func (a *app) statsCardTitle(c *ui.Context, title, note string) {
	a.statsCardTitleExtra(c, title, note, nil)
}

func (a *app) statsCardTitleExtra(c *ui.Context, title, note string, extra func()) {
	ui.Row(c).Wrap().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
		ui.Text(c, title).FontSize(18).FontWeight(700).LetterSpacing(-0.4)
		if extra != nil {
			ui.Row(c).Gap(3).Children(extra)
		}
		if note != "" {
			ui.Text(c, note).FontSize(12).FontWeight(550).TextColor(a.pal.muted)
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

// 宽窗把总量和趋势并排，窄窗按阅读顺序堆叠，图表不挤占数值空间。
func (a *app) statsOverview(c *ui.Context, hero, trend func()) {
	if a.pageWidth(c) < 820 {
		hero()
		trend()
		return
	}
	ui.Grid(c).Columns(2).Gap(16).Children(func() { hero(); trend() })
}

func (a *app) statsHeroCard(c *ui.Context, key, title string, total, average *int64, meta string, metrics []statsHeroMetric) {
	p := a.pal
	paper := p.bg.Mix(p.accent, 0.075)
	// 有些平台只提供日均或计数；把第一个实际有值的指标放在主位，不补零。
	var headline string
	switch {
	case total != nil:
		headline = formatListenDuration(*total)
		if average != nil {
			metrics = append(metrics, statsHeroMetric{T("Daily Average"), formatListenDuration(*average)})
		}
	case average != nil:
		title, headline = T("Daily Average"), formatListenDuration(*average)
	case len(metrics) > 0:
		title, headline, metrics = metrics[0].label, metrics[0].value, metrics[1:]
	}
	ui.Column(c.Key(key)).Padding(22, 24).Radius(18).Clip().Gap(6).Background(paper).
		Draw(func(painter *ui.Painter, r ui.Rect) {
			// 唱片只占右侧，窄窗让出文字空间；刻纹不是数据，不随播放动画刷新。
			if r.W < 320 {
				return
			}
			painter.Clip(r, 18, func() {
				rad := min(r.W*0.19, 136)
				cx, cy := r.X+r.W-12, r.Y+16
				circle := func(radius float32) ui.Rect {
					return ui.Rect{X: cx - radius, Y: cy - radius, W: 2 * radius, H: 2 * radius}
				}
				painter.Fill(circle(rad), paper.Mix(p.accent, 0.15), rad)
				for groove := rad - 4; groove > rad*0.4; groove -= 5 {
					painter.Stroke(circle(groove), p.accent.Alpha(0.22), groove, 1)
				}
				painter.Fill(circle(rad*0.38), paper.Mix(p.accent, 0.33), rad*0.38)
				painter.Fill(circle(5), paper, 5)
			})
		}).Children(func() {
		ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(p.text)
		a.statsBigNumber(c, headline, p.text)
		if meta != "" {
			ui.Text(c, meta).FontSize(13).TextColor(p.muted)
		}
		if len(metrics) > 0 {
			ui.Row(c).Wrap().Gap(8).Margin(10, 0, 0, 0).Children(func() {
				for i, m := range metrics {
					ui.Row(c.Key(i)).Padding(5, 11).Gap(7).AlignItems(ui.Baseline).Radius(99).Background(p.bg).Children(func() {
						ui.Text(c, m.label).FontSize(12).TextColor(p.muted)
						ui.Text(c, m.value).FontSize(14).FontWeight(700).TextColor(p.text).FontFeatures("tnum")
					})
				}
			})
		}
	})
}

// 时长按 token 拆开：数字大、单位小，读起来是一个数而不是一句话。
func (a *app) statsBigNumber(c *ui.Context, value string, ink ui.Color) {
	if value == T("Less than a minute") {
		ui.Text(c, value).FontSize(30).FontWeight(700).TextColor(ink)
		return
	}
	rich := ui.RichText(c).FontSize(58).FontWeight(750).TextColor(ink).FontFeatures("tnum").LineHeight(1.18)
	rich.Children(func() {
		for _, token := range strings.Fields(value) {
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
		a.statsBars(c, T("Listening Trend"), Tf("Peak: %s", statsBarDuration(maxInt64(values))), values, labels, 102, at)
	})
}

// 全年热力图从周一开始，按周分列。
func (a *app) statsCalendarCard(c *ui.Context, days []playStatsDay, year int) {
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
	a.statsCard(c, "stats-calendar", func() {
		header := ui.Column(c)
		note := strconv.Itoa(year)
		// 月份刻度和热力格共享同一列宽；宽窗不能只把格子居中。
		ui.Column(c).WidthPercent(100).MaxWidth(float32(columns*14 - 2)).AlignSelf(ui.Center).Gap(6).Children(func() {
			a.statsCalendarMonths(c, jan, offset, columns)
			if i := a.statsCalendar(c, values, offset, columns); i >= 0 {
				note = Tf("%s · %s", jan.AddDate(0, 0, i-offset).Format(time.DateOnly), statsBarDuration(values[i]))
			}
		})
		// 标题先占位，命中后再填内容；格子和读数在同一帧切换。
		header.Children(func() { a.statsCardTitle(c, T("Listening Calendar"), note) })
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
func (a *app) statsCalendarMonths(c *ui.Context, jan time.Time, offset, columns int) {
	ui.Box(c).Height(14).Children(func() {
		for i, month := range []int{1, 4, 7, 10} {
			day := jan.AddDate(0, int(month)-1, 0)
			col := (offset + day.YearDay() - 1) / 7
			left := float32(col) / float32(columns) * 100
			ui.Text(c, T([]string{"Jan", "Apr", "Jul", "Oct"}[i])).Absolute().LeftPercent(left).
				FontSize(10).TextColor(a.pal.muted)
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

func (a *app) statsCalendar(c *ui.Context, values []int64, first, columns int) int {
	maxDay := maxInt64(values)
	grid := ui.Box(c).Height(96).Label(T("Daily duration"))
	hot := -1
	if x, y, over := grid.PointerPosition(); over && grid.Hovered() {
		hot = calendarDayAt(grid.Bounds(), x, y, columns, first, len(values))
	}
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
			if i == hot {
				p.Stroke(cell, a.pal.text, 2, 1.75)
			}
		}
	})
	return hot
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
		labels := make([]string, len(hours))
		for i := range labels {
			labels[i] = Tf("%d:00", i)
		}
		a.statsBars(c, T("Time of Day"), Tf("Peak at %d:00", peak), hours, labels, 72, 12)
	})
}

func (a *app) statsSongsCard(c *ui.Context, key string, items []statsRowItem) {
	if len(items) == 0 {
		return
	}
	a.statsCard(c, key, func() {
		a.statsCardTitleExtra(c, T("Most Played"), "", func() { a.statsSortChips(c) })
		items = sortStatsRows(items, a.statsPage.sortByPlays)
		ui.Column(c).Children(func() {
			for i, item := range items[:min(10, len(items))] {
				if i > 0 {
					ui.Box(c).Height(1).Background(a.pal.hairline)
				}
				a.statsSongRow(c, key+strconv.Itoa(i), i, item)
			}
		})
	})
}

// 只移动行内文字，不移动命中区，避免指针停在边缘时明暗来回闪。
func statsRankHover(c *ui.Context, row ui.Element, tint ui.Color) {
	hot := row.Hovered()
	if hot {
		row.Radius(6).Background(tint)
	}
	if !c.Preferences().ReduceMotion {
		row.Padding(0, 0, 0, 3*row.AnimateTo("indent", b2f(hot), ui.Animation{Duration: 130 * time.Millisecond}))
	}
}

func (a *app) statsSongRow(c *ui.Context, key string, index int, item statsRowItem) {
	p := a.pal
	row := ui.Row(c.Key(key)).Height(54).Gap(10).AlignItems(ui.Center)
	statsRankHover(c, row, p.hover)
	if item.ID != "" && item.Source != "" {
		row.OnClick(func() { a.playStatsSong(item) })
	}
	row.Children(func() {
		rank := p.muted
		if index == 0 {
			rank = p.accent
		}
		ui.Text(c, Tf("%02d", index+1)).Width(24).FontSize(15).FontWeight(700).FontFeatures("tnum").TextColor(rank)
		a.cover(c, item.Cover, 80, 36, 6)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, item.Name).FontSize(15).FontWeight(650).SingleLine()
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
		ui.Grid(c).Columns(a.statsShelfColumns(c, len(items))).Gap(10).Children(func() {
			for i, item := range items[:min(6, len(items))] {
				card := a.statsShelfTile(c.Key(i)).Column().Padding(14).Gap(5)
				if item.ID != "" && item.Source != "" {
					card.OnClick(func() { a.openStatsArtist(item) })
				}
				card.Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(9).Children(func() {
						if item.Cover != "" {
							a.cover(c, item.Cover, 96, 34, 17)
						} else {
							ui.Box(c).Size(34, 34).Radius(17).Center().Background(a.pal.hover).Children(func() {
								ui.Text(c, initialLetter(item.Name)).FontSize(14).FontWeight(700).TextColor(a.pal.accent)
							})
						}
						ui.Text(c, item.Name).Shrink(1).MinWidth(0).FontSize(15).FontWeight(650).SingleLine()
					})
					if item.Ms > 0 {
						ui.Text(c, formatListenDuration(item.Ms)).FontSize(13).TextColor(a.pal.text)
					}
					if item.Plays > 0 {
						ui.Text(c, pluralPlays(item.Plays)).FontSize(12).TextColor(a.pal.muted)
					}
				})
			}
		})
	})
}

// 外层保留原来的命中区；只抬起内层，不挤动相邻卡片。
func (a *app) statsShelfTile(c *ui.Context) ui.Element {
	slot := ui.Column(c)
	hot := slot.Hovered()
	var tile ui.Element
	slot.Children(func() { tile = ui.Box(c).Grow(1).Radius(10).Background(a.pal.sidebar) })
	if hot {
		tile.Background(a.pal.sidebar.Mix(a.pal.accent, 0.08))
	}
	if !c.Preferences().ReduceMotion {
		tile.Translate(0, -2*slot.AnimateTo("lift", b2f(hot), ui.Animation{Duration: 140 * time.Millisecond}))
	}
	return tile
}

func (a *app) playStatsSong(item statsRowItem) {
	if item.ID == "" || item.Source == "" {
		return
	}
	track := music.Track{ID: item.ID, Source: item.Source, Name: item.Name}
	if item.Artist != "" {
		track.Artists = []music.Artist{{Name: item.Artist}}
	}
	a.pl.PlayTrack([]music.Track{track}, 0)
}

func (a *app) openStatsArtist(item statsRowItem) {
	if item.Source == "" {
		return
	}
	if item.ID != "" {
		a.open(route{page: pageArtist, src: item.Source, id: item.ID})
		return
	}
	// 旧记录只有名字：在该来源里搜一次，只有同名完全一致才打开。
	lib := a.libOf(item.Source)
	if lib == nil {
		return
	}
	go func() {
		result, err := lib.src.Search(item.Name, music.SearchArtists, 0)
		a.post(func() {
			if err == nil {
				for _, artist := range result.Artists {
					if strings.EqualFold(strings.TrimSpace(artist.Name), strings.TrimSpace(item.Name)) {
						a.open(route{page: pageArtist, src: lib.id, id: artist.ID})
						return
					}
				}
			}
			a.toast = T("Couldn't find this artist")
		})
	}()
}

func (a *app) openStatsAlbum(item statsRowItem) {
	if item.Source == "" {
		return
	}
	if item.ID != "" {
		a.open(route{page: pageAlbum, src: item.Source, id: item.ID})
		return
	}
	lib := a.libOf(item.Source)
	if lib == nil {
		return
	}
	go func() {
		result, err := lib.src.Search(item.Name, music.SearchAlbums, 0)
		a.post(func() {
			if err == nil {
				for _, album := range result.Albums {
					if strings.EqualFold(strings.TrimSpace(album.Name), strings.TrimSpace(item.Name)) {
						a.open(route{page: pageAlbum, src: lib.id, id: album.ID})
						return
					}
				}
			}
			a.toast = T("Couldn't find this album")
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

func (a *app) statsShelfColumns(c *ui.Context, count int) int {
	return min(count, max(1, min(3, int(a.pageWidth(c)-40)/180)))
}

func (a *app) statsAlbumsCard(c *ui.Context, key string, items []statsRowItem) {
	if len(items) == 0 {
		return
	}
	a.statsCard(c, key, func() {
		a.statsCardTitle(c, T("Top Albums"), "")
		ui.Grid(c).Columns(a.statsShelfColumns(c, len(items))).Gap(10).Children(func() {
			for i, item := range items[:min(6, len(items))] {
				card := a.statsShelfTile(c.Key(i)).Row().Padding(9).Gap(10).AlignItems(ui.Center)
				if item.ID != "" && item.Source != "" {
					card.OnClick(func() { a.openStatsAlbum(item) })
				}
				card.Children(func() {
					a.cover(c, item.Cover, 96, 46, 6)
					ui.Column(c).Shrink(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, item.Name).FontSize(14).FontWeight(650).SingleLine()
						if item.Artist != "" {
							ui.Text(c, item.Artist).FontSize(12).TextColor(a.pal.muted).SingleLine()
						}
						ui.Text(c, formatListenDuration(item.Ms)).FontSize(12).TextColor(a.pal.muted)
					})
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

// 空柱明确写零，和确实收听了几十秒的记录区分。
func statsBarDuration(ms int64) string {
	if ms == 0 {
		return Tf("%d min", 0)
	}
	return formatListenDuration(ms)
}

func (a *app) statsBars(c *ui.Context, title, note string, values []int64, labels []string, height float32, at int) {
	p := a.pal
	header := ui.Column(c)
	hot := statsPlot(c, values, labels, height, at, p.accent, p.accent.Mix(p.bg, 0.42), p.hairline, p.muted)
	if hot != "" {
		note = hot
	}
	header.Children(func() { a.statsCardTitle(c, title, note) })
}

// 柱子共用一个进度，命中范围按整列算，零时长也能读数。
func statsPlot(c *ui.Context, values []int64, labels []string, height float32, at int, strong, normal, grid, dim ui.Color) string {
	if len(values) == 0 {
		return ""
	}
	maxValue := maxInt64(values)
	plot := ui.Row(c).Height(height)
	seen := ui.Local(plot, "entered", func() bool { return false })
	if !*seen {
		*seen = c.Preferences().ReduceMotion || plot.InView()
	}
	progress := plot.AnimateTo("grow", b2f(*seen), ui.Animation{Duration: 380 * time.Millisecond})
	hot := -1
	if x, _, over := plot.PointerPosition(); over && plot.Hovered() && plot.Bounds().W > 0 {
		hot = min(len(values)-1, int(x/plot.Bounds().W*float32(len(values))))
	}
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
				if hot < 0 && value == maxValue {
					fill = strong
				}
			}
			cell := ui.Column(c.Key(i)).Height(height).Basis(0).Grow(1).MinWidth(0).Justify(ui.End).AlignItems(ui.Center)
			if i == hot {
				fill = strong
				cell.Radius(4).Background(strong.Alpha(0.12))
			}
			phase := clamp01(progress*1.3 - 0.3*float32(i)/float32(max(1, len(values)-1)))
			cell.Label(Tf("%s · %s", labels[i], statsBarDuration(value))).Children(func() {
				ui.Box(c).WidthPercent(62).MaxWidth(30).Height(2+(h-2)*phase).Radius(4, 4, 0, 0).Background(fill)
			})
		}
	})
	// 刻度按采样格中心定位；靠近两端的额外刻度省略，不把当前小时画在正中。
	ui.Box(c).Height(17).Children(func() {
		for i, label := range labels {
			pos := (float32(i) + 0.5) * 100 / float32(len(labels))
			if i != 0 && i != len(labels)-1 && !(len(labels) <= 7 || i == at && pos > 18 && pos < 82) {
				continue
			}
			if len(labels) > 3 && len(label) > 5 && i != 0 && i != len(labels)-1 {
				continue
			}
			tick := ui.Text(c, label).Absolute().FontSize(11).TextColor(dim).SingleLine()
			switch {
			case i == 0 && len(labels) > 7:
				tick.Left(0)
			case i == len(labels)-1 && len(labels) > 7:
				tick.Right(0)
			default:
				tick.LeftPercent(pos).TranslatePercent(-50, 0)
			}
		}
	})
	if hot >= 0 {
		return Tf("%s · %s", labels[hot], statsBarDuration(values[hot]))
	}
	return ""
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

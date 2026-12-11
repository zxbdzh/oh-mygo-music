package app

import (
	"cmp"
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

func (a *app) playStatsPage() {
	c := ui.Current()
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

	top, bottom := a.insets()
	// TODO(mygo 1.0): .Padding(top + pageGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Key(a.route).TrackScroll(&a.pageScroll).Style(style.Grow(1), style.Padding(top+pageGap, pagePad, bottom+32, pagePad)).ScrollbarInsets(style.Pad(top, 0, bottom, 0)).Children(func() {
		a.startMark()
		defer a.endMark()

		ui.Column().Key("stats-page").Style(style.MaxWidth(1040), style.Gap(18)).Children(func() {
			a.statsPageHeader(localSelected)
			showRemote := false
			ui.Row().Style(style.Wrap(true), style.Gap(12), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				a.statsTabs(libraries, selected)
				if localSelected {
					// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
					segmented(c.Key("stats-period"), (*int)(&a.statsPage.period),
						T("Today"), T("This week"), T("This month"), T("This year"), T("All"))
				} else if active != nil && periodOptions != nil {
					showRemote = a.remotePeriodSelector(active, periodOptions)
				}
			})

			// 只替换数据区；筛选器留在原位，键盘焦点和胶囊的行程都不会被打断。
			period := localPeriod
			if !localSelected {
				period = platformPeriod
			}
			body := ui.Column().Key(statsContentKey{selected, period}).Style(style.Gap(18))
			if !c.Preferences().ReduceMotion {
				// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
				// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
				// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
				body.Style(style.Enter(style.Opacity(0.35)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 170 * time.Millisecond}, Colors: true, Pose: true}))
			}
			body.Children(func() {
				switch {
				case localSelected:
					a.localStatisticsContent(s.summary, now, localPeriod)
				case active == nil:
				case remote.loading:
					a.statsLoadingPanel()
				case remote.err != "":
					a.statsErrorPanel(remote.err, func() { a.loadRemoteStatistics(active, periodName, true) })
				case showRemote && remote.data != nil:
					a.remoteStatisticsContent(active, remote.data)
				}
			})
		})
	})
}

func (a *app) statsPageHeader(localSelected bool) {
	p := a.pal
	ui.Row().Style(style.Wrap(true), style.Gap(12), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
		ui.Text(T("Listening Stats")).Style(style.FontSize(32), style.FontWeight(750), style.LetterSpacing(-1))
		if !localSelected {
			return
		}
		ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			label := T("Open Review")
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			pillButton(iconAlbum, label, p.text, p.bg).Key("stats-recap").Label(label).OnClick(func() {
				a.openStatsRecap(a.statsPage.period)
			})
			label = T("Save Share Card")
			iconButton(iconCopyImage, 17, p.text, label).Key("stats-share").Tooltip(label).OnClick(func() {
				a.shareLocalStatistics()
			})
			label = T("Export")
			iconButton(iconDownload, 17, p.text, label).Key("stats-export").Tooltip(label).OnClick(func() {
				a.exportPlayStatsFor(a.statsPage.period)
			})
		})
	})
}

// 来源和时间是两种筛选：来源用下划线导航，周期保留分段控件。
func (a *app) statsTabs(libraries []*library, selected string) {
	c := ui.Current()
	p := a.pal
	ui.Row().Key("stats-tabs").Style(style.Wrap(true), style.Gap(12)).Children(func() {
		add := func(id, label string) {
			active := selected == id
			b := ui.ButtonBase().Key("stats-tab-"+id).Style(style.Height(32), style.Padding(0, 2, 0, 2), style.Align(style.Center), style.Justify(style.Center)).Label(label)
			b.Children(func() {
				ink := p.muted
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if active || b.Hovered() {
					ink = p.text
				}
				// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(label).Style(style.FontSize(14), style.FontWeight(650), style.TextColor(ink))
				if active {
					// TODO(mygo 1.0): .Background(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					line := ui.Box().Style(style.Position(style.Absolute), style.Bottom(0), style.Left(2), style.Right(2), style.Height(3), style.Radius(2), style.Background(p.accent)).PassThrough(true)
					if !c.Preferences().ReduceMotion {
						// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
						// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
						line.Style(ui.Animate(&ui.Transition{Match: statsTabUnderline{}, Animation: ui.Animation{Duration: 190 * time.Millisecond}}))
					}
				}
			})
			b.OnClick(func() {
				a.setStatisticsTab(id)
			})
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
	a.statsOverview(func() {
		a.statsHeroCard("local-hero", T("Total listening"), &sum.TotalMs, nil,
			Tf("%d plays · %d songs", sum.Plays, sum.Songs),
			[]statsHeroMetric{
				{T("Active Days"), pluralDays(sum.ActiveDays)},
				{T("Daily Average"), formatListenDuration(avg)},
				{T("Longest Day"), formatListenDuration(maxDay)},
			})
	}, func() {
		a.statsChartCard(sum, period, now)
	})
	if period == playStatsYear {
		a.statsCalendarCard(sum.Daily, now.Year())
	}
	songs := make([]statsRowItem, 0, len(sum.TopSongs))
	for _, item := range sum.TopSongs {
		songs = append(songs, statsRowItem{Name: item.Name, Artist: item.Artist, Cover: item.Cover, ID: item.ID, Source: item.Source, Plays: item.Plays, Ms: item.Ms})
	}
	a.statsSongsCard("local-songs", songs)
	artists := make([]statsRowItem, 0, len(sum.TopArtists))
	for _, item := range sum.TopArtists {
		artists = append(artists, statsRowItem{Name: item.Name, Cover: item.Cover, ID: item.ID, Source: item.Source, Plays: item.Plays, Ms: item.Ms})
	}
	a.statsArtistsCard("local-artists", artists)
	albums := make([]statsRowItem, 0, len(sum.TopAlbums))
	for _, item := range sum.TopAlbums {
		albums = append(albums, statsRowItem{Name: item.Name, Artist: item.Artist, Cover: item.Cover, ID: item.ID, Source: item.Source, Plays: item.Plays, Ms: item.Ms})
	}
	a.statsAlbumsCard("local-albums", albums)
	if period != playStatsToday {
		a.statsHoursCard(sum.Hourly)
	}
	sources := make([]statsSourceItem, 0, len(sum.Sources))
	for _, item := range sum.Sources {
		sources = append(sources, statsSourceItem{Name: a.downloadSourceName(item.Name), Ms: item.Ms})
	}
	a.statsSourcesCard(sources, sum.TotalMs)
}

func (a *app) remotePeriodSelector(lib *library, data *music.Statistics) bool {
	c := ui.Current()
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
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	if segmented(c.Key("platform-period"), &index, names...) {
		next, _ := statisticsPeriod(available[index])
		a.statsPage.platformPeriod = next
		a.loadRemoteStatistics(lib, available[index], false)
	}
	return true
}

func (a *app) remoteStatisticsContent(lib *library, data *music.Statistics) {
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
		a.statsHeroCard("remote-hero", T("Total listening"), data.TotalMs, data.DailyAverageMs, Tf("Data from %s", lib.name()), metrics)
	}
	trend := func() {
		values, labels := make([]int64, len(data.Daily)), make([]string, len(data.Daily))
		for i, day := range data.Daily {
			values[i], labels[i] = day.Ms, day.Date
		}
		a.statsCard("remote-chart", func() {
			a.statsBars(T("Listening Trend"), Tf("Peak: %s", statsBarDuration(maxInt64(values))), values, labels, 102, -1)
		})
	}
	switch {
	case hasMetrics && len(data.Daily) > 0:
		a.statsOverview(hero, trend)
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
	a.statsSongsCard("remote-songs", songs)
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
	a.statsArtistsCard("remote-artists", artists)
	if len(data.Hourly) == 24 {
		a.statsHoursCard(data.Hourly)
	}
	if !hasMetrics &&
		len(data.Daily) == 0 && len(data.TopSongs) == 0 && len(data.TopArtists) == 0 && len(data.Hourly) == 0 {
		a.statsEmptyPanel()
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
func (a *app) statsCard(key string, body func()) {
	// TODO(mygo 1.0): .Border(a.pal.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(a.pal.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key(key).Style(style.Radius(16), style.Padding(20), style.Gap(12), style.BorderWidth(1), style.BorderColor(a.pal.hairline), style.Background(a.pal.bg)).Children(body)
}

func (a *app) statsCardTitle(title, note string) {
	a.statsCardTitleExtra(title, note, nil)
}

func (a *app) statsCardTitleExtra(title, note string, extra func()) {
	ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
		ui.Text(title).Style(style.FontSize(18), style.FontWeight(700), style.LetterSpacing(-0.4))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if extra != nil {
			ui.Row().Style(style.Gap(3)).Children(extra)
		}
		if note != "" {
			// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(note).Style(style.FontSize(12), style.FontWeight(550), style.TextColor(a.pal.muted))
		}
	})
}

// 榜单可按时长或次数排；缺失次数的平台数据排到最后。
func (a *app) statsSortChips() {
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for i, label := range []string{T("By time"), T("By plays")} {
		active := (i == 1) == a.statsPage.sortByPlays
		b := ui.ButtonBase().Key("stats-sort-"+strconv.Itoa(i)).Style(style.Height(24), style.Padding(0, 8, 0, 8), style.Radius(6)).Label(label)
		if active {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Style(style.Background(a.pal.press))
		}
		color := a.pal.muted
		if active {
			color = a.pal.text
		}
		b.Children(func() {
			// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(label).Style(style.FontSize(11), style.TextColor(color))
		})
		// TODO(mygo 1.0): this handler changes a.statsPage.sortByPlays, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		b.OnClick(func() {
			a.statsPage.sortByPlays = i == 1
			a.redraw()
		})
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
func (a *app) statsOverview(hero, trend func()) {
	if a.pageWidth() < 820 {
		hero()
		trend()
		return
	}
	ui.Box().Style(style.Columns(style.Repeat(2, style.Fr(1))), style.Gap(16)).Children(func() { hero(); trend() })
}

func (a *app) statsHeroCard(key, title string, total, average *int64, meta string, metrics []statsHeroMetric) {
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
	// TODO(mygo 1.0): .Background(paper) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key(key).Style(style.Padding(22, 24), style.Radius(18), style.Overflow(style.Clip), style.Gap(6), style.Background(paper)).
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
					painter.Border(circle(groove), p.accent.Alpha(0.22), 1, groove)
				}
				painter.Fill(circle(rad*0.38), paper.Mix(p.accent, 0.33), rad*0.38)
				painter.Fill(circle(5), paper, 5)
			})
		}).Children(func() {
		// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(title).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.text))
		a.statsBigNumber(headline, p.text)
		if meta != "" {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(meta).Style(style.FontSize(13), style.TextColor(p.muted))
		}
		if len(metrics) > 0 {
			ui.Row().Style(style.Wrap(true), style.Gap(8), style.Margin(10, 0, 0, 0)).Children(func() {
				for i, m := range metrics {
					// TODO(mygo 1.0): .Background(p.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Key(i).Style(style.Padding(5, 11), style.Gap(7), style.Align(style.Baseline), style.Radius(99), style.Background(p.bg)).Children(func() {
						// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(m.label).Style(style.FontSize(12), style.TextColor(p.muted))
						// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(m.value).Style(style.FontSize(14), style.FontWeight(700), style.TextColor(p.text), style.FontFeatures("tnum"))
					})
				}
			})
		}
	})
}

// 时长按 token 拆开：数字大、单位小，读起来是一个数而不是一句话。
func (a *app) statsBigNumber(value string, ink style.Color) {
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if value == T("Less than a minute") {
		ui.Text(value).Style(style.FontSize(30), style.FontWeight(700), style.TextColor(ink))
		return
	}
	rich := ui.RichText(func() {}).Style(style.FontSize(58), style.FontWeight(750), style.TextColor(ink), style.FontFeatures("tnum"), style.LineHeight(1.18))
	rich.Children(func() {
		for _, token := range strings.Fields(value) {
			text := ui.Text(token + " ")
			if _, err := strconv.Atoi(token); err != nil {
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
				text.FontSize(18).FontWeight(550).TextColor(ink.Alpha(0.82))
			}
		}
	})
}

func (a *app) statsChartCard(sum playStatsSum, period playStatsPeriod, now time.Time) {
	values, labels, at := statsChartData(sum, period, now)
	a.statsCard("stats-chart", func() {
		a.statsBars(T("Listening Trend"), Tf("Peak: %s", statsBarDuration(maxInt64(values))), values, labels, 102, at)
	})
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
		// 月份刻度和热力格共享同一列宽；宽窗不能只把格子居中。
		// TODO(mygo 1.0): .MaxWidth(float32(columns*14 - 2)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(float32(columns*14-2)), style.AlignSelf(style.Center), style.Gap(6)).Children(func() {
			a.statsCalendarMonths(jan, offset, columns)
			if i := a.statsCalendar(values, offset, columns); i >= 0 {
				note = Tf("%s · %s", jan.AddDate(0, 0, i-offset).Format(time.DateOnly), statsBarDuration(values[i]))
			}
		})
		// 标题先占位，命中后再填内容；格子和读数在同一帧切换。
		header.Children(func() { a.statsCardTitle(T("Listening Calendar"), note) })
		ui.Row().Style(style.Align(style.Center), style.Gap(4), style.Justify(style.End)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Less")).Style(style.FontSize(10), style.TextColor(a.pal.muted))
			for level := 0; level < 5; level++ {
				// TODO(mygo 1.0): .Background(a.calendarFill(level)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(9), style.Height(9), style.Radius(2), style.Background(a.calendarFill(level)))
			}
			// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
			// TODO(mygo 1.0): .LeftPercent(left) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.LeftPercent(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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

func (a *app) statsCalendar(values []int64, first, columns int) int {
	maxDay := maxInt64(values)
	grid := ui.Box().Style(style.Height(96)).Label(T("Daily duration"))
	hot := -1
	// TODO(mygo 1.0): PointerPosition is gone: .OnPointerMove(func(x, y float32) { … }), or X and Y of .OnPointer's ui.PointerEvent
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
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
				p.Border(cell, a.pal.text, 1.75, 2)
			}
		}
	})
	return hot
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
		a.statsBars(T("Time of Day"), Tf("Peak at %d:00", peak), hours, labels, 72, 12)
	})
}

func (a *app) statsSongsCard(key string, items []statsRowItem) {
	if len(items) == 0 {
		return
	}
	a.statsCard(key, func() {
		a.statsCardTitleExtra(T("Most Played"), "", func() { a.statsSortChips() })
		items = sortStatsRows(items, a.statsPage.sortByPlays)
		ui.Column().Children(func() {
			for i, item := range items[:min(10, len(items))] {
				if i > 0 {
					// TODO(mygo 1.0): .Background(a.pal.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Height(1), style.Background(a.pal.hairline))
				}
				a.statsSongRow(key+strconv.Itoa(i), i, item)
			}
		})
	})
}

// 只移动行内文字，不移动命中区，避免指针停在边缘时明暗来回闪。
func statsRankHover(row ui.Element, tint style.Color) {
	c := ui.Current()
	hot := row.Hovered()
	if hot {
		row.Style(style.Radius(6)).Background(tint)
	}
	if !c.Preferences().ReduceMotion {
		row.Style(style.Padding(0, 0, 0, 3*row.AnimateTo("indent", b2f(hot), ui.Animation{Duration: 130 * time.Millisecond})))
	}
}

func (a *app) statsSongRow(key string, index int, item statsRowItem) {
	p := a.pal
	row := ui.Row().Key(key).Style(style.Height(54), style.Gap(10), style.Align(style.Center))
	statsRankHover(row, p.hover)
	if item.ID != "" && item.Source != "" {
		row.OnClick(func() { a.playStatsSong(item) })
	}
	row.Children(func() {
		rank := p.muted
		if index == 0 {
			rank = p.accent
		}
		// TODO(mygo 1.0): .TextColor(rank) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(Tf("%02d", index+1)).Style(style.Width(24), style.FontSize(15), style.FontWeight(700), style.FontFeatures("tnum"), style.TextColor(rank))
		a.cover(item.Cover, 80, 36, 6)
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			ui.Text(item.Name).Style(style.FontSize(15), style.FontWeight(650), style.SingleLine(true))
			if item.Artist != "" {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(item.Artist).Style(style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true))
			}
		})
		if item.Plays > 0 {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(pluralPlays(item.Plays)).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
		}
		if item.Ms > 0 {
			ui.Text(formatListenDuration(item.Ms)).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true))
		}
	})
}

func (a *app) statsArtistsCard(key string, items []statsRowItem) {
	if len(items) == 0 {
		return
	}
	a.statsCard(key, func() {
		a.statsCardTitle(T("Top Artists"), "")
		// TODO(mygo 1.0): .Columns(a.statsShelfColumns(len(items))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Columns(style.Repeat(a.statsShelfColumns(len(items)), style.Fr(1))), style.Gap(10)).Children(func() {
			for i, item := range items[:min(6, len(items))] {
				// TODO(mygo 1.0): statsShelfTile no longer takes a context: give the key to the element it makes with .Key
				card := a.statsShelfTile().Style(style.Direction(style.Vertical), style.Padding(14), style.Gap(5))
				if item.ID != "" && item.Source != "" {
					card.OnClick(func() { a.openStatsArtist(item) })
				}
				card.Children(func() {
					ui.Row().Style(style.Align(style.Center), style.Gap(9)).Children(func() {
						if item.Cover != "" {
							a.cover(item.Cover, 96, 34, 17)
						} else {
							// TODO(mygo 1.0): .Background(a.pal.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(style.Width(34), style.Height(34), style.Radius(17), style.Align(style.Center), style.Justify(style.Center), style.Background(a.pal.hover)).Children(func() {
								// TODO(mygo 1.0): .TextColor(a.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(initialLetter(item.Name)).Style(style.FontSize(14), style.FontWeight(700), style.TextColor(a.pal.accent))
							})
						}
						ui.Text(item.Name).Style(style.Shrink(1), style.MinWidth(0), style.FontSize(15), style.FontWeight(650), style.SingleLine(true))
					})
					if item.Ms > 0 {
						// TODO(mygo 1.0): .TextColor(a.pal.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(formatListenDuration(item.Ms)).Style(style.FontSize(13), style.TextColor(a.pal.text))
					}
					if item.Plays > 0 {
						// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(pluralPlays(item.Plays)).Style(style.FontSize(12), style.TextColor(a.pal.muted))
					}
				})
			}
		})
	})
}

// 外层保留原来的命中区；只抬起内层，不挤动相邻卡片。
func (a *app) statsShelfTile() ui.Element {
	c := ui.Current()
	slot := ui.Column()
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hot := slot.Hovered()
	var tile ui.Element
	slot.Children(func() {
		// TODO(mygo 1.0): .Background(a.pal.sidebar) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		tile = ui.Box().Style(style.Grow(1), style.Radius(10), style.Background(a.pal.sidebar))
	})
	if hot {
		tile.Style(style.Background(a.pal.sidebar.Mix(a.pal.accent, 0.08)))
	}
	if !c.Preferences().ReduceMotion {
		// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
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

func (a *app) statsShelfColumns(count int) int {
	return min(count, max(1, min(3, int(a.pageWidth()-40)/180)))
}

func (a *app) statsAlbumsCard(key string, items []statsRowItem) {
	if len(items) == 0 {
		return
	}
	a.statsCard(key, func() {
		a.statsCardTitle(T("Top Albums"), "")
		// TODO(mygo 1.0): .Columns(a.statsShelfColumns(len(items))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Columns(style.Repeat(a.statsShelfColumns(len(items)), style.Fr(1))), style.Gap(10)).Children(func() {
			for i, item := range items[:min(6, len(items))] {
				// TODO(mygo 1.0): statsShelfTile no longer takes a context: give the key to the element it makes with .Key
				card := a.statsShelfTile().Style(style.Direction(style.Horizontal), style.Padding(9), style.Gap(10), style.Align(style.Center))
				if item.ID != "" && item.Source != "" {
					card.OnClick(func() { a.openStatsAlbum(item) })
				}
				card.Children(func() {
					a.cover(item.Cover, 96, 46, 6)
					ui.Column().Style(style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(item.Name).Style(style.FontSize(14), style.FontWeight(650), style.SingleLine(true))
						if item.Artist != "" {
							// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(item.Artist).Style(style.FontSize(12), style.TextColor(a.pal.muted), style.SingleLine(true))
						}
						// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(formatListenDuration(item.Ms)).Style(style.FontSize(12), style.TextColor(a.pal.muted))
					})
				})
			}
		})
	})
}

func (a *app) statsSourcesCard(items []statsSourceItem, total int64) {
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
					ui.Text(item.Name).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true), style.FontSize(13))
					// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(Tf("%d%% · %s", int(frac*100+0.5), formatListenDuration(item.Ms))).Style(style.FontSize(12), style.TextColor(a.pal.muted))
				})
				// TODO(mygo 1.0): .Background(a.pal.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Height(5), style.Radius(3), style.Background(a.pal.hover)).Children(func() {
					// TODO(mygo 1.0): .Background(a.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Width(style.Percent(frac*100)), style.Height(5), style.Radius(3), style.Background(a.pal.accent))
				})
			})
		}
	})
}

func (a *app) statsEmptyPanel() {
	a.statsCard("stats-empty", func() {
		ui.Column().Style(style.Gap(6), style.Padding(24, 0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.pal.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconCharts).Style(style.Width(28), style.Height(28), style.TextColor(a.pal.faint))
			ui.Text(T("No listening history yet")).Style(style.FontSize(15), style.FontWeight(650), style.Margin(4, 0, 0, 0))
			// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Play a few songs and they will show up here")).Style(style.FontSize(12), style.TextColor(a.pal.muted))
		})
	})
}

func (a *app) statsLoadingPanel() {
	a.statsCard("stats-loading", func() {
		ui.Column().Style(style.Gap(12), style.Padding(28, 0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Spinner().Style(style.FontSize(18), style.TextColor(a.pal.accent)).Label(T("Loading listening stats"))
			// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Loading listening stats")).Style(style.FontSize(12), style.TextColor(a.pal.muted))
		})
	})
}

func (a *app) statsErrorPanel(message string, retry func()) {
	a.statsCard("stats-error", func() {
		ui.Column().Style(style.Gap(12), style.Padding(12, 0)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(message).Style(style.FontSize(13), style.TextColor(a.pal.muted))
			ui.Button(T("Retry")).Key("stats-retry").OnClick(retry)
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

func (a *app) statsBars(title, note string, values []int64, labels []string, height float32, at int) {
	p := a.pal
	header := ui.Column()
	hot := statsPlot(values, labels, height, at, p.accent, p.accent.Mix(p.bg, 0.42), p.hairline, p.muted)
	if hot != "" {
		note = hot
	}
	header.Children(func() { a.statsCardTitle(title, note) })
}

// 柱子共用一个进度，命中范围按整列算，零时长也能读数。
func statsPlot(values []int64, labels []string, height float32, at int, strong, normal, grid, dim style.Color) string {
	c := ui.Current()
	if len(values) == 0 {
		return ""
	}
	maxValue := maxInt64(values)
	plot := ui.Row().Style(style.Height(height))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	seen := ui.Local(plot, "entered", func() bool { return false })
	if !*seen {
		// TODO(mygo 1.0): .InView takes ui.InViewOptions{Amount, Margin} and returns a ui.Reader[bool] in 1.0: read it with Get in a binding
		*seen = c.Preferences().ReduceMotion || plot.InView()
	}
	// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
	progress := plot.AnimateTo("grow", b2f(*seen), ui.Animation{Duration: 380 * time.Millisecond})
	hot := -1
	// TODO(mygo 1.0): PointerPosition is gone: .OnPointerMove(func(x, y float32) { … }), or X and Y of .OnPointer's ui.PointerEvent
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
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
			cell := ui.Column().Key(i).Style(style.Height(height), style.Basis(0), style.Grow(1), style.MinWidth(0), style.Justify(style.End), style.Align(style.Center))
			if i == hot {
				fill = strong
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
				cell.Style(style.Radius(4)).Background(strong.Alpha(0.12))
			}
			phase := clamp01(progress*1.3 - 0.3*float32(i)/float32(max(1, len(values)-1)))
			cell.Label(Tf("%s · %s", labels[i], statsBarDuration(value))).Children(func() {
				// TODO(mygo 1.0): .Height(2 + (h-2)*phase) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(style.Percent(62)), style.MaxWidth(30), style.Height(2+(h-2)*phase), style.Background(fill), style.Radius(4, 4, 0, 0))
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
			if len(labels) > 3 && len(label) > 5 && i != 0 && i != len(labels)-1 {
				continue
			}
			tick := ui.Text(label).Style(style.Position(style.Absolute), style.FontSize(11), style.TextColor(dim), style.SingleLine(true))
			switch {
			case i == 0 && len(labels) > 7:
				// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
				tick.Left(0)
			case i == len(labels)-1 && len(labels) > 7:
				// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
				tick.Right(0)
			default:
				// TODO(mygo 1.0): transforms are attributes in 1.0 (s.TranslatePercent(x, y)), animated with ui.Animate(…)
				// TODO(mygo 1.0): .LeftPercent is an attribute now: put s.LeftPercent(…) in the element's Style, given a signal or a function of the state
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

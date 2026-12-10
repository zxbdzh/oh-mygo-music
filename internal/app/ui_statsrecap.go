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
}

func (a *app) openStatsRecap(period playStatsPeriod) {
	all, _ := readPlayStats()
	from, to := playStatsRange(period, time.Now())
	a.statsRecap = statsRecapState{period: period, data: buildStatsRecap(all, from, to)}
	src := a.route.src
	if src == "" {
		src = a.library.id
	}
	a.open(route{page: pageStatsRecap, src: src})
}

// 回顾页固定深色，不跟应用主题走：它是一张故事页，不是日常工具页。
func (a *app) statsRecapPage(c *ui.Context) {
	ink := ui.Hex("#F5F8FF")
	dim := ink.Alpha(0.6)
	card := ui.RGBA(255, 255, 255, 0.06)
	accent := ui.Hex("#E85A5F")
	d := a.statsRecap.data
	top, bottom := a.insets(c)
	ui.Scroll(c.Key(a.route)).TrackScroll(&a.pageScroll).Grow(1).Background(ui.Hex("#0B1422")).
		Padding(top+18, 40, bottom+40, 40).Children(func() {
		ui.Column(c.Key("recap")).MaxWidth(760).Gap(28).Children(func() {
			if d.Sum.Plays == 0 {
				ui.Column(c).Gap(6).Padding(40, 0).Children(func() {
					ui.Text(c, T("No listening history yet")).FontSize(16).FontWeight(650).TextColor(ink)
					ui.Text(c, T("Play a few songs and they will show up here")).FontSize(12).TextColor(dim)
				})
				return
			}

			ui.Column(c).Gap(6).Children(func() {
				ui.Text(c, a.statsRecapTitleFor(a.statsRecap.period)).FontSize(13).FontWeight(600).TextColor(accent).LetterSpacing(0.8)
				a.recapNumber(c, d.Sum.TotalMs, ink)
				ui.Text(c, Tf("%d plays · %d songs · %d artists", d.Sum.Plays, d.Sum.Songs, d.Sum.Artists)).
					FontSize(14).TextColor(dim)
			})

			ui.Grid(c).Columns(2).Gap(10).Children(func() {
				metrics := []statsHeroMetric{
					{T("Active Days"), pluralDays(d.Sum.ActiveDays)},
					{T("Longest Streak"), pluralDays(d.LongestStreak)},
					{T("New to You"), Tf("%d songs", d.FirstTime)},
					{T("Most Played Song"), a.recapMostPlayed(d.Sum)},
				}
				for i, metric := range metrics {
					ui.Column(c.Key(i)).Padding(18).Radius(14).Gap(5).Background(card).Children(func() {
						ui.Text(c, metric.label).FontSize(11).TextColor(dim)
						ui.Text(c, metric.value).FontSize(21).FontWeight(700).TextColor(ink).SingleLine()
					})
				}
			})

			a.recapTop(c, T("Most Played"), a.recapSongs(d.Sum, 5), ink, dim, accent)
			a.recapTop(c, T("Top Artists"), a.recapArtists(d.Sum, 5), ink, dim, accent)

			ui.Column(c).Gap(14).Children(func() {
				a.recapSectionTitle(c, T("Listening Trend"), ink)
				values, labels, at := statsChartData(d.Sum, a.statsRecap.period, time.Now())
				a.recapBars(c, values, 110, accent, ink)
				a.recapAxis(c, labels, at, dim)
			})

			ui.Column(c).Gap(14).Children(func() {
				peak := 0
				for i, ms := range d.Sum.Hourly {
					if ms > d.Sum.Hourly[peak] {
						peak = i
					}
				}
				a.recapSectionTitle(c, T("Time of Day"), ink)
				a.recapBars(c, d.Sum.Hourly, 70, accent, ink)
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Text(c, Tf("Peak at %d:00", peak)).FontSize(11).TextColor(dim)
					ui.Spacer(c)
					ui.Text(c, "0:00 / 12:00 / 23:00").FontSize(11).TextColor(dim)
				})
			})

			ui.Row(c).Children(func() {
				if ui.Button(c.Key("recap-share"), T("Save Share Card")).Clicked() {
					a.saveStatsShareCard(a.statsRecap.period, d)
				}
			})

			if night := d.LatestNight; night != nil {
				ui.Column(c).Padding(20).Radius(16).Gap(8).Background(card).Children(func() {
					ui.Text(c, T("Latest Night")).FontSize(11).TextColor(dim)
					ui.Row(c).AlignItems(ui.Center).Gap(14).Children(func() {
						ui.Text(c, night.At.Format("15:04")).FontSize(32).FontWeight(750).TextColor(accent).FontFeatures("tnum")
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
							ui.Text(c, night.Title).FontSize(15).FontWeight(650).TextColor(ink).SingleLine()
							if night.Artist != "" {
								ui.Text(c, night.Artist).FontSize(12).TextColor(dim).SingleLine()
							}
							ui.Text(c, night.At.Format("2006-01-02")).FontSize(11).TextColor(dim)
						})
					})
				})
			}
		})
	})
}

// 分享图不依赖窗口：同一个卡片在无头测试里也能生成。
func (a *app) saveStatsShareCard(period playStatsPeriod, d playStatsRecap) {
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
	peak := 0
	for i, ms := range d.Sum.Hourly {
		if ms > d.Sum.Hourly[peak] {
			peak = i
		}
	}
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
	data, err := sharecard.RenderStats(card)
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

func (a *app) recapSectionTitle(c *ui.Context, title string, ink ui.Color) {
	ui.Text(c, title).FontSize(16).FontWeight(700).TextColor(ink).LetterSpacing(-0.2)
}

func (a *app) recapMostPlayed(sum playStatsSum) string {
	best := playStatsTop{}
	for _, item := range sum.TopSongs {
		if item.Plays > best.Plays {
			best = item
		}
	}
	if best.Plays == 0 {
		return "—"
	}
	return Tf("%s · %s", best.Name, pluralPlays(best.Plays))
}

func (a *app) recapSongs(sum playStatsSum, limit int) []statsRowItem {
	items := make([]statsRowItem, 0, len(sum.TopSongs))
	for _, item := range sum.TopSongs {
		if len(items) == limit {
			break
		}
		items = append(items, statsRowItem{Name: item.Name, Cover: item.Cover, Plays: item.Plays, Ms: item.Ms})
	}
	return items
}

func (a *app) recapArtists(sum playStatsSum, limit int) []statsRowItem {
	items := make([]statsRowItem, 0, len(sum.TopArtists))
	for _, item := range sum.TopArtists {
		if len(items) == limit {
			break
		}
		items = append(items, statsRowItem{Name: item.Name, Plays: item.Plays, Ms: item.Ms})
	}
	return items
}

func (a *app) recapTop(c *ui.Context, title string, items []statsRowItem, ink, dim ui.Color, accent ui.Color) {
	if len(items) == 0 {
		return
	}
	ui.Column(c).Gap(12).Children(func() {
		a.recapSectionTitle(c, title, ink)
		for i, item := range items {
			ui.Row(c.Key(title + strconv.Itoa(i))).Height(42).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, strconv.Itoa(i+1)).Width(20).FontSize(12).FontWeight(700).TextColor(accent)
				ui.Text(c, item.Name).Grow(1).Shrink(1).MinWidth(0).SingleLine().FontSize(14).FontWeight(600).TextColor(ink)
				if item.Plays > 0 {
					ui.Text(c, pluralPlays(item.Plays)).FontSize(12).TextColor(dim).SingleLine()
				}
				if item.Ms > 0 {
					ui.Text(c, formatListenDuration(item.Ms)).FontSize(12).TextColor(dim).SingleLine()
				}
			})
		}
	})
}

func (a *app) recapBars(c *ui.Context, values []int64, height float32, accent, ink ui.Color) {
	maxValue := maxInt64(values)
	ui.Box(c).Height(height).Draw(func(p *ui.Painter, r ui.Rect) {
		for _, at := range []float32{0, 0.5, 1} {
			p.Fill(ui.Rect{X: r.X, Y: r.Y + at*height, W: r.W, H: 1}, ink.Alpha(0.08), 0)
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
						ui.Box(c).WidthPercent(62).MaxWidth(24).Height(2).Radius(1).Background(ink.Alpha(0.08))
						return
					}
					fill := accent.Alpha(0.35)
					if value == maxValue {
						fill = accent
					}
					ui.Box(c).WidthPercent(62).MaxWidth(24).Height(bar).Radius(4, 4, 0, 0).Background(fill)
				})
			}
		})
	})
}

func (a *app) recapAxis(c *ui.Context, labels []string, at int, dim ui.Color) {
	if len(labels) == 0 {
		return
	}
	ui.Row(c).Gap(10).AlignItems(ui.Baseline).Children(func() {
		ui.Text(c, labels[0]).FontSize(11).TextColor(dim)
		ui.Spacer(c)
		if at > 0 && at < len(labels)-1 {
			ui.Text(c, labels[at]).FontSize(11).TextColor(dim)
			ui.Spacer(c)
		}
		ui.Text(c, labels[len(labels)-1]).FontSize(11).TextColor(dim)
	})
}

package app

import (
	"fmt"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
)

func (a *app) historyRows(lib *library, n int) {
	tracks := a.historyFor(lib)
	if len(tracks) == 0 {
		hintLine(T("No listening history yet"))
	}
	for i := range min(n, len(tracks)) {
		tr := &tracks[i]
		if at := a.recentAt[trackKey{lib.id, tr.ID}]; !at.IsZero() {
			hintLine(at.Local().Format("01-02 15:04"))
		}
		a.hintTrack(tr, true)
	}
}

func (a *app) libraryHint(anchor ui.Element, lib *library, label string, page pageKind) {
	a.discoveryHint(anchor, label, func() {
		a.pageRev.Get()
		a.likesRev.Get()
		ui.Text(label).Style(s.FontSize(14), s.FontWeight(600))
		if page == pageRecent {
			history := a.historyFor(lib)
			if len(history) == 0 {
				hintLine(T("No listening history yet"))
				return
			}
			hintLine(i18n.Songs(len(history)))
			var last time.Time
			for _, tr := range history {
				if at := a.recentAt[trackKey{lib.id, tr.ID}]; at.After(last) {
					last = at
				}
			}
			if !last.IsZero() {
				hintLine(T("Last played") + "  ·  " + last.Local().Format("01-02 15:04"))
			}
			return
		}
		list, pg := lib.likedList, lib.likedPaged
		switch {
		case lib.signedOut():
			hintLine(T("Sign in required"))
			return
		case pg.total > len(list):
			hintLine(Tf("Loaded %d / %d songs", len(list), pg.total))
		case pg.loaded && !pg.more:
			hintLine(i18n.Songs(len(list)))
		case len(list) > 0:
			hintLine(Tf("Loaded: %s", i18n.Songs(len(list))))
		default:
			hintLine(T("No cached results"))
		}
	})
}

// 基于柱子的实际日历区间同比，不能拿相邻的柱子或上一年的 3 月 1 日代替闰日。
func trendDetail(events []playStatsEvent, period playStatsPeriod, now time.Time, index int, label string) (string, string) {
	from, _ := playStatsRange(period, now)
	var to time.Time
	switch period {
	case playStatsToday:
		to = from.AddDate(0, 0, 1)
	case playStatsWeek, playStatsMonth:
		from = from.AddDate(0, 0, index)
		to = from.AddDate(0, 0, 1)
	case playStatsYear:
		from = from.AddDate(0, index, 0)
		to = from.AddDate(0, 1, 0)
	default:
		layout := "2006-01"
		if len(label) == 4 {
			layout = "2006"
		}
		var err error
		from, err = time.ParseInLocation(layout, label, now.Location())
		if err != nil {
			return "", ""
		}
		to = from.AddDate(0, 1, 0)
		if layout == "2006" {
			to = from.AddDate(1, 0, 0)
		}
	}
	last := from.AddDate(-1, 0, 0)
	end := to.AddDate(-1, 0, 0)
	if period == playStatsToday || period == playStatsWeek || period == playStatsMonth {
		end = last.AddDate(0, 0, 1)
	}
	cutoff := now.AddDate(-1, 0, 0)
	var current, previous, most int64
	var song, change string
	bySong := map[string]int64{}
	for _, ev := range events {
		at := ev.At.In(now.Location())
		if period == playStatsToday && at.Hour() != index {
			continue
		}
		if !at.Before(from) && at.Before(to) {
			current += ev.Heard
			key := ev.songKey()
			bySong[key] += ev.Heard
			if bySong[key] > most && ev.Title != "" {
				most, song = bySong[key], ev.Title
			}
		} else if !at.Before(last) && at.Before(end) && last.Day() == from.Day() && !at.After(cutoff) {
			previous += ev.Heard
		}
	}
	if previous > 0 {
		change = fmt.Sprintf("%+.1f%%", 100*float64(current-previous)/float64(previous))
	}
	return song, change
}

func (a *app) trendHint(values []int64, labels []string, period playStatsPeriod, now time.Time) func(ui.Element, int) {
	peak := slices.Index(values, maxInt64(values))
	return func(cell ui.Element, i int) {
		label := Tf("%s · %s", labels[i], statsBarDuration(values[i]))
		a.discoveryHint(cell, label, func() {
			ui.Text(label).Style(s.FontSize(14), s.FontWeight(600))
			if peak >= 0 && values[peak] > 0 {
				hintLine(Tf("Peak: %s", labels[peak]+"  ·  "+statsBarDuration(values[peak])))
			}
			song, change := trendDetail(a.statsPage.events, period, now, i, labels[i])
			if change != "" {
				hintLine(Tf("Compared with last year: %s", change))
			}
			if song != "" {
				hintLine(Tf("Most listened: %s", song))
			}
		})
	}
}

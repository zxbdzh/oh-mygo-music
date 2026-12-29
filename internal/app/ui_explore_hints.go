package app

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 与「最近播放」共用一次读盘；总计不能受最近播放的条数上限影响。
type listenTotal struct {
	first time.Time
	plays int
	ms    int64
}

func countListen(totals map[trackKey]listenTotal, ev playStatsEvent) {
	if ev.Source == "" || ev.TrackID == "" || ev.Heard <= 0 {
		return
	}
	key := trackKey{ev.Source, ev.TrackID}
	v := totals[key]
	if v.first.IsZero() || !ev.At.IsZero() && ev.At.Before(v.first) {
		v.first = ev.At
	}
	v.plays++
	v.ms += ev.Heard
	totals[key] = v
}

func (a *app) languageHint(tr *music.Track, original, roman, translation string) {
	layers, _ := a.playbackLayers(tr)
	lines := [3]string{original, roman, translation}
	var shown []string
	for _, k := range layers.Order {
		line := lines[k]
		if layers.Hidden[k] || line == "" || slices.Contains(shown, line) {
			continue
		}
		shown = append(shown, line)
		if k == originalLayer {
			ui.Text(line).Style(s.FontSize(15), s.FontWeight(600), s.MaxLines(3))
		} else {
			ui.Text(line).Style(s.FontSize(13), s.TextColor(darkPalette.muted), s.MaxLines(2))
		}
	}
}

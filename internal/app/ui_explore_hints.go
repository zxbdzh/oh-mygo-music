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
	last  time.Time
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
	// 记录可能乱序写入；上次播放取最大时间，不靠最后一条。
	if ev.At.After(v.last) {
		v.last = ev.At
	}
	v.plays++
	v.ms += ev.Heard
	totals[key] = v
}

// dossierListening 是档案页的本机收听回顾：只报这台设备实际结算过的次数和上次时间，
// 不冒充平台总数；历史关闭、节目、缺 ID、非当前音源或没有记录时不给任何文字。
func (a *app) dossierListening(tr music.Track) string {
	if a.settings.PlayStatsOff || tr.ID == "" || tr.ShowID != "" || a.library == nil || tr.Source != a.library.id {
		return ""
	}
	total, ok := a.listenTotals[trackKey{tr.Source, tr.ID}]
	if !ok || total.plays <= 0 || total.last.IsZero() {
		return ""
	}
	return Tf("%d plays", total.plays) + "  ·  " + T("Last played") + "  ·  " +
		total.last.Local().Format("01-02 15:04") + "  ·  " + T("On this device only")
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

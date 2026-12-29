package app

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// 定时按墙钟走，曲长按倍速换算。只看已排好的自然连播，不调用 Next 或触发电台补歌。
func (a *app) sleepForecast() (*music.Track, time.Duration) {
	pl := a.pl
	if !a.sleep.active || !pl.Playing() || pl.Remote() || pl.LineLoop().Lines > 0 || pl.Current() == nil {
		return nil, 0
	}
	left, until := a.listeningLeft(), a.sleepRemaining()
	if left <= 0 {
		return nil, 0
	}
	if left > until {
		return pl.Current(), left
	}
	if pl.StopAfterTrack() || a.settings.CrossfadeEnabled || a.settings.AutoMixEnabled {
		return nil, 0
	}
	speed := max(.5, a.currentSpeed())
	if pl.Repeat() == player.RepeatOne {
		d := time.Duration(float64(pl.Duration()) / speed)
		if d > 0 {
			return pl.Current(), left + ((until-left)/d+1)*d
		}
		return nil, 0
	}
	order, at := pl.PlayOrder()
	if at < 0 || at >= len(order) {
		return nil, 0
	}
	queue := pl.Queue()
	// 列表循环最多看两轮：第一轮得到周期，跳过整轮后再定位目标。
	start := left
	for i := 1; i <= len(order)*2; i++ {
		if at+i >= len(order) && (pl.Repeat() != player.RepeatAll || pl.Radio() != "") {
			break
		}
		tr := &queue[order[(at+i)%len(order)]]
		if tr.Duration <= 0 || tr.Unavailable || tr.StartAt > 0 {
			return nil, 0
		}
		left += time.Duration(float64(tr.Length()) / speed)
		if left > until {
			return tr, left
		}
		if i == len(order) && left > start {
			period := left - start
			left += (until - left) / period * period
		}
	}
	return nil, 0
}

func (a *app) shuffleHint(button ui.Element, status string) {
	label := Tf("%s · %s", T("Shuffle"), status)
	a.discoveryHint(button, label, "", func() {
		a.ps.queueRev.Get()
		a.ps.track.Get()
		ui.Text(label).Style(s.FontWeight(600), s.FontSize(13))
		order, at := a.pl.PlayOrder()
		if !a.pl.Shuffle() || at < 0 {
			hintLine(T("Order is drawn when enabled"))
			return
		}
		if at+1 >= len(order) {
			hintLine(T("End of queue"))
			return
		}
		hintLine(T("Up Next"))
		for _, i := range order[at+1 : min(at+4, len(order))] {
			a.hintTrack(&a.pl.Queue()[i], true)
		}
		if a.pl.ReshuffleOnSwitch() {
			hintLine(T("Reshuffle on Song Change"))
		}
	})
}

func (a *app) membershipHint(anchor ui.Element, lib *library, pl music.Playlist, tracks []music.Track) {
	a.discoveryHint(anchor, pl.Name, pl.ImageURL, func() {
		lib.membersRev.Get()
		ui.Text(pl.Name).Style(s.FontWeight(600), s.FontSize(14), s.MaxLines(2))
		count := 0
		var names []string
		for i := range tracks {
			if playlistHasTracks(lib, pl, tracks[i:i+1]) {
				count++
				if len(names) < 3 {
					names = append(names, tracks[i].Name)
				}
			}
		}
		if count > 0 {
			hintLine(Tf("Already in playlist: %d / %d", count, len(tracks)))
			for _, name := range names {
				hintLine(name)
			}
		}
		if count < len(tracks) {
			if lib.membership(pl.ID).complete() {
				hintLine(Tf("Not in playlist: %d", len(tracks)-count))
			} else {
				hintLine(T("Playlist not fully checked"))
			}
		}
	})
}

// 只比较这次联搜已返回的同名同歌手结果；不是人工关联，不合并曲目。
func (a *app) sourceComparison(tr *music.Track) {
	cs := a.cross
	if !a.settings.SearchAll || cs == nil || cs.query != a.route.query || cs.kind != music.SearchTracks || cs.epoch != a.crossEpoch {
		return
	}
	stem, _ := playbackTitle(tr.Name)
	n := 0
	for _, g := range cs.groups {
		if g.lib.id == tr.Source || !a.libraryCurrent(g.lib, g.epoch) {
			continue
		}
		for i := range g.res.Tracks {
			x := &g.res.Tracks[i]
			name, tag := playbackTitle(x.Name)
			if !strings.EqualFold(name, stem) || !sameArtists(x.Artists, tr.Artists) {
				continue
			}
			if n == 0 {
				ui.Text(T("Other sources")).Style(s.FontSize(12), s.FontWeight(600))
			}
			info := g.lib.name()
			if tag != "" {
				info += "  ·  " + tag
			}
			if x.Duration > 0 {
				info += "  ·  " + clock(x.Length())
			}
			hintLine(info + "  ·  " + a.searchQualities(x))
			n++
			break
		}
		if n == 3 {
			break
		}
	}
}

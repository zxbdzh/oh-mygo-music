package app

import (
	"fmt"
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

func (a *app) listeningHint(lib *library, tr *music.Track) {
	if lib == nil || tr.Source != "" && tr.Source != lib.id || a.settings.PlayStatsOff {
		return
	}
	v := a.listenTotals[trackKey{lib.id, tr.ID}]
	if v.plays == 0 {
		return
	}
	if !v.first.IsZero() {
		hintLine(Tf("First heard here: %s", v.first.Local().Format(time.DateOnly)))
	}
	hintLine(pluralPlays(v.plays) + "  ·  " + formatListenDuration(v.ms))
}

func (a *app) albumSamples(lib *library, tracks []music.Track) []music.Track {
	if a.settings.PlayStatsOff || a.listenTotals == nil || len(tracks) == 0 {
		return tracks
	}
	heard := 0
	var unplayed []music.Track
	for _, tr := range tracks {
		if tr.ID == "" || tr.Source != "" && tr.Source != lib.id {
			return tracks
		}
		if a.listenTotals[trackKey{lib.id, tr.ID}].plays > 0 {
			heard++
		} else if len(unplayed) < 3 {
			unplayed = append(unplayed, tr)
		}
	}
	hintLine(Tf("Heard here: %d / %d", heard, len(tracks)))
	ui.Box().Style(s.Height(3), s.Radius(2), s.Background(white.Alpha(.16))).Children(func() {
		ui.Box().Style(s.Width(s.Percent(100*float32(heard)/float32(len(tracks)))), s.Height(3), s.Radius(2), s.Background(white))
	})
	// 已经听过一部分时，曲目区直接列还没听的歌，不再重复两遍歌名。
	if heard > 0 && len(unplayed) > 0 {
		hintLine(T("Not heard here"))
		return unplayed
	}
	return tracks
}

// 复用同一音源中明确署名的合作曲目，不能仅凭两个名字的子串重合。
func (a *app) collaborations(lib *library, tr *music.Track) []music.Track {
	if lib == nil || len(artistSet(tr.Artists)) < 2 || tr.Source != "" && tr.Source != lib.id {
		return nil
	}
	var out []music.Track
	add := func(list []music.Track, scoped bool) {
		for i := range list {
			if len(out) == 2 {
				return
			}
			x := &list[i]
			if x.ID == "" || x.ID == tr.ID || x.Source != lib.id && !(scoped && x.Source == "") || len(out) > 0 && out[0].ID == x.ID {
				continue
			}
			if sameArtists(x.Artists, tr.Artists) {
				out = append(out, *x)
			}
		}
	}
	if d := lib.albums[tr.Album.ID]; d != nil && d.album != nil {
		add(d.album.Tracks, true)
	}
	if a.route.page == pagePlaylist && a.library == lib {
		if pl := lib.playlists[a.route.id]; pl != nil {
			add(pl.Tracks, true)
		}
	}
	for _, artist := range tr.Artists {
		if d := lib.artists[artist.ID]; d != nil && d.page != nil {
			add(d.page.HotTracks, true)
			add(d.page.Tracks, true)
		}
	}
	add(a.pl.Queue(), false)
	add(a.recentTracks, false)
	return out
}

// 只有完整、同账号的成员集合才能参与比较；缺页不是没有重合。
func previewMembers(lib *library, pl *music.Playlist) map[string]bool {
	if row := lib.membership(pl.ID); row != nil {
		if !row.complete() || row.Pending != nil || lib.locations.refresh[pl.ID] {
			return nil
		}
		return row.IDs
	}
	tracks, total := pl.Tracks, pl.TrackCount
	if lib.neteaseLikedPlaylist(pl.ID) {
		if !lib.likedComplete() {
			return nil
		}
		tracks, total = lib.likedList, len(lib.likedList)
	} else if d := lib.playlists[pl.ID]; d != nil {
		tracks, total = d.Tracks, max(total, d.TrackCount)
	}
	if total <= 0 || len(tracks) != total {
		return nil
	}
	ids := make(map[string]bool, total)
	for _, tr := range tracks {
		if tr.ID == "" || tr.Source != "" && tr.Source != lib.id {
			return nil
		}
		ids[tr.ID] = true
	}
	return ids
}

func playlistOverlap(lib *library, pl *music.Playlist) (string, int, int) {
	base := previewMembers(lib, pl)
	if len(base) == 0 {
		return "", 0, 0
	}
	var name string
	best, union := 0, 1
	for i := range lib.mine {
		other := &lib.mine[i]
		if other.ID == pl.ID || other.ID == "" {
			continue
		}
		x, y := base, previewMembers(lib, other)
		if len(x) > len(y) {
			x, y = y, x
		}
		shared := 0
		for id := range x {
			if y[id] {
				shared++
			}
		}
		// 用交集除以并集，避免极小的子集总是占据第一名。
		n := len(x) + len(y) - shared
		if shared*union > best*n {
			name, best, union = other.Name, shared, n
		}
	}
	return name, best, union
}

func (a *app) overlapHint(lib *library, pl *music.Playlist) {
	if lib.signedOut() {
		return
	}
	if name, shared, total := playlistOverlap(lib, pl); shared > 0 {
		hintLine(Tf("Overlap with %s: %s", name, fmt.Sprintf("%d / %d  ·  %.0f%%", shared, total, 100*float64(shared)/float64(total))))
	}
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

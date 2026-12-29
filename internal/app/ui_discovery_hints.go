package app

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

func (a *app) discoveryHint(anchor ui.Element, title, cover string, draw func(), beside ...ui.Element) {
	hoverTip(a, anchor, title, func(panel ui.Element) {
		a.previewPanel(panel, beside...)
		a.musicTint(panel, cover)
		panel.Style(s.Width(hintWidth(290)), s.Gap(6))
		ui.Dynamic(draw)
	})
}

// 同名不等于同一首歌；只比较歌手一致的已载入版本，未标版本不猜录音室版。
func (a *app) versionRows(tr *music.Track) []music.Track {
	stem, _ := playbackTitle(tr.Name)
	rows := []music.Track{*tr}
	add := func(list []music.Track) {
		for i := range list {
			if len(rows) == 4 {
				return
			}
			x := &list[i]
			if !strings.HasPrefix(x.Name, stem) || x.Name == tr.Name {
				continue
			}
			name, _ := playbackTitle(x.Name)
			if name != stem || !sameArtists(tr.Artists, x.Artists) {
				continue
			}
			duplicate := false
			for _, row := range rows {
				if row.Name == x.Name {
					duplicate = true
				}
			}
			if !duplicate {
				rows = append(rows, *x)
			}
		}
	}
	if d := a.alternatives; d != nil && a.alternativesCurrent(d) {
		add([]music.Track{d.seed})
		add(d.tracks)
	}
	if d := a.searches[a.route]; d != nil && !a.settings.SearchAll {
		add(d.res.Tracks)
	}
	if a.route.page == pageSearch && a.settings.SearchAll && a.cross != nil && a.cross.epoch == a.crossEpoch && a.cross.query == a.route.query && a.cross.kind == a.route.kind {
		for _, g := range a.cross.groups {
			if a.libraryCurrent(g.lib, g.epoch) {
				add(g.res.Tracks)
			}
		}
	}
	switch a.route.page {
	case pagePlaylist:
		if pl := a.playlists[a.route.id]; pl != nil {
			add(pl.Tracks)
		}
	case pageLiked:
		add(a.likedList)
	case pageAlbum:
		if d := a.albums[a.route.id]; d != nil && d.album != nil {
			add(d.album.Tracks)
		}
	}
	add(a.pl.Queue())
	add(a.recentTracks)
	return rows
}

func (a *app) versionHint(anchor ui.Element, tr *music.Track) {
	a.discoveryHint(anchor, tr.Name, tr.Album.ImageURL, func() {
		a.ps.queueRev.Get()
		name, _ := playbackTitle(tr.Name)
		a.hintHeading(name, tr.Album.ImageURL, tr.ArtistNames(), false)
		for _, row := range a.versionRows(tr) {
			_, tag := playbackTitle(row.Name)
			if tag == "" {
				tag = row.Name
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(tag).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(13))
				ui.Text(row.Album.Released).Style(s.MaxWidth(92), s.SingleLine(true), s.FontSize(12), s.TextColor(darkPalette.muted), s.FontFeatures("tnum"))
				if row.Duration > 0 {
					ui.Text(clock(row.Length())).Style(s.FontSize(12), s.FontFeatures("tnum"))
				}
			})
		}
	})
}

func (a *app) showHint(anchor ui.Element, lib *library, show *music.Show, episode *music.Track) {
	if show == nil {
		return
	}
	hoverTip(a, anchor, show.Name, func(panel ui.Element) {
		second := ui.NewMemo(func() time.Duration { return a.ps.pos.Get().Truncate(time.Second) })
		key := hintKey{page: pageShow, id: show.ID}
		if episode != nil || !lib.can("show") {
			key.id = ""
		}
		a.catalogPreview(panel, lib, key, show.ImageURL, func(h *catalogHint) {
			a.ps.track.Get()
			summary, tr := show, episode
			cur := a.pl.Current()
			if d := h.show; d != nil {
				if d.Show.Name != "" {
					summary = &d.Show
				}
				if tr == nil {
					if i := resumeIndex(d.Episodes); i >= 0 {
						tr = &d.Episodes[i]
					}
				}
			}
			if episode == nil && cur != nil && cur.Source == lib.id && show.ID != "" && cur.ShowID == show.ID {
				tr = cur
			}
			a.hintHeading(summary.Name, summary.ImageURL, summary.Publisher, false)
			if episode != nil && episode.Description != "" {
				hintLine(episode.Description)
			} else {
				hintLine(summary.Description)
			}
			if tr == nil {
				if summary.EpisodeCount > 0 {
					hintLine(episodeCount(summary.EpisodeCount))
				}
				return
			}
			a.hintTrack(tr, true)
			pos, total := time.Duration(max(0, tr.StartAt))*time.Millisecond, tr.Length()
			if sameTrack(tr, cur) || tr.Source == "" && cur != nil && cur.Source == lib.id && cur.ID == tr.ID {
				pos = second.Get()
				if duration := a.ps.dur.Get(); duration > 0 {
					total = duration
				}
			}
			if total > 0 {
				pos = min(total, pos)
				ui.Box().Style(s.Height(3), s.Radius(2), s.Background(white.Alpha(.15))).Children(func() {
					ui.Box().Style(s.Height(3), s.Radius(2), s.Width(s.Percent(100*float32(pos)/float32(total))), s.Background(white))
				})
				hintLine(clock(pos) + "  ·  " + Tf("Time left: %s", clock(total-pos)))
			} else if pos > 0 {
				hintLine(clock(pos))
			}
		})
	})
}

func (a *app) stationHint(anchor ui.Element, lib *library, st *music.Station) {
	a.discoveryHint(anchor, st.Name, st.ImageURL, func() {
		a.ps.radio.Get()
		a.ps.queueRev.Get()
		a.ps.track.Get()
		a.hintHeading(st.Name, st.ImageURL, lib.name(), false)
		hintLine(st.Description)
		src, id, _ := radioParts(a.pl.Radio())
		order, at := a.pl.PlayOrder()
		if src != lib.id || id != st.ID || at < 0 || at >= len(order) {
			return
		}
		// 插播曲不是电台推荐，悬停也不能消耗下一批推荐。
		for i := at - 1; i >= 0; i-- {
			if a.pl.FromRadio(a.pl.QueueEntryID(order[i])) {
				hintLine(T("Previous"))
				a.hintTrack(&a.pl.Queue()[order[i]], true)
				break
			}
		}
		hintLine(T("Now Playing"))
		a.hintTrack(&a.pl.Queue()[order[at]], false)
		shown := 0
		for _, index := range order[at+1:] {
			if !a.pl.FromRadio(a.pl.QueueEntryID(index)) {
				continue
			}
			if shown == 0 {
				hintLine(T("Up Next"))
			}
			a.hintTrack(&a.pl.Queue()[index], true)
			shown++
			if shown == 2 {
				break
			}
		}
	})
}

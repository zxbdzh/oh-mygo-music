package app

import (
	"context"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/ai"
	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

const discoveryID = "ai-songs"

type songDiscovery struct {
	route  route
	cancel context.CancelFunc
	plan   ai.SongQuery
	groups []*crossGroup
	notice string
	all    bool
}

func (a *app) findSongs(q string) {
	if !a.settings.aiReady(a.settings.AISearchModel) {
		a.assistantSettings()
		return
	}
	if d := a.discovery; d != nil && d.cancel != nil {
		d.cancel()
	}
	r := route{src: a.id, page: pageSearch, kind: music.SearchTracks, query: q, id: discoveryID}
	a.searchFor(r)
	lib, epoch := a.library, a.pageEpoch
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	d := &songDiscovery{route: r, cancel: cancel, all: a.settings.SearchAll}
	a.discovery = d
	bump(a.pageRev)
	cfg := a.aiConfig(a.settings.AISearchModel, false)
	playing := ""
	if tr := a.pl.Current(); tr != nil && refersToPlaying(q) {
		playing = tr.Name + " / " + tr.ArtistNames()
	}
	go func() {
		defer cancel()
		plan, err := newAIClient(cfg).FindSongs(ctx, q, playing)
		a.post(func() {
			if a.quitting || a.discovery != d || a.route != r {
				return
			}
			defer bump(a.pageRev)
			d.cancel = nil
			if err != nil || !a.libraryCurrent(lib, epoch) {
				d.notice = T("Could not interpret this search. Try again or search normally.")
				return
			}
			d.plan = plan
			for _, src := range a.libs {
				if src != lib && !d.all || !plan.History && !canSearchKind(src, music.SearchTracks) {
					continue
				}
				g := &crossGroup{lib: src, epoch: src.pageEpoch, page: paged{loading: true}}
				d.groups = append(d.groups, g)
				var history []music.Track
				if plan.History {
					history = a.discoveryHistory(src, plan, time.Now())
				}
				go a.searchSongs(d, g, history, src.can("isLiked") && !src.signedOut())
			}
		})
	}()
}

func refersToPlaying(q string) bool {
	for _, word := range []string{"\u8fd9\u9996", "\u6b63\u5728\u64ad", "\u5f53\u524d", "this song", "this track", "playing"} {
		if strings.Contains(strings.ToLower(q), word) {
			return true
		}
	}
	return false
}

func (a *app) discoveryHistory(lib *library, plan ai.SongQuery, now time.Time) []music.Track {
	var matches []music.Track
	cutoff := now.AddDate(0, 0, -plan.Days)
	for _, tr := range a.historyFor(lib) {
		if tr.ID == "" || plan.Days > 0 && a.recentAt[trackKey{lib.id, tr.ID}].Before(cutoff) {
			continue
		}
		if len(plan.Keywords) == 0 || slices.ContainsFunc(plan.Keywords, func(k string) bool {
			return strings.Contains(strings.ToLower(tr.Name+" "+tr.ArtistNames()), strings.ToLower(k))
		}) {
			matches = append(matches, tr)
		}
	}
	return matches
}

// 每个来源最多查三个词的首屏，同一来源按 ID 去重，跨来源保留不同版本。
func (a *app) searchSongs(d *songDiscovery, g *crossGroup, history []music.Track, canCheckLikes bool) {
	lib := g.lib
	var tracks []music.Track
	var failed bool
	if d.plan.History {
		tracks = history
		if d.plan.Unliked {
			tracks = nil
			for batch := range slices.Chunk(history, 50) {
				if !canCheckLikes {
					failed = true
					break
				}
				var ids []string
				for _, tr := range batch {
					ids = append(ids, tr.ID)
				}
				liked, err := lib.src.IsLiked(ids)
				if err != nil || liked == nil {
					failed = true
					break
				}
				for _, tr := range batch {
					if !liked[tr.ID] {
						tracks = append(tracks, tr)
					}
				}
			}
		}
	} else {
		seen := map[string]bool{}
		for _, k := range d.plan.Keywords {
			res, err := answered(lib.src.Search(k, music.SearchTracks, 0))
			if err != nil {
				failed = true
				continue
			}
			for _, tr := range res.Tracks {
				if tr.ID != "" && !seen[tr.ID] && (tr.Source == "" || tr.Source == lib.id) {
					tr.Source, seen[tr.ID] = lib.id, true
					tracks = append(tracks, tr)
				}
			}
		}
	}
	a.post(func() {
		if a.discovery != d || !a.libraryCurrent(lib, g.epoch) || a.quitting {
			return
		}
		g.page.loading, g.res.Tracks = false, tracks
		if failed {
			d.notice = T("Some results could not be verified and were skipped.")
		}
		bump(a.pageRev)
	})
}

func (a *app) discoveryPage() {
	r, d, p := a.route, a.discovery, a.pal
	var tracks []music.Track
	var detail string
	busy := false
	notice := T("Search again to refresh these results.")
	if d != nil && d.route == r {
		busy, notice = d.cancel != nil, d.notice
		if d.plan.History {
			detail = T("Recently Played")
			if d.plan.Days > 0 {
				detail += " · " + Tf("Last %d days", d.plan.Days)
			}
			if d.plan.Unliked {
				detail += " · " + T("Not liked")
			}
		}
		for _, g := range d.groups {
			if !a.libraryCurrent(g.lib, g.epoch) {
				notice = T("Search again to refresh these results.")
				continue
			}
			busy = busy || g.page.loading
			tracks = append(tracks, g.res.Tracks...)
		}
	}
	a.trackRows(tracks, true, func() {
		ui.Column().Style(s.Gap(10), s.Margin(0, 12, 12, 12)).Children(func() {
			toolPageTitle(r.query).Style(s.SingleLine(true)).TooltipTruncated()
			ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
				ui.Icon(iconSparkles).Style(s.Width(15), s.Height(15), s.TextColor(p.accent))
				label := a.library.name()
				if d != nil && d.route == r && d.all {
					label = T("All Sources")
				}
				ui.Text(label+" · "+i18n.Songs(len(tracks))).Style(s.FontSize(13), s.TextColor(p.muted))
				if detail != "" {
					ui.Text(detail).Style(s.FontSize(13), s.TextColor(p.text))
				}
				ui.Spacer()
				if len(tracks) > 0 {
					a.trackSelectButton()
				}
				pillButton(iconSearch, T("Regular search"), p.hover, p.text).OnClick(func() { a.search(r.query) })
			})
			if d != nil && d.route == r && len(d.plan.Keywords) > 0 {
				ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
					for _, k := range d.plan.Keywords {
						pillButton(nil, k, p.hover, p.text).Key(k).Style(s.MaxWidth(240)).OnClick(func() { a.search(k) })
					}
				})
			}
			if busy {
				ui.Text(T("Finding songs…")).Style(s.TextColor(p.muted))
			} else if notice != "" {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(notice).Style(s.Shrink(1), s.MinWidth(0), s.TextColor(p.muted))
					pillButton(nil, T("Retry"), p.hover, p.text).OnClick(func() { a.findSongs(r.query) })
				})
			} else if len(tracks) == 0 {
				a.empty(T("Nothing found"))
			}
		})
	})
}

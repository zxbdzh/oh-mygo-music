package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// similarData is the songs like one seed track, and how asking for them went.
// They are kept by the seed's ID, so switching songs or sources never shows
// one answer on another song's page.
type similarData struct {
	seed    music.Track
	tracks  []music.Track
	loaded  bool // the source answered, even with nothing
	loading bool
	err     string
}

// openSimilar opens the page of songs like tr, of the source it's from.
func (a *app) openSimilar(lib *library, tr music.Track) {
	if lib == nil || !lib.can("similar") {
		return
	}
	lib.similarFor(tr)
	a.openPage(route{page: pageSimilar, src: lib.id, id: tr.ID})
}

func (lib *library) similarFor(tr music.Track) *similarData {
	if lib.similar[tr.ID] == nil {
		lib.similar[tr.ID] = &similarData{seed: tr}
	}
	return lib.similar[tr.ID]
}

func (a *app) loadSimilar(lib *library, id string) {
	d := lib.similar[id]
	// A failed page waits for Retry: loading it again each frame would keep
	// asking a source that is down.
	if d == nil || d.loaded || d.loading || d.err != "" {
		return
	}
	d.loading, d.err = true, ""
	epoch := lib.pageEpoch
	go func() {
		tracks, err := lib.src.Similar(d.seed.ID)
		a.post(func() {
			// 来源换过代或这页已被新的请求替代时，迟到的结果不再落到页面上。
			if !a.libraryCurrent(lib, epoch) || lib.similar[id] != d {
				return
			}
			defer bump(a.pageRev)
			d.loading = false
			if err != nil {
				d.err = a.problem(lib, err, T("Couldn't load similar songs"), "Similar")
				return
			}
			a.sourceResult(lib, "Similar", nil)
			d.tracks, d.loaded = similarTracks(tracks, d.seed.ID), true
		})
	}()
}

// similarTracks drops the seed and repeats: a source may answer either, and
// either would show the same song twice on its own page.
func similarTracks(tracks []music.Track, seed string) []music.Track {
	out := make([]music.Track, 0, len(tracks))
	seen := map[string]bool{seed: true}
	for _, tr := range tracks {
		if tr.ID == "" || seen[tr.ID] {
			continue
		}
		seen[tr.ID] = true
		out = append(out, tr)
	}
	return out
}

func (a *app) similarPage() {
	lib := a.library
	id := a.route.id
	d := lib.similar[id]
	if d == nil {
		a.centered(T("Couldn't load similar songs"), nil)
		return
	}
	a.loadSimilar(lib, id)
	if !d.loaded {
		if d.loading {
			s := a.pageShimmer()
			a.trackSkeleton(s, false, func() { a.similarHeaderSkeleton(s) })
			return
		}
		a.centered(d.err, func() {
			d.err = ""
			a.loadSimilar(lib, id)
		})
		return
	}
	a.detailPage(func() {
		a.detailPanel(d.seed.Album.ImageURL, T("Similar Songs"), d.seed.Name, func() {
			ui.Text(artistNames(d.seed.Artists)).Style(style.TextColor(a.pal.muted), style.MaxLines(2)).TooltipTruncated()
		}, func() { a.playButtons(d.tracks) })
	}, func(split bool) {
		a.trackRows(d.tracks, true, func() {
			if !split {
				a.similarHeader(d)
			}
		}, func() {
			if len(d.tracks) == 0 {
				a.empty(T("No similar songs"))
			}
		})
	})
}

func (a *app) similarHeader(d *similarData) {
	p := a.pal
	ui.Row().Style(style.Gap(18), style.Align(style.Center), style.Padding(0, 12, 14, 12)).Children(func() {
		ui.Box().Style(style.Width(collectionArtSize), style.Height(collectionArtSize), style.NoShrink(true), style.Radius(12), style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade})).Children(func() {
			a.coverFill(d.seed.Album.ImageURL, 400, 12)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(collectionInfoGap)).Children(func() {
			pageTitle(T("Similar Songs")).Style(style.MaxLines(2), style.LineHeight(1.2))
			ui.Text(Tf("Songs like %s", d.seed.Name)).Style(style.FontSize(13), style.TextColor(p.muted), style.MaxLines(2)).TooltipTruncated()
			if len(d.tracks) > 0 {
				ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(6), style.Margin(2, 0, 0, 0)).Children(func() {
					a.playButtons(d.tracks)
				})
			}
		})
	})
}

func (a *app) similarHeaderSkeleton(s shimmer) {
	ui.Row().Style(style.Gap(18), style.Align(style.Center), style.Padding(0, 12, 14, 12)).Children(func() {
		s.bone(12).Style(style.Width(collectionArtSize), style.Height(collectionArtSize))
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(collectionInfoGap)).Children(func() {
			s.text(30, 1.2).Style(style.Width(style.Percent(40)))
			s.text(13, 1.3).Style(style.Width(style.Percent(60)))
			s.bone(8).Style(style.Width(80), style.Height(36))
		})
	})
}

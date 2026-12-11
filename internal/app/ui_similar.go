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
	if lib.similar[tr.ID] == nil {
		lib.similar[tr.ID] = &similarData{seed: tr}
	}
	a.openPage(route{page: pageSimilar, src: lib.id, id: tr.ID})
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
	a.trackRows(d.tracks, false, func() { a.similarHeader(d) }, func() {
		if len(d.tracks) == 0 {
			a.empty(T("No similar songs"))
		}
	})
}

func (a *app) similarHeader(d *similarData) {
	p := a.pal
	ui.Row().Style(style.Gap(24), style.Align(style.End), style.Padding(0, 0, 24, 0)).Children(func() {
		// TODO(mygo 1.0): .Shadow(p.cardShade) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(128), style.Height(128), style.Radius(12), style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade})).Children(func() {
			a.coverFill(d.seed.Album.ImageURL, 400, 12)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
			ui.Text(T("Similar Songs")).Style(style.FontSize(30), style.FontWeight(800), style.LetterSpacing(-0.6), style.MaxLines(2), style.LineHeight(1.2))
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(Tf("Songs like %s", d.seed.Name)).Style(style.FontSize(13), style.TextColor(p.muted), style.MaxLines(2))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(d.tracks) > 0 {
				ui.Row().Style(style.Wrap(true), style.Gap(10), style.Margin(10, 0, 0, 0)).Children(func() {
					a.playButtons(d.tracks)
				})
			}
		})
	})
}

func (a *app) similarHeaderSkeleton(s shimmer) {
	ui.Row().Style(style.Gap(24), style.Align(style.End), style.Padding(0, 0, 24, 0)).Children(func() {
		s.bone(12).Style(style.Width(128), style.Height(128))
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
			s.text(30, 1.2).Style(style.Width(style.Percent(40)))
			s.text(13, 1.3).Style(style.Width(style.Percent(60)))
		})
	})
}

package app

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// searchKinds are the kinds of search, as their tabs show them, and what the
// source has to have for the kind's results to go anywhere.
var searchKinds = []struct {
	kind  music.SearchKind
	label string
	needs string
}{
	{music.SearchTracks, N("Songs"), ""},
	{music.SearchArtists, N("Artists"), "artist"},
	{music.SearchAlbums, N("Albums"), "album"},
	{music.SearchPlaylists, N("Playlists"), "playlist"},
	{music.SearchShows, N("Podcasts"), "show"},
}

// searchData is what a search found, as far as its pages have loaded.
type searchData struct {
	res  music.SearchResult
	page paged
}

// search searches for q, of the kind last searched for.
func (a *app) search(q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	kind := a.searched.kind
	if kind == "" {
		kind = music.SearchTracks
	}
	a.searchFor(route{page: pageSearch, src: a.id, query: q, kind: kind})
}

// searchFor opens the page of a search, remembering its query. Searched
// for again, it loads anew.
func (a *app) searchFor(r route) {
	if r.src == "" {
		r.src = a.route.src
	}
	a.rememberSearch(r.query)
	a.dismissSuggestions()
	a.resetPagePosition(r)
	// 显式搜索与历史返回不同：先换数据，再 open，避免缓存命中或重复发出首屏请求。
	a.loadSearch(r, true)
	a.open(r)
}

// loadSearch loads the first page of a search, unless it has, or again.
func (a *app) loadSearch(r route, again bool) {
	// 全部来源的歌曲搜索由页面并发发起，这里不再单独问当前来源。
	if a.settings.SearchAll && r.kind == music.SearchTracks {
		return
	}
	lib := a.libOf(r.src)
	if lib == nil || lib.searches[r] != nil && !again {
		return
	}
	d := &searchData{}
	lib.searches[r] = d
	a.moreResults(lib, r, d)
}

// moreResults loads the next page of a search. A search done again has
// new data, so the last one's pages land where nothing shows them.
func (a *app) moreResults(lib *library, r route, d *searchData) {
	if d.page.loading {
		return
	}
	d.page.loading, d.page.err = true, ""
	offset := d.res.Len()
	epoch := lib.pageEpoch
	go func() {
		res, err := answered(lib.src.Search(r.query, r.kind, offset))
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) || lib.searches[r] != d {
				return
			}
			d.page.loading = false
			if err != nil {
				d.page.err = a.problem(lib, err, T("The search failed"), "Search")
				return
			}
			a.sourceResult(lib, "Search", nil)
			d.res.Tracks = append(d.res.Tracks, res.Tracks...)
			d.res.Albums = append(d.res.Albums, res.Albums...)
			d.res.Artists = append(d.res.Artists, res.Artists...)
			d.res.Playlists = append(d.res.Playlists, res.Playlists...)
			d.res.Shows = append(d.res.Shows, res.Shows...)
			// A server can claim more while sending none.
			d.page.loaded, d.page.more = true, res.More && res.Len() > 0
		})
	}()
}

// searchHistoryLimit is how many searches the history keeps.
const searchHistoryLimit = 20

// rememberSearch puts q first in the history of searches, once.
func (a *app) rememberSearch(q string) {
	history := []string{q}
	for _, s := range a.settings.SearchHistory {
		if s != q && len(history) < searchHistoryLimit {
			history = append(history, s)
		}
	}
	a.settings.SearchHistory = history
	a.settings.save()
}

func (a *app) clearSearchHistory() {
	a.settings.SearchHistory = nil
	a.settings.save()
}

func (a *app) searchPage() {
	r := a.route
	// 跨源首版只做歌曲；其它分类仍按当前来源搜索。
	if a.settings.SearchAll && r.kind == music.SearchTracks {
		a.crossSearchPage()
		return
	}
	lib := a.library
	d := lib.searches[r]
	if d == nil {
		a.loadSearch(r, false)
		d = lib.searches[r]
	}
	header := func() { a.searchHeader(d) }
	more := func() { a.moreResults(lib, r, d) }
	if r.kind == music.SearchTracks {
		if !d.page.loaded && d.page.loading {
			a.trackSkeleton(a.pageShimmer(), true, header)
			return
		}
		a.trackRows(d.res.Tracks, true, header, func() {
			a.pageFoot(&d.page, more)
			a.searchEmpty(d)
		})
		return
	}
	a.scrollPage(func() {
		header()
		res := &d.res
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch r.kind {
		case music.SearchArtists:
			// TODO(mygo 1.0): .Columns(a.columns(artistCardMinWidth)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Columns(style.Repeat(a.columns(artistCardMinWidth), style.Fr(1))), style.GapX(20), style.GapY(28)).Children(func() {
				for i := range res.Artists {
					// TODO(mygo 1.0): artistCard no longer takes a context: give the key to the element it makes with .Key
					a.artistCard(&res.Artists[i])
				}
			})
		case music.SearchAlbums:
			a.albumGrid(res.Albums)
		case music.SearchPlaylists:
			// TODO(mygo 1.0): .Columns(a.columns(156)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Columns(style.Repeat(a.columns(156), style.Fr(1))), style.GapX(20), style.GapY(28)).Children(func() {
				for i := range res.Playlists {
					// TODO(mygo 1.0): playlistCard no longer takes a context: give the key to the element it makes with .Key
					a.playlistCard(&res.Playlists[i])
				}
			})
		case music.SearchShows:
			for i := range res.Shows {
				// TODO(mygo 1.0): showRow no longer takes a context: give the key to the element it makes with .Key
				a.showRow(&res.Shows[i])
			}
		}
		if !d.page.loaded && d.page.loading {
			a.playlistCardsSkeleton(a.pageShimmer(), a.columns(156), 156, false)
			return
		}
		a.pageFoot(&d.page, more)
		a.searchEmpty(d)
	})
}

func (a *app) searchEmpty(d *searchData) {
	if d.page.loaded && d.res.Len() == 0 {
		a.empty(T("Nothing found"))
	}
}

// searchHeader is what was searched for, and the tabs of what it may look for
// instead, as far as the source has their pages.
func (a *app) searchHeader(d *searchData) {
	c := ui.Current()
	r := a.route
	sub := T("Search")
	if d.page.loaded && r.kind == music.SearchTracks {
		sub = Tf("Search · %s", i18n.Songs(len(d.res.Tracks)))
	}
	a.heading("“"+r.query+"”", sub)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if r.kind == music.SearchTracks && len(d.res.Tracks) > 0 {
		ui.Row().Style(style.Margin(0, 0, 18, 0)).Children(func() {
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … }) (left as it is: the if has an init, an else, or leaves the function)
			if b := a.wallBrowseButton(T("Search Results"), d.res.Tracks); b.Clicked() {
				a.browseWall(T("Search Results"), d.res.Tracks)
			}
		})
	}
	var kinds []music.SearchKind
	var labels []string
	at := 0
	for _, k := range searchKinds {
		if k.needs == "" || a.can(k.needs) {
			if k.kind == r.kind {
				at = len(kinds)
			}
			kinds = append(kinds, k.kind)
			labels = append(labels, T(k.label))
		}
	}
	if len(kinds) >= 2 {
		ui.Row().Style(style.Margin(0, 0, 18, 0)).Children(func() {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			if segmented(c.Key("kind"), &at, labels...) {
				r.kind = kinds[at]
				a.resetPagePosition(r)
				a.show(r)
			}
		})
	}
	a.searchScopeControl()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if r.kind == music.SearchTracks && a.countDownloadable(d.res.Tracks) > 0 {
		ui.Row().Style(style.Wrap(true), style.Gap(10), style.Margin(0, 0, 14, 0)).Children(func() {
			a.batchDownloadButtons(d.res.Tracks)
		})
	}
}

// artistCard is an artist's round photo over their name, opening their page.
func (a *app) artistCard(ar *music.Artist) {
	p := a.pal
	card := ui.ButtonBase().Style(style.Direction(style.Vertical), style.Gap(10), style.Align(style.Stretch)).FocusRing(false).Label(ar.Name)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hovered := card.Hovered()
	card.Children(func() {
		art := ui.Box().Style(style.AspectRatio(1), style.Radius(999))
		if hovered {
			// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(…) in the element's Style, given a signal or a function of the state
			art.Style(style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 28, Spread: -6, Color: p.cardShade}))
		} else {
			// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(…) in the element's Style, given a signal or a function of the state
			art.Style(style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: -2, Color: p.cardShade}))
		}
		art.Children(func() { a.coverFill(ar.ImageURL, 400, 999) })
		ui.Text(ar.Name).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true), style.AlignSelf(style.Center))
	})
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	if card.Clicked() && a.can("artist") {
		a.open(route{page: pageArtist, id: ar.ID})
	}
}

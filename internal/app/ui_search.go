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
	lib := a.libOf(r.src)
	if lib == nil || lib.searches[r] != nil && !again {
		return
	}
	// 识曲可能先向另一个平台发起搜索，再切过去。联搜页会自行取数，不能重复请求。
	all := a.settings.SearchAll
	if lib != a.library {
		all = lib.lastSearchAll
	}
	if all && r.kind == music.SearchTracks {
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
			defer bump(a.pageRev)
			d.page.loading = false
			if err != nil {
				d.page.err = a.problem(lib, err, T("The search failed"), "Search")
				return
			}
			a.sourceResult(lib, "Search", nil)
			for _, tr := range res.Tracks {
				if tr.Source == "" {
					tr.Source = lib.id
				}
				d.res.Tracks = append(d.res.Tracks, tr)
			}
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
			a.pageFoot(func() paged { return d.page }, more)
			a.searchEmpty(d)
		})
		return
	}
	a.scrollPage(func() {
		header()
		res := &d.res
		switch r.kind {
		case music.SearchArtists:
			ui.Box().Style(a.cardGrid(len(res.Artists), artistCardMinWidth), style.GapX(20), style.GapY(28)).Children(func() {
				for i := range res.Artists {
					a.artistCard(&res.Artists[i])
				}
			})
		case music.SearchAlbums:
			a.albumGrid(res.Albums)
		case music.SearchPlaylists:
			ui.Box().Style(a.cardGrid(len(res.Playlists), 156), style.GapX(20), style.GapY(28)).Children(func() {
				for i := range res.Playlists {
					a.playlistCard(&res.Playlists[i])
				}
			})
		case music.SearchShows:
			for i := range res.Shows {
				a.showRow(&res.Shows[i])
			}
		}
		if !d.page.loaded && d.page.loading {
			// 骨架按视口补足行数：只画一行时下方大片空白，载入后整块下移。
			rows := max(1, int((ui.Current().Size().Peek().Height-240)/(156+70)))
			a.playlistCardsSkeleton(a.pageShimmer(), a.columns(156)*rows, 156, false)
			return
		}
		a.pageFoot(func() paged { return d.page }, more)
		a.searchEmpty(d)
	})
}

func (a *app) searchEmpty(d *searchData) {
	if d.page.loaded && d.res.Len() == 0 {
		a.empty(T("Nothing found"))
	}
}

func (a *app) searchHeading(sub string, hasSongs bool) {
	// 标题在上、来源与数量在下：主标题和说明不再挤在一行，窄窗也留得住范围控件。
	ui.Row().Style(style.Align(style.Center), style.Gap(16), style.Margin(0, 12, 12, 12)).Children(func() {
		ui.Column().Style(style.Gap(4), style.Shrink(1), style.MinWidth(0)).Children(func() {
			ui.Text(a.route.query).Style(style.Font(titleFont), style.FontSize(func() float32 {
				if a.wideTrackLayout() {
					return 30
				}
				return 26
			}), style.FontWeight(600), style.MaxWidth(300), style.SingleLine(true), style.MinWidth(0), style.Shrink(1)).Tooltip(a.route.query)
			ui.Text(sub).Style(style.FontSize(12.5), style.TextColor(a.pal.muted), style.SingleLine(true), style.MaxWidth(148), style.NoShrink(true)).Tooltip(sub)
		})
		if hasSongs && !a.trackSelectActive() {
			ui.DynamicOn(a.searchPlayHint, func(hint string) {
				ui.Text(hint).Style(style.FontSize(12), style.TextColor(a.pal.muted), style.SingleLine(true), style.Grow(1), style.Basis(0), style.MinWidth(122)).Tooltip(hint)
			})
		} else {
			ui.Spacer()
		}
		ui.Row().Style(style.NoShrink(true)).Children(a.searchScopeControl)
	})
}

// 首页和搜索都按实际播放顺序预告，单曲循环或播完停止时不猜下一首。
func (a *app) nextTrackName() string {
	a.ps.queueRev.Get()
	a.ps.repeat.Get()
	ensureSignal(&a.sleep.rev).Get()
	if a.ps.track.Get() != nil && !a.pl.StopAfterTrack() {
		if next, ok := a.pl.UpNext(); ok && !next.Unavailable && next.Name != "" {
			return next.Name
		}
	}
	return ""
}

func (a *app) searchPlayHint() string {
	if name := a.nextTrackName(); name != "" {
		return Tf("Insert a song, then play “%s”", name)
	}
	return T("Play one song")
}

func (a *app) searchTools(tracks []music.Track, filters func()) {
	ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(8), style.Margin(0, 12, 8, 12)).Children(func() {
		filters()
		if len(tracks) == 0 {
			return
		}
		ui.Spacer()
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			a.trackSelectButton()
			iconButton(iconMore, 17, a.pal.muted, T("More search actions")).Key("more-search").Menu(func(m *ui.Menu) {
				m.Item(T("Browse as Wall")).OnClick(func() {
					a.browseWall(T("Search Results"), tracks)
				})
			})
		})
	})
}

func (a *app) searchHeader(d *searchData) {
	r := a.route
	sub := a.library.name()
	var tracks []music.Track
	if r.kind == music.SearchTracks {
		tracks = d.res.Tracks
		if d.page.loaded {
			sub += " · " + i18n.Songs(len(tracks))
		}
	}
	a.searchHeading(sub, len(tracks) > 0)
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
	if len(kinds) >= 2 || len(tracks) != 0 {
		a.searchTools(tracks, func() {
			if len(kinds) >= 2 {
				a.browseTabs(&at, func(i int) {
					at = i
					r.kind = kinds[at]
					a.resetPagePosition(r)
					a.show(r)
				}, labels...).Key("kind")
			}
		})
	}
}

// artistCard is an artist's round photo over their name, opening their page.
func (a *app) artistCard(ar *music.Artist) {
	p := a.pal
	card := ui.ButtonBase().Style(style.Direction(style.Vertical), style.Gap(10), style.Align(style.Stretch)).FocusRing(false).Label(ar.Name)
	hovered := ui.NewSignal(false)
	card.OnHover(hovered.Set)
	card.Children(func() {
		art := ui.Box().Style(style.AspectRatio(1), style.Radius(999))
		art.Style(style.Y(func() float32 { return -3 * b2f(hovered.Get()) }), style.Shadow(func() style.BoxShadow {
			if hovered.Get() {
				return style.BoxShadow{Y: 12, Blur: 28, Spread: -6, Color: p.cardShade}
			}
			return style.BoxShadow{Y: 2, Blur: 8, Spread: -2, Color: p.cardShade}
		}), ui.Animate(&ui.Transition{Pose: true, Shadow: true, Animation: ui.Snappy}))
		art.Children(func() { a.coverFillWith(ar.ImageURL, 400, 999, iconUser) })
		ui.Text(ar.Name).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true), style.AlignSelf(style.Center)).TooltipTruncated()
	})
	card.OnClick(func() {
		if a.can("artist") {
			a.open(route{page: pageArtist, id: ar.ID})
		}
	})
}

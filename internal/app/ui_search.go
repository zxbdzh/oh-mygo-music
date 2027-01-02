package app

import (
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// searchKinds are the kinds of search, as their tabs show them, and what the
// source has to have for the kind's results to go anywhere.
type searchKind struct {
	kind  music.SearchKind
	label string
	needs string
}

func (k searchKind) available(lib *library) bool {
	// 番茄只接收 shows；用歌曲分类请求会返回空结果，跨源搜索也要跳过错的分类。
	if canResumeBooks(lib) && k.kind != music.SearchShows {
		return false
	}
	return lib.can("search") && (k.needs == "" || lib.can(k.needs))
}

var searchKinds = []searchKind{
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

func defaultSearchKind(lib *library) music.SearchKind {
	if canResumeBooks(lib) {
		return music.SearchShows
	}
	return music.SearchTracks
}

// search searches for q, of the kind last searched for.
func (a *app) search(q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	kind := a.searched.kind
	if kind == "" || !a.settings.SearchAll && !canSearchKind(a.library, kind) {
		kind = defaultSearchKind(a.library)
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
	// 综合页只换排法，各分类由概览自己按真实分类取数；这个标记不能变成一次搜索。
	if r.id == discoveryID || r.id == searchOverviewID || lib == nil || lib.searches[r] != nil && !again {
		return
	}
	// 识曲可能先向另一个平台发起搜索，再切过去。联搜页会自行取数，不能重复请求。
	all := a.settings.SearchAll
	if lib != a.library {
		all = lib.lastSearchAll
	}
	if all {
		if again {
			a.cross = nil
		}
		return
	}
	d := &searchData{}
	lib.searches[r] = d
	a.moreResults(lib, r, d)
}

func canSearchKind(lib *library, kind music.SearchKind) bool {
	for _, k := range searchKinds {
		if k.kind == kind {
			return k.available(lib)
		}
	}
	return false
}

// 各分类都按已收到的条数续页。来源未填 ID 时，仍须能回到原平台播放。
func appendSearchPage(lib *library, dst *music.SearchResult, page *paged, res *music.SearchResult) {
	for _, tr := range res.Tracks {
		if tr.Source == "" {
			tr.Source = lib.id
		}
		dst.Tracks = append(dst.Tracks, tr)
	}
	dst.Albums = append(dst.Albums, res.Albums...)
	dst.Artists = append(dst.Artists, res.Artists...)
	dst.Playlists = append(dst.Playlists, res.Playlists...)
	dst.Shows = append(dst.Shows, res.Shows...)
	dst.More = res.More
	page.loaded, page.more = true, res.More && res.Len() > 0
}

// moreResults loads the next page of a search. A search done again has
// new data, so the last one's pages land where nothing shows them.
func (a *app) moreResults(lib *library, r route, d *searchData) {
	if d.page.loading {
		return
	}
	// 发起时判定：综合分区的补查只留局部错误，不能弹登录框或带走当前页。
	overview := a.route.id == searchOverviewID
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
				d.page.err = a.searchError(lib, err, overview)
				return
			}
			a.sourceResult(lib, "Search", nil)
			appendSearchPage(lib, &d.res, &d.page, res)
		})
	}()
}

// searchError 说一次搜索为什么失败。综合分区只是顺带补查：登录与配置错误
// 只记健康状态并留在该分类里，不弹登录框也不带走当前页；其余照旧。
func (a *app) searchError(lib *library, err error, overview bool) string {
	if overview {
		switch {
		case errors.Is(err, music.ErrSignIn):
			a.sourceResult(lib, "Search", err)
			return T("Sign in required")
		case errors.Is(err, music.ErrSetup):
			a.sourceResult(lib, "Search", err)
			return T("Setup required")
		}
	}
	return a.problem(lib, err, T("The search failed"), "Search")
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
	if r.id == discoveryID {
		a.discoveryPage()
		return
	}
	// 综合只属于当前音源；切到全部来源后按进入前的真实分类联搜，标记不带过去。
	if r.id == searchOverviewID && !a.settings.SearchAll {
		a.searchOverviewPage()
		return
	}
	if a.settings.SearchAll {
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

func (a *app) searchHeading(sub string) {
	ui.Row().Style(style.Align(style.Center), style.Gap(12), style.Margin(0, 12, 14, 12)).Children(func() {
		toolPageTitle(a.route.query).Style(style.SingleLine(true), style.MinWidth(40), style.Shrink(1)).TooltipTruncated()
		ui.Text(sub).Style(style.FontSize(12.5), style.TextColor(a.pal.muted), style.SingleLine(true), style.MaxWidth(180), style.Shrink(1), style.MinWidth(0)).TooltipTruncated()
		ui.Spacer()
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

func (a *app) searchTools(tracks []music.Track) {
	r := a.route
	var kinds []music.SearchKind
	var labels []string
	at := 0
	for _, k := range searchKinds {
		if k.available(a.library) || a.settings.SearchAll && slices.ContainsFunc(a.libs, k.available) {
			if k.kind == r.kind {
				at = len(kinds)
			}
			kinds = append(kinds, k.kind)
			labels = append(labels, T(k.label))
		}
	}
	// 单源支持两种以上音乐分类时，末尾追加「综合」；全部来源不联搜概览。
	overview := !a.settings.SearchAll && len(searchOverviewKinds(a.library)) >= 2
	if overview {
		if r.id == searchOverviewID {
			at = len(kinds)
		}
		labels = append(labels, T("Overview"))
	}
	if len(kinds) < 2 && len(tracks) == 0 {
		return
	}
	ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(6), style.Margin(0, 12, 10, 12)).Children(func() {
		if len(kinds) >= 2 {
			a.browseTabs(&at, func(i int) {
				at = i
				// 综合沿用进入前的真实分类，插件收不到这个标记；真实分类页不带它。
				if overview && i == len(kinds) {
					r.id = searchOverviewID
				} else {
					r.id, r.kind = "", kinds[i]
				}
				a.resetPagePosition(r)
				a.show(r)
			}, labels...).Key("kind")
		}
		if len(tracks) == 0 {
			return
		}
		ui.Spacer()
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			if a.trackSelectActive() && a.settings.SearchAll && a.cross != nil && sameList(tracks, a.cross.tracks) {
				a.mergeRecordingButton(a.cross)
			}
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
	a.searchHeading(sub)
	a.searchTools(tracks)
	if len(tracks) > 0 && !a.trackSelectActive() {
		a.relatedResults(&tracks[0])
		a.insertHint()
	}
}

func (a *app) insertHint() {
	ui.Row().Style(style.Align(style.Center), style.Gap(6), style.Margin(0, 12, 10, 12), style.TextColor(a.pal.muted)).Children(func() {
		ui.Icon(iconQueue).Style(style.Width(14), style.Height(14))
		ui.DynamicOn(a.searchPlayHint, func(hint string) {
			ui.Text(hint).Style(style.FontSize(12), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).TooltipTruncated()
		})
	})
}

// 只使用首条匹配已有的关联信息，输入或翻页都不额外向音源发起搜索。
func (a *app) relatedResults(tr *music.Track) {
	lib := a.trackLib(tr)
	var artist *music.Artist
	if lib.can("artist") && len(tr.Artists) > 0 && tr.Artists[0].ID != "" && tr.Artists[0].Name != "" {
		artist = &tr.Artists[0]
	}
	album := lib.can("album") && tr.Album.ID != "" && tr.Album.Name != ""
	if artist == nil && !album {
		return
	}
	ui.Row().Style(style.Margin(0, 12, 10, 12), style.Gap(12)).Children(func() {
		if artist != nil {
			card := a.searchLink(lib, pageArtist, artist.ID, artist.Name, artist.ImageURL, T("Related artist"), iconUser)
			a.artistHint(card, lib, *artist)
		}
		if album {
			a.albumHint(a.searchLink(lib, pageAlbum, tr.Album.ID, tr.Album.Name, tr.Album.ImageURL, T("Related album"), iconAlbum), lib, tr.Album)
		}
	})
}

func (a *app) searchLink(lib *library, page pageKind, id, name, cover, note string, glyph *ui.SVG) ui.Element {
	return a.coverChoice(a.pal, glyph, cover, name, note).
		Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Background(a.pal.subtle), style.Hover(style.Background(a.pal.hover)), hoverColor120).
		OnClick(func() { a.openPage(route{page: page, src: lib.id, id: id}) })
}

// artistCard is an artist's round photo over their name, opening their page.
func (a *app) artistCard(ar *music.Artist) {
	card := a.coverTile(ar.ImageURL, iconUser, 999, nil).Label(ar.Name)
	a.artistHint(card, a.library, *ar)
	card.Children(func() {
		ui.Text(ar.Name).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true), style.AlignSelf(style.Center)).TooltipTruncated()
	})
	card.OnClick(func() {
		if a.can("artist") {
			a.open(route{page: pageArtist, id: ar.ID})
		}
	})
}

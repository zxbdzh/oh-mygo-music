package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// crossSearch 是“全部来源”的一次搜索：每个能搜的来源各占一组，互不等待。
type crossSearch struct {
	query string
	kind  music.SearchKind
	epoch uint64 // 本轮的世代，上一轮的迟到响应按它丢弃
	// filter 是按来源筛选时留下的源 ID，"" 表示全部显示；它只筛已加载的结果。
	filter string
	groups []*crossGroup
}

// crossGroup 是一个来源在这次搜索里的结果和分页状态。
type crossGroup struct {
	lib   *library
	epoch uint64
	res   music.SearchResult
	page  paged
}

// settled says every group has answered, one way or another.
func (cs *crossSearch) settled() bool {
	for _, g := range cs.groups {
		if g.page.loading {
			return false
		}
	}
	return true
}

// crossSearchFor returns this query's groups, searching every source anew
// when the page shows another query.
func (a *app) crossSearchFor(r route) *crossSearch {
	if r.query == "" {
		return nil
	}
	if cs := a.cross; cs != nil && cs.query == r.query && cs.kind == r.kind {
		return cs
	}
	return a.startCrossSearch(r)
}

// startCrossSearch asks every source that can search at once, each into its
// own group, so a slow or broken one holds up no other.
func (a *app) startCrossSearch(r route) *crossSearch {
	a.crossEpoch++
	cs := &crossSearch{query: r.query, kind: r.kind, epoch: a.crossEpoch}
	for _, lib := range a.libs {
		if lib.can("search") {
			cs.groups = append(cs.groups, &crossGroup{lib: lib, page: paged{loading: true}})
		}
	}
	a.cross = cs
	for _, g := range cs.groups {
		go a.askCrossGroup(cs, g, 0)
	}
	return cs
}

func (a *app) askCrossGroup(cs *crossSearch, g *crossGroup, offset int) {
	a.loadCrossGroup(cs, g, offset, func() bool {
		return a.cross == cs && cs.epoch == a.crossEpoch
	}, func(err error) string {
		return a.problem(g.lib, err, T("The search failed"), "Search")
	})
}

// loadCrossGroup 共用联搜的取数和来源补齐。错误如何呈现由入口决定。
func (a *app) loadCrossGroup(cs *crossSearch, g *crossGroup, offset int, current func() bool, describeError func(error) string) {
	lib := g.lib
	res, err := answered(lib.src.Search(cs.query, cs.kind, offset))
	a.post(func() {
		if !current() {
			return
		}
		g.page.loading = false
		if err != nil {
			g.page.err = describeError(err)
			return
		}
		a.sourceResult(lib, "Search", nil)
		if offset == 0 {
			g.res = *res
		} else {
			g.res.Tracks = append(g.res.Tracks, res.Tracks...)
			g.res.More = res.More
		}
		// 来源没写自己的 ID 时补上，播放时才能找回它。
		for i := range g.res.Tracks {
			if g.res.Tracks[i].Source == "" {
				g.res.Tracks[i].Source = lib.id
			}
		}
		g.page.loaded = true
		g.page.more = res.More && res.Len() > 0
	})
}

// retryCrossGroup 只重发失败的这个来源，其它组不跟着重来。
func (a *app) retryCrossGroup(g *crossGroup) {
	cs := a.cross
	if cs == nil || g.page.loading {
		return
	}
	g.page.loading, g.page.err = true, ""
	go a.askCrossGroup(cs, g, len(g.res.Tracks))
}

// moreCrossGroup 只让这个来源从自己已加载的数量续页，别的组不受影响。
func (a *app) moreCrossGroup(g *crossGroup) {
	cs := a.cross
	if cs == nil || g.page.loading || !g.page.more {
		return
	}
	g.page.loading = true
	go a.askCrossGroup(cs, g, len(g.res.Tracks))
}

func (a *app) crossSearchPage() {
	cs := a.crossSearchFor(a.route)
	if cs == nil {
		a.scrollPage(func() { a.heading(T("Search"), T("Search · all sources")) })
		return
	}
	a.scrollPage(func() {
		a.crossHeader(cs)
		var tracks []music.Track
		for _, g := range cs.groups {
			if cs.filter == "" || g.lib.id == cs.filter {
				tracks = append(tracks, g.res.Tracks...)
			}
		}
		a.trackListSelection(tracks)
		for _, g := range cs.groups {
			if cs.filter != "" && g.lib.id != cs.filter {
				continue
			}
			a.crossGroupSection(g)
		}
	})
}

// crossHeader is what was searched for across sources, and the switch back.
func (a *app) crossHeader(cs *crossSearch) {
	sub := T("Search · all sources")
	if cs.settled() {
		n := 0
		for _, g := range cs.groups {
			n += len(g.res.Tracks)
		}
		sub = Tf("%s · all sources", i18n.Songs(n))
	}
	a.heading("“"+cs.query+"”", sub)
	a.searchScopeControl()
	a.crossSourceChips(cs)
}

// crossSourceChips 在“全部来源”的结果里按来源筛选；切换只影响显示，
// 已经拿到的结果和分页状态都保留，不会重新请求。
func (a *app) crossSourceChips(cs *crossSearch) {
	ui.Row().Style(s.Wrap(true), s.Gap(8), s.Margin(0, 0, 16, 0)).Children(func() {
		a.crossChip(cs, "", T("All"))
		for _, g := range cs.groups {
			a.crossChip(cs, g.lib.id, g.lib.name())
		}
	})
}

func (a *app) crossChip(cs *crossSearch, id, label string) {
	if a.sourceChip("cross-filter:"+id, label, cs.filter == id) {
		cs.filter = id
	}
}

// sourceChip is the pill that filters results by source; it says whether it
// was clicked this frame.
func (a *app) sourceChip(key, label string, on bool) bool {
	p := a.pal
	chip := ui.ButtonBase().Key(key).Style(s.Height(26), s.Padding(0, 11, 0, 11), s.Radius(999), s.Align(s.Center), s.Justify(s.Center)).FocusRing(false).Label(label)
	if on {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		chip.Style(s.Background(p.accent.Alpha(0.14))).Border(1, p.accent.Alpha(0.5))
	} else {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		chip.Style(s.Background(p.hover)).Border(1, p.hairline)
	}
	chip.Children(func() {
		text := p.muted
		if on {
			text = p.accent
		}
		// TODO(mygo 1.0): .TextColor(text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(s.FontSize(12), s.TextColor(text), s.SingleLine(true))
	})
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	return chip.Clicked()
}

// searchScopeControl switches between the active source and every source.
// 跨源首版只搜歌曲，切过去时从别的分类回到歌曲。
func (a *app) searchScopeControl() {
	c := ui.Current()
	at := 0
	if a.settings.SearchAll {
		at = 1
	}
	ui.Row().Style(s.Margin(0, 0, 14, 0)).Children(func() {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		if !segmented(c.Key("search-scope"), &at, T("This Source"), T("All Sources")) {
			return
		}
		a.settings.SearchAll = at == 1
		a.settings.save()
		r := a.route
		if a.settings.SearchAll && r.kind != music.SearchTracks {
			r.kind = music.SearchTracks
			a.resetPagePosition(r)
			a.show(r)
		}
		a.changed()
	})
}

// crossGroupSection is one source's heading and songs; its own loading and
// error stay here, away from the other sources' groups.
func (a *app) crossGroupSection(g *crossGroup) {
	p := a.pal
	ui.Column().Style(s.Margin(0, 0, 20, 0)).Children(func() {
		ui.Row().Style(s.Height(30), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(g.lib.name()).Style(s.FontSize(13), s.FontWeight(700))
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch {
			case g.page.loading:
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Loading…")).Style(s.FontSize(12), s.TextColor(p.muted))
			case g.page.err != "":
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(g.page.err).Style(s.FontSize(12), s.TextColor(p.muted))
				ui.Box().Style(s.Width(4))
				ui.Button(T("Retry")).Key("cross-retry:"+g.lib.id).Style(s.Height(24), s.Padding(0, 10, 0, 10)).OnClick(func() {
					a.retryCrossGroup(g)
				})
			case g.page.loaded:
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(i18n.Songs(len(g.res.Tracks))).Style(s.FontSize(12), s.TextColor(p.muted))
				if g.page.more {
					ui.Box().Style(s.Width(4))
					ui.Button(T("Load More")).Key("cross-more:"+g.lib.id).Style(s.Height(24), s.Padding(0, 10, 0, 10)).OnClick(func() {
						a.moreCrossGroup(g)
					})
				}
			}
		})
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case g.page.loading && !g.page.loaded:
			return
		case g.page.err != "" && len(g.res.Tracks) == 0:
			return
		case len(g.res.Tracks) == 0:
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Nothing found")).Style(s.FontSize(12.5), s.TextColor(p.muted), s.Padding(2, 12, 10, 12))
		default:
			for i := range g.res.Tracks {
				a.trackRow(g.res.Tracks, i, true, "")
			}
		}
	})
}

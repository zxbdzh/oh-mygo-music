package app

import (
	"errors"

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
		// 账号变化只使对应的来源失效，隔离之前请求的迟到响应。
		for i, g := range cs.groups {
			if g.epoch != g.lib.pageEpoch {
				cs.groups[i] = &crossGroup{lib: g.lib, epoch: g.lib.pageEpoch, page: paged{loading: true}}
				go a.askCrossGroup(cs, cs.groups[i], 0)
			}
		}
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
			cs.groups = append(cs.groups, &crossGroup{lib: lib, epoch: lib.pageEpoch, page: paged{loading: true}})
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
		return a.cross == cs && cs.epoch == a.crossEpoch && a.libraryCurrent(g.lib, g.epoch)
	}, func(err error) string {
		// 联搜中的单个来源不能弹出登录框或带走整个搜索页。
		switch {
		case errors.Is(err, music.ErrSignIn):
			a.sourceResult(g.lib, "Search", err)
			return T("Sign in required")
		case errors.Is(err, music.ErrSetup):
			a.sourceResult(g.lib, "Search", err)
			return T("Setup required")
		}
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
		if a.playbackSwitch != nil && cs == &a.playbackSwitch.search {
			defer bump(a.candidatesRev)
		} else {
			defer bump(a.pageRev)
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

// 重试和续页都只问当前来源，从它已返回的歌曲数继续。
func (a *app) moreCrossGroup(g *crossGroup) {
	cs := a.cross
	if cs == nil || g.page.loading || (!g.page.more && g.page.err == "") || !a.libraryCurrent(g.lib, g.epoch) {
		return
	}
	g.page.loading, g.page.err = true, ""
	bump(a.pageRev)
	go a.askCrossGroup(cs, g, len(g.res.Tracks))
}

func (a *app) crossSearchPage() {
	cs := a.crossSearchFor(a.route)
	if cs == nil {
		a.scrollPage(func() { a.heading(T("Search"), T("Search · all sources")) })
		return
	}
	// 只拼接当前可见来源，保留同名歌曲和各自的音源、版本与队列位置。
	var tracks []music.Track
	var groups []*crossGroup
	for _, g := range cs.groups {
		if cs.filter == "" || g.lib.id == cs.filter {
			groups = append(groups, g)
			tracks = append(tracks, g.res.Tracks...)
		}
	}
	a.trackRows(tracks, true, func() {
		a.searchHeading(i18n.Songs(len(tracks)), len(tracks) > 0)
		a.searchTools(tracks, func() { a.crossSourceChips(cs) })
		// 失败入口放在结果之前，避免被其它来源的长列表挤到屏幕外。
		pending := false
		for _, g := range groups {
			if g.page.err != "" || g.page.loading {
				pending = true
				a.crossGroupStatus(g)
			}
		}
		if len(groups) == 0 {
			a.empty(T("No source can search for songs. Add or enable one first."))
		} else if len(tracks) == 0 && !pending {
			a.empty(T("Nothing found"))
		}
	}, func() {
		for _, g := range groups {
			if g.page.more && g.page.err == "" && !g.page.loading {
				a.crossGroupStatus(g)
			}
		}
	})
}

// crossSourceChips 在“全部来源”的结果里按来源筛选；切换只影响显示，
// 已经拿到的结果和分页状态都保留，不会重新请求。
func (a *app) crossSourceChips(cs *crossSearch) {
	current := 0
	for i, g := range cs.groups {
		if g.lib.id == cs.filter {
			current = i + 1
		}
	}
	row := ui.Row().Style(s.Wrap(true), s.Gap(8), s.MinWidth(0), s.Shrink(1))
	a.filterTabs(row, len(cs.groups)+1, current, func(i int) {
		cs.filter = ""
		if i > 0 {
			cs.filter = cs.groups[i-1].lib.id
		}
		bump(a.pageRev)
	}, func(i int, _ func() bool) ui.Element {
		id, label := "", T("All")
		if i > 0 {
			lib := cs.groups[i-1].lib
			id, label = lib.id, lib.name()
		}
		chip := ui.ButtonBase().Key("cross-filter:"+id).Label(label).Style(s.Height(30), s.Padding(0, 7), s.Radius(5),
			s.Align(s.Center), s.TextColor(a.pal.muted), s.Hover(s.Background(a.pal.hover)),
			s.Checked(s.TextColor(a.pal.text), s.Background(a.pal.selectedTint())))
		chip.Children(func() {
			ui.Text(label).Style(s.FontSize(13), s.SingleLine(true), s.MaxWidth(150)).Tooltip(label)
		})
		if id != "" {
			chip.Label(Tf("Filter by source: %s", label))
		}
		return chip
	})
}

// sourceChip is the pill that filters results by source; it says whether it
// was clicked this frame.
func (a *app) sourceChip(key, label string, on bool) ui.Element {
	p := a.pal
	chip := ui.ButtonBase().Key(key).Style(s.Height(26), s.Padding(0, 11, 0, 11), s.Radius(999), s.Align(s.Center), s.Justify(s.Center)).FocusRing(false).Label(label)
	if on {
		chip.Style(s.Background(p.accent.Alpha(0.14))).Style(s.BorderWidth(1), s.BorderColor(p.accent.Alpha(0.5)))
	} else {
		chip.Style(s.Background(p.hover)).Style(s.BorderWidth(1), s.BorderColor(p.hairline))
	}
	chip.Children(func() {
		text := p.muted
		if on {
			text = p.accent
		}
		ui.Text(label).Style(s.FontSize(12), s.TextColor(text), s.SingleLine(true))
	})
	return chip
}

// searchScopeControl switches between the active source and every source.
// 跨源首版只搜歌曲，切过去时从别的分类回到歌曲。
func (a *app) searchScopeControl() {
	at := 0
	if a.settings.SearchAll {
		at = 1
	}
	// 搜索范围会写入偏好；只允许明确选择，不让滚轮发起跨源搜索。
	segmented(&at, func(i int) {
		a.browseMotion.switchTab(at, i)
		at = i
		a.settings.SearchAll = at == 1
		r := a.route
		if a.settings.SearchAll && r.kind != music.SearchTracks {
			r.kind = music.SearchTracks
			a.resetPagePosition(r)
			a.show(r)
		} else {
			bump(a.pageRev)
		}
		a.changed()
	}, T("This Source"), T("All Sources")).Key("search-scope")
}

func (a *app) crossGroupStatus(g *crossGroup) {
	p := a.pal
	line := ui.Row().Key("search-status:"+g.lib.id).Style(s.Align(s.Center), s.Gap(10), s.Margin(0, 12, 8, 12), s.Padding(6, 10), s.Radius(8), s.Background(p.hover))
	line.Children(func() {
		ui.Text(g.lib.name()).Style(s.FontSize(12.5), s.FontWeight(650), s.SingleLine(true), s.MaxWidth(160))
		if g.page.loading {
			ui.Text(T("Searching…")).Style(s.FontSize(12), s.TextColor(p.muted))
			return
		}
		label, detail := T("Load More"), i18n.Songs(len(g.res.Tracks))
		if g.page.err != "" {
			label, detail = T("Retry"), g.page.err
		}
		ui.Text(detail).Style(s.FontSize(12.5), s.TextColor(p.muted), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(detail)
		ui.Button(label).Style(s.Height(26), s.Padding(0, 10), s.NoShrink(true)).OnClick(func() { a.moreCrossGroup(g) })
	})
}

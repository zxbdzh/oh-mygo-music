package app

import (
	"errors"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// crossSearch 是“全部来源”的一次搜索：每个能搜的来源各占一组，互不等待。
type crossSearch struct {
	query string
	kind  music.SearchKind
	epoch uint64 // 本轮的世代，上一轮的迟到响应按它丢弃
	// filter 是按来源筛选时留下的源 ID，"" 表示全部显示；它只筛已加载的结果。
	filter   string
	groups   []*crossGroup
	tracks   []music.Track // 全部来源的可见行，原始分页仍归各组所有。
	versions map[string][]music.Track
	expanded string
	focused  *music.Track // 仅当前实际有键盘焦点的行，离开行时清空。
}

type crossSearchHealth struct {
	timeouts int
	until    time.Time
}

func (h *crossSearchHealth) paused(now time.Time) bool {
	if !h.until.IsZero() && !now.Before(h.until) {
		*h = crossSearchHealth{}
	}
	return !h.until.IsZero()
}

func searchTimedOut(err error) bool {
	if err == nil || errors.Is(err, music.ErrSignIn) || errors.Is(err, music.ErrSetup) {
		return false
	}
	var timeout interface{ Timeout() bool }
	if errors.As(err, &timeout) && timeout.Timeout() {
		return true
	}
	// 插件运行时和脚本转发的网络错误可能只剩文本。
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "the plugin didn't answer search in time") ||
		strings.Contains(msg, "context deadline exceeded") || strings.Contains(msg, "i/o timeout")
}

func (h *crossSearchHealth) record(err error, now time.Time) {
	if !searchTimedOut(err) {
		*h = crossSearchHealth{}
		return
	}
	h.timeouts++
	if h.timeouts >= 3 {
		h.until = now.Add(time.Minute)
	}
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
		changed := false
		for i, g := range cs.groups {
			if g.epoch != g.lib.pageEpoch {
				cs.groups[i] = &crossGroup{lib: g.lib, epoch: g.lib.pageEpoch, page: paged{loading: true}}
				changed = true
				go a.askCrossGroup(cs, cs.groups[i], 0)
			}
		}
		if changed && cs.kind == music.SearchTracks {
			a.groupRecordings(cs)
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
		if canSearchKind(lib, r.kind) {
			cs.groups = append(cs.groups, &crossGroup{lib: lib, epoch: lib.pageEpoch, page: paged{loading: true}})
		}
	}
	a.cross = cs
	for _, g := range cs.groups {
		if g.lib.id != local.ID && g.lib.searchHealth.paused(a.currentTime()) {
			g.page = paged{err: T("Search paused after repeated timeouts. Retry now or search again in a minute.")}
			continue
		}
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
			if lib.id != local.ID {
				lib.searchHealth.record(err, a.currentTime())
			}
			defer bump(a.pageRev)
		}
		g.page.loading = false
		if err != nil {
			g.page.err = describeError(err)
			return
		}
		a.sourceResult(lib, "Search", nil)
		appendSearchPage(lib, &g.res, &g.page, res)
		if a.cross == cs && cs.kind == music.SearchTracks {
			a.groupRecordings(cs)
		}
	})
}

// 重试和续页都只问当前来源，从它已返回的结果数继续。
func (a *app) moreCrossGroup(g *crossGroup) {
	cs := a.cross
	if cs == nil || !slices.Contains(cs.groups, g) || g.page.loading || (!g.page.more && g.page.err == "") || !a.libraryCurrent(g.lib, g.epoch) {
		return
	}
	g.page.loading, g.page.err = true, ""
	bump(a.pageRev)
	go a.askCrossGroup(cs, g, g.res.Len())
}

func (a *app) crossSearchPage() {
	cs := a.crossSearchFor(a.route)
	if cs == nil {
		a.scrollPage(func() { a.heading(T("Search"), T("Search · all sources")) })
		return
	}
	var tracks []music.Track
	var groups []*crossGroup
	total, shown := 0, 0
	for _, g := range cs.groups {
		total += g.res.Len()
		if cs.filter == "" || g.lib.id == cs.filter {
			groups = append(groups, g)
			shown += g.res.Len()
			if cs.filter != "" {
				tracks = g.res.Tracks
			}
		}
	}
	if cs.kind == music.SearchTracks {
		// 动态列表重建会卸载原行。只在重建前焦点仍在行内时恢复，避免抢走搜索框的输入。
		if tr := cs.focused; tr != nil && cs.filter == "" {
			a.pageFocus = trackRowFocus{key: trackRowKey{tr.Source, tr.ID, 0}, valid: true, restore: true}
		}
		total = len(cs.tracks)
		if cs.filter == "" {
			tracks, shown = cs.tracks, total
		}
	}
	header := func() {
		sub := i18n.Count(shown)
		if cs.kind == music.SearchTracks {
			sub = i18n.Songs(shown)
		}
		a.searchHeading(sub)
		a.searchTools(tracks)
		a.crossSourceChips(cs, total)
		if len(tracks) > 0 && !a.trackSelectActive() {
			a.insertHint()
		}
		// 失败入口放在结果之前，避免被其它来源的长列表挤到屏幕外。
		pending := false
		for _, g := range groups {
			if g.page.err != "" || g.page.loading {
				pending = true
				a.crossGroupStatus(g)
			}
		}
		if len(groups) == 0 {
			a.empty(T("No source supports this search. Add or enable one first."), emptyAction{icon: iconAddSource, label: T("Add Source"), key: "cross-empty-add-source", click: func() {
				a.open(route{page: pagePlugins, id: communityTab})
			}})
		} else if shown == 0 && !pending {
			a.empty(T("Nothing found"))
		}
	}
	if cs.kind == music.SearchTracks {
		// 展开只提供单次插播入口，不把子项加入选择和队列顺序。
		a.trackRows(tracks, true, header, func() {
			for _, g := range groups {
				if g.page.more && g.page.err == "" && !g.page.loading {
					a.crossGroupStatus(g)
				}
			}
		})
		return
	}
	a.scrollPage(func() {
		header()
		for _, g := range groups {
			if g.res.Len() == 0 {
				continue
			}
			lib := g.lib
			ui.Box().Style(a.cardGrid(g.res.Len(), 240), s.Gap(8), s.Margin(0, 12, 12, 12)).Children(func() {
				for _, ar := range g.res.Artists {
					card := a.searchLink(lib, pageArtist, ar.ID, ar.Name, ar.ImageURL, lib.name(), iconUser)
					a.artistHint(card, lib, ar)
				}
				for _, al := range g.res.Albums {
					a.albumHint(a.searchLink(lib, pageAlbum, al.ID, al.Name, al.ImageURL, lib.name(), iconAlbum), lib, al)
				}
				for _, pl := range g.res.Playlists {
					pl = *lib.playlistDisplay(&pl)
					card := a.searchLink(lib, pagePlaylist, pl.ID, pl.Name, pl.ImageURL, lib.name(), iconPlaylist)
					a.playlistHint(card, lib, &pl)
					card.ContextMenu(func(m *ui.Menu) { a.queuePlaylistItem(m, lib, pl.ID) })
				}
				for _, show := range g.res.Shows {
					a.searchLink(lib, pageShow, show.ID, show.Name, show.ImageURL, lib.name(), iconPodcast)
				}
			})
			if g.page.more && g.page.err == "" && !g.page.loading {
				a.crossGroupStatus(g)
			}
		}
	})
}

// crossSourceChips 在“全部来源”的结果里按来源筛选；切换只影响显示，
// 已经拿到的结果和分页状态都保留，不会重新请求。
func (a *app) crossSourceChips(cs *crossSearch, total int) {
	current := 0
	for i, g := range cs.groups {
		if g.lib.id == cs.filter {
			current = i + 1
		}
	}
	row := ui.Row().Style(s.Wrap(true), s.Gap(4), s.Margin(0, 12, 10, 12))
	a.filterTabs(row, len(cs.groups)+1, current, func(i int) {
		a.exitTrackSelect()
		cs.expanded = ""
		cs.filter = ""
		if i > 0 {
			cs.filter = cs.groups[i-1].lib.id
		}
		bump(a.pageRev)
	}, func(i int, _ func() bool) ui.Element {
		id, label, count := "", T("All"), total
		if i > 0 {
			g := cs.groups[i-1]
			id, label, count = g.lib.id, g.lib.name(), g.res.Len()
		}
		chip := ui.ButtonBase().Key("cross-filter:"+id).Label(label).Style(s.Height(30), s.Padding(0, 10), s.Gap(5), s.Radius(6),
			s.Align(s.Center), s.TextColor(a.pal.muted), s.Hover(s.Background(a.pal.hover)),
			s.Checked(s.TextColor(a.pal.accent), s.Background(a.pal.accent.Alpha(0.12))))
		chip.Children(func() {
			ui.Text(label).Style(s.FontSize(13), s.SingleLine(true), s.MaxWidth(150)).Tooltip(label)
			ui.Text(i18n.Count(count)).Style(s.FontSize(11.5))
		})
		if id != "" {
			chip.Label(Tf("Filter by source: %s", label))
		}
		return chip
	})
}

// searchScopeControl switches between the active source and every source.
// 切回当前来源时，只有当前分类不可用才回到该来源的默认分类。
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
		a.exitTrackSelect()
		if !a.settings.SearchAll && !canSearchKind(a.library, r.kind) {
			r.kind = defaultSearchKind(a.library)
			a.resetPagePosition(r)
			a.show(r)
		} else {
			bump(a.pageRev)
		}
		a.changed()
	}, T("This Source"), T("All Sources")).Key("search-scope")
}

func (cs *crossSearch) watchFocus(focused *ui.Signal[bool], tr *music.Track) {
	clear := func() {
		if cs.focused == tr {
			cs.focused = nil
		}
	}
	ui.OnCleanup(clear)
	ui.Watch(focused.Get, func(in, _ bool) {
		if in {
			cs.focused = tr
		} else {
			clear()
		}
	})
}

func (a *app) searchVersions(tracks []music.Track, i int) []music.Track {
	cs := a.cross
	if cs == nil || cs.filter != "" || !sameList(tracks, cs.tracks) || a.trackSelectActive() {
		return nil
	}
	return cs.versions[a.trackSelectionKey(&tracks[i])]
}

func (a *app) recordingButton(cs *crossSearch, tr *music.Track, count int) {
	key := a.trackSelectionKey(tr)
	icon := iconDown
	if cs.expanded == key {
		icon = iconUp
	}
	pillButton(icon, Tf("%d versions", count), a.pal.accent.Alpha(0.09), a.pal.accent).
		Key("versions").Label(Tf("Versions of %s", tr.Name)).KeepFocus().
		Style(s.Width(102), s.Height(28), s.Padding(0, 6), s.FontSize(12)).OnClick(func() {
		if cs.expanded == key {
			cs.expanded = ""
		} else {
			cs.expanded = key
		}
		bump(a.pageRev)
	})
}

func (a *app) recordingSources(cs *crossSearch, versions []music.Track, index int) {
	p := a.pal
	visible := cs.tracks // 下标属于本次渲染的列表，迟到的结果可能已改变顺序。
	ui.Column().Style(s.Margin(2, 12, 6, 12), s.Padding(4, 10), s.Radius(8), s.Background(p.hover)).Children(func() {
		for _, tr := range versions {
			name := a.trackLib(&tr).name()
			ui.Row().Key(trackKey{tr.Source, tr.ID}).Style(s.Align(s.Center), s.Height(40), s.Gap(10)).Children(func() {
				ui.Text(name).Style(s.Width(95), s.FontSize(12.5), s.FontWeight(600), s.SingleLine(true)).Tooltip(name)
				detail := tr.Name
				if tr.Album.Name != "" {
					detail += " · " + tr.Album.Name
				}
				ui.Text(detail).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(12), s.SingleLine(true), s.TextColor(p.muted)).Tooltip(detail)
				ui.Text(clock(tr.Length())).Style(s.FontSize(12), s.TextColor(p.muted), s.FontFeatures("tnum"))
				status := T("Available")
				if tr.Unavailable {
					status = T("Unavailable")
				}
				ui.Text(status).Style(s.Width(74), s.FontSize(12), s.TextAlign(s.End), s.SingleLine(true), s.TextColor(p.muted)).TooltipTruncated()
				iconButton(iconPlay, 14, p.accent, Tf("Play from %s", name)).Disabled(tr.Unavailable).OnClick(func() {
					// 沿用搜索页插播，来源只在本次点击替换，不污染后续多选或队列。
					tracks := slices.Clone(visible)
					tracks[index] = tr
					a.playTrackFrom(a.playSourceName(), tracks, index)
				})
				actionButton(T("Split")).Label(Tf("Split version from %s", name)).Style(s.Height(26), s.Padding(0, 9), s.FontSize(12)).OnClick(func() {
					a.correctRecording(cs, []music.Track{tr}, true)
				})
			})
		}
	})
}

func (a *app) mergeRecordingButton(cs *crossSearch) {
	selected := a.selectedTracks(cs.tracks)
	ok := len(selected) == 2
	for _, tr := range selected {
		ok = ok && tr.Source != local.ID && tr.ID != "" && tr.ShowID == ""
	}
	actionButton(T("Merge recordings")).Disabled(!ok).Tooltip(T("Select two recordings to merge")).Style(s.Height(28), s.Padding(0, 9), s.FontSize(12)).OnClick(func() {
		a.correctRecording(cs, selected, false)
	})
}

func (a *app) crossGroupStatus(g *crossGroup) {
	p := a.pal
	line := ui.Row().Key("search-status:"+g.lib.id).Style(s.Align(s.Center), s.Gap(12), s.Margin(8, 12, 8, 12), s.Padding(8, 12), s.Radius(8), s.Background(p.hover))
	line.Children(func() {
		ui.Text(g.lib.name()).Style(s.FontSize(12.5), s.FontWeight(650), s.SingleLine(true), s.MaxWidth(160))
		if g.page.loading {
			ui.Text(T("Searching…")).Style(s.FontSize(12), s.TextColor(p.muted))
			return
		}
		label, detail := T("Load More"), i18n.Count(g.res.Len())
		if g.page.err != "" {
			label, detail = T("Retry"), g.page.err
		}
		ui.Text(detail).Style(s.FontSize(12.5), s.TextColor(p.muted), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(detail)
		actionButton(label).Style(s.Height(28), s.Padding(0, 12), s.NoShrink(true)).OnClick(func() { a.moreCrossGroup(g) })
	})
}

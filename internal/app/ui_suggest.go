package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// suggestDelay is how long typing pauses before suggestions are asked for.
const suggestDelay = 220 * time.Millisecond

// suggestState is what a search may be after, as its query is typed.
type suggestState struct {
	query   string   // what they are for
	items   []string // what the source says it may be after
	loading bool
	failed  bool
	timer   *time.Timer // waiting for typing to pause
}

// suggest asks the source for suggestions for q, once typing pauses, if it has
// any to give.
func (a *app) suggest(q string) {
	s := &a.suggestions
	if q == s.query {
		return
	}
	a.dismissSuggestions()
	s.query = q
	lib := a.library
	if !lib.can("suggest") {
		return
	}
	s.loading = true
	s.timer = time.AfterFunc(suggestDelay, func() {
		items, err := lib.src.Suggest(q)
		a.post(func() {
			// Typed on, or searched since.
			if lib != a.library || q != s.query {
				return
			}
			s.timer, s.loading, s.failed = nil, false, err != nil
			s.items = items[:min(len(items), 10)]
			bump(a.suggestRev)
		})
	})
}

func (a *app) dismissSuggestions() {
	s := &a.suggestions
	if s.timer != nil {
		s.timer.Stop()
	}
	*s = suggestState{}
}

// hotSearchState is what a source says people search for now, asked once the
// search field opens empty.
type hotSearchState struct {
	items   []string // what people are searching for
	loading bool
	done    bool // asked, whether or not it answered
}

// loadHotSearches asks the source what people search for now, once per source,
// so opening the field again doesn't ask again.
func (a *app) loadHotSearches() {
	lib := a.library
	if !lib.can("hotSearches") || lib.hot.loading || lib.hot.done {
		return
	}
	searcher, ok := lib.src.(music.HotSearcher)
	if !ok {
		return
	}
	h := &lib.hot
	h.loading = true
	epoch := lib.pageEpoch
	go func() {
		items, err := searcher.HotSearches()
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) {
				return
			}
			h.loading, h.done = false, true
			if err == nil {
				h.items = items
				bump(a.suggestRev)
			}
		})
	}()
}

// 浏览页和设置页共用顶栏搜索的尺寸与焦点反馈，输入和结果各自管理。
func (a *app) toolbarSearch(p palette) ui.Element {
	field := ui.Row().Style(style.Height(36), style.MinWidth(0), style.Shrink(1), style.Align(style.Stretch),
		style.BorderWidth(1), style.BorderColor(style.Transparent),
		style.FocusWithin(style.BorderColor(p.accent), style.Shadow(style.BoxShadow{Spread: 3, Color: p.accent.Alpha(0.15)})))
	if a.glassOn(ui.Current()) {
		field.Style(style.Radius(18)).Material(glass.Glass{})
	} else {
		field.Style(style.Radius(8), style.Background(p.subtle), style.BorderColor(p.hairline),
			style.FocusWithin(style.Background(p.bg), style.BorderColor(p.accent)))
	}
	return field
}

// 平底面板只给筛选框着色，避免给每个输入框再做一次背景采样。
func (a *app) filterField(p palette, height float32) ui.Element {
	radius := float32(7)
	if a.glassOn(ui.Current()) {
		radius = height / 2
	}
	return ui.Row().Style(style.Height(height), style.MinWidth(0), style.Shrink(1), style.Align(style.Stretch),
		style.Radius(radius), style.Background(p.hover), style.BorderWidth(1), style.BorderColor(p.hairline),
		style.Hover(style.BorderColor(p.muted.Alpha(0.45))),
		style.FocusWithin(style.Background(p.bg), style.BorderColor(p.accent), style.Shadow(style.BoxShadow{Spread: 2, Color: p.accent.Alpha(0.14)})))
}

func searchIcon(p palette) {
	ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(28),
		style.Align(style.Center), style.Justify(style.Center)).IgnoreInput(true).Children(func() {
		ui.Icon(iconSearch).Style(style.Width(13), style.Height(13), style.TextColor(p.muted))
	})
}

// 输入和清空共用写回路径。输入法选词时 Esc 留给输入法，关键词为空时留给上层面板。
func filterInput(p palette, query *ui.Signal[string], label string, change, closeField func()) *ui.TextInputElement {
	in := ui.TextInputBase(query).Placeholder(label)
	in.Style(style.Grow(1), style.MinWidth(0), style.PaddingStart(28), style.PaddingEnd(6), style.FontSize(13)).Label(label)
	if change != nil {
		in.OnChange(change)
	}
	clear := func() {
		if query.Peek() == "" {
			if closeField != nil {
				closeField()
			}
			return
		}
		query.Set("")
		if change != nil {
			change()
		}
		in.Focus()
	}
	in.OnTextKey(func(k ui.TextKey) bool {
		if k.Key != ui.KeyEscape || k.Mods != 0 || k.Text() == "" && closeField == nil {
			return false
		}
		clear()
		return true
	})
	searchIcon(p)
	ui.DynamicOn(func() bool { return query.Get() == "" }, func(empty bool) {
		if !empty {
			clearSearchButton(p, clear)
		} else if closeField != nil {
			searchDismissButton(p, T("Close Search"), clear)
		}
	})
	return in
}

func clearSearchButton(p palette, clear func()) {
	searchDismissButton(p, T("Clear Search"), clear)
}

func searchDismissButton(p palette, label string, clear func()) {
	pressGlass(ui.ButtonBase(), 14).Key("clear-search").Style(style.Width(28), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).
		KeepFocus().FocusRing(false).Label(label).OnClick(clear).Children(func() {
		ui.Box().Style(style.Width(16), style.Height(16), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Background(p.faint), style.Hover(style.Background(p.muted))).Children(func() {
			ui.Icon(iconX).Style(style.Width(9), style.Height(9), style.TextColor(p.bg))
		})
	})
}

// searchField 在顶栏显示搜索建议和最近的搜索记录。
func (a *app) searchField() {
	p := a.pal
	rev := ensureSignal(&a.suggestRev)
	query := ui.NewSignal(a.query)
	focus := ui.NewSignal(false)
	field := a.toolbarSearch(p).Style(style.Width(366), style.MinWidth(135), style.Margin(0, 6, 0, 12))
	field.Children(func() {
		cb := ui.ComboboxBase(query)
		placeholder := T("Songs, artists, albums")
		if canResumeBooks(a.library) && !a.settings.SearchAll {
			placeholder = T("Search books")
		}
		cb.Input.Placeholder(placeholder).OnChange(func() { a.query = query.Peek() }).OnSubmit(func() {
			if q := strings.TrimSpace(query.Peek()); q != "" {
				cb.Close()
				a.search(q)
			}
		}).Key("search").Ref(&a.searchBox).Label(T("Search")).OnFocus(func(on bool) {
			focus.Set(on)
			// 侧栏和快捷键只转移焦点，组合框本身只在点击输入框时展开。
			if on && query.Peek() == "" {
				cb.SetOpen(true)
			}
		}).Style(style.Grow(1), style.MinWidth(0), style.PaddingStart(28), style.FontSize(13))
		searchIcon(p)
		ui.Show(func() bool { return !focus.Get() && query.Get() == "" && a.searched.query == "" }, func() {
			ui.Text(paletteShortcut("F")).Style(style.FontSize(11), style.TextColor(p.faint), style.Padding(1, 4), style.Margin(6, 8, 6, 0), style.BorderColor(p.hairline), style.BorderWidth(1), style.Radius(4)).IgnoreInput(true)
		})
		ui.Show(func() bool { return query.Get() != "" || a.searched.query != "" && a.searched.src == a.id }, func() {
			clearSearchButton(p, func() { cb.Close(); query.Set(""); a.clearSearch() })
		})
		type searchState struct {
			query         string
			focused, open bool
		}
		ui.Watch(func() searchState { return searchState{strings.TrimSpace(query.Get()), focus.Get(), cb.Open()} }, func(state, _ searchState) {
			if state.focused && state.open && state.query != "" {
				a.suggest(state.query)
			} else if a.suggestions.query != "" {
				a.dismissSuggestions()
			}
			if state.focused && state.query == "" {
				a.loadHotSearches()
			}
		})
		pop := popoverColors(p.dark)
		cb.Popup(func(panel ui.Element) {
			a.glassPanel(panel).Style(style.Margin(6, 0, 0, 0), style.Padding(5), style.Gap(1), style.MinWidth(field.Bounds().W), style.MaxWidth(420),
				style.Radius(12), style.Background(pop.fill), style.BorderWidth(0.5), style.BorderColor(pop.edge),
				style.Shadow(style.BoxShadow{Y: 8, Blur: 24, Spread: -4, Color: style.RGBA(0, 0, 0, 0.2)}))
			header := func(label string) {
				ui.Text(label).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(p.faint), style.SingleLine(true), style.Padding(4, 8, 2, 8))
			}
			ui.Dynamic(func() {
				rev.Get()
				q, s := strings.TrimSpace(query.Get()), &a.suggestions
				option := func(key, label string, weight int) {
					row := cb.Item(label).Style(style.Height(34), style.Padding(0, 10), style.Gap(9), style.Radius(7), style.Align(style.Center), style.Checked(style.Background(p.press))).Label(label)
					row.Children(func() {
						glyph := iconSearch
						switch {
						case strings.HasPrefix(key, "history:"):
							glyph = iconHistory
						case key == "ai":
							glyph = iconSparkles
						case key == "clear":
							glyph = iconTrash
						}
						ui.Icon(glyph).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(p.muted))
						text := ui.Text(label).Style(style.FontSize(13), style.FontWeight(style.Weight(weight)), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
						if strings.HasPrefix(key, "history:") {
							a.searchHistoryHint(text.Style(style.Grow(1)), label)
						} else if key == "clear" {
							text.Style(style.Grow(1)).Tooltip(T("Clears local searches only. No undo."))
						}
						if key == "query" {
							scope := a.library.name()
							if a.settings.SearchAll {
								scope = T("All Sources")
							}
							ui.Spacer()
							ui.Text(scope).Style(style.FontSize(11), style.TextColor(p.muted), style.MaxWidth(100), style.SingleLine(true))
						}
					})
					row.OnClick(func() { cb.Close(); a.choose(key, q); query.Set(a.query) })
				}
				if q == "" {
					panel.Label(T("Search"))
					if len(a.hot.items) > 0 {
						header(T("Hot Searches"))
						for _, item := range a.hot.items {
							option("hot:"+item, item, 400)
						}
					}
					if len(a.settings.SearchHistory) > 0 {
						if len(a.hot.items) > 0 {
							ui.Box().Style(style.Height(0.5), style.Margin(4, 8), style.Background(pop.edge))
						}
						header(T("Recent Searches"))
						for _, h := range a.settings.SearchHistory {
							option("history:"+h, h, 400)
						}
						ui.Box().Style(style.Height(0.5), style.Margin(4, 8), style.Background(pop.edge))
						option("clear", T("Clear Recent Searches"), 400)
					}
					return
				}
				panel.Label(T("Suggestions"))
				// The query first, which Enter searches as typed.
				first := Tf("Search for “%s”", q)
				option("query", first, 500)
				if a.extendedAI && (canSearchKind(a.library, music.SearchTracks) || a.settings.SearchAll) {
					option("ai", T("Find songs with AI"), 500)
				}
				if s.query == q && len(s.items) > 0 {
					ui.Box().Style(style.Height(0.5), style.Margin(4, 8), style.Background(pop.edge))
					for _, item := range s.items {
						option("suggest:"+item, item, 400)
					}
				}
			})
		})
	})
}
func (a *app) choose(key, q string) {
	if key == "ai" {
		a.findSongs(q)
		return
	}
	if key == "clear" {
		a.clearSearchHistory()
		return
	}
	if h, ok := strings.CutPrefix(key, "history:"); ok {
		a.query = h
		a.search(h)
		return
	}
	if key == "query" {
		a.search(q)
		return
	}
	if item, ok := strings.CutPrefix(key, "hot:"); ok {
		a.query = item
		a.search(item)
		return
	}
	if item, ok := strings.CutPrefix(key, "suggest:"); ok {
		a.query = item
		a.search(item)
	}
}

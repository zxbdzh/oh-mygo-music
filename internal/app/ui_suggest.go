package app

import (
	"strings"
	"time"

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
			if q != s.query {
				return
			}
			s.timer, s.loading, s.failed = nil, false, err != nil
			s.items = items[:min(len(items), 10)]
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
	src     string   // which source the words came from
	items   []string // what people are searching for
	loading bool
	done    bool // asked, whether or not it answered
}

// loadHotSearches asks the source what people search for now, once per source,
// so opening the field again doesn't ask again.
func (a *app) loadHotSearches() {
	h := &a.hot
	lib := a.library
	if lib == nil || !lib.can("hotSearches") || h.loading || (h.done && h.src == lib.id) {
		return
	}
	searcher, ok := lib.src.(music.HotSearcher)
	if !ok {
		return
	}
	// Switching sources clears the last source's words before asking.
	h.src, h.items, h.loading = lib.id, nil, true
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
			}
		})
	}()
}

// searchField is the search field atop the sidebar, which suggests what
// its query may be after as it is typed, and, empty, lists the searches
// before.
func (a *app) searchField() {
	c := ui.Current(
	// The input fills the field, under its icon, so a click anywhere on the
	// field focuses it.
	)
	p := a.pal

	field := ui.Row().Style(style.Height(32), style.Radius(9), style.Align(style.Stretch), style.Margin(0, 0, 14, 0))
	// TODO(mygo 1.0): c.Focused(h) is gone: el.Focused() in a binding, or .OnFocus(fn), on the ui.Element itself
	if c.Focused(a.searchBox) {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		field.Style(style.Background(p.bg)).Shadow(0, 0, 0, 3, p.accent.Alpha(0.25)).Border(1, p.accent.Alpha(0.6))
	} else {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		field.Style(style.Background(p.hover)).Border(1, p.hairline)
	}
	field.Children(func() {
		// With something to clear, it ends in a button that clears it, as
		// NSSearchField's does: the query, and the results the sidebar
		// goes back to.
		clearable := a.query != "" || a.searched.query != "" && a.searched.src == a.id
		// 清除按钮压在输入框右侧；输入框要让出这段宽度，长关键词才不会盖住它。
		// 用外边距而不是内边距：文字只在自己的框内裁切，内边距挡不住。
		var margin float32
		if clearable {
			margin = 28
		}
		// TODO(mygo 1.0): ui.ComboboxBase takes a signal in 1.0, not a pointer: keep a.query in a *ui.Signal and pass it
		cb := ui.ComboboxBase(&a.query).Key("search")
		in := cb.Input.Bind(&a.searchBox).Grow(1).MinWidth(0).PaddingStart(31).PaddingEnd(10).MarginEnd(margin).
			Placeholder(T("Search")).FontSize(13).Label(T("Search"))
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconSearch).Style(style.Width(14), style.Height(14), style.TextColor(p.muted), style.Position(style.Absolute), style.Left(10), style.Top(8)).IgnoreInput(true)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if clearable {
			x := ui.ButtonBase().Key("clear-search").Style(style.Width(22), style.Height(22), style.Align(style.Center), style.Justify(style.Center), style.Position(style.Absolute), style.Right(4), style.Top(4)).
				KeepFocus().FocusRing(false).Label(T("Clear Search"))
			fill := p.faint
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if x.Hovered() {
				fill = p.muted
			}
			x.Children(func() {
				// TODO(mygo 1.0): .Background(fill) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(14), style.Height(14), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Background(fill)).Children(func() {
					// TODO(mygo 1.0): .TextColor(p.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(iconX).Style(style.Width(8), style.Height(8), style.TextColor(p.bg))
				})
			})
			x.OnClick(func() {
				cb.SetOpen(false)
				a.clearSearch()
			})
		}
		q := strings.TrimSpace(a.query)
		s := &a.suggestions
		switch {
		case in.Focused() && cb.Open() && q != "":
			a.suggest(q)
		case s.query != "":
			a.dismissSuggestions()
		}
		// Empty, it lists what people search for now, and the searches before.
		if q == "" {
			if in.Focused() {
				a.loadHotSearches()
			}
			// 没有历史也没有热搜时不开空面板；加载中先保持打开等结果。
			if len(a.settings.SearchHistory) == 0 && !a.hot.loading && len(a.hot.items) == 0 {
				cb.SetOpen(false)
			}
		}
		// It drops down as NSSearchField's menu does, in the colors of the
		// sidebar's other dropdowns: a header, the options, and clearing
		// the searches before last.
		pop := popoverColors(p.dark)
		cb.Popup(func(panel ui.Element) {
			panel.AttachTo(field, style.AnchorBottomStart, style.AnchorTopStart).
				Margin(6, 0, 0, 0).Padding(5).Gap(1).MaxWidth(sidebarWidth+60).
				Radius(12).Background(pop.fill).Border(0.5, pop.edge).
				Shadow(0, 8, 24, -4, style.RGBA(0, 0, 0, 0.2))
			if w := field.Bounds().W; w > 0 {
				panel.MinWidth(w)
			}
			header := func(label string) {
				// TODO(mygo 1.0): .TextColor(p.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(label).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(p.faint), style.SingleLine(true), style.Padding(4, 8, 2, 8))
			}
			option := func(key, label string, weight int) {
				// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .PaddingX is an attribute now: put s.PaddingX(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
				row := cb.Item(key).Height(26).PaddingX(8).Radius(6).AlignItems(style.Center).Label(label)
				if row.Highlighted() {
					row.Background(p.press)
				}
				row.Children(func() {
					// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(label).Style(style.FontSize(13), style.FontWeight(style.Weight(weight)), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				})
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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
						// TODO(mygo 1.0): .Background(pop.edge) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Style(style.Height(0.5), style.Margin(4, 8), style.Background(pop.edge))
					}
					header(T("Recent Searches"))
					for _, h := range a.settings.SearchHistory {
						option("history:"+h, h, 400)
					}
					// TODO(mygo 1.0): .Background(pop.edge) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Height(0.5), style.Margin(4, 8), style.Background(pop.edge))
					option("clear", T("Clear Recent Searches"), 400)
				}
				return
			}
			panel.Label(T("Suggestions"))
			// The query first, which Enter searches as typed.
			first := Tf("Search for “%s”", q)
			option("query", first, 500)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if s.query == q && len(s.items) > 0 {
				// TODO(mygo 1.0): .Background(pop.edge) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Height(0.5), style.Margin(4, 8), style.Background(pop.edge))
				for _, item := range s.items {
					option("suggest:"+item, item, 400)
				}
			}
		})
		// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
		if key, ok := cb.Chosen(); ok {
			cb.SetOpen(false)
			a.choose(key, q)
		} else if in.Submitted() && q != "" {
			cb.SetOpen(false)
			a.search(q)
		}
	})
}

// choose goes where the option chosen in the search field's popup goes.
func (a *app) choose(key, q string) {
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

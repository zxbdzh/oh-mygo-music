package app

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 歌单内搜索只过滤本页已经取到的歌曲，不请求音源；拼音索引与歌单选择面板
// 共用，歌名、艺人、专辑三个字段都参与匹配。

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// localSearchState 是歌单页或喜欢页顶部的查找栏。key 记录这批关键词属于
// 哪个页面：离开同一页面再回来仍保留，切到另一个歌单就清空。open 是查找栏
// 是否展开，默认收起，页面顶部不占位置。
type localSearchState struct {
	key     string
	open    bool
	query   string
	applied string // 上一次用于过滤的关键词，变化时列表回到顶部
	box     ui.Handle

	// 歌单只载入了第一页时，可以按需再拉一页继续搜；noMore 由音源的
	// 回答或空页确定，避免按钮点了却不再前进。
	loadingMore bool
	moreErr     string
	noMore      bool
}

// localSearchKey 是当前页面在搜索状态里的身份；不在可搜索页面时为空。
func (a *app) localSearchKey() string {
	switch a.route.page {
	case pagePlaylist:
		return "playlist:" + a.route.src + ":" + a.route.id
	case pageLiked:
		return "liked:" + a.route.src
	}
	return ""
}

// localSearchFor returns the search of the page showing, forgetting another
// page's.
func (a *app) localSearchFor() *localSearchState {
	s := &a.localSearch
	if key := a.localSearchKey(); s.key != key {
		*s = localSearchState{key: key}
	}
	return s
}

// toggleLocalSearch shows or puts away the page's find bar.
func (a *app) toggleLocalSearch() {
	s := a.localSearchFor()
	if s.open {
		a.closeLocalSearch()
		return
	}
	s.open = true
}

func (a *app) closeLocalSearch() {
	s := &a.localSearch
	s.open, s.query, s.applied = false, "", ""
}

// filterTracks 返回 tracks 里与 query 匹配的歌；空查询返回原列表。
func filterTracks(query string, tracks []music.Track) []music.Track {
	words := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	if len(words) == 0 {
		return tracks
	}
	var out []music.Track
	for _, tr := range tracks {
		if trackMatches(words, &tr) {
			out = append(out, tr)
		}
	}
	return out
}

// trackMatches 要求每个词都命中歌名、艺人或专辑之一，词可以分开输入，
// 如「zjl 晴天」。
func trackMatches(words []string, tr *music.Track) bool {
	for _, word := range words {
		if !textMatches(word, tr.Name) && !textMatches(word, tr.ArtistNames()) && !textMatches(word, tr.Album.Name) {
			return false
		}
	}
	return true
}

func textMatches(word, text string) bool {
	if text == "" {
		return false
	}
	if strings.Contains(strings.ToLower(text), word) {
		return true
	}
	return pinyinContains(text, word)
}

// pageSearchRow 画出固定的搜索栏，并把这一帧的过滤结果写进 shown。outer
// 负责留出页边距与标题栏高度。
func (a *app) pageSearchRow(tracks []music.Track, shown *[]music.Track, loading bool, placeholder string) {
	c := ui.Current()
	s := &a.localSearch
	p := a.pal
	// 一条窄查找控件，不横贯整页；框尾的 × 清空关键词，空时收起查找栏。
	ui.Row().Style(style.Height(30), style.Align(style.Center)).Children(func() {
		// 与插件页的搜索框同尺寸，页面之间保持一套控件。
		field := ui.Row().Style(style.Width(240), style.Height(30), style.Shrink(1), style.MinWidth(160), style.Radius(8), style.Align(style.Stretch))
		// TODO(mygo 1.0): c.Focused(h) is gone: el.Focused() in a binding, or .OnFocus(fn), on the ui.Element itself
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		switch {
		case c.Focused(s.box):
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			field.Style(style.Background(p.bg)).Shadow(0, 0, 0, 3, p.accent.Alpha(0.25)).Border(1, p.accent.Alpha(0.6))
		case field.Hovered():
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			field.Style(style.Background(p.hover)).Border(1, p.muted.Alpha(0.45))
		default:
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			field.Style(style.Background(p.hover)).Border(1, p.hairline)
		}
		field.Children(func() {
			// 输入框让出左侧图标和右侧清除按钮的位置；展开时直接接收键盘。
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep s.query in a *ui.Signal and pass it
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			in := ui.TextInput(&s.query).
				Placeholder(placeholder).Key("page-search").Bind(&s.box).Style(style.Grow(1), style.MinWidth(0), style.PaddingStart(29), style.PaddingEnd(28), style.FontSize(13)).
				Label(placeholder).AutoFocus()
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconSearch).Style(style.Width(13), style.Height(13), style.TextColor(p.muted), style.Position(style.Absolute), style.Left(9), style.Top(8.5)).IgnoreInput(true)
			// TODO(mygo 1.0): an element's shortcuts are .OnShortcut(mods, key, fn) in 1.0, or .OnKey(func(ev ui.KeyEvent) bool { … }) returning whether it took the key; window-wide, ui.Shortcut(mods, key, fn)
			if in.Shortcut(0, ui.KeyEscape) {
				// 先清空关键词，再按一次收起查找栏。
				if strings.TrimSpace(s.query) != "" {
					s.query = ""
				} else {
					a.closeLocalSearch()
				}
			}
			label := T("Clear Search")
			if s.query == "" {
				label = T("Close Search")
			}
			x := ui.ButtonBase().Key("clear-page-search").Style(style.Width(22), style.Height(22), style.Align(style.Center), style.Justify(style.Center), style.Position(style.Absolute), style.Right(4), style.Top(4)).
				KeepFocus().FocusRing(false).Label(label)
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
			// TODO(mygo 1.0): this handler changes s.query, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			x.OnClick(func() {
				if s.query != "" {
					s.query = ""
				} else {
					a.closeLocalSearch()
				}
			})
		})
		q := strings.TrimSpace(s.query)
		// 结果位置随行数变化，换了关键词就回到列表顶部。
		if q != s.applied {
			s.applied = q
			a.trackList.ScrollTo(0, style.Start)
		}
		*shown = filterTracks(q, tracks)
		if loading {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Loading…")).Style(style.FontSize(12), style.TextColor(p.muted), style.MarginStart(12))
		}
	})
}

// noMatchState 是搜索没有结果时居中的空状态；副标题和按钮由调用者补。
func (a *app) noMatchState(more func()) {
	p := a.pal
	ui.Column().Style(style.Padding(56, 24, 40, 24), style.Gap(10), style.Align(style.Center)).Children(func() {
		// TODO(mygo 1.0): .Background(p.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(44), style.Height(44), style.Radius(22), style.Background(p.hover), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconSearch).Style(style.Width(17), style.Height(17), style.TextColor(p.muted))
		})
		ui.Text(T("No songs match")).Style(style.FontSize(15), style.FontWeight(600))
		if more != nil {
			more()
		}
	})
}

// noMatchNote 是过滤后没有结果时的提示。
func (a *app) noMatchNote() {
	a.noMatchState(nil)
}

// searchMoreButton 是继续往后加载歌单的按钮；primary 用于空状态里的主行动。
func (a *app) searchMoreButton(pl *music.Playlist, s *localSearchState, primary bool) {
	c := ui.Current()
	if s.noMore || !a.library.can("playlistTracks") {
		return
	}
	p := a.pal
	label := T("Search More")
	if s.loadingMore {
		label = T("Searching…")
	}
	bg, fg := p.hover.Over(p.bg), p.text
	if primary {
		bg, fg = p.accent, p.onAccent
	}
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	if pillButton(iconSearch, label, bg, fg).Key("search-more").Clicked() && !s.loadingMore {
		a.loadMorePlaylistTracks(pl, s)
	}
}

// playlistNoMatch 是歌单过滤后没有结果时的空状态：说明还有没载入的歌，
// 音源支持分页时再给一个主按钮，让用户主动拉一页继续搜。
func (a *app) playlistNoMatch(pl *music.Playlist, s *localSearchState) {
	p := a.pal
	rest := pl.TrackCount - len(pl.Tracks)
	a.noMatchState(func() {
		if rest <= 0 {
			return
		}
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(Tf("%d more songs are not loaded", rest)).Style(style.FontSize(12.5), style.TextColor(p.muted))
		a.searchMoreButton(pl, s, true)
	})
}

// playlistSearchFoot 是歌单搜索结果的页脚：没有结果时给居中的空状态，
// 有结果时在列表末尾也留一个继续往后搜的入口。
func (a *app) playlistSearchFoot(pl *music.Playlist, s *localSearchState, tracks []music.Track) {
	if strings.TrimSpace(s.query) == "" {
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(tracks) == 0 {
		a.playlistNoMatch(pl, s)
	} else if rest := pl.TrackCount - len(pl.Tracks); rest > 0 && !s.noMore {
		p := a.pal
		ui.Row().Style(style.Padding(16, 12, 20, 12), style.Gap(10), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(Tf("%d more songs are not loaded", rest)).Style(style.FontSize(12), style.TextColor(p.muted))
			a.searchMoreButton(pl, s, false)
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if s.moreErr != "" {
		// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(s.moreErr).Style(style.FontSize(12), style.TextColor(a.pal.muted), style.AlignSelf(style.Center), style.Padding(0, 24, 12, 24))
	}
}

// loadMorePlaylistTracks 拉歌单的下一批歌，追加进歌单缓存，查找栏这一帧
// 的过滤会自然带上它们。重复的 ID 丢掉，防音源 offset 不准时反复追加。
func (a *app) loadMorePlaylistTracks(pl *music.Playlist, s *localSearchState) {
	if s.loadingMore {
		return
	}
	lib := a.library
	pager, ok := lib.src.(music.PlaylistPager)
	if !ok || !lib.can("playlistTracks") {
		return
	}
	key := s.key
	offset := len(pl.Tracks)
	s.loadingMore, s.moreErr = true, ""
	epoch := lib.pageEpoch
	go func() {
		page, err := answered(pager.PlaylistTracks(pl.ID, offset))
		a.post(func() {
			// 换了页面或账号后，旧的一页不能写进新的歌单缓存。
			if !a.libraryCurrent(lib, epoch) || a.localSearch.key != key {
				return
			}
			s.loadingMore = false
			if err != nil {
				s.moreErr = a.problem(lib, err, T("Couldn't load more songs"), "Playlist")
				return
			}
			a.sourceResult(lib, "Playlist", nil)
			// 歌单可能刚被刷新换了指针，追加到当前缓存里的那一份。
			if cur := lib.playlists[pl.ID]; cur != nil {
				pl = cur
			}
			seen := make(map[string]bool, len(pl.Tracks)+len(page.Tracks))
			for _, tr := range pl.Tracks {
				seen[tr.ID] = true
			}
			for _, tr := range page.Tracks {
				if !seen[tr.ID] {
					seen[tr.ID] = true
					pl.Tracks = append(pl.Tracks, tr)
				}
			}
			s.noMore = !page.More || len(page.Tracks) == 0
		})
	}()
}

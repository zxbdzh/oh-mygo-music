package app

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 歌单内搜索只过滤本页已经取到的歌曲，不请求音源；拼音索引与歌单选择面板
// 共用，歌名、艺人、专辑三个字段都参与匹配。

// localSearchState 是歌单页或喜欢页顶部的查找栏。key 记录这批关键词属于
// 哪个页面：离开同一页面再回来仍保留，切到另一个歌单就清空。open 是查找栏
// 是否展开，默认收起，页面顶部不占位置。
type localSearchState struct {
	key     string
	open    *ui.Signal[bool]
	query   string
	results *ui.Signal[int] // 只重建搜索结果，输入法组合和光标留在原控件上
	box     ui.Element

	// 歌单只载入了第一页时，查找期间自动接着拉后面的页，搜到为止；noMore 由
	// 音源的回答或空页确定，避免一直请求却不再前进。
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
		*s = localSearchState{key: key, results: ui.NewSignal(0)}
	}
	return s
}

// toggleLocalSearch shows or puts away the page's find bar.
func (a *app) toggleLocalSearch() {
	s := a.localSearchFor()
	if ensureSignal(&s.open).Get() {
		a.closeLocalSearch()
		return
	}
	ensureSignal(&s.open).Set(true)
}

func (a *app) closeLocalSearch() {
	s := &a.localSearch
	ensureSignal(&s.open).Set(false)
	bump(s.results)
	s.query = ""
}

// queryWords 把输入拆成用于匹配和标记的词。
func queryWords(query string) []string {
	return strings.Fields(strings.ToLower(strings.TrimSpace(query)))
}

// searchWords 是当前查找栏里要标出的词；查找栏收起或没有输入时为空。
func (a *app) searchWords() []string {
	s := &a.localSearch
	// 别的页面沿用歌单留下的状态，不标。
	if s.key != a.localSearchKey() || s.open == nil || !s.open.Peek() {
		return nil
	}
	return queryWords(s.query)
}

// markRuns 把 text 里字面出现任一词的位置标出来；拼音命中没有对应文字，不标。
// 返回 nil 表示没有可标的片段，调用方照常画纯文本。
func markRuns(text string, words []string, mark style.Color) []ui.Span {
	if text == "" || len(words) == 0 {
		return nil
	}
	lower := strings.ToLower(text)
	// 大小写折叠后长度变了，位置就对不上，宁可不标。
	if len(lower) != len(text) {
		return nil
	}
	var hit []bool
	for _, word := range words {
		for at := 0; word != ""; {
			i := strings.Index(lower[at:], word)
			if i < 0 {
				break
			}
			i += at
			if hit == nil {
				hit = make([]bool, len(text))
			}
			for j := i; j < i+len(word); j++ {
				hit[j] = true
			}
			at = i + len(word)
		}
	}
	if hit == nil {
		return nil
	}
	var runs []ui.Span
	for i := 0; i < len(text); {
		j := i
		for j < len(text) && hit[j] == hit[i] {
			j++
		}
		run := ui.Span{Text: text[i:j]}
		if hit[i] {
			run.Style = style.Background(mark)
		}
		runs = append(runs, run)
		i = j
	}
	return runs
}

// markedText 画一段可能带命中标记的文字；没有命中时就是普通文本。
func (a *app) markedText(text string, words []string) ui.Element {
	if runs := markRuns(text, words, a.pal.accent.Alpha(0.22)); runs != nil {
		return ui.Spans(runs)
	}
	return ui.Text(text)
}

// filterTracks 返回 tracks 里与 query 匹配的歌；空查询返回原列表。
func filterTracks(query string, tracks []music.Track) []music.Track {
	words := queryWords(query)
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

// 查找栏与结果列表分开挂载，翻页、输入和清空都只更新下面的列表。
func (a *app) pageSearchRow(loading bool, placeholder string, more func()) {
	s := &a.localSearch
	p := a.pal
	// 一条窄查找控件，不横贯整页；框尾的 × 清空关键词，空时收起查找栏。
	ui.Row().Style(style.Height(30), style.Align(style.Center)).Children(func() {
		// 与插件页的搜索框同尺寸，页面之间保持一套控件。
		field := ui.Row().Style(style.Width(360), style.Height(30), style.Shrink(1), style.MinWidth(160), style.Radius(8), style.Align(style.Stretch))
		field.Style(style.Background(p.hover), style.BorderWidth(1), style.BorderColor(p.hairline),
			style.Hover(style.BorderColor(p.muted.Alpha(0.45))),
			style.FocusWithin(style.Background(p.bg), style.BorderColor(p.accent), style.Shadow(style.BoxShadow{Spread: 3, Color: p.accent.Alpha(0.2)})))
		field.Children(func() {
			// 输入框让出左侧图标和右侧清除按钮的位置；展开时直接接收键盘。
			query := ui.NewSignal(s.query)
			change := func() {
				s.query = query.Peek()
				if a.trackList != nil {
					a.trackList.ScrollTo(0, style.Start)
				}
				bump(s.results)
				if more != nil {
					more()
				}
			}
			in := ui.TextInput(query).OnChange(change)
			in.
				Placeholder(placeholder).Key("page-search").Ref(&s.box).Style(style.Grow(1), style.MinWidth(0), style.PaddingStart(29), style.PaddingEnd(28), style.FontSize(13)).
				Label(placeholder).AutoFocus()
			ui.Icon(iconSearch).Style(style.Width(13), style.Height(13), style.TextColor(p.muted), style.Position(style.Absolute), style.Left(9), style.Top(8.5)).IgnoreInput(true)
			clear := func() {
				if query.Peek() == "" {
					a.closeLocalSearch()
					return
				}
				query.Set("")
				change()
			}
			in.OnShortcut(0, ui.KeyEscape, clear)
			ui.DynamicOn(func() bool { return query.Get() == "" }, func(empty bool) {
				label := T("Clear Search")
				if empty {
					label = T("Close Search")
				}
				x := pressGlass(ui.ButtonBase(), 11).Key("clear-page-search").Style(style.Width(22), style.Height(22), style.Align(style.Center), style.Justify(style.Center), style.Position(style.Absolute), style.Right(4), style.Top(4)).
					KeepFocus().FocusRing(false).Label(label)
				x.Children(func() {
					ui.Box().Style(style.Width(18), style.Height(18), style.Radius(9), style.Align(style.Center), style.Justify(style.Center), style.Hover(style.Background(p.hover))).Children(func() {
						ui.Icon(iconX).Style(style.Width(9), style.Height(9), style.TextColor(p.muted))
					})
				})
				x.OnClick(clear)
			})
		})
		if loading {
			ui.Text(T("Loading…")).Style(style.FontSize(12), style.TextColor(p.muted), style.MarginStart(12))
		}
	})
}

func (a *app) noMatchNote() {
	p := a.pal
	ui.Column().Style(style.Padding(32, 24), style.Gap(10), style.Align(style.Center)).Children(func() {
		ui.Icon(iconSearch).Style(style.Width(20), style.Height(20), style.TextColor(p.muted))
		ui.Text(T("No songs match")).Style(style.FontSize(15), style.FontWeight(600))
	})
}

// 进度和续查状态紧邻播放操作；查找框就地替换「在歌单中查找」，标题和列表不动。
func (a *app) playlistTools(pl *music.Playlist, s *localSearchState, results *ui.Memo[*[]music.Track]) {
	if len(pl.Tracks) == 0 && pl.TrackCount == 0 {
		return
	}
	p := a.pal
	open := ensureSignal(&s.open)
	ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(10), style.Margin(0, 12, 10, 12)).Children(func() {
		// 状态随结果更新；查找框只在展开、收起时更换，输入时留在原控件上。
		// results 的值是刷新次数，不是匹配数；匹配数取这份筛选结果。
		ui.Dynamic(func() { a.playlistSearchStatus(pl, s, len(*results.Get())) })
		ui.Spacer()
		ui.DynamicOn(open.Get, func(bool) {
			if open.Peek() {
				a.pageSearchRow(false, T("Search in This Playlist"), func() { a.searchMoreIfNeeded(pl, s) })
				return
			}
			label := Tf("Find in “%s”", pl.Name)
			// 长歌单名不把选择入口挤到下一行。
			if pl.Name == "" || ui.ShapeText(label, style.FontSize(14), 0).Width > 190 {
				label = T("Search in This Playlist")
			}
			pillButton(iconSearch, label, p.hover.Over(p.bg), p.muted).Key("search-songs").Label(T("Search Songs")).
				Style(style.Height(30), style.Padding(0, 12), style.Radius(6)).OnClick(a.toggleLocalSearch)
		})
		a.trackSelectButton()
	})
	ui.DynamicOn(s.results.Get, func(int) {
		if s.moreErr != "" {
			ui.Text(s.moreErr).Style(style.FontSize(12), style.TextColor(p.muted), style.Padding(0, 12, 10, 12))
		}
	})
}

// playlistSearchStatus 是操作栏左侧的标题、匹配数和续查状态。
func (a *app) playlistSearchStatus(pl *music.Playlist, s *localSearchState, matches int) {
	p := a.pal
	checked := len(pl.Tracks)
	if strings.TrimSpace(s.query) == "" {
		ui.Text(T("Songs")).Style(style.FontSize(20), style.FontWeight(700), style.LetterSpacing(-0.3))
	} else {
		count := ui.Text(Tf("Checked %d / %d · %d matches", checked, max(checked, pl.TrackCount), matches)).Style(style.FontSize(12.5), style.FontWeight(600))
		if matches > 0 {
			count.Tooltip(T("Play one song, then resume the queue"))
		}
	}
	if rest := pl.TrackCount - checked; rest > 0 {
		_, paged := a.library.src.(music.PlaylistPager)
		switch {
		case s.noMore || !paged || !a.library.can("playlistTracks"):
			ui.Text(Tf("%d more songs are not loaded", rest)).Style(style.FontSize(12), style.TextColor(p.muted))
		case s.moreErr != "":
			actionButton(T("Retry")).Key("search-more").Style(style.Height(26), style.Padding(0, 10), style.FontSize(12)).KeepFocus().OnClick(func() {
				a.loadMorePlaylistTracks(pl, s)
			})
		case s.loadingMore:
			ui.Text(T("Searching…")).Style(style.FontSize(12), style.TextColor(p.muted))
		}
	}
}

// searchMoreIfNeeded 在有查询、歌单还有没载入的歌时接着拉下一页，搜到为止；
// 出错后停住，等用户点重试。
func (a *app) searchMoreIfNeeded(pl *music.Playlist, s *localSearchState) {
	if s.loadingMore || s.noMore || s.moreErr != "" || len(pl.Tracks) >= pl.TrackCount || strings.TrimSpace(s.query) == "" {
		return
	}
	if _, paged := a.library.src.(music.PlaylistPager); !paged || !a.library.can("playlistTracks") {
		return
	}
	a.loadMorePlaylistTracks(pl, s)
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
	results := s.results
	offset := len(pl.Tracks)
	s.loadingMore, s.moreErr = true, ""
	bump(s.results)
	epoch := lib.pageEpoch
	go func() {
		page, err := answered(pager.PlaylistTracks(pl.ID, offset))
		a.post(func() {
			// 换了页面或账号后，旧的一页不能写进新的歌单缓存。
			if a.localSearch.results != results {
				return
			}
			s.loadingMore = false
			defer bump(s.results)
			// 翻页期间若刷新或编辑了列表，原偏移量不再适用。
			if !a.libraryCurrent(lib, epoch) || lib.playlists[pl.ID] != pl || len(pl.Tracks) != offset {
				return
			}
			if err != nil {
				s.moreErr = a.problem(lib, err, T("Couldn't load more songs"), "Playlist")
				return
			}
			a.sourceResult(lib, "Playlist", nil)
			seen := make(map[trackKey]bool, len(pl.Tracks)+len(page.Tracks))
			for _, tr := range pl.Tracks {
				seen[trackKey{tr.Source, tr.ID}] = true
			}
			for _, tr := range page.Tracks {
				key := trackKey{tr.Source, tr.ID}
				if !seen[key] {
					seen[key] = true
					pl.Tracks = append(pl.Tracks, tr)
				}
			}
			s.noMore = !page.More || len(pl.Tracks) == offset
			a.searchMoreIfNeeded(pl, s)
		})
	}()
}

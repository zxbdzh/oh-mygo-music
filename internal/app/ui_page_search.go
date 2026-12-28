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

	recentDay int // 最近播放按天筛选，和关键词一起随本页音源切换重置。
	hasDates  bool

	// 歌单只载入了第一页时，查找期间自动接着拉后面的页，搜到为止；noMore 由
	// 音源的回答或空页确定，避免一直请求却不再前进。
	loadingMore bool
	moreErr     string
	noMore      bool
	playlist    *music.Playlist
	nextOffset  int // 已收到 More 时按来源返回的原始条数续查，不能按去重后的行数跳页
}

// localSearchKey 是当前页面在搜索状态里的身份；不在可搜索页面时为空。
func (a *app) localSearchKey() string {
	switch a.route.page {
	case pageAlbum:
		return "album:" + a.route.src + ":" + a.route.id
	case pagePlaylist:
		return "playlist:" + a.route.src + ":" + a.route.id
	case pageLiked:
		return "liked:" + a.route.src
	case pageRecent:
		return "recent:" + a.route.src
	case pageBrowse:
		if a.route.localSongs() {
			return "local:songs"
		}
	case pageSection:
		return "section:" + a.route.src + ":" + a.route.id + ":" + a.route.query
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
	if a.route.page == pageSearch {
		return queryWords(a.route.query)
	}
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
		a.filterField(p, 30).Style(style.Width(func() float32 {
			if s.hasDates {
				return min(260, a.listWidth()*.32)
			}
			return min(300, a.listWidth()*.38)
		}), style.MinWidth(160)).Children(func() {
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
			in := filterInput(p, query, placeholder, change, a.closeLocalSearch)
			in.Key("page-search").Ref(&s.box).AutoFocus()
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

// 结果和状态可独立更新，保持输入焦点、选区和输入法组合状态。
func (a *app) collectionTools(pl *music.Playlist, s *localSearchState, results *ui.Memo[*[]music.Track], all func() []music.Track) {
	label := T("Filter Tracks")
	var more func()
	switch a.route.page {
	case pagePlaylist:
		label = T("Search in This Playlist")
		more = func() { a.searchMoreIfNeeded(pl, s) }
	case pageLiked:
		label = T("Search in Liked Songs")
		lib := a.library
		ui.DynamicOn(s.results.Get, func(int) {
			if strings.TrimSpace(s.query) != "" && lib.likedPaged.more && !lib.likedPaged.loading && lib.likedPaged.err == "" {
				a.loadLikedPage(lib)
			}
		})
	}
	p := a.pal
	open := ensureSignal(&s.open)
	ui.Row().Style(style.Align(style.Center), style.Gap(10), style.Margin(0, 12, 10, 12)).Children(func() {
		// 长翻译和续查状态只在左侧换行，右侧查找、选择和输入焦点保持原位。
		ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Wrap(true), style.Align(style.Center), style.GapX(10)).Children(func() {
			if s.hasDates {
				labels := []string{T("All"), T("Today"), T("Yesterday"), T("Earlier")}
				ui.DynamicOn(func() int { s.results.Get(); return s.recentDay }, func(day int) {
					a.textFilters(labels, day, func(next int) {
						s.recentDay = next
						if a.trackList != nil {
							a.trackList.ScrollTo(0, style.Start)
						}
						bump(s.results)
					})
				})
			} else {
				ui.Dynamic(func() { a.playlistSearchStatus(pl, s, len(all()), len(*results.Get())) })
			}
		})
		ui.DynamicOn(open.Get, func(bool) {
			if open.Peek() {
				a.pageSearchRow(a.route.page == pageLiked && a.likedPaged.loading, label, more)
				return
			}
			capsuleButton(iconSearch, label, p.hover.Over(p.bg), p.muted).Key("search-songs").Label(T("Search Songs")).
				Style(style.Height(30), style.Padding(0, 12)).OnClick(a.toggleLocalSearch)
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
func (a *app) playlistSearchStatus(pl *music.Playlist, s *localSearchState, checked, matches int) {
	p := a.pal
	if strings.TrimSpace(s.query) == "" {
		ui.Text(T("Songs")).Style(style.FontSize(15), style.FontWeight(650))
	} else {
		total := checked
		if pl != nil {
			total = max(total, pl.TrackCount)
		} else if a.route.page == pageLiked && a.likedPaged.more {
			total = max(total, a.likedPaged.total)
		}
		count := ui.Text(Tf("Checked %d / %d · %d matches", checked, total, matches)).Style(style.FontSize(12.5), style.FontWeight(600))
		if matches > 0 {
			count.Tooltip(T("Play one song, then resume the queue"))
		}
	}
	if pl == nil {
		return
	}
	if rest := pl.TrackCount - len(pl.Tracks); rest > 0 || s.nextOffset > 0 {
		_, paged := a.library.src.(music.PlaylistPager)
		switch {
		case s.noMore || !paged || !a.library.can("playlistTracks"):
			if strings.TrimSpace(s.query) != "" {
				ui.Text(Tf("%d more songs are not loaded", rest)).Style(style.FontSize(12), style.TextColor(p.muted))
			}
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
	if s.loadingMore || s.noMore || s.moreErr != "" || strings.TrimSpace(s.query) == "" {
		return
	}
	if s.nextOffset == 0 && len(pl.Tracks) >= pl.TrackCount {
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
	if idx := a.library.locations; idx != nil && idx.fetching == pl.ID {
		return
	}
	if s.loadingMore {
		return
	}
	lib := a.library
	pager, ok := lib.src.(music.PlaylistPager)
	if !ok || !lib.can("playlistTracks") {
		return
	}
	results := s.results
	loaded := len(pl.Tracks)
	offset := max(loaded, s.nextOffset)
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
			if !a.libraryCurrent(lib, epoch) || lib.playlists[pl.ID] != pl || len(pl.Tracks) != loaded {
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
			s.noMore = !page.More || len(pl.Tracks) == loaded
			s.nextOffset = 0
			if !s.noMore {
				s.nextOffset = offset + len(page.Tracks)
			}
			// 只有明确的末页才能校正总数。重复页触发的防循环停止不代表已读完。
			if !page.More {
				pl.TrackCount = len(pl.Tracks)
				a.indexPlaylistDetail(lib, pl)
			}
			a.searchMoreIfNeeded(pl, s)
		})
	}()
}

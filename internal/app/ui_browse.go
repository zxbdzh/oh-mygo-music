package app

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// Pages a source makes up itself: what its Home shows, and any other, opened
// from a link, a section's "see all" or an entry it adds to the sidebar. A page
// goes in rows of a list, built only as they scroll into view: a library's
// albums can be thousands.

// browseData is what the app has of a page, kept as it loads anew.
type browseData struct {
	page           *music.Browse
	at             time.Time // when page came
	loading        bool
	err            string
	playlistFilter *ui.Signal[string]
	folders        []local.SongFolder
	folder         string
	pagers         map[int]*pagerState // where the section's pagers rest, by section
	headingHeight  float32             // 实测页头、常用区和探索标题的总高度，不含滚动位移。
	commonFirst    int                 // 常用模式记卡片位置，不跟随探索区的续批游标。
}

// loadBrowse loads a page, unless it has, or again. One loaded longer than
// listsFresh ago is asked for anew, as it may change as the app plays, such
// as songs played lately, and shows as it was while it is.
func (a *app) loadBrowse(lib *library, page string, again bool) {
	if lib == nil || isQQFootprint(lib, page) {
		return
	}
	d := lib.browses[page]
	if d == nil {
		d = &browseData{}
		lib.browses[page] = d
	}
	if d.loading || d.page != nil && !again && time.Since(d.at) <= listsFresh {
		return
	}
	d.loading, d.err = true, ""
	epoch := lib.pageEpoch
	go func() {
		b, err := answered(lib.src.Browse(page))
		var folders []local.SongFolder
		if src, ok := lib.src.(*local.Source); ok && page == "songs" && err == nil && len(b.Sections) > 0 {
			folders = src.SongFolders(b.Sections[0].Tracks)
		}
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) || lib.browses[page] != d {
				return
			}
			defer bump(a.pageRev)
			d.loading = false
			if err != nil {
				d.err = a.problem(lib, err, T("Couldn't load this page"), "Browse")
				return
			}
			a.sourceResult(lib, "Browse", nil)
			d.page, d.at = b, time.Now()
			d.folders = folders
		})
	}()
}

func (a *app) browsePage() {
	lib := a.library
	id := a.route.id
	if isQQFootprint(lib, id) {
		a.qqFootprint(lib, id)
		return
	}
	d := lib.browses[id]
	if d == nil || d.page == nil {
		if d != nil && !d.loading {
			a.centered(d.err, func() { a.loadBrowse(lib, id, true) })
			return
		}
		a.trackSkeleton(a.pageShimmer(), true, func() {})
		return
	}
	if a.route.localSongs() && len(d.page.Sections) > 0 {
		a.localSongsPage(d)
		return
	}
	if lib.id == "qishui-app-login" && id == "listening-modes" && a.listeningModes(d) {
		return
	}
	if lib.id == "netease" && id == "listen" && a.listenReport(d.page) {
		return
	}
	// 独立歌单目录用本页筛选。多种内容混排、分页器和输入表单仍按来源定义展示。
	if len(d.page.Sections) == 1 && d.page.ImageURL == "" && d.page.Description == "" {
		sec := &d.page.Sections[0]
		if len(sec.Playlists) > 0 && !sec.Pager && !sec.OneRow && sec.Input == nil &&
			len(sec.Tracks)+len(sec.Albums)+len(sec.Artists)+len(sec.Shows)+len(sec.Stations)+len(sec.Stats)+len(sec.Bars) == 0 {
			a.browsePlaylists(d, id)
			return
		}
	}
	ui.Dynamic(func() {
		a.browseRows(d.page, id, func() { a.browseHeader(d.page) })
	})
}

func (a *app) browsePlaylists(d *browseData, id string) {
	q := ensureSignal(&d.playlistFilter)
	top, _ := a.insets()
	ui.Column().Style(a.pagePadding(top+pageGap, pagePad, 0)).Children(func() {
		a.shelfTools(q, T("Search Playlists"), func() {
			ui.Column().Style(style.Shrink(1), style.MinWidth(0)).Children(func() {
				if d.page.Subtitle != "" {
					ui.Text(d.page.Subtitle).Style(style.FontSize(12), style.TextColor(a.pal.muted), style.SingleLine(true)).TooltipTruncated()
				}
				pageTitle(d.page.Title).Style(style.SingleLine(true)).TooltipTruncated()
			})
		})
	})
	// 输入框留在滚动列表外，连续输入时只更新结果，不能改写来源或它提供的下一页链接。
	ui.Dynamic(func() {
		page, sec := *d.page, d.page.Sections[0]
		sec.Playlists = shelfMatches(q.Get(), sec.Playlists, func(pl *music.Playlist) string { return pl.Name + " " + pl.Owner })
		if len(sec.Playlists) == 0 {
			a.empty(T("No playlists match"))
		}
		page.Sections = []music.Section{sec}
		a.browseRows(&page, id, nil)
	})
}

// browseHeader heads a page the source made up: its title, and what it says
// of it, a line to each line. With a picture, it's of someone, and headed as
// an artist's page is.
func (a *app) browseHeader(page *music.Browse) {
	p := a.pal
	var lines []string
	for line := range strings.SplitSeq(page.Description, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	about := func() {
		for i, line := range lines {
			t := ui.Text(line).Key(i).Style(style.FontSize(13), style.TextColor(p.muted), style.MaxLines(2), style.LineHeight(1.45))
			if i == 0 {
				t.Style(style.Margin(2, 0, 0, 0))
			}
		}
	}
	if page.ImageURL == "" {
		if len(lines) == 0 {
			if page.Title != "" {
				a.heading(page.Title, page.Subtitle)
			}
			return
		}
		ui.Column().Style(style.Gap(4), style.Margin(0, 0, 18, 0)).Children(func() {
			if page.Subtitle != "" {
				ui.Text(page.Subtitle).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.muted), style.LetterSpacing(0.4))
			}
			pageTitle(page.Title).Style(style.MaxLines(2)).TooltipTruncated()
			about()
		})
		return
	}
	// As far below as an artist's sections are, as its first title keeps
	// none of its own.
	ui.Row().Style(style.Gap(18), style.Align(style.Center), style.Margin(0, 0, 24, 0)).Children(func() {
		ui.Box().Style(style.Width(collectionArtSize), style.Height(collectionArtSize), style.NoShrink(true), style.Radius(999), style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade})).Children(func() {
			a.coverFill(page.ImageURL, 600, 999)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
			if page.Subtitle != "" {
				ui.Text(page.Subtitle).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.accent))
			}
			pageTitle(page.Title).Style(style.MaxLines(2), style.LineHeight(1.2)).TooltipTruncated()
			about()
		})
	})
}

// A browseRow is a row of a page: a section's title, or its tracks one to a
// row, or its cards so many to a row.
type browseRow struct {
	kind     rowKind
	section  int
	from, to int
}

type browseTrackKey struct {
	section int
	track   trackRowKey
}

type rowKind int

// 歌手卡片需要更大的圆形封面和完整的名称显示，单独使用更宽的最小列宽。
const artistCardMinWidth = 200

const (
	rowFeature rowKind = iota
	rowTitle
	rowTrack
	rowAlbums
	rowArtists
	rowPlaylists
	rowShows
	rowStations
	rowStats
	rowBars
	rowLinks
	rowFilters
	rowTextLinks
	rowInput
	rowPager
	rowEmpty
)

// browseLayout lays out page in rows. The first section of Home, if tracks, is
// the card that leads it.
func browseLayout(page *music.Browse, pageID string, cols, artistCols int) []browseRow {
	var rows []browseRow
	cards := func(kind rowKind, sec *music.Section, s, n, rowCols int) {
		if sec.OneRow {
			n = min(n, rowCols)
		}
		for from := 0; from < n; from += rowCols {
			rows = append(rows, browseRow{kind, s, from, min(from+rowCols, n)})
		}
	}
	for s := range page.Sections {
		sec := &page.Sections[s]
		featured := s == 0 && pageID == "" && len(sec.Tracks) > 0
		if featured {
			rows = append(rows, browseRow{rowFeature, s, 0, 0})
		} else if sec.Title != "" || sec.MorePage != "" || sec.Pager {
			rows = append(rows, browseRow{rowTitle, s, 0, 0})
		}
		if len(sec.Filters) > 0 {
			rows = append(rows, browseRow{rowFilters, s, 0, len(sec.Filters)})
		}
		// 输入行放在标题之后、内容之前：页面打开就能看到入口。
		if sec.Input != nil {
			rows = append(rows, browseRow{rowInput, s, 0, 0})
		}
		// A pager's cards make its own rows, a page at a time.
		if sec.Pager {
			if len(sec.Stations)+len(sec.Playlists) > 0 {
				rows = append(rows, browseRow{rowPager, s, 0, 0})
			}
			continue
		}
		if !featured {
			for i := range sec.Tracks {
				rows = append(rows, browseRow{rowTrack, s, i, i})
			}
		}
		cards(rowAlbums, sec, s, len(sec.Albums), cols)
		cards(rowArtists, sec, s, len(sec.Artists), artistCols)
		cards(rowPlaylists, sec, s, len(sec.Playlists), cols)
		cards(rowShows, sec, s, len(sec.Shows), cols)
		cards(rowStations, sec, s, len(sec.Stations), cols)
		if len(sec.Stats) > 0 {
			rows = append(rows, browseRow{rowStats, s, 0, len(sec.Stats)})
		}
		if len(sec.Bars) > 0 {
			rows = append(rows, browseRow{rowBars, s, 0, len(sec.Bars)})
		}
		// 指定列数只约束链接，其他卡片保留各自的自适应列宽。
		linkCols := cols
		if sec.Columns > 0 {
			linkCols = sec.Columns
		}
		if sec.Circles {
			// 圆形入口即使没有封面也占一列，不能拆进文字胶囊行。
			cards(rowLinks, sec, s, len(sec.Links), linkCols)
		} else {
			links := sec.Links
			if sec.OneRow {
				links = links[:min(len(links), linkCols)]
			}
			// 无图入口默认汇成紧凑胶囊行，仅显式列数限制每行数量。
			for from := 0; from < len(links); {
				if links[from].ImageURL == "" {
					to := from + 1
					limit := len(links)
					if sec.Columns > 0 {
						limit = min(limit, from+linkCols)
					}
					for to < limit && links[to].ImageURL == "" {
						to++
					}
					rows = append(rows, browseRow{rowTextLinks, s, from, to})
					from = to
					continue
				}
				to := from + 1
				for to < min(from+linkCols, len(links)) && links[to].ImageURL != "" {
					to++
				}
				rows = append(rows, browseRow{rowLinks, s, from, to})
				from = to
			}
		}
		if sec.Empty != "" && len(sec.Filters)+len(sec.Tracks)+len(sec.Albums)+len(sec.Artists)+len(sec.Playlists)+len(sec.Shows)+len(sec.Stations)+len(sec.Stats)+len(sec.Bars)+len(sec.Links) == 0 {
			rows = append(rows, browseRow{rowEmpty, s, 0, 0})
		}
	}
	// 只有一个推荐区时，直接列出歌曲，避免首页下半屏空着还要点进第二页选歌。
	if len(rows) == 1 && rows[0].kind == rowFeature {
		for i := range page.Sections[0].Tracks {
			rows = append(rows, browseRow{rowTrack, 0, i, i})
		}
	}
	return rows
}

// 首页足够宽时，相邻的纯文字入口并成一行。
const wideHome = 1440

// browseRows shows a page under a header, which scrolls with it.
func (a *app) browseRows(page *music.Browse, pageID string, header func()) {
	cols := a.columns(156)
	artistCols := a.columns(artistCardMinWidth)
	layout := browseLayout(page, pageID, cols, artistCols)
	// 首页相邻的纯文字入口共用一行，保留分区编号、截断范围和原来的打开方式。
	var shortcuts []browseRow
	if pageID == "" && a.pageWidth() >= wideHome {
		for len(layout) >= 2 && len(shortcuts) < 3 {
			title, links := layout[0], layout[1]
			if title.kind != rowTitle || links.kind != rowTextLinks || title.section != links.section ||
				len(layout) > 2 && layout[2].section == links.section {
				break
			}
			shortcuts = append(shortcuts, links)
			layout = layout[2:]
		}
	}
	top, bottom := a.insets()
	padTop := top + pageGap
	if header == nil && pageID != "" {
		top, padTop = 0, 0
	}
	rows := len(layout) + 1
	keys := make([]any, rows)
	keys[0] = "header"
	counts := make(map[browseTrackKey]int)
	for index, row := range layout {
		keys[index+1] = row
		if row.kind == rowTrack {
			track := page.Sections[row.section].Tracks[row.from]
			key := browseTrackKey{row.section, trackRowKey{source: track.Source, id: track.ID}}
			occurrence := counts[key]
			counts[key]++
			key.track.occurrence = occurrence
			keys[index+1] = key
		}
	}
	a.rowKeys = trackRowKeys{}
	list := ui.List(keys, func(key any) any { return key }, func(_ any, lr ui.ListRow) {
		// keys 和 layout 来自同一次分行，换列时由外层一起重建。
		i := ui.Untrack(lr.Index)
		if i == 0 {
			ui.Column().Style(style.Padding(0, 12, 0, 12)).Children(func() {
				if header != nil {
					header()
				}
				if len(shortcuts) > 0 {
					ui.Box().Style(style.Columns(style.Repeat(len(shortcuts), style.Fr(1))), style.Margin(4, -12, 0, -12)).Children(func() {
						for _, r := range shortcuts {
							sec := &page.Sections[r.section]
							ui.Column().Style(style.MinWidth(0)).Children(func() {
								a.browseTitle("", r.section, cols, sec, true)
								a.browseChips(sec.Links[r.from:r.to])
							})
						}
					})
				}
				// 首页是推荐流，选择按钮没有明确对象；批量操作留给有曲目列表的页面。
				if pageID != "" {
					// 批量操作只包含实际渲染成行的曲目，不把推荐卡片里的隐藏曲目加入全选。
					var tracks []music.Track
					for _, row := range layout {
						if row.kind == rowTrack {
							tracks = append(tracks, page.Sections[row.section].Tracks[row.from])
						}
					}
					a.trackListSelection(tracks)
				}
			})
			return
		}
		r := layout[i-1]
		sec := &page.Sections[r.section]
		switch r.kind {
		case rowFeature:
			// What else its section has follows it untitled, as the card has
			// the title, so the card keeps it off as rows of cards keep apart.
			below := float32(0)
			if i < len(layout) && layout[i].section == r.section {
				below = cardRowGap
			}
			ui.Box().Style(style.Padding(0, 12, below, 12)).Children(func() { a.featureCard(sec, pageID, r.section) })
		default:
			a.browseSectionRow(pageID, sec, r, cols, artistCols)
		}
	})
	list.Key(a.route).
		Style(style.Grow(1), a.pagePadding(padTop, pagePad-12, bottom+32)).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
	list.TrackScroll(a.pageScroll)
	a.trackList = list
}

// browseSectionRow 让详情页追加区块沿用浏览页的卡片、链接和交互。
func (a *app) browseSectionRow(pageID string, sec *music.Section, r browseRow, cols, artistCols int) {
	switch r.kind {
	case rowTitle:
		a.browseTitle(pageID, r.section, cols, sec, r.section == 0)
	case rowFilters:
		a.browseChips(sec.Filters)
	case rowStats:
		a.browseStats(sec.Stats)
	case rowBars:
		a.browseBars(sec.Bars)
	case rowTextLinks:
		a.browseChips(sec.Links[r.from:r.to])
	case rowInput:
		a.inputRow(pageID, r.section, sec.Input)
	case rowTrack:
		a.trackRow(sec.Tracks, r.from, true, "", nil)
	case rowPager:
		a.cardPager(pageID, r.section, cols, cols, 0, sec)
	case rowEmpty:
		ui.Column().Style(style.Margin(0, 12, cardRowGap, 12)).Children(func() { a.empty(sec.Empty) })
	case rowArtists:
		// 末行不足一行时也沿用分行列数，避免把剩余歌手拉伸。
		a.cardRow(sec, r, artistCols)
	default:
		a.cardRow(sec, r, cols)
	}
}

// resourceSectionRows 返回独立列表行，长歌单仍只构建可见曲目和区块。
func (a *app) resourceSectionRows(sections []music.Section) []func() {
	if len(sections) == 0 {
		return nil
	}
	// 与插件浏览页分开命名，分页器的游标不会串到首页或其他资源。
	pageID := "\x00resource/" + strconv.Itoa(int(a.route.page)) + "/" + a.route.id
	page := &music.Browse{Sections: sections}
	if a.browses[pageID] == nil {
		a.browses[pageID] = &browseData{}
	}
	a.browses[pageID].page = page
	cols := a.columns(156)
	artistCols := a.columns(artistCardMinWidth)
	layout := browseLayout(page, pageID, cols, artistCols)
	rows := make([]func(), 0, len(layout))
	for _, row := range layout {
		rows = append(rows, func() {
			a.browseSectionRow(pageID, &sections[row.section], row, cols, artistCols)
		})
	}
	return rows
}

func (a *app) browseStats(stats []music.Stat) {
	p := a.pal
	ui.Row().Style(style.Wrap(true), style.Gap(12), style.Align(style.Start), style.Margin(0, 12, 16, 12)).Children(func() {
		for i, stat := range stats {
			ui.Column().Key(i).Style(style.Basis(148), style.Grow(1), style.MinWidth(0), style.Padding(12, 16), style.Gap(4), style.Radius(10), style.Background(p.hover)).Children(func() {
				ui.Text(stat.Label).Style(style.FontSize(13), style.TextColor(p.muted))
				ui.Text(stat.Value).Style(style.FontSize(24), style.FontWeight(700), style.FontFeatures("tnum"))
				if stat.Hint != "" {
					ui.Text(stat.Hint).Style(style.FontSize(12), style.TextColor(p.muted))
				}
			})
		}
	})
}

func (a *app) browseBars(bars []music.Bar) {
	var peak float64
	for _, bar := range bars {
		peak = max(peak, bar.Value)
	}
	p := a.pal
	ui.Column().Style(style.Gap(12), style.Margin(0, 12, 16, 12)).Children(func() {
		for i, bar := range bars {
			ui.Column().Key(i).Style(style.Gap(5)).Children(func() {
				ui.Row().Style(style.Align(style.Baseline), style.Gap(12)).Children(func() {
					ui.Text(bar.Label).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.FontSize(13))
					if bar.Text != "" {
						ui.Text(bar.Text).Style(style.FontSize(13), style.TextColor(p.muted), style.FontFeatures("tnum"))
					}
				})
				ui.Box().Style(style.Height(6), style.Radius(3), style.Background(p.hover)).Children(func() {
					// 只有正值才绘制填充，此时区块峰值也必定为正；全零时保留空轨和文字。
					if bar.Value > 0 {
						ui.Box().Style(style.Height(6), style.Radius(3), style.Width(style.Percent(float32(bar.Value/peak*100))), style.Background(p.accent))
					}
				})
			})
		}
	})
}

func (a *app) browseChips(links []music.Link) {
	ui.Row().Style(style.Wrap(true), style.Gap(6), style.Margin(0, 12, 8, 12)).Children(func() {
		for _, link := range links {
			bg, fg := a.pal.hover, a.pal.text
			if link.Active {
				bg, fg = a.pal.accent, a.pal.onAccent
			}
			chip := pillButton(nil, link.Title, bg, fg).Key(link.Page).
				Style(style.Height(28), style.Padding(0, 12, 0, 12)).Label(link.Title)
			if link.Subtitle != "" {
				chip.Tooltip(link.Subtitle)
			}
			chip.OnClick(func() {
				a.open(route{page: pageBrowse, id: link.Page})
			})
		}
	})
}

// browseInputState is the text a page's input row holds, and which row it is:
// a page shows one at a time, by page and section.
type browseInputState struct {
	key, text string
}

// inputRow is a page's field for text, such as songs to import. Submitting it
// opens the page it names, with the text in place of "{value}".
func (a *app) inputRow(pageID string, section int, in *music.Input) {
	key := pageID + "|" + strconv.Itoa(section)
	s := &a.browseInput
	if s.key != key {
		s.key, s.text = key, ""
	}
	submit := func() {
		text := strings.TrimSpace(s.text)
		if text == "" || in.Page == "" {
			return
		}
		page := strings.ReplaceAll(in.Page, "{value}", url.QueryEscape(text))
		s.text = ""
		r := route{page: pageBrowse, src: a.route.src, id: page}
		if r == a.route {
			// 同一页再次提交是动作：绕过页面缓存重新请求。
			a.loadBrowse(a.libOf(r.src), page, true)
			return
		}
		a.open(r)
	}
	ui.Row().Style(style.Margin(0, 12, cardRowGap, 12), style.Gap(10), style.Align(style.Center)).Children(func() {
		// 多行粘贴是常见输入（一行一首歌），用文本域而不是单行输入框。
		draft := ui.NewSignal(s.text)
		field := ui.TextArea(draft).OnChange(func() { s.text = draft.Peek() }).
			Placeholder(T(in.Placeholder)).Key("browse-input-"+strconv.Itoa(section)).
			Style(style.FontSize(14), style.Grow(1), style.MinWidth(0), style.MinHeight(76))
		if in.Label != "" {
			field.Label(T(in.Label))
		}
		if in.Submit != "" {
			button := pressGlass(ui.ButtonBase(), 8).Key("browse-input-submit-"+strconv.Itoa(section)).
				Style(style.Padding(7, 16), style.Radius(8), style.Background(a.pal.accent))
			button.Children(func() {
				ui.Text(in.Submit).Style(style.FontSize(13), style.TextColor(a.pal.onAccent))
			})
			button.OnClick(func() {
				submit()
			})
		}
	})
}

// browseTitle is a section's title, with the pages of it, or a way to all of
// it, if there's more.
func (a *app) browseTitle(pageID string, section, capacity int, sec *music.Section, first bool) {
	margin := float32(32)
	if first {
		margin = 0
	}
	a.browseHeading(sec, margin, func() {
		if sec.Pager {
			a.pagerControls(pageID, section, capacity, sec)
		}
	})
}

func (a *app) browseHeading(sec *music.Section, margin float32, controls func()) {
	// 音源自己的分区与首页上移的分区保持同一层级。
	size, weight, bottom, moreText := float32(20), 700, float32(12), T("See All")
	if a.route.page == pageHome {
		size, weight, bottom, moreText = 19, 600, 10, T("More")
		if margin > 0 {
			margin = 20
		} else {
			margin = 16
		}
	}
	ui.Row().Style(style.Margin(margin, 12, bottom, 12), style.Align(style.Baseline)).Children(func() {
		pageTitle(sec.Title).Style(style.FontSize(size), style.FontWeight(weight), style.LetterSpacing(-0.3), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true)).TooltipTruncated()
		controls()
		if sec.MorePage != "" {
			a.sectionMore(moreText).Key("more").OnClick(func() {
				a.open(route{page: pageBrowse, id: sec.MorePage})
			})
		}
	})
}

// cardRowGap is the room under a row of cards.
const cardRowGap = 28

// cardRow is a row of a section's cards, which keep their columns whatever
// the number in the last row.
func (a *app) cardRow(sec *music.Section, r browseRow, cols int) {
	// 渲染与链接分行使用同一列数，避免六个入口在 Grid 内再次换行。
	if r.kind == rowLinks && sec.Columns > 0 {
		cols = sec.Columns
	}
	ui.Box().Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.GapX(20), style.Margin(0, 12, cardRowGap, 12)).Children(func() {
		for i := r.from; i < r.to; i++ {
			switch r.kind {
			case rowAlbums:
				a.albumCard(&sec.Albums[i])
			case rowArtists:
				a.artistCard(&sec.Artists[i])
			case rowPlaylists:
				a.playlistCard(&sec.Playlists[i])
			case rowShows:
				a.showCard(&sec.Shows[i])
			case rowStations:
				a.stationCard(&sec.Stations[i])
			case rowLinks:
				l := &sec.Links[i]
				if sec.Circles {
					a.circleLinkCard(l).OnClick(func() {
						a.open(route{page: pageBrowse, id: l.Page})
					})
				} else {
					a.coverCard(l.Title, l.ImageURL, l.Subtitle, nil).OnClick(func() { a.open(route{page: pageBrowse, id: l.Page}) })
				}
			}
		}
	})
}

// circleLinkCard 只负责页面导航，不展示副标题或播放操作。
func (a *app) circleLinkCard(l *music.Link) ui.Element {
	card := a.coverTile(l.ImageURL, iconNote, 999, nil).Label(l.Title)
	card.Children(func() {
		ui.Text(l.Title).Style(style.FontSize(13), style.FontWeight(500), style.MaxLines(2), style.LineHeight(1.35), style.TextAlign(style.Center)).TooltipTruncated()
	})
	return card
}

// sectionOf finds the section a section's page shows.
func (a *app) sectionOf(r route) *music.Section {
	page := a.library.home
	if r.id != "" {
		if d := a.library.browses[r.id]; d != nil {
			page = d.page
		}
	}
	at, err := strconv.Atoi(r.query)
	if page == nil || err != nil || at < 0 || at >= len(page.Sections) {
		return nil
	}
	return &page.Sections[at]
}

// sectionPage lists the tracks of a section the feature card shows only a few
// of. It's headed as the card is: the day over the first cover's colors, and
// the day's date over the title.
func (a *app) sectionPage() {
	c := ui.Current()
	sec := a.sectionOf(a.route)
	if sec == nil {
		a.centered(T("This page is gone"), nil)
		return
	}
	p := a.pal
	now := c.Now()
	title := sec.PageTitle
	if title == "" {
		title = sec.Title
	}
	about := i18n.Songs(len(sec.Tracks))
	if sec.Subtitle != "" {
		about += " · " + sec.Subtitle
	}
	a.collectionRows(func() []music.Track { return sec.Tracks }, func(tracks []music.Track, _ bool) {
		ui.Row().Style(style.Gap(18), style.Align(style.Center), style.Padding(0, 12, 14, 12)).Children(func() {
			a.dayCover(sec.Tracks, now)
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(collectionInfoGap)).Children(func() {
				ui.Text(i18n.Today(now)).Style(style.FontSize(12), style.FontWeight(600), style.LetterSpacing(0.3), style.TextColor(p.muted), style.MaxLines(1))
				pageTitle(title).Style(style.MaxLines(2), style.LineHeight(1.2)).TooltipTruncated()
				ui.Text(about).Style(style.FontSize(13), style.TextColor(p.muted), style.MaxLines(2))
				ui.Row().Style(style.Wrap(true), style.Gap(10)).Children(func() { a.playButtons(tracks) })
			})
		})
	})
}

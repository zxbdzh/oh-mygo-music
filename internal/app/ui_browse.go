package app

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// Pages a source makes up itself: what its Home shows, and any other, opened
// from a link, a section's "see all" or an entry it adds to the sidebar. A page
// goes in rows of a list, built only as they scroll into view: a library's
// albums can be thousands.

// browseData is what the app has of a page, kept as it loads anew.
type browseData struct {
	page          *music.Browse
	at            time.Time // when page came
	loading       bool
	err           string
	pagers        map[int]*pagerState // where the section's pagers rest, by section
	headingHeight float32             // 实测页头、常用区和探索标题的总高度，不含滚动位移。
	commonFirst   int                 // 常用模式记卡片位置，不跟随探索区的续批游标。
}

// loadBrowse loads a page, unless it has, or again. One loaded longer than
// listsFresh ago is asked for anew, as it may change as the app plays, such
// as songs played lately, and shows as it was while it is.
func (a *app) loadBrowse(lib *library, page string, again bool) {
	if lib == nil {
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
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) || lib.browses[page] != d {
				return
			}
			d.loading = false
			if err != nil {
				d.err = a.problem(lib, err, T("Couldn't load this page"), "Browse")
				return
			}
			a.sourceResult(lib, "Browse", nil)
			d.page, d.at = b, time.Now()
		})
	}()
}

func (a *app) browsePage() {
	lib := a.library
	id := a.route.id
	d := lib.browses[id]
	if d == nil || d.page == nil {
		if d != nil && !d.loading {
			a.centered(d.err, func() { a.loadBrowse(lib, id, true) })
			return
		}
		a.trackSkeleton(a.pageShimmer(), true, func() {})
		return
	}
	if lib.id == "qishui-app-login" && id == "listening-modes" && a.listeningModes(d) {
		return
	}
	if lib.id == "netease" && id == "listen" && a.listenReport(d.page) {
		return
	}
	a.browseRows(d.page, id, func() { a.browseHeader(d.page) })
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
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			t := ui.Text(line).Key(i).Style(style.FontSize(13), style.TextColor(p.muted), style.MaxLines(2), style.LineHeight(1.45))
			if i == 0 {
				// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
				t.Style(style.Margin(2, 0, 0, 0))
			}
		}
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if page.ImageURL == "" {
		if len(lines) == 0 {
			if page.Title != "" {
				a.heading(page.Title, page.Subtitle)
			}
			return
		}
		ui.Column().Style(style.Gap(4), style.Margin(0, 0, 18, 0)).Children(func() {
			if page.Subtitle != "" {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(page.Subtitle).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.muted), style.LetterSpacing(0.4))
			}
			ui.Text(page.Title).Style(style.FontSize(30), style.FontWeight(700), style.LetterSpacing(-0.6))
			about()
		})
		return
	}
	// As far below as an artist's sections are, as its first title keeps
	// none of its own.
	ui.Row().Style(style.Gap(28), style.Align(style.End), style.Margin(0, 0, 34, 0)).Children(func() {
		// TODO(mygo 1.0): .Shadow(p.cardShade) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(artistPhotoSize), style.Height(artistPhotoSize), style.Radius(artistPhotoSize/2), style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade})).Children(func() {
			a.coverFill(page.ImageURL, 600, artistPhotoSize/2)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if page.Subtitle != "" {
				// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(page.Subtitle).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.accent))
			}
			ui.Text(page.Title).Style(style.FontSize(30), style.FontWeight(800), style.LetterSpacing(-0.6), style.MaxLines(2), style.LineHeight(1.2))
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
	return rows
}

// browseRows shows a page under a header, which scrolls with it.
func (a *app) browseRows(page *music.Browse, pageID string, header func()) {
	c := ui.Current()
	cols := a.columns(156)
	artistCols := a.columns(artistCardMinWidth)
	layout := browseLayout(page, pageID, cols, artistCols)
	top, bottom := a.insets()
	a.underTop, a.underBottom = true, true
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
	a.trackList.Key = func(index int) any { return keys[index] }
	a.rowKeys = trackRowKeys{}
	now := c.Now()
	// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
	// TODO(mygo 1.0): .Padding(top + pageGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.List(&a.trackList, rows, func(i int) {
		if i == 0 {
			ui.Column().Style(style.Padding(0, 12, 0, 12)).Children(func() {
				a.startMark()
				header()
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
		if i == rows-1 {
			defer a.endMark()
		}
		r := layout[i-1]
		sec := &page.Sections[r.section]
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch r.kind {
		case rowFeature:
			// What else its section has follows it untitled, as the card has
			// the title, so the card keeps it off as rows of cards keep apart.
			below := float32(0)
			if i < len(layout) && layout[i].section == r.section {
				below = cardRowGap
			}
			ui.Box().Style(style.Padding(0, 12, below, 12)).Children(func() { a.featureCard(sec, pageID, r.section, now) })
		default:
			a.browseSectionRow(pageID, sec, r, cols, artistCols)
		}
	}).Key(a.route).
		Style(style.Grow(1), style.Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12)).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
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
		a.trackRow(sec.Tracks, r.from, true, "")
	case rowPager:
		a.cardPager(pageID, r.section, cols, cols, sec)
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
			// TODO(mygo 1.0): browseSectionRow no longer takes a context: give the key to the element it makes with .Key
			a.browseSectionRow(pageID, &sections[row.section], row, cols, artistCols)
		})
	}
	return rows
}

func (a *app) browseStats(stats []music.Stat) {
	p := a.pal
	ui.Row().Style(style.Wrap(true), style.Gap(12), style.Align(style.Start), style.Margin(0, 12, 16, 12)).Children(func() {
		for i, stat := range stats {
			// TODO(mygo 1.0): .Background(p.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Key(i).Style(style.Basis(148), style.Grow(1), style.MinWidth(0), style.Padding(12, 16), style.Gap(4), style.Radius(10), style.Background(p.hover)).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(stat.Label).Style(style.FontSize(13), style.TextColor(p.muted))
				ui.Text(stat.Value).Style(style.FontSize(24), style.FontWeight(700), style.FontFeatures("tnum"))
				if stat.Hint != "" {
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
						// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(bar.Text).Style(style.FontSize(13), style.TextColor(p.muted), style.FontFeatures("tnum"))
					}
				})
				// TODO(mygo 1.0): .Background(p.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Height(6), style.Radius(3), style.Background(p.hover)).Children(func() {
					// 只有正值才绘制填充，此时区块峰值也必定为正；全零时保留空轨和文字。
					if bar.Value > 0 {
						// TODO(mygo 1.0): .WidthPercent(float32(bar.Value / peak * 100)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.WidthPercent(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Background(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Style(style.Height(6), style.Radius(3), style.Width(style.Percent(float32(bar.Value/peak*100))), style.Background(p.accent))
					}
				})
			})
		}
	})
}

func (a *app) browseChips(links []music.Link) {
	c := ui.Current()
	ui.Row().Style(style.Wrap(true), style.Gap(6), style.Margin(0, 12, 8, 12)).Children(func() {
		for _, link := range links {
			bg, fg := a.pal.hover, a.pal.text
			if link.Active {
				bg, fg = a.pal.accent, a.pal.onAccent
			}
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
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
		// TODO(mygo 1.0): ui.TextArea takes a signal in 1.0, not a pointer: keep s.text in a *ui.Signal and pass it
		field := ui.TextArea(&s.text).
			Placeholder(T(in.Placeholder)).Key("browse-input-"+strconv.Itoa(section)).
			Style(style.FontSize(14), style.Grow(1), style.MinWidth(0), style.MinHeight(76))
		if in.Label != "" {
			field.Label(T(in.Label))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if in.Submit != "" {
			// TODO(mygo 1.0): .Background(a.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			button := ui.ButtonBase().Key("browse-input-submit-"+strconv.Itoa(section)).
				Style(style.Padding(7, 16), style.Radius(8), style.Background(a.pal.accent)).FocusRing(false)
			button.Children(func() {
				// TODO(mygo 1.0): .TextColor(a.pal.onAccent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
	margin := float32(34)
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
	ui.Row().Style(style.Margin(margin, 12, 14, 12), style.Align(style.Baseline)).Children(func() {
		ui.Text(sec.Title).Style(style.FontSize(19), style.FontWeight(700), style.LetterSpacing(-0.3), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		controls()
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if sec.MorePage != "" {
			more := ui.ButtonBase().Key("more").Style(style.Padding(2, 8), style.Radius(6)).FocusRing(false).Label(T("See All"))
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if more.Hovered() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				more.Style(style.Background(a.pal.hover))
			}
			more.Children(func() {
				// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("See All")).Style(style.FontSize(13), style.TextColor(a.pal.muted))
			})
			more.OnClick(func() {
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
				// TODO(mygo 1.0): albumCard no longer takes a context: give the key to the element it makes with .Key
				a.albumCard(&sec.Albums[i])
			case rowArtists:
				// TODO(mygo 1.0): artistCard no longer takes a context: give the key to the element it makes with .Key
				a.artistCard(&sec.Artists[i])
			case rowPlaylists:
				// TODO(mygo 1.0): playlistCard no longer takes a context: give the key to the element it makes with .Key
				a.playlistCard(&sec.Playlists[i])
			case rowShows:
				// TODO(mygo 1.0): showCard no longer takes a context: give the key to the element it makes with .Key
				a.showCard(&sec.Shows[i])
			case rowStations:
				// TODO(mygo 1.0): stationCard no longer takes a context: give the key to the element it makes with .Key
				a.stationCard(&sec.Stations[i])
			case rowLinks:
				l := &sec.Links[i]
				// TODO(mygo 1.0): coverCard no longer takes a context: give the key to the element it makes with .Key
				if sec.Circles {
					// TODO(mygo 1.0): circleLinkCard no longer takes a context: give the key to the element it makes with .Key
					if a.circleLinkCard(l) {
						a.open(route{page: pageBrowse, id: l.Page})
					}
				} else if a.coverCard(l.Title, l.ImageURL, l.Subtitle, nil) {
					a.open(route{page: pageBrowse, id: l.Page})
				}
			}
		}
	})
}

// circleLinkCard 只负责页面导航，不展示副标题或播放操作。
func (a *app) circleLinkCard(l *music.Link) bool {
	p := a.pal
	card := ui.ButtonBase().Style(style.Direction(style.Vertical), style.Gap(10), style.Align(style.Stretch), style.Justify(style.Start)).FocusRing(false).Label(l.Title)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hovered := card.Hovered()
	card.Children(func() {
		art := ui.Box().Style(style.AspectRatio(1), style.Radius(999))
		if hovered {
			// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(…) in the element's Style, given a signal or a function of the state
			art.Style(style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 28, Spread: -6, Color: p.cardShade}))
		} else {
			// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(…) in the element's Style, given a signal or a function of the state
			art.Style(style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 0, Color: style.Color{}}))
		}
		art.Children(func() {
			a.coverFill(l.ImageURL, 400, 999)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if l.ImageURL == "" {
				ui.Row().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
					// TODO(mygo 1.0): .TextColor(p.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(iconNote).Style(style.Width(40), style.Height(40), style.TextColor(p.faint))
				})
			}
		})
		ui.Text(l.Title).Style(style.FontSize(13), style.FontWeight(500), style.MaxLines(2), style.LineHeight(1.35), style.TextAlign(style.Center))
	})
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	return card.Clicked()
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
	a.trackRows(sec.Tracks, true, func() {
		ui.Row().Style(style.Gap(28), style.Align(style.End), style.Padding(0, 0, 26, 0)).Children(func() {
			a.dayCover(sec.Tracks, now)
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(i18n.Today(now)).Style(style.FontSize(12), style.FontWeight(600), style.LetterSpacing(0.3), style.TextColor(p.muted), style.MaxLines(1))
				ui.Text(title).Style(style.FontSize(30), style.FontWeight(800), style.LetterSpacing(-0.6), style.MaxLines(2), style.LineHeight(1.2))
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(about).Style(style.FontSize(13), style.TextColor(p.muted), style.MaxLines(2))
				ui.Row().Style(style.Wrap(true), style.Gap(10), style.Margin(8, 0, 0, 0)).Children(func() { a.playButtons(sec.Tracks) })
			})
		})
	})
}

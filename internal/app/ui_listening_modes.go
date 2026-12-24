package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 固定探索行的文字区可容纳两行标题和一行说明，不让某张短标题改变整页容量。
func modeRowHeight(width float32, cols int) float32 {
	const captionHeight = 68
	return max(1, (width-20*float32(cols-1))/float32(cols)) + captionHeight
}

// listeningModes 只接管已知的常用/探索组合；插件新增其他内容时交回通用浏览页，不丢区块。
func (a *app) listeningModes(d *browseData) bool {
	c := ui.Current()
	common, explore := -1, -1
	for i, sec := range d.page.Sections {
		if len(sec.Tracks)+len(sec.Albums)+len(sec.Artists)+len(sec.Shows) != 0 {
			return false
		}
		switch {
		case sec.OneRow && !sec.Pager && i == 0 && len(sec.Playlists)+len(sec.Links) == 0:
			common = i
		case sec.Pager && explore == -1:
			explore = i
		default:
			return false
		}
	}
	headingHeight := ui.NewSignal(d.headingHeight)
	ui.Dynamic(func() {
		cols := a.columns(156)
		top, bottom := a.insets()
		height := c.Size().Get().Height
		width := a.pageWidth()
		cardHeight := modeRowHeight(width, cols)
		room := height - top - bottom - 2*pageGap - headingHeight.Get()
		rows := 1
		if headingHeight.Get() > 0 {
			rows = max(1, int((room+modeRowGap)/(cardHeight+modeRowGap)))
		}
		capacity := cols * rows
		// 窗口只放得下一行时先让出上下的留白，末排不落到播放栏下面。
		topGap, bottomGap := float32(pageGap), float32(pageGap)
		if room < cardHeight {
			topGap, bottomGap = 0, 0
		}
		// 极矮窗口改为纵向滚动，裁切边界始终在播放栏上方。
		ui.ScrollView().Key(a.route).TrackScroll(a.pageScroll).Style(s.Grow(1), s.Margin(top, 0, bottom, 0), a.pagePadding(topGap, pagePad-12, bottomGap)).Children(func() {
			heading := ui.Column().Style(s.NoShrink(true))
			if explore >= 0 {
				// 测量内容高度而不是屏幕 Y，滚动不会额外增加页容量。尺寸稳定后不再请求帧。
				size := heading.Size()
				ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) {
					if h > 0 {
						d.headingHeight = h
						headingHeight.Set(h)
					}
				})
			}
			heading.Children(func() {
				ui.Column().Style(s.Padding(0, 12, 0, 12)).Children(func() { a.browseHeader(d.page) })
				if common >= 0 {
					a.commonModes(d, &d.page.Sections[common], cols)
				}
				if explore >= 0 {
					a.browseTitle(a.route.id, explore, capacity, &d.page.Sections[explore], common < 0)
				}
			})
			if explore >= 0 {
				a.cardPager(a.route.id, explore, cols, capacity, cardHeight, &d.page.Sections[explore])
			}
		})
	})
	return true
}

func (a *app) commonModes(d *browseData, sec *music.Section, cols int) {
	stations := sec.Stations
	var full *browseData
	if page := sec.MorePage; page != "" {
		// 与「查看全部」共享本音源的页面缓存与在途请求；MorePage 是完整目录，不是可追加的 NextPage。
		full = a.library.browses[page]
		if full == nil || (full.err == "" && full.at.Before(d.at)) {
			a.loadBrowse(a.library, page, false)
			full = a.library.browses[page]
		}
		if full.page != nil {
			var all []music.Station
			for _, group := range full.page.Sections {
				if len(all) == 0 {
					all = group.Stations
				} else if len(group.Stations) != 0 {
					all = append(all[:len(all):len(all)], group.Stations...)
				}
			}
			if len(all) != 0 {
				stations = all
			}
		}
	}
	pages := max(1, (len(stations)+cols-1)/cols)
	at := min(d.commonFirst/cols, pages-1)
	a.browseHeading(sec, 0, func() {
		if full != nil && full.err != "" {
			actionButton(T("Retry")).Key("retry").OnClick(func() {
				a.loadBrowse(a.library, sec.MorePage, true)
			})
		}
		if pages > 1 || full != nil {
			a.pageArrows(sec.Title+" · ", at, pages, "", at+1 < pages, func(dir int) {
				d.commonFirst = (at + dir) * cols
				bump(a.pageRev)
			})
		}
	})
	from := at * cols
	ui.Box().Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.GapX(20), s.Margin(0, 12)).Children(func() {
		for i := from; i < min(from+cols, len(stations)); i++ {
			a.stationCard(&stations[i])
		}
	})
}

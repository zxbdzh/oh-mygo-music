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
	cols := a.columns(156)
	top, bottom := a.insets()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	_, height := sz.Width, sz.Height
	width := a.pageWidth()
	cardHeight := modeRowHeight(width, cols)
	room := height - top - bottom - 2*pageGap - d.headingHeight
	rows := 1
	if d.headingHeight > 0 {
		rows = max(1, int((room+modeRowGap)/(cardHeight+modeRowGap)))
	}
	capacity := cols * rows
	// 极矮窗口改为纵向滚动，裁切边界始终在播放栏上方。
	// TODO(mygo 1.0): .Margin(top) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Key(a.route).TrackScroll(&a.pageScroll).Style(s.Grow(1), s.Margin(top, 0, bottom, 0), s.Padding(pageGap, pagePad-12, pageGap, pagePad-12)).Children(func() {
		heading := ui.Column().Style(s.NoShrink(true))
		if explore >= 0 {
			ps := a.pagerOf(a.library, a.route.id, explore, &d.page.Sections[explore])
			ps.reflow(width, capacity)
			// 测量内容高度而不是屏幕 Y，滚动不会额外增加页容量。尺寸稳定后不再请求帧。
			// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
			view := c.Services()
			heading.Draw(func(_ *ui.Painter, r ui.Rect) {
				if r.H != d.headingHeight {
					d.headingHeight = r.H
					view.Invalidate()
				}
			})
		}
		heading.Children(func() {
			ui.Column().Style(s.Padding(0, 12, 0, 12)).Children(func() { a.browseHeader(d.page) })
			if common >= 0 {
				// TODO(mygo 1.0): commonModes no longer takes a context: give the key to the element it makes with .Key
				a.commonModes(d, &d.page.Sections[common], cols)
			}
			if explore >= 0 {
				a.browseTitle(a.route.id, explore, capacity, &d.page.Sections[explore], common < 0)
			}
		})
		if explore >= 0 {
			a.cardPager(a.route.id, explore, cols, capacity, &d.page.Sections[explore])
		}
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
			ui.Button(T("Retry")).Key("retry").OnClick(func() {
				a.loadBrowse(a.library, sec.MorePage, true)
			})
		}
		if pages > 1 || full != nil {
			a.pageArrows(sec.Title+" · ", at, pages, "", at+1 < pages, func(dir int) {
				d.commonFirst = (at + dir) * cols
			})
		}
	})
	from := at * cols
	ui.Box().Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.GapX(20), s.Margin(0, 12)).Children(func() {
		for i := from; i < min(from+cols, len(stations)); i++ {
			// TODO(mygo 1.0): stationCard no longer takes a context: give the key to the element it makes with .Key
			a.stationCard(&stations[i])
		}
	})
}

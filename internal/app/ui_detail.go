package app

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 缺页或缺少单曲时长时，不把部分时长当作作品总时长。
func detailDuration(count int, tracks []music.Track) string {
	if count != len(tracks) || count == 0 {
		return ""
	}
	var total time.Duration
	for _, tr := range tracks {
		if tr.Length() <= 0 {
			return ""
		}
		total += tr.Length()
	}
	return formatListenDuration(total.Milliseconds())
}

func (a *app) splitDetail() bool {
	size := ui.Current().Size().Get()
	// 加宽窗口不能反而丢掉歌手列；以扣除面板和三处页边距后的净宽为准。
	if size.Width-sidebarWidth-3*pagePad-detailPanelWidth() < trackColumnsMin || size.Height < 680 {
		return false
	}
	switch a.route.page {
	case pagePlaylist:
		pl := a.playlists[a.route.id]
		return pl != nil && pl.ImageURL != "" && len(pl.Tracks) > 0
	case pageAlbum:
		d := a.albums[a.route.id]
		return d != nil && d.album != nil && d.album.Album.ImageURL != "" && len(d.album.Tracks) > 0
	}
	return false
}

// 两栏分别限宽，超宽屏多出的空间留在两侧，避免标题和时长相隔一整屏。
const detailListMax = 1240

func detailPanelWidth() float32 {
	size := ui.Current().Size().Get()
	// 矮窗先为操作行留足宽度，再按剩余高度缩小封面。
	return max(308, min(448, (size.Width-sidebarWidth)*0.28, size.Height-452))
}

// 歌单下方的推荐和歌曲表使用同一列宽，翻页距离也不能含左侧封面。
func (a *app) listWidth() float32 {
	w := a.pageWidth()
	if a.route.page != pagePlaylist {
		return w
	}
	if a.splitDetail() {
		w -= pagePad + detailPanelWidth()
	}
	return min(detailListMax, w)
}

// 只在跨过分栏边界时重建列表，搜索框和虚拟行仍由右栏管理。
func (a *app) detailPage(panel func(), content func(bool)) {
	ui.DynamicOn(a.splitDetail, func(split bool) {
		ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch), style.Justify(style.Center)).Children(func() {
			if split {
				panel()
			}
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MaxWidth(detailListMax+2*pagePad)).Children(func() { content(split) })
		})
	})
}

// 横向页头同时受可见高度和正文宽度限制，避免小窗只剩两行歌曲。
func collectionArtSize() float32 {
	size := ui.Current().Size().Get()
	return max(94, min(208, (size.Width-navWidth(size.Width))*.16, (size.Height-240)*.28))
}

func collectionInfoGap() float32 {
	if compactCollection() {
		return 4
	}
	return 10
}

// 封面取色时沿用播放页的深底和浅色文字，白色封面也不会冲淡按钮。
func (a *app) collectionPalette() palette {
	if !a.settings.CoverBackdrop {
		return a.pal
	}
	var url string
	switch a.route.page {
	case pagePlaylist:
		if pl := a.playlists[a.route.id]; pl != nil {
			url = pl.ImageURL
		}
	case pageAlbum:
		if d := a.albums[a.route.id]; d != nil && d.album != nil {
			url = d.album.Album.ImageURL
		}
	case pageArtist:
		if d := a.artists[a.route.id]; d != nil && d.page != nil {
			url = d.page.Artist.ImageURL
		}
	case pageShow:
		if d := a.library.shows[a.route.id]; d != nil && d.show != nil {
			url = d.show.ImageURL
		}
	}
	if url != "" {
		p := darkPalette
		p.muted = p.text.Alpha(0.82)
		return p
	}
	return a.pal
}

func (a *app) detailColor(url string) func() style.Color {
	p := a.collectionPalette()
	return func() style.Color {
		if url == "" || !a.settings.CoverBackdrop {
			return p.subtle
		}
		art := a.art.watch(sized(url, 600), false)
		if art == nil || art.failed {
			return p.hover.Over(p.bg)
		}
		deep, _ := backdropColors(art.tint)
		return deep
	}
}

func (a *app) detailPanel(url, kind, title string, info, actions func()) {
	p := a.collectionPalette()
	top, bottom := a.insets()
	size := ui.Current().Size()
	height := func() float32 { return size.Get().Height - top - bottom - 2*pageGap }
	font := func() float32 { return min(35, detailPanelWidth()*0.085+3, height()*0.055+2) }
	// 卡片按内容收尾。简介溢出时仅滚动上半部，操作始终留在卡内。
	ui.Column().Style(style.Width(detailPanelWidth), style.MaxHeight(height), style.AlignSelf(style.Start), style.NoShrink(true),
		style.Margin(top+pageGap, 0, bottom+pageGap, pagePad), style.Radius(16), style.TextColor(p.text), style.Background(a.detailColor(url)),
		ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 220 * time.Millisecond}})).Children(func() {
		ui.ScrollView().Style(style.Shrink(1), style.MinHeight(0), style.Padding(18, 18, 0, 18)).Children(func() {
			// 矮窗仍容得下两行标题、创建者、时长和一行简介。
			cover := func() float32 { return min(detailPanelWidth()-36, height()-282) }
			artBox := ui.Box().Style(style.Width(cover), style.AlignSelf(style.Center), style.AspectRatio(1), style.Radius(13),
				style.Shadow(style.BoxShadow{Y: 8, Blur: 22, Spread: -6, Color: p.cardShade}), style.Overflow(style.Clip))
			a.flyHeader(artBox, url, 13)
			artBox.Children(func() {
				art := ui.Box().Style(style.Grow(1))
				if !ui.Current().Preferences().ReduceMotion {
					art.Style(style.Hover(style.Scale(1.025)), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
				}
				art.Children(func() { a.coverFill(url, 600, 13) })
			})
			ui.Text(kind).Style(style.Margin(21, 0, 6, 0), style.FontSize(12), style.FontWeight(600), style.TextColor(p.muted), style.SingleLine(true))
			ui.Text(title).Style(style.Font(titleFont), style.FontSize(font), style.FontWeight(600), style.LetterSpacing(-0.6), style.LineHeight(1.2), style.MaxLines(2)).TooltipTruncated()
			ui.Column().Style(style.Margin(12, 0, 0, 0), style.Gap(8), style.FontSize(13)).Children(info)
		})
		ui.Row().Style(style.NoShrink(true), style.Wrap(true), style.Align(style.Center), style.Padding(18), style.Gap(6)).Children(actions)
	})
}

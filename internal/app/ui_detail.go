package app

import (
	"slices"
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
	switch a.route.page {
	case pageBrowse:
		if !a.route.localSongs() {
			return false
		}
		fallthrough
	case pagePlaylist, pageAlbum, pageShow, pageSimilar, pageLiked:
		// 分栏按实际可用宽度决定，不能把拖宽的侧栏也算进曲目列。
		size := ui.Current().Size().Get()
		return size.Height >= 550 && size.Width-a.sidebarWidth(size.Width)-3*pagePad-detailPanelWidth() >= 416
	}
	return false
}

// 两栏分别限宽，超宽屏多出的空间留在两侧，避免标题和时长相隔一整屏。
const detailListMax = 1240

func detailPanelWidth() float32 {
	size := ui.Current().Size().Get()
	return max(156, min(292, (size.Width-navWidth(size.Width))*.222, size.Height-410))
}

// 歌单下方的推荐和歌曲表使用同一列宽，翻页距离也不能含左侧封面。
func (a *app) listWidth() float32 {
	w := a.pageWidth()
	if a.splitDetail() {
		return min(detailListMax, w-pagePad-detailPanelWidth())
	}
	return w
}

// 只在跨过分栏边界时重建列表，搜索框和虚拟行仍由右栏管理。
func (a *app) detailPage(panel func(), content func(bool)) {
	ui.DynamicOn(a.splitDetail, func(split bool) {
		row := ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch), style.Justify(style.Center))
		if split {
			// 左栏简介先自行滚动，留白和简介边界上剩余的纵向滚动交给曲目列表。
			row.OnScroll(func(ev ui.ScrollEvent) bool {
				if ev.Mods != 0 || ev.DY == 0 || abs32(ev.DX) > abs32(ev.DY) {
					return false
				}
				scroll := a.pageScroll
				if d := a.resourceComments; d != nil && a.resourceCommentsOpen.Peek() {
					scroll = d.comments.scroll
				}
				y := min(scroll.MaxY(), max(0, scroll.Y()+ev.DY))
				if y == scroll.Y() {
					return false
				}
				scroll.ScrollTo(0, y)
				return true
			})
		}
		row.Children(func() {
			if split {
				panel()
			}
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MaxWidth(detailListMax+2*pagePad)).Children(func() {
				if !split {
					content(false)
					return
				}
				// 评论独立跟踪滚动；切回曲目时列表重新绑定原来的 pageScroll 和查找条件。
				ui.Show(a.resourceCommentsOpen.Get, func() {
					top, bottom := a.insets()
					ui.Shortcut(0, ui.KeyEscape, func() { a.resourceCommentsOpen.Set(false) })
					a.resourceCommentPanel(ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(top+pageGap, pagePad, bottom+pageGap)), true)
				}, func() { content(true) })
			})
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

// 只给封面附近染色，文字和操作始终使用当前明暗主题。
func (a *app) coverShadow(url string) style.Attr {
	p := a.pal
	return style.Shadow(func() style.BoxShadow {
		shade := p.cardShade
		if a.settings.CoverBackdrop && url != "" {
			if art := a.art.watch(sized(url, 600), false); art != nil && !art.failed {
				shade = art.tint.Alpha(.24)
			}
		}
		return style.BoxShadow{Y: 8, Blur: 24, Spread: -5, Color: shade}
	})
}

// 歌单左栏：宽窗下整栏是一张封面色实体面板，封面内缩，标题、作者、时长、简介和操作都在卡片里。
// 尺寸随栏宽走：宽栏接近 20 内边距和 32 圆角，窄栏收小，小窗仍留得住一行简介和操作。
func (a *app) playlistPanel(url, kind, title string, info, actions func()) {
	p := a.pal
	top, bottom := a.insets()
	size := ui.Current().Size()
	width := detailPanelWidth
	height := func() float32 { return size.Get().Height - top - bottom - 2*pageGap }
	pad := func() float32 { return min(20, max(10, width()*.065)) }
	cover := func() float32 { return min(width()-2*pad(), max(96, height()-264-2*pad())) }
	// 栏越宽标题越大，封面上限 208 时字号落在 22–30 之间。
	font := func() float32 { return min(30, max(22, width()*.11+6)) }
	// 实体底色：深色把封面色兑进深底，浅色用封面浅色面；没有封面、加载失败或关掉氛围时退到中性面。
	fill := func() style.Color {
		light, dark := lightPalette.subtle, darkPalette.subtle
		if a.settings.CoverBackdrop && url != "" {
			if art := a.art.watch(sized(url, 600), false); art != nil && !art.failed {
				light, dark = style.RGB(255, 255, 255).Mix(art.tint, .18), darkPalette.bg.Mix(art.tint, .34)
			}
		}
		return style.LightDark(light, dark)
	}
	ui.Column().Style(style.Width(width), style.MaxHeight(height), style.AlignSelf(style.Start), style.NoShrink(true),
		style.Margin(top+pageGap, 0, bottom+pageGap, pagePad), style.TextColor(p.text),
		style.Padding(func() style.Edges { return style.Pad(pad()) }),
		style.Radius(func() float32 { return min(32, max(14, width()*.11)) }),
		style.BorderWidth(0.5), style.BorderColor(p.hairline), style.Overflow(style.Clip),
		style.Background(fill)).Children(func() {
		// 简介可以滚动，播放和其他操作独立留在封面下方。
		ui.ScrollView().Style(style.Shrink(1), style.MinHeight(0)).Children(func() {
			artBox := ui.Box().Style(style.Width(cover), style.AspectRatio(1), style.Radius(10), a.coverShadow(url), style.Overflow(style.Clip))
			a.flyHeader(artBox, url, 10)
			if pl := a.playlists[a.route.id]; pl != nil {
				a.playlistHint(artBox, a.library, pl)
				artBox.ContextMenu(func(m *ui.Menu) { a.playlistMenu(m, pl) })
			}
			artBox.Children(func() {
				art := ui.Box().Style(style.Grow(1))
				if !ui.Current().Preferences().ReduceMotion {
					art.Style(style.Hover(style.Scale(1.025)), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
				}
				art.Children(func() { a.coverFillWith(url, 600, 10, iconNote) })
			})
			ui.Text(kind).Style(a.collectionKindStyle(), style.Margin(14, 0, 5, 0)).TooltipTruncated()
			ui.Text(title).Style(collectionTitleStyleDyn(font), style.FontWeight(900), style.LineHeight(1.2), style.MaxLines(2)).TooltipTruncated()
			ui.Column().Style(style.MarginTop(8), style.Gap(4), style.FontSize(13)).Children(info)
		})
		collectionPanelActionRow(actions)
	})
}
func (a *app) detailPanel(url, kind, title string, info, actions func()) {
	// 歌单左栏有自己的排版和取色，其余页面沿用下面的通用面板。
	if a.route.page == pagePlaylist {
		a.playlistPanel(url, kind, title, info, actions)
		return
	}
	p := a.pal
	top, bottom := a.insets()
	size := ui.Current().Size()
	height := func() float32 { return size.Get().Height - top - bottom - 2*pageGap }
	font := func() float32 { return min(30, detailPanelWidth()*.08+8) }
	radius, icon := float32(12), iconNote
	switch a.route.page {
	case pageArtist:
		radius, icon = 999, iconUser
	case pageShow:
		icon = iconPodcast
	}
	// 简介可以滚动，播放和其他操作独立留在封面下方。
	ui.Column().Style(style.Width(detailPanelWidth), style.MaxHeight(height), style.AlignSelf(style.Start), style.NoShrink(true),
		style.Margin(top+pageGap, 0, bottom+pageGap, pagePad), style.TextColor(p.text)).Children(func() {
		ui.ScrollView().Style(style.Shrink(1), style.MinHeight(0)).Children(func() {
			cover := func() float32 { return min(detailPanelWidth(), max(96, height()-240)) }
			artBox := ui.Box().Style(style.Width(cover), style.AspectRatio(1), style.Radius(radius), a.coverShadow(url), style.Overflow(style.Clip))
			if a.route.page == pageAlbum {
				a.flyHeader(artBox, url, radius)
			}
			artBox.Children(func() {
				if a.route.page == pageLiked {
					a.likedCover()
					return
				}
				art := ui.Box().Style(style.Grow(1))
				if !ui.Current().Preferences().ReduceMotion {
					art.Style(style.Hover(style.Scale(1.025)), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
				}
				art.Children(func() { a.coverFillWith(url, 600, radius, icon) })
			})
			ui.Text(kind).Style(style.Margin(16, 0, 5, 0), style.FontSize(12), style.FontWeight(600), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
			pageTitle(title).Style(style.FontSize(font), style.LineHeight(1.22), style.MaxLines(2)).TooltipTruncated()
			ui.Column().Style(style.MarginTop(8), style.Gap(5), style.FontSize(13)).Children(info)
		})
		ui.Row().Style(style.NoShrink(true), style.Wrap(true), style.Justify(style.SpaceBetween), style.Align(style.Center), style.MarginTop(16), style.GapY(6)).Children(actions)
	})
}

// 四张不同的收藏封面可以拼图，缺少素材时用心形占位。
func (a *app) likedCover() {
	var urls []string
	for _, tr := range a.likedList {
		if url := tr.Album.ImageURL; url != "" && !slices.Contains(urls, url) {
			urls = append(urls, url)
			if len(urls) == 4 {
				break
			}
		}
	}
	if len(urls) < 4 {
		a.coverFillWith("", 0, 12, iconHeartFill)
		return
	}
	ui.Box().Style(style.Columns(style.Repeat(2, style.Fr(1))), style.Gap(3), style.Width(style.Fill)).Children(func() {
		for i, url := range urls {
			ui.Box().Key(i).Style(style.AspectRatio(1)).Children(func() { a.coverFill(url, 240, 7) })
		}
	})
}

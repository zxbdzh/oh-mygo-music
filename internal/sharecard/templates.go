package sharecard

import (
	"image"
	"image/color"

	"golang.org/x/image/vector"
)

func hasMetadataHeader(template string) bool {
	switch template {
	case "story", "swiss", "receipt", "cyber":
		return true
	}
	return false
}

func (p *cardPainter) footerText(card Card, layout cardLayout, top int, paint bool) int {
	if hasMetadataHeader(card.Template) {
		return top
	}
	titleSize, artistSize := footerSizes(card)
	if card.Template == "magazine" {
		layout.translationSize = artistSize + 4
		return p.personalText(card, layout, top, false, paint)
	}
	serif := card.Font == FontSerif
	if paint {
		artistTop := p.textWithFont(card.Title, titleSize, true, serif, layout.left, top, layout.width, layout.ink, false) + 8
		return p.text(card.Artist, artistSize, false, layout.left, artistTop, layout.width, layout.muted, false)
	}
	return top + p.textHeightWithFont(card.Title, titleSize, true, serif, layout.width) + 8 + p.textHeight(card.Artist, artistSize, false, layout.width)
}

func templateTheme(theme cardTheme, template, variant string) cardTheme {
	if template == "cyber" {
		theme.paper, theme.dark = colorNRGBA(18, 13, 33), colorNRGBA(11, 10, 23)
		theme.accent, theme.ink, theme.muted = colorNRGBA(108, 248, 225), colorNRGBA(251, 241, 255), colorNRGBA(193, 182, 216)
	}
	if theme.palette != PaletteFollowCover {
		return theme
	}
	switch template {
	case "swiss":
		theme.paper, theme.accent = colorNRGBA(240, 240, 212), colorNRGBA(224, 66, 35)
	case "magazine":
		theme.paper = blend(colorNRGBA(251, 249, 246), theme.paper, 0.3)
		theme.accent = blend(theme.accent, colorNRGBA(75, 53, 160), 0.74)
	case "receipt", "book":
		theme.paper, theme.accent = colorNRGBA(248, 240, 220), colorNRGBA(161, 61, 44)
	case "ink":
		theme.paper, theme.accent = colorNRGBA(246, 244, 233), colorNRGBA(141, 60, 46)
	case "bamboo":
		theme.paper, theme.accent = colorNRGBA(234, 214, 172), colorNRGBA(137, 85, 37)
	case "dunhuang":
		theme.paper, theme.accent = colorNRGBA(247, 220, 184), colorNRGBA(160, 63, 44)
	case "chat":
		switch variant {
		case "mint":
			theme.paper, theme.accent = colorNRGBA(235, 246, 230), colorNRGBA(52, 167, 105)
		case "night":
			theme.paper, theme.accent = colorNRGBA(20, 31, 48), colorNRGBA(93, 151, 232)
			theme.ink, theme.muted = colorNRGBA(242, 246, 255), colorNRGBA(188, 207, 226)
		case "pop":
			theme.paper, theme.accent = colorNRGBA(255, 237, 246), colorNRGBA(226, 94, 155)
		case "mono":
			theme.paper, theme.accent = colorNRGBA(245, 245, 245), colorNRGBA(100, 100, 100)
		default:
			theme.paper, theme.accent = colorNRGBA(235, 239, 248), colorNRGBA(80, 134, 222)
		}
	}
	return theme
}

func templateTypography(template string, layout cardLayout, theme cardTheme) cardLayout {
	switch template {
	case "swiss":
		layout.left, layout.width, layout.size = 119, 962, 68
		layout.tight = true
	case "magazine":
		layout.left, layout.width, layout.size, layout.translationSize = 64, 1072, 56, 31
		layout.bold = false
		layout.emphasis = blend(theme.ink, theme.accent, 0.55)
	case "cd":
		layout.left, layout.width, layout.size = 409, 700, 49
		layout.middle = true
	case "receipt":
		layout.left, layout.width, layout.size = 260, 680, 47
		layout.bold = false
	case "journal":
		layout.left, layout.width, layout.size = 164, 892, 51
		layout.marker = alpha(theme.accent, 100)
	case "walkman":
		layout.left, layout.width, layout.size, layout.translationSize = 184, 832, 48, 25
		layout.floor, layout.floorTranslation = 24, 14
		layout.middle = true
	case "tiles":
		layout.left, layout.width, layout.size = 109, 982, 60
		layout.tight = true
	case "retro", "chat":
		layout.left, layout.width, layout.size, layout.translationSize = 140, 920, 45, 25
		layout.bold = false
	case "cyber":
		layout.left, layout.width, layout.size = 111, 978, 61
		layout.emphasis = theme.accent
	case "ink":
		layout.left, layout.width, layout.size = 132, 936, 57
		layout.bold, layout.middle = false, true
	case "book":
		layout.left, layout.width, layout.size, layout.translationSize = 134, 932, 53, 26
		layout.bold = false
		layout.emphasis = blend(theme.ink, theme.accent, 0.6)
	case "bamboo":
		layout.left, layout.width, layout.size = 155, 890, 51
		layout.bold, layout.middle = false, true
	case "dunhuang":
		layout.left, layout.width, layout.size = 167, 866, 54
		layout.middle = true
	}
	return layout
}

func (p *cardPainter) polygon(ink color.NRGBA, points ...image.Point) {
	bounds := image.Rectangle{Min: points[0], Max: points[0].Add(image.Pt(1, 1))}
	for _, point := range points[1:] {
		bounds = bounds.Union(image.Rectangle{Min: point, Max: point.Add(image.Pt(1, 1))})
	}
	// 山脊的顶点可以落在画布右、下边界；光栅器不会替目标像素缓冲裁边。
	bounds = bounds.Intersect(p.image.Bounds())
	if bounds.Empty() {
		return
	}
	raster := vector.NewRasterizer(bounds.Dx(), bounds.Dy())
	origin := points[0].Sub(bounds.Min)
	raster.MoveTo(float32(origin.X), float32(origin.Y))
	for _, point := range points[1:] {
		point = point.Sub(bounds.Min)
		raster.LineTo(float32(point.X), float32(point.Y))
	}
	raster.ClosePath()
	raster.Draw(p.image, bounds, image.NewUniform(ink), image.Point{})
}

func (p *cardPainter) frame(rect image.Rectangle, weight int, ink color.NRGBA) {
	p.overlay(image.Rect(rect.Min.X, rect.Min.Y, rect.Max.X, rect.Min.Y+weight), ink)
	p.overlay(image.Rect(rect.Min.X, rect.Max.Y-weight, rect.Max.X, rect.Max.Y), ink)
	p.overlay(image.Rect(rect.Min.X, rect.Min.Y+weight, rect.Min.X+weight, rect.Max.Y-weight), ink)
	p.overlay(image.Rect(rect.Max.X-weight, rect.Min.Y+weight, rect.Max.X, rect.Max.Y-weight), ink)
}

func (p *cardPainter) disc(x, y, radius int, ink color.NRGBA) {
	p.rounded(image.Rect(x-radius, y-radius, x+radius, y+radius), radius, ink)
}

// 先量版头；试排成功后才画封面、边框和纸纹。标题不截断，空间不足由试排返回 ErrCapacity。
func (p *cardPainter) heading(card Card, layout cardLayout, left, top, width, size, artistSize int, paint bool) int {
	if paint {
		y := p.textWithFont(card.Title, size, true, layout.serif, left, top, width, layout.ink, false)
		return p.text(card.Artist, artistSize, false, left, y+7, width, layout.muted, false)
	}
	return top + p.textHeightWithFont(card.Title, size, true, layout.serif, width) + 7 + p.textHeight(card.Artist, artistSize, false, width)
}

func (p *cardPainter) composeTemplate(card Card, layout cardLayout, theme cardTheme, textHeight int) cardLayout {
	room := layout.bottom - textHeight
	title, artist := footerSizes(card)
	p.fill(p.image.Bounds(), theme.paper)
	switch card.Template {
	case "swiss":
		layout.top = p.heading(card, layout, 119, 142, 752, title*2, artist, false) + 40
		if !layout.fits(textHeight) {
			break
		}
		grid := image.Rect(88, 64, 1112, layout.bottom+30)
		p.frame(grid, 5, theme.ink)
		p.text("SOUND / TYPE STUDIES", 24, true, 119, 89, 690, theme.muted, false)
		p.disc(981, 170, 63, theme.accent)
		p.heading(card, layout, 119, 142, 752, title*2, artist, true)
		p.fill(image.Rect(88, layout.top-18, 1112, layout.top-13), theme.ink)
		p.artwork(card.Cover, image.Rect(100, layout.bottom+59, 226, layout.bottom+185), 0)
		p.text("33⅓ / 01", 24, true, 735, 89, 258, theme.muted, false)
	case "magazine":
		const x, right, artTop = 64, 1136, 138
		headerHeight := p.heading(card, layout, x, 0, right-x, title*2, artist+7, false)
		coverHeight := min(525, max(148, room-artTop-headerHeight-87))
		if card.Square {
			coverHeight = min(375, coverHeight)
		}
		cover := image.Rect(x, artTop, right, artTop+coverHeight)
		headerTop := cover.Max.Y + 24
		layout.top = headerTop + headerHeight + 48
		if !layout.fits(textHeight) {
			break
		}
		p.text("Oh MyGo Music", 39, true, x, 36, 552, theme.ink, false)
		p.textRight("LYRIC JOURNAL      /      01", 25, false, right, 47, 480, theme.ink)
		p.fill(image.Rect(x, 105, right, 109), theme.ink)
		p.artwork(card.Cover, cover, 0)
		p.heading(card, layout, x, headerTop, right-x, title*2, artist+7, true)
		p.overlay(image.Rect(x, layout.top-22, right, layout.top-20), alpha(theme.ink, 75))
	case "cd":
		layout.top = 155
		if layout.fits(textHeight) {
			p.cdCase(card.Cover, layout.bottom+34, theme)
		}
	case "receipt":
		layout.top = p.heading(card, layout, 254, 229, 692, title, artist, false) + 30
		if layout.fits(textHeight) {
			p.receipt(card.Cover, layout.bottom, theme)
			p.heading(card, layout, 254, 229, 692, title, artist, true)
		}
	case "journal":
		side := min(330, max(122, room-152))
		layout.top = 115 + side + 27
		if layout.fits(textHeight) {
			p.journal(card.Cover, side, layout.bottom+37, theme)
		}
	case "walkman":
		layout.top = 148
		// 内容长时拨轮缩小，但始终为它留出独立区域，不能压住屏幕里的译文。
		wheel := min(250, max(128, room-layout.top-48))
		layout.bottom -= wheel + 40
		if layout.fits(textHeight) {
			p.walkman(card.Cover, layout.bottom+18, wheel, theme)
		}
	case "tiles":
		artHeight := min(365, max(142, room-153))
		layout.top = artHeight + 145
		if layout.fits(textHeight) {
			p.tiles(card.Cover, artHeight, layout.bottom+26, theme)
		}
	case "retro", "chat":
		layout.top = 207
		if layout.fits(textHeight) {
			p.chatWindow(card.Cover, layout, theme, card.Template == "retro")
		}
	case "cyber":
		layout.top = p.heading(card, layout, 111, 188, 975, title*2, artist, false) + 48
		if layout.fits(textHeight) {
			p.cyber(card.Cover, layout.top, theme)
			p.heading(card, layout, 111, 188, 975, title*2, artist, true)
		}
	case "ink":
		layout.top = 144
		layout.bottom -= min(180, max(52, room-188))
		if layout.fits(textHeight) {
			p.inkWash(card.Cover, layout.bottom+23, theme)
		}
	case "book":
		// 竖排的行高依赖纸框可用高度，进入构图前已按同一边界量过一次。
		layout = bookLayout(layout, layout.bottom+68)
		if layout.fits(textHeight) {
			p.bookPaper(layout, theme)
		}
	case "bamboo":
		layout.top = 185
		if layout.fits(textHeight) {
			p.bambooSlips(layout.bottom, theme)
		}
	case "dunhuang":
		layout.top = 218
		if layout.fits(textHeight) {
			p.dunhuang(layout.bottom, theme)
		}
	}
	return layout
}

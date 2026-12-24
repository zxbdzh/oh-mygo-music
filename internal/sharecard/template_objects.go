package sharecard

import (
	"image"
	"image/color"
)

func (p *cardPainter) cdCase(cover image.Image, bottom int, theme cardTheme) {
	box := image.Rect(56, 61, 1144, bottom)
	p.rounded(box, 20, blend(theme.paper, theme.ink, 0.12))
	p.rounded(box.Inset(12), 12, theme.paper)
	p.artwork(cover, image.Rect(134, 85, 374, bottom-25), 0)
	spine := blend(theme.ink, theme.accent, 0.44)
	if theme.palette == PaletteFollowCover {
		spine = colorNRGBA(172, 46, 31)
	}
	p.fill(image.Rect(76, 85, 134, bottom-25), spine)
	for i, glyph := range []rune("COMPACT") {
		p.text(string(glyph), 23, true, 77, 126+i*34, 56, contrastInk(spine), true)
	}
	p.text("DISC  /  01", 26, true, 409, 104, 642, theme.muted, false)
	p.overlay(image.Rect(392, 85, 395, bottom-25), alpha(theme.ink, 60))
	for _, y := range []int{112, bottom - 74} {
		p.rounded(image.Rect(1103, y, 1123, y+43), 5, blend(theme.paper, theme.ink, 0.3))
	}
}

func (p *cardPainter) receipt(cover image.Image, bottom int, theme cardTheme) {
	const left, right = 196, 1004
	base := blend(theme.paper, theme.ink, 0.16)
	p.fill(p.image.Bounds(), base)
	end := p.image.Bounds().Max.Y - 22
	paper := image.Rect(left, 55, right, end-15)
	p.shadow(paper, 0, 14)
	p.fill(paper, theme.paper)
	for x := left; x < right; x += 24 {
		mid, next := min(right, x+12), min(right, x+24)
		p.polygon(theme.paper, image.Pt(x, end-16), image.Pt(mid, end), image.Pt(next, end-16))
		p.polygon(theme.paper, image.Pt(x, 56), image.Pt(mid, 40), image.Pt(next, 56))
	}
	p.artwork(cover, image.Rect(562, 68, 638, 144), 0)
	p.text("OH MYGO RECORDS", 33, true, left, 155, right-left, theme.ink, true)
	for _, y := range []int{216, bottom + 12} {
		for x := left + 53; x < right-53; x += 18 {
			p.fill(image.Rect(x, y, x+9, y+2), theme.muted)
		}
	}
	p.text("TOTAL", 23, true, left+56, bottom+25, 170, theme.muted, false)
	p.textRight("PRICELESS", 23, true, right-56, bottom+25, 220, theme.muted)
}

func (p *cardPainter) journal(cover image.Image, side, bottom int, theme cardTheme) {
	p.fill(p.image.Bounds(), blend(theme.paper, theme.accent, 0.18))
	page := image.Rect(76, 47, 1144, bottom)
	p.shadow(page, 17, 15)
	p.rounded(page, 17, theme.paper)
	for y := 82; y < bottom-22; y += 43 {
		for x := 146; x < 1110; x += 43 {
			p.fill(image.Rect(x, y, x+2, y+2), blend(theme.paper, theme.ink, 0.19))
		}
	}
	for y := 109; y < bottom-48; y += 81 {
		p.disc(105, y+4, 12, blend(theme.paper, theme.ink, 0.35))
		p.rounded(image.Rect(56, y-3, 110, y+10), 7, theme.muted)
	}
	photo := image.Rect(173, 108, 173+side, 108+side)
	p.shadow(photo.Inset(-12), 2, 12)
	p.fill(photo.Inset(-12), blend(theme.paper, theme.ink, 0.09))
	p.artwork(cover, photo, 0)
	p.polygon(blend(theme.accent, theme.paper, 0.4), image.Pt(179, 92), image.Pt(286, 74), image.Pt(291, 108), image.Pt(183, 125))
	p.text("LISTENING NOTES", 34, true, photo.Max.X+61, 121, 540, theme.ink, false)
	p.overlay(image.Rect(photo.Max.X+61, 183, 1030, 186), alpha(theme.muted, 120))
}

func (p *cardPainter) stickerNote(sheet image.Rectangle, theme cardTheme) {
	outer := blend(theme.paper, theme.accent, 0.42)
	paper := blend(theme.paper, theme.accent, 0.15)
	if theme.palette == PaletteFollowCover {
		outer = blend(outer, colorNRGBA(190, 162, 207), 0.6)
		paper = colorNRGBA(255, 242, 207)
	}
	p.fill(p.image.Bounds(), outer)
	p.shadow(sheet, 43, 25)
	p.rounded(sheet, 43, paper)
	p.polygon(blend(paper, theme.accent, 0.54), image.Pt(sheet.Max.X-86, sheet.Max.Y), image.Pt(sheet.Max.X, sheet.Max.Y-86), image.Pt(sheet.Max.X-86, sheet.Max.Y-86))
	// 贴纸只放在纸面角落，不占用正文的安全区域。
	for _, center := range []image.Point{sheet.Min.Add(image.Pt(85, 66)), sheet.Max.Sub(image.Pt(121, 53))} {
		p.disc(center.X, center.Y, 37, blend(paper, theme.accent, 0.58))
		p.polygon(theme.ink, center.Add(image.Pt(0, -22)), center.Add(image.Pt(7, -7)), center.Add(image.Pt(22, 0)), center.Add(image.Pt(7, 7)), center.Add(image.Pt(0, 22)), center.Add(image.Pt(-7, 7)), center.Add(image.Pt(-22, 0)), center.Add(image.Pt(-7, -7)))
	}
}

func (p *cardPainter) walkman(cover image.Image, wheelTop, wheel int, theme cardTheme) {
	body := image.Rect(95, 45, 1105, wheelTop+wheel+39)
	p.shadow(body, 61, 25)
	p.rounded(body, 61, blend(theme.paper, theme.ink, 0.22))
	p.rounded(body.Inset(8), 54, blend(theme.paper, theme.ink, 0.09))
	screen := image.Rect(145, 75, 1055, wheelTop-7)
	p.rounded(screen, 22, theme.ink)
	p.rounded(screen.Inset(7), 15, theme.paper)
	p.artwork(cover, image.Rect(168, 89, 213, 134), 4)
	p.text("NOW PLAYING", 24, true, 279, 93, 642, theme.ink, true)
	p.overlay(image.Rect(171, 138, 1029, 140), alpha(theme.ink, 95))
	radius := wheel / 2
	center := image.Pt(600, wheelTop+radius)
	p.disc(center.X, center.Y, radius, theme.paper)
	p.disc(center.X, center.Y, radius*43/100, blend(theme.paper, theme.ink, 0.26))
	p.text("MENU", max(14, wheel/11), true, 555, wheelTop+wheel/8, 90, theme.muted, true)
	for _, point := range []image.Point{center.Add(image.Pt(-radius*2/3, 0)), center.Add(image.Pt(radius*2/3, 0)), center.Add(image.Pt(0, radius*2/3))} {
		h := max(5, wheel/26)
		p.polygon(theme.muted, point.Add(image.Pt(-h, -h)), point.Add(image.Pt(h, 0)), point.Add(image.Pt(-h, h)))
	}
}

func (p *cardPainter) tiles(cover image.Image, artHeight, bottom int, theme cardTheme) {
	blue, lime := theme.accent, blend(theme.accent, theme.paper, 0.42)
	if theme.palette == PaletteFollowCover {
		blue, lime = colorNRGBA(23, 120, 194), colorNRGBA(115, 149, 49)
	}
	p.fill(image.Rect(70, 66, 1130, bottom), blend(theme.paper, theme.ink, 0.09))
	p.artwork(cover, image.Rect(88, 85, 645, 85+artHeight), 0)
	y := 85 + artHeight/2
	p.fill(image.Rect(658, 85, 1112, y-6), blue)
	p.fill(image.Rect(658, y+6, 881, 85+artHeight), lime)
	p.fill(image.Rect(893, y+6, 1112, 85+artHeight), blend(blue, theme.ink, 0.26))
	p.text("MUSIC", 40, true, 685, 99, 375, contrastInk(blue), false)
	p.polygon(contrastInk(lime), image.Pt(742, y+22), image.Pt(742, y+57), image.Pt(772, y+40))
	for i, size := range []int{14, 29, 21, 39, 26} {
		p.fill(image.Rect(965+13*i, y+60-size, 973+13*i, y+60), contrastInk(blend(blue, theme.ink, 0.26)))
	}
	p.fill(image.Rect(88, 102+artHeight, 1112, bottom-15), theme.paper)
}

func contrastInk(surface color.NRGBA) color.NRGBA {
	if 299*int(surface.R)+587*int(surface.G)+114*int(surface.B) < 142000 {
		return colorNRGBA(250, 250, 246)
	}
	return colorNRGBA(26, 30, 32)
}

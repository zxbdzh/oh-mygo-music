package sharecard

import (
	"image"
	"image/color"
	"math"
)

type bubbleStyle struct {
	primary, secondary color.NRGBA
	radius, pattern    int
}

func templateBubbles(template, variant string, theme cardTheme) bubbleStyle {
	bubble := bubbleStyle{
		primary:   blend(theme.paper, theme.accent, 0.18),
		secondary: blend(theme.paper, theme.accent, 0.42),
		radius:    31,
	}
	switch template {
	case "chat":
		switch variant {
		case "mint":
			bubble.radius, bubble.pattern = 15, 1
		case "night":
			bubble.radius, bubble.pattern = 23, 2
			bubble.primary, bubble.secondary = blend(theme.paper, theme.accent, 0.14), blend(theme.paper, theme.accent, 0.26)
		case "pop":
			bubble.radius, bubble.pattern = 42, 3
		case "mono":
			bubble.radius, bubble.pattern = 2, 4
			bubble.secondary = blend(theme.paper, theme.ink, 0.15)
		}
	case "retro":
		bubble.radius, bubble.pattern = 4, 4
		if variant == "pixel" {
			bubble.radius, bubble.pattern = 0, 1
		}
	default:
		return bubbleStyle{}
	}
	return bubble
}

func (style bubbleStyle) right(index int) bool {
	switch style.pattern {
	case 1:
		return index%2 == 0
	case 2:
		return index%3 == 2
	case 3:
		return index%3 != 1
	case 4:
		return false
	default:
		return index%2 == 1
	}
}

func (p *cardPainter) lyricBubble(rect image.Rectangle, style bubbleStyle, right, highlight bool) {
	ink := style.primary
	if right || highlight {
		ink = style.secondary
	}
	x, direction := rect.Min.X, -1
	if right {
		x, direction = rect.Max.X, 1
	}
	y := rect.Min.Y + 27
	if style.radius < 6 {
		// 复古款的尾巴按像素台阶走，保留窗口直角而不是套现代圆角。
		p.fill(rect, ink)
		for i := range 3 {
			x2 := x + direction*(18-6*i)
			p.fill(image.Rect(min(x, x2), y+i*6, max(x, x2), y+(i+1)*6), ink)
		}
		return
	}
	p.rounded(rect, style.radius, ink)
	p.polygon(ink, image.Pt(x-3*direction, y-7), image.Pt(x+20*direction, y), image.Pt(x-3*direction, y+18))
}

func (p *cardPainter) chatWindow(cover image.Image, layout cardLayout, theme cardTheme, retro bool) {
	window := image.Rect(86, 61, 1114, layout.bottom+35)
	header := image.Rect(87, 62, 1113, 169)
	var label string
	if retro {
		bar := blend(theme.paper, theme.accent, 0.44)
		label = "CHAT ROOM   /   ONLINE"
		p.shadow(window, 2, 15)
		p.fill(window, blend(theme.paper, theme.accent, 0.06))
		p.gradient(header, bar, blend(bar, theme.paper, 0.34))
		if layout.variant == "pixel" {
			label = "MESSAGE LOG   /   01"
			p.fill(header, bar)
			for y := header.Min.Y + 2; y < header.Max.Y; y += 6 {
				p.overlay(image.Rect(header.Min.X, y, header.Max.X, y+1), alpha(theme.ink, 30))
			}
		}
		p.frame(window, 4, theme.muted)
		for i := range 3 {
			x := 953 + 42*i
			p.fill(image.Rect(x, 102, x+32, 130), theme.paper)
			p.frame(image.Rect(x, 102, x+32, 130), 2, theme.muted)
			p.fill(image.Rect(x+9, 119-i*5, x+23, 121-i*5), theme.ink)
		}
	} else {
		label = "NOW LISTENING"
		p.rounded(window, 46, blend(theme.paper, theme.accent, 0.08))
		p.overlay(image.Rect(87, 169, 1113, 171), alpha(theme.muted, 68))
		for i := range 3 {
			p.disc(1010+22*i, 117, 4, theme.muted)
		}
	}
	p.artwork(cover, image.Rect(125, 86, 185, 146), layout.bubble.radius)
	p.text(label, 26, true, 210, 99, 655, theme.ink, false)
}

func (p *cardPainter) cyber(cover image.Image, headerBottom int, theme cardTheme) {
	bounds := p.image.Bounds()
	magenta := colorNRGBA(216, 87, 236)
	p.artwork(cover, bounds, 0)
	p.overlay(bounds, alpha(theme.dark, 229))
	for y := 70; y < bounds.Max.Y-34; y += 10 {
		p.overlay(image.Rect(36, y, 1164, y+1), alpha(theme.accent, 16))
	}
	for i := range 5 {
		p.frame(image.Rect(41+i, 41+i, 1159-i, bounds.Max.Y-41-i), 1, alpha(theme.accent, uint8(31+i*18)))
	}
	p.fill(image.Rect(42, 43, 382, 49), theme.accent)
	p.fill(image.Rect(836, bounds.Max.Y-49, 1156, bounds.Max.Y-43), magenta)
	p.text("SIGNAL / MUSIC ARCHIVE", 27, true, 111, 108, 875, theme.accent, false)
	p.fill(image.Rect(111, headerBottom-26, 1089, headerBottom-24), alpha(magenta, 191))
	for i := range 12 {
		x := 80 + 16*i
		p.fill(image.Rect(x, bounds.Max.Y-33, x+8, bounds.Max.Y-26), alpha(theme.accent, uint8(85+12*i)))
	}
}

func (p *cardPainter) inkWash(cover image.Image, hillsTop int, theme cardTheme) {
	p.ambient(cover, theme.paper, false)
	seal := blend(theme.accent, theme.ink, 0.14)
	p.disc(987, 146, 40, seal)
	p.overlay(image.Rect(100, 108, 103, hillsTop-55), alpha(theme.ink, 75))
	bottom := p.image.Bounds().Max.Y
	// 远近几层墨色山脊只占下方；页脚的颜色不受山脊遮罩影响。
	for layer := range 3 {
		points := []image.Point{image.Pt(0, bottom), image.Pt(0, hillsTop+34+layer*38)}
		for x := 0; x <= CardWidth; x += 15 {
			wave := math.Sin(float64(x)/153+float64(layer)*1.7)*39 + math.Sin(float64(x)/69+float64(layer))*15
			points = append(points, image.Pt(x, hillsTop+53+layer*47+int(wave)))
		}
		points = append(points, image.Pt(CardWidth, bottom))
		p.polygon(blend(theme.paper, theme.muted, 0.13+float64(layer)*0.07), points...)
	}
}

func (p *cardPainter) bambooSlips(bottom int, theme cardTheme) {
	p.fill(p.image.Bounds(), blend(theme.paper, theme.ink, 0.14))
	for i := range 15 {
		x := 70 + 71*i
		rect := image.Rect(x, 71+(i*7)%17, x+66, bottom+57-(i*5)%19)
		tone := blend(theme.paper, theme.accent, float64(i%4)*0.04)
		p.rounded(rect, 15, tone)
		p.overlay(image.Rect(x+8, rect.Min.Y+17, x+10, rect.Max.Y-15), alpha(theme.muted, 55))
	}
	for _, y := range []int{119, bottom + 20} {
		p.rounded(image.Rect(57, y, 1143, y+9), 4, blend(theme.muted, theme.dark, 0.21))
		for x := 100; x < 1140; x += 71 {
			p.overlay(image.Rect(x, y-7, x+6, y+17), alpha(theme.ink, 96))
		}
	}
	p.fill(image.Rect(950, 140, 1015, 164), theme.accent)
}

func (p *cardPainter) dunhuang(bottom int, theme cardTheme) {
	paper := blend(theme.paper, theme.accent, 0.07)
	brick, jade := theme.accent, blend(theme.accent, theme.ink, 0.45)
	if theme.palette == PaletteFollowCover {
		jade = colorNRGBA(61, 111, 99)
	}
	panel := image.Rect(64, 55, 1136, bottom+42)
	p.fill(panel, paper)
	p.frame(panel, 16, brick)
	p.frame(panel.Inset(21), 2, jade)
	for _, y := range []int{91, bottom + 22} {
		for x := 109; x < 1100; x += 43 {
			p.polygon(alpha(jade, 135), image.Pt(x-12, y), image.Pt(x, y-9), image.Pt(x+12, y), image.Pt(x, y+9))
		}
	}
	// 莲瓣和矿物色边饰集中在上端，让正文在长句试排时仍用整栏。
	center := image.Pt(600, 160)
	for i := range 8 {
		a := float64(i) * math.Pi / 4
		x, y := int(39*math.Cos(a)), int(39*math.Sin(a))
		p.disc(center.X+x, center.Y+y, 16, brick)
	}
	p.disc(center.X, center.Y, 19, jade)
}

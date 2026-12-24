package sharecard

import (
	"image"
	"image/color"
	"image/draw"
	"strings"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"

	"mygo-music/internal/i18n"
)

func bookLayout(layout cardLayout, footer int) cardLayout {
	layout.top, layout.bottom = 133, footer-67
	return layout
}

func (p *cardPainter) bookPaper(layout cardLayout, theme cardTheme) {
	page := image.Rect(72, 52, 1128, layout.bottom+30)
	p.rounded(page, 5, blend(theme.paper, theme.accent, 0.06))
	p.frame(page, 4, theme.muted)
	p.frame(page.Inset(13), 2, alpha(theme.muted, 120))
	for x := page.Min.X + 38; x < page.Max.X-20; x += 78 {
		p.overlay(image.Rect(x, page.Min.Y+22, x+1, page.Max.Y-22), alpha(theme.muted, 40))
	}
	p.overlay(image.Rect(page.Min.X+22, 106, page.Max.X-22, 108), alpha(theme.muted, 130))
	label := i18n.T("Ex Libris")
	width := max(65, font.MeasureString(p.face(17, true, false), label).Ceil()+16)
	stamp := image.Rect(1054-width, 71, 1054, 97)
	p.frame(stamp, 2, theme.accent)
	p.text(label, 17, true, stamp.Min.X, stamp.Min.Y+2, stamp.Dx(), theme.accent, true)
}

// 手动换行一定开新列；组合符和连接序列跟随前一字，不因列容量刚好用满而拆开。
func verticalColumns(text string, rows int) [][]string {
	var columns [][]string
	for _, paragraph := range strings.Split(text, "\n") {
		var cells []string
		join := false
		for _, r := range paragraph {
			if len(cells) > 0 && (join || r == '\u200d' || unicode.Is(unicode.M, r)) {
				cells[len(cells)-1] += string(r)
			} else {
				if len(cells) == rows {
					columns = append(columns, cells)
					cells = nil
				}
				cells = append(cells, string(r))
			}
			join = r == '\u200d'
		}
		columns = append(columns, cells)
	}
	return columns
}

// 西文译文按常规行宽换行后顺时针排在原句左侧；旋转字形而不是逐字拆英文单词。
func (p *cardPainter) rotatedText(text string, face font.Face, left, top, width int, ink color.NRGBA) {
	bounds, _ := font.BoundString(face, text)
	inkBounds := image.Rect(bounds.Min.X.Floor(), bounds.Min.Y.Floor(), bounds.Max.X.Ceil(), bounds.Max.Y.Ceil())
	if inkBounds.Empty() {
		return
	}
	glyphs := image.NewRGBA(image.Rect(0, 0, inkBounds.Dx(), inkBounds.Dy()))
	drawer := font.Drawer{Dst: glyphs, Src: image.NewUniform(ink), Face: face, Dot: fixed.P(-inkBounds.Min.X, -inkBounds.Min.Y)}
	drawer.DrawString(text)
	rotated := image.NewRGBA(image.Rect(0, 0, inkBounds.Dy(), inkBounds.Dx()))
	for y := range glyphs.Bounds().Dy() {
		for x := range glyphs.Bounds().Dx() {
			rotated.SetRGBA(glyphs.Bounds().Dy()-y-1, x, glyphs.RGBAAt(x, y))
		}
	}
	at := image.Pt(left+(width-rotated.Bounds().Dx())/2, top+max(0, inkBounds.Min.X))
	draw.Draw(p.image, rotated.Bounds().Add(at), rotated, image.Point{}, draw.Over)
}

// 按右到左逐列测量和绘制。列数不够时返回超出边界的高度，让共用逻辑缩字而非丢列。
func (p *cardPainter) bookText(card Card, lines []Line, layout cardLayout, paint bool) int {
	personalHeight := p.personalText(card, layout, 0, len(lines) > 0, false)
	available := layout.bottom - layout.top - personalHeight
	x, height := layout.left+layout.width, 0
	overflow := layout.bottom - layout.top + 1
	highlight := false
	for _, line := range lines {
		highlight = highlight || line.Highlight
	}
	for _, line := range lines {
		size, ink := layout.size, layout.ink
		switch {
		case line.Text == "…":
			size, ink = 30, layout.muted
		case line.Highlight:
			size, ink = size*6/5, layout.emphasis
		case highlight:
			size, ink = size*4/5, blend(ink, layout.muted, 0.7)
		}
		face := p.face(size, false, true)
		step := max(size+8, face.Metrics().Height.Ceil())
		rows := available / step
		if rows < 1 {
			return overflow
		}
		for _, column := range verticalColumns(line.Text, rows) {
			width := step
			for _, cell := range column {
				width = max(width, font.MeasureString(face, cell).Ceil()+8)
			}
			x -= width
			if x < layout.left {
				return overflow
			}
			if paint {
				for row, cell := range column {
					p.drawLines([]string{cell}, face, step, x, layout.top+row*step, width, ink, true, color.NRGBA{})
				}
			}
			height = max(height, len(column)*step)
		}
		if line.Translation != "" {
			face := p.face(layout.translationSize, false, false)
			width := face.Metrics().Height.Ceil() + 8
			for _, row := range wrap(line.Translation, face, available-12) {
				bounds, _ := font.BoundString(face, row)
				reach := bounds.Max.X.Ceil() - min(bounds.Min.X.Floor(), 0)
				x -= width
				if x < layout.left || reach > available {
					return overflow
				}
				if paint {
					p.rotatedText(row, face, x, layout.top, width, layout.muted)
				}
				height = max(height, reach)
			}
		}
		x -= 22
	}
	if paint {
		p.personalText(card, layout, layout.top+height, len(lines) > 0, true)
	}
	return height + personalHeight
}

package sharecard

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	imageDraw "golang.org/x/image/draw"
)

type cardTheme struct {
	paper, dark, accent, ink, muted color.NRGBA
	palette                         CardPalette
}

func blend(first, second color.NRGBA, amount float64) color.NRGBA {
	return color.NRGBA{
		R: uint8(float64(first.R)*(1-amount) + float64(second.R)*amount),
		G: uint8(float64(first.G)*(1-amount) + float64(second.G)*amount),
		B: uint8(float64(first.B)*(1-amount) + float64(second.B)*amount), A: 255,
	}
}

func alpha(shade color.NRGBA, opacity uint8) color.NRGBA {
	shade.A = opacity
	return shade
}

func colorsFromCover(source image.Image) cardTheme {
	base := color.NRGBA{66, 100, 106, 255}
	if source != nil && !source.Bounds().Empty() {
		var red, green, blue, weight float64
		bounds := source.Bounds()
		for row := range 16 {
			for column := range 16 {
				pixel := color.NRGBAModel.Convert(source.At(bounds.Min.X+(2*column+1)*bounds.Dx()/32, bounds.Min.Y+(2*row+1)*bounds.Dy()/32)).(color.NRGBA)
				// 有颜色的像素权重更高，白色边框不会把整张卡片的氛围冲成灰白。
				saturation := float64(max(pixel.R, pixel.G, pixel.B)-min(pixel.R, pixel.G, pixel.B)) / 255
				current := (0.3 + saturation) * float64(pixel.A) / 255
				red += float64(pixel.R) * current
				green += float64(pixel.G) * current
				blue += float64(pixel.B) * current
				weight += current
			}
		}
		if weight > 0 {
			base = color.NRGBA{uint8(red / weight), uint8(green / weight), uint8(blue / weight), 255}
		}
	}
	return cardTheme{
		paper:  blend(base, color.NRGBA{250, 251, 248, 255}, 0.91),
		dark:   blend(base, color.NRGBA{10, 16, 22, 255}, 0.86),
		accent: blend(base, color.NRGBA{205, 221, 203, 255}, 0.42),
		ink:    color.NRGBA{31, 40, 42, 255}, muted: color.NRGBA{103, 116, 115, 255},
	}
}

func (painter *cardPainter) overlay(rect image.Rectangle, shade color.NRGBA) {
	draw.Draw(painter.image, rect, image.NewUniform(shade), image.Point{}, draw.Over)
}

func roundedMask(width, height, radius int) *image.Alpha {
	mask := image.NewAlpha(image.Rect(0, 0, width, height))
	radius = min(radius, width/2, height/2)
	for row := range height {
		for column := range width {
			distanceX := math.Max(float64(radius)-float64(column)-0.5, float64(column)+0.5-float64(width-radius))
			distanceY := math.Max(float64(radius)-float64(row)-0.5, float64(row)+0.5-float64(height-radius))
			coverage := 1.0
			if distanceX > 0 && distanceY > 0 {
				coverage = math.Max(0, math.Min(1, float64(radius)+0.5-math.Hypot(distanceX, distanceY)))
			}
			mask.Pix[row*mask.Stride+column] = uint8(coverage * 255)
		}
	}
	return mask
}

func (painter *cardPainter) rounded(rect image.Rectangle, radius int, shade color.NRGBA) {
	if rect.Empty() {
		return
	}
	mask := roundedMask(rect.Dx(), rect.Dy(), radius)
	draw.DrawMask(painter.image, rect, image.NewUniform(shade), image.Point{}, mask, image.Point{}, draw.Over)
}

func (painter *cardPainter) shadow(rect image.Rectangle, radius, spread int) {
	for layer := 8; layer > 0; layer-- {
		distance := spread * layer / 8
		painter.rounded(rect.Inset(-distance).Add(image.Pt(0, spread/3)), radius+distance, color.NRGBA{10, 22, 25, 4})
	}
}

func (painter *cardPainter) artwork(source image.Image, rect image.Rectangle, radius int) {
	if rect.Empty() {
		return
	}
	canvas := &cardPainter{image: image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))}
	if source == nil || source.Bounds().Empty() {
		canvas.placeholder()
	} else {
		canvas.cover(source, canvas.image.Bounds())
	}
	if radius == 0 {
		draw.Draw(painter.image, rect, canvas.image, image.Point{}, draw.Over)
		return
	}
	mask := roundedMask(rect.Dx(), rect.Dy(), radius)
	draw.DrawMask(painter.image, rect, canvas.image, image.Point{}, mask, image.Point{}, draw.Over)
}

func (painter *cardPainter) placeholder() {
	bounds := painter.image.Bounds()
	for row := range bounds.Dy() {
		shade := blend(color.NRGBA{56, 83, 97, 255}, color.NRGBA{130, 154, 140, 255}, float64(row)/float64(bounds.Dy()))
		painter.fill(image.Rect(0, row, bounds.Dx(), row+1), shade)
	}
	side := min(bounds.Dx(), bounds.Dy()) / 3
	center := image.Pt(bounds.Dx()/2, bounds.Dy()/2)
	for _, radius := range []int{side, side * 4 / 5, side * 3 / 5} {
		painter.rounded(image.Rect(center.X-radius, center.Y-radius, center.X+radius, center.Y+radius), radius, color.NRGBA{227, 237, 226, 22})
	}
	painter.rounded(image.Rect(center.X-side/6, center.Y-side/6, center.X+side/6, center.Y+side/6), side/6, color.NRGBA{232, 241, 228, 175})
}

func (painter *cardPainter) ambient(source image.Image, shade color.NRGBA, dark bool) {
	painter.fill(painter.image.Bounds(), shade)
	if source == nil || source.Bounds().Empty() {
		return
	}
	// 在小画幅上模糊再放大，保留封面的环境色而不复制可辨识的背景细节。
	thumb := &cardPainter{image: image.NewRGBA(image.Rect(0, 0, 30, 40))}
	thumb.cover(source, thumb.image.Bounds())
	for range 2 {
		blurred := image.NewRGBA(thumb.image.Bounds())
		for row := range 40 {
			for column := range 30 {
				var red, green, blue, count int
				for offsetY := -4; offsetY <= 4; offsetY++ {
					for offsetX := -4; offsetX <= 4; offsetX++ {
						pixel := thumb.image.RGBAAt(max(0, min(29, column+offsetX)), max(0, min(39, row+offsetY)))
						red, green, blue, count = red+int(pixel.R), green+int(pixel.G), blue+int(pixel.B), count+1
					}
				}
				blurred.SetRGBA(column, row, color.RGBA{uint8(red / count), uint8(green / count), uint8(blue / count), 255})
			}
		}
		thumb.image = blurred
	}
	imageDraw.BiLinear.Scale(painter.image, painter.image.Bounds(), thumb.image, thumb.image.Bounds(), draw.Src, nil)
	opacity := uint8(234)
	if dark {
		opacity = 228
	}
	painter.overlay(painter.image.Bounds(), alpha(shade, opacity))
}

func (painter *cardPainter) cinematicShade(rect image.Rectangle, shade color.NRGBA, radius int) {
	if rect.Empty() {
		return
	}
	gradient := image.NewNRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	for row := range rect.Dy() {
		progress := float64(row) / float64(rect.Dy())
		opacity := 0.06 + 0.9*math.Pow(progress, 2.5)
		draw.Draw(gradient, image.Rect(0, row, rect.Dx(), row+1), image.NewUniform(alpha(shade, uint8(255*opacity))), image.Point{}, draw.Src)
	}
	draw.DrawMask(painter.image, rect, gradient, image.Point{}, roundedMask(rect.Dx(), rect.Dy(), radius), image.Point{}, draw.Over)
}

func (painter *cardPainter) sleeveLight(rect image.Rectangle) {
	for column := rect.Min.X; column < rect.Max.X; column++ {
		position := float64(column-rect.Min.X) / float64(rect.Dx())
		opacity := 7 + 17*math.Exp(-math.Pow((position-0.06)*45, 2))
		painter.overlay(image.Rect(column, rect.Min.Y+2, column+1, rect.Max.Y-2), color.NRGBA{255, 255, 255, uint8(opacity)})
	}
}

func (painter *cardPainter) subtitleShade(rect image.Rectangle, textTop int) {
	for row := rect.Min.Y; row < rect.Max.Y; row++ {
		fade := math.Min(1, float64(row-rect.Min.Y)/float64(max(1, textTop-rect.Min.Y)))
		fade = fade * fade * (3 - 2*fade)
		painter.overlay(image.Rect(rect.Min.X, row, rect.Max.X, row+1), color.NRGBA{5, 11, 15, uint8(150 * fade)})
	}
}

func (painter *cardPainter) record(source image.Image, centerX, centerY, radius int) {
	bounds := image.Rect(centerX-radius, centerY-radius, centerX+radius, centerY+radius)
	painter.shadow(bounds, radius, 18)
	record := image.NewRGBA(image.Rect(0, 0, radius*2, radius*2))
	for row := range radius * 2 {
		for column := range radius * 2 {
			deltaX, deltaY := float64(column-radius), float64(row-radius)
			distance := math.Hypot(deltaX, deltaY)
			if distance > float64(radius) {
				continue
			}
			reflection := math.Pow(math.Abs((deltaX*0.65+deltaY*0.76)/math.Max(1, distance)), 18)
			groove := 2.0 * math.Sin(distance*2.8)
			shade := uint8(max(5.0, 12+reflection*30+groove))
			record.SetRGBA(column, row, color.RGBA{shade, shade + 2, shade + 3, 255})
		}
	}
	draw.Draw(painter.image, bounds, record, image.Point{}, draw.Over)
	label := radius / 3
	painter.artwork(source, image.Rect(centerX-label, centerY-label, centerX+label, centerY+label), label)
	painter.rounded(image.Rect(centerX-8, centerY-8, centerX+8, centerY+8), 8, color.NRGBA{12, 19, 20, 255})
}

// 波纹和胶带都印在不透明底色上，逐点混色避免每个像素都创建一次绘图对象。
func (painter *cardPainter) dab(x, y int, ink color.NRGBA, opacity float64) {
	base := color.NRGBA(painter.image.RGBAAt(x, y))
	painter.image.SetRGBA(x, y, color.RGBA(blend(base, ink, opacity)))
}

func (painter *cardPainter) poster(source image.Image, cover image.Rectangle, theme cardTheme, waveLeft int) {
	paper := theme.paper
	if theme.palette == PaletteFollowCover {
		paper = theme.dark
	}
	painter.fill(painter.image.Bounds(), paper)
	painter.artwork(source, cover, 0)
	if cover.Min.X-waveLeft < cover.Dx() {
		return
	}

	// 从封面左右两半各取一种鲜明的印色，避免把互补色平均成灰色。
	samples := image.NewRGBA(image.Rect(0, 0, 16, 12))
	imageDraw.BiLinear.Scale(samples, samples.Bounds(), painter.image, cover, draw.Src, nil)
	inks := [2]color.NRGBA{theme.accent, theme.accent}
	var scores [2]int
	for x := range 16 {
		for y := range 12 {
			c := samples.RGBAAt(x, y)
			saturation := int(max(c.R, c.G, c.B) - min(c.R, c.G, c.B))
			if saturation > scores[x/8] {
				scores[x/8], inks[x/8] = saturation, colorNRGBA(c.R, c.G, c.B)
			}
		}
	}
	contrast := colorNRGBA(255, 255, 255)
	if theme.palette == PaletteLight || theme.palette == PaletteMonochrome {
		contrast = theme.ink
	}
	// 错开相位的细线在封面边缘汇合，笔画随封面一起收窄。
	const strands = 19
	h := float64(cover.Dy())
	radius := max(1.0, h/150)
	for i := range strands {
		t := float64(i) / (strands - 1)
		ink := blend(blend(inks[0], inks[1], t), contrast, 0.32)
		for x := waveLeft; x < cover.Min.X; x++ {
			u := float64(x-waveLeft) / float64(cover.Min.X-waveLeft)
			wave := math.Sin(2 * math.Pi * (u*1.14 + t*0.46 - 0.34))
			center := float64(cover.Min.Y) + h*(0.5+(0.06+0.18*u)*(t-0.5)+0.38*wave*math.Sin(math.Pi*u))
			for y := int(center - radius); y <= int(center+radius); y++ {
				coverage := min(1.0, radius+0.5-math.Abs(float64(y)+0.5-center))
				painter.dab(x, y, ink, coverage)
			}
		}
	}
}

func (painter *cardPainter) note(sheet image.Rectangle, theme cardTheme, lyricHeight int) {
	back := blend(theme.paper, theme.accent, 0.35)
	paper := blend(theme.paper, colorNRGBA(255, 253, 245), 0.75)
	ink := blend(theme.accent, theme.ink, 0.38)
	if theme.palette == PaletteDark {
		back, paper = theme.dark, blend(theme.paper, theme.accent, 0.2)
	} else if theme.palette == PaletteMonochrome {
		back, paper = theme.paper, theme.paper
	}
	painter.fill(painter.image.Bounds(), back)
	painter.shadow(sheet.Add(image.Pt(3, 2)), 2, 16)
	painter.fill(sheet, paper)

	// 浅方格一直延伸到纸边，歌词变长时纸纹不会突然消失。
	rule := alpha(ink, 31)
	for x := sheet.Min.X + 32; x < sheet.Max.X; x += 48 {
		painter.overlay(image.Rect(x, sheet.Min.Y, x+1, sheet.Max.Y), rule)
	}
	for y := sheet.Min.Y + 24; y < sheet.Max.Y; y += 48 {
		painter.overlay(image.Rect(sheet.Min.X, y, sheet.Max.X, y+1), rule)
	}
	// 胶带略斜，短边保留撕口；固定纹理，避免重新预览时跳动。
	for i := range 60 {
		left, right := 452+(i*7%11), 748-(i*5%9)
		for x := left; x < right; x++ {
			y := sheet.Min.Y - 24 + i - (x-600)/14
			painter.dab(x, y, theme.accent, 0.68+float64(x%12)/100)
		}
	}
	// 两个引号跟随正文，而不是钉在相隔很远的纸角。
	gap := (sheet.Dy() - lyricHeight) / 2
	inset := max(0, gap-154)
	painter.textWithFont("“", 160, false, true, sheet.Min.X-4, sheet.Min.Y+inset-4, 180, ink, false)
	painter.textWithFont("”", 160, false, true, sheet.Max.X-154, sheet.Max.Y-inset-132, 180, ink, false)
}

// 荧光笔只划过原句的下沿，笔触长度按实际字宽，而不是按纸宽。
func (painter *cardPainter) underline(left, baseline, width, size int, ink color.NRGBA) {
	for x := -size / 10; x < width+size/10; x++ {
		t := float64(x) / float64(width)
		y := baseline + int(float64(size)*(0.05-0.07*t+0.02*math.Sin(t*2*math.Pi)))
		painter.overlay(image.Rect(left+x, y-size/4, left+x+1, y), ink)
	}
}

func (painter *cardPainter) storyShade(shade color.NRGBA, headerBottom, lyricTop int) {
	bounds := painter.image.Bounds()
	for y := range bounds.Dy() {
		// 两端平滑过渡，中间尽量保留原色；字铺满时也不叠两层遮罩。
		distance := min(y-headerBottom, lyricTop-y)
		fade := min(1.0, max(0.0, float64(distance)/float64(bounds.Dy()/5)))
		opacity := 196 - 166*fade*fade*(3-2*fade)
		painter.overlay(image.Rect(0, y, bounds.Dx(), y+1), alpha(shade, uint8(opacity)))
	}
}

func (painter *cardPainter) cassette(rect image.Rectangle, source image.Image, theme cardTheme) {
	if rect.Empty() {
		return
	}
	width, height := rect.Dx(), rect.Dy()
	at := func(fractionX, fractionY float64) image.Point {
		return image.Pt(rect.Min.X+int(float64(width)*fractionX), rect.Min.Y+int(float64(height)*fractionY))
	}
	painter.shadow(rect, width/28, 24)
	ivory := colorNRGBA(242, 236, 219)
	shell := blend(theme.dark, theme.accent, 0.12)
	painter.rounded(rect, width/28, blend(shell, ivory, 0.25))
	painter.rounded(rect.Inset(3), width/28, shell)

	label := image.Rectangle{Min: at(0.06, 0.075), Max: at(0.94, 0.665)}
	painter.rounded(label, width/60, blend(ivory, theme.accent, 0.16))
	side := label.Dy() * 35 / 100
	thumb := image.Rectangle{Min: image.Pt(label.Min.X+label.Dx()/28, label.Min.Y+label.Dy()/10)}
	thumb.Max = thumb.Min.Add(image.Pt(side, side))
	painter.artwork(source, thumb, max(4, side/10))
	for _, y := range []float64{0.15, 0.23} {
		top := at(0, y).Y
		painter.overlay(image.Rect(thumb.Max.X+width/40, top, at(0.8, 0).X, top+2), alpha(theme.dark, 120))
	}
	painter.text("A", width/16, true, at(0.82, 0).X, at(0, 0.10).Y, width/10, theme.dark, true)
	for i, shade := range []color.NRGBA{theme.accent, blend(theme.accent, theme.dark, 0.4), theme.dark} {
		top := at(0, 0.43).Y + i*(height/18)
		painter.overlay(image.Rect(label.Min.X, top, label.Max.X, top+height/18), shade)
	}
	window := image.Rectangle{Min: at(0.235, 0.29), Max: at(0.765, 0.565)}
	painter.rounded(window.Inset(-width/100), window.Dy()/2+width/100, ivory)
	painter.rounded(window, window.Dy()/2, colorNRGBA(14, 16, 17))
	painter.rounded(image.Rectangle{Min: at(0.42, 0.36), Max: at(0.58, 0.49)}, 8, blend(shell, theme.accent, 0.45))
	for i := range 9 {
		tick := at(0.44+0.015*float64(i), 0.36)
		length := height / 42
		if i%4 == 0 {
			length *= 2
		}
		painter.overlay(image.Rect(tick.X-1, tick.Y, tick.X+1, tick.Y+length), alpha(ivory, 190))
	}
	// 两盘磁带余量不同，轴心的六个齿和观察窗按相同的比例缩放。
	for i, fraction := range []float64{0.33, 0.67} {
		center := at(fraction, 0.4275)
		disc := func(point image.Point, r int, shade color.NRGBA) {
			painter.rounded(image.Rect(point.X-r, point.Y-r, point.X+r, point.Y+r), r, shade)
		}
		disc(center, width/(12+i*3), colorNRGBA(74, 46, 34))
		r := width / 20
		disc(center, r, ivory)
		disc(center, r*3/4, theme.dark)
		for tooth := range 6 {
			angle := float64(tooth) * math.Pi / 3
			x, y := math.Cos(angle)*float64(r)*0.73, math.Sin(angle)*float64(r)*0.73
			disc(center.Add(image.Pt(int(x), int(y))), r/5, ivory)
		}
	}
	// 磁头开口的斜边向底边展开，明暗交替的细纹模拟磨砂塑料。
	foot := image.Rectangle{Min: at(0.13, 0.72), Max: at(0.87, 0.98)}
	for y := range foot.Dy() {
		inset := (foot.Dy() - y) / 3
		top := foot.Min.Y + y
		painter.overlay(image.Rect(foot.Min.X+inset, top, foot.Max.X-inset, top+1), alpha(ivory, 26+uint8(y%4)*4))
	}
	screw := max(4, width/110)
	for _, fraction := range []float64{0.2, 0.8} {
		center := at(fraction, 0.825)
		painter.rounded(image.Rect(center.X-screw, center.Y-screw, center.X+screw, center.Y+screw), screw, alpha(ivory, 150))
	}
	hole := max(3, width/170)
	for _, fraction := range []float64{0.42, 0.5, 0.58} {
		center := at(fraction, 0.84)
		painter.rounded(image.Rect(center.X-hole, center.Y-hole, center.X+hole, center.Y+hole), hole, blend(shell, color.NRGBA{0, 0, 0, 255}, 0.4))
	}
	for _, point := range []image.Point{at(0.04, 0.05), at(0.96, 0.05), at(0.04, 0.95), at(0.96, 0.95)} {
		painter.rounded(image.Rect(point.X-5, point.Y-5, point.X+5, point.Y+5), 5, alpha(ivory, 170))
	}
}

func (painter *cardPainter) grain(amount float64) {
	for row := range painter.image.Bounds().Dy() {
		for column := range painter.image.Bounds().Dx() {
			// 固定坐标噪声让纸面有细微质感，预览和每次导出仍能保持一致。
			seed := uint32(column)*374761393 + uint32(row)*668265263
			seed = (seed ^ (seed >> 13)) * 1274126177
			delta := (float64(seed&255)/127.5 - 1) * amount
			offset := row*painter.image.Stride + column*4
			for channel := range 3 {
				painter.image.Pix[offset+channel] = uint8(max(0, min(255, float64(painter.image.Pix[offset+channel])+delta)))
			}
		}
	}
}

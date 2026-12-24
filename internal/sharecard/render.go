package sharecard

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode"

	imageDraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"mygo-music/resources"
	"rsc.io/qr"
)

var ErrCapacity = errors.New("sharecard: content does not fit")

// QRPlacement 是拖动后的二维码位置：X、Y 为二维码块（含四格静区）左上角
// 占卡片宽高的比例。Set 为 false 时使用模板的默认落点。
type QRPlacement struct {
	X, Y float32
	Set  bool
}

// Card 是一次导出的内容快照，独立于播放状态和任何窗口。
type Card struct {
	Title, Artist, URL string
	// Template 使用本地入口 ID：空字符串是极简，非默认变体用冒号拼接。
	Template        string
	Square          bool
	Cover           image.Image
	Lines           []Line
	Message, Byline string
	QR              QRPlacement
	Palette         CardPalette
	Font            CardFont
	Alignment       CardAlignment
	TextSize        CardTextSize
}

const (
	// CardWidth 是最终 PNG 的宽度；高度见 cardHeight。
	CardWidth = 1200
	// QRMargin 是二维码块（含静区）与画幅边缘之间保留的最小距离。
	QRMargin = 16
	// 图标、间距和完整名称一起避让二维码和曲目信息。
	brandSize    = 40
	brandTextGap = 10
	brandWidth   = brandSize + brandTextGap + 142
	brandGap     = 20
	// footerTextGap 是页脚文字与二维码、角标之间保留的距离。
	footerTextGap = 44
)

func (card Card) cardHeight() int {
	if card.Square {
		return 1200
	}
	return 1600
}

// qrCode 编码链接并算出二维码块边长（含四格静区），没有可用链接时返回 nil。
func (card Card) qrCode() (*qr.Code, int, error) {
	link := PageURL(card.URL)
	if link == "" {
		return nil, 0, nil
	}
	code, err := qr.Encode(link, qr.M)
	if err != nil {
		return nil, 0, err
	}
	code.Scale = max(2, 192/(code.Size+8))
	return code, (code.Size + 8) * code.Scale, nil
}

// qrBox 把二维码块放进画幅：自定义位置按比例换算并夹在安全边距内，
// 未调整时沿用各模板原来的右下角。
func (card Card) qrBox(size int) image.Rectangle {
	height := card.cardHeight()
	if card.QR.Set {
		left := int(math.Round(float64(card.QR.X) * CardWidth))
		top := int(math.Round(float64(card.QR.Y) * float64(height)))
		// 预览和导出共用这里，拖到边缘时整体回收，静区不会被裁切。
		snap := func(value, limit int) int {
			switch {
			case value < QRMargin+32:
				return QRMargin
			case value > limit-QRMargin-32:
				return limit - QRMargin
			}
			return value
		}
		left, top = snap(left, CardWidth-size), snap(top, height-size)
		return image.Rect(left, top, left+size, top+size)
	}
	right := CardWidth - 88
	switch card.Template {
	case "ticket", "polaroid", "note", "story":
		right = CardWidth - 112
	case "poster":
		return image.Rect(88, height-64-size, 88+size, height-64)
	case "cassette":
		right = CardWidth - 96
	case "receipt":
		right = 962
	}
	return image.Rect(right-size, height-64-size, right, height-64)
}

// 按最终行高避开整段正文（含译文、寄语和落款），让二维码旁的角标也留在安全带内。
func (card Card) avoidText(box image.Rectangle, layout cardLayout, top, height int) QRPlacement {
	const gap = 20
	start := QRMargin
	if hasMetadataHeader(card.Template) || card.Template == "magazine" {
		start = layout.top // 保留版头的歌名、艺人及刊头，不只避开歌词。
	}
	if box.Min.Y >= start && (height == 0 || box.Max.Y+gap <= top || box.Min.Y >= top+height+gap) {
		return card.QR
	}
	// 优先选最近的一侧。下方的页脚会按二维码位置重新为曲名让位。
	above := top - gap - box.Dy()
	below := card.cardHeight() - 64 - box.Dy()
	y := below
	if above >= start && box.Min.Y-above < below-box.Min.Y {
		y = max(start, min(above, box.Min.Y))
	}
	return QRPlacement{Set: true, X: card.QR.X, Y: float32(y) / float32(card.cardHeight())}
}

// PageURL 只接受来源给出的网页地址；播放地址或文件路径不能用作缺省替代。
func PageURL(raw string) string {
	raw = strings.TrimSpace(raw)
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Scheme != "https" && parsed.Scheme != "http" || strings.ContainsFunc(raw, unicode.IsControl) {
		return ""
	}
	return raw
}

var cardFonts = sync.OnceValue(func() [2]*opentype.Font {
	var fonts [2]*opentype.Font
	for index := range fonts {
		var paths []string
		switch runtime.GOOS {
		case "windows":
			root := os.Getenv("WINDIR")
			if root == "" {
				root = `C:\Windows`
			}
			name := "msyh.ttc"
			if index == 1 {
				name = "msyhbd.ttc"
			}
			paths = []string{filepath.Join(root, "Fonts", name), filepath.Join(root, "Fonts", "YuGothM.ttc")}
		case "darwin":
			paths = []string{"/System/Library/Fonts/PingFang.ttc", "/System/Library/Fonts/Supplemental/Arial Unicode.ttf"}
		default:
			paths = []string{"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc", "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"}
		}
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			collection, err := opentype.ParseCollection(data)
			if err != nil {
				continue
			}
			fonts[index], err = collection.Font(0)
			if err == nil {
				break
			}
		}
		if fonts[index] == nil {
			data := goregular.TTF
			if index == 1 {
				data = gobold.TTF
			}
			fonts[index], _ = opentype.Parse(data)
		}
	}
	return fonts
})

var titleFont = sync.OnceValue(func() *opentype.Font {
	font, err := opentype.Parse(resources.TitleFont)
	if err != nil {
		return nil
	}
	return font
})

// 歌词和回顾卡只读同一份小字形，预览重绘时不重复解码。
var cardLogo = sync.OnceValues(func() (image.Image, error) {
	return png.Decode(bytes.NewReader(resources.SmallIcon))
})

type faceKey struct {
	size        int
	bold, serif bool
}
type cardPainter struct {
	image *image.RGBA
	logo  image.Image
	faces map[faceKey]font.Face
}

func newCardPainter(width, height int) (*cardPainter, error) {
	logo, err := cardLogo()
	if err != nil {
		return nil, err
	}
	return &cardPainter{image: image.NewRGBA(image.Rect(0, 0, width, height)), logo: logo, faces: make(map[faceKey]font.Face)}, nil
}

func (painter *cardPainter) face(size int, bold, serif bool) font.Face {
	key := faceKey{size: size, bold: bold, serif: serif}
	if face := painter.faces[key]; face != nil {
		return face
	}
	fontData := cardFonts()
	selected := fontData[0]
	if serif && titleFont() != nil {
		selected = titleFont()
	} else if bold {
		selected = fontData[1]
	}
	face, _ := opentype.NewFace(selected, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingFull})
	painter.faces[key] = face
	return face
}

func (painter *cardPainter) close() {
	for _, face := range painter.faces {
		face.Close()
	}
}

func (painter *cardPainter) fill(rect image.Rectangle, shade color.Color) {
	draw.Draw(painter.image, rect, image.NewUniform(shade), image.Point{}, draw.Src)
}

func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

func wrap(text string, face font.Face, width int) []string {
	var result []string
	for _, paragraph := range strings.Split(text, "\n") {
		runes := []rune(paragraph)
		if len(runes) == 0 {
			result = append(result, "")
			continue
		}
		for len(runes) > 0 {
			end, space, previous := 0, 0, 0
			for end < len(runes) {
				if font.MeasureString(face, string(runes[:end+1])).Ceil() > width && end > 0 {
					break
				}
				end++
				if unicode.IsSpace(runes[end-1]) {
					previous, space = space, end
				}
			}
			if end < len(runes) && space > 0 {
				end = space
				// 避免最后一个短词单独成行；挪动后两行都要放得下。
				if previous > 0 && len(runes)-end < previous && len(runes)-end <= end/2 && font.MeasureString(face, string(runes[previous:])).Ceil() <= width {
					end = previous
				}
			} else if end >= 6 && end < len(runes) && len(runes)-end <= 2 {
				// 中文、日文没有词间空格。最后一行只剩一两个字时，按字均分。
				cut := (len(runes) + 1) / 2
				if isCJK(runes[cut-1]) && isCJK(runes[cut]) && font.MeasureString(face, string(runes[cut:])).Ceil() <= width {
					end = cut
				}
			}
			result = append(result, strings.TrimRightFunc(string(runes[:end]), unicode.IsSpace))
			runes = runes[end:]
		}
	}
	return result
}

// 两行中日文大字尽量等长，用户换行、英文单词和标点位置保持原样。
func balanceLyricPair(text string, rows []string, face font.Face, width int) {
	runes := []rune(text)
	for _, r := range runes {
		if !isCJK(r) {
			return
		}
	}
	mid := (len(runes) + 1) / 2
	first, second := string(runes[:mid]), string(runes[mid:])
	if font.MeasureString(face, first).Ceil() <= width && font.MeasureString(face, second).Ceil() <= width {
		rows[0], rows[1] = first, second
	}
}

func (painter *cardPainter) text(text string, size int, bold bool, left, top, width int, shade color.Color, center bool) int {
	return painter.textWithFont(text, size, bold, false, left, top, width, shade, center)
}

func (painter *cardPainter) textWithFont(text string, size int, bold, serif bool, left, top, width int, shade color.Color, center bool) int {
	face := painter.face(size, bold, serif)
	lineHeight := max(size*3/2, face.Metrics().Height.Ceil())
	return painter.drawLines(wrap(text, face, width), face, lineHeight, left, top, width, shade, center, color.NRGBA{})
}

func (painter *cardPainter) drawLines(lines []string, face font.Face, lineHeight, left, top, width int, shade color.Color, center bool, marker color.NRGBA) int {
	ascent := face.Metrics().Ascent.Ceil()
	for _, line := range lines {
		x := left
		if center || marker.A != 0 {
			advance := font.MeasureString(face, line).Ceil()
			if center {
				x += (width - advance) / 2
			}
			if marker.A != 0 && advance > 0 {
				painter.underline(x, top+ascent, advance, ascent, marker)
			}
		}
		drawer := font.Drawer{Dst: painter.image, Src: image.NewUniform(shade), Face: face, Dot: fixed.P(x, top+ascent)}
		drawer.DrawString(line)
		top += lineHeight
	}
	return top
}

func (painter *cardPainter) cover(source image.Image, rect image.Rectangle) {
	if source == nil {
		painter.fill(rect, color.NRGBA{195, 204, 195, 255})
		return
	}
	bounds := source.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return
	}
	width, height := bounds.Dx(), bounds.Dy()
	if width*rect.Dy() > height*rect.Dx() {
		cropped := height * rect.Dx() / rect.Dy()
		bounds.Min.X += (width - cropped) / 2
		bounds.Max.X = bounds.Min.X + cropped
	} else {
		cropped := width * rect.Dy() / rect.Dx()
		bounds.Min.Y += (height - cropped) / 2
		bounds.Max.Y = bounds.Min.Y + cropped
	}
	imageDraw.CatmullRom.Scale(painter.image, rect, source, bounds, draw.Over, nil)
}

type cardLayout struct {
	top, bottom, left, width, size, translationSize int
	// floor、floorTranslation 是缩字下限：放大字号后仍按旧下限，多句歌词不会从能导出变成容量不足。
	floor, floorTranslation     int
	center, bold, serif, shadow bool
	// 大字排版收紧同一句的折行，译文和下一句仍各自留白。
	tight    bool
	marker   color.NRGBA
	emphasis color.NRGBA
	variant  string
	bubble   bubbleStyle
	// middle 让歌词块在留白里垂直居中；否则按 1/4 偏上。
	middle     bool
	ink, muted color.NRGBA
}

func (painter *cardPainter) textHeight(text string, size int, bold bool, width int) int {
	return painter.textHeightWithFont(text, size, bold, false, width)
}

func (painter *cardPainter) textHeightWithFont(text string, size int, bold, serif bool, width int) int {
	face := painter.face(size, bold, serif)
	return len(wrap(text, face, width)) * max(size*3/2, face.Metrics().Height.Ceil())
}

func (painter *cardPainter) lyricBlock(lines []Line, layout cardLayout, top int, paint bool) int {
	hasHighlight := false
	for _, line := range lines {
		hasHighlight = hasHighlight || line.Highlight
	}
	// 背景和文字使用同一次折行；即使高亮、译文增行或需要缩字，气泡也不会吞字。
	const padX, padY, bubbleSlack = 28, 16, 88
	for index, line := range lines {
		if index > 0 {
			top += 24
		}
		size, bold := layout.size, layout.bold
		ink := layout.ink
		switch {
		case line.Text == "…":
			size, bold = 30, false
		case line.Highlight:
			size = size * 6 / 5
			if layout.emphasis.A != 0 {
				ink = layout.emphasis
			}
		case hasHighlight:
			size, bold = max(24, size*4/5), false
			ink = blend(layout.ink, layout.muted, 0.7)
		}
		left, width := layout.left, layout.width
		bubble := layout.bubble.primary.A != 0 && line.Text != "…"
		if bubble {
			width -= 2*padX + bubbleSlack
			top += padY
		}
		face := painter.face(size, bold, layout.serif)
		rows := wrap(line.Text, face, width)
		step := size * 3 / 2
		if layout.tight {
			step = size * 6 / 5
		}
		step = max(step, face.Metrics().Height.Ceil())
		var translationRows []string
		translationStep := 0
		var translationFace font.Face
		if line.Translation != "" {
			// 小字保持黑体；主句改为宋体并不改变译文的宽度或字体。
			translationFace = painter.face(layout.translationSize, false, false)
			translationRows = wrap(line.Translation, translationFace, width)
			translationStep = max(layout.translationSize*3/2, translationFace.Metrics().Height.Ceil())
		}
		if paint && bubble {
			advance := 0
			for _, row := range rows {
				advance = max(advance, font.MeasureString(face, row).Ceil())
			}
			for _, row := range translationRows {
				advance = max(advance, font.MeasureString(translationFace, row).Ceil())
			}
			width = min(width, max(180, advance+8))
			right := layout.bubble.right(index)
			left += padX
			if right {
				left = layout.left + layout.width - width - padX
			}
			bottom := top + len(rows)*step + padY
			if translationStep != 0 {
				bottom += 9 + len(translationRows)*translationStep
			}
			painter.lyricBubble(image.Rect(left-padX, top-padY, left+width+padX, bottom), layout.bubble, right, line.Highlight)
		}
		if paint {
			if layout.tight && len(rows) == 2 {
				balanceLyricPair(line.Text, rows, face, width)
			}
			var marker color.NRGBA
			if line.Highlight || len(lines) == 1 && len(rows) <= 2 && line.Text != "…" {
				marker = layout.marker
			}
			if layout.shadow {
				painter.drawLines(rows, face, step, left+1, top+3, width, color.NRGBA{0, 0, 0, 170}, layout.center, color.NRGBA{})
			}
			painter.drawLines(rows, face, step, left, top, width, ink, layout.center, marker)
		}
		top += len(rows) * step
		if translationStep != 0 {
			top += 9
			if paint {
				if layout.shadow {
					painter.drawLines(translationRows, translationFace, translationStep, left+1, top+2, width, color.NRGBA{0, 0, 0, 160}, layout.center, color.NRGBA{})
				}
				painter.drawLines(translationRows, translationFace, translationStep, left, top, width, layout.muted, layout.center, color.NRGBA{})
			}
			top += len(translationRows) * translationStep
		}
		if bubble {
			top += padY
		}
	}
	return top
}

func typography(template string, theme cardTheme) cardLayout {
	layout := cardLayout{left: 100, width: 1000, size: 54, translationSize: 27, center: true, bold: true, ink: theme.ink, muted: theme.muted}
	switch template {
	case "cinema":
		layout.size, layout.translationSize, layout.center, layout.shadow = 50, 28, true, true
		if theme.palette == PaletteFollowCover {
			layout.ink, layout.muted = color.NRGBA{255, 244, 216, 255}, color.NRGBA{222, 227, 224, 255}
		}
	case "vinyl":
		layout.size = 46
		if theme.palette == PaletteFollowCover {
			layout.ink, layout.muted = color.NRGBA{244, 245, 237, 255}, color.NRGBA{178, 193, 190, 255}
		}
	case "polaroid":
		layout.left, layout.width, layout.size, layout.translationSize = 112, 976, 44, 26
		layout.center, layout.bold = true, false
	case "ticket":
		layout.left, layout.width, layout.size, layout.translationSize = 120, 960, 46, 26
	case "poster":
		layout.left, layout.width = 88, 1024
		layout.size, layout.translationSize = 144, 48
		layout.tight = true
		// 浅底大号黑体的密集粗笔画容易被误判成二维码定位块。
		layout.bold = theme.palette != PaletteLight && theme.palette != PaletteMonochrome
		if theme.palette == PaletteFollowCover {
			layout.ink, layout.muted = colorNRGBA(252, 250, 244), colorNRGBA(211, 219, 220)
		}
		layout.floor, layout.floorTranslation = 50, 21
		layout.middle = true
	case "note":
		layout.size, layout.translationSize = 104, 42
		layout.tight = true
		layout.muted = blend(theme.muted, theme.ink, 0.24)
		layout.marker = alpha(colorNRGBA(255, 209, 70), 106)
		if theme.palette == PaletteDark || theme.palette == PaletteMonochrome {
			layout.marker = alpha(theme.ink, 36)
		}
		layout.floor, layout.floorTranslation = 38, 19
		layout.left, layout.width = 128, 944
		layout.bold = false
		layout.middle = true
	case "cassette":
		layout.size, layout.translationSize = 72, 32
		layout.floor, layout.floorTranslation = 30, 16
		layout.middle = true
	case "story":
		layout.size, layout.translationSize = 46, 27
		layout.floor, layout.floorTranslation = 26, 14
		layout.left, layout.width = 104, 992
		if theme.palette == PaletteFollowCover {
			layout.ink, layout.muted = color.NRGBA{250, 248, 236, 255}, color.NRGBA{222, 227, 224, 255}
		}
	}
	return templateTypography(template, layout, theme)
}

// 拖入页脚时，先在二维码较宽的一侧放角标，再给标题留出余下空间。
func footerBesideQR(box image.Rectangle, left, right int) (textLeft, textWidth, brandLeft int) {
	if box.Min.X-footerTextGap-left >= right-box.Max.X-footerTextGap {
		return left, box.Min.X - footerTextGap - brandWidth - brandGap - left, box.Min.X - brandWidth - brandGap
	}
	return box.Max.X + footerTextGap + brandWidth + brandGap, right - box.Max.X - footerTextGap - brandWidth - brandGap, box.Max.X + brandGap
}

// footerMetrics 计算标题区与角标位置，试排和最终绘制使用相同的留白。
func (painter *cardPainter) footerMetrics(card Card, qrSize int) (left, width, height, brandLeft int) {
	left, width = 88, 1024
	switch card.Template {
	case "ticket", "polaroid":
		left, width = 112, 976
	case "magazine":
		left, width = 64, 1072
	}
	if qrSize == 0 {
		brandLeft = left + width - brandWidth
		width -= brandWidth + footerTextGap
	} else {
		box := card.qrBox(qrSize)
		// 角标默认紧贴二维码左侧，左侧放不下才换到右侧。
		brandLeft = box.Min.X - brandWidth - brandGap
		if brandLeft < QRMargin {
			brandLeft = box.Max.X + brandGap
		}
		switch {
		case hasMetadataHeader(card.Template):
		case card.Template == "poster" && !card.QR.Set:
			// 大字报默认左下放码，右下署名，曲名放在中间。
			brandLeft = left + width - brandWidth
			left = box.Max.X + footerTextGap
			width = brandLeft - footerTextGap - left
		case !card.QR.Set:
			width = brandLeft - footerTextGap - left
		default:
			textLeft, textWidth, brand := footerBesideQR(box, left, left+width)
			// 用让位后的高度估算文字带顶边：二维码底边还在它上方时，标题区不必让位。
			if box.Max.Y > painter.image.Bounds().Dy()-64-painter.footerHeight(card, qrSize, textWidth) {
				left, width, brandLeft = textLeft, textWidth, brand
			}
		}
	}
	return left, width, painter.footerHeight(card, qrSize, width), brandLeft
}

// footerHeight 是页脚占的高度：二维码、标题和歌手三者的最大值。
func (painter *cardPainter) footerHeight(card Card, qrSize, width int) int {
	if hasMetadataHeader(card.Template) {
		return max(116, qrSize)
	}
	return max(116, qrSize, painter.footerText(card, cardLayout{left: 0, width: width}, 0, false))
}

func footerSizes(card Card) (title, artist int) {
	title, artist = 34, 24
	switch card.TextSize {
	case TextSizeSmall:
		title, artist = 29, 21
	case TextSizeLarge:
		title, artist = 39, 27
	}
	return title, artist
}

func (painter *cardPainter) footer(card Card, layout cardLayout, top, qrSize int, theme cardTheme) {
	left, width, _, brandLeft := painter.footerMetrics(card, qrSize)
	block := painter.footerText(card, cardLayout{width: width}, 0, false)
	height := painter.image.Bounds().Dy()
	y := top + max(0, (height-64-top-block)/2)
	if card.Template == "ticket" {
		for column := 88; column < 1112; column += 26 {
			painter.overlay(image.Rect(column, top-35, column+12, top-33), alpha(theme.muted, 100))
		}
		painter.rounded(image.Rect(22, top-62, 78, top-6), 28, theme.paper)
		painter.rounded(image.Rect(1122, top-62, 1178, top-6), 28, theme.paper)
	} else if card.Template == "magazine" {
		painter.fill(image.Rect(64, top-24, 1136, top-21), theme.ink)
	} else if card.Template != "cinema" && card.Template != "note" && !hasMetadataHeader(card.Template) {
		inset := left
		if card.Template == "poster" {
			inset = 88
		}
		painter.overlay(image.Rect(inset, top-30, CardWidth-inset, top-29), alpha(layout.muted, 60))
	}
	layout.left, layout.width, layout.center, layout.shadow = left, width, false, false
	painter.footerText(card, layout, y, true)
	brandTop := top + (height-64-top-brandSize)/2
	if qrSize > 0 {
		brandTop = card.qrBox(qrSize).Min.Y + (qrSize-brandSize)/2
		if brandLeft < 0 {
			// 大字报的二维码默认在左下，角标留在页脚右侧与歌手同基线；拖动后跟着二维码走。
			brandLeft = left + width + 30
			titleSize, artistSize := footerSizes(card)
			artistTop := y + painter.textHeightWithFont(card.Title, titleSize, true, card.Font == FontSerif, width) + 8
			brandTop = artistTop + painter.face(artistSize, false, false).Metrics().Ascent.Ceil() - painter.face(18, false, false).Metrics().Ascent.Ceil() - (brandSize-18)/2
		}
	}
	painter.cover(painter.logo, image.Rect(brandLeft, brandTop, brandLeft+brandSize, brandTop+brandSize))
	painter.text("Oh MyGo Music", 18, false, brandLeft+brandSize+brandTextGap, brandTop+8, brandWidth-brandSize-brandTextGap, layout.muted, false)
}

func (painter *cardPainter) composition(card Card, height, qrSize, lyricHeight int, layout cardLayout, theme cardTheme) cardLayout {
	_, _, footerHeight, brandLeft := painter.footerMetrics(card, qrSize)
	footer := height - 64 - footerHeight
	layout.bottom = footer - 68
	lightSurface := theme.palette == PaletteLight || theme.palette == PaletteMonochrome
	// 先确定各模板能容纳的高度，缩字试排时不必反复缩放原图、绘制阴影。
	switch card.Template {
	case "cinema":
		frame := image.Rect(0, 70, 1200, footer-42)
		layout.top, layout.bottom = 140, frame.Max.Y-54
		if !layout.fits(lyricHeight) {
			return layout
		}
		background := color.NRGBA{11, 15, 17, 255}
		if theme.palette != PaletteFollowCover {
			background = theme.paper
		}
		painter.fill(painter.image.Bounds(), background)
		painter.artwork(card.Cover, frame, 0)
		painter.cinematicShade(frame, theme.dark, 0)
	case "vinyl":
		side := 474
		if card.Square {
			side = 310
		}
		if lyricHeight == 0 {
			side = min(650, footer-210)
		}
		artTop := 112
		if card.Square {
			artTop = 72
		}
		artTop += max(0, (layout.bottom-artTop-side-52-lyricHeight)/3)
		artLeft := (1200 - side*17/10) / 2
		sleeve := image.Rect(artLeft, artTop, artLeft+side, artTop+side)
		layout.top = sleeve.Max.Y + 52
		if !layout.fits(lyricHeight) {
			return layout
		}
		ambient := theme.paper
		if !lightSurface {
			ambient = theme.dark
		}
		painter.ambient(card.Cover, ambient, !lightSurface)
		painter.record(card.Cover, artLeft+side*6/5, artTop+side/2, side/2)
		painter.shadow(sleeve, 4, 26)
		painter.artwork(card.Cover, sleeve, 4)
		painter.sleeveLight(sleeve)
	case "polaroid":
		photoHeight := min(790, layout.bottom-88-lyricHeight-74)
		if card.Square {
			photoHeight = min(540, photoHeight)
		}
		if lyricHeight == 0 {
			photoHeight = min(1024, layout.bottom-118)
		}
		photo := image.Rect(88, 78, 1112, 78+max(220, photoHeight))
		layout.top = photo.Max.Y + 40
		if !layout.fits(lyricHeight) {
			return layout
		}
		painter.ambient(card.Cover, theme.paper, false)
		paper := image.Rect(48, 36, 1152, height-28)
		painter.shadow(paper, 6, 20)
		paperColor := color.NRGBA{253, 253, 249, 255}
		if theme.palette != PaletteFollowCover {
			paperColor = theme.paper
		}
		painter.rounded(paper, 6, paperColor)
		painter.artwork(card.Cover, photo, 1)
		painter.overlay(image.Rect(photo.Min.X, photo.Max.Y-2, photo.Max.X, photo.Max.Y), color.NRGBA{14, 25, 22, 30})
	case "ticket":
		bannerHeight := min(570, layout.bottom-66-lyricHeight-96)
		if lyricHeight == 0 {
			bannerHeight = layout.bottom - 124
		}
		banner := image.Rect(74, 66, 1126, 66+max(224, bannerHeight))
		layout.top = banner.Max.Y + 58
		if !layout.fits(lyricHeight) {
			return layout
		}
		painter.fill(painter.image.Bounds(), theme.paper)
		paper := image.Rect(50, 42, 1150, height-30)
		painter.shadow(paper, 24, 16)
		paperColor := color.NRGBA{253, 251, 245, 255}
		if theme.palette != PaletteFollowCover {
			paperColor = theme.paper
		}
		painter.rounded(paper, 24, paperColor)
		painter.artwork(card.Cover, banner, 13)
		painter.cinematicShade(banner, theme.dark, 13)
	case "poster":
		coverSide := 290
		coverTop := 88
		gap, minSide := 90, 170
		if card.Square {
			coverSide, coverTop, gap, minSide = 244, 60, 44, 120
		}
		layout.bottom = footer - 76
		// 歌词长时先缩小封面给歌词让位，缩到下限仍放不下才提示容量不足。
		coverSide = min(coverSide, max(minSide, layout.bottom-coverTop-gap-lyricHeight))
		cover := image.Rect(CardWidth-coverSide-88, coverTop, CardWidth-88, coverTop+coverSide)
		layout.top = cover.Max.Y + gap
		if !layout.fits(lyricHeight) {
			return layout
		}
		waveLeft := 88
		if card.QR.Set && qrSize > 0 {
			// 拖到顶部时，把波纹收在二维码和角标之后，避免细线穿字。
			if box := card.qrBox(qrSize); box.Min.Y < cover.Max.Y && box.Max.Y > cover.Min.Y {
				waveLeft = max(box.Max.X, brandLeft+brandWidth) + 24
			}
		}
		painter.poster(card.Cover, cover, theme, waveLeft)
	case "note":
		sheet := image.Rect(64, 56, 1136, footer-36)
		if card.Square {
			sheet = image.Rect(64, 44, 1136, footer-32)
		}
		layout.top, layout.bottom = sheet.Min.Y+104, sheet.Max.Y-104
		if !layout.fits(lyricHeight) {
			return layout
		}
		if layout.variant == "sticker" {
			painter.stickerNote(sheet, theme)
		} else {
			painter.note(sheet, theme, lyricHeight)
		}
	case "cassette":
		if theme.palette == PaletteFollowCover {
			layout.ink, layout.muted = color.NRGBA{244, 245, 237, 255}, color.NRGBA{178, 193, 190, 255}
		}
		cassetteWidth := 1010
		cassetteTop := 110
		minHeight := 520
		if card.Square {
			cassetteWidth, cassetteTop, minHeight = 760, 64, 380
		}
		layout.bottom = footer - 70
		// 歌词长时先缩小磁带给歌词让位，缩到下限仍放不下才提示容量不足。
		cassetteHeight := min(cassetteWidth*16/25, max(minHeight, layout.bottom-cassetteTop-54-lyricHeight))
		cassetteWidth = cassetteHeight * 25 / 16
		cassette := image.Rect((1200-cassetteWidth)/2, cassetteTop, (1200+cassetteWidth)/2, cassetteTop+cassetteHeight)
		layout.top = cassette.Max.Y + 54
		if !layout.fits(lyricHeight) {
			return layout
		}
		ambient := theme.dark
		if lightSurface {
			ambient = theme.paper
		}
		painter.ambient(card.Cover, ambient, !lightSurface)
		painter.cassette(cassette, card.Cover, theme)
	case "story":
		titleSize, artistSize := 72, 30
		if card.TextSize == TextSizeSmall {
			titleSize, artistSize = 61, 26
		} else if card.TextSize == TextSizeLarge {
			titleSize, artistSize = 83, 34
		}
		headerLeft, headerWidth, headerTop := 104, 992, 96
		if card.Square {
			headerTop = 66
		}
		artistTop := headerTop + painter.textHeightWithFont(card.Title, titleSize, true, layout.serif, headerWidth) + 8
		layout.top = artistTop + painter.textHeight(card.Artist, artistSize, false, headerWidth) + 32
		layout.bottom = footer - 54
		if !layout.fits(lyricHeight) {
			return layout
		}
		painter.fill(painter.image.Bounds(), theme.paper)
		painter.artwork(card.Cover, painter.image.Bounds(), 0)
		// 上下两块文字都要有衬底，选句越多，留给封面原色的区域就越小。
		shade := theme.dark
		if lightSurface {
			shade = theme.paper
		}
		painter.storyShade(shade, layout.top, layout.bottom-lyricHeight)
		painter.textWithFont(card.Title, titleSize, true, layout.serif, headerLeft, headerTop, headerWidth, layout.ink, false)
		painter.text(card.Artist, artistSize, false, headerLeft, artistTop, headerWidth, layout.muted, false)
	case "swiss", "magazine", "cd", "receipt", "journal", "walkman", "tiles", "retro", "chat", "cyber", "ink", "book", "bamboo", "dunhuang":
		layout = painter.composeTemplate(card, layout, theme, lyricHeight)
		if !layout.fits(lyricHeight) {
			return layout
		}
	default:
		side, artTop := 624, 88
		if card.Square {
			side, artTop = 400, 70
		}
		if lyricHeight == 0 {
			side = min(730, footer-210)
		}
		side = min(side, max(280, layout.bottom-artTop-64-lyricHeight))
		artTop += max(0, (layout.bottom-artTop-side-64-lyricHeight)/3)
		art := image.Rect((1200-side)/2, artTop, (1200+side)/2, artTop+side)
		layout.top = art.Max.Y + 54
		if !layout.fits(lyricHeight) {
			return layout
		}
		painter.ambient(card.Cover, theme.paper, false)
		painter.shadow(art, 18, 24)
		painter.rounded(art.Inset(-10), 24, color.NRGBA{255, 255, 255, 200})
		painter.artwork(card.Cover, art, 16)
	}
	painter.grain(0.7)
	painter.footer(card, layout, footer, qrSize, theme)
	return layout
}

func displayLines(card Card) []Line {
	if len(card.Lines) == 0 && (card.Template == "poster" || card.Template == "note") && strings.TrimSpace(card.Title) != "" {
		return []Line{{Text: card.Title}}
	}
	return card.Lines
}

func scaledTypography(layout cardLayout, size CardTextSize) cardLayout {
	numerator, denominator := textSizeScale(size)
	if size == TextSizeMedium {
		return layout
	}
	layout.size = max(1, layout.size*numerator/denominator)
	layout.translationSize = max(1, layout.translationSize*numerator/denominator)
	return layout
}

func shrinkTypography(layout, minimum cardLayout) (cardLayout, bool) {
	if layout.size <= minimum.size && layout.translationSize <= minimum.translationSize {
		return layout, false
	}
	step := 2
	if layout.floor > 0 {
		// 大字歌词按比例缩小，译文不应在主句仍很大时就缩到最小。
		step = max(step, layout.size/16)
	}
	translationStep := 1
	if step > 2 {
		translationStep = max(1, step*layout.translationSize/layout.size)
	}
	layout.translationSize = max(minimum.translationSize, layout.translationSize-translationStep)
	layout.size = max(minimum.size, layout.size-step)
	return layout, true
}

func (layout cardLayout) fits(lyricHeight int) bool {
	return layout.top >= 0 && lyricHeight <= layout.bottom-layout.top
}

// 寄语和落款与歌词共用一次试排，放不下时整体缩排，不截断用户文字。
func (painter *cardPainter) cardText(card Card, lines []Line, layout cardLayout, top int, paint bool) int {
	if card.Template == "book" {
		return painter.bookText(card, lines, layout, paint)
	}
	top = painter.lyricBlock(lines, layout, top, paint)
	if card.Template == "magazine" {
		return top // 杂志的寄语与落款在页脚，正文增减不会把它们挤出栏位。
	}
	return painter.personalText(card, layout, top, len(lines) > 0, paint)
}

func (painter *cardPainter) personalText(card Card, layout cardLayout, top int, divider, paint bool) int {
	if card.Message == "" && card.Byline == "" {
		return top
	}
	if divider {
		if paint {
			x := layout.left
			if layout.center {
				x += (layout.width - 48) / 2
			}
			painter.overlay(image.Rect(x, top+14, x+48, top+17), alpha(layout.muted, 170))
		}
		top += 36
	}
	size := min(36, max(24, layout.translationSize+4))
	for i, line := range []string{card.Message, card.Byline} {
		if line == "" {
			continue
		}
		ink := layout.ink
		if i == 1 {
			if card.Message != "" {
				top += 6
			}
			size, ink = max(20, size*3/4), layout.muted
		}
		if paint {
			if layout.shadow {
				painter.text(line, size, false, layout.left+1, top+2, layout.width, color.NRGBA{0, 0, 0, 160}, layout.center)
			}
			top = painter.text(line, size, false, layout.left, top, layout.width, ink, layout.center)
		} else {
			top += painter.textHeight(line, size, false, layout.width)
		}
	}
	return top
}

func layoutFits(painter *cardPainter, card Card, height, qrSize int, lines []Line, layout cardLayout, theme cardTheme) (cardLayout, int, bool) {
	_, _, footerHeight, _ := painter.footerMetrics(card, qrSize)
	if card.Template == "book" {
		layout = bookLayout(layout, height-64-footerHeight)
	}
	lyricHeight := painter.cardText(card, lines, layout, 0, false)
	if lyricHeight > height-420 || footerHeight > height-420 {
		return layout, lyricHeight, false
	}
	// 每次构图都会先铺满底色，成功的那一轮直接用于导出，避免重绘整张卡。
	composed := painter.composition(card, height, qrSize, lyricHeight, layout, theme)
	return composed, lyricHeight, composed.fits(lyricHeight)
}

// Render 直接生成最终分辨率 PNG，预览也使用这些像素，不依赖测试器或桌面截图。
func Render(card Card) ([]byte, error) {
	data, _, err := RenderWithQR(card)
	return data, err
}

// RenderWithQR 一并返回成图中的实际落点，预览拖动框不会再按用户松手前的请求位置猜测。
func RenderWithQR(card Card) ([]byte, image.Rectangle, error) {
	template, variant, _ := strings.Cut(card.Template, ":")
	card.Template = template
	// 固定外观只改本次快照，不写回调用方的全局偏好。
	switch template {
	case "book":
		card.Font, card.Alignment = FontSerif, AlignCenter
	case "cyber":
		card.Palette = PaletteDark
	}
	height := card.cardHeight()
	painter, err := newCardPainter(CardWidth, height)
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	defer painter.close()
	code, qrSize, err := card.qrCode()
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	theme := templateTheme(themeForCard(card), template, variant)
	layout := scaledTypography(typography(template, theme), card.TextSize)
	layout.variant = variant
	layout.bubble = templateBubbles(template, variant, theme)
	if card.Font == FontSerif {
		layout.serif = true
	}
	if card.Alignment == AlignLeft {
		layout.center = false
	}
	if card.Template == "poster" && card.Square {
		// 方形大字报把文字栏放宽到画布边缘，长句少折几行。
		layout.left, layout.width = 64, 1072
	}
	lines := displayLines(card)
	minimum := layout
	minimum.size = max(26, layout.size*3/5)
	minimum.translationSize = max(14, layout.translationSize*3/5)
	if layout.floor > 0 {
		minimum.size = min(minimum.size, layout.floor)
		minimum.translationSize = min(minimum.translationSize, layout.floorTranslation)
	}
	// 先在当前字号档内缩小，保留用户完整选择的歌词。
	var box image.Rectangle
	for moved := false; ; {
		composed, lyricHeight, fits := layoutFits(painter, card, height, qrSize, lines, layout, theme)
		if fits {
			layout = composed
			space := layout.bottom - layout.top - lyricHeight
			top := layout.top + space/4
			if layout.middle {
				top = layout.top + space/2
			}
			if card.Template == "cinema" || card.Template == "story" {
				top = layout.bottom - lyricHeight
			} else if card.Template == "book" {
				top = layout.top
			}
			if code != nil {
				box = card.qrBox(qrSize)
				if card.QR.Set {
					if safe := card.avoidText(box, layout, top, lyricHeight); safe != card.QR {
						// 挪入页脚可能改变标题行数；二次仍冲突则回到模板默认安全位。
						if moved {
							safe = QRPlacement{}
						}
						card.QR, moved = safe, true
						continue
					}
				}
			}
			if card.Template == "cinema" {
				// 只有字幕区始终是暗底，页脚仍用所选配色的文字色。
				layout.ink, layout.muted = color.NRGBA{255, 244, 216, 255}, color.NRGBA{222, 227, 224, 255}
				if lyricHeight > 0 {
					// 选句变多时字幕会向上延伸，暗部必须一起跟随，避免亮色人像吞掉译文。
					painter.subtitleShade(image.Rect(0, max(70, top-140), 1200, layout.bottom+54), top)
				}
			}
			painter.cardText(card, lines, layout, top, true)
			break
		}
		var shrunk bool
		layout, shrunk = shrinkTypography(layout, minimum)
		if !shrunk {
			if code != nil && card.QR.Set {
				// 手动落点挤窄页脚时，不能把原本可导出的卡片误报为容量不足。
				card.QR = QRPlacement{}
				continue
			}
			return nil, image.Rectangle{}, ErrCapacity
		}
	}
	if code != nil {
		left, qrTop, right := box.Min.X, box.Min.Y, box.Max.X
		painter.rounded(image.Rect(left-5, qrTop-5, right+5, qrTop+qrSize+5), 10, color.NRGBA{255, 255, 255, 255})
		// 逐模块整数缩放并保留四格静区；此版本 qr.Image 的 At 不处理 Scale。
		for row := range code.Size {
			for column := range code.Size {
				if code.Black(column, row) {
					x, y := left+(column+4)*code.Scale, qrTop+(row+4)*code.Scale
					painter.fill(image.Rect(x, y, x+code.Scale, y+code.Scale), color.Black)
				}
			}
		}
	}
	if card.Palette == PaletteMonochrome {
		// 在合成后统一去色，封面占位和装饰也会保持黑白。
		for offset := 0; offset < len(painter.image.Pix); offset += 4 {
			pixel := painter.image.Pix[offset : offset+3]
			gray := uint8((299*int(pixel[0]) + 587*int(pixel[1]) + 114*int(pixel[2])) / 1000)
			pixel[0], pixel[1], pixel[2] = gray, gray, gray
		}
	}
	var output bytes.Buffer
	if err := png.Encode(&output, painter.image); err != nil {
		return nil, image.Rectangle{}, err
	}
	return output.Bytes(), box, nil
}

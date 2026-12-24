package sharecard

import (
	"bytes"
	"image"
	"image/color"
	"image/png"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
)

// StatsCard 是一张听歌回顾的分享图：固定 720x1280，不依赖窗口或网络。
type StatsCard struct {
	Title         string
	Logo          image.Image
	BrandMark     string
	TopLabel      string
	ArtistLabel   string
	Total         string
	Meta          string
	Metrics       [][2]string
	TopSong       string
	TopSongDetail string
	TopArtist     string
	PeakLabel     string
	PeakHour      string
	NightLabel    string
	NightTitle    string
	Footer        string
}

const (
	StatsCardWidth  = 720
	StatsCardHeight = 1280
)

var (
	recapTop    = color.NRGBA{0x0C, 0x12, 0x26, 255}
	recapMid    = color.NRGBA{0x22, 0x12, 0x3A, 255}
	recapBottom = color.NRGBA{0x08, 0x10, 0x15, 255}
	recapAccent = color.NRGBA{0x9D, 0xB8, 0xFF, 255}
	recapCard   = color.NRGBA{255, 255, 255, 18}
	recapInk    = color.NRGBA{255, 255, 255, 255}
)

func recapDim(alpha uint8) color.NRGBA {
	return color.NRGBA{255, 255, 255, alpha}
}

// RenderStats 直接画出最终 PNG，字体与歌词卡共用同一套绘制器。
func RenderStats(card StatsCard) ([]byte, error) {
	painter := &cardPainter{image: image.NewRGBA(image.Rect(0, 0, StatsCardWidth, StatsCardHeight)), faces: make(map[faceKey]font.Face)}
	defer painter.close()

	painter.gradient(image.Rect(0, 0, StatsCardWidth, StatsCardHeight), recapTop, recapMid, recapBottom)

	const left, width = 52, StatsCardWidth - 104
	nameX := left + 30 + 10
	if card.Logo != nil {
		// 直接缩放调用方传入的小尺寸标志，避免在卡面重复描绘字形。
		draw.CatmullRom.Scale(painter.image, image.Rect(left, 56, left+32, 88), card.Logo, card.Logo.Bounds(), draw.Over, nil)
		nameX = left + 32 + 10
	} else {
		painter.rounded(image.Rect(left, 56, left+30, 86), 15, recapAccent)
		mark := card.BrandMark
		if mark == "" {
			mark = "M"
		}
		painter.text(mark, 15, true, left, 63, 30, recapTop, true)
	}
	painter.text("Oh MyGo Music", 17, true, nameX, 58, width-(nameX-left), recapDim(184), false)

	y := 126
	y = painter.text(card.Title, 30, true, left, y, width, recapAccent, false)
	y = painter.text(card.Total, 76, true, left, y+8, width, recapInk, false)
	y = painter.text(card.Meta, 19, false, left, y+4, width, recapDim(158), false)

	// 三枚等宽指标，圆角 18，白色 7% 底。
	y += 38
	const gap, metricHeight = 14, 88
	metricWidth := (width - gap*(len(card.Metrics)-1)) / max(len(card.Metrics), 1)
	for index, metric := range card.Metrics {
		rect := image.Rect(left+index*(metricWidth+gap), y, left+index*(metricWidth+gap)+metricWidth, y+metricHeight)
		painter.rounded(rect, 18, recapCard)
		painter.text(metric[0], 13, false, rect.Min.X+16, rect.Min.Y+14, metricWidth-32, recapDim(128), false)
		painter.text(metric[1], 22, true, rect.Min.X+16, rect.Min.Y+36, metricWidth-32, recapInk, false)
	}
	y += metricHeight + 30

	painter.fill(image.Rect(left, y, left+width, y+1), recapDim(36))
	y += 30

	topLabel := card.TopLabel
	if topLabel == "" {
		topLabel = "Most Played"
	}
	y = painter.text(topLabel, 15, true, left, y, width, recapDim(128), false)
	y = painter.text(card.TopSong, 32, true, left, y+6, width, recapInk, false)
	if card.TopSongDetail != "" {
		y = painter.text(card.TopSongDetail, 17, false, left, y+2, width, recapDim(153), false)
	}
	if card.TopArtist != "" {
		artistLabel := card.ArtistLabel
		if artistLabel == "" {
			artistLabel = "Artists"
		}
		y = painter.text(artistLabel, 15, true, left, y+30, width, recapDim(128), false)
		y = painter.text(card.TopArtist, 26, true, left, y+4, width, recapInk, false)
	}

	// 底部高峰与最晚一次贴在页脚上方，中间留白是刻意留的呼吸。
	const bottomY = StatsCardHeight - 214
	if card.PeakLabel != "" || card.PeakHour != "" {
		painter.text(card.PeakLabel, 13, false, left, bottomY, width/2, recapDim(115), false)
		painter.text(card.PeakHour, 28, true, left, bottomY+18, width/2, recapAccent, false)
	}
	if card.NightLabel != "" || card.NightTitle != "" {
		painter.textRight(card.NightLabel, 15, false, left+width, bottomY, width/2, recapDim(178))
		painter.textRight(card.NightTitle, 13, false, left+width, bottomY+22, width/2, recapDim(115))
	}
	painter.text(card.Footer, 12, false, left, StatsCardHeight-64, width, recapDim(92), true)

	var output bytes.Buffer
	if err := png.Encode(&output, painter.image); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

// 垂直渐变按行插值，段数和颜色都由调用方给。
func (painter *cardPainter) gradient(rect image.Rectangle, stops ...color.NRGBA) {
	if len(stops) == 0 {
		return
	}
	height := max(rect.Dy(), 1)
	for row := 0; row < rect.Dy(); row++ {
		t := float64(row) / float64(max(height-1, 1))
		painter.fill(image.Rect(rect.Min.X, rect.Min.Y+row, rect.Max.X, rect.Min.Y+row+1), blendStops(stops, t))
	}
}

func blendStops(stops []color.NRGBA, t float64) color.NRGBA {
	if len(stops) == 1 {
		return stops[0]
	}
	scaled := t * float64(len(stops)-1)
	index := min(int(scaled), len(stops)-2)
	part := scaled - float64(index)
	from, to := stops[index], stops[index+1]
	lerp := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*part) }
	return color.NRGBA{lerp(from.R, to.R), lerp(from.G, to.G), lerp(from.B, to.B), lerp(from.A, to.A)}
}

func (painter *cardPainter) textRight(text string, size int, bold bool, right, top, width int, shade color.Color) {
	face := painter.face(size, bold, false)
	measured := font.MeasureString(face, text).Ceil()
	painter.text(text, size, bold, right-measured, top, measured+2, shade, false)
}

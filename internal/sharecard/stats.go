package sharecard

import (
	"bytes"
	"image"
	"image/color"
	"image/png"

	"golang.org/x/image/font"
)

// StatsCard 是一张听歌回顾的分享图：固定 720x1280，不依赖窗口或网络。
type StatsCard struct {
	Title    string
	Subtitle string
	Total    string
	Meta     string
	Metrics  [][2]string
	TopTitle string
	Top      []StatsCardItem
	Footer   string
}

type StatsCardItem struct {
	Name   string
	Detail string
}

const (
	StatsCardWidth  = 720
	StatsCardHeight = 1280
)

// RenderStats 直接画出最终 PNG，字体和布局与歌词卡共用同一套绘制器。
func RenderStats(card StatsCard) ([]byte, error) {
	painter := &cardPainter{image: image.NewRGBA(image.Rect(0, 0, StatsCardWidth, StatsCardHeight)), faces: make(map[faceKey]font.Face)}
	defer painter.close()

	ink := color.NRGBA{245, 248, 255, 255}
	dim := color.NRGBA{245, 248, 255, 150}
	accent := color.NRGBA{232, 90, 95, 255}
	panel := color.NRGBA{25, 40, 60, 255}
	painter.fill(image.Rect(0, 0, StatsCardWidth, StatsCardHeight), color.NRGBA{11, 20, 34, 255})

	const left, width = 56, StatsCardWidth - 112
	y := 64
	y = painter.text(card.Title, 22, true, left, y, width, accent, false)
	y = painter.text(card.Subtitle, 14, false, left, y+6, width, dim, false)
	y = painter.text(card.Total, 50, true, left, y+26, width, ink, false)
	y = painter.text(card.Meta, 15, false, left, y+6, width, dim, false)

	y += 34
	for index := 0; index < len(card.Metrics); index += 2 {
		painter.rounded(image.Rect(left, y, left+width/2-10, y+96), 16, panel)
		painter.rounded(image.Rect(left+width/2+10, y, left+width, y+96), 16, panel)
		painter.text(card.Metrics[index][0], 13, false, left+20, y+16, width/2-30, dim, false)
		painter.text(card.Metrics[index][1], 24, true, left+20, y+42, width/2-30, ink, false)
		if index+1 < len(card.Metrics) {
			painter.text(card.Metrics[index+1][0], 13, false, left+width/2+30, y+16, width/2-30, dim, false)
			painter.text(card.Metrics[index+1][1], 24, true, left+width/2+30, y+42, width/2-30, ink, false)
		}
		y += 112
	}

	y += 10
	topTitle := card.TopTitle
	if topTitle == "" {
		topTitle = "Top Songs"
	}
	y = painter.text(topTitle, 16, true, left, y, width, ink, false)
	for index, item := range card.Top {
		if index == 5 {
			break
		}
		y += 8
		painter.text(painter.rank(index+1), 16, true, left, y, 28, accent, false)
		painter.text(item.Name, 19, true, left+34, y, width-200, ink, false)
		painter.text(item.Detail, 13, false, left+width-160, y+4, 160, dim, false)
		y += 76
	}

	painter.fill(image.Rect(left, StatsCardHeight-84, left+width, StatsCardHeight-83), color.NRGBA{245, 248, 255, 32})
	footer := card.Footer
	if footer == "" {
		footer = "MyGo Music"
	}
	painter.text(footer, 12, false, left, StatsCardHeight-56, width, dim, false)

	var output bytes.Buffer
	if err := png.Encode(&output, painter.image); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func (painter *cardPainter) rank(number int) string {
	if number < 10 {
		return string(rune('0' + number))
	}
	return "10"
}

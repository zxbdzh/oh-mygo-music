package sharecard

import (
	"image"
	"testing"

	"golang.org/x/image/font"
)

// 断行向左开启新列，列满时组合字符仍跟在它的底字上。
func TestBookHardBreakKeepsRightToLeftReadingOrder(t *testing.T) {
	columns := verticalColumns("A\u0301乙\n丙丁戊", 2)
	if len(columns) != 3 || len(columns[0]) != 2 || columns[0][0] != "A\u0301" ||
		columns[0][1] != "乙" || len(columns[1]) != 2 || columns[1][0] != "丙" ||
		columns[1][1] != "丁" || len(columns[2]) != 1 || columns[2][0] != "戊" {
		t.Fatalf("vertical columns lost their content: %v", columns)
	}
	layout := bookLayout(cardLayout{left: 100, width: 800, size: 48, ink: colorNRGBA(25, 30, 33)}, 990)
	p := &cardPainter{image: image.NewRGBA(image.Rect(0, 0, 1200, 1200)), faces: map[faceKey]font.Face{}}
	defer p.close()
	p.bookText(Card{}, []Line{{Text: "W\nB"}}, layout, true)
	// 只核对两栏的着墨范围，不绑定字体的具体像素。
	face := p.face(layout.size, false, true)
	columnWidth := max(layout.size+8, face.Metrics().Height.Ceil())
	for index := range 2 {
		right := layout.left + layout.width - index*columnWidth
		column := image.Rect(right-columnWidth, layout.top, right, layout.top+columnWidth)
		hasInk := false
		for y := column.Min.Y; y < column.Max.Y; y++ {
			for x := column.Min.X; x < column.Max.X; x++ {
				hasInk = hasInk || p.image.RGBAAt(x, y).A != 0
			}
		}
		if !hasInk {
			t.Fatalf("missing ink in right-to-left column %d: %v", index, column)
		}
	}
}

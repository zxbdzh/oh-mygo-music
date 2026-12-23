package sharecard

import (
	"image"
	"strings"
	"testing"

	"golang.org/x/image/font"
)

// 二维码被拖进页脚文字带后，标题区和角标仍互不重叠。
// 修复前角标按二维码的实际位置摆放，标题区却按默认位置计算，拖到左侧时角标会压住歌名。
func TestFooterKeepsTitleClearOfDraggedQR(t *testing.T) {
	card := Card{Title: strings.Repeat("Northern Lights ", 5), Artist: strings.Repeat("The Polar Lights ", 3), URL: "https://example.com/song/northern-lights"}
	_, qrSize, err := card.qrCode()
	if err != nil || qrSize == 0 {
		t.Fatalf("no QR code: %v", err)
	}
	for _, template := range []string{"", "cinema", "vinyl", "polaroid", "ticket", "poster", "note", "cassette"} {
		for _, qr := range []QRPlacement{
			{X: 0.02, Y: 0.8, Set: true}, {X: 0.3, Y: 0.85, Set: true}, {X: 0.5, Y: 0.8, Set: true}, {X: 0.62, Y: 0.9, Set: true}, {X: 0.98, Y: 0.8, Set: true},
		} {
			card.Template, card.QR = template, qr
			height := card.cardHeight()
			painter := &cardPainter{image: image.NewRGBA(image.Rect(0, 0, CardWidth, height)), faces: map[faceKey]font.Face{}}
			left, width, footerHeight, brandLeft := painter.footerMetrics(card, qrSize)
			titleSize, artistSize := footerSizes(card)
			block := painter.textHeightWithFont(card.Title, titleSize, true, false, width) + 8 + painter.textHeight(card.Artist, artistSize, false, width)
			// 与 footer 相同的纵向排布：文字块在页脚里居中。
			top := height - 64 - footerHeight + max(0, (footerHeight-block)/2)
			box := card.qrBox(qrSize)
			brandTop := box.Min.Y + (qrSize-16)/2
			occupied := map[string]image.Rectangle{
				"QR":    box,
				"brand": image.Rect(brandLeft, brandTop, brandLeft+brandWidth, brandTop+24),
			}
			for name, rect := range occupied {
				if rect.Max.Y <= top || rect.Min.Y >= top+block {
					continue
				}
				if rect.Min.X < left+width && rect.Max.X > left {
					t.Errorf("%s at %v: %s %v overlaps the title area x=%d..%d", template, qr, name, rect, left, left+width)
				}
			}
		}
	}
}

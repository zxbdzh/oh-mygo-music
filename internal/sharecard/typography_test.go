package sharecard

import (
	"image"
	"testing"

	"golang.org/x/image/font"
)

// 宋体只用于歌词和歌名：译文仍用黑体，不会多出宋体的译文字号。
func TestTranslationStaysSansWithSerifLyrics(t *testing.T) {
	layout := cardLayout{left: 88, width: 1024, size: 40, translationSize: 26, serif: true, center: true}
	painter := &cardPainter{image: image.NewRGBA(image.Rect(0, 0, CardWidth, 1600)), faces: map[faceKey]font.Face{}}
	defer painter.close()
	painter.lyricBlock([]Line{{Text: "让风慢慢经过", Translation: "Let the evening wind pass softly."}}, layout, 100, true)

	if _, ok := painter.faces[faceKey{size: layout.translationSize, serif: true}]; ok {
		t.Fatal("translation was drawn with the serif face")
	}
	if _, ok := painter.faces[faceKey{size: layout.size, serif: true}]; !ok {
		t.Fatal("lyrics were not drawn with the serif face")
	}
	if _, ok := painter.faces[faceKey{size: layout.translationSize}]; !ok {
		t.Fatal("translation was not drawn with the sans face")
	}
}

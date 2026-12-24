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

// 大字歌词只多一个字时，两行要装下全部文字，不能把末字单独扔到下一行。
func TestWrapBalancesShortCJKLastLine(t *testing.T) {
	painter := &cardPainter{faces: make(map[faceKey]font.Face)}
	defer painter.close()
	face := painter.face(96, true, true)
	const text = "在雨过天晴的路口"
	width := font.MeasureString(face, "在雨过天晴的路").Ceil()
	lines := wrap(text, face, width)
	if len(lines) != 2 || lines[0]+lines[1] != text || len([]rune(lines[1])) < 2 {
		t.Fatalf("unbalanced lyrics: %q", lines)
	}
}

// 英文短尾词可以带上前一个词，但不能为了平衡行宽而拆词或漏字。
func TestWrapKeepsShortLastWordWithItsNeighbor(t *testing.T) {
	painter := &cardPainter{faces: make(map[faceKey]font.Face)}
	defer painter.close()
	face := painter.face(96, true, false)
	width := font.MeasureString(face, "Through the rainy ").Ceil()
	lines := wrap("Through the rainy day", face, width)
	if len(lines) != 2 || lines[0] != "Through the" || lines[1] != "rainy day" {
		t.Fatalf("unbalanced words: %q", lines)
	}
}

// 两行大字不应头重脚轻，也不能为均分行宽抹掉用户指定的断句。
func TestBalanceLyricPairKeepsExplicitBreaks(t *testing.T) {
	painter := &cardPainter{faces: make(map[faceKey]font.Face)}
	defer painter.close()
	face := painter.face(104, false, true)
	width := font.MeasureString(face, "雨后我们走过长街").Ceil()
	for _, tc := range []struct{ text, first, last string }{
		{"雨后我们走过长街看月亮", "雨后我们走过", "长街看月亮"},
		{"雨后我们\n走过长街看月亮", "雨后我们", "走过长街看月亮"},
	} {
		rows := wrap(tc.text, face, width)
		if len(rows) != 2 {
			t.Fatalf("expected a pair, got %q", rows)
		}
		balanceLyricPair(tc.text, rows, face, width)
		if rows[0] != tc.first || rows[1] != tc.last {
			t.Errorf("%q split as %q", tc.text, rows)
		}
	}
}

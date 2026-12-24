package sharecard_test

import (
	"testing"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/sharecard"
)

// 逆序选择仍按原曲排列，仅在跳过正文时插入省略号，译文随复制选择显示。
func TestSelectionOrdersAndSeparatesFragments(t *testing.T) {
	lines := []lyrics.Line{{Text: "First", Translation: "One"}, {Text: ""}, {Text: "Second"}, {Text: "Third"}, {Text: "First", Translation: "Again"}}
	selected := map[int]bool{4: true, 0: true, 2: true}
	fragment := sharecard.Select(lines, selected, true)
	if text := sharecard.Text(fragment); text != "First\nOne\nSecond\n…\nFirst\nAgain" {
		t.Fatalf("selection text = %q", text)
	}
	selected[3] = true
	if text := sharecard.Text(sharecard.Select(lines, selected, false)); text != "First\nSecond\nThird\nFirst" {
		t.Fatalf("continuous original = %q", text)
	}
}

// 重复句和段间省略号不能让重点错位；仅换行有效，改字或沿用简繁切换前的旧文案都无效。
func TestCardEditsFollowSourceLine(t *testing.T) {
	lines := []lyrics.Line{{Text: "第一句"}, {Text: "略去"}, {Text: "第一句", Translation: "Again"}}
	selected := map[int]bool{0: true, 2: true}
	breaks := map[int]string{0: "改字", 2: "第一\n句"}
	got := sharecard.SelectForCard(lines, selected, true, 3, breaks)
	if len(got) != 3 || got[0].Text != "第一句" || got[0].Highlight || got[1].Highlight || !got[2].Highlight || got[2].Text != breaks[2] || got[2].Translation != "Again" {
		t.Fatalf("edited fragment: %+v", got)
	}
	if lines[2].Text != "第一句" {
		t.Fatal("a card edit changed the source")
	}
}

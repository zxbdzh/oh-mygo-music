package app

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/go-text/typesetting/segmenter"

	"mygo-music/internal/lyrics"
)

// 公开卡面只传排版与原行引用；不可嵌入图片、寄语或整个编辑器草稿。
type shareCardLayout struct {
	Version         int              `json:"version"`
	Variant         string           `json:"variant"`
	Palette         string           `json:"palette"`
	Font            string           `json:"font"`
	Alignment       string           `json:"alignment"`
	TextSize        string           `json:"textSize"`
	ShowTranslation bool             `json:"showTranslation"`
	Highlight       *int             `json:"highlight,omitempty"`
	Breaks          []shareLineBreak `json:"breaks,omitempty"`
}

type shareLineBreak struct {
	Line      int   `json:"line"`
	Positions []int `json:"positions"`
}

func publicCardLayout(d *shareDraft, lines []lyrics.Line, selected []int, variant string) (*shareCardLayout, error) {
	p := d.presentation
	layout := &shareCardLayout{
		Version: 1, Variant: variant, Palette: p.palette, Font: p.font,
		Alignment: p.alignment, TextSize: p.textSize, ShowTranslation: !p.hideTranslation,
	}
	switch p.template {
	case "book":
		layout.Font, layout.Alignment = "serif", ""
	case "cyber":
		layout.Palette = "dark"
	}
	for _, i := range selected {
		if i < 0 || i >= len(lines) || strings.TrimSpace(lines[i].Text) == "" {
			return nil, errors.New(T("Check the selected lyrics and line breaks."))
		}
		if i+1 == d.edits.highlight {
			layout.Highlight = &i
		}
		edited := d.edits.breaks[i]
		if !strings.Contains(edited, "\n") {
			continue
		}
		raw := strings.ReplaceAll(lines[i].Text, "\n", "")
		if strings.ReplaceAll(edited, "\n", "") != raw {
			// 切换简繁后旧断行已失效，不能把它移到另一段文字上。
			continue
		}
		var positions []int
		offset := 0
		for _, r := range edited {
			if r == '\n' {
				positions = append(positions, offset)
			} else {
				offset++
			}
		}
		if _, ok := applyShareBreaks(raw, positions); !ok {
			return nil, errors.New(T("Check the selected lyrics and line breaks."))
		}
		layout.Breaks = append(layout.Breaks, shareLineBreak{Line: i, Positions: positions})
	}
	return layout, nil
}

// 线上位置按码点计数。只能在完整字素后插入换行，不能拆开组合音标或表情。
func applyShareBreaks(raw string, positions []int) (string, bool) {
	raw = strings.ReplaceAll(raw, "\n", "")
	var seg segmenter.Segmenter
	if len(positions) == 0 || seg.InitWithString(raw) != nil {
		return "", false
	}
	it := seg.GraphemeIterator()
	var b strings.Builder
	prev, count := 0, 0
	for it.Next() {
		g := it.Grapheme()
		end := g.OffsetInBytes + g.LengthInBytes
		count += utf8.RuneCountInString(raw[g.OffsetInBytes:end])
		if count > positions[0] || end == len(raw) {
			break
		}
		if count == positions[0] {
			b.WriteString(raw[prev:end])
			b.WriteByte('\n')
			prev = end
			positions = positions[1:]
			if len(positions) == 0 {
				b.WriteString(raw[prev:])
				return b.String(), true
			}
		}
	}
	return "", false
}

// 手动剪过的范围不能绕过可靠选句检查。和服务一样用毫秒半开区间判断相交。
func (d *shareDraft) checkShareClip(start, end int64) error {
	duration := d.track.Length()
	if _, _, ok := shareClipRange(d.lines, d.selected, duration, d.timingReliable); !ok {
		return errors.New(T("Selected lyrics have no reliable timing"))
	}
	if start < 0 || end > duration.Milliseconds() || end-start < min(int64(100), duration.Milliseconds()) ||
		d.fadeInMs < 0 || d.fadeOutMs < 0 || max(d.fadeInMs, d.fadeOutMs) > 3000 || int64(d.fadeInMs+d.fadeOutMs) > end-start {
		return errors.New(T("Check the clip duration and fades."))
	}
	for _, i := range selectedIndexes(d.selected) {
		if !d.lineInClip(i, start, end) {
			return fmt.Errorf(T("Line %d is outside the clip. Adjust the clip or your selection."), i+1)
		}
	}
	return nil
}

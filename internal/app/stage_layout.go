package app

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/lyrics"
)

// 仅保留最近三句。显示副本在换歌、切语言或换歌词时换地址，尺寸变化也会重新量字。
type stageLayoutKey struct {
	line       *lyrics.Line
	style      string
	w, h, zoom float32
}

type stageLineLayout struct {
	key    stageLayoutKey
	size   float32
	shapes []wordShape
	rows   []partitaRow
	cloud  []cloudWord
}

type stageLayoutCache struct {
	lines [3]stageLineLayout
	next  int
}

func (a *app) lineLayout(l *lyrics.Line, f, w, h float32) *stageLineLayout {
	c := ui.Current()
	key := stageLayoutKey{l, a.stageStyleFor(a.pl.Current()), w, h, c.Zoom()}
	cache := &a.stageLayouts
	for i := range cache.lines {
		if cache.lines[i].key == key {
			return &cache.lines[i]
		}
	}
	layout := &cache.lines[cache.next]
	cache.next = (cache.next + 1) % len(cache.lines)
	*layout = stageLineLayout{key: key, size: f}
	if key.style == "cadenza" {
		layout.cloud = prepareCadenza(l, f, w, max(1, h-66), a.stageDisplay.textLang)
	} else if key.style == "partita" {
		layout.size *= 0.8
		if wordsLength(l.Words) > 40 {
			layout.size *= 0.8
		}
		layout.prepareSteps(l, w, h)
	} else {
		layout.shapes = stageShapes(l, f)
		// 换行后的放大词盒也需要垂直空间；连续长词先按可见区域缩放。
		avail := max(1, w*0.8)
		total, widest := float32(0), float32(1)
		for _, s := range layout.shapes {
			extent := s.width*s.scale*1.4 + s.margin
			total += extent
			widest = max(widest, extent)
		}
		fit := min(1, avail/widest, float32(math.Sqrt(float64(avail*max(1, h*0.66)/max(1, total*f*1.7)))))
		if fit < 1 {
			layout.size *= fit
			layout.shapes = stageShapes(l, layout.size)
		}
	}
	return layout
}

func (layout *stageLineLayout) prepareSteps(l *lyrics.Line, w, h float32) {
	c := ui.Current()
	original := partitaRows(l, h)
	for attempt := 0; attempt < 4; attempt++ {
		size := layout.size
		rows := make([]partitaRow, 0, len(original))
		shapes := make([]wordShape, len(l.Words))
		heights, widestFit := float32(0), float32(1)
		for _, row := range original {
			row.x = min(abs32(row.x), w*0.1)
			if row.left {
				row.x = -row.x
			}
			available := max(1, w-2*abs32(row.x)-48)
			seed := l.Words[row.from].Start.Seconds()
			ws := shapes[row.from:row.to]
			widths := make([]float32, len(ws))
			for i := range ws {
				// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
				widths[i], _ = c.MeasureText(0, ui.Span{Text: l.Words[row.from+i].Text, Style: style.Of(style.FontSize(size), style.FontWeight(800))})
				s := seed + float64(i)*7.13
				ws[i] = wordShape{width: widths[i], x: (lineRandom(s, 1) - 0.5) * 12, y: (lineRandom(s, 2) - 0.5) * 12,
					rotate: (lineRandom(s, 3) - 0.5) * 6, scale: row.scale, drift: (lineRandom(s, 8) - 0.5) * 20}
			}
			spaceWords(ws, widths, size*0.1)
			// 行太宽先拆为连续的小阶，再按总高度收字号；源歌词的字和时间不作修改。
			from, used := row.from, float32(0)
			for i, s := range ws {
				extent := widths[i] + s.margin
				widestFit = min(widestFit, available/max(1, extent))
				if used+extent > available && from < row.from+i {
					part := row
					part.from, part.to = from, row.from+i
					shapes[part.to-1].margin = 0
					rows = append(rows, part)
					heights += size*(1+row.scale*1.4) + 14
					from, used = part.to, 0
				}
				used += extent
			}
			row.from = from
			rows = append(rows, row)
			shapes[row.to-1].margin = 0
			heights += size*(1+row.scale*1.4) + 14
		}
		shapes[len(shapes)-1].last = true
		layout.rows, layout.shapes = rows, shapes
		fit := min(widestFit, max(1, h-76)/max(1, heights))
		if fit >= 0.99 || attempt == 3 {
			break
		}
		layout.size *= max(0.4, fit)
	}
}

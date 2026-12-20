package app

import (
	"math"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/lyrics"
)

// 浮名的整篇只存轻量坐标。可见区域才塑形；视口或显示歌词改变时整组换掉。
type fumeBlock struct {
	x, y, width, size float32
}

type fumeType struct {
	index         int
	width, height float32
	draw          func(*ui.Painter, float32, float32, s.Color)
	caret         func(int) ui.Rect
	selection     func(int) []ui.Rect
	ends          []int           // 每个完整字素的 rune 结束位置
	times         []time.Duration // 对齐原始词时间的印字时刻
}
type fumePage struct {
	first                 *lyrics.Line
	w, h, zoom, fontScale float32
	extent                ui.Rect
	blocks                []fumeBlock
	types                 [12]fumeType
	next                  int
}

func newFumePage(lines []lyrics.Line, w, h, zoom, fontScale float32) fumePage {
	page := fumePage{first: &lines[0], w: w, h: h, zoom: zoom, fontScale: fontScale, blocks: make([]fumeBlock, len(lines))}
	// 跳到任意一行前不必顺次量整首的字。每格按保守的中日韩字宽预留纵向空间。
	gap, col := max(28, w*0.065), max(180, w*0.53)
	y := gap
	for i := 0; i < len(lines); {
		count := min(2, len(lines)-i)
		if i%5 == 0 {
			count = 1
		}
		height := float32(0)
		for j := range count {
			l := lines[i+j]
			size := min(68, max(27, w*0.045)) * fontScale
			width := col
			if count == 1 {
				width = 2*col + gap
				size *= 1.35
			}
			rows := max(1, float32(math.Ceil(float64(float32(utf8.RuneCountInString(l.Text))*size/max(1, width-size)))))
			bh := size * 1.6 * rows
			page.blocks[i+j] = fumeBlock{x: gap + float32(j)*(col+gap), y: y + float32(j)*size*0.35, width: width, size: size}
			height = max(height, bh+float32(j)*size*0.35)
		}
		y += height + gap
		i += count
	}
	page.extent = ui.Rect{W: 2*col + 3*gap, H: y}
	return page
}

func (page *fumePage) typeFor(index int, line *lyrics.Line, lang string) *fumeType {
	for i := range page.types {
		if page.types[i].draw != nil && page.types[i].index == index {
			return &page.types[i]
		}
	}
	b := page.blocks[index]
	t := &page.types[page.next]
	page.next = (page.next + 1) % len(page.types)
	layout := ui.ShapeText(line.Text, s.Of(s.FontSize(b.size), s.FontWeight(650)), b.width)
	// 只在段落进入缓存时排版。字形沿用逐句语言，光标和选区共用同一份换行结果。
	glyphs := make([][]ui.Glyph, len(layout.Lines))
	for i, row := range layout.Lines {
		glyphs[i] = ui.Shape(string(layout.Runes[row.Start:row.End]), ui.Font{Size: b.size, Weight: 650, Lang: lang})
	}
	*t = fumeType{index: index, width: layout.Width, height: layout.Height, draw: func(p *ui.Painter, x, y float32, color s.Color) {
		for i, row := range layout.Lines {
			p.Glyphs(glyphs[i], x+row.X, y+row.Baseline, color)
		}
	}, caret: func(at int) ui.Rect {
		x, y, h := layout.Caret(at)
		return ui.Rect{X: x, Y: y, H: h}
	}, selection: func(end int) []ui.Rect {
		var out []ui.Rect
		for _, r := range layout.Selection(0, end) {
			out = append(out, ui.Rect(r))
		}
		return out
	}}
	for at := 0; ; {
		next := layout.NextBoundary(at)
		if next <= at {
			break
		}
		t.ends = append(t.ends, next)
		at = next
	}
	n := len(t.ends)
	t.times = make([]time.Duration, n)
	for j := range t.times {
		t.times[j] = line.At + (line.End-line.At)*time.Duration(j)/time.Duration(n)
	}
	if !line.WordsSource {
		return t
	}
	// 歌词正文有时与分词的空格不同。只对能定位的片段使用来源时间，并保持字素完整。
	cursor, units := 0, 0
	for _, word := range line.Words {
		text := strings.TrimSpace(word.Text)
		if text == "" {
			continue
		}
		off := strings.Index(line.Text[cursor:], text)
		if off < 0 {
			continue
		}
		units += utf8.RuneCountInString(line.Text[cursor : cursor+off])
		cursor += off + len(text)
		from, _ := slices.BinarySearch(t.ends, units+1)
		units += utf8.RuneCountInString(text)
		to, _ := slices.BinarySearch(t.ends, units+1)
		for j := from; j < to; j++ {
			t.times[j] = word.Start + (word.End-word.Start)*time.Duration(j-from)/time.Duration(to-from)
		}
	}
	for j := 1; j < n; j++ {
		t.times[j] = max(t.times[j], t.times[j-1])
	}
	return t
}

func (t *fumeType) reading(pos time.Duration) (int, ui.Point) {
	n := sort.Search(len(t.times), func(i int) bool { return t.times[i] > pos })
	end := 0
	if n > 0 {
		end = t.ends[n-1]
	}
	caret := t.caret(end)
	x, y := caret.X, caret.Y+caret.H/2
	if n > 0 && n < len(t.times) {
		next := t.caret(t.ends[n])
		k := easeOutCubic(float32((pos - t.times[n-1]).Seconds() / max(0.001, (t.times[n]-t.times[n-1]).Seconds())))
		x, y = lerp(x, next.X, k), lerp(y, next.Y+next.H/2, k)
	}
	return end, ui.Point{X: x, Y: y}
}

func (a *app) fumeStage(lines []lyrics.Line, cur int, pos time.Duration, w, h, fontScale float32, accent s.Color, room float32) {
	c := ui.Current()
	page := &a.fumePage
	if page.first != &lines[0] || page.w != w || page.h != h || page.zoom != c.Zoom() || page.fontScale != fontScale {
		*page = newFumePage(lines, w, h, c.Zoom(), fontScale)
	}
	lang := a.stageDisplay.textLang
	current := page.typeFor(cur, &lines[cur], lang)
	end, focus := current.reading(pos)
	block := page.blocks[cur]
	if motion := a.stageMotion(); motion > 0 {
		// 轻柔档让镜头在词与行中心之间缓行，强烈档更紧地贴住印字位置。
		lineWidth := current.width
		focus.X = lerp(lineWidth/2, focus.X, min(1, motion))
	}
	focus.X += block.x
	focus.Y += block.y
	motion := a.stageMotion()
	scale := 1 + max(0, motion-1)*0.28
	if motion == 0 {
		tw, th := current.width, current.height
		focus = ui.Point{X: block.x + tw/2, Y: block.y + th/2}
		scale = min(1, w*0.88/max(1, tw), h*0.72/max(1, th))
	} else {
		// 用媒体时间插值，倒拖与顺播共用一条镜头轨迹。
		if cur > 0 {
			k := easeOutCubic(float32((pos - lines[cur].At).Seconds() / 0.46))
			if k < 1 {
				prev := page.typeFor(cur-1, &lines[cur-1], lang)
				_, tail := prev.reading(lines[cur-1].End)
				focus.X = lerp(page.blocks[cur-1].x+tail.X, focus.X, k)
				focus.Y = lerp(page.blocks[cur-1].y+tail.Y, focus.Y, k)
			}
		}
		if cur == len(lines)-1 {
			last := lines[cur]
			mid := last.At + (last.End-last.At)/2
			k := easeOutCubic(float32((pos - mid).Seconds() / max(0.2, min(1.4, (last.End-mid).Seconds()))))
			scale = lerp(1, min(w/page.extent.W, h/page.extent.H)*0.9, k)
			focus.X, focus.Y = lerp(focus.X, page.extent.W/2, k), lerp(focus.Y, page.extent.H/2, k)
		}
	}
	// 暗行按大字 3:1、唱过的行淡到 4.5:1 取墨：有配色的舞台按它的底色算，默舞台按封面洗色后的底算。
	ink := a.stagePalette.ink
	backdrop := ink.bg
	if ink.bg.A == 0 {
		tint := s.RGB(120, 120, 130)
		if a.npArt != nil {
			tint = a.npArt.tint
		}
		backdrop = stageBackdrop(tint, a.npArt, a.settings)
	}
	dim, past := minInkAlpha(backdrop, ink.primary, 3), minInkAlpha(backdrop, ink.primary, 4.5)
	layer := ui.Box().Key("fume-page").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(room), s.Overflow(s.Clip)).Label(lines[cur].Text).PassThrough(true)
	layer.Draw(func(p *ui.Painter, r ui.Rect) {
		ox, oy := r.X+r.W/2-focus.X*scale, r.Y+r.H/2-focus.Y*scale
		top, bottom := (r.Y-oy)/scale, (r.Y+r.H-oy)/scale
		first := max(0, sort.Search(len(page.blocks), func(i int) bool { return page.blocks[i].y >= top })-3)
		for i := first; i < len(page.blocks); i++ {
			b := page.blocks[i]
			if b.y > bottom {
				break
			}
			x, y := ox+b.x*scale, oy+b.y*scale
			if x > r.X+r.W || x+b.width*scale < r.X {
				continue
			}
			// 全篇总览里缩成微点的文字用墨迹表示，避免一帧为几百句做字形或纹理。
			if b.size*scale < 6 && i != cur {
				p.Fill(ui.Rect{X: x, Y: y, W: min(b.width, float32(utf8.RuneCountInString(lines[i].Text))*b.size) * scale, H: max(1, b.size*scale*0.45)}, accent.Alpha(0.4), 1)
				continue
			}
			t := page.typeFor(i, &lines[i], lang)
			p.Transform(ui.Scaling(scale, scale).Around(x, y), func() {
				paper := dim
				if i < cur {
					// 唱过的句子先保留浓墨，再随媒体时间淡为纸面上的余痕。
					paper = lerp(max(0.78, past), past, easeOutCubic(float32((pos-lines[i].End).Seconds()/2)))
				}
				if i == cur {
					paper = 0.57
				}
				body := ink.primary.Alpha(paper)
				if i == cur && ink.bg.A != 0 {
					body = ink.secondary
				}
				t.draw(p, x, y, body)
				if i != cur {
					return
				}
				if motion == 0 || !lines[i].WordsSource || pos >= lines[i].End {
					t.draw(p, x, y, accent)
					return
				}
				for _, lit := range t.selection(end) {
					lit.X += x
					lit.Y += y
					p.Clip(lit, 0, func() { t.draw(p, x, y, accent) })
				}
				caret := t.caret(end)
				p.Fill(ui.Rect{X: x + caret.X, Y: y + caret.Y + caret.H*0.88, W: max(3, b.size*0.27), H: max(2, b.size*0.055)}, accent, 1)
			})
		}
	})
}

package app

import (
	"math"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/lyrics"
)

// 浮名的整篇只存轻量坐标。可见区域才塑形；视口或显示歌词改变时整组换掉。
type fumeBlock struct {
	x, y, width, size float32
}

// TODO(mygo 1.0): ui.TextLayout is gone: lay text out with ui.ShapeText(s, style, width) (p.ShapeText in a Draw) and paint it with p.Text(l, x, y, color)
type fumeType struct {
	index  int
	layout *ui.TextLayout
	ends   []int           // 每个完整字素的 UTF-16 结束位置
	times  []time.Duration // 对齐原始词时间的印字时刻
}
type fumePage struct {
	first      *lyrics.Line
	w, h, zoom float32
	extent     ui.Rect
	blocks     []fumeBlock
	types      [12]fumeType
	next       int
}

func newFumePage(lines []lyrics.Line, w, h, zoom float32) fumePage {
	page := fumePage{first: &lines[0], w: w, h: h, zoom: zoom, blocks: make([]fumeBlock, len(lines))}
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
			size := min(68, max(27, w*0.045))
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
		if page.types[i].layout != nil && page.types[i].index == index {
			return &page.types[i]
		}
	}
	b := page.blocks[index]
	t := &page.types[page.next]
	page.next = (page.next + 1) % len(page.types)
	// TODO(mygo 1.0): ui.ShapeText takes style attributes in place of a ui.Font in 1.0: s.Of(s.Font(family), s.FontSize(size), s.FontWeight(weight), s.Italic(…), s.FontFeatures(…), s.LineHeight(…))
	*t = fumeType{index: index, layout: ui.ShapeText(line.Text, ui.Font{Size: b.size, Weight: 650, Lang: lang}, b.width)}
	for at := 0; ; {
		next := t.layout.NextBoundary(at)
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
		for _, r := range line.Text[cursor : cursor+off] {
			units += utf16.RuneLen(r)
		}
		cursor += off + len(text)
		from, _ := slices.BinarySearch(t.ends, units+1)
		for _, r := range text {
			units += utf16.RuneLen(r)
		}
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
	caret := t.layout.Caret(end)
	x, y := caret.X, caret.Y+caret.H/2
	if n > 0 && n < len(t.times) {
		next := t.layout.Caret(t.ends[n])
		k := easeOutCubic(float32((pos - t.times[n-1]).Seconds() / max(0.001, (t.times[n]-t.times[n-1]).Seconds())))
		x, y = lerp(x, next.X, k), lerp(y, next.Y+next.H/2, k)
	}
	return end, ui.Point{X: x, Y: y}
}

func (a *app) fumeStage(lines []lyrics.Line, cur int, pos time.Duration, w, h float32, accent s.Color) {
	c := ui.Current()
	page := &a.fumePage
	if page.first != &lines[0] || page.w != w || page.h != h || page.zoom != c.Zoom() {
		*page = newFumePage(lines, w, h, c.Zoom())
	}
	lang := a.stageDisplay.textLang
	current := page.typeFor(cur, &lines[cur], lang)
	end, focus := current.reading(pos)
	block := page.blocks[cur]
	if motion := a.stageMotion(); motion > 0 {
		// 轻柔档让镜头在词与行中心之间缓行，强烈档更紧地贴住印字位置。
		lineWidth, _ := current.layout.Size()
		focus.X = lerp(lineWidth/2, focus.X, min(1, motion))
	}
	focus.X += block.x
	focus.Y += block.y
	motion := a.stageMotion()
	scale := 1 + max(0, motion-1)*0.28
	if motion == 0 {
		tw, th := current.layout.Size()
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
	layer := ui.Box().Key("fume-page").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(84), s.Overflow(s.Clip)).Label(lines[cur].Text).PassThrough(true)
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
				paper := float32(0.19)
				if i < cur {
					// 唱过的句子先保留浓墨，再随媒体时间淡为纸面上的余痕。
					paper = lerp(0.78, 0.39, easeOutCubic(float32((pos-lines[i].End).Seconds()/2)))
				}
				if i == cur {
					paper = 0.57
				}
				body := a.stagePalette.ink.primary.Alpha(paper)
				if i == cur && a.stagePalette.ink.bg.A != 0 {
					body = a.stagePalette.ink.secondary
				}
				p.TextLayout(t.layout, x, y, body)
				if i != cur {
					return
				}
				if motion == 0 || !lines[i].WordsSource || pos >= lines[i].End {
					p.TextLayout(t.layout, x, y, accent)
					return
				}
				for _, lit := range t.layout.SelectionRects(ui.TextInputRange{Start: 0, End: end}) {
					lit.X += x
					lit.Y += y
					p.Clip(lit, 0, func() { p.TextLayout(t.layout, x, y, accent) })
				}
				caret := t.layout.Caret(end)
				p.Fill(ui.Rect{X: x + caret.X, Y: y + caret.Y + caret.H*0.88, W: max(3, b.size*0.27), H: max(2, b.size*0.055)}, accent, 1)
			})
		}
	})
}

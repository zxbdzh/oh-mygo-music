package app

import (
	"math"
	"strings"
	"time"
	"unicode/utf16"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/lyrics"
)

// TODO(mygo 1.0): ui.TextLayout is gone: lay text out with ui.ShapeText(s, style, width) (p.ShapeText in a Draw) and paint it with p.Text(l, x, y, color)
// 心象保留词形而不是逐 rune 切字。用同一行种子排成疏密错落的词云，跳转不依赖之前画了几帧。
type cloudWord struct {
	text            *ui.TextLayout
	start, end      time.Duration
	x, y, w, h, rot float32
	hero            bool
}

func prepareCadenza(l *lyrics.Line, base, w, h float32, lang string) []cloudWord {
	words := l.Words
	if len(words) == 0 {
		words = lyrics.SpreadWords(l.Text, l.At, l.End)
	}
	avail := max(1, w*0.84)
	size := min(base*1.18, h*0.24)
	for {
		cloud := packCadenza(words, l.At, size, avail, lang)
		if len(cloud) == 0 {
			return nil
		}
		last := cloud[len(cloud)-1]
		depth := last.y + last.h + size*0.28
		if depth <= h*0.86 || size <= 9 {
			for i := range cloud {
				word := &cloud[i]
				word.y -= depth / 2
				// 焦点词有自己的空间，周边词从上下两侧汇向它；短句也能形成字群。
				if !word.hero {
					side := float32(1)
					if i%2 == 0 {
						side = -1
					}
					word.y += side * size * (0.33 + 0.58*lineRandom(l.At.Seconds(), float64(i)))
					word.y = max(-h*0.46, min(word.y, h*0.46-word.h))
				}
			}
			return cloud
		}
		size = max(9, size*max(0.45, min(0.88, h*0.78/depth)))
	}
}

func packCadenza(words []lyrics.Word, at time.Duration, size, avail float32, lang string) []cloudWord {
	font := ui.Font{Size: size, Weight: 600, Lang: lang}
	hero, best := -1, float32(-1)
	for i, word := range words {
		if strings.TrimSpace(word.Text) == "" {
			continue
		}
		// TODO(mygo 1.0): ui.ShapeText takes style attributes in place of a ui.Font in 1.0: s.Of(s.Font(family), s.FontSize(size), s.FontWeight(weight), s.Italic(…), s.FontFeatures(…), s.LineHeight(…))
		lw, _ := ui.ShapeText(word.Text, font, 0).Size()
		if lw*1.55 > avail {
			continue // 跨行的片段不能各自变成中心词。
		}
		score := min(4, lw/size) - abs32(float32(2*i-len(words)+1))/float32(len(words))
		if score > best {
			best, hero = score, i
		}
	}
	var out []cloudWord
	startRow, used, rowH, y := 0, float32(0), float32(0), float32(0)
	seed := at.Seconds() * 937
	finishRow := func() {
		shift := -used/2 + (lineRandom(seed, float64(startRow))-0.5)*min(avail-used, size*2)
		for i := startRow; i < len(out); i++ {
			word := &out[i]
			word.x += shift
			word.y = y + (rowH-word.h)*0.5 + (lineRandom(seed, float64(i+31))-0.5)*size*0.48
		}
		y += rowH + size*0.5
		startRow, used, rowH = len(out), 0, 0
	}
	for i, word := range words {
		text := strings.TrimSpace(word.Text)
		if text == "" {
			continue
		}
		f := font
		if i == hero {
			f.Size, f.Weight = size*1.5, 800
		}
		layout := ui.ShapeText(text, f, avail)
		lines := layout.Lines()
		for _, part := range lines {
			shape := layout
			if len(lines) > 1 {
				units := utf16.Encode([]rune(text))
				shape = ui.ShapeText(string(utf16.Decode(units[part.Start:part.End])), f, 0)
			}
			lw, lh := shape.Size()
			gap := size * (0.3 + 0.5*lineRandom(seed, float64(i+77)))
			if used > 0 && used+lw+gap > avail {
				finishRow()
			}
			out = append(out, cloudWord{text: shape, start: word.Start, end: word.End, x: used, w: lw, h: lh,
				rot: (lineRandom(seed, float64(i+9)) - 0.5) * 12, hero: i == hero && len(lines) == 1})
			used += lw + gap
			rowH = max(rowH, lh)
		}
	}
	finishRow()
	return out
}

func drawCadenza(p *ui.Painter, r ui.Rect, cloud []cloudWord, pos time.Duration, timed bool, fade, motion float32, primary, accent s.Color) {
	for pass := range 2 {
		for _, word := range cloud {
			active := pos >= word.start && pos < word.end
			if active != (pass == 1) {
				continue
			}
			elapsed := float32((pos - word.start).Seconds())
			arrival := easeOutCubic((elapsed + 0.10) / 0.28)
			glow := float32(0)
			if pos >= word.start {
				glow = 1 - easeOutCubic(float32((pos-word.end).Seconds())/0.52)
			}
			color := primary
			alpha := float32(0.7)
			if timed && pos < word.start {
				alpha = 0.3 + 0.38*arrival
			}
			if motion == 0 {
				alpha = 1
			}
			x := r.X + r.W/2 + word.x + (1-arrival)*word.rot*2*motion
			y := r.Y + r.H/2 + word.y + ((1-arrival)*16-5*easeOutCubic(float32((pos-word.end).Seconds())/1.2))*motion
			scale := 1 + 0.09*glow*motion
			if active {
				color, alpha = accent, 1
				if motion > 0 {
					cx, cy := x+word.w/2, y+word.h/2
					radius := min(max(word.w, word.h)*0.68, word.h*1.5)
					if word.hero || timed {
						p.FillRadialGradient(ui.Rect{X: cx - radius, Y: cy - radius, W: radius * 2, H: radius * 2},
							ui.RadialGradient{Stops: []ui.GradientStop{{Color: accent.Alpha(0.20 * fade)}, {Color: accent.Alpha(0), At: 1}}, Radius: radius}, radius)
					}
				}
			} else if elapsed >= 0 {
				color = primary.Mix(accent, 0.48*glow)
			}
			angle := word.rot * motion * (0.6 + 0.4*float32(math.Cos(float64(clamp01(elapsed/3))*math.Pi)))
			p.Transform(ui.Rotation(angle).Then(ui.Scaling(scale, scale)).Around(x+word.w/2, y+word.h/2), func() {
				p.TextLayout(word.text, x, y, color.Alpha(alpha*fade))
			})
		}
	}
}

package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/player"
)

func (t *clipTimeline) paintTrack(p *ui.Painter, r ui.Rect, pal palette) {
	at, span := t.window()
	if r.W <= 0 || r.H <= clipWaveTop+clipOverview || span <= 0 {
		return
	}
	blue, ink := s.Hex("#347ee3"), s.Hex("#1759ad")
	if pal.dark {
		blue, ink = s.Hex("#599fff"), s.Hex("#a5ceff")
	}
	x := func(pos time.Duration) float32 { return r.X + r.W*float32(float64(pos-at)/float64(span)) }
	// 时间尺和歌词、波形共用原曲坐标，不把视窗左沿当作新零点。
	unit := 100 * time.Millisecond
	for x(at+unit)-r.X < 76 && unit < span {
		unit *= 2
		if unit == 400*time.Millisecond || unit == 4*time.Second || unit == 40*time.Second {
			unit = unit / 4 * 5
		}
	}
	for tick := at - at%unit; tick <= at+span; tick += unit {
		if tick >= at {
			label := clock(tick)
			if unit < time.Second {
				label = shareClipTime(tick)
			}
			lay := p.ShapeText(label, s.Of(s.FontSize(10.5), s.FontFeatures("tnum")), 0)
			p.Text(lay, max(r.X, min(x(tick)-lay.Width/2, r.X+r.W-lay.Width)), r.Y, pal.muted)
		}
		for i := range 10 {
			pos := tick + unit*time.Duration(i)/10
			if pos < at || pos > at+span {
				continue
			}
			h := float32(4)
			if i == 0 {
				h = 8
			}
			p.Line(x(pos), r.Y+23-h, x(pos), r.Y+23, 1, pal.faint.Alpha(.55))
		}
	}
	if !t.hasLyrics() {
		p.Text(p.ShapeText(T("No reliable lyric timing"), s.FontSize(11), 0), r.X+6, r.Y+29, pal.muted)
	} else {
		for i, line := range t.lines {
			start, end, ok := t.lineTime(i)
			if !ok || end <= at || start >= at+span {
				continue
			}
			left, right := max(r.X, x(start)), min(r.X+r.W, x(end))
			bg, fg := pal.press, pal.muted
			if start < t.end && end > t.start {
				bg, fg = blue.Alpha(.23), pal.text
			}
			box := ui.Rect{X: left, Y: r.Y + clipRulerH + 2, W: max(1, right-left-2), H: 22}
			p.Fill(box, bg, 4)
			if t.anchor == i+1 {
				p.Border(box, blue, 1, 4)
			}
			if box.W > 14 {
				p.Clip(box, 4, func() {
					lay := p.ShapeText(line.Text, s.FontSize(11.5), 0)
					p.Text(lay, left+5, box.Y+(box.H-lay.Height)/2, fg)
				})
			}
		}
	}
	wave := ui.Rect{X: r.X, Y: r.Y + clipWaveTop, W: r.W, H: r.H - clipWaveTop - clipOverview - 2}
	p.Fill(wave, pal.sidebar, 5)
	left, right := max(r.X, x(t.start)), min(r.X+r.W, x(t.end))
	if right > left {
		p.Fill(ui.Rect{X: left, Y: wave.Y, W: right - left, H: wave.H}, blue.Alpha(.2), 2)
		for _, y := range []float32{wave.Y, wave.Y + wave.H} {
			p.Line(left, y, right, y, 1, blue)
		}
	}
	for _, beat := range t.beats {
		if beat >= at && beat <= at+span {
			p.Line(x(beat), wave.Y, x(beat), wave.Y+wave.H, 1, pal.muted.Alpha(.48))
		}
	}
	t.paintPeaks(p, wave, at, span, ink, pal.faint)
	if !t.hasWave() {
		label := T("Waveform unavailable")
		if t.loading {
			label = T("Loading waveform…")
		}
		lay := p.ShapeText(label, s.FontSize(12), 0)
		p.Text(lay, wave.Center().X-lay.Width/2, wave.Center().Y-lay.Height/2, pal.muted)
	}
	for _, end := range []bool{false, true} {
		if edge := t.edge(end); edge >= at && edge <= at+span {
			cx := min(r.X+r.W-5, max(r.X+5, x(edge)))
			p.Fill(ui.Rect{X: cx - 5, Y: wave.Y - 1, W: 10, H: wave.H + 2}, blue, 3)
			p.Line(cx, wave.Center().Y-6, cx, wave.Center().Y+6, 2, s.Hex("#ffffff"))
		}
	}
	if t.head >= at && t.head <= at+span {
		cx := x(t.head)
		p.Line(cx, r.Y+18, cx, wave.Y+wave.H+2, 1.5, pal.text)
		p.Fill(ui.Rect{X: cx - 4, Y: r.Y + 14, W: 8, H: 8}, pal.text, 2)
	}
	if d := t.drag; d != nil && (d.kind == "start" || d.kind == "end") {
		edge := t.edge(d.kind == "end")
		lay := p.ShapeText(shareClipTime(edge), s.Of(s.FontSize(12), s.FontWeight(650), s.FontFeatures("tnum")), 0)
		w := lay.Width + 16
		box := ui.Rect{X: min(r.X+r.W-w, max(r.X, x(edge)-w/2)), Y: wave.Y + 4, W: w, H: 23}
		p.Fill(box, pal.text, 4)
		p.Text(lay, box.X+8, box.Y+(box.H-lay.Height)/2, pal.bg)
	}
	all := ui.Rect{X: r.X, Y: r.Y + r.H - clipOverview + 4, W: r.W, H: clipOverview - 6}
	p.Fill(all, pal.sidebar, 4)
	t.paintPeaks(p, all, 0, t.duration, ink, pal.faint)
	box := ui.Rect{X: r.X + r.W*float32(at)/float32(t.duration), Y: all.Y, W: max(2, r.W*float32(span)/float32(t.duration)), H: all.H}
	p.Fill(box, pal.text.Alpha(.08), 3)
	p.Border(box, pal.text, 1.5, 3)
}

func (t *clipTimeline) hasWave() bool {
	return t.duration > 0 && len(t.wave) > 0 && !t.loading && t.waveError == ""
}

// 标签时长可与实际录音不同。超出录音的区间返回空切片，不重复最后一个峰值。
func (t *clipTimeline) waveBin(pos time.Duration) int {
	return int(min(time.Duration(len(t.wave)), max(0, pos/player.ClipPeakInterval)))
}

func (t *clipTimeline) waveTime(bin int) time.Duration {
	return time.Duration(bin) * player.ClipPeakInterval
}

type clipWaveColumns struct {
	source   *float32
	at, span time.Duration
	peaks    []float32
}

// 每份分析结果只读。拖动切点只改变颜色，全曲和局部视窗分别复用列峰值。
func (t *clipTimeline) waveColumns(at, span time.Duration, n int) []float32 {
	c := &t.detail
	if at == 0 && span == t.duration {
		c = &t.overview
	}
	if c.source == &t.wave[0] && c.at == at && c.span == span && len(c.peaks) == n {
		return c.peaks
	}
	c.source, c.at, c.span = &t.wave[0], at, span
	if cap(c.peaks) < n {
		c.peaks = make([]float32, n)
	}
	c.peaks = c.peaks[:n]
	for i := range n {
		pos := at + span*time.Duration(i)/time.Duration(n)
		lo := t.waveBin(pos)
		hi := min(len(t.wave), max(lo+1, t.waveBin(at+span*time.Duration(i+1)/time.Duration(n))))
		var peak float32
		for _, v := range t.wave[lo:hi] {
			peak = max(peak, v)
		}
		c.peaks[i] = peak
	}
	return c.peaks
}

// 每列取覆盖区间的真实最大峰值；没有数据或完全静音时不补柱子。
func (t *clipTimeline) paintPeaks(p *ui.Painter, r ui.Rect, at, span time.Duration, selected, normal s.Color) {
	if !t.hasWave() {
		return
	}
	n := max(1, int(r.W/2.5))
	for i, peak := range t.waveColumns(at, span, n) {
		if !(peak > 0) {
			continue
		}
		pos := at + span*time.Duration(i)/time.Duration(n)
		color := normal
		if pos >= t.start && pos < t.end {
			color = selected
		}
		cx := r.X + r.W*(float32(i)+.5)/float32(n)
		h := min(1, peak) * (r.H - 5) / 2
		p.Line(cx, r.Center().Y-h, cx, r.Center().Y+h, 1.25, color)
	}
}

package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	clipRulerH   = 24
	clipWaveTop  = 52
	clipOverview = 28
)

func (t *clipTimeline) window() (time.Duration, time.Duration) {
	if t.duration <= 0 {
		return 0, 0
	}
	span := t.span
	if span <= 0 {
		return 0, t.duration
	}
	span = min(t.duration, span)
	return max(0, min(t.viewAt, t.duration-span)), span
}

func (t *clipTimeline) zoom(span time.Duration, anchor float32) {
	at, old := t.window()
	if old <= 0 || t.drag != nil {
		return
	}
	t.span = min(t.duration, max(time.Second, span))
	// 保持指向的原曲时间不变，只有遇到曲首、曲尾才平移。
	t.viewAt = at + time.Duration(float64(old-t.span)*float64(clamp01(anchor)))
	t.viewAt, _ = t.window()
	t.redraw()
}

func (t *clipTimeline) fit() {
	length := t.end - t.start
	if length <= 0 || t.duration <= 0 {
		return
	}
	t.span = min(t.duration, max(time.Second, length+length/4))
	t.viewAt = t.start - (t.span-length)/2
	t.viewAt, _ = t.window()
	t.redraw()
}

func (t *clipTimeline) reveal(pos time.Duration) {
	at, span := t.window()
	if t.drag == nil && (pos < at || pos > at+span) {
		t.viewAt = pos - span/2
		t.viewAt, _ = t.window()
	}
}

func (t *clipTimeline) lineAt(pos time.Duration) int {
	for i := len(t.lines) - 1; i >= 0; i-- {
		if start, end, ok := t.lineTime(i); ok && start <= pos && pos < end {
			return i
		}
	}
	return -1
}

func (t *clipTimeline) snap(at, radius time.Duration) time.Duration {
	if t.unsnapped || !t.reliable {
		return at
	}
	nearest, distance := at, min(radius, 250*time.Millisecond)
	for i := range t.lines {
		if start, end, ok := t.lineTime(i); ok {
			for _, edge := range [...]time.Duration{start, end} {
				if d := (at - edge).Abs(); d <= distance {
					nearest, distance = edge, d
				}
			}
		}
	}
	return nearest
}

type clipDrag struct {
	kind     string
	x        float32
	at, span time.Duration
	before   clipEdit
	line     int
	moved    bool
}

func (t *clipTimeline) beginDrag(x, y, width, height float32, extend bool) {
	at, span := t.window()
	d := &clipDrag{x: x, at: at, span: span, before: t.edit(), line: -1}
	t.drag = d
	pos := at + time.Duration(float64(span)*float64(clamp01(x/width)))
	switch {
	case y >= height-clipOverview:
		d.kind = "view"
		pos = time.Duration(float64(t.duration) * float64(clamp01(x/width)))
		if pos < at || pos > at+span {
			d.at = max(0, min(t.duration-span, pos-span/2))
			t.viewAt = d.at
			t.redraw()
		}
	case y < clipRulerH:
		d.kind = "seek"
		t.seek(pos.Round(time.Millisecond))
	case y < clipWaveTop:
		d.kind, d.line = "line", t.lineAt(pos)
		if d.line >= 0 {
			t.locateLine(d.line, extend)
		}
	default:
		// 只命中当前视窗内的手柄；短选区两柄重叠时取更近的一端。
		radius := time.Duration(float64(span) * 9 / float64(width))
		for _, right := range []bool{false, true} {
			edge := t.edge(right)
			if dist := (edge - pos).Abs(); edge >= at && edge <= at+span && dist <= radius {
				radius, d.kind = dist, "start"
				if right {
					d.kind = "end"
				}
			}
		}
		if d.kind == "" {
			d.kind = "seek"
			if pos >= t.start && pos < t.end {
				d.kind = "pan"
			} else {
				t.seek(pos.Round(time.Millisecond))
			}
		}
		t.redraw()
	}
}

func (t *clipTimeline) trackPointer(ev ui.PointerEvent, width, height float32) {
	if ev.Button != 0 || width <= 0 || t.duration <= 0 {
		return
	}
	if ev.Kind == ui.PointerPress {
		t.beginDrag(ev.X, ev.Y, width, height, ev.Mods&ui.Shift != 0)
		return
	}
	d := t.drag
	if d == nil {
		return
	}
	if ev.Kind == ui.PointerCancel {
		t.drag = nil
		if d.before != t.edit() {
			t.restore(d.before)
		}
		t.changed()
		return
	}
	// 每帧都从按下时的区间计算，越界后拖回不会改变长度或积累取整误差。
	dx := float64(ev.X-d.x) / float64(width)
	delta := time.Duration(dx * float64(d.span)).Round(time.Millisecond)
	pos := d.at + time.Duration(float64(d.span)*float64(clamp01(ev.X/width)))
	d.moved = d.moved || math.Abs(float64(ev.X-d.x)) >= 4
	switch d.kind {
	case "seek":
		t.seek(pos.Round(time.Millisecond))
	case "line":
		if i := t.lineAt(pos); d.line >= 0 && i >= 0 && i != d.line {
			d.line = i
			t.locateLine(i, true)
		}
	case "pan":
		if d.moved {
			delta = max(-d.before.start, min(delta, t.duration-d.before.end))
			t.setRange(d.before.start+delta, d.before.end+delta)
			if t.video {
				t.seek(pos)
			}
		} else if ev.Kind == ui.PointerRelease {
			t.seek(pos.Round(time.Millisecond))
		}
	case "start", "end":
		if delta != 0 || d.moved || t.edit() != d.before {
			right := d.kind == "end"
			radius := time.Duration(float64(d.span) * 8 / float64(width))
			edge := max(0, min(d.before.end-t.minimum(), t.snap(d.before.start+delta, radius)))
			if right {
				edge = min(t.duration, max(d.before.start+t.minimum(), t.snap(d.before.end+delta, radius)))
			}
			if t.setEdge(right, edge) && t.video {
				t.seek(edge)
			}
		}
	case "view":
		t.viewAt = max(0, min(t.duration-d.span, d.at+time.Duration(dx*float64(t.duration))))
		t.redraw()
	}
	if ev.Kind == ui.PointerRelease {
		t.drag = nil
		t.remember(d.before)
		t.redraw()
	}
}

func (t *clipTimeline) stepHead(n int) {
	at := min(t.duration, max(0, t.stepped(0, t.head, n)))
	t.reveal(at)
	t.seek(at)
}

func (t *clipTimeline) trackKey(k ui.KeyEvent) bool {
	if t.drag != nil {
		return false
	}
	switch {
	case k.Mods == 0 && k.Key == ui.KeySpace:
		if !k.Repeat {
			t.listen(0)
		}
	case k.Mods == 0 && (k.Key == ui.KeyI || k.Key == ui.KeyO):
		t.setEdge(k.Key == ui.KeyO, t.head)
	case k.Mods&^ui.Shift == 0 && (k.Key == ui.KeyLeft || k.Key == ui.KeyRight):
		n := 1
		if k.Key == ui.KeyLeft {
			n = -1
		}
		if k.Mods == ui.Shift {
			n *= 10
		}
		t.stepHead(n)
	case k.Mods&^ui.Shift == ui.Ctrl && k.Key == ui.KeyZ:
		t.history(k.Mods&ui.Shift != 0)
	default:
		return false
	}
	return true
}

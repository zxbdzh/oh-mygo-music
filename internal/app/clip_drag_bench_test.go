package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// 两小时录音拖动选区时，主波形和概览都需要重绘，不能每帧重新聚合整首歌。
func BenchmarkClipTimelineDrag(b *testing.B) {
	a := newTestApp()
	c := &clipTimeline{duration: 2 * time.Hour, start: 30 * time.Minute, end: 90 * time.Minute, wave: make([]float32, 720000)}
	for i := range c.wave {
		c.wave[i] = float32(i%97) / 96
	}
	tt := ui.NewTester(func() { a.clipTimelineView(c, 840, 218) }, 880, 580)
	settled(tt)
	r, ok := tt.Find(T("Clip timeline"))
	if !ok {
		b.Fatal("missing timeline")
	}
	p := ui.Point{X: r.X + r.W/4, Y: r.Y + clipWaveTop + 8}
	tt.Press(p, 0)
	if c.drag == nil || c.drag.kind != "start" {
		b.Fatal("missed start handle")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		tt.MoveTo(ui.Point{X: p.X + 12 + float32(i%90), Y: p.Y})
	}
	b.StopTimer()
	if c.start <= 30*time.Minute {
		b.Fatal("drag did not move selection")
	}
}

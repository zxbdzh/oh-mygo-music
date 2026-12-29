package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 同一份待播在矮窗少占一行，在宽窗多展示一首，缩放不改顺序或打开抽屉。
func TestFocusAdaptiveQueue(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	a.pl.Cue(tracks)
	a.route = route{page: pageHome, src: a.id}
	tt := ui.NewTester(a.view, 880, 580)
	var width float32
	for _, tc := range []struct {
		w, h float32
		n    int
		name string
	}{{880, 580, 2, "queue-small"}, {1120, 720, 3, "queue-normal"}, {1380, 850, 4, "queue-wide"}} {
		tt.MoveTo(ui.Point{X: 2, Y: 2})
		tt.Resize(tc.w, tc.h)
		settled(tt)
		captureHint(t, tt, barButtonBounds(t, tt, T("Queue")).Center(), tc.name)
		tip, ok := tt.AccessByRole(ui.RoleTooltip, "")
		if !ok || tip.Bounds.W <= width || tip.Bounds.X < 0 || tip.Bounds.X+tip.Bounds.W > tc.w || tip.Bounds.Y < 0 || tip.Bounds.Y+tip.Bounds.H > tc.h {
			t.Fatalf("%s: tooltip bounds %+v after width %v", tc.name, tip.Bounds, width)
		}
		width = tip.Bounds.W
		if !tt.HasText(tracks[tc.n].Name) || tt.HasText(tracks[tc.n+1].Name) || a.queueOpen.Peek() || a.pl.Current().ID != tracks[0].ID {
			t.Fatalf("%s: wrong preview depth or playback changed", tc.name)
		}
	}
}

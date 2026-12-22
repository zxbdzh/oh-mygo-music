package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 长说明在窄窗给操作让位，缩放前后都能点到同一个控件。
func TestSettingsRowStacksControlWhenNarrow(t *testing.T) {
	clicks := 0
	tt := ui.NewTester(func() {
		settingsRowView(paletteFor(ui.Current().Theme()), "Loudness", "Adjust each song's volume by what its plugin measured of it, for them to sound as loud as each other", func() {
			ui.Button("Reset").OnClick(func() { clicks++ })
		})
	}, 1200, 600)
	for i, w := range []float32{1200, 620, 1200} {
		tt.Resize(w, 600)
		settled(tt)
		label, ok := tt.Find("Loudness")
		button, found := tt.Find("Reset")
		if !ok || !found || button.X+button.W > w || (button.X >= label.X+label.W) != (w == 1200) {
			t.Fatalf("width %v: label %+v, button %+v", w, label, button)
		}
		clickShortcut(t, tt, "Reset")
		if clicks != i+1 {
			t.Fatalf("width %v: reset did not respond", w)
		}
	}
}

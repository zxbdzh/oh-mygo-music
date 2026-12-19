package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 在设置里换分类只换右侧内容，整页不再先暗一下再亮回来。
func TestSettingsSectionSwitchKeepsPageOpaque(t *testing.T) {
	a := newTestApp()
	a.openSettings()
	tt := ui.NewTester(a.view, 1100, 760)
	settled(tt)
	clickShortcut(t, tt, T("Playback"))
	tt.Frame()
	if a.route.id != "playback" {
		t.Fatalf("section did not open: %+v", a.route)
	}
	if got := a.browseMotion.opacity.Peek(); got != 1 {
		t.Fatalf("section switch dimmed the page: opacity %v", got)
	}
	clickShortcut(t, tt, T("Back"))
	tt.Frame()
	if got := a.browseMotion.opacity.Peek(); got != 1 {
		t.Fatalf("going back between sections dimmed the page: opacity %v", got)
	}
}

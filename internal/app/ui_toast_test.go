package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 点提示条的 ✕ 只关掉这一条：队列保持新顺序，撤销回调不执行。
func TestToastCloseButtonDismissesWithoutUndo(t *testing.T) {
	a := editTestApp()
	tracks := sourced(song("one", "Red"), song("two", "Blue"), song("three", "Green"))
	a.playlists["10"].Tracks = tracks
	previous := &playSource{title: "Old list"}
	a.playSource = previous
	a.pl.Cue(sourced(song("current", "Current song"), song("later", "Next song")))
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click("Blue"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	assertUpcomingIDs(t, a, []string{"one", "two", "three"})
	title := Tf("Playing %s in order", "通勤")
	if !tt.HasText(title) {
		t.Fatalf("提示条没有出现：%q", tt.Texts())
	}
	if err := tt.Click(T("Close")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if tt.HasText(title) {
		t.Fatalf("点了 ✕ 提示条还在：%q", tt.Texts())
	}
	assertUpcomingIDs(t, a, []string{"one", "two", "three"})
	if a.playSource == previous {
		t.Fatal("点 ✕ 触发了撤销")
	}
}

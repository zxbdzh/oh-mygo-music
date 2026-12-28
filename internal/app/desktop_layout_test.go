package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/i18n"
)

// 拖排只在松手后落盘；隐藏入口仍能从更多页面打开，重置不改变队列。
func TestDesktopLayoutControls(t *testing.T) {
	a, songs := navigationApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.pl.Cue(songs[:2])
	a.settingsPage = "layout"
	a.openSettings()
	tt := ui.NewTester(a.view, 1100, 760)
	settled(tt)
	click := func(name string) { clickShortcut(t, tt, name); settled(tt) }
	click(Tf("Show: %s", T("Recently Played")))
	click(T("Playback bar"))
	from := tabPoint(t, tt, Tf("Reorder: %s", T("Queue")))
	to := tabPoint(t, tt, Tf("Reorder: %s", T("Lyrics")))
	tt.Press(from, 0)
	tt.MoveTo(to)
	settled(tt)
	if a.settings.Layout.Order != nil {
		t.Fatal("drag persisted before release")
	}
	tt.Release(to)
	settled(tt)
	data, err := os.ReadFile(a.settings.path)
	var saved settings
	if err != nil || json.Unmarshal(data, &saved) != nil || !saved.Layout.Hidden["recent"] || saved.Layout.order(barKeys)[0] != "queue" {
		t.Fatalf("layout not saved: %+v, %v", saved.Layout, err)
	}
	click(T("Back to Home"))
	if _, visible := tt.Find(T("Recently Played")); visible {
		t.Fatal("hidden page still in main list")
	}
	if tabPoint(t, tt, T("Queue")).X >= tabPoint(t, tt, T("Lyrics")).X {
		t.Fatal("bar ignored saved order")
	}
	click(T("More pages"))
	click(T("Recently Played"))
	if a.route.page != pageRecent {
		t.Fatal("hidden page unreachable")
	}
	a.open(route{page: pageSettings, id: "layout"})
	settled(tt)
	click(T("Reset layout"))
	if a.settings.Layout.Hidden != nil || a.settings.Layout.Order != nil || len(a.pl.Queue()) != 2 {
		t.Fatal("reset lost queue or kept custom layout")
	}
}

// 无队列时留在首页，恢复上次的封面墙时不能自动播放。
func TestDesktopLayoutStartup(t *testing.T) {
	a, songs := navigationApp()
	a.settings.Layout.Start = "playing"
	a.openStartupPage()
	if a.nowPlaying.Peek() {
		t.Fatal("empty player opened")
	}
	a.pl.Cue(songs[:2])
	a.openStartupPage()
	if !a.nowPlaying.Peek() || a.lastDesktopPage() != "playing" {
		t.Fatal("did not open song")
	}
	a.nowPlaying.Set(false)
	a.settings.Layout.Start, a.settings.LastPage = "last", "wall"
	a.openStartupPage()
	if a.lastDesktopPage() != "wall" || a.pl.Playing() || a.pl.Current().ID != songs[0].ID {
		t.Fatal("wall did not preserve paused session")
	}
}

// 最小窗口查看两种布局设置。
func TestDesktopLayoutFrames(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.Language())
	i18n.SetLanguage(i18n.Chinese)
	a := newTestApp()
	a.settingsPage = "layout"
	a.openSettings()
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "layout-sidebar.png", tt.Image())
	clickShortcut(t, tt, T("Playback bar"))
	settled(tt)
	saveFrame(t, dir, "layout-bar.png", tt.Image())
}

package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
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

// 主动显示电台后应能直接进入，不再经过“更多页面”。
func TestSidebarExplicitStation(t *testing.T) {
	a := newTestApp()
	a.settings.Layout.Hidden = map[string]bool{"stations": false}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickShortcut(t, tt, T("Radio"))
	if a.route.page != pageStations {
		t.Fatal("explicit station shortcut did not open the source's radio")
	}
}

// 880×580 首屏不滚动即可点第三张个人歌单，避免被侧栏工具区遮住。
func TestCompactSidebarShowsThreePlaylists(t *testing.T) {
	a, _ := navigationApp()
	a.home = &music.Browse{Sections: []music.Section{{Title: "New", Tracks: []music.Track{song("t", "Tune")}}}}
	addOther(a)
	for i := 0; i < 5; i++ {
		a.mine = append(a.mine, music.Playlist{ID: fmt.Sprint(i), Name: fmt.Sprintf("Sidebar list %d", i+1), Mine: true})
	}
	a.playlists["2"] = &a.mine[2]
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	third, ok := tt.Find(a.mine[2].Name)
	tools, _ := tt.Find(T("Downloads"))
	if !ok || third.X >= narrowNavWidth || third.Y+third.H > tools.Y {
		t.Fatalf("third playlist outside sidebar: %+v, tools at %+v", third, tools)
	}
	clickShortcut(t, tt, a.mine[2].Name)
	if a.route.page != pagePlaylist || a.route.id != "2" {
		t.Fatalf("opened %+v instead of third playlist", a.route)
	}
}

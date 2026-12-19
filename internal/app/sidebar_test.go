package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 切页首帧就要覆盖原来的歌单缩略图；以前侧栏重建后要等一帧才知道它可见。
func TestSidebarCoverSurvivesNavigation(t *testing.T) {
	a := newTestApp()
	a.mine = []music.Playlist{{ID: "one", Name: "通勤", ImageURL: "cover:one", Mine: true}}
	art := coverImage(lightPalette.text, lightPalette.text)
	giveCover(a, "cover:one", art)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	row, ok := tt.Find("通勤")
	if !ok {
		t.Fatal("playlist not in sidebar")
	}
	x, y := int(row.X)+18, int(row.Center().Y)
	cover := art.RGBAAt(0, 0)
	if got := tt.Image().RGBAAt(x, y); got != cover {
		t.Fatalf("playlist cover missing before navigation: %v", got)
	}
	if err := tt.Click(T("Recently Played")); err != nil {
		t.Fatal(err)
	}
	if got := tt.Image().RGBAAt(x, y); a.route.page != pageRecent || got != cover {
		t.Fatalf("first frame on %v: playlist cover changed from %v to %v", a.route.page, cover, got)
	}
}

// 相邻入口之间的竖线原来在新行布局前计算偏移，首帧会跳到两行之外。
func TestSidebarMarkerStaysBetweenRows(t *testing.T) {
	a := newTestApp()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	home := tabPoint(t, tt, T("Home"))
	recent := tabPoint(t, tt, T("Recently Played"))
	tt.ClickAt(recent)
	for range 3 {
		if y := a.navMark.Center().Y; y < home.Y || y > recent.Y {
			t.Fatalf("marker jumped outside %v..%v to %v", home.Y, recent.Y, y)
		}
		tt.Frame()
	}
	// 动画中途反向点击，从屏幕上当前的位置回去，不能先跳到原目标。
	mid := a.navMark.Center().Y
	tt.ClickAt(home)
	if y := a.navMark.Center().Y; y < home.Y || y > mid {
		t.Fatalf("marker reversed from %v, got %v", mid, y)
	}
	tt.SetDark(true)
	settled(tt)
	tt.ClickAt(recent)
	if y := a.navMark.Center().Y; y <= home.Y || y >= recent.Y {
		t.Fatalf("theme switch lost the slide: %v", y)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.ClickAt(home)
	if y := a.navMark.Center().Y; y != home.Y {
		t.Fatalf("reduced motion did not settle at %v: %v", home.Y, y)
	}
}

// 普通滚轮曾在停手后继续滑过几行；连滚要跟上，反向时从眼前的位置立即折返。
func TestSidebarWheelFollowsInput(t *testing.T) {
	a := editTestApp()
	for i := range 20 {
		id := fmt.Sprint(100 + i)
		a.mine = append(a.mine, music.Playlist{ID: id, Name: id, Mine: true})
	}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	p := ui.Point{X: 80, Y: 280}
	const step float32 = 99 // Windows 默认每格三行。
	for range 4 {
		tt.Wheel(p, 0, step, false, 0)
	}
	y := a.navScroll.Y()
	if y < 3*step || y > 4*step {
		t.Fatalf("four notches left the sidebar at %.1f, want less than one notch of lag", y)
	}
	tt.Wheel(p, 0, -step, false, 0)
	if got := a.navScroll.Y(); got > y-step/2 {
		t.Fatalf("wheel reversal lagged: %.1f -> %.1f", y, got)
	}
	for range 4 {
		tt.Frame()
	}
	if got := a.navScroll.Y(); abs32(got-(y-step)) > 0.01 {
		t.Fatalf("sidebar kept drifting: got %.1f, want %.1f", got, y-step)
	}

	// 触控板接管后再滚一格，不能沿用上一次滚轮的目标。
	tt.Scroll(p, 0, 17)
	tt.Wheel(p, 0, step, false, 0)
	settled(tt)
	if got := a.navScroll.Y(); abs32(got-(y+17)) > 0.01 {
		t.Fatalf("wheel lost the touchpad offset: got %.1f, want %.1f", got, y+17)
	}
}

// 长歌单把常用入口滚出后，吸顶的选择器仍能直接切换音源，不能点穿到下方歌单。
func TestSidebarStickySource(t *testing.T) {
	a := editTestApp()
	_, other := addOther(a)
	for i := range 50 {
		id := fmt.Sprint(100 + i)
		a.mine = append(a.mine, music.Playlist{ID: id, Name: id, Mine: true})
	}
	a.playlists["149"] = &a.mine[len(a.mine)-1]
	original := a.library
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	before, _ := tt.Find(T("Switch Music Source"))
	tt.Scroll(ui.Point{X: 80, Y: 300}, 0, 2000)
	settled(tt)
	pinned, ok := tt.Find(T("Switch Music Source"))
	if !ok || pinned.Y >= before.Y || pinned.Y < 0 {
		t.Fatalf("source did not stick above the playlists: %+v -> %+v", before, pinned)
	}
	offset := a.navScroll.Y()
	chooseSource(t, tt, other.name())
	if a.library != other || a.route.page != pageHome {
		t.Fatalf("click reached the playlist behind the picker: %+v", a.route)
	}
	chooseSource(t, tt, original.name())
	settled(tt)
	if a.library != original || a.navScroll.Y() != offset {
		t.Fatalf("lost sidebar position on switch back: %v -> %v", offset, a.navScroll.Y())
	}
	clickShortcut(t, tt, "149")
	if a.route.page != pagePlaylist || a.route.id != "149" {
		t.Fatalf("clicking the last playlist opened %+v", a.route)
	}
}

// 从主区打开靠后的歌单时，小窗也应露出选中行，手动滚动后刷新不能把它拉回来。
func TestSidebarPlaylistRevealAndScroll(t *testing.T) {
	a := editTestApp()
	for i := 0; i < 20; i++ {
		id := fmt.Sprint(100 + i)
		a.mine = append(a.mine, music.Playlist{ID: id, Name: id, Mine: true})
	}
	a.playlists["20"] = &a.saved[0]
	a.playlists["11"] = &a.mine[1]
	a.mine[1].ImageURL = "cover:11"
	giveCover(a, "cover:11", coverImage(lightPalette.text, lightPalette.bg))
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	a.open(route{page: pagePlaylist, id: "20"})
	settled(tt)
	selected, ok := tt.Find("飙升榜")
	tools, _ := tt.Find("Downloads")
	source, _ := tt.Find("Switch Music Source")
	if !ok || selected.X >= navWidth(880) || selected.Y < source.Y+source.H || selected.Y+selected.H > tools.Y {
		t.Fatalf("selected playlist out of reach: %+v above %+v", selected, tools)
	}

	// 从列表底部重新打开靠前的歌单，不能只滚到吸顶选择器背后。
	a.back()
	settled(tt)
	first, ok := tt.Find("通勤")
	source, _ = tt.Find("Switch Music Source")
	if !ok || first.X >= navWidth(880) || first.Y < source.Y+source.H || first.Y+first.H > tools.Y {
		t.Fatalf("playlist covered on return: %+v, picker %+v", first, source)
	}

	a.goForward()
	settled(tt)
	tt.Resize(1200, 800)
	tt.Scroll(ui.Point{X: 80, Y: 300}, 0, -2000)
	settled(tt)
	bump(a.pageRev)
	settled(tt)
	row, ok := tt.Find("睡前")
	if !ok || a.navScroll.Y() != 0 {
		t.Fatal("refresh moved the sidebar away from the first playlists")
	}
	tt.ClickAt(ui.Point{X: row.X + 18, Y: row.Y + row.H/2})
	settled(tt)
	if a.route.page != pagePlaylist || a.route.id != "11" {
		t.Fatalf("clicking the cover opened %+v", a.route)
	}
}

// Each playlist header hides only its own rows without changing the page
// or queue, and Enter restores their navigation.
func TestSidebarPlaylistCollapse(t *testing.T) {
	for _, tc := range []struct {
		name, header, row, other string
		playlist                 string
	}{
		{"mine", "My Playlists", "睡前", "飙升榜", "11"},
		{"saved", "Saved Playlists", "飙升榜", "睡前", "20"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := editTestApp()
			a.playlists[tc.playlist] = &music.Playlist{ID: tc.playlist, Name: tc.row}
			a.pl.Cue(a.playlists["10"].Tracks)
			before := a.route
			tt := ui.NewTester(a.view, 1200, 800)
			tt.Frame()

			if err := tt.Click(tc.header); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if _, ok := tt.Find(tc.row); ok {
				t.Error("the collapsed section still builds its playlist rows")
			}
			if _, ok := tt.Find(tc.other); !ok {
				t.Error("collapsing one section hid the other section's rows")
			}
			if a.route != before || len(a.pl.Queue()) != 2 || len(a.mine) != 2 || len(a.saved) != 1 {
				t.Error("collapsing the section changed the page, queue or playlists")
			}

			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if err := tt.Click(tc.row); err != nil {
				t.Fatalf("the restored playlist cannot be opened: %v", err)
			}
			tt.Frame()
			if a.route != (route{page: pagePlaylist, src: "fake", id: tc.playlist}) {
				t.Errorf("opened %+v, want playlist %s", a.route, tc.playlist)
			}
		})
	}
}

// The plus still opens the naming dialog with both sections collapsed, without expanding either one.
func TestNewPlaylistInCollapsedSidebar(t *testing.T) {
	a := editTestApp()
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	for _, header := range []string{"My Playlists", "Saved Playlists"} {
		if err := tt.Click(header); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if !a.mineCollapsed || !a.savedCollapsed {
		t.Fatal("the sections did not collapse independently")
	}
	if err := tt.Click("New Playlist"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.naming.open.Get() {
		t.Error("the plus did not open the naming dialog")
	}
	if !a.mineCollapsed || !a.savedCollapsed {
		t.Error("the plus also toggled a playlist section")
	}
}

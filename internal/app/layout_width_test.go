package app

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// resizableApp 是一个把设置写在临时目录里的应用，用来核对拖动宽度存下来了。
func resizableApp(t *testing.T) *app {
	t.Helper()
	userDataPath, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mygo.App.SetPath(mygo.PathUserData, dir)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, userDataPath) })
	path, err := settingsPath()
	if err != nil {
		t.Fatal(err)
	}
	a := newTestApp()
	a.settings.path = path
	return a
}

// dragHandle 把标签为 label 的把手从中间拖 dx（负数是往左），然后松手。
func dragHandle(t *testing.T, tt *ui.Tester, label string, dx float32) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("no handle labeled %q", label)
	}
	from := r.Center()
	tt.PressButton(from, 0, 1)
	tt.MoveTo(ui.Point{X: from.X + dx, Y: from.Y})
	tt.ReleaseButton(ui.Point{X: from.X + dx, Y: from.Y}, 0)
	settled(tt)
}

// 拖侧栏右边缘把侧栏拖宽：正文跟着让位，宽度存进设置，重开窗口仍是这个宽度。
func TestSidebarResizeHandleKeepsDraggedWidth(t *testing.T) {
	a := resizableApp(t)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	// 没拖过时宽度和以前一样。
	if got := a.sidebarWidth(1200); got != sidebarWidth {
		t.Fatalf("sidebar starts at %v, want the default %d", got, sidebarWidth)
	}
	before, ok := tt.Find(T("Search"))
	if !ok {
		t.Fatal("no search field to check the page against")
	}
	first, ok := tt.Find(T("Resize sidebar"))
	if !ok {
		t.Fatal("no sidebar resize handle in a wide window")
	}
	dragHandle(t, tt, T("Resize sidebar"), 80)
	if got := a.sidebarWidth(1200); got != sidebarWidth+80 {
		t.Fatalf("sidebar width %v after the drag, want %d", got, sidebarWidth+80)
	}
	// 正文从主区左缘开始，侧栏宽了它就右移同样的距离。
	if after, ok := tt.Find(T("Search")); !ok || after.X != before.X+80 {
		t.Fatalf("page at %v after the drag, want %v", after.X, before.X+80)
	}
	if saved := loadSettings().SidebarWidth; saved != sidebarWidth+80 {
		t.Fatalf("saved sidebar width %v, want %d", saved, sidebarWidth+80)
	}
	// 重开窗口按存下的宽度排版，不再回到默认。
	reopened := newTestApp()
	reopened.settings = loadSettings()
	again := ui.NewTester(reopened.view, 1200, 800)
	settled(again)
	if got := reopened.sidebarWidth(1200); got != sidebarWidth+80 {
		t.Fatalf("sidebar width %v after reopening, want %d", got, sidebarWidth+80)
	}
	handle, ok := again.Find(T("Resize sidebar"))
	if !ok || handle.Center().X != first.Center().X+80 {
		t.Fatalf("handle at %v after reopening, want it on the widened edge %v", handle.Center().X, first.Center().X+80)
	}
}

// 侧栏拖到上下限就停：最宽到 sidebarMaxWidth，往回拖也不比默认窄。
func TestSidebarResizeStopsAtLimits(t *testing.T) {
	a := resizableApp(t)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	dragHandle(t, tt, T("Resize sidebar"), 2000)
	if got := a.sidebarWidth(1200); got != sidebarMaxWidth {
		t.Fatalf("sidebar dragged to %v, want the %d limit", got, sidebarMaxWidth)
	}
	dragHandle(t, tt, T("Resize sidebar"), -2000)
	if got := a.sidebarWidth(1200); got != sidebarWidth {
		t.Fatalf("sidebar dragged back to %v, want the default %d", got, sidebarWidth)
	}
}

// 窄窗的侧栏宽度由断点决定：把手不出现，存下的宽度也不参与。
func TestSidebarResizeHiddenInNarrowWindow(t *testing.T) {
	a := resizableApp(t)
	a.settings.SidebarWidth = 300
	tt := ui.NewTester(a.view, 1000, 700)
	settled(tt)
	if _, ok := tt.Find(T("Resize sidebar")); ok {
		t.Fatal("a narrow window has no sidebar resize handle")
	}
	if got := a.sidebarWidth(1000); got != navWidth(1000) {
		t.Fatalf("narrow sidebar width %v, want the breakpoint's %v", got, navWidth(1000))
	}
	// 宽回来还是拖宽时的宽度。
	tt.Resize(1200, 800)
	settled(tt)
	if _, ok := tt.Find(T("Resize sidebar")); !ok {
		t.Fatal("the handle is back in a wide window")
	}
	if got := a.sidebarWidth(1200); got != 300 {
		t.Fatalf("sidebar width %v back in a wide window, want 300", got)
	}
}

// 拖播放页右栏的左边缘把它拖宽：右栏跟着变宽，宽度存进设置。
func TestRailResizeHandleKeepsDraggedWidth(t *testing.T) {
	a := resizableApp(t)
	a.pl.Cue(framesTracks(a))
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	clickPlaying(t, tt, "Up Next")
	// 没拖过时右栏还是按窗口算的宽度。
	if got := a.railWidth(1180); got != queueDrawerWidth(1180) {
		t.Fatalf("rail starts at %v, want the default %v", got, queueDrawerWidth(1180))
	}
	from, ok := tt.Find(T("Resize now playing panel"))
	if !ok {
		t.Fatal("no rail resize handle while the drawer is open")
	}
	dragHandle(t, tt, T("Resize now playing panel"), -90)
	want := queueDrawerWidth(1180) + 90
	if got := a.railWidth(1180); got != want {
		t.Fatalf("rail width %v after the drag, want %v", got, want)
	}
	if saved := loadSettings().RailWidth; saved != float64(want) {
		t.Fatalf("saved rail width %v, want %v", saved, want)
	}
	// 右栏的左缘和把手一起左移同样的距离。
	if to, ok := tt.Find(T("Resize now playing panel")); !ok || to.Center().X != from.Center().X-90 {
		t.Fatalf("handle at %v after the drag, want %v", to.Center().X, from.Center().X-90)
	}
}

// 右栏拖到极限就停：最宽到 railMaxWidth，最窄到 railMinWidth。
func TestRailResizeStopsAtLimits(t *testing.T) {
	a := resizableApp(t)
	a.pl.Cue(framesTracks(a))
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	clickPlaying(t, tt, "Up Next")
	dragHandle(t, tt, T("Resize now playing panel"), -2000)
	if saved := loadSettings().RailWidth; saved != railMaxWidth {
		t.Fatalf("rail dragged to %v, want the %d limit", saved, railMaxWidth)
	}
	dragHandle(t, tt, T("Resize now playing panel"), 2000)
	if saved := loadSettings().RailWidth; saved != railMinWidth {
		t.Fatalf("rail dragged back to %v, want the %d limit", saved, railMinWidth)
	}
}

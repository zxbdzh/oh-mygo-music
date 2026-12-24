package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// flyApp 停在「全部歌单」页：一张带封面的歌单卡，详情页已加载。
func flyApp() *app {
	a := newTestApp()
	pl := music.Playlist{ID: "p1", Name: "Mygo", ImageURL: "https://x/p1.jpg", TrackCount: 2}
	a.mine = []music.Playlist{pl}
	a.playlists["p1"] = &pl
	a.route = route{page: pagePlaylists, src: a.library.id}
	return a
}

// flyCardRect 找页面里的那张歌单卡：侧栏有同名入口，取正文里面积最大的同名元素。
func flyCardRect(t *testing.T, tt *ui.Tester, a *app) ui.Rect {
	t.Helper()
	body := a.flyBody.Bounds()
	var card ui.Rect
	for _, n := range tt.AccessAll() {
		if n.Name == "Mygo" && n.Bounds.X >= body.X && n.Bounds.W*n.Bounds.H > card.W*card.H {
			card = n.Bounds
		}
	}
	if card.W == 0 {
		t.Fatal("no playlist card in the page")
	}
	return card
}

// flyNear 报告两个矩形各边相差不超过 tol。
func flyNear(a, b ui.Rect, tol float32) bool {
	return abs32(a.X-b.X) <= tol && abs32(a.Y-b.Y) <= tol && abs32(a.W-b.W) <= tol && abs32(a.H-b.H) <= tol
}

// flyArt 取卡片上封面的矩形：封面在卡片顶部，宽等于卡片宽。
func flyArt(card ui.Rect) ui.Rect { return ui.Rect{X: card.X, Y: card.Y, W: card.W, H: card.W} }

// flyAlong 报告 r 在 from 到 to 的直线上的位置：0 是起点，1 是终点；偏离直线超过 tol 时返回 -1。
func flyAlong(r, from, to ui.Rect, tol float32) float32 {
	dx, dy := to.Center().X-from.Center().X, to.Center().Y-from.Center().Y
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return -1
	}
	k := ((r.Center().X-from.Center().X)*dx + (r.Center().Y-from.Center().Y)*dy) / l2
	if abs32(r.Center().X-(from.Center().X+dx*k)) > tol || abs32(r.Center().Y-(from.Center().Y+dy*k)) > tol {
		return -1
	}
	return k
}

// 点歌单卡，封面沿直线从卡片滑到详情页头图，落地后浮层撤掉。
func TestCoverFliesFromCardToHeader(t *testing.T) {
	a := flyApp()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	card := flyCardRect(t, tt, a)
	tt.ClickAt(card.Center())
	if a.route.page != pagePlaylist {
		t.Fatal("card did not open the playlist")
	}
	tt.Frame()
	from, to := a.fly.from, a.fly.header.Bounds()
	// 点下去时指针就在卡片上，封面已抬起 2px、放大 2%：容差放到 5。
	if !flyNear(from, flyArt(card), 5) {
		t.Fatalf("cover started at %v, not at the card's %v", from, flyArt(card))
	}
	start, ok := tt.Find("cover-flight")
	if !ok {
		t.Fatal("no cover flying")
	}
	k := flyAlong(start, from, to, 3)
	if k < 0 || k > 0.6 || start.W < min(from.W, to.W)-1 || start.W > max(from.W, to.W)+1 {
		t.Fatalf("cover at %v is not on its way from %v to %v", start, from, to)
	}
	tt.Advance(120 * time.Millisecond)
	tt.Frame()
	mid, ok := tt.Find("cover-flight")
	if !ok {
		t.Fatal("cover vanished mid-flight")
	}
	if k2 := flyAlong(mid, a.fly.from, a.fly.header.Bounds(), 3); k2 <= k || k2 >= 1 {
		t.Fatalf("cover did not move toward the header: %v", mid)
	}
	settled(tt)
	if _, ok := tt.Find("cover-flight"); ok {
		t.Fatal("flying cover stayed after landing")
	}
}

// 返回时头图沿直线飞回原卡片，落地后浮层撤掉。
func TestCoverFliesBackToCard(t *testing.T) {
	a := flyApp()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	tt.ClickAt(flyCardRect(t, tt, a).Center())
	settled(tt)
	a.back()
	tt.Frame()
	if !a.fly.back || a.route.page != pagePlaylists {
		t.Fatal("back did not return to the playlists with a cover to fly")
	}
	from := a.fly.from
	start, ok := tt.Find("cover-flight")
	if !ok {
		t.Fatal("no cover flying back")
	}
	// 卡片跟着首页的短切换还在移动，目标每帧现读。
	k := flyAlong(start, from, a.fly.card.Bounds(), 3)
	if k < 0 || k > 0.6 {
		t.Fatalf("cover at %v is not on its way from %v", start, from)
	}
	tt.Advance(120 * time.Millisecond)
	tt.Frame()
	mid, ok := tt.Find("cover-flight")
	if !ok {
		t.Fatal("cover vanished mid-flight")
	}
	if k2 := flyAlong(mid, from, a.fly.card.Bounds(), 3); k2 <= k || k2 >= 1 {
		t.Fatalf("cover did not move toward the card: %v", mid)
	}
	settled(tt)
	if _, ok := tt.Find("cover-flight"); ok {
		t.Fatal("flying cover stayed after landing")
	}
}

// 不经卡片打开页面不飞；飞行途中切到别的页面，飞行立刻结束。
func TestCoverFliesOnlyFromItsCard(t *testing.T) {
	a := flyApp()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	a.open(route{page: pagePlaylist, id: "p1"})
	tt.Frame()
	if _, ok := tt.Find("cover-flight"); ok {
		t.Fatal("cover flew without a card")
	}
	a.back()
	settled(tt)
	tt.ClickAt(flyCardRect(t, tt, a).Center())
	tt.Frame()
	if _, ok := tt.Find("cover-flight"); !ok {
		t.Fatal("no cover flying")
	}
	a.open(route{page: pagePlaylists})
	tt.Frame()
	if _, ok := tt.Find("cover-flight"); ok || a.fly.url != "" {
		t.Fatal("cover kept flying after another page opened")
	}
}

// 歌单没有封面、详情页还没加载好或开着精简动效时，点卡片照常切页但不飞。
func TestCoverStaysWithoutArtOrReadyPageOrMotion(t *testing.T) {
	cases := []struct {
		name  string
		setup func(a *app)
		less  bool
	}{
		{"no cover", func(a *app) { a.mine[0].ImageURL, a.playlists["p1"].ImageURL = "", "" }, false},
		{"not loaded", func(a *app) { delete(a.playlists, "p1") }, false},
		{"less motion", nil, true},
		{"app asks for less motion", func(a *app) { a.settings.ReduceMotion = true }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := flyApp()
			if c.setup != nil {
				c.setup(a)
			}
			var tt *ui.Tester
			if c.less {
				tt = ui.NewTesterWith(a.view, 1200, 800, ui.TesterOptions{ReduceMotion: true})
			} else {
				tt = ui.NewTester(a.view, 1200, 800)
			}
			settled(tt)
			tt.ClickAt(flyCardRect(t, tt, a).Center())
			tt.Frame()
			if a.route.page != pagePlaylist {
				t.Fatal("card did not open the playlist")
			}
			if _, ok := tt.Find("cover-flight"); ok {
				t.Fatal("cover flew")
			}
		})
	}
}

// 设置里中途打开「精简动效」后，点卡片不再飞；关掉后恢复飞行。
func TestCoverFollowsMotionSettingChangedLater(t *testing.T) {
	a := flyApp()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	a.settings.ReduceMotion = true
	bump(a.settingsRev)
	// 切换精简动效会重新布局玻璃面板，等新卡片有了尺寸再点击。
	tt.Frame()
	tt.ClickAt(flyCardRect(t, tt, a).Center())
	tt.Frame()
	if a.route.page != pagePlaylist {
		t.Fatal("card did not open the playlist")
	}
	if _, ok := tt.Find("cover-flight"); ok {
		t.Fatal("cover flew with less motion on")
	}
	a.back()
	settled(tt)
	a.settings.ReduceMotion = false
	bump(a.settingsRev)
	tt.Frame()
	tt.ClickAt(flyCardRect(t, tt, a).Center())
	tt.Frame()
	if _, ok := tt.Find("cover-flight"); !ok {
		t.Fatal("cover did not fly again after less motion was turned off")
	}
}

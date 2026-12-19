package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

func tabPoint(t *testing.T, tt *ui.Tester, label string) ui.Point {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing %q", label)
	}
	return r.Center()
}

// 只有筛选项接管滚轮，拖过多个状态不提前替换下载任务和批量操作。
func TestDownloadFilterGestures(t *testing.T) {
	a := newTestApp()
	a.route = route{page: pageDownloads, src: a.id}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	all, done := tabPoint(t, tt, "All"), tabPoint(t, tt, "Completed")
	tt.PressButton(all, 0, 1)
	tt.MoveTo(tabPoint(t, tt, "Failed"))
	if a.downloads.filter != 0 {
		t.Fatal("preview changed the download filter")
	}
	tt.ReleaseButton(done, 0)
	settled(tt)
	if a.downloads.filter != 3 {
		t.Fatal("release did not select completed downloads")
	}
	tt.Wheel(tabPoint(t, tt, "Clear Finished"), 0, -40, false, 0)
	if a.downloads.filter != 3 {
		t.Fatal("wheel over a batch action changed the filter")
	}
	tt.Wheel(done, 0, -40, false, 0)
	if a.downloads.filter != 2 || a.downloads.tab != 0 {
		t.Fatal("wheel did not select failed downloads within the tasks tab")
	}
}

// 切换榜单排序不改变统计周期或平台。
func TestStatsSortGestures(t *testing.T) {
	a := withPlayStatsEvents(t)
	a.statsPage.period = playStatsAll
	tt := ui.NewTester(a.view, 1200, 900)
	settled(tt)
	byTime, byPlays := tabPoint(t, tt, "By time"), tabPoint(t, tt, "By plays")
	tt.Drag(byTime, byPlays)
	if !a.statsPage.sortByPlays {
		t.Fatal("drag did not sort by play count")
	}
	settled(tt)
	tt.Scroll(byPlays, -55, 0)
	if a.statsPage.sortByPlays || a.statsPage.period != playStatsAll || a.route.page != pagePlayStats {
		t.Fatal("swipe did not restore time order on the same stats page")
	}
}

// 拖过歌手只预览；松开才换分类，离开整条取消，一次横滑不能因结果重建而连跳。
func TestBrowseTabGestures(t *testing.T) {
	a := catalogApp()
	a.open(route{page: pageSearch, query: "MyGO", kind: music.SearchTracks})
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	songs, artists, albums := tabPoint(t, tt, "Songs"), tabPoint(t, tt, "Artists"), tabPoint(t, tt, "Albums")
	tt.Wheel(tabPoint(t, tt, "This Source"), 0, 40, false, 0)
	if a.settings.SearchAll {
		t.Fatal("wheel changed the saved search scope")
	}
	// 在会保存偏好的控件上横滑，不应穿透到正文去打开上一页。
	tt.Scroll(tabPoint(t, tt, "This Source"), -90, 0)
	if a.route.page != pageSearch || a.settings.SearchAll {
		t.Fatal("horizontal swipe on the scope control changed page or saved preferences")
	}
	tt.PressButton(songs, 0, 1)
	tt.MoveTo(artists)
	if a.route.kind != music.SearchTracks {
		t.Fatal("dragging over a tab started a search")
	}
	tt.ReleaseButton(ui.Point{X: artists.X, Y: artists.Y + 60}, 0)
	if a.route.kind != music.SearchTracks {
		t.Fatal("releasing outside committed the preview")
	}
	tt.Drag(songs, albums)
	if a.route.kind != music.SearchAlbums {
		t.Fatalf("drag: got %v", a.route)
	}
	settled(tt)
	tt.Scroll(artists, -50, 0)
	tt.Scroll(artists, -50, 0)
	if a.route.kind != music.SearchArtists {
		t.Fatalf("one swipe must move one tab, got %v", a.route)
	}
	settled(tt)
	tt.ClickAt(a.searchBox.Bounds().Center())
	tt.Type("新")
	draft := a.query
	if !a.searchBox.Focused() || draft == a.route.query {
		t.Fatal("could not edit the search field before scrolling")
	}
	tt.Wheel(artists, 0, -40, false, 0)
	if a.route.kind != music.SearchTracks {
		t.Fatalf("wheel: got %v", a.route)
	}
	if !a.searchBox.Focused() || a.query != draft || a.route.query != "MyGO" {
		t.Fatalf("wheel interrupted typing: focus=%t draft=%q route=%+v", a.searchBox.Focused(), a.query, a.route)
	}
}

// 会保存设置的分段控件允许拖选，但滚轮不能改值，拖选后键盘焦点要跟过去。
func TestOptionDragWithoutWheel(t *testing.T) {
	index, calls := 0, 0
	tt := ui.NewTester(func() {
		segmented(&index, func(i int) { index = i; calls++ }, "System", "Light", "Dark")
	}, 360, 160)
	settled(tt)
	first, last := tabPoint(t, tt, "System"), tabPoint(t, tt, "Dark")
	tt.Wheel(first, 0, 40, false, 0)
	tt.Scroll(first, 64, 0)
	tt.PressButton(first, 0, 1)
	tt.MoveTo(tabPoint(t, tt, "Light"))
	if calls != 0 {
		t.Fatal("scrolled or previewed an option and wrote the setting")
	}
	tt.ReleaseButton(last, 0)
	if index != 2 || calls != 1 {
		t.Fatalf("after drag: index=%d changes=%d", index, calls)
	}
	tt.Key(0, ui.KeyLeft)
	if index != 1 || calls != 2 {
		t.Fatalf("after key: index=%d changes=%d", index, calls)
	}
}

// 正文从边缘起拖，短拖和竖拖回弹；越过阈值松手才返回，另一边可以前进。
func TestBrowseHistoryDrag(t *testing.T) {
	a, tracks := navigationApp()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	left := ui.Point{X: navWidth(1200) + 9, Y: 360}
	before := tabPoint(t, tt, tracks[0].Name)
	tt.PressButton(left, 0, 1)
	tt.MoveTo(ui.Point{X: left.X + 46, Y: left.Y})
	if x := tabPoint(t, tt, tracks[0].Name).X; x <= before.X || a.route.page != pagePlaylist {
		t.Fatalf("body did not follow the drag: x=%v before=%v route=%v", x, before.X, a.route)
	}
	tt.ReleaseButton(ui.Point{X: left.X + 46, Y: left.Y}, 0)
	settled(tt)
	tt.Drag(left, ui.Point{X: left.X + 90, Y: left.Y + 120})
	if a.route.page != pagePlaylist || tabPoint(t, tt, tracks[0].Name) != before {
		t.Fatal("short or vertical drag moved the page")
	}
	to := ui.Point{X: left.X + 105, Y: left.Y}
	tt.PressButton(left, 0, 1)
	tt.MoveTo(to)
	if a.route.page != pagePlaylist || len(a.forward) != 0 {
		t.Fatal("navigation ran before release")
	}
	tt.ReleaseButton(to, 0)
	if a.route.page != pageHome {
		t.Fatalf("back: got %v", a.route)
	}
	settled(tt)
	tt.Drag(ui.Point{X: 1188, Y: 360}, ui.Point{X: 1090, Y: 360})
	if a.route.page != pagePlaylist {
		t.Fatalf("forward: got %v", a.route)
	}
	settled(tt)
	// 边缘能起拖，也必须能在同一位置竖滚长歌单。
	tt.Scroll(left, 0, 360)
	settled(tt)
	if a.pageScroll.Y() <= 0 || a.route.page != pagePlaylist {
		t.Fatal("edge gesture swallowed vertical scrolling")
	}
}

// 正文只有精准横滑能进退；列表竖滚和滚轮不换页，手势尾段不连续返回。
func TestBrowseHistorySwipe(t *testing.T) {
	a, _ := navigationApp()
	a.open(route{page: pageAlbum, id: "detail"})
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	p := ui.Point{X: 720, Y: 390}
	tt.Wheel(p, -120, 0, false, 0)
	tt.Scroll(p, -90, 160)
	if a.route.page != pageAlbum {
		t.Fatal("non-gesture input navigated")
	}
	tt.Scroll(p, -50, 0)
	tt.Scroll(p, -50, 0)
	tt.Scroll(p, -90, 0)
	if a.route.page != pagePlaylist {
		t.Fatalf("one swipe: got %v", a.route)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Scroll(p, 100, 0)
	if a.route.page != pageAlbum || a.browseMotion.x.Peek() != 0 || a.browseMotion.opacity.Peek() != 1 {
		t.Fatal("reduced motion did not go forward immediately")
	}
}

// 分页卡片必须先收到横滑，即使正文有可以前进和后退的历史。
func TestBrowseCardSwipeStaysOnPage(t *testing.T) {
	a := newTestApp()
	a.history = []route{{page: pageRecent, src: "fake"}}
	a.forward = []route{{page: pageDownloads, src: "fake"}}
	a.home = &music.Browse{Sections: []music.Section{{
		Title: "Explore", Pager: true, Stations: pagerCards("One", "Two", "Three", "Four", "Five", "Six"),
	}}}
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	p := tabPoint(t, tt, "Two")
	for range 6 {
		tt.Scroll(p, 60, 0)
	}
	settled(tt)
	if _, ok := tt.Find("Six"); !ok || a.route.page != pageHome || len(a.forward) != 1 {
		t.Fatalf("card swipe navigated or was lost: %+v", a.route)
	}
}

// 目视检查搜索页签预览、回退箭头与侧栏选中标记的中间帧。
func TestBrowseMotionFrames(t *testing.T) {
	dir := framesDir(t)
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	a := catalogApp()
	covers := framesTracks(a)
	for _, data := range a.searches {
		for i := range data.res.Albums {
			data.res.Albums[i].ImageURL = covers[i%len(covers)].Album.ImageURL
		}
		for i := range data.res.Tracks {
			data.res.Tracks[i].Album.ImageURL = covers[0].Album.ImageURL
		}
	}
	a.open(route{page: pageSearch, query: "MyGO", kind: music.SearchTracks})
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	saveFrame(t, dir, "search.png", tt.Image())
	tt.PressButton(tabPoint(t, tt, T("Songs")), 0, 1)
	tt.MoveTo(tabPoint(t, tt, T("Albums")))
	tt.Advance(180 * time.Millisecond)
	saveFrame(t, dir, "drag-tab.png", tt.Image())
	tt.ReleaseButton(tabPoint(t, tt, T("Albums")), 0)
	tt.Advance(32 * time.Millisecond)
	saveFrame(t, dir, "tab-release.png", tt.Image())
	settled(tt)
	tt.PressButton(ui.Point{X: navWidth(1200) + 10, Y: 290}, 0, 1)
	tt.MoveTo(ui.Point{X: navWidth(1200) + 100, Y: 290})
	saveFrame(t, dir, "drag-back.png", tt.Image())
	tt.ReleaseButton(ui.Point{X: navWidth(1200) + 100, Y: 290}, 0)
	settled(tt)
	if err := tt.Click(T("Recently Played")); err != nil {
		t.Fatal(err)
	}
	tt.Advance(12 * time.Millisecond)
	saveFrame(t, dir, "nav-mid.png", tt.Image())
	settled(tt)
	saveFrame(t, dir, "nav-final.png", tt.Image())
}

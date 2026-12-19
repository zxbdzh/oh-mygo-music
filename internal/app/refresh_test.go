package app

import (
	"errors"
	"fmt"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 点下刷新后按钮一直处于进行中，再点不会取第二批；推荐回来后才恢复。
func TestRefreshButtonIsBusyUntilTheSongsArrive(t *testing.T) {
	old := afterRefreshMinTime
	afterRefreshMinTime = func(_ time.Duration, fn func()) { fn() }
	defer func() { afterRefreshMinTime = old }()
	a := newTestApp()
	ch := posts(a)
	a.route = route{page: pageRoam, src: "fake"}
	a.roam = roamState{picks: map[string][]string{"fake": {"fm"}}, weights: map[string]int{roamLane("fake", "fm"): 1}}
	asked := make(chan string, 4)
	fake(a).stationNext = func(id string) ([]music.Track, error) {
		asked <- id
		return []music.Track{roamSong("n1", "fake", "N One"), roamSong("n2", "fake", "N Two")}, nil
	}
	a.pl.PlayRadio(roamRadioName(), []music.Track{roamSong("a", "fake", "A"), roamSong("b", "fake", "B")}, func(got func([]music.Track)) { got(nil) })
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click(T("Refresh")); err != nil {
		t.Fatal(err)
	}
	wait(t, asked, "the refreshed songs")
	if !a.refreshing("roam")() {
		t.Fatal("the refresh isn't busy while it waits for the songs")
	}
	// 进行中的按钮不接收点击：再点一次不会去取第二批。
	_ = tt.Click(T("Refresh"))
	select {
	case <-asked:
		t.Fatal("clicking again asked for another batch")
	default:
	}
	until(t, ch, func() bool { return !a.refreshing("roam")() })
}

// 推荐回来得再快，图标也转够最短时长才停；期间不能开始第二次。
func TestRefreshKeepsSpinningForTheMinimumTime(t *testing.T) {
	oldNow, oldAfter := refreshNow, afterRefreshMinTime
	defer func() { refreshNow, afterRefreshMinTime = oldNow, oldAfter }()
	now := time.Now()
	refreshNow = func() time.Time { return now }
	var waits int
	var later func()
	afterRefreshMinTime = func(_ time.Duration, fn func()) { waits++; later = fn }
	a := newTestApp()
	ch := posts(a)
	if !a.beginRefresh("roam") {
		t.Fatal("the first refresh didn't begin")
	}
	a.endRefresh("roam")
	if waits != 1 || later == nil {
		t.Fatal("stopped at once, without waiting for the minimum time")
	}
	if !a.refreshing("roam")() {
		t.Fatal("stopped before the minimum time")
	}
	if a.beginRefresh("roam") {
		t.Fatal("a second refresh began while the first was still showing")
	}
	later()
	runPost(t, ch)
	if a.refreshing("roam")() {
		t.Fatal("still busy after the minimum time")
	}
	// 已经转够最短时长的，不再等。
	if !a.beginRefresh("roam") {
		t.Fatal("the next refresh didn't begin")
	}
	now = now.Add(refreshMinTime)
	a.endRefresh("roam")
	if waits != 1 {
		t.Fatalf("waited %d times, want no wait once the minimum time had passed", waits)
	}
	if a.refreshing("roam")() {
		t.Fatal("still busy after a request that took longer than the minimum")
	}
}

// 刷新后内容没变时页面不重建：指针下的行不丢悬停。
func TestRefreshWithoutChangeKeepsTheRowHovered(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	tracks := make([]music.Track, 0, 30)
	for i := 1; i <= 30; i++ {
		tracks = append(tracks, song(fmt.Sprint(i), fmt.Sprintf("歌 %d", i), "某人"))
	}
	a.playlists["10"] = &music.Playlist{ID: "10", Name: "通勤", Mine: true, Tracks: tracks}
	a.plAt["10"] = time.Now().Add(-time.Minute)
	fake(a).playlist = func(id string) (*music.Playlist, error) {
		again := make([]music.Track, len(tracks))
		copy(again, tracks)
		return &music.Playlist{ID: id, Name: "通勤", Mine: true, Tracks: again}, nil
	}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	row, ok := tt.Find("歌 3")
	if !ok {
		t.Fatal("没有歌曲行")
	}
	tt.MoveTo(row.Center())
	tt.Frame()
	// 行中间没有文字的一点：悬停底色在这里。
	x, y := 700, int(row.Center().Y)
	hovered := tt.Image().RGBAAt(x, y)
	if hovered.R >= 250 {
		t.Fatalf("悬停底色没有出现：%v", hovered)
	}
	a.freshenPlaylist(a.library, "10")
	until(t, ch, func() bool { return !a.freshPl["10"] })
	tt.Frame()
	if got := tt.Image().RGBAAt(x, y); got != hovered {
		t.Fatalf("内容没变的刷新让行丢了悬停：%v，期望 %v", got, hovered)
	}
	// 音源那边改了，刷新才更新页面。
	fake(a).playlist = func(id string) (*music.Playlist, error) {
		again := make([]music.Track, len(tracks))
		copy(again, tracks)
		again[2].Name = "改过的歌"
		return &music.Playlist{ID: id, Name: "通勤", Mine: true, Tracks: again}, nil
	}
	a.freshenPlaylist(a.library, "10")
	until(t, ch, func() bool { return !a.freshPl["10"] })
	tt.Frame()
	if _, ok := tt.Find("改过的歌"); !ok {
		t.Error("音源改了内容，刷新后页面没有更新")
	}
}

// 刷新失败时旧内容留着，提示里给重试入口；重试成功后提示不再出现。
func TestRefreshFailureKeepsSongsAndOffersRetry(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	a.plAt["10"] = time.Now().Add(-time.Minute)
	failing := true
	fake(a).playlist = func(id string) (*music.Playlist, error) {
		if failing {
			return nil, errors.New("source is down")
		}
		return &music.Playlist{ID: id, Name: "通勤", Mine: true, Tracks: []music.Track{
			song("1", "一张相片", "林宥嘉"),
			song("3", "新歌", "某人"),
		}}, nil
	}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	a.freshenPlaylist(a.library, "10")
	until(t, ch, func() bool { return !a.freshPl["10"] })
	tt.Frame()
	if _, ok := tt.Find("宝船"); !ok {
		t.Fatal("失败的刷新抹掉了旧内容")
	}
	if _, ok := tt.Find(T("Couldn't refresh this playlist")); !ok {
		t.Fatal("没有刷新失败的提示")
	}
	failing = false
	if err := tt.Click(T("Retry")); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return !a.freshPl["10"] })
	tt.Frame()
	if _, ok := tt.Find("新歌"); !ok {
		t.Error("重试成功后新歌没有出现")
	}
	if _, ok := tt.Find(T("Couldn't refresh this playlist")); ok {
		t.Error("重试成功后失败提示还在")
	}
}

// 刷新失败的提示只留在它说的那一页，换了页面就收起。
func TestRefreshFailureToastLeavesWithItsPage(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	a.plAt["10"] = time.Now().Add(-time.Minute)
	fake(a).playlist = func(id string) (*music.Playlist, error) { return nil, errors.New("source is down") }
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	a.freshenPlaylist(a.library, "10")
	until(t, ch, func() bool { return !a.freshPl["10"] })
	tt.Frame()
	if _, ok := tt.Find(T("Couldn't refresh this playlist")); !ok {
		t.Fatal("没有刷新失败的提示")
	}
	if err := tt.Click("睡前"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find(T("Couldn't refresh this playlist")); ok {
		t.Fatal("换了页面，失败提示还在")
	}
}

// 首页刷新失败时旧内容留着，提示里给重试入口。
func TestHomeRefreshFailureKeepsContentAndOffersRetry(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	a.route = route{page: pageHome, src: "fake"}
	fake(a).recent = func() ([]music.Track, error) { return []music.Track{song("1", "一张相片", "林宥嘉")}, nil }
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	a.loadHome(a.library)
	until(t, ch, func() bool { return !a.library.homeLoading })
	tt.Frame()
	if len(a.library.recent) != 1 {
		t.Fatal("首页没有内容")
	}
	fake(a).recent = func() ([]music.Track, error) { return nil, errors.New("source is down") }
	a.loadHome(a.library)
	until(t, ch, func() bool { return !a.library.homeLoading })
	tt.Frame()
	if len(a.library.recent) != 1 {
		t.Error("失败的刷新换掉了首页内容")
	}
	if _, ok := tt.Find(T("Couldn't refresh this page")); !ok {
		t.Fatal("没有刷新失败的提示")
	}
}

// 喜欢的音乐刷新失败后，重试不必等冷却：马上再问一次。
func TestLikedRefreshFailureRetriesAtOnce(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	lib := a.library
	lib.likedList = []music.Track{song("1", "一张相片", "林宥嘉"), song("2", "宝船", "DOUDOU")}
	lib.likedPaged.loaded = true
	lib.liked = map[string]bool{"1": true, "2": true}
	lib.likedAt = time.Now().Add(-time.Minute)
	asked := 0
	failing := true
	fake(a).liked = func(offset int) (*music.Page, error) {
		asked++
		if failing {
			return nil, errors.New("source is down")
		}
		return &music.Page{Tracks: []music.Track{song("3", "新歌", "某人"), song("1", "一张相片", "林宥嘉")}}, nil
	}
	a.open(route{page: pageLiked, src: "fake"})
	runPost(t, ch)
	if asked != 1 {
		t.Fatalf("第一次刷新问了 %d 次", asked)
	}
	if len(lib.likedList) != 2 {
		t.Fatalf("失败的刷新改了列表：%d 首", len(lib.likedList))
	}
	failing = false
	a.freshenLiked(lib) // 提示里的重试直接再问一次
	runPost(t, ch)
	if asked != 2 {
		t.Fatalf("重试问了 %d 次，期望 2", asked)
	}
	if len(lib.likedList) != 2 || lib.likedList[0].ID != "3" {
		t.Errorf("重试成功后列表是 %v", lib.likedList)
	}
}

// 首次加载等够 skeletonDelay 才画骨架：很快的加载不闪一下占位。
func TestSkeletonWaitsBeforeItShows(t *testing.T) {
	tt := ui.NewTester(func() {
		sh := shimmer{base: s.RGBA(0, 0, 0, 0.06), sheen: s.RGBA(0, 0, 0, 0.022)}.in()
		ui.Box().Style(s.Width(200), s.Height(100), s.Background(s.RGB(255, 255, 255))).Children(func() { sh.bone(0).Style(s.Width(200), s.Height(100)) })
	}, 200, 100)
	tt.Advance(skeletonDelay - 50*time.Millisecond)
	tt.Frame()
	if c := tt.Image().RGBAAt(100, 50); c.R != 255 || c.G != 255 || c.B != 255 {
		t.Fatalf("骨架在 %v 内就画了：%v", skeletonDelay, c)
	}
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if c := tt.Image().RGBAAt(100, 50); c.R == 255 && c.G == 255 && c.B == 255 {
		t.Fatal("到点后骨架没有画")
	}
}

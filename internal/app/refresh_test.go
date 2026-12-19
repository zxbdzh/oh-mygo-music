package app

import (
	"testing"
	"time"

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

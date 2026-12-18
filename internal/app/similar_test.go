package app

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// The song menu opens the source's similar songs, leaving out the song itself
// and any the source answered twice.
func TestSimilarSongsPage(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	asked := make(chan string, 1)
	fake(a).similar = func(id string) ([]music.Track, error) {
		asked <- id
		return sourced(song("2", "宝船"), song("2", "宝船"), song("3", "三"), song("4", "四")), nil
	}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Similar Songs"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	tt.Frame()
	if id := wait(t, asked, "the similar songs"); id != "2" {
		t.Fatalf("asked about %q", id)
	}
	until(t, ch, func() bool { return a.similar["2"] != nil && a.similar["2"].loaded })
	if a.route.page != pageSimilar || a.route.src != "fake" || a.route.id != "2" {
		t.Fatalf("route %+v", a.route)
	}
	if got := a.similar["2"].tracks; len(got) != 2 || got[0].ID != "3" || got[1].ID != "4" {
		t.Errorf("similar songs are %+v", got)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleGroup, "三"); !ok {
		t.Errorf("the page lists %q", tt.Texts())
	}
}

// A source with no similar songs answers nothing without failing, and one that
// fails leaves a page that tries again.
func TestSimilarSongsEmptyAndFailed(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	fake(a).similar = func(string) ([]music.Track, error) { return nil, nil }
	a.openSimilar(a.library, a.playlists["10"].Tracks[1])
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	until(t, ch, func() bool { return a.similar["2"] != nil && a.similar["2"].loaded })
	if got := a.similar["2"].tracks; len(got) != 0 {
		t.Errorf("similar songs are %+v", got)
	}

	calls := 0
	fake(a).similar = func(string) ([]music.Track, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("offline")
		}
		return sourced(song("3", "三")), nil
	}
	a.openSimilar(a.library, a.playlists["10"].Tracks[0])
	tt.Frame()
	until(t, ch, func() bool { return a.similar["1"] != nil && !a.similar["1"].loading })
	if a.similar["1"].err == "" {
		t.Fatalf("the failure left no message")
	}
	tt.Frame()
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	until(t, ch, func() bool { return a.similar["1"] != nil && a.similar["1"].loaded })
	if got := a.similar["1"].tracks; calls != 2 || len(got) != 1 || got[0].ID != "3" {
		t.Errorf("calls %d, similar songs %+v", calls, got)
	}
}

// A late answer for one song never shows on another song's page.
func TestSimilarSongsLateAnswer(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	release := make(chan struct{})
	fake(a).similar = func(id string) ([]music.Track, error) {
		if id == "1" {
			<-release
			return sourced(song("9", "九")), nil
		}
		return sourced(song("8", "八")), nil
	}
	a.openSimilar(a.library, a.playlists["10"].Tracks[0])
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	a.openSimilar(a.library, a.playlists["10"].Tracks[1])
	tt.Frame()
	until(t, ch, func() bool { return a.similar["2"] != nil && a.similar["2"].loaded })
	close(release)
	until(t, ch, func() bool { return a.similar["1"] != nil && a.similar["1"].loaded })
	if got := a.similar["2"].tracks; len(got) != 1 || got[0].ID != "8" {
		t.Errorf("the late answer changed song 2's page: %+v", got)
	}
	if a.route.page != pageSimilar || a.route.id != "2" {
		t.Errorf("route %+v", a.route)
	}
}

// A source that can't do similar songs offers no entry for them.
func TestSimilarSongsOnlyWhenSourceCan(t *testing.T) {
	a := editTestApp()
	without(a, "similar")
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Similar Songs"); err == nil {
		t.Error("the menu offers similar songs")
	}
}

package app

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// sourced is tracks of the source called fake, as the player goes by.
func sourced(tracks ...music.Track) []music.Track {
	for i := range tracks {
		tracks[i].Source = "fake"
	}
	return tracks
}

// radioApp shows the stations of its source, one of them called Night Drive,
// signed in and with what the app posts in hand.
func radioApp() (*app, chan func()) {
	a := newTestApp()
	ch := posts(a)
	without(a, "isLiked")
	a.account = &music.Account{ID: "1"}
	a.stations, a.stationsOnce = []music.Station{{ID: "st", Name: "Night Drive"}}, true
	a.route = route{page: pageStations, src: "fake"}
	return a, ch
}

// Starting a station plays what its source gives, and it goes on asking for
// more as the songs near their end, without the songs it has twice.
func TestStationPlaysAndGoesOn(t *testing.T) {
	asked := make(chan string, 4)
	a, ch := radioApp()
	batches := [][]music.Track{sourced(song("1", "一"), song("2", "二")), sourced(song("2", "二"), song("3", "三"))}
	fake(a).stationNext = func(id string) ([]music.Track, error) {
		asked <- id
		b := batches[0]
		if len(batches) > 1 {
			batches = batches[1:]
		}
		return b, nil
	}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Start Listening"); err != nil {
		t.Fatal(err)
	}
	if id := wait(t, asked, "the first songs"); id != "st" {
		t.Fatalf("asked station %q", id)
	}
	until(t, ch, func() bool { return a.pl.Radio() != "" })
	if a.pl.Radio() != radioName("fake", &a.stations[0]) || a.pl.Current().ID != "1" || a.radioStarting != "" {
		t.Fatalf("radio %q, playing %+v, starting %q", a.pl.Radio(), a.pl.Current(), a.radioStarting)
	}
	wait(t, asked, "more songs")
	until(t, ch, func() bool { return len(a.pl.Queue()) > 2 })
	if q := a.pl.Queue(); len(q) != 3 || q[2].ID != "3" {
		t.Errorf("the queue is %+v", q)
	}
}

// Playing the station playing goes on with it, not starting it again.
func TestStationPlayingGoesOn(t *testing.T) {
	a, _ := radioApp()
	fake(a).stationNext = func(string) ([]music.Track, error) { t.Error("started it again"); return nil, nil }
	a.pl.Cue(sourced(song("1", "一"), song("2", "二"), song("3", "三")))
	a.pl.AttachRadio(radioName("fake", &a.stations[0]), func(func([]music.Track)) {})
	a.playStation(a.library, &a.stations[0])
	if a.radioStarting != "" {
		t.Errorf("starting %q", a.radioStarting)
	}
}

// A station that only gives what can't be played is asked again a few times,
// then says it can't play, and one that fails says so too.
func TestStationWithNothingToPlay(t *testing.T) {
	asked := 0
	a, ch := radioApp()
	unavailable := song("1", "一")
	unavailable.Unavailable = true
	fake(a).stationNext = func(string) ([]music.Track, error) { asked++; return []music.Track{unavailable}, nil }
	a.playStation(a.library, &a.stations[0])
	runPost(t, ch)
	if asked != 3 || a.pl.Radio() != "" || a.pl.Current() != nil || a.toast == "" || a.radioStarting != "" {
		t.Fatalf("asked %d times, radio %q, toast %q, starting %q", asked, a.pl.Radio(), a.toast, a.radioStarting)
	}

	a.toast = ""
	fake(a).stationNext = func(string) ([]music.Track, error) { return nil, errors.New("offline") }
	a.playStation(a.library, &a.stations[0])
	runPost(t, ch)
	if a.pl.Radio() != "" || a.toast == "" {
		t.Errorf("radio %q, toast %q", a.pl.Radio(), a.toast)
	}
}

// A station asked for while signed out asks the listener to sign in, not it.
func TestStationSignedOut(t *testing.T) {
	a, _ := radioApp()
	a.account = nil
	fake(a).stationNext = func(string) ([]music.Track, error) { t.Error("asked the station"); return nil, nil }
	a.playStation(a.library, &a.stations[0])
	if !a.signIn.open.Get() {
		t.Error("didn't ask to sign in")
	}
}

// Now Playing's chip leaves the radio: the song plays on, and those the radio
// queued after it go.
func TestLeaveRadio(t *testing.T) {
	a, _ := radioApp()
	a.pl.Cue(sourced(song("1", "晚风"), song("2", "推荐的歌"), song("3", "下一首")))
	a.pl.SetLyrics(nil)
	a.pl.AttachRadio(radioName("fake", &a.stations[0]), func(func([]music.Track)) {})
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.Click("Leave Night Drive"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pl.Radio() != "" || a.pl.Current().ID != "1" || len(a.pl.Queue()) != 1 {
		t.Fatalf("radio %q, current %+v, queue %d", a.pl.Radio(), a.pl.Current(), len(a.pl.Queue()))
	}
	if _, ok := tt.Find("Leave Night Drive"); ok {
		t.Error("the chip stayed")
	}
}

// A radio's name gives back the source, the station and what it's called, and
// something else names none.
func TestRadioName(t *testing.T) {
	src, id, label := radioParts(radioName("fake", &music.Station{ID: "st", Name: "Night Drive"}))
	if src != "fake" || id != "st" || label != "Night Drive" {
		t.Errorf("source %q, station %q, called %q", src, id, label)
	}
	if src, _, _ := radioParts("heart"); src != "" {
		t.Errorf("source %q of something else", src)
	}
}

// 矮窗的电台入口曾只露出封面顶端，从大屏缩小后仍应能看清并直接选播第一个备选台。
func TestStationGridAfterResize(t *testing.T) {
	for _, page := range []pageKind{pageStations, pageRoam} {
		a, ch := radioApp()
		for _, name := range []string{"Morning", "Noon", "Sunset", "Evening", "Midnight"} {
			a.stations = append(a.stations, music.Station{ID: name, Name: name, Description: "A daily mix"})
		}
		fake(a).stationNext = func(id string) ([]music.Track, error) {
			return sourced(song(id, "Selected"), song("2", "Next"), song("3", "Later")), nil
		}
		a.open(route{page: page, src: "fake"})
		tt := ui.NewTester(a.view, 2560, 1392)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		settled(tt)
		tt.Resize(880, 580)
		settled(tt)
		button := find(t, tt, "Morning")
		if button.Y+button.H > 580-playerBarHeight {
			t.Errorf("page %v hides the station below the controls: %+v", page, button)
			continue
		}
		clickPlaying(t, tt, "Morning")
		until(t, ch, func() bool { return a.pl.Radio() != "" })
		if a.pl.Current().ID != "Morning" || a.pl.Radio() != radioName("fake", &a.stations[1]) {
			t.Fatalf("page %v played station %q", page, a.pl.Radio())
		}
	}
}

// 一个长站名曾把最后几站推出窗口；缩窗后仍能选到最后一站，且不会提前开播。
func TestStationSwitchLongNames(t *testing.T) {
	a, _ := radioApp()
	for _, name := range []string{"Morning", "Noon", "Evening", "同作者 · 海豚给大家找乐子"} {
		a.stations = append(a.stations, music.Station{ID: name, Name: name})
	}
	tt := ui.NewTester(a.view, 1800, 900)
	settled(tt)
	tt.Resize(880, 580)
	settled(tt)
	if err := tt.Click(a.stations[4].Name); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveHoverFrame(t, tt, "radio-selected")
	if a.stationAt != 4 || a.pl.Radio() != "" {
		t.Fatalf("station index %d, radio %q", a.stationAt, a.pl.Radio())
	}
}

// 电台列表异步到达后，首次收听和播放中切台都要用最新选择，曾经只更新了选中标记。
func TestStationSwitch(t *testing.T) {
	asked := make(chan string, 4)
	a, ch := radioApp()
	a.stations, a.stationsOnce = nil, false
	fake(a).stations = func() ([]music.Station, error) {
		return []music.Station{{ID: "a", Name: "First"}, {ID: "b", Name: "Second"}, {ID: "c", Name: "Third"}}, nil
	}
	a.load(a.route)
	fake(a).stationNext = func(id string) ([]music.Track, error) {
		asked <- id
		return sourced(song(id+"1", "一"), song(id+"2", "二"), song(id+"3", "三")), nil
	}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	until(t, ch, func() bool { return a.stationsOnce })
	settled(tt)
	if err := tt.Click("Second"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.pl.Radio() != "" {
		t.Fatal("choosing one started it")
	}
	if err := tt.Click("Start Listening"); err != nil {
		t.Fatal(err)
	}
	if id := wait(t, asked, "the first songs"); id != "b" {
		t.Fatalf("started %q", id)
	}
	until(t, ch, func() bool { return a.pl.Radio() != "" })
	settled(tt)
	if err := tt.Click("Third"); err != nil {
		t.Fatal(err)
	}
	for {
		if id := wait(t, asked, "the other station"); id == "c" {
			break
		}
	}
	until(t, ch, func() bool { return a.pl.Radio() == radioName("fake", &a.stations[2]) })
}

// 聚合漫游中，加载电台失败后保持提示，点重试才再次请求这个音源。
func TestRoamStationRetry(t *testing.T) {
	a, ch := radioApp()
	a.stations, a.stationsOnce = nil, false
	fake(a).stations = func() ([]music.Station, error) { return nil, errors.New("offline") }
	a.open(route{page: pageRoam})
	tt := ui.NewTester(a.view, 880, 580)
	tt.Frame()
	runPost(t, ch)
	settled(tt)
	if a.stationsBusy || a.stationsErr == "" {
		t.Fatal("page refresh restarted a failed station request")
	}
	fake(a).stations = func() ([]music.Station, error) {
		return []music.Station{{ID: "mix", Name: "Night Drive"}}, nil
	}
	if err := tt.Click(T("Retry") + " · fake"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return a.stationsOnce })
	settled(tt)
	if len(a.roam.picks["fake"]) != 1 || a.roam.picks["fake"][0] != "mix" {
		t.Fatal("recovered station did not join the mix")
	}
}

// 筛选电台只缩小目录，点击结果后才按原站点 ID 开播。
func TestStationFilterPlaysMatch(t *testing.T) {
	a, ch := radioApp()
	for _, name := range []string{"Dawn", "Noon", "Sunset", "Evening", "午夜电台"} {
		a.stations = append(a.stations, music.Station{ID: name, Name: name})
	}
	fake(a).stationNext = func(id string) ([]music.Track, error) {
		return sourced(song(id, "Selected"), song("2", "Next"), song("3", "Later")), nil
	}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	saveHoverFrame(t, tt, "radio-stations")
	if err := tt.Click(T("Filter stations")); err != nil {
		t.Fatal(err)
	}
	tt.Type("wydt")
	settled(tt)
	if _, found := tt.AccessByRole(ui.RoleButton, "Dawn"); found || a.pl.Current() != nil {
		t.Fatal("filter played a station or kept an unrelated result")
	}
	saveHoverFrame(t, tt, "radio-filtered")
	clickPlaying(t, tt, "午夜电台")
	until(t, ch, func() bool { return a.pl.Radio() != "" })
	settled(tt)
	saveHoverFrame(t, tt, "radio-playing")
	if a.pl.Current().ID != "午夜电台" {
		t.Fatalf("filtered station played %s", a.pl.Current().ID)
	}
}

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 只有元数据完整且组内两两匹配的跨源录音可以自动合并。
func TestCrossSearchRecordingBoundaries(t *testing.T) {
	a := newTestApp()
	original := song("1", "Harbor", "North", "South")
	original.Source = "A"
	other := song("1", " harbor ", "South / North")
	other.Source = "B"
	other.Duration += 5000
	count := func(tracks ...music.Track) int {
		cs := &crossSearch{groups: []*crossGroup{{res: music.SearchResult{Tracks: tracks}}}}
		a.groupRecordings(cs)
		return len(cs.tracks)
	}
	if count(original, other) != 1 {
		t.Fatal("artist order or threshold broke matching")
	}
	duplicate := other
	duplicate.ID = "second"
	if count(original, other, duplicate) != 3 || count(duplicate, other, original) != 3 {
		t.Fatal("picked one of two equally plausible versions")
	}
	short := original
	short.Source = "C"
	short.Duration -= 5000
	if count(original, other, short) != 2 {
		t.Fatal("transitive duration match")
	}
	for _, suffix := range []string{" (Live)", " 现场", " 伴奏", " (Instrumental)", " (Remastered 2025)", " 重制版"} {
		x, y := original, other
		x.Name += suffix
		y.Name = x.Name
		if count(x, y) != 2 {
			t.Errorf("merged %s", suffix)
		}
	}
	for _, change := range []func(*music.Track){
		func(x *music.Track) { x.Duration++ },
		func(x *music.Track) { x.Duration = 0 },
		func(x *music.Track) { x.Artists = nil },
		func(x *music.Track) { x.Artists = []music.Artist{{Name: "North"}} },
		func(x *music.Track) { x.Album.Name = "Harbor - Remaster" },
		func(x *music.Track) { x.Source = "A"; x.ID = "2" },
	} {
		x := other
		change(&x)
		if count(original, x) != 2 {
			t.Errorf("merged uncertain result %+v", x)
		}
	}
}

// 后到的优先音源不能抢走勾选与焦点，重复分页使用原始偏移，批量入队遵循可见行顺序。
func TestCrossSearchArrivalSelectionAndPagination(t *testing.T) {
	a := newTestApp()
	a.settings.SearchAll = true
	ch := posts(a)
	release := make(chan struct{})
	fake(a).search = func(_ string, _ music.SearchKind, offset int) (*music.SearchResult, error) {
		switch offset {
		case 0:
			<-release
			return &music.SearchResult{Tracks: []music.Track{song("first", "First", "Ray"), song("a", "Blue", "Ray")}, More: true}, nil
		case 2:
			return &music.SearchResult{Tracks: []music.Track{song("a", "Blue", "Ray"), song("z", "Last", "Ray")}, More: true}, nil
		case 4:
			return &music.SearchResult{Tracks: []music.Track{song("end", "End", "Ray")}}, nil
		default:
			return nil, fmt.Errorf("unexpected offset %d", offset)
		}
	}
	b := newFakeSource("B")
	b.search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
		return &music.SearchResult{Tracks: []music.Track{song("b", "Blue", "Ray")}}, nil
	}
	addFake(a, b)
	a.search("tracks")
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	cs := a.cross
	until(t, ch, func() bool { return cs.groups[1].page.loaded })
	settled(tt)
	clickDownloadUI(t, tt, "Select")
	clickDownloadUI(t, tt, "Blue")
	settled(tt)
	close(release)
	until(t, ch, cs.settled)
	settled(tt)
	if len(cs.tracks) != 2 || cs.tracks[1].Source != "B" || !a.isTrackSelected(&cs.tracks[1]) || !tt.Focused("Blue") {
		t.Fatalf("selection or focus moved: %+v %+v", cs.tracks, a.pageFocus)
	}
	for range 2 {
		clickDownloadUI(t, tt, "Load More")
		until(t, ch, cs.settled)
		settled(tt)
	}
	if len(cs.tracks) != 4 || cs.groups[0].res.Len() != 5 || cs.groups[0].page.more {
		t.Fatalf("wrong pagination: %+v", cs.groups[0])
	}
	clickDownloadUI(t, tt, "Select All")
	clickDownloadUI(t, tt, "Add to Queue")
	q := a.pl.Queue()
	if len(q) != 4 || q[0].ID != "first" || q[1].ID != "b" || q[2].ID != "z" || q[3].ID != "end" {
		t.Fatalf("queue %+v", q)
	}
}

// 展开来源可单独插播，拆分和重新合并在重读设置、来源顺序颠倒后仍然生效。
func TestCrossSearchVersionActionsPersist(t *testing.T) {
	a := newTestApp()
	a.settings.SearchAll = true
	ch := posts(a)
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.pl.Cue(sourced(song("now", "Current"), song("next", "Next")))
	for _, src := range []*fakeSource{fake(a), newFakeSource("Ocean"), newFakeSource("Sky")} {
		if src != fake(a) {
			addFake(a, src)
		}
		src.search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
			tr := song("same", "Northern Lights", "Blue Harbor")
			tr.Unavailable = src == fake(a)
			tr.Album.Name = "Winter Sessions"
			return &music.SearchResult{Tracks: []music.Track{tr}}, nil
		}
	}
	a.search("North")
	tt := ui.NewTester(a.view, 1180, 760)
	tt.Frame()
	cs := a.cross
	until(t, ch, cs.settled)
	settled(tt)
	if len(cs.tracks) != 1 || cs.tracks[0].Source != "Ocean" {
		t.Fatalf("wrong default %+v", cs.tracks)
	}
	clickDownloadUI(t, tt, "Versions of Northern Lights")
	settled(tt)
	saveHoverFrame(t, tt, "search-recording")
	tt.Resize(880, 580)
	settled(tt)
	saveHoverFrame(t, tt, "search-recording-compact")
	if len(a.pl.Queue()) != 2 || a.pl.Current().ID != "now" {
		t.Fatal("expansion changed playback")
	}
	clickDownloadUI(t, tt, "Play from Sky")
	q := a.pl.Queue()
	if len(q) != 3 || q[0].ID != "now" || q[1].Source != "Sky" || q[2].ID != "next" || a.pl.Current().Source != "Sky" || a.id != "fake" {
		t.Fatalf("wrong insertion %+v", q)
	}
	clickDownloadUI(t, tt, "Split version from Sky")
	reload := func(want int) {
		t.Helper()
		data, err := os.ReadFile(a.settings.path)
		if err != nil {
			t.Fatal(err)
		}
		fresh := newTestApp()
		if err := json.Unmarshal(data, &fresh.settings); err != nil {
			t.Fatal(err)
		}
		reversed := &crossSearch{groups: []*crossGroup{cs.groups[2], cs.groups[1], cs.groups[0]}}
		fresh.groupRecordings(reversed)
		if len(reversed.tracks) != want || len(cs.tracks) != want {
			t.Fatalf("saved %v: got %d after reload, %d in view", fresh.settings.SearchRecordings, len(reversed.tracks), len(cs.tracks))
		}
	}
	reload(2)
	tt.Resize(1180, 760)
	settled(tt)
	clickDownloadUI(t, tt, "Select")
	clickDownloadUI(t, tt, "Select All")
	tt.MoveTo(ui.Point{})
	settled(tt)
	saveHoverFrame(t, tt, "search-recording-merge")
	clickDownloadUI(t, tt, "Merge recordings")
	reload(1)
	if len(a.settings.SearchRecordings) != 1 || len(a.settings.SearchRecordings[0]) != 3 {
		t.Fatal("merge lost a version")
	}
	// 写入失败时不能丢失原修正，重新分组后仍应为一行。
	a.settings.path = filepath.Join(a.settings.path, "unwritable.json")
	clickDownloadUI(t, tt, "Versions of Northern Lights")
	toastSaid(tt)
	clickDownloadUI(t, tt, "Split version from Sky")
	said := toastSaid(tt)
	a.groupRecordings(cs)
	if len(cs.tracks) != 1 || len(said) == 0 {
		t.Fatalf("failed save: got %d rows, announcements %q", len(cs.tracks), said)
	}
	clickDownloadUI(t, tt, "Filter by source: Sky")
	settled(tt)
	if len(a.rowKeys.tracks) != 1 || a.rowKeys.tracks[0].Source != "Sky" {
		t.Fatal("filter lost original result")
	}
}

// 旧查询迟到的超时不得污染新一轮，连续超时仅暂停该平台联搜，重试成功或冷却到期都能恢复。
func TestCrossSearchTimeoutRecovery(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	now := time.Unix(100, 0)
	a.now = func() time.Time { return now }
	failure := fmt.Errorf("wrapped: %w", context.DeadlineExceeded)
	calls := 0
	fake(a).search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
		calls++
		if failure != nil {
			return nil, failure
		}
		return &music.SearchResult{Tracks: []music.Track{song("ok", "Ready", "Ray")}}, nil
	}
	r := route{page: pageSearch, kind: music.SearchTracks, query: "old"}
	a.startCrossSearch(r)
	late := wait(t, ch, "old search")
	r.query = "new"
	crossSearchOf(t, a, "Fast", "Other", make(chan crossSource, 20))
	search := func() *crossSearch {
		cs := a.startCrossSearch(r)
		until(t, ch, cs.settled)
		if cs.groups[1].res.Len() != 1 {
			t.Fatal("healthy source skipped")
		}
		return cs
	}
	search()
	late()
	search()
	failure = errors.New("offline")
	search()
	failure = errors.New("the plugin didn't answer search in time")
	for range 3 {
		search()
	}
	cs := search()
	if calls != 7 || cs.groups[0].page.err == "" || !a.can("search") {
		t.Fatalf("calls=%d, health=%+v", calls, a.searchHealth)
	}
	failure = nil
	a.moreCrossGroup(cs.groups[0])
	until(t, ch, cs.settled)
	if len(cs.tracks) != 2 || search().groups[0].res.Len() != 1 {
		t.Fatal("retry did not restore provider")
	}
	failure = context.DeadlineExceeded
	for range 3 {
		search()
	}
	before := calls
	now = now.Add(59 * time.Second)
	search()
	if calls != before {
		t.Fatal("cooldown ended early")
	}
	now = now.Add(time.Second)
	failure = nil
	if search().groups[0].res.Len() != 1 {
		t.Fatal("cooldown did not expire")
	}
}

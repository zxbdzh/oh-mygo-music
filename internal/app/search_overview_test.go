package app

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// overviewQuery 是这组用例搜的词。
const overviewQuery = "夜航"

// overviewAsk 是一次发给音源的搜索提问，记下来好核对综合页到底问了什么。
type overviewAsk struct {
	kind   music.SearchKind
	offset int
}

type overviewAsks struct {
	mu   sync.Mutex
	list []overviewAsk
}

func (r *overviewAsks) add(kind music.SearchKind, offset int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.list = append(r.list, overviewAsk{kind, offset})
}

func (r *overviewAsks) all() []overviewAsk {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.list)
}

func (r *overviewAsks) count(kind music.SearchKind) int {
	n := 0
	for _, ask := range r.all() {
		if ask.kind == kind {
			n++
		}
	}
	return n
}

// overviewRoute 是当前音源某个真实分类的搜索页。
func overviewRoute(kind music.SearchKind) route {
	return route{page: pageSearch, src: "fake", query: overviewQuery, kind: kind}
}

// overviewData 是这个分类已经取到的数据。
func overviewData(a *app, kind music.SearchKind) *searchData {
	return a.searches[overviewRoute(kind)]
}

// overviewLoaded 等这些分类的搜索都落地：取到了结果，或留下了错误。
func overviewLoaded(t *testing.T, tt *ui.Tester, ch chan func(), a *app, kinds ...music.SearchKind) {
	t.Helper()
	until(t, ch, func() bool {
		for _, kind := range kinds {
			d := overviewData(a, kind)
			if d == nil || (!d.page.loaded && d.page.err == "") {
				return false
			}
		}
		return true
	})
	settled(tt)
}

// overviewAnswer 是当前音源对各分类的回答；没列出的分类一律报错，好暴露不该有的提问。
// albumsFailOnce 让专辑第一次被问时离线，重试才有结果。
func overviewAnswer(asked *overviewAsks, albumsFailOnce bool) func(string, music.SearchKind, int) (*music.SearchResult, error) {
	return func(_ string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked.add(kind, offset)
		// 按已记下的提问次数判定是不是第一次，不另存音源 goroutine 与测试共用的状态。
		if albumsFailOnce && kind == music.SearchAlbums && asked.count(music.SearchAlbums) == 1 {
			return nil, errors.New("offline")
		}
		switch kind {
		case music.SearchTracks:
			return &music.SearchResult{Tracks: []music.Track{song("t1", "夜航·现场")}}, nil
		case music.SearchAlbums:
			return &music.SearchResult{Albums: []music.Album{{ID: "al1", Name: "潮汐纪事"}}}, nil
		case music.SearchArtists:
			return &music.SearchResult{Artists: []music.Artist{{ID: "ar1", Name: "远岸电台"}}}, nil
		case music.SearchPlaylists:
			return &music.SearchResult{Playlists: []music.Playlist{{ID: "pl1", Name: "现场精选"}}}, nil
		}
		return nil, errors.New("unexpected kind " + string(kind))
	}
}

// 综合页只在点开之后补查缺的分类：歌曲沿用已有结果，节目不查，回到真实分类也不重取。
func TestSearchOverviewAsksOnlyMissingKinds(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	asked := &overviewAsks{}
	fake(a).search = overviewAnswer(asked, false)

	a.open(overviewRoute(music.SearchTracks))
	tt := ui.NewTester(a.view, 1200, 800)
	overviewLoaded(t, tt, ch, a, music.SearchTracks)

	if got := asked.all(); len(got) != 1 || got[0] != (overviewAsk{music.SearchTracks, 0}) {
		t.Fatalf("没点综合就问了 %+v，应只问歌曲一次", got)
	}

	if err := tt.Click(T("Overview")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	overviewLoaded(t, tt, ch, a, music.SearchAlbums, music.SearchArtists, music.SearchPlaylists)

	if a.route.id != searchOverviewID || a.route.kind != music.SearchTracks {
		t.Fatalf("进综合后的路由是 %+v，应带综合标记并保留真实分类", a.route)
	}
	for _, kind := range []music.SearchKind{music.SearchAlbums, music.SearchArtists, music.SearchPlaylists} {
		if n := asked.count(kind); n != 1 {
			t.Errorf("%s 被问了 %d 次，应为 1 次", kind, n)
		}
	}
	if n := asked.count(music.SearchTracks); n != 1 {
		t.Errorf("歌曲被问了 %d 次，综合应沿用已有结果", n)
	}
	if n := asked.count(music.SearchShows); n != 0 {
		t.Errorf("节目被问了 %d 次，综合不查节目", n)
	}

	// 点分类按钮回到真实分类只是换排法，已经取到的数据不再重取。
	albums := overviewData(a, music.SearchAlbums)
	if err := tt.Click(T("Albums")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	settled(tt)
	if a.route.id != "" || a.route.kind != music.SearchAlbums {
		t.Fatalf("回到分类后的路由是 %+v，应是真实的专辑搜索页", a.route)
	}
	if overviewData(a, music.SearchAlbums) != albums {
		t.Fatal("回到真实分类换掉了已经取到的专辑数据")
	}
	if got := asked.all(); len(got) != 4 {
		t.Fatalf("回到真实分类后又取了数：%+v", got)
	}
}

// 一个分类失败不影响其它分类，重试也只重发这一个分类。
func TestSearchOverviewRetriesOnlyTheFailedKind(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	asked := &overviewAsks{}
	fake(a).search = overviewAnswer(asked, true)

	a.open(overviewRoute(music.SearchTracks))
	tt := ui.NewTester(a.view, 1200, 800)
	overviewLoaded(t, tt, ch, a, music.SearchTracks)
	if err := tt.Click(T("Overview")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	overviewLoaded(t, tt, ch, a, music.SearchAlbums, music.SearchArtists, music.SearchPlaylists)

	albums := overviewData(a, music.SearchAlbums)
	if albums == nil || albums.page.err == "" {
		t.Fatalf("失败的专辑分类没有留下错误：%+v", albums)
	}
	if !tt.HasText("远岸电台") || !tt.HasText("现场精选") {
		t.Fatalf("一个分类失败带走了其它分类：%v", tt.Texts())
	}

	before := len(asked.all())
	if err := tt.Click(T("Retry")); err != nil {
		t.Fatal(err)
	}
	overviewLoaded(t, tt, ch, a, music.SearchAlbums)

	after := asked.all()[before:]
	if len(after) != 1 || after[0] != (overviewAsk{music.SearchAlbums, 0}) {
		t.Fatalf("重试问了 %+v，应只重发专辑一次", after)
	}
	if albums.page.err != "" || len(albums.res.Albums) != 1 {
		t.Fatalf("重试后专辑分类仍是 %+v", albums.page)
	}
	if !tt.HasText("潮汐纪事") || !tt.HasText("远岸电台") || !tt.HasText("现场精选") {
		t.Fatalf("重试后页面缺结果：%v", tt.Texts())
	}
}

// 综合里点歌只插播一首、原队列续接；点歌手或专辑只开详情，不动播放。
func TestSearchOverviewPicksAndOpensDetails(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	asked := &overviewAsks{}
	pick := song("t1", "夜航·现场")
	pick.Artists = []music.Artist{{ID: "ar1", Name: "远岸电台"}}
	pick.Album = music.Album{ID: "al1", Name: "潮汐纪事"}
	fake(a).search = func(_ string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked.add(kind, offset)
		switch kind {
		case music.SearchTracks:
			return &music.SearchResult{Tracks: []music.Track{pick}}, nil
		case music.SearchAlbums:
			return &music.SearchResult{Albums: []music.Album{{ID: "al2", Name: "巡演现场"}}}, nil
		case music.SearchArtists:
			return &music.SearchResult{Artists: []music.Artist{{ID: "ar2", Name: "北纬广播"}}}, nil
		case music.SearchPlaylists:
			return &music.SearchResult{Playlists: []music.Playlist{{ID: "pl1", Name: "现场精选"}}}, nil
		}
		return nil, errors.New("unexpected kind " + string(kind))
	}

	// queue 是插播之后的队列：只多出点中的那一首，原队列顺序不变。
	queue := []string{"current", "t1", "later"}

	a.pl.Cue(sourced(song("current", "Current"), song("later", "Later")))
	a.open(overviewRoute(music.SearchTracks))
	tt := ui.NewTester(a.view, 1200, 800)
	// opens 断言点开 name 之后停在 want 这个详情页，队列仍是 queue。
	opens := func(name string, want route) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		if a.route != want {
			t.Fatalf("点 %s 打开了 %+v，应是当前音源的 %+v", name, a.route, want)
		}
		assertUpcomingIDs(t, a, queue)
	}
	overviewLoaded(t, tt, ch, a, music.SearchTracks)
	if err := tt.Click(T("Overview")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	overviewLoaded(t, tt, ch, a, music.SearchAlbums, music.SearchArtists, music.SearchPlaylists)

	if err := tt.Click("夜航·现场"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	assertUpcomingIDs(t, a, queue)
	if cur := a.pl.Current(); cur == nil || cur.ID != "t1" {
		t.Fatalf("当前播放是 %+v，应是点中的这首", cur)
	}

	opens("巡演现场", route{page: pageAlbum, src: "fake", id: "al2"})

	overview := overviewRoute(music.SearchTracks)
	overview.id = searchOverviewID
	a.show(overview)
	tt.Frame()
	settled(tt)
	opens("北纬广播", route{page: pageArtist, src: "fake", id: "ar2"})

	if got := asked.all(); len(got) != 4 {
		t.Fatalf("进出综合又取了数：%+v", got)
	}
}

// 综合只是当前音源的排法：切到全部来源时，交给音源的仍是真实分类。
func TestSearchOverviewAllSourcesNeverSendsTheOverviewKind(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	asked := &overviewAsks{}
	answer := func(_ string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked.add(kind, offset)
		return &music.SearchResult{}, nil
	}
	fake(a).search = answer
	other := newFakeSource("Other")
	other.search = answer
	addFake(a, other)

	a.open(overviewRoute(music.SearchTracks))
	tt := ui.NewTester(a.view, 1200, 800)
	overviewLoaded(t, tt, ch, a, music.SearchTracks)
	if err := tt.Click(T("Overview")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	overviewLoaded(t, tt, ch, a, music.SearchAlbums, music.SearchArtists, music.SearchPlaylists)

	if err := tt.Click(T("All Sources")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	until(t, ch, func() bool { return a.cross != nil && a.cross.settled() })
	settled(tt)

	if !a.settings.SearchAll {
		t.Fatal("没有切到全部来源")
	}
	for _, ask := range asked.all() {
		switch ask.kind {
		case music.SearchTracks, music.SearchAlbums, music.SearchArtists, music.SearchPlaylists, music.SearchShows:
		default:
			t.Fatalf("把伪分类 %q 交给了音源：%+v", ask.kind, asked.all())
		}
	}
	if a.route.kind != music.SearchTracks {
		t.Fatalf("综合把真实分类改成了 %q", a.route.kind)
	}
}

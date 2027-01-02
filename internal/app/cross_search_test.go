package app

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 搜索结果的右键和更多菜单都只插入所选版本；没有当前曲时直接开播，不应提示还要等下一首。
func TestSearchSongMenuPlayNext(t *testing.T) {
	for _, entry := range []string{"right-click", "more", "empty"} {
		t.Run(entry, func(t *testing.T) {
			a := newTestApp()
			tracks := sourced(song("studio", "Blue"), song("live", "Blue (Live)"))
			a.route = route{page: pageSearch, src: a.id, query: "Blue", kind: music.SearchTracks}
			a.searches[a.route] = &searchData{res: music.SearchResult{Tracks: tracks}, page: paged{loaded: true}}
			if entry != "empty" {
				a.pl.Cue(sourced(song("current", "Current"), song("later", "Later"), song("last", "Last")))
				a.pl.Hold(42 * time.Second)
			}
			tt := ui.NewTesterWith(a.view, 880, 580, ui.TesterOptions{ReduceMotion: true})
			settled(tt)
			if entry == "right-click" {
				if err := tt.RightClick(tracks[1].Name); err != nil {
					t.Fatal(err)
				}
			} else if err := tt.Click(Tf("More: %s", tracks[1].Name)); err != nil {
				t.Fatal(err)
			}
			saveHoverFrame(t, tt, "search-play-next-"+entry)
			if err := chooseMenuItem(tt, T("Play Next")); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if entry == "empty" {
				assertUpcomingIDs(t, a, []string{"live"})
				if tr := a.pl.Current(); tr == nil || tr.ID != "live" {
					t.Fatalf("empty queue did not start the selected version: %+v", tr)
				}
				if tt.HasText(T("Playing next")) {
					t.Fatal("the song is already current, but the notice says it will play next")
				}
				return
			}
			assertUpcomingIDs(t, a, []string{"current", "live", "later", "last"})
			if a.pl.Current().ID != "current" || !a.pl.Playing() || a.pl.Position() != 42*time.Second {
				t.Fatal("search menu interrupted playback")
			}
		})
	}
}

// 搜索行快捷操作只作用于悬停的版本，下一首和制卡不应触发行播放。
func TestSearchRowActions(t *testing.T) {
	a := newTestApp()
	a.route = route{page: pageSearch, src: "fake"}
	a.settings.SearchAll = true
	a.pl.Cue([]music.Track{song("a", "Original")})
	tracks := []music.Track{song("b", "看得见的风 (Live)", "拾光乐队")}
	tracks[0].Source = "fake"
	tracks[0].Album.Name = "越过山谷"
	played := 0
	tt := ui.NewTester(func() {
		a.trackRowPlay(tracks, 0, true, "", false, nil, func() { played++ })
	}, 840, 64)
	settled(tt)
	if err := tt.Hover(tracks[0].Name); err != nil {
		t.Fatal(err)
	}
	tt.Advance(rowRestTime + 200*time.Millisecond)
	saveHoverFrame(t, tt, "search-actions")
	if err := tt.Click("Play Next"); err != nil {
		t.Fatal(err)
	}
	q := a.pl.Queue()
	if played != 0 || len(q) != 2 || q[1].ID != "b" || q[1].Source != "fake" {
		t.Fatalf("play count=%d queue=%v", played, q)
	}
	if err := tt.Click("Share Card…"); err != nil || a.sharing == nil || a.sharing.track.ID != "b" || played != 0 {
		t.Fatalf("wrong card or played on share: %v", err)
	}
	if err := tt.Click("Play now"); err != nil || played != 1 {
		t.Fatalf("play count=%d err=%v", played, err)
	}
}

// crossSource 是一个来源在跨源搜索里收到的提问。
type crossSource struct {
	source string
	searchRequest
}

// 一个来源失败只影响它自己：别的组保留结果，重试也只重发它。
func TestCrossSearchFailureStaysInItsGroup(t *testing.T) {
	a := newTestApp()
	a.settings.SearchAll = true
	asked := make(chan crossSource, 8)
	fake(a).search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- crossSource{source: "fake", searchRequest: searchRequest{q, kind, offset}}
		return &music.SearchResult{Tracks: []music.Track{{ID: "fake-1", Name: "Local Song"}}}, nil
	}
	crossSearchOf(t, a, "Alpha", "Alpha Song", asked)

	// Beta 第一次报错，重试后才有结果。
	beta := newFakeSource("Beta")
	attempts := 0
	beta.search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- crossSource{source: "Beta", searchRequest: searchRequest{q, kind, offset}}
		attempts++
		if attempts == 1 {
			return nil, errors.New("offline")
		}
		return &music.SearchResult{Tracks: []music.Track{{ID: "beta-1", Name: "Beta Song"}}}, nil
	}
	addFake(a, beta)

	ch := posts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	a.search("MyGO")
	tt.Frame()
	until(t, ch, func() bool { return a.cross != nil && a.cross.settled() })
	tt.Frame()

	if !tt.HasText("Alpha Song") || !tt.HasText("Local Song") {
		t.Error("a failed source took the other groups with it")
	}
	if !tt.HasText("The search failed: offline") {
		t.Error("the failed group does not say why")
	}
	if _, ok := tt.Find("Retry"); !ok {
		t.Fatal("no Retry in the failed group")
	}
	seen := map[string]int{}
	for len(seen) < 3 {
		got := wait(t, asked, "the first round")
		seen[got.source]++
	}
	for _, id := range []string{"fake", "Alpha", "Beta"} {
		if seen[id] != 1 {
			t.Fatalf("the first round asked %s %d times: %v", id, seen[id], seen)
		}
	}
	select {
	case extra := <-asked:
		t.Fatalf("the first round asked %s once more", extra.source)
	default:
	}

	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	until(t, ch, func() bool { return a.cross.settled() })
	tt.Frame()

	got := wait(t, asked, "the retry")
	if got.source != "Beta" || got.offset != 0 {
		t.Errorf("retry asked %+v", got)
	}
	select {
	case other := <-asked:
		t.Errorf("retry also asked %s", other.source)
	default:
	}
	if !tt.HasText("Beta Song") {
		t.Error("the retried group does not show what it found")
	}
	if !tt.HasText("Alpha Song") {
		t.Error("the retry cleared another group")
	}
}

// 组内加载更多只让这个来源按自己的 offset 续页，其它组不动。
func TestCrossSearchLoadsMoreInOneGroup(t *testing.T) {
	a := newTestApp()
	a.settings.SearchAll = true
	asked := make(chan crossSource, 16)
	fake(a).search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- crossSource{source: "fake", searchRequest: searchRequest{q, kind, offset}}
		if offset == 0 {
			return &music.SearchResult{
				Tracks: []music.Track{{ID: "l1", Name: "Local One"}, {ID: "l2", Name: "Local Two"}},
				More:   true,
			}, nil
		}
		return &music.SearchResult{Tracks: []music.Track{{ID: "l3", Name: "Local Three"}}}, nil
	}
	crossSearchOf(t, a, "Alpha", "Alpha Song", asked)

	ch := posts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	a.search("MyGO")
	tt.Frame()
	until(t, ch, func() bool { return a.cross != nil && a.cross.settled() })
	tt.Frame()

	seen := map[string]int{}
	for len(seen) < 2 {
		got := wait(t, asked, "the first round")
		seen[got.source]++
	}
	if _, ok := tt.Find("Load More"); !ok {
		t.Fatal("no Load More in the group that has a next page")
	}

	if err := tt.Click("Load More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	until(t, ch, func() bool { return a.cross.settled() })
	tt.Frame()

	got := wait(t, asked, "the next page")
	if got.source != "fake" || got.offset != 2 {
		t.Errorf("load more asked %+v", got)
	}
	select {
	case other := <-asked:
		t.Errorf("load more also asked %s", other.source)
	default:
	}
	if !tt.HasText("Local Three") {
		t.Error("the next page is not shown")
	}
	if !tt.HasText("Alpha Song") {
		t.Error("load more changed another group")
	}
}

// 窄窗把专辑移到歌手旁，点场次仍应打开该音源的专辑，不能触发行播放。
func TestCrossSearchCompactAlbumLink(t *testing.T) {
	a := newTestApp()
	a.settings.SearchAll = true
	alpha := newFakeSource("Alpha")
	alpha.search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
		return &music.SearchResult{Tracks: []music.Track{{
			ID: "1", Name: "晴天 (Live)", Artists: []music.Artist{{Name: "乐手"}},
			Album: music.Album{ID: "8", Name: "2004 演唱会"},
		}}}, nil
	}
	addFake(a, alpha)
	ch := posts(a)
	tt := ui.NewTester(a.view, 880, 580)
	a.search("晴天")
	tt.Frame()
	until(t, ch, func() bool { return a.cross != nil && a.cross.settled() })
	tt.Frame()
	if err := tt.Click("2004 演唱会"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route != (route{page: pageAlbum, src: "Alpha", id: "8"}) || a.pl.Current() != nil {
		t.Fatalf("opened %+v, playing %+v", a.route, a.pl.Current())
	}
}

// 点某组的歌，队列保留它的来源，取流走原音源，当前来源不变。
func TestCrossSearchPlaysFromItsOwnSource(t *testing.T) {
	a := newTestApp()
	a.settings.SearchAll = true
	fake(a).search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
		return &music.SearchResult{Tracks: []music.Track{{ID: "l-1", Name: "Local Song"}}}, nil
	}

	alpha := newFakeSource("Alpha")
	alpha.search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
		return &music.SearchResult{Tracks: []music.Track{{ID: "a-1", Name: "Alpha Song"}}}, nil
	}
	streamed := make(chan string, 4)
	alpha.stream = func(id, quality string) (*music.Stream, error) {
		streamed <- id
		return nil, music.ErrUnavailable
	}
	addFake(a, alpha)

	ch := posts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	a.search("MyGO")
	tt.Frame()
	until(t, ch, func() bool { return a.cross != nil && a.cross.settled() })
	tt.Frame()

	if err := tt.Click("Alpha Song"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	q := a.pl.Queue()
	if len(q) != 1 || q[0].ID != "a-1" || q[0].Source != "Alpha" {
		t.Fatalf("queued %+v", q)
	}
	if got := wait(t, streamed, "the stream"); got != "a-1" {
		t.Errorf("asked source Alpha for %q", got)
	}
	if a.library.id != "fake" || a.route.src != "fake" {
		t.Errorf("switched to %s (route %s)", a.library.id, a.route.src)
	}
}

// 来源 chip 只筛当前显示，不再向任何来源发请求。
func TestCrossSearchFiltersBySourceChip(t *testing.T) {
	a := newTestApp()
	a.settings.SearchAll = true
	asked := make(chan crossSource, 16)
	fake(a).search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- crossSource{source: "fake", searchRequest: searchRequest{q, kind, offset}}
		return &music.SearchResult{Tracks: []music.Track{{ID: "l1", Name: "Local Song"}}}, nil
	}
	crossSearchOf(t, a, "Alpha", "Alpha Song", asked)
	crossSearchOf(t, a, "Beta", "Beta Song", asked)

	ch := posts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	a.search("MyGO")
	tt.Frame()
	until(t, ch, func() bool { return a.cross != nil && a.cross.settled() })
	tt.Frame()
	seen := map[string]int{}
	for len(seen) < 3 {
		got := wait(t, asked, "the first round")
		seen[got.source]++
	}

	if err := tt.Click(Tf("Filter by source: %s", "Alpha")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Alpha Song") {
		t.Error("the chosen source is not shown")
	}
	if tt.HasText("Local Song") || tt.HasText("Beta Song") {
		t.Error("another source is still shown")
	}
	settled(tt)
	alpha := tabPoint(t, tt, Tf("Filter by source: %s", "Alpha"))
	beta := tabPoint(t, tt, Tf("Filter by source: %s", "Beta"))
	tt.PressButton(alpha, 0, 1)
	tt.MoveTo(beta)
	if !tt.HasText("Alpha Song") || tt.HasText("Beta Song") {
		t.Fatal("dragging changed the results before release")
	}
	tt.ReleaseButton(beta, 0)
	settled(tt)
	if tt.HasText("Alpha Song") || !tt.HasText("Beta Song") {
		t.Fatal("drag did not filter the existing results")
	}
	tt.Wheel(beta, 0, -40, false, 0)
	settled(tt)
	if !tt.HasText("Alpha Song") || tt.HasText("Beta Song") || a.id != "fake" {
		t.Fatal("wheel did not filter independently of the active source")
	}
	select {
	case extra := <-asked:
		t.Errorf("filtering asked %s", extra.source)
	default:
	}

	if err := tt.Click("All"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Local Song") || !tt.HasText("Beta Song") {
		t.Error("choosing All does not bring the other sources back")
	}
}

// crossSearchOf 让一个来源回答一首歌，并记下它被问了什么。
func crossSearchOf(t *testing.T, a *app, id, songName string, asked chan<- crossSource) {
	t.Helper()
	src := newFakeSource(id)
	src.info.Name = id
	src.search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- crossSource{source: id, searchRequest: searchRequest{q, kind, offset}}
		return &music.SearchResult{Tracks: []music.Track{{ID: id + "-1", Name: songName}}}, nil
	}
	addFake(a, src)
}

// “全部来源”让每个能搜的来源各答一次，结果按来源分组显示。
func TestCrossSearchGroupsBySource(t *testing.T) {
	a := newTestApp()
	asked := make(chan crossSource, 8)
	fake(a).search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- crossSource{source: "fake", searchRequest: searchRequest{q, kind, offset}}
		return &music.SearchResult{Tracks: []music.Track{{ID: "fake-1", Name: "Local Song"}}}, nil
	}
	crossSearchOf(t, a, "Alpha", "Alpha Song", asked)
	crossSearchOf(t, a, "Beta", "Beta Song", asked)

	ch := posts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Search"); err != nil {
		t.Fatal(err)
	}
	tt.Type("MyGO")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	// 切换前那一次只问当前来源，先把它取走，免得混进下面的三组里。
	if got := wait(t, asked, "the active source's search"); got.source != "fake" || got.offset != 0 {
		t.Fatalf("before switching, %+v", got)
	}
	if err := tt.Click("All Sources"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	until(t, ch, func() bool { return a.cross != nil && a.cross.settled() })
	tt.Frame()

	seen := map[string]int{}
	for range 3 {
		got := wait(t, asked, "a source's search")
		if got.query != "MyGO" || got.kind != music.SearchTracks || got.offset != 0 {
			t.Errorf("%s searched %+v", got.source, got.searchRequest)
		}
		seen[got.source]++
	}
	for _, id := range []string{"fake", "Alpha", "Beta"} {
		if seen[id] != 1 {
			t.Errorf("%s searched %d times, want 1", id, seen[id])
		}
	}
	for _, text := range []string{"Local Song", "Alpha Song", "Beta Song"} {
		if !tt.HasText(text) {
			t.Errorf("the page does not show %q", text)
		}
	}
}

// 登录和配置错误不能打断浏览，同名同号录音合并后仍可拆开全选和按平台独立点播。
func TestCrossSearchKeepsNamesAndIsolatesAccountErrors(t *testing.T) {
	a := newTestApp()
	a.settings.SearchAll = true
	answer := func(string, music.SearchKind, int) (*music.SearchResult, error) {
		return &music.SearchResult{Tracks: []music.Track{song("same", "Blue", "Band")}}, nil
	}
	fake(a).search = answer
	other := newFakeSource("Other")
	other.search = answer
	addFake(a, other)
	for name, failure := range map[string]error{"SignIn": music.ErrSignIn, "Setup": music.ErrSetup} {
		src := newFakeSource(name)
		src.search = func(string, music.SearchKind, int) (*music.SearchResult, error) { return nil, failure }
		addFake(a, src)
	}
	ch := posts(a)
	tt := ui.NewTester(a.view, 880, 580)
	a.search("Blue")
	tt.Frame()
	until(t, ch, func() bool { return a.cross != nil && a.cross.settled() })
	settled(tt)
	if a.route.page != pageSearch || ensureSignal(&a.signIn.open).Peek() {
		t.Fatal("单个来源的错误打断了联搜")
	}
	if len(a.rowKeys.tracks) != 1 {
		t.Fatal("同一录音没有合成一行")
	}
	tt.Resize(1180, 800)
	settled(tt)
	clickDownloadUI(t, tt, "Versions of Blue")
	clickDownloadUI(t, tt, "Split version from Other")
	tt.Resize(880, 580)
	settled(tt)
	clickDownloadUI(t, tt, T("Select"))
	clickDownloadUI(t, tt, T("Select All"))
	if len(a.trackSelect.selected) != 2 {
		t.Fatalf("拆分后未能选中两个来源：%v", a.trackSelect.selected)
	}
	clickDownloadUI(t, tt, T("Done"))
	if err := tt.Click("Other"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if err := tt.Click("Blue"); err != nil {
		t.Fatal(err)
	}
	if got := a.pl.Current(); got == nil || got.Source != "Other" || len(a.pl.Queue()) != 1 {
		t.Fatalf("按音源筛选后插播了错误版本：%+v", got)
	}
}

// 联搜歌单按支持的音源续页，右键入队和打开详情都不能串到当前音源的同号歌单。
func TestCrossSearchPlaylistOrigin(t *testing.T) {
	a := newTestApp()
	a.pl.Cue(sourced(song("now", "Playing")))
	a.settings.SearchAll = true
	ch := posts(a)
	fake(a).search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
		return &music.SearchResult{Playlists: []music.Playlist{{ID: "same", Name: "Local list"}}}, nil
	}
	unsupported := newFakeSource("songs-only")
	delete(unsupported.caps, "playlist")
	addFake(a, unsupported)
	other := newFakeSource("Other")
	other.search = func(_ string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		if kind != music.SearchPlaylists {
			return nil, errors.New("unexpected search kind")
		}
		if offset == 0 {
			return &music.SearchResult{Playlists: []music.Playlist{{ID: "1", Name: "First list"}}, More: true}, nil
		}
		if offset != 1 {
			return nil, errors.New("wrong offset")
		}
		return &music.SearchResult{Playlists: []music.Playlist{{ID: "same", Name: "Other list"}}}, nil
	}
	lib := addFake(a, other)
	lib.playlists["same"] = &music.Playlist{ID: "same", Name: "Other list", Tracks: []music.Track{song("track", "Track")}}
	a.open(route{page: pageSearch, query: "list", kind: music.SearchPlaylists})
	tt := ui.NewTester(a.view, 880, 580)
	tt.Frame()
	until(t, ch, func() bool { return a.cross != nil && a.cross.settled() })
	settled(tt)
	if len(a.cross.groups) != 2 {
		t.Fatal("queried a source without playlist support")
	}
	clickPlaying(t, tt, "Load More")
	until(t, ch, a.cross.settled)
	settled(tt)
	saveHoverFrame(t, tt, "search-playlists")
	if err := tt.RightClick("Other list"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Add to Queue"); err != nil {
		t.Fatal(err)
	}
	q := a.pl.Queue()
	if len(q) != 2 || q[1].Source != "Other" || q[1].ID != "track" || a.id != "fake" || a.pl.Current().ID != "now" {
		t.Fatalf("wrong source or interrupted playback: %+v", q)
	}
	settled(tt)
	clickPlaying(t, tt, "Other list")
	if a.route.page != pagePlaylist || a.route.src != "Other" || a.route.id != "same" {
		t.Fatalf("opened %+v", a.route)
	}
}

// 保留搜索类别，只有切回缺少该能力的音源才回退到歌曲。
func TestCrossSearchScopeKeepsKind(t *testing.T) {
	a := catalogApp()
	ch := posts(a)
	fake(a).search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
		return &music.SearchResult{Albums: []music.Album{{ID: "8", Name: "迷跡波"}}}, nil
	}
	a.open(route{page: pageSearch, query: "MyGO", kind: music.SearchTracks})
	tt := ui.NewTester(a.view, 1243, 790)
	settled(tt)
	saveHoverFrame(t, tt, "search-songs")
	clickPlaying(t, tt, "Albums")
	settled(tt)
	clickPlaying(t, tt, "All Sources")
	tt.Frame()
	until(t, ch, func() bool { return a.cross != nil && a.cross.settled() })
	if a.cross.kind != music.SearchAlbums || a.route.kind != music.SearchAlbums {
		t.Fatal("changing scope lost the album category")
	}
	settled(tt)
	clickPlaying(t, tt, "This Source")
	if a.route.kind != music.SearchAlbums || a.settings.SearchAll {
		t.Fatal("switching back lost the album category")
	}
}

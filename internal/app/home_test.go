package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// localApp has only the built-in source, keeping its data in a directory of
// the test's, with no folders yet.
func localApp(t *testing.T) *app {
	t.Helper()
	a := newTestApp()
	a.local = local.New(t.TempDir())
	a.libs = nil
	a.allLibs = nil
	a.library = addFake(a, a.local)
	bump(a.pageRev)
	a.route = route{page: pageHome, src: local.ID}
	return a
}

// A source's own Home shows what it makes up, as a card's click shows: its
// first section of tracks as the feature card, and the rest as shelves.
func TestHomeShowsTheSourcesSections(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	fake(a).home = func() (*music.Browse, error) {
		return &music.Browse{Sections: []music.Section{
			{Title: "For You", Tracks: []music.Track{song("1", "一")}},
			{Title: "New Albums", Albums: []music.Album{{ID: "8", Name: "迷跡波"}}},
			{Title: "Popular", Playlists: []music.Playlist{{ID: "42", Name: "飙升榜"}}},
		}}, nil
	}
	a.loadHome(a.library)
	runPost(t, ch)
	tt := ui.NewTester(a.view, 1200, 1400)
	tt.Frame()
	if _, ok := tt.Find("For You"); !ok {
		t.Fatal("no feature card")
	}
	if err := tt.Click("迷跡波"); err != nil {
		t.Fatal(err)
	}
	if a.route != (route{page: pageAlbum, src: "fake", id: "8"}) {
		t.Fatalf("the album's card opened %+v", a.route)
	}
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if err := tt.Click("飙升榜"); err != nil {
		t.Fatal(err)
	}
	if a.route != (route{page: pagePlaylist, src: "fake", id: "42"}) {
		t.Fatalf("the playlist's card opened %+v", a.route)
	}
}

// browseApp's source answers with a page of what a page is called, which the
// test finds in asked.
func browseApp() (*app, chan func(), chan string) {
	a := newTestApp()
	ch := posts(a)
	without(a, "isLiked")
	asked := make(chan string, 8)
	fake(a).browse = func(page string) (*music.Browse, error) {
		asked <- page
		return &music.Browse{Title: "Page " + page, Sections: []music.Section{{Tracks: []music.Track{song(page+"-1", "Song of "+page)}}}}, nil
	}
	return a, ch, asked
}

// A section's See All opens the page with the rest of it, once, which back
// and forward go to and from without asking again.
func TestSeeAllOpensBrowsePage(t *testing.T) {
	a, ch, asked := browseApp()
	a.home = &music.Browse{Sections: []music.Section{{Title: "New Albums", Albums: []music.Album{{ID: "8", Name: "迷跡波"}}, MorePage: "albums"}}}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("New Albums · See All"); err != nil {
		t.Fatal(err)
	}
	browse := route{page: pageBrowse, src: "fake", id: "albums"}
	if a.route != browse {
		t.Fatalf("opened %+v", a.route)
	}
	if page := wait(t, asked, "the page"); page != "albums" {
		t.Fatalf("asked for %q", page)
	}
	runPost(t, ch)
	tt.Frame()
	if _, ok := tt.Find("Page albums"); !ok {
		t.Fatalf("the page shows %q", tt.Texts())
	}

	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if a.route != (route{page: pageHome, src: "fake"}) {
		t.Fatalf("back went to %+v", a.route)
	}
	tt.Key(0, ui.KeyForward)
	tt.Frame()
	if a.route != browse {
		t.Fatalf("forward went to %+v", a.route)
	}
	if _, ok := tt.Find("Page albums"); !ok || len(asked) > 0 {
		t.Errorf("shows %q, asked %d more", tt.Texts(), len(asked))
	}
}

// A page a source made up, opened again a while after it loaded, is asked
// for anew, showing as it was until the answer comes. It was kept until the
// app restarted, so a page of songs played lately never caught up.
func TestBrowsePageFreshensWhenOpenedLater(t *testing.T) {
	a, ch, asked := browseApp()
	a.home = &music.Browse{Sections: []music.Section{{Title: "New Albums", Albums: []music.Album{{ID: "8", Name: "迷跡波"}}, MorePage: "albums"}}}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("New Albums · See All"); err != nil {
		t.Fatal(err)
	}
	wait(t, asked, "the page")
	runPost(t, ch)
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	a.library.browses["albums"].at = time.Now().Add(-listsFresh - time.Second)
	tt.Key(0, ui.KeyForward)
	tt.Frame()
	if page := wait(t, asked, "the page again"); page != "albums" {
		t.Fatalf("asked for %q", page)
	}
	if _, ok := tt.Find("Page albums"); !ok {
		t.Errorf("showed %q while asking again", tt.Texts())
	}
	runPost(t, ch)
}

// A section's Link opens the page it names, on a page that a link led to too,
// and a track listed on such a page plays from there.
func TestLinkOpensBrowsePage(t *testing.T) {
	a, ch, asked := browseApp()
	a.home = &music.Browse{Sections: []music.Section{{Title: "Moods", Links: []music.Link{{Title: "Calm", Page: "calm"}}}}}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Calm"); err != nil {
		t.Fatal(err)
	}
	if a.route != (route{page: pageBrowse, src: "fake", id: "calm"}) {
		t.Fatalf("opened %+v", a.route)
	}
	wait(t, asked, "the page")
	runPost(t, ch)
	tt.Frame()
	if err := tt.Click("Song of calm"); err != nil {
		t.Fatal(err)
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != "calm-1" {
		t.Errorf("playing %+v", cur)
	}
}

// An entry a source adds to the sidebar opens the page it names, and is gone
// with the capability of browsing.
func TestNavItemOpensBrowsePage(t *testing.T) {
	a, _, asked := browseApp()
	fake(a).info.Navigation = []music.NavItem{{Title: "Top Songs", Page: "top", Icon: "chart"}}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Top Songs"); err != nil {
		t.Fatal(err)
	}
	if a.route != (route{page: pageBrowse, src: "fake", id: "top"}) {
		t.Fatalf("opened %+v", a.route)
	}
	if page := wait(t, asked, "the page"); page != "top" {
		t.Fatalf("asked for %q", page)
	}
	without(a, "browse")
	bump(a.pageRev)
	tt.Frame()
	if _, ok := tt.Find("Top Songs"); ok {
		t.Error("the entry stayed without browsing")
	}
}

// A source's Navigation is its sidebar, in its order and by its names, leaving out
// what it doesn't list and what it can't do; with none it gets the app's pages.
func TestNavigationIsTheSidebar(t *testing.T) {
	a, _, _ := browseApp()
	f := fake(a)
	f.caps["stations"], f.caps["liked"], f.caps["shows"] = true, true, true
	f.info.Navigation = []music.NavItem{
		{Title: "Top Songs", Page: "top", Icon: "chart"},
		{Title: "My FM", Builtin: "stations"},
		{Builtin: "home"},
		{Title: "Not Possible", Builtin: "savedAlbums"},
		{Title: "Nonsense", Builtin: "nope"},
	}
	a.library.caps = probeCaps(f)
	without(a, "savedAlbums")
	got := func() []string {
		var labels []string
		for _, item := range a.sidebarItems() {
			labels = append(labels, item.label)
		}
		return labels
	}
	if labels := strings.Join(got(), ","); labels != "Top Songs,My FM,Home" {
		t.Fatalf("sidebar: %s", labels)
	}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("My FM"); err != nil {
		t.Fatal(err)
	}
	if a.route.page != pageStations {
		t.Fatalf("opened %+v", a.route)
	}
	if _, ok := tt.Find("Liked Songs"); ok {
		t.Error("an entry the source didn't list")
	}
	f.info.Navigation = nil
	if labels := strings.Join(got(), ","); labels != "Home,Liked Songs,Radio,Podcasts" {
		t.Fatalf("default sidebar: %s", labels)
	}
}

// With no Home of its own, a source's shows what it played lately, which plays,
// and its playlists, which open.
func TestHomeFallsBackToRecentAndPlaylists(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	without(a, "home", "isLiked")
	fake(a).recent = func() ([]music.Track, error) { return []music.Track{song("1", "一")}, nil }
	fake(a).playlists = func() ([]music.Playlist, error) { return []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}, nil }
	a.loadHome(a.library)
	a.loadMine(a.library)
	until(t, ch, func() bool { return len(a.recent) > 0 && len(a.mine) > 0 })
	a.mineCollapsed = true // for the card to be the one thing showing it
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("一"); err != nil {
		t.Fatal(err)
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != "1" {
		t.Fatalf("playing %+v", cur)
	}
	if err := tt.Click("通勤"); err != nil {
		t.Fatal(err)
	}
	if a.route != (route{page: pagePlaylist, src: "fake", id: "10"}) {
		t.Errorf("opened %+v", a.route)
	}
}

// 最近播放和全部歌单跟随整页音源切换；同号歌曲、同号歌单不能串台，切换本身不打断播放。
func TestRecentPlaybackUsesOriginalSource(t *testing.T) {
	a := newTestApp()
	without(a, "isLiked")
	first := a.library
	_, other := addOther(a)
	first.mine = []music.Playlist{{ID: "p", Name: "First list"}}
	other.saved = []music.Playlist{{ID: "p", Name: "Second list"}}
	other.playlists["p"] = &other.saved[0]
	first.mineCollapsed, other.savedCollapsed = true, true
	a.recentTracks = []music.Track{
		{ID: "1", Source: "gone", Name: "Removed"},
		{ID: "1", Source: first.id, Name: "Original"},
		{ID: "1", Source: other.id, Name: "Other recording"},
	}
	first.recent = a.recentTracks[1:2]
	other.recent = []music.Track{{ID: "2", Name: "Another song"}}
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	clickShortcut(t, tt, "Original")
	if q := a.pl.Queue(); len(q) != 1 || q[0].Source != first.id {
		t.Fatalf("home mixed recent tracks: %+v", q)
	}
	chooseSource(t, tt, other.name())
	settled(tt)
	if a.pl.Current().Source != first.id || len(a.pl.Queue()) != 1 || a.library != other {
		t.Fatal("switching libraries replaced playback")
	}
	if _, ok := tt.Find("First list"); ok {
		t.Fatal("the first source's playlist stayed on Home")
	}
	clickShortcut(t, tt, T("Your Playlists")+" · "+T("See All"))
	settled(tt)
	if a.route.page != pagePlaylists || a.route.src != other.id {
		t.Fatalf("opened a different shelf: %+v", a.route)
	}
	if _, ok := tt.Find("First list"); ok {
		t.Fatal("See All brought back the first source's playlist")
	}
	clickShortcut(t, tt, "Second list")
	if a.route != (route{page: pagePlaylist, src: other.id, id: "p"}) {
		t.Fatalf("opened the wrong playlist: %+v", a.route)
	}
	clickShortcut(t, tt, T("Recently Played"))
	clickShortcut(t, tt, "Other recording")
	q := a.pl.Queue()
	if len(q) != 2 || q[0].Source != other.id || q[1].Source != other.id || q[1].ID != "2" || a.pl.Current().Source != other.id {
		t.Fatalf("wrong recording or mixed sources: %+v", q)
	}
}

// 推荐到达前后都保留首页个人歌单，避免首屏闪动并取代可操作的缓存。
func TestHomeKeepsPlaylistsWhileRecommendationsLoad(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	without(a, "isLiked")
	answer := make(chan struct{})
	fake(a).home = func() (*music.Browse, error) {
		<-answer
		return &music.Browse{Sections: []music.Section{{Title: "推荐歌单", Playlists: []music.Playlist{{ID: "20", Name: "夜跑"}}}}}, nil
	}
	fake(a).playlists = func() ([]music.Playlist, error) { return []music.Playlist{{ID: "10", Name: "通勤", Mine: true}}, nil }
	a.mineCollapsed = true // for the sidebar not to list it either
	a.loadHome(a.library)
	a.loadMine(a.library)
	until(t, ch, func() bool { return len(a.mine) > 0 })
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	before, ok := tt.Find("通勤")
	if !ok {
		t.Error("missing library while recommendations load")
	}
	close(answer)
	until(t, ch, func() bool { return a.home != nil })
	tt.Frame()
	if after, ok := tt.Find("通勤"); !ok || after.Y != before.Y || !tt.HasText("夜跑") {
		t.Error("loading recommendations displaced the personal shelf")
	}
}

// Home can show cached playlists while the account lookup is still pending.
func TestHomeShowsCachedPlaylistsWhileAccountLoads(t *testing.T) {
	a := newTestApp()
	lib := a.library
	lib.started, lib.homeLoading, lib.accountAsked = true, false, false
	lib.home = nil
	lib.mine = []music.Playlist{{ID: "cached", Name: "缓存歌单", Mine: true}}
	a.mineCollapsed = true // 折叠侧栏，确保断言命中首页主体中的歌单。
	blocked := make(chan struct{})
	defer close(blocked)
	fake(a).account = func() (*music.Account, error) {
		<-blocked
		return nil, nil
	}
	a.loadAccount(lib)

	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if _, ok := tt.Find("缓存歌单"); !ok {
		t.Fatalf("账号仍在加载时隐藏了缓存歌单：%q", tt.Texts())
	}
	if _, ok := tt.Find("Loading"); ok {
		t.Fatalf("账号仍在加载时错误显示首页骨架：%q", tt.Texts())
	}
}

// A source's Home that has no sections falls back as one that has no Home does.
func TestHomeWithoutSectionsFallsBack(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	fake(a).home = func() (*music.Browse, error) { return &music.Browse{}, nil }
	fake(a).recent = func() ([]music.Track, error) { return []music.Track{song("1", "一")}, nil }
	a.loadHome(a.library)
	runPost(t, ch)
	if a.home != nil || len(a.recent) != 1 {
		t.Errorf("home %+v, recent %+v", a.home, a.recent)
	}
}

// With nothing at all to show, Home says so rather than loading on: and a
// source to sign in to offers that.
func TestHomeEmptyState(t *testing.T) {
	a := newTestApp()
	without(a, "signIn")
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if _, ok := tt.Find("Nothing here yet"); !ok {
		t.Fatalf("Home shows %q", tt.Texts())
	}

	a = newTestApp()
	tt = ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Sign In"); err != nil {
		t.Fatal(err)
	}
	if !a.signIn.open.Peek() || a.signIn.lib != a.library {
		t.Errorf("the dialog is %+v", a.signIn)
	}
}

// The local files' empty Home asks for a music folder, by the dialog that tests
// replace.
func TestLocalEmptyHomeAddsFolder(t *testing.T) {
	asked := 0
	real := pickFolders
	pickFolders = func(*app, func([]string)) { asked++ }
	defer func() { pickFolders = real }()

	a := localApp(t)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("Add a Music Folder"); err != nil {
		t.Fatal(err)
	}
	if asked != 1 {
		t.Errorf("asked for folders %d times", asked)
	}
}

// Home loads anew once it's been showing a while, but not while it's fresh.
func TestHomeFreshens(t *testing.T) {
	asked := make(chan struct{}, 4)
	a := newTestApp()
	fake(a).home = func() (*music.Browse, error) { asked <- struct{}{}; return nil, nil }

	a.homeAt = time.Now().Add(-homeFresh / 2)
	a.freshenHome()
	if a.homeLoading {
		t.Fatal("loaded Home anew while fresh")
	}
	a.homeAt = time.Now().Add(-2 * homeFresh)
	a.freshenHome()
	wait(t, asked, "Home")
}

// A plugin's Home stays as it was while it loads anew, and a browse page shown
// loads anew when its source says what it lists changed.
func TestLibraryChangedReloadsWhatShows(t *testing.T) {
	a, ch, asked := browseApp()
	a.browses["top"] = &browseData{page: &music.Browse{Title: "Old"}}
	a.browses["other"] = &browseData{page: &music.Browse{Title: "Other"}}
	a.home = &music.Browse{Sections: []music.Section{{Title: "Old Home"}}}
	a.route = route{page: pageBrowse, src: "fake", id: "top"}

	a.libraryChanged(a.library)
	if a.home == nil || a.browses["top"].page == nil || a.browses["top"].page.Title != "Old" {
		t.Errorf("what shows went: home %+v, page %+v", a.home, a.browses["top"].page)
	}
	if a.browses["other"] != nil {
		t.Error("a page not showing was kept")
	}
	if page := wait(t, asked, "the page shown"); page != "top" {
		t.Fatalf("asked for %q", page)
	}
	until(t, ch, func() bool { return a.browses["top"].page.Title == "Page top" })
}

// 首页预告只打开待播，不跳歌；换歌后预告和返回来源也要跟着更新。
func TestHomeQueuePreviewAndSource(t *testing.T) {
	a, pl := sourceApp(t)
	without(a, "isLiked")
	a.playSource = &playSource{r: a.route, title: pl.Name}
	a.pl.Cue(pl.Tracks)
	a.route = route{page: pageHome, src: a.id}
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	clickShortcut(t, tt, T("Next")+"  乙")
	if !a.queueOpen.Peek() || a.nowPlaying.Peek() || a.pl.Current().ID != "1" {
		t.Fatal("opening the queue changed playback or left Home")
	}
	clickShortcut(t, tt, T("Close Queue"))
	a.pl.Next()
	settled(tt)
	clickShortcut(t, tt, T("Next")+"  丙")
	clickShortcut(t, tt, T("Close Queue"))
	clickShortcut(t, tt, Tf("Playing from %s", pl.Name))
	if a.route.page != pagePlaylist || a.route.id != pl.ID || a.pl.Current().ID != "2" {
		t.Fatalf("returned to %+v with track %+v", a.route, a.pl.Current())
	}
}

// 首页大卡保留第六首后的队列，打开歌词和律动不改变正在听的录音。
func TestHomeRecentKeepsTailAndOpensPlayer(t *testing.T) {
	a := newTestApp()
	without(a, "isLiked")
	a.mine = []music.Playlist{{ID: "1", Name: "List"}}
	for _, name := range []string{"A", "B", "C", "D", "E", "F", "G"} {
		tr := song(name, name)
		tr.Source = a.id
		a.recentTracks = append(a.recentTracks, tr)
	}
	tt := ui.NewTester(a.view, 1500, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	clickShortcut(t, tt, "F")
	if next, ok := a.pl.UpNext(); !ok || next.ID != "G" || a.playSource.r.page != pageRecent {
		t.Fatalf("lost the end of recent history: %+v", a.pl.Queue())
	}
	for _, tab := range []npTab{{paneLyrics, T("Lyrics")}, {paneStage, T("Stage")}} {
		settled(tt)
		clickShortcut(t, tt, tab.label)
		if !a.nowPlaying.Peek() || a.npPane.Peek() != tab.pane || a.pl.Current().ID != "F" {
			t.Fatalf("didn't open %s on F", tab.label)
		}
		a.nowPlaying.Set(false)
	}
}

// 缩放带推荐流的首页时，底栏曾挡住最后一首最近播放；缩小后滚到底，末尾的歌单也要露出来。
func TestHomeOverviewResizeKeepsLastActions(t *testing.T) {
	a := newTestApp()
	without(a, "isLiked")
	a.mineCollapsed, a.savedCollapsed = true, true
	a.mine = []music.Playlist{{ID: "a", Name: "甲"}, {ID: "b", Name: "乙"}, {ID: "c", Name: "丙"}}
	a.saved = []music.Playlist{{ID: "x", Name: "丁"}, {ID: "y", Name: "戊"}, {ID: "z", Name: "末尾歌单"}}
	a.playlists["z"] = &a.saved[2]
	for _, id := range []string{"A", "B", "C", "D", "E", "F"} {
		tr := song(id, id)
		tr.Source = a.id
		a.recentTracks = append(a.recentTracks, tr)
	}
	a.home = &music.Browse{Sections: []music.Section{{Title: "推荐", Playlists: a.mine}}}
	a.pl.Cue(a.recentTracks)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	tt.Resize(1040, 690)
	settled(tt)
	if r, ok := tt.Find("F"); !ok || r.Y+r.H > 690-playerBarHeight {
		t.Fatalf("last recent track behind player bar: %+v", r)
	}
	clickShortcut(t, tt, "F")
	if tr := a.pl.Current(); tr == nil || tr.ID != "F" {
		t.Fatal("player bar intercepted last recent track")
	}
	tt.Resize(880, 580)
	settled(tt)
	tt.Scroll(ui.Point{X: 600, Y: 300}, 0, 5000)
	settled(tt)
	card, ok := tt.Find("末尾歌单")
	if !ok || card.Y+card.H > 580-playerBarHeight {
		t.Fatalf("last playlist behind player bar: %+v", card)
	}
	tt.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H - 10})
	settled(tt)
	if a.route != (route{page: pagePlaylist, src: "fake", id: "z"}) {
		t.Fatalf("wrong playlist or source: %+v, %q", a.route, a.id)
	}
}

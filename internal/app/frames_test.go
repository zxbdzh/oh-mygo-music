package app

import (
	"errors"
	"fmt"
	"image"
	"os"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/sharecard"
)

// framesDir is where MM_FRAMES says to save a look at the views, which a test
// skips without.
func framesDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	return dir
}

// With MM_FRAMES set, saves the share editor at desktop and compact sizes.
func TestShareEditorFrame(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	a.settings.LyricsScript = "simplified"
	track := music.Track{ID: "share-frame", Source: "fake", Name: "北方的夜 · Northern Lights", Artists: []music.Artist{{Name: "The Polar Lights"}}, URL: "https://example.com/song"}
	cover := coverImage(s.RGB(28, 94, 132), s.RGB(214, 162, 78))
	lines := lyrics.Build("[00:01]讓風慢慢經過\n[00:04]你會聽見遠方\n[00:08]我們一起出發", "[00:01]Let the evening wind pass softly.\n[00:04]You'll hear the distance.\n[00:08]Let's set out together.")
	selected := map[int]bool{0: true, 2: true}
	png, err := sharecard.Render(sharecard.Card{Title: track.Name, Artist: track.ArtistNames(), URL: track.URL, Cover: cover,
		Lines: sharecard.Select(lyrics.Display(lines, lyrics.DisplayOptions{Simplify: true}), selected, true)})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := ui.DecodeBitmap(png)
	if err != nil {
		t.Fatal(err)
	}
	a.sharing = &shareDraft{open: ui.NewSignal(true), track: track, lines: lines, selected: selected, cover: cover, preview: preview, png: png}
	for _, size := range []struct {
		width, height int
		name          string
	}{{1200, 800, "share-editor.png"}, {760, 640, "share-editor-compact.png"}} {
		tester := ui.NewTester(a.view, float32(size.width), float32(size.height))
		settled(tester)
		saveFrame(t, dir, size.name, tester.Image())
	}
}

// With MM_FRAMES set, saves Home as it greets a listener with no music yet.
func TestHomeEmptyFrame(t *testing.T) {
	dir := framesDir(t)
	a := localApp(t)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	saveFrame(t, dir, "home-empty.png", tt.Image())
}

// 设置 MM_FRAMES 后保存“全部来源”的搜索页，供目视核对分组与列宽。
func TestCrossSearchFrame(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	a.settings.SearchAll = true
	answer := func(src *fakeSource, name string, songs []music.Track, more bool) {
		src.info.Name = name
		src.search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
			return &music.SearchResult{Tracks: songs, More: more}, nil
		}
	}
	answer(fake(a), "Local Files", []music.Track{
		song("l1", "詩超絆", "MyGO!!!!!"), song("l2", "迷星叫", "MyGO!!!!!"), song("l3", "壱雫空", "MyGO!!!!!"),
	}, false)
	alpha := newFakeSource("plugin-a")
	answer(alpha, "Plugin A", []music.Track{
		song("a1", "詩超絆 (Live)", "MyGO!!!!!"), song("a2", "音一会", "MyGO!!!!!"), song("a3", "栞", "MyGO!!!!!"),
	}, true)
	addFake(a, alpha)
	broken := newFakeSource("Plugin B")
	broken.info.Name = "Plugin B"
	broken.search = func(string, music.SearchKind, int) (*music.SearchResult, error) {
		return nil, errors.New("the source did not answer")
	}
	addFake(a, broken)

	ch := posts(a)
	tt := ui.NewTester(a.view, 1180, 780)
	a.search("MyGO")
	tt.Frame()
	until(t, ch, func() bool { return a.cross != nil && a.cross.settled() })
	settled(tt)
	saveFrame(t, dir, "search-all-sources.png", tt.Image())
	tt.Resize(880, 580)
	settled(tt)
	saveFrame(t, dir, "search-all-sources-compact.png", tt.Image())
}

// With MM_FRAMES set, saves Home showing cached playlists while account lookup waits.
func TestHomeCachedWhileAccountLoadsFrame(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	lib := a.library
	lib.started, lib.homeLoading, lib.accountAsked = true, false, false
	lib.home = nil
	lib.mine = []music.Playlist{{ID: "cached", Name: "离线缓存歌单", Mine: true}}
	a.mineCollapsed = true
	blocked := make(chan struct{})
	defer close(blocked)
	fake(a).account = func() (*music.Account, error) {
		<-blocked
		return nil, nil
	}
	a.loadAccount(lib)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	saveFrame(t, dir, "home-cached-account-loading.png", tt.Image())
}

// framesTracks are songs with covers, by an invented band.
func framesTracks(a *app) []music.Track {
	covers := []struct{ from, to s.Color }{
		{s.RGB(40, 90, 170), s.RGB(220, 120, 160)},
		{s.RGB(230, 150, 70), s.RGB(120, 40, 90)},
		{s.RGB(30, 130, 110), s.RGB(210, 220, 140)},
	}
	band := music.Artist{ID: "1", Name: "The Polar Lights"}
	var tracks []music.Track
	for i, name := range []string{"Northern Lights", "Slow Tide", "A Long Way North", "Paper Boats", "The Harbor at Night", "Quiet Hours", "Last Ferry Home", "Snowfield"} {
		url := fmt.Sprintf("cover:%d", i%len(covers))
		giveCover(a, url, coverImage(covers[i%len(covers)].from, covers[i%len(covers)].to))
		tracks = append(tracks, music.Track{
			ID: fmt.Sprint(i + 1), Source: "fake", Name: name, Artists: []music.Artist{band},
			Album:    music.Album{ID: fmt.Sprint(10 + i%len(covers)), Name: "Polar Night", ImageURL: url},
			Duration: int64(180000 + 21000*i),
		})
	}
	return tracks
}

// 以相同的窄窗对照几种曲库页的页头、列表和首屏操作。
func TestCollectionListFrames(t *testing.T) {
	dir := framesDir(t)
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	for _, page := range []struct {
		kind pageKind
		name string
	}{{pageLiked, "liked"}, {pageSimilar, "similar"}, {pageRecent, "recent"}, {pagePlaylists, "playlists"}, {pageStations, "radio"}} {
		a := newTestApp()
		without(a, "isLiked")
		tracks := framesTracks(a)
		a.likedList, a.likedPaged.loaded, a.recent = tracks, true, tracks
		a.route = route{page: page.kind, src: a.id}
		if page.kind == pageSimilar {
			a.route.id = tracks[0].ID
			a.similar[tracks[0].ID] = &similarData{seed: tracks[0], tracks: tracks[1:], loaded: true}
		}
		a.stationsOnce = true
		for _, tr := range tracks {
			a.mine = append(a.mine, music.Playlist{ID: tr.ID, Name: tr.Name, ImageURL: tr.Album.ImageURL, Mine: true})
			a.stations = append(a.stations, music.Station{ID: tr.ID, Name: tr.Name, ImageURL: tr.Album.ImageURL})
		}
		tt := ui.NewTester(a.view, 880, 580)
		tt.SetDark(true)
		settled(tt)
		saveFrame(t, dir, "collection-"+page.name+".png", tt.Image())
	}
}

// 设置 MM_FRAMES 后保存歌单及专辑入口的明暗主题与悬停效果，供目视验收。
func TestPlaylistFrame(t *testing.T) {
	dir := framesDir(t)
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(language) })
	a := newTestApp()
	a.account = &music.Account{ID: "1", Name: "Alex"}
	tracks := framesTracks(a)
	a.mine = []music.Playlist{
		{ID: "10", Name: "Evening Walks", ImageURL: "cover:0", Mine: true},
		{ID: "11", Name: "Focus", ImageURL: "cover:1", Mine: true},
	}
	a.saved = []music.Playlist{{ID: "20", Name: "Staff Picks", ImageURL: "cover:2", Saved: true}}
	a.playlists["10"] = &music.Playlist{ID: "10", Name: "Evening Walks", Owner: "Alex", Description: "For the long way home.", ImageURL: "cover:0", Mine: true, Tracks: tracks}
	a.route = route{page: pagePlaylist, src: "fake", id: "10"}
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetDark(false)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	saveFrame(t, dir, "playlist.png", tt.Image())
	album, ok := tt.Find("Polar Night")
	if !ok {
		t.Fatal("no album link")
	}
	tt.MoveTo(ui.Point{X: album.X + album.W/2, Y: album.Y + album.H/2})
	settled(tt)
	saveFrame(t, dir, "playlist-album-hover.png", tt.Image())
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "playlist-album-hover-dark.png", tt.Image())
	tt.MoveTo(ui.Point{X: 0, Y: 0})
	settled(tt)
	saveFrame(t, dir, "playlist-dark.png", tt.Image())
	tt.Resize(880, 580)
	tt.SetDark(false)
	settled(tt)
	saveFrame(t, dir, "playlist-compact.png", tt.Image())
	// 窄窗的侧栏只能露出第一张歌单，先滚到第二行再打开菜单。
	tt.Scroll(ui.Point{X: 80, Y: 300}, 0, 120)
	settled(tt)
	if err := tt.RightClick("Focus"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveFrame(t, dir, "playlist-queue-menu.png", tt.Image())
}

// With MM_FRAMES set, saves Now Playing with lyrics following a song.
func TestNowPlayingFrame(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	a.account = &music.Account{ID: "1", Name: "Alex"}
	tracks := framesTracks(a)
	a.pl.Cue(tracks)
	a.pl.SetLyrics(lyrics.Build(
		"[00:04.00]The sky goes green at the edges\n[00:09.00]And everyone stops to look\n[00:14.00]Nobody says a word\n[00:19.00]Nobody needs to\n[00:24.00]We stand out on the ice\n[00:29.00]Until the light goes home",
		"[00:24.00]我们站在冰面上",
	))
	a.pl.Hold(10 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	for _, theme := range []struct {
		dark bool
		name string
	}{{true, "now-playing.png"}, {false, "now-playing-light.png"}} {
		tt := ui.NewTester(a.view, 1180, 780)
		tt.SetDark(theme.dark)
		tt.Advance(2 * time.Second)
		tt.Frame()
		saveFrame(t, dir, theme.name, tt.Image())
		if theme.dark {
			// 对照同一句悬停前后的效果，主句和译文应一起恢复清晰。
			tt.MoveTo(find(t, tt, "We stand out on the ice").Center())
			settled(tt)
			saveFrame(t, dir, "now-playing-lyric-hover.png", tt.Image())
		}
	}
}

// 双语长句换行后，屏幕可能只能放下当前句和前后各一句，用同一位置对照播放与翻词。
func TestNowPlayingBilingualFrame(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	tracks := framesTracks(a)
	giveCover(a, tracks[0].Album.ImageURL, coverImage(s.RGB(224, 28, 94), s.RGB(45, 33, 51)))
	a.pl.Cue(tracks)
	a.pl.SetLyrics(lyrics.Build(
		"[00:00]駅前の案内板\n[00:05]新しい時刻表\n[00:10]この電車は次の駅で急行の通過を待ちます\n[00:15]次の停車駅は中央公園です\n[00:20]お降りの方は右側のドアをご利用ください\n[00:25]バスの乗り場は東口の階段を降りたところです\n[00:30]忘れ物にご注意ください",
		"[00:00]站前指示牌\n[00:05]新时刻表\n[00:10]本次列车将在下一站等候快车通过\n[00:15]下一站是中央公园\n[00:20]下车的乘客请使用右侧车门\n[00:25]从东口下楼梯即可到达公交站\n[00:30]请随身携带好物品",
	))
	a.pl.Hold(17 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "bilingual-1180.png", tt.Image())
	a.lyricReading.Set(true)
	settled(tt)
	saveFrame(t, dir, "bilingual-reading.png", tt.Image())
	a.lyricReading.Set(false)
	tt.Resize(880, 580)
	settled(tt)
	saveFrame(t, dir, "bilingual-880.png", tt.Image())

	// 前奏时，三个点、短句和较长的译文应共用一条中线。
	a.pl.SetLyrics(lyrics.Build("[00:25]まもなく到着します", "[00:25]列车即将到站，请带好随身物品，注意脚下的站台间隙"))
	settled(tt)
	saveFrame(t, dir, "bilingual-intro.png", tt.Image())
}

// With MM_FRAMES set, saves Mixed Radio before and while roaming.
func TestRoamFrame(t *testing.T) {
	dir := framesDir(t)
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(language) })

	a := newTestApp()
	a.route = route{page: pageRoam, src: "fake"}
	wave := addFake(a, newFakeSource("wave"))
	wave.src.(*fakeSource).info.Name = "QQ 音乐"
	a.libs[0].src.(*fakeSource).info.Name = "网易云音乐"
	a.library.account = &music.Account{ID: "1", Name: "小明"}
	wave.account = &music.Account{ID: "2", Name: "小明"}
	a.library.stations = []music.Station{{ID: "fm", Name: "私人漫游", ImageURL: "station:fm"}, {ID: "heart", Name: "心动模式", ImageURL: "station:heart"}}
	wave.stations = []music.Station{{ID: "suixin", Name: "随心听", ImageURL: "station:suixin"}, {ID: "daily", Name: "每日推荐", ImageURL: "station:daily"}}
	// 一个站点没有封面的平台，和一个没有站点的平台。
	bili := addFake(a, newFakeSource("bili"))
	bili.src.(*fakeSource).info.Name = "哔哩哔哩"
	bili.account = &music.Account{ID: "3", Name: "小明"}
	bili.stations = []music.Station{{ID: "hot", Name: "热门音乐", Description: "平台上最常听的歌"}, {ID: "new", Name: "最新上架"}}
	apple := addFake(a, newFakeSource("apple"))
	apple.src.(*fakeSource).info.Name = "Apple Music"
	for i, url := range []string{"station:fm", "station:heart", "station:suixin", "station:daily"} {
		giveCover(a, url, coverImage(s.RGB(uint8(30+30*i), 90, 150), s.RGB(210, 160, 90)))
	}
	a.libs[0].src.(*fakeSource).stations = func() ([]music.Station, error) { return a.library.stations, nil }
	wave.src.(*fakeSource).stations = func() ([]music.Station, error) { return wave.stations, nil }
	a.roam = roamState{
		picks:   map[string][]string{"fake": {"fm"}, "wave": {"suixin", "daily"}},
		weights: map[string]int{roamLane("fake", "fm"): 1, roamLane("wave", "suixin"): 2, roamLane("wave", "daily"): 1},
	}
	for _, dark := range []bool{false, true} {
		tt := ui.NewTester(a.view, 1200, 800)
		tt.SetDark(dark)
		settled(tt)
		name := "roam-idle"
		if dark {
			name += "-dark"
		}
		saveFrame(t, dir, name+".png", tt.Image())
	}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	saveFrame(t, dir, "roam-idle-compact.png", tt.Image())
	tt.Scroll(ui.Point{X: 700, Y: 400}, 0, 2000)
	settled(tt)
	saveFrame(t, dir, "roam-idle-scrolled.png", tt.Image())
	// 滚回顶部，后面的弹层和漫游中的截图都要从页首开始。
	tt.Scroll(ui.Point{X: 700, Y: 400}, 0, -2000)
	settled(tt)
	ensureSignal(&a.roam.config).Set(true)
	tt = ui.NewTester(a.view, 1200, 800)
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "roam-config-dark.png", tt.Image())
	if err := tt.Click(T("How often") + " · 随心听"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveFrame(t, dir, "roam-config-expanded.png", tt.Image())
	tt = ui.NewTester(a.view, 1200, 800)
	settled(tt)
	saveFrame(t, dir, "roam-config.png", tt.Image())
	tt = ui.NewTester(a.view, 880, 580)
	settled(tt)
	saveFrame(t, dir, "roam-config-compact.png", tt.Image())
	tt.Scroll(ui.Point{X: 520, Y: 320}, 0, 2000)
	settled(tt)
	saveFrame(t, dir, "roam-config-end.png", tt.Image())
	ensureSignal(&a.roam.config).Set(false)
	tracks := framesTracks(a)
	// 用真正的合成电台进入漫游，页面状态才和播放器一致。
	a.pl.PlayRadio(roamRadioName(), tracks, a.radioFeed(roamRadioName()))
	a.pl.Hold(10 * time.Second)
	a.roam.errs = map[string]string{roamLane("wave", "suixin"): "登录已过期，请重新登录", roamLane("wave", "daily"): "登录已过期，请重新登录"}
	bump(a.pageRev)
	for _, dark := range []bool{false, true} {
		tt := ui.NewTester(a.view, 1200, 800)
		tt.SetDark(dark)
		tt.Advance(time.Second)
		tt.Frame()
		name := "roam-playing"
		if dark {
			name += "-dark"
		}
		saveFrame(t, dir, name+".png", tt.Image())
	}
	// 刷新进行中：图标转到四分之一圈，按钮变灰。
	a.beginRefresh("roam")
	tt = ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	saveFrame(t, dir, "roam-refreshing.png", tt.Image())
	a.endRefresh("roam")
}

// With MM_FRAMES set, saves each rhythm style and its music-led interlude.
// With MM_FRAMES set, saves the style panel: the sections should read as one
// list, with no card cut off at a group's edge.
func TestStageStylePanelFrame(t *testing.T) {
	dir := framesDir(t)
	a, tester, _ := playingApp()
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	a.pl.Hold(2 * time.Second)
	tester.SetDark(true)
	settled(tester)
	tester.MoveTo(ui.Point{X: 600, Y: 400})
	tester.Advance(time.Second)
	a.stagePanelOpen.Set(true)
	tester.Frame()
	saveFrame(t, dir, "stage-style-panel.png", tester.Image())
	// 收起第一组后，后面的分组应该顶上来。
	if err := tester.Click("Beat-driven"); err != nil {
		t.Fatal(err)
	}
	settled(tester)
	saveFrame(t, dir, "stage-style-panel-collapsed.png", tester.Image())
	if err := tester.Click("Beat-driven"); err != nil {
		t.Fatal(err)
	}
	settled(tester)
	tester.Scroll(ui.Point{X: 1000, Y: 350}, 0, 700)
	settled(tester)
	saveFrame(t, dir, "stage-style-panel-scrolled.png", tester.Image())
}

func TestStageStylesFrame(t *testing.T) {
	dir := framesDir(t)
	a, tester, _ := playingApp()
	a.libs[0].account = &music.Account{ID: "test", Name: "Headless"}
	track := a.pl.Current()
	track.Album.ImageURL = "stage-cover"
	giveCover(a, track.Album.ImageURL, coverImage(s.RGB(25, 92, 132), s.RGB(210, 164, 82)))
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	a.pl.Hold(2 * time.Second)
	tester.SetDark(true)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tester)
	for _, style := range stageStyles {
		a.settings.StageStyle = style.id
		tester.Frame()
		name := style.id
		switch name {
		case "":
			name = "flow"
		case "partita":
			name = "steps"
		}
		// 模组样式的 ID 带冒号，Windows 上不能直接当文件名。
		name = strings.ReplaceAll(name, ":", "-")
		saveFrame(t, dir, "stage-"+name+"-reduced.png", tester.Image())
	}
	a.pl.Hold(7 * time.Second)
	for _, style := range []string{"cadenza", "fume"} {
		a.settings.StageStyle = style
		tester.Frame()
		saveFrame(t, dir, "interlude-"+style+".png", tester.Image())
	}
	a.pl.Hold(2 * time.Second)
	tester.SetPreferences(ui.Preferences{})
	for _, style := range []string{"", "cadenza"} {
		a.settings.StageStyle = style
		for _, intensity := range []string{"gentle", "standard", "lively"} {
			a.settings.StageIntensity = intensity
			tester.Frame()
			saveFrame(t, dir, "stage-"+style+"-"+intensity+".png", tester.Image())
		}
	}
}

// With MM_FRAMES set, saves Now Playing for a local song with no cover.
func TestNowPlayingNoCoverFrame(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	tracks := framesTracks(a)
	for i := range tracks {
		tracks[i].Album.ImageURL = ""
	}
	a.pl.Cue(tracks)
	a.pl.Hold(10 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetDark(true)
	tt.Advance(2 * time.Second)
	tt.Frame()
	saveFrame(t, dir, "now-playing-no-cover.png", tt.Image())
}

// With MM_FRAMES set, saves Now Playing growing out of the player bar's
// cover, a frame every 50 ms, and shrinking back into it, in a sheet each.
func TestNowPlayingMotionFrames(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	a.pl.Cue(framesTracks(a))
	a.pl.SetLyrics(nil)
	a.pl.Hold(10 * time.Second)
	a.npPane.Set(paneQueue)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetDark(true)
	settled(tt)
	sheet := func(name string) {
		var shots []image.Image
		for range 12 {
			shots = append(shots, tt.Image())
			tt.Advance(50 * time.Millisecond)
		}
		saveFrame(t, dir, name, contactSheet(shots, 4))
	}
	if err := tt.Click("Open Now Playing"); err != nil {
		t.Fatal(err)
	}
	sheet("np-open.png")
	settled(tt)
	a.nowPlaying.Set(false)
	tt.Frame()
	sheet("np-close.png")

	// Pulled down halfway, then let go to fall into the bar.
	a.nowPlaying.Set(true)
	settled(tt)
	tt.Press(ui.Point{X: 450, Y: 300}, 0)
	tt.Frame()
	for i := 1; i <= 10; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.MoveTo(ui.Point{X: 450, Y: 300 + float32(i)*24})
		tt.Frame()
	}
	saveFrame(t, dir, "np-pulled.png", tt.Image())
	tt.Release(ui.Point{X: 450, Y: 540})
	tt.Frame()
	sheet("np-let-go.png")
}

// contactSheet lays shots out in rows of cols, each a third of its size.
func contactSheet(shots []image.Image, cols int) image.Image {
	b := shots[0].Bounds()
	cw, ch := b.Dx()/3, b.Dy()/3
	rows := (len(shots) + cols - 1) / cols
	out := image.NewRGBA(image.Rect(0, 0, cw*cols, ch*rows))
	for i, shot := range shots {
		x0, y0 := (i%cols)*cw, (i/cols)*ch
		for y := range ch {
			for x := range cw {
				out.Set(x0+x, y0+y, shot.At(x*3, y*3))
			}
		}
	}
	return out
}

// With MM_FRAMES set, saves the Plugins page as it lists the sources: the local
// files, a plugin that asks for a couple of things, and one just installed.
func TestPluginsFrame(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	a.libs = nil
	a.local = local.New(t.TempDir())
	addFake(a, a.local)
	plugin := newFakeSource("radio-garden")
	plugin.info.Name = "Example Source"
	plugin.info.Version = "1.2.0"
	plugin.info.Settings = []music.Setting{
		{Key: "apiKey", Label: "API Key", Help: "Keys are free for personal use.", Link: "https://example.com/keys"},
		{Key: "region", Label: "Region"},
	}
	plugin.vals["region"] = "Nordics"
	a.library = addFake(a, plugin)
	a.account = &music.Account{ID: "1", Name: "Alex"}
	a.needsSetup = true
	// GH, from GitHub with no icon of its own, shows its owner's picture.
	wasAvatar := ownerAvatar
	defer func() { ownerAvatar = wasAvatar }()
	ownerAvatar = func(owner string) string { return "avatar:" + owner }
	a.art.art[sized("avatar:o", pluginTileSize*3)] = &artwork{bmp: ui.NewBitmap(coverImage(s.RGB(20, 20, 30), s.RGB(90, 200, 170)))}
	gh := addFake(a, githubPlugin(t))
	a.settings.PluginUpdates = map[string]string{gh.id: "v0.2.0"}
	tools := &guardedSource{fakeSource: newFakeSource("tools")}
	tools.info.Name = "Podcast Tools"
	tools.perms.Process = []string{"ffmpeg"}
	tools.perms.Network = []string{"api.example.com"}
	addFake(a, tools)
	a.local.AddFolders(t.TempDir())
	a.installer.marked = gh.id // as it shows just installed
	tt := pluginsView(a, 1100)
	settled(tt)
	saveFrame(t, dir, "plugins.png", tt.Image())
	tt.Resize(880, 580)
	settled(tt)
	saveFrame(t, dir, "plugins-compact.png", tt.Image())
}

// With MM_FRAMES set, saves Now Playing with and without a radio: the
// radio chip used to lift the cover almost against the tabs.
func TestNowPlayingRadioFrames(t *testing.T) {
	dir := framesDir(t)
	for _, size := range [][2]int{{880, 580}, {900, 650}, {1200, 800}, {1400, 900}, {600, 1400}} {
		for _, radio := range []bool{false, true} {
			a := newTestApp()
			a.pl.Cue(framesTracks(a))
			a.pl.Hold(10 * time.Second)
			if radio {
				a.pl.AttachRadio(radioName("fake", &music.Station{ID: "station", Name: "Evening Radio"}), func(func([]music.Track)) {})
			}
			a.nowPlaying.Set(true)
			a.npPane.Set(paneQueue)
			tt := ui.NewTester(a.view, float32(size[0]), float32(size[1]))
			tt.SetDark(true)
			settled(tt)
			tt.MoveTo(ui.Point{X: float32(size[0]) / 2, Y: 70})
			settled(tt)
			saveFrame(t, dir, fmt.Sprintf("np-radio-%t-%dx%d.png", radio, size[0], size[1]), tt.Image())
		}
	}
}

// With MM_FRAMES set, saves Now Playing in each retro player style, a third
// of the way through a song, playing and paused.
func TestRetroPlayerFrames(t *testing.T) {
	dir := framesDir(t)
	for _, style := range playerStyles[1:] {
		for _, playing := range []bool{true, false} {
			a := newTestApp()
			a.settings.PlayerStyle = style.id
			a.pl.Cue(framesTracks(a))
			a.pl.SetLyrics(nil)
			a.pl.Seek(60 * time.Second)
			name := "retro-" + style.id + "-paused.png"
			if playing {
				a.pl.Hold(60 * time.Second)
				name = "retro-" + style.id + ".png"
			}
			a.nowPlaying.Set(true)
			a.npPane.Set(paneQueue)
			tt := ui.NewTester(a.view, 1180, 780)
			tt.SetDark(true)
			settled(tt)
			saveFrame(t, dir, name, tt.Image())
		}
	}
}

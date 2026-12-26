package app

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 歌单内搜索对歌名、艺人、专辑都做拼音匹配，多词每段只需命中一个字段。
func TestTrackSearchMatchesPinyinFields(t *testing.T) {
	tr := song("1", "晴天", "周杰伦")
	tr.Album = music.Album{Name: "叶惠美"}
	match := func(query string) bool {
		return trackMatches(strings.Fields(strings.ToLower(query)), &tr)
	}
	for _, query := range []string{"晴天", "qingtian", "qt", "zjl", "zhoujielun", "yehuimei", "zjl qt", "zhoujielun 晴天"} {
		if !match(query) {
			t.Errorf("%q did not match", query)
		}
	}
	for _, query := range []string{"雨天", "yutian", "zjl 雨天", "syz"} {
		if match(query) {
			t.Errorf("%q matched", query)
		}
	}
}

// 命中标记按词拆分、不分大小写，只标字面出现的片段；拼音命中没有对应文字，不标。
func TestMarkRunsMarksLiteralWords(t *testing.T) {
	ink := style.RGB(1, 2, 3)
	mark := style.Background(ink)
	marked := func(text, query string) string {
		runs := markRuns(text, queryWords(query), ink)
		if runs == nil {
			return text
		}
		var b strings.Builder
		for _, run := range runs {
			if reflect.DeepEqual(run.Style, mark) {
				b.WriteString("[" + run.Text + "]")
			} else {
				b.WriteString(run.Text)
			}
		}
		return b.String()
	}
	for _, tc := range []struct{ text, query, want string }{
		{"晴天娃娃", "qingtian", "晴天娃娃"},
		{"Blue Sky", "blue sky", "[Blue] [Sky]"},
		{"晴天", "qingtian", "晴天"},
	} {
		if got := marked(tc.text, tc.query); got != tc.want {
			t.Errorf("%q 查 %q 标成 %q，应为 %q", tc.text, tc.query, got, tc.want)
		}
	}
}

// 筛选后单击播放按钮只能播眼前匹配的歌，不能带上原列表的其它歌曲。
func TestPlaylistSearchFiltersAndPlaysFiltered(t *testing.T) {
	a := editTestApp()
	a.playlists["10"].Tracks = []music.Track{
		song("1", "晴天", "周杰伦"),
		song("2", "雨天", "孙燕姿"),
		song("3", "晴天娃娃", "某人"),
	}
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("qingtian")
	settled(tt)
	if !tt.HasText("晴天") || !tt.HasText("晴天娃娃") {
		t.Error("matching songs are not listed")
	}
	if tt.HasText("雨天") {
		t.Error("an unmatched song still shows")
	}
	if err := tt.Click(Tf("Play %s", i18n.Songs(2))); err != nil {
		t.Fatal(err)
	}
	if q := a.pl.Queue(); len(q) != 2 || q[0].ID != "1" || q[1].ID != "3" {
		t.Fatalf("played %v, want the two matching songs", q)
	}
}

// 状态栏的匹配数是真正匹配的歌数，不是查找栏刷新的次数。
func TestPlaylistSearchStatusCountsMatches(t *testing.T) {
	a := editTestApp()
	a.playlists["10"].Tracks = []music.Track{
		song("1", "晴天", "周杰伦"),
		song("2", "雨天", "孙燕姿"),
		song("3", "晴天娃娃", "某人"),
	}
	checked := len(a.playlists["10"].Tracks)
	total := max(checked, a.playlists["10"].TrackCount)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("qingtian")
	settled(tt)
	if !tt.HasText(Tf("Checked %d / %d · %d matches", checked, total, 2)) {
		t.Errorf("status does not count the two matches: %v", tt.Texts())
	}
	tt.Type("yequ")
	settled(tt)
	if !tt.HasText(Tf("Checked %d / %d · %d matches", checked, total, 0)) {
		t.Errorf("status does not count zero matches: %v", tt.Texts())
	}
}

// 展开查找栏就地替换「在歌单中查找」，歌曲列表不被往下推。
func TestPlaylistSearchKeepsRowsInPlace(t *testing.T) {
	a := editTestApp()
	a.playlists["10"].Tracks = []music.Track{
		song("1", "晴天", "歌手甲"),
		song("2", "雨天", "歌手乙"),
	}
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	before, ok := tt.Find("晴天")
	if !ok {
		t.Fatal("the first song is not listed")
	}
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	after, ok := tt.Find("晴天")
	if !ok {
		t.Fatal("the first song is not listed after the find bar opened")
	}
	if after.Y != before.Y {
		t.Errorf("the first song moved from y=%v to y=%v when the find bar opened", before.Y, after.Y)
	}
}

// Esc 清空搜索，列表恢复整张歌单。
func TestPlaylistSearchEscapeClears(t *testing.T) {
	a := editTestApp()
	a.playlists["10"].Tracks = []music.Track{
		song("1", "晴天", "周杰伦"),
		song("2", "雨天", "孙燕姿"),
	}
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("雨天")
	settled(tt)
	if tt.HasText("晴天") {
		t.Fatal("the list was not filtered")
	}
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if a.localSearch.query != "" {
		t.Errorf("query %q after Escape", a.localSearch.query)
	}
	if !tt.HasText("晴天") {
		t.Error("the whole playlist did not come back")
	}
}

// 同一歌单离开再回来保留搜索词，切到另一个歌单则清空。
func TestPlaylistSearchKeepsAndClearsByPage(t *testing.T) {
	a := editTestApp()
	a.playlists["10"].Tracks = []music.Track{
		song("1", "晴天", "周杰伦"),
		song("2", "雨天", "孙燕姿"),
	}
	a.playlists["11"] = &music.Playlist{ID: "11", Name: "睡前", Mine: true, Tracks: []music.Track{
		song("3", "夜曲", "周杰伦"),
	}}
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("qingtian")
	settled(tt)

	a.open(route{page: pageHome, src: "fake"})
	settled(tt)
	a.open(route{page: pagePlaylist, src: "fake", id: "10"})
	settled(tt)
	if a.localSearch.query != "qingtian" {
		t.Fatalf("query %q after coming back", a.localSearch.query)
	}

	a.open(route{page: pagePlaylist, src: "fake", id: "11"})
	settled(tt)
	if a.localSearch.query != "" {
		t.Errorf("query %q after another playlist", a.localSearch.query)
	}
	if !tt.HasText("夜曲") {
		t.Error("the other playlist is still filtered")
	}
}

// 歌单只载入第一页时，输入后自动接着拉后面的页，搜到为止。
func TestPlaylistSearchLoadsMorePages(t *testing.T) {
	a := editTestApp()
	pl := a.playlists["10"]
	pl.Name, pl.TrackCount = "大歌单", 3 // 第一次续查后已经达到摘要总数，但音源仍有下一页。
	pl.Tracks = []music.Track{
		song("1", "晴天", "周杰伦"),
		song("2", "雨天", "孙燕姿"),
	}
	var offsets []int
	fake(a).playlistTracks = func(id string, offset int) (*music.Page, error) {
		offsets = append(offsets, offset)
		if offset == 2 {
			// 这一页也没有，More 说还能继续。
			return &music.Page{Tracks: []music.Track{song("2", "雨天", "孙燕姿"), song("3", "七里香", "周杰伦")}, More: true}, nil
		}
		return &music.Page{Tracks: []music.Track{song("4", "夜曲", "周杰伦")}}, nil
	}
	ch := posts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("yequ")
	settled(tt)
	until(t, ch, func() bool { return len(pl.Tracks) == 4 })
	settled(tt)
	if !tt.HasText("夜曲") {
		t.Error("the song on the next page did not show")
	}
	if pl.TrackCount != 4 {
		t.Fatalf("last page count = %d, want 4", pl.TrackCount)
	}
	if len(offsets) != 2 || offsets[0] != 2 || offsets[1] != 4 {
		t.Errorf("asked for offsets %v, want 2 then 4", offsets)
	}
}

// 已经搜到歌时，也自动往后加载，把后面页里的匹配也找出来。
func TestPlaylistSearchCanGoOnWithResults(t *testing.T) {
	a := editTestApp()
	pl := a.playlists["10"]
	pl.TrackCount = 3
	pl.Tracks = []music.Track{song("1", "晴天", "周杰伦")}
	var offsets []int
	fake(a).playlistTracks = func(id string, offset int) (*music.Page, error) {
		offsets = append(offsets, offset)
		return &music.Page{Tracks: []music.Track{song("2", "晴天娃娃", "某人")}}, nil
	}
	ch := posts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("qingtian")
	settled(tt)
	until(t, ch, func() bool { return len(pl.Tracks) == 2 })
	// 末页只有两首时，详情和添加歌单弹窗不能保留摘要的三首。
	a.mine[0].TrackCount = 3
	if pl.TrackCount != 2 || playlistPickChoices(a.library, "")[0].TrackCount != 2 {
		t.Fatal("stale playlist count after the last page")
	}
	settled(tt)
	if !tt.HasText("晴天娃娃") {
		t.Error("a match on the next page did not show")
	}
	if len(offsets) != 1 || offsets[0] != 1 {
		t.Errorf("asked for offsets %v, want 1", offsets)
	}
}

// 音源不支持歌单分页时，只说明还有歌没载入，不给点不动的按钮。
func TestPlaylistSearchMoreNeedsPagedSource(t *testing.T) {
	a := editTestApp()
	a.playlists["10"].TrackCount = 4
	a.playlists["10"].Tracks = []music.Track{song("1", "晴天", "周杰伦")}
	a.library.caps["playlistTracks"] = false
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("yequ")
	settled(tt)
	if !tt.HasText(Tf("%d more songs are not loaded", 3)) {
		t.Error("it does not say only some songs are loaded")
	}
}

// 设置 MM_FRAMES 后保存歌单内搜索的各个状态，供目视验收。
func TestPlaylistSearchFrame(t *testing.T) {
	dir := framesDir(t)
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(language) })
	a := editTestApp()
	pl := a.playlists["10"]
	pl.TrackCount = 5 // 还有两首没载入
	pl.Tracks = []music.Track{
		song("1", "晴天", "周杰伦"),
		song("2", "雨天", "孙燕姿"),
		song("3", "晴天娃娃", "某人"),
	}
	// 摘要报了五首，续查确认只有三首。
	fake(a).playlistTracks = func(id string, offset int) (*music.Page, error) {
		return &music.Page{}, nil
	}
	ch := posts(a)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetDark(false)
	settled(tt)
	saveFrame(t, dir, "playlist-search-collapsed.png", tt.Image())
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveFrame(t, dir, "playlist-search-open.png", tt.Image())
	tt.Type("qingtian")
	settled(tt)
	until(t, ch, func() bool { return a.localSearch.noMore })
	settled(tt)
	saveFrame(t, dir, "playlist-search.png", tt.Image())
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "playlist-search-dark.png", tt.Image())
	// 已查完时，空结果不应再提示还有歌曲未载入。
	tt.SetDark(false)
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	tt.Type("yequ")
	settled(tt)
	saveFrame(t, dir, "playlist-search-more.png", tt.Image())
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "playlist-search-more-dark.png", tt.Image())
	tt.SetDark(false)
	tt.Resize(880, 580)
	settled(tt)
	tt.Key(0, ui.KeyEscape)
	tt.Type("qing")
	settled(tt)
	saveFrame(t, dir, "playlist-search-compact.png", tt.Image())
}

// 设置 MM_FRAMES 后保存长歌单滚动时操作栏留在列表顶部，供目视验收。
func TestPlaylistSearchPinnedFrame(t *testing.T) {
	dir := framesDir(t)
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(language) })
	a := editTestApp()
	pl := a.playlists["10"]
	for i := 0; i < 60; i++ {
		n := strconv.Itoa(i)
		pl.Tracks = append(pl.Tracks, song(n, "第 "+n+" 首 晴天", "周杰伦"))
	}
	pl.TrackCount = len(pl.Tracks)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetDark(false)
	settled(tt)
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("晴天")
	settled(tt)
	tt.Scroll(ui.Point{X: 600, Y: 500}, 0, 900)
	settled(tt)
	saveFrame(t, dir, "playlist-search-pinned.png", tt.Image())
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "playlist-search-pinned-dark.png", tt.Image())
}

// 喜欢页搜索时把剩下的页也加载完，未加载页里的歌也能搜到。
func TestLikedSearchLoadsRemainingPages(t *testing.T) {
	a := newTestApp()
	lib := a.library
	var offsets []int
	fake(a).liked = func(offset int) (*music.Page, error) {
		offsets = append(offsets, offset)
		if offset == 0 {
			return &music.Page{Tracks: []music.Track{
				song("1", "晴天", "周杰伦"),
				song("2", "雨天", "孙燕姿"),
			}, More: true}, nil
		}
		return &music.Page{Tracks: []music.Track{song("3", "晴天娃娃", "某人")}}, nil
	}
	ch := posts(a)
	a.open(route{page: pageLiked, src: "fake"})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	runPost(t, ch)
	settled(tt)
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("晴天娃娃")
	settled(tt)
	until(t, ch, func() bool { return len(lib.likedList) == 3 })
	settled(tt)
	if !tt.HasText("晴天娃娃") {
		t.Error("a song from the page not loaded yet did not match")
	}
	if len(offsets) < 2 || offsets[len(offsets)-1] != 2 {
		t.Errorf("asked for offsets %v, want the page after 0", offsets)
	}
}

// 续查失败、重试和清空都保留输入焦点，来源重复返回同一页时停止继续请求。
func TestPlaylistSearchRetryKeepsFocus(t *testing.T) {
	a := editTestApp()
	pl := a.playlists["10"]
	pl.TrackCount = 10
	pl.Tracks = []music.Track{song("one", "Blue")}
	attempts := 0
	fake(a).playlistTracks = func(id string, offset int) (*music.Page, error) {
		attempts++
		if offset != 1 {
			t.Errorf("重试偏移量为 %d", offset)
		}
		if attempts == 1 {
			return nil, errors.New("offline")
		}
		return &music.Page{Tracks: []music.Track{song("one", "Blue")}, More: true}, nil
	}
	ch := posts(a)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("Bl")
	settled(tt)
	// 输入即自动续查；失败后不再自己重试，等用户点重试。
	until(t, ch, func() bool { return a.localSearch.moreErr != "" })
	settled(tt)
	tt.Type("u")
	settled(tt)
	if pl.TrackCount != 10 {
		t.Fatal("failed page replaced the playlist total")
	}
	if attempts != 1 {
		t.Fatalf("出错后又请求了 %d 次", attempts)
	}
	if err := tt.Click(T("Retry")); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return !a.localSearch.loadingMore })
	settled(tt)
	tt.Type("e")
	settled(tt)
	if a.localSearch.query != "Blue" || a.localSearch.moreErr != "" || !a.localSearch.noMore || len(pl.Tracks) != 1 || pl.TrackCount != 10 {
		t.Fatalf("续查后状态错误：%+v", a.localSearch)
	}
	if err := tt.Click(T("Clear Search")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("Red")
	if a.localSearch.query != "Red" {
		t.Fatal("清空后输入失焦")
	}
}

// 多选下载把不能下载的歌曲也交给确认页统计，旧实现会提前过滤掉这些歌曲。
func TestTrackSelectionPassesUnavailableToDownloadPrompt(t *testing.T) {
	a := editTestApp()
	a.settings.PromptDownload = true
	a.playlists["10"].Tracks[1].Unavailable = true
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	clickDownloadUI(t, tt, T("Select"))
	clickDownloadUI(t, tt, T("Select All"))
	clickDownloadUI(t, tt, T("Download Selected"))
	if !a.downloadPrompt.batch || len(a.downloadPrompt.items) != 1 || a.downloadPrompt.skipped != 1 {
		t.Fatalf("下载确认收到 %d 首，跳过 %d 首", len(a.downloadPrompt.items), a.downloadPrompt.skipped)
	}
}

// 只把标题末尾明确给出的版本拆成标记，避免把普通歌名或地点误认成现场版。
func TestTrackTitleVersion(t *testing.T) {
	for _, tc := range []struct{ raw, title, version string }{
		{"Blue (Live)", "Blue", "Live"}, {"晴天（现场版）", "晴天", "现场版"}, {"Blue - Remix", "Blue", "Remix"},
		{"晴天 (女声版)", "晴天", "女声版"}, {"Blue【Demo】", "Blue", "Demo"}, {"Blue (Live]", "Blue (Live]", ""},
		{"Alive", "Alive", ""}, {"Live Forever", "Live Forever", ""}, {"Blue (London)", "Blue (London)", ""},
		{"Blue (Alive)", "Blue (Alive)", ""}, {"Blue (Liverpool)", "Blue (Liverpool)", ""}, {"Blue (Live 2004)", "Blue", "Live 2004"},
	} {
		if title, version := playbackTitle(tc.raw); title != tc.title || version != tc.version {
			t.Errorf("%q 拆成了 %q 和 %q", tc.raw, title, version)
		}
	}
}

package app

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// showcaseApp 是一位歌手的页面：普通曲目之外另有热门曲、简介、带日期的专辑和合作署名。
func showcaseApp() *app {
	a := newTestApp()
	ar := music.Artist{ID: "7", Name: "林屿", ImageURL: "cover:0", Description: "独立民谣"}
	duet := music.Artist{ID: "9", Name: "周野"}
	writer := music.Artist{ID: "10", Name: "徐安"}
	var tracks, hot []music.Track
	for i, name := range []string{"退潮以后", "风吹过夏天", "城市日记", "夜色漫长", "旧港", "晚风来信"} {
		tr := music.Track{ID: string(rune('a' + i)), Name: name, Artists: []music.Artist{ar},
			Album: music.Album{ID: "8", Name: "蓝色时刻", ImageURL: "cover:1"}, Duration: 240000}
		tracks = append(tracks, tr)
		if i < 2 {
			hot = append(hot, tr)
		}
	}
	// 合作署名只在已加载的曲目里：同唱两首，词曲一首。
	tracks[0].Artists = append(tracks[0].Artists, duet)
	tracks[1].Artists = append(tracks[1].Artists, duet)
	tracks[2].Credits = &music.WorkCredits{Writers: []music.Artist{writer}}
	a.artists["7"] = &artistData{page: &music.ArtistPage{
		Artist: ar, Tracks: tracks, HotTracks: hot, Description: "来自海边的乐队",
		Albums: []music.Album{
			{ID: "20", Name: "旧港", Released: "2024-03-01"},
			{ID: "21", Name: "蓝色时刻", Released: "2026-10-01"},
		},
	}}
	a.open(route{page: pageArtist, src: "fake", id: "7"})
	return a
}

// 没有热门曲时右侧不留空：合作人排到最新发行右边，点其中一位能打开对方的歌手页。
func TestArtistShowcaseFillsRightWithoutHotTracks(t *testing.T) {
	a := showcaseApp()
	page := a.artists["7"].page
	page.HotTracks = nil
	partners := artistPartners(a.artists["7"], a.route.src)
	if len(partners) == 0 {
		t.Fatal("the fixture has no partners")
	}
	tt := ui.NewTester(a.view, 1440, 900)
	settled(tt)
	latest, _ := artistLatestAlbum(page.Albums)
	card, ok := tt.AccessByRole(ui.RoleButton, T("Album")+" · "+latest.Name)
	if !ok {
		t.Fatalf("no latest release card: %q", tt.Texts())
	}
	want := partners[0].artist
	row, ok := tt.AccessByRole(ui.RoleButton, want.Name)
	if !ok || row.Bounds.X <= card.Bounds.X+card.Bounds.W {
		t.Fatalf("partner is not to the right of the latest release: %+v", row)
	}
	tt.ClickAt(row.Bounds.Center())
	settled(tt)
	if a.route.page != pageArtist || a.route.id != want.ID {
		t.Fatalf("partner click opened %+v, want the artist page of %s", a.route, want.ID)
	}
}

// 热门预览只列音源单独给出的热门曲，点其中一首从热门列表播放；普通曲目顺序不作热度。
func TestArtistHotPreviewPlaysFromHotTracks(t *testing.T) {
	a := showcaseApp()
	hot := a.artists["7"].page.HotTracks
	tt := ui.NewTester(a.view, 1440, 900)
	settled(tt)
	if !tt.HasText(T("Top songs")) {
		t.Fatalf("no hot songs section: %q", tt.Texts())
	}
	// 合作人只在已加载的署名里数，不发请求。
	if !tt.HasText("周野") || !tt.HasText("徐安") {
		t.Fatalf("no partners from loaded credits: %q", tt.Texts())
	}
	// 第三首只在普通曲目里，不作热门。
	if _, ok := tt.Find("城市日记"); !ok {
		t.Fatal("the ordinary songs are gone")
	}
	if err := tt.Click(hot[1].Name); err != nil {
		t.Fatalf("the second hot song is not in the preview: %v", err)
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != hot[1].ID {
		t.Fatalf("hot preview played %+v", cur)
	}
	if q := a.pl.Queue(); len(q) != len(hot) {
		t.Fatalf("hot preview queued %d songs, want the hot list", len(q))
	}
	// 来源位置记的是这首歌在页面曲目里的下标，不是热门列表里的位置。
	if a.playSource == nil || a.playSource.row != 1 {
		t.Fatalf("play source row = %+v, want the row in the page tracks", a.playSource)
	}
}

// 日期不可比时页面不声称最新：缺日期或只有年份都不出最新发行，有完整日期才按日期取。
func TestArtistLatestAlbumNeedsComparableDates(t *testing.T) {
	albums := []music.Album{{ID: "1", Name: "甲", Released: "2024-03-01"}, {ID: "2", Name: "乙", Released: "2026-10-01"}}
	if latest, ok := artistLatestAlbum(albums); !ok || latest.ID != "2" {
		t.Fatalf("latest = %+v, %v", latest, ok)
	}
	if _, ok := artistLatestAlbum([]music.Album{{ID: "1", Released: "2026"}, {ID: "2", Released: "2024-03-01"}}); ok {
		t.Fatal("a year-only date was taken as comparable")
	}
	if _, ok := artistLatestAlbum([]music.Album{{ID: "1", Released: "2026-10-01"}, {ID: "2"}}); ok {
		t.Fatal("a missing date was taken as comparable")
	}
	a := showcaseApp()
	a.artists["7"].page.Albums[0].Released = "2024"
	tt := ui.NewTester(a.view, 1440, 900)
	settled(tt)
	// 日期不可比时不出最新发行入口：按可访问角色找那张卡片的按钮，而不是只看文字。
	if _, ok := tt.AccessByRole(ui.RoleButton, T("Album")+" · "+a.artists["7"].page.Albums[1].Name); ok {
		t.Fatalf("the page claimed a latest release with a year-only date: %q", tt.Texts())
	}
}

// 缩小到 880×580 仍能直接点到第五首，页头和概览不把列表挤出窗口。
func TestArtistFifthSongReachableWhenNarrow(t *testing.T) {
	a := showcaseApp()
	tracks := a.artists["7"].page.Tracks
	tt := ui.NewTester(a.view, 2560, 1392)
	settled(tt)
	tt.Resize(880, 580)
	settled(tt)
	row, ok := tt.AccessByRole(ui.RoleGroup, tracks[4].Name)
	if !ok || row.Offscreen || row.Bounds.Y+row.Bounds.H > 580-playerBarHeight {
		t.Fatalf("fifth song obscured: %+v", row)
	}
	tt.ClickAt(row.Bounds.Center())
	if cur := a.pl.Current(); cur == nil || cur.ID != tracks[4].ID {
		t.Fatalf("picked the fifth song, playing %+v", cur)
	}
}

// 歌手页不再分出左栏，页头的星图入口仍能打开合作星图。
func TestArtistPageHasNoPanelAndOpensCollabs(t *testing.T) {
	a := showcaseApp()
	if a.splitDetail() {
		t.Fatal("the artist page still splits a panel off")
	}
	tt := ui.NewTester(a.view, 1440, 900)
	settled(tt)
	if err := tt.Click(T("Collaborations")); err != nil {
		t.Fatal(err)
	}
	if a.route.page != pageCollabs || a.route.id != "7" {
		t.Fatalf("collaborations opened %+v", a.route)
	}
}

// 概览里合作人的头像一次只补查一位：隔一次间隔才查下一位，失败立即停止，且不写对方的歌手页。
func TestArtistPartnerAvatarsLoadOneAtATime(t *testing.T) {
	real := sessionAfter
	var due []func()
	var gaps []time.Duration
	sessionAfter = func(d time.Duration, fn func()) { gaps = append(gaps, d); due = append(due, fn) }
	t.Cleanup(func() { sessionAfter = real })

	a := showcaseApp()
	// 这条回归走没有歌手搜索的音源：仍然按整页歌手的只读预览补查。
	without(a, "search")
	ch := posts(a)
	asked := make(chan string, 8)
	fail := false
	fake(a).artist = func(id string) (*music.ArtistPage, error) {
		asked <- id
		if fail {
			return nil, errors.New("rate limited")
		}
		return &music.ArtistPage{Artist: music.Artist{ID: id, Name: "补查 " + id, ImageURL: "face:" + id}}, nil
	}
	d := a.artists["7"]
	tt := ui.NewTester(a.view, 1440, 900)
	settled(tt)
	// 首次只排一位，延迟到了才发请求。
	if len(due) != 1 || len(asked) != 0 || !d.avatarBusy || gaps[0] != collabAvatarGap {
		t.Fatalf("first partner: %d due, %d asked, busy %v, gap %v", len(due), len(asked), d.avatarBusy, gaps)
	}
	due[0]()
	if got := wait(t, asked, "the first partner"); got != "9" {
		t.Fatalf("asked %q, want the first partner", got)
	}
	until(t, ch, func() bool { return !d.avatarBusy })
	tt.Frame()
	if d.partnerAvatars["9"] != "face:9" {
		t.Fatalf("kept %q for the first partner", d.partnerAvatars["9"])
	}
	if a.artists["9"] != nil {
		t.Fatal("the partner's own artist page was written")
	}
	// 下一位要等一次间隔才发。
	if len(due) != 2 || len(asked) != 0 {
		t.Fatalf("second partner asked before the gap: %d due, %d asked", len(due), len(asked))
	}
	fail = true
	due[1]()
	if got := wait(t, asked, "the second partner"); got != "10" {
		t.Fatalf("asked %q, want the second partner after the gap", got)
	}
	until(t, ch, func() bool { return !d.avatarBusy })
	tt.Frame()
	if len(asked) != 0 || !d.avatarStop {
		t.Fatal("kept going after a failure")
	}
}

// 署名自带或已载入的歌手页有头像时直接复用，不为合作人发任何请求。
func TestArtistPartnerAvatarsReuseWhatIsLoaded(t *testing.T) {
	real := sessionAfter
	var due []func()
	sessionAfter = func(_ time.Duration, fn func()) { due = append(due, fn) }
	t.Cleanup(func() { sessionAfter = real })

	a := showcaseApp()
	// 这条回归同样只看没有歌手搜索的音源：已有图在手时哪条路都不发请求。
	without(a, "search")
	asked := make(chan string, 4)
	fake(a).artist = func(id string) (*music.ArtistPage, error) {
		asked <- id
		return &music.ArtistPage{Artist: music.Artist{ID: id}}, nil
	}
	a.artists["9"] = &artistData{page: &music.ArtistPage{Artist: music.Artist{ID: "9", Name: "周野", ImageURL: "face:9"}}}
	a.artists["7"].page.Tracks[2].Credits.Writers[0].ImageURL = "face:10"
	tt := ui.NewTester(a.view, 1440, 900)
	settled(tt)
	if len(due) != 0 || len(asked) != 0 || a.artists["7"].avatarBusy {
		t.Fatalf("asked for a partner avatar already at hand: %d due, %d asked", len(due), len(asked))
	}
}

// 有歌手搜索的音源只查同名的轻量条目：同名不同 ID 的不算，整页歌手不再拉，查不到就记无图接着排。
func TestArtistPartnerAvatarsUseArtistSearchOnly(t *testing.T) {
	real := sessionAfter
	var due []func()
	var gaps []time.Duration
	sessionAfter = func(d time.Duration, fn func()) { gaps = append(gaps, d); due = append(due, fn) }
	t.Cleanup(func() { sessionAfter = real })

	a := showcaseApp()
	ch := posts(a)
	type ask struct {
		query  string
		kind   music.SearchKind
		offset int
	}
	asked := make(chan ask, 8)
	full := make(chan string, 4)
	fake(a).artist = func(id string) (*music.ArtistPage, error) {
		full <- id
		return &music.ArtistPage{Artist: music.Artist{ID: id, ImageURL: "page:" + id}}, nil
	}
	fake(a).search = func(query string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- ask{query, kind, offset}
		return &music.SearchResult{Artists: []music.Artist{
			{ID: "", Name: query, ImageURL: "blank:" + query},
			{ID: "other", Name: query, ImageURL: "twin:" + query},
			{ID: "9", Name: query, ImageURL: "face:9"},
		}}, nil
	}
	d := a.artists["7"]
	partners := artistPartners(d, a.route.src)
	if len(partners) < 2 {
		t.Fatal("the fixture has fewer than two partners")
	}
	tt := ui.NewTester(a.view, 1440, 900)
	settled(tt)
	// 首次也隔星图同样的间隔，到点前不发请求。
	if len(due) != 1 || len(asked) != 0 || !d.avatarBusy || gaps[0] != collabAvatarGap {
		t.Fatalf("first partner: %d due, %d asked, busy %v, gaps %v", len(due), len(asked), d.avatarBusy, gaps)
	}
	due[0]()
	if got := wait(t, asked, "the first partner"); got != (ask{partners[0].artist.Name, music.SearchArtists, 0}) {
		t.Fatalf("asked %+v, want one artist search for the first partner", got)
	}
	until(t, ch, func() bool { return !d.avatarBusy })
	tt.Frame()
	if d.partnerAvatars[partners[0].artist.ID] != "face:9" {
		t.Fatalf("kept %q, want the picture of the partner's own ID", d.partnerAvatars[partners[0].artist.ID])
	}
	if len(a.libs[0].searches) != 0 || a.artists[partners[0].artist.ID] != nil {
		t.Fatal("the search wrote a search record or the partner's artist page")
	}
	// 下一位等一次间隔再查；结果里没有同 ID 的人就记无图，不算失败，也不回退整页歌手。
	if len(due) != 2 || len(asked) != 0 || len(full) != 0 {
		t.Fatalf("second partner: %d due, %d asked, %d pages", len(due), len(asked), len(full))
	}
	due[1]()
	if got := wait(t, asked, "the second partner"); got.query != partners[1].artist.Name {
		t.Fatalf("asked %+v, want the second partner after the gap", got)
	}
	until(t, ch, func() bool { return !d.avatarBusy })
	tt.Frame()
	// 搜索成功但没有同 ID 的人：记空值当作无图，不停下，也不拿同名别人的图或整页歌手顶替。
	if len(asked) != 0 || len(full) != 0 || d.avatarStop {
		t.Fatalf("treated a missing match as a failure: %d asked, %d pages, stop %v", len(asked), len(full), d.avatarStop)
	}
	if got, tried := d.partnerAvatars[partners[1].artist.ID]; !tried || got != "" {
		t.Fatalf("kept %q for a partner without a match, tried %v", got, tried)
	}
}

// 排队期间离开了这页歌手：到点也不发请求、不写缓存，回到本页时能重新排。
func TestArtistPartnerAvatarNotAskedAfterLeavingPage(t *testing.T) {
	real := sessionAfter
	var due []func()
	sessionAfter = func(_ time.Duration, fn func()) { due = append(due, fn) }
	t.Cleanup(func() { sessionAfter = real })

	a := showcaseApp()
	d := a.artists["7"]
	tt := ui.NewTester(a.view, 1440, 900)
	settled(tt)
	if len(due) != 1 || !d.avatarBusy {
		t.Fatalf("no partner queued: %d due, busy %v", len(due), d.avatarBusy)
	}
	a.open(route{page: pageHome, src: "fake"})
	due[0]()
	if d.avatarBusy {
		t.Fatal("still busy after leaving the page")
	}
	if len(d.partnerAvatars) != 0 || d.avatarStop {
		t.Fatalf("wrote %v after leaving the page, stop %v", d.partnerAvatars, d.avatarStop)
	}
	// 回到本页后，这次没查的请求由重建重新排上。
	a.open(route{page: pageArtist, src: "fake", id: "7"})
	settled(tt)
	if len(due) != 2 || !d.avatarBusy {
		t.Fatalf("not queued again after coming back: %d due, busy %v", len(due), d.avatarBusy)
	}
}

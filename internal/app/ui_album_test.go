package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// albumApp 是一张已加载的专辑页：同一个人既演唱又词曲还制作，另有一人只写词。
func albumApp(t *testing.T) (*app, *music.AlbumPage) {
	t.Helper()
	a := newTestApp()
	if a.albums == nil {
		a.albums = map[string]*albumData{}
	}
	all := music.Artist{ID: "a", Name: "全能人"}
	writer := music.Artist{ID: "w", Name: "词曲人"}
	tracks := []music.Track{
		{ID: "1", Name: "甲", Duration: 200000, Artists: []music.Artist{all},
			Credits: &music.WorkCredits{Writers: []music.Artist{all, writer}, Producers: []music.Artist{all}}},
		{ID: "2", Name: "乙", Duration: 200000, Artists: []music.Artist{all}},
		{ID: "3", Name: "丙", Duration: 200000, Artists: []music.Artist{all},
			Credits: &music.WorkCredits{Writers: []music.Artist{writer}}},
	}
	page := &music.AlbumPage{Album: music.Album{ID: "al", Name: "测试专辑", Artists: []music.Artist{all}, Released: "2026-01-01"}, Tracks: tracks}
	a.albums[page.Album.ID] = &albumData{album: page}
	a.route = route{page: pageAlbum, src: "fake", id: page.Album.ID}
	return a, page
}

// 一人多职只算一个人，角色各出现一次；同名但没有 ID 的人不与有 ID 的合并。
func TestAlbumCreditsOneRowPerPerson(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	_, page := albumApp(t)
	credits := albumCreditsOf(page.Tracks)
	if len(credits.people) != 2 {
		t.Fatalf("people: %+v", credits.people)
	}
	roles := albumCreditRoles()
	if got := credits.people[0]; got.artist.ID != "a" || len(got.roles) != 3 || got.roles[0] != roles[0] || got.roles[1] != roles[1] || got.roles[2] != roles[2] {
		t.Fatalf("first credit: %+v", got)
	}
	if got := credits.people[1]; got.artist.ID != "w" || len(got.roles) != 1 || got.roles[0] != roles[1] {
		t.Fatalf("writer credit: %+v", got)
	}
	twin := albumCreditsOf([]music.Track{{Artists: []music.Artist{{ID: "x", Name: "同名"}}, Credits: &music.WorkCredits{Writers: []music.Artist{{Name: "同名"}}}}})
	if len(twin.people) != 2 {
		t.Fatalf("merged a name-only artist with one of an ID: %+v", twin.people)
	}
}

// 只有演唱、没有词曲和制作资料时整块隐藏：每首曲目已经列出歌手。
func TestAlbumCreditsHiddenWithoutExtraRoles(t *testing.T) {
	a, page := albumApp(t)
	for i := range page.Tracks {
		page.Tracks[i].Credits = nil
	}
	if a.albumCreditsSection(a.albums[page.Album.ID]) != nil {
		t.Fatal("credits shown for an album that only has performers")
	}
}

// 署名区块在曲目之后，点其中的名字打开那位歌手的页，曲目照常从本页播放。
func TestAlbumCreditsLinkOpensArtist(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	a, page := albumApp(t)
	tt := ui.NewTester(a.view, 1440, 900)
	settled(tt)
	if err := tt.Click(page.Tracks[1].Name); err != nil {
		t.Fatal(err)
	}
	if got := a.pl.Current(); got == nil || got.ID != "2" {
		t.Fatalf("now playing %+v, want the second track", got)
	}
	link, ok := tt.AccessByRole(ui.RoleLink, "词曲人")
	if !ok || link.Offscreen {
		t.Fatal("no reachable credit link")
	}
	tt.ClickAt(link.Bounds.Center())
	settled(tt)
	if a.route.page != pageArtist || a.route.id != "w" {
		t.Fatalf("credit link opened %+v, want the artist page", a.route)
	}
}

// 左栏标题折行不拆数字：定出的字号下，任何一行都不在两个数字之间断开。
func TestAlbumTitleKeepsYearsWhole(t *testing.T) {
	for _, name := range []string{"ilem2019-2023年作品合集", "洛天依2019-2023年作品合集"} {
		for _, width := range []float32{292, 220, 156} {
			lay := ui.ShapeText(name, collectionTitleStyle(albumTitleSize(name, width)), width)
			for i := 1; i < len(lay.Lines); i++ {
				at := lay.Lines[i].Start
				if at <= 0 || at >= len(lay.Runes) {
					continue
				}
				isDigit := func(r rune) bool { return r >= '0' && r <= '9' }
				// 「2023年」在 3 与「年」之间换行不算数字被拆。
				if isDigit(lay.Runes[at-1]) && isDigit(lay.Runes[at]) {
					t.Fatalf("%q at width %v: line %d starts between digits", name, width, i)
				}
			}
		}
	}
}

// 880×580 窄窗仍是横向页头，署名不撑掉曲目：至少五首可点。
func TestAlbumNarrowKeepsFiveTracks(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	a, page := albumApp(t)
	for i := 4; i < 8; i++ {
		page.Tracks = append(page.Tracks, song(string(rune('a'+i)), "曲"+string(rune('a'+i))))
	}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	shown := 0
	for _, tr := range page.Tracks {
		if row, ok := tt.AccessByRole(ui.RoleGroup, tr.Name); ok && !row.Offscreen {
			shown++
		}
	}
	if shown < 5 {
		t.Fatalf("only %d tracks reachable in a narrow window", shown)
	}
}

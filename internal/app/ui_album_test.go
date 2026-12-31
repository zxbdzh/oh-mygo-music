package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// albumApp 是一张已加载的专辑页，曲目带明确的艺人与署名。
func albumApp(t *testing.T) (*app, *music.AlbumPage) {
	t.Helper()
	a := newTestApp()
	if a.albums == nil {
		a.albums = map[string]*albumData{}
	}
	writer := music.Artist{ID: "w", Name: "词曲人"}
	producer := music.Artist{ID: "p", Name: "制作人"}
	tracks := []music.Track{
		{ID: "1", Name: "甲", Duration: 200000, Artists: []music.Artist{{ID: "a", Name: "歌手"}},
			Credits: &music.WorkCredits{Writers: []music.Artist{writer}, Producers: []music.Artist{producer}}},
		{ID: "2", Name: "乙", Duration: 200000, Artists: []music.Artist{{ID: "a", Name: "歌手"}}},
		{ID: "3", Name: "丙", Duration: 200000, Artists: []music.Artist{{ID: "a", Name: "歌手"}},
			Credits: &music.WorkCredits{Writers: []music.Artist{writer}}},
	}
	page := &music.AlbumPage{Album: music.Album{ID: "al", Name: "测试专辑", Artists: []music.Artist{{ID: "a", Name: "歌手"}}, Released: "2026-01-01"}, Tracks: tracks}
	a.albums[page.Album.ID] = &albumData{album: page}
	a.route = route{page: pageAlbum, src: "fake", id: page.Album.ID}
	return a, page
}

// 同一份署名在多首曲目里重复出现时只算一次，角色按首次出现的顺序合并。
func TestAlbumCreditsMergeRolesOnce(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	_, page := albumApp(t)
	credits := albumCreditsOf(page.Tracks)
	if len(credits.people) != 3 {
		t.Fatalf("people: %+v", credits.people)
	}
	if got := credits.people[0]; got.artist.Name != "歌手" || len(got.roles) != 1 || got.roles[0] != i18n.T("Artists") {
		t.Fatalf("first credit: %+v", got)
	}
	if got := credits.people[1]; got.artist.Name != "词曲人" || len(got.roles) != 1 || got.roles[0] != i18n.T("Songwriters") {
		t.Fatalf("writer credit: %+v", got)
	}
	if got := credits.people[2]; got.artist.Name != "制作人" || len(got.roles) != 1 || got.roles[0] != i18n.T("Producers") {
		t.Fatalf("producer credit: %+v", got)
	}
}

// 曲目没有任何署名时整块省略；宽窗分栏下署名在曲目之后，点歌和分享入口照旧可用。
func TestAlbumCreditsSectionAndPlayback(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	a, page := albumApp(t)
	tt := ui.NewTester(a.view, 1440, 900)
	settled(tt)
	if !tt.HasText("词曲人") || !tt.HasText("制作人") || !tt.HasText(page.Album.Name) {
		t.Fatalf("credits or title missing: %q", tt.Texts())
	}
	if err := tt.Click(page.Tracks[1].Name); err != nil {
		t.Fatal(err)
	}
	if got := a.pl.Current(); got == nil || got.ID != "2" {
		t.Fatalf("now playing %+v, want the second track", got)
	}
	if !tt.HasText(T("Share Album")) {
		t.Fatal("share entry missing")
	}
	bare := &albumData{album: &music.AlbumPage{Album: music.Album{ID: "bare", Name: "无名"}, Tracks: []music.Track{song("x", "歌")}}}
	if a.albumCreditsSection(bare) != nil {
		t.Fatal("credits shown for an album without any")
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

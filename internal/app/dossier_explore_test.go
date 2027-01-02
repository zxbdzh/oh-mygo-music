package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// dossierVersionsApp 是一份可以按歌名搜版本的档案页：入口快照、路由都指向同一首歌。
func dossierVersionsApp() (*app, *library, music.Track) {
	a := newTestApp()
	lib := a.library
	seed := music.Track{ID: "s1", Name: "种子 (Live)", Artists: []music.Artist{{ID: "a1", Name: "主唱"}}}
	a.route = route{page: pageSongDossier, src: lib.id, id: seed.ID}
	return a, lib, seed
}

// 点一次入口才向本音源搜一次：候选只留主干相同、歌手 ID 逐个对得上的同源版本，同名不同 ID 的人不算。
func TestDossierVersionsKeepsOnlySameArtistIDs(t *testing.T) {
	a, lib, seed := dossierVersionsApp()
	ch := posts(a)
	asked := make(chan string, 4)
	fake(a).search = func(query string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- query
		return &music.SearchResult{Tracks: []music.Track{
			{ID: "v1", Name: "种子 (伴奏)", Artists: []music.Artist{{ID: "a1", Name: "主唱"}}},
			{ID: "v2", Name: "种子 (现场)", Artists: []music.Artist{{ID: "a9", Name: "主唱"}}}, // 同名不同 ID
			{ID: "v3", Name: "种子 (Remix)", Artists: []music.Artist{{Name: "主唱"}}},        // 没有 ID，无从核实
			{ID: "v4", Name: "别的歌", Artists: []music.Artist{{ID: "a1", Name: "主唱"}}},
			{ID: seed.ID, Name: "种子 (Live)", Artists: []music.Artist{{ID: "a1", Name: "主唱"}}},
			{ID: "v5", Source: "other", Name: "种子 (Demo)", Artists: []music.Artist{{ID: "a1", Name: "主唱"}}},
		}}, nil
	}

	a.askDossierVersions(lib, seed)
	if got := wait(t, asked, "the version search"); got != "种子 主唱" {
		t.Fatalf("searched %q", got)
	}
	st := lib.dossierExtras[seed.ID].versions
	until(t, ch, func() bool { return !st.busy })
	if len(st.tracks) != 1 || st.tracks[0].ID != "v1" || st.tracks[0].Source != lib.id {
		t.Fatalf("tracks = %+v, want only the version by the same artist ID", st.tracks)
	}
	if len(lib.searches) != 0 {
		t.Fatal("the version search wrote a search record")
	}
}

// 回答回来前离开页面：这份查询作废、busy 清掉，迟到的候选不落进任何一份档案。
func TestDossierVersionsIgnoresLateAnswers(t *testing.T) {
	a, lib, seed := dossierVersionsApp()
	ch := posts(a)
	asked := make(chan string, 4)
	fake(a).search = func(query string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- query
		return &music.SearchResult{Tracks: []music.Track{
			{ID: "v1", Name: "种子 (伴奏)", Artists: []music.Artist{{ID: "a1", Name: "主唱"}}},
		}}, nil
	}

	a.askDossierVersions(lib, seed)
	st := lib.dossierExtras[seed.ID].versions
	if !st.busy || !st.open {
		t.Fatalf("not asked: busy %v, open %v", st.busy, st.open)
	}
	wait(t, asked, "the version search")
	late := wait(t, ch, "the answer")
	a.route = route{page: pageHome, src: lib.id}
	late()
	if st.busy || len(st.tracks) != 0 || !st.dead {
		t.Fatalf("a late answer landed: busy %v, tracks %+v, dead %v", st.busy, st.tracks, st.dead)
	}
	if lib.dossierExtras[seed.ID].versions != nil {
		t.Fatal("the voided query is still on the record")
	}
}

// 换代后旧记录不再作数：新的一代从头查询，不把上一代的候选当成这一代的。
func TestDossierVersionsRestartsAfterEpochChange(t *testing.T) {
	a, lib, seed := dossierVersionsApp()
	ch := posts(a)
	asked := make(chan string, 8)
	fake(a).search = func(query string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- query
		return &music.SearchResult{Tracks: []music.Track{
			{ID: "v1", Name: "种子 (伴奏)", Artists: []music.Artist{{ID: "a1", Name: "主唱"}}},
		}}, nil
	}

	a.askDossierVersions(lib, seed)
	wait(t, asked, "the first search")
	late := wait(t, ch, "the first answer")
	lib.forgetPages()
	late()
	if lib.dossierExtras[seed.ID] != nil {
		t.Fatal("a late answer landed after the pages were forgotten")
	}

	a.askDossierVersions(lib, seed)
	st := lib.dossierExtras[seed.ID].versions
	if st == nil || st.epoch != lib.pageEpoch {
		t.Fatalf("the new epoch has no query of its own: %+v", st)
	}
	wait(t, asked, "the second search")
	until(t, ch, func() bool { return !st.busy })
	if len(st.tracks) != 1 || st.tracks[0].ID != "v1" {
		t.Fatalf("tracks = %+v", st.tracks)
	}
}

// 没有可核实歌手的歌不给「其他版本」入口：搜回来也无从按 ID 核对，只会是一个无效按钮。
func TestDossierVersionsNeedsAnArtistWithID(t *testing.T) {
	a, lib, seed := dossierVersionsApp()
	without(a, "similar")
	seed.Artists = []music.Artist{{Name: "主唱"}}
	if by := a.dossierVersionsSource(lib, seed); by != dossierVersionsNone {
		t.Fatalf("source = %d, want none for an artist without an ID", by)
	}
	a.askDossierVersions(lib, seed)
	if lib.dossierExtras[seed.ID] != nil && lib.dossierExtras[seed.ID].versions != nil {
		t.Fatal("asked for versions that cannot be verified")
	}
}

// 真实点击回归：只有点了「其他版本」才向本音源查一次，点开候选只换档案页，
// 原先暂停的队列和浏览历史都不动。
func TestDossierVersionButtonKeepsQueue(t *testing.T) {
	due, _ := captureDue(t) // 补查的延迟请求只记下，不放行：这一条只测版本入口。
	a := newTestApp()
	lib := a.library
	seed := song("s1", "种子 (Live)", "主唱")
	seed.Artists[0].ID = "a1"
	other := song("v1", "种子 (伴奏)", "主唱")
	other.Artists[0].ID = "a1"
	first, second := song("q1", "队列一"), song("q2", "队列二")
	seed.Source, other.Source, first.Source, second.Source = lib.id, lib.id, lib.id, lib.id
	// 原队列：两首、暂停在第一首。
	a.pl.Cue([]music.Track{first, second})
	if a.pl.Playing() {
		t.Fatal("the queue started playing")
	}
	a.setRecent([]music.Track{first}, nil)
	asked := make(chan string, 4)
	fake(a).search = func(query string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- query
		return &music.SearchResult{Tracks: []music.Track{other}}, nil
	}
	ch := posts(a)

	tt := ui.NewTester(a.view, 1200, 800)
	a.openSongDossier(seed)
	settled(tt)
	if _, ok := tt.Find(T("Other versions")); !ok {
		t.Fatalf("no versions button: %q", tt.Texts())
	}
	if len(asked) != 0 {
		t.Fatal("versions were asked for before the button was clicked")
	}
	if err := tt.Click(T("Other versions")); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, asked, "the version search"); got != "种子 主唱" {
		t.Fatalf("searched %q", got)
	}
	until(t, ch, func() bool {
		st := lib.dossierExtras[seed.ID].versions
		return st != nil && !st.busy && len(st.tracks) == 1
	})
	settled(tt)
	if err := tt.Click(other.Name); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.route.page != pageSongDossier || a.route.id != other.ID {
		t.Fatalf("route = %+v, want the candidate's dossier", a.route)
	}
	if a.pl.Playing() || a.pl.Current() == nil || a.pl.Current().ID != first.ID {
		t.Fatalf("playback changed: playing %v, current %+v", a.pl.Playing(), a.pl.Current())
	}
	assertUpcomingIDs(t, a, []string{first.ID, second.ID})
	if len(a.recentTracks) != 1 || a.recentTracks[0].ID != first.ID {
		t.Fatalf("recent = %+v", a.recentTracks)
	}
	// 唯一那次请求已被上面的 wait 读走；这里还有量就是多发了额外请求。
	if extra := len(asked); extra != 0 {
		t.Fatalf("%d extra version requests were made", extra)
	}
	if len(lib.searches) != 0 {
		t.Fatal("the version search wrote a search record")
	}
	if len(*due) == 0 {
		t.Fatal("the page never queued its own enrichment")
	}
}

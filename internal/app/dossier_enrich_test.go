package app

import (
	"errors"
	"testing"
	"time"

	"mygo-music/internal/music"
)

// dossierEnrichApp 是一份缺发行日、缺封面、缺署名、缺头像的档案页：补查都从这里开始。
func dossierEnrichApp() (*app, *library, music.Track) {
	a := newTestApp()
	lib := a.library
	seed := music.Track{ID: "s1", Name: "种子", Album: music.Album{ID: "al1"},
		Artists: []music.Artist{{ID: "a1", Name: "主唱"}}}
	a.route = route{page: pageSongDossier, src: lib.id, id: seed.ID}
	return a, lib, seed
}

// captureDue 记下排队的延迟，到点前不发任何请求。
func captureDue(t *testing.T) (due *[]func(), gaps *[]time.Duration) {
	real := sessionAfter
	due, gaps = new([]func()), new([]time.Duration)
	sessionAfter = func(d time.Duration, fn func()) { *gaps = append(*gaps, d); *due = append(*due, fn) }
	t.Cleanup(func() { sessionAfter = real })
	return due, gaps
}

// 补查一次只发一个请求：首个请求隔短间隔，之后的同类请求至少隔星图头像的间隔；
// 渲染时反复调用不重复排，补到的专辑只放进档案记录，不写回正式缓存。
func TestDossierEnrichAsksOneAtATime(t *testing.T) {
	due, gaps := captureDue(t)
	a, lib, seed := dossierEnrichApp()
	without(a, "lyrics") // 这一条只看专辑和头像的排队
	ch := posts(a)
	asked := make(chan string, 8)
	fake(a).album = func(id string) (*music.AlbumPage, error) {
		asked <- id
		return &music.AlbumPage{
			Album: music.Album{ID: id, Name: "专辑", Released: "2024-03-01", ImageURL: "cover"},
			Tracks: []music.Track{
				{ID: "t1", Name: "同辑", Album: music.Album{ID: id}},
				{ID: "t2", Source: "other", Name: "异源", Album: music.Album{ID: id}},
				{ID: "ep", ShowID: "show", Name: "节目", Album: music.Album{ID: id}},
			},
		}, nil
	}

	for range 3 {
		a.enrichDossier(lib, seed, nil)
	}
	e := lib.dossierExtras[seed.ID]
	if len(*due) != 1 || (*gaps)[0] != dossierFirstGap || len(asked) != 0 || !e.busy {
		t.Fatalf("first ask: %d due, gap %v, %d asked, busy %v", len(*due), (*gaps)[0], len(asked), e.busy)
	}
	(*due)[0]()
	if got := wait(t, asked, "the album"); got != "al1" {
		t.Fatalf("asked for album %q", got)
	}
	until(t, ch, func() bool { return e.album != nil })
	if e.album == nil || e.album.Album.Released != "2024-03-01" || e.album.Album.ImageURL != "cover" {
		t.Fatalf("album not kept: %+v", e.album)
	}
	if len(e.album.Tracks) != 1 || e.album.Tracks[0].ID != "t1" {
		t.Fatalf("album tracks = %+v, want only the same-source song", e.album.Tracks)
	}
	if lib.albums["al1"] != nil {
		t.Fatal("the album cache was written")
	}
	// 下一位头像要等一次间隔才发。
	if len(*due) != 2 || (*gaps)[1] != collabAvatarGap {
		t.Fatalf("next ask: %d due, gaps %v", len(*due), *gaps)
	}
}

// 接口出错（含登录、配置失败）就整条停下，不弹登录框、不拉走页面；手动重试只接着查没完成的那一步。
func TestDossierEnrichStopsOnErrorAndRetriesUnfinished(t *testing.T) {
	due, _ := captureDue(t)
	a, lib, seed := dossierEnrichApp()
	without(a, "lyrics", "search") // 只留专辑这一步
	ch := posts(a)
	asked := make(chan string, 8)
	fail := true
	fake(a).album = func(id string) (*music.AlbumPage, error) {
		asked <- id
		if fail {
			return nil, music.ErrSignIn
		}
		return &music.AlbumPage{Album: music.Album{ID: id, Name: "专辑", Released: "2024-03-01", ImageURL: "cover"}}, nil
	}

	a.enrichDossier(lib, seed, nil)
	e := lib.dossierExtras[seed.ID]
	(*due)[0]()
	wait(t, asked, "the album")
	until(t, ch, func() bool { return e.failed })
	if !e.failed || e.album != nil || len(*due) != 1 {
		t.Fatalf("after a failure: failed %v, album %+v, %d due", e.failed, e.album, len(*due))
	}
	// 重建页面不会替用户重发失败的那一步。
	a.enrichDossier(lib, seed, nil)
	if len(*due) != 1 || lib.needsSignIn || lib.askedSignIn {
		t.Fatalf("rebuilt after a failure: %d due, sign-in %v/%v", len(*due), lib.needsSignIn, lib.askedSignIn)
	}
	// 手动重试只重发失败的那一步；已经问过的步骤不重发。
	fail = false
	a.retryDossier(lib, seed, nil)
	if e.failed || len(*due) != 2 {
		t.Fatalf("retry: failed %v, %d due", e.failed, len(*due))
	}
	(*due)[1]()
	wait(t, asked, "the album again")
	until(t, ch, func() bool { return e.album != nil })
	if e.album == nil || e.failed {
		t.Fatalf("retry did not fill the album: %+v", e.album)
	}
	a.retryDossier(lib, seed, nil)
	if len(*due) != 2 {
		t.Fatalf("a finished step was asked again: %d due", len(*due))
	}
}

// 切页后到期的请求不发；已经发出的回答回来时页面已换，就不写进新页面。
func TestDossierEnrichIgnoresAnswersAfterLeavingPage(t *testing.T) {
	due, _ := captureDue(t)
	a, lib, seed := dossierEnrichApp()
	without(a, "lyrics", "search")
	ch := posts(a)
	asked := make(chan string, 4)
	fake(a).album = func(id string) (*music.AlbumPage, error) {
		asked <- id
		return &music.AlbumPage{Album: music.Album{ID: id, Name: "专辑", Released: "2024-03-01"}}, nil
	}

	a.enrichDossier(lib, seed, nil)
	e := lib.dossierExtras[seed.ID]
	a.route = route{page: pageHome, src: lib.id}
	(*due)[0]()
	if e.busy || len(asked) != 0 || e.album != nil {
		t.Fatalf("asked after leaving the page: busy %v, %d asked, album %+v", e.busy, len(asked), e.album)
	}
	// 回到档案再排一次；这次发出去，但回答回来前又离开了页面。
	a.route = route{page: pageSongDossier, src: lib.id, id: seed.ID}
	a.enrichDossier(lib, seed, nil)
	if len(*due) != 2 {
		t.Fatalf("not queued again after coming back: %d due", len(*due))
	}
	(*due)[1]()
	wait(t, asked, "the album")
	late := wait(t, ch, "the answer")
	a.route = route{page: pageHome, src: lib.id}
	late()
	if e.album != nil || e.albumDone || e.busy {
		t.Fatalf("a late answer landed: album %+v, done %v, busy %v", e.album, e.albumDone, e.busy)
	}
}

// 头像只用同平台的歌手搜索按非空相同 ID 核实：同名别人的图不算，最多查三位，查不到就记无图接着排。
func TestDossierEnrichAvatarsNeedTheSameID(t *testing.T) {
	due, gaps := captureDue(t)
	a, lib, seed := dossierEnrichApp()
	without(a, "album", "lyrics") // 只留头像这一步
	ch := posts(a)
	type ask struct {
		query string
		kind  music.SearchKind
	}
	asked := make(chan ask, 8)
	fake(a).search = func(query string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- ask{query, kind}
		return &music.SearchResult{Artists: []music.Artist{
			{ID: "", Name: query, ImageURL: "blank:" + query},
			{ID: "twin", Name: query, ImageURL: "twin:" + query},
			{ID: "a2", Name: query, ImageURL: "face:a2"},
		}}, nil
	}
	seed.Artists = []music.Artist{
		{ID: "a1", Name: "主唱"}, {ID: "a2", Name: "第二"},
		{ID: "a3", Name: "第三"}, {ID: "a4", Name: "第四"},
	}
	// 已有足够的关联作品，这一条只看头像。
	works := []dossierWork{{track: music.Track{ID: "w1"}}, {track: music.Track{ID: "w2"}}, {track: music.Track{ID: "w3"}}}

	a.enrichDossier(lib, seed, works)
	if len(*due) != 1 || len(*gaps) != 1 || (*gaps)[0] != collabAvatarGap {
		t.Fatalf("first artist search gaps = %v, want %v", *gaps, collabAvatarGap)
	}
	e := lib.dossierExtras[seed.ID]
	for i := range dossierMaxAvatars {
		if len(*due) != i+1 {
			t.Fatalf("ask %d: %d due", i, len(*due))
		}
		(*due)[i]()
		want := seed.Artists[i].Name
		if got := wait(t, asked, "an artist search"); got.kind != music.SearchArtists || got.query != want {
			t.Fatalf("asked %+v, want an artist search for %q", got, want)
		}
		until(t, ch, func() bool { return len(e.avatars) == i+1 })
	}
	if e.avatars["a1"] != "" || e.avatars["a2"] != "face:a2" || e.avatars["a3"] != "" {
		t.Fatalf("avatars = %v", e.avatars)
	}
	if _, askedFourth := e.avatars["a4"]; askedFourth || len(*due) != dossierMaxAvatars {
		t.Fatalf("asked more than %d artists: %v, %d due", dossierMaxAvatars, e.avatars, len(*due))
	}
	if len(lib.searches) != 0 || len(lib.artists) != 0 {
		t.Fatal("the avatar search wrote a search record or an artist page")
	}
}

// 关联作品少时按真实歌手名找同源作品：只留署名有同 ID 且同源的歌曲，不写搜索记录。
func TestDossierEnrichKeepsOnlyCreditedSameSourceWorks(t *testing.T) {
	due, gaps := captureDue(t)
	a, lib, seed := dossierEnrichApp()
	without(a, "album", "lyrics", "artist") // 只留作品搜索这一步
	ch := posts(a)
	asked := make(chan string, 4)
	fake(a).search = func(query string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		asked <- query
		return &music.SearchResult{Tracks: []music.Track{
			{ID: "w1", Name: "同 ID 同源", Artists: []music.Artist{{ID: "a1", Name: "主唱"}}},
			{ID: "w2", Name: "只有同名", Artists: []music.Artist{{Name: "主唱"}}},
			{ID: "w3", Source: "other", Name: "异源", Artists: []music.Artist{{ID: "a1", Name: "主唱"}}},
			{ID: "w4", ShowID: "show", Name: "节目", Artists: []music.Artist{{ID: "a1", Name: "主唱"}}},
			{ID: "have", Name: "已在档案里", Artists: []music.Artist{{ID: "a1", Name: "主唱"}}},
			{ID: "w5", Name: "写词的人", Credits: &music.WorkCredits{Writers: []music.Artist{{ID: "a1", Name: "主唱"}}}},
		}}, nil
	}
	seed.Credits = &music.WorkCredits{Writers: []music.Artist{{ID: "a1", Name: "主唱"}}, Producers: []music.Artist{{ID: "a1", Name: "主唱"}}}
	works := []dossierWork{{track: music.Track{ID: "have", Name: "已在档案里"}}}

	a.enrichDossier(lib, seed, works)
	if len(*due) != 1 || len(*gaps) != 1 || (*gaps)[0] != collabAvatarGap {
		t.Fatalf("first track search gaps = %v, want %v", *gaps, collabAvatarGap)
	}
	e := lib.dossierExtras[seed.ID]
	(*due)[0]()
	if got := wait(t, asked, "a track search"); got != "主唱" {
		t.Fatalf("searched %q, want the artist's own name", got)
	}
	until(t, ch, func() bool { return e.tracksDone })
	var got []string
	for _, tr := range e.tracks {
		got = append(got, tr.ID)
	}
	if len(got) != 2 || got[0] != "w1" || got[1] != "w5" {
		t.Fatalf("tracks = %v, want the two credited same-source songs", got)
	}
	if len(lib.searches) != 0 {
		t.Fatal("the track search wrote a search record")
	}
}

// 本地源、空 ID、节目和别的音源的曲目都不联网：一次请求都不排。
func TestDossierEnrichNeverAsksWhereItMustNot(t *testing.T) {
	due, _ := captureDue(t)
	a, lib, seed := dossierEnrichApp()
	asked := make(chan string, 4)
	fake(a).album = func(id string) (*music.AlbumPage, error) { asked <- id; return nil, errors.New("asked") }
	if e := a.enrichDossier(lib, music.Track{ID: "", Name: "空 ID"}, nil); e != nil {
		t.Fatal("a track without an ID got an extra")
	}
	if e := a.enrichDossier(lib, music.Track{ID: "s2", ShowID: "show", Name: "节目"}, nil); e != nil {
		t.Fatal("a podcast episode got an extra")
	}
	if e := a.enrichDossier(lib, music.Track{ID: "s3", Source: "other", Name: "异源"}, nil); e != nil {
		t.Fatal("a track of another source got an extra")
	}
	lib.id = "local"
	if e := a.enrichDossier(lib, seed, nil); e != nil {
		t.Fatal("the local source got an extra")
	}
	if len(*due) != 0 || len(asked) != 0 {
		t.Fatalf("asked where it must not: %d due, %d asked", len(*due), len(asked))
	}
}

// 专辑返回已补齐种子资料和关联作品时，后续队列不再重复查歌词、头像或同歌手作品。
func TestDossierEnrichAlbumSkipsCompletedLookups(t *testing.T) {
	due, _ := captureDue(t)
	a, lib, seed := dossierEnrichApp()
	ch := posts(a)
	asked := make(chan string, 4)
	head := music.Album{ID: "al1", Name: "专辑", Released: "2024-03-01", ImageURL: "cover"}
	lead := music.Artist{ID: "a1", Name: "主唱", ImageURL: "face"}
	credits := &music.WorkCredits{Writers: []music.Artist{lead}, Producers: []music.Artist{lead}}
	fake(a).album = func(id string) (*music.AlbumPage, error) {
		asked <- id
		return &music.AlbumPage{
			Album: head,
			Tracks: []music.Track{
				{ID: seed.ID, Source: lib.id, Name: seed.Name, Artists: []music.Artist{lead}, Album: head, Credits: credits},
				{ID: "w1", Source: lib.id, Name: "同辑一", Artists: []music.Artist{lead}, Album: head},
				{ID: "w2", Source: lib.id, Name: "同辑二", Artists: []music.Artist{lead}, Album: head},
				{ID: "w3", Source: lib.id, Name: "同辑三", Artists: []music.Artist{lead}, Album: head},
			},
		}, nil
	}

	a.enrichDossier(lib, seed, nil)
	if len(*due) != 1 {
		t.Fatalf("queued %d requests, want the album only", len(*due))
	}
	(*due)[0]()
	if got := wait(t, asked, "the album"); got != "al1" {
		t.Fatalf("asked for album %q", got)
	}
	runPost(t, ch)
	// 专辑一次补齐了署名、头像和关联作品：真实调度不再排后续请求。
	if len(*due) != 1 {
		t.Fatalf("queued %d requests after the album, want no more", len(*due))
	}
	if e := lib.dossierExtras[seed.ID]; e == nil || e.album == nil || e.busy || e.failed {
		t.Fatalf("extra after the album: %+v", e)
	}
}

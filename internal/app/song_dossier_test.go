package app

import (
	"reflect"
	"testing"

	"mygo-music/internal/music"
)

// TestSongDossier 检查档案只列有明确依据的同源作品，并补全种子而不改动原数据。
func TestSongDossier(t *testing.T) {
	lib := newLibrary(newFakeSource("fake"))
	seed := music.Track{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}, Artists: []music.Artist{{ID: "a1", Name: "Ann"}}}
	lib.likedList = []music.Track{
		{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}},                                                      // 种子的稀疏记录
		{ID: "t1", Name: "Other", Album: music.Album{ID: "al1"}},                                                     // 同专辑，后面还有更完整的同名条目
		{ID: "t2", Name: "Shared", Artists: []music.Artist{{ID: "a1", Name: "Ann"}}},                                 // 共用艺人
		{ID: "t3", Name: "Written", Credits: &music.WorkCredits{Producers: []music.Artist{{ID: "w1", Name: "Wes"}}}}, // 共用创作人
		{ID: "", Name: "No ID", Album: music.Album{ID: "al1"}},                                                       // 无 ID
		{ID: "ep", Name: "Episode", ShowID: "show", Album: music.Album{ID: "al1"}},                                   // 节目
		{ID: "x1", Source: "other", Name: "Foreign", Album: music.Album{ID: "al1"}},                                  // 异源
		{ID: "s2", Name: "seed", Album: music.Album{ID: "al1"}},                                                      // 同名不同 ID
		{ID: "t4", Name: "Unrelated", Artists: []music.Artist{{ID: "z9", Name: "Zed"}}},                              // 没有依据
		{ID: "t5", Name: "No ID twin", Artists: []music.Artist{{Name: "Ann"}}},                                       // 只有同名的人，不算依据
	}
	lib.albums["al1"] = &albumData{album: &music.AlbumPage{Tracks: []music.Track{
		{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1", Name: "Album One", ImageURL: "cover", Released: "2024-03-01"}, Qualities: []string{"high"}, Credits: &music.WorkCredits{Writers: []music.Artist{{ID: "w1", Name: "Wes"}}}},
		{ID: "t1", Name: "Other", Album: music.Album{ID: "al1"}, Credits: &music.WorkCredits{Producers: []music.Artist{{ID: "w1", Name: "Wes"}}}},
	}}}

	got, works := lib.songDossier(seed)
	if got.Credits == nil || len(got.Credits.Writers) != 1 || got.Credits.Writers[0].ID != "w1" || got.Album.ImageURL != "cover" {
		t.Fatalf("seed not filled from the richer record: %+v", got)
	}
	// 同专辑明确的年份和曲目明确的档位只在空缺时补。
	if got.Album.Released != "2024-03-01" || len(got.Qualities) != 1 || got.Qualities[0] != "high" {
		t.Fatalf("seed missing album year or qualities: %+v", got)
	}
	if lib.likedList[0].Credits != nil || lib.albums["al1"].album.Tracks[0].Credits == nil || len(lib.albums["al1"].album.Tracks[0].Qualities) != 1 {
		t.Fatal("songDossier changed what the library loaded")
	}
	want := []struct{ id, reason string }{
		{"t1", T("Same album")},
		{"t2", T("Artists") + " · Ann"},
		{"t3", T("Producers") + " · Wes"},
	}
	if len(works) != len(want) {
		t.Fatalf("works = %+v, want %d", works, len(want))
	}
	for i, w := range want {
		if works[i].track.ID != w.id || works[i].reason != w.reason {
			t.Errorf("works[%d] = %s / %q, want %s / %q", i, works[i].track.ID, works[i].reason, w.id, w.reason)
		}
	}
	// 先到的精简条目不能遮住后来的明确署名。
	if works[0].track.Credits == nil || len(works[0].track.Credits.Producers) != 1 {
		t.Errorf("duplicate kept the sparse row: %+v", works[0].track)
	}
}

// TestSongDossierLoadedPages 检查本地歌曲页、首页和已打开的档案里的曲目同样按依据入选。
func TestSongDossierLoadedPages(t *testing.T) {
	lib := newLibrary(newFakeSource("fake"))
	seed := music.Track{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}, Artists: []music.Artist{{ID: "a1", Name: "Ann"}}}
	lib.browses["songs"] = &browseData{page: &music.Browse{Sections: []music.Section{
		{Tracks: []music.Track{{ID: "b1", Name: "Browse", Album: music.Album{ID: "al1"}}}},
		{Tracks: []music.Track{{ID: "b2", Name: "Browse Foreign", Source: "other", Album: music.Album{ID: "al1"}}}},
	}}}
	lib.home = &music.Browse{Sections: []music.Section{{Tracks: []music.Track{{ID: "h1", Name: "Home", Artists: []music.Artist{{ID: "a1", Name: "Ann"}}}}}}}
	lib.dossiers["d1"] = music.Track{ID: "d1", Name: "Dossier", Credits: &music.WorkCredits{Writers: []music.Artist{{ID: "a1", Name: "Ann"}}}}

	_, works := lib.songDossier(seed)
	want := []string{"b1", "h1", "d1"}
	if len(works) != len(want) {
		t.Fatalf("works = %+v, want %v", works, want)
	}
	for i, id := range want {
		if works[i].track.ID != id {
			t.Errorf("works[%d] = %s, want %s", i, works[i].track.ID, id)
		}
	}
	if works[0].reason != T("Same album") || works[1].reason != T("Artists")+" · Ann" || works[2].reason != T("Songwriters")+" · Ann" {
		t.Errorf("reasons = %q / %q / %q", works[0].reason, works[1].reason, works[2].reason)
	}
}

// TestSongDossierSameIDPodcast 检查同 ID 的播客行既不补种子，也不进关联。
func TestSongDossierSameIDPodcast(t *testing.T) {
	lib := newLibrary(newFakeSource("fake"))
	seed := music.Track{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}, Artists: []music.Artist{{ID: "a1", Name: "Ann"}}}
	lib.likedList = []music.Track{
		{ID: "s1", Name: "Seed", ShowID: "show", Album: music.Album{ID: "al9", Name: "Podcast"}, Credits: &music.WorkCredits{Writers: []music.Artist{{ID: "p1", Name: "Pod"}}}, Qualities: []string{"low"}},
		{ID: "p2", Name: "Episode", ShowID: "show", Artists: []music.Artist{{ID: "a1", Name: "Ann"}}},
	}
	got, works := lib.songDossier(seed)
	if got.Credits != nil || len(got.Qualities) != 0 || got.Album.ID != "al1" || got.Album.Name != "" {
		t.Fatalf("podcast row filled the song: %+v", got)
	}
	if len(works) != 0 {
		t.Fatalf("podcast row listed as a work: %+v", works)
	}
}

// TestSongDossierBlankName 检查共用的人没有名字时不当依据，档案不把空名字或 ID 当姓名展示。
func TestSongDossierBlankName(t *testing.T) {
	lib := newLibrary(newFakeSource("fake"))
	seed := music.Track{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}, Artists: []music.Artist{{ID: "a1", Name: "Ann"}}}
	lib.likedList = []music.Track{
		{ID: "n1", Name: "Blank", Artists: []music.Artist{{ID: "a1", Name: "   "}}},
		{ID: "n2", Name: "Named", Artists: []music.Artist{{ID: "a1", Name: "Ann"}}},
	}
	_, works := lib.songDossier(seed)
	if len(works) != 1 || works[0].track.ID != "n2" || works[0].reason != T("Artists")+" · Ann" {
		t.Fatalf("works = %+v", works)
	}
}

// TestSongDossierBounded 检查候选有上限：落选的不建条目，后到的同专辑仍排在前面，两次结果一致。
func TestSongDossierBounded(t *testing.T) {
	lib := newLibrary(newFakeSource("fake"))
	seed := music.Track{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}, Artists: []music.Artist{{ID: "a1", Name: "Ann"}}}
	for _, id := range []string{"o1", "o2", "o3", "o4", "o5", "o6", "o7", "o8"} {
		lib.likedList = append(lib.likedList, music.Track{ID: id, Name: id, Artists: []music.Artist{{ID: "a1", Name: "Ann"}}})
	}
	for _, id := range []string{"c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8"} {
		lib.recent = append(lib.recent, music.Track{ID: id, Name: id, Album: music.Album{ID: "al1"}})
	}
	_, works := lib.songDossier(seed)
	if len(works) != maxDossierWorks || cap(works) > 2*maxDossierWorks {
		t.Fatalf("works = %d (cap %d), want %d", len(works), cap(works), maxDossierWorks)
	}
	for i, w := range works {
		if w.reason != T("Same album") || w.track.ID != "c"+string(rune('1'+i)) {
			t.Fatalf("works[%d] = %s / %q, want the same-album tracks first", i, w.track.ID, w.reason)
		}
	}
	_, again := lib.songDossier(seed)
	if !reflect.DeepEqual(works, again) {
		t.Error("two reads of the same library gave different works")
	}
}

// TestSongDossierCacheFill 检查只在专辑头和歌手页上的资料补进返回值，原缓存和输入切片都不变。
func TestSongDossierCacheFill(t *testing.T) {
	lib := newLibrary(newFakeSource("fake"))
	seed := music.Track{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}, Artists: []music.Artist{{ID: "a1", Name: ""}, {ID: "a1", Name: "Ann", ImageURL: "face"}}}
	seedArtists := seed.Artists
	lib.albums["al1"] = &albumData{album: &music.AlbumPage{
		Album: music.Album{ID: "al1", Name: "Album One", ImageURL: "cover", Released: "2024-03-01"},
		Tracks: []music.Track{
			{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}, Artists: []music.Artist{{ID: "a1", Name: ""}, {ID: "a1", Name: "Ann", ImageURL: "face"}}, Credits: &music.WorkCredits{Writers: []music.Artist{{ID: "w1"}}}},
			{ID: "t1", Name: "Other", Album: music.Album{ID: "al1"}, Artists: []music.Artist{{ID: "a1", Name: "Ann"}}},
			{ID: "t2", Name: "", Album: music.Album{ID: "al1"}}, // 完全无名称的行不列
		},
	}}
	lib.artists["w1"] = &artistData{page: &music.ArtistPage{Artist: music.Artist{ID: "w1", Name: "Wes", ImageURL: "wes"}}}
	lib.artists["a1"] = &artistData{page: &music.ArtistPage{Artist: music.Artist{ID: "a1", Name: "Ann", ImageURL: "face"}}}

	got, works := lib.songDossier(seed)
	if got.Album.Name != "Album One" || got.Album.ImageURL != "cover" || got.Album.Released != "2024-03-01" {
		t.Fatalf("album head not filled: %+v", got.Album)
	}
	// 重复的同人后条补上名字；只写在返回值里。
	if len(got.Artists) != 1 || got.Artists[0].Name != "Ann" || got.Artists[0].ImageURL != "face" {
		t.Fatalf("artists not filled: %+v", got.Artists)
	}
	if got.Credits == nil || len(got.Credits.Writers) != 1 || got.Credits.Writers[0].Name != "Wes" || got.Credits.Writers[0].ImageURL != "wes" {
		t.Fatalf("songwriter not filled from the artist page: %+v", got.Credits)
	}
	if seedArtists[0].Name != "" || seedArtists[0].ImageURL != "" || seed.Artists[0].Name != "" {
		t.Fatalf("seed slice was written back: %+v", seedArtists)
	}
	if lib.albums["al1"].album.Tracks[0].Artists[0].Name != "" || lib.albums["al1"].album.Tracks[0].Credits.Writers[0].Name != "" {
		t.Fatal("library cache was written back")
	}
	if len(works) != 1 || works[0].track.ID != "t1" || works[0].track.Album.ImageURL != "cover" {
		t.Fatalf("works = %+v", works)
	}
}

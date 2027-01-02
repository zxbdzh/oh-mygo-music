package app

import (
	"reflect"
	"testing"

	"mygo-music/internal/music"
)

// 补查记录只补种子自己的缺口：专辑头和曲目署名来自同 ID 的那张专辑页，歌词头的署名不进模型。
func TestDossierMergeFillsSeedFromOwnExtra(t *testing.T) {
	lib := newLibrary(newFakeSource("fake"))
	seed := music.Track{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}, Artists: []music.Artist{{ID: "a1", Name: "Ann"}}}
	extra := &dossierExtra{
		album: &music.AlbumPage{
			Album: music.Album{ID: "al1", Name: "Album", ImageURL: "cover", Released: "2024-03-01"},
			Tracks: []music.Track{
				{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}, Credits: &music.WorkCredits{Writers: []music.Artist{{ID: "w1", Name: "Wes"}}}},
				{ID: "t1", Name: "Other", Album: music.Album{ID: "al1"}},
			},
		},
		credits: &music.WorkCredits{Writers: []music.Artist{{Name: "Lyricist"}}}, // 只有名字的歌词头署名
	}
	lib.dossierExtras["s1"] = extra
	// 别的歌的补查记录不参与这一份档案。
	lib.dossierExtras["s2"] = &dossierExtra{album: &music.AlbumPage{Album: music.Album{ID: "al1", Name: "Other album"}}}

	got, works := lib.songDossier(seed)
	if got.Album.Name != "Album" || got.Album.ImageURL != "cover" || got.Album.Released != "2024-03-01" {
		t.Fatalf("album head not filled from the extra: %+v", got.Album)
	}
	if got.Credits == nil || len(got.Credits.Writers) != 1 || got.Credits.Writers[0].ID != "w1" {
		t.Fatalf("seed credits = %+v, want only the album page's writer", got.Credits)
	}
	if len(works) != 1 || works[0].track.ID != "t1" || works[0].reason != T("Same album") {
		t.Fatalf("works = %+v, want the album page's other track", works)
	}
	// 输入、补查记录和别的歌的记录都不被改写。
	if seed.Album.Name != "" || seed.Credits != nil || extra.album.Tracks[0].Credits == nil {
		t.Fatalf("wrote back: seed %+v, extra %+v", seed, extra.album.Tracks[0])
	}
	if len(extra.credits.Writers) != 1 || extra.credits.Writers[0].ID != "" {
		t.Fatalf("lyric credits changed: %+v", extra.credits)
	}
}

// 专辑页不是种子这张专辑时整页不用；页里标了别的专辑的行也不当作这张专辑的曲目。
func TestDossierMergeRejectsWrongAlbum(t *testing.T) {
	lib := newLibrary(newFakeSource("fake"))
	seed := music.Track{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}, Artists: []music.Artist{{ID: "a1", Name: "Ann"}}}
	lib.dossierExtras["s1"] = &dossierExtra{album: &music.AlbumPage{
		Album: music.Album{ID: "al9", Name: "Wrong", ImageURL: "wrong", Released: "1999-01-01"},
		Tracks: []music.Track{
			{ID: "s1", Name: "Seed", Album: music.Album{ID: "al9"}, Credits: &music.WorkCredits{Writers: []music.Artist{{ID: "w9", Name: "Wrong"}}}},
			{ID: "t9", Name: "Wrong", Album: music.Album{ID: "al9"}},
		},
	}}

	got, works := lib.songDossier(seed)
	if got.Album.Name != "" || got.Album.ImageURL != "" || got.Album.Released != "" || got.Credits != nil {
		t.Fatalf("a different album filled the seed: %+v", got)
	}
	if len(works) != 0 {
		t.Fatalf("a different album's tracks were listed: %+v", works)
	}

	// 专辑页对得上，但其中一行标了另一张专辑：这一行不收。
	lib.dossierExtras["s1"] = &dossierExtra{album: &music.AlbumPage{
		Album: music.Album{ID: "al1", Name: "Album"},
		Tracks: []music.Track{
			{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}},
			{ID: "t1", Name: "Inside", Album: music.Album{ID: "al1"}},
			{ID: "t2", Name: "Guest", Album: music.Album{ID: "al2"}, Artists: []music.Artist{{ID: "a1", Name: "Ann"}}},
		},
	}}
	_, works = lib.songDossier(seed)
	if len(works) != 1 || works[0].track.ID != "t1" {
		t.Fatalf("works = %+v, want only the row of this album", works)
	}

	// 专辑头对得上，但同曲 ID 的那一行标了别的专辑：这一行不能补种子的署名，也不进关联。
	lib.dossierExtras["s1"] = &dossierExtra{album: &music.AlbumPage{
		Album: music.Album{ID: "al1", Name: "Album"},
		Tracks: []music.Track{
			{ID: "s1", Name: "Seed", Album: music.Album{ID: "al2"}, Credits: &music.WorkCredits{Writers: []music.Artist{{ID: "w2", Name: "Wrong"}}}},
			{ID: "t1", Name: "Inside", Album: music.Album{ID: "al1"}},
		},
	}}
	got, works = lib.songDossier(seed)
	if got.Credits != nil || got.Album.Name != "Album" {
		t.Fatalf("a conflicting row of the seed filled it: %+v", got)
	}
	if len(works) != 1 || works[0].track.ID != "t1" {
		t.Fatalf("works = %+v, want only the row of this album", works)
	}
}

// 补查给种子补上的署名赶在算依据之前到位：本地已载入、靠这份署名才共用的作品不会漏。
func TestDossierMergeCreditsReachLoadedWorks(t *testing.T) {
	lib := newLibrary(newFakeSource("fake"))
	seed := music.Track{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}, Artists: []music.Artist{{ID: "a1", Name: "Ann"}}}
	// 只和补查带进来的制作人共用 ID 的已载入作品。
	lib.likedList = []music.Track{{ID: "t1", Name: "Produced", Credits: &music.WorkCredits{Producers: []music.Artist{{ID: "p1", Name: "Pro"}}}}}
	lib.dossierExtras["s1"] = &dossierExtra{album: &music.AlbumPage{
		Album:  music.Album{ID: "al1", Name: "Album"},
		Tracks: []music.Track{{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}, Credits: &music.WorkCredits{Producers: []music.Artist{{ID: "p1", Name: "Pro"}}}}},
	}}

	got, works := lib.songDossier(seed)
	if got.Credits == nil || len(got.Credits.Producers) != 1 || got.Credits.Producers[0].ID != "p1" {
		t.Fatalf("seed credits = %+v", got.Credits)
	}
	if len(works) != 1 || works[0].track.ID != "t1" || works[0].reason != T("Producers")+" · Pro" {
		t.Fatalf("works = %+v, want the loaded track sharing the producer", works)
	}
}

// 已核实同 ID 的专辑头下面、没标专辑 ID 的行按这张专辑算：只改副本，接口原数据不变，冲突行仍不收。
func TestDossierMergeRowsWithoutAlbumID(t *testing.T) {
	lib := newLibrary(newFakeSource("fake"))
	seed := music.Track{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}, Artists: []music.Artist{{ID: "a1", Name: "Ann"}}}
	extra := &dossierExtra{album: &music.AlbumPage{
		Album: music.Album{ID: "al1", Name: "Album", ImageURL: "cover", Released: "2024-03-01"},
		Tracks: []music.Track{
			{ID: "t1", Name: "Bare"},                                                         // 没标专辑，按这张专辑算
			{ID: "t2", Name: "Guest", Album: music.Album{ID: "al2"}},                         // 冲突，不收
			{ID: "t3", Name: "Bare guest", Artists: []music.Artist{{ID: "a1", Name: "Ann"}}}, // 没标专辑，同样按这张专辑算
		},
	}}
	lib.dossierExtras["s1"] = extra

	_, works := lib.songDossier(seed)
	if len(works) != 2 || works[0].track.ID != "t1" || works[0].reason != T("Same album") || works[1].track.ID != "t3" {
		t.Fatalf("works = %+v, want the bare rows and not the conflicting one", works)
	}
	if works[0].track.Album.ID != "al1" || works[0].track.Album.Name != "Album" || works[0].track.Album.ImageURL != "cover" || works[0].track.Album.Released != "2024-03-01" {
		t.Fatalf("bare row not filled from the album head: %+v", works[0].track.Album)
	}
	if extra.album.Tracks[0].Album.ID != "" || extra.album.Tracks[0].Album.Name != "" {
		t.Fatalf("the album page's own row was changed: %+v", extra.album.Tracks[0].Album)
	}
}

// 已载入的明确资料和缓存优先于补查；补查的作品仍按依据归组、去重并受上限约束。
func TestDossierMergeKeepsLocalFirst(t *testing.T) {
	lib := newLibrary(newFakeSource("fake"))
	seed := music.Track{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"}, Artists: []music.Artist{{ID: "a1", Name: "Ann"}}}
	lib.albums["al1"] = &albumData{album: &music.AlbumPage{Album: music.Album{ID: "al1", Name: "Local", ImageURL: "local", Released: "2024-03-01"}}}
	lib.likedList = []music.Track{{ID: "t1", Name: "Other", Album: music.Album{ID: "al1"}}}
	extra := &dossierExtra{
		album: &music.AlbumPage{
			Album: music.Album{ID: "al1", Name: "Extra", ImageURL: "extra", Released: "1999-01-01"},
			Tracks: []music.Track{
				{ID: "t1", Name: "Other", Album: music.Album{ID: "al1"}, Credits: &music.WorkCredits{Producers: []music.Artist{{ID: "p1", Name: "Pro"}}}},
				{ID: "t2", Name: "Second", Album: music.Album{ID: "al1"}},
				{ID: "x1", Source: "other", Name: "Foreign", Album: music.Album{ID: "al1"}},
				{ID: "ep", ShowID: "show", Name: "Episode", Album: music.Album{ID: "al1"}},
				{ID: "s2", Name: "seed", Album: music.Album{ID: "al1"}},
			},
		},
		tracks: []music.Track{
			{ID: "t1", Name: "Other", Artists: []music.Artist{{ID: "a1", Name: "Ann"}}}, // 已在关联里，只补字段
			{ID: "a2", Name: "Solo", Artists: []music.Artist{{ID: "a1", Name: "Ann"}}},  // 共用艺人
			{ID: "a3", Name: "None", Artists: []music.Artist{{ID: "z9", Name: "Zed"}}},  // 没有依据
			{ID: "a4", Name: "Foreign", Source: "other", Artists: []music.Artist{{ID: "a1", Name: "Ann"}}},
		},
	}
	lib.dossierExtras["s1"] = extra

	got, works := lib.songDossier(seed)
	if got.Album.Name != "Local" || got.Album.ImageURL != "local" || got.Album.Released != "2024-03-01" {
		t.Fatalf("the extra overwrote the loaded album head: %+v", got.Album)
	}
	want := []string{"t1", "t2", "a2"}
	if len(works) != len(want) {
		t.Fatalf("works = %+v, want %v", works, want)
	}
	for i, id := range want {
		if works[i].track.ID != id {
			t.Fatalf("works[%d] = %s, want %s", i, works[i].track.ID, id)
		}
	}
	if works[0].reason != T("Same album") || works[0].track.Credits == nil || len(works[0].track.Credits.Producers) != 1 {
		t.Fatalf("the same ID's richer row was not merged: %+v", works[0])
	}
	if works[2].reason != T("Artists")+" · Ann" {
		t.Fatalf("works[2].reason = %q", works[2].reason)
	}
	_, again := lib.songDossier(seed)
	if !reflect.DeepEqual(works, again) {
		t.Error("two reads with the same extra gave different works")
	}
	if lib.likedList[0].Credits != nil || extra.album.Tracks[0].Credits == nil {
		t.Fatal("the merge wrote back into loaded rows or the extra")
	}
}

// 头像只按严格相同的歌手 ID 补：先看这份档案的补查记录，再看已打开的同源歌手页里核过的合作人头像；
// 已有的图不换，也不写回补查记录、歌手页或已载入的曲目。
func TestDossierMergeAvatarsBySameID(t *testing.T) {
	lib := newLibrary(newFakeSource("fake"))
	seed := music.Track{ID: "s1", Name: "Seed", Album: music.Album{ID: "al1"},
		Artists: []music.Artist{{ID: "a1", Name: "Ann"}, {ID: "a2", Name: "Bo"}, {ID: "a3", Name: "Cy", ImageURL: "own"}, {Name: "No ID"}},
		Credits: &music.WorkCredits{Writers: []music.Artist{{ID: "w1", Name: "Wes"}}}}
	lib.likedList = []music.Track{{ID: "t1", Name: "Other", Album: music.Album{ID: "al1"}, Artists: []music.Artist{{ID: "a1", Name: "Ann"}}}}
	lib.artists["p1"] = &artistData{partnerAvatars: map[string]string{"a2": "face:a2", "a3": "face:a3", "": "face:none"}}
	extra := &dossierExtra{avatars: map[string]string{"a1": "face:a1", "a4": "face:a4"}}
	lib.dossierExtras["s1"] = extra

	got, works := lib.songDossier(seed)
	if len(got.Artists) != 4 || got.Artists[0].ImageURL != "face:a1" || got.Artists[1].ImageURL != "face:a2" ||
		got.Artists[2].ImageURL != "own" || got.Artists[3].ImageURL != "" {
		t.Fatalf("seed artists = %+v", got.Artists)
	}
	if got.Credits == nil || len(got.Credits.Writers) != 1 || got.Credits.Writers[0].ImageURL != "" {
		t.Fatalf("credits = %+v, want no picture for an ID nobody has", got.Credits)
	}
	if len(works) != 1 || works[0].track.Artists[0].ImageURL != "face:a1" {
		t.Fatalf("works = %+v", works)
	}
	// 没有 ID 的人不按名字拿图；记录本身不被改写。
	if seed.Artists[0].ImageURL != "" || extra.avatars["a1"] != "face:a1" || len(extra.avatars) != 2 ||
		lib.artists["p1"].partnerAvatars["a2"] != "face:a2" || lib.likedList[0].Artists[0].ImageURL != "" {
		t.Fatalf("wrote back: seed %+v, extra %v, page %v, loaded %+v", seed.Artists, extra.avatars, lib.artists["p1"].partnerAvatars, lib.likedList[0].Artists)
	}
}

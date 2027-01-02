package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// dossierApp 是一个已载入歌单和专辑的测试应用：专辑里另有一首同专辑作品，
// 署名里一位有 ID、一位只有名字。
func dossierApp() (*app, []music.Track) {
	a := newTestApp()
	a.account = &music.Account{ID: "1", Name: "档案测试"}
	lead := music.Artist{ID: "ar1", Name: "档案主唱"}
	writer := music.Artist{Name: "只写词的人"}
	tracks := []music.Track{
		{ID: "d1", Source: "fake", Name: "档案种子", Duration: 200000, Artists: []music.Artist{lead},
			Album:   music.Album{ID: "al", Name: "档案专辑"},
			Credits: &music.WorkCredits{Writers: []music.Artist{lead, writer}, Producers: []music.Artist{lead}}},
		{ID: "d2", Source: "fake", Name: "同辑第二首", Duration: 200000, Artists: []music.Artist{lead},
			Album: music.Album{ID: "al", Name: "档案专辑"}},
	}
	a.albums["al"] = &albumData{album: &music.AlbumPage{
		Album: music.Album{ID: "al", Name: "档案专辑", Artists: []music.Artist{lead}}, Tracks: tracks}}
	a.playlists["10"] = &music.Playlist{ID: "10", Name: "档案歌单", Mine: true, Tracks: tracks}
	a.mine = []music.Playlist{{ID: "10", Name: "档案歌单", Mine: true}}
	a.route = route{page: pagePlaylist, src: "fake", id: "10"}
	return a, tracks
}

// clickLink 点页面上以 name 命名的链接，按它真实的目标跳转。
func clickLink(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	link, ok := tt.AccessByRole(ui.RoleLink, name)
	if !ok || link.Offscreen {
		t.Fatalf("页面上没有可点的链接 %q", name)
	}
	tt.ClickAt(link.Bounds.Center())
}

// 从歌曲右键菜单选「歌曲档案」：进入档案页并留下快照，不起播、不改队列。
func TestSongDossierFromSongMenu(t *testing.T) {
	a, tracks := dossierApp()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.RightClick(tracks[0].Name); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, T("Song dossier")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.route.page != pageSongDossier || a.route.id != tracks[0].ID || a.route.src != "fake" {
		t.Fatalf("打开了 %+v，应为 %q 的档案", a.route, tracks[0].ID)
	}
	if _, ok := a.library.dossiers[tracks[0].ID]; !ok {
		t.Fatalf("没有为 %q 留下快照", tracks[0].ID)
	}
	if a.pl.Current() != nil || len(a.pl.Queue()) != 0 {
		t.Fatal("打开档案就开始了播放或改了队列")
	}
}

// 已载入的同专辑作品点进去是它的档案，逐级返回回到原歌单，全程不起播。
func TestSongDossierRelatedThenBack(t *testing.T) {
	a, tracks := dossierApp()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	a.openSongDossier(tracks[0])
	settled(tt)
	if a.route.page != pageSongDossier || a.route.id != tracks[0].ID {
		t.Fatalf("打开的是 %+v，应为种子档案", a.route)
	}
	if err := tt.Click(tracks[1].Name); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.route.page != pageSongDossier || a.route.id != tracks[1].ID {
		t.Fatalf("点了关联作品后停在 %+v，应为 %q 的档案", a.route, tracks[1].ID)
	}
	if err := tt.Click(T("Back")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.route.page != pageSongDossier || a.route.id != tracks[0].ID {
		t.Fatalf("第一次返回到 %+v，应回到种子档案", a.route)
	}
	if err := tt.Click(T("Back")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.route.page != pagePlaylist || a.route.id != "10" {
		t.Fatalf("第二次返回到 %+v，应回到原歌单", a.route)
	}
	if a.pl.Current() != nil || len(a.pl.Queue()) != 0 {
		t.Fatal("在档案之间跳转就开始了播放或改了队列")
	}
}

// 档案里的专辑和有 ID 的署名者只是跳转，不开始播放，也不改队列。
func TestSongDossierLinksKeepPlayback(t *testing.T) {
	a, tracks := dossierApp()
	a.pl.Cue([]music.Track{{ID: "q1", Source: "fake", Name: "队列里的歌", Duration: 200000}})
	a.pl.Hold(5 * time.Second)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	a.openSongDossier(tracks[0])
	settled(tt)
	clickLink(t, tt, tracks[0].Album.Name)
	settled(tt)
	if a.route.page != pageAlbum || a.route.id != tracks[0].Album.ID {
		t.Fatalf("专辑入口打开的是 %+v", a.route)
	}
	a.openSongDossier(tracks[0])
	settled(tt)
	clickLink(t, tt, tracks[0].Artists[0].Name)
	settled(tt)
	if a.route.page != pageArtist || a.route.id != tracks[0].Artists[0].ID {
		t.Fatalf("署名入口打开的是 %+v", a.route)
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != "q1" {
		t.Fatalf("跳转后当前曲目变成 %+v", cur)
	}
	assertUpcomingIDs(t, a, []string{"q1"})
}

// 跨来源的曲目按它自己的来源取资料：快照保持入口时的简略信息，补全只发生在渲染时，
// 页面上的专辑链接和关联作品都来自原库；浏览库里同名的歌不混进来。
func TestSongDossierUsesTrackSourceLibrary(t *testing.T) {
	a := newTestApp()
	a.account = &music.Account{ID: "1", Name: "档案测试"}
	other := addFake(a, newFakeSource("other"))
	lead := music.Artist{ID: "o1", Name: "他源歌手"}
	full := music.Track{ID: "s1", Source: "other", Name: "同名曲", Duration: 200000,
		Artists: []music.Artist{lead}, Album: music.Album{ID: "oa", Name: "他源专辑"},
		Credits: &music.WorkCredits{Writers: []music.Artist{lead}}}
	otherWork := music.Track{ID: "s2", Source: "other", Name: "他源同辑", Duration: 200000,
		Artists: []music.Artist{lead}, Album: music.Album{ID: "oa", Name: "他源专辑"}}
	other.albums["oa"] = &albumData{album: &music.AlbumPage{
		Album: music.Album{ID: "oa", Name: "他源专辑"}, Tracks: []music.Track{full, otherWork}}}
	// 浏览库里的同名歌属于 fake 自己。
	twin := music.Track{ID: "f1", Source: "fake", Name: "同名曲", Duration: 200000,
		Artists: []music.Artist{{ID: "f9", Name: "浏览库歌手"}}, Album: music.Album{ID: "fa", Name: "浏览库专辑"}}
	a.albums["fa"] = &albumData{album: &music.AlbumPage{
		Album: music.Album{ID: "fa", Name: "浏览库专辑"}, Tracks: []music.Track{twin}}}
	// 列表里只有来源和 ID，没有署名和专辑名。
	listed := full
	listed.Credits, listed.Album.Name = nil, ""
	a.playlists["10"] = &music.Playlist{ID: "10", Name: "浏览歌单", Mine: true, Tracks: []music.Track{listed, twin}}
	a.mine = []music.Playlist{{ID: "10", Name: "浏览歌单", Mine: true}}
	a.route = route{page: pagePlaylist, src: "fake", id: "10"}

	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.RightClick(listed.Name); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, T("Song dossier")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.route.page != pageSongDossier || a.route.id != "s1" || a.route.src != "other" {
		t.Fatalf("打开的是 %+v，应为他源曲目 s1 的档案", a.route)
	}
	if a.library.id != "other" {
		t.Fatalf("档案取自 %q，应为曲目自己的来源", a.library.id)
	}
	if _, ok := a.libOf("fake").dossiers["s1"]; ok {
		t.Fatal("快照混进了浏览库")
	}
	// 快照保持入口时的原样：补全只发生在渲染时，不写回快照。
	snap, ok := a.library.dossiers["s1"]
	if !ok {
		t.Fatal("原库没有留下快照")
	}
	if snap.ID != listed.ID || snap.Source != "other" || snap.Album.Name != "" || snap.Credits != nil {
		t.Fatalf("快照 %+v 应保持列表里的简略信息", snap)
	}
	// 页面上只有原库补全出来的他源专辑链接：点它按真实目标跳转。
	if _, ok := tt.AccessByRole(ui.RoleLink, "浏览库专辑"); ok {
		t.Fatal("页面上出现了浏览库的专辑")
	}
	clickLink(t, tt, "他源专辑")
	settled(tt)
	if a.route.page != pageAlbum || a.route.id != "oa" || a.route.src != "other" {
		t.Fatalf("专辑链接打开的是 %+v，应为他源专辑 oa", a.route)
	}
	a.openSongDossier(listed)
	settled(tt)
	if err := tt.Click(otherWork.Name); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.route.page != pageSongDossier || a.route.id != "s2" || a.route.src != "other" {
		t.Fatalf("点了关联作品后停在 %+v，应为他源曲目 s2 的档案", a.route)
	}
	if a.pl.Current() != nil || len(a.pl.Queue()) != 0 {
		t.Fatal("跨来源打开档案就开始了播放或改了队列")
	}
}

// 底栏「Song actions」里的档案入口：已暂停的当前曲进档案，原曲和队列都不变；
// 从档案进合作星图再返回，仍是同一首、同一队列。
func TestSongDossierBarSongActionsKeepsPlayback(t *testing.T) {
	a, tracks := dossierApp()
	a.pl.Cue([]music.Track{tracks[0], tracks[1]})
	// 只 Cue 不 Hold：当前曲是暂停态，位置为 0，不看墙钟。
	// 先 Hold 再点播放键会走重新取流，这里不要那样暂停。
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if a.pl.Playing() {
		t.Fatal("当前曲应是暂停态")
	}
	entry := a.pl.QueueEntryID(0)
	if err := tt.Click(T("Song actions")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if err := tt.Click(T("Song dossier")); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	settled(tt)
	if a.route.page != pageSongDossier || a.route.id != tracks[0].ID || a.route.src != "fake" {
		t.Fatalf("打开的是 %+v，应为当前曲的档案", a.route)
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != tracks[0].ID {
		t.Fatalf("当前曲变成 %+v", cur)
	}
	if a.pl.QueueEntryID(0) != entry || a.pl.Playing() || a.pl.Position() != 0 {
		t.Fatalf("档案入口动了播放：entry=%d playing=%v pos=%v", a.pl.QueueEntryID(0), a.pl.Playing(), a.pl.Position())
	}
	assertUpcomingIDs(t, a, []string{tracks[0].ID, tracks[1].ID})
	// 档案里的合作入口只跳转，星图按自己的规则取数；返回后还是同一首歌。
	if err := tt.Click(T("Collaborations")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.route.page != pageCollabs || a.route.id != tracks[0].Artists[0].ID {
		t.Fatalf("合作入口打开的是 %+v", a.route)
	}
	if err := tt.Click(T("Back")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.route.page != pageSongDossier || a.route.id != tracks[0].ID {
		t.Fatalf("返回到 %+v，应回到档案", a.route)
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != tracks[0].ID || a.pl.QueueEntryID(0) != entry || a.pl.Playing() {
		t.Fatalf("往返后播放变了：%v entry=%d playing=%v", cur, a.pl.QueueEntryID(0), a.pl.Playing())
	}
	assertUpcomingIDs(t, a, []string{tracks[0].ID, tracks[1].ID})
}

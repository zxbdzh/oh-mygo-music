package app

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 右键收藏歌单时取齐后续页，跳过灰歌和重叠项，保留当前曲、原有待播和所在页面。
func TestPlaylistQueueFromSidebar(t *testing.T) {
	a := editTestApp()
	a.pl.Cue([]music.Track{song("now", "当前"), song("next", "待播")})
	ch := posts(a)
	fake(a).playlist = func(id string) (*music.Playlist, error) {
		if id != "20" {
			return nil, errors.New("wrong playlist")
		}
		return &music.Playlist{ID: id, TrackCount: 5, Tracks: []music.Track{song("a", "甲"), {ID: "gray", Unavailable: true}}}, nil
	}
	fake(a).playlistTracks = func(id string, offset int) (*music.Page, error) {
		switch offset {
		case 2:
			return &music.Page{Tracks: []music.Track{{ID: "a", Source: "fake"}, song("b", "乙")}, More: true}, nil
		case 4:
			return &music.Page{Tracks: []music.Track{song("c", "丙")}}, nil
		}
		return nil, errors.New("wrong offset")
	}
	tt := ui.NewTester(a.view, 1243, 790)
	tt.Frame()
	// 歌词收藏入口增加后，收藏的歌单可能位于首屏下方。
	tt.Scroll(ui.Point{X: 80, Y: 300}, 0, 2000)
	settled(tt)
	if err := tt.RightClick("飙升榜"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Add to Queue"); err != nil {
		t.Fatal(err)
	}
	// 加载期间再右键，不能并发请求同一张歌单。
	tt.Frame()
	if err := tt.RightClick("飙升榜"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Add to Queue"); err == nil {
		t.Fatal("queued the same playlist twice while loading")
	}
	closeMenu(tt)
	// 页面还会回传收藏等请求，等待这张歌单完成，不能假定第一条回调就是入队。
	until(t, ch, func() bool { return !a.queuingPl["20"] })
	tt.Frame()
	q := a.pl.Queue()
	if len(q) != 5 || q[1].ID != "next" || q[2].ID != "a" || q[3].ID != "b" || q[4].ID != "c" || q[2].Source != "fake" || a.pl.Current().ID != "now" || a.route.id != "10" {
		t.Fatalf("route=%+v, queue=%+v, notice=%q", a.route, q, a.toast)
	}
}

// 推荐卡片也能直接入队；翻页失败或账号已变更时，原有队列与缓存不动。
func TestPlaylistQueueFromCard(t *testing.T) {
	a := editTestApp()
	a.pl.Cue([]music.Track{song("now", "当前")})
	pl := a.playlists["10"]
	pl.TrackCount = 3
	ch := posts(a)
	fake(a).playlistTracks = func(string, int) (*music.Page, error) { return nil, errors.New("offline") }
	tt := ui.NewTester(func() { a.playlistCard(pl) }, 400, 480)
	tt.Frame()
	if err := tt.RightClick(pl.Name); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Add to Queue"); err != nil {
		t.Fatal(err)
	}
	runPost(t, ch)
	if len(a.pl.Queue()) != 1 || a.queuingPl[pl.ID] {
		t.Fatal("failed request partially queued or blocked retry")
	}
	fake(a).playlistTracks = func(string, int) (*music.Page, error) {
		return &music.Page{Tracks: []music.Track{song("3", "丙")}}, nil
	}
	a.queuePlaylist(a.library, pl.ID)
	a.library.forgetPages()
	runPost(t, ch)
	if len(a.pl.Queue()) != 1 || len(pl.Tracks) != 2 {
		t.Fatal("stale result changed the queue or original playlist")
	}
}

// 后面还有歌时，整页重叠也要继续；空页无法推进偏移时不能把前半张歌单当作成功。
func TestPlaylistQueueOverlappingPageAndRetry(t *testing.T) {
	a := editTestApp()
	a.pl.Cue(sourced(song("now", "Before")))
	pl := a.playlists["10"]
	pl.TrackCount = 5
	ch := posts(a)
	fake(a).playlistTracks = func(string, int) (*music.Page, error) {
		return &music.Page{More: true}, nil
	}
	a.queuePlaylist(a.library, pl.ID)
	runPost(t, ch)
	assertUpcomingIDs(t, a, []string{"now"})

	fake(a).playlistTracks = func(_ string, offset int) (*music.Page, error) {
		switch offset {
		case 2:
			return &music.Page{Tracks: pl.Tracks, More: true}, nil
		case 4:
			return &music.Page{Tracks: []music.Track{song("3", "Last")}}, nil
		}
		return nil, errors.New("wrong offset")
	}
	a.queuePlaylist(a.library, pl.ID)
	runPost(t, ch)
	assertUpcomingIDs(t, a, []string{"now", "1", "2", "3"})
}

// 在筛选中的详情菜单加入歌单时，仍应按完整歌单顺序追加，不改变当前播放。
func TestPlaylistQueueIgnoresFilter(t *testing.T) {
	a := editTestApp()
	a.pl.Cue(sourced(song("now", "Before")))
	tt := ui.NewTester(a.view, 1243, 790)
	settled(tt)
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.Type("宝船")
	settled(tt)
	if len(a.localSearch.query) == 0 || tt.HasText("一张相片") {
		t.Fatal("playlist is not filtered")
	}
	if err := tt.Click(T("More")); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Add to Queue"); err != nil {
		t.Fatal(err)
	}
	assertUpcomingIDs(t, a, []string{"now", "1", "2"})
	if a.pl.Current().ID != "now" {
		t.Fatal("interrupted current track")
	}
}

// 空队列沿用播放器的开播规则，灰歌不入队，后续主动追加保留独立的播放位置。
func TestPlaylistQueueEmptyAndRepeat(t *testing.T) {
	a := editTestApp()
	tracks := a.playlists["10"].Tracks
	tracks[0].Unavailable = true
	a.queuePlaylist(a.library, "10")
	a.queuePlaylist(a.library, "10")
	assertUpcomingIDs(t, a, []string{"2", "2"})
	if a.pl.Current() == nil || a.pl.Current().ID != "2" || a.pl.QueueEntryID(0) == a.pl.QueueEntryID(1) || tracks[1].Source != "" {
		t.Fatal("empty queue did not start with independent copies of the playable song")
	}
}

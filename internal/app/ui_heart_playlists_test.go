package app

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

func heartTestPlayer() *app {
	a := editTestApp()
	a.route = route{page: pageHome, src: "fake"}
	tr := a.playlists["10"].Tracks[1]
	tr.Source = "fake"
	a.liked = map[string]bool{tr.ID: true}
	a.likeChecked[tr.ID] = time.Now()
	a.pl.Cue([]music.Track{tr})
	a.pl.Hold(52 * time.Second)
	return a
}

// 刷新在途时本机已完成的增删优先；旧响应不得回滚，重启也无需重扫整张歌单。
func TestPlaylistIndexWriteDuringRefresh(t *testing.T) {
	a := heartTestPlayer()
	posted := posts(a)
	a.settings.path = t.TempDir() + "/settings.json"
	a.mine = a.mine[:1]
	a.mine[0].TrackCount = 2
	a.syncPlaylistIndex(a.library)
	runPost(t, posted)
	a.indexPlaylistDetail(a.library, a.playlists["10"])
	fake(a).playlist = func(pid string) (*music.Playlist, error) {
		return &music.Playlist{ID: pid, Tracks: []music.Track{song("2", "Old")}}, nil
	}
	a.checkPlaylistIndex(a.library, true)
	a.confirmPlaylistMember(a.library, "10", "2", false)
	a.confirmPlaylistMember(a.library, "10", "new", true)
	runPost(t, posted)
	<-a.playlistWriting
	b := heartTestPlayer()
	b.settings.path, b.mine = a.settings.path, a.mine
	posted = posts(b)
	b.openPlaylistPick(b.library, "", song("new", "New"))
	runPost(t, posted)
	if b.locations.busy || !playlistHasTracks(b.library, b.mine[0], b.playlistPick.tracks) || playlistHasTracks(b.library, b.mine[0], []music.Track{*b.pl.Current()}) {
		t.Fatal("late refresh replaced the confirmed edits")
	}
}

// 关窗后继续查，失败不丢前一页；重启后换歌只补缺页，已查完的命中和未命中都不再联网。
func TestPlaylistIndexResume(t *testing.T) {
	path := t.TempDir() + "/settings.json"
	start := func() (*app, chan func()) {
		a := heartTestPlayer()
		a.settings.path = path
		a.mine[1].TrackCount = 3
		return a, posts(a)
	}
	a, posted := start()
	var details, pages atomic.Int32
	fake(a).playlist = func(pid string) (*music.Playlist, error) {
		details.Add(1)
		return &music.Playlist{ID: pid, TrackCount: 3, Tracks: []music.Track{song("2", "First"), song("other", "Other")}}, nil
	}
	fake(a).playlistTracks = func(string, int) (*music.Page, error) {
		pages.Add(1)
		return nil, music.ErrUnavailable
	}
	a.openPlaylistPick(a.library, "", *a.pl.Current())
	a.playlistPick.open.Set(false)
	until(t, posted, func() bool { return !a.locations.loading && !a.locations.busy })
	if !a.locations.failed["11"] || pages.Load() != 1 || !a.membership("11").IDs["other"] {
		t.Fatal("did not retain the whole first page after pagination failed")
	}
	<-a.playlistWriting
	b, posted := start()
	fake(b).playlist = fake(a).playlist
	fake(b).playlistTracks = func(pid string, offset int) (*music.Page, error) {
		pages.Add(1)
		if pid != "11" || offset != 2 {
			return nil, music.ErrUnsupported
		}
		return &music.Page{Tracks: []music.Track{song("last", "Last")}}, nil
	}
	b.openPlaylistPick(b.library, "", song("other", "Other"))
	runPost(t, posted)
	if !playlistHasTracks(b.library, b.mine[1], b.playlistPick.tracks) {
		t.Fatal("cached first page missing while fetching the next")
	}
	b.openPlaylistPick(b.library, "", song("last", "Last"))
	until(t, posted, func() bool { return !b.locations.busy })
	<-b.playlistWriting
	c, posted := start()
	fake(c).playlist, fake(c).playlistTracks = fake(b).playlist, fake(b).playlistTracks
	c.syncPlaylistIndex(c.library)
	runPost(t, posted)
	if !playlistHasTracks(c.library, c.mine[1], []music.Track{song("last", "Last")}) {
		t.Fatal("restart lost the last page")
	}
	c.openPlaylistPick(c.library, "", song("absent", "Absent"))
	if c.locations.busy || details.Load() != 1 || pages.Load() != 2 || playlistHasTracks(c.library, c.mine[1], c.playlistPick.tracks) {
		t.Fatalf("cache miss repeated a scan: details=%d pages=%d", details.Load(), pages.Load())
	}
	c.account = &music.Account{ID: "another"}
	c.syncPlaylistIndex(c.library)
	c.indexWanted = false
	runPost(t, posted)
	if c.membership("11") != nil {
		t.Fatal("restored another listener's cache")
	}
}

// 首次打开等待歌单列表；数量变化只查那一张，手动刷新才检查同数量换歌。
func TestPlaylistIndexRefresh(t *testing.T) {
	a := heartTestPlayer()
	posted := posts(a)
	lists := a.mine
	a.mine = nil
	fake(a).playlists = func() ([]music.Playlist, error) { return lists, nil }
	var calls atomic.Int32
	fake(a).playlist = func(pid string) (*music.Playlist, error) {
		calls.Add(1)
		tracks := []music.Track{song("3", "Replacement")}
		if pid == "11" && calls.Load() > 1 {
			tracks = append(tracks, song("4", "Second"))
		}
		return &music.Playlist{ID: pid, Tracks: tracks}, nil
	}
	a.openPlaylistPick(a.library, "", *a.pl.Current())
	until(t, posted, func() bool { return a.mineLoaded && !a.locations.busy })
	if calls.Load() != 1 || !playlistHasTracks(a.library, a.mine[0], a.playlistPick.tracks) {
		t.Fatal("did not reuse the already loaded playlist")
	}
	a.mine[1].TrackCount = 2
	a.syncPlaylistIndex(a.library)
	until(t, posted, func() bool { return !a.locations.busy })
	if calls.Load() != 2 {
		t.Fatal("did not refresh just the changed playlist")
	}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickShare(t, tt, "Refresh playlist locations")
	until(t, posted, func() bool { return !a.locations.busy })
	settled(tt)
	if calls.Load() != 4 || playlistHasTracks(a.library, a.mine[0], a.playlistPick.tracks) {
		t.Fatal("manual refresh left a stale match from the old detail page")
	}
}

// 悬停只查本机；右键自动取得后续页的归属，不改变喜欢状态或重复添加。
func TestHeartPlaylistPicker(t *testing.T) {
	a := heartTestPlayer()
	posted := posts(a)
	var calls atomic.Int32
	fake(a).playlist = func(pid string) (*music.Playlist, error) {
		calls.Add(1)
		return &music.Playlist{ID: pid, Tracks: []music.Track{song("other", "Other")}, TrackCount: 3}, nil
	}
	fake(a).playlistTracks = func(pid string, offset int) (*music.Page, error) {
		if pid != "11" || offset != 1 {
			return nil, music.ErrUnsupported
		}
		return &music.Page{Tracks: []music.Track{song("2", "宝船"), song("3", "Another")}}, nil
	}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if err := tt.Hover("Unlike"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if calls.Load() != 0 {
		t.Fatal("hover fetched playlists")
	}
	if err := tt.RightClick("Unlike"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if !a.liked["2"] || !a.playlistPick.open.Peek() {
		t.Fatal("right-click changed like or did not open the picker")
	}
	if b, ok := tt.AccessByRole(ui.RoleButton, "通勤"); !ok || !b.Disabled {
		t.Fatal("missing confirmed playlist")
	}
	until(t, posted, func() bool { return !a.locations.busy })
	settled(tt)
	if b, ok := tt.AccessByRole(ui.RoleButton, "睡前"); !ok || !b.Disabled || calls.Load() != 1 {
		t.Fatalf("did not mark paged match: %+v calls=%d", b, calls.Load())
	}
}

// 切换账号时，晚到的检查不能给新账号标记，后续歌单也不再读取。
func TestHeartPlaylistAccountChange(t *testing.T) {
	a := heartTestPlayer()
	posted := posts(a)
	var calls atomic.Int32
	a.mine = append(a.mine, music.Playlist{ID: "12", Mine: true})
	fake(a).playlist = func(pid string) (*music.Playlist, error) {
		calls.Add(1)
		return &music.Playlist{ID: pid, Tracks: []music.Track{song("2", "宝船")}}, nil
	}
	a.openPlaylistPick(a.library, "", *a.pl.Current())
	idx := a.locations
	a.account = &music.Account{ID: "new"}
	runPost(t, posted)
	if idx.busy || calls.Load() != 1 || idx.rows["11"] != nil {
		t.Fatal("used another account's result")
	}
}

// 添加成功会让歌单详情缓存失效，此时仍应能查询位置；移除后不再误报。
func TestHeartPlaylistWrites(t *testing.T) {
	a := heartTestPlayer()
	posted := posts(a)
	src := fake(a)
	delete(a.caps, "playlists")
	src.addTo = func(string, []string) error { return nil }
	src.removeFrom = func(string, []string) error { return nil }
	tr := a.pl.Current()
	a.addToThen(a.library, "11", tr, nil)
	runPost(t, posted)
	if !playlistHasTracks(a.library, a.mine[1], []music.Track{*tr}) {
		t.Fatal("lost confirmed write")
	}
	a.removeFrom(a.library, "11", tr)
	runPost(t, posted)
	if playlistHasTracks(a.library, a.mine[1], []music.Track{*tr}) {
		t.Fatal("removal not reflected")
	}
}

// 在小窗检查红心浮层的长歌单名和分组，不占用常驻底栏空间。
func TestHeartPlaylistFrame(t *testing.T) {
	dir := framesDir(t)
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(prev)
	a := heartTestPlayer()
	posted := posts(a)
	fake(a).playlist = func(pid string) (*music.Playlist, error) {
		pl := &music.Playlist{ID: pid}
		if pid == "12" {
			pl.Tracks = []music.Track{song("2", "宝船")}
		}
		return pl, nil
	}
	a.mine = append(a.mine, music.Playlist{ID: "12", Name: "公路旅行与山间的风", Mine: true}, music.Playlist{ID: "13", Name: "周末下午", Mine: true})
	a.setMember("12", "2", true)
	a.settings.RecentPlaylistAdds = map[string][]string{"fake\x001": {"11"}}
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(true)
	settled(tt)
	if err := tt.Hover(T("Unlike")); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	settled(tt)
	saveFrame(t, dir, "heart.png", tt.Image())
	if err := tt.RightClick(T("Unlike")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveFrame(t, dir, "heart-picker-checking.png", tt.Image())
	until(t, posted, func() bool { return !a.locations.busy })
	settled(tt)
	tt.Resize(1080, 800)
	settled(tt)
	saveFrame(t, dir, "heart-picker.png", tt.Image())
}

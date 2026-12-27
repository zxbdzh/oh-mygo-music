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

// 悬停不读取未打开的歌单，右键不改变喜欢状态；主动核查能认出后续页并阻止重复添加。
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
		return &music.Page{More: true, Tracks: []music.Track{song("2", "宝船")}}, nil
	}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if err := tt.Hover("Unlike"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.RightClick("Unlike"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if calls.Load() != 0 || !a.liked["2"] || !a.playlistPick.heart {
		t.Fatal("right-click changed like or fetched playlists")
	}
	if b, ok := tt.AccessByRole(ui.RoleButton, "通勤"); !ok || !b.Disabled {
		t.Fatal("missing confirmed playlist")
	}
	clickShare(t, tt, "Check playlists")
	until(t, posted, func() bool { tt.Frame(); return a.plMembers["11"]["2"] })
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
	busy := ui.NewSignal(false)
	a.checkHeartPlaylists(busy)
	a.account = &music.Account{ID: "new"}
	runPost(t, posted)
	if busy.Peek() || calls.Load() != 1 || a.plMembers["11"]["2"] {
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
	posts(a)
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
	saveFrame(t, dir, "heart-picker.png", tt.Image())
}

package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 浏览其他平台和切换取流版本后，底栏、播放页、快捷键和外部控制仍操作队列原曲。
func TestFavoriteOriginal(t *testing.T) {
	a, ch := agentTestApp(t)
	_, origin := addOther(a)
	origin.account = &music.Account{ID: "me"}
	tr := music.Track{ID: "7", Name: "Seven", Source: "other", PlaybackID: "alt"}
	a.pl.Cue([]music.Track{tr})
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.changeFavoriteTarget(origin, favoriteTarget{AppOnly: true})
	delete(origin.caps, "like")
	a.liked = map[string]bool{"7": false}
	origin.liked = map[string]bool{"7": false}
	tt := ui.NewTester(a.view, 1000, 680)
	settled(tt)
	if err := tt.Click(T("Like")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	sameID := tr
	sameID.Source = "fake"
	if !a.isLiked(&tr) || a.isLiked(&sameID) || origin.liked["7"] || len(origin.wantLikes) > 0 {
		t.Fatal("heart escaped the app-only scope")
	}
	var saved settings
	data, err := os.ReadFile(a.settings.path)
	if err != nil || json.Unmarshal(data, &saved) != nil {
		t.Fatal("missing saved favorite")
	}
	got := saved.AppFavorites[origin.favoriteScope()]["7"]
	if got.Source != "other" || got.ID != "7" || got.PlaybackID != "" || !saved.FavoriteTargets["other"].AppOnly {
		t.Fatalf("saved wrong track: %+v", got)
	}
	a.nowPlaying.Set(true)
	a.setNowPlayingDrawer(paneQueue)
	settled(tt)
	if err := tt.Click(T("Unlike")); err != nil {
		t.Fatal(err)
	}
	if a.isLiked(&tr) {
		t.Fatal("player failed to remove favorite")
	}
	a.likeCurrentQuietly()
	if now := a.agentNow(); now.Liked == nil || !*now.Liked {
		t.Fatal("shortcut and external control disagree")
	}
	origin.account = &music.Account{ID: "second"}
	if a.isLiked(&tr) {
		t.Fatal("previous account visible")
	}
	origin.account = &music.Account{ID: "me"}
	if out, failed := agentTool(t, a, ch, "like", `{"liked":false}`); failed || a.isLiked(&tr) {
		t.Fatalf("agent unlike: %v", out)
	}
	a.libs = a.libs[:1]
	a.toggleLike(&tr)
	if a.isLiked(&tr) || a.liked["7"] || len(a.likeWrites) > 0 {
		t.Fatal("missing original source redirected the heart")
	}
}

// 小窗与列表共用原曲标识，取消后侧栏收藏列表同步移除。
func TestFavoriteListAndNotch(t *testing.T) {
	a, tr := quietLikeApp()
	a.changeFavoriteTarget(a.library, favoriteTarget{AppOnly: true})
	n := &notch{a: a, open: true, w0: 185, h0: 32, winW: notchOpenW + 60, winH: 240}
	mini := ui.NewTester(n.view, n.winW, n.winH)
	settled(mini)
	if err := mini.Click(T("Like")); err != nil {
		t.Fatal(err)
	}
	if !a.isLiked(tr) {
		t.Fatal("notch did not add the song")
	}
	a.route = route{page: pageAppFavorites, src: tr.Source}
	list := ui.NewTester(a.view, 1100, 720)
	settled(list)
	if err := list.Click(T("Unlike")); err != nil {
		t.Fatal(err)
	}
	settled(list)
	settled(mini)
	if _, ok := mini.Find(T("Like")); !ok || a.isLiked(tr) || len(a.settings.AppFavorites[a.favoriteScope()]) != 0 {
		t.Fatal("heart did not clear across windows")
	}
}

func favoritePlaylistApp() (*app, *fakeSource, *library, music.Track, chan func()) {
	a := newTestApp()
	ch := posts(a)
	src, lib := addOther(a)
	lib.account = &music.Account{ID: "u"}
	src.account = func() (*music.Account, error) { return &music.Account{ID: "u"}, nil }
	lists := []music.Playlist{{ID: "list", Name: "My List", Mine: true}, {ID: "second", Name: "Second", Mine: true}}
	lib.mine = slices.Clone(lists)
	lib.mineLoaded = true
	src.playlists = func() ([]music.Playlist, error) { return slices.Clone(lists), nil }
	src.playlist = func(id string) (*music.Playlist, error) { return &music.Playlist{ID: id, Mine: true}, nil }
	a.settings.FavoriteTargets = map[string]favoriteTarget{lib.id: {Playlist: "list", Account: "u"}}
	tr := music.Track{ID: "7", Source: lib.id, PlaybackID: "alt", Name: "Seven"}
	a.pl.Cue([]music.Track{tr})
	return a, src, lib, tr, ch
}

// 连点只执行最后意图，歌单和平台喜欢分别读取；AI 自动分类跳过指定目标。
func TestFavoritePlaylist(t *testing.T) {
	oldSecret := getAISecret
	getAISecret = func(string) ([]byte, error) { return nil, nil }
	t.Cleanup(func() { getAISecret = oldSecret })
	a, src, lib, tr, ch := favoritePlaylistApp()
	var member atomic.Bool
	var writes []string
	src.playlist = func(id string) (*music.Playlist, error) {
		pl := &music.Playlist{ID: id, Mine: true}
		if member.Load() {
			pl.Tracks = []music.Track{tr}
			pl.TrackCount = 1
		}
		return pl, nil
	}
	src.addTo = func(pid string, ids []string) error {
		writes = append(writes, "+"+pid+ids[0])
		member.Store(true)
		return nil
	}
	src.removeFrom = func(pid string, ids []string) error {
		writes = append(writes, "-"+pid+ids[0])
		member.Store(false)
		return nil
	}
	lib.liked = map[string]bool{"7": true}
	if a.isLiked(&tr) {
		t.Fatal("borrowed platform heart")
	}
	req := a.newSuggestionRequest(lib, tr, true)
	candidates, _ := req.pool.selectLists(context.Background(), tr, 0)
	if len(candidates) != 1 || candidates[0].ID != "second" {
		t.Fatal("automatic classification included favorite list")
	}
	a.toggleLike(&tr)
	a.toggleLike(&tr)
	a.toggleLike(&tr)
	until(t, ch, func() bool { return len(lib.favoriteWrites) == 0 })
	if !a.isLiked(&tr) || !member.Load() {
		t.Fatal("playlist reply missing")
	}
	a.likeCurrentQuietly()
	until(t, ch, func() bool { return len(lib.favoriteWrites) == 0 })
	if a.isLiked(&tr) || member.Load() || !lib.liked[tr.ID] || !slices.Equal(writes, []string{"+list7", "-list7"}) {
		t.Fatalf("wrong destination or count: %v", writes)
	}
}

// 旧账号、晚到的权限、只读歌单和失败写入都不能触发回退写入。
func TestFavoriteGuard(t *testing.T) {
	for _, reason := range []string{"changed", "stale", "readonly", "capability", "failed", "disabled", "target", "duplicate", "cancel"} {
		t.Run(reason, func(t *testing.T) {
			a, src, lib, tr, ch := favoritePlaylistApp()
			var writes atomic.Int32
			src.addTo = func(string, []string) error { writes.Add(1); return errors.New("offline") }
			src.removeFrom = src.addTo
			src.like = func(string, bool) error { writes.Add(10); return nil }
			fake(a).like = src.like
			switch reason {
			case "readonly":
				src.playlists = func() ([]music.Playlist, error) { return []music.Playlist{{ID: "list", Mine: true, Fixed: true}}, nil }
			case "capability":
				delete(lib.caps, "removeFromPlaylist")
			case "stale":
				src.account = func() (*music.Account, error) { return &music.Account{ID: "other"}, nil }
			case "duplicate", "cancel":
				src.playlist = func(string) (*music.Playlist, error) {
					return &music.Playlist{ID: "list", Mine: true, Tracks: []music.Track{tr}}, nil
				}
			}
			a.toggleLike(&tr)
			switch reason {
			case "changed":
				lib.account = &music.Account{ID: "new"}
			case "disabled":
				a.libs = a.libs[:1]
			case "target":
				delete(a.settings.FavoriteTargets, lib.id)
			case "cancel":
				a.toggleLike(&tr)
			}
			until(t, ch, func() bool { return len(lib.favoriteWrites) == 0 })
			var want int32
			if reason == "failed" {
				want = 1
			}
			if writes.Load() != want || a.isLiked(&tr) != (reason == "duplicate" || reason == "cancel") || len(lib.likeWrites)+len(a.likeWrites) != 0 {
				t.Fatalf("unexpected write or rollback: %d", writes.Load())
			}
		})
	}
}

// 添加已发出时的取消只能回到同一歌单，移除失败保留已确认的收藏。
func TestFavoriteUndoInFlight(t *testing.T) {
	a, src, lib, tr, ch := favoritePlaylistApp()
	var present atomic.Bool
	src.playlist = func(pid string) (*music.Playlist, error) {
		pl := &music.Playlist{ID: pid}
		if present.Load() {
			pl.Tracks = []music.Track{tr}
		}
		return pl, nil
	}
	started := make(chan bool, 1)
	finish := make(chan bool)
	defer close(finish)
	src.addTo = func(pid string, ids []string) error {
		started <- pid == "list" && slices.Equal(ids, []string{"7"})
		<-finish
		present.Store(true)
		return nil
	}
	var removes atomic.Int32
	src.removeFrom = func(pid string, ids []string) error {
		if pid == "list" && slices.Equal(ids, []string{"7"}) {
			removes.Add(1)
		}
		return errors.New("denied")
	}
	a.toggleLike(&tr)
	runPost(t, ch)
	if !wait(t, started, "add") {
		t.Fatal("wrong add target")
	}
	a.toggleLike(&tr)
	finish <- true
	until(t, ch, func() bool { return len(lib.favoriteWrites) == 0 })
	if !a.isLiked(&tr) || removes.Load() != 1 || lib.liked[tr.ID] || a.liked[tr.ID] {
		t.Fatal("incorrect rollback after remove failure")
	}
}

// 写入配置失败时不显示假红心，不改来源模式，也不向平台补写。
func TestFavoriteSaveFailure(t *testing.T) {
	a, tr := quietLikeApp()
	a.changeFavoriteTarget(a.library, favoriteTarget{AppOnly: true})
	a.settings.path = t.TempDir()
	a.toggleLike(tr)
	a.changeFavoriteTarget(a.library, favoriteTarget{})
	if a.isLiked(tr) || !a.settings.FavoriteTargets[tr.Source].AppOnly || len(a.likeWrites) != 0 {
		t.Fatal("failed save changed target or heart")
	}
}

// 设置中的选择必须改变红心写入位置，重绘后仍使用刚选的目标。
func TestFavoriteSettings(t *testing.T) {
	a := newTestApp()
	a.settingsPage = "favorites"
	a.account = &music.Account{ID: "me"}
	a.mine = []music.Playlist{{ID: "p", Name: "Road", Mine: true}}
	tt := ui.NewTester(a.settingsView, 960, 620)
	settled(tt)
	for _, label := range []string{T("Platform likes"), T("Only in this app")} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settled(tt)
	}
	tr := music.Track{ID: "7", Source: "fake"}
	a.toggleLike(&tr)
	if !a.isLiked(&tr) || a.liked["7"] || len(a.likeWrites) != 0 {
		t.Fatal("selection did not change heart destination")
	}
}

// 用合成音源查看收藏设置和原曲底栏，不连接真实服务。
func TestFavoriteFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	old := i18n.Language()
	defer i18n.SetLanguage(old)
	i18n.SetLanguage(i18n.Chinese)
	a, src, lib, tr, _ := favoritePlaylistApp()
	a.settingsPage = "favorites"
	fake(a).info.Name = "云音乐"
	src.info.Name = "星河音乐"
	lib.mine[0].Name = "通勤"
	a.settings.FavoriteTargets["fake"] = favoriteTarget{AppOnly: true}
	tt := ui.NewTester(a.settingsView, 960, 620)
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "favorites.png", tt.Image())
	lib.setMember("list", tr.ID, true)
	bar := ui.NewTester(a.view, 960, 620)
	bar.SetDark(true)
	settled(bar)
	saveFrame(t, dir, "favorite-player.png", bar.Image())
	a.nowPlaying.Set(true)
	a.setNowPlayingDrawer(paneQueue)
	settled(bar)
	saveFrame(t, dir, "favorite-queue.png", bar.Image())
}

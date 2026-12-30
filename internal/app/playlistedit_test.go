package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// editTestApp is signed in, with two playlists of their own and one saved,
// and shows their playlist 10.
func editTestApp() *app {
	a := newTestApp()
	a.account = &music.Account{ID: "1", Name: "小明"}
	a.mine = []music.Playlist{
		{ID: "10", Name: "通勤", Mine: true},
		{ID: "11", Name: "睡前", Mine: true},
	}
	a.saved = []music.Playlist{{ID: "20", Name: "飙升榜", Saved: true}}
	a.playlists["10"] = &music.Playlist{ID: "10", Name: "通勤", Mine: true, Tracks: []music.Track{
		song("1", "一张相片", "林宥嘉"),
		song("2", "宝船", "DOUDOU"),
	}}
	a.route = route{page: pagePlaylist, src: "fake", id: "10"}
	return a
}

// 批量增删逐首结算，部分失败时只更新成功项并报告数量，播放队列保持独立。
func TestTrackSelectionBatchPlaylist(t *testing.T) {
	for _, remove := range []bool{false, true} {
		for _, fail := range []bool{false, true} {
			name := "add"
			if remove {
				name = "remove"
			}
			if fail {
				name += "-partial-failure"
			}
			t.Run(name, func(t *testing.T) {
				a := editTestApp()
				a.playlists["10"].TrackCount = 2
				ch := posts(a)
				// 刷新歌单列表时仍保留测试账号拥有的两个目标。
				mine := append([]music.Playlist(nil), a.mine...)
				fake(a).playlists = func() ([]music.Playlist, error) { return mine, nil }
				var calls []string
				write := func(pid string, ids []string) error {
					want := "11"
					if remove {
						want = "10"
					}
					if pid != want || len(ids) != 1 {
						t.Errorf("write %s %v, want %s and one ID", pid, ids, want)
					}
					calls = append(calls, ids[0])
					if fail && ids[0] == "2" {
						return errors.New("offline")
					}
					return nil
				}
				fake(a).addTo, fake(a).removeFrom = write, write
				a.pl.Cue(a.playlists["10"].Tracks)
				tt := ui.NewTester(a.view, 1200, 800)
				settled(tt)
				clickDownloadUI(t, tt, "Select")
				clickDownloadUI(t, tt, "Select All")
				if remove {
					clickDownloadUI(t, tt, "Remove from Playlist")
				} else {
					clickDownloadUI(t, tt, "Add to Playlist")
					tt.Frame()
					if err := tt.Click("睡前"); err != nil {
						t.Fatal(err)
					}
				}
				until(t, ch, func() bool { return !a.playlistBatchBusy })
				if len(calls) != 2 || calls[0] != "1" || calls[1] != "2" {
					t.Fatalf("calls %v", calls)
				}
				message := "Added to playlist: 2 succeeded, 0 failed"
				if fail {
					message = "Added to playlist: 1 succeeded, 1 failed"
				}
				if remove {
					message = "Removed from playlist: 2 succeeded, 0 failed"
					want := 0
					if fail {
						message = "Removed from playlist: 1 succeeded, 1 failed"
						want = 1
					}
					remaining := a.playlists["10"].Tracks
					if len(remaining) != want || a.playlists["10"].TrackCount != want || (fail && remaining[0].ID != "2") {
						t.Fatalf("remaining tracks %+v", remaining)
					}
				}
				tt.Frame()
				if !tt.HasText(message) || a.trackSelectActive() || len(a.pl.Queue()) != 2 {
					t.Fatalf("toast %q, selection %v, queue %v", message, a.trackSelectActive(), a.pl.Queue())
				}
			})
		}
	}
}

// The song's menu opens a searchable picker that marks the playlist the song
// is already in, and choosing another playlist adds the song to it.
func TestAddSongToPlaylist(t *testing.T) {
	type add struct{ pid, song string }
	calls := make(chan add, 1)
	a := editTestApp()
	a.playlists["11"] = &music.Playlist{ID: "11", Mine: true}
	fake(a).addTo = func(pid string, songs []string) error { calls <- add{pid, songs[0]}; return nil }
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Add to Playlist…"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	tt.Frame()
	if entry, ok := tt.AccessByRole(ui.RoleButton, "通勤"); !ok || !entry.Disabled {
		t.Errorf("the playlist the song is in isn't marked as added: %+v", entry)
	}
	if err := tt.Click("睡前"); err != nil {
		t.Fatalf("%v; the dialog shows %q", err, tt.Texts())
	}
	tt.Frame()
	if got := wait(t, calls, "the adding"); got != (add{"11", "2"}) {
		t.Errorf("added %+v, want song 2 to playlist 11", got)
	}
}

// AI 分类在选择面板里给出带理由的建议；确认前不写入，关闭面板后它的请求也作废。
func TestPlaylistPickAIClassify(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"playlist_id":"11","confidence":0.9,"reason":"适合睡前"}`,
			}}},
		})
	}))
	defer srv.Close()

	type add struct{ pid, song string }
	calls := make(chan add, 1)
	a := editTestApp()
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"
	a.playlists["11"] = &music.Playlist{ID: "11", Mine: true}
	fake(a).addTo = func(pid string, songs []string) error { calls <- add{pid, songs[0]}; return nil }
	ch := posts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	a.openPlaylistPick(a.library, "", a.playlists["10"].Tracks[1])
	tt.Frame()
	if err := tt.Click(T("AI Classify")); err != nil {
		t.Fatalf("%v; the dialog shows %q", err, tt.Texts())
	}
	until(t, ch, func() bool { return !a.aiSuggestion.busy })
	tt.Frame()
	texts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(texts, T("AI suggestions")) || !strings.Contains(texts, "适合睡前") {
		t.Fatalf("dialog texts = %q", texts)
	}
	if len(calls) != 0 {
		t.Fatalf("wrote before confirming: %d", len(calls))
	}
	if err := tt.Click("睡前"); err != nil {
		t.Fatalf("%v; the dialog shows %q", err, tt.Texts())
	}
	until(t, ch, func() bool { return len(calls) > 0 })
	if got := <-calls; got != (add{"11", "2"}) {
		t.Errorf("added %+v, want song 2 to playlist 11", got)
	}
	if a.aiSuggestion.request != nil {
		t.Error("the dialog's request outlived it")
	}
}

// 对照带 AI 建议的歌单选择面板。
func TestPlaylistPickAIFrame(t *testing.T) {
	dir := framesDir(t)
	lang := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(lang)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": `{"choices":[{"playlist_id":"11","confidence":0.9,"reason":"适合睡前"},{"playlist_id":"12","confidence":0.4,"reason":"也能通勤"}]}`,
			}}},
		})
	}))
	defer srv.Close()
	a := editTestApp()
	a.settings.AIEnabled = true
	a.settings.AIBaseURL = srv.URL
	a.settings.AIModel = "m"

	a.settings.AISmartCollection = true
	a.mine = append(a.mine, music.Playlist{ID: "12", Name: "燃曲", Mine: true}, music.Playlist{ID: "13", Name: "纯音乐", Mine: true})
	for _, pl := range a.mine[1:] {
		a.playlists[pl.ID] = &pl
	}
	ch := posts(a)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetDark(true)
	settled(tt)
	a.openPlaylistPick(a.library, "", a.playlists["10"].Tracks[1])
	tt.Frame()
	clickDownloadUI(t, tt, T("AI Classify"))
	until(t, ch, func() bool { return !a.aiSuggestion.busy })
	settled(tt)
	saveFrame(t, dir, "playlist-pick-ai.png", tt.Image())
}

// 最近添加目标仅在同一个账号内提升，搜索、删除和固定歌单都不能产生重复项。
func TestPlaylistPickRecentTargets(t *testing.T) {
	a := editTestApp()
	a.mine = append(a.mine, music.Playlist{ID: "12"}, music.Playlist{ID: "13"}, music.Playlist{ID: "14", Fixed: true})
	for _, id := range []string{"10", "11", "12", "13", "11"} {
		a.rememberPlaylistAdd(a.library, id)
	}
	choices, recent := a.playlistTargets(a.library, "")
	if len(choices) != 4 || recent != 3 || choices[0].ID != "11" || choices[1].ID != "13" || choices[2].ID != "12" {
		t.Fatalf("recent=%d choices=%v", recent, choices)
	}
	a.mine = a.mine[:2]
	choices, recent = a.playlistTargets(a.library, "")
	if len(choices) != 2 || recent != 1 || choices[0].ID != "11" {
		t.Fatal("a removed target survived refresh")
	}
	if found, n := a.playlistTargets(a.library, "sq"); len(found) != 1 || n != 0 {
		t.Fatal("recent selection escaped search")
	}
	a.account = &music.Account{ID: "2"}
	if _, n := a.playlistTargets(a.library, ""); n != 0 {
		t.Fatal("another account inherited recent playlists")
	}
}

// 歌单选择面板在长列表和深色主题下的布局由帧图验收。
func TestPlaylistPickFrame(t *testing.T) {
	directory := framesDir(t)
	defer i18n.SetLanguage(i18n.English)
	i18n.SetLanguage(i18n.Chinese)
	a := editTestApp()
	giveCover(a, "cover:0", coverImage(s.RGB(40, 90, 170), s.RGB(220, 120, 160)))
	giveCover(a, "cover:1", coverImage(s.RGB(230, 150, 70), s.RGB(120, 40, 90)))
	a.mine[0].ImageURL, a.mine[1].ImageURL = "cover:0", "cover:1"
	a.playlists["11"] = &music.Playlist{ID: "11", Name: "睡前", Mine: true, Tracks: []music.Track{
		song("2", "宝船", "DOUDOU"),
	}}
	for i := 0; i < 20; i++ {
		id := "30" + string(rune('a'+i))
		a.mine = append(a.mine, music.Playlist{ID: id, Name: "歌单 " + string(rune('A'+i)), Mine: true, TrackCount: i * 7, ImageURL: fmt.Sprintf("cover:%d", i%2)})
	}
	for _, id := range []string{"30a", "30e", "30g"} {
		a.rememberPlaylistAdd(a.library, id)
	}
	a.openPlaylistPick(a.library, "10", a.playlists["10"].Tracks[1])
	for _, dark := range []bool{false, true} {
		tt := ui.NewTester(a.view, 900, 700)
		tt.SetDark(dark)
		settled(tt)
		name := "playlist-pick.png"
		if dark {
			name = "playlist-pick-dark.png"
		}
		saveFrame(t, directory, name, tt.Image())
	}
}

// 已加载的歌单若已包含这首歌，选择面板里标为已添加，不能再加入一遍。
func TestAddToPlaylistMarksLoadedPlaylists(t *testing.T) {
	a := editTestApp()
	a.playlists["11"] = &music.Playlist{ID: "11", Name: "睡前", Mine: true, Tracks: []music.Track{
		song("2", "宝船", "DOUDOU"),
	}}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Add to Playlist…"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	tt.Frame()
	if entry, ok := tt.AccessByRole(ui.RoleButton, "睡前"); !ok || !entry.Disabled {
		t.Errorf("a playlist holding the song isn't marked as added: %+v", entry)
	}
}

// Removing a song from the listener's playlist takes its row away at once,
// and asks the source to take it out.
func TestRemoveSongFromPlaylist(t *testing.T) {
	type del struct{ pid, song string }
	calls := make(chan del, 1)
	a := editTestApp()
	fake(a).removeFrom = func(pid string, songs []string) error { calls <- del{pid, songs[0]}; return nil }
	// Playing the id: the queue keeps the song.
	a.pl.Cue(a.playlists["10"].Tracks)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Remove from Playlist"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	tt.Frame()
	if got := wait(t, calls, "the removing"); got != (del{"10", "2"}) {
		t.Errorf("removed %+v, want song 2 from playlist 10", got)
	}
	if _, ok := tt.Find("宝船"); ok {
		t.Error("the song's row is still listed")
	}
	if q := a.pl.Queue(); len(q) != 2 || q[1].ID != "2" {
		t.Errorf("removing the song changed the queue playing: %v", q)
	}
}

// A playlist the listener saved, not made, offers no removing.
func TestNoRemovingFromSavedPlaylist(t *testing.T) {
	a := editTestApp()
	a.playlists["20"] = &music.Playlist{ID: "20", Name: "飙升榜", Tracks: a.playlists["10"].Tracks}
	a.route = route{page: pagePlaylist, src: "fake", id: "20"}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Remove from Playlist"); err == nil {
		t.Error("offered to remove a song from a saved playlist")
	}
}

// 空歌单页的创建入口应沿用当前音源的命名流程，而不是跳回首页。
func TestEmptyPlaylistsCreate(t *testing.T) {
	a := editTestApp()
	a.mine, a.saved = nil, nil
	a.route = route{page: pagePlaylists, src: "fake"}
	tt := ui.NewTester(a.allPlaylistsPage, 640, 480)
	settled(tt)
	if err := tt.Click(T("New Playlist")); err != nil {
		t.Fatal(err)
	}
	if a.naming.open == nil || !a.naming.open.Peek() || a.naming.add != nil {
		t.Fatal("没有打开新建空歌单的命名框")
	}
}

// The sidebar's plus asks for a name, and Enter makes the playlist so
// named.
func TestCreatePlaylist(t *testing.T) {
	names := make(chan string, 1)
	a := editTestApp()
	fake(a).create = func(name string) (*music.Playlist, error) {
		names <- name
		return &music.Playlist{ID: "12", Name: name}, nil
	}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("New Playlist"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	tt.Type("  周末  ")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := wait(t, names, "the playlist"); got != "周末" {
		t.Errorf("made a playlist named %q, want 周末", got)
	}
}

// A playlist made from a song's menu opens once the source made it, and the
// song is added to it.
func TestCreatePlaylistForSong(t *testing.T) {
	added := make(chan string, 1)
	a := editTestApp()
	ch := posts(a)
	without(a, "isLiked")
	fake(a).create = func(name string) (*music.Playlist, error) { return &music.Playlist{ID: "12", Name: name}, nil }
	fake(a).addTo = func(pid string, songs []string) error { added <- pid + ":" + songs[0]; return nil }
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Add to Playlist…"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	tt.Frame()
	if err := tt.Click("New Playlist…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !a.naming.open.Peek() || a.naming.add == nil || a.naming.add.ID != "2" {
		t.Fatalf("the dialog is %+v, want it open to add song 2", a.naming)
	}
	tt.Type("周末")
	tt.Key(0, ui.KeyEnter)
	// 打开选择器时会顺带查同账号歌单归属，先消费这些回包，直到新歌单已创建。
	until(t, ch, func() bool { return !a.naming.open.Peek() })
	if a.route != (route{page: pagePlaylist, src: "fake", id: "12"}) || a.naming.open.Peek() || a.editable("12") == nil {
		t.Fatalf("on %+v, dialog open %v, listed %+v", a.route, a.naming.open.Peek(), a.mine)
	}
	if got := wait(t, added, "the adding"); got != "12:2" {
		t.Errorf("added %s", got)
	}
}

// Renaming a playlist from the sidebar's menu shows its new name at once,
// and asks the source to rename it.
func TestRenamePlaylist(t *testing.T) {
	type rename struct{ id, name string }
	calls := make(chan rename, 1)
	a := editTestApp()
	fake(a).rename = func(id, name string) error { calls <- rename{id, name}; return nil }
	a.route = route{page: pageHome, src: "fake"}
	a.homeLoading = true
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.RightClick("睡前"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Rename…"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("助眠")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := wait(t, calls, "the renaming"); got != (rename{"11", "助眠"}) {
		t.Errorf("renamed %+v, want playlist 11 to 助眠", got)
	}
	if a.mine[1].Name != "助眠" {
		t.Errorf("the sidebar names it %q", a.mine[1].Name)
	}
	if _, ok := tt.Find("助眠"); !ok {
		t.Error("the new name does not show")
	}
}

// Deleting the playlist shown, once confirmed, takes it from the sidebar
// and goes back to the page before, with no way forward to it.
func TestDeletePlaylist(t *testing.T) {
	ids := make(chan string, 1)
	a := editTestApp()
	fake(a).remove = func(id string) error { ids <- id; return nil }
	a.homeLoading = true
	a.route = route{page: pageHome, src: "fake"}
	a.open(route{page: pagePlaylist, id: "10"})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Delete Playlist…"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	select {
	case <-ids:
		t.Fatal("deleted before it was confirmed")
	default:
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := wait(t, ids, "the deleting"); got != "10" {
		t.Errorf("deleted playlist %s, want 10", got)
	}
	if a.editable("10") != nil {
		t.Error("the sidebar still lists it")
	}
	if a.route.page != pageHome || len(a.history) != 0 || len(a.forward) != 0 {
		t.Errorf("on %+v, history %v, forward %v; want Home with nowhere to go", a.route, a.history, a.forward)
	}
}

// Cancelling the confirmation deletes nothing.
func TestCancelDeletingPlaylist(t *testing.T) {
	a := editTestApp()
	fake(a).remove = func(string) error { t.Error("deleted the playlist"); return nil }
	a.route = route{page: pageHome, src: "fake"}
	a.homeLoading = true
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.RightClick("睡前"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Delete Playlist…"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.editable("11") == nil {
		t.Error("the playlist left the sidebar")
	}
}

// Move Up and Move Down in a song's menu move it at once and ask the source
// to, and aren't offered at the end they can't go past.
func TestMoveSongInPlaylist(t *testing.T) {
	type move struct {
		id       string
		from, to int
	}
	calls := make(chan move, 2)
	a := editTestApp()
	fake(a).move = func(id string, from, to int) error { calls <- move{id, from, to}; return nil }
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	first := func() string { return a.playlists["10"].Tracks[0].ID }

	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Move Down"); err == nil {
		t.Error("offered to move the last song down")
	}
	if err := chooseMenuItem(tt, "Move Up"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	if first() != "2" {
		t.Fatalf("moved up, the first is %s", first())
	}
	if got := wait(t, calls, "the move up"); got != (move{"10", 1, 0}) {
		t.Errorf("asked the source for %+v", got)
	}
	tt.Frame()

	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Move Up"); err == nil {
		t.Error("offered to move the first song up")
	}
	if err := chooseMenuItem(tt, "Move Down"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	if first() != "1" {
		t.Fatalf("moved down, the first is %s", first())
	}
	if got := wait(t, calls, "the move down"); got != (move{"10", 0, 1}) {
		t.Errorf("asked the source for %+v", got)
	}
}

// A move the source refuses goes back, and says so.
func TestMoveSongGoesBack(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	without(a, "isLiked")
	fake(a).move = func(string, int, int) error { return errors.New("offline") }
	tt := ui.NewTester(a.view, 1200, 800)
	toastSaid(tt) // forget anything announced before the move
	tt.Frame()
	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Move Up"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	if a.playlists["10"].Tracks[0].ID != "2" {
		t.Fatal("not moved at once")
	}
	runPost(t, ch)
	said := toastSaid(tt)
	if a.playlists["10"].Tracks[0].ID != "1" || len(said) == 0 {
		t.Errorf("the first is %s, toast %q", a.playlists["10"].Tracks[0].ID, said)
	}
}

// What the source refuses of a change to the listener's playlists goes back:
// a new name, a playlist deleted and a song taken out.
func TestPlaylistEditsGoBack(t *testing.T) {
	offline := errors.New("offline")

	a := editTestApp()
	ch := posts(a)
	fake(a).rename = func(string, string) error { return offline }
	a.startRename(a.editable("11"))
	a.naming.name = "助眠"
	a.submitName()
	if a.mine[1].Name != "助眠" {
		t.Fatal("not renamed at once")
	}
	runPost(t, ch)
	if a.mine[1].Name != "睡前" {
		t.Errorf("a new name the source refused stayed: %q", a.mine[1].Name)
	}

	a = editTestApp()
	ch = posts(a)
	fake(a).remove = func(string) error { return offline }
	a.confirmDelete(a.editable("11"))
	a.deleteChosen()
	if a.editable("11") != nil {
		t.Fatal("not deleted at once")
	}
	runPost(t, ch)
	if a.editable("11") == nil {
		t.Error("a playlist the source refused to delete stayed gone")
	}

	a = editTestApp()
	ch = posts(a)
	fake(a).removeFrom = func(string, []string) error { return offline }
	a.playlists["10"].TrackCount = 5
	a.removeFrom(a.library, "10", &a.playlists["10"].Tracks[1])
	if len(a.playlists["10"].Tracks) != 1 || a.playlists["10"].TrackCount != 4 {
		t.Fatal("not taken out at once")
	}
	runPost(t, ch)
	if len(a.playlists["10"].Tracks) != 2 || a.playlists["10"].TrackCount != 5 {
		t.Error("a song the source refused to take out stayed gone")
	}
}

// With MM_FRAMES set, saves the listener's playlist with its sidebar, and
// the dialogs that name and delete playlists, to look at.
func TestPlaylistEditFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	a := editTestApp()
	tt := ui.NewTester(a.view, 1200, 800)
	save := func(name string) {
		tt.Advance(400 * time.Millisecond)
		tt.Frame()
		saveFrame(t, dir, name+".png", tt.Image())
	}
	for _, dark := range []bool{false, true} {
		suffix := "-light"
		if dark {
			suffix = "-dark"
		}
		tt.SetDark(dark)
		save("playlist" + suffix)
		a.newPlaylist(nil)
		save("create" + suffix)
		a.naming.open.Set(false)
		a.startRename(a.editable("11"))
		save("rename" + suffix)
		a.naming.open.Set(false)
		a.confirmDelete(a.editable("11"))
		save("delete" + suffix)
		a.deleting.open.Set(false)
	}
}

// A playlist of the listener's that the source keeps itself, such as the
// songs they liked, is listed as theirs, but offers no editing, no saving,
// and isn't a playlist to add songs to.
func TestFixedPlaylist(t *testing.T) {
	a := editTestApp()
	a.mine = append([]music.Playlist{{ID: "5", Name: "我喜欢的音乐", Mine: true, Fixed: true}}, a.mine...)
	a.playlists["5"] = &music.Playlist{ID: "5", Name: "我喜欢的音乐", Tracks: []music.Track{
		song("3", "晴天", "周杰伦"),
	}}
	if a.editable("5") != nil {
		t.Error("the fixed playlist is editable")
	}
	if a.savable(a.playlists["5"]) {
		t.Error("offered to save the listener's own playlist")
	}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Add to Playlist…"); err != nil {
		t.Fatalf("%v; the menu shows %q", err, menuItems(tt))
	}
	tt.Frame()
	for _, pl := range playlistPickChoices(a.playlistPick.lib, "") {
		if pl.ID == "5" {
			t.Error("offered to add the song to the fixed playlist")
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if err := tt.RightClick("我喜欢的音乐"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Delete Playlist…"); err == nil {
		t.Error("the sidebar offered to delete the fixed playlist")
	}
	// 固定歌单允许加入待播，检查完禁止的编辑项后要关掉仍打开的菜单。
	closeMenu(tt)
	tt.Frame()
	// 直接改 route 不会通知已挂载的页面，和用户一样从侧栏打开固定歌单。
	if err := tt.Click("我喜欢的音乐"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.RightClick("晴天"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Remove from Playlist"); err == nil {
		t.Error("offered to take a song out of the fixed playlist")
	}
}

// 歌单搜索接受全拼和首字母，中文歌单不用切换输入法也能找到。
func TestPlaylistPickSearchesPinyin(t *testing.T) {
	a := editTestApp()
	a.mine = append(a.mine, music.Playlist{ID: "12", Name: "红尘客栈", Mine: true})
	for _, c := range []struct{ query, want string }{
		{"shuiqian", "睡前"},
		{"sq", "睡前"},
		{"hongchen", "红尘客栈"},
		{"hc", "红尘客栈"},
	} {
		choices := playlistPickChoices(a.library, c.query)
		if len(choices) != 1 || choices[0].Name != c.want {
			t.Fatalf("%q chose %v, want only %q", c.query, choices, c.want)
		}
	}
	// 面板的搜索框把输入交给同一个过滤，用拼音也能过滤出目标歌单。
	a.openPlaylistPick(a.library, "10", a.playlists["10"].Tracks[1])
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click("Search Playlists"); err != nil {
		t.Fatal(err)
	}
	// 缩放不能重挂输入框，后一个字仍应参与同一次筛选。
	tt.Type("h")
	tt.Resize(880, 620)
	tt.Type("c")
	tt.Frame()
	if a.playlistPick.query != "hc" {
		t.Fatalf("typed %q", a.playlistPick.query)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "睡前"); ok {
		t.Fatal("the dialog still offers a filtered-out playlist")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "红尘客栈"); !ok {
		t.Fatal("the matched playlist disappeared after resizing")
	}
	// 首次 Esc 只清空筛选，空输入时再按交给弹窗。
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if !a.playlistPick.open.Peek() || a.playlistPick.query != "" {
		t.Fatal("Escape closed the playlist picker before clearing its filter")
	}
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if a.playlistPick.open.Peek() {
		t.Fatal("an empty filter swallowed the dialog's Escape")
	}
}

// 把曲目行拖到侧栏自己的歌单上松手，就把那首歌加入那个歌单。
func TestDragSongToPlaylist(t *testing.T) {
	type add struct{ pid, song string }
	calls := make(chan add, 1)
	a := editTestApp()
	fake(a).addTo = func(pid string, songs []string) error {
		calls <- add{pid, songs[0]}
		return nil
	}
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	from, ok := tt.Find("宝船")
	if !ok {
		t.Fatal("the playlist page shows no row for 宝船")
	}
	to, ok := tt.Find("睡前")
	if !ok {
		t.Fatal("the sidebar shows no playlist 睡前")
	}
	// 行的中间是歌手名的富文本，按下会去选字；从歌名处按起，把行拖过去。
	grab := ui.Point{X: from.X + 130, Y: from.Center().Y}
	tt.Drag(grab, to.Center())
	if got := wait(t, calls, "the adding"); got != (add{"11", "2"}) {
		t.Errorf("added %+v, want song 2 to playlist 11", got)
	}
}

// 拖到没有歌单的地方松手，什么都不加入。
func TestDragSongToNoPlaylist(t *testing.T) {
	calls := make(chan string, 1)
	a := editTestApp()
	fake(a).addTo = func(pid string, songs []string) error {
		calls <- pid
		return nil
	}
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	from, ok := tt.Find("宝船")
	if !ok {
		t.Fatal("the playlist page shows no row for 宝船")
	}
	// 歌曲行下面的空白，不在任何歌单上。
	tt.Drag(ui.Point{X: from.X + 130, Y: from.Center().Y}, ui.Point{X: 600, Y: 640})
	select {
	case pid := <-calls:
		t.Fatalf("the song went to playlist %q", pid)
	case <-time.After(50 * time.Millisecond):
	}
}

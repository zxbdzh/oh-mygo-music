package app

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/ai"
	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

func queuedPlayer(t *testing.T, playing bool) *app {
	t.Helper()
	a := newTestApp()
	a.settings.AISmartCollection = true
	a.settings.AIEnabled = true
	a.account = &music.Account{ID: "one"}
	tracks := framesTracks(a)
	a.pl.Cue(tracks)
	a.nowPlaying.Set(playing)
	a.mine = []music.Playlist{{ID: "a", Name: "下班路上", Mine: true}, {ID: "b", Name: "独立流行", Mine: true}, {ID: "c", Name: "深夜循环", Mine: true}}
	result := suggestionResult{pick: ai.Suggestion{PlaylistID: "a", Reason: "鼓点轻快，适合下班路上听。", Alternatives: []ai.Suggestion{{PlaylistID: "b", Reason: "电吉他和声"}, {PlaylistID: "c", Reason: "木吉他与人声"}}}, name: "下班路上"}
	for _, pl := range a.mine {
		result.candidates = append(result.candidates, ai.Candidate{ID: pl.ID, Name: pl.Name})
	}
	for i, name := range []string{"看得见的风", "纸船", "夏日来信"} {
		tr := tracks[i]
		tr.Name = name
		r := a.collectionRow(a.library, tr, music.Playlist{})
		o := a.collectionOffer(a.library, suggestionRequest{track: tr, pool: a.candidatePool(a.library, tr), account: a.listener()}, result)
		r.bar = &aiBarState{row: r, offer: o, track: tr, lib: a.library, pick: result.pick, name: result.name, stage: aiBarDone}
	}
	a.advanceCollection()
	return a
}

// 浏览页和播放页的角标都能找回稍后处理的推荐，不会切歌或误点喜欢。
func TestCollectionQueueNavigate(t *testing.T) {
	for _, playing := range []bool{true, false} {
		a := queuedPlayer(t, playing)
		initial := a.pl.Current().ID
		tt := ui.NewTester(a.view, 880, 580)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		settled(tt)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatal(playing, label, err)
			}
			settled(tt)
		}
		click(T("Next suggestion"))
		if a.aiBar.track.Name != "纸船" {
			t.Fatal("next")
		}
		click(T("Previous suggestion"))
		click(T("Later"))
		if a.aiBar.track.Name != "纸船" || !a.collections.rows[0].later {
			t.Fatal("later")
		}
		click(T("Collection queue"))
		click(Tf("Review %s", "看得见的风"))
		if a.aiBar.track.Name != "看得见的风" || a.collections.rows[0].later || a.pl.Current().ID != initial {
			t.Fatal("review lost the original track")
		}
	}
}

// 选择最后一个目标后，鼠标仍停在卡上时不把下一首的按钮换到指针底下。
func TestCollectionQueueHold(t *testing.T) {
	a := queuedPlayer(t, true)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if err := tt.Hover(T("Next suggestion")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	r := a.aiBar.row
	for _, id := range []string{"a", "b", "c"} {
		r.bar.offer.added[id] = true
	}
	a.finishCollection(r, false)
	settled(tt)
	if !a.collections.hold || a.aiBar.row != r {
		t.Fatal("switched while hovering")
	}
	tt.MoveTo(ui.Point{X: 4, Y: 4})
	settled(tt)
	if a.aiBar.row != a.collections.rows[1] {
		t.Fatal("did not advance")
	}
}

// 同时检查窄窗堆叠卡、已添加和正在排队的歌单以及失败重试入口。
func TestCollectionQueueFrames(t *testing.T) {
	dir := framesDir(t)
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(prev)
	for _, playing := range []bool{true, false} {
		a := queuedPlayer(t, playing)
		r := a.collections.rows[0]
		r.bar.offer.added["a"] = true
		for i, state := range []collectionStatus{collectDone, collectWriting, collectWaiting} {
			pl := a.mine[i]
			r.jobs = append(r.jobs, &collectionWrite{row: r, pid: pl.ID, name: pl.Name, state: state})
		}
		other := a.collections.rows[2]
		other.jobs = []*collectionWrite{{row: other, pid: "b", name: a.mine[1].Name, state: collectFailed}}
		w := float32(880)
		prefix := "player"
		if !playing {
			w = 760
			prefix = "library"
		}
		tt := ui.NewTester(a.view, w, 580)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.SetDark(playing)
		settled(tt)
		saveFrame(t, dir, prefix+"-stack.png", tt.Image())
		if err := tt.Click(T("Open collection queue")); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		saveFrame(t, dir, prefix+"-drawer.png", tt.Image())
		if err := tt.Click(T("In progress") + " 1"); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		saveFrame(t, dir, prefix+"-progress.png", tt.Image())
		a.closeCollections()
		o := r.bar.offer
		for _, j := range r.jobs {
			j.state = collectDone
			o.added[j.pid] = true
			o.written = append(o.written, j)
		}
		a.finishCollection(r, false)
		a.collectionReceipt(o, "下班路上")
		settled(tt)
		saveFrame(t, dir, prefix+"-receipt.png", tt.Image())
		if err := tt.Click(T("Show details")); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		if a.collections.tab != 2 || !(a.collections.open.Peek() || a.npDrawer.Peek() == paneCollections) {
			t.Fatal("receipt did not open completed collections")
		}
	}
}

// 连续收藏两张歌单时，第一次写入的超时结果查清前，第二张留在等待区。
func TestCollectionQueueSaveLists(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	p := music.Playlist{ID: "30", Name: "Jazz"}
	second := music.Playlist{ID: "40", Name: "Road"}
	calls := make(chan string, 4)
	fake(a).save = func(id string, save bool) error {
		calls <- id
		if id == p.ID {
			return errors.New("timeout")
		}
		return nil
	}
	fake(a).playlists = func() ([]music.Playlist, error) { return []music.Playlist{p}, nil }
	a.toggleSaved(p)
	a.toggleSaved(second)
	j := a.collectionJob(a.library, "", p.ID)
	until(t, ch, func() bool { return j.paused })
	if len(calls) != 1 || a.collectionCount() != 2 || a.isSaved(&p) {
		t.Fatal("failed save should roll back while queued")
	}
	a.retryCollection(j)
	until(t, ch, func() bool { return len(a.collections.writes) == 0 })
	if len(calls) != 2 || <-calls != "30" || <-calls != "40" || !a.isSaved(&p) || !a.isSaved(&second) {
		t.Fatal("unexpected duplicate or missing playlist")
	}
}

// 批量添加与单曲入口不能同时写入；排队期间批量已写入的曲目不再重发。
func TestCollectionQueueBatch(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	without(a, "playlists")
	songs := a.playlists["10"].Tracks
	calls := make(chan string, 5)
	fake(a).addTo = func(pid string, ids []string) error { calls <- ids[0]; return nil }
	a.batchPlaylistTracks(a.library, "11", songs, false)
	a.addTo(a.library, "11", &songs[1])
	j := a.collectionJob(a.library, songs[1].ID, "11")
	if j == nil || j.state != collectWaiting {
		t.Fatal("single write overlapped a batch")
	}
	until(t, ch, func() bool { return !a.playlistBatchBusy && len(a.collections.writes) == 0 })
	if len(calls) != 2 || <-calls != "1" || <-calls != "2" {
		t.Fatal("duplicate write after batch")
	}
}

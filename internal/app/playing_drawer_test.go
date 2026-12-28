package app

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 切歌后迟到的相似结果不能覆盖新歌，点击相似歌曲只插播一个独立队列项。
func TestPlayingDrawerLateAndInsert(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	other := newFakeSource("other")
	lib := addFake(a, other)
	delete(a.library.caps, "similar")
	release := make(chan struct{})
	other.similar = func(id string) ([]music.Track, error) {
		if id == "1" {
			<-release
			return []music.Track{song("9", "Stale")}, nil
		}
		return []music.Track{song("3", "Duplicate")}, nil
	}
	tracks := []music.Track{song("1", "First"), song("2", "Second"), song("3", "Duplicate"), song("4", "Unsupported")}
	for i := range tracks[:3] {
		tracks[i].Source = lib.id
	}
	tracks[3].Source = a.library.id
	a.pl.Cue(tracks)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetTitleBar(ui.TitleBar{Height: buttonsHeight, Right: 138})
	settled(tt)
	if err := clickNPMore(tt, "Similar Songs"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	a.pl.Next()
	settled(tt)
	until(t, ch, func() bool { return lib.similar["2"] != nil && lib.similar["2"].loaded })
	close(release)
	until(t, ch, func() bool { return lib.similar["1"] != nil && lib.similar["1"].loaded })
	settled(tt)
	original := a.pl.QueueEntryID(2)
	if err := tt.Click("Duplicate"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	q := a.pl.Queue()
	if len(q) != 5 || q[2].Source != lib.id || q[2].ID != "3" || a.pl.Current().ID != "2" || a.npPane.Peek() != paneLyrics {
		t.Fatalf("insert changed playback or source: %+v", q)
	}
	if !a.pl.Inserted(a.pl.QueueEntryID(2)) || a.pl.Inserted(original) || a.pl.QueueEntryID(3) != original {
		t.Fatal("insertion flag leaked to a duplicate")
	}
	a.pl.JumpQueued(a.pl.QueueEntryID(4))
	settled(tt)
	if a.npDrawer.Peek() != paneQueue || clickNPMore(tt, "Similar Songs") == nil {
		t.Fatal("unsupported source kept the similar pane")
	}
}

// 失败后等待手动重试，空结果留在原面板，Esc 只关右栏。
func TestPlayingDrawerRetry(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	calls := 0
	fake(a).similar = func(string) ([]music.Track, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("offline")
		}
		return nil, nil
	}
	a.pl.Cue([]music.Track{song("1", "Seed")})
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	if err := clickNPMore(tt, "Up Next"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if err := tt.Click("Similar Songs"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return a.similar["1"] != nil && !a.similar["1"].loading })
	settled(tt)
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return a.similar["1"].loaded })
	settled(tt)
	if calls != 2 || a.npDrawer.Peek() != paneSimilar || !tt.HasText("No similar songs") {
		t.Fatal("retry did not settle on the empty result")
	}
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if a.npDrawer.Peek() != 0 || !a.nowPlaying.Peek() {
		t.Fatal("Esc should close only the drawer")
	}
}

// 相似歌曲在歌曲右键菜单和窄右栏共用图标；同时打开音乐助手入口，核对两者不会混淆。
func TestSimilarIconFrames(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.Language())
	i18n.SetLanguage(i18n.Chinese)
	a := newTestApp()
	a.extendedAI = true
	a.settings.RailWidth = 320
	tracks := framesTracks(a)
	a.pl.Cue(tracks)
	a.similar[tracks[0].ID] = &similarData{seed: tracks[0], tracks: tracks[1:], loaded: true}
	tt := ui.NewTesterWith(a.view, 1080, 700, ui.TesterOptions{Dark: true})
	settled(tt)
	if err := tt.RightClick(T("Next")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveFrame(t, dir, "song-icons.png", tt.Image())
	tt.Key(0, ui.KeyEscape)
	a.nowPlaying.Set(true)
	settled(tt)
	if err := clickNPMore(tt, T("Similar Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveFrame(t, dir, "similar-icons.png", tt.Image())
}

// 对照英文最小窗口和中文宽窗的标题栏、分组及相似歌曲操作。
func TestPlayingDrawerFrames(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.English)
	for _, wide := range []bool{false, true} {
		name, width, height := "compact", float32(880), float32(580)
		if wide {
			i18n.SetLanguage(i18n.Chinese)
			name, width, height = "wide", 1440, 900
		}
		a := newTestApp()
		tracks := framesTracks(a)
		a.pl.Cue(tracks)
		a.pl.PlayNext(tracks[2])
		a.pl.SetLyrics(lyrics.Build("[00:00]Northern lights above the bay\n[00:04]Soft as snow on the water\n[00:08]Take the long way north", ""))
		a.playSource = &playSource{title: "The Polar Lights — Northbound Sessions"}
		a.nowPlaying.Set(true)
		a.settings.MVBackground = true
		a.similar[tracks[0].ID] = &similarData{seed: tracks[0], tracks: tracks[1:], loaded: true}
		tt := ui.NewTester(a.view, width, height)
		tt.SetTitleBar(ui.TitleBar{Height: buttonsHeight, Right: 138})
		settled(tt)
		if err := tt.Click(T("More")); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		saveFrame(t, dir, name+"-more.png", tt.Image())
		for _, label := range []string{"Up Next", "Similar Songs", "Stage"} {
			if err := clickNPMore(tt, T(label)); err != nil {
				t.Fatal(err)
			}
			settled(tt)
			if label == "Up Next" {
				if r, ok := tt.Find(tracks[1].Name); ok {
					tt.MoveTo(r.Center())
					settled(tt)
				}
			}
			saveFrame(t, dir, name+"-"+label+".png", tt.Image())
		}
	}
}

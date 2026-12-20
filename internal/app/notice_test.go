package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 复制成功后按钮在原地只留对勾，过一会儿恢复文字，不弹提示条。
func TestCopyButtonShowsCheckThenLabel(t *testing.T) {
	a := newTestApp()
	a.route = route{page: pageSettings}
	a.settingsPage = "playstats"
	real := copyText
	copyText = func(string) error { return nil }
	defer func() { copyText = real }()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	wide := find(t, tt, "Copy AI Prompt")
	if err := tt.Click("Copy AI Prompt"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if now := find(t, tt, "Copy AI Prompt"); now.W > wide.W-40 || a.toast != "" {
		t.Fatalf("the button still shows its label (%v wide, was %v) or a toast came up: %q", now.W, wide.W, a.toast)
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	if now := find(t, tt, "Copy AI Prompt"); !near(now.W, wide.W) || a.toast != "" {
		t.Fatalf("the label did not come back: %v wide, was %v, toast %q", now.W, wide.W, a.toast)
	}
}

// 舞台和 MV 不显示底栏，播放类提示退回顶部提示条。
func TestPlayNoticeFallsBackToToastWithoutBar(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("7", "宝船")})
	a.account = &music.Account{ID: "1"}
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	a.likeCurrent()
	tt.Frame()
	if a.barHint != nil || !tt.HasText(T("Added to Liked Songs")) {
		t.Fatalf("hint %v, texts %v", a.barHint, tt.Texts())
	}
}

// 待播增删：队列图标回应过就不再弹提示；精简动效下图标不回应，才用提示条说明。
func TestQueueNoticeOnlyWhenNothingResponded(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		t.Run(map[bool]string{false: "icon answers", true: "nothing answers"}[reduce], func(t *testing.T) {
			a := newTestApp()
			a.pl.Cue([]music.Track{song("1", "第一首"), song("2", "第二首")})
			a.playlists["42"] = &music.Playlist{ID: "42", Name: "Choices", Tracks: []music.Track{song("picked", "Picked song", "Artist")}}
			a.route = route{page: pagePlaylist, src: "fake", id: "42"}
			tt := ui.NewTesterWith(a.view, 1180, 780, ui.TesterOptions{ReduceMotion: reduce})
			settled(tt)
			icon := find(t, tt, "Queue")
			if err := tt.RightClick("Picked song"); err != nil {
				t.Fatal(err)
			}
			if err := chooseMenuItem(tt, "Play Next"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(180 * time.Millisecond)
			grown := find(t, tt, "Queue").W
			if reduce {
				if !tt.HasText(T("Playing next")) || grown > icon.W+2 {
					t.Fatalf("toast shown %v, icon %v → %v", tt.HasText(T("Playing next")), icon.W, grown)
				}
				return
			}
			if tt.HasText(T("Playing next")) || grown <= icon.W+2 {
				t.Fatalf("toast shown %v, icon %v → %v", tt.HasText(T("Playing next")), icon.W, grown)
			}
		})
	}
}

// 失败提示要立刻出现：保存没有封面的歌时，提示不能等下一次主题或设置变化。
func TestFailureToastShowsWithoutRootRerun(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "First", "Artist")})
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if tt.HasText(T("This song has no cover")) {
		t.Fatal("a toast shows before anything failed")
	}
	a.saveCover(a.pl.Current())
	tt.Frame()
	if !tt.HasText(T("This song has no cover")) {
		t.Fatal("the failure toast waits for the root view to run again")
	}
}

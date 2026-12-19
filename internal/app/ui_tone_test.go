package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 播放页的音色抽屉只在音源声明了 tone 设置时出现，选中即持久化。
func TestToneDrawerSavesVoice(t *testing.T) {
	a := newTestApp()
	posts(a)
	src := fake(a)
	src.vals["tone"] = "0"
	src.info.Settings = []music.Setting{{
		Key:   "tone",
		Type:  "select",
		Label: "音色",
		Options: []music.SettingOption{
			{Value: "0", Label: "真人发音"},
			{Value: "4", Label: "成熟大叔"},
		},
	}}
	saved := make(chan string, 4)
	src.setSetting = func(key, value string) error {
		saved <- key + "=" + value
		return nil
	}
	a.pl.Cue([]music.Track{song("2", "二")})
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	if err := clickNPMore(tt, "真人发音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("成熟大叔"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, saved, "the tone saved"); got != "tone=4" {
		t.Fatalf("saved %q", got)
	}
}

// 播放有声书时按书记音色，换书不会互相覆盖；书级「自动」写哨兵值。
func TestToneDrawerRemembersEachShow(t *testing.T) {
	a := newTestApp()
	posts(a)
	src := fake(a)
	src.vals["tone"] = "0"
	src.info.Settings = []music.Setting{{
		Key:   "tone",
		Type:  "select",
		Label: "音色",
		Options: []music.SettingOption{
			{Value: "", Label: "自动（默认）"},
			{Value: "4", Label: "成熟大叔"},
		},
	}}
	saved := make(chan string, 4)
	src.setSetting = func(key, value string) error {
		saved <- key + "=" + value
		return nil
	}
	a.pl.Cue([]music.Track{{ID: "5-1", Name: "第一期", ShowID: "5", Duration: 600000}})
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	if err := clickNPMore(tt, "音色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("成熟大叔"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, saved, "the tone saved"); got != "tone:5=4" {
		t.Fatalf("saved %q", got)
	}
}

// 音色按钮直接显示当前选中的声音，不能固定写设置名。
func TestVoiceButtonShowsCurrentTone(t *testing.T) {
	a := newTestApp()
	src := fake(a)
	src.vals["tone"] = "4"
	src.info.Settings = []music.Setting{{
		Key:   "tone",
		Type:  "select",
		Label: "音色",
		Options: []music.SettingOption{
			{Value: "0", Label: "真人发音"},
			{Value: "4", Label: "成熟大叔"},
		},
	}}
	a.pl.Cue([]music.Track{song("2", "二")})
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	if err := openNPMore(tt); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("成熟大叔") {
		t.Fatal("the button should show the current voice")
	}
}

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

func duetFixture() []lyrics.Line {
	return lyrics.FromSource(&music.Lyrics{Lines: []music.LyricLine{
		{Start: 400, End: 3300, Text: "雨の街", AgentID: "a", Romanization: "ame no machi", Translation: "雨中的街道", BackgroundVocals: []music.LyricVocal{{Start: 1800, End: 4200, Text: "遠くへ", Words: []music.LyricWord{{Start: 1800, End: 2900, Text: "遠く"}, {Start: 2900, End: 4200, Text: "へ"}}}}},
		{Start: 2400, End: 3800, Text: "小さな明かり", AgentID: "b", Romanization: "chiisana akari", Translation: "一盏小灯", Words: []music.LyricWord{{Start: 2400, End: 3100, Text: "小さな"}, {Start: 3100, End: 3800, Text: "明かり"}}},
		{Start: 4100, End: 5600, Text: "窓のそば", AgentID: "b", IsChorus: true, Translation: "窗边"},
		{Start: 6100, Text: "朝が来る", AgentID: "a"},
	}})
}

// 双声部必须有明确标记，跨句和声按自身时间收尾，不跟随换句熄灭。
func TestLyricLayersVoices(t *testing.T) {
	lines := duetFixture()
	if l, r := duetAgents(lines); l != "a" || r != "b" {
		t.Fatalf("agents %q %q", l, r)
	}
	if l, r := duetAgents(lines[2:]); l != "" || r != "" {
		t.Fatal("chorus treated as duet")
	}
	for pos, want := range map[int]int{1600: 200, 2500: 800, 3400: 800, 4200: 0} {
		if got := nextVocalBoundary(lines, time.Duration(pos)*time.Millisecond); got != time.Duration(want)*time.Millisecond {
			t.Fatalf("at %d: %s", pos, got)
		}
	}
}

// 从播放页单独改一首歌的语言、顺序与透明度，恢复全局后不影响原词。
func TestLyricLayersControls(t *testing.T) {
	a, _ := lyricMatchApp(t)
	a.pl.SetLyrics(duetFixture())
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	if err := clickNPMore(tt, T("Lyrics Display")); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, T("Languages and style")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatalf("%v: %v", err, tt.Texts())
		}
		settled(tt)
	}
	click(T("Customize this song"))
	click(T("Romanization"))
	from := tabPoint(t, tt, Tf("Reorder: %s", T("Translation")))
	to := tabPoint(t, tt, Tf("Reorder: %s", T("Romanization")))
	tt.Press(from, 0)
	tt.MoveTo(to)
	settled(tt)
	if v, _ := a.playbackLayers(a.pl.Current()); v.Order[1] != 1 {
		t.Fatal("saved before dropping")
	}
	tt.Release(to)
	settled(tt)
	r, found := tt.Find(T("Translation") + " · " + T("Opacity"))
	if !found {
		t.Fatal("missing slider")
	}
	point := r.Center()
	point.X = r.X + 10 + (r.W-20)*.875
	tt.Press(r.Center(), 0)
	tt.MoveTo(point)
	settled(tt)
	if v, _ := a.playbackLayers(a.pl.Current()); v.Alpha[2] != 70 || !tt.HasText("90%") {
		t.Fatalf("preview committed or missing: %v", tt.Texts())
	}
	tt.Release(point)
	settled(tt)
	v, ok := a.playbackLayers(a.pl.Current())
	if !ok || !v.Hidden[1] || v.Order[1] != 2 || v.Alpha[2] != 90 || tt.HasText("ame no machi") {
		t.Fatalf("layers: %+v", v)
	}
	if other, _ := a.playbackLayers(&music.Track{ID: "playing", Source: "other"}); other.Hidden[1] {
		t.Fatal("leaked to other source")
	}
	click(T("Use global settings"))
	click(T("Done"))
	if !tt.HasText("ame no machi") {
		t.Fatal("global style not restored")
	}
}

// 小窗对唱、跨句和声和三行样式设置的视觉验收。
func TestLyricLayersFrame(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.Language())
	i18n.SetLanguage(i18n.Chinese)
	a, _ := lyricMatchApp(t)
	a.pl.SetLyrics(duetFixture())
	a.pl.Hold(2600 * time.Millisecond)
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(true)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	saveFrame(t, dir, "duet.png", tt.Image())
	a.lyricLayersOpen.Set(true)
	settled(tt)
	saveFrame(t, dir, "layers.png", tt.Image())
}

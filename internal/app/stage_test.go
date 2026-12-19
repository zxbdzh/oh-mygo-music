package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 模组样式在浅色外观下仍用深色舞台，内置样式跟随应用明暗。
func TestModStylesStayDarkInLightAppearance(t *testing.T) {
	if stageWebLight("mod:lizi-010-embers:stage", false) {
		t.Error("mod style asked for a light stage, which washes its screen-blended art out")
	}
	for _, style := range []string{"", "fume", "partita"} {
		if !stageWebLight(style, false) {
			t.Errorf("built-in style %q did not follow the light appearance", style)
		}
	}
}

// 律动调整保存在本曲配置，重载后仍保留火花和原歌词时间。
func TestStageChoicesSurviveRestart(t *testing.T) {
	a, tester, _ := playingApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settings.StageSparks = true
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tester.Frame()
	tester.MoveTo(ui.Point{X: 600, Y: 400})
	tester.Advance(time.Second)
	if err := clickNPMore(tester, "Stage Style"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Filter"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Scenes"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Fume"); err != nil {
		t.Fatal(err)
	}
	if a.stageStyleFor(a.pl.Current()) != "fume" {
		t.Fatal("trial style was not visible")
	}
	if err := tester.Click("Adjust"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Gentle"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Lively"); err != nil {
		t.Fatal(err)
	}
	if a.stageLookFor(a.pl.Current()).Intensity != "lively" {
		t.Fatal("trial intensity was not visible")
	}
	if a.songStagePalette(a.stageSong(a.pl.Current())).Locked {
		t.Fatal("trial persisted before applying")
	}
	if err := tester.Click("Apply to this song"); err != nil {
		t.Fatal(err)
	}
	entry := a.songStagePalette(a.stageSong(a.pl.Current()))
	if entry.Style != "fume" || entry.Intensity != "lively" || !entry.Locked || !a.settings.StageSparks {
		t.Fatalf("lost choices: %+v", entry)
	}
	data, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	restarted := newTestApp()
	if err := json.Unmarshal(data, &restarted.settings); err != nil {
		t.Fatal(err)
	}
	if got := restarted.settings.SongStagePalettes[a.stageSong(a.pl.Current()).key]; got.Style != "fume" || got.Intensity != "lively" || !restarted.settings.StageSparks {
		t.Fatal("settings did not survive restart")
	}
	if lines, _ := a.pl.Lyrics(); lines[1].At != 10*time.Second || lines[1].Words[0].Start != 10*time.Second {
		t.Fatal("display choices changed lyric timing")
	}
}

// 基础律动使用简体与译文的统一播放显示。
func TestStageStylesUseDisplayedLyrics(t *testing.T) {
	a, tester, _ := playingApp()
	a.settings.LyricsScript = "simplified"
	a.settings.ChineseLyrics = map[string]bool{}
	a.settings.ChineseLyrics[a.lyricKey(a.pl.Current())] = true
	a.pl.SetLyrics(lyrics.Build("[00:01]我們一起看風景\n[00:10]那是我們的旅程", "[00:01]讓我們一起看風景\n[00:10]那是我們的旅程"))
	a.pl.Hold(2 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, style := range []string{"", "partita", "cadenza", "fume"} {
		a.settings.StageStyle = style
		tester.Frame()
		if !tester.HasText("我们一起看风景") || !tester.HasText("让我们一起看风景") {
			t.Errorf("style %q did not use the shared display: %q", style, tester.Texts())
		}
	}
}

// 减少动态效果时只在当前或下一句真实歌词边界后重绘。
func TestStageBoundaryWaitTracksLyrics(t *testing.T) {
	lines := []lyrics.Line{
		{At: time.Second, End: 5 * time.Second, Words: []lyrics.Word{{Start: time.Second, End: 2 * time.Second}, {Start: 3 * time.Second, End: 4 * time.Second}}},
		{At: 10 * time.Second, End: 14 * time.Second, Words: []lyrics.Word{{Start: 10 * time.Second, End: 12 * time.Second}}},
	}
	if got := stageBoundaryWait(lines, 0, 2500*time.Millisecond); got != 520*time.Millisecond {
		t.Fatalf("wait %s, want next word at 3s", got)
	}
	if got := stageBoundaryWait(lines, 0, 5*time.Second); got != 1020*time.Millisecond {
		t.Fatalf("wait %s, want bounded idle wait", got)
	}
}

// 律动在试用期间实时变化，只有应用才保存，Escape 放弃未应用的变化。
func TestStageStylePanel(t *testing.T) {
	a, tt, _ := playingApp()
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tt.Frame()
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Advance(time.Second)
	original := a.stageStyleFor(a.pl.Current())
	if err := clickNPMore(tt, "Stage Style"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Background"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Common"); err != nil || a.stageBackgroundFor(a.pl.Current()) != "common" {
		t.Fatalf("trial background = %q, %v", a.stageBackgroundFor(a.pl.Current()), err)
	}
	if err := tt.Click("Adjust"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Beat effects"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Cached analysis only"); err != nil || a.settings.StageBeatMode != "cached" {
		t.Fatalf("beat option did not apply: %q, %v", a.settings.StageBeatMode, err)
	}
	if err := tt.Click("Styles"); err != nil {
		t.Fatal(err)
	}
	for _, choice := range []struct{ item, want string }{{"Hanabi", "hanabi"}, {"IronTime", "mod:iron-time:iron-time"}} {
		if err := tt.Click(choice.item); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.stageStyleFor(a.pl.Current()) != choice.want {
			t.Errorf("chose %s: style %q, want %q", choice.item, a.stageStyleFor(a.pl.Current()), choice.want)
		}
	}
	card, ok := tt.Find("Hanabi")
	if !ok {
		t.Fatal("style grid disappeared on selection")
	}
	tt.Scroll(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2}, 0, 4000)
	settled(tt)
	last := stageStyles[len(stageStyles)-1]
	if err := tt.Click(last.label); err != nil || a.stageStyleFor(a.pl.Current()) != stageStyleID(last.id) {
		t.Fatalf("scroll did not reach the last style: %q, %v", a.stageStyleFor(a.pl.Current()), err)
	}
	tt.Key(0, ui.KeyEscape)
	if a.stagePanelOpen.Get() || !a.nowPlaying.Get() {
		t.Fatal("Escape did not close just the style panel")
	}
	if a.stageStyleFor(a.pl.Current()) != original || a.stageBackgroundFor(a.pl.Current()) == "common" {
		t.Fatal("Escape did not discard the trial")
	}
}

// 分组标题可折叠：收起后这一组的卡片不再出现，只影响这一组，重开面板仍保持。
func TestStageStyleGroupCollapse(t *testing.T) {
	a, tt, _ := playingApp()
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tt.Frame()
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Advance(time.Second)
	if err := clickNPMore(tt, "Stage Style"); err != nil {
		t.Fatal(err)
	}
	// Find 对滚出视口的卡片也返回，尺寸为 0 才代表真的不在。
	visible := func(name string) bool {
		el, ok := tt.Find(name)
		return ok && el.W > 0
	}
	if !visible("IronTime") {
		t.Fatal("missing IronTime card")
	}
	if err := tt.Click("Beat-driven"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if visible("IronTime") {
		t.Fatal("collapsed group still shows its cards")
	}
	if !visible("Fume") {
		t.Fatal("collapsing one group hid another")
	}
	// 关掉面板再打开，折叠状态应该还在。
	tt.Key(0, ui.KeyEscape)
	if err := clickNPMore(tt, "Stage Style"); err != nil {
		t.Fatal(err)
	}
	if visible("IronTime") {
		t.Fatal("reopening the panel expanded the group")
	}
	if err := tt.Click("Beat-driven"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !visible("IronTime") {
		t.Fatal("expanding did not bring the cards back")
	}
}

// 模组样式的 ID 带冒号，动态预览按换成短横线的文件名读取并播放。
func TestModStagePreviewPlays(t *testing.T) {
	a, tt, _ := playingApp()
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tt.Frame()
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Advance(time.Second)
	if err := clickNPMore(tt, "Stage Style"); err != nil {
		t.Fatal(err)
	}
	card, ok := tt.Find("IronTime")
	if !ok || card.W == 0 {
		t.Fatal("missing IronTime card")
	}
	tt.MoveTo(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	tt.Advance(stagePreviewDelay + time.Second/2)
	if a.stagePreview.candidate != "mod:iron-time:iron-time" || a.stagePreview.strip == nil {
		t.Fatalf("mod preview did not play: %+v", a.stagePreview)
	}
}

// 悬停只播放一张卡，移出即停，减少动效时始终显示静图。
func TestStagePreviewHoverAndReduceMotion(t *testing.T) {
	a, tt, _ := playingApp()
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tt.Frame()
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Advance(time.Second)
	if err := clickNPMore(tt, "Stage Style"); err != nil {
		t.Fatal(err)
	}
	// 按组过滤后，Fume 和 Monet 的动态预览可以直接访问。
	if err := tt.Click("Filter"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Scenes"); err != nil {
		t.Fatal(err)
	}
	card, ok := tt.Find("Fume")
	if !ok || card.W == 0 {
		t.Fatal("missing Fume preview")
	}
	x, y := card.X+card.W/2, card.Y+card.H/2
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.Frame()
	if a.stagePreview.strip != nil {
		t.Fatal("hover started the preview before the dwell time")
	}
	tt.Advance(stagePreviewDelay + time.Second/2)
	if a.stagePreview.candidate != "fume" || a.stagePreview.strip == nil || a.stagePreview.src.Y <= 0 {
		t.Fatalf("hover did not play the candidate: %+v", a.stagePreview)
	}
	for i := 0; i < len(stageStyles)+4 && !tt.Focused("Monet"); i++ {
		tt.Key(0, ui.KeyTab)
	}
	tt.Advance(stagePreviewDelay + time.Second/2)
	if !tt.Focused("Monet") || a.stagePreview.candidate != "monet" || a.stagePreview.strip == nil || a.stageStyleFor(a.pl.Current()) == "monet" {
		t.Fatalf("keyboard focus did not preview the card independently of selection: %q", a.stagePreview.candidate)
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Frame()
	if a.stagePreview.strip != nil {
		t.Fatal("preview continued after leaving the card")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.Advance(time.Second)
	if a.stagePreview.candidate != "" || a.stagePreview.strip != nil {
		t.Fatal("reduced motion started a hover preview")
	}
}

// 快捷调整曾在试用时直接改写全局参数，应用后重开应只在本曲生效并保留其他调节项。
func TestStageQuickTuningSurvivesReopen(t *testing.T) {
	a, tt, _ := playingApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settings.StageTunings = map[string]json.RawMessage{"fume": json.RawMessage(`{"cameraSpeed":1.2}`)}
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	a.stageWeb.ready = true
	tt.Frame()
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Advance(time.Second)
	song := a.stageSong(a.pl.Current())
	for _, sample := range []struct {
		card, group, initial, changed, id string
	}{
		{"Fume", "Scenes", "Camera: Smooth", "Camera: Stepped", "fume"},
		{"Steps", "Typography", "Guide lines: On", "Guide lines: Off", "partita"},
	} {
		for _, label := range []string{"Stage Style", "Filter", sample.group, sample.card, "Adjust", sample.initial} {
			if err := clickNPMore(tt, label); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := os.Stat(a.settings.path); sample.id == "fume" && !os.IsNotExist(err) {
			t.Fatalf("trial wrote preferences before applying: %v", err)
		}
		if a.settings.SongStagePalettes[song.key].Tunings[sample.id] != nil {
			t.Fatal("trial edited the saved parameters in place")
		}
		if err := tt.Click("Apply to this song"); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(a.settings.path)
		if err != nil {
			t.Fatal(err)
		}
		a.settings.SongStagePalettes = nil
		if err := json.Unmarshal(data, &a.settings); err != nil || a.settings.SongStagePalettes[song.key].Tunings[sample.id] == nil {
			t.Fatalf("lost %s tuning on reload: %v", sample.id, err)
		}
		if err := clickNPMore(tt, "Stage Style"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("Adjust"); err != nil {
			t.Fatal(err)
		}
		if _, ok := tt.Find(sample.changed); !ok {
			t.Fatalf("reopened %s did not reflect the saved setting", sample.card)
		}
		tt.Key(0, ui.KeyEscape)
	}
	var fume struct {
		CameraSpeed        float64
		CameraTrackingMode string
	}
	var partita struct{ ShowGuideLines *bool }
	tunings := a.settings.SongStagePalettes[song.key].Tunings
	if json.Unmarshal(tunings["fume"], &fume) != nil || fume.CameraSpeed != 1.2 || fume.CameraTrackingMode != "stepped" ||
		json.Unmarshal(tunings["partita"], &partita) != nil || partita.ShowGuideLines == nil || *partita.ShowGuideLines {
		t.Fatalf("saved values differed from the renderer settings: %s", tunings)
	}
	var other struct {
		CameraSpeed        float64
		CameraTrackingMode string
	}
	if json.Unmarshal(a.settings.StageTunings["fume"], &other) != nil || other.CameraSpeed != 1.2 || other.CameraTrackingMode != "" || a.settings.StageTunings["partita"] != nil {
		t.Fatalf("trial changed global parameters: %s", a.settings.StageTunings)
	}
}

// 浮名在倒拖时恢复同一个字素边界；组合音标与家庭 emoji 不能被拆成几笔。
func TestFumeSeekRestoresPrintedGrapheme(t *testing.T) {
	lines := []lyrics.Line{{At: time.Second, End: 5 * time.Second, WordsSource: true, Text: "e\u0301👩‍👧风",
		Words: []lyrics.Word{{Text: "e\u0301", Start: time.Second, End: 2 * time.Second}, {Text: "👩‍👧风", Start: 2 * time.Second, End: 5 * time.Second}}}}
	page := newFumePage(lines, 900, 480, 1, 1)
	block := page.typeFor(0, &lines[0], "")
	before, camera := block.reading(1500 * time.Millisecond)
	middle, _ := block.reading(2200 * time.Millisecond)
	block.reading(4900 * time.Millisecond)
	after, returned := block.reading(1500 * time.Millisecond)
	// 排版光标按 rune 计数，家庭表情的三个码点须同时点亮。
	if before != 2 || middle != 5 || after != before || returned != camera {
		t.Fatalf("printed offsets %d, %d, %d; camera %+v → %+v", before, middle, after, camera, returned)
	}
}

// 调整页可以反复切换全局火花效果，不改当前样式。
func TestStageSparksControl(t *testing.T) {
	a, tt, _ := playingApp()
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	a.settings.StageStyle = ""
	tt.Frame()
	tt.MoveTo(ui.Point{X: 600, Y: 400}) // the pointer in the window shows the bar the menu is in
	tt.Advance(time.Second)             // Now Playing slides into place
	if err := clickNPMore(tt, "Stage Style"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Adjust"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		if err := tt.Click("Sparks"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.settings.StageSparks != want || a.settings.StageStyle != "" {
			t.Errorf("sparks %v in %q, want %v in Flow", a.settings.StageSparks, a.settings.StageStyle, want)
		}
	}
}

// 已下架的聚光和声波配置统一回退到流光。
func TestRemovedStageStylesFallBackToFlow(t *testing.T) {
	for _, style := range []string{"spotlight", "wave"} {
		if got := stageStyleChoice(style).id; got != "" {
			t.Errorf("removed style %q fell back to %q, want Flow", style, got)
		}
	}
}

// Timed lines a source answers, each word with its time, reach the stage: the
// words being sung there, the line's translation and the line next under them.
func TestTimedLyricsReachTheStage(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	usePostedPlayer(a)
	fake(a).lyrics = func(string) (*music.Lyrics, error) {
		return &music.Lyrics{Lines: []music.LyricLine{
			{Start: 1000, End: 3000, Translation: "你好世界", Words: []music.LyricWord{{Start: 1000, End: 2000, Text: "hello "}, {Start: 2000, End: 3000, Text: "world"}}},
			{Start: 4000, End: 6000, Text: "the next line"},
		}}, nil
	}
	tr := song("7", "宝船")
	tr.Source = "fake"
	a.pl.PlayQueue([]music.Track{tr}, 0)
	until(t, ch, func() bool { _, loaded := a.pl.Lyrics(); return loaded })
	if lines, _ := a.pl.Lyrics(); len(lines) != 2 || lines[0].Text != "hello world" {
		t.Fatalf("lines %+v", lines)
	}
	original, loaded := a.pl.LyricsSource()
	if !loaded || original == nil || original.Lines[0].Words[0].Start != 1000 || original.Lines[0].Words[1].End != 3000 {
		t.Fatalf("original lyrics did not preserve word times: %+v", original)
	}

	a.pl.Hold(2500 * time.Millisecond)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	for _, want := range []string{"hello ", "world", "你好世界", "the next line"} {
		if !tt.HasText(want) {
			t.Errorf("no %q on the stage: %q", want, tt.Texts())
		}
	}
}

func words(texts ...string) []lyrics.Word {
	out := make([]lyrics.Word, len(texts))
	for i, s := range texts {
		out[i] = lyrics.Word{Text: s, Start: time.Duration(i) * time.Second, End: time.Duration(i+1) * time.Second}
	}
	return out
}

// A line breaks at its spaces and punctuation, punctuation staying with
// the word before it and a contraction whole, and a long run of
// characters in pieces.
func TestStageUnits(t *testing.T) {
	for _, c := range []struct {
		words []lyrics.Word
		want  [][2]int
	}{
		{words("从", "不 ", "主", "动 ", "示", "弱"), [][2]int{{0, 2}, {2, 4}, {4, 6}}},
		{words("Hello", ", ", "It", "’", "s ", "me"), [][2]int{{0, 2}, {2, 5}, {5, 6}}},
		{words("I ", "never ", "show"), [][2]int{{0, 1}, {1, 2}, {2, 3}}},
		{words("曾", "经", "的", "那", "些", "发", "生", "过"), [][2]int{{0, 4}, {4, 8}}},
	} {
		got := stageUnits(c.words)
		if len(got) != len(c.want) {
			t.Errorf("%v: units %v, want %v", c.words, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%v: units %v, want %v", c.words, got, c.want)
				break
			}
		}
	}
}

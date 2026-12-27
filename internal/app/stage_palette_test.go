package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/ai"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

var testStagePalette = ai.StagePalette{Background: "#152333", Primary: "#fff5da", Secondary: "#a4c3d4", Accent: "#f8ba62"}

// 摘录的标色只预览当前歌词能读到的字，切换本曲配色来源后收起旧示例。
func TestStagePaletteSampleUsesCurrentLyrics(t *testing.T) {
	a, lines := stagePreviewSong()
	word := ai.StageWordColor{Word: "潮声", Color: "#f8ba62"}
	theme := &ai.StageTheme{Light: testStagePalette, Dark: testStagePalette, WordColors: []ai.StageWordColor{word}}
	if text, got := stagePaletteSample(lines, theme); text != "风把潮声写成信" || got != word {
		t.Fatalf("lyric sample %q, %+v", text, got)
	}
	if _, got := stagePaletteSample(lines[:1], theme); got.Word != "" {
		t.Fatal("a lyric with no matching word was presented as a match")
	}
	tr := a.pl.Current()
	if err := a.storeStagePalette(a.stageSong(tr), songStagePalette{Version: 2, Theme: theme}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.MoveTo(ui.Point{X: 600, Y: 200})
	settled(tt)
	if err := clickNPMore(tt, "Stage Style"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Adjust"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Song Colors"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("潮声") {
		t.Fatal("saved colors did not show the highlighted lyric")
	}
	if err := tt.Click("Use Cover Colors"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Song Colors"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("潮声") || !a.songStagePalette(a.stageSong(tr)).Cover {
		t.Fatal("cover colors kept showing the saved theme's highlighted word")
	}
}

// 同色、极亮和极暗返回都要在最亮的合成背景上可读，存盘失败仍能在本次会话使用。
func TestStagePaletteContrastAndWriteFailure(t *testing.T) {
	long := lyrics.Build("[00:01]"+strings.Repeat("夜", 400), "")
	if got := stageExcerpt(long); got != strings.Repeat("夜", 300) {
		t.Fatal("excerpt exceeded 300 characters")
	}
	if got := stageExcerpt(lyrics.Build(strings.Repeat("[00:01]夜\n", 12), "")); strings.Count(got, "\n") != 7 {
		t.Fatal("excerpt exceeded eight lines")
	}
	for _, s := range []string{"#ffffff", "#000000", "#808080", "#05cc8d"} {
		ink := readableStageInk(ai.StagePalette{Background: s, Primary: s, Secondary: s, Accent: s})
		for _, bg := range []mygostyle.Color{ink.bg, ink.bg.Alpha(.90).Over(white), ink.bg.Alpha(.90).Over(mygostyle.RGB(0, 0, 0))} {
			for _, fg := range []mygostyle.Color{ink.primary, ink.secondary, ink.accent} {
				if (stageLuminance(fg)+.05)/(stageLuminance(bg)+.05) < 4.5 {
					t.Fatalf("unreadable %s: %+v on %+v", s, fg, bg)
				}
			}
		}
	}
	a := newTestApp()
	a.settings.path = t.TempDir()
	tr := song("1", "a")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	key := a.stageSong(a.pl.Current())
	if err := a.storeStagePalette(key, songStagePalette{Version: 1, Colors: testStagePalette}); err == nil || a.resolveStageInk(a.pl.Current(), white).bg.A == 0 {
		t.Fatal("write failure discarded usable session colors")
	}
	if stagePaletteError(context.DeadlineExceeded) != T("Color request timed out. Try again.") || stagePaletteError(&ai.HTTPError{StatusCode: 401}) != T("Check the API key in AI settings.") {
		t.Fatal("failed requests lost actionable feedback")
	}
}

// 随机开关对同一首歌给出固定结果：切走再切回来样式和背景不变；
// 手动改过的歌保持手动设置。
func TestStageRandomIsStablePerSong(t *testing.T) {
	a := newTestApp()
	tr := song("1", "a")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	a.settings.StageRandom = true
	style, bg := a.stageStyleFor(&tr), a.stageBackgroundFor(&tr)
	for i := 0; i < 10; i++ {
		if a.stageStyleFor(&tr) != style || a.stageBackgroundFor(&tr) != bg {
			t.Fatal("random choice changed between frames")
		}
	}
	if !stageStylePick(style) || !stageBackgroundPick(bg) || bg == "url" {
		t.Fatalf("random choice outside catalog: %q %q", style, bg)
	}
}

// 切换两首歌时只恢复各自的手动设置，异步生成配色也不能覆盖设置。
func TestStageSongChoicesSurviveTrackChangesAndColors(t *testing.T) {
	a := newTestApp()
	posted := posts(a)
	a.settings.StageRandom = true
	first, second := song("1", "A"), song("2", "B")
	first.Source, second.Source = "fake", "fake"
	a.pl.Cue([]music.Track{first})
	apply := func(style, bg string) {
		a.stagePanelOpen.Set(true)
		a.beginStageTrial(a.pl.Current())
		a.stageTrial.look.Style, a.stageTrial.look.Background = style, bg
		a.applyStageTrial()
	}
	apply("fume", "monet")
	a.pl.Cue([]music.Track{second})
	apply("partita", "sora")
	a.pl.Cue([]music.Track{first})
	assertChoice := func(style, bg string) {
		t.Helper()
		if gotStyle, gotBG := a.stageStyleFor(a.pl.Current()), a.stageBackgroundFor(a.pl.Current()); gotStyle != style || gotBG != bg {
			t.Fatalf("stage choices = %q %q, want %q %q", gotStyle, gotBG, style, bg)
		}
	}
	assertChoice("fume", "monet")
	if a.songStagePalette(a.stageSong(a.pl.Current())).hasColors() {
		t.Fatal("stage selection advertised saved colors before generating them")
	}
	theme, err := json.Marshal(ai.StageTheme{Light: testStagePalette, Dark: testStagePalette})
	if err != nil {
		t.Fatal(err)
	}
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != "colors" {
			t.Errorf("stage model = %q, err = %v", req.Model, err)
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": ai.Message{Content: string(theme)}}}})
	}))
	defer service.Close()
	a.settings.AIBaseURL, a.settings.AIModel = service.URL, "fixture"
	a.settings.AIPaletteModel = "colors"
	a.generateStagePalette(a.pl.Current())
	apply("fume", "latent")
	until(t, posted, func() bool { return len(a.stagePalette.jobs) == 0 })
	assertChoice("fume", "latent")
	if !a.songStagePalette(a.stageSong(a.pl.Current())).hasColors() {
		t.Fatal("could not apply generated theme")
	}
	a.pl.Cue([]music.Track{second})
	assertChoice("partita", "sora")
}

// 律动舞台的暗行墨色：透明度够对比度就原样返回，不够才往上抬。
func TestMinInkAlphaReachesTheRatio(t *testing.T) {
	bg, ink := mygostyle.Hex("#152333"), mygostyle.Hex("#fff5da")
	ratio := func(alpha float32) float64 {
		l, f := stageLuminance(bg), stageLuminance(ink.Alpha(alpha).Over(bg))
		return (max(l, f) + 0.05) / (min(l, f) + 0.05)
	}
	// 默舞台的实测底色上，这个墨色 0.36 已过 3:1、0.52 已过 4.5:1，不该再抬。
	for _, c := range []struct {
		ratio float64
		alpha float32
	}{{3, 0.37}, {4.5, 0.53}} {
		if got := minInkAlpha(bg, ink, c.ratio); got > c.alpha || ratio(got) < c.ratio {
			t.Errorf("%.1f:1 took alpha %.3f, which is %.2f:1", c.ratio, got, ratio(got))
		}
	}
	if got := minInkAlpha(bg, ink, 20); got != 1 {
		t.Errorf("a ratio nothing reaches took alpha %.3f", got)
	}
}

// 亮封面的默舞台：洗色后的底比纯色底亮，暗行按它取墨才够 3:1 / 4.5:1。
func TestStageBackdropKeepsDimRowsReadable(t *testing.T) {
	s := settings{CoverBackdrop: true, CoverBackdropStyle: defaultCoverBackdropStyle()}
	ratio := func(bg mygostyle.Color, alpha float32) float64 {
		l, f := stageLuminance(bg), stageLuminance(white.Alpha(alpha).Over(bg))
		return (max(l, f) + 0.05) / (min(l, f) + 0.05)
	}
	bright := stageBackdrop(white, &artwork{peak: 255, tint: white}, s)
	for _, want := range []struct {
		ratio float64
		fixed float32
	}{{3, 0.36}, {4.5, 0.52}} {
		if ratio(bright, want.fixed) >= want.ratio {
			t.Errorf("a white cover did not need more than alpha %.2f at %.1f:1", want.fixed, want.ratio)
		}
		if got := minInkAlpha(bright, white, want.ratio); ratio(bright, got) < want.ratio {
			t.Errorf("alpha %.3f on a white cover is %.2f:1, want %.1f:1", got, ratio(bright, got), want.ratio)
		}
	}
	// 暗封面还是纯色底：只抬到刚好够，不把暗行整体提亮。
	dark := stageBackdrop(white, &artwork{peak: 0, tint: white}, s)
	if got := minInkAlpha(dark, white, 3); got > 0.38 || ratio(dark, 0.36) >= 3 {
		t.Errorf("a dark cover took alpha %.3f", got)
	}
}

// 舞台没有封面配色时，试调面板必须和舞台一样保持深色；跟应用主题走会变成白卡片压在深色舞台上。
func TestStagePanelStaysDarkWithoutCoverColors(t *testing.T) {
	a := newTestApp()
	a.stagePalette = stagePaletteState{}
	if p := a.stagePanelPalette(); !p.dark {
		t.Fatal("no cover colors made the stage panel follow the light app theme")
	}
}

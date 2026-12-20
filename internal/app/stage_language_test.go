package app

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 悬停让玻璃胶囊亮边；按下与松开后动画结束，不再持续请求帧。
func TestStageGlassPillsShowHoverAndPressFeedbackThenSettle(t *testing.T) {
	a, tester, _ := playingApp()
	a.pl.SetLyrics(lyrics.Build("[00:01]风经过山谷\n[00:09]把远方轻轻唤醒", ""))
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	settled(tester)
	for _, label := range []string{"Stage Style", "Stage Language"} {
		if err := openNPMore(tester); err != nil {
			t.Fatal(err)
		}
		checkGlassPill(t, a, tester, label, true)
	}
	if count := framesAt(a, tester, 0); count > 1 {
		t.Fatalf("idle stage glass controls requested %d frames per second after hover/press", count)
	}
}

// 减少动效时玻璃直接跳到终态：悬停仍可见，按压后也不再持续重绘。
func TestStageGlassPillFeedbackUnderReduceMotion(t *testing.T) {
	a, tester, _ := playingApp()
	a.pl.SetLyrics(lyrics.Build("[00:01]风经过山谷", ""))
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tester)
	if err := openNPMore(tester); err != nil {
		t.Fatal(err)
	}
	checkGlassPill(t, a, tester, "Stage Style", true)
	if count := framesAt(a, tester, 0); count > 1 {
		t.Fatalf("reduced-motion stage glass requested %d frames per second at rest", count)
	}
}

// 减少透明度时不依赖悬停亮边，按压仍应有可见反馈，松开后能正常收起。
func TestStageGlassPillPressUnderReduceTransparency(t *testing.T) {
	a, tester, _ := playingApp()
	a.pl.SetLyrics(lyrics.Build("[00:01]风经过山谷", ""))
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tester.SetPreferences(ui.Preferences{ReduceTransparency: true})
	settled(tester)
	if err := openNPMore(tester); err != nil {
		t.Fatal(err)
	}
	checkGlassPill(t, a, tester, "Stage Style", false)
	if count := framesAt(a, tester, 0); count > 1 {
		t.Fatalf("opaque stage glass requested %d frames per second at rest", count)
	}
}

// 曾经只有文字变色，材质没有反馈。只比较没有文字的边缘，按下后还要能打开对应面板。
func checkGlassPill(t *testing.T, a *app, tester *ui.Tester, label string, checkHover bool) {
	t.Helper()
	tester.MoveTo(ui.Point{X: 4, Y: 4})
	settled(tester)
	rest := cloneRGBA(tester.Image())
	// 弹窗里行标签和按钮同名，取按钮本身：带菜单的是菜单按钮。
	box, ok := ui.Rect{}, false
	for _, n := range tester.AccessAll() {
		if n.Name == T(label) && n.Role != ui.RoleText {
			box, ok = n.Bounds, true
			break
		}
	}
	if !ok {
		t.Fatalf("%s glass control was not rendered", label)
	}
	// 悬停后提示和按钮同名，沿用提示出现前的按钮位置按下和松手。
	center := box.Center()
	tester.MoveTo(center)
	settled(tester)
	edge := ui.Rect{X: box.X + 2, Y: box.Y + 2, W: 6, H: box.H - 4}
	if changed := changedPixels(rest, tester.Image(), edge); checkHover && changed < 40 {
		t.Fatalf("hovering %s changed only %d pixels of glass", label, changed)
	}
	hover := cloneRGBA(tester.Image())
	tester.Press(center, 0)
	tester.Advance(200 * time.Millisecond)
	if !imagesDifferWithin(hover, tester.Image(), edge) {
		t.Fatalf("pressing %s did not change its glass edge", label)
	}
	tester.Release(center)
	switch label {
	case "Stage Style":
		if !a.stagePanelOpen.Get() {
			t.Fatal("style pill did not open the panel")
		}
		tester.Key(0, ui.KeyEscape)
	case "Stage Language":
		// 律动语言用窗口内菜单，普通歌词显示仍使用系统菜单。
		if _, ok := tester.Find(T("Original Lyrics")); !ok {
			t.Fatal("language pill did not open the lyrics menu")
		}
		tester.Key(0, ui.KeyEscape)
		tester.Key(0, ui.KeyEscape) // 再关掉 ⋯
	default:
		if len(menuItems(tester)) == 0 {
			t.Fatalf("pressing %s opened no menu", label)
		}
		closeMenu(tester)
		tester.Key(0, ui.KeyEscape) // 再关掉 ⋯
	}
	settled(tester)
	if tester.FrameRequested() {
		t.Fatalf("%s kept asking for frames after the press ended", label)
	}
	if a.npPane.Peek() == paneStage {
		// 先检查菜单关闭后的反馈，再等播控自动淡出，空闲预算不应计入退场动画。
		tester.MoveTo(ui.Point{X: 500, Y: 300})
		tester.Advance(stageControlsDelay + 250*time.Millisecond)
		if _, ok := tester.Find(T("Progress")); ok {
			t.Fatal("stage controls stayed open after the pointer left")
		}
	}
}

func cloneRGBA(source *image.RGBA) *image.RGBA {
	copy := image.NewRGBA(source.Bounds())
	copy.Pix = append(copy.Pix[:0], source.Pix...)
	return copy
}

func imagesDifferWithin(before, after *image.RGBA, box ui.Rect) bool {
	return changedPixels(before, after, box) != 0
}

// changedPixels counts the pixels that differ inside box, so a check can tell a
// real material change from a few pixels of noise.
func changedPixels(before, after *image.RGBA, box ui.Rect) int {
	if before.Bounds() != after.Bounds() {
		return -1
	}
	region := image.Rect(int(box.X), int(box.Y), int(box.X+box.W), int(box.Y+box.H)).Intersect(before.Bounds())
	changed := 0
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			if before.RGBAAt(x, y) != after.RGBAAt(x, y) {
				changed++
			}
		}
	}
	return changed
}

func TestStageLanguageUsesTranslationAndSurvivesRestart(t *testing.T) {
	makeView := func(a *app) *ui.Tester {
		a.pl.Cue([]music.Track{{ID: "stage-language", Source: "fake", Name: "Language choices"}})
		a.pl.SetLyrics(lyrics.Build("[00:01]風が通り過ぎる\n[00:09]次の景色", "[00:01]讓風慢慢經過\n[00:09]我們一起出發"))
		a.pl.Hold(2 * time.Second)
		a.nowPlaying.Set(true)
		a.npPane.Set(paneStage)
		tester := ui.NewTester(a.view, 1200, 800)
		tester.SetPreferences(ui.Preferences{ReduceMotion: true})
		tester.MoveTo(ui.Point{X: 600, Y: 400})
		settled(tester)
		return tester
	}
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settings.LyricsScript = "simplified"
	a.settings.HidePlaybackTranslation, a.settings.HideCardTranslation = true, true
	tester := makeView(a)
	source, _ := a.pl.Lyrics()
	expected := lyrics.Build("[00:01]風が通り過ぎる\n[00:09]次の景色", "[00:01]讓風慢慢經過\n[00:09]我們一起出發")
	if err := clickNPMore(tester, "Stage Language"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Translated Lyrics"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	visible := strings.Join(tester.Texts(), "")
	if !strings.Contains(visible, "让") || !strings.Contains(visible, "经") || strings.Contains(visible, "が") || !tester.HasText("我们一起出发") {
		t.Fatalf("translated mode did not replace the primary lyrics: %q", tester.Texts())
	}
	if err := tester.Click("Lyrics Display"); err == nil {
		t.Fatal("stage still opens the general lyric display settings")
	}
	if !a.settings.HidePlaybackTranslation || !a.settings.HideCardTranslation {
		t.Fatal("stage language changed another page's translation choice")
	}
	if !reflect.DeepEqual(source, expected) || a.pl.Position() != 2*time.Second || a.pl.Current().ID != "stage-language" {
		t.Fatal("changing stage language modified the source or playback")
	}
	data, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	restarted := newTestApp()
	if err := json.Unmarshal(data, &restarted.settings); err != nil {
		t.Fatal(err)
	}
	shown := makeView(restarted)
	visible = strings.Join(shown.Texts(), "")
	if !strings.Contains(visible, "让") || !strings.Contains(visible, "经") || strings.Contains(visible, "が") || !shown.HasText("我们一起出发") {
		t.Fatalf("restart lost the stage language: %q", shown.Texts())
	}
	for _, choice := range []string{"Original Lyrics", "Bilingual"} {
		if err := clickNPMore(shown, "Stage Language"); err != nil {
			t.Fatal(err)
		}
		if err := shown.Click(choice); err != nil {
			t.Fatal(err)
		}
		shown.Frame()
		visible = strings.Join(shown.Texts(), "")
		if !strings.Contains(visible, "が") || shown.HasText("让风慢慢经过") != (choice == "Bilingual") {
			t.Fatalf("language %s did not update primary and translated lyrics: %q", choice, shown.Texts())
		}
	}
	if err := shown.Click("Lyrics"); err != nil {
		t.Fatal(err)
	}
	shown.Frame()
	if err := clickNPMore(shown, "Lyrics Display"); err != nil {
		t.Fatal("normal lyrics lost their own display settings")
	}
	closeMenu(shown)
	if shown.HasText("让风慢慢经过") {
		t.Fatal("stage choice changed the normal lyrics translation preference")
	}
}

// 译文仅借用原行时间生成显示动效，缺译行回退原词，所有模式都不覆盖来源的逐字时间。
func TestStageLanguageKeepsSourceTimingAndFallsBack(t *testing.T) {
	a := newTestApp()
	track := &music.Track{ID: "timing", Source: "fake"}
	source := []lyrics.Line{
		{At: time.Second, End: 5 * time.Second, WordsSource: true, Text: "hello world", Translation: "我们一起出发",
			Words: []lyrics.Word{{Text: "hello ", Start: time.Second, End: 1200 * time.Millisecond}, {Text: "world", Start: 1200 * time.Millisecond, End: 5 * time.Second}}},
		{At: 10 * time.Second, End: 13 * time.Second, Text: "original fallback", Translation: " \t ",
			Words: []lyrics.Word{{Text: "original fallback", Start: 10 * time.Second, End: 13 * time.Second}}},
	}
	before, err := json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	a.settings.HidePlaybackTranslation = true
	a.settings.StageLanguage = "translation"
	shown := a.stageLyrics(track, source)
	if shown[0].WordsSource || shown[0].Text != "我们一起出发" || shown[0].Translation != "" || shown[0].At != time.Second || shown[0].End != 5*time.Second {
		t.Fatalf("translation changed its line interval: %+v", shown[0])
	}
	var text strings.Builder
	for _, word := range shown[0].Words {
		text.WriteString(word.Text)
		if word.Start < time.Second || word.End > 5*time.Second || word.End < word.Start {
			t.Fatalf("translated animation escaped the source line: %+v", word)
		}
	}
	if text.String() != "我们一起出发" || len(shown[0].Words) == 0 || shown[0].Words[0].Start != time.Second {
		t.Fatalf("translation inherited the original word text or timing: %+v", shown[0].Words)
	}
	if shown[1].Text != source[1].Text || shown[1].Translation != "" || !reflect.DeepEqual(shown[1].Words, source[1].Words) {
		t.Fatalf("missing translation did not fall back: %+v", shown[1])
	}
	a.settings.StageLanguage = "original"
	shown = a.stageLyrics(track, source)
	if shown[0].Text != source[0].Text || shown[0].Translation != "" || !reflect.DeepEqual(shown[0].Words, source[0].Words) {
		t.Fatalf("original mode did not restore the source words: %+v", shown[0])
	}
	a.settings.StageLanguage = ""
	shown = a.stageLyrics(track, source)
	if shown[0].Text != source[0].Text || shown[0].Translation != source[0].Translation {
		t.Fatal("bilingual mode followed the normal page's hidden translation")
	}
	after, err := json.Marshal(source)
	if err != nil || string(before) != string(after) {
		t.Fatal("language selection mutated the source lyrics")
	}
}

// 导出语言选择和各律动样式的译文帧，人工检查排版而不固定像素快照。
func TestStageLanguageFrames(t *testing.T) {
	directory := framesDir(t)
	a, tester, _ := playingApp()
	a.pl.Current().Name = "春の風 · Spring Breeze"
	a.pl.SetLyrics(lyrics.Build("[00:01]風が通り過ぎる\n[00:09]次の景色", "[00:01]让风慢慢经过\n[00:09]我们一起出发"))
	a.pl.Hold(4 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tester.SetDark(true)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	tester.MoveTo(ui.Point{X: 600, Y: 400})
	settled(tester)
	for _, language := range []string{"original", "translation", ""} {
		a.settings.StageLanguage = language
		bump(a.settingsRev) // 舞台只随信号重建，直接改设置不会换句
		tester.Frame()
		name := language
		if name == "" {
			name = "bilingual"
		}
		saveFrame(t, directory, "stage-language-"+name+".png", tester.Image())
	}
	a.settings.StageLanguage = "translation"
	for _, style := range []string{"partita", "cadenza", "fume"} {
		a.settings.StageStyle = style
		bump(a.settingsRev)
		tester.Frame()
		saveFrame(t, directory, "stage-translation-"+style+".png", tester.Image())
	}
	a.settings.StageStyle = "fume"
	compact := ui.NewTester(a.view, 900, 640)
	compact.SetDark(true)
	compact.SetPreferences(ui.Preferences{ReduceMotion: true})
	compact.MoveTo(ui.Point{X: 450, Y: 320})
	settled(compact)
	saveFrame(t, directory, "stage-language-compact.png", compact.Image())
}

// 译文模式下律动舞台自己把下一句画成暗行，底部叠层不再重复同一句；别的样式仍靠叠层预告下一句。
func TestFumeStageDoesNotRepeatTheNextLine(t *testing.T) {
	a, tester, _ := playingApp()
	a.pl.SetLyrics(lyrics.Build("[00:01]風が通り過ぎる\n[00:09]次の景色", "[00:01]让风慢慢经过\n[00:09]我们一起出发"))
	a.pl.Hold(4 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	a.settings.StageLanguage = "translation"
	tester.MoveTo(ui.Point{X: 600, Y: 400})
	settled(tester)
	for _, c := range []struct {
		style string
		shown bool
	}{{"fume", false}, {"cadenza", true}} {
		a.settings.StageStyle = c.style
		bump(a.settingsRev)
		tester.Frame()
		if shown := tester.HasText("我们一起出发"); shown != c.shown {
			t.Errorf("%s: the overlay's next line shows %v", c.style, shown)
		}
	}
}

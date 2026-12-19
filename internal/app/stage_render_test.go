package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/ai"
	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 自写的双语样例同时提供快句、长音、长间奏和仅有行时间的末句。
func stagePreviewSong() (*app, []lyrics.Line) {
	a := newTestApp()
	tr := song("preview", "潮汐来信", "北岸")
	tr.Source = "fake"
	tr.Duration = 42000
	a.pl.Cue([]music.Track{tr})
	a.syncPlayer()
	source := &music.Lyrics{Lines: []music.LyricLine{
		{Start: 2000, End: 6200, Text: "海面留下微光", Translation: "The sea holds a trace of light."},
		{Start: 7100, End: 11200, Text: "你听见了吗", Translation: "Did you hear it?"},
		{Start: 13010, End: 17790, Text: "风把潮声写成信", Translation: "The wind writes a letter in the tide.",
			Words: []music.LyricWord{{Text: "风", Start: 13010, End: 13670}, {Text: "把", Start: 13670, End: 14340}, {Text: "潮", Start: 14340, End: 14850}, {Text: "声", Start: 14850, End: 15460}, {Text: "写", Start: 15460, End: 15820}, {Text: "成", Start: 15820, End: 16890}, {Text: "信", Start: 16890, End: 17790}}},
		{Start: 17790, End: 19560, Text: "寄往北岸", Translation: "Across the bay.",
			Words: []music.LyricWord{{Text: "寄", Start: 17790, End: 17960}, {Text: "往", Start: 17960, End: 18410}, {Text: "北", Start: 18410, End: 19000}, {Text: "岸", Start: 19000, End: 19560}}},
		{Start: 30560, End: 37140, Text: "朝の光と海岸线，在远方慢慢相遇", Translation: "Daybreak meets the distant shore."},
	}}
	lines := lyrics.FromSource(source)
	a.pl.SetLyrics(lines)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	return a, lines
}

// 导出浅色桌面和紧凑深色桌面中的律动面板，供核对预览卡片、滚动区与底部设置。
func TestStagePanelFrames(t *testing.T) {
	dir := framesDir(t)
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	for _, sample := range []struct {
		label         string
		width, height int
		dark          bool
	}{{"light", 1166, 756, false}, {"compact-dark", 900, 620, true}} {
		a, _ := stagePreviewSong()
		a.settings.StageStyle = "cadenza"
		a.pl.Seek(15900 * time.Millisecond)
		a.webStageTheme(stageWebKey{light: !sample.dark}, songStagePalette{})
		a.stageWeb.open, a.stageWeb.ready, a.stageWeb.presented, a.stageWeb.ink = true, true, true, a.stagePalette.ink
		tt := ui.NewTesterWith(a.view, float32(sample.width), float32(sample.height), ui.TesterOptions{Dark: sample.dark})
		tt.MoveTo(ui.Point{X: float32(sample.width) / 2, Y: 180})
		settled(tt)
		if err := clickNPMore(tt, T("Stage Style")); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		saveFrame(t, dir, "stage-panel-"+sample.label+".png", tt.Image())
		if sample.label == "light" {
			if card, ok := tt.Find(T("Fume")); ok {
				tt.MoveTo(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
				tt.Advance(950 * time.Millisecond)
				saveFrame(t, dir, "stage-panel-preview.png", tt.Image())
			}
			theme := &ai.StageTheme{Light: testStagePalette, Dark: testStagePalette,
				WordColors: []ai.StageWordColor{{Word: "潮声", Color: "#f8ba62"}}}
			if err := a.storeStagePalette(a.stageSong(a.pl.Current()), songStagePalette{Version: 2, Theme: theme}); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click(T("Adjust")); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click(T("Song Colors")); err != nil {
				t.Fatal(err)
			}
			settled(tt)
			saveFrame(t, dir, "stage-palette-preview.png", tt.Image())
		}
	}
}

// 导出正常播放的原尺寸关键帧、句末全篇总览和紧凑双语画面，供实际目视比较。
func TestFoliaStageFrames(t *testing.T) {
	dir := framesDir(t)
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	a, _ := stagePreviewSong()
	original := songStagePalette{Version: 1, Colors: testStagePalette}
	a.storeStagePalette(a.stageSong(a.pl.Current()), original)
	a.pl.Seek(15900 * time.Millisecond)
	tt := ui.NewTesterWith(a.view, 1200, 800, ui.TesterOptions{Dark: true})
	tt.MoveTo(ui.Point{X: 580, Y: 200})
	settled(tt)
	for _, style := range []string{"cadenza", "fume", "", "partita"} {
		a.settings.StageStyle = style
		bump(a.settingsRev)
		name := style
		if name == "" {
			name = "flow"
		}
		for _, ms := range []int{12900, 13009, 13010, 13011, 13300, 13800, 14600, 15900, 17789, 17790, 17791, 17840, 17990, 18190, 18500, 26000, 32800, 33849, 33850, 34700, 36100} {
			a.pl.Seek(time.Duration(ms) * time.Millisecond)
			tt.Frame()
			saveFrame(t, dir, fmt.Sprintf("folio-%s-%05d.png", name, ms), tt.Image())
		}
		a.pl.Seek(15900 * time.Millisecond)
		tt.Frame()
		saveFrame(t, dir, "folio-"+name+"-seek-back.png", tt.Image())
	}
	a.settings.AIBaseURL, a.settings.AIModel = "http://127.0.0.1:1", "fixture"
	a.settings.StageStyle = "cadenza"
	bump(a.settingsRev)
	tt.Frame()
	// 连续采样期间播控会自动隐藏，像用户一样移动指针再打开菜单。
	tt.MoveTo(ui.Point{X: 600, Y: 200})
	settled(tt)
	if err := clickNPMore(tt, T("Stage Style")); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(T("Adjust")); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(T("Song Colors")); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(T("Use Cover Colors")); err != nil {
		t.Fatal(err)
	}
	// 配色现在先进入试用，Esc 会丢弃，必须从面板应用后再核对本曲。
	if err := tt.Click(T("Apply to this song")); err != nil {
		t.Fatal(err)
	}
	track := a.pl.Current()
	track.Album.ImageURL = "preview-cover"
	giveCover(a, track.Album.ImageURL, coverImage(s.RGB(35, 117, 133), s.RGB(206, 125, 81)))
	song := a.stageSong(track)
	entry := a.songStagePalette(song)
	if !entry.Cover {
		t.Fatal("cover choice was not applied")
	}
	tt.Frame()
	saveFrame(t, dir, "folio-cadenza-cover.png", tt.Image())
	// 同时恢复未锁定的样式，否则下面切换全局样式会一直拍到心象。
	a.storeStagePalette(song, original)
	for _, size := range [][2]int{{900, 640}, {1200, 800}, {1750, 1160}} {
		tt.Resize(float32(size[0]), float32(size[1]))
		for _, scale := range []float32{1, 1.25, 1.5} {
			tt.SetScale(scale)
			for _, style := range []string{"cadenza", "fume"} {
				a.settings.StageStyle = style
				bump(a.settingsRev)
				a.pl.Seek(15900 * time.Millisecond)
				tt.Frame()
				saveFrame(t, dir, fmt.Sprintf("folio-%s-%dx%d-%d.png", style, size[0], size[1], int(scale*100)), tt.Image())
			}
		}
	}
}

// 排空后推进虚拟时钟十秒；若 After 或 Painter.After 偷偷唤醒空闲舞台，计数也会增加。
func TestFoliaStagePausesWithoutDrawing(t *testing.T) {
	for _, style := range []string{"cadenza", "fume"} {
		t.Run(style, func(t *testing.T) {
			a, _ := stagePreviewSong()
			a.settings.StageStyle = style
			a.pl.Seek(15900 * time.Millisecond)
			if a.pl.Playing() {
				t.Fatal("fixture must be paused")
			}
			builds, draws := 0, 0
			tt := ui.NewTester(func() {
				builds++
				a.stagePalette.ink = stageInk{primary: white, secondary: white, accent: white}
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).DrawOver(func(*ui.Painter, ui.Rect) { draws++ }).Children(func() { a.stage(a.pl.Current(), white) })
			}, 900, 640)
			tt.Advance(2 * time.Second)
			beforeB, beforeD := builds, draws
			tt.Advance(10 * time.Second)
			if builds != beforeB || draws != beforeD || tt.FrameRequested() {
				t.Fatalf("idle work: builds %d, draws %d", builds-beforeB, draws-beforeD)
			}
			a.pl.Hold(26 * time.Second)
			tt.Frame()
			beforeB, beforeD = builds, draws
			tt.Advance(time.Second)
			if builds-beforeB > 12 || draws-beforeD > 12 || draws == beforeD {
				t.Fatalf("interlude budget: %d builds, %d draws", builds-beforeB, draws-beforeD)
			}
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.SetWindowHidden(true)
			a.pl.Hold(15900 * time.Millisecond)
			tt.Frame()
			tt.Advance(time.Second)
			beforeB, beforeD = builds, draws
			tt.Advance(10 * time.Second)
			if builds != beforeB || draws != beforeD {
				t.Fatal("hidden stage kept waking")
			}
		})
	}
}

// 切语、缩放、倒拖后还原当前行与画面，换曲不混用旧纸面。
func TestFoliaStageSeekAndTrackChange(t *testing.T) {
	a, lines := stagePreviewSong()
	a.pl.Seek(15900 * time.Millisecond)
	tt := ui.NewTester(a.view, 900, 640)
	tt.MoveTo(ui.Point{X: 450, Y: 200})
	settled(tt)
	for _, style := range []string{"Mindscape", "Fume"} {
		if err := clickNPMore(tt, "Stage Style"); err != nil {
			t.Fatal(err)
		}
		for _, label := range []string{"Filter", "Scenes", style, "Apply to this song"} {
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
		}
		tt.Frame()
		if _, ok := tt.Find(lines[2].Text); !ok {
			t.Fatalf("%s missed active line", style)
		}
		a.pl.Seek(35000 * time.Millisecond)
		tt.Frame()
		tt.SetZoom(1.25)
		a.pl.Seek(15900 * time.Millisecond)
		tt.Frame()
		if _, ok := tt.Find(lines[2].Text); !ok {
			t.Fatal("seek left the wrong lyric on screen")
		}
		tt.SetZoom(1)
		tt.Frame()
		if _, ok := tt.Find(lines[2].Text); !ok {
			t.Fatalf("%s lost the current line after restoring zoom", style)
		}
	}
	if err := clickNPMore(tt, "Stage Language"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Translated Lyrics"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find(lines[2].Translation); !ok {
		t.Fatal("translated paper was not rebuilt")
	}
	next := song("new", "Another recording")
	next.Source = "fake"
	// 两首歌都有自己的浮名纸面，切歌前先给第二首选好，否则它会正常恢复流光。
	if err := a.storeStagePalette(a.stageSong(&next), songStagePalette{Version: 3, Locked: true, Style: "fume"}); err != nil {
		t.Fatal(err)
	}
	a.pl.Cue([]music.Track{next})
	a.pl.SetLyrics(nil)
	tt.Frame()
	if !tt.HasText(next.Name) || strings.Contains(strings.Join(tt.Texts(), ""), lines[2].Translation) {
		t.Fatal("previous lyrics remained on empty track")
	}
	a.pl.SetLyrics(lyrics.Build("[00:00]Fresh paper", ""))
	tt.Frame()
	if _, ok := tt.Find("Fresh paper"); !ok {
		t.Fatal("new song never replaced previous paper")
	}
}

// 逐词源在组合字符内断开时，应保留完整的字形和合并前后的首尾时间。
func TestStageGraphemeTiming(t *testing.T) {
	a := newTestApp()
	tr := song("1", "组合")
	line := lyrics.Line{Text: "は\u3099👩‍👧", WordsSource: true, Words: words("は", "\u3099", "👩", "\u200d", "👧")}
	got := a.stageLyrics(&tr, []lyrics.Line{line})[0]
	if len(got.Words) != 2 || got.Words[0].Text != "は\u3099" || got.Words[1].Text != "👩‍👧" || got.Words[1].Start != 2*time.Second || got.Words[1].End != 5*time.Second || len(line.Words) != 5 {
		t.Fatalf("split a grapheme or changed source timing: %+v", got.Words)
	}
}

// 舞台内通过空格暂停/恢复、拖动进度条和下一首操作，不能被歌词画布抢走输入。
func TestFoliaStageTransport(t *testing.T) {
	a, lines := stagePreviewSong()
	tr := *a.pl.Current()
	next := tr
	next.ID = "next"
	next.Name = "下一段"
	a.pl.Cue([]music.Track{tr, next})
	a.pl.SetLyrics(lines)
	a.settings.StageStyle = "fume"
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	out.Play()
	a.pl.Attach(out)
	defer out.Close()
	tt := ui.NewTesterWith(a.view, 900, 640, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tt.MoveTo(ui.Point{X: 450, Y: 200})
	settled(tt)
	tt.Key(0, ui.KeySpace)
	if a.pl.Playing() {
		t.Fatal("Space did not pause the stage")
	}
	out.Pause() // 排空播放淡出，只检查播放器响应的定位。
	bar, ok := tt.Find("Progress")
	if !ok {
		t.Fatal("stage scrubber missing")
	}
	before := a.pl.Position()
	x, y := bar.X+bar.W*.4, bar.Y+bar.H/2
	tt.Press(ui.Point{X: bar.X + bar.W*.2, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x, Y: y - 18})
	tt.Frame()
	// 播放器暂停后位置仍可能随帧推进几毫秒；真正的拖动 seek 会跳到进度条 40% 处，差以秒计。
	if d := a.pl.Position() - before; d > time.Second || d < -time.Second || a.pl.Current().ID != tr.ID {
		t.Fatalf("seek occurred before release: %s → %s", before, a.pl.Position())
	}
	tt.Release(ui.Point{X: x, Y: y - 18})
	tt.Frame()
	if a.pl.Position() <= before || a.pl.Current().ID != tr.ID {
		t.Fatal("release did not seek the same track")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !a.pl.Playing() {
		t.Fatal("Space did not resume after seeking")
	}
	if err := tt.Click("Next"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pl.Current().ID != next.ID {
		t.Fatal("stage did not switch to next song")
	}
}

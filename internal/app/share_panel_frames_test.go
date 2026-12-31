package app

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 设置 MM_FRAMES 后保存分享面板扩展的目视验收图：默认、深色、选中磁带、
// 缩略图占位、四个外观开关、紧凑与 880 宽、容量不足、复制歌名和链接。
// 测试不打开前台窗口。
func TestSharePanelFrames(t *testing.T) {
	dir := framesDir(t)
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(language)
	track := music.Track{ID: "panel-frames", Source: "fake", Name: "北方的夜 · Northern Lights",
		Artists: []music.Artist{{Name: "The Polar Lights"}}, Duration: 200_000, URL: "https://example.com/song/northern-lights"}
	lines := lyrics.Build("[00:01]讓風慢慢經過\n[00:04]你會聽見遠方\n[00:08]我們一起出發",
		"[00:01]Let the evening wind pass softly.\n[00:04]You will hear the world beyond.\n[00:08]We will find our way together.")

	// open 建一个已选两句歌词、带封面的面板，等主预览和缩略图都出齐。
	open := func(t *testing.T, width, height int, dark bool, settle bool) (*app, *shareDraft, *ui.Tester, chan func()) {
		t.Helper()
		a := newTestApp()
		posted := posts(a)
		a.sharing = &shareDraft{
			open: ui.NewSignal(true), track: track, selected: map[int]bool{0: true, 2: true},
			onlineMode: "full", onlineQuality: "high",
			cover: coverImage(s.RGB(28, 94, 132), s.RGB(214, 162, 78)),
			lines: lines,
		}
		t.Cleanup(a.sharing.closeSheet)
		// 主题必须在挂载前就位：面板的调色板是按当时的主题取的，挂载后再 SetDark 只会把窗口底变黑。
		tester := ui.NewTesterWith(func() {
			c := ui.Current()
			a.pal = paletteFor(c.Theme())
			a.shareDialog()
		}, float32(width), float32(height), ui.TesterOptions{Dark: dark})
		a.requestShareRender()
		until(t, posted, func() bool {
			tester.Frame()
			if a.sharing.preview == nil {
				return false
			}
			return !settle || len(a.sharing.thumbs)+len(a.sharing.thumbCapacity) == shareFeaturedCount
		})
		settled(tester)
		return a, a.sharing, tester, posted
	}

	t.Run("edits", func(t *testing.T) {
		a, draft, tester, posted := open(t, 880, 580, true, false)
		draft.edits = shareEdits{highlight: 1, message: "下班路上，想和你分享这一刻。", signature: "小北"}
		a.sharePresentation(draft).square = true
		a.requestShareRender()
		until(t, posted, func() bool {
			tester.Frame()
			return !draft.rendering && len(draft.thumbs)+len(draft.thumbCapacity) == shareFeaturedCount
		})
		settled(tester)
		saveFrame(t, dir, "share-panel-edits.png", tester.Image())
		clickShare(t, tester, T("Edit Message"))
		settled(tester)
		saveFrame(t, dir, "share-panel-message.png", tester.Image())
		clickShare(t, tester, T("Cancel"))
		clickShare(t, tester, Tf("Edit line breaks for lyric %d", 1))
		settled(tester)
		saveFrame(t, dir, "share-panel-breaks.png", tester.Image())
	})
	t.Run("english", func(t *testing.T) {
		i18n.SetLanguage(i18n.English)
		defer i18n.SetLanguage(i18n.Chinese)
		_, _, tester, _ := open(t, 880, 580, false, true)
		saveFrame(t, dir, "share-panel-english.png", tester.Image())
	})
	t.Run("default", func(t *testing.T) {
		_, _, tester, _ := open(t, 1200, 800, false, true)
		saveFrame(t, dir, "share-panel-default.png", tester.Image())
	})
	t.Run("dark", func(t *testing.T) {
		_, _, tester, _ := open(t, 1200, 800, true, true)
		saveFrame(t, dir, "share-panel-dark.png", tester.Image())
	})
	t.Run("selected", func(t *testing.T) {
		a, _, tester, posted := open(t, 1200, 800, false, true)
		if err := tester.Click("磁带"); err != nil {
			t.Fatal(err)
		}
		// 模板切换复用缩略图，等完整预览切到磁带再截图。
		until(t, posted, func() bool {
			tester.Frame()
			return a.sharing.preview != nil && !a.sharing.rendering &&
				len(a.sharing.thumbs)+len(a.sharing.thumbCapacity) == shareFeaturedCount
		})
		saveFrame(t, dir, "share-panel-selected.png", tester.Image())
	})
	t.Run("thumbs-loading", func(t *testing.T) {
		// 主预览已出、缩略图还在占位时截一张。
		_, _, tester, _ := open(t, 1200, 800, false, false)
		saveFrame(t, dir, "share-panel-thumbs-loading.png", tester.Image())
	})
	t.Run("switches", func(t *testing.T) {
		_, draft, tester, posted := open(t, 1200, 800, false, true)
		clickShare(t, tester, T("Appearance"))
		for _, step := range []struct {
			field string
			path  []string
		}{
			{"配色", []string{"黑白"}},
			{"字体", []string{"宋体"}},
			{"对齐", []string{"左对齐"}},
			{"字号", []string{"大"}},
		} {
			chooseShareMenuItem(t, tester, step.field, step.path...)
			untilShare(t, tester, posted, draft, "preview", func() bool { return draft.preview != nil && !draft.rendering })
		}
		untilShare(t, tester, posted, draft, "thumbnails", func() bool { return len(draft.thumbs)+len(draft.thumbCapacity) == shareFeaturedCount })
		settled(tester)
		saveFrame(t, dir, "share-panel-switches.png", tester.Image())
	})
	t.Run("compact", func(t *testing.T) {
		_, _, tester, _ := open(t, 750, 634, false, true)
		saveFrame(t, dir, "share-panel-compact.png", tester.Image())
	})
	t.Run("880", func(t *testing.T) {
		_, _, tester, _ := open(t, 880, 580, false, true)
		saveFrame(t, dir, "share-panel-880.png", tester.Image())
	})
	t.Run("capacity", func(t *testing.T) {
		a, draft, tester, posted := open(t, 1200, 800, false, true)
		draft.lines = append(draft.lines, lyrics.Line{Text: strings.Repeat("A long lyric ", 200)})
		draft.selected = map[int]bool{0: true, 2: true, 3: true}
		a.requestShareRender()
		untilShare(t, tester, posted, draft, "thumbnails", func() bool { return len(draft.thumbCapacity) > 0 })
		// 悬停在放不下的模板上，让「文字太多」的提示出现。
		for _, template := range cardTemplates {
			if draft.thumbCapacity[template.id] {
				if err := tester.Hover(T(template.label)); err != nil {
					t.Fatal(err)
				}
				tester.Advance(time.Second)
				tester.Frame()
				break
			}
		}
		saveFrame(t, dir, "share-panel-capacity.png", tester.Image())
	})
	t.Run("copy-title-link", func(t *testing.T) {
		a, tester, posted, _ := onlineCardOutputApp(t)
		previous := copyText
		copied := false
		copyText = func(string) error { copied = true; return nil }
		defer func() { copyText = previous }()
		untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
		if err := tester.Click(T("Copy Title and Link")); err != nil {
			t.Fatal(err)
		}
		awaitShareSucceeded(t, a, tester, posted)
		// 发布后编辑页收起，从后台任务重新打开，等预览重新出图再复制，截下按钮的对勾反馈。
		if err := tester.Click(Tf("Open task: %s", a.sharing.track.Name)); err != nil {
			t.Fatal(err)
		}
		until(t, posted, func() bool {
			tester.Frame()
			return a.sharing.preview != nil && len(a.sharing.png) > 0 && !a.sharing.rendering
		})
		if err := tester.Click(T("Copy Title and Link")); err != nil {
			t.Fatal(err)
		}
		until(t, posted, func() bool { tester.Frame(); return copied && !a.sharing.exporting })
		// 发布时自动展开的后台任务浮窗会从弹窗右侧露出一角：清掉这条已完成记录再截。
		a.removeBackgroundTask(a.sharing.backgroundTask)
		tester.Frame()
		saveFrame(t, dir, "share-panel-copy-title-link.png", tester.Image())
	})
}

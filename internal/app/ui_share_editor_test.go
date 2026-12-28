package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

func shareEditorTester(t *testing.T, draft *shareDraft, width, height float32, dark bool) (*app, *ui.Tester, chan func()) {
	t.Helper()
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	draft.open = ui.NewSignal(true)
	draft.onlineMode, draft.onlineQuality = "full", "high"
	if draft.selected == nil {
		draft.selected = make(map[int]bool)
	}
	a.sharing = draft
	posted := posts(a)
	t.Cleanup(draft.closeSheet)
	tt := ui.NewTesterWith(func() {
		a.pal = paletteFor(ui.Current().Theme())
		a.shareDialog()
	}, width, height, ui.TesterOptions{Dark: dark})
	tt.Frame()
	return a, tt, posted
}

// 同文两句按行号编辑；缩窗和缩略图更新不应丢光标，改断行也不能污染复制内容或手调片段。
func TestShareEditorInlineResize(t *testing.T) {
	draft := &shareDraft{
		lines:    []lyrics.Line{{Text: "Same line"}, {Text: "Same line"}},
		selected: map[int]bool{0: true, 1: true}, clipStart: time.Second, clipEnd: 5 * time.Second,
	}
	a, tt, _ := shareEditorTester(t, draft, 1280, 840, true)
	var copied string
	previous := copyText
	copyText = func(s string) error { copied = s; return nil }
	defer func() { copyText = previous }()
	clickShare(t, tt, "Highlight lyric 2")
	if draft.edits.highlight != 2 || draft.onlineRevision != 1 {
		t.Fatal("highlight did not mark the second original line as a public edit")
	}
	clickShare(t, tt, "Edit line breaks for lyric 2")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Same ")
	tt.Resize(880, 580)
	a.shareChanged(draft)
	tt.Frame()
	if !tt.Focused("Line Breaks") {
		t.Fatal("lost the editing caret when the sidebars merged")
	}
	if apply, ok := tt.AccessNamed("Apply"); !ok || !apply.Disabled {
		t.Fatal("allowed a word to be deleted")
	}
	tt.Type("\nline")
	tt.Resize(1200, 800)
	tt.Frame()
	if !tt.Focused("Line Breaks") {
		t.Fatal("lost the editing caret when the sidebars separated")
	}
	clickShare(t, tt, "Copy Lyrics")
	if copied != "Same line\nSame line" || len(draft.edits.breaks) != 0 {
		t.Fatalf("unapplied edit escaped into the draft or clipboard: %q", copied)
	}
	clickShare(t, tt, "Apply")
	card := a.shareImageCard(draft)
	if draft.onlineRevision != 2 || len(card.Lines) != 2 || card.Lines[0].Highlight || !card.Lines[1].Highlight ||
		card.Lines[0].Text != "Same line" || card.Lines[1].Text != "Same \nline" {
		t.Fatalf("lost line identity, whitespace or public edit: %+v", card.Lines)
	}
	clickShare(t, tt, "Edit line breaks for lyric 2")
	clickShare(t, tt, "Reset")
	clickShare(t, tt, "Apply")
	clickShare(t, tt, "Select lyric 2")
	if len(draft.edits.breaks) != 0 || draft.edits.highlight != 0 || draft.clipStart != time.Second || draft.clipEnd != 5*time.Second {
		t.Fatal("reset or deselection changed the clip or left an edit behind")
	}
}

// 断行按去换行后的码点还原，不能拆开组合音标、家庭表情，也不能悄悄折叠空格。
func TestShareEditorBreakBoundaries(t *testing.T) {
	const original = "甲 e\u0301👩‍👧乙"
	if !validShareBreaks(original, "甲 \ne\u0301\n👩‍👧乙") {
		t.Fatal("rejected breaks on grapheme boundaries")
	}
	for _, invalid := range []string{"甲 e\n\u0301👩‍👧乙", "甲 e\u0301👩‍\n👧乙", "甲\ne\u0301👩‍👧乙", original + "\n", "甲 \n\ne\u0301👩‍👧乙"} {
		if validShareBreaks(original, invalid) {
			t.Fatalf("accepted invalid breaks: %q", invalid)
		}
	}
}

// 分享弹窗曾伸进系统窗口按钮的点击区，放大、缩窗和退出全屏后也要能安全返回和关闭。
func TestShareEditorTitleBar(t *testing.T) {
	draft := &shareDraft{track: music.Track{ID: "title-bar", Name: "Window controls"}}
	_, tt, _ := shareEditorTester(t, draft, 1244, 790, false)
	bar := ui.TitleBar{Height: buttonsHeight, Right: 138}
	tt.SetTitleBar(bar)
	check := func(width float32, action string) {
		t.Helper()
		settled(tt)
		for _, name := range []string{action, "Close Share Card"} {
			r, ok := tt.Find(name)
			if !ok || r.Y < bar.Height && r.X+r.W > width-bar.Right {
				t.Fatalf("%q not clear of native window buttons: %v", name, r)
			}
		}
		clickShare(t, tt, action)
	}
	check(1244, "Expand Editor")
	tt.Resize(880, 580)
	check(880, "Restore Editor")
	check(880, "Enlarge Preview")
	tt.SetTitleBar(ui.TitleBar{})
	settled(tt)
	if r, ok := tt.Find("Close Share Card"); !ok || r.Y >= bar.Height {
		t.Fatalf("fullscreen kept the hidden window button strip: %v", r)
	}
	tt.SetTitleBar(bar)
	check(880, "Back to Editor")
	check(880, "Close Share Card")
	if draft.open.Peek() {
		t.Fatal("close missed the share dialog")
	}
}

// 无歌词仍可写寄语；两种放大都能返回继续输入，试排禁止导出，不将私人输入记成公开修订。
func TestShareEditorMessageZoom(t *testing.T) {
	draft := &shareDraft{track: music.Track{ID: "blank", Name: "No lyrics"}}
	a, tt, posted := shareEditorTester(t, draft, 880, 580, false)
	a.requestShareRender()
	until(t, posted, func() bool { tt.Frame(); return draft.preview != nil })
	initial, ok := tt.Find("Card Preview")
	if !ok || initial.H <= 0 {
		t.Fatal("missing preview without lyrics")
	}
	clickShare(t, tt, "Add Message")
	if tab, ok := tt.AccessNamed("Templates"); !ok || !tab.Disabled {
		t.Fatal("template switching was not locked when editing started")
	}
	tt.Type("A ")
	tt.Resize(1280, 840)
	tt.Frame()
	if !tt.Focused("Message") {
		t.Fatal("message lost focus on resize")
	}
	tt.Type("note")
	clickShare(t, tt, "Signature")
	tt.Type("From ")
	clickShare(t, tt, "Expand Editor")
	clickShare(t, tt, "Restore Editor")
	tt.Resize(880, 580)
	tt.Frame()
	clickShare(t, tt, "Enlarge Preview")
	if large, ok := tt.Find("Card Preview"); !ok || large.H <= initial.H {
		t.Fatal("preview did not gain height")
	}
	clickShare(t, tt, "Back to Editor")
	if !tt.Focused("Signature") {
		t.Fatal("preview did not return to the active signature input")
	}
	tt.Type("me")
	for _, action := range []string{"Create Listen Link", "Save PNG", "Copy Image"} {
		if item, ok := tt.AccessNamed(action); !ok || !item.Disabled {
			t.Fatalf("%s allowed an unapplied preview", action)
		}
	}
	clickShare(t, tt, "Apply")
	if tab, ok := tt.AccessNamed("Templates"); !ok || tab.Disabled {
		t.Fatal("template switching stayed locked after applying the message")
	}
	until(t, posted, func() bool { tt.Frame(); return draft.preview != nil && !draft.rendering })
	if draft.edits.message != "A note" || draft.edits.signature != "From me" || draft.onlineRevision != 0 || len(draft.png) == 0 {
		t.Fatalf("private edits failed: %+v", draft.edits)
	}
	clickShare(t, tt, "Listening Link")
	if clip, ok := tt.AccessNamed("Edit Clip"); !ok || !clip.Disabled {
		t.Fatal("clip editor accepted a song without timed lyrics")
	}
}

// 默认变体放不下时，筛选仍提供同款中确实已出图的变体，不接受尚未测量的款式。
func TestShareEditorFitsVariant(t *testing.T) {
	draft := &shareDraft{
		thumbs:        map[string]*ui.Bitmap{"chat:pop": ui.NewBitmap(coverImage(s.RGB(8, 30, 50), s.RGB(90, 50, 40)))},
		thumbCapacity: map[string]bool{"chat": true},
	}
	if got := shareTemplateChoices(draft, "chat", true); !slices.Equal(got, []string{"chat:pop"}) {
		t.Fatalf("fit choices: %v", got)
	}
	a, tt, _ := shareEditorTester(t, draft, 880, 580, true)
	clickShare(t, tt, "Templates")
	chooseShareMenuItem(t, tt, "Category", "Dialogues")
	clickShare(t, tt, "Only show fits")
	if draft.onlineRevision != 0 || a.sharePresentation(draft).template != "" {
		t.Fatal("browsing a category changed the adopted draft")
	}
	clickShare(t, tt, "Chat Bubbles")
	if a.settings.CardTemplate != "chat:pop" || draft.onlineRevision != 1 {
		t.Fatalf("selected wrong variant: %q", a.settings.CardTemplate)
	}
	clickShare(t, tt, "Only show fits")
	chooseShareMenuItem(t, tt, "Variant", "Night Chat")
	if a.sharePresentation(draft).template != "chat:night" || draft.onlineRevision != 2 {
		t.Fatal("variant menu did not apply to the same template")
	}
}

// 连续跨画幅、模板再返回时，最后一张主预览必须与实际草稿一致。
func TestShareEditorLastPreviewWins(t *testing.T) {
	draft := &shareDraft{track: music.Track{ID: "ratios", Name: "Square"}}
	a, tt, posted := shareEditorTester(t, draft, 1200, 800, false)
	clickShare(t, tt, "1:1")
	clickShare(t, tt, "Vinyl")
	clickShare(t, tt, "3:4")
	clickShare(t, tt, "Minimal")
	clickShare(t, tt, "1:1")
	until(t, posted, func() bool { tt.Frame(); return draft.preview != nil && !draft.rendering })
	w, h := draft.preview.Size()
	if w != h || !a.settings.CardSquare || a.settings.CardTemplate != "" || draft.onlineRevision != 5 {
		t.Fatalf("stale preview after rapid switching: %dx%d, revision %d", w, h, draft.onlineRevision)
	}
}

// MM_FRAMES：检查三栏首屏、双语合栏断行、长标题、链接设置和古籍的外观限制。
func TestShareEditorFrames(t *testing.T) {
	dir := framesDir(t)
	language := i18n.Language()
	defer i18n.SetLanguage(language)
	for _, dark := range []bool{true, false} {
		i18n.SetLanguage(i18n.Chinese)
		if !dark {
			i18n.SetLanguage(i18n.English)
		}
		draft := &shareDraft{
			track: music.Track{ID: "editor", Source: "fake", Name: strings.Repeat("夜行巴士 · Night Bus ", 4),
				Artists: []music.Artist{{Name: "Oh MyGo Music"}}, Duration: 60000, URL: "https://example.com/night"},
			cover: coverImage(s.RGB(33, 44, 120), s.RGB(215, 115, 65)), selected: map[int]bool{0: true, 1: true}, timingReliable: true,
			lines: lyrics.Build("[00:01]街角亮起了一盏灯\n[00:05]下一站，等风停\n[00:08]等到城市安静下来\n[00:12]今天的云走得很慢",
				"[00:01]There is a light on the corner.\n[00:05]At the next stop, wait for the wind.\n[00:08]Until the city quiets down.\n[00:12]Clouds are slow today."),
			edits: shareEdits{highlight: 2, message: "下车时记得带伞。", signature: "小北", date: "2026.12.24"},
		}
		a, tt, posted := shareEditorTester(t, draft, 1280, 840, dark)
		tt.SetTitleBar(ui.TitleBar{Height: buttonsHeight, Right: 138})
		a.requestShareRender()
		until(t, posted, func() bool {
			tt.Frame()
			for _, item := range cardTemplates[:9] {
				if draft.thumbs[item.id] == nil && !draft.thumbCapacity[item.id] {
					return false
				}
			}
			return draft.preview != nil
		})
		capture := func(file string) {
			settled(tt)
			saveFrame(t, dir, "share-editor-"+file+".png", tt.Image())
		}
		if dark {
			capture("library-1280")
			clickShare(t, tt, T("Expand Editor"))
			capture("expanded-1280")
			clickShare(t, tt, T("Restore Editor"))
			clickShare(t, tt, T("Enlarge Preview"))
			capture("zoom-1280")
			clickShare(t, tt, T("Back to Editor"))
			clickShare(t, tt, Tf("Edit line breaks for lyric %d", 2))
			tt.Resize(880, 580)
			capture("breaks-880")
			clickShare(t, tt, T("Line Breaks"))
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("下一站，\n等风停")
			clickShare(t, tt, T("Close Share Card"))
			a.openShare(draft.track)
			until(t, posted, func() bool { tt.Frame(); return !draft.rendering })
			capture("resumed-breaks-880")
			clickShare(t, tt, T("Cancel"))
			clickShare(t, tt, T("Listening Link"))
			capture("links-880")
		} else {
			tt.Resize(1200, 800)
			tt.Frame()
			chooseShareMenuItem(t, tt, "Category", "Chinese Art")
			clickShare(t, tt, "Threadbound Book")
			clickShare(t, tt, "Appearance")
			until(t, posted, func() bool { tt.Frame(); return !draft.rendering })
			capture("book-en-1200")
			clickShare(t, tt, "Edit Message")
			tt.Resize(880, 580)
			capture("message-en-880")
		}
		draft.closeSheet()
		tt.Frame()
	}
}

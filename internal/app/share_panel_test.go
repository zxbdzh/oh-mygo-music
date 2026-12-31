package app

import (
	"bytes"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/sharecard"
)

// panelApp 等普通短句的九张缩略图全部可用，再交给需要切换模板的测试。
func panelApp(t *testing.T) (*app, *shareDraft, *ui.Tester, chan func()) {
	t.Helper()
	a, draft, tester, posted := openPanelApp(t, "First")
	untilShare(t, tester, posted, draft, "thumbnails", func() bool { return len(draft.thumbs) == shareFeaturedCount })
	return a, draft, tester, posted
}

func openPanelApp(t *testing.T, first string) (*app, *shareDraft, *ui.Tester, chan func()) {
	t.Helper()
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	posted := posts(a)
	fake(a).lyrics = func(string) (*music.Lyrics, error) {
		return &music.Lyrics{LRC: "[00:01]" + first + "\n[00:05]Second", Translation: "[00:01]One\n[00:05]Two"}, nil
	}
	track := music.Track{ID: "panel", Source: "fake", Name: "Panel", Artists: []music.Artist{{Name: "Band"}}, URL: "https://example.com/song/panel"}
	a.openShare(track)
	// 最后一次点击可能刚启动缩略图填充，不让余下模板占用下个用例的渲染时间。
	t.Cleanup(a.sharing.closeSheet)
	tester := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.shareDialog()
	}, 1200, 800)
	tester.Frame()
	return a, a.sharing, tester, posted
}

// 来回切换模板只取本轮的成图，不重复渲染九张预览。
func TestShareThumbnailSwitchesTemplate(t *testing.T) {
	a, draft, tester, posted := panelApp(t)
	vinyl := draft.previews["vinyl"]
	if len(vinyl.data) == 0 || vinyl.rect.Empty() {
		t.Fatal("missing vinyl preview or QR placement")
	}
	if err := tester.Click("Vinyl"); err != nil {
		t.Fatal(err)
	}
	if a.settings.CardTemplate != "vinyl" || a.sharePresentation(draft).template != "vinyl" {
		t.Fatalf("thumbnail did not switch the template: %q", a.settings.CardTemplate)
	}
	until(t, posted, func() bool { tester.Frame(); return !draft.rendering })
	if len(draft.png) == 0 || &draft.png[0] != &vinyl.data[0] || draft.qrRect != vinyl.rect || draft.thumbs["vinyl"] != vinyl.bitmap || draft.thumbFill != nil {
		t.Fatal("switching templates did not reuse the rendered PNG, QR and thumbnail")
	}
	// 点回极简：设置和草稿都跟着回到默认模板。
	if err := tester.Click("Minimal"); err != nil {
		t.Fatal(err)
	}
	if a.settings.CardTemplate != "" || a.sharePresentation(draft).template != "" {
		t.Fatalf("thumbnail did not switch the template back: %q", a.settings.CardTemplate)
	}
}

// 方形候选必须使用实际导出画幅，切回竖版后不能复用方图或旧容量。
func TestShareSquareThumbnailsMatchExport(t *testing.T) {
	a, draft, tester, posted := openPanelApp(t, strings.Repeat("A", 12))
	untilShare(t, tester, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	// 十二行在黑胶竖版有空间，方形的封面与页脚之间却放不下。
	draft.edits.breaks = map[int]string{0: strings.Repeat("A\n", 11) + "A"}
	clickShare(t, tester, "1:1")
	untilShare(t, tester, posted, draft, "thumbnails", func() bool { return len(draft.thumbs)+len(draft.thumbCapacity) == shareFeaturedCount })
	if !draft.thumbCapacity["vinyl"] || draft.thumbs["vinyl"] != nil {
		t.Fatal("a portrait thumbnail hid the square vinyl capacity error")
	}
	for id, thumb := range draft.thumbs {
		if w, h := thumb.Size(); w != h {
			t.Fatalf("%q square thumbnail is %dx%d", id, w, h)
		}
	}
	cached := draft.previews["note"]
	if len(cached.data) == 0 {
		t.Fatal("no square note preview")
	}
	a.chooseCardTemplate(draft, draft.presentation, "note")
	until(t, posted, func() bool { tester.Frame(); return !draft.rendering })
	if len(draft.png) == 0 || &draft.png[0] != &cached.data[0] {
		t.Fatal("square export did not reuse the thumbnail source")
	}
	if w, h := draft.preview.Size(); w != h || w != sharecard.CardWidth {
		t.Fatalf("wrong export size: %dx%d", w, h)
	}
	clickShare(t, tester, "3:4")
	if draft.previews != nil || draft.thumbs != nil || draft.thumbCapacity != nil {
		t.Fatal("switching ratio kept square previews")
	}
	untilShare(t, tester, posted, draft, "thumbnails", func() bool { return draft.thumbs["vinyl"] != nil || draft.thumbCapacity["vinyl"] })
	if draft.thumbs["vinyl"] == nil {
		t.Fatal("a square capacity error hid the portrait vinyl thumbnail")
	}
}

// 寄语、署名和码位改变图片，但不污染线上快照或复制原文。
func TestSharePrivateEditsStayLocal(t *testing.T) {
	a, draft, tester, posted := openPanelApp(t, "First")
	untilShare(t, tester, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	before := draft.png
	if ready := draft.previews[draft.presentation.template]; len(ready.data) == 0 || &ready.data[0] != &before[0] {
		t.Fatal("the main preview was not reusable until its thumbnail arrived")
	}
	metadata, err := a.onlineShareMetadata(draft)
	if err != nil {
		t.Fatal(err)
	}
	key, err := shareRequestSnapshot(metadata, nil)
	if err != nil {
		t.Fatal(err)
	}
	draft.edits = shareEdits{message: "My message", signature: "Someone", date: "12.24"}
	draft.qr = &sharecard.QRPlacement{X: 0.2, Y: 0.8, Set: true}
	a.requestShareRender()
	if draft.thumbs != nil || draft.previews != nil || len(draft.png) != 0 {
		t.Fatal("old image still available while editing")
	}
	untilShare(t, tester, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	card := draft.thumbSource
	if bytes.Equal(before, draft.png) || card.Message != "My message" || !strings.Contains(card.Byline, "12.24") || !strings.Contains(card.Byline, "Someone") ||
		len(card.Lines) != 1 || card.Lines[0].Highlight || card.Lines[0].Text != "First" {
		t.Fatalf("missing edits in PNG source: %+v", card)
	}
	after, err := a.onlineShareMetadata(draft)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := shareRequestSnapshot(after, nil); err != nil || got != key || sharecard.Text(a.shareFragment(draft)) != "First\nOne" {
		t.Fatal("picture-only edits leaked into online metadata or copied lyrics")
	}
}

func clickShare(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// 重点与断行是公开排版，必须各自触发链接重验，但不能改词或误触选句。
func TestShareEditSelectedLyric(t *testing.T) {
	a, draft, tt, posted := openPanelApp(t, "First")
	untilShare(t, tt, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	clickShare(t, tt, "Select lyric 2")
	draft.onlineURL, draft.onlinePublishedRevision = "https://share.example/s/old", draft.onlineRevision
	clickShare(t, tt, "Highlight lyric 2")
	if draft.edits.highlight != 2 || !draft.selected[1] || a.onlineLinkMatchesDraft(draft) {
		t.Fatal("highlight changed selection or reused the old layout")
	}
	clickShare(t, tt, "Highlight lyric 1")
	draft.onlinePublishedRevision = draft.onlineRevision
	clickShare(t, tt, "Edit line breaks for lyric 1")
	clickShare(t, tt, "Line Breaks")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Not the lyric")
	if apply, ok := tt.AccessNamed("Apply"); !ok || !apply.Disabled {
		t.Fatal("a text change could be saved as a line break")
	}
	clickShare(t, tt, "Reset")
	clickShare(t, tt, "Line Breaks")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Fi\nrst")
	clickShare(t, tt, "Apply")
	card := a.shareImageCard(draft)
	if len(card.Lines) != 2 || !card.Lines[0].Highlight || card.Lines[1].Highlight || card.Lines[0].Text != "Fi\nrst" || a.onlineLinkMatchesDraft(draft) {
		t.Fatalf("line break lost edits or reused the old layout: %+v", card.Lines)
	}
	clickShare(t, tt, "Edit line breaks for lyric 1")
	clickShare(t, tt, "Reset")
	clickShare(t, tt, "Apply")
	clickShare(t, tt, "Select lyric 1")
	if draft.edits.highlight != 0 || len(draft.edits.breaks) != 0 || draft.selected[0] {
		t.Fatal("reset or deselection left a stale lyric edit")
	}
}

// 无歌词也能加寄语；超限不能保存，取消清除保留原稿，重新应用清除才移除落款与日期。
func TestShareEditMessageWithoutLyrics(t *testing.T) {
	a, draft, tt, posted := openPanelApp(t, "First")
	untilShare(t, tt, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	draft.lines, draft.selected = nil, nil
	a.requestShareRender()
	tt.Frame()
	revision := draft.onlineRevision
	clickShare(t, tt, "Add Message")
	clickShare(t, tt, "Message")
	tt.Type(strings.Repeat("字", 61))
	if apply, ok := tt.AccessNamed("Apply"); !ok || !apply.Disabled {
		t.Fatal("overlong message was silently accepted or truncated")
	}
	clickShare(t, tt, "Clear")
	clickShare(t, tt, "Message")
	tt.Type("一路顺风")
	clickShare(t, tt, "Signature")
	tt.Type("灯塔")
	clickShare(t, tt, "Show Today's Date")
	clickShare(t, tt, "Apply")
	untilShare(t, tt, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	if draft.thumbSource.Message != "一路顺风" || !strings.HasPrefix(draft.thumbSource.Byline, "灯塔") || draft.edits.date == "" || draft.onlineRevision != revision {
		t.Fatalf("message did not reach the image independently: %+v", draft.edits)
	}
	clickShare(t, tt, "Edit Message")
	clickShare(t, tt, "Clear")
	clickShare(t, tt, "Cancel")
	if draft.edits.message != "一路顺风" || draft.edits.date == "" {
		t.Fatal("cancel committed temporary changes")
	}
	clickShare(t, tt, "Edit Message")
	clickShare(t, tt, "Clear")
	clickShare(t, tt, "Apply")
	if draft.edits.message != "" || draft.edits.signature != "" || draft.edits.date != "" {
		t.Fatal("clear did not remove the entire message")
	}
}

// 四个外观开关落到设置和渲染出的卡片上，换模板不改变它们。
func TestShareAppearanceSwitchesReachCardAndSettings(t *testing.T) {
	a, draft, tester, posted := openPanelApp(t, "First")
	// 只看主预览、设置和模板切换：把缩略图限定在当前模板，免得每次改外观都重画九张，
	// 渲染一多就可能撑过 runPost 的等待。
	draft.thumbOrder = []string{a.sharePresentation(draft).template}
	untilShare(t, tester, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	before := draft.png
	clickShare(t, tester, "Appearance")
	for _, step := range []struct {
		field string
		path  []string
	}{
		{"Palette", []string{"Monochrome"}},
		{"Font", []string{"Serif"}},
		{"Alignment", []string{"Left-aligned"}},
		{"Text Size", []string{"Large"}},
	} {
		chooseShareMenuItem(t, tester, step.field, step.path...)
		untilShare(t, tester, posted, draft, "first image", func() bool { return len(draft.png) > 0 && !draft.rendering })
	}
	if a.settings.CardPalette != "monochrome" || a.settings.CardFont != "serif" || a.settings.CardAlignment != "left" || a.settings.CardTextSize != "large" {
		t.Fatalf("appearance choices did not reach the settings: %+v", a.settings)
	}
	if bytes.Equal(before, draft.png) {
		t.Fatal("appearance choices did not change the rendered card")
	}
	// 换模板后开关保持不变。
	clickShare(t, tester, "Templates")
	if err := tester.Click("Poster"); err != nil {
		t.Fatal(err)
	}
	untilShare(t, tester, posted, draft, "first image", func() bool { return len(draft.png) > 0 && !draft.rendering })
	presentation := a.sharePresentation(draft)
	if presentation.palette != "monochrome" || presentation.font != "serif" || presentation.alignment != "left" || presentation.textSize != "large" {
		t.Fatalf("changing the template reset the appearance: %+v", presentation)
	}
	data, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"cardPalette": "monochrome"`, `"cardFont": "serif"`, `"cardAlignment": "left"`, `"cardTextSize": "large"`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("settings file lacks %s: %s", want, data)
		}
	}
}

// 内容一变旧缩略图立即失效，主预览重新完成后才补齐。
func TestShareThumbsInvalidateOnContentChange(t *testing.T) {
	_, draft, tester, posted := panelApp(t)
	if err := tester.Click("Select lyric 2"); err != nil {
		t.Fatal(err)
	}
	if draft.thumbs != nil {
		t.Fatal("changing the selection kept the old thumbnails")
	}
	untilShare(t, tester, posted, draft, "thumbnails", func() bool { return len(draft.thumbs) == shareFeaturedCount })
	if len(draft.thumbCapacity) != 0 {
		t.Fatalf("short lyrics did not fit every template: %v", draft.thumbCapacity)
	}
}

// 关面板期间歌词才返回时，重开同一份草稿不能卡在加载中或丢掉寄语。
func TestShareReopenAfterLyricsArrivedWhileClosed(t *testing.T) {
	a, draft, tester, posted := openPanelApp(t, "First")
	draft.edits.message = "Keep this note"
	draft.closeSheet()
	runPost(t, posted)
	if draft.rendering || draft.thumbFill != nil {
		t.Fatal("a closed draft started rendering")
	}
	a.openShare(draft.track)
	if draft.loading {
		t.Fatal("reopened draft is waiting for a result that already arrived")
	}
	untilShare(t, tester, posted, draft, "first image", func() bool { return len(draft.png) > 0 })
	if draft.thumbSource.Message != "Keep this note" || len(draft.thumbSource.Lines) != 1 {
		t.Fatal("reopened preview lost the message or the loaded lyrics")
	}
}

// 过期的缩略图结果和已关闭面板的填充都不写回。
func TestShareThumbsDiscardStaleAndClosedFills(t *testing.T) {
	a, draft, _, _ := panelApp(t)
	card := sharecardCardForTest(draft)
	// 序号已过期：这一批整体作废。
	draft.thumbs, draft.thumbCapacity = nil, nil
	a.fillShareThumbs(draft, draft.renderSerial+1, card, nil)
	if draft.thumbs != nil {
		t.Fatal("a stale fill wrote thumbnails")
	}
	// 面板已关闭：不渲染也不写回。
	ensureSignal(&draft.open).Set(false)
	a.fillShareThumbs(draft, draft.renderSerial, card, nil)
	if draft.thumbs != nil {
		t.Fatal("a closed panel rendered thumbnails")
	}
}

// 放不下的模板保持占位并记下容量状态，仍可点选。
func TestShareThumbsKeepCapacityState(t *testing.T) {
	// 直接打开超长歌词，不先等一整轮随后会被丢弃的普通缩略图。
	a, draft, tester, posted := openPanelApp(t, strings.Repeat("A long lyric ", 200))
	untilShare(t, tester, posted, draft, "thumbnails", func() bool { return len(draft.thumbs)+len(draft.thumbCapacity) == shareFeaturedCount })
	if !draft.thumbCapacity["vinyl"] || draft.thumbs["vinyl"] != nil {
		t.Fatal("Vinyl did not keep its capacity placeholder")
	}
	if err := tester.Click("Vinyl"); err != nil {
		t.Fatal(err)
	}
	if a.settings.CardTemplate != "vinyl" {
		t.Fatal("a template without room could not be chosen")
	}
}

// 复制歌名和链接写入一行文本，后台任务完成后复制的同样带歌名。
func TestCopyTitleAndLinkWritesTitleAndLink(t *testing.T) {
	draft := &shareDraft{track: music.Track{Name: "Song", Artists: []music.Artist{{Name: "Band"}}}, onlineURL: "https://share.example/s/1"}
	if got, want := shareTitleAndLink(draft), "《Song》- Band https://share.example/s/1"; got != want {
		t.Fatalf("copied %q, want %q", got, want)
	}
	draft.track.Artists = nil
	if got, want := shareTitleAndLink(draft), "《Song》 https://share.example/s/1"; got != want {
		t.Fatalf("copied %q, want %q", got, want)
	}

	a, tester, posted, uploads := onlineCardOutputApp(t)
	previous := copyText
	var copied string
	copyText = func(text string) error { copied = text; return nil }
	defer func() { copyText = previous }()
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if err := tester.Click("Copy Title and Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	if copied != "" {
		t.Fatal("the background task copied without a click")
	}
	// 发布后编辑页收起，从后台任务重新打开再复制。
	if err := tester.Click(Tf("Open task: %s", a.sharing.track.Name)); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("Copy Title and Link"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return copied != "" })
	if copied != "《Online card》 https://share.example/s/listening-1" || uploads.Load() != 1 {
		t.Fatalf("copied %q, uploads=%d", copied, uploads.Load())
	}
}

// 已有发布任务时点「复制歌名和链接」，后台投递跑完后按钮进入完成态，剪贴板是歌名加链接。
func TestCopyTitleAndLinkFromPublishedTaskMarksDone(t *testing.T) {
	a, tester, posted, _ := onlineCardOutputApp(t)
	previous := copyText
	var copied string
	copyText = func(text string) error { copied = text; return nil }
	defer func() { copyText = previous }()

	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if err := tester.Click("Copy Title and Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	// 发布后编辑页收起，从后台任务重新打开；此时再点就走后台投递。
	if err := tester.Click(Tf("Open task: %s", a.sharing.track.Name)); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("Copy Title and Link"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return copied != "" && !a.sharing.exporting })
	if want := "《Online card》 https://share.example/s/listening-1"; copied != want {
		t.Fatalf("copied %q, want %q", copied, want)
	}
	if _, ok := a.doneAt["share-copy-title-link"]; !ok {
		t.Fatal("the button was not marked done after the background delivery copied the link")
	}
}

// 填充开始后关闭面板：后台循环停下，不再渲染剩下的模板。
func TestShareThumbsStopWhenPanelClosesMidFill(t *testing.T) {
	a, draft, tester, posted := panelApp(t)
	previous := renderShareCard
	defer func() { renderShareCard = previous }()
	var renders atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	renderShareCard = func(sharecard.Card) ([]byte, image.Rectangle, error) {
		if renders.Add(1) == 1 {
			close(started)
			<-release
		}
		return nil, image.Rectangle{}, errors.New("stopped")
	}
	a.fillShareThumbs(draft, draft.renderSerial, sharecardCardForTest(draft), nil)
	<-started
	ensureSignal(&draft.open).Set(false)
	tester.Frame()
	close(release)
	until(t, posted, func() bool { return draft.thumbFill == nil })
	if renders.Load() != 1 {
		t.Fatalf("rendered %d templates after the panel closed", renders.Load())
	}
}

// 发布后从同一首歌重开编辑，私有寄语只改变编辑器图片，旧任务保留发布时的图。
func TestShareReopenedEditsKeepPublishedImage(t *testing.T) {
	for _, when := range []string{"during", "after"} {
		t.Run(when, func(t *testing.T) {
			a, tester, posted, uploads := onlineCardOutputApp(t)
			untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
			original := a.sharing
			original.edits = shareEdits{message: "For you", breaks: map[int]string{1: "A\nB"}}
			a.requestShareRender()
			untilShare(t, tester, posted, original, "first image", func() bool { return len(original.png) > 0 })
			if err := tester.Click("Create Listen Link"); err != nil {
				t.Fatal(err)
			}
			if when == "during" {
				a.openShare(original.track)
			}
			awaitShareSucceeded(t, a, tester, posted)
			if original.cardSnapshot == nil || original.cardSnapshot.Message != "For you" {
				t.Fatal("message missing from published image snapshot")
			}
			if when == "after" {
				a.openShare(original.track)
			}
			editor := a.sharing
			t.Cleanup(editor.closeSheet)
			editor.edits.message = "Changed"
			delete(editor.edits.breaks, 1)
			a.requestShareRender()
			untilShare(t, tester, posted, editor, "first image", func() bool { return len(editor.png) > 0 })
			if editor.thumbSource.Message != "Changed" || len(original.png) == 0 || bytes.Equal(editor.png, original.png) || original.edits.breaks[1] == "" || original.cardSnapshot.Message != "For you" {
				t.Fatal("edited card reused or mutated the published snapshot")
			}
			if editor.pngURL != original.onlineURL || uploads.Load() != 1 {
				t.Fatal("a local edit changed the listening link")
			}
		})
	}
}

// 发布后的快照带着四个外观开关：后台任务复制或保存的图片仍是用户选的样子。
func TestPublishedSnapshotKeepsAppearance(t *testing.T) {
	a, tester, posted, _ := onlineCardOutputApp(t)
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	clickShare(t, tester, "Appearance")
	for _, step := range []struct {
		field string
		path  []string
	}{
		{"Palette", []string{"Monochrome"}},
		{"Font", []string{"Serif"}},
		{"Alignment", []string{"Left-aligned"}},
		{"Text Size", []string{"Large"}},
	} {
		chooseShareMenuItem(t, tester, step.field, step.path...)
	}
	// 开关改动会触发重渲染，渲染期间输出按钮不可用，等它稳定后再点。
	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 && !a.sharing.rendering })
	if err := tester.Click("Copy Title and Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	snapshot := a.sharing.cardSnapshot
	if snapshot == nil {
		t.Fatal("no card snapshot after publishing")
	}
	if snapshot.Palette != sharecard.PaletteMonochrome || snapshot.Font != sharecard.FontSerif || snapshot.Alignment != sharecard.AlignLeft || snapshot.TextSize != sharecard.TextSizeLarge {
		t.Fatalf("published snapshot lost the appearance: %+v", snapshot)
	}
}

// 剪贴板写入失败时不打勾：复制没成功，按钮不能显示完成态。
func TestCopyTitleAndLinkFromPublishedTaskStaysUndoneOnFailure(t *testing.T) {
	a, tester, posted, _ := onlineCardOutputApp(t)
	previous := copyText
	copyText = func(string) error { return errors.New("clipboard unavailable") }
	defer func() { copyText = previous }()

	untilShare(t, tester, posted, a.sharing, "first image", func() bool { return len(a.sharing.png) > 0 })
	if err := tester.Click("Copy Title and Link"); err != nil {
		t.Fatal(err)
	}
	awaitShareSucceeded(t, a, tester, posted)
	// 发布后编辑页收起，从后台任务重新打开；此时再点就走后台投递。
	if err := tester.Click(Tf("Open task: %s", a.sharing.track.Name)); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("Copy Title and Link"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return !a.sharing.exporting })
	if _, ok := a.doneAt["share-copy-title-link"]; ok {
		t.Fatal("the button was marked done although the clipboard write failed")
	}
}

func sharecardCardForTest(draft *shareDraft) sharecard.Card {
	return sharecard.Card{Title: draft.track.Name, Template: draft.presentation.template}
}

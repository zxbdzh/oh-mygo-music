package app

import (
	"bytes"
	"errors"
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
	until(t, posted, func() bool { tester.Frame(); return len(draft.thumbs) == len(cardTemplates) })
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

// 点缩略图切换模板，和文字下拉走同一条更新路径，模板选择写进设置。
func TestShareThumbnailSwitchesTemplate(t *testing.T) {
	a, draft, tester, posted := panelApp(t)
	if err := tester.Click("Vinyl"); err != nil {
		t.Fatal(err)
	}
	if a.settings.CardTemplate != "vinyl" || a.sharePresentation(draft).template != "vinyl" {
		t.Fatalf("thumbnail did not switch the template: %q", a.settings.CardTemplate)
	}
	until(t, posted, func() bool { tester.Frame(); return len(draft.thumbs) == len(cardTemplates) })
	// 换模板后当前模板的缩略图也换成新卡片，而不是留着旧图。
	if draft.thumbs["vinyl"] == nil {
		t.Fatal("no thumbnail for the newly chosen template")
	}
	// 点回极简：设置和草稿都跟着回到默认模板。
	if err := tester.Click("Minimal"); err != nil {
		t.Fatal(err)
	}
	if a.settings.CardTemplate != "" || a.sharePresentation(draft).template != "" {
		t.Fatalf("thumbnail did not switch the template back: %q", a.settings.CardTemplate)
	}
}

// 四个外观开关落到设置和渲染出的卡片上，换模板不改变它们。
func TestShareAppearanceSwitchesReachCardAndSettings(t *testing.T) {
	a, draft, tester, posted := panelApp(t)
	until(t, posted, func() bool { tester.Frame(); return len(draft.png) > 0 })
	before := draft.png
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
		until(t, posted, func() bool { tester.Frame(); return len(draft.png) > 0 && !draft.rendering })
	}
	if a.settings.CardPalette != "monochrome" || a.settings.CardFont != "serif" || a.settings.CardAlignment != "left" || a.settings.CardTextSize != "large" {
		t.Fatalf("appearance choices did not reach the settings: %+v", a.settings)
	}
	if bytes.Equal(before, draft.png) {
		t.Fatal("appearance choices did not change the rendered card")
	}
	// 换模板后开关保持不变。
	if err := tester.Click("Poster"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return len(draft.png) > 0 && !draft.rendering })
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
	until(t, posted, func() bool { tester.Frame(); return len(draft.thumbs) == len(cardTemplates) })
	if len(draft.thumbCapacity) != 0 {
		t.Fatalf("short lyrics did not fit every template: %v", draft.thumbCapacity)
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
	until(t, posted, func() bool { tester.Frame(); return len(draft.thumbs)+len(draft.thumbCapacity) == len(cardTemplates) })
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
	until(t, posted, func() bool { tester.Frame(); return len(a.sharing.png) > 0 })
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

	until(t, posted, func() bool { tester.Frame(); return len(a.sharing.png) > 0 })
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
	renderShareCard = func(sharecard.Card) ([]byte, error) {
		if renders.Add(1) == 1 {
			close(started)
			<-release
		}
		return nil, errors.New("stopped")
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

// 发布后的快照带着四个外观开关：后台任务复制或保存的图片仍是用户选的样子。
func TestPublishedSnapshotKeepsAppearance(t *testing.T) {
	a, tester, posted, _ := onlineCardOutputApp(t)
	until(t, posted, func() bool { tester.Frame(); return len(a.sharing.png) > 0 })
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
	until(t, posted, func() bool { tester.Frame(); return len(a.sharing.png) > 0 && !a.sharing.rendering })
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

	until(t, posted, func() bool { tester.Frame(); return len(a.sharing.png) > 0 })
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

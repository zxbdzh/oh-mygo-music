package app

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 试用切换立即生效，Escape 放弃草稿，明确应用才保存本曲配置。
func TestStageTrialApplyAndDiscard(t *testing.T) {
	a, tt, _ := playingApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tt.Frame()
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Advance(time.Second)
	original := a.stageStyleFor(a.pl.Current())
	if err := clickNPMore(tt, "Stage Style"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Hanabi"); err != nil {
		t.Fatal(err)
	}
	if a.stageStyleFor(a.pl.Current()) != "hanabi" {
		t.Fatal("trial did not reach stage")
	}
	if a.songStagePalette(a.stageSong(a.pl.Current())).Locked {
		t.Fatal("trial persisted before apply")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.stageStyleFor(a.pl.Current()) != original {
		t.Fatal("Escape did not restore original")
	}
	if err := clickNPMore(tt, "Stage Style"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Hanabi"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Apply to this song"); err != nil {
		t.Fatal(err)
	}
	if got := a.songStagePalette(a.stageSong(a.pl.Current())); !got.Locked || got.Style != "hanabi" {
		t.Fatalf("apply lost choice: %+v", got)
	}
}

// 从试用面板进入制作页时，必须在收起面板前把当前画面交给作品，不改听歌设置。
func TestStageTrialOpensVideoEditor(t *testing.T) {
	a, tt, _ := playingApp()
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tt.Frame()
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Advance(time.Second)
	for _, label := range []string{"Stage Style", "Hanabi", "Create Video"} {
		if err := clickNPMore(tt, label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if a.nowPlaying.Get() || a.route.page != pageVideoEditor || len(a.videoWorks) != 1 {
		t.Fatalf("expected editor, got %v", a.route)
	}
	if a.stageVideoDraft.style != "hanabi" || a.videoWorks[0].draft(true).style != "hanabi" || a.songStagePalette(a.stageSong(a.pl.Current())).Locked {
		t.Fatal("trial did not stay exclusive to the video project")
	}
}

// 切歌后旧草稿不能影响新歌或写入新歌设置。
func TestStageTrialDoesNotCrossSongs(t *testing.T) {
	a := newTestApp()
	first, second := song("1", "A"), song("2", "B")
	first.Source, second.Source = "fake", "fake"
	a.pl.Cue([]music.Track{first})
	a.stagePanelOpen.Set(true)
	a.beginStageTrial(a.pl.Current())
	a.stageTrial.look.Style = "hanabi"
	a.pl.Cue([]music.Track{second})
	if a.stageStyleFor(a.pl.Current()) == "hanabi" {
		t.Fatal("old trial leaked to next song")
	}
	a.applyStageTrial()
	if a.songStagePalette(a.stageSong(a.pl.Current())).Locked {
		t.Fatal("old trial saved to next song")
	}
}

// 从零开始收藏时，已听过的歌保留原有的内置效果，下一首才使用第一款收藏。
func TestStageAssignedLookBeforeFirstFavorite(t *testing.T) {
	a, _ := stagePreviewSong()
	a.settings.StageRandom = true
	tr := a.pl.Current()
	first := a.stageLookFor(tr)
	favorite := "hanabi"
	if first.Style == favorite {
		favorite = "fume"
	}
	a.settings.StageFavorites = map[string]bool{favorite: true}
	a.saveStageDisplay()
	if got := a.stageLookFor(tr); got.Style != first.Style || got.Background != first.Background {
		t.Fatalf("first favorite changed the playing song from %s to %s", first.Style, got.Style)
	}
	next := *tr
	next.ID = "next"
	if got := a.stageLookFor(&next); got.Style != favorite {
		t.Fatalf("new song missed favorite %q, got %q", favorite, got.Style)
	}
}

// 加收藏不应重排已分配的歌，自动选中的搭配也不能被试用中的修改污染。
func TestStageAssignedLookSurvivesCatalogChanges(t *testing.T) {
	a, _ := stagePreviewSong()
	a.settings.StageRandom = true
	a.settings.StageFavorites = map[string]bool{"mod:blank:blank": true}
	a.settings.StageLooks = []stageLook{
		{Name: "Web", Style: "hanabi", Background: "url"},
		{Name: "Water", Style: "fume", Background: "monet", Intensity: "gentle", FontScale: 1.18, Tunings: map[string]json.RawMessage{"fume": json.RawMessage(`{"cameraSpeed":1.2}`)}},
	}
	tr := a.pl.Current()
	look := a.stageLookFor(tr)
	if look.Style != "fume" || look.Background != "monet" || look.FontScale != 1.18 || look.Intensity != "gentle" {
		t.Fatalf("did not assign the whole eligible look: %+v", look)
	}
	a.stagePanelOpen.Set(true)
	a.beginStageTrial(tr)
	a.stageTrial.look.Tunings["fume"] = json.RawMessage(`{}`)
	a.stagePanelOpen.Set(false)
	a.beginStageTrial(nil)
	a.settings.StageFavorites["hanabi"] = true
	a.saveStageDisplay()
	if got := a.stageLookFor(tr); got.Style != "fume" || string(got.Tunings["fume"]) != `{"cameraSpeed":1.2}` {
		t.Fatalf("assignment changed after editing the catalog: %+v", got)
	}
	a.settings.StageLooks = a.settings.StageLooks[:1]
	a.saveStageDisplay()
	if got := a.stageLookFor(tr); got.Style != "hanabi" || got.Background == "url" || got.FontScale != 1 {
		t.Fatalf("removed look or webpage used for assignment: %+v", got)
	}
}

// 放大看只收起编辑栏，返回仍可编辑，第二次退出才放弃本次换样式。
func TestStageTrialExpandThenDiscard(t *testing.T) {
	a, _ := stagePreviewSong()
	a.settings.StageFavorites = map[string]bool{"hanabi": true}
	original := a.stageStyleFor(a.pl.Current())
	tt := ui.NewTester(a.view, 880, 580)
	tt.MoveTo(ui.Point{X: 440, Y: 180})
	settled(tt)
	for _, label := range []string{"Stage Style", "Try another style", "Expand preview"} {
		if err := clickNPMore(tt, label); err != nil {
			t.Fatal(err)
		}
		settled(tt)
	}
	if got := a.stageStyleFor(a.pl.Current()); got == original || !a.stagePreviewExpanded() {
		t.Fatalf("no expanded trial, got %q", got)
	}
	if _, visible := tt.Find("Apply to this song"); visible {
		t.Fatal("editing panel still mounted during expanded preview")
	}
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if a.stagePreviewExpanded() || !a.stagePanelOpen.Peek() || a.stageStyleFor(a.pl.Current()) == original {
		t.Fatal("returning to panel lost the trial")
	}
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if a.stagePanelOpen.Peek() || a.stageStyleFor(a.pl.Current()) != original {
		t.Fatal("closing the panel saved an unconfirmed trial")
	}
}

// 搜索过滤和收藏搭配操作保留歌曲草稿，应用前不修改本曲。
func TestStageTrialFilterAndSavedLook(t *testing.T) {
	a, tt, _ := playingApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.nowPlaying.Set(true)
	a.npPane.Set(paneStage)
	tt.Frame()
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Advance(time.Second)
	if err := clickNPMore(tt, "Stage Style"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Search stage styles"); err != nil {
		t.Fatal(err)
	}
	tt.Type("zzz-test")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.stagePanelOpen.Peek() || !tt.Focused("Search stage styles") {
		t.Fatal("clearing a filter should preserve the stage trial and its search focus")
	}
	tt.Type("hanabi")
	tt.Frame()
	if err := tt.Click("Favorite style Hanabi"); err != nil {
		t.Fatal(err)
	}
	if !a.settings.StageFavorites["hanabi"] {
		t.Fatal("favorite was not saved")
	}
	if err := tt.Click("Hanabi"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Background"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Common"); err != nil {
		t.Fatal(err)
	}
	if a.stageBackgroundFor(a.pl.Current()) != "common" {
		t.Fatal("background trial not visible")
	}
	for _, label := range []string{"Adjust", "Large", "Original Lyrics", "Gentle", "Save look"} {
		if err := clickNPMore(tt, label); err != nil {
			t.Fatal(err)
		}
	}
	saveHoverFrame(t, tt, "stage-trial-save")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if len(a.settings.StageLooks) != 1 || a.settings.StageLooks[0].Style != "hanabi" || a.settings.StageLooks[0].Background != "common" {
		t.Fatalf("saved look: %+v", a.settings.StageLooks)
	}
	if a.songStagePalette(a.stageSong(a.pl.Current())).Locked {
		t.Fatal("saving look changed song")
	}
	name := a.settings.StageLooks[0].Name
	tt.Key(0, ui.KeyEscape)
	for _, label := range []string{"Stage Style", "Filter", "Favorites", "Unfavorite style Hanabi", "Filter", "My looks", name} {
		if err := clickNPMore(tt, label); err != nil {
			t.Fatal(err)
		}
	}
	got := a.stageLookFor(a.pl.Current())
	if a.settings.StageFavorites["hanabi"] || got.Style != "hanabi" || got.Background != "common" || got.Intensity != "gentle" || got.Language != "original" || got.FontScale != 1.18 {
		t.Fatalf("reopening the saved look lost selections: %+v", got)
	}
	if err := tt.Click("Delete look " + name); err != nil {
		t.Fatal(err)
	}
	if len(a.settings.StageLooks) != 0 || a.stageStyleFor(a.pl.Current()) != "hanabi" {
		t.Fatal("removing a saved look also discarded the separate trial")
	}
}

// 保存的强度、语言和字号按歌曲恢复，旧版歌曲沿用全局配置。
func TestStageTrialAdjustmentsPerSong(t *testing.T) {
	a := newTestApp()
	first, second := song("1", "A"), song("2", "B")
	first.Source, second.Source = "fake", "fake"
	a.settings.StageIntensity, a.settings.StageLanguage = "standard", ""
	a.pl.Cue([]music.Track{first})
	a.stagePanelOpen.Set(true)
	a.beginStageTrial(a.pl.Current())
	a.stageTrial.look.Intensity, a.stageTrial.look.Language, a.stageTrial.look.FontScale = "gentle", "original", 1.18
	a.applyStageTrial()
	a.pl.Cue([]music.Track{second})
	if a.stageLookFor(a.pl.Current()).Intensity != "standard" || a.stageLookFor(a.pl.Current()).Language != "" || a.stageLookFor(a.pl.Current()).FontScale != 1 {
		t.Fatal("adjustments leaked to next song")
	}
	a.pl.Cue([]music.Track{first})
	if a.stageLookFor(a.pl.Current()).Intensity != "gentle" || a.stageLookFor(a.pl.Current()).Language != "original" || a.stageLookFor(a.pl.Current()).FontScale != 1.18 {
		t.Fatal("song adjustments were lost")
	}
}

// 输出编辑栏画面供人工检查舞台与控制区的尺寸。
func TestStageTrialPanelFrame(t *testing.T) {
	dir := framesDir(t)
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(previous) })
	for _, size := range []struct {
		name string
		w, h float32
	}{{"default", 1180, 780}, {"880x580", 880, 580}} {
		a, _ := stagePreviewSong()
		a.pl.Hold(15900 * time.Millisecond)
		a.settings.StageFavorites = map[string]bool{"hanabi": true}
		tt := ui.NewTesterWith(a.view, size.w, size.h, ui.TesterOptions{Dark: size.w == 880})
		tt.MoveTo(ui.Point{X: size.w / 2, Y: 180})
		settled(tt)
		for _, step := range []struct{ button, name string }{{"Stage Style", "styles"}, {"Background", "background"}, {"Adjust", "adjust"}, {"Queue", "queue"}, {"Comments", "comments"}, {"Close Comments", "resumed"}, {"Expand preview", "expanded"}} {
			if err := clickNPMore(tt, T(step.button)); err != nil {
				t.Fatal(err)
			}
			settled(tt)
			saveFrame(t, dir, "stage-trial-"+size.name+"-"+step.name+".png", tt.Image())
		}
	}
}

// 以前打开待播会直接退出律动，切换到评论再关掉右栏时丢失未保存的样式和字号。
func TestStageTrialKeepsChangesWhileReadingQueueAndComments(t *testing.T) {
	a, _ := stagePreviewSong()
	tt := ui.NewTester(a.view, 880, 580)
	tt.MoveTo(ui.Point{X: 420, Y: 160})
	settled(tt)
	for _, label := range []string{"Stage Style", "Hanabi", "Adjust", "Large", "Queue"} {
		if err := clickNPMore(tt, label); err != nil {
			t.Fatal(err)
		}
	}
	settled(tt)
	if _, found := tt.Find("Close Queue"); !found || a.npPane.Peek() != paneStage {
		t.Fatal("queue replaced the stage")
	}
	if _, found := tt.Find("Apply to this song"); found {
		t.Fatal("queue and stage settings overlapped")
	}
	if err := tt.Click("Comments"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if _, found := tt.Find("Close Comments"); !found {
		t.Fatal("comments did not replace queue")
	}
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if _, found := tt.Find("Large"); !found || a.npDrawer.Peek() != 0 {
		t.Fatal("Escape did not return to adjustments")
	}
	if err := tt.Click("Apply to this song"); err != nil {
		t.Fatal(err)
	}
	if got := a.songStagePalette(a.stageSong(a.pl.Current())); got.Style != "hanabi" || got.FontScale != 1.18 {
		t.Fatalf("lost settings after closing comments: %+v", got)
	}
}

// 面板内切歌时先恢复新歌，只有点名保存上一首才写旧歌，退出律动应丢弃新草稿。
func TestStageTrialApplyPreviousAndLeave(t *testing.T) {
	a, _ := stagePreviewSong()
	first := a.pl.Current()
	key := a.stageSong(first)
	tt := ui.NewTester(a.view, 880, 580)
	tt.MoveTo(ui.Point{X: 400, Y: 150})
	settled(tt)
	for _, label := range []string{"Stage Style", "Hanabi"} {
		if err := clickNPMore(tt, label); err != nil {
			t.Fatal(err)
		}
	}
	second := song("second", "第二首")
	second.Source = "fake"
	a.pl.Cue([]music.Track{second})
	tt.Frame()
	if a.stageStyleFor(a.pl.Current()) == "hanabi" || a.settings.SongStagePalettes[key.key].Locked {
		t.Fatal("changing tracks applied the trial")
	}
	if err := tt.Click(Tf("Save previous trial for %s", first.Name)); err != nil {
		t.Fatal(err)
	}
	if a.settings.SongStagePalettes[key.key].Style != "hanabi" || a.songStagePalette(a.stageSong(a.pl.Current())).Locked {
		t.Fatal("saving the previous trial changed the wrong track")
	}
	if err := tt.Click("Hanabi"); err != nil {
		t.Fatal(err)
	}
	a.npPane.Set(paneLyrics)
	tt.Frame()
	if a.stagePanelOpen.Peek() || a.stageTrial != nil || a.stageStyleFor(a.pl.Current()) == "hanabi" {
		t.Fatal("trial survived leaving the stage")
	}
}

// 暂停时点击右栏也要向渲染器发出新画面，关闭后旧的细调消息不能修改全局值。
func TestStageTrialRefreshesPausedRenderer(t *testing.T) {
	a, _ := stagePreviewSong()
	a.stageWeb.out = make(chan stageWebUpdate, 32)
	a.stagePanelOpen.Set(true)
	tt := ui.NewTester(func() {
		a.stagePanel()
		ui.Dynamic(func() { a.updateWebStage(a.pl.Current(), nil) })
	}, 1180, 780)
	tt.Frame()
	rev := a.settingsRev.Peek()
	for _, label := range []string{"Hanabi", "Background", "Common", "Adjust", "Large", "Original Lyrics", "Gentle"} {
		if err := clickNPMore(tt, label); err != nil {
			t.Fatal(err)
		}
	}
	const patch = `{"opacity":0.6}`
	a.saveStageTuning("bg:common", json.RawMessage(patch))
	tt.Frame()
	got := a.stageWeb.last
	if a.settingsRev.Peek() != rev || got.style != "hanabi" || got.bg != "common" || got.language != "original" || got.intensity != "gentle" || got.fontScale != 1.18 || got.bgTuning != patch {
		t.Fatalf("paused trial missed local updates: %+v", got)
	}
	tt.Key(0, ui.KeyEscape)
	a.saveStageTuning("bg:common", json.RawMessage(patch))
	tt.Frame()
	if a.stageWeb.last.style == "hanabi" || a.stageWeb.last.fontScale != 1 || a.settings.StageTunings["bg:common"] != nil {
		t.Fatal("discarded trial stayed rendered or wrote a late tuning")
	}
}

// 网页地址须经校验并在应用后才交给播放页面，试用导出单独保留所选地址。
func TestStageTrialWebAddressRequiresApply(t *testing.T) {
	a, _ := stagePreviewSong()
	a.stageWeb.out = make(chan stageWebUpdate, 8)
	a.stagePanelOpen.Set(true)
	tt := ui.NewTester(func() {
		a.stagePanel()
		ui.Dynamic(func() { a.updateWebStage(a.pl.Current(), nil) })
	}, 1180, 780)
	tt.Frame()
	a.setStageBackgroundURL("http://example.test")
	if a.stageTrial.address != nil {
		t.Fatal("accepted a non-HTTPS address")
	}
	const address = "https://example.test/preview"
	a.setStageBackgroundURL(address)
	tt.Frame()
	if a.settings.StageBackgroundURL != "" || a.stageWeb.last.url != "" || a.stageVideoDraftFor(*a.pl.Current(), true).snapshot.url != address {
		t.Fatal("preview exposed the webpage address or lost the draft address")
	}
	if err := tt.Click("Apply to this song"); err != nil {
		t.Fatal(err)
	}
	if a.stageWeb.last.url != address || a.stageWeb.last.bg != "url" || a.settings.StageBackgroundURL != address {
		t.Fatal("applying did not activate the saved address")
	}
}

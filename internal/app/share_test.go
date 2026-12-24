package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 预选按当前位置、长间奏与尾奏回退到有效歌词，时间轴缺失时取首句。
func TestInitialShareLineFollowsPlaybackPosition(t *testing.T) {
	lines := []lyrics.Line{
		{At: time.Second, End: 3 * time.Second, Text: "", Words: nil},
		{At: 2 * time.Second, End: 5 * time.Second, Text: "Composer: Artist"},
		{At: 4 * time.Second, End: 7 * time.Second, Text: "First"},
		{At: 10 * time.Second, End: 13 * time.Second, Text: "Second"},
	}
	for _, test := range []struct {
		name     string
		position time.Duration
		current  bool
		want     int
	}{{"other song", 20 * time.Second, false, 2}, {"current line", 4500 * time.Millisecond, true, 2}, {"interlude", 8 * time.Second, true, 3}, {"outro", 20 * time.Second, true, 3}} {
		t.Run(test.name, func(t *testing.T) {
			if got := initialShareLine(lines, test.position, test.current); got != test.want {
				t.Fatalf("initial line %d, want %d", got, test.want)
			}
		})
	}
	if got := initialShareLine([]lyrics.Line{{Text: "Ambiguous"}, {Text: "Next"}}, 9*time.Second, true); got != 0 {
		t.Fatalf("untimed lyrics start at %d, want first line", got)
	}
}

// 剪辑里的拖动只改临时选段，完成后才让旧链接失效；只移动播放头不改发布版本。
func TestShareClipTimelineDrag(t *testing.T) {
	a := newTestApp()
	draft := &shareDraft{
		open: ui.NewSignal(true), track: song("shared", "Shared"), onlineMode: "clip", timingReliable: true,
		selected: map[int]bool{0: true},
		lines:    []lyrics.Line{{Text: "First", At: 40 * time.Second, End: 80 * time.Second, AtSource: true, EndSource: true}},
	}
	draft.onlineURL = "https://example.com/s/old"
	draft.onlinePublishedRevision = draft.onlineRevision
	posted := posts(a)
	a.sharing = draft
	t.Cleanup(draft.closeSheet)
	tester := ui.NewTester(func() {
		a.pal = paletteFor(ui.Current().Theme())
		a.shareDialog()
	}, 880, 580)
	tester.Frame()
	open := func() {
		clickShare(t, tester, "Listening Link")
		clickShare(t, tester, "Edit Clip")
		settled(tester)
	}
	open()
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, "share-clip-timeline.png", tester.Image())
	}
	bounds, ok := tester.Find("Clip timeline")
	if !ok {
		t.Fatal("missing clip timeline")
	}
	point := func(f float32) ui.Point {
		return ui.Point{X: bounds.X + bounds.W*f, Y: bounds.Y + clipWaveTop + 8}
	}
	tester.Drag(point(.195), point(.10))
	c := draft.clipEditor.t
	if c.start < 15*time.Second || c.start > 25*time.Second || c.end != 81*time.Second {
		t.Fatalf("dragged start = %v, end = %v", c.start, c.end)
	}
	tester.Drag(point(.405), point(.65))
	if draft.clipStart != 0 || draft.clipEnd != 0 || draft.onlineRevision != 0 {
		t.Fatal("unfinished edits changed the published interval")
	}
	// 点弹窗外不能默默丢掉手调范围，选择继续应保留时间线和原有历史。
	tester.Press(ui.Point{X: 2, Y: 2}, 0)
	tester.Release(ui.Point{X: 2, Y: 2})
	settled(tester)
	clickShare(t, tester, "Continue Editing")
	if !draft.open.Peek() || draft.clipEditor == nil || draft.clipEditor.t.edit() != c.edit() || draft.onlineRevision != 0 {
		t.Fatal("clicking the backdrop discarded or applied the clip")
	}
	clickShare(t, tester, "Clip shortcuts")
	tester.Key(0, ui.KeyEscape)
	if !draft.open.Peek() || draft.clipEditor == nil || c.help.Peek() || !tester.Focused("Clip shortcuts") {
		t.Fatal("help escaped into the share editor")
	}
	clickShare(t, tester, "Finish clip")
	until(t, posted, func() bool { tester.Frame(); return !draft.rendering && draft.clipEditor == nil })
	if draft.clipStart != c.start || draft.clipEnd != c.end || draft.onlineRevision != 1 {
		t.Fatal("the editor did not commit exactly once")
	}
	if draft.clipEnd < 125*time.Second || draft.clipEnd > 135*time.Second {
		t.Fatalf("dragged end = %v", draft.clipEnd)
	}
	if a.onlineLinkMatchesDraft(draft) {
		t.Fatal("previous link still matches changed clip bounds")
	}
	revision := draft.onlineRevision
	open()
	tester.Press(point(.5), 0)
	tester.Release(point(.5))
	clickShare(t, tester, "Finish clip")
	if draft.clipHead <= draft.clipStart || draft.clipHead >= draft.clipEnd {
		t.Fatalf("playhead = %v, outside (%v, %v)", draft.clipHead, draft.clipStart, draft.clipEnd)
	}
	if draft.onlineRevision != revision {
		t.Fatal("moving the playhead invalidated the current share")
	}
	metadata, err := a.onlineShareMetadata(draft)
	if err != nil || metadata.ClipStartMs != draft.clipStart.Milliseconds() || metadata.ClipEndMs != draft.clipEnd.Milliseconds() {
		t.Fatalf("published range %d–%d differs from preview %v–%v: %v", metadata.ClipStartMs, metadata.ClipEndMs, draft.clipStart, draft.clipEnd, err)
	}
}

// 拖动预览里的二维码会改写卡片位置，复位后成品回到模板默认角落。
func TestShareQRCodeDragAndReset(t *testing.T) {
	a := newTestApp()
	posted := posts(a)
	fake(a).lyrics = func(string) (*music.Lyrics, error) {
		return &music.Lyrics{LRC: "[00:01]First\n[00:05]Second"}, nil
	}
	track := song("shared", "Shared")
	track.URL = "https://example.com/song/shared"
	a.openShare(track)
	tester := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.shareDialog()
	}, 1200, 800)
	// 定位框用上一帧的图片布局换算，预览出现后再多画一帧才可拖动。
	until(t, posted, func() bool {
		tester.Frame()
		tester.Frame()
		_, ok := tester.Find("Move QR Code")
		return ok
	})
	draft := a.sharing
	before := draft.qrRect
	box, _ := tester.Find("Move QR Code")
	x, y := box.X+box.W/2, box.Y+box.H/2
	tester.Press(ui.Point{X: x, Y: y}, 0)
	tester.MoveTo(ui.Point{X: x - 40, Y: y - 40})
	tester.Release(ui.Point{X: x - 40, Y: y - 40})
	tester.Frame()
	if draft.qr == nil || !draft.qr.Set {
		t.Fatalf("dragging did not record a QR position: %+v", draft.qr)
	}
	until(t, posted, func() bool {
		tester.Frame()
		return draft.qrRectOK && draft.qrRect.Min.X < before.Min.X && draft.qrRect.Min.Y < before.Min.Y
	})
	tester.Frame()
	tester.Frame()
	// 预览里的定位框和导出 PNG 要在同一位置；Contain 的左右留白也必须算进去。
	imageBox, ok := tester.Find("Card Preview")
	if !ok {
		t.Fatal("missing preview image")
	}
	handle, ok := tester.Find("Move QR Code")
	if !ok {
		t.Fatal("missing QR handle after the drag")
	}
	scale := min(imageBox.W/1200, imageBox.H/1600)
	wantX := imageBox.X + (imageBox.W-1200*scale)/2 + float32(draft.qrRect.Min.X)*scale
	wantY := imageBox.Y + (imageBox.H-1600*scale)/2 + float32(draft.qrRect.Min.Y)*scale
	if math.Abs(float64(handle.X-wantX)) > 1.5 || math.Abs(float64(handle.Y-wantY)) > 1.5 {
		t.Fatalf("handle at %v,%v, exported QR maps to %v,%v", handle.X, handle.Y, wantX, wantY)
	}
	if got := decodeCardQR(t, draft.png); got != draft.track.URL {
		t.Fatalf("exported QR = %q, want %q", got, draft.track.URL)
	}
	if err := tester.Click("Reset QR Position"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool {
		tester.Frame()
		return draft.qr == nil && draft.qrRectOK && draft.qrRect == before
	})
}

// 列表分享另一首歌只操作分享草稿，所选文字不借用正在播放的歌词。
func TestShareMenuKeepsPlaybackAndCopiesSelection(t *testing.T) {
	var copied string
	previous := copyText
	copyText = func(text string) error { copied = text; return nil }
	defer func() { copyText = previous }()
	a := newTestApp()
	posted := posts(a)
	fake(a).lyrics = func(id string) (*music.Lyrics, error) {
		if id != "shared" {
			t.Errorf("lyrics requested for %q", id)
		}
		return &music.Lyrics{LRC: "[00:01]First\n[00:05]Second\n[00:09]Third", Translation: "[00:01]One\n[00:09]Three"}, nil
	}
	playing, shared := song("playing", "Playing"), song("shared", "Shared")
	a.pl.Cue([]music.Track{playing})
	a.pl.Hold(7 * time.Second)
	wasPlaying := a.pl.Playing()
	a.playlists["list"] = &music.Playlist{ID: "list", Tracks: []music.Track{shared}}
	a.route = route{page: pagePlaylist, src: "fake", id: "list"}
	tester := ui.NewTester(a.view, 1200, 800)
	tester.Frame()
	if err := tester.RightClick("Shared"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tester, "Share Card…"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); return tester.HasText("Third") })
	if err := tester.Click("Select lyric 3"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Copy Lyrics"); err != nil {
		t.Fatal(err)
	}
	if copied != "First\nOne\n…\nThird\nThree" {
		t.Fatalf("copied %q", copied)
	}
	if a.pl.Current().ID != "playing" || a.pl.Position() != 7*time.Second || a.pl.Playing() != wasPlaying {
		t.Fatal("sharing changed playback")
	}
}

// 分享列表里有译文时，即使只选了无译文的行，也应能关闭整张卡片的翻译。
func TestShareTranslationTogglesWithoutSelectingTranslatedLyrics(t *testing.T) {
	var copied string
	previous := copyText
	copyText = func(text string) error { copied = text; return nil }
	defer func() { copyText = previous }()
	a := newTestApp()
	posted := posts(a)
	fake(a).lyrics = func(string) (*music.Lyrics, error) {
		return &music.Lyrics{LRC: "[00:01]First\n[00:05]Second", Translation: "[00:05]Translated second"}, nil
	}
	a.openShare(song("shared", "Shared"))
	tester := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.shareDialog()
	}, 1200, 800)
	until(t, posted, func() bool { tester.Frame(); return tester.HasText("Translated second") })
	if !a.sharing.selected[0] || a.sharing.selected[1] {
		t.Fatal("the translated lyric must not be selected initially")
	}
	if err := tester.Click("Show Translation"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !a.settings.HideCardTranslation || tester.HasText("Translated second") {
		t.Fatal("could not hide an unselected lyric's translation")
	}
	if err := clickNPMore(tester, "Lyrics Display"); err != nil {
		t.Fatal(err)
	}
	clickSettingRole(t, tester, ui.RoleMenuItemCheckBox, "Show Translation")
	tester.Frame()
	if a.settings.HideCardTranslation || !tester.HasText("Translated second") {
		t.Fatal("the display menu did not turn card translation back on")
	}
	if err := tester.Click("Select lyric 2"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Show Translation"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Copy Lyrics"); err != nil {
		t.Fatal(err)
	}
	if copied != "First\nSecond" || a.settings.HidePlaybackTranslation {
		t.Fatalf("the card toggle affected playback choices or copied unexpected lyrics: %q", copied)
	}
}

// 取消和保存失败不改变目录，成功保存后才记住新目录并保留草稿。
func TestShareSaveRemembersOnlySuccessfulDirectory(t *testing.T) {
	a := newTestApp()
	posted := posts(a)
	a.settings.CardDirectory = "previous-directory"
	fake(a).lyrics = func(string) (*music.Lyrics, error) { return &music.Lyrics{}, nil }
	track := music.Track{ID: "empty", Source: "fake", Name: "An instrumental"}
	destination := ""
	previous := saveCardAs
	saveCardAs = func(*app, string, string) (string, error) { return destination, nil }
	defer func() { saveCardAs = previous }()
	tester := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.songMenu(&track, 22, a.pal.text)
		a.shareDialog()
	}, 1200, 800)
	tester.Frame()
	if err := tester.Click("More"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tester, "Share Card…"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); _, ok := tester.Find("Card Preview"); return ok })
	directory := t.TempDir()
	for _, scenario := range []struct{ path, status, directory string }{
		{"", "Save canceled", "previous-directory"},
		{filepath.Join(directory, "missing", "card.png"), "Could not save image", "previous-directory"},
		{filepath.Join(directory, "card.png"), "Image saved", directory},
	} {
		destination = scenario.path
		if err := tester.Click("Save PNG"); err != nil {
			t.Fatal(err)
		}
		until(t, posted, func() bool { tester.Frame(); return tester.HasText(scenario.status) })
		if a.settings.CardDirectory != scenario.directory {
			t.Fatalf("directory %q, want %q", a.settings.CardDirectory, scenario.directory)
		}
	}
	data, err := os.ReadFile(filepath.Join(directory, "card.png"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if _, ok := tester.Find("Card Preview"); !ok {
		t.Fatal("saving discarded the card")
	}
}

// 图片复制失败后可重试，复制的确是当前尺寸的最终 PNG，草稿内容仍可继续使用。
func TestShareImageExportRetriesWithChosenSize(t *testing.T) {
	images := make(chan []byte, 2)
	previous := copyImage
	failed := false
	copyImage = func(data []byte) error {
		images <- data
		if !failed {
			failed = true
			return errors.New("clipboard unavailable")
		}
		return nil
	}
	defer func() { copyImage = previous }()
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	posted := posts(a)
	fake(a).lyrics = func(string) (*music.Lyrics, error) {
		return &music.Lyrics{LRC: "[00:01]First", Translation: "[00:01]One"}, nil
	}
	track := music.Track{ID: "shared", Source: "fake", Name: "Shared", URL: "https://example.com/song/1"}
	tester := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.songMenu(&track, 22, a.pal.text)
		a.shareDialog()
	}, 1200, 800)
	tester.Frame()
	if err := tester.Click("More"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tester, "Share Card…"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); _, ok := tester.Find("Card Preview"); return ok })
	clickShare(t, tester, "1:1")
	until(t, posted, func() bool { tester.Frame(); _, ok := tester.Find("Card Preview"); return ok })
	if err := tester.Click("Vinyl"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Show Translation"); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool { tester.Frame(); _, ok := tester.Find("Card Preview"); return ok })
	if !a.settings.HideCardTranslation {
		t.Fatal("card translation choice did not turn off")
	}
	for attempt := range 2 {
		if err := tester.Click("Copy Image"); err != nil {
			t.Fatal(err)
		}
		data := wait(t, images, "copied PNG")
		decoded, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if decoded.Bounds().Dx() != 1200 || decoded.Bounds().Dy() != 1200 {
			t.Fatal(decoded.Bounds())
		}
		message := "Image copied"
		if attempt == 0 {
			message = "Could not copy image"
		}
		until(t, posted, func() bool { tester.Frame(); return tester.HasText(message) })
	}
	if !tester.HasText("First") {
		t.Fatal("export discarded the selected lyrics")
	}
	data, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	var stored settings
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.CardTemplate != "vinyl" || !stored.CardSquare || !stored.HideCardTranslation {
		t.Fatalf("card choices did not persist: %+v", stored)
	}
}

// 同一首歌重新打开分享面板时接回原草稿，已生成的收听链接和后台任务都还在。
func TestReopenShareKeepsListenLink(t *testing.T) {
	a := newTestApp()
	track := music.Track{ID: "again", Source: "fake", Name: "Again", Duration: 12000}
	a.openShare(track)
	draft := a.sharing
	if draft == nil {
		t.Fatal("opening the share panel made no draft")
	}
	draft.onlineURL = "https://share.example/s/again"
	draft.status = T("Online link ready")
	draft.backgroundTask = a.newBackgroundTask("Again", T("Online Sharing"))

	a.openShare(track)
	if a.sharing != draft || a.sharing.onlineURL != "https://share.example/s/again" || !ensureSignal(&a.sharing.open).Peek() {
		t.Fatalf("reopening lost the draft or its link: %+v", a.sharing)
	}
	if task := a.sharing.backgroundTask; task == nil || task.removed {
		t.Fatal("reopening lost the background task")
	}
}

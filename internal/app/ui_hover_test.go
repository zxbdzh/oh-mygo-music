package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 指针停在下一首期间插队，预览要换成插入的歌，点击时才切歌。
func TestSkipHintFollowsQueue(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	a := newTestApp()
	posts(a)
	tracks := framesTracks(a)
	// Cue 直接保留切片；限制容量，避免原地插队把测试对照用的第二首也覆盖掉。
	a.pl.Cue(tracks[:3:3])
	a.pl.SetLyrics(nil)
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(true)
	settled(tt)
	point := barButtonBounds(t, tt, T("Next")).Center()
	tt.MoveTo(point)
	settled(tt)
	if !tt.HasText(tracks[1].Name) || a.pl.Current().ID != tracks[0].ID {
		t.Fatal("preview missing or started playback")
	}
	saveHoverFrame(t, tt, "skip-next")
	a.pl.PlayNext(tracks[5])
	settled(tt)
	if !tt.HasText(tracks[5].Name) || tt.HasText(tracks[1].Name) || a.pl.Current().ID != tracks[0].ID {
		t.Fatalf("inserted track not reflected: current=%s texts=%q", a.pl.Current().ID, tt.Texts())
	}
	tt.ClickAt(point)
	if a.pl.Current().ID != tracks[5].ID {
		t.Fatal("click did not play the previewed track")
	}
	tt.MoveTo(barButtonBounds(t, tt, T("Previous")).Center())
	settled(tt)
	if !tt.HasText(tracks[0].Name) {
		t.Fatal("previous did not preview the original song")
	}
	saveHoverFrame(t, tt, "skip-previous")
}

// 快速扫过红心不展开歌单，停留后可用 Esc 单独收起，切到相邻播控不残留预览。
func TestHoverPreviewDismissal(t *testing.T) {
	a := heartTestPlayer()
	posts(a)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	heart := find(t, tt, T("Unlike")).Center()
	tt.MoveTo(heart)
	tt.Advance(150 * time.Millisecond)
	if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); ok {
		t.Fatal("扫过时过早展开歌单")
	}
	tt.Advance(300 * time.Millisecond)
	if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); !ok {
		t.Fatal("停稳后没有显示歌单预览")
	}
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); ok || !a.liked["2"] {
		t.Fatal("Esc 未收起预览或改变了喜欢状态")
	}
	tt.MoveTo(find(t, tt, T("Next")).Center())
	settled(tt)
	if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); !ok {
		t.Fatal("切到下一首按钮后没有操作提示")
	}
	saveHoverFrame(t, tt, "hover-next")
	tt.MoveTo(heart)
	settled(tt)
	saveHoverFrame(t, tt, "hover-heart-light")
}

// 窄窗检查首页长标题、底栏音量读数与进度预览是否贴边或遮挡操作。
func TestHoverPlayerFrames(t *testing.T) {
	dir := framesDir(t)
	a := heartTestPlayer()
	posts(a)
	tr := a.pl.Current()
	tr.Name = "穿过山谷的列车与沿途没有名字的车站 · Live at the Winter Music Festival"
	a.pl.SetLyrics(lyrics.Build("[00:00.00]穿过山谷的列车", ""))
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(true)
	settled(tt)
	for _, item := range []struct{ label, file string }{
		{tr.Name, "title"}, {T("Volume"), "volume"}, {T("Progress"), "progress"},
	} {
		tt.MoveTo(find(t, tt, item.label).Center())
		settled(tt)
		saveFrame(t, dir, "hover-"+item.file+".png", tt.Image())
	}
}

// 播放页悬停底栏小封面只出文字提示；曾有一张大卡被挪到右侧盖住封面和标题。
func TestNPHoverCardStaysBesidePointer(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	a := newTestApp()
	posts(a)
	tracks := framesTracks(a)
	a.pl.Cue(tracks[:3:3])
	a.pl.SetLyrics(lyrics.Build("[00:00.00]穿过山谷的列车\n[00:10.00]第二句歌词\n[00:20.00]第三句歌词", ""))
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 1400, 700)
	tt.SetDark(true)
	settled(tt)
	// 封面和歌名共用同一个标签，按尺寸只取底栏里 48 宽的封面按钮。
	var cover ui.Rect
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton && n.Bounds.W >= 44 && n.Bounds.W <= 52 && n.Bounds.Y > 600 {
			cover = n.Bounds
		}
	}
	if cover.W == 0 {
		t.Fatal("底栏没有小封面按钮")
	}
	tt.MoveTo(cover.Center())
	settled(tt)
	tip, ok := tt.AccessByRole(ui.RoleTooltip, "")
	if !ok {
		t.Fatal("悬停小封面没有提示")
	}
	if tip.Bounds.H > 60 {
		t.Fatalf("小封面仍出卡片：%v", tip.Bounds)
	}
}

// 悬停进入和离开必须更新常驻叠层，不能停在首次构建时的透明度。
func TestFadeLayerFollowsHover(t *testing.T) {
	hot := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(160), s.Height(100), s.Background(s.RGB(255, 255, 255))).Children(func() {
			ui.ButtonBase().Label("row").Style(s.Width(100), s.Height(40)).OnHover(hot.Set).Children(func() {
				fadeLayer(s.RGB(255, 0, 0), hot.Get, 0)
			})
		})
	}, 160, 100)
	tt.MoveTo(ui.Point{X: 150, Y: 90})
	tt.Advance(time.Second)
	if tt.Image().RGBAAt(30, 20).G != 255 {
		t.Fatal("未悬停时叠层仍覆盖底色")
	}
	if err := tt.Hover("row"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if tt.Image().RGBAAt(30, 20).G != 0 {
		t.Fatal("悬停后叠层没有显示")
	}
	saveHoverFrame(t, tt, "layer-hover")
	tt.MoveTo(ui.Point{X: 150, Y: 90})
	tt.Advance(time.Second)
	if tt.Image().RGBAAt(30, 20).G != 255 {
		t.Fatal("移出后叠层没有消失")
	}
}

// 卡片悬停显示播放按钮，点击仍有效，离开卡片后按钮再次隐藏。
func TestCoverPlayLookFollowsCardHover(t *testing.T) {
	hot := ui.NewSignal(false)
	clicks := 0
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(180), s.Height(130), s.Background(s.RGB(255, 255, 255))).Children(func() {
			ui.Box().Style(s.Width(120), s.Height(90)).OnHover(hot.Set).Children(func() {
				b := ui.ButtonBase().Label("play").Style(s.Position(s.Absolute), s.Left(70), s.Top(40),
					s.Width(30), s.Height(30), s.Background(s.RGB(255, 0, 0))).OnClick(func() { clicks++ })
				coverPlayLook(b, hot.Get)
			})
		})
	}, 180, 130)
	tt.MoveTo(ui.Point{X: 170, Y: 120})
	tt.Advance(2 * time.Second)
	if tt.Image().RGBAAt(85, 55).G != 255 {
		t.Fatal("未悬停卡片时播放按钮没有隐藏")
	}
	tt.MoveTo(ui.Point{X: 10, Y: 10})
	tt.Advance(2 * time.Second)
	if tt.Image().RGBAAt(85, 55).G != 0 {
		t.Fatal("悬停卡片后播放按钮没有显示")
	}
	if err := tt.Click("play"); err != nil {
		t.Fatal(err)
	}
	if clicks != 1 {
		t.Fatalf("播放回调次数 = %d，期望 1", clicks)
	}
	saveHoverFrame(t, tt, "cover-play-hover")
	tt.MoveTo(ui.Point{X: 170, Y: 120})
	tt.Advance(2 * time.Second)
	if tt.Image().RGBAAt(85, 55).G != 255 {
		t.Fatal("离开卡片后播放按钮没有隐藏")
	}
}

// 键盘可单独选中封面的播放键，回车只播放，Shift+Tab 返回卡片后才进入详情。
func TestCoverCardKeyboardPlay(t *testing.T) {
	a := newTestApp()
	tr := framesTracks(a)[0]
	played, opened := 0, 0
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(228), s.Padding(16), s.Background(s.RGB(245, 245, 245))).Children(func() {
			a.coverCard(tr.Name, tr.Album.ImageURL, tr.ArtistNames(), func() { played++ }).OnClick(func() { opened++ })
		})
	}, 228, 290)
	tt.MoveTo(ui.Point{X: 224, Y: 285})
	settled(tt)
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyTab)
	settled(tt)
	if !tt.Focused(T("Play")) {
		t.Fatal("Tab skipped the cover's play action")
	}
	saveHoverFrame(t, tt, "cover-keyboard")
	tt.Key(0, ui.KeyEnter)
	if played != 1 || opened != 0 {
		t.Fatalf("play button fired play %d, open %d", played, opened)
	}
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Key(0, ui.KeyEnter)
	if played != 1 || opened != 1 {
		t.Fatalf("cover fired play %d, open %d", played, opened)
	}
}

// 排名行只缩进内容，不移动命中区，指针停在左边缘不能造成悬停闪烁。
func TestStatsRankHoverKeepsHitRegion(t *testing.T) {
	var row, content ui.Element
	clicks := 0
	tt := ui.NewTester(func() {
		row = ui.Row().Label("rank").Style(s.Width(100), s.Height(40)).OnClick(func() { clicks++ })
		statsRankHover(row, s.RGB(220, 220, 220))
		row.Children(func() {
			content = ui.Box().Style(s.Width(20), s.Height(20), s.Background(s.RGB(255, 0, 0)))
		})
	}, 160, 100)
	tt.MoveTo(ui.Point{X: 150, Y: 90})
	tt.Frame()
	before := row.Bounds()
	tt.MoveTo(ui.Point{X: 1, Y: 20})
	tt.Advance(time.Second)
	if row.Bounds() != before {
		t.Fatal("悬停移动了排名行的命中区")
	}
	if x := content.Bounds().X; x < 2.9 || x > 3.1 {
		t.Fatalf("悬停后内容缩进 = %g，期望 3", x)
	}
	tt.ClickAt(ui.Point{X: 1, Y: 20})
	if clicks != 1 {
		t.Fatal("悬停缩进后原命中区左边缘无法点击")
	}
	tt.MoveTo(ui.Point{X: 150, Y: 90})
	tt.Advance(time.Second)
	if x := content.Bounds().X; x < -0.1 || x > 0.1 {
		t.Fatalf("移出后内容缩进 = %g，期望 0", x)
	}
}

func saveHoverFrame(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, tt.Image())
	closeErr := f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}

// 歌词页上方的歌单面板里，行提示必须留在行旁；曾被整块挪到窗口右边缘。
func TestDialogHintStaysBesideItsRow(t *testing.T) {
	a := editTestApp()
	a.mine = append(a.mine, music.Playlist{ID: "12", Name: "燃曲", Mine: true})
	for _, pl := range a.mine[1:] {
		a.playlists[pl.ID] = &pl
	}
	a.pl.Cue(a.playlists["10"].Tracks)
	a.pl.SetLyrics(lyrics.Build("[00:00.00]穿过山谷的列车\n[00:10.00]第二句歌词\n[00:20.00]第三句歌词", ""))
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 1920, 1044)
	tt.SetDark(true)
	settled(tt)
	a.openPlaylistPick(a.library, "", a.playlists["10"].Tracks[1])
	tt.Frame()
	settled(tt)
	row, ok := tt.Find("燃曲")
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.MoveTo(row.Center())
	settled(tt)
	tip, ok := tt.AccessByRole(ui.RoleTooltip, "")
	if !ok {
		t.Fatal("悬停歌单行没有提示")
	}
	if tip.Bounds.X > row.X+row.W || tip.Bounds.X+tip.Bounds.W < row.X {
		t.Fatalf("提示离开了所在行：tip %v row %v", tip.Bounds, row)
	}
	saveHoverFrame(t, tt, "hover-playlist-row")
}

// 音源菜单里换行提示不卡在菜单上，平台账号信息不同时卡片顶部也不跳。
func TestSourceMenuHintSwitchesWithoutBlanks(t *testing.T) {
	a := newTestApp()
	_, lib := addOther(a)
	lib.account = &music.Account{ID: "listener", Name: "Listener"}
	lib.health.accountAt = time.Date(2026, 12, 30, 15, 30, 0, 0, time.Local)
	lib.health.last.at = lib.health.accountAt
	tr := framesTracks(a)[0]
	tr.Source = lib.id
	lib.recent = []music.Track{tr}
	a.recentAt = map[trackKey]time.Time{{lib.id, tr.ID}: lib.health.accountAt}

	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if err := tt.Click(T("Switch Music Source")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	first, second := find(t, tt, a.name()), find(t, tt, lib.name())
	tt.MoveTo(first.Center())
	settled(tt)
	if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); !ok {
		t.Fatal("悬停第一行没有提示")
	}
	outside := ui.Point{X: 850, Y: 550}
	tt.MoveTo(outside)
	settled(tt)
	firstBox := a.previewFlow.box

	// 重入第一行后直接切到第二行，确认相邻卡片在换内容时顶部位置不变。
	tt.MoveTo(first.Center())
	settled(tt)
	tt.MoveTo(second.Center())
	for range 12 {
		if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); !ok {
			t.Fatal("换行时提示整块消失了")
		}
		// 落位前不能先画在菜单上：行内文字右侧的空白处应仍是菜单底色。
		if p := tt.Image().RGBAAt(int(first.X+first.W+20), int(first.Y+first.H/2)); p.R < 90 && p.G < 90 && p.B < 90 {
			t.Fatal("提示在落位前压在了菜单上")
		}
		tt.Advance(16 * time.Millisecond)
	}
	settled(tt)
	saveHoverFrame(t, tt, "hover-source-row-height")
	tt.MoveTo(outside)
	settled(tt)
	secondBox := a.previewFlow.box
	if firstBox.H == secondBox.H {
		t.Fatalf("测试没有覆盖不同高度：first=%v second=%v", firstBox, secondBox)
	}
	if abs32(firstBox.Y-secondBox.Y) > 1 {
		t.Fatalf("内容高度变化移动了卡片顶部：first=%v second=%v", firstBox, secondBox)
	}
	saveHoverFrame(t, tt, "hover-source-row")
}

// 快速移向无关目标时详情仍要保持隐藏：只有紧邻的目标之间才直接换内容。
func TestHintStaysSuppressedForUnrelatedTarget(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	a.route = route{page: pageHome, src: a.id}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	next := barButtonBounds(t, tt, T("Next")).Center()
	captureHint(t, tt, next, "unrelated-before")
	tt.MoveTo(ui.Point{X: next.X - 12, Y: next.Y})
	// MoveTo 自带一帧（16ms），两次移动之间不再额外推进时钟。
	tt.MoveTo(barButtonBounds(t, tt, T("Queue")).Center())
	tt.Frame()
	if !a.intent.busy.Peek() || tt.HasText(tracks[2].Name) {
		t.Fatalf("fast move to an unrelated target drew its details: busy=%v", a.intent.busy.Peek())
	}
	settled(tt)
	if a.intent.busy.Peek() || !tt.HasText(tracks[2].Name) {
		t.Fatal("stayed hidden after resting")
	}
}

// 紧邻切换的豁免只在切换窗口内有效：停稳后在同一锚点上快速移动，这张提示仍要整块收起。
func TestNeighbourHintExemptionExpires(t *testing.T) {
	a, _ := extraHintPlayer(t)
	a.route = route{page: pageHome, src: a.id}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	previous, play := barButtonBounds(t, tt, T("Previous")), barButtonBounds(t, tt, T("Play/Pause"))
	if gap := play.X - (previous.X + previous.W); gap < 0 || gap > hintNeighbourGap {
		t.Fatalf("测试没有覆盖紧邻按钮：gap=%v", gap)
	}
	tt.MoveTo(previous.Center())
	settled(tt)
	if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); !ok {
		t.Fatal("悬停上一首没有提示")
	}
	tt.MoveTo(play.Center())
	settled(tt)
	if !tt.HasText("Space") {
		t.Fatal("切到紧邻的播放键没有显示按键提示")
	}
	// 指针留在播放键上快速移动：豁免已经过期，提示必须收起。
	tt.MoveTo(ui.Point{X: play.Center().X - 12, Y: play.Center().Y})
	// MoveTo 自带一帧（16ms），两次移动之间不再额外推进时钟。
	tt.MoveTo(play.Center())
	tt.Frame()
	if !a.intent.busy.Peek() {
		t.Fatal("快速移动没有触发抑制")
	}
	if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); ok || tt.HasText("Space") {
		t.Fatal("豁免过期后提示仍没有收起")
	}
	settled(tt)
	if a.intent.busy.Peek() || !tt.HasText("Space") {
		t.Fatal("停稳后没有恢复提示")
	}
}

package app

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 从悬停工具条移到菜单末项时，歌词行失去悬停曾让整个菜单提前消失。
func TestLyricActionsMenuPointer(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("one", "Test song")})
	a.pl.SetLyrics(lyrics.Build("[00:01.00]First line\n[00:06.00]Second line\n[00:10.00]Third line", "[00:06.00]Translation"))
	a.pl.Hold(7 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	previous := copyText
	defer func() { copyText = previous }()
	var copied string
	copyText = func(value string) error { copied = value; return nil }
	if err := tt.Hover("Second line"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	clickShare(t, tt, "Lyric actions")
	items := menuNodes(tt)
	if len(items) == 0 {
		t.Fatal("lyric actions did not open the in-app menu")
	}
	for _, item := range items {
		tt.MoveTo(item.Bounds.Center())
		tt.Advance(300 * time.Millisecond)
		if !hasMenuItem(menuItems(tt), item.Name) {
			t.Fatalf("menu disappeared while moving to %q", item.Name)
		}
	}
	// 播放中跨越下一句的刷新时间，仍应操作最初选中的那一句。
	a.pl.Hold(11 * time.Second)
	tt.Advance(4 * time.Second)
	if err := chooseMenuItem(tt, "Copy with timestamp"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if copied != "[0:06] Second line" || a.pl.Position() != 11*time.Second || a.lyricAt != 2 {
		t.Fatalf("copied=%q, position=%v, following=%d", copied, a.pl.Position(), a.lyricAt)
	}
}

// 本地快捷复制按播放位置选句，右键只选指定的一句，且不影响未完成的编辑稿。
func TestQuickShareSelectsLyric(t *testing.T) {
	a := newTestApp()
	posted := posts(a)
	a.settings.ShareServerURL = ""
	tr := song("one", "Test song")
	tr.Source, tr.URL = "fake", "https://catalog.example/song/one"
	a.pl.Cue([]music.Track{tr})
	a.pl.SetLyrics(lyrics.Build("[00:01.00]First line\n[00:06.00]Second line\n[00:10.00]Third line", ""))
	a.pl.Hold(7 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	draft := &shareDraft{track: tr, open: ui.NewSignal(false), selected: map[int]bool{2: true}}
	a.sharing = draft
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	prev := copyImage
	defer func() { copyImage = prev }()
	copied := make(chan []byte, 2)
	copyImage = func(data []byte) error { copied <- data; return nil }
	check := func(index int) {
		t.Helper()
		until(t, posted, func() bool { tt.Frame(); return a.quickShare != nil && a.quickShare.status == "Image copied" })
		if len(a.quickShare.selected) != 1 || !a.quickShare.selected[index] || a.sharing != draft || !draft.selected[2] || len(a.backgroundTasks) != 0 {
			t.Fatalf("selection=%v, expected only %d and an untouched editor", a.quickShare.selected, index)
		}
		assertCardListeningQR(t, wait(t, copied, "lyric card"), tr.URL)
	}
	clickShare(t, tt, "Copy lyric card")
	check(1)
	previousText := copyText
	defer func() { copyText = previousText }()
	var copiedText string
	copyText = func(value string) error { copiedText = value; return nil }
	before, _ := tt.Find("First line")
	if err := tt.Hover("First line"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	clickShare(t, tt, "Copy Lyrics")
	if after, ok := tt.Find("First line"); !ok || after != before || copiedText != "First line" || a.pl.Position() != 7*time.Second {
		t.Fatalf("hover moved or sought the lyric: %v -> %v, text=%q, pos=%v", before, after, copiedText, a.pl.Position())
	}
	clickShare(t, tt, "Copy this lyric card")
	check(0)
	if err := tt.RightClick("First line"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Copy this lyric card"); err != nil {
		t.Fatal(err)
	}
	check(0)
	clickShare(t, tt, "Edit lyric card")
	if a.sharing != draft || !draft.open.Peek() || !draft.selected[2] {
		t.Fatal("editing a quick card overwrote the original draft")
	}
}

// 歌词加载晚于点击时，快捷草稿也要继续出图，不能跟着播放进度改选下一句。
func TestQuickShareSelectsLyricAfterLoading(t *testing.T) {
	a := newTestApp()
	posted := posts(a)
	a.settings.ShareServerURL = ""
	tr := song("one", "Loading")
	tr.Source = "fake"
	fake(a).lyrics = func(string) (*music.Lyrics, error) {
		return &music.Lyrics{LRC: "[00:01.00]First line\n[00:06.00]Second line"}, nil
	}
	a.pl.Cue([]music.Track{tr})
	a.pl.Hold(3 * time.Second)
	prev := copyImage
	defer func() { copyImage = prev }()
	var copies atomic.Int32
	copyImage = func([]byte) error { copies.Add(1); return nil }
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickShare(t, tt, "Copy lyric card")
	a.pl.Hold(8 * time.Second)
	until(t, posted, func() bool { tt.Frame(); return a.quickShare != nil && a.quickShare.status == "Image copied" })
	if !a.quickShare.selected[0] || copies.Load() != 1 {
		t.Fatalf("selection=%v, copies=%d", a.quickShare.selected, copies.Load())
	}
}

// 收听链接准备期间切到下一句，仍要等待用户第二次点击并复制原句的二维码。
func TestQuickShareOnlineWaitsForCopy(t *testing.T) {
	a, tt, posted, uploads := quickSharePlayer(t)
	prev := copyImage
	defer func() { copyImage = prev }()
	copied := make(chan []byte, 2)
	copyImage = func(data []byte) error { copied <- data; return nil }
	clickShare(t, tt, "Create Listen Link")
	a.pl.Hold(11 * time.Second)
	until(t, posted, func() bool { tt.Frame(); return a.quickShare != nil && a.shareImageReady(a.quickShare) })
	if _, total := a.backgroundTaskCounts(); total != 0 {
		t.Fatal("the same quick card also covered the lyrics")
	}
	if err := tt.Hover("Copy lyric card"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	if _, ok := tt.Find("Card Preview"); !ok {
		t.Fatal("hover did not show the finished image")
	}
	if len(copied) != 0 || !a.quickShare.selected[1] || a.backgroundTasksOpen {
		t.Fatal("publishing copied, changed selection, or covered the controls")
	}
	clickShare(t, tt, "Copy lyric card")
	until(t, posted, func() bool { tt.Frame(); return a.quickShare.status == "Image copied" })
	assertCardListeningQR(t, wait(t, copied, "online card"), "https://share.example/s/listening-1")
	if uploads.Load() != 1 || len(a.backgroundTasks) != 1 || len(copied) != 0 {
		t.Fatalf("uploads=%d, tasks=%d, extra copies=%d", uploads.Load(), len(a.backgroundTasks), len(copied))
	}
	a.nowPlaying.Set(false)
	settled(tt)
	if _, total := a.backgroundTaskCounts(); total != 1 {
		t.Fatal("quick card not recoverable after leaving the player")
	}
}

func quickSharePlayer(t *testing.T) (*app, *ui.Tester, chan func(), *atomic.Int32) {
	t.Helper()
	a, editor, posted, uploads := onlineCardOutputApp(t)
	until(t, posted, func() bool { editor.Frame(); return len(a.sharing.png) > 0 })
	a.sharing.closeSheet()
	a.sharing = nil
	tr := framesTracks(a)[0]
	tr.Duration = 12000
	tr.Name = "看得见的风"
	tr.Artists = []music.Artist{{ID: "1", Name: "拾光乐队"}}
	tr.Album.Name = "越过山谷"
	// 本地测试封面只有内存位图，不让分享另发网络请求。
	art := a.art.hold(sized(tr.Album.ImageURL, 1200))
	art.once.Do(func() { art.img = coverImage(a.pal.accent, a.pal.bg) })
	tr.URL = "https://catalog.example/song/one"
	a.pl.Cue([]music.Track{tr})
	a.pl.SetLyrics(lyrics.Build("[00:01.00]让风慢慢经过\n[00:06.00]你会听见远方\n[00:10.00]我们一起出发", ""))
	a.pl.Hold(7 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetDark(true)
	settled(tt)
	return a, tt, posted, uploads
}

// 对照在线卡片生成前后、窄窗和待播展开时的快捷操作位置。
func TestQuickShareFrame(t *testing.T) {
	dir := framesDir(t)
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(previous)
	a, tt, posted, _ := quickSharePlayer(t)
	saveFrame(t, dir, "quick-before.png", tt.Image())
	if err := tt.Hover("你会听见远方"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	saveFrame(t, dir, "lyric-hover.png", tt.Image())
	clickShare(t, tt, T("Lyric actions"))
	if err := tt.Hover(T("Copy with timestamp")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveFrame(t, dir, "lyric-menu.png", tt.Image())
	closeMenu(tt)
	clickShare(t, tt, T("Create Listen Link"))
	until(t, posted, func() bool { tt.Frame(); return a.quickShare != nil && a.shareImageReady(a.quickShare) })
	settled(tt)
	saveFrame(t, dir, "quick-ready.png", tt.Image())
	// 指针还停在刚才点击的位置，先移开，再对准按钮而非同名提示。
	tt.MoveTo(ui.Point{X: 20, Y: 300})
	button, ok := tt.AccessByRole(ui.RoleButton, T("Copy lyric card"))
	if !ok {
		t.Fatal("missing copy action")
	}
	tt.MoveTo(button.Bounds.Center())
	settled(tt)
	preview, ok := tt.Find(T("Card Preview"))
	if !ok || preview.H <= 0 || preview.Y < 0 || preview.Y+preview.H > button.Bounds.Y {
		t.Fatalf("preview %v must fit above copy button %v", preview, button.Bounds)
	}
	saveFrame(t, dir, "quick-preview.png", tt.Image())
	tt.MoveTo(ui.Point{X: 20, Y: 300})
	a.setNowPlayingDrawer(paneQueue)
	tt.Resize(880, 580)
	settled(tt)
	saveFrame(t, dir, "quick-drawer.png", tt.Image())
	a.nowPlaying.Set(false)
	a.open(route{page: pageSettings})
	tt.Resize(760, 600)
	settled(tt)
	saveFrame(t, dir, "quick-bar.png", tt.Image())
}

package app

import (
	"image"
	"image/draw"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
	"mygo-music/internal/plugin"
)

// 之前不同设置分类复用了同一个图标，导航时难以区分相邻的入口。
func TestSettingsNavIcons(t *testing.T) {
	a := newTestApp()
	a.globalShortcuts = newShortcutManager(completeShortcuts(nil), newFakeShortcutRegistrar(), a.globalShortcutAction)
	seen := make(map[*ui.SVG]string)
	for _, sec := range a.settingsSections(a.pal) {
		if sec.icon == nil {
			t.Errorf("%s has no navigation icon", sec.id)
		} else if other, ok := seen[sec.icon]; ok {
			t.Errorf("%s and %s share a navigation icon", other, sec.id)
		}
		seen[sec.icon] = sec.id
	}
}

// 用同一高度截取真实设置侧栏的深浅色画面，便于逐行检查小尺寸图形和选中态。
func TestSettingsNavIconsFrame(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.Language())
	i18n.SetLanguage(i18n.Chinese)
	const height = 880
	strip := image.NewRGBA(image.Rect(0, 0, narrowNavWidth*2, height))
	for i, page := range []string{"backup", "device-sync"} {
		a := newTestApp()
		a.globalShortcuts = newShortcutManager(completeShortcuts(nil), newFakeShortcutRegistrar(), a.globalShortcutAction)
		a.settingsPage = page
		a.settings.Accent = "rose"
		a.settings.AccentFollowsCover = false
		a.openSettings()
		tt := ui.NewTester(a.view, 1100, height+playerBarHeight)
		tt.SetDark(i == 0)
		settled(tt)
		frame := tt.Image()
		saveFrame(t, dir, "settings-"+page+".png", frame)
		draw.Draw(strip, image.Rect(i*narrowNavWidth, 0, (i+1)*narrowNavWidth, height), frame, image.Point{}, draw.Src)
	}
	saveFrame(t, dir, "settings-icons.png", strip)
}

// 设置分类和其他音源的详情都能直接回当前首页，后退仍可回到原页面。
func TestSettingsHomeNavigation(t *testing.T) {
	a, tracks := navigationApp()
	_, other := addOther(a)
	a.pl.Cue(tracks[:3])
	a.pl.Hold(37 * time.Second)
	a.openSettings()
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetTitleBar(ui.TitleBar{Height: buttonsHeight, Right: 138})
	settled(tt)
	// 顶栏新增入口后，搜索框在窄窗也要避开系统窗口按钮。
	if box, ok := tt.Find(T("Search Settings")); !ok || box.X+box.W > 880-138 {
		t.Fatalf("settings search outside usable title bar: %+v", box)
	}
	checkHome := func() {
		t.Helper()
		settled(tt)
		page := a.route
		clickShortcut(t, tt, T("Back to Home"))
		settled(tt)
		if a.route != (route{page: pageHome, src: "fake"}) || a.library == other {
			t.Fatalf("home from %+v opened %+v", page, a.route)
		}
		clickShortcut(t, tt, T("Back"))
		settled(tt)
		if a.route != page {
			t.Fatalf("back opened %+v, want %+v", a.route, page)
		}
	}
	// 收藏和歌单互通都启用时，窄窗需先滚动设置侧栏才能点到分享分类。
	tt.Scroll(ui.Point{X: 90, Y: 240}, 0, 180)
	settled(tt)
	clickShortcut(t, tt, T("AI and Online Sharing"))
	if a.route.page != pageSettings || a.route.id != "ai" {
		t.Fatalf("wrong settings category: %+v", a.route)
	}
	checkHome()
	a.openPluginDetails(other)
	checkHome()
	if !a.pl.Playing() || a.pl.Position() != 37*time.Second || len(a.pl.Queue()) != 3 || a.pl.Current().ID != tracks[0].ID {
		t.Fatal("returning home interrupted playback")
	}
}

// 设置分类走主窗口历史，详情返回时恢复搜索与滚动位置，继续输入不会失焦。
func TestSettingsRoutesRestoreSearchAndPosition(t *testing.T) {
	a := newTestApp()
	a.openSettings()
	tt := ui.NewTester(a.view, 1100, 760)
	settled(tt)
	clickShortcut(t, tt, T("Playback"))
	settled(tt)
	if a.route.page != pageSettings || a.route.id != "playback" {
		t.Fatalf("category route = %+v", a.route)
	}
	a.pageScroll.ScrollTo(0, 60)
	settled(tt)
	position := a.pageScroll
	clickShortcut(t, tt, T("Back"))
	settled(tt)
	tt.Key(ui.Cmd, ui.KeyBracketRight)
	settled(tt)
	if a.route.id != "playback" || a.pageScroll != position {
		t.Fatal("forward lost the category or its scroll state")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("fa")
	tt.Type("ke")
	settled(tt)
	if a.settingsQuery != "fake" || !tt.Focused(T("Search Settings")) {
		t.Fatal("search rebuild interrupted typing")
	}
	clickShortcut(t, tt, Tf("Manage %s", a.library.name()))
	settled(tt)
	if a.route.id != "source:fake" {
		t.Fatalf("source details = %+v", a.route)
	}
	clickShortcut(t, tt, T("Back"))
	settled(tt)
	if a.route.page != pageSettings || a.settingsQuery != "fake" {
		t.Fatal("source details lost the settings search on return")
	}
}

// 清空设置搜索后，历史记录应指向原分类，焦点仍在输入框中。
func TestSettingsClearSearch(t *testing.T) {
	a := newTestApp()
	a.open(route{page: pageSettings, id: "general"})
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	tt.Key(ui.Cmd, ui.KeyF)
	for _, esc := range []bool{false, true} {
		tt.Type("fake")
		settled(tt)
		if a.route.query != "fake" {
			t.Fatalf("typing did not reach the category: %+v", a.route)
		}
		if esc {
			tt.Key(0, ui.KeyEscape)
		} else {
			clickShortcut(t, tt, T("Clear Search"))
		}
		settled(tt)
		if a.settingsQuery != "" || a.route.query != "" || a.route.id != "general" || !tt.Focused(T("Search Settings")) {
			t.Fatalf("clear (escape=%v) lost the category or focus: %+v", esc, a.route)
		}
	}
}

// 切换主题和语言会重建主视图，返回时应保留歌单位置、播放进度和队列。
func TestSettingsReturnToPlayingPlaylist(t *testing.T) {
	defer i18n.SetLanguage(i18n.Language())
	a, tracks := navigationApp()
	a.pl.Cue(tracks[:3])
	a.pl.Hold(37 * time.Second)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	before := scrollNavigation(t, tt, tracks)
	a.openSettings()
	settled(tt)
	theme := mygo.Theme.Source()
	defer onMainThread(func() { mygo.Theme.SetSource(theme) })
	var err error
	onMainThread(func() { err = tt.Click(T("Dark")) })
	if err != nil {
		t.Fatal(err)
	}
	tt.SetDark(true)
	settled(tt)
	if a.settings.Appearance != "dark" || !a.pal.dark {
		t.Fatal("theme change did not reach the main window")
	}
	onMainThread(func() { a.setLanguage(i18n.Chinese) })
	settled(tt)
	clickShortcut(t, tt, T("Sources and Plugins"))
	clickShortcut(t, tt, Tf("Manage %s", a.library.name()))
	for range 3 {
		clickShortcut(t, tt, T("Back"))
	}
	settled(tt)
	after, ok := tt.Find(tracks[20].Name)
	if !ok || after.Y < before.Y-2 || after.Y > before.Y+2 {
		t.Fatalf("playlist moved from %+v to %+v", before, after)
	}
	if !a.pl.Playing() || a.pl.Position() != 37*time.Second || len(a.pl.Queue()) != 3 || a.pl.Current().ID != tracks[0].ID {
		t.Fatal("settings interrupted playback")
	}
}

// 音源筛选只保留匹配项，搜索账号后仍能连续输入并管理对应音源。
func TestSettingsFiltersAndAccountSearch(t *testing.T) {
	a := newTestApp()
	_, other := addOther(a)
	other.account = &music.Account{ID: "two", Name: "Listener"}
	a.settings.PluginUpdates = map[string]string{other.id: "2.0"}
	a.openPlugins()
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickShortcut(t, tt, Tf("Needs Attention %d", 1))
	if _, visible := tt.Find(Tf("Manage %s", other.name())); visible {
		t.Fatal("healthy source matched the attention filter")
	}
	clickShortcut(t, tt, Tf("Updates %d", 1))
	clickShortcut(t, tt, Tf("Manage %s", other.name()))
	if a.route.id != sourcePrefix+other.id || a.library == other {
		t.Fatal("managing a source changed playback source")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("li")
	tt.Type("stener")
	settled(tt)
	if a.settingsQuery != "listener" || !tt.Focused(T("Search Settings")) {
		t.Fatalf("source search interrupted: %q", a.settingsQuery)
	}
	clickShortcut(t, tt, Tf("Manage %s", other.name()))
	if a.route.id != sourcePrefix+other.id {
		t.Fatal("account search managed the wrong source")
	}
}

// 搜「B站」时三个用途都能操作，复用和停止复用仅影响 MV，旧版还会显示上一次的按钮。
func TestSettingsBilibiliAccountActions(t *testing.T) {
	defer i18n.SetLanguage(i18n.Language())
	i18n.SetLanguage(i18n.Chinese)
	withPluginData(t, `{"cookie":"SESSDATA=synthetic"}`)
	a := newTestApp()
	src := addFake(a, newFakeSource("bilibili"))
	src.account = &music.Account{ID: "music", Name: "Listener"}
	a.settings.UploadSignedIn = map[string]bool{"bilibili": true}
	a.mvPluginAvailable = true
	a.openSettings()
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("B站")
	settled(tt)
	clickShortcut(t, tt, T("Use the plugin's sign-in"))
	if !a.mvFromPlugin || !a.settings.MVUsePluginLogin {
		t.Fatal("MV did not reuse the music sign-in")
	}
	clickShortcut(t, tt, T("Stop using plugin login"))
	if a.mvFromPlugin || a.mvCredential != "" || a.settings.MVUsePluginLogin || src.account == nil || !a.settings.UploadSignedIn["bilibili"] {
		t.Fatal("stopping MV sign-in affected another account")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Bilibili")
	settled(tt)
	old := uploadSignedInFunc
	uploadSignedInFunc = func(platform string) (bool, error) { return false, nil }
	defer func() { uploadSignedInFunc = old }()
	ch := posts(a)
	clickSettingRole(t, tt, ui.RoleButton, T("Check"))
	until(t, ch, func() bool { return !a.settings.UploadSignedIn["bilibili"] })
	settled(tt)
	clickShortcut(t, tt, Tf("Manage %s", src.name()))
	if a.route.id != sourcePrefix+src.id || src.account == nil || !a.mvPluginAvailable {
		t.Fatal("music account or MV reuse entry lost after checking upload")
	}
}

// 内嵌设置与添加音源在桌面和紧凑宽度留出整窗底栏。
func TestSettingsV2Frames(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.Language())
	i18n.SetLanguage(i18n.Chinese)
	for _, size := range []struct {
		name string
		w, h float32
	}{{"desktop", 1180, 780}, {"compact", 880, 580}} {
		a := newTestApp()
		a.globalShortcuts = newShortcutManager(completeShortcuts(nil), newFakeShortcutRegistrar(), a.globalShortcutAction)
		a.account = &music.Account{ID: "one", Name: "Listener"}
		a.accountFailed = true
		a.settings.PluginUpdates = map[string]string{"fake": "1.2.0"}
		if size.name == "compact" {
			a.settings.Appearance = "light"
		}
		src := &guardedSource{fakeSource: newFakeSource("Radio")}
		src.perms.Process = plugin.Programs{"helper"}
		src.perms.Network = []string{"music.example.test"}
		lib := addFake(a, src)
		a.openSettings()
		tt := ui.NewTester(a.view, size.w, size.h)
		tt.SetDark(size.w == 1180)
		settled(tt)
		saveFrame(t, dir, "settings-v2-"+size.name+".png", tt.Image())
		clickShortcut(t, tt, T("Downloads and Storage"))
		settled(tt)
		saveFrame(t, dir, "download-settings-v2-"+size.name+".png", tt.Image())
		clickShortcut(t, tt, T("Sources and Plugins"))
		settled(tt)
		saveFrame(t, dir, "sources-v2-"+size.name+".png", tt.Image())
		clickShortcut(t, tt, Tf("Manage %s", lib.name()))
		settled(tt)
		saveFrame(t, dir, "source-details-v2-"+size.name+".png", tt.Image())
		clickShortcut(t, tt, T("Back"))
		clickShortcut(t, tt, T("Add Source"))
		settled(tt)
		saveFrame(t, dir, "add-source-v2-"+size.name+".png", tt.Image())

		bili := addFake(a, newFakeSource("bilibili"))
		bili.account = &music.Account{ID: "music", Name: "Listener"}
		a.mvCredential, a.mvFromPlugin = "SESSDATA=synthetic", true
		a.settings.UploadSignedIn = map[string]bool{"bilibili": true}
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Type("B站")
		settled(tt)
		saveFrame(t, dir, "account-search-v2-"+size.name+".png", tt.Image())
	}
}

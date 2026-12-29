package app

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// patternedCover 生成带高光白块与几何图案的封面图，用于检验清晰封面沉浸背景下的文字对比度。
func patternedCover() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 480, 480))
	for y := range 480 {
		for x := range 480 {
			// 高对比明暗分区：右侧偏亮白光斑，左下部偏深蓝紫，模拟极端明暗封面。
			r := uint8(60 + 185*x/480)
			g := uint8(95 + 145*y/480)
			b := uint8(165 + 80*(480-y)/480)
			if x > 260 && y > 100 && y < 320 {
				r, g, b = 242, 240, 234
			}
			if (x-140)*(x-140)+(y-160)*(y-160) < 95*95 {
				r, g, b = 235, 118, 92
			}
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	return img
}

// 带文字的开关整行可点，拖出取消不保存，键盘切换和读屏状态始终一致。
func TestGlassSwitchInput(t *testing.T) {
	var enabled bool
	saves := 0
	tt := ui.NewTester(func() {
		switchSetting(&enabled, "Overlay", func() { saves++ })
	}, 220, 90)
	settled(tt)
	control, ok := tt.AccessByRole(ui.RoleSwitch, "Overlay")
	if !ok {
		t.Fatal("missing switch")
	}
	r := control.Bounds
	label := ui.Point{X: r.X + r.W - 8, Y: r.Center().Y}
	tt.Press(label, 0)
	settled(tt)
	tt.Release(ui.Point{X: label.X, Y: r.Y + r.H + 20})
	if enabled || saves != 0 {
		t.Fatal("dragging away saved the switch")
	}
	tt.ClickAt(label)
	settled(tt)
	if node, ok := tt.AccessByRole(ui.RoleSwitch, "Overlay"); !ok || !node.Checked || !enabled || saves != 1 {
		t.Fatalf("label click: checked=%v, enabled=%v, saves=%d", node.Checked, enabled, saves)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true, HighContrast: true})
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if node, ok := tt.AccessByRole(ui.RoleSwitch, "Overlay"); !ok || node.Checked || enabled || saves != 2 {
		t.Fatalf("keyboard toggle: checked=%v, enabled=%v, saves=%d", node.Checked, enabled, saves)
	}
}

// 在开关上来回拖动时不会写入中间值，松手回到原侧也不会触发保存。
func TestGlassSwitchDragCommitsOnce(t *testing.T) {
	enabled, saves := false, 0
	tt := ui.NewTester(func() {
		switchSetting(&enabled, "", func() { saves++ }).Label("Switch")
	}, 160, 80)
	settled(tt)
	r, ok := tt.Find("Switch")
	if !ok {
		t.Fatal("switch not found")
	}
	left, right := r.Center(), r.Center()
	left.X, right.X = r.X+8, r.X+r.W-8
	tt.Press(left, 0)
	tt.MoveTo(r.Center())
	settled(tt)
	if enabled || saves != 0 || tt.FrameRequested() {
		t.Fatal("drag wrote the preview or kept requesting frames")
	}
	tt.MoveTo(right)
	tt.MoveTo(left)
	tt.Release(left)
	if enabled || saves != 0 {
		t.Fatal("dragging back toggled the switch")
	}
	tt.Press(left, 0)
	tt.MoveTo(right)
	tt.Release(right)
	settled(tt)
	if !enabled || saves != 1 {
		t.Fatalf("switch after release = %v, saves = %d", enabled, saves)
	}
	tt.Press(right, 0)
	tt.MoveTo(left)
	tt.Release(ui.Point{X: left.X, Y: r.Y + r.H + 12})
	tt.Key(0, ui.KeySpace)
	if enabled || saves != 2 {
		t.Fatal("cancelled drag interfered with keyboard activation")
	}
}

// 浏览页封面氛围与正在播放页背景使用独立缓存，切歌或打开关闭播放页不能互相踩踏且静止零帧。
func TestBrowseAndNowPlayingBackdropsStayIsolatedAndIdle(t *testing.T) {
	a := newTestApp()
	first := song("1", "迷星叫", "MyGO!!!!!")
	first.Album.ImageURL = "cover-first"
	second := song("2", "春日影", "CRYCHIC")
	second.Album.ImageURL = "cover-second"
	plain := song("3", "无封面曲目", "Local")

	giveCover(a, "cover-first", coverImage(s.RGB(42, 118, 134), s.RGB(210, 178, 120)))
	giveCover(a, "cover-second", patternedCover())
	a.pl.Cue([]music.Track{first, second, plain})
	a.pl.Hold(10 * time.Second)

	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	if a.browseBackdrop.art == nil || a.readingBackdrop.art != nil {
		t.Fatalf("unexpected initial backdrop caches: browse=%v nowPlaying=%v", a.browseBackdrop.art != nil, a.readingBackdrop.art != nil)
	}
	browseFirst := a.browseBackdrop.art

	// 打开正在播放页并切换到下一首：播放页应建立独立画布。
	a.nowPlaying.Set(true)
	settled(tt)
	if a.readingBackdrop.art == nil {
		t.Fatal("now playing backdrop was not initialized")
	}
	a.pl.Next()
	tt.Frame()
	if a.readingBackdrop.before == nil {
		t.Fatal("now playing did not fade between covers")
	}
	tt.Advance(backdropFade + 100*time.Millisecond)
	tt.Frame()
	if a.readingBackdrop.before != nil {
		t.Fatal("now playing fade did not settle")
	}

	// 关闭正在播放页回到浏览页：浏览页独立刷新为第二首封面并在过渡后静止。
	a.nowPlaying.Set(false)
	settled(tt)
	if a.browseBackdrop.art == nil || a.browseBackdrop.art == browseFirst {
		t.Fatal("browse backdrop did not update independently to second cover")
	}
	if a.browseBackdrop.before != nil {
		t.Fatal("browse backdrop did not finish fading")
	}
	if n := framesAt(a, tt, 10*time.Second); n > 1 {
		t.Fatalf("browse page with cover wash requested %d frames while paused/held", n)
	}

	// 切到无封面歌曲时，浏览页氛围应主动清空回纯底色，不残留上一首带封面的氛围。
	a.pl.Next()
	settled(tt)
	if a.browseBackdrop.art != nil || a.browseBackdrop.before != nil {
		t.Fatalf("expected browse backdrop to clear on coverless track, got art=%v before=%v", a.browseBackdrop.art != nil, a.browseBackdrop.before != nil)
	}
}

// 关闭透明效果时，模糊层不能盖掉播放页自己的底色：舞台和普通播放页始终是深色。
func TestNowPlayingBackgroundKeepsItsOwnColorWithoutTransparency(t *testing.T) {
	a, tester, _ := playingApp()
	a.nowPlaying.Set(true)
	a.pl.PauseForSleep(nil)
	tester.SetPreferences(ui.Preferences{ReduceTransparency: true})
	for _, tab := range []struct {
		name string
		pane int
	}{{"Lyrics", paneLyrics}, {"Stage", paneStage}} {
		for _, dark := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/dark=%v", tab.name, dark), func(t *testing.T) {
				tester.SetDark(dark)
				a.npPane.Set(tab.pane)
				settled(tester)
				// 采样避开封面、歌词和控件，落在原先变白的背景区域。
				background := tester.Image().RGBAAt(1100, 300)
				if background.R >= 160 || background.G >= 160 || background.B >= 160 {
					t.Fatalf("background is too light behind white text: %v", background)
				}
			})
		}
	}
}

// 在播放期间更换强调色，切换明暗或重开应用时仍跟随所选色系，且不改变队列和进度。
func TestAccentSwitchKeepsPlayback(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settingsPage = "general"
	a.pl.Cue([]music.Track{song("1", "Current"), song("2", "Next")})
	a.pl.Hold(37 * time.Second)
	a.openSettings()
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(false)
	settled(tt)
	before := a.themes[0].Accent
	// 悬停选项把强调色推到了小窗首屏下方，先滚动设置内容区。
	tt.Scroll(ui.Point{X: 470, Y: 270}, 0, 230)
	settled(tt)
	clickShortcut(t, tt, T("Jade"))
	settled(tt)
	if a.themes[0].Accent == before || a.themes[0].Accent != a.settings.accentPreset().light {
		t.Fatal("light accent did not update")
	}
	tt.SetDark(true)
	settled(tt)
	if a.themes[1].Accent != a.settings.accentPreset().dark || a.themes[1].Accent == darkPalette.accent {
		t.Fatal("dark mode lost the chosen accent")
	}
	if a.route.page != pageSettings || a.pl.Position() != 37*time.Second || a.pl.Current().ID != "1" || len(a.pl.Queue()) != 2 {
		t.Fatal("switching accent interrupted playback or left settings")
	}
	saved, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	restored := newTestApp()
	if err := json.Unmarshal(saved, &restored.settings); err != nil {
		t.Fatal(err)
	}
	next := ui.NewTester(restored.view, 880, 580)
	next.SetDark(true)
	settled(next)
	if restored.themes[1].Accent != a.themes[1].Accent {
		t.Fatal("restart lost the chosen color")
	}
}

// 关闭新背景会更新两处视图，重启时仍按保存的选择显示。
func TestCoverBackdropSwitchUpdatesViewsAndSurvivesRestart(t *testing.T) {
	a := newTestApp()
	if err := json.Unmarshal([]byte(`{"volume":0.5}`), &a.settings); err != nil {
		t.Fatal(err)
	}
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	track := song("1", "Cover song")
	track.Album.ImageURL = "cover:backdrop-setting"
	giveCover(a, track.Album.ImageURL, patternedCover())
	a.pl.Cue([]music.Track{track})

	main := ui.NewTester(a.view, 980, 680)
	main.SetPreferences(ui.Preferences{ReduceMotion: true})
	toggleNowPlaying := func(open bool) {
		a.nowPlaying.Set(open)
		settled(main)
	}
	toggleNowPlaying(false)
	if a.browseBackdrop.art == nil {
		t.Fatal("an older settings file lost the browsing cover glow")
	}
	toggleNowPlaying(true)
	if a.readingBackdrop.art == nil {
		t.Fatal("an older settings file lost the full cover background")
	}

	a.settingsPage = "general"
	prefs := ui.NewTester(a.settingsView, 900, 900)
	settled(prefs)
	clickSettingRole(t, prefs, ui.RoleSwitch, T("Cover Backdrop"))
	prefs.Frame()
	toggleNowPlaying(true)
	if a.readingBackdrop.art != nil || a.readingBackdrop.before != nil {
		t.Fatal("Now Playing kept the full cover after switching it off")
	}
	toggleNowPlaying(false)
	if a.browseBackdrop.art != nil || a.browseBackdrop.before != nil {
		t.Fatal("browsing kept a cover glow after switching it off")
	}
	saved, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	restored := defaultSettings()
	if err := json.Unmarshal(saved, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.CoverBackdrop {
		t.Fatal("the saved setting turned the cover background on again")
	}

	clickSettingRole(t, prefs, ui.RoleSwitch, T("Cover Backdrop"))
	prefs.Frame()
	toggleNowPlaying(false)
	if a.browseBackdrop.art == nil {
		t.Fatal("browsing did not restore the cover glow")
	}
	toggleNowPlaying(true)
	if a.readingBackdrop.art == nil {
		t.Fatal("Now Playing did not restore the full cover")
	}
}

// 预设和滑杆应立即更新封面背景，重新读取设置时保留自定义值。
func TestCoverBackdropStylePreviewsAndSaves(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	track := song("1", "Cover song")
	track.Album.ImageURL = "cover:tune-backdrop"
	giveCover(a, track.Album.ImageURL, patternedCover())
	a.pl.Cue([]music.Track{track})
	a.nowPlaying.Set(true)

	main := ui.NewTester(a.view, 900, 620)
	// 「Dark」预设是加重暗纱，只在深色页面上才表现为压暗封面。
	main.SetDark(true)
	main.SetPreferences(ui.Preferences{ReduceMotion: true, ReduceTransparency: true})
	a.settingsPage = "general"
	prefs := ui.NewTester(a.settingsView, 780, 800)
	settled(prefs)
	// 预设和模糊滑杆必须在同一可点击区域内，各平台字体行高不同。
	prefs.Scroll(ui.Point{X: 390, Y: 380}, 0, 380)
	settled(prefs)
	sample := func() color.RGBA {
		settled(main)
		// 采样点落在封面白色高光块的左边缘：这里模糊与清晰的差别最大。
		return main.Image().RGBAAt(556, 400)
	}
	initial := sample()
	clickSettingRole(t, prefs, ui.RoleButton, T("Dark"))
	if darker := sample(); int(darker.R)+int(darker.G)+int(darker.B) >= int(initial.R)+int(initial.G)+int(initial.B) {
		t.Fatalf("dark preset did not dim the cover: %v → %v", initial, darker)
	}

	blurSlider, ok := prefs.AccessByRole(ui.RoleSlider, T("Backdrop Blur"))
	if !ok {
		t.Fatal("blur slider is unavailable")
	}
	beforeBlur := sample()
	bounds := blurSlider.Bounds
	prefs.Press(ui.Point{X: bounds.X + 30, Y: bounds.Y + bounds.H/2}, 0)
	prefs.MoveTo(ui.Point{X: bounds.X + 8, Y: bounds.Y + bounds.H/2})
	prefs.Frame()
	if a.settings.CoverBackdropStyle.Blur >= 70 || sample() == beforeBlur {
		t.Fatal("dragging blur did not update the playing page")
	}
	prefs.Release(ui.Point{X: bounds.X + 8, Y: bounds.Y + bounds.H/2})
	prefs.Frame()
	saved, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	restored := defaultSettings()
	if err := json.Unmarshal(saved, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.CoverBackdropStyle != a.settings.CoverBackdropStyle {
		t.Fatalf("custom style was not saved: got %+v, want %+v", restored.CoverBackdropStyle, a.settings.CoverBackdropStyle)
	}

	clickSettingRole(t, prefs, ui.RoleButton, T("Reset"))
	if sample() != initial {
		t.Fatal("reset did not restore the original background")
	}
}

// 顶栏按历史记录启用返回和前进，长歌单滚到底后最后一首仍在底栏上方。
func TestTopBarNavigationAndBottomScrollClearance(t *testing.T) {
	a := newTestApp()
	tracks := make([]music.Track, 40)
	for i := range tracks {
		tracks[i] = song(fmt.Sprint(i+1), fmt.Sprintf("曲目-%02d", i+1), "The Polar Lights")
	}
	a.playlists["42"] = &music.Playlist{ID: "42", Name: "长歌单", Tracks: tracks}

	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	for _, action := range []string{T("Back"), T("Forward")} {
		if button, ok := tt.AccessNamed(action); !ok || !button.Disabled {
			t.Fatalf("%s should be disabled without navigation history", action)
		}
	}

	playlist := route{page: pagePlaylist, src: "fake", id: "42"}
	a.open(playlist)
	settled(tt)
	if back, ok := tt.Find(T("Back")); !ok || back.X < sidebarWidth {
		t.Fatal("back button missing from the content area")
	}

	tt.Scroll(ui.Point{X: 650, Y: 420}, 0, 20000)
	settled(tt)
	lastRow, ok := tt.Find("曲目-40")
	if !ok {
		t.Fatal("last track row not visible after scrolling to bottom")
	}
	if lastRow.Y+lastRow.H > 780-playerBarHeight {
		t.Fatalf("last row covered by player bar: row=[%v,%v], limit=%d", lastRow.Y, lastRow.Y+lastRow.H, 780-playerBarHeight)
	}

	if err := tt.Click(T("Back")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.route.page != pageHome {
		t.Fatalf("Back navigated to %+v, want Home", a.route)
	}
	if err := tt.Click(T("Forward")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.route != playlist {
		t.Fatalf("Forward navigated to %+v, want %+v", a.route, playlist)
	}
}

// 同一窗口里切换玻璃和辅助显示，对照实际滑杆、播放键与弹层，避免重启掩盖样式没有刷新的问题。
func TestGlassControlFrames(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.Language())
	i18n.SetLanguage(i18n.Chinese)
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	previous := glass.OverrideReduceTransparency
	t.Cleanup(func() { glass.OverrideReduceTransparency = previous })
	a.settings.applyGlass()
	fake(a).info.Name = "示例曲库"
	a.setPlayerVolume(0.62)
	tracks := framesTracks(a)
	a.recentTracks = tracks
	a.pl.Cue(tracks)
	a.pl.SetLyrics(lyrics.Build("[00:36]日光穿过车窗\n[01:27]站台上落了一地梧桐叶\n[02:02]沿着河岸慢慢走", ""))
	a.pl.Hold(39 * time.Second)
	tt := ui.NewTester(a.view, 1120, 820)
	tt.SetDark(true)
	save := func(name string) {
		settled(tt)
		saveFrame(t, dir, "glass-"+name+".png", tt.Image())
	}
	settled(tt)
	tt.Press(tabPoint(t, tt, T("Pause")), 0)
	save("home-press")
	tt.Release(ui.Point{})
	tt.Key(ui.Cmd, ui.KeyK)
	save("commands")
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	a.nowPlaying.Set(true)
	settled(tt)
	tt.Press(tabPoint(t, tt, T("Play/Pause")), 0)
	save("play-press")
	tt.Release(ui.Point{})
	settled(tt)
	tt.Press(tabPoint(t, tt, T("Progress")), 0)
	save("seek")
	tt.Release(tabPoint(t, tt, T("Progress")))
	a.nowPlaying.Set(false)
	a.open(route{page: pageSettings, id: "general"})
	for _, mode := range []string{"on", "off", "system", "contrast", "light"} {
		prefs := ui.Preferences{ReduceMotion: true, ReduceTransparency: mode == "system", HighContrast: mode == "contrast"}
		tt.SetPreferences(prefs)
		tt.SetDark(mode != "light")
		a.settings.Appearance = "dark"
		if mode == "light" {
			a.settings.Appearance = "light"
		}
		if mode == "contrast" || mode == "light" {
			a.settings.Glass = "on"
		} else {
			a.settings.Glass = mode
		}
		a.changed()
		settled(tt)
		slider, ok := tt.AccessByRole(ui.RoleSlider, T("Backdrop Blur"))
		if !ok {
			t.Fatal("missing blur slider")
		}
		at := slider.Bounds.Center()
		tt.Press(at, 0)
		save("settings-" + mode)
		tt.Release(at)
	}
}

// 设有 MM_FRAMES 时，生成带极端高亮图案封面的浅/深色浏览页（含悬浮返回胶囊）、沉浸歌词页与律动页截图供目视审查。
func TestGlassShellAndImmersiveContrastFrames(t *testing.T) {
	dir := framesDir(t)
	prevLang := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(prevLang) })

	a := newTestApp()
	a.account = &music.Account{ID: "1", Name: "Alex"}
	tracks := framesTracks(a)
	giveCover(a, "cover:bright", patternedCover())
	tracks[0].Album.ImageURL = "cover:bright"
	a.playlists["10"] = &music.Playlist{ID: "10", Name: "高对比测试歌单", Owner: "Alex", ImageURL: "cover:bright", Mine: true, Tracks: tracks}
	a.pl.Cue(tracks)
	a.pl.SetLyrics(lyrics.Build(
		"[00:04.00]晴光穿透玻璃边缘\n[00:09.00]即便亮白背景也保持可读\n[00:14.00]渐进模糊与暗色护底\n[00:19.00]让每行歌词自然浮现",
		"",
	))
	a.pl.Hold(10 * time.Second)

	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.open(route{page: pagePlaylist, src: "fake", id: "10"})

	tt.SetDark(false)
	settled(tt)
	saveFrame(t, dir, "glass-browse-nav-light.png", tt.Image())

	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "glass-browse-nav-dark.png", tt.Image())

	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt.MoveTo(ui.Point{X: 600, Y: 200})
	settled(tt)
	saveFrame(t, dir, "glass-immersive-bright-cover.png", tt.Image())

	a.npPane.Set(paneStage)
	settled(tt)
	saveFrame(t, dir, "glass-stage-pills.png", tt.Image())
}

// 顶栏的滚动硬边缘只盖主区；侧栏留白里若还是没压暗的封面氛围色，面板右上角旁会露出一道竖直的色阶。
func TestSidebarGapFollowsTheTopEdgeFade(t *testing.T) {
	for _, dark := range []bool{true, false} {
		a := newTestApp()
		a.settings.Glass = "on"
		a.pl.Cue(framesTracks(a))
		tt := ui.NewTester(a.view, 1242, 790)
		tt.SetDark(dark)
		settled(tt)
		img := tt.Image()
		edge := int(navWidth(1242))
		for _, y := range []int{4, 20, 44} {
			gap, main := img.RGBAAt(edge-4, y), img.RGBAAt(edge+3, y)
			// 硬边缘会把下面的内容模糊进来，两侧差 1 以内只是取整，不是色阶。
			far := func(a, b uint8) int {
				d := int(a) - int(b)
				if d < 0 {
					d = -d
				}
				return d
			}
			if max(far(gap.R, main.R), far(gap.G, main.G), far(gap.B, main.B)) > 1 {
				t.Errorf("dark=%v, y=%d: the sidebar gap shows %v beside the top bar's %v: the edge fade stops at the main area", dark, y, gap, main)
			}
		}
	}
}

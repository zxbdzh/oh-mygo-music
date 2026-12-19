package app

import (
	"fmt"
	"image"
	"image/draw"
	"os"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 玻璃关掉时菜单回到系统菜单：测试器里的系统菜单照常列出和选择，窗口里不再画菜单。
func TestMenusStaySystemWithoutGlass(t *testing.T) {
	a := editTestApp()
	a.settings.Glass = "off"
	var copied string
	real := copyText
	copyText = func(s string) error { copied = s; return nil }
	defer func() { copyText = real }()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.RightClick("宝船"); err != nil {
		t.Fatal(err)
	}
	if menu := tt.Menu(); !hasMenuItem(menu, T("Copy Title")) {
		t.Fatalf("系统菜单没有出现：%q", menu)
	}
	if _, drawn := tt.AccessByRole(ui.RoleMenu, ""); drawn {
		t.Fatal("窗口里画出了菜单")
	}
	if err := tt.ChooseMenuItem(T("Copy Title")); err != nil {
		t.Fatal(err)
	}
	if copied != "宝船" {
		t.Fatalf("copied %q", copied)
	}
}

// 浅色窗口里唤出舞台或 MV 播控时，浏览页的白色渐变曾盖住画面下沿。
func TestStageLightThemeBackdropCoversControls(t *testing.T) {
	a, tester, _ := playingApp()
	a.settings.Glass = "on"
	a.settings.MVBackground = true
	track := a.pl.Current()
	track.Album.ImageURL = "stage-cover"
	giveCover(a, track.Album.ImageURL, coverImage(s.RGB(25, 92, 132), s.RGB(210, 164, 82)))
	a.nowPlaying.Set(true)
	tester.SetDark(false)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, pane := range []int{paneStage, paneMV} {
		a.npPane.Set(pane)
		settled(tester)
		// 舞台初始隐藏播控；只拍静止画面会漏掉底栏出现时的白带。
		tester.MoveTo(ui.Point{X: 600, Y: 750})
		settled(tester)
		if _, ok := tester.Find(T("Progress")); !ok {
			t.Fatalf("pane %d: controls not visible", pane)
		}
		frame := tester.Image()
		x, h := frame.Bounds().Dx()*3/4, frame.Bounds().Dy()
		above := frame.RGBAAt(x, h-140)
		for _, y := range []int{h - 70, h - 5} {
			pixel := frame.RGBAAt(x, y)
			if int(pixel.R)+int(pixel.G)+int(pixel.B) > int(above.R)+int(above.G)+int(above.B)+3*20 {
				t.Errorf("pane %d: light surface over dark backdrop at (%d,%d): %v", pane, x, y, pixel)
			}
		}
	}
}

// 无头截图覆盖桌面外壳、歌词播放页和紧凑窗口，封面可用本机图片替换。
func TestDesktopAtmosphereFrames(t *testing.T) {
	dir := framesDir(t)
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(language)
	cover := coverImage(s.RGB(45, 102, 115), s.RGB(174, 196, 164))
	if path := os.Getenv("MM_FRAME_COVER"); path != "" {
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		decoded, _, err := image.Decode(file)
		if err != nil {
			t.Fatal(err)
		}
		cover = image.NewRGBA(decoded.Bounds())
		draw.Draw(cover, cover.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	}
	for _, size := range []struct {
		name          string
		width, height int
	}{{"desktop", 1180, 780}, {"compact", 880, 580}} {
		for _, dark := range []bool{false, true} {
			a := newTestApp()
			a.account = &music.Account{ID: "1", Name: "Alex"}
			tracks := framesTracks(a)
			tracks[0].Name = "山海之间"
			tracks[0].Artists = []music.Artist{{ID: "1", Name: "听见远方"}}
			giveCover(a, "cover:0", cover)
			for i, title := range []string{"山海之间", "通勤路上", "轻声民谣", "夏夜", "清晨第一首", "收藏的现场"} {
				a.mine = append(a.mine, music.Playlist{ID: fmt.Sprint(10 + i), Name: title, ImageURL: fmt.Sprintf("cover:%d", i%3), Mine: true})
			}
			a.recentTracks = tracks[1:]
			a.playlists["10"] = &music.Playlist{
				ID: "10", Name: "山海之间", Owner: "Alex", Description: "让旋律陪你走过山海。", ImageURL: "cover:0", Tracks: tracks,
			}
			fake(a).info.Name = "随身乐库"
			a.home = &music.Browse{Sections: []music.Section{
				{Title: "今日推荐", Tracks: tracks},
			}}
			a.route = route{page: pagePlaylist, src: "fake", id: "10"}
			a.pl.Cue(tracks)
			a.pl.SetLyrics(lyrics.Build(
				"[00:04]风经过山谷\n[00:09]把远方轻轻唤醒\n[00:14]我们沿着光的方向\n[00:19]走进更辽阔的天地\n[00:24]让每一次心跳\n[00:29]都成为旅途的回声", ""))
			a.pl.Hold(16 * time.Second)
			tester := ui.NewTester(a.view, float32(size.width), float32(size.height))
			tester.SetDark(dark)
			tester.SetPreferences(ui.Preferences{ReduceMotion: true})
			appearance := "light"
			if dark {
				appearance = "dark"
			}
			settled(tester)
			tester.MoveTo(ui.Point{X: float32(size.width - 80), Y: 45})
			settled(tester)
			saveFrame(t, dir, fmt.Sprintf("%s-%s-library.png", size.name, appearance), tester.Image())
			a.open(route{page: pageHome})
			settled(tester)
			saveFrame(t, dir, fmt.Sprintf("%s-%s-home.png", size.name, appearance), tester.Image())
			a.open(route{page: pagePlaylist, id: "10"})
			settled(tester)
			a.nowPlaying.Set(true)
			a.npPane.Set(paneLyrics)
			settled(tester)
			saveFrame(t, dir, fmt.Sprintf("%s-%s-player.png", size.name, appearance), tester.Image())
			a.npPane.Set(paneStage)
			settled(tester)
			saveFrame(t, dir, fmt.Sprintf("%s-%s-stage.png", size.name, appearance), tester.Image())
			if dark {
				a.npPane.Set(paneLyrics)
				a.pl.SetLyrics(nil)
				settled(tester)
				saveFrame(t, dir, fmt.Sprintf("%s-%s-no-lyrics.png", size.name, appearance), tester.Image())
			}
		}
	}
}

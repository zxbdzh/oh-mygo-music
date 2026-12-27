package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 底栏三块区域右键都操作当前歌曲，不触发左键的开合、切歌或音量调整。
func TestBarSongContextMenu(t *testing.T) {
	a := newTestApp()
	tr := song("a", "First", "Artist")
	a.pl.Cue([]music.Track{tr, song("b", "Second")})
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	var copied string
	real := copyText
	copyText = func(s string) error { copied = s; return nil }
	defer func() { copyText = real }()

	volume := a.volumeSignal().Peek()
	for _, label := range []string{"Open Now Playing", "Next", "Volume"} {
		copied = ""
		if err := tt.RightClick(label); err != nil {
			t.Fatal(err)
		}
		if label == "Volume" {
			saveHoverFrame(t, tt, "bar-song-menu")
		}
		if err := chooseMenuItem(tt, "Copy Title"); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		tt.Frame()
		if copied != tr.Name || a.nowPlaying.Peek() || a.pl.Current().ID != tr.ID || a.volumeSignal().Peek() != volume {
			t.Fatalf("%s: copied %q, open=%v, track=%v, volume=%v", label, copied, a.nowPlaying.Peek(), a.pl.Current(), a.volumeSignal().Peek())
		}
	}
}

// 从底栏切换音质要重新用目标档位取流，保持原来的歌曲和队列。
func TestBarQualityReload(t *testing.T) {
	a := newTestApp()
	a.pl.Quality = func() string { return a.settings.Quality }
	requests := make(chan string, 4)
	fake(a).stream = func(id, quality string) (*music.Stream, error) {
		requests <- id + "/" + quality
		return nil, music.ErrUnavailable
	}
	tr := song("a", "First")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr, song("b", "Second")})
	a.pl.SetStream(&music.Stream{Quality: "high"})
	a.pl.Hold(7 * time.Second)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	entry := a.pl.QueueEntryID(0)
	if err := tt.Click("Switch quality"); err != nil {
		t.Fatal(err)
	}
	saveHoverFrame(t, tt, "bar-quality")
	if err := chooseMenuItem(tt, "Lossless"); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, requests, "reload quality"); got != "a/lossless" || len(a.pl.Queue()) != 2 || a.pl.QueueEntryID(0) != entry || a.pl.Position() != 7*time.Second {
		t.Fatalf("reload=%s, position=%v", got, a.pl.Position())
	}
}

// 从曲库直达评论，切到待播再点评论应复用同一右栏，窄窗里也能原位收起。
func TestBarCommentToggle(t *testing.T) {
	a := newTestApp()
	a.pl.Cue(framesTracks(a))
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	for _, width := range []float32{1180, 880, 760} {
		tt.Resize(width, 580)
		settled(tt)
		for _, step := range []struct {
			label string
			want  int
		}{{"Song comments", paneComments}, {"Queue", paneQueue}, {"Song comments", paneComments}, {"Song comments", 0}} {
			if err := tt.Click(step.label); err != nil {
				t.Fatal(err)
			}
			settled(tt)
			if !a.nowPlaying.Peek() || a.npDrawer.Peek() != step.want {
				t.Fatalf("%s at %.0f switched to %d", step.label, width, a.npDrawer.Peek())
			}
		}
	}
}

// The player bar's buttons swell under the pointer, give as they are pressed,
// and still take the click that follows.
func TestBarButtonsSwellAndGive(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "甲", "乙"), song("2", "丙", "丁")})
	a.pl.SetLyrics(nil)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	run := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	for _, label := range []string{T("Shuffle"), T("Previous"), T("Play/Pause"), T("Next"), T("Repeat"), T("Queue"), T("More playback options")} {
		idle, ok := tt.Find(label)
		if !ok {
			t.Fatalf("no %s button", label)
		}
		tt.MoveTo(ui.Point{X: 5, Y: 5})
		run(20)
		if err := tt.Hover(label); err != nil {
			t.Fatal(err)
		}
		run(12)
		hover, _ := tt.Find(label)
		if hover.W <= idle.W {
			t.Errorf("%s: hovering did not swell it: %v then %v", label, idle, hover)
		}
		tt.PressButton(hover.Center(), 0, 1)
		run(12)
		press, _ := tt.Find(label)
		if press.W >= hover.W {
			t.Errorf("%s: pressing did not give: %v then %v", label, hover, press)
		}
		tt.ReleaseButton(press.Center(), 0)
		run(20)
		if label == T("Shuffle") && !a.pl.Shuffle() {
			t.Errorf("%s: the click after the press did not arrive", label)
		}
	}
}

// On the Now Playing page the play button keeps its accent color under the
// pointer: its hover color used to come from the window theme, which turned
// the button dark gray there.
func TestPlayButtonKeepsAccentWhenHoveredOnNowPlaying(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "甲", "乙")})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	for _, dark := range []bool{true, false} {
		tt := ui.NewTester(a.view, 1200, 800)
		tt.SetDark(dark)
		tt.Advance(time.Second)
		tt.Frame()
		if err := tt.Hover(T("Play/Pause")); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 20; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		r, ok := tt.Find(T("Play/Pause"))
		if !ok {
			t.Fatal("no play button")
		}
		cr, cg, cb, _ := tt.Image().At(int(r.X+r.W/2), int(r.Y+5)).RGBA()
		// 播放页的播放键底色取主题强调色，没有封面时是所选主题的深色；悬停取主题自己的悬停色，不会变成主题灰。
		want := a.settings.accentPreset().dark.MixOklab(white, 0.15)
		if dr, dg, db := int(cr>>8)-int(want.R), int(cg>>8)-int(want.G), int(cb>>8)-int(want.B); dr > 2 || dr < -2 || dg > 2 || dg < -2 || db > 2 || db < -2 {
			t.Errorf("dark=%v: the play button lost its accent under the pointer: #%02x%02x%02x, want #%02x%02x%02x", dark, cr>>8, cg>>8, cb>>8, want.R, want.G, want.B)
		}
	}
}

// 底栏弹层压在深色播放页上时必须是深色的：玻璃底色取的是应用主题，
// 浅色系统主题下会在深色页面上亮出一块浅灰，图标读不清。
func TestBarPopoversDarkOverNowPlaying(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "甲", "乙")})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	for _, tc := range []struct {
		name, label string
		width       float32
		dark        bool
	}{
		{"options in a light theme", T("More playback options"), 1200, false},
		{"options in a dark theme", T("More playback options"), 1200, true},
		{"volume in a light theme", T("Volume"), 760, false},
		{"volume in a dark theme", T("Volume"), 760, true},
	} {
		a.volumeOpen.Set(false)
		tt := ui.NewTester(a.view, tc.width, 800)
		tt.SetDark(tc.dark)
		settled(tt)
		button, ok := tt.Find(tc.label)
		if !ok {
			t.Fatalf("%s: no %s button", tc.name, tc.label)
		}
		if err := tt.Click(tc.label); err != nil {
			t.Fatal(err)
		}
		tt.MoveTo(ui.Point{X: 5, Y: 5})
		settled(tt)
		// 采样弹层底色：⋯ 弹层取倍率按钮右侧的间隙，音量弹层取喇叭左上方、滑杆之外。
		x, y := button.Center().X-18, button.Y-14
		if tc.label == T("More playback options") {
			speed, ok := tt.Find(T("Playback speed"))
			if !ok {
				t.Fatalf("%s: no speed button", tc.name)
			}
			x, y = speed.X+speed.W+2, speed.Center().Y
		}
		_, g, _, _ := tt.Image().At(int(x), int(y)).RGBA()
		if g > 0x6000 {
			t.Errorf("%s: the popover is light over the dark Now Playing page: green 0x%04x", tc.name, g)
		}
	}
}

// 右侧收成四个按钮的窄窗里，版本标签不能把歌名挤没：左侧胶囊用上行内的空位，整串歌名一起省略。
func TestBarTitleSurvivesTheVersionTagAtNarrowWidth(t *testing.T) {
	a := newTestApp()
	// 首页的续播卡也显示歌名，会先被 Find 命中；设置页上只有底栏有它。
	a.route = route{page: pageSettings}
	tr := song("1", "那些你很冒险的梦 (Live)", "林俊杰")
	a.pl.Cue([]music.Track{tr})
	tt := ui.NewTester(a.view, 760, 600)
	settled(tt)
	title, ok := tt.Find(tr.Name)
	if !ok {
		t.Fatal("the bar does not show the title whole")
	}
	if title.W < 60 {
		t.Errorf("the version tag squeezed the title to %v", title)
	}
	// 之前音量条展开后版本标签虽然还在，八字歌名却只剩四个字。
	name, version := playbackTitle(tr.Name)
	for _, w := range []float32{880, 1200} {
		tt.Resize(w, 600)
		settled(tt)
		title, ok := tt.Find(name)
		badge, found := tt.Find(version)
		if !ok || !found || title.W < 110 || title.X+title.W > badge.X {
			t.Errorf("width %v: title %+v is squeezed by version %+v", w, title, badge)
		}
	}
}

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
	for _, label := range []string{tr.Name, "Next", "Volume"} {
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

// 来源记的是首行；换歌后从别页右键封面，或在同页筛选中用菜单，都要看到当前歌所在行。
func TestBarLocatePlayingSong(t *testing.T) {
	a, tracks := navigationApp()
	origin := a.route
	a.playSource = &playSource{r: origin, title: "长歌单"}
	a.pl.Cue(tracks[64:])
	a.pl.Hold(17 * time.Second)
	entry := a.pl.QueueEntryID(0)
	a.open(route{page: pageHome})
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	for _, menu := range []bool{false, true} {
		if menu {
			if err := tt.Click("Search Songs"); err != nil {
				t.Fatal(err)
			}
			settled(tt)
			tt.Type("00")
			settled(tt)
			if err := tt.RightClick("Next"); err != nil {
				t.Fatal(err)
			}
			saveHoverFrame(t, tt, "bar-locate-menu")
			if err := chooseMenuItem(tt, "Locate in Playlist"); err != nil {
				t.Fatal(err)
			}
		} else if err := tt.RightClick("Open Now Playing"); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		saveHoverFrame(t, tt, "bar-located")
		// 歌名也出现在底栏，检查相邻两行才能证明列表真的滚到了中间。
		for _, i := range []int{63, 65} {
			if b, ok := tt.Find(tracks[i].Name); !ok || b.Y < 60 || b.Y+b.H > 580-playerBarHeight {
				t.Fatalf("menu=%t: row %d at %+v, found=%v, route=%+v", menu, i, b, ok, a.route)
			}
		}
		if a.route != origin || a.nowPlaying.Peek() || a.pl.QueueEntryID(0) != entry || a.pl.Position() != 17*time.Second {
			t.Fatal("定位未返回来源或打断了播放")
		}
	}
}

// 没有来源、歌曲已移除或只剩其他音源的同号歌曲时，右键封面直接按歌名和歌手搜单曲。
func TestBarCoverSearchFallback(t *testing.T) {
	for _, origin := range []string{"none", "removed", "other-source"} {
		a, pl := sourceApp(t)
		tr := song("missing", "First", "Artist")
		tr.Source = "fake"
		if origin != "none" {
			a.playSource = &playSource{r: a.route, title: pl.Name}
		}
		if origin == "other-source" {
			pl.Tracks[0].ID, pl.Tracks[0].Source = tr.ID, "other"
		}
		a.pl.Cue([]music.Track{tr})
		a.searched.kind = music.SearchAlbums
		queries := make(chan string, 1)
		fake(a).search = func(q string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
			queries <- q
			return &music.SearchResult{Tracks: []music.Track{tr}}, nil
		}
		tt := ui.NewTester(a.view, 880, 580)
		settled(tt)
		ch := posts(a)
		if err := tt.RightClick("Open Now Playing"); err != nil {
			t.Fatal(err)
		}
		if a.route != (route{page: pageSearch, src: "fake", query: "First Artist", kind: music.SearchTracks}) || a.nowPlaying.Peek() {
			t.Fatalf("%s: got %+v", origin, a.route)
		}
		if q := wait(t, queries, "search"); q != a.route.query {
			t.Fatalf("search query=%q", q)
		}
		runPost(t, ch)
		settled(tt)
		saveHoverFrame(t, tt, "bar-search")
	}
}

// 从底栏切换音质要重新用目标档位取流，保持原来的歌曲和队列。
func TestBarQualityReload(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	usePostedPlayer(a)
	global := a.settings.Quality
	a.pl.Quality = func() string { return a.settings.Quality }
	requests := make(chan string, 4)
	fake(a).stream = func(id, quality string) (*music.Stream, error) {
		requests <- id + "/" + quality
		return nil, music.ErrUnavailable
	}
	tr := song("a", "First")
	tr.Source = "fake"
	tr.Qualities = []string{"standard", "high"}
	a.pl.Cue([]music.Track{tr, song("b", "Second")})
	a.pl.SetStream(&music.Stream{Quality: "high"})
	a.pl.Hold(7 * time.Second)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	entry := a.pl.QueueEntryID(0)
	if err := tt.Click("Switch quality"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveHoverFrame(t, tt, "bar-quality")
	toastSaid(tt)
	if err := chooseMenuItem(tt, "Lossless"); err != nil {
		t.Fatal(err)
	}
	got := wait(t, requests, "reload quality")
	// 主窗口显示后即清空 a.toast，等读屏收到回执再检查原流。
	until(t, ch, func() bool { return len(toastSaid(tt)) != 0 })
	if !a.pl.Playing() || a.pl.Stream() == nil || a.pl.Stream().Quality != "high" || a.pl.RequestedQuality() != global {
		t.Fatal("unavailable quality displaced the playing stream")
	}
	if got != "a/lossless" || a.settings.Quality != global || len(a.pl.Queue()) != 2 || a.pl.QueueEntryID(0) != entry || a.pl.Position() != 7*time.Second {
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

// Find 会优先命中同名的悬停提示；尺寸、按压和取色都要针对按钮本身。
func barButtonBounds(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	button, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok {
		t.Fatalf("no %s button", label)
	}
	return button.Bounds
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
		idle := barButtonBounds(t, tt, label)
		tt.MoveTo(ui.Point{X: 5, Y: 5})
		run(20)
		if err := tt.Hover(label); err != nil {
			t.Fatal(err)
		}
		run(12)
		hover := barButtonBounds(t, tt, label)
		if hover.W <= idle.W {
			t.Errorf("%s: hovering did not swell it: %v then %v", label, idle, hover)
		}
		tt.PressButton(hover.Center(), 0, 1)
		run(12)
		press := barButtonBounds(t, tt, label)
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
		r := barButtonBounds(t, tt, T("Play/Pause"))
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

package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 从歌词拖到律动、重按打开样式，Esc 逐层返回而不提前关闭播放页。
func TestPlayingModeDragAndReturn(t *testing.T) {
	a := newTestApp()
	a.pl.Cue(framesTracks(a))
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	lyric, ok := tt.Find("Lyrics")
	stage, found := tt.Find("Stage")
	if !ok || !found {
		t.Fatal("no mode selector")
	}
	tt.Press(lyric.Center(), 0)
	tt.MoveTo(stage.Center())
	tt.Release(stage.Center())
	settled(tt)
	if a.npPane.Peek() != paneStage || !slices.Contains(a.npHistory, paneLyrics) || a.stagePanelOpen.Peek() {
		t.Fatalf("drag to stage: pane=%d history=%v styles=%v", a.npPane.Peek(), a.npHistory, a.stagePanelOpen.Peek())
	}
	if err := tt.Click("Stage"); err != nil || !a.stagePanelOpen.Peek() {
		t.Fatalf("second click did not open styles: %v", err)
	}
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if a.stagePanelOpen.Peek() || a.npPane.Peek() != paneStage {
		t.Fatal("Escape skipped the style panel")
	}
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if !a.nowPlaying.Peek() || a.npPane.Peek() != paneLyrics {
		t.Fatalf("Escape did not restore lyrics: open=%v pane=%d history=%v drawer=%d full=%v", a.nowPlaying.Peek(), a.npPane.Peek(), a.npHistory, a.npDrawer.Peek(), a.stageControls.fullScreen)
	}
}

// 从宽窗缩到图标模式时点击范围曾保留首次宽度，放大后也要能从文字区切换。
func TestPlayingModeDragAndReturnAfterResize(t *testing.T) {
	previous := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(previous)
	a := newTestApp()
	a.pl.Cue(framesTracks(a))
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	wide := find(t, tt, T("Cover Wall"))
	tt.Resize(880, 580)
	settled(tt)
	narrow := find(t, tt, T("Cover Wall"))
	tt.Resize(1180, 780)
	settled(tt)
	restored := find(t, tt, T("Cover Wall"))
	if narrow.W >= wide.W || restored.W != wide.W {
		t.Fatalf("mode width: %v -> %v -> %v", wide, narrow, restored)
	}
	at := ui.Point{X: restored.X + 6, Y: restored.Center().Y}
	tt.Press(find(t, tt, T("Lyrics")).Center(), 0)
	tt.MoveTo(at)
	tt.Release(at)
	settled(tt)
	if pane := a.npPane.Peek(); pane != paneWall && pane != paneWallGrid {
		t.Fatalf("wide button edge missed: pane=%d", pane)
	}
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if !a.nowPlaying.Peek() || a.npPane.Peek() != paneLyrics {
		t.Fatal("resizing lost the return pane")
	}
}

// 直达封面墙后，网格与沉浸都能回到原播放页和原右栏，切换视图不改队列。
func TestCoverWallShortcut(t *testing.T) {
	for _, immersive := range []bool{false, true} {
		a := newTestApp()
		a.settings.WallMode = immersive
		a.pl.Cue(framesTracks(a))
		a.pl.SetLyrics(lyrics.Build("[00:01]风经过山谷", ""))
		a.nowPlaying.Set(true)
		tt := ui.NewTester(a.view, 880, 580)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		settled(tt)
		entry := a.pl.QueueEntryID(0)
		for _, drawer := range []int{0, paneComments} {
			a.setNowPlayingDrawer(drawer)
			settled(tt)
			// 直接点击，不能借用会自动打开更多菜单的 clickPlaying。
			if err := tt.Click("Cover Wall"); err != nil {
				t.Fatal(err)
			}
			tt.MoveTo(ui.Point{X: 230, Y: 32})
			settled(tt)
			want := paneWallGrid
			if immersive {
				want = paneWall
			}
			if a.npPane.Peek() != want || a.npDrawer.Peek() != 0 || a.queueOpen.Peek() {
				t.Fatalf("opening wall: pane=%d drawer=%d", a.npPane.Peek(), a.npDrawer.Peek())
			}
			if drawer == 0 {
				if err := tt.Click("Back"); err != nil {
					t.Fatal(err)
				}
			} else {
				tt.Key(0, ui.KeyEscape)
			}
			settled(tt)
			if !a.nowPlaying.Peek() || a.npPane.Peek() != paneLyrics || a.npDrawer.Peek() != drawer || a.pl.QueueEntryID(0) != entry {
				t.Fatalf("leaving wall: playing=%v pane=%d drawer=%d", a.nowPlaying.Peek(), a.npPane.Peek(), a.npDrawer.Peek())
			}
		}
	}
}

// 播放页顶栏的右栏入口和工具收进 ⋯，点完即关。
func TestNowPlayingToolsCollapseIntoMore(t *testing.T) {
	a := newTestApp()
	tr := song("1", "宝船", "DOUDOU")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	a.pl.SetStream(&music.Stream{URL: "https://example.test/song.mp3", Type: "mp3", Quality: "320k"})
	a.pl.SetLyrics(lyrics.Build("[00:01]风经过山谷", ""))
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	for _, label := range []string{"Close", "Lyrics", "Stage", "MV", "More"} {
		if r, ok := tt.Find(label); !ok || r.Y > 80 {
			t.Fatalf("the top bar lost %s: %+v", label, r)
		}
	}
	for _, label := range []string{"Up Next", "Comments", "Similar Songs", "Lyrics Display", "Stage Style", "Playback details"} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("%s is still on the top bar", label)
		}
	}
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	for _, label := range []string{"Up Next", "Comments", "Similar Songs", "Lyrics Display", "Playback details"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("⋯ is missing %s", label)
		}
	}
	if _, ok := tt.Find("Stage Style"); ok {
		t.Fatal("the lyrics page shows the stage tools")
	}
	if err := tt.Click("Up Next"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.npDrawer.Peek() != paneQueue || a.npPane.Peek() != paneLyrics {
		t.Fatalf("⋯ did not open the queue over the lyrics: drawer %d pane %d", a.npDrawer.Peek(), a.npPane.Peek())
	}
	if _, ok := tt.Find("Lyrics Display"); ok {
		t.Fatal("⋯ stayed open after choosing a drawer")
	}
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if err := tt.Click("Stage"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	for _, label := range []string{"Stage Style", "Stage Language", "Lyric Timing", "Export Stage Video Now", "Enter Full Screen"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("stage ⋯ is missing %s", label)
		}
	}
	if _, ok := tt.Find("Lyrics Display"); ok {
		t.Fatal("the stage page shows the lyric display settings")
	}
	if err := tt.Click("Stage Style"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if !a.stagePanelOpen.Get() {
		t.Fatal("the stage style row did not open the panel")
	}
	if _, ok := tt.Find("Stage Language"); ok {
		t.Fatal("⋯ stayed open after choosing a stage tool")
	}
}

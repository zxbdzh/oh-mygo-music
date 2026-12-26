package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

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

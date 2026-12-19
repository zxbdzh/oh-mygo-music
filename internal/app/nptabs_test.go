package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 播放页顶栏只留关闭、三个视图图标和 ⋯；右栏入口和工具收进 ⋯，点完即关。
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

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 小窗里即使有长来源和评论计数，⋯ 里的相似入口也要在原位可点击。
func TestPlayingDrawerCompactModes(t *testing.T) {
	a, _ := stagePreviewSong()
	a.settings.MVBackground = true
	a.npPane.Set(paneLyrics)
	a.playSource = &playSource{title: "A long playlist title that should collapse before the controls"}
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetTitleBar(ui.TitleBar{Height: buttonsHeight, Right: 138})
	settled(tt)
	a.comments.loaded, a.comments.total = true, 12345678
	bump(a.comments.rev)
	settled(tt)
	if err := tt.Click(T("More")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	button, ok := tt.Find("Similar Songs")
	if !ok || button.X+button.W > 880-138 {
		t.Fatalf("similar songs overlaps system buttons: %v", button)
	}
	for _, mode := range []string{"Lyrics", "MV", "Stage"} {
		if err := tt.Click(mode); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		pane := a.npPane.Peek()
		if err := tt.Click(T("More")); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		if got, ok := tt.Find("Similar Songs"); !ok || got != button {
			t.Fatalf("%s moved Similar Songs from %v to %v", mode, button, got)
		}
		tt.ClickAt(button.Center())
		settled(tt)
		if a.npDrawer.Peek() != paneSimilar || a.npPane.Peek() != pane {
			t.Fatalf("similar songs replaced %s", mode)
		}
		tt.Key(0, ui.KeyEscape)
		settled(tt)
	}
}

// 移到行末再松开不会误删，键盘仍能聚焦并移除指定队列项。
func TestPlayingDrawerKeyboardRemove(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "First"), song("2", "Second"), song("3", "Third")})
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	if err := clickNPMore(tt, "Up Next"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	const label = "Remove from Queue: Second"
	row, found := tt.Find("Second")
	remove, ok := tt.Find(label)
	if !found || !ok {
		t.Fatal("missing queue controls")
	}
	tt.PressButton(row.Center(), 0, 1)
	tt.MoveTo(remove.Center())
	tt.ReleaseButton(remove.Center(), 0)
	settled(tt)
	if len(a.pl.Queue()) != 3 {
		t.Fatal("drag deleted a track")
	}
	// 第二下落在刚移到原位的下一首，不能连删。
	for clicks := 1; clicks <= 2; clicks++ {
		tt.PressButton(remove.Center(), 0, clicks)
		tt.ReleaseButton(remove.Center(), 0)
		settled(tt)
	}
	if len(a.pl.Queue()) != 2 || a.pl.Queue()[1].ID != "3" {
		t.Fatal("double click should remove only the targeted entry")
	}
	tt.MoveTo(ui.Point{X: 50, Y: 200})
	if err := tt.Focus("Remove from Queue: Third"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	settled(tt)
	if len(a.pl.Queue()) != 1 || a.pl.Current().ID != "1" {
		t.Fatal("keyboard removal failed")
	}
}

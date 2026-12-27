package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 隐藏译文后收藏，重启仍保留原文、译文，勾选逆序时按原时间制卡。
func TestLyricBook(t *testing.T) {
	a := newTestApp()
	posts(a)
	path := filepath.Join(t.TempDir(), "lyrics.json")
	a.book.load(path)
	tr := song("first", "Test song")
	tr.Source = "fake"
	a.settings.HidePlaybackTranslation = true
	a.pl.Cue([]music.Track{tr})
	a.pl.SetLyrics(lyrics.Build("[00:01.00]First line\n[00:06.00]Second line\n[00:11.00]Third line", "[00:01.00]Translation"))
	a.pl.Hold(7 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	for _, line := range []string{"First line", "Second line"} {
		if err := tt.Hover(line); err != nil {
			t.Fatal(err)
		}
		tt.Advance(300 * time.Millisecond)
		clickShare(t, tt, "Save this line")
	}
	if len(a.book.items) != 2 || a.pl.Position() != 7*time.Second {
		t.Fatal("saving changed position or missed a line")
	}
	<-a.book.writing
	var book lyricBook
	book.load(path)
	if len(book.items) != 2 || book.items[1].Translation != "Translation" {
		t.Fatalf("lost snapshots: %+v", book)
	}
	a.nowPlaying.Set(false)
	settled(tt)
	clickShare(t, tt, "Saved lyrics")
	settled(tt)
	a.settings.LyricsOffsetMs = 250
	clickShare(t, tt, Tf("Play from %s", clock(time.Second)))
	if a.pl.Position() != 1250*time.Millisecond {
		t.Fatal(a.pl.Position())
	}
	for _, line := range []string{"Second line", "First line"} {
		clickShare(t, tt, "Select line: "+line)
	}
	clickShare(t, tt, "Make card (2)")
	if d := a.sharing; d == nil || len(d.selected) != 2 || d.lines[0].Text != "First line" {
		t.Fatal("wrong card selection")
	}
}

// 损坏文件和其他账号的收藏不能被当前操作覆盖。
func TestLyricBookStorage(t *testing.T) {
	a := newTestApp()
	path := filepath.Join(t.TempDir(), "saved.json")
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	a.book.load(path)
	l := &savedLyric{Track: music.Track{ID: "one", Source: a.id}, Text: "one"}
	a.toggleSavedLyric(l)
	if !a.book.unreadable || a.book.writing != nil {
		t.Fatal("overwrote damaged data")
	}
	a.book = lyricBook{path: path}
	l.Listener = "other"
	a.toggleSavedLyric(l)
	if len(a.book.items) != 0 {
		t.Fatal("wrote to a different account")
	}
}

// 在窄窗下检查双语歌词与多选操作的空间。
func TestLyricBookFrame(t *testing.T) {
	dir := framesDir(t)
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(prev)
	a := newTestApp()
	a.route = route{page: pageLyricBook, src: a.id}
	tr := song("one", "看得见的风")
	tr.Source = a.id
	tr.Artists = []music.Artist{{Name: "南城来信"}}
	for i, line := range []string{"风在街角慢慢转弯", "旧站台上停着一片云", "穿过桥下的光"} {
		a.book.items = append(a.book.items, &savedLyric{Track: tr, Text: line, At: time.Duration(23+i*14) * time.Second, Saved: time.Now()})
	}
	a.book.items[0].Translation = "The wind turns at the corner."
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	saveFrame(t, dir, "book.png", tt.Image())
	tt.Resize(760, 580)
	settled(tt)
	clickShare(t, tt, Tf("Select line: %s", a.book.items[0].Text))
	settled(tt)
	saveFrame(t, dir, "book-select.png", tt.Image())
}

package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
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
	clickShare(t, tt, T("More pages"))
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

// 交错收藏按最近一次收藏排歌、按播放时间排句，不串同名歌曲、录音和账号。
func TestLyricBookGroups(t *testing.T) {
	tr := music.Track{ID: "one", Source: "fake", Name: "Same title"}
	last := &savedLyric{Track: tr, Text: "Last", At: 56 * time.Second, Saved: time.Now()}
	first := &savedLyric{Track: tr, Text: "First", Translation: "Start", At: 47 * time.Second}
	version, other, account, source := *last, *last, *last, *last
	version.Track.PlaybackID = "live"
	other.Track.ID = "two"
	account.Listener = "another"
	source.Track.Source = "elsewhere"
	book := lyricBook{items: []*savedLyric{last, &version, &account, &other, &source, first}}
	groups := book.groups("fake", "", "", 0)
	if len(groups) != 3 || len(groups[0]) != 2 || groups[0][0] != first || groups[0][1] != last || groups[1][0] != &version || groups[2][0] != &other || book.items[0] != last {
		t.Fatal("wrong groups or changed the stored order")
	}
	if hits := book.groups("fake", "", "start", 0); len(hits) != 1 || len(hits[0]) != 1 || hits[0][0] != first {
		t.Fatal("search included lines outside the match")
	}
	if recent := book.groups("fake", "", "", 1); len(recent) != 3 || len(recent[0]) != 1 || recent[0][0] != last {
		t.Fatal("old line leaked into recent saves")
	}
}

// 收起一首不影响其他歌，全部收起仍保留单句，重新展开后勾选仍能制卡。
func TestLyricBookFold(t *testing.T) {
	a := newTestApp()
	posts(a)
	a.route = route{page: pageLyricBook, src: a.id}
	for _, title := range []string{"One", "Two", "Solo"} {
		tr := song(title, title)
		tr.Source = a.id
		for _, sec := range []int{56, 47} {
			a.book.items = append(a.book.items, &savedLyric{Track: tr, At: time.Duration(sec) * time.Second, Text: title + clock(time.Duration(sec)*time.Second)})
			if title == "Solo" {
				break
			}
		}
	}
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	check := func(one, two bool) {
		t.Helper()
		settled(tt)
		for label, want := range map[string]bool{"One0:47": one, "One0:56": one, "Two0:47": two, "Two0:56": two, "Solo0:56": true} {
			if _, ok := tt.Find("Select line: " + label); ok != want {
				t.Fatalf("%s visible = %t, want %t", label, ok, want)
			}
		}
	}
	check(true, true)
	clickShare(t, tt, "One · 2 lines")
	check(false, true)
	clickShare(t, tt, "Select line: Two0:56")
	check(false, true)
	clickShare(t, tt, "Collapse all")
	check(false, false)
	clickShare(t, tt, "Expand all")
	check(true, true)
	clickShare(t, tt, "Select line: Two0:47")
	clickShare(t, tt, "Make card (2)")
	if d := a.sharing; d == nil || len(d.lines) != 2 || d.lines[0].Text != "Two0:47" || d.lines[1].Text != "Two0:56" {
		t.Fatal("folding lost the selected lines")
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
	tr.Album.ImageURL = "wind"
	giveCover(a, "wind", coverImage(s.RGB(200, 65, 120), s.RGB(68, 39, 120)))
	for i, line := range []string{"风在街角慢慢转弯", "旧站台上停着一片云", "穿过桥下的光"} {
		a.book.items = append(a.book.items, &savedLyric{Track: tr, Text: line, At: time.Duration(23+i*14) * time.Second, Saved: time.Now()})
	}
	a.book.items[0].Translation = "The wind turns at the corner."
	solo := song("two", "云的背面")
	solo.Source = a.id
	solo.Artists = []music.Artist{{Name: "橘子汽水"}}
	solo.Album.ImageURL = "cloud"
	giveCover(a, "cloud", coverImage(s.RGB(253, 200, 70), s.RGB(233, 98, 66)))
	a.book.items = append(a.book.items, &savedLyric{Track: solo, Text: "把夏天写在车窗上", At: 51 * time.Second, Saved: time.Now()})
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	saveFrame(t, dir, "book.png", tt.Image())
	tt.SetDark(true)
	tt.Resize(1360, 768)
	settled(tt)
	saveFrame(t, dir, "book-wide.png", tt.Image())
	clickShare(t, tt, T("Collapse all"))
	settled(tt)
	saveFrame(t, dir, "book-folded.png", tt.Image())
	clickShare(t, tt, T("Expand all"))
	tt.Resize(760, 580)
	settled(tt)
	clickShare(t, tt, Tf("Select line: %s", a.book.items[0].Text))
	settled(tt)
	saveFrame(t, dir, "book-select.png", tt.Image())
}

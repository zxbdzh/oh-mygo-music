package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/listening"
	"mygo-music/internal/music"
)

// 窄窗从底栏续听，暂停定位不跨章，选章后目录留下，返回原歌时仍暂停。
func TestAudiobookBar(t *testing.T) {
	a, src, ch := audiobookApp(t)
	a.pl.Cue([]music.Track{{Source: "fake", ID: "old", Name: "原曲", Duration: 40000}})
	a.pl.Seek(12 * time.Second)
	original := a.route
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	clickPlaying(t, tt, "Audiobooks")
	until(t, ch, func() bool { return a.books.cancel == nil })
	if a.route.src != listening.Source || !a.pl.Playing() || a.nowPlaying.Peek() || a.pl.Speed() != 1.75 {
		t.Fatalf("switch: %+v, problem=%+v", a.route, a.books.problem)
	}
	a.pl.TogglePlay()
	a.pl.Seek(5 * time.Second)
	settled(tt)
	clickPlaying(t, tt, "Back 15 seconds")
	if a.pl.Playing() || a.pl.Position() != 0 || a.pl.Current().ID != src.chapters[1].ID {
		t.Fatal("rewind crossed the start or resumed playback")
	}
	for range 3 {
		clickPlaying(t, tt, "Forward 15 seconds")
	}
	if a.pl.Playing() || a.pl.Position() >= a.pl.Duration() || a.pl.Position() < 39*time.Second || a.pl.Current().ID != src.chapters[1].ID {
		t.Fatalf("forward crossed the chapter end: %v / %v", a.pl.Position(), a.pl.Duration())
	}
	for range 3 {
		clickPlaying(t, tt, "Back 15 seconds")
	}
	clickPlaying(t, tt, "Forward 15 seconds")
	clickPlaying(t, tt, "Chapters")
	clickPlaying(t, tt, src.chapters[1].Name)
	if a.pl.Playing() || a.pl.Position() != 15*time.Second {
		t.Fatalf("current chapter restarted: %v", a.pl.Position())
	}
	clickPlaying(t, tt, src.chapters[2].Name)
	if !a.queueOpen.Peek() || a.pl.Current().ID != src.chapters[2].ID || a.pl.Position() != 0 {
		t.Fatal("choosing another chapter closed the drawer or resumed the old position")
	}
	clickPlaying(t, tt, "Close chapters")
	clickPlaying(t, tt, "Music")
	if a.route != original || a.pl.Playing() || a.pl.Speed() != 1.25 || a.pl.Position() != 12*time.Second || a.pl.Current().ID != "old" {
		t.Fatalf("music: %+v at %v, route %+v, want %+v", a.pl.Current(), a.pl.Position(), a.route, original)
	}
}

// 无记录时只打开番茄首页，原音乐继续，搜索直接请求书而不是单曲。
func TestAudiobookFirstUse(t *testing.T) {
	a, src, ch := audiobookApp(t)
	src.result.Latest = nil
	a.books.status.Latest = nil
	a.libOf(listening.Source).lastSearchAll = true
	a.pl.Cue([]music.Track{{Source: "fake", ID: "old", Name: "原曲"}})
	a.pl.Hold(9 * time.Second)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	clickPlaying(t, tt, "Audiobooks")
	until(t, ch, func() bool { return a.books.cancel == nil })
	settled(tt)
	if a.route.src != listening.Source || a.route.page != pageHome || a.nowPlaying.Peek() || a.pl.Current().ID != "old" || !a.pl.Playing() || a.pl.Position() != 9*time.Second {
		t.Fatal("first use must keep music and open the book source")
	}
	a.search("长街")
	if a.route.kind != music.SearchShows || a.route.src != listening.Source || a.settings.SearchAll {
		t.Fatalf("wrong search target: %+v", a.route)
	}
}

// 空队列也可打开听书；在主线程收到目录前取消，迟到结果不能改变展开状态或队列。
func TestAudiobookCancel(t *testing.T) {
	a, _, ch := audiobookApp(t)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	clickPlaying(t, tt, "Audiobooks")
	var late func()
	select {
	case late = <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("no pending catalog result")
	}
	clickPlaying(t, tt, "Cancel audiobook loading")
	late()
	if a.pl.Current() != nil || a.route.src == listening.Source || a.books.cancel != nil || a.bookMode != nil {
		t.Fatal("canceled switch took over playback")
	}
}

// 无头检查常规底栏、窄窗听书目录和身份确认，所有图片写入仓库外。
func TestAudiobookFrames(t *testing.T) {
	dir := framesDir(t)
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(i18n.English)
	a, src, ch := audiobookApp(t)
	tracks := framesTracks(a)
	a.pl.Cue(tracks)
	for i := range src.chapters {
		src.chapters[i].Album.ImageURL = tracks[1].Album.ImageURL
	}
	src.chapters[0].Description = "沿着旧城的石板路，信使在雨中寻找那盏一直亮着的灯。"
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	saveFrame(t, dir, "music-bar.png", tt.Image())
	a.nowPlaying.Set(true)
	settled(tt)
	clickPlaying(t, tt, "Audiobooks")
	until(t, ch, func() bool { return a.books.cancel == nil })
	if !a.nowPlaying.Peek() || !a.inAudiobook() {
		t.Fatal("switch closed Now Playing")
	}
	a.pl.TogglePlay()
	a.pl.SetLyrics(nil)
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "book.png", tt.Image())
	tt.Resize(880, 580)
	settled(tt)
	clickPlaying(t, tt, "Chapters")
	saveFrame(t, dir, "compact.png", tt.Image())
	a.nowPlaying.Set(false)
	settled(tt)
	clickPlaying(t, tt, "Chapters")
	saveFrame(t, dir, "drawer.png", tt.Image())
	clickPlaying(t, tt, "Close chapters")
	clickPlaying(t, tt, "Music")
	a.books.problem = &bookProblem{claim: true}
	a.books.prompt.Set(true)
	settled(tt)
	saveFrame(t, dir, "claim.png", tt.Image())
}

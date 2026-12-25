package app

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"mygo-music/internal/listening"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// 只在模拟新版的用例中声明整本目录能力；旧版继续走原来的单书续听。
type catalogSource struct {
	*bookSource
	chapters []music.Track
}

func (src *catalogSource) Listening(ctx context.Context, req listening.Request) listening.Result {
	r := src.bookSource.Listening(ctx, req)
	if req["op"] == "catalog" {
		r.Queue = append([]music.Track(nil), src.chapters...)
		r.Missing = true
		for i, t := range r.Queue {
			if t.ID == req["id"] {
				r.Index, r.Missing = i, false
			}
		}
	}
	return r
}

func audiobookApp(t *testing.T) (*app, *catalogSource, chan func()) {
	t.Helper()
	a := newTestApp()
	ch := posts(a)
	usePostedPlayer(a)
	a.pl.SetVolume(0)
	_, b := newDAVBookApp()
	b.caps["audiobook"] = true
	b.result.Legacy = 0
	src := &catalogSource{bookSource: b}
	for i, name := range []string{"第一章  雨夜", "第二章  信使", "第三章  归途"} {
		tr := music.Track{ID: "9001-800" + string(rune('1'+i)), Source: listening.Source, ShowID: "9001", Duration: 40000, Name: name}
		tr.Album.Name = "长街灯火"
		src.chapters = append(src.chapters, tr)
	}
	point := listening.Point{Track: src.chapters[1]}
	point.StartAt = 5000
	b.result.Latest = &point
	// 预读的流可能比用例多活一个回调，内存响应不在 Windows 上锁住临时文件。
	wav := testWAV(8000, make([]int16, 2*8000*40))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "chapter.wav", time.Time{}, bytes.NewReader(wav))
	}))
	t.Cleanup(server.Close)
	b.stream = func(string, string) (*music.Stream, error) {
		return &music.Stream{URL: server.URL + "/chapter.wav"}, nil
	}
	fake(a).stream = b.stream
	addFake(a, src)
	a.settings.SplitSpeed = true
	a.settings.PlaybackSpeed = 1.25
	a.pl.SetSpeed(1.25)
	a.rememberBookSpeed("guest", listening.Speed{Value: 1.75, Updated: 1})
	a.setupListening()
	until(t, ch, func() bool { return a.books.status.User != "" })
	t.Cleanup(func() {
		a.books.reset()
		a.pl.ReturnMusic(player.Session{}, 1, false, false)
	})
	return a, src, ch
}

// 听书退出重开时先等身份，暂停在原章，回音乐仍有原队列、倍率和暂停位置。
func TestAudiobookRestart(t *testing.T) {
	keptSession(t, player.Session{})
	a, _, ch := audiobookApp(t)
	tracks := []music.Track{{Source: "fake", ID: "1"}, {Source: "fake", ID: "2"}}
	a.pl.Cue(tracks)
	a.pl.Seek(12 * time.Second)
	a.startBook(bookPick{})
	until(t, ch, func() bool { return a.books.cancel == nil })
	if !a.inAudiobook() || !a.pl.Playing() || a.pl.Speed() != 1.75 || a.route.src != listening.Source || a.pl.Current().ID != "9001-8002" {
		t.Fatalf("handoff: %+v, problem=%+v", a.pl.Current(), a.books.problem)
	}
	a.pl.TogglePlay()
	a.pl.Seek(9 * time.Second)
	a.saveSession()
	b, _, _ := audiobookApp(t)
	status := b.books.status
	b.books.status = listening.Result{}
	b.restoreSession()
	if b.pl.Current() != nil {
		t.Fatal("published a chapter before account confirmation")
	}
	b.books.status = status
	b.restoreBook()
	if b.pl.Playing() || b.pl.Current().ID != "9001-8002" || b.pl.Position() != 9*time.Second || b.pl.Speed() != 1.75 {
		t.Fatalf("restored %+v at %v", b.pl.Current(), b.pl.Position())
	}
	b.returnMusic()
	if b.pl.Playing() || b.pl.Current().ID != "1" || len(b.pl.Queue()) != 2 || b.pl.Position() != 12*time.Second || b.pl.Speed() != 1.25 {
		t.Fatalf("music %+v at %v", b.pl.Current(), b.pl.Position())
	}
	c, _, _ := audiobookApp(t)
	c.books.status.User = "another"
	c.restoreSession()
	if c.pl.Playing() || c.pl.Current().ID != "1" || c.bookMode != nil {
		t.Fatal("wrong account could access the previous book")
	}
}

// 缺章时原歌继续；手动选章进入听书，之后搜索点歌只能插进音乐队列。
func TestAudiobookPick(t *testing.T) {
	a, src, ch := audiobookApp(t)
	a.pl.Cue([]music.Track{{Source: "fake", ID: "old"}, {Source: "fake", ID: "next"}})
	a.pl.Hold(7 * time.Second)
	missing := music.Track{Source: listening.Source, ShowID: "9001", ID: "9001-8999"}
	a.pl.PlayTrack([]music.Track{missing}, 0)
	until(t, ch, func() bool { return a.books.cancel == nil })
	if a.books.problem == nil || a.pl.Current().ID != "old" || !a.pl.Playing() || a.pl.Speed() != 1.25 {
		t.Fatal("missing chapter replaced music")
	}
	a.books.prompt.Set(false)
	a.route.page = pageShow
	src.chapters[2].Resume, src.chapters[2].StartAt = true, src.chapters[2].Duration
	a.playTrackFrom("", src.chapters, 2)
	until(t, ch, func() bool { return a.books.cancel == nil })
	if !a.inAudiobook() || a.pl.Current().ID != "9001-8003" || a.pl.Speed() != 1.75 || a.pl.Position() != 0 {
		t.Fatal("manual chapter did not restart at book speed")
	}
	a.route.page = pageSearch
	a.playTrackFrom("", []music.Track{{Source: "fake", ID: "pick"}}, 0)
	if a.bookMode != nil || a.pl.Current().ID != "pick" || a.pl.Speed() != 1.25 || len(a.pl.Queue()) != 3 || a.pl.Queue()[2].ID != "next" {
		t.Fatalf("inserted into chapter list: %+v", a.pl.Queue())
	}
}

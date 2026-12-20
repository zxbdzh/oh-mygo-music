package app

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// commentsApp is Now Playing showing the comments of a song, one of them
// loaded, and what the app posts, its hearts out of the way of the thumbs.
func commentsApp() (*app, *ui.Tester, chan func()) {
	a := newTestApp()
	ch := posts(a)
	without(a, "like", "isLiked")
	a.account = &music.Account{ID: "1"}
	a.pl.Cue([]music.Track{song("2", "二")})
	a.pl.SetLyrics(nil)
	a.comments = commentState{track: "\x002", lib: a.library, id: "2", loaded: true, total: 1, list: []music.Comment{{ID: "9", Text: "好听", Likes: 41}}, rev: a.comments.rev, draft: a.comments.draft, scroll: a.comments.scroll}
	a.nowPlaying.Set(true)
	a.npPane.Set(paneComments)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	return a, tt, ch
}

// 计数徽标在 ⋯ 里：同一首歌重新加载时沿用旧值，换歌后不能拿上一首的数顶上来。
func TestCommentCountHoldsWhileLoading(t *testing.T) {
	a, tt, _ := coverApp(t)
	setComments := func(c commentState) {
		c.rev, c.draft, c.scroll = a.comments.rev, a.comments.draft, a.comments.scroll
		a.comments = c
		bump(a.comments.rev)
	}
	// 换歌会收起 ⋯，要看计数得等播放页落定再展开。
	open := func() {
		settled(tt)
		if err := openNPMore(tt); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	open()
	setComments(commentState{track: "\x002", lib: a.library, id: "2", loaded: true, total: 128})
	tt.Frame()
	if a.tabCount.n != 128 {
		t.Fatalf("the count is %d once loaded", a.tabCount.n)
	}
	setComments(commentState{track: "\x002", lib: a.library, id: "2", loading: true})
	tt.Frame()
	if a.tabCount.n != 128 {
		t.Fatalf("the count went to %d while the same song loads again", a.tabCount.n)
	}
	a.comments.loading, a.comments.loaded, a.comments.total = false, true, 96
	bump(a.comments.rev)
	tt.Frame()
	if a.tabCount.n != 96 {
		t.Errorf("the count is %d once loaded", a.tabCount.n)
	}
	a.pl.Next()
	setComments(commentState{track: "\x003", lib: a.library, id: "3", loading: true})
	open()
	if a.tabCount.n != 0 {
		t.Errorf("the next song started from the previous count %d", a.tabCount.n)
	}
	a.pl.Next()
	setComments(commentState{track: "\x001", lib: a.library, id: "1", loaded: true})
	tt.Advance(time.Second)
	open()
	if a.tabCount.n != 0 {
		t.Errorf("a song without comments counts %d", a.tabCount.n)
	}
}

// 从底栏打开评论后点下一首，只刷新当前歌曲的评论，旧内容不能留在右栏。
func TestNowPlayingCommentsFollowTrack(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	fake(a).comments = func(track string, _ int) (*music.CommentPage, error) {
		return &music.CommentPage{Comments: []music.Comment{{ID: track, Text: "Comment for song " + track}}, Total: map[string]int{"1": 128, "2": 96}[track]}, nil
	}
	a.pl.Cue([]music.Track{song("1", "一"), song("2", "二")})
	a.pl.SetLyrics(nil)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click("Open Now Playing"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	until(t, ch, func() bool { return a.comments.loaded })
	if err := clickNPMore(tt, "Comments"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.tabCount.n != 128 || !tt.HasText("Comment for song 1") {
		t.Fatal("opening comments did not show the current song's comment")
	}
	if err := tt.Click("Next"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	until(t, ch, func() bool { return a.comments.loaded && a.comments.id == "2" })
	tt.Frame()
	if a.tabCount.n != 96 || a.npDrawer.Peek() != paneComments || !tt.HasText("Comment for song 2") || tt.HasText("Comment for song 1") {
		t.Fatal("the open drawer did not update to the new song")
	}
}

// Now Playing shows an episode's comments under a tab of their own beside
// what it is about, which stays chosen as the frames go.
func TestEpisodeComments(t *testing.T) {
	asked := make(chan string, 4)
	a := newTestApp()
	// 单集来源没有逐句歌词，打开评论前先停在简介页签。
	a.library.caps["lyrics"] = false
	fake(a).comments = func(track string, offset int) (*music.CommentPage, error) {
		asked <- track
		return &music.CommentPage{}, nil
	}
	a.pl.Cue([]music.Track{{ID: "13", Name: "第一期", ShowID: "5", Duration: 600000}})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Advance(time.Second)
	tt.Frame()
	if track := wait(t, asked, "the comments"); track != "13" {
		t.Fatalf("asked for the comments of %s", track)
	}
	if a.npPane.Peek() != paneShow {
		t.Fatalf("opened on pane %d", a.npPane.Peek())
	}
	if err := clickNPMore(tt, "Comments"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if a.npPane.Peek() != paneShow || a.npDrawer.Peek() != paneComments {
		t.Errorf("pane=%d drawer=%d", a.npPane.Peek(), a.npDrawer.Peek())
	}
}

// A comment's thumb likes it at once, counting the listener in, and asks the
// source to; again, it unlikes it.
func TestLikeComment(t *testing.T) {
	type call struct {
		track, id string
		like      bool
	}
	calls := make(chan call, 4)
	a, tt, _ := commentsApp()
	fake(a).likeComment = func(track, id string, like bool) error { calls <- call{track, id, like}; return nil }
	if err := tt.Click("Like"); err != nil {
		t.Fatal(err)
	}
	if c := wait(t, calls, "the like"); c != (call{"2", "9", true}) {
		t.Errorf("asked the source for %+v", c)
	}
	if cm := a.comments.list[0]; !cm.Liked || cm.Likes != 42 {
		t.Fatalf("liked %v by %d", cm.Liked, cm.Likes)
	}
	tt.Frame()
	if err := tt.Click("Unlike"); err != nil {
		t.Fatal(err)
	}
	if c := wait(t, calls, "the unlike"); c.like {
		t.Error("liked again")
	}
	if cm := a.comments.list[0]; cm.Liked || cm.Likes != 41 {
		t.Errorf("unliked: liked %v by %d", cm.Liked, cm.Likes)
	}
}

// A like the source refuses goes back, and says so.
func TestLikeCommentGoesBack(t *testing.T) {
	a, tt, ch := commentsApp()
	fake(a).likeComment = func(string, string, bool) error { return errors.New("offline") }
	toastSaid(tt) // forget anything announced before the click
	if err := tt.Click("Like"); err != nil {
		t.Fatal(err)
	}
	if !a.comments.list[0].Liked {
		t.Fatal("not liked at once")
	}
	runPost(t, ch)
	said := toastSaid(tt)
	if cm := a.comments.list[0]; cm.Liked || cm.Likes != 41 || len(said) == 0 {
		t.Errorf("liked %v by %d, toast %q", cm.Liked, cm.Likes, said)
	}
}

// Enter posts what the listener wrote, shown first of the comments once the
// source took it, emptying the field; what it refuses stays there to send
// again.
func TestPostComment(t *testing.T) {
	type call struct{ track, text string }
	calls := make(chan call, 4)
	var answer error
	a, tt, ch := commentsApp()
	fake(a).postComment = func(track, text string) (*music.Comment, error) {
		calls <- call{track, text}
		if answer != nil {
			return nil, answer
		}
		return &music.Comment{ID: "10", Text: text}, nil
	}
	if err := tt.Click("Write a comment…"); err != nil {
		t.Fatal(err)
	}

	answer = errors.New("offline")
	toastSaid(tt) // forget anything announced before the post
	tt.Type("  真好听  ")
	tt.Key(0, ui.KeyEnter)
	if c := wait(t, calls, "the comment"); c != (call{"2", "真好听"}) {
		t.Fatalf("posted %+v", c)
	}
	runPost(t, ch)
	said := toastSaid(tt)
	if len(a.comments.list) != 1 || a.comments.draft == "" || len(said) == 0 {
		t.Fatalf("refused: listed %+v, draft %q, toast %q", a.comments.list, a.comments.draft, said)
	}
	tt.Frame()

	answer = nil
	tt.Key(0, ui.KeyEnter)
	wait(t, calls, "the comment again")
	runPost(t, ch)
	tt.Frame()
	if len(a.comments.list) != 2 || a.comments.list[0].ID != "10" || a.comments.total != 2 || a.comments.draft != "" {
		t.Fatalf("listed %+v of %d, draft %q", a.comments.list, a.comments.total, a.comments.draft)
	}
}

// Posting signed out asks the listener to sign in, keeping what they wrote.
func TestPostCommentSignedOut(t *testing.T) {
	a, tt, _ := commentsApp()
	a.account = nil
	fake(a).postComment = func(string, string) (*music.Comment, error) {
		t.Error("asked the source")
		return nil, nil
	}
	if err := tt.Click("Write a comment…"); err != nil {
		t.Fatal(err)
	}
	tt.Type("真好听")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !a.signIn.open.Peek() || a.comments.draft != "真好听" {
		t.Errorf("dialog open %v, draft %q", a.signIn.open.Peek(), a.comments.draft)
	}
}

// Comments load on from where they ended, once their foot comes into view,
// and what a page shifted by new comments repeats isn't listed twice.
func TestCommentPagesOverlap(t *testing.T) {
	asked := make(chan int, 4)
	a := newTestApp()
	ch := posts(a)
	without(a, "like", "isLiked", "postComment")
	fake(a).comments = func(_ string, offset int) (*music.CommentPage, error) {
		asked <- offset
		if offset == 0 {
			return &music.CommentPage{Comments: []music.Comment{{ID: "1", Text: "一"}, {ID: "2", Text: "二"}}, More: true, Total: 3}, nil
		}
		return &music.CommentPage{Comments: []music.Comment{{ID: "2", Text: "二"}, {ID: "3", Text: "三"}}, Total: 3}, nil
	}
	a.pl.Cue([]music.Track{song("7", "宝船")})
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneComments)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if got := wait(t, asked, "the first page"); got != 0 {
		t.Fatalf("asked from %d", got)
	}
	runPost(t, ch)
	settled(tt)
	if got := wait(t, asked, "the next page"); got != 2 {
		t.Fatalf("asked from %d", got)
	}
	runPost(t, ch)
	settled(tt)
	var ids []string
	for _, cm := range a.comments.list {
		ids = append(ids, cm.ID)
	}
	if len(ids) != 3 || ids[0] != "1" || ids[1] != "2" || ids[2] != "3" || len(asked) > 0 {
		t.Errorf("listed %v, %d more asked", ids, len(asked))
	}
}

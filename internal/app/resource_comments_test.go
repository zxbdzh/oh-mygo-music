package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
	"mygo-music/internal/plugin"
)

// 只有该包装实现资源评论，基础 fakeSource 保留“不支持”的真实接口边界。
type resourceCommentSource struct{ *fakeSource }

func (s *resourceCommentSource) CommentsOf(kind, id string, offset int) (*music.CommentPage, error) {
	return s.commentsOf(kind, id, offset)
}
func (s *resourceCommentSource) LikeCommentOf(kind, id, commentID string, on bool) error {
	return s.likeCommentOf(kind, id, commentID, on)
}
func (s *resourceCommentSource) PostCommentOf(kind, id, text string) (*music.Comment, error) {
	return s.postCommentOf(kind, id, text)
}

func resourceCommentApp() (*app, *fakeSource, chan func()) {
	a := newTestApp()
	s := fake(a)
	s.commentsOf = func(string, string, int) (*music.CommentPage, error) { return &music.CommentPage{}, nil }
	s.likeCommentOf = func(string, string, string, bool) error { return nil }
	s.postCommentOf = func(_, _, text string) (*music.Comment, error) { return &music.Comment{ID: "posted", Text: text}, nil }
	a.library.src = &resourceCommentSource{s}
	a.account = &music.Account{ID: "listener"}
	return a, s, posts(a)
}

func resourceCommentPage(a *app, page pageKind) {
	a.route = route{page: page, src: a.library.id, id: "resource"}
	a.albums["resource"] = &albumData{album: &music.AlbumPage{Album: music.Album{ID: "resource", Name: "夜行专辑"}}}
	a.playlists["resource"] = &music.Playlist{ID: "resource", Name: "夜行歌单"}
	a.shows["resource"] = &showData{show: &music.Show{ID: "resource", Name: "夜行电台"}, page: paged{loaded: true}}
}

// 三类页面只在来源实现资源评论时显示入口，点击传递对应资源类型和 ID。
func TestResourceCommentsEntries(t *testing.T) {
	for _, tc := range []struct {
		name string
		page pageKind
		kind string
	}{{"album", pageAlbum, "album"}, {"playlist", pagePlaylist, "playlist"}, {"show", pageShow, "show"}} {
		for _, supported := range []bool{false, true} {
			name := tc.name + "/hidden"
			if supported {
				name = tc.name + "/supported"
			}
			t.Run(name, func(t *testing.T) {
				a, s, ch := resourceCommentApp()
				type request struct {
					kind, id string
					offset   int
				}
				asked := make(chan request, 1)
				s.commentsOf = func(kind, id string, offset int) (*music.CommentPage, error) {
					asked <- request{kind, id, offset}
					return &music.CommentPage{}, nil
				}
				if !supported {
					a.library.src = s
				}
				resourceCommentPage(a, tc.page)
				tester := ui.NewTester(a.view, 1200, 800)
				settled(tester)
				if !supported {
					if _, ok := tester.Find(T("Comments")); ok {
						t.Fatal("unsupported source exposed resource comments")
					}
					return
				}
				if err := tester.Click(T("Comments")); err != nil {
					t.Fatal(err)
				}
				if got := wait(t, asked, "resource comments"); got != (request{tc.kind, "resource", 0}) {
					t.Fatalf("comments request = %+v", got)
				}
				runPost(t, ch)
				tester.Frame()
				if a.resourceComments == nil || !a.resourceComments.comments.loaded {
					t.Fatal("resource comments did not open and load")
				}
			})
		}
	}
}

// 评论面板拦住底层页面的返回快捷键，关闭面板后仍可回到上一页。
func TestResourceCommentsBackShortcut(t *testing.T) {
	a, _, ch := resourceCommentApp()
	home := a.route
	resourceCommentPage(a, pageAlbum)
	album := a.route
	a.history = append(a.history, home)
	tester := ui.NewTester(a.view, 1200, 800)
	settled(tester)
	if err := tester.Click(T("Comments")); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool { return a.resourceComments.comments.loaded })
	settled(tester)
	tester.Key(0, ui.KeyBack)
	if a.route != album || a.resourceComments == nil {
		t.Fatal("评论面板的返回键穿透到了专辑页")
	}
	if err := tester.Click(T("Close")); err != nil {
		t.Fatal(err)
	}
	settled(tester)
	tester.Key(0, ui.KeyBack)
	if a.route != home {
		t.Fatal("关闭评论后未恢复页面返回快捷键")
	}
}

// 旧插件虽然有宿主桥接方法，缺少读评论导出时仍隐藏入口。
func TestResourceCommentsLegacyPlugin(t *testing.T) {
	lib := &library{src: &plugin.Plugin{}}
	if resourceCommenter(lib) != nil {
		t.Fatal("legacy plugin exposed comments without its commentsOf export")
	}
}

// 只导出读评论的插件露出书评入口，但不露出点赞和发言。
func TestResourceCommentsReadOnlyPlugin(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"readonly","name":"只读"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "index.js"), []byte(`export function commentsOf() { return {comments: []}; }`), 0o644)
	p, err := plugin.Load(dir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lib := &library{src: p}
	if resourceCommenter(lib) == nil {
		t.Fatal("read-only comments should show the entry")
	}
	if canLikeCommentOf(lib) || canPostCommentOf(lib) {
		t.Fatal("read-only comments should hide like and post")
	}
}

// 资源分页按原始条数推进并去重，发表新评论不会挪动服务端游标或歌曲评论状态。
func TestResourceCommentsPaginationAndIsolation(t *testing.T) {
	a, s, ch := resourceCommentApp()
	resourceCommentPage(a, pageAlbum)
	a.comments = commentState{track: "fake\x00song", lib: a.library, id: "song", draft: "歌曲草稿", loading: true, more: true, offset: 17, total: 81,
		list: []music.Comment{{ID: "song-comment", Text: "歌曲评论"}}}
	songComments := a.comments
	asked := make(chan int, 4)
	s.commentsOf = func(kind, id string, offset int) (*music.CommentPage, error) {
		if kind != "album" || id != "resource" {
			return nil, errors.New("wrong resource")
		}
		asked <- offset
		switch offset {
		case 0:
			return &music.CommentPage{Comments: []music.Comment{{ID: "a", Text: "第一条"}, {ID: "b", Text: "第二条"}}, More: true, Total: 4}, nil
		case 2:
			return &music.CommentPage{Comments: []music.Comment{{ID: "b", Text: "第二条"}, {ID: "c", Text: "第三条"}, {ID: "c", Text: "第三条"}}, More: true, Total: 4}, nil
		default:
			return &music.CommentPage{}, nil
		}
	}
	a.openResourceComments("album", "resource", "夜行专辑")
	if got := wait(t, asked, "first resource page"); got != 0 {
		t.Fatalf("first offset = %d", got)
	}
	runPost(t, ch)
	tester := ui.NewTester(a.view, 1200, 800)
	settled(tester)
	if err := tester.Click(T("Write a comment…")); err != nil {
		t.Fatal(err)
	}
	tester.Type("资源草稿")
	tester.Key(0, ui.KeyEnter)
	runPost(t, ch)
	tester.Frame()
	if err := tester.Click(T("Load More")); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, asked, "next resource page"); got != 2 {
		t.Fatalf("offset after posting = %d", got)
	}
	runPost(t, ch)
	tester.Frame()
	cs := &a.resourceComments.comments
	if len(cs.list) != 4 || cs.offset != 5 || cs.draft != "" || cs.list[0].ID != "posted" {
		t.Fatalf("resource comments = %+v", cs)
	}
	if err := tester.Click(T("Load More")); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, asked, "last resource page"); got != 5 {
		t.Fatalf("offset after duplicate page = %d", got)
	}
	runPost(t, ch)
	if cs.more {
		t.Fatal("empty page kept requesting more")
	}
	if !reflect.DeepEqual(a.comments, songComments) {
		t.Fatalf("song comments changed: %+v", a.comments)
	}
}

// 点赞和发表传资源参数，失败回滚点赞并保留草稿，成功后可取消赞并重发。
func TestResourceCommentsLikeAndPost(t *testing.T) {
	a, s, ch := resourceCommentApp()
	resourceCommentPage(a, pagePlaylist)
	s.commentsOf = func(string, string, int) (*music.CommentPage, error) {
		return &music.CommentPage{Comments: []music.Comment{{ID: "comment", Text: "保留这份歌单", Likes: 2}}, Total: 1}, nil
	}
	type likeCall struct {
		kind, id, comment string
		on                bool
	}
	likes := make(chan likeCall, 3)
	failLike := true
	s.likeCommentOf = func(kind, id, comment string, on bool) error {
		likes <- likeCall{kind, id, comment, on}
		if failLike {
			return errors.New("offline")
		}
		return nil
	}
	type postCall struct{ kind, id, text string }
	posted := make(chan postCall, 2)
	failPost := true
	s.postCommentOf = func(kind, id, text string) (*music.Comment, error) {
		posted <- postCall{kind, id, text}
		if failPost {
			return nil, errors.New("offline")
		}
		return &music.Comment{ID: "posted", Text: text}, nil
	}
	a.openResourceComments("playlist", "resource", "夜行歌单")
	runPost(t, ch)
	tester := ui.NewTester(a.view, 1200, 800)
	settled(tester)
	cs := &a.resourceComments.comments
	if err := tester.Click(T("Like")); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, likes, "resource like"); got != (likeCall{"playlist", "resource", "comment", true}) {
		t.Fatalf("like = %+v", got)
	}
	if !cs.list[0].Liked || cs.list[0].Likes != 3 || !cs.liking["comment"] {
		t.Fatal("like was not optimistic and guarded")
	}
	runPost(t, ch)
	if cs.list[0].Liked || cs.list[0].Likes != 2 || cs.liking["comment"] {
		t.Fatal("failed like was not rolled back")
	}
	failLike = false
	tester.Frame()
	if err := tester.Click(T("Like")); err != nil {
		t.Fatal(err)
	}
	wait(t, likes, "resource like retry")
	runPost(t, ch)
	tester.Frame()
	if err := tester.Click(T("Unlike")); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, likes, "resource unlike"); got.on {
		t.Fatal("unlike sent on=true")
	}
	runPost(t, ch)
	tester.Frame()
	if err := tester.Click(T("Write a comment…")); err != nil {
		t.Fatal(err)
	}
	tester.Type("  很适合夜晚  ")
	tester.Key(0, ui.KeyEnter)
	if got := wait(t, posted, "resource post"); got != (postCall{"playlist", "resource", "很适合夜晚"}) {
		t.Fatalf("post = %+v", got)
	}
	runPost(t, ch)
	if cs.draft == "" || cs.posting || len(cs.list) != 1 {
		t.Fatal("failed post lost its draft")
	}
	failPost = false
	tester.Frame()
	tester.Key(0, ui.KeyEnter)
	wait(t, posted, "resource post retry")
	runPost(t, ch)
	if cs.draft != "" || len(cs.list) != 2 || cs.total != 2 || cs.list[0].Text != "很适合夜晚" {
		t.Fatalf("posted state = %+v", cs)
	}
}

// 已退出登录时资源评论写入保留草稿并打开登录流程，避免绕过来源的身份要求。
func TestResourceCommentsSignedOut(t *testing.T) {
	a, s, ch := resourceCommentApp()
	resourceCommentPage(a, pageShow)
	a.account, a.accountAsked = nil, true
	s.postCommentOf = func(string, string, string) (*music.Comment, error) {
		t.Error("posted while signed out")
		return nil, nil
	}
	s.likeCommentOf = func(string, string, string, bool) error {
		t.Error("liked while signed out")
		return nil
	}
	a.openResourceComments("show", "resource", "夜行电台")
	runPost(t, ch)
	cs := &a.resourceComments.comments
	cs.list = []music.Comment{{ID: "comment"}}
	cs.draft = "保留草稿"
	a.postComment(cs)
	a.toggleResourceCommentLike(cs, "comment")
	if !ensureSignal(&a.signIn.open).Peek() || cs.draft != "保留草稿" || cs.posting || cs.list[0].Liked {
		t.Fatal("signed-out write did not retain its state and request sign-in")
	}
	tester := ui.NewTester(a.view, 1200, 800)
	settled(tester)
	if err := tester.Click(T("Cancel")); err != nil {
		t.Fatal(err)
	}
	if ensureSignal(&a.signIn.open).Peek() || a.resourceComments == nil || a.resourceComments.comments.draft != "保留草稿" {
		t.Fatal("取消登录后应回到原来的评论草稿")
	}
}

// 加载、点赞和发表的旧回调不能污染切换后的资源，也不能清空同 ID 新面板的草稿。
func TestResourceCommentsRejectLateResults(t *testing.T) {
	for _, operation := range []string{"load", "like", "post"} {
		for _, change := range []string{"resource", "kind", "reopen", "route", "source", "epoch"} {
			t.Run(operation+"/"+change, func(t *testing.T) {
				a, s, ch := resourceCommentApp()
				resourceCommentPage(a, pageAlbum)
				a.openResourceComments("album", "resource", "旧资源")
				runPost(t, ch)
				old := &a.resourceComments.comments
				old.list = []music.Comment{{ID: "shared", Text: "原评论", Likes: 7}}
				old.draft = "旧草稿"
				if operation == "load" {
					old.more = true
					s.commentsOf = func(string, string, int) (*music.CommentPage, error) {
						return &music.CommentPage{Comments: []music.Comment{{ID: "late", Text: "迟到"}}}, nil
					}
					a.loadResourceComments(old)
				} else if operation == "like" {
					s.likeCommentOf = func(string, string, string, bool) error { return errors.New("late failure") }
					a.toggleResourceCommentLike(old, "shared")
				} else {
					a.postResourceComment(old)
				}
				// 先取出回调但延迟执行，精确模拟主线程队列里的迟到响应。
				late := wait(t, ch, "pending resource callback")
				s.commentsOf = func(string, string, int) (*music.CommentPage, error) { return &music.CommentPage{}, nil }
				switch change {
				case "resource":
					a.openResourceComments("album", "other", "新资源")
				case "kind":
					a.openResourceComments("show", "resource", "同 ID 其他类型")
				case "reopen":
					a.resourceComments = nil
					a.openResourceComments("album", "resource", "重新打开")
				case "route":
					a.route = route{page: pageHome, src: "fake"}
				case "source":
					a.library = addFake(a, newFakeSource("other"))
				case "epoch":
					a.library.forgetPages()
				}
				if change == "resource" || change == "kind" || change == "reopen" {
					runPost(t, ch)
				}
				current := &a.resourceComments.comments
				current.draft = "保留新草稿"
				before := *current
				before.list = append([]music.Comment(nil), current.list...)
				a.toast = ""
				late()
				if !reflect.DeepEqual(*current, before) || a.toast != "" {
					t.Fatalf("late %s changed current resource or emitted a toast", operation)
				}
			})
		}
	}
}

// 首屏加载失败可以重试，发表期间新输入的草稿不会被旧提交结果清空。
func TestResourceCommentsRetryAndNewDraft(t *testing.T) {
	a, s, ch := resourceCommentApp()
	resourceCommentPage(a, pageAlbum)
	s.commentsOf = func(string, string, int) (*music.CommentPage, error) { return nil, errors.New("offline") }
	a.openResourceComments("album", "resource", "夜行专辑")
	runPost(t, ch)
	tester := ui.NewTester(a.view, 1200, 800)
	settled(tester)
	s.commentsOf = func(string, string, int) (*music.CommentPage, error) { return &music.CommentPage{}, nil }
	if err := tester.Click(T("Retry")); err != nil {
		t.Fatal(err)
	}
	runPost(t, ch)
	cs := &a.resourceComments.comments
	if !cs.loaded || cs.err != "" {
		t.Fatal("resource comments did not recover")
	}
	cs.draft = "第一段"
	a.postComment(cs)
	late := wait(t, ch, "posted comment")
	cs.draft = "继续写第二段"
	late()
	if cs.draft != "继续写第二段" || cs.posting {
		t.Fatal("post completion cleared the newer draft")
	}
	tester.Frame()
	if err := tester.Click(T("Close")); err != nil {
		t.Fatal(err)
	}
	if a.resourceComments != nil {
		t.Fatal("close left resource comments active")
	}
}

// 分栏评论能独立排序；切到小窗再返回保留草稿，Esc 回到打开评论前筛过的列表和滚动位置。
func TestResourceCommentsSplitReturn(t *testing.T) {
	a, src, ch := resourceCommentApp()
	resourceCommentPage(a, pagePlaylist)
	pl := a.playlists["resource"]
	for i := range 40 {
		id := fmt.Sprint(i)
		pl.Tracks = append(pl.Tracks, song(id, "Night "+id))
	}
	pl.Tracks = append(pl.Tracks, song("hidden", "Morning"))
	src.commentsOf = func(string, string, int) (*music.CommentPage, error) {
		return &music.CommentPage{Comments: []music.Comment{
			{ID: "new", Text: "New note", Time: 2000, Likes: 1},
			{ID: "hot", Text: "Top note", Time: 1000, Likes: 99},
		}}, nil
	}
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	clickShortcut(t, tt, T("Search Songs"))
	settled(tt)
	tt.Type("Night")
	settled(tt)
	a.pageScroll.ScrollTo(0, 240)
	settled(tt)
	before := a.pageScroll.Y()
	first, _ := a.trackList.Visible()
	clickShortcut(t, tt, T("Comments"))
	until(t, ch, func() bool { return a.resourceComments.comments.loaded })
	settled(tt)
	checkFirst := func(first, second string) {
		t.Helper()
		x, ok := tt.Find(first)
		y, found := tt.Find(second)
		if !ok || !found || x.Y >= y.Y {
			t.Fatalf("expected %s before %s, got %v %v", first, second, x, y)
		}
	}
	checkFirst("Top note", "New note")
	clickShortcut(t, tt, T("Newest"))
	settled(tt)
	checkFirst("New note", "Top note")
	clickShortcut(t, tt, T("Write a comment…"))
	tt.Type("draft")
	d := a.resourceComments
	for _, w := range []float32{760, 1180} {
		tt.Resize(w, 580)
		settled(tt)
		if a.resourceComments != d || d.comments.draft != "draft" || d.comments.list[0].ID != "new" {
			t.Fatal("resize lost the draft or changed server order")
		}
		checkFirst("New note", "Top note")
	}
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	// 缩窗后每首歌的行高变小，先验同一行；恢复原尺寸再精确对照滚动距离。
	if row, _ := a.trackList.Visible(); a.resourceComments != nil || first <= 0 || row != first || a.localSearch.query != "Night" {
		t.Fatalf("return: comments open=%t first=%v (was %v) query=%q", a.resourceComments != nil, row, first, a.localSearch.query)
	}
	tt.Resize(1180, 780)
	settled(tt)
	if y := a.pageScroll.Y(); y != before {
		t.Fatalf("scroll at original size: %v, want %v", y, before)
	}
}

// MM_FRAMES 保存专辑入口和独立评论面板，用于无窗口目视验收。
func TestResourceCommentsFrame(t *testing.T) {
	dir := framesDir(t)
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(language) })
	a, s, ch := resourceCommentApp()
	resourceCommentPage(a, pageAlbum)
	tracks := framesTracks(a)
	a.albums["resource"].album = &music.AlbumPage{Album: music.Album{ID: "resource", Name: "夜航 · Night Voyage", ImageURL: "cover:0", Artists: []music.Artist{{Name: "The Polar Lights"}}, Released: "2026"}, Tracks: tracks}
	s.commentsOf = func(string, string, int) (*music.CommentPage, error) {
		return &music.CommentPage{Comments: []music.Comment{
			{ID: "1", Author: "听风的人", Text: "这张专辑很适合夜晚慢慢听，每一首都像路上的一束光。", Likes: 42},
			{ID: "2", Author: "长夜微光", Text: "最喜欢第二首，安静又有力量。", Likes: 18, Liked: true},
			{ID: "3", Author: "沿途", Text: "把这段旋律留给下一次出发。", Likes: 7},
		}, Total: 3}, nil
	}
	tester := ui.NewTester(a.view, 1180, 780)
	tester.SetDark(false)
	settled(tester)
	saveFrame(t, dir, "album-comments.png", tester.Image())
	if err := tester.Click(T("Comments")); err != nil {
		t.Fatal(err)
	}
	until(t, ch, func() bool {
		return a.resourceComments != nil && a.resourceComments.comments.loaded
	})
	settled(tester)
	saveFrame(t, dir, "resource-comments.png", tester.Image())
	tester.SetDark(true)
	settled(tester)
	saveFrame(t, dir, "resource-comments-dark.png", tester.Image())
	tester.SetTitleBar(ui.TitleBar{Height: buttonsHeight, Right: 138})
	for _, width := range []float32{880, 760} {
		tester.Resize(width, 580)
		settled(tester)
		saveFrame(t, dir, fmt.Sprintf("resource-comments-%.0f.png", width), tester.Image())
	}
}

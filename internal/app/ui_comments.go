package app

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// commentState is the comments of the song or episode Now Playing shows,
// loaded a page at a time as they scroll, for a source that has them.
type commentState struct {
	rev     *ui.Signal[int]
	track   string // whose comments they are: its source and ID
	lib     *library
	id      string          // its ID
	kind    string          // 非空时通过 ResourceCommenter 访问资源，歌曲评论保留原接口。
	liking  map[string]bool // 资源点赞等待落地后再接受下一次操作，避免失败回滚覆盖新意图。
	list    []music.Comment
	total   int
	more    bool
	offset  int // 资源分页游标统计原始返回项，发表和去重不改变服务端分页位置。
	loaded  bool
	loading bool
	err     string
	scroll  *ui.ScrollState
	draft   string // what the listener is writing
	posting bool
}

// commentsFor makes the comments those of tr, loading their first page
// once it changed: Now Playing does it as it shows, for the count on the
// pane's tab.
func (a *app) commentsFor(tr *music.Track) *commentState {
	cs := &a.comments
	if key := tr.Source + "\x00" + tr.ID; cs.track != key {
		*cs = commentState{rev: cs.rev, track: key, lib: a.trackLib(tr), id: tr.ID}
		if cs.lib.can("comments") {
			a.loadComments()
		}
	}
	return cs
}

// loadComments loads the next page of comments.
func (a *app) loadComments() {
	cs := &a.comments
	if cs.loading || cs.lib == nil {
		return
	}
	lib, track, id, offset := cs.lib, cs.track, cs.id, len(cs.list)
	cs.loading, cs.err = true, ""
	go func() {
		page, err := answered(lib.src.Comments(id, offset))
		a.post(func() {
			if cs.track != track {
				return
			}
			defer bump(cs.rev)
			cs.loading = false
			if err != nil {
				cs.err = a.problem(lib, err, T("Couldn't load the comments"), "Comments")
				return
			}
			a.sourceResult(lib, "Comments", nil)
			cs.loaded = true
			// New comments shift the pages: those already shown come again.
			seen := make(map[string]bool, len(cs.list))
			for _, cm := range cs.list {
				seen[cm.ID] = true
			}
			for _, cm := range page.Comments {
				if !seen[cm.ID] {
					cs.list = append(cs.list, cm)
				}
			}
			cs.total, cs.more = page.Total, page.More && len(page.Comments) > 0
			if cs.total < len(cs.list) {
				cs.total = len(cs.list)
			}
		})
	}()
}

// topComments are the comments most liked, for the quiet parts of a song.
func (cs *commentState) topComments() []*music.Comment {
	var top []*music.Comment
	for i := range cs.list {
		if cs.list[i].Likes > 0 {
			top = append(top, &cs.list[i])
		}
	}
	slices.SortStableFunc(top, func(x, y *music.Comment) int { return y.Likes - x.Likes })
	return top[:min(len(top), 10)]
}

// commentCount is the count the comments' tab shows: the song's own last
// count while it loads again, so that it rolls from one to the other; a new
// song starts from zero instead of showing the previous song's count.
func (a *app) commentCount() int {
	switch cs := &a.comments; {
	case cs.loaded:
		return cs.total
	case cs.err != "":
		return 0
	}
	if a.tabCount.track != a.comments.track {
		return 0
	}
	return a.tabCount.n
}

// rollState is a count as it rolls from one value to another, and the
// song it belongs to.
type rollState struct {
	track string
	n     int
}

// 分页和换歌只刷新计数，不应重新挂载歌词或抢走输入框的焦点。
func (a *app) commentBadge(fg style.Color) {
	ui.DynamicOn(a.comments.rev.Get, func(int) {
		n := a.commentCount()
		a.tabCount = rollState{a.comments.track, n}
		text := ""
		if n > 0 {
			text = count(n)
		}
		ui.Text(text).Style(style.FontSize(12), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(fg), style.SingleLine(true)).
			ContentTransition(ui.ContentTransition{Numeric: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 420 * time.Millisecond, Bounce: 0.15}}})
	})
}

// rollLine is how far a character rolls, about a line of the tab's text.
func count(n int) string { return i18n.Count(n) }

// commentsPane lists the comments of tr, which load on as they scroll into
// view, under a place to write one, if the source takes them.
func (a *app) commentsPane(tr *music.Track) {
	c := ui.Current()
	cs := a.commentsFor(tr)
	if cs.lib.can("postComment") {
		a.commentBox(cs)
	}
	ui.DynamicOn(ensureSignal(&cs.rev).Get, func(int) { a.songCommentList(c, cs) })
}

func (a *app) songCommentList(c *ui.Context, cs *commentState) {
	if len(cs.list) == 0 {
		if cs.loading || !cs.loaded && cs.err == "" {
			ui.Column().Style(style.Grow(1), style.Padding(4, 8, 0, 0), style.Gap(2)).Children(func() {
				s := a.readingShimmer()
				s.text(13, 1.3).Style(style.Width(56), style.Margin(18, 12, 6, 12))
				commentSkeleton(s, 6)
			})
			return
		}
		ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(14)).Children(func() {
			switch {
			case cs.err != "":
				ui.Text(cs.err).Style(style.FontSize(15), style.TextColor(a.readingInk().Alpha(0.5)))
				pillButton(iconComment, T("Retry"), a.readingInk().Alpha(0.14), a.readingInk()).Key("retry").OnClick(func() {
					a.loadComments()
				})
			default:
				ui.Icon(iconComment).Style(style.Width(40), style.Height(40), style.TextColor(a.readingInk().Alpha(0.3)))
				ui.Text(T("No comments yet")).Style(style.FontSize(17), style.FontWeight(600), style.TextColor(a.readingInk().Alpha(0.45)))
			}
		})
		return
	}
	now := c.Now()
	if cs.scroll == nil {
		cs.scroll = ui.NewScrollState()
	}
	scroll := ui.ScrollView().Key("comments").Style(style.Grow(1), style.Padding(4, 8, 48, 0)).TrackScroll(cs.scroll)
	scroll.Children(func() {
		ui.Column().Style(style.Gap(2)).Children(func() {
			for i := range cs.list {
				a.commentRow(cs, &cs.list[i], now)
			}
			if cs.loading {
				commentSkeleton(a.readingShimmer(), 2)
			}
			foot := ui.Row().Key("foot").Style(style.Height(56), style.Align(style.Center), style.Justify(style.Center))
			foot.Children(func() {
				switch {
				case cs.loading:
				case cs.err != "":
					retry := pressGlass(ui.ButtonBase(), 999).Key("retry").Style(style.Padding(6, 14), style.Radius(999), style.Background(a.readingInk().Alpha(0.1))).Label(T("Retry"))
					retry.Children(func() {
						ui.Text(T("Couldn't load. Click to try again.")).Style(style.FontSize(12.5), style.TextColor(a.readingInk().Alpha(0.7)))
					})
					retry.OnClick(func() {
						a.loadComments()
					})
				case !cs.more:
					ui.Text(T("That's all the comments")).Style(style.FontSize(12), style.TextColor(a.readingInk().Alpha(0.35)))
				}
			})
			// 刚挂载时尚无布局，等页脚进入预加载范围后再请求下一页。
			if cs.more && !cs.loading && cs.err == "" {
				near := foot.InView(ui.InViewOptions{Margin: style.Pad(0, 0, c.Size().Peek().Height, 0)})
				ui.Watch(near.Get, func(visible, _ bool) {
					if visible {
						a.loadComments()
					}
				})
			}
		})
	})
}

// commentBox is where the listener writes a comment.
func (a *app) commentBox(cs *commentState) {
	// 只读书评的音源没有发言接口，不显示输入框。
	if cs.kind != "" && !canPostCommentOf(cs.lib) {
		return
	}
	bg, fg := a.readingInk().Alpha(0.14), a.readingInk()
	if cs.kind != "" {
		bg, fg = a.pal.hover.Over(a.pal.bg), a.pal.text
	}
	ui.Row().Key("comment-box").Style(style.Gap(8), style.Align(style.Center), style.Margin(0, 8, 8, 0)).Children(func() {
		draft := ui.NewSignal(cs.draft)
		in := ui.TextInput(draft).OnChange(func() { cs.draft = draft.Peek() })
		ui.Watch(ensureSignal(&cs.rev).Get, func(_, _ int) { draft.Set(cs.draft) })
		in.Placeholder(T("Write a comment…")).Key("draft").Label(T("Write a comment…")).Style(style.FontSize(13.5), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(36), style.Radius(7))
		if cs.kind == "" {
			p := a.readingPal()
			in.Style(style.Background(fg.Alpha(0.07)), style.TextColor(fg), style.PlaceholderColor(fg.Alpha(0.66)), style.CaretColor(fg),
				style.BorderColor(p.hairline), style.Hover(style.BorderColor(p.muted)), style.Focused(style.BorderColor(p.accent)))
		}
		send := pillButton(nil, T("Post"), bg, fg).Key("send")
		send.Disabled(func() bool { cs.rev.Get(); return strings.TrimSpace(draft.Get()) == "" || cs.posting })
		send.OnClick(func() { a.postComment(cs) })
		in.OnSubmit(func() { a.postComment(cs) })
	})
}

// postComment posts what the listener wrote, showing it first of the comments
// once the source took it.
func (a *app) postComment(cs *commentState) {
	if cs.kind != "" {
		a.postResourceComment(cs)
		return
	}
	text := strings.TrimSpace(cs.draft)
	lib, track, id := cs.lib, cs.track, cs.id
	if text == "" || cs.posting || lib == nil {
		return
	}
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	before := cs.draft
	cs.posting = true
	bump(cs.rev)
	go func() {
		cm, err := lib.src.PostComment(id, text)
		a.post(func() {
			if cs.track != track {
				return
			}
			defer bump(cs.rev)
			cs.posting = false
			if err != nil {
				a.actionFailed(lib, err, T("Couldn't post your comment. Try again later."), "Post Comment")
				return
			}
			a.sourceResult(lib, "Post Comment", nil)
			if cs.draft == before {
				cs.draft = ""
			}
			if cm != nil {
				cs.list = append([]music.Comment{*cm}, cs.list...)
				cs.total++
			}
		})
	}()
}

// commentRow is a comment: who wrote it, what, when, and how many liked it,
// with a thumb to like it too.
func (a *app) commentRow(cs *commentState, cm *music.Comment, now time.Time) {
	text, muted := a.readingInk().Alpha(0.92), a.readingInk().Alpha(0.72)
	if cs.kind != "" {
		text, muted = a.pal.text, a.pal.muted
	}
	ui.Row().Style(style.Padding(12), style.Gap(12), style.Radius(12), style.Align(style.Start)).Children(func() {
		if cm.AvatarURL != "" {
			a.avatar(cm.AvatarURL, 34, a.readingInk().Alpha(0.1))
		}
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(6)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(cm.Author).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				ui.Spacer()
				a.commentLike(cs, cm)
			})
			ui.Text(cm.Text).Style(style.FontSize(15), style.LineHeight(1.55), style.TextColor(text))
			if cm.Time > 0 {
				ui.Text(i18n.Ago(time.UnixMilli(cm.Time), now)).Style(style.FontSize(12), style.TextColor(muted))
			}
		})
	})
}

// commentLike is a comment's thumb, with how many liked it, which likes it
// or unlikes it, if the source lets it: in red once liked.
func (a *app) commentLike(cs *commentState, cm *music.Comment) {
	can := cs.lib.can("likeComment")
	if cs.kind != "" {
		can = resourceCommenter(cs.lib) != nil && canLikeCommentOf(cs.lib)
	}
	if !can && cm.Likes == 0 {
		return
	}
	label, fg := T("Like"), a.readingInk().Alpha(0.42)
	if cs.kind != "" {
		fg = a.pal.muted
	}
	if cm.Liked {
		label, fg = T("Unlike"), a.pal.accent
	}
	b := pressGlass(ui.ButtonBase(), 999).Style(style.Gap(4), style.Padding(3, 6), style.Margin(-3, -6), style.Radius(999), style.Align(style.Center)).FocusRing(false).Label(label).Disabled(!can)
	b.Style(style.TextColor(fg), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}}))
	if !cm.Liked && can {
		hover := a.readingInk().Alpha(0.75)
		if cs.kind != "" {
			hover = a.pal.text
		}
		b.Style(style.Hover(style.TextColor(hover)))
	}
	b.Children(func() {
		icon := iconThumb
		if cm.Liked {
			icon = iconThumbFill
		}
		ui.Icon(icon).Style(style.Width(13), style.Height(13))
		if cm.Likes > 0 {
			ui.Text(count(cm.Likes)).Style(style.FontSize(12), style.FontFeatures("tnum"))
		}
	})
	if cs.liking[cm.ID] {
		b.Disabled(true)
	}
	b.OnClick(func() {
		if cs.kind != "" {
			a.toggleResourceCommentLike(cs, cm.ID)
		} else {
			a.toggleCommentLike(cm.ID)
		}
	})
}

// toggleCommentLike likes a comment, or unlikes it, at once in the app and
// then with the source, which may refuse: it goes back then. Signed out, it
// asks the listener to sign in.
func (a *app) toggleCommentLike(id string) {
	cs := &a.comments
	lib := cs.lib
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	track, trackID, like := cs.track, cs.id, true
	if cm := cs.find(id); cm != nil {
		like = !cm.Liked
	}
	cs.setLiked(id, like)
	go func() {
		err := lib.src.LikeComment(trackID, id, like)
		a.post(func() {
			if cs.track != track {
				return
			}
			if err != nil {
				cs.setLiked(id, !like)
				a.actionFailed(lib, err, T("That didn't work. Try again later."), "Like Comment")
			} else {
				a.sourceResult(lib, "Like Comment", nil)
			}
		})
	}()
}

// find returns the comment id, or nil.
func (cs *commentState) find(id string) *music.Comment {
	for i := range cs.list {
		if cs.list[i].ID == id {
			return &cs.list[i]
		}
	}
	return nil
}

// setLiked marks the comment id liked, or not, counting the listener in or
// out.
func (cs *commentState) setLiked(id string, like bool) {
	if cm := cs.find(id); cm != nil && cm.Liked != like {
		defer bump(cs.rev)
		cm.Liked = like
		if like {
			cm.Likes++
		} else {
			cm.Likes = max(cm.Likes-1, 0)
		}
	}
}

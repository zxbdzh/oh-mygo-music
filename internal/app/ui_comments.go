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

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
// commentState is the comments of the song or episode Now Playing shows,
// loaded a page at a time as they scroll, for a source that has them.
type commentState struct {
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
	scroll  ui.ScrollState
	draft   string // what the listener is writing
	posting bool
}

// commentsFor makes the comments those of tr, loading their first page
// once it changed: Now Playing does it as it shows, for the count on the
// pane's tab.
func (a *app) commentsFor(tr *music.Track) *commentState {
	cs := &a.comments
	if key := tr.Source + "\x00" + tr.ID; cs.track != key {
		*cs = commentState{track: key, lib: a.trackLib(tr), id: tr.ID}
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

// commentCount is the count the comments' tab shows: the last song's
// while the next one's loads, so that it rolls from one to the other.
func (a *app) commentCount() int {
	switch cs := &a.comments; {
	case cs.loaded:
		return cs.total
	case cs.err != "":
		return 0
	}
	return a.tabCount.n
}

// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
// rollState is a count as it rolls from one value to another.
type rollState struct {
	n    int
	up   bool       // whether it went up, last it changed
	exit *ui.Motion // where the characters shown go as it changes
}

// rollLine is how far a character rolls, about a line of the tab's text.
const rollLine = 16

// rollCount shows n as text, each character in a slot of its own, as
// the wheels of a counter: one that changes rolls out as the next rolls
// in, upward as n grows and downward as it shrinks, the others staying.
func rollCount(st *rollState, n int, text string, fg style.Color) {
	if n != st.n {
		st.up = n > st.n
		dir := float32(1)
		if !st.up {
			dir = -1
		}
		if st.exit != nil {
			// The characters shown leave from this frame on, which first
			// knows the way.
			st.exit.Y = -dir * rollLine
		}
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		st.n, st.exit = n, &ui.Motion{}
	}
	dir := float32(1)
	if !st.up {
		dir = -1
	}
	chars := []rune(text)
	// Clipped to its line, a character leaves out of sight.
	ui.Row().Style(style.Overflow(style.ClipY)).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, ch := range chars {
			// Slots go by their place from the right, as the wheels of a
			// counter do: the units are always the last.
			k := len(chars) - 1 - i
			roll := ui.Animation{Spring: ui.SpringOptions{Duration: 420 * time.Millisecond, Bounce: 0.15}, Delay: time.Duration(k) * 30 * time.Millisecond}
			// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
			// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
			slot := ui.Box().Key(k).Transition(ui.ElementTransition{
				Animation: &roll, Size: true,
				Enter: &ui.Motion{Y: dir * rollLine, Collapse: true},
				Exit:  &ui.Motion{Collapse: true},
			})
			slot.Children(func() {
				ui.Text(string(ch)).Key(ch).Style(style.FontSize(13), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(fg)).
					Transition(ui.ElementTransition{Animation: &roll, Colors: true, Enter: &ui.Motion{Y: dir * rollLine}, Exit: st.exit})
			})
		}
	})
}

// count formats a count shortly, as people read it in the listener's language.
func count(n int) string { return i18n.Count(n) }

// commentsPane lists the comments of tr, which load on as they scroll into
// view, under a place to write one, if the source takes them.
func (a *app) commentsPane(tr *music.Track) {
	c := ui.Current()
	cs := a.commentsFor(tr)
	if cs.lib.can("postComment") {
		a.commentBox(cs)
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(cs.list) == 0 {
		if cs.loading || !cs.loaded && cs.err == "" {
			ui.Column().Style(style.Grow(1), style.Padding(4, 8, 0, 0), style.Gap(2)).Children(func() {
				s := npShimmer()
				s.text(13, 1.3).Style(style.Width(56), style.Margin(18, 12, 6, 12))
				commentSkeleton(s, 6)
			})
			return
		}
		ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(14)).Children(func() {
			switch {
			case cs.err != "":
				ui.Text(cs.err).Style(style.FontSize(15), style.TextColor(white.Alpha(0.5)))
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				pillButton(iconComment, T("Retry"), white.Alpha(0.14), white).Key("retry").OnClick(func() {
					a.loadComments()
				})
			default:
				ui.Icon(iconComment).Style(style.Width(40), style.Height(40), style.TextColor(white.Alpha(0.3)))
				ui.Text(T("No comments yet")).Style(style.FontSize(17), style.FontWeight(600), style.TextColor(white.Alpha(0.45)))
			}
		})
		return
	}
	now := c.Now()
	scroll := ui.ScrollView().Key("comments").Style(style.Grow(1), style.Padding(4, 8, 48, 0)).TrackScroll(&cs.scroll)
	var end ui.Rect
	scroll.Children(func() {
		ui.Column().Style(style.Gap(2)).Children(func() {
			for i := range cs.list {
				// TODO(mygo 1.0): commentRow no longer takes a context: give the key to the element it makes with .Key
				a.commentRow(cs, &cs.list[i], now)
			}
			if cs.loading {
				// TODO(mygo 1.0): commentSkeleton no longer takes a context: give the key to the element it makes with .Key
				commentSkeleton(npShimmer(), 2)
			}
			ui.Row().Key("foot").Style(style.Height(56), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				switch {
				case cs.loading:
				case cs.err != "":
					retry := ui.ButtonBase().Key("retry").Style(style.Padding(6, 14), style.Radius(999), style.Background(white.Alpha(0.1))).Label(T("Retry"))
					retry.Children(func() {
						ui.Text(T("Couldn't load. Click to try again.")).Style(style.FontSize(12.5), style.TextColor(white.Alpha(0.7)))
					})
					retry.OnClick(func() {
						a.loadComments()
					})
				case !cs.more:
					ui.Text(T("That's all the comments")).Style(style.FontSize(12), style.TextColor(white.Alpha(0.35)))
				}
			})
			end = ui.Box().Key("end").Style(style.Height(0)).Bounds()
		})
	})
	// The next page, once the foot is within a screen of coming into view.
	if box := scroll.Bounds(); cs.more && !cs.loading && cs.err == "" && end.W > 0 && end.Y < box.Y+box.H*2 {
		a.loadComments()
	}
}

// commentBox is where the listener writes a comment.
func (a *app) commentBox(cs *commentState) {
	// 只读书评的音源没有发言接口，不显示输入框。
	c := ui.Current()
	if cs.kind != "" && !canPostCommentOf(cs.lib) {
		return
	}
	bg, fg := white.Alpha(0.14), white
	if cs.kind != "" {
		bg, fg = a.pal.hover.Over(a.pal.bg), a.pal.text
	}
	ui.Row().Key("comment-box").Style(style.Gap(8), style.Align(style.Center), style.Margin(0, 8, 8, 0)).Children(func() {
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep cs.draft in a *ui.Signal and pass it
		in := ui.TextInput(&cs.draft).Placeholder(T("Write a comment…")).Key("draft").Label(T("Write a comment…")).Style(style.FontSize(13.5), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		send := pillButton(nil, T("Post"), bg, fg).Key("send")
		if strings.TrimSpace(cs.draft) == "" || cs.posting {
			// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
			send.Disabled(true).Style(ui.LiveOpacity(0.5))
		}
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
		if send.Clicked() || in.Submitted() {
			a.postComment(cs)
		}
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
	cs.posting = true
	go func() {
		cm, err := lib.src.PostComment(id, text)
		a.post(func() {
			if cs.track != track {
				return
			}
			cs.posting = false
			if err != nil {
				a.actionFailed(lib, err, T("Couldn't post your comment. Try again later."), "Post Comment")
				return
			}
			a.sourceResult(lib, "Post Comment", nil)
			cs.draft = ""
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
	text, muted := white.Alpha(0.92), white.Alpha(0.6)
	if cs.kind != "" {
		text, muted = a.pal.text, a.pal.muted
	}
	ui.Row().Style(style.Padding(12), style.Gap(12), style.Radius(12), style.Align(style.Start)).Children(func() {
		a.avatar(cm.AvatarURL, 34, white.Alpha(0.1))
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(6)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(cm.Author).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				ui.Spacer()
				// TODO(mygo 1.0): commentLike no longer takes a context: give the key to the element it makes with .Key
				a.commentLike(cs, cm)
			})
			ui.Text(cm.Text).Style(style.FontSize(15), style.LineHeight(1.55), style.TextColor(text))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if cm.Time > 0 {
				// TODO(mygo 1.0): .TextColor(muted.Alpha(0.7)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(i18n.Ago(time.UnixMilli(cm.Time), now)).Style(style.FontSize(11.5), style.TextColor(muted.Alpha(0.7)))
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
	label, fg := T("Like"), white.Alpha(0.42)
	if cs.kind != "" {
		fg = a.pal.muted
	}
	if cm.Liked {
		label, fg = T("Unlike"), a.pal.accent
	}
	b := ui.ButtonBase().Style(style.Gap(4), style.Padding(3, 6), style.Margin(-3, -6), style.Radius(999), style.Align(style.Center)).FocusRing(false).Label(label).Disabled(!can)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() && !cm.Liked && can {
		fg = white.Alpha(0.75)
		if cs.kind != "" {
			fg = a.pal.text
		}
	}
	// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): animations keyed on an element are gone: ui.AnimateColorTo(func() style.Color { … }, a) or ui.NewAnimatedColor, made once (see docs/ui/migration.md#animation)
	b.Style(style.TextColor(b.AnimateColor("fg", fg, ui.Animation{Duration: 120 * time.Millisecond})))
	b.Children(func() {
		icon := iconThumb
		if cm.Liked {
			icon = iconThumbFill
		}
		ui.Icon(icon).Style(style.Width(13), style.Height(13))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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
		cm.Liked = like
		if like {
			cm.Likes++
		} else {
			cm.Likes = max(cm.Likes-1, 0)
		}
	}
}

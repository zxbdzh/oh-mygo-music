package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 资源评论拥有自己的实例，打开或关闭资源不会改写正在播放的歌曲评论。
type resourceCommentsDialog struct {
	comments commentState
	title    string
	route    route
	epoch    uint64
}

func resourceCommenter(lib *library) music.ResourceCommenter {
	if lib == nil {
		return nil
	}
	source, _ := lib.src.(music.ResourceCommenter)
	// 插件桥接统一实现接口，仍须核验实际导出：只要读评论能用就先露出入口，
	// 点赞和发言按各自导出的能力单独隐藏，避免只读音源连带看不到书评。
	if p := pluginOf(lib); p != nil && !p.Can("commentsOf") {
		return nil
	}
	return source
}

// canLikeCommentOf 与 canPostCommentOf 只限制写操作；
// 非插件音源没有导出表，按接口存在处理，沿用原有行为。
func canLikeCommentOf(lib *library) bool {
	if p := pluginOf(lib); p != nil {
		return p.Can("likeCommentOf")
	}
	return true
}

func canPostCommentOf(lib *library) bool {
	if p := pluginOf(lib); p != nil {
		return p.Can("postCommentOf")
	}
	return true
}

func (a *app) resourceCommentsButton(kind, id, title string) {
	c := ui.Current()
	if id == "" || resourceCommenter(a.library) == nil {
		return
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	pillButton(iconComment, T("Comments"), a.pal.hover.Over(a.pal.bg), a.pal.text).Key("resource-comments").OnClick(func() {
		a.openResourceComments(kind, id, title)
	})
}

func (a *app) openResourceComments(kind, id, title string) {
	lib := a.library
	if id == "" || resourceCommenter(lib) == nil {
		return
	}
	d := &resourceCommentsDialog{
		comments: commentState{lib: lib, kind: kind, id: id, liking: map[string]bool{}},
		title:    title, route: a.route, epoch: lib.pageEpoch,
	}
	a.resourceComments = d
	a.loadResourceComments(&d.comments)
}

func (a *app) resourceCommentsCurrent(cs *commentState) bool {
	d := a.resourceComments
	// 实例还区分关闭后重开同一资源；来源失效或路由改变时丢弃迟到结果。
	return d != nil && &d.comments == cs && a.route == d.route && a.library == cs.lib && a.libraryCurrent(cs.lib, d.epoch)
}

func (a *app) loadResourceComments(cs *commentState) {
	source := resourceCommenter(cs.lib)
	if source == nil || cs.loading || cs.loaded && !cs.more || !a.resourceCommentsCurrent(cs) {
		return
	}
	kind, id, offset := cs.kind, cs.id, cs.offset
	cs.loading, cs.err = true, ""
	go func() {
		page, err := answered(source.CommentsOf(kind, id, offset))
		a.post(func() {
			if !a.resourceCommentsCurrent(cs) {
				return
			}
			cs.loading = false
			if err != nil {
				cs.err = a.problem(cs.lib, err, T("Couldn't load the comments"), "Comments Of")
				return
			}
			a.sourceResult(cs.lib, "Comments Of", nil)
			seen := make(map[string]bool, len(cs.list))
			for _, cm := range cs.list {
				seen[cm.ID] = true
			}
			for _, cm := range page.Comments {
				if !seen[cm.ID] {
					cs.list = append(cs.list, cm)
					seen[cm.ID] = true
				}
			}
			// 服务端分页位置独立于本地发表和去重，重试仍从同一位置开始。
			cs.offset += len(page.Comments)
			cs.loaded, cs.more = true, page.More && len(page.Comments) > 0
			cs.total = max(page.Total, len(cs.list))
		})
	}()
}

func (a *app) toggleResourceCommentLike(cs *commentState, commentID string) {
	source := resourceCommenter(cs.lib)
	cm := cs.find(commentID)
	if source == nil || cm == nil || cs.liking[commentID] || !canLikeCommentOf(cs.lib) || !a.resourceCommentsCurrent(cs) {
		return
	}
	if cs.lib.signedOut() {
		a.promptSignIn(cs.lib)
		return
	}
	kind, id, like := cs.kind, cs.id, !cm.Liked
	cs.liking[commentID] = true
	cs.setLiked(commentID, like)
	go func() {
		err := source.LikeCommentOf(kind, id, commentID, like)
		a.post(func() {
			if !a.resourceCommentsCurrent(cs) {
				return
			}
			delete(cs.liking, commentID)
			if err != nil {
				cs.setLiked(commentID, !like)
				a.actionFailed(cs.lib, err, T("That didn't work. Try again later."), "Like Comment Of")
				return
			}
			a.sourceResult(cs.lib, "Like Comment Of", nil)
		})
	}()
}

func (a *app) postResourceComment(cs *commentState) {
	source := resourceCommenter(cs.lib)
	text := strings.TrimSpace(cs.draft)
	if source == nil || text == "" || cs.posting || !canPostCommentOf(cs.lib) || !a.resourceCommentsCurrent(cs) {
		return
	}
	if cs.lib.signedOut() {
		a.promptSignIn(cs.lib)
		return
	}
	kind, id, draft := cs.kind, cs.id, cs.draft
	cs.posting = true
	go func() {
		cm, err := source.PostCommentOf(kind, id, text)
		a.post(func() {
			if !a.resourceCommentsCurrent(cs) {
				return
			}
			cs.posting = false
			if err != nil {
				a.actionFailed(cs.lib, err, T("Couldn't post your comment. Try again later."), "Post Comment Of")
				return
			}
			a.sourceResult(cs.lib, "Post Comment Of", nil)
			// 发送过程中继续输入的新草稿应留下，失败也保留原稿供重试。
			if cs.draft == draft {
				cs.draft = ""
			}
			if cm != nil {
				if existing := cs.find(cm.ID); existing != nil {
					*existing = *cm
				} else {
					cs.list = append([]music.Comment{*cm}, cs.list...)
					cs.total++
				}
			}
		})
	}()
}

func (a *app) resourceCommentsView() {
	c := ui.Current()
	d := a.resourceComments
	open := d != nil && a.resourceCommentsCurrent(&d.comments)
	p := a.pal
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	ui.DialogBase(&open, func(backdrop, panel ui.Element) {
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		sz := c.Size().Get()
		w, h := sz.Width, sz.Height
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		panel.Style(s.Width(min(640, w-32))).Height(min(600, h-32)).Padding(20).Gap(12).Radius(14).
			Background(p.bg).TextColor(p.text).Border(1, p.hairline).Label(T("Comments"))
		panel.Children(func() {
			cs := &d.comments
			ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(T("Comments")).Style(s.FontSize(19), s.FontWeight(700))
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(d.title).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true))
				})
				// TODO(mygo 1.0): this handler changes open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				iconButton(iconX, 18, p.muted, T("Close")).Key("close-resource-comments").OnClick(func() {
					open = false
				})
			})
			a.commentBox(cs)
			ui.ScrollView().Key("resource-comment-list").Style(s.Grow(1), s.MinHeight(0)).TrackScroll(&cs.scroll).Children(func() {
				ui.Column().Style(s.Gap(4)).Children(func() {
					now := c.Now()
					for i := range cs.list {
						// TODO(mygo 1.0): commentRow no longer takes a context: give the key to the element it makes with .Key
						a.commentRow(cs, &cs.list[i], now)
					}
					ui.Row().Key("resource-comment-foot").Style(s.Padding(16), s.Gap(10), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						switch {
						case cs.loading:
							// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(T("Loading…")).Style(s.FontSize(13), s.TextColor(p.muted))
						case cs.err != "":
							// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(cs.err).Style(s.FontSize(13), s.TextColor(p.muted), s.Shrink(1), s.MinWidth(0))
							ui.Button(T("Retry")).Key("retry-resource-comments").OnClick(func() {
								a.loadResourceComments(cs)
							})
						case cs.more:
							ui.Button(T("Load More")).Key("more-resource-comments").OnClick(func() {
								a.loadResourceComments(cs)
							})
						case len(cs.list) == 0:
							// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(T("No comments yet")).Style(s.FontSize(14), s.TextColor(p.muted))
						default:
							// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(T("That's all the comments")).Style(s.FontSize(12), s.TextColor(p.muted))
						}
					})
				})
			})
		})
	}).Key("resource-comments-dialog")

	if !open {
		a.resourceComments = nil
	}
}

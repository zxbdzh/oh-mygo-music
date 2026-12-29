package app

import (
	"cmp"
	"slices"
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
	order    int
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
	if id == "" || resourceCommenter(a.library) == nil {
		return
	}
	button := a.collectionAction(iconComment, T("Comments")).Key("resource-comments")
	a.commentHint(button, a.library, kind, id)
	button.OnClick(func() {
		if a.resourceCommentsOpen.Peek() {
			a.resourceCommentsOpen.Set(false)
			return
		}
		a.openResourceComments(kind, id, title)
	})
}

func (a *app) openResourceComments(kind, id, title string) {
	lib := a.library
	if id == "" || resourceCommenter(lib) == nil {
		return
	}
	d := &resourceCommentsDialog{
		comments: commentState{rev: ui.NewSignal(0), scroll: ui.NewScrollState(), lib: lib, kind: kind, id: id, liking: map[string]bool{}},
		title:    title, route: a.route, epoch: lib.pageEpoch,
	}
	a.resourceComments = d
	a.resourceCommentsOpen.Set(true)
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
	bump(cs.rev)
	go func() {
		page, err := answered(source.CommentsOf(kind, id, offset))
		a.post(func() {
			if !a.resourceCommentsCurrent(cs) {
				return
			}
			defer bump(cs.rev)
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
			defer bump(cs.rev)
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
	bump(cs.rev)
	go func() {
		cm, err := source.PostCommentOf(kind, id, text)
		a.post(func() {
			if !a.resourceCommentsCurrent(cs) {
				return
			}
			defer bump(cs.rev)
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
	open := a.resourceCommentsOpen
	ui.Watch(open.Get, func(shown, _ bool) {
		if !shown {
			a.resourceComments = nil
		}
	})
	// 分栏时评论就在曲目列中；收窄后仅更换容器，不重发请求、不丢失草稿。
	ui.Show(func() bool { return open.Get() && !a.splitDetail() }, func() {
		p := a.pal
		a.dialog(open, func(backdrop, panel ui.Element) {
			backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
			fitWindowDialog(backdrop, panel, func() ui.Size {
				sz := c.Size().Get()
				return ui.Size{Width: min(640, sz.Width-32), Height: min(600, sz.Height-32)}
			})
			panel.Style(s.Padding(20), s.Radius(14), s.Background(p.bg), s.TextColor(p.text), s.BorderWidth(1), s.BorderColor(p.hairline)).Label(T("Comments"))
			a.resourceCommentPanel(panel, false)
		})
	})
}

func (a *app) resourceCommentPanel(panel ui.Element, inline bool) {
	d := a.resourceComments
	if d == nil || !a.resourceCommentsCurrent(&d.comments) {
		return
	}
	cs, p := &d.comments, a.pal
	closePanel := func() { a.resourceCommentsOpen.Set(false) }
	panel.Style(s.Gap(12)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			if inline {
				label := T("Songs")
				if cs.kind == "show" {
					label = T("Episodes")
				}
				pillButton(iconBack, label, s.Transparent, p.muted).OnClick(closePanel)
			}
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text(func() string {
					cs.rev.Get()
					if cs.total > 0 {
						return T("Comments") + " · " + count(cs.total)
					}
					return T("Comments")
				}).Style(s.FontSize(19), s.FontWeight(700), s.SingleLine(true)).TooltipTruncated()
				if !inline {
					ui.Text(d.title).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
				}
			})
			ui.Show(func() bool { cs.rev.Get(); return len(cs.list) > 1 }, func() {
				segmented(&d.order, func(i int) {
					d.order = i
					cs.scroll.ScrollTo(0, 0)
					bump(cs.rev)
				}, T("Most liked"), T("Newest")).Tooltip(T("Sort loaded comments"))
			})
			iconButton(iconX, 18, p.muted, T("Close")).Key("close-resource-comments").OnClick(closePanel)
		})
		a.commentBox(cs)
		ui.ScrollView().Key("resource-comment-list").Style(s.Grow(1), s.MinHeight(0)).TrackScroll(cs.scroll).Children(func() {
			ui.DynamicOn(cs.rev.Get, func(int) {
				now := ui.Current().Now()
				// 只对已取到的评论排序，服务端分页顺序与点赞回写仍用原列表。
				rows := make([]*music.Comment, len(cs.list))
				for i := range cs.list {
					rows[i] = &cs.list[i]
				}
				slices.SortStableFunc(rows, func(a, b *music.Comment) int {
					if d.order == 1 {
						return cmp.Compare(b.Time, a.Time)
					}
					return cmp.Compare(b.Likes, a.Likes)
				})
				for _, cm := range rows {
					a.commentRow(cs, cm, now)
				}
				ui.Row().Key("resource-comment-foot").Style(s.Padding(16), s.Gap(10), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					switch {
					case cs.loading:
						ui.Text(T("Loading…")).Style(s.FontSize(13), s.TextColor(p.muted))
					case cs.err != "":
						ui.Text(cs.err).Style(s.FontSize(13), s.TextColor(p.muted), s.Shrink(1), s.MinWidth(0))
						actionButton(T("Retry")).Key("retry-resource-comments").OnClick(func() {
							a.loadResourceComments(cs)
						})
					case cs.more:
						actionButton(T("Load More")).Key("more-resource-comments").OnClick(func() {
							a.loadResourceComments(cs)
						})
					case len(cs.list) == 0:
						ui.Text(T("No comments yet")).Style(s.FontSize(14), s.TextColor(p.muted))
					default:
						ui.Text(T("That's all the comments")).Style(s.FontSize(12), s.TextColor(p.muted))
					}
				})
			})
		})
	})
}

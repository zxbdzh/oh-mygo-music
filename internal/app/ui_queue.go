package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

type queueViewState struct {
	list    *ui.ListElement[int, uint64]
	current uint64
	// shown 是上一份排过版的清单的当前条目；和当前条目不同才算自然切歌。同一轮里连着建两份清单时，后一份照样按切歌处理。
	shown     uint64
	following bool
	// 清单会随底栏重建。上一份清单显示着哪些行、最上面一行的条目 ID、位置、被切掉的高度和视野高度都记在这里，
	// 重建后据此决定要不要跟随当前项、回到原处，而不是跳回顶部。ids 和 rows 属于 list 那一份。
	seenFirst, seenLast int
	topID               uint64
	topRow              int
	topCut              float32
	topViewH            float32
	ids                 []uint64
	rows                map[uint64]ui.Element
}

// 待播增删反馈的节奏：展开从容，合拢稍快，短亮在展开后淡出，图标只轻跳一下。
var (
	queueGrowEase  = ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseOut}
	queueCloseEase = ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut}
	queueFlashEase = ui.Animation{Duration: 800 * time.Millisecond, Ease: ui.EaseInOut}
	queueNudgeEase = ui.Animation{Duration: 360 * time.Millisecond, Ease: ui.EaseOut}
)

func (a *app) setNowPlayingDrawer(pane int) {
	if pane == paneQueue {
		a.queuePaneView.shown, a.queuePaneView.topID = 0, 0
	}
	a.npDrawer.Set(pane)
}

func (a *app) toggleNowPlayingDrawer(pane int) {
	if a.npDrawer.Peek() == pane {
		pane = 0
	}
	a.setNowPlayingDrawer(pane)
}

func (a *app) closeNowPlayingDrawer() bool {
	if a.npDrawer.Peek() == 0 {
		return false
	}
	a.setNowPlayingDrawer(0)
	return true
}

func (a *app) barCommentsButton(tr *music.Track, p palette, wide bool) {
	active := func() bool { return a.nowPlaying.Get() && a.npDrawer.Get() == paneComments }
	label := T("Song comments")
	b := barButton(iconButtonDyn(func() *ui.SVG { return iconComment }, 16, func() s.Color {
		if active() {
			return p.accent
		}
		return p.muted
	}, func() string { return label })).Key("bar-comments").Style(s.Width(30)).Checked(active)
	if tr != nil {
		a.commentHint(b, a.trackLib(tr), "song", tr.ID)
	}
	b.OnClick(func() {
		a.queueOpen.Set(false)
		if !a.nowPlaying.Peek() {
			a.npPane.Set(a.songReadingPane(tr))
			a.nowPlaying.Set(true)
			a.setNowPlayingDrawer(paneComments)
			return
		}
		a.choosePane(paneComments)
	})
	if wide {
		b.Children(func() {
			ui.DynamicOn(a.comments.rev.Get, func(int) {
				// 复用已加载的计数，浏览时不为角标发请求，也不显示上一首的数量。
				if a.comments.track != tr.Source+"\x00"+tr.ID || a.commentCount() <= 0 {
					return
				}
				n := count(a.commentCount())
				if a.commentCount() > 99 {
					n = "99+"
				}
				ui.Text(n).Style(s.Position(s.Absolute), s.Top(-5), s.Right(-4), s.PaddingX(3), s.Radius(7),
					s.FontSize(10), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(p.text), s.Background(p.bg)).PassThrough(true)
			})
		})
	}
}

func (a *app) queueDrawerButton(p palette) {
	c := ui.Current()
	openPlaying := a.nowPlaying.Peek()
	label, title, closeLabel := T("Queue"), T("Up Next"), T("Close Queue")
	if a.inAudiobook() {
		label, title, closeLabel = T("Chapters"), T("Chapters"), T("Close chapters")
	}
	// 改动不在视野里时图标轻跳一下；进度挂在主视图上，按钮重建也不丢。
	button := barButton(iconButtonDyn(func() *ui.SVG { return iconUpNext }, 16, func() s.Color {
		if a.queueOpen.Get() || a.npDrawer.Get() == paneQueue || a.queueNudgeK() < 1 {
			return p.accent
		}
		return p.muted
	}, func() string { return label })).Key("queue").Ref(&a.queueButton).Disabled(a.pl.Current() == nil)
	button.Style(s.Scale(func() float32 {
		k := a.queueNudgeK()
		return 1 + 0.7*k*(1-k)
	}))
	a.queueHint(button, title)
	if !a.inAudiobook() {
		a.queueDrop(button, nil, 0)
	}
	button.OnClick(func() {
		if a.nowPlaying.Peek() {
			if a.npPane.Peek() == paneWallGrid {
				a.toggleNowPlayingDrawer(paneQueue)
			} else {
				a.choosePane(paneQueue)
			}
			return
		}
		a.queueOpen.Set(!a.queueOpen.Peek())
		if a.queueOpen.Peek() {
			a.queueDrawer.shown, a.queueDrawer.topID = 0, 0
		}
	})
	if openPlaying {
		return
	}
	a.popover(button, a.queueOpen, func(panel ui.Element) {
		size := c.Size()
		panel.Key("queue-drawer").Style(
			s.Margin(10, 0, 10, 0), s.Width(func() float32 { return min(size.Get().Width-32, max(380, queueDrawerWidth(size.Get().Width))) }),
			s.Height(func() float32 { return max(200, size.Get().Height-playerBarHeight-topBar()-32) }),
			s.Radius(12), s.Background(p.sidebar), s.BorderWidth(1), s.BorderColor(p.hairline),
			s.Shadow(s.BoxShadow{X: 0, Y: 8, Blur: 28, Spread: -4, Color: s.RGBA(0, 0, 0, 0.18)}),
			s.TextColor(p.text), s.Padding(12), s.Gap(8))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(title).Style(s.FontSize(18), s.FontWeight(600), s.NoShrink(true), s.SingleLine(true))
			ui.Spacer()
			a.queueSourceLink(p.muted)
			close := autoFocusClose(16, p.muted, closeLabel).Key("close-queue")
			close.OnClick(func() {
				a.queueOpen.Set(false)
				a.queueButton.Focus()
			})
		})
		ui.DynamicOn(a.ps.queueRev.Get, func(int) { a.queueDrawerContents(&a.queueDrawer, p.text, true) })
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: (playerBarHeight-32)/2 + 8})
}

// queueNudgeK 是队列图标轻跳的进度。按钮也会在根视图之外构建（只搭底栏的用例），那时没有这个动画，按已跳完处理。
func (a *app) queueNudgeK() float32 {
	if a.queueNudge == nil {
		return 1
	}
	return a.queueNudge.Get()
}

// 播放页、MV、律动和封面墙按相同宽度给右栏让位。
func queueDrawerWidth(w float32) float32 {
	return min(w*0.46, max(350, min(492, w*0.37)))
}

// queueEdited 认出用户往待播里插入或移除了条目，只让看得见的那一处去表现：
// 清单开着且那一行在视野里时，新行在原位展开并短亮，被移除行下面的行合拢；否则只有底栏的队列图标回应。
// 换队列、整批替换和电台补歌都不算。
func (a *app) queueEdited(prev, now []uint64) {
	a.queueTold = false
	if prev == nil || len(prev) == 0 || len(now) == 0 || !a.motionOK || a.queueGrowK == nil {
		return
	}
	inPrev := make(map[uint64]bool, len(prev))
	for _, id := range prev {
		inPrev[id] = true
	}
	inNow := make(map[uint64]bool, len(now))
	for _, id := range now {
		inNow[id] = true
	}
	var came map[uint64]bool
	gone := -1
	for _, id := range now {
		if !inPrev[id] && !a.pl.FromRadio(id) {
			if came == nil {
				came = map[uint64]bool{}
			}
			came[id] = true
		}
	}
	for k, id := range prev {
		if inNow[id] || a.pl.FromRadio(id) {
			continue
		}
		if gone >= 0 {
			return // 一次移除了不止一条：整批操作，不表现
		}
		gone = k
	}
	if len(came) > 0 && gone >= 0 {
		return // 有增有减：换了队列
	}
	switch {
	case len(came) > 0:
		visible := map[uint64]bool{}
		for k, id := range now {
			if came[id] && a.queueSeen(k) {
				visible[id] = true
			}
		}
		if len(visible) > 0 {
			a.queueOpening, a.queueClosing = visible, nil
			a.queueGrowK.Jump(0)
			a.queueFlashK.Jump(0)
			a.queueGrowK.Set(1)
			a.queueFlashK.Set(1)
			bump(a.queueFXRev)
			a.queueTold = true
			return
		}
	case gone >= 0 && a.queueSeen(gone):
		closing := map[uint64]bool{}
		for _, id := range prev[gone+1:] {
			closing[id] = true
		}
		a.queueOpening, a.queueClosing = nil, closing
		a.queueCloseK.Jump(0)
		a.queueCloseK.Set(1)
		bump(a.queueFXRev)
		a.queueTold = true
		return
	case gone < 0:
		return
	}
	if n := a.queueNudge; n != nil && !a.barHidden() {
		n.Jump(0)
		n.Set(1)
		a.queueTold = true
	}
}

// barHidden 报告此刻是不是舞台或 MV：它们不显示底栏，队列图标也就看不到。
func (a *app) barHidden() bool {
	pane := a.npPane.Peek()
	return a.nowPlaying.Peek() && (pane == paneStage || pane == paneMV)
}

// queueSeen 报告待播清单里第 row 行是否正显示在打开着的清单里。
func (a *app) queueSeen(row int) bool {
	for _, st := range []*queueViewState{&a.queueDrawer, &a.queuePaneView} {
		if st.list == nil {
			continue
		}
		if first, last := st.list.Visible(); row >= first && row < last {
			return true
		}
	}
	return false
}

func (a *app) nowPlayingDrawer(tr *music.Track, w float32) {
	// 从待播切到评论只换内容，保留页签和关闭键，不重播整栏的入场动画。
	pane := func() int {
		p := a.npDrawer.Get()
		if !a.drawerAvailable(tr, p) {
			return paneQueue
		}
		return p
	}
	// 普通播放页的右栏跟随浅色或深色模式；舞台和 MV 上仍是深色。
	light := a.readingLight()
	bg := darkPalette.subtle
	if light {
		bg = lightPalette.subtle
	}
	if a.settings.CoverBackdrop && a.npArt != nil && a.npArt.tint.A != 0 {
		if light {
			bg = bg.Mix(a.npArt.tint, 0.16)
		} else {
			tone, _ := backdropColors(a.npArt.tint)
			bg = bg.Mix(tone, 0.48)
		}
	}
	drawer := ui.Column().Key("np-drawer").Style(s.NoShrink(true), s.MinHeight(0), s.Overflow(s.Clip),
		s.Background(bg), s.Padding(12), s.Gap(8), s.TextColor(a.readingInk()))
	if !ui.Current().Preferences().ReduceMotion {
		drawer.Style(s.Enter(s.X(12)), ui.Animate(&ui.Transition{Pose: true, Animation: queueCloseEase}))
	}
	regular := regularPlayingPane(a.npPane.Peek())
	inset := float32(0)
	if regular {
		// 普通播放页由封面列留位；左缘与拖动把手重合，右侧与播放器留出间距。
		inset = 12
		drawer.Style(s.Position(s.Absolute), s.Top(0), s.Bottom(8), s.Right(inset), s.Radius(14))
	} else if mode := a.npPane.Peek(); mode == paneStage || mode == paneMV {
		drawer.Style(s.Position(s.Absolute), s.Top(a.playingToolsHeight()), s.Bottom(playerBarHeight), s.Right(0))
	}
	width := func() float32 { return a.railWidth(w) - inset }
	drawer.Style(s.Width(width))
	drawer.Children(func() {
		ink := a.readingInk()
		if regular && tr != nil {
			p := a.readingPal()
			art := float32(56)
			if ui.Current().Size().Peek().Height < 680 {
				art = 42
			}
			ui.Row().Key("drawer-track").Style(s.Align(s.Center), s.NoShrink(true), s.Gap(10), s.Padding(2, 0, 2, 4)).Children(func() {
				a.cover(tr.Album.ImageURL, 120, art, 7).Style(s.NoShrink(true))
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
					a.playbackTitleRow(tr, 16, 1, ink, p)
					a.artistLinks(tr, ink.Alpha(0.74), ink, true).Style(s.FontSize(12), s.SingleLine(true), s.MinWidth(0))
				})
				a.likeButton(tr, 18, ink.Alpha(0.8), p.accent).Style(s.NoShrink(true))
			})
			ui.Box().Style(s.Height(1), s.Background(ink.Alpha(0.10)))
		}
		label := func() string {
			switch pane() {
			case paneComments:
				return T("Close Comments")
			case paneSimilar:
				return T("Close Similar Songs")
			case paneCollections:
				return T("Close collection queue")
			case paneAssistant:
				return T("Close music assistant")
			}
			if a.inAudiobook() {
				return T("Close chapters")
			}
			return T("Close Queue")
		}
		// 先为关闭键和间距留位，右栏拖窄时仍能点到最后一个页签。
		const gap, closeSize = 8, 32
		ui.Row().Style(s.Gap(gap), s.Align(s.Center), s.Padding(2, 0, 0, 0)).Children(func() {
			ui.DynamicOn(func() bool { return pane() == paneCollections }, func(collection bool) {
				if collection {
					ui.Text(T("Collection queue")).Style(s.Grow(1), s.FontSize(16), s.FontWeight(600), s.TextColor(ink))
					return
				}
				a.playingTabs(ink, a.drawerTabs(tr), a.npDrawer, func() float32 { return width() - 2*12 - gap - closeSize })
			})
			iconButton(iconX, closeSize-16, ink.Alpha(0.74), "").Label(label).Key("close-drawer").Style(s.NoShrink(true)).OnClick(func() {
				a.closeNowPlayingDrawer()
				a.queueButton.Focus()
			})
		})
		content := ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(8))
		a.paneMotion(a.npDrawer).apply(content).Children(func() {
			ui.DynamicOn(pane, func(p int) {
				switch p {
				case paneSimilar:
					a.similarPane(tr)
				case paneCollections:
					a.collectionPane(a.readingPal())
				case paneAssistant:
					a.assistantPane(tr)
				case paneComments:
					a.commentsPane(tr)
				case paneQueue:
					ui.DynamicOn(a.ps.queueRev.Get, func(int) { a.queueDrawerContents(&a.queuePaneView, a.readingInk(), a.npPane.Peek() != paneWallGrid) })
				}
			})
		})
	})
}

func (a *app) queueDrawerContents(state *queueViewState, ink s.Color, wall bool) {
	order, at := a.pl.PlayOrder()
	ui.Row().Style(s.Align(s.Center), s.Gap(4), s.Padding(0, 0, 0, 8)).Children(func() {
		tr := a.pl.Current()
		if tr != nil && a.inAudiobook() {
			ui.Text(Tf("%s · %d of %d", tr.Album.Name, at+1, len(order))).Style(s.FontSize(13), s.TextColor(ink.Alpha(0.75)), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).TooltipTruncated()
		} else if tr != nil {
			// 按本轮播放顺序统计，插播和随机播放时原始队列下标并不代表进度。
			n := len(order) - at - 1
			left := i18n.Songs(n)
			if tr.ShowID != "" {
				left = episodeCount(n)
			}
			label := Tf("%s remaining", left)
			if n == 0 {
				label = T("End of queue")
			}
			ui.Text(label).Style(s.FontSize(12.5), s.TextColor(ink.Alpha(0.7)), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).TooltipTruncated()
		}
		ui.Spacer()
		label := T("Locate Current Track")
		if a.inAudiobook() {
			label = T("Locate current chapter")
		}
		iconButton(iconTarget, 16, ink.Alpha(0.8), label).Key("locate-current").Tooltip(label).Disabled(tr == nil).OnClick(func() {
			state.current = 0
			bump(a.ps.queueRev)
		})
		if wall && tr != nil && tr.ShowID == "" {
			label := T("Open Cover Wall")
			pillButton(iconWall, T("Cover Wall"), ink.Alpha(0.08), ink).Key("open-cover-wall").Label(label).OnClick(a.openQueueWall)
		}
	})
	a.queueRows(state, ink)
}

func (a *app) queuePlaybackStatus() string {
	switch {
	case a.ps.loading.Get():
		return T("Loading…")
	case a.ps.err.Get() != "":
		return T("Failed")
	case a.ps.playing.Get():
		return T("Now Playing")
	default:
		return T("Paused")
	}
}

func (a *app) queueTrackDetail(tr *music.Track, current bool) string {
	artist, extra := tr.ArtistNames(), ""
	// 同名现场版要看场次才能分清，其他歌曲在当前行标出实际音源。
	if tr.Album.Name != "" && (versionMarker.MatchString(tr.Name) || versionMarker.MatchString(tr.Album.Name)) {
		extra = tr.Album.Name
	} else if current {
		extra = a.actualPlaybackSourceName(tr, a.ps.stream.Get(), a.pl.Feedback())
	}
	if artist == "" {
		return extra
	}
	if extra == "" || artist == extra {
		return artist
	}
	return artist + " · " + extra
}

func (a *app) queueRows(state *queueViewState, ink s.Color) {
	pl := a.pl
	p := a.pal
	if state == &a.queuePaneView {
		p = a.readingPal()
	}
	order, at := pl.PlayOrder()
	if len(order) == 0 {
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
			ui.Icon(iconUpNext).Style(s.Width(30), s.Height(30), s.TextColor(ink.Alpha(0.35)))
			ui.Text(T("The queue is empty")).Style(s.FontSize(13), s.TextColor(ink.Alpha(0.6)))
			pillButton(iconSearch, T("Search Songs"), ink.Alpha(0.08), ink).Key("queue-empty-search").OnClick(func() {
				a.queueOpen.Set(false)
				a.closeNowPlayingDrawer()
				a.nowPlaying.Set(false)
				a.searchBox.Focus()
			})
		})
		return
	}
	current := uint64(0)
	if at >= 0 && at < len(order) {
		current = pl.QueueEntryID(order[at])
	}
	// 这一轮清单的条目 ID 和各行的元素，按播放顺序；清单卸载时靠它们认出用户滚到的那一行和它露出多少。
	ids := make([]uint64, len(order))
	rows := map[uint64]ui.Element{}
	for k, index := range order {
		ids[k] = pl.QueueEntryID(index)
	}

	// 上一份清单还挂着时先记下它的样子：它显示着哪些行、用户滚到了哪里，重建后要照此恢复。
	remember := func(old *ui.ListElement[int, uint64]) {
		first, last := old.Visible()
		if first < 0 || last <= first || first >= len(state.ids) {
			return // 这一份还没排过版
		}
		state.seenFirst, state.seenLast = first, last
		state.shown = state.current
		state.topID, state.topRow, state.topCut, state.topViewH = state.ids[first], first, 0, 0
		// 列表上下内边距是 4 和 12：视野从内边距之后算起，高度要扣掉它们。
		if view := old.Bounds(); view.H > 16 {
			if el, ok := state.rows[state.topID]; ok {
				state.topCut = max(0, view.Y+4-el.Bounds().Y)
			}
			state.topViewH = view.H - 16
		}
	}
	if state.list != nil {
		remember(state.list)
	}

	size := ui.Current().Size()
	art := func() float32 {
		win := size.Get()
		return max(38, min(48, win.Height*0.046, win.Width*0.028))
	}
	chapters := a.inAudiobook()
	rowHeight := func() float32 {
		if chapters {
			return 40
		}
		if state == &a.queuePaneView && size.Get().Height < 640 {
			return art() + 14
		}
		return art() + 20
	}
	list := ui.List(order, pl.QueueEntryID, func(index int, r ui.ListRow) {
		entryID := pl.QueueEntryID(index)
		rows[entryID] = r.Element()
		playingRow := entryID == current
		track := pl.Queue()[index]
		switch {
		case !chapters && playingRow:
			ui.Text(a.queuePlaybackStatus).Style(s.Padding(6, 8), s.FontSize(12), s.FontWeight(650), s.TextColor(p.accent))
		case !chapters && at+1 < len(order) && index == order[at+1]:
			queueHeading(T("Coming Up"), ink.Alpha(0.75))
		case !chapters && at > 0 && index == order[0]:
			queueHeading(T("Previously Played"), ink.Alpha(0.6))
		}
		hot := ui.NewSignal(false)
		row := ui.Row().Key(entryID).OnHover(hot.Set).Style(s.Height(func() float32 {
			a.queueFXRev.Get()
			if a.queueOpening[entryID] {
				return rowHeight() * a.queueGrowK.Get()
			}
			return rowHeight()
		}), s.Padding(0, 8, 0, 8), s.Gap(6), s.Radius(9), s.Align(s.Center))
		if !chapters {
			row.ContextMenu(a.songItems(&track, ""))
			a.trackDrag(row, &track)
			a.queueDrop(row, &track, entryID)
		}
		if a.queueOpening[entryID] {
			// 展开时内容不溢出还没长够的行。
			row.Style(s.Overflow(s.Clip))
			// 行还没长够时文字只露半截，改为跟着行长一起显出来。
			row.Style(s.Opacity(func() float32 { return a.queueGrowK.Get() }))
		}
		// 移除后这一行从原来的位置滑上来合拢；集合换了就重读。
		row.Style(s.Y(func() float32 {
			a.queueFXRev.Get()
			if a.queueClosing[entryID] {
				return (rowHeight() + 2) * (1 - a.queueCloseK.Get())
			}
			return 0
		}))
		row.Style(s.Background(func() s.Color {
			a.queueFXRev.Get()
			base := float32(0)
			if playingRow {
				base = 0.11
			}
			if a.queueOpening[entryID] {
				return p.accent.Alpha(base + (0.24-base)*(1-a.queueFlashK.Get()))
			}
			return p.accent.Alpha(base)
		}))
		if !playingRow {
			row.Style(s.Hover(s.Background(ink.Alpha(0.07))), hoverColor120)
		}
		row.Children(func() {
			play := ui.ButtonBase().Key("play").Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(10), s.Align(s.Center), s.Justify(s.Start)).Label(track.Name).Disabled(track.Unavailable)
			play.OnClick(func() { pl.JumpQueued(entryID) })
			if chapters {
				// 同一本书不重复铺封面和作者；给长章名留足空间。
				play.Children(func() {
					color := ink
					if playingRow {
						color = p.accent
						ui.Box().Style(s.Width(18), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							idle := ui.NewSignal(false)
							ui.Dynamic(func() { a.nowPlayingMark(&track, idle) })
						})
					}
					a.trackHint(ui.Text(track.Name).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(14), s.SingleLine(true), s.TextColor(color)), &track, false)
					ui.Text(clock(track.Length())).Style(s.NoShrink(true), s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(ink.Alpha(0.65)))
				})
				return
			}
			play.Children(func() {
				ui.Box().Style(s.Width(art), s.Height(art), s.NoShrink(true)).Children(func() {
					a.coverFill(track.Album.ImageURL, 96, 7)
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						a.playbackTitleRow(&track, 14, 1, ink, p)
						if pl.Inserted(entryID) {
							ui.Text(T("Inserted")).Style(s.FontSize(11), s.NoShrink(true), s.TextColor(p.accent))
						}
						if playingRow {
							ui.Spacer()
							// 只有正在播的那一条有标记：同一首排两次，另一条不动。
							onLead := ui.NewSignal(false)
							ui.Box().Style(s.Width(26), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).OnHover(onLead.Set).Children(func() {
								ui.Dynamic(func() { a.nowPlayingMark(&track, onLead) })
							})
						}
					})
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Text(func() string { return a.queueTrackDetail(&track, playingRow) }).
							Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(12), s.SingleLine(true), s.TextColor(ink.Alpha(0.65))).TooltipTruncated()
						ui.Text(clock(track.Length())).Style(s.NoShrink(true), s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(ink.Alpha(0.56)))
					})
				})
			})
			focused, repeated := false, false
			remove := iconButton(iconX, 14, ink.Alpha(0.7), Tf("Remove from Queue: %s", track.Name)).Key("remove").
				OnFocus(func(in bool) { focused = in }).
				ObserveInput(func(e ui.InputEvent) {
					// 下一行补位后，OnPointer 会把同一处双击的第二下重新计为单击。
					if e.Kind == ui.InputPointerDown || e.Kind == ui.InputKeyDown {
						repeated = e.Kind == ui.InputPointerDown && e.Clicks > 1
					}
				}).
				Style(s.Opacity(func() float32 {
					if hot.Get() {
						return 1
					}
					return 0
				}), s.Focused(s.Opacity(1))).
				OnClick(func() {
					if !repeated && (hot.Peek() || focused) {
						pl.RemoveQueued(entryID)
					}
				})
			remove.Tooltip(Tf("Remove from Queue: %s", track.Name) + "\n" + T("Queue only. No undo; you can add it again."))
		})
	})
	list.Key("queue").
		Style(s.Grow(1), s.MinHeight(0), s.Padding(4, 0, 12, 0), s.Gap(2))
	scroll := ui.NewScrollState()
	list.TrackScroll(scroll)
	a.watchHintScroll(scroll)
	// 只柔化滚动时被截断的下沿，末行仍能滚到 12px 底部留白之上。
	list.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, From: s.RGB(0, 0, 0), To: s.Transparent, Start: 0.98, End: 1}})
	if state.shown == 0 && state.topID == 0 {
		state.following, state.topID = true, 0
		list.ScrollTo(max(at, 0), s.Start)
	} else {
		first, last := state.seenFirst, state.seenLast
		previous := at
		if current != state.shown {
			previous = -1
			for row, index := range order {
				if pl.QueueEntryID(index) == state.shown {
					previous = row
					break
				}
			}
		}
		if previous >= 0 && (previous < first || previous >= last) {
			// 用户已离开当前项时停止跟随，不能因自然切歌抢回浏览位置。
			state.following = false
		}
		// 回到上一份清单的位置：用户滚到的那一行、原来露出的高度；那一行已被移除时留在原来的位置附近。
		row, cut := -1, state.topCut
		for k, id := range ids {
			if id == state.topID {
				row = k
				break
			}
		}
		if row < 0 {
			row, cut = min(state.topRow, len(order)-1), 0
		}
		switch {
		case current != state.shown && state.following && at >= last:
			// 跟随：当前项换到了视野下面，把它放到视野底边。新清单远处的行还没量过高度，Reveal 判断不出它在视野外。
			list.ScrollTo(at, s.End)
		case current != state.shown && state.following && at >= 0 && at < first:
			list.ScrollTo(at, s.Start)
		case state.topViewH > 0:
			// Reveal 把「行顶往下 cut、高度等于视野」的那一段放到视野底边之下，行顶就正好比视野顶高出 cut。
			list.Reveal(max(row, 0), cut, state.topViewH)
		default:
			list.ScrollTo(max(row, 0), s.Start)
		}
	}
	state.current = current
	// 用户滚动或按下列表后停止跟随。
	list.OnScroll(func(ev ui.ScrollEvent) bool {
		state.following = false
		// 列表自带的滚轮处理会被 OnScroll 覆盖，回调必须自己把滚动交还给列表；队列没有带动画的 ScrollTo，滚轮不必打断它。
		return list.ScrollBy(ev.DY)
	}).OnPointer(func(ui.PointerEvent) { state.following = false })
	state.list, state.ids, state.rows = list, ids, rows

	// 清单卸载后不再算作可见；新的一份先建、旧的才拆时，位置已在建新的一份时记下。
	ui.OnCleanup(func() {
		if state.list == list {
			remember(list)
			state.list, state.ids, state.rows = nil, nil, nil
		}
	})
}

package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
type queueViewState struct {
	list      ui.ListState
	current   uint64
	following bool
}

func (a *app) queueDrawerButton() {
	c := ui.Current()
	p := a.pal
	color := p.muted
	if a.queueOpen {
		color = p.accent
	}
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	button := iconButton(iconQueue, 16, color, T("Queue")).Key("queue").Bind(&a.queueButton)
	// TODO(mygo 1.0): this handler changes a.queueOpen, a.queueDrawer.current, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	button.OnClick(func() {
		a.queueOpen = !a.queueOpen
		if a.queueOpen {
			a.queueDrawer.current = 0
		}
	})
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	_, height := sz.Width, sz.Height
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep a.queueOpen in a *ui.Signal and pass it
	panel := ui.PopoverBase(button, &a.queueOpen, func(panel ui.Element) {
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		sz := c.Size().Get()
		width, _ := sz.Width, sz.Height
		panel.AttachTo(button, s.AnchorTopEnd, s.AnchorBottomEnd).
			Margin(10, 0, 10, 0).Width(min(400, width-sidebarWidth-24)).
			Height(max(200, height-playerBarHeight-topBar()-32)).
			Radius(14).Background(p.sidebar).Border(1, p.hairline).
			Shadow(0, 8, 28, -4, s.RGBA(0, 0, 0, 0.18)).TextColor(p.text).Padding(12).Gap(10)
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconQueue).Style(s.Width(18), s.Height(18), s.TextColor(p.muted))
			ui.Text(T("Up Next")).Style(s.FontSize(16), s.FontWeight(650), s.Grow(1))
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf("%d", len(a.pl.Queue())).Style(s.FontSize(12), s.TextColor(p.muted))
			close := iconButton(iconX, 16, p.muted, T("Close Queue")).Key("close-queue").AutoFocus()
			close.OnClick(func() {
				a.queueOpen = false
				a.queueButton.Focus()
			})
		})
		ui.Button(T("Locate Current Track")).Key("locate-current").Disabled(a.pl.Current() == nil).OnClick(func() {
			a.queueDrawer.current = 0
		})
		a.queueRows(&a.queueDrawer, p.text)
	}).Key("queue-drawer")

	if panel.Dismissed() {
		a.queueButton.Focus()
	}
}

func (a *app) queueRows(state *queueViewState, ink s.Color) {
	c := ui.Current()
	pl := a.pl
	order, at := pl.PlayOrder()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(order) == 0 {
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
			// TODO(mygo 1.0): .TextColor(ink.Alpha(0.35)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconQueue).Style(s.Width(30), s.Height(30), s.TextColor(ink.Alpha(0.35)))
			// TODO(mygo 1.0): .TextColor(ink.Alpha(0.6)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("The queue is empty")).Style(s.FontSize(13), s.TextColor(ink.Alpha(0.6)))
		})
		return
	}
	current := uint64(0)
	if at >= 0 && at < len(order) {
		current = pl.QueueEntryID(order[at])
	}
	if state.current == 0 {
		state.following = true
		state.list.ScrollTo(max(at, 0), s.Start)
	} else {
		first, last := state.list.Visible()
		previous := at
		if current != state.current {
			previous = -1
			for row, index := range order {
				if pl.QueueEntryID(index) == state.current {
					previous = row
					break
				}
			}
		}
		if previous >= 0 && (previous < first || previous > last) {
			// 用户已离开当前项时停止跟随，不能因自然切歌抢回浏览位置。
			state.following = false
		}
		if current != state.current && state.following && at >= 0 {
			state.list.ScrollIntoView(at)
		}
	}
	state.current = current
	state.list.Key = func(row int) any { return pl.QueueEntryID(order[row]) }
	// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
	// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
	ui.List(&state.list, len(order), func(rowIndex int) {
		index := order[rowIndex]
		entryID := pl.QueueEntryID(index)
		track := pl.Queue()[index]
		row := ui.Row().Key(entryID).Style(s.Height(58), s.Padding(0, 8, 0, 8), s.Gap(6), s.Radius(9), s.Align(s.Center)).
			ContextMenu(a.songItems(&track, ""))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if rowIndex == at {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			row.Style(s.Background(ink.Alpha(0.09)))
		} else if row.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			row.Style(s.Background(ink.Alpha(0.05)))
		}
		row.Children(func() {
			play := ui.ButtonBase().Key("play").Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(10), s.Align(s.Center), s.Justify(s.Start)).Label(track.Name).Disabled(track.Unavailable)
			play.Children(func() {
				a.cover(track.Album.ImageURL, 96, 38, 6)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Text(track.Name).Style(s.FontSize(13), s.FontWeight(550), s.SingleLine(true), s.TextColor(ink))
					// TODO(mygo 1.0): .TextColor(ink.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(track.ArtistNames()).Style(s.FontSize(11.5), s.SingleLine(true), s.TextColor(ink.Alpha(0.55)))
				})
				// TODO(mygo 1.0): .TextColor(ink.Alpha(0.45)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(clock(track.Length())).Style(s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(ink.Alpha(0.45)))
			})
			play.OnClick(func() { pl.JumpQueued(entryID) })
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			iconButton(iconX, 14, ink.Alpha(0.5), Tf("Remove from Queue: %s", track.Name)).Key("remove").
				OnClick(func() { pl.RemoveQueued(entryID) })
		})
	}).Key("queue").
		Style(s.Grow(1), s.MinHeight(0), s.Padding(4, 0, 12, 0), s.Gap(2)).
		HandleInput(func(event ui.InputEvent) bool {
			// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
			if event.Kind == ui.InputScroll || event.Kind == ui.InputPointerDown {
				state.following = false
			}
			return false
		})
}

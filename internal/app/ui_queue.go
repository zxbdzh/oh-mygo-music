package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

type queueViewState struct {
	list      *ui.ListElement[int, uint64]
	current   uint64
	following bool
}

func (a *app) setNowPlayingDrawer(pane int) {
	if pane == paneQueue {
		a.queuePaneView.current = 0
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

func (a *app) queueDrawerButton(p palette) {
	c := ui.Current()
	openPlaying := a.nowPlaying.Peek()
	button := barButton(iconButtonDyn(func() *ui.SVG { return iconQueue }, 16, func() s.Color {
		if a.queueOpen.Get() || a.npDrawer.Get() == paneQueue {
			return p.accent
		}
		return p.muted
	}, func() string { return T("Queue") })).Key("queue").Ref(&a.queueButton).Disabled(a.pl.Current() == nil)
	button.Tooltip(T("Up Next")).OnClick(func() {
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
			a.queueDrawer.current = 0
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
			ui.Text(T("Up Next")).Style(s.FontSize(16), s.FontWeight(650), s.NoShrink(true), s.SingleLine(true))
			ui.Spacer()
			a.queueSourceLink(p.muted)
			close := iconButton(iconX, 16, p.muted, T("Close Queue")).Key("close-queue").AutoFocus()
			close.OnClick(func() {
				a.queueOpen.Set(false)
				a.queueButton.Focus()
			})
		})
		ui.DynamicOn(a.ps.queueRev.Get, func(int) { a.queueDrawerContents(&a.queueDrawer, p.text, true) })
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: (playerBarHeight-32)/2 + 8})
}

// 播放页、MV、律动和封面墙按相同宽度给右栏让位。
func queueDrawerWidth(w float32) float32 {
	return min(w*0.46, max(350, min(492, w*0.255)))
}

func (a *app) nowPlayingDrawer(tr *music.Track, pane int, w float32) {
	if !a.drawerAvailable(tr, pane) {
		pane = paneQueue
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
		s.Background(bg), s.Padding(10, 14), s.Gap(8), s.TextColor(a.readingInk()))
	drawer.Style(s.Enter(s.X(8)), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Smooth}))
	drawer.Style(s.Width(queueDrawerWidth(w)))
	if mode := a.npPane.Peek(); mode == paneStage || mode == paneMV {
		drawer.Style(s.Position(s.Absolute), s.Top(a.playingToolsHeight()), s.Bottom(playerBarHeight), s.Right(0))
	}
	drawer.Children(func() {
		ink := a.readingInk()
		label := T("Close Queue")
		switch pane {
		case paneComments:
			label = T("Close Comments")
		case paneSimilar:
			label = T("Close Similar Songs")
		}
		// 右栏自带页签：文字加下划线，不占顶栏。
		ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Padding(2, 6, 0, 6)).Children(func() {
			for _, tab := range a.drawerTabs(tr) {
				ui.Column().Key(tab.pane).Style(s.Align(s.Stretch), s.Gap(4), s.NoShrink(true)).Children(func() {
					ui.ButtonBase().Label(tab.label).Style(s.Gap(4), s.Align(s.Center), s.TextColor(ink)).Children(func() {
						ui.Text(tab.label).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true), s.TextColor(func() s.Color {
							if tab.pane == a.npDrawer.Get() {
								return ink
							}
							return ink.Alpha(0.55)
						}))
						if tab.pane == paneComments {
							a.commentBadge(ink)
						}
					}).OnClick(func() { a.choosePane(tab.pane) })
					ui.Box().Style(s.Height(2), s.Radius(1), s.Background(func() s.Color {
						if tab.pane == a.npDrawer.Get() {
							return ink
						}
						return s.Transparent
					}))
				})
			}
			ui.Spacer()
			iconButton(iconX, 16, ink.Alpha(0.74), label).Key("close-drawer").OnClick(func() {
				a.closeNowPlayingDrawer()
				a.queueButton.Focus()
			})
		})
		ui.Box().Style(s.Height(1), s.Background(ink.Alpha(0.10)))
		if pane == paneSimilar {
			a.similarPane(tr)
			return
		}
		if pane == paneComments {
			a.commentsPane(tr)
			return
		}
		ui.DynamicOn(a.ps.queueRev.Get, func(int) { a.queueDrawerContents(&a.queuePaneView, a.readingInk(), a.npPane.Peek() != paneWallGrid) })
	})
}

func (a *app) queueDrawerContents(state *queueViewState, ink s.Color, wall bool) {
	order, at := a.pl.PlayOrder()
	ui.Row().Style(s.Align(s.Center), s.Gap(4), s.Padding(0, 0, 0, 8)).Children(func() {
		tr := a.pl.Current()
		if tr != nil {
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
			ui.Text(label).Style(s.FontSize(12.5), s.TextColor(ink.Alpha(0.7)), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		}
		ui.Spacer()
		label := T("Locate Current Track")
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
			ui.Icon(iconQueue).Style(s.Width(30), s.Height(30), s.TextColor(ink.Alpha(0.35)))
			ui.Text(T("The queue is empty")).Style(s.FontSize(13), s.TextColor(ink.Alpha(0.6)))
		})
		return
	}
	current := uint64(0)
	if at >= 0 && at < len(order) {
		current = pl.QueueEntryID(order[at])
	}
	size := ui.Current().Size()
	art := func() float32 {
		win := size.Get()
		return max(38, min(48, win.Height*0.046, win.Width*0.028))
	}
	rowHeight := func() float32 {
		if state == &a.queuePaneView && size.Get().Height < 640 {
			return art() + 14
		}
		return art() + 20
	}
	list := ui.List(order, pl.QueueEntryID, func(index int, _ ui.ListRow) {
		entryID := pl.QueueEntryID(index)
		playingRow := entryID == current
		track := pl.Queue()[index]
		switch {
		case playingRow:
			ui.Text(a.queuePlaybackStatus).Style(s.Padding(6, 8), s.FontSize(12), s.FontWeight(650), s.TextColor(p.accent))
		case at+1 < len(order) && index == order[at+1]:
			queueHeading(T("Coming Up"), ink.Alpha(0.75))
		case at > 0 && index == order[0]:
			queueHeading(T("Previously Played"), ink.Alpha(0.6))
		}
		hot := ui.NewSignal(false)
		row := ui.Row().Key(entryID).OnHover(hot.Set).Style(s.Height(rowHeight), s.Padding(0, 8, 0, 8), s.Gap(6), s.Radius(9), s.Align(s.Center)).
			ContextMenu(a.songItems(&track, ""))
		if playingRow {
			row.Style(s.Background(p.accent.Alpha(0.11)))
		} else {
			row.Style(s.Hover(s.Background(ink.Alpha(0.07))), hoverColor120)
		}
		row.Children(func() {
			play := ui.ButtonBase().Key("play").Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(10), s.Align(s.Center), s.Justify(s.Start)).Label(track.Name).Disabled(track.Unavailable)
			play.Children(func() {
				ui.Box().Style(s.Width(art), s.Height(art), s.NoShrink(true)).Children(func() {
					a.coverFill(track.Album.ImageURL, 96, 7)
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						playbackTitleRow(track.Name, 14, 1, ink, p)
						if pl.Inserted(entryID) {
							ui.Text(T("Inserted")).Style(s.FontSize(11), s.NoShrink(true), s.TextColor(p.accent))
						}
						if playingRow {
							ui.Spacer()
							ui.Icon(iconWaveform).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(p.accent))
						}
					})
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Text(func() string { return a.queueTrackDetail(&track, playingRow) }).
							Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(12), s.SingleLine(true), s.TextColor(ink.Alpha(0.65)))
						ui.Text(clock(track.Length())).Style(s.NoShrink(true), s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(ink.Alpha(0.56)))
					})
				})
			})
			play.OnClick(func() { pl.JumpQueued(entryID) })
			focused, repeated := false, false
			iconButton(iconX, 14, ink.Alpha(0.7), Tf("Remove from Queue: %s", track.Name)).Key("remove").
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
		})
	})
	list.Key("queue").
		Style(s.Grow(1), s.MinHeight(0), s.Padding(4, 0, 12, 0), s.Gap(2))
	if state.current == 0 {
		state.following = true
		list.ScrollTo(max(at, 0), s.Start)
	} else {
		first, last := 0, -1
		if state.list != nil {
			first, last = state.list.Visible()
		}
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
		if previous >= 0 && (previous < first || previous >= last) {
			// 用户已离开当前项时停止跟随，不能因自然切歌抢回浏览位置。
			state.following = false
		}
		if current != state.current && state.following && at >= 0 {
			list.Reveal(at, 0, 1)
		}
	}
	state.current = current
	// 用户滚动或按下列表后停止跟随。
	list.OnScroll(func(ui.ScrollEvent) bool {
		state.following = false
		return false
	}).OnPointer(func(ui.PointerEvent) { state.following = false })
	state.list = list
}

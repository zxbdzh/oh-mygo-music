package app

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) toggleCollections() {
	q := &a.collections
	if q.hold {
		q.hovered = false
		a.finishCollection(a.aiBar.row, false)
	}
	q.tab = 2
	for _, r := range q.rows {
		if r.valid(a) && r.section() >= 0 {
			q.tab = min(q.tab, r.section())
		}
	}
	a.queueOpen.Set(false)
	if a.nowPlaying.Peek() && a.pl.Current() != nil {
		a.choosePane(paneCollections)
		return
	}
	open := ensureSignal(&q.open)
	open.Set(!open.Peek())
}

func (a *app) closeCollections() {
	ensureSignal(&a.collections.open).Set(false)
	if a.npDrawer.Peek() == paneCollections {
		a.closeNowPlayingDrawer()
	}
}

// 数字是独立按钮，不截走红心中心的喜欢、右键操作。
func (a *app) collectionBadge(p palette, corner bool) {
	ui.Dynamic(func() {
		a.aiRev.Get()
		a.pageRev.Get()
		n := a.collectionCount()
		if n == 0 {
			return
		}
		label := T("Collection queue")
		count := fmt.Sprint(n)
		if n > 99 {
			count = "99+"
		}
		b := pressGlass(ui.ButtonBase(), 10).Key("collection-count").Label(label).Tooltip(Tf("Collection queue: %d", n)).OnClick(a.toggleCollections)
		b.Style(s.MinWidth(19), s.Height(19), s.PaddingX(4), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.Background(p.accent), s.NoShrink(true))
		if corner {
			b.Style(s.Position(s.Absolute), s.Top(-7), s.Right(-6))
		}
		b.Children(func() { ui.Text(count).Style(s.FontSize(11), s.FontWeight(650), s.TextColor(p.onAccent)) })
	})
}

func (a *app) collectionStack(p palette, card ui.Element, r *collectionRow) {
	q := &a.collections
	rows := a.readyCollections()
	index := slices.Index(rows, r)
	step := func(by int) {
		if index >= 0 && len(rows) > 1 {
			a.showCollection(rows[(index+by+len(rows))%len(rows)])
		}
	}
	card.OnHover(func(in bool) {
		q.hovered = in
		if !in && q.hold {
			q.hold = false
			a.finishCollection(r, false)
		}
	}).OnScroll(func(ev ui.ScrollEvent) bool {
		if len(rows) < 2 || abs32(ev.DX) <= abs32(ev.DY) {
			return false
		}
		if !ev.Momentum {
			if dir := q.swipe.swipe(ev.DX, 36, ui.Current().Now()); dir != 0 {
				step(dir)
			}
		}
		return true
	})
	done, failed, active := r.counts()
	ui.Row().Key("stack-head").Style(s.Align(s.Center), s.Height(34), s.Padding(6, 12, 0, 14), s.Gap(5)).Children(func() {
		ui.Icon(iconHeartFill).Style(s.Width(13), s.Height(13), s.TextColor(p.muted))
		title := T("Smart collection")
		if active+failed+done > 0 {
			title = Tf("%d of %d added", done, done+active+failed)
		}
		ui.Text(title).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.muted), s.SingleLine(true), s.Shrink(1))
		if total := done + active + failed; total > 1 {
			ui.Box().Style(s.Width(64), s.Height(3), s.Radius(2), s.Background(p.press)).Children(func() {
				ui.Box().Style(s.Height(3), s.Width(s.Percent(100*float32(done)/float32(total))), s.Radius(2), s.Background(p.accent))
			})
		}
		ui.Spacer()
		if index >= 0 && len(rows) > 1 {
			iconButton(iconBack, 13, p.text, T("Previous suggestion")).Key("back").OnClick(func() { step(-1) })
			capsuleButton(nil, fmt.Sprintf("%d / %d", index+1, len(rows)), p.hover, p.text).Key("position").Label(T("Open collection queue")).Style(s.Height(24), s.PaddingX(9)).OnClick(a.toggleCollections)
			iconButton(iconForward, 13, p.text, T("Next suggestion")).Key("next").OnClick(func() { step(1) })
		} else {
			capsuleButton(nil, T("Collection queue"), s.Transparent, p.muted).Key("details").Label(T("Open collection queue")).Style(s.Height(24), s.PaddingX(7)).OnClick(a.toggleCollections)
		}
		if r.bar != nil && !r.bar.busy {
			capsuleButton(nil, T("Later"), s.Transparent, p.muted).Key("later").Style(s.Height(24), s.PaddingX(6)).OnClick(func() { a.finishCollection(r, true) })
		}
	})
}

func (a *app) libraryCollections() {
	p := a.pal
	size := ui.Current().Size()
	panel := ui.Column().Key("collection-drawer").Style(s.Position(s.Absolute), s.Top(topBar()+8), s.Bottom(playerBarHeight+16), s.Right(12), s.Width(func() float32 { return min(size.Get().Width-24, 370) }), s.Padding(15), s.Gap(12), s.Align(s.Stretch), s.Radius(16), s.Background(p.sidebar), s.TextColor(p.text), s.BorderWidth(1), s.BorderColor(p.hairline), s.Shadow(s.BoxShadow{Blur: 22, Y: 6, Color: s.RGBA(0, 0, 0, 0.18)}))
	panel.Children(func() {
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			ui.Text(T("Collection queue")).Style(s.FontSize(17), s.FontWeight(650))
			ui.Spacer()
			iconButton(iconX, 15, p.muted, T("Close collection queue")).OnClick(a.closeCollections)
		})
		a.collectionPane(p)
	})
}

func (a *app) collectionPane(p palette) {
	q := &a.collections
	ui.Dynamic(func() {
		a.aiRev.Get()
		a.pageRev.Get()
		var groups [3][]*collectionRow
		var retry []*collectionWrite
		var asks []*collectionRow
		for _, r := range q.rows {
			tab := r.section()
			if tab < 0 || !r.valid(a) {
				continue
			}
			groups[tab] = append(groups[tab], r)
			if tab != q.tab {
				continue
			}
			for _, j := range r.jobs {
				if j.paused || j.state == collectFailed {
					retry = append(retry, j)
				}
			}
			if r.askFailed {
				asks = append(asks, r)
			}
		}
		labels := []string{T("To review"), T("In progress"), T("Completed")}
		for i := range labels {
			if n := len(groups[i]); n > 0 {
				labels[i] += fmt.Sprintf(" %d", n)
			}
		}
		tab := q.tab
		sizedSegments(&q.tab, func(i int) { q.tab = i; bump(a.aiRev) }, &q.tabs, min(100, (a.railWidth(ui.Current().Size().Get().Width)-48)/3), labels).Key("collection-tabs").Style(s.NoShrink(true), s.AlignSelf(s.Center))
		ui.ScrollView().Key(tab).Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
			if len(groups[tab]) == 0 {
				ui.Text(T("No items here")).Style(s.Padding(20), s.FontSize(13), s.TextColor(p.muted), s.AlignSelf(s.Center))
			}
			for i, r := range groups[tab] {
				if i > 0 {
					ui.Box().Style(s.Height(1), s.Background(p.hairline))
				}
				a.collectionItem(r, p)
			}
		})
		if len(retry)+len(asks) > 1 {
			capsuleButton(iconRefresh, T("Retry failed items"), p.hover, p.text).Key("retry").Style(s.Height(32), s.AlignSelf(s.Center)).OnClick(func() {
				for _, j := range retry {
					a.retryCollection(j)
				}
				for _, r := range asks {
					if r.valid(a) && r.askFailed {
						a.autoSuggestPlaylist(r.lib, r.track)
					}
				}
			})
		}
	})
}

func (a *app) collectionItem(r *collectionRow, p palette) {
	title, cover := r.track.Name, r.track.Album.ImageURL
	if r.list.ID != "" {
		title, cover = r.list.Name, r.list.ImageURL
	}
	ui.Column().Key(r).Style(s.Padding(12, 4), s.Gap(7), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
			a.coverWith(cover, 80, 36, 7, iconPlaylist).Style(s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Basis(0), s.Gap(2)).Children(func() {
				ui.Text(title).Style(s.FontSize(14), s.FontWeight(600), s.SingleLine(true), s.TextColor(p.text)).TooltipTruncated()
				note := r.track.ArtistNames()
				if note == "" {
					note = r.lib.name()
				}
				if r.task != nil {
					note = r.task.status
				} else if r.askFailed {
					note = T("Couldn't suggest a playlist")
				} else if r.list.ID != "" {
					note = T("Save Playlist")
				}
				ui.Text(note).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(p.muted)).TooltipTruncated()
			})
			if r.bar != nil && !r.bar.busy {
				capsuleButton(nil, T("View suggestion"), p.hover, p.text).Key("review").Label(Tf("Review %s", title)).Style(s.Height(27), s.PaddingX(9)).OnClick(func() { a.closeCollections(); a.showCollection(r) })
			}
			if r.askFailed {
				iconButton(iconRefresh, 15, p.text, T("Retry")).OnClick(func() {
					if r.valid(a) {
						a.autoSuggestPlaylist(r.lib, r.track)
					}
				})
			}
		})
		for _, j := range r.jobs {
			ui.Row().Key(j.pid).Style(s.PaddingStart(45), s.Height(24), s.Gap(6), s.Align(s.Center)).Children(func() {
				name := j.name
				if r.list.ID != "" {
					name = r.lib.name()
				}
				ui.Text(name).Style(s.Grow(1), s.MinWidth(0), s.Basis(0), s.FontSize(13), s.TextColor(p.text), s.SingleLine(true)).TooltipTruncated()
				if j.state == collectFailed || j.paused {
					ui.Text(j.status()).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
					capsuleButton(iconRefresh, T("Retry"), p.hover, p.text).Style(s.Height(23), s.PaddingX(8)).Label(Tf("Retry %s", name)).OnClick(func() { a.retryCollection(j) })
				} else {
					if j.state == collectDone {
						ui.Icon(iconCheck).Style(s.Width(13), s.Height(13), s.TextColor(p.accent))
					}
					ui.Text(j.status()).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
				}
			})
		}
	})
}

func (j *collectionWrite) status() string {
	switch j.state {
	case collectDone:
		return T("Added")
	case collectFailed:
		if j.unconfirmed {
			return T("Not verified")
		}
		return T("Failed")
	case collectChecking:
		return T("Checking…")
	case collectWriting:
		return T("Adding…")
	}
	if j.paused {
		return T("Network paused")
	}
	return T("Queued")
}

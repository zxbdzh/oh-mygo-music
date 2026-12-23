package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

func drawerPane(pane int) bool {
	return pane == paneQueue || pane == paneComments || pane == paneSimilar
}

func (a *app) drawerAvailable(tr *music.Track, pane int) bool {
	switch pane {
	case paneComments:
		return tr != nil && a.trackLib(tr).can("comments")
	case paneSimilar:
		if tr == nil || tr.ShowID != "" || tr.ID == "" {
			return false
		}
		lib := a.trackLib(tr)
		return lib.can("similar") && (tr.Source == "" || lib.id == tr.Source)
	}
	return true
}

func (a *app) drawerTabs(tr *music.Track) []npTab {
	tabs := []npTab{{paneQueue, T("Up Next")}}
	if a.npPane.Peek() == paneWallGrid {
		return tabs
	}
	if a.drawerAvailable(tr, paneComments) {
		tabs = append(tabs, npTab{paneComments, T("Comments")})
	}
	if a.drawerAvailable(tr, paneSimilar) {
		tabs = append(tabs, npTab{paneSimilar, T("Similar Songs")})
	}
	return tabs
}

// 两处歌词入口共用同一标志，避免和相邻的待播清单混淆。
func paneGlyph(pane int, size float32) {
	icon := iconNote
	switch pane {
	case paneLyrics:
		if i18n.Language() == i18n.Chinese {
			ui.Text(T("Lyrics symbol")).Style(s.FontSize(size-1), s.FontWeight(550))
			return
		}
		icon = iconLyrics
	case paneStage:
		icon = iconWaveform
	case paneMV:
		icon = iconVideo
	case paneShow:
		icon = iconPodcast
	case paneCaptions:
		icon = iconCaptions
	}
	ui.Icon(icon).Style(s.Width(size), s.Height(size))
}

func drawerIcon(pane int) *ui.SVG {
	switch pane {
	case paneComments:
		return iconComment
	case paneSimilar:
		return iconSparkles
	}
	return iconQueue
}

func tabIndex(tabs []npTab, pane int) int {
	for i, tab := range tabs {
		if tab.pane == pane {
			return i
		}
	}
	return -1
}

// 右栏和主视图各自跟随页签；只移动内容，不重建解码器或让右栏再次入场。
func (a *app) paneMotion(pane *ui.Signal[int]) contentMotion {
	motion := newContentMotion()
	last := pane.Peek()
	ui.Watch(pane.Get, func(next, _ int) {
		prev := last
		last = next
		if prev == next || a.npT.Peek() < 1 || pane == a.npDrawer && (prev == 0 || next == 0) {
			return
		}
		tabs := a.npTabs()
		from, to := tabIndex(tabs, prev), tabIndex(tabs, next)
		if from >= 0 && to >= 0 {
			motion.switchTab(from, to)
		}
	})
	return motion
}

type playingUnderline bool

func (a *app) playingViewTabs(fg s.Color) {
	a.playingTabs(fg, a.viewTabs(), a.npPane)
}

// 保留顶栏图标和右栏文字两种外形，按当前可用的真实顺序拖选。
func (a *app) playingTabs(fg s.Color, tabs []npTab, pane *ui.Signal[int]) {
	drawer := pane == a.npDrawer
	gap, lineGap := float32(6), float32(2)
	if drawer {
		gap, lineGap = 12, 4
	}
	preview := ui.NewSignal(-1)
	current := func() int { return tabIndex(tabs, pane.Peek()) }
	choose := func(i int) { a.choosePane(tabs[i].pane) }
	buttons := make([]ui.Element, len(tabs))
	// 右栏页签放不下时裁掉尾部：字更宽的平台上整行会溢出，把关闭按钮推出窗口。
	rowStyle := s.Of(s.Gap(gap), s.Align(s.Center), s.NoShrink(true))
	if drawer {
		rowStyle = s.Of(s.Gap(gap), s.Align(s.Center), s.MinWidth(0), s.Overflow(s.Clip))
	}
	row := ui.Row().Style(rowStyle)
	row.Children(func() {
		for i, tab := range tabs {
			active := func() bool {
				if over := preview.Get(); over >= 0 {
					return over == i
				}
				return pane.Get() == tab.pane
			}
			ink := func() s.Color {
				if active() {
					return fg
				}
				return fg.Alpha(0.58)
			}
			ui.Column().Key(tab.pane).Style(s.Align(s.Center), s.Gap(lineGap), s.NoShrink(true)).Children(func() {
				width := s.Width(16)
				if drawer {
					width = s.Width(s.Fill)
					buttons[i] = ui.ButtonBase().Label(tab.label).Style(s.Gap(4), s.Align(s.Center), s.TextColor(ink),
						s.Hover(s.TextColor(fg)), s.Pressed(s.Scale(0.97)), roundBtnTransition).Children(func() {
						ui.Text(tab.label).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
						if tab.pane == paneComments {
							a.commentBadge(fg)
						}
					})
				} else {
					buttons[i] = iconButtonWith(func() { paneGlyph(tab.pane, 19) }, 19, fg, tab.label).
						Style(s.TextColor(ink)).Tooltip(tab.label)
				}
				buttons[i].OnClick(func() { choose(i) })
				ui.Box().Style(width, s.Height(2)).PassThrough(true).Children(func() {
					ui.Show(active, func() {
						ui.Box().Style(s.Width(s.Fill), s.Height(2), s.Radius(1), s.Background(fg),
							ui.Animate(&ui.Transition{Match: playingUnderline(drawer), Animation: contentEase})).PassThrough(true)
					})
				})
			})
		}
	})
	tabGestures(row, buttons, preview, current, choose, &a.pageSwipe)
}

func queueHeading(label string, ink s.Color) {
	ui.Text(label).Style(s.Padding(6, 8), s.FontSize(12), s.FontWeight(650), s.TextColor(ink))
}

func (a *app) similarPane(seed *music.Track) {
	lib := a.trackLib(seed)
	id := seed.ID
	d := lib.similarFor(*seed)
	a.loadSimilar(lib, id)
	// 右栏可能是深色，即使主窗口用浅色主题。
	preset := a.settings.accentPreset()
	link := preset.dark
	if a.readingLight() {
		link = preset.light
	}
	queueHeading(Tf("Songs like %s", seed.Name), a.readingInk().Alpha(0.8))
	ui.DynamicOn(a.pageRev.Get, func(int) {
		switch {
		case d.loading:
			queueHeading(T("Loading…"), a.readingInk().Alpha(0.65))
		case d.err != "":
			queueHeading(d.err, a.readingInk().Alpha(0.75))
			pillButton(nil, T("Retry"), a.readingInk().Alpha(0.1), a.readingInk()).Label(T("Retry")).OnClick(func() {
				d.err = ""
				a.loadSimilar(lib, id)
				bump(a.pageRev)
			})
		case len(d.tracks) == 0:
			queueHeading(T("No similar songs"), a.readingInk().Alpha(0.65))
		default:
			ui.List(d.tracks, func(tr music.Track) string { return tr.ID }, func(tr music.Track, _ ui.ListRow) {
				if tr.Source == "" {
					tr.Source = lib.id
				}
				b := ui.ButtonBase().Label(tr.Name).Tooltip(T("Play Next")).Disabled(tr.Unavailable).ContextMenu(a.songItems(&tr, ""))
				b.Style(s.Height(58), s.Padding(0, 8), s.Gap(10), s.Align(s.Center), s.Radius(9), s.Hover(s.Background(a.readingInk().Alpha(0.08)))).Children(func() {
					a.cover(tr.Album.ImageURL, 96, 38, 6)
					ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(3)).Children(func() {
						playbackTitleRow(tr.Name, 13, 1, a.readingInk(), a.readingPal())
						ui.Text(tr.ArtistNames()).Style(s.SingleLine(true), s.FontSize(12), s.TextColor(a.readingInk().Alpha(0.65)))
					})
					ui.Text(T("Play Next")).Style(s.FontSize(12), s.NoShrink(true), s.TextColor(link))
				})
				b.OnClick(func() { a.pl.PlayNext(tr) })
			}).Key(d).Style(s.Grow(1), s.MinHeight(0))
		}
	})
}

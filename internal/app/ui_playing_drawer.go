package app

import (
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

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

func (a *app) playingTabs(pane int, fg s.Color, narrow bool) {
	size, pad := float32(14), float32(9)
	if narrow {
		size, pad = 12, 4
	}
	tabs := func() {
		for _, tab := range a.npTabs() {
			if tab.pane == paneQueue {
				ui.Box().Style(s.Width(1), s.Height(16), s.Background(fg.Alpha(0.24)))
			}
			button := ui.ButtonBase().Key(tab.pane).Label(tab.label).Style(s.Height(32), s.Padding(0, pad), s.Radius(16), s.Gap(3), s.Align(s.Center), s.NoShrink(true),
				s.Background(func() s.Color {
					if tab.pane == pane || drawerPane(tab.pane) && tab.pane == a.npDrawer.Get() {
						return fg.Alpha(0.19)
					}
					return fg.Alpha(0.04)
				}), s.Hover(s.Background(fg.Alpha(0.14))))
			button.Children(func() {
				ui.Text(tab.label).Style(s.FontSize(size), s.FontWeight(600), s.TextColor(fg), s.SingleLine(true))
				if tab.pane == paneComments {
					a.commentBadge(fg)
				}
			})
			button.OnClick(func() { a.choosePane(tab.pane) })
		}
	}
	if a.glassOn(ui.Current()) {
		// 玻璃开着时所有页签合并成一块，选中的那个在玻璃里再压一层底。
		ui.Row().Key("np-tabs").Style(s.Padding(3), s.Radius(19), s.Align(s.Center)).Material(glass.Glass{Interactive: true}).Children(tabs)
		return
	}
	tabs()
}

// paneIcon 是播放页视图切换用的图标。
func paneIcon(pane int) *ui.SVG {
	switch pane {
	case paneLyrics:
		return iconLyrics
	case paneStage:
		return iconWaveform
	case paneMV:
		return iconVideo
	case paneShow:
		return iconPodcast
	case paneCaptions:
		return iconCaptions
	}
	return iconNote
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

// playingViewTabs 是播放页顶部的视图切换：只留图标，当前视图下面一条细线。
// 右栏的三个视图不在这里，它们用右栏自己的页签。
func (a *app) playingViewTabs(fg s.Color) {
	for _, tab := range a.npTabs() {
		if drawerPane(tab.pane) {
			continue
		}
		ui.Column().Key(tab.pane).Style(s.Align(s.Center), s.Gap(2), s.NoShrink(true)).Children(func() {
			iconButtonDyn(func() *ui.SVG { return paneIcon(tab.pane) }, 19, func() s.Color {
				if tab.pane == a.npPane.Get() {
					return fg
				}
				return fg.Alpha(0.58)
			}, func() string { return tab.label }).Tooltip(tab.label).OnClick(func() { a.choosePane(tab.pane) })
			ui.Box().Style(s.Width(16), s.Height(2), s.Radius(1), s.Background(func() s.Color {
				if tab.pane == a.npPane.Get() {
					return fg
				}
				return s.Transparent
			}))
		})
	}
}

func queueHeading(label string, ink s.Color) {
	ui.Text(label).Style(s.Padding(6, 8), s.FontSize(12), s.FontWeight(650), s.TextColor(ink))
}

func (a *app) similarPane(seed *music.Track) {
	lib := a.trackLib(seed)
	id := seed.ID
	d := lib.similarFor(*seed)
	a.loadSimilar(lib, id)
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
					ui.Text(T("Play Next")).Style(s.FontSize(12), s.NoShrink(true), s.TextColor(s.LightDark(a.settings.accentPreset().light, a.settings.accentPreset().dark)))
				})
				b.OnClick(func() { a.pl.PlayNext(tr) })
			}).Key(d).Style(s.Grow(1), s.MinHeight(0))
		}
	})
}

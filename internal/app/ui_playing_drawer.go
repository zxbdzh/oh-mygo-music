package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

func drawerPane(pane int) bool {
	return pane == paneQueue || pane == paneComments || pane == paneSimilar || pane == paneAssistant || pane == paneCollections
}

func (a *app) drawerAvailable(tr *music.Track, pane int) bool {
	switch pane {
	case paneAssistant:
		return a.extendedAI && tr != nil && tr.ShowID == ""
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
	if a.inAudiobook() {
		tabs[0] = npTab{paneQueue, T("Chapters")}
	}
	if a.npPane.Peek() == paneWallGrid {
		return tabs
	}
	if a.drawerAvailable(tr, paneComments) {
		tabs = append(tabs, npTab{paneComments, T("Comments")})
	}
	if a.drawerAvailable(tr, paneSimilar) {
		tabs = append(tabs, npTab{paneSimilar, T("Similar Songs")})
	}
	if a.drawerAvailable(tr, paneAssistant) {
		tabs = append(tabs, npTab{paneAssistant, T("AI")})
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
	case paneWall, paneWallGrid:
		icon = iconWall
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
		return iconSimilar
	case paneAssistant:
		return iconSparkles
	}
	return iconUpNext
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

type playingSelector bool

func (a *app) playingViewTabs(fg s.Color) {
	// 仅在可见模式条追加封面墙，数字快捷键仍按原来的视图、右栏顺序。
	tabs := a.viewTabs()
	if tr := a.pl.Current(); tr != nil && tr.ShowID == "" && !a.inAudiobook() && a.wallBrowse == nil {
		wall := npTab{paneWall, T("Cover Wall")}
		switch a.npPane.Peek() {
		case paneWall:
			wall.label = T("Cover Grid")
		case paneWallGrid:
			wall = npTab{paneWallGrid, T("Immersive Wall")}
		}
		tabs = append(tabs, wall)
	}
	a.playingTabs(fg, tabs, a.npPane, nil)
}

// 保留顶栏图标和右栏文字两种外形，按当前可用的真实顺序拖选。
func (a *app) playingTabs(fg s.Color, tabs []npTab, pane *ui.Signal[int], room func() float32) {
	drawer := room != nil
	gap := float32(4)
	if drawer {
		gap = 2
	}
	preview := newTabPreview()
	current := func() int { return tabIndex(tabs, pane.Peek()) }
	choose := func(i int) {
		to := tabs[i].pane
		switch {
		case to == paneWall || to == paneWallGrid:
			if pane.Peek() == to {
				a.setQueueWallMode(to == paneWallGrid)
			} else {
				a.openQueueWall()
			}
		case to == paneStage && pane.Peek() == paneStage:
			a.closeNowPlayingDrawer()
			a.stageControls.wake = true
			a.stagePanelOpen.Set(true)
		default:
			a.choosePane(to)
		}
	}
	buttons := make([]ui.Element, len(tabs))
	rowStyle := s.Of(s.Gap(gap), s.Align(s.Center), s.NoShrink(true))
	face := s.Of(s.FontSize(13), s.FontWeight(600))
	var compact func() bool
	if drawer {
		// 平台字体的实测宽度可能略大于预估，页签不能覆盖右侧关闭键。
		rowStyle = s.Of(s.Gap(gap), s.Align(s.Center), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Overflow(s.Clip))
		labels := gap * float32(len(tabs)-1)
		for _, tab := range tabs {
			labels += 12 + ui.ShapeText(tab.label, face, 0).Width
		}
		// 只切换按钮里的图文，评论数变化时保留按键焦点、拖选和输入中的草稿。
		hasComments := tabIndex(tabs, paneComments) >= 0
		compact = ui.NewMemo(func() bool {
			need := labels
			if hasComments {
				a.comments.rev.Get()
				need += 4
				if n := a.commentCount(); n > 0 {
					need += ui.ShapeText(count(n), s.Of(s.FontSize(12), s.FontWeight(600), s.FontFeatures("tnum")), 0).Width
				}
			}
			return need > room()
		}).Get
	}
	row := ui.Row().Style(rowStyle)
	size := ui.Current().Size()
	labels := !drawer && i18n.Language() == i18n.Chinese && !a.inAudiobook()
	wide := func() bool {
		return labels && size.Get().Width >= 960
	}
	if !drawer {
		row.Style(s.Background(fg.Alpha(0.07)), s.Padding(3), s.Radius(20))
	}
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
			if drawer {
				buttons[i] = ui.ButtonBase().Key(tab.pane).Label(tab.label).Tooltip(func() string {
					if compact() {
						return tab.label
					}
					return ""
				}).Style(s.Gap(4), s.Height(30), s.Padding(0, 6),
					s.Align(s.Center), s.Justify(s.Center), s.Radius(15), s.NoShrink(true), s.TextColor(ink),
					s.Hover(s.TextColor(fg), s.Background(fg.Alpha(0.07))), s.Pressed(s.Scale(0.97)), roundBtnTransition).Children(func() {
					ui.DynamicOn(compact, func(small bool) {
						if small {
							ui.Icon(drawerIcon(tab.pane)).Style(s.Width(18), s.Height(18))
						} else {
							ui.Text(tab.label).Style(face, s.SingleLine(true))
						}
					})
					if tab.pane == paneComments {
						a.commentBadge(fg)
					}
				})
			} else {
				label, hint := tab.label, tab.label
				if tab.pane == paneWall || tab.pane == paneWallGrid {
					label = T("Cover Wall")
				} else if tab.pane == paneStage && pane.Peek() == paneStage {
					hint = T("Stage Style")
				}
				textWidth := max(54, ui.ShapeText(label, face, 0).Width+24)
				width := func() float32 {
					if wide() {
						return textWidth
					}
					return 36
				}
				buttons[i] = ui.ButtonBase().Key(tab.pane).Label(tab.label).Description(hint).Style(s.Width(width), s.Height(34),
					s.Justify(s.Center), s.Align(s.Center), s.Radius(17), s.TextColor(ink), s.Hover(s.TextColor(fg)),
					s.Pressed(s.Scale(0.96)), roundBtnTransition).Children(func() {
					if tab.pane == paneLyrics && a.inAudiobook() {
						ui.Icon(iconAudiobook).Style(s.Width(19), s.Height(19))
						return
					}
					ui.Show(wide, func() {
						ui.Text(label).Style(face, s.SingleLine(true))
					}, func() {
						paneGlyph(tab.pane, 19)
					})
				})
				// 已选项上的悬浮提示会先吃掉 Esc，保留读屏说明并让 Esc 直接退回上一视图。
				available := func() string {
					if tab.pane == pane.Get() {
						return ""
					}
					return hint
				}
				switch tab.pane {
				case paneStage:
					a.stageHint(buttons[i], available)
				case paneMV:
					a.mvHint(buttons[i], available)
				default:
					buttons[i].Tooltip(available)
				}
			}
			if drawer && tab.pane == paneSimilar {
				a.similarHint(buttons[i], a.pl.Current(), func() string {
					if pane.Get() == paneSimilar {
						return ""
					}
					return tab.label
				})
			}
			buttons[i].Checked(active).OnClick(func() { choose(i) }).Children(func() {
				ui.Show(active, func() {
					mark := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0))
					preview.indicator(mark, playingSelector(drawer), fg)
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
						a.playbackTitleRow(&tr, 13, 1, a.readingInk(), a.readingPal())
						ui.Text(tr.ArtistNames()).Style(s.SingleLine(true), s.FontSize(12), s.TextColor(a.readingInk().Alpha(0.65))).TooltipTruncated()
					})
					ui.Text(T("Play Next")).Style(s.FontSize(12), s.NoShrink(true), s.TextColor(link))
				})
				a.enqueueHint(b, true, tr)
				b.OnClick(func() { a.pl.PlayNext(tr) })
			}).Key(d).Style(s.Grow(1), s.MinHeight(0))
		}
	})
}

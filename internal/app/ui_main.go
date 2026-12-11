package app

import (
	"runtime"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

const sidebarWidth = 232

func (a *app) view() {
	c := ui.Current()
	// TODO(mygo 1.0): c.WindowHidden() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	if a.stageWeb.open && (!a.nowPlaying || a.npPane != paneStage || a.pl.Current() == nil || a.pl.Current().ShowID != "" || c.WindowHidden()) {
		a.leaveWebStage()
	}
	// Now Playing 关掉后，下一次打开的墙回到播放队列。
	if !a.nowPlaying {
		a.wallBrowse = nil
	}
	t := *c.Theme()
	a.pal = paletteFor(&t)
	p := a.pal
	useAccent(&t, p)
	t.Selection = p.accent.Alpha(0.3)
	c.SetTheme(&t)

	a.checkSleepTimer()
	a.shortcuts()
	if a.nowPlaying {
		a.queueOpen = false
	}

	// Back to the front, after the listener may have changed their
	// playlists elsewhere.
	// TODO(mygo 1.0): c.WindowActive() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	active := c.WindowActive()
	if active && a.wasBehind {
		a.freshen()
	}
	a.wasBehind = !active

	// TODO(mygo 1.0): c.Vibrancy() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	if c.Vibrancy() {
		c.Root().Style(s.Background(s.Transparent))
	}
	root := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
	a.updateStageControls(root)
	// TODO(mygo 1.0): c.Focused(h) is gone: el.Focused() in a binding, or .OnFocus(fn), on the ui.Element itself
	if !c.Focused(a.searchBox) && !a.commandPalette.open && !a.stagePanelOpen && (a.sharing == nil || !a.sharing.open) && !a.sleep.open && !a.recognition.open && a.playbackSwitch == nil && a.alternatives == nil && a.resourceComments == nil {
		// Space plays and pauses wherever the focus is, as in Music. On
		// the container around everything, it comes before a button the
		// pointer focused, which would take Space as a click; on the
		// window, it would come after.
		root.OnShortcut(0, ui.KeySpace, a.pl.TogglePlay)
		// And where nothing has the focus, as once Now Playing covers the
		// button that had it.
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		c.OnShortcut(0, ui.KeySpace, a.pl.TogglePlay)
	}
	npOpen := a.nowPlaying && (a.pl.Current() != nil || a.wallBrowse != nil)
	npSettled := a.npAtRest(npOpen)
	root.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !(npOpen && npSettled) {
			// 浏览页整窗底层绘出独立封面氛围，侧栏、主内容区与悬浮胶囊共享同一片通透底色。
			page := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
			// TODO(mygo 1.0): c.Vibrancy() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
			if !c.Vibrancy() && !a.settings.CoverBackdrop {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				page.Style(s.Background(p.bg))
				a.browseBackdrop = browseBackdropCache{}
			}
			page.Children(func() {
				// TODO(mygo 1.0): c.Vibrancy() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
				if !c.Vibrancy() && a.settings.CoverBackdrop {
					a.browseBackdropView()
				}
				// 与背景同为定位层，保证流式子内容绘制在封面氛围之上而非被定位背景覆盖。
				ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Align(s.Stretch)).Children(func() {
					side := ui.Column().Style(s.Width(sidebarWidth), s.Padding(10, 4, 10, 10))
					side.Children(func() {
						card := ui.Column().Key("sidebar-glass").Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(18), s.Overflow(s.Clip))
						// TODO(mygo 1.0): c.Vibrancy() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
						if !c.Vibrancy() {
							g := shellGlass(p.dark, 0.40, 0.48)
							// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
							card.Material(glass.Glass{Style: glass.Regular, Clarity: 0.78, Tint: g.tint}).
								Border(1, g.border).Shadow(0, 10, 28, -8, g.shade)
						}
						card.Children(func() { a.sidebar() })
					})
					// Keyed, so that a popover of the sidebar opening or closing
					// keeps what the page and its bars hold, their edges' fades.
					ui.Box().Key("main").Style(s.Grow(1)).Children(func() {
						a.content()
						// The bars float over the page, which scrolls under them:
						// positioned, they paint over it.
						a.pageTop()
						a.playerBar()
					})
				})
			})
		}
		a.nowPlayingLayer(npOpen, npSettled)
		a.syncNPWindowButtons(npOpen)
		// 推荐条画在封面页之后：封面页打开时浏览页整个不再绘制，放在
		// 浏览页里就永远看不到它。
		a.aiSuggestOverlay(npOpen && npSettled)
		a.stageLoading()
	})
	a.backgroundTasksLayer()
	// 评论写入可能要求登录，登录框须能接收点击，取消后仍回到原草稿。
	a.resourceCommentsView()
	a.signInDialog(a.pal)
	a.installDialog(a.pal)
	a.playlistNameDialog()
	a.aiSuggestionDialog()
	a.aiRefineDialog()
	a.sourceDiagnosisView()
	a.mvDialogView()
	a.playbackSwitchView()
	a.alternativesView()
	a.mvLoginDialog()
	a.deletePlaylistDialog()
	a.stagePanel()
	a.stageVideoDialog()
	a.stageVideoDownloadDialog()
	a.uploadAskDialog()
	a.shareDialog()
	a.downloadPromptDialog()
	a.recognitionDialog()
	a.playlistPickView()
	a.roamConfigView()
	// 行封面飞向播放栏，画在页面之上、命令面板之下。
	a.coverFlightView()
	// 命令面板画在所有页面和弹窗之上。
	a.commandPaletteView()
	if a.wantSearchFocus {
		a.wantSearchFocus = false
		a.nowPlaying = false
		a.searchBox.Focus()
	}
	if a.aiToast != nil {
		c.AddToast(*a.aiToast)
		a.aiToast = nil
	}
	if a.toast != "" {
		c.Toast(a.toast)
		a.toast = ""
	}
	a.askLikes()
	a.syncWindows()
}

func (a *app) shortcuts() {
	c := ui.Current()
	if a.commandPalette.open {
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		c.OnShortcut(ui.Cmd, ui.KeyK, a.closeCommandPalette)
		c.OnShortcut(0, ui.KeyEscape, a.closeCommandPalette)
		return
	}
	c.OnShortcut(ui.Cmd, ui.KeyK, a.openCommandPalette)
	if a.nowPlaying && a.npPane == paneStage && a.pl.Current() != nil {
		c.OnShortcut(0, ui.KeyF11, a.toggleStageFullScreen)
	}
	if a.stagePanelOpen || (a.sharing != nil && a.sharing.open) || a.downloadPrompt.open || a.recognition.open || a.playbackSwitch != nil || a.alternatives != nil || a.resourceComments != nil {
		return
	}
	// The side buttons of a mouse, the keys of keyboards that have them
	// and swipes between pages, and the keys of Music.
	c.OnShortcut(0, ui.KeyBack, a.back)
	c.OnShortcut(0, ui.KeyForward, a.goForward)
	c.OnShortcut(ui.Cmd, ui.KeyBracketLeft, a.back)
	c.OnShortcut(ui.Cmd, ui.KeyBracketRight, a.goForward)
	c.OnShortcut(ui.Cmd, ui.KeyF, func() {
		a.nowPlaying = false
		a.searchBox.Focus()
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.nowPlaying {
		// 墙上的方向键走卡片，Enter 展开选中的卡；设置抽屉有自己的控件。
		if a.npPane == paneWall && !a.wallState.settingsOpen {
			c.OnShortcut(0, ui.KeyLeft, func() { a.wallStep(ui.KeyLeft) })
			c.OnShortcut(0, ui.KeyRight, func() { a.wallStep(ui.KeyRight) })
			c.OnShortcut(0, ui.KeyUp, func() { a.wallStep(ui.KeyUp) })
			c.OnShortcut(0, ui.KeyDown, func() { a.wallStep(ui.KeyDown) })
			c.OnShortcut(0, ui.KeyEnter, a.wallOpenFocused)
		}
		c.OnShortcut(0, ui.KeyEscape, func() {
			if a.npPane == paneStage {
				a.stageBack()
				return
			}
			// 设置和菜单在最上层，Esc 先关它们；设置走 220ms 滑出。
			if a.wallState.settingsOpen {
				a.wallCloseSettings()
				return
			}
			// 浏览墙的 Esc 先退出这次浏览，回到底下的页面。
			if a.npPane == paneWall && a.wallBrowse != nil {
				a.wallBrowse, a.nowPlaying = nil, false
				a.wallReset()
				return
			}
			// 墙上开着预览卡：先回到当前歌的大卡并走展开动画；已经对着当前歌再按才退出。
			if a.npPane == paneWall && a.wallState.expanded {
				if a.wallState.expID != a.wallState.playingID {
					a.wallState.followNow = true
					return
				}
				a.nowPlaying = false
				return
			}
			// 观看模式先退回普通 MV 页，再按一次才关闭整页。
			if a.mv.watching && a.npPane == paneMV {
				a.mv.watching, a.mv.controls = false, false
				return
			}
			a.nowPlaying = false
		})
		// ⌘ and a number choose Now Playing's tab of that place.
		if a.pl.Current() != nil {
			for i, t := range a.npTabs() {
				c.OnShortcut(ui.Cmd, ui.Key1+ui.Key(i), func() { a.choosePane(t.pane) })
			}
		}
	}
}

// open opens a page, remembering the one before for the back button, and
// closes Now Playing over it, though it is the page open. A page of another
// source makes that source the active one.
func (a *app) open(r route) {
	a.nowPlaying = false
	if r.src == "" {
		r.src = a.route.src
	}
	if r == a.route {
		return
	}
	a.history, a.forward = append(a.history, a.route), nil
	a.show(r)
}

// show shows the page of r.
func (a *app) show(r route) {
	if r.src == "" {
		r.src = a.route.src
	}
	a.installer.marked = "" // a plugin just installed is marked until the listener leaves
	lib := a.libOf(r.src)
	if lib == nil {
		// Its source went away since: the active one's Home instead.
		r = route{page: pageHome, src: a.library.id}
		lib = a.library
	}
	a.activate(lib)
	if r != a.route {
		// 离开就作废弹窗，快速返回同一页也不能恢复旧请求或旧点击。
		a.resourceComments = nil
		a.alternatives = nil
		a.exitTrackSelect()
	}
	if r.page == pagePlayStats && r != a.route {
		// 每次进统计页重新读一次记录，播放中新写的条目也能看到。
		a.statsPage.loaded = false
	}
	a.route = r
	if r.page == pageSearch {
		a.query, a.searched = r.query, r
	}
	a.load(r)
}

// load loads what the page of r shows, unless it has.
func (a *app) load(r route) {
	lib := a.libOf(r.src)
	if lib == nil {
		return
	}
	switch r.page {
	case pageHome:
		a.freshenHome()
	case pagePlaylist:
		a.loadPlaylist(lib, r.id, false)
	case pageSearch:
		a.loadSearch(r, false)
	case pageArtist:
		a.loadArtist(lib, r.id)
	case pageAlbum:
		a.loadAlbum(lib, r.id)
	case pageShow:
		a.loadShow(lib, r.id)
	case pageShows:
		a.loadSubscribed(lib)
	case pageSimilar:
		a.loadSimilar(lib, r.id)
	case pageStations:
		a.loadStations(lib)
	case pageLiked:
		if !lib.likedPaged.loaded {
			a.loadLikedPage(lib)
		} else {
			a.freshenLiked(lib)
		}
	case pageSavedAlbums:
		if !lib.savedAlbumsPaged.loaded {
			a.loadSavedAlbums(lib)
		}
	case pageBrowse:
		a.loadBrowse(lib, r.id, false)
	case pageSection:
		if r.id != "" {
			a.loadBrowse(lib, r.id, false)
		}
	case pagePlugins:
		if r.id == communityTab {
			a.loadCommunity()
		}
	}
}

// back goes to the page before, as the back button of a mouse does, or
// closes Now Playing, which covers the pages.
func (a *app) back() {
	if a.nowPlaying {
		a.nowPlaying = false
		return
	}
	if len(a.history) == 0 {
		return
	}
	a.forward = append(a.forward, a.route)
	r := a.history[len(a.history)-1]
	a.history = a.history[:len(a.history)-1]
	a.show(r)
}

// goForward goes to the page back left, as the forward button of a mouse
// does.
func (a *app) goForward() {
	if len(a.forward) == 0 {
		return
	}
	a.history = append(a.history, a.route)
	r := a.forward[len(a.forward)-1]
	a.forward = a.forward[:len(a.forward)-1]
	a.nowPlaying = false
	a.show(r)
}

func (a *app) sidebar() {
	// Under the window buttons where they sit over the sidebar, as the
	// traffic lights do; elsewhere, as close to the top as to the sides.
	c := ui.Current()
	top := float32(12)
	if c.TitleBar().Left > 0 {
		top = max(12, topBar()-6)
	}
	// Where nothing in it takes the press, the sidebar moves the window, as
	// the title bar it reaches up into would.
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(top, 8, 12, 8), s.Gap(4)).DragWindow().Children(func() {
		a.sidebarBrand()
		a.sourceSwitcher()
		if a.can("search") {
			a.searchField()
		}
		a.recognitionEntry()

		ui.ScrollView().Key("nav").TrackScroll(&a.navScroll).Style(s.Grow(1), s.Margin(0, -6), s.Padding(0, 6), s.Gap(4)).Children(func() {
			for _, n := range a.sidebarItems() {
				a.navItem(n.icon, n.label, n.route)
			}
			// 聚合漫游横跨所有来源，不随当前来源的导航变化；没有可漫游的来源时不出入口。
			// 图标用跨来源的地球，避免和单源「私人漫游」的声波图标重合。
			if len(a.roamSources()) > 0 {
				a.navItem(iconGlobe, T("Mixed Radio"), route{page: pageRoam})
			}
			if a.searched.query != "" && a.searched.src == a.id {
				a.navItem(iconSearch, T("Search Results"), a.searched)
			}
			a.navItem(iconDownload, T("Downloads"), route{page: pageDownloads})
			a.navItem(iconCharts, T("Listening Stats"), route{page: pagePlayStats})
			if a.can("playlists") {
				a.myPlaylists(T("My Playlists"), a.mine, true, &a.mineCollapsed)
				a.myPlaylists(T("Saved Playlists"), a.saved, false, &a.savedCollapsed)
			}
		})

		// The plugins others made are the app's, whichever source is active.
		a.navItem(iconPlug, T("Plugins"), route{page: pagePlugins})
		a.accountRow()
	})
}

func (a *app) navItem(icon *ui.SVG, label string, r route) {
	p := a.pal
	selected := a.route.page == r.page && !a.nowPlaying && (r.page != pageBrowse || a.route.id == r.id)
	b := ui.ButtonBase().Key(label).Style(s.Height(34), s.Padding(0, 10, 0, 10), s.Gap(10), s.Radius(8), s.Align(s.Center), s.Justify(s.Start)).FocusRing(false)
	// 侧栏项在指针下的频率很高，底色用常驻叠层 + 姿态淡入淡出，
	// 不使用 AnimateColor（它会每帧重建整份视图）。
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	selectedBg, hoverBg := selected, !selected && b.Hovered()
	color := p.text
	if selected {
		color = p.accent
	}
	b.Children(func() {
		fadeLayer(p.press, selectedBg, 8)
		fadeLayer(p.hover, hoverBg, 8)
		// 选中指示条同样靠淡入淡出，选中时展开到可见。
		// TODO(mygo 1.0): .Background(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		marker := ui.Box().Key("nav-active").Style(s.Position(s.Absolute), s.Left(-1), s.Top(9), s.Width(3), s.Height(16), s.Radius(2), s.Background(p.accent))
		markerFade := float32(1)
		if selected {
			markerFade = 0
		}
		// TODO(mygo 1.0): style.Transform has no Fade: fade with s.Opacity(1 - fade) (Fade markerFade was left out)
		// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
		marker.AnimatePose(s.Transform{}, ui.Animation{Duration: 160 * time.Millisecond})
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon).Style(s.Width(17), s.Height(17), s.TextColor(color))
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(s.FontSize(13.5), s.FontWeight(500), s.TextColor(color))
	})
	b.OnClick(func() {
		a.open(r)
	})
}

// clearSearch empties the field and forgets the search last shown, which
// the sidebar goes back to; on its page, it goes Home.
func (a *app) clearSearch() {
	a.searched, a.query = route{}, ""
	a.dismissSuggestions()
	if a.route.page == pageSearch && !a.nowPlaying {
		a.open(route{page: pageHome})
	}
}

// playerBarHeight is the height of the player along the foot of the pages.
const playerBarHeight = 84

// pageGap is the room between the bar over a page and its content.
const pageGap = 12

// insets returns the room the bars over a page take at its top and its
// bottom: pages pad their content by it, and scroll under the bars.
func (a *app) insets() (top, bottom float32) {
	top = topBar()
	if runtime.GOOS == "darwin" {
		// The edge reaches a little below the traffic lights' strip.
		top += topEdgePad
	}
	return top, playerBarHeight
}

// topEdgePad is the room the edge over a page leaves below the strip, on
// macOS.
const topEdgePad = 6

// buttonsHeight is the height of the window buttons off macOS, which fill
// the edge over a page.
const buttonsHeight = topBarHeight + topEdgePad

// topBar returns the height of the strip along the top of the window, as
// tall as the window buttons and the room above and below them, which
// what sits in it centers on.
func topBar() float32 {
	c := ui.Current()
	if runtime.GOOS != "darwin" {
		// The whole edge, which the buttons fill: what sits in the strip
		// centers on their glyphs.
		return buttonsHeight
	}
	return max(c.TitleBar().Height, topBarHeight)
}

// topBarHeight is the least height of the strip along the top.
const topBarHeight = 40

// startMark marks where a page's content starts, first in what scrolls:
// once it has moved up, content is under the bar at the top.
func (a *app) startMark() {
	b := ui.Box().Key("start-mark").Style(s.Height(0)).Bounds()
	if b.W > 0 {
		top, _ := a.insets()
		a.underTop = b.Y < top+pageGap-0.5
	}
}

// endMark marks where a page's content ends, last in what scrolls: while it
// is below the top of the player, content is under the player.
func (a *app) endMark() {
	c := ui.Current()
	b := ui.Box().Key("end-mark").Style(s.Height(0)).Bounds()
	if b.W > 0 {
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		sz := c.Size().Get()
		_, h := sz.Width, sz.Height
		_, bottom := a.insets()
		a.underBottom = b.Y > h-bottom+0.5
	}
}

// edgeShown returns how much of a scroll edge shows over el: fully while
// content is under its bar or the pointer is over it, and none at rest, as
// AppKit shows its edges.
func edgeShown(el ui.Element, under bool) float32 {
	target := float32(0)
	if under {
		target = 1
	}
	return el.AnimateTo("shown", target, ui.Animation{Duration: 180 * time.Millisecond})
}

// shellGlass 为悬浮玻璃侧栏、顶部导航胶囊与底部播放胶囊提供一致的浅/深色调色参数。
func shellGlass(dark bool, lightAlpha, darkAlpha float32) (res struct{ tint, border, shade s.Color }) {
	if dark {
		res.tint = s.RGBA(26, 26, 32, darkAlpha)
		res.border = s.RGBA(255, 255, 255, 0.13)
		res.shade = s.RGBA(0, 0, 0, 0.36)
		return res
	}
	res.tint = s.RGBA(255, 255, 255, lightAlpha)
	res.border = s.RGBA(255, 255, 255, 0.68)
	res.shade = s.RGBA(0, 0, 0, 0.12)
	return res
}

// pageTop is the strip over the top of a page, frosting what scrolls under
// it as macOS 26's scroll edge does, with a floating glass capsule for back/forward.
func (a *app) pageTop() {
	c := ui.Current()
	top, _ := a.insets()
	// 顶部条只负责拖动窗口，不画材质——浅色主题下的实心白条会盖住封面氛围。
	// TODO(mygo 1.0): .Height(top) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Key("top-edge").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(top)).DragWindow()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(a.history) > 0 || len(a.forward) > 0 {
		g := shellGlass(a.pal.dark, 0.50, 0.54)
		// TODO(mygo 1.0): .Border(g.border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Shadow(g.shade) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		pill := ui.Row().Key("nav-pill").Style(s.Position(s.Absolute), s.Top(10), s.Left(16), s.Height(34), s.Padding(0, 6, 0, 6), s.Gap(2), s.Radius(999), s.Align(s.Center), s.BorderWidth(1), s.BorderColor(g.border), s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: -4, Color: g.shade})).Material(glass.Glass{Style: glass.Regular, Clarity: 0.74, Tint: g.tint})

		pill.Children(func() {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			back := iconButton(iconBack, 17, a.pal.text.Alpha(0.75), T("Back")).Key("back").Disabled(len(a.history) == 0)
			if len(a.history) == 0 {
				// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
				back.Style(ui.LiveOpacity(0.35))
			}
			back.OnClick(func() {
				a.back()
			})
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if len(a.forward) > 0 && iconButton(iconForward, 17, a.pal.text.Alpha(0.75), T("Forward")).Key("forward").Clicked() {
				a.goForward()
			}
		})
	}
}

func (a *app) content() {
	// 切页动作可能发生在列表头构建中，等下一次构建再交换页面状态。
	a.restorePagePosition()
	// Pages mark where their content is, as they scroll.
	a.underTop, a.underBottom = false, false
	switch a.route.page {
	case pageHome:
		a.homePage()
	case pagePlaylist:
		a.playlistPage()
	case pageSearch:
		a.searchPage()
	case pageStations:
		a.stationsPage()
	case pageRoam:
		a.roamPage()
	case pageArtist:
		a.artistPage()
	case pageAlbum:
		a.albumPage()
	case pageShow:
		a.showPage()
	case pageShows:
		a.showsPage()
	case pageSimilar:
		a.similarPage()
	case pageLiked:
		a.likedPage()
	case pageSavedAlbums:
		a.savedAlbumsPage()
	case pageBrowse:
		a.browsePage()
	case pageSection:
		a.sectionPage()
	case pageDownloads:
		a.downloadPage()
	case pagePlugins:
		a.pluginsPage()
	case pagePlayStats:
		a.playStatsPage()
	case pageStatsRecap:
		a.statsRecapPage()
	}
	// 从队列的「播放自」回来：列表已经建好，滚到当前歌。
	if loc := a.locate; loc != nil && loc.r == a.route {
		a.locate = nil
		a.trackList.ScrollTo(loc.row+1, s.Start)
	}
}

// centered shows a message, with a retry button if retry is set: what a
// page shows in place of what failed to load. Where the source wants the
// listener to sign in or set it up, it offers that.
func (a *app) centered(err string, retry func()) {
	top, bottom := a.insets()
	// TODO(mygo 1.0): .Padding(top) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Grow(1), s.Padding(top, 0, bottom, 0), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(err).Style(s.TextColor(a.pal.muted), s.FontSize(13), s.TextAlign(s.Center), s.MaxWidth(520))
		ui.Row().Style(s.Gap(10)).Children(func() {
			a.remedy()
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if retry != nil && ui.Button(T("Retry")).Key("retry").Clicked() {
				retry()
			}
		})
	})
}

// remedy is a button that takes the listener where the source's error can be
// fixed, if it said one.
func (a *app) remedy() {
	lib := a.library
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch {
	case lib.needsSignIn && lib.signedOut():
		ui.PrimaryButton(T("Sign In")).Key("sign-in").OnClick(func() {
			a.promptSignIn(lib)
		})
	case lib.needsSetup:
		ui.PrimaryButton(T("Open Plugins")).Key("setup").OnClick(func() {
			a.openPlugins()
		})
	}
}

// Loading what the pages show.

// homeFresh is how long what Home shows stays good. A plugin's picks may change
// by the hour; the app may stay open overnight.
const homeFresh = time.Hour

// loadHome loads what the Home of a source shows: its own page if it makes one
// up, else what it played lately, the playlists being the sidebar's.
func (a *app) loadHome(lib *library) {
	lib.homeLoading, lib.homeErr = true, ""
	at := time.Now()
	epoch := lib.pageEpoch
	go func() {
		var home *music.Browse
		var recent []music.Track
		var homeErr, recentErr error
		if lib.can("home") {
			home, homeErr = lib.src.Home()
		}
		if home == nil || len(home.Sections) == 0 {
			home = nil
			if lib.can("recent") {
				recent, recentErr = lib.src.Recent()
			}
		}
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) {
				return
			}
			lib.homeLoading = false
			// 临时失败不能抹掉可操作缓存；成功的空结果仍然可以清空旧内容。
			if homeErr == nil && recentErr == nil || home != nil || len(recent) > 0 {
				lib.home, lib.recent = home, recent
			}
			lib.homeAt = at
			switch {
			case homeErr != nil:
				lib.homeErr = a.problem(lib, homeErr, T("Couldn't load this page"), "Home")
			case recentErr != nil:
				lib.homeErr = a.problem(lib, recentErr, T("Couldn't load this page"), "Home")
			default:
				if lib.can("home") || lib.can("recent") {
					a.sourceResult(lib, "Home", nil)
				}
			}
		})
	}()
}

// freshenHome loads the home page again a while after it last did.
func (a *app) freshenHome() {
	lib := a.library
	if !lib.homeLoading && !lib.homeAt.IsZero() && time.Since(lib.homeAt) > homeFresh {
		a.loadHome(lib)
	}
}

// listsFresh is how long the listener's playlists and liked songs, as last
// loaded, are taken to be what the source has. They change elsewhere too, in
// its own apps and on its website: opened again after it, or as the window
// comes back to the front, they are asked for anew.
const listsFresh = 30 * time.Second

// loadPlaylist loads a playlist's page, and plays it once it has, if thenPlay.
// Loaded a while ago, it shows as it was while it's asked for anew.
func (a *app) loadPlaylist(lib *library, id string, thenPlay bool) {
	if pl := lib.playlists[id]; pl != nil {
		if thenPlay {
			a.playQueueFromRoute(route{page: pagePlaylist, src: lib.id, id: id}, pl.Name, pl.Tracks, firstPlayable(pl.Tracks))
		}
		if !lib.freshPl[id] && time.Since(lib.plAt[id]) > listsFresh {
			a.freshenPlaylist(lib, id)
		}
		return
	}
	if lib.loadingPl[id] {
		return
	}
	lib.loadingPl[id] = true
	delete(lib.plErr, id)
	at := time.Now()
	epoch := lib.pageEpoch
	go func() {
		pl, err := answered(lib.src.Playlist(id))
		a.post(func() {
			// 账号或来源换代后，旧响应不能改写新缓存，也不能触发旧账号的登录提示。
			if !a.libraryCurrent(lib, epoch) {
				return
			}
			delete(lib.loadingPl, id)
			if err != nil {
				lib.plErr[id] = a.problem(lib, err, T("Couldn't load this playlist"), "Playlist")
				return
			}
			a.sourceResult(lib, "Playlist", err)
			lib.playlists[id], lib.plAt[id] = pl, at
			if thenPlay {
				a.playQueueFromRoute(route{page: pagePlaylist, src: lib.id, id: id}, pl.Name, pl.Tracks, firstPlayable(pl.Tracks))
			}
		})
	}()
}

// freshenPlaylist asks for a loaded playlist anew, which shows as it was until
// the answer takes its place. Failing, it stays as it was.
func (a *app) freshenPlaylist(lib *library, id string) {
	was := lib.playlists[id]
	before := *was
	lib.freshPl[id] = true
	at := time.Now()
	epoch := lib.pageEpoch
	go func() {
		pl, err := answered(lib.src.Playlist(id))
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) {
				return
			}
			delete(lib.freshPl, id)
			a.sourceResult(lib, "Playlist", err)
			// Changed in the app meanwhile, its songs or name, or forgotten:
			// what's there is newer than what was asked for.
			if err != nil || lib.playlists[id] != was || !sameList(was.Tracks, before.Tracks) ||
				was.Name != before.Name || was.Saved != before.Saved {
				return
			}
			lib.playlists[id], lib.plAt[id] = pl, at
		})
	}()
}

// sameList reports whether x and y are one list, not two alike: the app's
// changes to a playlist's songs make a new one.
func sameList(x, y []music.Track) bool {
	return len(x) == len(y) && (len(x) == 0 || &x[0] == &y[0])
}

// freshen asks anew for what the listener keeps of the active source, as
// the window comes back to the front: their playlists, and the page showing
// if it's one of them.
func (a *app) freshen() {
	lib := a.library
	if lib == nil || !lib.started {
		return
	}
	if time.Since(lib.mineAt) > listsFresh {
		a.loadMine(lib)
	}
	if r := a.route; r.src == lib.id && (r.page == pagePlaylist || r.page == pageLiked) {
		a.load(r)
	}
}

func firstPlayable(tracks []music.Track) int {
	for i := range tracks {
		if !tracks[i].Unavailable {
			return i
		}
	}
	return 0
}

// sidebarItem is an entry of the sidebar.
type sidebarItem struct {
	icon  *ui.SVG
	label string
	route route
}

// builtinPages are the app's pages a source's sidebar can have, each with what
// it needs the source to do, and how it's called and looks by default.
var builtinPages = map[string]struct {
	page  pageKind
	needs string
	label string
	icon  func() *ui.SVG
}{
	"home":        {pageHome, "", "Home", func() *ui.SVG { return iconHome }},
	"liked":       {pageLiked, "liked", "Liked Songs", func() *ui.SVG { return iconHeart }},
	"savedAlbums": {pageSavedAlbums, "savedAlbums", "Saved Albums", func() *ui.SVG { return iconAlbum }},
	"stations":    {pageStations, "stations", "Radio", func() *ui.SVG { return iconRadio }},
	"shows":       {pageShows, "shows", "Podcasts", func() *ui.SVG { return iconPodcast }},
}

// sidebarItems is what the source's Navigation says the sidebar has, or else an
// entry for each of the app's pages it can do.
func (a *app) sidebarItems() []sidebarItem {
	var items []sidebarItem
	nav := a.src.Info().Navigation
	if len(nav) == 0 {
		for _, name := range []string{"home", "liked", "savedAlbums", "stations", "shows"} {
			nav = append(nav, music.NavItem{Builtin: name})
		}
	}
	for _, n := range nav {
		if n.Builtin == "" {
			if a.can("browse") {
				items = append(items, sidebarItem{navIcon(n.Icon), n.Title, route{page: pageBrowse, id: n.Page}})
			}
			continue
		}
		b, ok := builtinPages[n.Builtin]
		if !ok || b.needs != "" && !a.can(b.needs) {
			continue
		}
		item := sidebarItem{b.icon(), n.Title, route{page: b.page}}
		if item.label == "" {
			item.label = T(b.label)
		}
		if n.Icon != "" {
			item.icon = navIcon(n.Icon)
		}
		items = append(items, item)
	}
	return items
}

// builtinTitle is what the source calls one of the app's pages, or else what the
// app does.
func (a *app) builtinTitle(name string) string {
	for _, n := range a.src.Info().Navigation {
		if n.Builtin == name && n.Title != "" {
			return n.Title
		}
	}
	return T(builtinPages[name].label)
}

// sourceSwitcher chooses the active source, once there is another. It takes no
// room of its own: beside the window buttons where they sit over the sidebar, in
// the strip they leave empty, and elsewhere just a line of text atop it. It
// drops down a list of the sources, in the colors of the account menu, with a
// check by the active one.
func (a *app) sourceSwitcher() {
	c := ui.Current()
	if len(a.libs) < 2 {
		return
	}
	p := a.pal
	const height = 24
	chosen := a.library.id
	// TODO(mygo 1.0): ui.SelectBase takes a signal in 1.0, not a pointer: keep chosen in a *ui.Signal and pass it
	sel := ui.SelectBase(&chosen).Key("source")
	b := sel.Trigger.Height(height).PaddingX(7).Gap(4).Radius(7).AlignItems(s.Center).
		FocusRing(false).Label(T("Plugin"))
	if left := c.TitleBar().Left; left > 0 {
		// 悬浮侧栏外层已有 10px 边距，macOS 窗口按钮旁的来源选择器坐标同步扣除外边距。
		b.Absolute().Top(max(4, (topBar()-height)/2-10)).Left(max(4, left+2)).MaxWidth(sidebarWidth - left - 26)
	} else {
		b.AlignSelf(s.Start).Margin(0, 0, 4, -7).MaxWidth(sidebarWidth - 32)
	}
	color := p.muted
	if b.Hovered() || sel.Open() {
		b.Background(p.hover)
		color = p.text
	}
	b.Children(func() {
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(a.name()).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(color), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		// TODO(mygo 1.0): .TextColor(p.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconUpDown).Style(s.Width(11), s.Height(11), s.TextColor(p.faint))
	})
	pop := popoverColors(p.dark)
	sel.Popup(func(panel ui.Element) {
		panel.Style(s.Margin(6, 0, 0, 0)).Padding(5).Gap(1).MinWidth(180).MaxWidth(sidebarWidth+60).
			Radius(12).Background(pop.fill).Border(0.5, pop.edge).Shadow(0, 8, 24, -4, s.RGBA(0, 0, 0, 0.2))
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, lib := range a.libs {
			name := lib.name()
			// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .PaddingX is an attribute now: put s.PaddingX(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
			item := sel.Item(lib.id).Label(name).Height(30).PaddingX(8).Gap(8).Radius(7).AlignItems(s.Center)
			if item.Highlighted() {
				item.Background(p.press)
			}
			item.Children(func() {
				// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				check := ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(p.text), s.NoShrink(true))
				if lib != a.library {
					// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
					check.Style(ui.LiveOpacity(0))
				}
				// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(name).Style(s.FontSize(13), s.TextColor(p.text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			})
		}
	})
	if b.Changed() {
		a.switchSource(chosen)
	}
}

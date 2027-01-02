package app

import (
	"reflect"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

const (
	sidebarWidth    = 232
	narrowNavWidth  = 188
	sidebarIconSize = 17
)

// 窄窗侧栏让出的宽度也要算进翻页距离和网格列宽。
func navWidth(w float32) float32 {
	return min(sidebarWidth, max(narrowNavWidth, w-812))
}

func (a *app) view() {
	c := ui.Current()
	a.winCtx = c
	a.previewFlow = hintFlow{}
	a.intent = hintIntent{busy: ui.NewSignal(false)}
	ui.OnCleanup(func() {
		if a.intent.cancel != nil {
			a.intent.cancel()
		}
	})
	a.watchHintScroll(a.pageScroll)
	// 提示条的外观要在第一条出现之前登记。
	a.toastViewport()
	a.watchStale()
	// 玻璃开启时菜单改在窗口里画（系统菜单做不了玻璃），面板填玻璃材质；关掉回到系统菜单。
	presentMenus := func() {
		// 让动态创建的通用控件与窗口外壳共用同一档透明度。
		a.settings.applyGlass()
		if a.glassOn(c) {
			ui.MenuMaterial = func() ui.Material { return glass.Glass{} }
			c.SetMenuPresentation(ui.PopoverMenus)
		} else {
			ui.MenuMaterial = nil
			c.SetMenuPresentation(ui.SystemMenus)
		}
	}
	presentMenus()
	ui.Watch(func() bool { a.settingsRev.Get(); return a.glassOn(c) }, func(_, _ bool) { presentMenus() })
	// 「精简动效」跟着设置走；系统要求减少动效时框架自己已经处理，这里只补上应用内的选择。
	ui.Watch(func() bool { a.settingsRev.Get(); return a.settings.ReduceMotion }, func(on, _ bool) { c.SetReduceMotion(on) })
	// 控件文字和主题色在创建时确定，其他设置变化不应打断正在进行的输入。
	// 主题跟着在播封面走；改了强调色预设就重新推一次。
	pushThemes := a.followAccent(c)
	ui.DynamicOn(a.viewAccent, func(string) {
		pushThemes()
		ui.DynamicOn(a.viewLanguage, func(string) {
			ui.DynamicOn(func() bool { return c.Theme().Dark }, func(bool) { a.mainView() })
		})
	})
}

func (a *app) mainView() {
	c := ui.Current()
	ui.Watch(func() bool {
		return a.nowPlaying.Get() && a.npPane.Get() == paneStage && a.ps.track.Get() != nil && a.ps.track.Get().ShowID == "" && !c.WindowHidden().Get()
	}, func(visible, _ bool) {
		if !visible && a.stageWeb.open {
			a.leaveWebStage()
		}
	})
	a.pal = paletteFor(c.Theme())
	// 强调色取主题，换歌时随主题平滑变化，不用重建。
	a.pal.accent, a.pal.onAccent = s.Palette.Accent, s.Palette.AccentText
	p := a.pal

	a.watchPlaybackClock()
	a.watchMarkStall()
	a.watchBarHint()
	// 底栏小封面换歌的进度：每次换歌翻转目标，从当前位置接上，连续切歌不排队。
	a.barCoverK = ui.AnimateTo(func() float32 { return float32(a.barCoverSwap.Get()) }, ui.Animation{Duration: 190 * time.Millisecond, Ease: ui.EaseOut})
	a.flyK = ui.NewAnimated(1, coverFlyEase)
	a.queueGrowK, a.queueFlashK, a.queueCloseK = ui.NewAnimated(1, queueGrowEase), ui.NewAnimated(1, queueFlashEase), ui.NewAnimated(1, queueCloseEase)
	a.queueNudge = ui.NewAnimated(1, queueNudgeEase)
	a.checkSleepTimer()
	ui.Dynamic(a.shortcuts)
	ui.Watch(a.nowPlaying.Get, func(open, _ bool) {
		if open {
			a.leaveQQReport()
			a.queueOpen.Set(false)
			ensureSignal(&a.collections.open).Set(false)
		}
	})

	// Back to the front, after the listener may have changed their
	// playlists elsewhere.
	ui.Watch(c.WindowActive().Get, func(active, _ bool) {
		if active && a.wasBehind {
			a.freshen()
		}
		a.wasBehind = !active
	})

	vib := c.Vibrancy()
	c.Root().Style(s.Dynamic(func() s.Attr {
		if vib.Get() {
			return s.Background(s.Transparent)
		}
		return s.Attr{}
	}))
	root := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
	a.updateStageControls(root)
	// 输入框与弹窗优先处理空格，关闭后再恢复全局播放快捷键。
	canToggle := func() bool {
		return !a.searchBox.Focused() && !a.settingsSearchBox.Focused() && !a.community.box.Focused() && !ensureSignal(&a.commandPalette.open).Peek() && !a.stagePanelOpen.Peek() && (a.sharing == nil || !ensureSignal(&a.sharing.open).Peek()) && !ensureSignal(&a.sleep.open).Peek() && !ensureSignal(&a.recognition.open).Peek() && a.playbackSwitch == nil && a.alternatives == nil && !a.resourceCommentsOpen.Peek()
	}
	root.OnKey(func(ev ui.KeyEvent) bool {
		if ev.Mods == 0 && ev.Key == ui.KeySpace && canToggle() {
			a.toggleSpacePlayback()
			return true
		}
		return false
	})
	npOpen := ui.NewMemo(func() bool { return a.nowPlaying.Get() && (a.ps.track.Get() != nil || a.wallBrowse != nil) })
	npCovered := ui.NewMemo(func() bool { return npOpen.Get() && a.npAtRest(true) })
	root.Children(func() {
		type backgroundMode struct{ backdrop, vibrancy, glass bool }
		ui.DynamicOn(func() backgroundMode {
			a.settingsRev.Get()
			return backgroundMode{a.settings.CoverBackdrop, vib.Get(), a.glassOn(c)}
		}, func(mode backgroundMode) {
			ui.Show(func() bool { return !npCovered.Get() }, func() {
				page := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
				if !mode.vibrancy && !mode.backdrop {
					page.Style(s.Background(s.Palette.Background))
					a.browseBackdrop = browseBackdropCache{}
				}
				page.Children(func() {
					if !mode.vibrancy && mode.backdrop {
						ui.Dynamic(a.browseBackdropView)
					}
					// 与背景同为定位层，保证流式子内容绘制在封面氛围之上而非被定位背景覆盖。
					ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Align(s.Stretch)).Children(func() {
						ui.Show(func() bool {
							a.pageRev.Get()
							return !a.inSettings() && a.route.page != pageVideoEditor && a.route.page != pageVideoPublish
						}, func() {
							// 顶栏的硬边缘延伸到面板周围，避免 8px 留白露出另一档封面色；面板自己盖住它，栏底的细线只落在留白里。
							width := func() float32 { return a.sidebarWidth(c.Size().Get().Width) }
							if mode.glass {
								top, _ := a.insets()
								ui.Box().Key("side-gap-fade").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(width), s.Height(top)).
									PassThrough(true).Material(glass.ScrollEdge{Hard: true, Background: s.Palette.Background})
							}
							// 留白计入原栏宽；面板、工具和吸顶行都不延伸到播放条背后。
							ui.Column().Key("sidebar").Style(s.Width(func() float32 { return width() - 16 }), s.Margin(8, 8, playerBarHeight, 8),
								s.NoShrink(true), s.Radius(12), s.Overflow(s.Clip), s.Background(func() s.Color { return sidebarSurface(c.Theme()) }),
								s.BorderWidth(0, 1, 0, 0), s.BorderColor(p.hairline)).Children(func() {
								ui.Dynamic(func() { a.pageRev.Get(); a.sidebar() })
							})
							// 侧栏右边缘的把手：窄窗的宽度由断点决定，那时不出现。
							ui.Show(func() bool { return navWidth(c.Size().Get().Width) >= sidebarWidth }, func() { a.sidebarResize(width) })
						})
						// Keyed, so that a popover of the sidebar opening or closing
						// keeps what the page and its bars hold, their edges' fades.
						ui.Box().Key("main").Style(s.Grow(1)).Children(func() {
							a.browseContent()
							ui.Show(func() bool { a.pageRev.Get(); return !a.inSettings() }, a.pageTop)
						})
					})
				})
			})
		})
		a.nowPlayingLayer(npOpen)
		// 封面飞行在页面之上、播放页和底栏之下。
		a.coverFlightView()
		ui.Show(a.usesPlayerBar, func() {
			// 玻璃开关同时影响底栏背景和音量透镜，其他设置变化不应打断拖动。
			barGlass := ui.NewMemo(func() bool { a.settingsRev.Get(); return a.glassOn(c) })
			// 插队只更新预览和队列，不能卸载指针下的播控。章节按钮的首尾可用性还依赖队列。
			feedback := ui.NewMemo(func() player.PlaybackFeedback { a.ps.rev.Get(); return a.pl.Feedback() })
			ui.Dynamic(func() {
				a.ps.track.Get()
				a.ps.stream.Get()
				a.ps.radio.Get()
				feedback.Get()
				if a.inAudiobook() {
					a.ps.queueRev.Get()
				}
				a.pageRev.Get() // 音源能力变了，底栏的心形也跟着来去
				barGlass.Get()
				a.playerBar()
			})
		})
		ui.Dynamic(func() { a.barHintRev.Get(); a.barHintView() })
		ui.Dynamic(func() { a.aiSuggestOverlay(npCovered.Get()) })
		ui.Show(ensureSignal(&a.collections.open), a.libraryCollections)
	})
	a.backgroundTasksLayer()
	// 评论写入可能要求登录，登录框须能接收点击，取消后仍回到原草稿。
	a.resourceCommentsView()
	a.signInDialog(a.pal)
	a.listeningDialog()
	a.installDialog(a.pal)
	a.organizerDialog()
	a.playlistNameDialog()
	a.aiSuggestionDialog()
	a.aiRefineDialog()
	ui.Show(ensureSignal(&a.diagnosisOpen), a.sourceDiagnosisView)
	a.mvDialogView()
	a.playbackSwitchView()
	a.alternativesView()
	a.lyricMatchDialog()
	a.lyricLayersDialog()
	a.mvLoginDialog()
	a.deletePlaylistDialog()
	a.stagePanel()
	// 任务进度不能重置编码器下载或公开投稿的确认。
	ui.DynamicOn(a.exportRev.Get, func(int) {
		a.stageVideoDownloadDialog()
		a.uploadAskDialog()
	})
	a.shareDialog()
	a.whatsNewDialogView()
	a.downloadPromptDialog()
	a.recognitionDialog()
	// 弹窗关闭时，属于它的 AI 请求一并作废，结果不会晚到后改写已关闭的列表。
	// 监听放在弹窗分支之外：分支随关闭一并卸载，挂在里面的监听不会再收到关闭。
	ui.Watch(ensureSignal(&a.playlistPick.open).Get, func(shown, was bool) {
		d := &a.playlistPick
		if was && !shown && d.ai && a.aiSuggestion.request == d.aiRequest {
			a.dropAISuggestion()
		}
	})
	ui.Show(ensureSignal(&a.playlistPick.open), a.playlistPickView)
	a.roamConfigView()
	a.shortcutsHelpView()
	// 命令面板画在所有页面和弹窗之上。
	ui.Show(ensureSignal(&a.commandPalette.open), a.commandPaletteView)
	// AI 写入结果可能晚于界面构建，和普通提示一起订阅，避免等到下一次切页才出现。
	ui.Dynamic(func() {
		a.toastRev.Get()
		if a.playlistRetry != nil {
			c.AddToast(*a.playlistRetry)
			a.playlistRetry = nil
		}
		if a.aiToast != nil {
			c.AddToast(*a.aiToast)
			a.aiToast = nil
		}
		if a.toast != "" {
			c.Toast(a.toast)
			a.toast = ""
		}
	})
	a.askLikes()
	a.syncWindows()
}

func (a *app) shortcuts() {
	a.pageRev.Get()
	a.settingsRev.Get()
	if a.shortcutEdit.recording != "" {
		return
	}
	a.candidatesRev.Get()
	a.shareRev.Get()
	if ensureSignal(&a.commandPalette.open).Get() {
		ui.Shortcut(ui.Cmd, ui.KeyK, a.closeCommandPalette)
		ui.Shortcut(0, ui.KeyEscape, a.closeCommandPalette)
		return
	}
	if ensureSignal(&a.collections.open).Get() {
		ui.Shortcut(0, ui.KeyEscape, a.closeCollections)
		return
	}
	ui.Shortcut(ui.Cmd, ui.KeyK, a.openCommandPalette)
	if a.nowPlaying.Get() && a.npPane.Get() == paneStage && a.pl.Current() != nil {
		ui.Shortcut(0, ui.KeyF11, a.toggleStageFullScreen)
	}
	if a.stagePanelOpen.Get() || (a.sharing != nil && ensureSignal(&a.sharing.open).Get()) || ensureSignal(&a.downloadPrompt.open).Get() || ensureSignal(&a.recognition.open).Get() || a.playbackSwitch != nil || a.alternatives != nil || a.resourceCommentsOpen.Get() {
		return
	}
	// ? 打开快捷键说明；焦点在输入框里时把键留给文字。
	ui.Shortcut(ui.Shift, ui.KeySlash, func() {
		if !ui.Current().FocusTakesText() {
			a.openShortcutsHelp()
		}
	})
	// The side buttons of a mouse, the keys of keyboards that have them
	// and swipes between pages, and the keys of Music.
	ui.Show(func() bool {
		return !a.searchBox.Focused() && !a.settingsSearchBox.Focused() && !a.community.box.Focused() && !ensureSignal(&a.sleep.open).Get()
	}, func() {
		ui.Shortcut(0, ui.KeySpace, a.toggleSpacePlayback)
	})
	ui.Shortcut(0, ui.KeyBack, a.back)
	ui.Shortcut(0, ui.KeyForward, a.goForward)
	ui.Shortcut(ui.Cmd, ui.KeyBracketLeft, a.back)
	ui.Shortcut(ui.Cmd, ui.KeyBracketRight, a.goForward)
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		a.nowPlaying.Set(false)
		if a.inSettings() {
			a.settingsSearchBox.Focus()
		} else {
			a.searchBox.Focus()
		}
	})
	if a.nowPlaying.Get() {
		// 墙上的方向键走卡片，Enter 展开选中的卡；设置抽屉有自己的控件。
		if a.npPane.Get() == paneWall && !a.wallState.settingsOpen {
			ui.Shortcut(0, ui.KeyLeft, func() { a.wallStep(ui.KeyLeft) })
			ui.Shortcut(0, ui.KeyRight, func() { a.wallStep(ui.KeyRight) })
			ui.Shortcut(0, ui.KeyUp, func() { a.wallStep(ui.KeyUp) })
			ui.Shortcut(0, ui.KeyDown, func() { a.wallStep(ui.KeyDown) })
			ui.Shortcut(0, ui.KeyEnter, a.wallOpenFocused)
		}
		ui.Shortcut(0, ui.KeyEscape, func() {
			if a.npPane.Get() == paneStage {
				a.stageBack()
				return
			}
			// 设置和菜单在最上层，Esc 先关它们；设置走 220ms 滑出。
			if a.wallState.settingsOpen {
				a.wallCloseSettings()
				return
			}
			if a.closeNowPlayingDrawer() {
				return
			}
			if a.npPane.Peek() == paneWallGrid {
				a.backFromQueueWall()
				return
			}
			// 浏览墙的 Esc 先退出这次浏览，回到底下的页面。
			if a.npPane.Get() == paneWall && a.wallBrowse != nil {
				a.wallBrowse = nil
				a.nowPlaying.Set(false)
				a.wallReset()
				return
			}
			// Esc 先收起其他歌曲的预览，再回到打开墙之前的播放视图。
			if a.npPane.Peek() == paneWall {
				if a.wallState.expanded && a.wallState.expID != a.wallState.playingID {
					a.wallLocate()
				} else if a.npWallFromPlaying {
					a.backFromQueueWall()
				} else {
					a.nowPlaying.Set(false)
				}
				return
			}
			// 观看模式先退回普通 MV 页，再按一次才回到之前的模式。
			if a.mv.watching && a.npPane.Get() == paneMV {
				a.mv.watching, a.mv.controls = false, false
				bump(a.mvRev)
				return
			}
			a.previousPlayingMode()
		})
		// ⌘ and a number choose Now Playing's tab of that place.
		if a.pl.Current() != nil {
			for i, t := range a.npTabs() {
				ui.Shortcut(ui.Cmd, ui.Key1+ui.Key(i), func() { a.choosePane(t.pane) })
			}
		}
	}
}

// open opens a page, remembering the one before for the back button, and
// closes Now Playing over it, though it is the page open. A page of another
// source makes that source the active one.
func (a *app) open(r route) {
	a.nowPlaying.Set(false)
	if r.src == "" {
		r.src = a.route.src
	}
	if r.page == pagePlaylist {
		r = a.libOf(r.src).collectionRoute(r)
	}
	if r == a.route {
		return
	}
	if a.leaveVideoClip(func() { a.open(r) }) {
		return
	}
	a.history, a.forward = append(a.history, a.route), nil
	// 只有打开新入口才按层级入场；同页筛选和异步刷新不重播切页动画。
	switch r.page {
	case pagePlaylist, pageAlbum, pageArtist, pageCollabs, pageShow, pageSimilar, pageSection, pageSongDossier:
		a.enterPage(18, r)
	default:
		a.enterPage(0, r)
	}
	a.show(r)
}

// 设置里换分类只换右侧内容，不重播整页入场，否则整页会先暗一下再亮回来。
func (a *app) enterPage(dx float32, r route) {
	if a.inSettings() && r.page == a.route.page {
		return
	}
	a.browseMotion.enter(dx)
}

// 同一次搜索只换结果分类，顶栏输入框和未提交的草稿都应该保留。
func (r route) searchFieldKey() route {
	r.kind = ""
	// 综合页只是同一批结果换个排法：抹掉它的标记，进出综合都不丢输入框里没提交的草稿。
	// AI 的 discoveryID 和非搜索页的 id 仍各算各的。
	if r.page == pageSearch && r.id == searchOverviewID {
		r.id = ""
	}
	return r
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
	r = lib.collectionRoute(r)
	if a.route.page == pageLyricCenter && r != a.route {
		a.lyricBatch.stop()
		if a.lyricMatch != nil && a.lyricMatch.center != nil {
			a.lyricMatchOpen.Set(false)
		}
	}
	a.activate(lib)
	if r != a.route {
		a.leaveQQReport()
		if a.discovery != nil && a.discovery.cancel != nil {
			a.discovery.cancel()
			a.discovery = nil
		}
		// 飞行途中又切到别的页面：放弃这次飞行，照常短切换。
		a.flyLeave(r)
		// 旧行会跟随页面卸载，只保留选中标记最后显示的矩形。
		if a.navMove != nil {
			a.navFrom, a.navMark = a.navMark, ui.Rect{}
			a.navMove.Jump(0)
			a.navMove.Set(1)
		}
		// 离开就作废弹窗，快速返回同一页也不能恢复旧请求或旧点击。
		a.resourceComments = nil
		a.resourceCommentsOpen.Set(false)
		a.alternatives = nil
		bump(a.candidatesRev)
		a.exitTrackSelect()
		a.endShortcutRecording()
		a.shortcutEdit.confirm = false
	}
	if r.page == pageDownloads && r != a.route {
		a.enterDownloads()
	}
	if r.page == pagePlayStats && r != a.route {
		// 每次进统计页重新读一次记录，播放中新写的条目也能看到。
		a.statsPage.loaded = false
	}
	if r.page == pageSearch {
		if a.route.searchFieldKey() != r.searchFieldKey() {
			a.query = r.query
		}
		a.searched = r
	}
	if r.page != pageSettings || r.id != "device-sync" {
		a.device.result = nil
		// 离开连接表单即丢弃密码草稿；已提交的预览由同步计划单独持有。
		a.device.pass, a.device.secret = "", ""
	}
	a.revealPlaylist = r.page == pagePlaylist && r != a.route
	a.route = r
	if isBooks(lib) && (r.page == pageHome || r.page == pageBrowse || r.page == pageShow) {
		a.syncListening(false)
	}
	if r.page == pageSettings {
		a.settingsPage, a.settingsQuery = r.id, r.query
	} else if r.page == pagePlugins {
		a.settingsQuery = ""
	}
	a.load(r)
	bump(a.pageRev)
}

// load loads what the page of r shows, unless it has.
func (a *app) load(r route) {
	lib := a.libOf(r.src)
	if lib == nil {
		return
	}
	switch r.page {
	case pageHome, pageDiscover:
		a.freshenHome()
	case pagePlaylist:
		a.loadPlaylist(lib, r.id, false)
	case pageSearch:
		a.loadSearch(r, false)
	case pageCollabs:
		if lib.id == local.ID {
			a.loadBrowse(lib, "songs", false)
		} else if r.id != "" && lib.can("artist") {
			a.loadArtist(lib, r.id)
		}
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
	case pageRoam:
		// 只在进页时发起加载，失败后刷新视图不能触发下一次请求。
		for _, source := range a.roamSources() {
			a.loadStations(source)
		}
	case pageLiked:
		// 进入页面不是手动重试，也不能解除上次手动暂停。
		if lib.likedCache.scanErr != nil {
			return
		}
		if a.scanPaused(lib, scanLikes) {
			a.restoreLikedCache(lib)
			a.pauseLikedScan(lib)
			return
		}
		if !lib.likedPaged.loaded {
			a.loadLikedPage(lib)
		} else if lib.likedCache.refreshPending {
			a.freshenLiked(lib)
		} else if lib.likedPaged.more {
			a.startLikedScan(lib)
		} else if !lib.likedCache.ready || lib.likedCache.stale {
			a.freshenLiked(lib)
		} else {
			traceCollection(lib, "liked.page", "memory", 0, len(lib.likedList), time.Now(), true)
		}
	case pageSavedAlbums:
		if !lib.savedAlbumsPaged.loaded || time.Since(lib.savedAlbumsAt) > listsFresh {
			a.fetchSavedAlbums(lib, 0)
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
	if a.nowPlaying.Get() {
		if pane := a.npPane.Peek(); pane == paneWallGrid || pane == paneWall && a.wallBrowse == nil && a.npWallFromPlaying {
			a.backFromQueueWall()
			return
		}
		a.nowPlaying.Set(false)
		return
	}
	if len(a.history) == 0 || a.leaveVideoClip(a.back) {
		return
	}
	a.forward = append(a.forward, a.route)
	r := a.history[len(a.history)-1]
	a.history = a.history[:len(a.history)-1]
	a.enterPage(-18, r)
	a.flyBack(r)
	a.show(r)
}

// goForward goes to the page back left, as the forward button of a mouse
// does.
func (a *app) goForward() {
	if len(a.forward) == 0 || a.leaveVideoClip(a.goForward) {
		return
	}
	a.history = append(a.history, a.route)
	r := a.forward[len(a.forward)-1]
	a.forward = a.forward[:len(a.forward)-1]
	a.nowPlaying.Set(false)
	a.enterPage(18, r)
	a.show(r)
}

func (a *app) sourceIcon(lib *library, color s.Color) {
	if plug := pluginOf(lib); plug != nil {
		// 侧栏只显示本地图标，不联网取作者头像。
		a.pluginBadge(lib, plug.Icon(), sidebarIconSize)
		return
	}
	icon := iconNote
	if lib.id == local.ID {
		icon = iconDatabase
	}
	ui.Icon(icon).Style(s.Width(sidebarIconSize), s.Height(sidebarIconSize), s.TextColor(color))
}

// 吸顶行必须和面板同色且不透底，否则滚过的歌名会穿过选择器。
// 清空队列会同步改变主题，样式重算时不一定处于窗口回调中。
func sidebarSurface(t *ui.Theme) s.Color {
	if t.Dark {
		return t.Background.Mix(s.RGB(0, 0, 0), 0.16)
	}
	return t.Background.Mix(s.RGB(0, 0, 0), 0.042)
}

// sidebarCompact reports whether the sidebar is at its compact size.
func sidebarCompact() func() bool {
	size := ui.Current().Size()
	return func() bool {
		r := size.Get()
		return r.Height < 724 || navWidth(r.Width) < 210
	}
}

func sidebarSize(regular, compact float32) func() float32 {
	compactSize := sidebarCompact()
	return func() float32 {
		if compactSize() {
			return compact
		}
		return regular
	}
}

func (a *app) sidebar() {
	p, c := a.pal, ui.Current()
	top := func() float32 {
		if c.TitleBar().Get().Left > 0 {
			return topBar() - 8
		}
		return 9
	}
	scroll := a.navScroll
	a.watchHintScroll(scroll)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.PaddingTop(top), s.PaddingX(sidebarSize(10, 7)), s.PaddingBottom(sidebarSize(10, 6)), s.Gap(sidebarSize(5, 2))).DragWindow().Children(func() {
		a.sidebarBrand()
		list := ui.ScrollView().Key(a.id).TrackScroll(scroll).Style(s.Grow(1), s.MinHeight(0), s.Gap(sidebarSize(2, 1)), s.Margin(0, -6), s.Padding(0, 6))
		// 同一帧可能收到多格。只在缓动结束或滚动条、触控板接管后同步实际位置。
		var target float32
		ui.Effect(func() {
			if !scroll.Scrolling() {
				target = scroll.Y()
			}
		})
		list.OnScroll(func(ev ui.ScrollEvent) bool {
			if ev.Precise || ev.Mods != 0 || ev.DY == 0 || c.Preferences().ReduceMotion {
				return false
			}
			y := scroll.Y()
			// 同向累加，反向从眼前的位置折返，不追赶旧目标。
			if (target-y)*ev.DY < 0 {
				target = y
			}
			target = min(scroll.MaxY(), max(0, target+ev.DY))
			if target == y {
				list.ScrollTo(0, y) // 刚好在边界反向时，取消同帧尚未画出的位移。
				return false
			}
			list.ScrollTo(0, target, ui.Animation{Duration: 50 * time.Millisecond, Ease: ui.EaseOut})
			return true
		})
		list.Children(func() {
			topItems, sourceItems, hidden := a.layoutNavigation()
			for _, n := range topItems {
				a.navItem(n.icon, n.label, n.route)
			}
			// 常用入口随歌单滚走，只有当前音源停在品牌下方。
			ui.Column().Style(s.Position(s.Sticky), s.Top(0), s.NoShrink(true), s.Background(func() s.Color { return sidebarSurface(c.Theme()) }),
				s.MarginTop(sidebarSize(9, 4)), s.PaddingTop(sidebarSize(9, 5)), s.PaddingBottom(sidebarSize(5, 2)),
				s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.hairline)).Children(func() {
				a.sourceSwitcher()
				// 吸顶音源下方给一层渐隐：歌单滚上来时不硬切在音源行下面。
				ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(-14), s.Height(14), s.Opacity(func() float32 {
					if scroll.Y() > 0 {
						return 1
					}
					return 0
				})).PassThrough(true).Draw(func(cp *ui.Painter, r ui.Rect) {
					bg := sidebarSurface(cp.Theme())
					cp.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
						{Color: bg, At: 0}, {Color: bg.Alpha(0), At: 1},
					}}, 0)
				})
			})
			for _, n := range sourceItems {
				a.navItem(n.icon, n.label, n.route)
			}
			if a.settings.FavoriteTargets[a.library.id].AppOnly {
				a.navItem(iconHeart, T("App favorites"), route{page: pageAppFavorites, src: a.library.id})
			}
			if len(hidden) > 0 {
				// 从“更多”进入后仍显示当前页的位置，返回常用页时再收起。
				active := false
				for _, n := range hidden {
					if a.route.page == n.route.page && a.route.id == n.route.id {
						active = true
						break
					}
				}
				more := ui.NewSignal(active)
				a.navButton(iconMore, T("More pages"), false).Role(ui.RoleDisclosure).Expanded(more).OnClick(func() { more.Set(!more.Peek()) }).Children(func() {
					ui.Spacer()
					ui.Icon(func() *ui.SVG {
						if more.Get() {
							return iconDown
						}
						return iconForward
					}).Style(s.Width(12), s.Height(12), s.TextColor(p.muted))
				})
				ui.Show(more.Get, func() {
					for _, n := range hidden {
						a.navItem(n.icon, n.label, n.route)
					}
				})
			}
			if a.can("playlists") {
				a.myPlaylists(T("My Playlists"), a.mine, true, &a.mineCollapsed, &a.mineFilter)
				a.myPlaylists(T("Saved Playlists"), a.saved, false, &a.savedCollapsed, &a.savedFilter)
			}
		})
		ui.Column().Style(s.NoShrink(true), s.Gap(sidebarSize(2, 1)), s.PaddingTop(sidebarSize(7, 5)), s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.hairline)).Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(-23), s.Height(22), s.Opacity(func() float32 {
				if scroll.Y() < scroll.MaxY() {
					return 1
				}
				return 0
			})).PassThrough(true).Draw(func(cp *ui.Painter, r ui.Rect) {
				bg := sidebarSurface(cp.Theme())
				cp.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
					{Color: bg.Alpha(0), At: 0}, {Color: bg, At: 0.7},
				}}, 0)
			})
			// 空闲时工具共用一行，下载中的进度独立显示，不能压掉歌单或缩窄命中区。
			a.downloadIndicator()
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				tool := func(icon *ui.SVG, label string, selected bool, open func()) ui.Element {
					b := iconButton(icon, 16, p.muted, label).Tooltip(label).OnClick(open)
					b.Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(34), s.Radius(7))
					if selected {
						b.Style(s.Background(p.selectedTint()), s.TextColor(p.text))
					}
					return b
				}
				download := tool(iconDownload, T("Downloads"), a.route.page == pageDownloads, func() { a.open(route{page: pageDownloads}) })
				a.downloadHint(download)
				tool(iconVideoProjects, T("Video Projects"), a.route.page == pageVideoWorks, func() { a.open(route{page: pageVideoWorks}) })
				tool(iconPlug, T("Plugins"), false, func() { a.open(route{page: pagePlugins}) })
				tool(iconAddSource, T("Add Source"), false, func() { a.open(route{page: pagePlugins, id: communityTab}) })
				tool(iconSettings, T("Settings"), false, a.openSettings)
			})
		})
	})
}

func (a *app) navItem(icon *ui.SVG, label string, r route) {
	selected := a.route.page == r.page && a.route.id == r.id
	button := a.navButton(icon, label, selected).OnClick(func() { a.open(r) })
	if r.page == pageLiked || r.page == pageRecent {
		a.libraryHint(button, a.library, label, r.page)
	}
}

func (a *app) navSelection(b ui.Element) {
	p, c := a.pal, ui.Current()
	// 封面取出的浅青、亮黄直接当浅底字色会看不清；跟着主题变色，不重建列表。
	ink := func() s.Color {
		if p.dark {
			// 深色主题的强调色本身可能很暗，选中项的字会几乎看不见；提亮到能在选中项自己的底色块上读清。
			// 字压在自己的底色块上，玻璃侧栏又比不透明底色亮；按更亮的那层估算，才够 4.5:1。
			surface := sidebarSurface(c.Theme()).Mix(c.Theme().Text, 0.15)
			return readableOn(c.Theme().Accent.Alpha(0.2).Over(surface), c.Theme().Accent)
		}
		return c.Theme().Accent.Mix(p.text, 0.44)
	}
	b.Style(s.Background(p.selectedTint()), s.TextColor(ink), s.FontWeight(600)).Draw(func(cp *ui.Painter, r ui.Rect) {
		if controlGlass(cp) {
			glassHighlight(cp, r, 7, 0.36, ui.Point{X: 0.18, Y: 0.09})
		}
		// 首帧绑定时新行还没有坐标，等布局完成后再算位移；连点从上一帧画出的位置接续。
		mark := ui.Rect{X: r.X, Y: r.Center().Y - 8, W: 3, H: 16}
		color := ink()
		if progress := a.navMove; progress != nil && progress.Peek() < 1 {
			t := progress.Peek()
			if from := a.navFrom; from.H > 0 && abs32(from.Y-mark.Y) <= 112 {
				mark.Y = lerp(from.Y, mark.Y, t)
			} else {
				color = color.Alpha(t)
			}
			cp.AnimationFrame()
		}
		a.navMark = mark
		cp.Fill(mark, color, 2)
	})
}

func (a *app) navButton(icon *ui.SVG, label string, selected bool) ui.Element {
	p := a.pal
	b := ui.ButtonBase().Key(label).Label(label).Style(s.Height(sidebarSize(34, 29)), s.PaddingX(sidebarSize(10, 7)), s.Gap(sidebarSize(10, 7)), s.Radius(7), s.Align(s.Center), s.Justify(s.Start))
	b.Style(s.Pressed(s.Scale(0.987)), ui.Animate(&ui.Transition{Pose: true, Animation: contentEase}))
	// 侧栏项在指针下的频率很高，底色用常驻叠层 + 姿态淡入淡出，
	// 不使用 AnimateColor（它会每帧重建整份视图）。
	hot := ui.NewSignal(false)
	b.OnHover(hot.Set)
	b.Style(s.TextColor(p.text))
	if selected {
		a.navSelection(b)
	} else {
		pressGlass(b, 7)
	}
	b.Children(func() {
		fadeLayer(p.hover, func() bool { return !selected && hot.Get() }, 7)
		glyph := ui.Icon(icon).Style(s.Width(sidebarIconSize), s.Height(sidebarIconSize))
		if !selected {
			glyph.Style(s.TextColor(p.muted))
		}
		ui.Text(label).Style(s.FontSize(14), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
	})
	return b
}

// clearSearch empties the field and forgets the search last shown, which
// the sidebar goes back to; on its page, it goes Home.
func (a *app) clearSearch() {
	a.searched, a.query = route{}, ""
	a.dismissSuggestions()
	if a.route.page == pageSearch && !a.nowPlaying.Get() {
		a.open(route{page: pageHome})
	} else {
		bump(a.pageRev)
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
	return max(c.TitleBar().Peek().Height, topBarHeight)
}

// topBarHeight is the least height of the strip along the top.
const topBarHeight = 48

// shellGlass 为封面上的浮动控件提供深浅色调。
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

// glassOn 报告玻璃材质此刻会不会透出下面的内容：设置选了「开」，
// 或选了「跟随系统」而系统开着透明效果。
func (a *app) glassOn(c *ui.Context) bool {
	if c.Preferences().HighContrast {
		return false
	}
	switch a.settings.glassMode() {
	case "on":
		return true
	case "off":
		return false
	}
	return !c.Preferences().ReduceTransparency
}

// glassPanel 在玻璃开启时把弹层面板的实底换成玻璃材质；关掉时原样返回。
func (a *app) glassPanel(panel ui.Element) ui.Element {
	if a.glassOn(ui.Current()) {
		// 弹层常盖在封面和歌词上，保留玻璃边缘，但别让底下的文字透进表单。
		panel.Material(glass.Glass{Tint: a.pal.bg.Alpha(0.88)})
	}
	return panel
}

// popover、dialog 是 ui.PopoverBase、ui.DialogBase 的玻璃版：面板交给回调前先过 glassPanel。
func (a *app) popover(anchor ui.Element, open *ui.Signal[bool], fn func(panel ui.Element), place ...ui.Placement) {
	ui.PopoverBase(anchor, open, func(panel ui.Element) { fn(a.glassPanel(panel)) }, place...)
}

// dialogWith 的玻璃跟内容色板走；压在深色播放页上的弹层内容是深色的，玻璃也要是深色的，否则浅色主题下是白字压浅玻璃。
func (a *app) dialogWith(open *ui.Signal[bool], p palette, fn func(backdrop, panel ui.Element)) {
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		if a.glassOn(ui.Current()) {
			panel.Material(glass.Glass{Tint: p.bg.Alpha(0.88)})
		}
		fn(backdrop, panel)
	})
}

func (a *app) dialog(open *ui.Signal[bool], fn func(backdrop, panel ui.Element)) {
	a.dialogWith(open, a.pal, fn)
}

// 大弹窗只有横向碰到系统按钮时才让出顶部，避免把普通小弹窗也往下推。
func fitWindowDialog(backdrop, panel ui.Element, preferred func() ui.Size) *ui.Memo[ui.Size] {
	c := ui.Current()
	bar, target := c.TitleBar(), ui.NewMemo(preferred)
	extra := ui.NewMemo(func() float32 {
		window, size, buttons := c.Size().Get(), target.Get(), bar.Get()
		if (window.Width-size.Width)/2 >= max(buttons.Left, buttons.Right) {
			return 0
		}
		bottom := buttons.Bottom
		if bottom == 0 {
			bottom = buttons.Height
		}
		margin := (window.Height - size.Height) / 2
		return max(0, bottom+min(8, margin)-margin)
	})
	// DialogBase 在遮罩内居中：顶部留多少就从面板扣多少，底部操作和剪辑轨道不会被挤出窗口。
	backdrop.Style(s.PaddingTop(extra.Get))
	size := ui.NewMemo(func() ui.Size {
		sz := target.Get()
		sz.Height -= extra.Get()
		return sz
	})
	panel.Style(s.Width(func() float32 { return size.Get().Width }), s.Height(func() float32 { return size.Get().Height }))
	return size
}

func toolbarGroup(glassy bool, children func()) {
	if !glassy {
		children()
		return
	}
	ui.Row().Style(s.Height(36), s.PaddingX(3), s.Radius(18), s.Align(s.Center)).Material(glass.Glass{Interactive: true}).Children(children)
}

// 顶栏在滚动区之上独占一行，窗口按钮保留自己的可点击区域。
func (a *app) pageTop() {
	p, c := a.pal, ui.Current()
	// macOS 窗口按钮会随全屏状态变化，顶栏高度交给样式跟踪。
	top := func() float32 {
		height, _ := a.insets()
		return height
	}
	right := func() float32 { return max(20, c.TitleBar().Get().Right+8) }
	glassy := a.glassOn(c)
	bar := ui.Row().Key("top-edge").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(top), s.Padding(0, 0, 0, 18), s.PaddingEnd(right), s.Gap(4), s.Align(s.Center))
	if !glassy {
		bar.Style(s.Background(s.Palette.Background))
	}
	bar.DragWindow().Children(func() {
		if glassy {
			// 硬边缘：内容滚到顶栏下面时被霜化到看不清，胶囊浮在它上面。
			// 软边缘在栏底几乎不遮，吸顶行上方和按钮被搜索框压住一半都能看见。
			ui.Box().Key("top-edge-frost").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0)).PassThrough(true).
				Material(glass.ScrollEdge{Hard: true, Background: s.Palette.Background})
		}
		// 栏底以下是实底/霜化的硬边，滚上来的胶囊会被切成半截；补一段渐隐让它淡出去。
		ui.Box().Key("top-edge-fade").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(func() float32 { return top() - 1 }), s.Height(24),
			s.Opacity(func() float32 {
				// 读滚动位置本身，正中帧才跟着变；underTop 是普通字段，不会触发重画。
				if a.pageScroll.Y() > 0.5 {
					return 1
				}
				return 0
			})).PassThrough(true).Draw(func(cp *ui.Painter, r ui.Rect) {
			cp.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: s.Palette.Background, At: 0}, {Color: s.Palette.Background.Alpha(0), At: 1},
			}}, 0)
		})
		toolbarGroup(glassy, func() {
			ui.DynamicOn(a.pageRev.Get, func(int) {
				for _, action := range []struct {
					icon     *ui.SVG
					label    string
					disabled bool
					click    func()
				}{
					{iconBack, T("Back"), len(a.history) == 0, a.back},
					{iconForward, T("Forward"), len(a.forward) == 0, a.goForward},
				} {
					b := iconButton(action.icon, 16, p.text, action.label).Disabled(action.disabled).OnClick(action.click)
					a.historyHint(b, action.icon == iconForward)
					if action.disabled {
						b.Style(s.Opacity(0.3))
					}
				}
			})
		})
		// 加载歌单、账号和推荐时不销毁输入框，避免中文输入被后台结果打断。
		ui.DynamicOn(func() route { a.pageRev.Get(); return a.route.searchFieldKey() }, func(route) {
			ui.Show(func() bool { a.pageRev.Get(); return a.can("search") }, a.searchField)
		})
		ui.Spacer()
		toolbarGroup(glassy, func() {
			a.recognitionEntry()
			stats := iconButton(iconListeningStats, 16, p.muted, T("Listening Stats")).Tooltip(T("Listening Stats")).OnClick(func() {
				a.open(route{page: pagePlayStats})
			})
			a.todayHint(stats)
			mode, icon := "light", iconSun
			if !p.dark {
				mode, icon = "dark", iconSleep
			}
			iconButton(icon, 16, p.muted, T("Switch Theme")).Tooltip(T("Switch Theme")).OnClick(func() {
				a.settings.Appearance = mode
				a.changed()
			})
			ui.DynamicOn(a.pageRev.Get, func(int) { a.accountRow() })
		})
	})
}

func (a *app) content() {
	// 切页动作可能发生在列表头构建中，等下一次构建再交换页面状态。
	a.restorePagePosition()
	// 虚拟列表会卸载首尾行，边缘状态只跟随当前页面实际可滚动的距离。
	scroll := a.pageScroll
	ui.Watch(func() [2]bool {
		y := scroll.Y()
		return [2]bool{y > 0.5, scroll.MaxY()-y > 0.5}
	}, func(edges, _ [2]bool) {
		a.underTop, a.underBottom = edges[0], edges[1]
	})
	switch a.route.page {
	case pageHome:
		ui.Dynamic(a.homePage)
	case pageDiscover:
		ui.Dynamic(func() {
			if a.home == nil || len(a.home.Sections) == 0 {
				a.centered(T("No playable recommendations right now"), nil)
				return
			}
			// 直接用原始分区，与首页共享缓存和详情下标，不把续播与个人收藏插到推荐之前。
			a.browseRows(a.home, "", nil)
		})
	case pageRecent:
		a.recentPage()
	case pageLyricBook:
		a.lyricBookPage()
	case pageLyricCenter:
		a.lyricCenterPage()
	case pagePlaylists:
		ui.Dynamic(a.allPlaylistsPage)
	case pagePlaylist:
		ui.Dynamic(a.playlistPage)
	case pageSearch:
		a.searchPage()
	case pageStations:
		a.stationsPage()
	case pageRoam:
		a.roamPage()
	case pageCollabs:
		a.collaborationPage()
	case pageSongDossier:
		a.songDossierPage()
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
		ui.Dynamic(a.likedPage)
	case pageAppFavorites:
		ui.Dynamic(a.appFavoritesPage)
	case pageSavedAlbums:
		a.savedAlbumsPage()
	case pageBrowse:
		a.browsePage()
	case pageSection:
		a.sectionPage()
	case pageDownloads:
		a.downloadPage()
	case pageSettings:
		a.settingsPageView()
	case pagePlugins:
		a.pluginsPage()
	case pagePlayStats:
		a.playStatsPage()
	case pageStatsRecap:
		a.statsRecapPage()
	case pageVideoWorks:
		a.videoWorksPage()
	case pageVideoEditor:
		a.videoEditorPage()
	case pageVideoPublish:
		a.videoPublishPage()
	}
	// 从队列的「播放自」回来：列表已经建好，滚到当前歌。
	if loc := a.locate; loc != nil && loc.r == a.route {
		a.locate = nil
		if a.trackList != nil {
			if loc.r.orderedCollection() {
				// 歌单在表头后还有一行固定工具栏，居中可避免它盖住目标行。
				a.trackList.ScrollTo(loc.row+2, s.Center)
			} else {
				a.trackList.ScrollTo(loc.row+1, s.Start)
			}
		}
	}
}

// centered shows a message, with a retry button if retry is set: what a
// page shows in place of what failed to load. Where the source wants the
// listener to sign in or set it up, it offers that.
func (a *app) centered(err string, retry func()) {
	top, bottom := a.insets()
	ui.Column().Style(s.Grow(1), s.Padding(top, 0, bottom, 0), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
		ui.Text(err).Style(s.TextColor(a.pal.muted), s.FontSize(13), s.TextAlign(s.Center), s.MaxWidth(520))
		ui.Row().Style(s.Gap(10)).Children(func() {
			a.remedy()
			if retry != nil {
				actionButton(T("Retry")).Key("retry").OnClick(func() {
					retry()
				})
			}
		})
	})
}

// remedy is a button that takes the listener where the source's error can be
// fixed, if it said one.
func (a *app) remedy() {
	lib := a.library
	switch {
	case lib.needsSignIn && lib.signedOut():
		primaryButton(T("Sign In")).Key("sign-in").OnClick(func() {
			a.promptSignIn(lib)
		})
	case lib.needsSetup:
		primaryButton(T("Open Plugins")).Key("setup").OnClick(func() {
			a.openPluginDetails(lib)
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
	hadErr := lib.homeErr != ""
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
			// 骨架在显示时，结束时要把页面重画一次。
			skeleton := lib.homeLoading && len(lib.recent) == 0 && len(lib.mine) == 0 && len(lib.saved) == 0
			lib.homeLoading = false
			// 临时失败不能抹掉可操作缓存；成功的空结果仍然可以清空旧内容。
			// 音源说的和眼前的一样：页面不动，指针下的行不丢悬停。
			changed := !reflect.DeepEqual(lib.home, home) || !reflect.DeepEqual(lib.recent, recent)
			if changed && (homeErr == nil && recentErr == nil || home != nil || len(recent) > 0) {
				lib.home, lib.recent = home, recent
			}
			lib.homeAt = at
			refreshed := route{page: pageHome, src: lib.id}
			if a.route.page == pageDiscover && a.route.src == lib.id {
				refreshed = a.route
			}
			switch {
			case homeErr != nil:
				lib.homeErr = a.problem(lib, homeErr, T("Couldn't load this page"), "Home")
				if lib.home != nil || len(lib.recent) > 0 {
					a.refreshFailed(refreshed, T("Couldn't refresh this page"), func() { a.loadHome(lib) })
				}
			case recentErr != nil:
				lib.homeErr = a.problem(lib, recentErr, T("Couldn't load this page"), "Home")
				if lib.home != nil || len(lib.recent) > 0 {
					a.refreshFailed(refreshed, T("Couldn't refresh this page"), func() { a.loadHome(lib) })
				}
			default:
				if lib.can("home") || lib.can("recent") {
					a.sourceResult(lib, "Home", nil)
				}
			}
			if changed || lib.homeErr != "" || skeleton || hadErr {
				bump(a.pageRev)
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
	if thenPlay && lib.neteaseLikedPlaylist(id) && lib.likedComplete() {
		a.playQueueFromRoute(route{page: pageLiked, src: lib.id}, T("Liked Songs"), lib.likedList, firstPlayable(lib.likedList))
		return
	}
	if a.openIndexedPlaylist(lib, id, thenPlay) {
		return
	}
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
			defer bump(a.pageRev)
			delete(lib.loadingPl, id)
			if err == nil && pl.ID != "" && pl.ID != id {
				err = errNoAnswer
			}
			if err != nil {
				lib.plErr[id] = a.problem(lib, err, T("Couldn't load this playlist"), "Playlist")
				return
			}
			a.sourceResult(lib, "Playlist", err)
			pl.ID = id
			lib.playlists[id], lib.plAt[id] = pl, at
			a.indexPlaylistDetail(lib, pl)
			if idx := lib.locations; idx != nil && idx.opened[id] && !idx.busy && (len(pl.Tracks) < pl.TrackCount || len(idx.pending) > 0) {
				a.checkPlaylistIndex(lib, false)
			}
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
	if was == nil || lib.freshPl[id] {
		return
	}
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
			if err != nil {
				// 旧内容留着，提示里给重试入口。
				a.refreshFailed(route{page: pagePlaylist, src: lib.id, id: id}, T("Couldn't refresh this playlist"), func() { a.freshenPlaylist(lib, id) })
				return
			}
			// Changed in the app meanwhile, its songs or name, or forgotten:
			// what's there is newer than what was asked for.
			if lib.playlists[id] != was || !sameList(was.Tracks, before.Tracks) ||
				was.Name != before.Name || was.Saved != before.Saved {
				return
			}
			lib.plAt[id] = at
			// 音源说的和眼前的一样：页面不动，指针下的行不丢悬停。
			if reflect.DeepEqual(was, pl) {
				return
			}
			lib.playlists[id] = pl
			a.indexPlaylistDetail(lib, pl)
			bump(a.pageRev)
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
	if a.route.page == pageHome && !lib.homeAlbumsAt.IsZero() {
		a.loadHomeAlbums(lib)
	}
	if tr := a.pl.Current(); tr != nil {
		a.wantLike(tr)
	}
	if r := a.route; r.src == lib.id && (r.page == pagePlaylist || r.page == pageLiked || r.page == pageAlbum || r.page == pageSavedAlbums) {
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
	// 发现只展示当前音源给出的推荐。音源自己已有同名入口（如首页叫「发现音乐」）时不再加一个。
	if a.home != nil && len(a.home.Sections) > 0 && a.id != local.ID && !isBooks(a.library) {
		label := T("Discover")
		for _, item := range items {
			// 音源把首页叫「发现音乐」时，再造一个「发现」就是同一处内容的两个入口。
			if strings.Contains(item.label, label) {
				return items
			}
		}
		items = append(items, sidebarItem{iconSparkles, label, route{page: pageDiscover}})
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

// 只有选择音源才切换整个浏览区。选项只读本地信息，打开列表不会启动其他插件。
func (a *app) sourceSwitcher() {
	p := a.pal
	label := func(lib *library) {
		a.sourceIcon(lib, p.muted)
		ui.Text(lib.name()).Style(s.FontSize(13.5), s.FontWeight(550), s.TextColor(p.text), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
		if lib.accountFailed || lib.needsSignIn || lib.needsSetup {
			ui.Box().Style(s.Width(5), s.Height(5), s.Radius(3), s.Background(s.Hex("#d99a54")))
		}
	}
	chosen := ui.NewSignal(a.id)
	sel := ui.SelectBase(chosen)
	// 只有一个音源时也保持可点：点开只看到带勾的那一行，不做成一眼像坏了的禁用态。
	b := pressGlass(sel.Trigger, 7).Key("source").Label(T("Switch Music Source")).
		Style(s.Height(sidebarSize(34, 30)), s.NoShrink(true), s.PaddingX(sidebarSize(10, 7)), s.Gap(sidebarSize(10, 7)), s.Radius(7), s.Align(s.Center))
	a.accountHint(b, a.library, T("Switch Music Source"))
	if len(a.libs) > 1 {
		b.Style(s.BorderWidth(1), s.BorderColor(p.hairline), s.Hover(s.Background(p.hover)), s.Pressed(s.Scale(0.987)), roundBtnTransition)
	}
	b.Children(func() {
		label(a.library)
		if len(a.libs) > 1 {
			ui.Icon(iconUpDown).Style(s.Width(13), s.Height(13), s.TextColor(p.muted))
		}
	})
	pop := popoverColors(p.dark)
	sel.Popup(func(panel ui.Element) {
		// 选择器会停在长列表上方，避免菜单后的歌名和封面干扰选项。
		a.glassPanel(panel).Style(s.Padding(5), s.Gap(1), s.MinWidth(186), s.MaxWidth(260), s.MaxHeight(340), s.Overflow(s.Scroll), s.Radius(10), s.Background(pop.fill),
			s.BorderWidth(0.5), s.BorderColor(pop.edge), s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Spread: -4, Color: s.RGBA(0, 0, 0, 0.2)}))
		for _, lib := range a.libs {
			item := sel.Item(lib.id).Label(lib.name()).Style(s.Height(32), s.PaddingX(8), s.Gap(8), s.Radius(6), s.Align(s.Center),
				s.Hover(s.Background(p.press)), s.FocusVisible(s.Background(p.press)))
			if lib == a.library && a.glassOn(ui.Current()) {
				item.Style(s.Background(p.selectedTint()))
			}
			item.Children(func() {
				// 提示挂在非聚焦内容上，键盘切换音源时 Esc 仍然一次关闭菜单。
				content := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Align(s.Center), s.Gap(8))
				a.accountHint(content, lib, lib.name(), panel)
				content.Children(func() { label(lib) })
				if lib == a.library {
					ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(p.accent))
				}
			})
		}
	})
	b.OnChange(func() { a.switchSource(chosen.Peek()) })
}

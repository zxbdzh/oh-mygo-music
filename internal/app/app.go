package app

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/betterlyrics"
	"mygo-music/internal/i18n"
	"mygo-music/internal/listening"
	"mygo-music/internal/local"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/mv"
	"mygo-music/internal/player"
	"mygo-music/internal/plugin"
	"mygo-music/internal/recognition"
)

// bump 让依赖某个修订号的视图重新运行：信号写入后，读过它的绑定会跟着更新。
func bump(s *ui.Signal[int]) {
	if s != nil {
		s.Set(s.Peek() + 1)
	}
}

// watchPlaybackClock 在播放时每秒推进一次 a.ps.pos，视图按秒更新即可。
func (a *app) watchPlaybackClock() {
	c := ui.Current()
	ui.Watch(func() bool {
		return a.ps.playing.Get() && a.ps.ready.Get()
	}, func(live, _ bool) {
		if !live {
			return
		}
		var cancel func()
		var schedule func()
		schedule = func() {
			pos := a.pl.Position()
			a.ps.pos.Set(pos)
			if !a.pl.Playing() || !a.pl.Ready() {
				return
			}
			d := time.Second - pos%time.Second + 10*time.Millisecond
			cancel = c.After(d, schedule)
		}
		pos := a.pl.Position()
		cancel = c.After(time.Second-pos%time.Second+10*time.Millisecond, schedule)
		ui.OnCleanup(func() {
			if cancel != nil {
				cancel()
			}
		})
	})
}

// watchMarkStall 记下「点歌后已等满 200ms」，行首到那时才转圈，秒开的歌不会闪一下；
// 换歌或开播后重新计时。
func (a *app) watchMarkStall() {
	waited := ensureSignal(&a.markWaited)
	type stall struct {
		track   *music.Track
		loading bool
	}
	ui.Watch(func() stall {
		return stall{a.ps.track.Get(), a.ps.loading.Get()}
	}, func(now, _ stall) {
		waited.Set(false)
		if !now.loading {
			return
		}
		ui.OnCleanup(ui.Current().After(200*time.Millisecond, func() { waited.Set(true) }))
	})
}

// watchTimedIndex 跟着歌词行和播放位置走，返回当前该点亮那一行的信号。
func (a *app) watchTimedIndex(linesFn func() []lyrics.Line, adjust func(lines []lyrics.Line, pos time.Duration, i int) int) *ui.Signal[int] {
	c := ui.Current()
	pl := a.pl
	eval := func(lines []lyrics.Line, pos time.Duration) (int, int) {
		raw := lyrics.Index(lines, pos)
		shown := raw
		if adjust != nil {
			shown = adjust(lines, pos, raw)
		}
		return raw, shown
	}
	_, initShown := eval(ui.Untrack(linesFn), pl.Position())
	cur := ui.NewSignal(initShown).OwnedWrite()
	tick := ui.NewSignal(0).OwnedWrite()

	type snap struct {
		n       int
		playing bool
		seek    int
		tick    int
	}
	ui.Watch(func() snap {
		lines := linesFn()
		return snap{
			n:       len(lines),
			playing: a.ps.playing.Get(),
			seek:    a.ps.seekRev.Get(),
			tick:    tick.Get(),
		}
	}, func(st, _ snap) {
		lines := ui.Untrack(linesFn)
		pos := pl.Position()
		raw, shown := eval(lines, pos)
		cur.Set(shown)
		if st.playing && raw+1 < len(lines) {
			wait := max(time.Millisecond, lines[raw+1].At-pos+20*time.Millisecond)
			cancel := c.After(wait, func() {
				tick.Set(tick.Peek() + 1)
			})
			ui.OnCleanup(cancel)
		}
	})
	return cur
}

// playerState 把 player.Player 镜像成信号，视图读一次也能跟着播放变化，
// 不用每帧轮询。syncPlayer 是唯一写入方。
type playerState struct {
	track     *ui.Signal[*music.Track]
	playing   *ui.Signal[bool]
	loading   *ui.Signal[bool]
	ready     *ui.Signal[bool]
	err       *ui.Signal[string]
	shuffle   *ui.Signal[bool]
	repeat    *ui.Signal[player.RepeatMode]
	radio     *ui.Signal[string]
	stream    *ui.Signal[*music.Stream]
	lyricsRev *ui.Signal[int]
	queueRev  *ui.Signal[int]
	seekRev   *ui.Signal[int]
	pos       *ui.Signal[time.Duration]
	dur       *ui.Signal[time.Duration]
	lineLoop  *ui.Signal[player.LineLoop]
	rev       *ui.Signal[int]

	lastLyricsLen    int
	lastLyricsLoaded bool
	lastLyricsFailed bool
	noLyricsLayout   bool
	lastLyricsPtr    *lyrics.Line
	lastQueueLen     int
	lastOrderLen     int
	lastAt           int
	lastQueuePtr     *music.Track
	lastOrderPtr     *int
	lastShuffle      bool
	lastQueueIDs     []uint64 // 按播放顺序的上一次队列条目编号，用来认出增删
	lastSeekRev      int
}

func newPlayerState() playerState {
	return playerState{
		track: ui.NewSignalFunc[*music.Track](nil, func(a, b *music.Track) bool {
			return (a == nil && b == nil) || sameTrack(a, b)
		}),
		playing:   ui.NewSignal(false),
		loading:   ui.NewSignal(false),
		ready:     ui.NewSignal(false),
		err:       ui.NewSignal(""),
		shuffle:   ui.NewSignal(false),
		repeat:    ui.NewSignal(player.RepeatOff),
		radio:     ui.NewSignal(""),
		stream:    ui.NewSignal[*music.Stream](nil),
		lyricsRev: ui.NewSignal(0),
		queueRev:  ui.NewSignal(0),
		seekRev:   ui.NewSignal(0),
		pos:       ui.NewSignal(time.Duration(0)),
		dur:       ui.NewSignal(time.Duration(0)),
		lineLoop:  ui.NewSignal(player.LineLoop{}),
		rev:       ui.NewSignal(0),
		lastAt:    -1,
	}
}

func (a *app) initViewState() {
	a.ps = newPlayerState()
	a.pageScroll = ui.NewScrollState()
	a.lyricScroll = ui.NewScrollState()
	a.lyricReading, a.lyricReadActivity = ui.NewSignal(false), ui.NewSignal(0)
	a.pageRev = ui.NewSignal(0)
	a.likesRev = ui.NewSignal(0)
	a.shareRev, a.candidatesRev, a.tasksRev = ui.NewSignal(0), ui.NewSignal(0), ui.NewSignal(0)
	a.comments.rev = ui.NewSignal(0)
	a.captions.rev = ui.NewSignal(0)
	a.aiRev = ui.NewSignal(0)
	a.assistant.rev = ui.NewSignal(0)
	a.loopStart = ui.NewSignal[*lyrics.Line](nil)
	a.djOpen = ui.NewSignal(false)
	a.resourceCommentsOpen = ui.NewSignal(false)
	a.signIn.open = ui.NewSignal(false)
	a.nowPlaying = ui.NewSignal(false)
	a.npDrawer = ui.NewSignal(0)
	a.widthRev = ui.NewSignal(0)
	a.stagePanelOpen, a.stageTrialRev = ui.NewSignal(false), ui.NewSignal(0)
	a.settingsRev, a.previewRev = ui.NewSignal(0), ui.NewSignal(0)
	a.mvRev, a.webStageRev = ui.NewSignal(0), ui.NewSignal(0)
	a.settingEditsRev = ui.NewSignal(0)
	a.updaterRev = ui.NewSignal(0)
	a.toastRev = ui.NewSignal(0)
	a.sleep.rev = ui.NewSignal(0)
	a.agents.rev = ui.NewSignal(0)
	a.agentSetups.rev = ui.NewSignal(0)
	a.queueOpen = ui.NewSignal(false)
	a.queueFXRev = ui.NewSignal(0)
	a.volumeOpen = ui.NewSignal(false)
	a.exportRev = ui.NewSignal(0)
	a.accountOpen = ui.NewSignal(false)
	a.speedOpen = ui.NewSignal(false)
	a.voiceOpen = ui.NewSignal(false)
	a.npPane = ui.NewSignal(a.lyricsPaneChosen())
	a.npT, a.npShift = ui.NewSignal(float32(0)), ui.NewSignal(float32(0))
	a.npHeld, a.npStill = ui.NewSignal(false), ui.NewSignal(false)
	a.barCoverSwap, a.barHintRev = ui.NewSignal(0), ui.NewSignal(0)
}

// syncPlayer 把播放器的当前状态写进信号，只在真的变了时推进修订号。
func (a *app) syncPlayer() {
	pl := a.pl
	if pl == nil || a.ps.track == nil {
		return
	}
	ps := &a.ps
	prevTrack := ps.track.Peek()
	prevPos := ps.pos.Peek()
	tr := pl.Current()
	if d := a.autoSwitch; d != nil && !a.playbackSwitchCurrent(d) {
		d.deadline.Stop()
		a.autoSwitch = nil
		bump(a.candidatesRev)
	}
	// 切歌时即使还没有歌词，也要结束上一首的手动阅读。
	if !sameTrack(prevTrack, tr) {
		if prevTrack != nil {
			a.trackLib(prevTrack).pendingHeart = nil
		}
		a.lyricReading.Set(false)
		a.swapBarCover(prevTrack, tr)
		if c := a.assistant.active; c != nil {
			a.stopAssistant(c)
		}
	}
	if p := a.videoPreview; p != nil && p.active() && !p.samePlayback(pl) {
		// 用户在底栏切歌、定位或重新开播后，迟到的试听也不能接管播放器。
		p.pause(a, false)
	}
	ps.track.Set(tr)
	ps.playing.Set(pl.Playing())
	ps.loading.Set(pl.Loading())
	ps.ready.Set(pl.Ready())
	ps.err.Set(pl.Err())
	ps.shuffle.Set(pl.Shuffle())
	ps.repeat.Set(pl.Repeat())
	ps.radio.Set(pl.Radio())
	ps.stream.Set(pl.Stream())
	pos := pl.Position()
	ps.pos.Set(pos)
	ps.dur.Set(pl.Duration())
	ps.lineLoop.Set(pl.LineLoop())
	seekGen := pl.SeekRev()
	if pos != prevPos || seekGen != ps.lastSeekRev || !sameTrack(prevTrack, tr) {
		ps.lastSeekRev = seekGen
		bump(ps.seekRev)
	}

	lines, loaded := pl.Lyrics()
	var lptr *lyrics.Line
	if len(lines) > 0 {
		lptr = &lines[0]
	}
	failed := pl.LyricsFailed()
	// 切歌后先沿用原来的封面尺寸，歌词返回再决定是否腾出歌词栏，避免封面先缩再放。
	if loaded || failed || tr == nil {
		ps.noLyricsLayout = tr != nil && loaded && len(lines) == 0 && !failed
	}
	if len(lines) != ps.lastLyricsLen || loaded != ps.lastLyricsLoaded || failed != ps.lastLyricsFailed || lptr != ps.lastLyricsPtr {
		ps.lastLyricsLen, ps.lastLyricsLoaded, ps.lastLyricsFailed, ps.lastLyricsPtr = len(lines), loaded, failed, lptr
		bump(ps.lyricsRev)
		a.loopStart.Set(nil)
	}

	q := pl.Queue()
	order, at := pl.PlayOrder()
	var qptr *music.Track
	if len(q) > 0 {
		qptr = &q[0]
	}
	var optr *int
	if len(order) > 0 {
		optr = &order[0]
	}
	if len(q) != ps.lastQueueLen || len(order) != ps.lastOrderLen || at != ps.lastAt || qptr != ps.lastQueuePtr || optr != ps.lastOrderPtr || pl.Shuffle() != ps.lastShuffle {
		ids := make([]uint64, len(order))
		for k, index := range order {
			ids[k] = pl.QueueEntryID(index)
		}
		a.queueEdited(ps.lastQueueIDs, ids)
		ps.lastQueueIDs = ids
		ps.lastQueueLen, ps.lastOrderLen, ps.lastAt = len(q), len(order), at
		ps.lastQueuePtr, ps.lastOrderPtr, ps.lastShuffle = qptr, optr, pl.Shuffle()
		bump(ps.queueRev)
		a.syncDJ(ids, at)
	}
	bump(ps.rev)
}

// vibrancyForPlatform 决定窗口背景材质。Windows 上系统透明关闭时 Mica 会画成
// 实心白标题栏，和内容区割裂，索性让内容自绘；macOS 保留侧栏玻璃。
func vibrancyForPlatform() mygo.Vibrancy {
	if runtime.GOOS == "windows" {
		return mygo.VibrancyNone
	}
	return mygo.VibrancySidebar
}

// Windows 的原生主窗口不启动 WebView2。首个网页决定整个进程的限速策略，
// 预览、登录等入口先打开时，也要让后续隐藏的投稿页能持续上传。
func webViewThrottling() mygo.BackgroundThrottling {
	if runtime.GOOS == "windows" {
		return mygo.ThrottlingOff
	}
	return mygo.ThrottlingOn
}

type pageKind int

const (
	pageHome pageKind = iota
	pagePlaylist
	pageSearch
	pageStations
	pageRoam // 跨来源的聚合漫游，不属于某一个来源
	pageArtist
	pageAlbum
	pageShow
	pageShows
	pageSimilar // songs like one song, of that song's source
	pageLiked
	pageSavedAlbums
	pageBrowse
	pageSection
	pageRecent
	pagePlaylists
	pageDownloads
	pageSettings
	pagePlugins    // 音源列表、详情与添加页
	pagePlayStats  // 本机听歌统计，与来源无关
	pageStatsRecap // 年度/周期回顾，独立深色故事页
	pageVideoWorks
	pageVideoEditor
	pageVideoPublish
	pageDiscover
	pageLyricBook
	pageLyricCenter
	pageCollabs
	pageAppFavorites
)

type route struct {
	page pageKind
	// src is the ID of the source the page is of. Opened without one, a page
	// is of the active source's.
	src string
	// id is the playlist, artist, album, show or browse page shown.
	id string
	// query and kind are what a search page searched for. On a section's page
	// (pageSection), id is the browse page it's of, "" for Home, and query
	// which of its sections.
	query string
	kind  music.SearchKind
}

// app is the state both windows show. Everything in it is read and changed
// on the main thread: by the views, and by goroutines through post.
type app struct {
	win                     *mygo.Window
	notch                   *notch
	tray                    *mygo.Tray // the icon in the menu bar or notification area, while it shows
	art                     *artCache
	pl                      *player.Player
	ps                      playerState
	settingsRev, previewRev *ui.Signal[int]
	mvRev, webStageRev      *ui.Signal[int]
	settingEditsRev         *ui.Signal[int]
	updaterRev              *ui.Signal[int]
	toastRev                *ui.Signal[int]
	// releaseNotes 是随应用发布的更新日志；whatsNew 是升级后要弹的变化。
	releaseNotes     []changelogVersion
	releaseNotesOpen map[string]bool
	whatsNew         whatsNewDialog
	pal              palette
	// accentTint 是上一张已加载封面的颜色，新封面加载期间强调色沿用它。
	accentTint style.Color
	// themes 是窗口当前的主题，测试据此核对强调色。
	themes    [2]*ui.Theme
	themesRev *ui.Signal[int] // 主题对象换新时推进
	// windowAccent 是窗口主题此刻的强调色，供窗口外的地方取字面颜色。
	windowAccent style.Color
	// failure 是构建视图时捕获到的 panic；下一帧改画兜底页，而不是退出进程。
	failure *appFailure
	logPath string // 本次运行的日志文件，兜底页可以把目录交给系统打开

	// libs are the sources, the built-in one first, and what the app has of
	// each. The active one's is embedded: a.mine is what the active source
	// lists, and what comes back from a goroutine goes to the library it asked.
	libs []*library
	*library
	local   *local.Source // the built-in source, nil in tests that have none
	plugins []*plugin.Plugin
	books   listeningView
	headers *headerPlugins // the plugins on, for the headers of their pictures
	allLibs []*library     // every plugin, on or off; libs are those on

	bookMode    *musicScene
	waitingBook *savedPlayback

	wasBehind bool // the window wasn't at the front as last built

	captions  captionState    // the episode playing's captions, and the model they take
	agents    agentState      // the coding agents connected, and what they did
	installer pluginInstaller // installing and updating plugins
	// agentSetups are which coding agents have MyGo Music, for the settings.
	agentSetups agentSetups
	community   communityState // the plugins others made, for the Plugins page
	// links are the app's links opened before its window was made, macOS
	// handing over the one it was started with first.
	links                             []string
	pageRev, likesRev                 *ui.Signal[int]
	likePop                           *ui.Signal[likePop] // the like a source last confirmed
	shareRev, candidatesRev, tasksRev *ui.Signal[int]
	taskScroll                        *ui.ScrollState
	// refreshes 是各手动刷新入口的进行中状态，按入口 key 记。
	refreshes map[string]*refreshState

	revealPlaylist bool // 只在打开歌单时定位一次，刷新不能覆盖手动滚动。

	route   route
	history []route
	forward []route // the pages gone back from, the last first to go to

	browseMotion contentMotion
	pageSwipe    pagerGesture
	navMark      ui.Rect
	navFrom      ui.Rect
	navMove      *ui.Animated

	// 封面卡与详情页头图之间的共享过渡：fly 是两端，flyK 是进度，flyRev 通知状态变化。
	fly     coverFlight
	flyK    *ui.Animated
	flyRev  *ui.Signal[int]
	flyBody ui.Element // 正文区域，量卡片是否还在视野里
	flyTop  float32    // 顶栏高度：被它盖住的卡片不飞

	// 允许位移动效（没有开精简动效）：封面飞行和待播增删都用它。
	motionOK bool

	// 待播增删反馈：queueEdited 在增删发生时写一次，行的展开、短亮、合拢都跟着这些值走；
	// queueNudge 是改动不在视野里时底栏队列图标的回应。
	queueFXRev   *ui.Signal[int]
	queueOpening map[uint64]bool // 正在原位展开的新行
	queueClosing map[uint64]bool // 被移除行下面、正合拢上来的行
	queueGrowK   *ui.Animated
	queueFlashK  *ui.Animated
	queueCloseK  *ui.Animated
	queueNudge   *ui.Animated

	queueTold bool // queueEdited 刚刚回应过（原地表现或图标轻跳），queueNotice 据此不弹提示

	accountOpen *ui.Signal[bool] // the dropdown of the account row shows
	signIn      signInDialog     // signing in to a source
	// signInPages are the windows of plugins' sign-in pages showing, by
	// plugin. Main thread only.
	signInPages map[string]*mygo.Window
	// 在主线程记录登录弹窗的父窗口，供插件线程读取。
	signInOver     *atomic.Pointer[mygo.Window]
	naming         nameDialog // the name of a playlist asked for
	aiRev          *ui.Signal[int]
	aiSuggestion   aiSuggestionState // the AI's pick for a song, asked
	aiToast        *ui.Toast         // the AI's pick after a like, shown once
	aiAsked        map[string]bool   // songs already asked about after a like
	aiBar          aiBarState        // the suggestion after a like, kept until answered
	collections    collectionQueue
	aiRefine       aiRefineState    // talking the suggestion into another playlist
	aiPrefs        *preferenceStore // what the AI learned from adopted suggestions
	aiProfiles     collectionEditor
	deleting       deleteDialog                 // whether to delete a playlist, asked
	toast          string                       // a message to show once
	stale          *staleRefresh                // a refresh that failed while its page kept what it had
	staleRev       *ui.Signal[int]              // bumps when a refresh fails
	settingText    map[string]*string           // the settings of sources, as being typed
	settingEdits   map[string]*settingEdit      // pending typed-setting saves, main thread only
	settingSaves   map[*library]<-chan struct{} // source save order, main thread only
	settingPending map[string]*settingWrite     // last queued value per source/key

	trackList        trackList
	rowKeys          trackRowKeys
	pageFocus        trackRowFocus
	artistTab        int
	restoreArtistTab bool
	// 播放页完全展开时浏览区会卸载，回来时恢复原位置。
	pageScroll *ui.ScrollState
	scrolled   pageIdentity // the page trackList and pageScroll are of
	positions  []pagePosition

	searchBox ui.Element
	// localSearch 是歌单页或喜欢页顶部的搜索栏，只过滤本页歌曲。
	localSearch localSearchState

	pluginFilter          int
	pluginQuery           *ui.Signal[string]
	settingsPage          string // the settings' page that shows
	settingsQuery         string // what's searched for in the settings
	layoutTab             int
	backup                backupState
	device                deviceSync
	mobileLists           mmState
	settingsSearchFocus   bool
	settingsSearchBox     ui.Element
	playbackSettingsError string
	betterLyricsServer    *betterlyrics.Server
	betterLyricsOverrides *betterlyrics.OverrideStore
	betterLyricsTimer     *time.Timer
	betterLyricsTrackKey  string
	betterLyricsTrackID   uint64
	betterLyricsStatus    string

	startupFailed           bool
	startupBackgroundFailed bool
	startupTray             bool

	suggestions suggestState // what the search field's query may be after
	suggestRev  *ui.Signal[int]
	// cross 是“全部来源”这次搜索的分组结果；epoch 用来丢弃上一轮的迟到响应。
	cross      *crossSearch
	discovery  *songDiscovery
	organizer  playlistOrganizer
	crossEpoch uint64

	// recognition 是听歌识曲面板与它背后的一轮；识别与采集可注入假实现测试。
	recognition        recognitionState
	recognitionClient  recognitionClient
	recognitionCapture func(recSource) (audioCapture, error)

	npWindowTheme  mygo.ThemeSource // 播放页上一次设置的窗口按钮配色。
	stagePanelOpen *ui.Signal[bool]
	stageTrial     *stageTrialState
	stageTrialRev  *ui.Signal[int]
	stagePreview   stagePreviewMotion
	stageControls  stageControlState
	// 律动效果面板里收起的组；关掉再打开仍保留，不写进设置。
	stageCollapsed map[string]bool

	nowPlaying                     *ui.Signal[bool]
	controlsVisible, controlsPopup *ui.Signal[bool]
	npT                            *ui.Signal[float32] // how far open Now Playing last showed, 0 to 1
	npShift                        *ui.Signal[float32] // how far down it last showed, pulled
	npPull                         float32             // how far the pointer has pulled it down
	npHeld                         *ui.Signal[bool]    // whether the pointer presses on it, to pull it
	npStill                        *ui.Signal[bool]    // whether it comes and goes in place, sliding or fading, rather than out of the bar's cover
	npPane                         *ui.Signal[int]     // paneLyrics, paneQueue, paneStage, paneMV, paneComments or paneShow
	npHistory                      []int               // 只记录本次打开播放页的模式，封面墙独立还原右栏。
	npDrawer                       *ui.Signal[int]
	npWallReturn                   int
	npWallFromPlaying              bool
	npWallReturnDrawer             int
	npMotion                       contentMotion
	lyricScroll                    *ui.ScrollState
	lyricReading                   *ui.Signal[bool]
	lyricReadActivity              *ui.Signal[int]

	lyricAt         int
	lyricDrawerSeen int // 上次跟随当前句时右栏停在哪个面板，用来只在切换的过渡里逐帧对齐。
	lyricTrack      string
	lyricDisplay    lyricDisplayCache
	stageDisplay    stageLyricCache
	stageLayouts    stageLayoutCache
	fumePage        fumePage
	stagePalette    stagePaletteState
	stageWeb        stageWebHost
	stageVideo      *stageVideoJob // 后台律动视频导出，一次一个
	stageVideoQueue []stageVideoPending
	exportRev       *ui.Signal[int]
	stageVideoDraft stageVideoDraft
	videoPreview    *videoPreview
	videoWorks      []*videoWork
	videoWorkPath   string
	nextVideoWork   uint64
	sharing         *shareDraft
	parkedShares    []*shareDraft
	quickShare      *shareDraft
	book            lyricBook
	loopStart       *ui.Signal[*lyrics.Line]
	queueOpen       *ui.Signal[bool]
	queueButton     ui.Element
	queueDrawer     queueViewState
	queuePaneView   queueViewState
	comments        commentState
	tabCount        rollState // the count on the comments' tab, as it rolls

	resourceCommentsOpen *ui.Signal[bool]
	resourceComments     *resourceCommentsDialog // 资源评论独立保存，保留歌曲草稿、分页与滚动位置。

	// mv 是在线 MV 背景：绑定、解析结果与正在播放的静音视频。
	mv                mvState
	mvStore           *mv.Store
	mvCredential      string
	mvFromPlugin      bool // 复用了 B 站插件的登录，退出时不能删除插件数据
	mvPluginAvailable bool // 检测到 B 站插件已登录，等用户确认是否复用
	mvDialog          mvDialogState
	lyricMatch        *lyricMatchState
	lyricMatchOpen    *ui.Signal[bool]
	lyricLayersOpen   *ui.Signal[bool]
	mvLogin           mvLoginState
	mvAccount         string
	mvID              int64
	// mvAutoTried 记住哪些歌已经自动匹配过，失败也不每帧重搜。
	mvAutoTried map[string]bool
	// mvAutoNone 记住哪些歌自动匹配试过但没搜到，MV 页据此说明原因。
	mvAutoNone map[string]bool

	backgroundTasks     []*backgroundTask
	nextBackgroundTask  uint64
	backgroundTasksOpen bool
	// 用户手动收起后，新的下载/分享任务不再自动撑开面板，只更新胶囊上的数量。
	backgroundTasksPinned bool
	downloads             downloadCenter
	downloadPrompt        downloadPromptState
	// statsPage 缓存统计页的记录；进页面读一次，周期切换只重算。
	statsPage        playStatsPageState
	recentTracks     []music.Track // 本机已实际听过的记录，按来源和歌曲编号去重
	recentAt         map[trackKey]time.Time
	recentGeneration uint64
	listenTotals     map[trackKey]listenTotal
	listenWrites     uint64
	statsRecap       statsRecapState
	// clearStatsConfirm 是设置页里“清空听歌统计”的二次确认状态。
	clearStatsConfirm bool
	trackSelect       trackSelectState
	playlistBatchBusy bool
	playlistRetry     *ui.Toast
	playlistPick      playlistPickState
	playlistWriting   chan struct{}
	// capabilitiesOpen 记录设置页中展开的来源，避免停用来源点击后状态随重绘丢失。
	capabilitiesOpen       map[string]bool
	sourceDiagnosis        *library
	diagnosisOpen          *ui.Signal[bool]
	sourcePlaybackID       uint64
	playbackDetailsOpen    bool
	playbackDetailsAnchor  string
	playbackDetailsTrackID string
	playbackDetailsSource  string
	playbackDetailsFailure string
	playbackSwitch         *playbackSwitchDialog
	autoSwitch             *playbackSwitchDialog
	alternatives           *alternativeState

	radioStarting string // the radio asked for its first songs, or ""
	stationAt     int    // which of a few stations their switch has chosen
	roam          roamState

	volume              float64
	volumeValue         *ui.Signal[float64]
	volumeOpen          *ui.Signal[bool] // the volume popover of the player bar shows
	mutedFrom           float64
	sleep               sleepTimerState
	speedOpen           *ui.Signal[bool]
	speedAnchor         string
	voiceOpen           *ui.Signal[bool]
	voiceAnchor         string
	now                 func() time.Time
	globalShortcuts     *shortcutManager
	shortcutEdit        shortcutEditor
	shortcutLikePending *shortcutLikeRequest

	rowBars    barState
	markWaited *ui.Signal[bool] // 行首的等待转圈是否已等满 200ms
	// underTop and underBottom say whether the page has content under its
	// bars, which show their scroll edges then.
	underTop, underBottom bool
	previewFlow           hintFlow
	hintAnchor            ui.Rect // 正在显示的提示挂在哪块命中区上
	intent                hintIntent
	barScrub              scrubState
	npScrub               scrubState
	backdropCache         backdropCache        // 正在播放页独立背景缓存
	readingBackdrop       readingBackdropCache // 普通播放页的模糊封面背景，与舞台和浏览页的背景互不踩踏
	browseBackdrop        browseBackdropCache  // 浏览页轻封面氛围独立缓存，与播放页互不踩踏
	browseInput           browseInputState     // 浏览页输入行正在填的文本，按页面与分区区分
	npArt                 *artwork             // the cover whose colors Now Playing shows
	npCoverState          coverState           // the cover of Now Playing, as it is tilted and flicked
	wallState             wallState            // the wall of the queue's covers, as it is dragged
	wallBrowse            *wallBrowse          // 墙正在浏览的列表；nil 时是播放队列
	stageVideoDownload    *stageVideoPending   // 等待用户确认下载编码器的导出
	commandPalette        commandPaletteState  // ⌘K 的命令面板
	shortcutsHelp         shortcutsHelpState   // ? 打开的快捷键说明
	playSource            *playSource          // 队列从哪一页开始播，用来「播放自」和回到来源
	locate                *locateRequest       // 来源页打开后要滚到的歌，消费一次
	barCover              ui.Element           // 播放栏当前的封面，布局完成后读取转场终点
	barCoverPrev          string               // 底栏小封面换歌时留在原位淡出的旧封面
	barCoverDir           int                  // 换歌的滑动方向：上一首 -1、下一首 1，点歌和续播 0
	barCoverSwap          *ui.Signal[int]      // 每次换歌翻转一次，驱动淡换进度
	barCoverK             *ui.Animated         // 淡换进度的补间值，随主视图重建
	barSkip               int                  // 刚按下的上一首或下一首方向，换歌时取走
	barHint               *barHint             // 主播放键上方的那条播放提示
	barHintRev            *ui.Signal[int]      // 播放提示变了就加一，驱动它重画
	winCtx                *ui.Context          // 主窗口视图的上下文：菜单栏、托盘和后台回调不在窗口的处理里，提示的计时靠它

	// 复制、保存按钮的对勾：markDone 记下每个按钮最近一次成功的时刻，doneFace 据此显示对勾。
	doneRev  *ui.Signal[int]
	doneAt   map[string]time.Time
	quiet    quietState // the quiet parts of the song playing, for its top comments
	sig      playerSig
	quitting bool

	// widthRev 跟着拖动把手的每一次移动推进，按宽度排版的视图照它重算。
	widthRev *ui.Signal[int]
	// resizing 是拖动把手时按下的位置和起点的宽度。
	resizing widthDrag

	settings        settings
	cacheUsed       int64 // the bytes the song cache takes, -1 until measured
	updates         bool  // the update plugin is used (useUpdater)
	shareTokenDraft string
	aiKeyDraft      *ui.Signal[string]
	extendedAI      bool // 助理、DJ、找歌和整理暂不开放，已有模型配置不能重新开启入口。
	assistant       musicAssistant
	dj              *personalDJ
	djOpen          *ui.Signal[bool]
	aiStatus        string
	aiTesting       bool
	aiModelsOpen    bool
	// aiPrefDraft is the text of a preference being added by hand in the
	// settings, and aiPrefOpen whether its input row shows.
	aiPrefDraft         *ui.Signal[string]
	aiPrefOpen          bool
	aiWebKeyDraft       *ui.Signal[string]
	aiWebStatus         string
	shareTokenTemp      string
	shareTokenTempKey   string
	shareSettingsStatus string
	shareTokenSaving    bool
	shareList           []shareListItem
	shareListLoading    bool
	shareListError      string
	uploadAccounts      map[string]*uploadAccount
	uploadAsk           *uploadAsk
	uploadQueue         []*videoUpload
	uploadHistoryPath   string

	restored     bool   // playback picked up where it was left
	savedSession string // the session as last kept
	sessionDue   bool   // a save of the session is due

	// postFn, if set, takes what post would run on the main thread, as in
	// tests, which have no window.
	postFn func(func())
}

// post runs fn on the main thread and redraws both windows. Without a
// window, as in tests, it drops fn.
func (a *app) post(fn func()) {
	if a.postFn != nil {
		a.postFn(fn)
		return
	}
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		fn()
		a.redraw()
	})
}

func (a *app) redraw() {
	if a.win != nil {
		a.win.Invalidate()
	}
	if a.notch != nil && a.notch.win != nil {
		a.notch.win.Invalidate()
	}
}

// shotHook, when set, drives the app to check its design.
var shotHook func(a *app)

func (a *app) showMain() {
	if a.win != nil {
		if a.win.IsMinimized() {
			a.win.Restore()
		}
		a.win.Show()
		a.win.Focus()
		// From the menu bar alone the app may be inactive.
		mygo.App.Focus()
	}
}

// initialWindowHidden keeps a login launch in the tray when the user chose
// background startup; ordinary launches still open the main window.
func initialWindowHidden(openedAtLogin, background bool) bool {
	return openedAtLogin && background
}

// userDataDir is where the app keeps what's the listener's.
func userDataDir(sub string) string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		dir = filepath.Join(os.TempDir(), "mygo-music")
	}
	return filepath.Join(dir, sub)
}

// makeSources makes the built-in source and those of the plugins dropped in,
// none of them started yet, and makes active the one last used, if it's there.
func (a *app) makeSources() {
	a.local = local.New(userDataDir("local"))
	builtIn := newLibrary(a.local)
	a.allLibs = []*library{builtIn}
	plugin.SetOpenURL(mygo.Shell.OpenExternal)
	plugin.SetWebSignIn(a.webSignIn)
	a.plugins = plugin.Discover(pluginsDir(), userDataDir("plugin-data"))
	a.headers = &headerPlugins{}
	music.ImageHeaders = a.headers.image
	player.SystemArtwork = systemArtwork
	for _, p := range a.plugins {
		lib := newLibrary(p)
		if !slices.ContainsFunc(a.allLibs, func(l *library) bool { return l.id == lib.id }) {
			a.allLibs = append(a.allLibs, lib)
		}
	}
	a.enabledChanged()
	a.library = a.libs[0]
	if lib := a.libOf(a.settings.Source); lib != nil {
		a.library = lib
	}
	a.route = route{page: pageHome, src: a.library.id}
	a.local.OnChange(func() {
		a.post(func() { a.libraryChanged(builtIn) })
	})
}

// enabledChanged lists the plugins that are on. There's always one: with all of
// them off in the settings, as by hand, it's the built-in one.
func (a *app) enabledChanged() {
	previous := a.libs
	previousBooks := a.libOf(listening.Source)
	// 来源增减后旧分组已不完整，下次显示时重新并发搜索。
	a.cross = nil
	a.libs = nil
	for _, lib := range a.allLibs {
		if slices.Contains(a.settings.DisabledPlugins, lib.id) {
			continue
		}
		// 只提供 MV 能力的插件不是音乐源，不进侧边栏；它仍在 Plugins 页可卸载。
		if p := pluginOf(lib); p != nil && len(probeCaps(p)) == 0 {
			continue
		}
		a.libs = append(a.libs, lib)
	}
	if len(a.settings.SourceOrder) > 0 {
		rank := map[string]int{}
		for i, id := range a.settings.SourceOrder {
			rank[id] = i - len(a.settings.SourceOrder)
		}
		slices.SortStableFunc(a.libs, func(x, y *library) int { return rank[x.id] - rank[y.id] })
	}
	if len(a.libs) == 0 && len(a.allLibs) > 0 {
		a.libs = a.allLibs[:1]
	}
	for _, lib := range previous {
		if a.libOf(lib.id) != lib {
			if a.pl != nil {
				a.pl.InvalidateSource(lib.id)
			}
			a.invalidateDownloads(lib.id)
			a.discardPagePositions(lib)
			lib.forgetPages()
			lib.started = false
		}
	}
	// 同名插件热更新后，原来的虚拟机已经关闭，不能再向它提交进度。
	if books := a.libOf(listening.Source); a.pl != nil && books != previousBooks {
		a.leaveBookProfile()
		a.books.reset()
		a.listeningAccount(books, true)
	}
	if a.headers != nil {
		var on []*plugin.Plugin
		for _, lib := range a.libs {
			if p := pluginOf(lib); p != nil {
				on = append(on, p)
			}
		}
		a.headers.set(on)
	}
	// 停用的插件不能再当 MV 源，和它的歌曲一起消失。
	mvPluginSources = a.mvSources()
	// 插件增删或升级后，侧栏和设置页需要改用新的来源实例。
	bump(a.pageRev)
}

// setPluginEnabled turns a plugin on or off. Off, it stops, its pages go, and if
// it's the one showing, the first one on takes over; its songs still queued say
// they're gone. The last one on can't go.
func (a *app) setPluginEnabled(lib *library, on bool) {
	disabled := slices.DeleteFunc(slices.Clone(a.settings.DisabledPlugins), func(id string) bool { return id == lib.id })
	if !on {
		if len(a.libs) == 1 && a.libs[0] == lib {
			return
		}
		disabled = append(disabled, lib.id)
	}
	a.settings.DisabledPlugins = disabled
	a.enabledChanged()
	if !on {
		if a.library == lib {
			a.leaveSource()
		}
		if closer, ok := lib.src.(interface{ Close() }); ok {
			go closer.Close()
		}
	}
	a.changed()
}

// pluginsDir is where plugins are dropped in.
func pluginsDir() string { return userDataDir("plugins") }

// sourceByID finds the source a track says it's of, for the player.
func (a *app) sourceByID(id string) music.Source {
	if lib := a.libOf(id); lib != nil {
		return lib.src
	}
	return nil
}

// closeSources stops the plugins, which end with the app.
func (a *app) closeSources() {
	for _, p := range a.plugins {
		p.Close()
	}
}

// Run runs the app until it quits.
func Run() error {
	// 日志先于一切：后面任何一步崩了，现场都还在日志里。
	logPath, closeLogs := setupLogs()
	defer closeLogs()
	preserveLegacyAppData()
	// Opening the app again shows the running one's window: Linux and
	// Windows would start another, with a second tray icon. Asked before
	// anything else, so the second one touches no data on its way out.
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	a := &app{
		signInOver:  new(atomic.Pointer[mygo.Window]),
		settingText: map[string]*string{},
		lyricAt:     -1,
		cacheUsed:   -1,
		logPath:     logPath,
	}
	i18n.SetLanguage(i18n.Resolve(loadSettings().Language, systemLanguages()))
	a.useUpdater()
	mygo.App.WhenReady(func() {
		a.settings = loadSettings()
		a.settings.applyGlass()
		a.settings.applyAppearance()
		i18n.SetLanguage(i18n.Resolve(a.settings.Language, systemLanguages()))
		a.releaseNotes = parseReleaseNotes(releaseNotesRead())
		a.releaseNotesOpen = map[string]bool{}
		if len(a.releaseNotes) > 0 {
			a.releaseNotesOpen[a.releaseNotes[0].Version] = true
		}
		a.checkWhatsNew()
		openedAtLogin := false
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			openedAtLogin = mygo.App.WasOpenedAtLogin()
		}
		// 代理拉起的实例先待在托盘里：它的请求不需要窗口，弹到前台会打断用户。
		a.startupTray = os.Getenv(agentLaunchEnv) != "" || initialWindowHidden(openedAtLogin, a.settings.LaunchAtLoginBackground)
		a.initViewState()
		a.makeSources()
		// 登录 Cookie 只从系统凭据库读入内存；失败时按未登录继续。
		a.loadMVLogin()
		if path, err := preferencesPath(); err == nil {
			a.aiPrefs = newPreferenceStore(path)
			if a.extendedAI {
				a.assistant.load(filepath.Join(filepath.Dir(path), "ai-chats.json"))
			}
		}
		if overrides, err := betterlyrics.NewOverrideStore(userDataDir("betterlyrics-lyrics.json")); err != nil {
			log.Printf("loading BetterLyrics lyric overrides: %v", err)
		} else {
			a.betterLyricsOverrides = overrides
		}
		// Before the window: on Windows it lays out its content as it is
		// made, and the view asks the player what plays.
		a.art = newArtCache(a.post)
		a.pl = player.New(func(fn func()) {
			a.post(func() {
				fn()
				a.syncPlayer()
			})
		})
		a.pl.LyricsOverride = func(track music.Track) *music.Lyrics {
			return a.betterLyricsOverrides.Get(a.betterLyricsSongKey(track))
		}
		a.pl.MatchLyrics = a.autoMatchLyrics
		a.pl.LyricOffset = a.lyricOffset
		a.pl.Quiet = func(fn func()) { mygo.RunOnMain(fn) }
		a.pl.Source = a.sourceByID
		a.pl.Failed = a.sourceFailed
		a.pl.FindReplacement = a.findReplacement
		a.pl.Quality = func() string { return a.settings.Quality }
		a.pl.Normalize = func() bool { return a.settings.Normalize }
		a.pl.Transitions = func() player.TransitionSettings { return a.settings.playbackTransitions() }
		a.pl.Cache = newSongCache(a.settings.CacheMB)
		a.pl.SetSpeed(a.settings.PlaybackSpeed)
		a.pl.SleepEnded = func() { a.clearSleepTimer() }
		a.restoreDownloads()
		a.restoreUploads(userDataDir("pending-uploads.json"))
		a.book.load(userDataDir("saved-lyrics.json"))
		a.restoreVideoWorks(userDataDir("video-works.json"))
		a.pl.Changed = func() {
			// 同步直接操作产生的状态变化，后台回调另由 post 包装同步。
			a.syncPlayer()
			a.sourcePlaybackSucceeded()
			a.bindLyricOffsetToRecording(a.pl.Current())
			a.mv.forceSync = true
			// 录音期间用户重新播放或切歌，尊重用户动作，停止这一轮采集。
			a.recognitionPlaybackChanged()
			if draft := a.sharing; draft != nil && draft.clipEditor != nil && draft.clipEditor.t.playing && a.pl.Playing() {
				draft.clipEditor.pause(a)
			}
			a.syncSleepTimerPlayback()
			a.keepSession()
			a.syncCaptions()
			a.publishBetterLyrics()
			a.scheduleBetterLyricsSync()
			// 停下播放后，把等着的插件更新装上。
			a.retryAutoUpdates()
		}
		a.setBetterLyricsIntegration()
		a.setupPlayReport()
		a.setupPlayStats()
		a.volume = a.settings.Volume
		a.mutedFrom = a.settings.MutedFrom
		if a.volume < 0 || a.volume > 1 {
			a.volume = 0.8
		}
		a.setPlayerVolume(a.volume)
		a.registerStageProtocol()
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:         mygo.App.Name(),
			Hidden:        a.startupTray,
			Width:         1180,
			Height:        780,
			MinWidth:      880,
			MinHeight:     580,
			StateKey:      "main",
			TitleBarStyle: mygo.TitleBarHidden,
			// As tall as the edge over a page (Linux, Windows).
			TitleBarHeight: buttonsHeight,
			// Inset from the corner, within the sidebar, as macOS 26's
			// apps with a sidebar place them.
			TrafficLightPosition: &mygo.Point{X: 20, Y: 20},
			// Windows 上 VibrancySidebar 是系统 Mica：用户关闭透明效果时它会退化成
			// 一条实心白标题栏，和内容区的封面氛围色割裂。Windows 关掉，让内容自绘标题栏；
			// macOS 保留侧栏玻璃。
			Vibrancy:        vibrancyForPlatform(),
			BackgroundColor: "light-dark(#ffffff, #141416)",
			Content:         ui.View(a.safeView),
		})
		a.pl.StartSystemMedia()
		a.setMenu()
		a.initGlobalShortcuts()
		a.recognitionClient = recognition.NewClient()
		// 插件状态可能立即返回；窗口就绪前 a.post 会丢弃身份确认，导致听书会话一直等候。
		a.setupListening()
		a.boot()
		a.settings.onSaved = func() { a.post(a.deviceChanged) }
		if a.betterLyricsOverrides != nil {
			a.betterLyricsOverrides.OnSaved = a.settings.onSaved
		}
		a.startDeviceSync()
		a.loadMobileLists(userDataDir("online-playlists.json"))
		a.loadCollections(userDataDir("pending-collections.json"))
		a.startAgents()
		// The notch player is macOS's, over its menu bar: elsewhere it would
		// hang at the top of the screen as a black box.
		if runtime.GOOS == "darwin" {
			a.notch = newNotch(a)
		}
		// From the menu bar alone, the Dock icon shows while the window
		// does.
		a.syncDock()
		a.win.OnShow(func() {
			a.syncDock()
			a.checkSleepTimer()
		})
		a.win.OnHide(a.syncDock)
		// 窗口隐藏或最小化时，识曲面板所依赖的可见状态与设备都该停下。
		a.win.OnHide(func() { a.stopRecognition(); a.leaveWebStage() })
		a.win.OnMinimize(func() { a.stopRecognition(); a.leaveWebStage() })
		// Hidden, it draws nothing for a while: what the heap took for
		// the pages it showed goes back to the system, which Go would
		// keep for minutes.
		a.win.OnHide(func() { go debug.FreeOSMemory() })
		// Shown or switched to a while after, it shows what's new.
		a.win.OnFocus(func() {
			a.freshenHome()
			a.checkSleepTimer()
		})
		a.applyTray()
		// 无法创建托盘时显示主窗口，避免后台启动后失去打开入口。
		if a.startupTray && a.tray == nil {
			a.startupTray = false
			a.showMain()
		}
		for _, link := range a.links {
			a.openLink(link)
		}
		a.links = nil
		if shotHook != nil {
			shotHook(a)
		}
		// Closing the window hides it: music plays on, and the Dock icon
		// or the tray's brings it back. A Linux desktop without a tray
		// has neither, so there closing it quits.
		a.win.OnClose(func(e *mygo.CloseEvent) {
			if a.statsPage.qq != nil {
				a.leaveQQReport()
				bump(a.pageRev)
			}
			if a.quitting {
				return
			}
			e.PreventDefault()
			if runtime.GOOS == "darwin" || a.tray != nil {
				a.win.Hide()
			} else {
				mygo.App.Quit()
			}
		})
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting = true
		a.leaveQQReport()
		a.device.stop()
		a.assistant.stop()
		a.saveCollections()
		if a.playlistWriting != nil {
			<-a.playlistWriting
		}
		if a.book.writing != nil {
			<-a.book.writing
		}
		a.stopDJ()
		a.organizer.stop()
		if d := a.discovery; d != nil && d.cancel != nil {
			d.cancel()
		}
		if p := a.videoPreview; p != nil {
			p.close(a)
		}
		if stop := a.stageWeb.beats.cancel; stop != nil {
			stop()
		}
		a.leaveWebStage()
		a.stopRecognition()
		a.closeMV()
		a.cancelSleepTimer()
		a.stopBackgroundTasks()
		if a.sharing != nil {
			a.closeShareClip(a.sharing)
			a.sharing.stopCardAI()
		}
		a.endShortcutRecording()
		if a.globalShortcuts != nil {
			a.globalShortcuts.stop()
		}
		a.settings.Volume = a.volume
		a.settings.MutedFrom = a.mutedFrom
		if a.settings.Layout.Start == "last" {
			a.settings.LastPage = a.lastDesktopPage()
		}
		a.settings.save()
		a.saveSession()
	})
	// Windows leaves an icon in the notification area after its app until
	// the pointer passes over it.
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		if a.pl != nil {
			a.finishListening()
			a.pl.StopSystemMedia()
		}
		a.stopBetterLyricsIntegration()
		if a.tray != nil {
			a.tray.Destroy()
		}
		a.stopAgents()
		a.closeSources()
	})
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnActivate(func(bool) { a.showMain() })
	mygo.App.OnSecondInstance(func([]string, string) { a.showMain() })
	// The installed app's scheme is registered as it's installed; the
	// development app, which isn't, registers its own every time it starts.
	if mygo.IsDev() {
		if err := mygo.App.RegisterURLScheme(linkScheme); err != nil {
			log.Printf("registering %s links: %v", linkScheme, err)
		}
	}
	mygo.App.OnOpenURL(func(link string) {
		if a.win == nil {
			a.links = append(a.links, link)
			return
		}
		a.openLink(link)
	})
	return mygo.App.Run()
}

// preserveLegacyAppData keeps the user's library and settings in the old
// directory when the display name changes, so renaming the app does not look
// like a fresh install.
func preserveLegacyAppData() {
	if root, err := mygo.App.Path(mygo.PathAppData); err == nil {
		legacy := filepath.Join(root, "MyGo Music")
		if _, err := os.Stat(legacy); err == nil {
			mygo.App.SetPath(mygo.PathUserData, legacy)
		}
	}
	if root, err := os.UserCacheDir(); err == nil {
		legacy := filepath.Join(root, "MyGo Music")
		if _, err := os.Stat(legacy); err == nil {
			mygo.App.SetPath(mygo.PathCache, legacy)
		}
	}
}

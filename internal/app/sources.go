package app

import (
	"errors"
	"log"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// T returns text in the listener's language; see package i18n.
func T(text string) string { return i18n.T(text) }

// TC is T of a text that reads differently by what it's about.
func TC(text, context string) string { return i18n.TC(text, context) }

// Tf is T of a format, formatted.
func Tf(format string, args ...any) string { return i18n.Tf(format, args...) }

// N marks text kept in a table for T to translate when it shows.
func N(text string) string { return i18n.N(text) }

// capabilities are the names a source's Can is asked about as its library is
// made, ahead of the views that hide what it can't do. A plugin knows from
// compiling it, so the first frame shows the source as it stays; statistics
// remains optional and is only shown alongside a listen navigation page.
var capabilities = []string{
	"signIn", "signOut", "account",
	"search", "suggest", "hotSearches",
	"playlists", "playlist", "playlistTracks", "playlistOrder", "album", "artist", "liked", "recent",
	"home", "browse", "statistics",
	"isLiked", "like", "likeEpisode",
	"createPlaylist", "renamePlaylist", "deletePlaylist", "addToPlaylist", "removeFromPlaylist", "movePlaylistTrack", "savePlaylist",
	"followArtist", "saveAlbum", "savedAlbums",
	"shows", "show", "subscribeShow",
	"stations", "stationNext", "similar",
	"comments", "likeComment", "postComment",
	"lyrics", "stream",
}

func probeCaps(src music.Source) map[string]bool {
	caps := make(map[string]bool, len(capabilities))
	for _, name := range capabilities {
		if src.Can(name) {
			caps[name] = true
		}
	}
	return caps
}

// library is what the app has of a source. What a source answers goes here,
// so an answer that comes after the listener switched to another source lands
// where it belongs, and shows when they come back.
type library struct {
	lyricBatch                              lyricBatch
	localRecords, savedRecords              recordView
	connections                             collabState
	playlistFilter, albumFilter, showFilter *ui.Signal[string]
	playlistGroup                           *ui.Signal[int]

	id      string
	src     music.Source
	caps    map[string]bool // what it can do
	started bool            // what it lists was asked for

	account       *music.Account
	accountBusy   bool // it's being asked who's signed in
	accountAsked  bool // it has said who's signed in, or failed to
	accountFailed bool // 查询出错时保留原账号，不能靠其他请求覆盖的诊断记录推断登录状态。
	// needsSignIn and needsSetup say the source answered ErrSignIn or
	// ErrSetup, and asked says the listener was already taken there once.
	needsSignIn, needsSetup bool
	askedSignIn, askedSetup bool
	// setupReason is what the source said it needs setting up for, if it did.
	setupReason  string
	health       sourceHealth
	searchHealth crossSearchHealth // 仅联搜使用，不能影响取流、换源或账号状态。
	cardRev      *ui.Signal[int]   // 权限或能力展开状态只刷新当前插件卡片。

	mine, saved []music.Playlist // the listener's playlists: made, and saved
	mineAt      time.Time        // when they were last asked for
	savingPl    map[string]bool  // the playlists whose saving or its end is on its way
	mineLoaded  bool
	mineRev     uint64

	liked        map[string]bool // the tracks known to be liked, or not
	likesPending map[string]bool
	likesFailed  map[string]bool
	likeChecked  map[string]time.Time
	likeVersions map[string]uint64
	likeWrites   map[string]*likeWrite
	likeEpoch    uint64
	wantLikes    []string      // the tracks a heart showed for, to ask about
	likedList    []music.Track // the liked songs' page
	likedListRev uint64
	djSkipped    []music.Track // 本次会话短听的曲目，不另建持久记录。
	likedPaged   paged
	likedAt      time.Time // when the liked songs' first page was asked for
	likedFresh   bool      // it's being asked for anew
	likedCache   likedCache

	favoriteWrites map[string]*favoriteWrite // 指定歌单的回执独立于平台喜欢缓存。

	recent      []music.Track
	home        *music.Browse // the source's own Home
	homeErr     string
	homeLoading bool
	homeAt      time.Time           // when what the home page shows was asked for
	homePagers  map[int]*pagerState // where Home's pagers rest, by section

	playlists map[string]*music.Playlist
	plMembers map[string]map[string]bool // 已确认的添加和主动查询结果，按歌单存曲目 ID

	locations    *playlistIndex
	indexWanted  bool
	scans        [2]collectionScan
	pendingHeart *music.Track
	membersRev   *ui.Signal[int]

	loadingPl     map[string]bool
	queuingPl     map[string]bool
	plAt          map[string]time.Time // when each playlist loaded was asked for
	freshPl       map[string]bool      // the loaded playlists being asked for anew
	plErr         map[string]string
	hover         *catalogHint
	artists       map[string]*artistData
	albums        map[string]*albumData
	shows         map[string]*showData
	similar       map[string]*similarData  // 相似歌曲，按作为种子的那首歌分开保存
	dossiers      map[string]music.Track   // 歌曲档案的入口快照，按曲目 ID；来源刷新后清空
	dossierExtras map[string]*dossierExtra // 档案按需补到的同源资料，按曲目 ID；只读地补，不写回正式缓存
	browses       map[string]*browseData
	searches      map[route]*searchData
	searched      route  // the search last shown, which the sidebar goes back to
	pageEpoch     uint64 // 页面请求独立换代；停用不能丢弃正在结算的收藏写入。

	qqReports   map[string]qqCachedReport
	qqReconfirm bool

	// 切换音源和历史返回时，侧栏位置、折叠状态及搜索内容跟各自的浏览页一起恢复。
	navScroll                     *ui.ScrollState
	mineCollapsed, savedCollapsed bool
	// 歌单区的过滤词，只过滤侧栏的列表，不影响音源给的顺序。
	mineFilter, savedFilter string
	query                   string
	lastSearchAll           bool
	hot                     hotSearchState

	subscribed     []music.Show
	subscribedOnce bool // what the listener subscribes to was asked
	subscribedBusy bool
	subscribedErr  string

	stations     []music.Station
	stationsBusy bool
	stationsOnce bool
	stationsErr  string

	savedAlbums      []music.Album
	savedAlbumsPaged paged
	savedAlbumsAt    time.Time
	savedAlbumsRev   uint64

	homeAlbums   []music.Album // 首页那一排用的收藏专辑
	homeAlbumsAt time.Time
}

func newLibrary(src music.Source) *library {
	lib := &library{id: src.Info().ID, src: src, caps: probeCaps(src), navScroll: ui.NewScrollState()}
	lib.forget()
	return lib
}

// forget drops what was loaded of the source, whose answers may have changed.
func (l *library) forget() {
	l.forgetPages()
	l.liked = nil
	l.djSkipped = nil
	l.likesPending = map[string]bool{}
	l.likesFailed = map[string]bool{}
	l.likeChecked = map[string]time.Time{}
	l.likeVersions = map[string]uint64{}
	l.likeWrites = map[string]*likeWrite{}
	l.favoriteWrites = map[string]*favoriteWrite{}
	l.likeEpoch++
}

func (l *library) forgetPages() {
	l.qqReports = nil
	l.pageEpoch++
	l.searchHealth = crossSearchHealth{}
	l.connections = collabState{}
	l.localRecords, l.savedRecords = recordView{}, recordView{}
	l.hover = nil
	l.lyricBatch.stop()
	l.lyricBatch = lyricBatch{rev: l.lyricBatch.rev}
	l.wantLikes = nil
	l.savingPl = nil
	l.mineLoaded = false
	l.savedAlbumsAt = time.Time{}
	l.homeLoading = false
	l.playlists = map[string]*music.Playlist{}
	l.plMembers = map[string]map[string]bool{}
	l.locations, l.indexWanted = nil, false
	l.scans, l.pendingHeart = [2]collectionScan{}, nil
	l.membersRev = ui.NewSignal(0)
	l.loadingPl = map[string]bool{}
	l.queuingPl = map[string]bool{}
	l.plAt = map[string]time.Time{}
	l.freshPl = map[string]bool{}
	l.plErr = map[string]string{}
	l.artists = map[string]*artistData{}
	l.albums = map[string]*albumData{}
	l.shows = map[string]*showData{}
	l.similar = map[string]*similarData{}
	l.dossiers = map[string]music.Track{}
	l.dossierExtras = map[string]*dossierExtra{}
	l.browses = map[string]*browseData{}
	l.homePagers = map[int]*pagerState{}
	l.searches = map[route]*searchData{}
	l.hot = hotSearchState{}
	l.likedList, l.likedPaged, l.likedAt = nil, paged{}, time.Time{}
	l.likedFresh = false
	l.likedCache = likedCache{}
	l.savedAlbums, l.savedAlbumsPaged = nil, paged{}
	l.playlistFilter, l.albumFilter, l.showFilter, l.playlistGroup = nil, nil, nil, nil

	l.homeAlbums, l.homeAlbumsAt = nil, time.Time{}
	l.subscribed, l.subscribedOnce, l.subscribedBusy = nil, false, false
	l.stations, l.stationsOnce, l.stationsBusy = nil, false, false
}

// can reports whether the source does what's named.
func (l *library) can(what string) bool { return l != nil && l.caps[what] }

// accountUnknown reports whether the source is yet to say who's signed in.
func (l *library) accountUnknown() bool {
	return l.can("account") && !l.needsSignIn && (!l.accountAsked || l.accountFailed && l.account == nil)
}

// signedOut reports whether the source wants a listener and has none, which it
// isn't known to until it said so.
func (l *library) signedOut() bool {
	return l.can("signIn") && l.account == nil && !l.accountUnknown()
}

// name is what the listener knows the source as.
func (l *library) name() string {
	if l.id == local.ID {
		return T("Local Files")
	}
	return l.src.Info().Name
}

// libOf returns the library of the source id, or nil.
func (a *app) libOf(id string) *library {
	for _, lib := range a.libs {
		if lib.id == id {
			return lib
		}
	}
	return nil
}

func (a *app) libraryCurrent(lib *library, epoch uint64) bool {
	return lib.pageEpoch == epoch && a.libOf(lib.id) == lib
}

// trackLib returns the library of the source of tr, or the active one's for a
// track that doesn't say.
func (a *app) trackLib(tr *music.Track) *library {
	if lib := a.libOf(tr.Source); lib != nil {
		return lib
	}
	return a.library
}

// boot loads the active source's pages, and picks up playback where it was left.
// The others are asked once they're needed: a plugin runs from when it's first
// asked.
func (a *app) boot() {
	a.keepCheckingPlugins()
	a.startLibrary(a.library)
	a.loadListeningHistory()
	// 上次开着「切歌时重排」就接着用；恢复的队列会在手动切歌时重排待播。
	a.pl.SetReshuffleOnSwitch(a.settings.WallReshuffle)
	a.restoreSession()
	a.openStartupPage()
	if a.local != nil {
		a.local.Rescan()
	}
}

// startLibrary loads what the sidebar and Home show of a source, once.
func (a *app) startLibrary(lib *library) {
	if lib.started {
		return
	}
	lib.started = true
	a.loadAccount(lib)
	a.loadMine(lib)
	a.loadHome(lib)
}

// activate makes lib the active source: its sidebar and pages show.
func (a *app) activate(lib *library) {
	if lib == a.library {
		return
	}
	// 磁盘只记当前音源的搜索范围，切回旧页时恢复它在本次会话里的选择。
	a.lastSearchAll = a.settings.SearchAll
	a.settings.SearchAll = lib.lastSearchAll
	a.library = lib
	a.settings.Source = lib.id
	a.settings.save()
	a.dismissSuggestions()
	a.accountOpen.Set(false)
	if lib.started && !lib.mineAt.IsZero() && time.Since(lib.mineAt) > listsFresh {
		a.loadMine(lib)
	}
	a.startLibrary(lib)
}

// switchSource goes to a source's Home, as the sidebar's switcher does.
func (a *app) switchSource(id string) {
	if lib := a.libOf(id); lib != nil && lib != a.library {
		a.open(route{page: pageHome, src: id})
	}
}

// leaveSource makes the first source on the active one, as the one active was
// turned off or removed: on the Plugins page, where that's done, the page stays,
// now of that source; elsewhere, its Home shows.
func (a *app) leaveSource() {
	next := a.libs[0]
	if a.route.page != pagePlugins || a.nowPlaying.Get() {
		a.switchSource(next.id)
		return
	}
	a.activate(next)
	// Still the page it was, scrolled as it was.
	a.route.src = next.id
	a.scrolled = a.currentPageIdentity()
}

// errNoAnswer stands for a source that answered nothing where it had to answer
// something, which shouldn't take the app down with it.
var errNoAnswer = errors.New("the source gave no answer")

// answered says errNoAnswer of a nil answer to a question without an error.
func answered[T any](v *T, err error) (*T, error) {
	if v == nil && err == nil {
		return nil, errNoAnswer
	}
	return v, err
}

// problem makes out what went wrong with what a source was asked, for a page's
// error state or a toast: msg, with what the source said. ErrSignIn and
// ErrSetup take the listener where they can fix it, the first time only if
// nobody asked for this in particular. operation 可省略：旧调用点归为一次通用请求。
func (a *app) problem(lib *library, err error, msg string, operations ...string) string {
	operation := sourceOperation(operations)
	a.sourceResult(lib, operation, err)
	log.Printf("source %s: %s: %s", lib.id, operation, lib.health.last.detail)
	switch {
	case errors.Is(err, music.ErrSignIn):
		lib.needsSignIn = true
		if !lib.askedSignIn {
			lib.askedSignIn = true
			a.promptSignIn(lib)
		}
		return Tf("Sign in to %s to see this", lib.name())
	case errors.Is(err, music.ErrSetup):
		lib.needsSetup, lib.setupReason = true, music.Reason(err)
		if !lib.askedSetup {
			lib.askedSetup = true
			a.openPluginDetails(lib)
		}
		if lib.setupReason != "" {
			return lib.setupReason
		}
		return Tf("%s needs setting up first", lib.name())
	case errors.Is(err, music.ErrUnsupported):
		return msg
	}
	return msg + ": " + err.Error()
}

// actionFailed says that something the listener did didn't work, taking them
// where they can fix it if that's the reason.
func (a *app) actionFailed(lib *library, err error, msg string, operations ...string) {
	operation := sourceOperation(operations)
	a.sourceResult(lib, operation, err)
	log.Printf("source %s: %s: %s", lib.id, operation, lib.health.last.detail)
	switch {
	case errors.Is(err, music.ErrSignIn):
		a.promptSignIn(lib)
	case errors.Is(err, music.ErrSetup):
		lib.needsSetup, lib.setupReason = true, music.Reason(err)
		a.openPluginDetails(lib)
	default:
		a.say(msg)
	}
}

// sourceFailed hears from the player that a source wants something of the
// listener before it plays.
func (a *app) sourceFailed(source string, err error) {
	if lib := a.libOf(source); lib != nil {
		a.problem(lib, err, T("Couldn't play this song"), "Play")
	}
}

// libraryChanged shows what changed in a source that says so, as files found
// on disk: other pages load anew as they open. The page showing stays as it is,
// rather than going blank at each batch of files, but for a page the source
// makes up, or Home, which take the new one in place as it comes.
func (a *app) libraryChanged(lib *library) {
	was := *lib
	lib.forget()
	lib.home, lib.browses, lib.liked = was.home, was.browses, was.liked
	// 相似歌曲只是缓存，来源刷新后仍可沿用；正在路上的旧请求不能带着
	// loading 一起保留，否则重新加载后永远等不到当前代的回执。
	for id, d := range was.similar {
		next := *d
		next.loading = false
		lib.similar[id] = &next
	}
	if r := a.route; r.src == lib.id {
		switch r.page {
		case pagePlaylist:
			if pl := was.playlists[r.id]; pl != nil {
				lib.playlists[r.id] = pl
			}
		case pageAlbum:
			if d := was.albums[r.id]; d != nil && d.album != nil {
				lib.albums[r.id] = d
			}
		case pageArtist:
			if d := was.artists[r.id]; d != nil && d.page != nil {
				lib.artists[r.id] = d
			}
		case pageSearch:
			if d := was.searches[r]; d != nil && d.page.loaded {
				next := *d
				next.page.loading = false
				lib.searches[r] = &next
			}
		case pageLiked:
			if was.likedPaged.loaded {
				lib.likedList, lib.likedPaged = was.likedList, was.likedPaged
				lib.likedPaged.loading = false
			}
		}
	}
	for page, data := range lib.browses {
		if a.route.page != pageBrowse || a.route.id != page || a.route.src != lib.id {
			delete(lib.browses, page)
		} else {
			// 数据可以沿用；旧代请求的 loading 不能跟着保留，否则刷新后永远等不到当前代回执。
			next := *data
			next.loading = false
			lib.browses[page] = &next
		}
	}
	a.loadMine(lib)
	a.loadHome(lib)
	if a.route.src == lib.id {
		a.reload(a.route)
	}
}

// reload loads what the page of r shows anew.
func (a *app) reload(r route) {
	if r.page == pageBrowse {
		a.loadBrowse(a.libOf(r.src), r.id, true)
		return
	}
	a.load(r)
}

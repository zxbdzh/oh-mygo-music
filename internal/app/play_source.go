package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// playSource 是队列从哪一页开始播：队列页显示「播放自」，点一下回到
// 那一页并滚到当前歌。
type playSource struct {
	title string
	r     route
	row   int // 当前歌在来源列表里的下标，不含表头
}

// locateRequest 是打开来源页后要滚到的歌，content 构建完消费一次。
type locateRequest struct {
	r   route
	row int
}

func (r route) orderedCollection() bool {
	return r.page == pagePlaylist || r.page == pageAlbum || r.page == pageLiked || r.page == pageAppFavorites
}

// 搜索、回顾和局部筛选的单曲只插播，原队列的来源仍然可回访。
func (a *app) insertOnPick() bool {
	if a.route.page == pageSearch || a.route.page == pageStatsRecap {
		return true
	}
	s := &a.localSearch
	return s.key != "" && s.key == a.localSearchKey() && (s.recentDay != 0 || strings.TrimSpace(s.query) != "")
}

func (a *app) playQueueFrom(title string, tracks []music.Track, start int) {
	// 从搜索结果的封面墙点歌，与直接点结果行一致。
	if a.route.page == pageSearch {
		a.playTrackFrom(title, tracks, start)
		return
	}
	a.playQueueFromRoute(a.route, title, tracks, start)
}

// 从歌单卡片直接播放时，来源是卡片对应的歌单，不是当前页面。
func (a *app) playQueueFromRoute(r route, title string, tracks []music.Track, start int) {
	if len(tracks) == 0 {
		return
	}
	if i := max(0, min(start, len(tracks)-1)); isChapter(&tracks[i]) && a.beforePick(tracks[i]) {
		return
	}
	previous := a.playSource
	a.playSource = &playSource{title: title, r: r, row: max(0, start)}
	if r.orderedCollection() {
		a.queueUndo(previous, a.pl.PlayQueueInOrder(tracks, start))
	} else {
		a.pl.PlayQueue(tracks, start)
	}
}

func (a *app) playTrackFrom(title string, tracks []music.Track, i int) {
	if i < 0 || i >= len(tracks) || tracks[i].Unavailable {
		return
	}
	if isChapter(&tracks[i]) && a.beforePick(tracks[i]) {
		return
	}
	if tracks[i].Resume && a.route.page != pageShow && a.resumeBook(tracks[i], func() {
		a.pl.PlayTrack(tracks, i)
	}) {
		return
	}
	if a.insertOnPick() {
		tr := tracks[i]
		if tr.Source == "" {
			tr.Source = a.route.src
		}
		if a.pl.Current() == nil {
			a.playSource = &playSource{title: title, r: a.route, row: i}
		}
		a.pl.PlayInserted(tr)
		a.showBarHint(Tf("Playing %s now", tr.Name), "", nil)
		return
	}
	previous := a.playSource
	a.playSource = &playSource{title: title, r: a.route, row: i}
	if a.route.orderedCollection() {
		a.queueUndo(previous, a.pl.PlayTrackInOrder(tracks, i))
	} else {
		a.pl.PlayTrack(tracks, i)
	}
}

func (a *app) queueUndo(previous *playSource, undo func() bool) {
	a.showBarHint(Tf("Playing %s in order", a.playSource.title), T("Undo"), func() {
		if undo() {
			a.playSource = previous
		} else {
			ui.Current().Toast(T("The queue has changed"))
		}
	})
}

// playSourceName 是当前页面的名字，用作「播放自」；认不出的页返回空，不显示来源。
func (a *app) playSourceName() string {
	r := a.route
	switch r.page {
	case pageBrowse:
		if r.localSongs() {
			return T("Local Music")
		}
	case pageDiscover:
		return T("Discover")
	case pageSection:
		if sec := a.sectionOf(r); sec != nil {
			return sec.Title
		}
	case pageRecent:
		return T("Recently Played")
	case pageSearch:
		if r.query != "" {
			return "“" + r.query + "”"
		}
		return T("Search Results")
	case pageLiked:
		return T("Liked Songs")
	case pageAppFavorites:
		return T("App favorites")
	case pagePlaylist:
		if lib := a.libOf(r.src); lib != nil && lib.playlists[r.id] != nil {
			return lib.playlists[r.id].Name
		}
	case pageAlbum:
		if lib := a.libOf(r.src); lib != nil && lib.albums[r.id] != nil {
			return lib.albums[r.id].album.Album.Name
		}
	case pageArtist:
		if lib := a.libOf(r.src); lib != nil && lib.artists[r.id] != nil {
			return lib.artists[r.id].page.Artist.Name
		}
	case pageShow:
		if lib := a.libOf(r.src); lib != nil && lib.shows[r.id] != nil && lib.shows[r.id].show != nil {
			return lib.shows[r.id].show.Name
		}
	}
	return ""
}

// 播放来源记的是点歌时的位置；切歌、插播或编辑歌单后必须重新核对曲目。
func (a *app) playingPlaylistRow(tr *music.Track) int {
	src := a.playSource
	if src == nil || tr == nil || tr.ID == "" {
		return -1
	}
	lib := a.libOf(src.r.src)
	if lib == nil {
		return -1
	}
	var tracks []music.Track
	switch src.r.page {
	case pagePlaylist:
		if pl := lib.playlists[src.r.id]; pl != nil {
			tracks = pl.Tracks
		}
	case pageLiked:
		if lib.likedPaged.loaded {
			tracks = lib.likedList
		}
	}
	for i := range tracks {
		if sameTrack(&tracks[i], tr) {
			return i
		}
	}
	return -1
}

func (a *app) locatePlayingSong() {
	tr := a.pl.Current()
	if tr == nil {
		return
	}
	row := a.playingPlaylistRow(tr)
	if row < 0 {
		q := strings.TrimSpace(tr.Name + " " + tr.ArtistNames())
		if q == "" {
			return
		}
		lib := a.trackLib(tr)
		src := lib.id
		if !canSearchKind(lib, music.SearchTracks) {
			src = a.recognitionSearchSource()
			if src == "" {
				a.say(T("No source can search for songs. Add or enable one first."))
				return
			}
		}
		a.searchFor(route{page: pageSearch, src: src, kind: music.SearchTracks, query: q})
		return
	}
	r := a.playSource.r
	a.open(r)
	if a.route != r {
		return
	}
	// 全表行号不能用在筛选结果或本地唱片墙上。同页 open 不重建列表，也要消费定位。
	if a.localSearch.key == a.localSearchKey() && a.localSearch.query != "" {
		a.closeLocalSearch()
	}
	if r.src == local.ID && r.page == pagePlaylist && a.localRecords.mode != nil {
		a.localRecords.mode.Set(0)
	}
	a.locate = &locateRequest{r: r, row: row}
	bump(a.pageRev)
}

func (a *app) queueSourceLink(ink s.Color) {
	ui.DynamicOn(func() *playSource { a.ps.queueRev.Get(); return a.playSource }, func(*playSource) {
		a.sourceLink(ink, false, false)
	})
}

// 首页和播放页共用来源入口，保留队列开始时的音源和定位信息。
func (a *app) sourceLink(ink s.Color, playingPage, iconOnly bool) {
	src := a.playSource
	if src == nil || src.title == "" {
		return
	}
	label := Tf("Playing from %s", src.title)
	b := pressGlass(ui.ButtonBase(), 4).Key("play-source").Style(s.Gap(5), s.Height(24), s.MinWidth(0), s.Shrink(1), s.Align(s.Center), s.Justify(s.Start), s.TextColor(ink), s.Hover(s.Background(a.pal.hover)), s.Radius(4)).Label(label).Tooltip(label)
	a.originHint(b, label)
	if playingPage {
		b.Style(s.Padding(0, 8), s.Height(32))
	}
	b.Children(func() {
		title := src.title
		if playingPage {
			if iconOnly {
				ui.Icon(iconHistory).Style(s.Width(16), s.Height(16))
				return
			}
			title = label
			ui.Icon(iconQueue).Style(s.Width(14), s.Height(14))
		}
		ui.Text(title).Style(s.FontSize(12.5), s.FontWeight(550), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		ui.Icon(iconForward).Style(s.Width(12), s.Height(12))
	})
	b.OnClick(func() {
		a.open(src.r)
		a.locate = &locateRequest{r: src.r, row: src.row}
	})
}

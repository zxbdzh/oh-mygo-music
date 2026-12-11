package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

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

// playQueueFrom 播放一份列表，并把它所在的页记为来源。
func (a *app) playQueueFrom(title string, tracks []music.Track, start int) {
	a.playQueueFromRoute(a.route, title, tracks, start)
}

// playQueueFromRoute 同上，来源页由调用方指定（例如从菜单播放一个还没打开的页）。
func (a *app) playQueueFromRoute(r route, title string, tracks []music.Track, start int) {
	a.playSource = &playSource{title: title, r: r, row: max(0, start)}
	a.pl.PlayQueue(tracks, start)
}

// playTrackFrom 播列表里的第 i 首，并把当前页记为来源。
func (a *app) playTrackFrom(title string, tracks []music.Track, i int) {
	a.playSource = &playSource{title: title, r: a.route, row: max(0, i)}
	a.pl.PlayTrack(tracks, i)
}

// playSourceName 是当前页面的名字，用作「播放自」；认不出的页返回空，不显示来源。
func (a *app) playSourceName() string {
	r := a.route
	switch r.page {
	case pageSearch:
		if r.query != "" {
			return "“" + r.query + "”"
		}
		return T("Search Results")
	case pageLiked:
		return T("Liked Songs")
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

// playSourceBar 是队列页顶部的「播放自」：点一下回到来源页并定位。
func (a *app) playSourceBar() {
	src := a.playSource
	if src == nil || src.title == "" {
		return
	}
	label := Tf("Playing from %s", src.title)
	b := ui.ButtonBase().Key("play-source").Style(s.Direction(s.Horizontal), s.Gap(8), s.Height(32), s.Padding(0, 16), s.Align(s.Center), s.Justify(s.Start)).FocusRing(false).Label(label)
	b.Children(func() {
		ui.Icon(iconQueue).Style(s.Width(14), s.Height(14), s.TextColor(white.Alpha(0.55)))
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(550), s.TextColor(white.Alpha(0.7)), s.SingleLine(true))
	})
	// TODO(mygo 1.0): this handler changes a.locate, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	b.OnClick(func() {
		a.open(src.r)
		a.locate = &locateRequest{r: src.r, row: src.row}
	})
}

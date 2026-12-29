package app

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 每个音源只留最近一次预览，账号换代由 forgetPages 清空。与正式页面的请求隔离，
// 避免悬停失败弹出登录框，或预览占用 loadingPl 让随后点击播放被忽略。
type catalogHint struct {
	key      hintKey
	album    *music.AlbumPage
	show     *music.ShowPage
	comments *music.CommentPage
	similar  []music.Track
	lines    []lyrics.Line
	artist   *music.ArtistPage
	playlist *music.Playlist
	ready    *ui.Signal[bool]
	until    time.Time
}

type hintKey struct {
	page    pageKind
	id      string
	comment string // 非空时为歌曲或资源评论，与同编号的资料缓存分开。
}

// 仅读首屏元数据，不复用会触发登录、播放或分页的点击入口。
func catalogHintData(src music.Source, key hintKey) catalogHint {
	var result catalogHint
	switch {
	case key.comment != "":
		var page *music.CommentPage
		var err error
		if key.comment == "song" {
			page, err = src.Comments(key.id, 0)
		} else if reader, ok := src.(music.ResourceCommenter); ok {
			page, err = reader.CommentsOf(key.comment, key.id, 0)
		}
		if err == nil {
			result.comments = page
		}
	case key.page == pageSimilar:
		if tracks, err := src.Similar(key.id); err == nil {
			result.similar = similarTracks(tracks, key.id)
		}
	case key.page == pageLyricBook:
		if text, err := src.Lyrics(key.id); err == nil {
			result.lines = lyrics.FromSource(text)
		}
	case key.page == pageShow:
		if d, err := src.Show(key.id, 0); err == nil && d != nil && (d.Show.ID == "" || d.Show.ID == key.id) {
			result.show = d
		}
	case key.page == pageAlbum:
		if d, err := src.Album(key.id); err == nil && d != nil && (d.Album.ID == "" || d.Album.ID == key.id) {
			result.album = d
		}
	case key.page == pageArtist:
		if d, err := src.Artist(key.id); err == nil && d != nil && (d.Artist.ID == "" || d.Artist.ID == key.id) {
			result.artist = d
		}
	case key.page == pagePlaylist:
		if d, err := src.Playlist(key.id); err == nil && d != nil && (d.ID == "" || d.ID == key.id) {
			result.playlist = d
		}
	}
	return result
}

func (a *app) catalogPreview(panel ui.Element, lib *library, key hintKey, cover string, draw func(*catalogHint)) {
	a.previewPanel(panel)
	a.musicTint(panel, cover)
	panel.Style(s.Width(hintWidth(278)))
	epoch := lib.pageEpoch
	current := func() bool { return a.libraryCurrent(lib, epoch) }
	cached := func() *catalogHint {
		switch {
		case key.comment != "":
			if cs := a.hintComments(lib, key); cs != nil {
				if cs.loaded {
					return &catalogHint{comments: &music.CommentPage{Comments: cs.list, Total: cs.total, More: cs.more}}
				}
				if cs.loading {
					return &catalogHint{}
				}
			}
		case key.page == pageSimilar:
			if d := lib.similar[key.id]; d != nil && (d.loaded || d.loading) {
				return &catalogHint{similar: d.tracks}
			}
		case key.page == pageShow:
			if d := lib.shows[key.id]; d != nil && (d.show != nil || d.page.loading) {
				h := &catalogHint{}
				if d.show != nil {
					h.show = &music.ShowPage{Show: *d.show, Episodes: d.episodes}
				}
				return h
			}
		case key.page == pageAlbum:
			if d := lib.albums[key.id]; d != nil && (d.album != nil || d.loading) {
				return &catalogHint{album: d.album}
			}
		case key.page == pageArtist:
			if d := lib.artists[key.id]; d != nil && (d.page != nil || d.loading) {
				return &catalogHint{artist: d.page}
			}
		case key.page == pagePlaylist:
			if pl := lib.playlists[key.id]; pl != nil || lib.loadingPl[key.id] {
				return &catalogHint{playlist: pl}
			}
		}
		if h := lib.hover; h != nil && h.key == key && (!h.ready.Peek() || ui.Current().Now().Before(h.until)) {
			return h
		}
		return nil
	}
	result := ui.NewSignal(cached())
	ui.Dynamic(func() {
		a.pageRev.Get()
		if key.comment != "" {
			if cs := a.hintComments(lib, key); cs != nil && cs.rev != nil {
				cs.rev.Get()
			}
		}
		if !current() {
			return
		}
		h := result.Get()
		if fresh := cached(); fresh != nil {
			h = fresh
		}
		// 同一音源只查一项。前一项结束时，仅仍停留在新目标上的提示才预约首屏请求。
		if h == nil && key.id != "" && (lib.hover == nil || lib.hover.ready.Get()) {
			// 游客也能浏览公开歌手；只有音源明确要求登录或配置时才停止查询。
			ui.OnCleanup(ui.Current().After(220*time.Millisecond, func() {
				if !current() || lib.needsSignIn || lib.needsSetup {
					return
				}
				if h := cached(); h != nil {
					result.Set(h)
					return
				}
				if lib.hover != nil && !lib.hover.ready.Peek() {
					return
				}
				src := lib.src
				h := &catalogHint{key: key, ready: ui.NewSignal(false), until: ui.Current().Now().Add(time.Minute)}
				lib.hover = h
				result.Set(h)
				go func() {
					data := catalogHintData(src, key)
					a.post(func() {
						if current() && lib.hover == h {
							h.artist, h.playlist, h.album, h.comments = data.artist, data.playlist, data.album, data.comments
							h.similar, h.lines = data.similar, data.lines
							h.show = data.show
							h.ready.Set(true)
						}
					})
				}()
			}))
		}
		if h == nil || h.ready != nil && !h.ready.Get() {
			h = &catalogHint{}
		}
		draw(h)
	})
}

func (a *app) albumHint(anchor ui.Element, lib *library, al music.Album) {
	if al.ID == "" || !lib.can("album") {
		return
	}
	hoverTip(a, anchor, Tf("Go to Album: %s", al.Name), func(panel ui.Element) {
		a.catalogPreview(panel, lib, hintKey{page: pageAlbum, id: al.ID}, al.ImageURL, func(h *catalogHint) {
			url, date := al.ImageURL, al.Released
			var tracks []music.Track
			if d := h.album; d != nil {
				if d.Album.ImageURL != "" {
					url = d.Album.ImageURL
				}
				if d.Album.Released != "" {
					date = d.Album.Released
				}
				tracks = d.Tracks
			}
			release := al
			release.Released = date
			if len(tracks) > 0 {
				date = strings.TrimSpace(date + "  " + i18n.Songs(len(tracks)))
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Box().Style(s.Width(116), s.Height(80), s.NoShrink(true)).Children(func() {
					disc := ui.Box().Style(s.Position(s.Absolute), s.Width(80), s.Height(80))
					if !ui.Current().Preferences().ReduceMotion {
						disc.Style(s.Enter(s.X(-36)), ui.Animate(&ui.Transition{Pose: true, Animation: contentEase}))
					}
					disc.Children(func() {
						a.spinningRecord(url, func() float32 { return 1 }).Style(s.Position(s.Absolute), s.Top(1), s.Left(38), s.Width(78), s.Height(78))
					})
					a.coverWith(url, 96, 64, 5, iconAlbum).Style(s.MarginTop(8))
				})
				ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Gap(3)).Children(func() {
					a.hintTitle(al.Name, 15)
					hintLine(date)
				})
			})
			a.albumTimeline(release)
			tracks = a.albumSamples(lib, tracks)
			for i := range min(hintRows(), len(tracks)) {
				a.hintTrack(&tracks[i], true)
			}
		})
	})
}

func (a *app) hintHeading(name, url, note string, artist bool) {
	ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
		if artist {
			a.coverWith(url, 96, 44, 22, iconUser).Style(s.NoShrink(true))
		} else {
			a.coverWith(url, 96, 44, 7, iconPlaylist).Style(s.NoShrink(true))
		}
		ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Gap(3)).Children(func() {
			a.hintTitle(name, 15)
			if note != "" {
				ui.Text(note).Style(s.FontSize(12), s.TextColor(darkPalette.muted), s.MaxLines(2))
			}
		})
	})
}

func (a *app) playlistHint(anchor ui.Element, lib *library, pl *music.Playlist) {
	if pl == nil || lib == nil {
		return
	}
	key := hintKey{page: pagePlaylist, id: pl.ID}
	cached := func() *playlistMembership {
		if lib.listener() == "" || lib.accountUnknown() || lib.playlistSummary(pl.ID) == nil {
			return nil
		}
		return lib.membership(pl.ID)
	}
	if !lib.can("playlist") || len(pl.Tracks) > 0 || lib.neteaseLikedPlaylist(pl.ID) || cached().hasTracks() {
		key.id = ""
	}
	hoverTip(a, anchor, pl.Name, func(panel ui.Element) {
		pl := lib.playlistDisplay(pl)
		a.catalogPreview(panel, lib, key, pl.ImageURL, func(h *catalogHint) {
			detail := pl
			if lib.neteaseLikedPlaylist(pl.ID) {
				// 悬停不能绕开喜欢缓存调用普通歌单详情。
				preview := *pl
				preview.Tracks = lib.likedList
				detail = &preview
			} else if row := cached(); row.hasTracks() {
				preview := *pl
				preview.Tracks, preview.TrackCount = row.Tracks, row.Total
				detail = &preview
			} else if h.playlist != nil {
				detail = lib.playlistDisplay(h.playlist)
			}
			count := max(pl.TrackCount, detail.TrackCount, len(detail.Tracks))
			note := pl.Owner
			if count > 0 {
				note = i18n.Songs(count)
				if total := detailDuration(count, detail.Tracks); total != "" {
					note = Tf("%s · %s", note, total)
				} else if len(detail.Tracks) > 0 && len(detail.Tracks) < count {
					note = Tf("Loaded %d / %d songs", len(detail.Tracks), count)
				}
			}
			url := detail.ImageURL
			if url == "" {
				url = pl.ImageURL
			}
			a.playlistStack(pl.Name, url, note, detail.Tracks)
			a.overlapHint(lib, detail)
			for i := range min(hintRows(), len(detail.Tracks)) {
				a.hintTrack(&detail.Tracks[i], false)
			}
		})
	})
}

func (a *app) artistHint(anchor ui.Element, lib *library, ar music.Artist) {
	if lib == nil || ar.ID == "" && ar.Description == "" && ar.ImageURL == "" {
		return
	}
	hoverTip(a, anchor, ar.Name, func(panel ui.Element) {
		key := hintKey{page: pageArtist, id: ar.ID}
		if !lib.can("artist") {
			key.id = ""
		}
		a.catalogPreview(panel, lib, key, ar.ImageURL, func(h *catalogHint) {
			url, bio := ar.ImageURL, ar.Description
			var songs []music.Track
			if d := h.artist; d != nil {
				if d.Artist.ImageURL != "" {
					url = d.Artist.ImageURL
				}
				if d.Description != "" {
					bio = d.Description
				} else if d.Artist.Description != "" {
					bio = d.Artist.Description
				}
				songs = d.HotTracks
				if len(songs) == 0 {
					songs = d.Tracks
				}
			}
			a.hintHeading(ar.Name, url, Tf("%s · %s", lib.name(), T("Artist")), true)
			if bio = strings.TrimSpace(bio); bio != "" {
				ui.Text(bio).Style(s.FontSize(12), s.MaxLines(3), s.TextColor(darkPalette.muted))
			}
			if len(songs) > 0 {
				label := T("Songs")
				if len(h.artist.HotTracks) > 0 {
					label = T("Top songs")
				}
				ui.Text(label).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(darkPalette.muted))
				for i := range min(hintRows(), len(songs)) {
					a.hintTrack(&songs[i], true)
				}
			}
		})
	})
}

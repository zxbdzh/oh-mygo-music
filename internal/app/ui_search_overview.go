package app

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 综合结果只取各分类的前几条，够看清有哪些方向；要看全就跳到真实分类。
const (
	overviewSongs     = 5
	overviewAlbums    = 8
	overviewArtists   = 3
	overviewPlaylists = 4
	// 宽窗才分左右两栏：左栏歌曲和专辑，右栏歌手和歌单。
	overviewWideMin   = 900
	overviewSideWidth = 340
	overviewTileWidth = 124
)

// searchOverviewPage 是当前音源的「综合」结果：每个分类各自取前几条分区展示，
// 各自加载、各自失败，查看全部跳到该分类的真实搜索页。
func (a *app) searchOverviewPage() {
	lib := a.library
	a.scrollPage(func() {
		a.searchHeading(lib.name())
		a.searchTools(nil)
		// 窗口宽度变化时两栏与单列要跟着换，宽度只在构建时读一次会停在旧布局。
		ui.Dynamic(func() {
			tracksData := a.overviewData(lib, music.SearchTracks)
			albumsData := a.overviewData(lib, music.SearchAlbums)
			artistsData := a.overviewData(lib, music.SearchArtists)
			listsData := a.overviewData(lib, music.SearchPlaylists)
			tracks, albums := tracksData.res.Tracks, albumsData.res.Albums
			artists, playlists := artistsData.res.Artists, listsData.res.Playlists
			// 还在加载或失败的分类要留出状态行，其余没数据的分类不占位。
			waiting := func(d *searchData) bool { return d.page.err != "" || !d.page.loaded && d.page.loading }
			shows := func(d *searchData, n int) bool { return n > 0 || waiting(d) }
			empty := len(tracks)+len(albums)+len(artists)+len(playlists) == 0 &&
				!waiting(tracksData) && !waiting(albumsData) && !waiting(artistsData) && !waiting(listsData)

			songsSection := func() {
				a.overviewSection(music.SearchTracks, T("Songs"), tracksData, len(tracks), func() {
					ui.Column().Style(s.Margin(0, 12, 0, 12), s.Gap(2)).Children(func() {
						for i := 0; i < min(overviewSongs, len(tracks)); i++ {
							a.overviewTrackRow(tracks, i)
						}
					})
				})
			}
			albumsSection := func() {
				a.overviewSection(music.SearchAlbums, T("Albums"), albumsData, len(albums), func() {
					ui.Row().Style(s.Wrap(true), s.Gap(14), s.Margin(0, 12, 0, 12)).Children(func() {
						for i := 0; i < min(overviewAlbums, len(albums)); i++ {
							a.overviewAlbumTile(lib, &albums[i])
						}
					})
				})
			}
			artistsSection := func() {
				a.overviewSection(music.SearchArtists, T("Artists"), artistsData, len(artists), func() {
					ui.Column().Style(s.Margin(0, 12, 0, 12), s.Gap(2)).Children(func() {
						for i := 0; i < min(overviewArtists, len(artists)); i++ {
							a.overviewArtistRow(lib, &artists[i])
						}
					})
				})
			}
			listsSection := func() {
				a.overviewSection(music.SearchPlaylists, T("Playlists"), listsData, len(playlists), func() {
					ui.Column().Style(s.Margin(0, 12, 0, 12), s.Gap(2)).Children(func() {
						for i := 0; i < min(overviewPlaylists, len(playlists)); i++ {
							a.overviewPlaylistRow(lib, &playlists[i])
						}
					})
				})
			}

			left := shows(tracksData, len(tracks)) || shows(albumsData, len(albums))
			right := shows(artistsData, len(artists)) || shows(listsData, len(playlists))
			switch {
			case empty:
				// 全部为空时沿用搜索页的空态，不留一排空标题。
				a.empty(T("Nothing found"))
			case a.listWidth() >= overviewWideMin && left && right:
				ui.Row().Style(s.Gap(24), s.Align(s.Start)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
						songsSection()
						albumsSection()
					})
					ui.Column().Style(s.Width(overviewSideWidth), s.NoShrink(true)).Children(func() {
						artistsSection()
						listsSection()
					})
				})
			default:
				// 窄窗或只有一侧有内容时按歌曲、歌手、专辑、歌单单列，不留大空栏。
				ui.Column().Children(func() {
					songsSection()
					artistsSection()
					albumsSection()
					listsSection()
				})
			}
		})
	})
}

// overviewData 取某个分类已载入的数据。音源不支持该分类时给一份空数据：
// 不请求、不占位，后面的分区判断不用再各自判空。
func (a *app) overviewData(lib *library, kind music.SearchKind) *searchData {
	if !slices.Contains(searchOverviewKinds(lib), kind) {
		return &searchData{}
	}
	// 取数键不带概览标记，分类仍是真实分类，与分类页共用同一份数据。
	r := a.route
	r.id, r.kind = "", kind
	d := lib.searches[r]
	if d == nil {
		a.loadSearch(r, false)
		d = lib.searches[r]
	}
	if d == nil {
		return &searchData{}
	}
	return d
}

// overviewSection 画一个分类的标题、查看全部和内容。没有数据、也没在加载或失败时不画。
func (a *app) overviewSection(kind music.SearchKind, title string, d *searchData, count int, body func()) {
	waiting := d.page.err != "" || !d.page.loaded && d.page.loading
	if count == 0 && !waiting {
		return
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Margin(24, 12, 10, 12)).Children(func() {
		ui.Text(title).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(17), s.FontWeight(700), s.SingleLine(true)).TooltipTruncated()
		// 只有确实还有没显示的条目时才给「查看全部」，否则点了看不到更多。
		if d.page.more || count > overviewLimit(kind) {
			a.sectionMore(T("See All")).Label(title + " · " + T("See All")).OnClick(func() { a.showSearchKind(kind) })
		}
	})
	if count > 0 {
		body()
	}
	switch {
	case d.page.loading:
		ui.Text(T("Searching…")).Style(s.FontSize(12.5), s.TextColor(a.pal.muted), s.Margin(0, 12, 12, 12))
	case d.page.err != "":
		// 只重试失败的这个分类，其它分类的结果和分页状态不动。
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Margin(0, 12, 12, 12)).Children(func() {
			ui.Text(d.page.err).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(12.5), s.TextColor(a.pal.muted), s.SingleLine(true)).TooltipTruncated()
			// 多个分类同时失败时，各自的重试按钮要能分开找到。
			actionButton(T("Retry")).Key("overview-retry:"+string(kind)).Style(s.Height(28), s.Padding(0, 12), s.NoShrink(true)).OnClick(func() {
				r := a.route
				r.id, r.kind = "", kind
				a.moreResults(a.library, r, d)
			})
		})
	}
}

// overviewLimit 是这个分类在概览里最多显示的条数。
func overviewLimit(kind music.SearchKind) int {
	switch kind {
	case music.SearchTracks:
		return overviewSongs
	case music.SearchAlbums:
		return overviewAlbums
	case music.SearchArtists:
		return overviewArtists
	}
	return overviewPlaylists
}

// overviewTrackRow 是概览里的一首歌曲：按歌名可点，点了就插播这一首。
func (a *app) overviewTrackRow(tracks []music.Track, i int) {
	p := a.pal
	tr := &tracks[i]
	row := ui.ButtonBase().Key(trackKey{tr.Source, tr.ID}).Role(ui.RoleGroup).Label(tr.Name).
		ContextMenu(a.songItems(tr, "")).
		Style(s.Height(52), s.Padding(0, 8), s.Gap(10), s.Radius(8), s.Align(s.Center),
			s.Hover(s.Background(p.hover)), hoverColor120)
	if tr.Unavailable {
		// 不可用的曲目仍能看到名字和右键菜单，只是不给播。
		row.Style(ui.LiveOpacity(0.42)).Tooltip(T("Unavailable"))
	}
	a.trackHint(row, tr)
	row.OnClick(func() { a.playTrackFrom(a.playSourceName(), tracks, i) })
	// 播放中只亮一层底色和标题颜色，跟着播放状态读，不为此重建这一行。
	playing := func() bool { return sameTrack(a.ps.track.Get(), tr) }
	row.Children(func() {
		fadeLayer(p.accent.Alpha(0.09), playing, 8)
		a.overviewArt(tr.Album.ImageURL, tr.Name, 40, 6)
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(tr.Name).Style(s.FontSize(14), s.FontWeight(500), s.SingleLine(true),
				s.TextColor(func() s.Color {
					if playing() {
						return p.accent
					}
					return p.text
				})).TooltipTruncated()
			// 艺人后面带上可跳转的专辑；来源已在标题右侧说明，这里不再逐行重复。
			a.artistCredits(tr, p.muted, p.text, nil, true, true).Style(s.FontSize(12.5), s.SingleLine(true))
		})
		if tr.Length() > 0 {
			ui.Text(clock(tr.Length())).Style(s.FontSize(12), s.TextColor(p.faint), s.FontFeatures("tnum"), s.NoShrink(true))
		}
	})
}

// overviewArtistRow 是一位歌手：圆头像加名字，点开歌手页。
func (a *app) overviewArtistRow(lib *library, ar *music.Artist) {
	p := a.pal
	row := ui.ButtonBase().Key("overview-artist:"+ar.ID).Label(ar.Name).
		Style(s.Height(52), s.Padding(0, 8), s.Gap(12), s.Radius(8), s.Align(s.Center),
			s.Hover(s.Background(p.hover)), hoverColor120)
	if !lib.can("artist") || ar.ID == "" {
		row.Disabled(true)
	} else {
		row.OnClick(func() { a.openPage(route{page: pageArtist, src: lib.id, id: ar.ID}) })
	}
	row.Children(func() {
		a.overviewArt(ar.ImageURL, ar.Name, 40, 999)
		ui.Text(ar.Name).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(13.5), s.FontWeight(500), s.SingleLine(true)).TooltipTruncated()
	})
}

// overviewAlbumTile 是一张专辑：封面、名字和音源明确给出的署名与年份。
func (a *app) overviewAlbumTile(lib *library, al *music.Album) {
	p := a.pal
	tile := ui.ButtonBase().Key("overview-album:"+al.ID).Label(al.Name).
		Style(s.Width(overviewTileWidth), s.Direction(s.Vertical), s.Gap(6), s.Padding(4), s.Radius(8),
			s.Hover(s.Background(p.hover)), hoverColor120)
	if !lib.can("album") || al.ID == "" {
		tile.Disabled(true)
	} else {
		tile.OnClick(func() { a.openPage(route{page: pageAlbum, src: lib.id, id: al.ID}) })
	}
	var meta []string
	for _, ar := range al.Artists {
		if ar.Name != "" {
			meta = append(meta, ar.Name)
		}
	}
	if year := recordYear(al.Released); year != "" {
		meta = append(meta, year)
	}
	tile.Children(func() {
		a.overviewArt(al.ImageURL, al.Name, overviewTileWidth-8, 8)
		ui.Column().Style(s.Gap(1), s.MinWidth(0)).Children(func() {
			ui.Text(al.Name).Style(s.FontSize(13), s.FontWeight(500), s.SingleLine(true)).TooltipTruncated()
			if len(meta) > 0 {
				ui.Text(strings.Join(meta, " · ")).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
			}
		})
	})
}

// overviewPlaylistRow 是一个歌单：封面、名字和音源明确给出的条数与创建者。
func (a *app) overviewPlaylistRow(lib *library, pl *music.Playlist) {
	p := a.pal
	display := lib.playlistDisplay(pl)
	row := ui.ButtonBase().Key("overview-playlist:"+pl.ID).Label(display.Name).
		Style(s.Height(56), s.Padding(0, 8), s.Gap(12), s.Radius(8), s.Align(s.Center),
			s.Hover(s.Background(p.hover)), hoverColor120)
	if !lib.can("playlist") || pl.ID == "" {
		row.Disabled(true)
	} else {
		row.OnClick(func() { a.openPage(route{page: pagePlaylist, src: lib.id, id: pl.ID}) })
	}
	row.Children(func() {
		a.overviewArt(display.ImageURL, display.Name, 44, 8)
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(display.Name).Style(s.FontSize(13.5), s.FontWeight(500), s.SingleLine(true)).TooltipTruncated()
			if line := lib.playlistLine(display); line != "" {
				ui.Text(line).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
			}
		})
	})
}

// overviewArt 画一张小封面；音源没给图时用名字首字占位，不铺整块色。
func (a *app) overviewArt(url, name string, size, radius float32) ui.Element {
	if url != "" {
		return a.cover(url, 96, size, radius).Style(s.NoShrink(true))
	}
	p := a.pal
	return ui.Box().Style(s.Width(size), s.Height(size), s.Radius(radius), s.NoShrink(true), s.Background(p.hover),
		s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		if initial := nameInitial(name); initial != "" {
			ui.Text(initial).Style(s.FontSize(size*0.36), s.FontWeight(600), s.TextColor(p.muted))
			return
		}
		ui.Icon(iconNote).Style(s.Width(size*0.3), s.Height(size*0.3), s.TextColor(p.faint))
	})
}

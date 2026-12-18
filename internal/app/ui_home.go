package app

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

func (a *app) homePage() {
	lib := a.library
	top, bottom := a.insets()
	w := a.pageWidth()
	h := ui.Current().Size().Get().Height - top - bottom - pageGap
	recent := a.listeningHistory()
	layout := measureHome(w, h, len(lib.stations) > 0)
	lists := a.homeLists(layout.cols)
	var feature, albums *music.Section
	if lib.home != nil && len(lib.home.Sections) > 0 {
		page := *lib.home
		page.Sections = slices.Clone(page.Sections)
		// 保留源分区下标供详情和翻页使用，上移的分区只从展示副本移走。
		first := &page.Sections[0]
		if len(first.Tracks) > 0 {
			feature = &lib.home.Sections[0]
			// 本地源的最近播放已由大卡和列表展示，不再重复成主卡。
			if lib.id == local.ID && feature.MorePage == "" && len(recent) > 0 {
				first.Tracks, first.Title, first.MorePage = nil, "", ""
				feature = nil
			}
		}
		seen := make(map[string]bool)
		for _, pl := range lists {
			seen[pl.ID] = true
		}
		for i := range page.Sections {
			sec := &page.Sections[i]
			// 第一组只含专辑的分区整块上移成「一排专辑」。
			if albums == nil && sec.Title != "" && !sec.Pager && len(sec.Albums) > 0 &&
				len(sec.Tracks)+len(sec.Playlists)+len(sec.Artists)+len(sec.Shows)+len(sec.Stations)+len(sec.Links) == 0 {
				albums = &lib.home.Sections[i]
				sec.Albums, sec.Title, sec.MorePage, sec.Empty = nil, "", "", ""
				continue
			}
			if len(sec.Playlists) == 0 {
				continue
			}
			sec.Playlists = slices.DeleteFunc(slices.Clone(sec.Playlists), func(pl music.Playlist) bool {
				duplicate := seen[pl.ID]
				seen[pl.ID] = true
				return duplicate
			})
			if len(sec.Links)+len(sec.Playlists) == 0 && sec.Title != "" && sec.MorePage == "" &&
				len(browseLayout(&music.Browse{Sections: []music.Section{*sec}}, "", 1, 1)) == 1 {
				sec.Title = ""
			}
		}
		if albums == nil {
			a.loadHomeAlbums(lib)
		}
		a.browseRows(&page, "", func() { a.homeOverview(layout, feature, albums, lists, recent) })
		return
	}
	a.loadHomeAlbums(lib)
	ui.ScrollView().Key(a.route).TrackScroll(a.pageScroll).Style(s.Grow(1), s.Padding(top+pageGap, pagePad, bottom+32, pagePad)).ScrollbarInsets(s.Pad(top, 0, bottom, 0)).Children(func() {
		a.homeOverview(layout, nil, nil, lists, recent)
		if lib.homeErr != "" {
			ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Text(lib.homeErr).Style(s.FontSize(13), s.TextColor(a.pal.muted), s.Shrink(1))
				a.remedy()
				ui.Button(T("Retry")).OnClick(func() { a.loadHome(lib); bump(a.pageRev) })
			})
		} else if lib.homeLoading && len(lib.recent) == 0 && len(lib.mine) == 0 && len(lib.saved) == 0 {
			a.homeSkeleton(a.pageShimmer(), lib.can("home"))
		}
	})
}

type homeLayout struct {
	width, scale float32
	cols         int
	stations     bool
}

// 高度只决定字号档位，以及窗口够高时是否单独给电台一行。
func measureHome(w, h float32, stations bool) homeLayout {
	l := homeLayout{width: w, cols: max(6, int((w+20)/176)), stations: stations && h >= 690}
	if l.stations {
		h -= 64
	}
	l.scale = max(0, min(1, (h-420)/200))
	return l
}
func (a *app) homeLists(limit int) []music.Playlist {
	lists := make([]music.Playlist, 0, limit)
	for _, group := range [][]music.Playlist{a.mine, a.saved} {
		for _, pl := range group {
			if !slices.ContainsFunc(lists, func(other music.Playlist) bool { return other.ID == pl.ID }) {
				lists = append(lists, pl)
				if len(lists) == limit {
					return lists
				}
			}
		}
	}
	return lists
}

// 首页自上而下：最近播放的大卡、一排专辑、两列最近播放，然后是电台、歌单和音源自己的分区。
func (a *app) homeOverview(l homeLayout, feature, albums *music.Section, lists []music.Playlist, recent []music.Track) {
	ui.DynamicOn(a.ps.track.Get, func(tr *music.Track) {
		if tr != nil && tr.Source != "" && tr.Source != a.id {
			tr = nil
		}
		if tr == nil && a.home == nil && len(lists)+len(recent) == 0 {
			a.welcome(l.scale)
			return
		}
		a.homeEntries(l, feature)
		shown := a.homeCards(l, recent, tr)
		if albums != nil {
			a.homeAlbums(albums, l)
		} else {
			a.homeSavedAlbums(l)
		}
		var rest []int
		for i := range recent {
			if !slices.Contains(shown, i) && !sameTrack(&recent[i], tr) {
				rest = append(rest, i)
			}
		}
		if len(rest) > 0 {
			a.homeRecent(recent, rest, l.scale, l.width)
		}
		if l.stations {
			a.homeStations(l)
		}
		if len(lists) > 0 {
			a.homeHeading(T("Your Playlists"), l.scale, func() { a.open(route{page: pagePlaylists}) }, 26)

			a.playlistShelf(lists, l.cols, l.width)
		}
	})
	ui.Box().Style(s.Height(16))
}

// 一排专辑：第一组只含专辑的分区整块上移，只排一行，其余留给「全部」。
func (a *app) homeAlbums(sec *music.Section, l homeLayout) {
	var open func()
	if sec.MorePage != "" {
		open = func() { a.open(route{page: pageBrowse, id: sec.MorePage}) }
	}
	a.homeHeading(sec.Title, l.scale, open, 26)
	cols := a.columns(156)
	ui.Box().Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.GapX(20)).Children(func() {
		for i := range min(len(sec.Albums), cols) {
			a.albumCard(&sec.Albums[i])
		}
	})
}

// 音源首页没有专辑分区时，用收藏的专辑补上这一排。
func (a *app) homeSavedAlbums(l homeLayout) {
	lib := a.library
	if len(lib.homeAlbums) == 0 {
		return
	}
	a.homeHeading(a.builtinTitle("savedAlbums"), l.scale, func() { a.open(route{page: pageSavedAlbums}) }, 26)
	cols := a.columns(156)
	ui.Box().Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.GapX(20)).Children(func() {
		for i := range min(len(lib.homeAlbums), cols) {
			a.albumCard(&lib.homeAlbums[i])
		}
	})
}

// loadHomeAlbums 取一页收藏的专辑，供首页那一排使用；失败就留空，不打扰。
func (a *app) loadHomeAlbums(lib *library) {
	if lib.homeAlbumsTried || !lib.can("savedAlbums") || lib.signedOut() {
		return
	}
	lib.homeAlbumsTried = true
	epoch := lib.pageEpoch
	go func() {
		page, err := answered(lib.src.SavedAlbums(0))
		// 没有专辑就不回主线程：首页不因此重排，也不挤进别的请求之间。
		if err != nil || len(page.Albums) == 0 {
			return
		}
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) {
				return
			}
			lib.homeAlbums = page.Albums
			bump(a.pageRev)
		})
	}()
}

// 两列最近播放：卡上没排到的那些歌，点一首就顺着完整的历史往下听。
func (a *app) homeRecent(recent []music.Track, rest []int, scale, width float32) {
	a.homeHeading(T("More Recently Played"), scale, nil, 26)
	cols, rows := max(2, int(width/420)), 4
	const h, cover, font = float32(56), float32(42), float32(15)
	cell := (width - 24*float32(cols-1)) / float32(cols)
	n := min(cols*rows, len(rest))
	ui.Box().Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.GapX(24), s.Height(float32((n+cols-1)/cols)*h)).Children(func() {
		for j := range n {
			i := rest[j]
			tr := &recent[i]
			ink := a.pal.text
			// 只在搭建时读一次：整块随正在播放的录音重建（homeOverview 的 DynamicOn）。
			if cur := a.ps.track.Peek(); cur != nil && sameTrack(cur, tr) {
				ink = a.pal.accent // 整屏只有正在播放的这一行用强调色
			}
			row := ui.ButtonBase().Key(trackKey{tr.Source, tr.ID}).Label(tr.Name).Disabled(tr.Unavailable).Style(s.Height(h), s.Radius(8), s.Gap(12), s.Align(s.Center), s.Hover(s.Background(a.pal.hover)))
			row.OnClick(func() {
				a.playSource = &playSource{title: T("Recently Played"), r: route{page: pageRecent, src: a.id}, row: i}
				a.pl.PlayTrack(recent, i)
			}).Children(func() {
				a.cover(tr.Album.ImageURL, 96, cover, 6).Style(s.NoShrink(true))
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(1)).Children(func() {
					playbackTitleRow(tr.Name, font, 1, ink, a.pal)
					ui.Text(tr.ArtistNames()).Style(s.FontSize(13), s.TextColor(a.pal.muted), s.SingleLine(true))
				})
				if cell >= 480 && tr.Album.Name != "" {
					ui.Text(tr.Album.Name).Style(s.Width(cell*.3), s.FontSize(13), s.TextColor(a.pal.muted), s.SingleLine(true))
				}
				if tr.Duration > 0 {
					ui.Text(clock(tr.Length())).Style(s.FontSize(13), s.TextColor(a.pal.muted), s.FontFeatures("tnum"))
				}
				a.songMoreButton(tr, "", 15, a.pal.muted, Tf("More: %s", tr.Name))
			})
		}
	})
}

// homeHeading 是一块的标题；open 非空时，右边给出查看全部的入口。
// homeHeading 是一块的标题；open 非空时，右边给出查看全部的入口，top 是它上方的留白。
func (a *app) homeHeading(title string, scale float32, open func(), top float32) {
	h := 36 + 12*scale
	ui.Row().Style(s.Height(h), s.Align(s.Center), s.Margin(top, 0, 12, 0)).Children(func() {
		ui.Text(title).Style(s.Grow(1), s.Font(titleFont), s.FontSize(20+3*scale), s.FontWeight(600), s.SingleLine(true), s.LetterSpacing(-0.3))
		if open == nil {
			return
		}
		ui.ButtonBase().Label(title+" · "+T("See All")).Style(s.Height(30), s.Gap(4), s.Align(s.Center), s.TextColor(a.pal.faint), s.Hover(s.TextColor(a.pal.text))).OnClick(open).Children(func() {
			ui.Text(T("All")).Style(s.FontSize(13))
			ui.Icon(iconForward).Style(s.Width(12), s.Height(12))
		})
	})
}

func (a *app) playlistShelf(lists []music.Playlist, cols int, width float32) {
	lib := a.library
	gap := float32(16)
	if width < 360 {
		gap = 10
	}
	rows := (len(lists) + cols - 1) / cols
	w := max(0, (width-float32(cols-1)*gap)/float32(cols))
	height := max(0, float32(rows)*(w+26+gap)-gap)
	ui.Box().Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.Gap(gap), s.Height(height)).Children(func() {
		for i := range lists {
			pl := &lists[i]
			r := route{page: pagePlaylist, src: lib.id, id: pl.ID}
			play := func() { a.loadPlaylist(lib, pl.ID, true) }
			b := a.coverTile(pl.ImageURL, iconNote, play).Style(s.Gap(6)).Label(pl.Name)
			b.Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
					ui.Text(pl.Name).Style(s.FontSize(13.5), s.FontWeight(500), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
					if pl.TrackCount > 0 && w >= 115 {
						ui.Text(i18n.Songs(pl.TrackCount)).Style(s.FontSize(11), s.TextColor(a.pal.faint), s.SingleLine(true), s.NoShrink(true))
					}
				})
			})
			b.Key(r).OnClick(func() { a.open(r) }).Tooltip(lib.name() + " · " + pl.Name)
		}
	})
}

func (a *app) allPlaylistsPage() {
	top, bottom := a.insets()
	ui.ScrollView().Key(a.route).TrackScroll(a.pageScroll).Style(s.Grow(1), a.pagePadding(top+pageGap, pagePad, bottom+32)).Children(func() {
		a.heading(T("Your Playlists"), "")
		lists := slices.Concat(a.mine, a.saved)
		a.playlistShelf(lists, a.cardColumns(len(lists), 156), a.pageWidth())
	})
}

func (a *app) homeNext(ink s.Color) {
	ui.DynamicOn(a.nextTrackName, func(name string) {
		if name == "" {
			return
		}
		label := T("Next") + "  " + name
		ui.ButtonBase().Key("home-next").Label(label).Tooltip(label).Style(s.Height(24), s.Align(s.Center), s.Gap(6), s.Radius(4), s.MinWidth(0), s.Shrink(1), s.TextColor(ink), s.Hover(s.Background(a.pal.hover))).OnClick(func() {
			a.queueDrawer.current = 0
			a.queueOpen.Set(true)
		}).Children(func() {
			ui.Icon(iconQueue).Style(s.Width(14), s.Height(14))
			ui.Text(label).Style(s.FontSize(12.5), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			ui.Icon(iconForward).Style(s.Width(12), s.Height(12))
		})
	})
}

func (a *app) welcome(scale float32) {
	p, lib := a.pal, a.library
	height := min(210, 142+90*scale)
	title, sub := T("Start listening"), lib.name()
	if lib.can("search") {
		sub = Tf("Search in %s", lib.name())
	}
	switch {
	case lib.id == local.ID && a.local != nil && a.local.Scanning():
		title, sub = T("Looking for music…"), T("Songs will show here as they're found.")
	case lib.id == local.ID && a.local != nil && len(a.local.Folders()) > 0 && lib.home == nil && len(lib.mine) == 0 && !lib.homeLoading:
		title, sub = T("No music found"), T("There are no music files in the folders you chose. Try another.")
	case lib.account != nil:
		title = greeting(ui.Current().Now())
	case lib.signedOut():
		sub = Tf("Sign in to %s", lib.name())
	case a.local == nil:
		title = T("Nothing here yet")
	}
	ui.Column().Key("welcome").Style(s.Height(height), s.Background(p.subtle), s.Radius(12), s.Padding(0, 28), s.Align(s.Start), s.Justify(s.Center), s.Gap(10)).Children(func() {
		ui.Text(title).Style(s.Font(titleFont), s.FontSize(30), s.FontWeight(600), s.SingleLine(true))
		ui.Text(sub).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true))
		ui.Row().Style(s.Gap(12), s.Margin(6, 0, 0, 0)).Children(func() {
			if lib.id == local.ID && a.local != nil {
				pillButton(iconFolder, T("Add Local Music"), p.text, p.bg).Label(T("Add a Music Folder")).OnClick(a.addMusicFolder)
			}
			if lib.signedOut() {
				pillButton(iconUser, T("Sign In"), p.text, p.bg).OnClick(func() { a.promptSignIn(lib) })
			}
			if lib.id == local.ID {
				pillButton(iconGlobe, T("Connect an Online Source"), p.press.Over(p.bg), p.text).OnClick(func() { a.open(route{page: pagePlugins, id: communityTab}) })
			} else if lib.can("search") {
				pillButton(iconSearch, T("Search Songs"), p.press.Over(p.bg), p.text).OnClick(func() { a.searchBox.Focus() })
			}
		})
	})
}

func (a *app) recentPage() {
	recent := a.listeningHistory()
	a.trackRows(recent, true, func() {
		a.heading(T("Recently Played"), i18n.Songs(len(recent)))
		if len(recent) == 0 {
			a.empty(T("Play a song to see it here."))
		} else {
			a.trackListSelection(recent)
		}
	})
}

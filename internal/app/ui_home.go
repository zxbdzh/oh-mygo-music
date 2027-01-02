package app

import (
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

func (a *app) homePage() {
	lib := a.library
	top, bottom := a.insets()
	recent := a.listeningHistory()
	lists := a.homeLists(a.columns(156))
	var albums *music.Section
	if lib.home != nil && len(lib.home.Sections) > 0 {
		page := *lib.home
		page.Sections = slices.Clone(page.Sections)
		// 保留源分区下标供详情和翻页使用，上移的分区只从展示副本移走。
		first := &page.Sections[0]
		// 本地源的最近播放已由大卡和历史列表展示，不再重复成主卡。
		if lib.id == local.ID && len(first.Tracks) > 0 && first.MorePage == "" && len(recent) > 0 {
			first.Tracks, first.Title = nil, ""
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
		a.browseRows(&page, "", func() { a.homeOverview(albums, lists, recent) })
		return
	}
	a.loadHomeAlbums(lib)
	ui.ScrollView().Key(a.route).TrackScroll(a.pageScroll).Style(s.Grow(1), s.Padding(top+pageGap, pagePad, bottom+32, pagePad)).ScrollbarInsets(s.Pad(top, 0, bottom, 0)).Children(func() {
		a.homeOverview(nil, lists, recent)
		// 有内容可看时不重复报错，刷新失败的提示里已带重试入口。
		if lib.homeErr != "" && lib.home == nil && len(lib.recent) == 0 {
			ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Text(lib.homeErr).Style(s.FontSize(13), s.TextColor(a.pal.muted), s.Shrink(1))
				a.remedy()
				actionButton(T("Retry")).OnClick(func() { a.loadHome(lib); bump(a.pageRev) })
			})
		} else if lib.homeLoading && len(lib.recent) == 0 && len(lib.mine) == 0 && len(lib.saved) == 0 {
			a.homeSkeleton(a.pageShimmer(), lib.can("home"))
		}
	})
}

func (a *app) homeLists(limit int) []music.Playlist {
	lists := make([]music.Playlist, 0, limit)
	for _, group := range [][]music.Playlist{pinnedFirst(a.mine, a.pinsOf()), a.saved} {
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

// 首页先给续播和可直接点选的历史，再展示收藏与音源推荐。
func (a *app) homeOverview(albums *music.Section, lists []music.Playlist, recent []music.Track) {
	ui.Dynamic(func() {
		tr := a.ps.track.Get()
		if tr != nil && tr.Source != "" && tr.Source != a.id {
			tr = nil
		}
		if tr == nil && a.home == nil && len(lists)+len(recent) == 0 {
			a.welcome()
			return
		}
		a.homeEntries()
		// 有足够横向空间时把最近播放放在续播旁边；预览变短，点歌仍沿完整历史继续。
		width := a.pageWidth()
		if tr != nil && len(recent) > 0 && width >= 820 {
			// 给封面和标题留足横向空间；超宽窗口仍按完整列展示历史。
			cols := min(4, max(1, int(width/2)/278))
			historyWidth := max(float32(cols*278), min(352, width*.32))
			ui.Row().Style(s.Gap(28), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() { a.homeHero(tr) })
				ui.Column().Style(s.Width(historyWidth), s.NoShrink(true)).Children(func() { a.homeRecent(recent, cols) })
			})
		} else {
			if tr != nil {
				a.homeHero(tr)
			}
			a.homeRecent(recent, 0)
		}
		if len(lists) > 0 {
			a.homeShelf(T("Your Playlists"), func() { a.open(route{page: pagePlaylists}) }, len(lists), func(n int) {
				for i := range n {
					a.playlistCard(&lists[i])
				}
			})
		}
		if albums != nil {
			a.homeAlbums(albums)
		} else {
			a.homeSavedAlbums()
		}
		a.homeStations()
	})
	ui.Box().Style(s.Height(16))
}

// homeShelf 是一排封面：标题在左，查看全部在右，一行排得下几列就放几张。
func (a *app) homeShelf(title string, open func(), count int, cards func(n int)) {
	cols := a.columns(156)
	a.homeHeading(title, open, 24)
	ui.Box().Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.GapX(20)).Children(func() {
		cards(min(count, cols))
	})
}

// 一排专辑：第一组只含专辑的分区整块上移，只排一行，其余留给「全部」。
func (a *app) homeAlbums(sec *music.Section) {
	var open func()
	if sec.MorePage != "" {
		open = func() { a.open(route{page: pageBrowse, id: sec.MorePage}) }
	}
	a.homeShelf(sec.Title, open, len(sec.Albums), func(n int) {
		for i := range n {
			a.albumCard(&sec.Albums[i])
		}
	})
}

// 音源首页没有专辑分区时，用收藏的专辑补上这一排。
func (a *app) homeSavedAlbums() {
	lib := a.library
	if len(lib.homeAlbums) == 0 {
		return
	}
	a.homeShelf(a.builtinTitle("savedAlbums"), func() { a.open(route{page: pageSavedAlbums}) }, len(lib.homeAlbums), func(n int) {
		for i := range n {
			a.albumCard(&lib.homeAlbums[i])
		}
	})
}

// loadHomeAlbums 取一页收藏的专辑，供首页那一排使用；失败就留空，不打扰。
func (a *app) loadHomeAlbums(lib *library) {
	if time.Since(lib.homeAlbumsAt) <= listsFresh || !lib.can("savedAlbums") || lib.signedOut() {
		return
	}
	lib.homeAlbumsAt = time.Now()
	at, hadAlbums := lib.homeAlbumsAt, len(lib.homeAlbums) > 0
	epoch := lib.pageEpoch
	rev := lib.savedAlbumsRev
	go func() {
		page, err := answered(lib.src.SavedAlbums(0))
		// 空结果也可能是用户在别处取消了最后一张收藏。
		if err != nil || !hadAlbums && len(page.Albums) == 0 {
			return
		}
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) || lib.savedAlbumsRev != rev || lib.homeAlbumsAt != at {
				return
			}
			lib.homeAlbums = page.Albums
			bump(a.pageRev)
		})
	}()
}

// 最近播放按行从左到右排，截断只影响展示，不裁掉后续队列。
func (a *app) homeRecent(recent []music.Track, cols int) {
	if len(recent) == 0 {
		return
	}
	heading := ui.Box()
	a.libraryHint(heading, a.library, T("Recently Played"), pageRecent)
	rows, top := 3, float32(0)
	if cols == 0 {
		top = 20
		cols = min(6, a.columns(260))
		if cols > 2 {
			rows = 2
		}
	} else if cols == 1 {
		rows = 4
	}
	heading.Children(func() { a.homeHeading(T("Recently Played"), func() { a.open(route{page: pageRecent}) }, top) })
	ui.Box().Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.GapX(16), s.GapY(4)).Children(func() {
		for i := range min(len(recent), cols*rows, 12) {
			tr := &recent[i]
			play := func() {
				a.playSource = &playSource{title: T("Recently Played"), r: route{page: pageRecent, src: a.id}, row: i}
				a.pl.PlayTrack(recent, i)
			}
			hot := ui.NewSignal(false)
			b := ui.ButtonBase().Key(trackKey{tr.Source, tr.ID}).Label(tr.Name).OnHover(hot.Set).OnClick(play).ContextMenu(a.songItems(tr, ""))
			b.Style(s.MinWidth(0), s.Height(52), s.Gap(12), s.Padding(4), s.Align(s.Center), s.Justify(s.Start), s.Radius(8)).Children(func() {
				followLayer(a.pal.hover, hot.Get, 8)
				ui.Box().Style(s.Width(44), s.Height(44), s.NoShrink(true)).Children(func() {
					a.coverFill(tr.Album.ImageURL, 120, 6)
					ui.Show(func() bool { return hot.Get() || b.FocusVisible() }, func() {
						ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Align(s.Center), s.Justify(s.Center), s.Radius(6), s.Background(s.RGBA(0, 0, 0, 0.48))).PassThrough(true).Children(func() {
							ui.Icon(iconPlay).Style(s.Width(16), s.Height(16), s.TextColor(white))
						})
					})
				})
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(3)).Children(func() {
					a.trackHint(ui.Text(tr.Name).Style(s.FontSize(14), s.FontWeight(600), s.SingleLine(true)), tr)
					if artist := tr.ArtistNames(); artist != "" {
						ui.Text(artist).Style(s.FontSize(12), s.TextColor(a.pal.muted), s.SingleLine(true)).TooltipTruncated()
					}
				})
				if sameTrack(a.ps.track.Peek(), tr) {
					ui.Dynamic(func() { a.nowPlayingBars(rowBarsNow(a.ps.playing.Get())) })
				} else if tr.Length() > 0 {
					ui.Text(clock(tr.Length())).Style(s.FontSize(12), s.TextColor(a.pal.faint), s.FontFeatures("tnum"))
				}
			})
		}
	})
}

// homeHeading 是一排封面的标题；open 非空时，右边给出查看全部的入口。
func (a *app) homeHeading(title string, open func(), top float32) {
	ui.Row().Style(s.Align(s.Center), s.Margin(top, 0, 10, 0)).Children(func() {
		ui.Text(title).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(20), s.FontWeight(650), s.SingleLine(true), s.LetterSpacing(-0.35)).TooltipTruncated()
		if open == nil {
			return
		}
		a.sectionMore(T("More")).Label(title + " · " + T("More")).OnClick(open)
	})
}

func (a *app) sectionMore(label string) ui.Element {
	p := a.pal
	return pressGlass(ui.ButtonBase(), 14).Label(label).Style(s.Gap(4), s.Align(s.Center), s.Padding(0, 8),
		s.Height(28), s.Radius(14), s.NoShrink(true), s.TextColor(p.muted),
		s.Hover(s.TextColor(p.text), s.Background(p.hover)), s.Pressed(s.Scale(0.96)), roundBtnTransition).Children(func() {
		ui.Text(label).Style(s.FontSize(12))
		ui.Icon(iconForward).Style(s.Width(12), s.Height(12))
	})
}

func (a *app) shelfTools(q *ui.Signal[string], label string, left func()) {
	ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(10), s.MarginBottom(18)).Children(func() {
		left()
		ui.Spacer()
		a.filterField(a.pal, 32).Style(s.Width(184)).Children(func() {
			filterInput(a.pal, q, label, nil, nil)
		})
	})
}

// 只筛选已加载的条目，不能原地改动来源切片，否则切换分类或清空搜索会丢项。
func shelfMatches[E any](query string, items []E, name func(*E) string) []E {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return items
	}
	var out []E
	for i := range items {
		if playlistMatch(q, name(&items[i])) {
			out = append(out, items[i])
		}
	}
	return out
}

func (a *app) allPlaylistsPage() {
	top, bottom := a.insets()
	ui.ScrollView().Key(a.route).TrackScroll(a.pageScroll).Style(s.Grow(1), a.pagePadding(top+pageGap, pagePad, bottom+32)).Children(func() {
		lib := a.library
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.MarginBottom(16)).Children(func() {
			pageTitle(T("Your Playlists")).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			if lib.can("createPlaylist") {
				pillButton(iconPlus, T("New Playlist"), a.pal.text, a.pal.bg).OnClick(func() { a.newPlaylist(nil) })
			}
		})
		if len(lib.mine)+len(lib.saved) == 0 {
			a.empty(T("Playlists you create or save will show here"))
			return
		}
		q, group := ensureSignal(&lib.playlistFilter), ensureSignal(&lib.playlistGroup)
		a.shelfTools(q, T("Search Playlists"), func() {
			at := group.Peek()
			a.browseTabs(&at, group.Set, T("All"), T("Created"), T("Saved")).Key("playlist-group")
		})
		ui.Dynamic(func() {
			var lists []music.Playlist
			switch group.Get() {
			case 1:
				lists = lib.mine
			case 2:
				lists = lib.saved
			default:
				lists = slices.Concat(lib.mine, lib.saved)
			}
			lists = shelfMatches(q.Get(), lists, func(pl *music.Playlist) string { return pl.Name + " " + pl.Owner })
			if len(lists) == 0 {
				a.empty(T("No playlists match"))
				return
			}
			ui.Box().Style(a.cardGrid(len(lists), 192), s.GapX(20), s.GapY(cardRowGap)).Children(func() {
				for i := range lists {
					a.playlistCard(&lists[i])
				}
			})
		})
	})
}

func (a *app) welcome() {
	p, lib := a.pal, a.library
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
	ui.Column().Key("welcome").Style(s.Height(210), s.Background(p.subtle), s.Radius(12), s.Padding(0, 28), s.Align(s.Start), s.Justify(s.Center), s.Gap(10)).Children(func() {
		ui.Text(title).Style(s.FontSize(30), s.FontWeight(600), s.SingleLine(true))
		ui.Text(sub).Style(s.FontSize(14), s.TextColor(p.muted), s.SingleLine(true))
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
	search := a.localSearchFor()
	search.hasDates = slices.ContainsFunc(recent, func(tr music.Track) bool {
		return !a.recentAt[trackKey{tr.Source, tr.ID}].IsZero()
	})
	if !search.hasDates {
		search.recentDay = 0
	}
	a.collectionRows(func() []music.Track { return recent }, func(tracks []music.Track, _ bool) {
		ui.Row().Style(s.Padding(0, 12, 12, 12), s.Align(s.Center), s.Gap(12)).Children(func() {
			toolPageTitle(T("Recently Played")).Style(s.MinWidth(0), s.Shrink(1), s.SingleLine(true)).TooltipTruncated()
			ui.Text(i18n.Songs(len(tracks))).Style(s.FontSize(13), s.TextColor(a.pal.muted))
			ui.Spacer()
			if len(tracks) > 0 && !a.trackSelectActive() {
				capsuleButton(iconShuffle, T("Shuffle"), a.pal.text, a.pal.bg).OnClick(func() {
					a.playSource = &playSource{title: T("Recently Played"), r: a.route}
					a.pl.PlayShuffled(tracks)
				})
			}
		})
		if len(recent) == 0 {
			a.empty(T("Play a song to see it here."), a.emptySearch("home-empty-search"))
		}
	})
}

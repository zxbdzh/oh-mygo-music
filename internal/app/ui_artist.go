package app

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// artistLinks shows a track's artists as its credits read, each a link to
// their page in color, brightening to hover under the pointer, and then,
// with album, a link to its album, as far as the source has these pages. An
// artist credited by name alone is plain text. An episode's host and show, in
// its artists' and album's place, link to the show's page.
func (a *app) artistLinks(tr *music.Track, color, hover style.Color, album ...bool) ui.Element {
	return a.artistCredits(tr, color, hover, nil, true, album...)
}

// artistCredits 是 artistLinks 的带标记版本：words 里的词在艺人和专辑名里标出来。
func (a *app) artistCredits(tr *music.Track, color, hover style.Color, words []string, interactive bool, album ...bool) ui.Element {
	lib := a.trackLib(tr)
	show := route{page: pageShow, src: lib.id, id: tr.ShowID}
	links := interactive && tr.ShowID != "" && lib.can("show")
	return ui.RichText(func() {
		for i, ar := range tr.Artists {
			if i > 0 {
				ui.Text(", ")
			}
			switch {
			case links:
				a.link(ar.Name, color, hover, show, words)
			case interactive && ar.ID != "" && lib.can("artist"):
				a.link(ar.Name, color, hover, route{page: pageArtist, src: lib.id, id: ar.ID}, words)
			default:
				a.markedText(ar.Name, words)
			}
		}
		if len(album) > 0 && album[0] && tr.Album.Name != "" {
			if len(tr.Artists) > 0 {
				ui.Text(" — ")
			}
			switch {
			case links:
				a.link(tr.Album.Name, color, hover, show, words)
			case interactive && tr.Album.ID != "" && lib.can("album"):
				a.link(tr.Album.Name, color, hover, route{page: pageAlbum, src: lib.id, id: tr.Album.ID}, words)
			default:
				a.markedText(tr.Album.Name, words)
			}
		}
	}).Style(style.TextColor(color))
}

// link is text in a RichText that opens a page.
func (a *app) link(text string, color, hover style.Color, r route, words []string) {
	if runs := markRuns(text, words, a.pal.accent.Alpha(0.22)); runs != nil {
		// 命中的片段带着标记仍是链接，键盘和读屏照常能到达。
		ui.Spans(runs).Style(style.TextColor(color), style.Hover(style.TextColor(hover))).Focusable().Role(ui.RoleLink).
			OnClick(func() { a.openPage(r) })
		return
	}
	link := ui.Link(text, "").Style(style.TextColor(color))
	link.Style(style.Hover(style.TextColor(hover)))
	// Once built: a song's row is in a list, which a new page resets.
	link.OnClick(func() { a.openPage(r) })
}

// openPage opens a page in the main window, from wherever a link to it
// shows: over Now Playing, which closes, or the notch.
func (a *app) openPage(r route) {
	a.open(r)
	a.showMain()
	a.redraw()
}

// openArtist opens an artist's page in the main window.
func (a *app) openArtist(src, id string) { a.openPage(route{page: pageArtist, src: src, id: id}) }

// artistData is what the app has of an artist: who they are, with their songs
// and albums.
type artistData struct {
	page      *music.ArtistPage
	loading   bool
	err       string
	following bool // a follow or unfollow is on its way
	tab       int  // what their page lists: artistSongs or artistAlbums
}

// What an artist's page lists.
const (
	artistSongs = iota
	artistAlbums
)

func (a *app) loadArtist(lib *library, id string) {
	d := lib.artists[id]
	if d == nil {
		d = &artistData{}
		lib.artists[id] = d
	}
	if d.page != nil || d.loading {
		return
	}
	d.loading, d.err = true, ""
	epoch := lib.pageEpoch
	go func() {
		ar, err := answered(lib.src.Artist(id))
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) || lib.artists[id] != d {
				return
			}
			defer bump(a.pageRev)
			d.loading = false
			if err != nil {
				d.err = a.problem(lib, err, T("Couldn't load this artist"), "Artist")
				return
			}
			a.sourceResult(lib, "Artist", nil)
			d.page = ar
		})
	}()
}

// toggleFollow follows an artist, or unfollows them, at once, going back if
// the source refuses. Signed out, it asks the listener to sign in.
func (a *app) toggleFollow(lib *library, d *artistData) {
	if d.page == nil || d.following {
		return
	}
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	ar := &d.page.Artist
	follow := !ar.Following
	ar.Following, d.following = follow, true
	bump(a.pageRev)
	id := ar.ID
	go func() {
		err := lib.src.FollowArtist(id, follow)
		a.post(func() {
			d.following = false
			if err != nil {
				ar.Following = !follow
				bump(a.pageRev)
				a.actionFailed(lib, err, T("That didn't work. Try again later."), "Follow Artist")
				return
			}
			a.sourceResult(lib, "Follow Artist", nil)
			// 成功只由按钮上的「已关注」状态说明，不再弹提示。
		})
	}()
}

// artistPage shows who an artist is over their songs or their albums.
func (a *app) artistPage() {
	id := a.route.id
	lib := a.library
	d := a.artists[id]
	if d == nil {
		a.loadArtist(lib, id)
		d = a.artists[id]
	}
	if d.page == nil {
		if !d.loading {
			a.centered(d.err, func() {
				a.loadArtist(lib, id)
				bump(a.pageRev)
			})
			return
		}
		s := a.pageShimmer()
		a.trackSkeleton(s, true, func() { a.artistHeaderSkeleton(s) })
		return
	}
	if a.restoreArtistTab {
		d.tab, a.restoreArtistTab = a.artistTab, false
	}
	defer func() {
		if a.artistTab >= 0 && a.artistTab != d.tab {
			// 显式切换内容从顶部开始；历史恢复则沿用对应列表或卡片的独立位置。
			a.pageScroll.ScrollTo(0, 0)
			if a.trackList != nil {
				a.trackList.ScrollTo(0, style.Start)
			}
		}
		a.artistTab = d.tab
	}()
	header := func() { a.artistHeader(d) }
	tab := d.tab
	switch {
	case len(d.page.Tracks) == 0:
		tab = artistAlbums
	case len(d.page.Albums) == 0:
		tab = artistSongs
	}
	if tab == artistAlbums {
		a.scrollPage(func() {
			header()
			a.albumGrid(d.page.Albums)
			if len(d.page.Albums) == 0 {
				a.empty(T("No albums"))
			}
			if rows := a.resourceSectionRows(d.page.Sections); len(rows) != 0 {
				ui.Column().Key("artist-sections").Style(style.Margin(28, 0, 0, 0)).Children(func() {
					for _, row := range rows {
						row()
					}
				})
			}
		})
		return
	}
	// 没有专辑时只显示歌曲列表，推荐仍需有可达的入口。
	if len(d.page.Albums) == 0 {
		a.trackRows(d.page.Tracks, true, header, a.resourceSectionRows(d.page.Sections)...)
		return
	}
	a.trackRows(d.page.Tracks, true, header)
}

// scrollPage scrolls a page of cards and rows, inset as one of tracks is:
// a tab of a page that lists tracks puts its header in the same place.
func (a *app) scrollPage(content func()) {
	a.rowKeys = trackRowKeys{}
	top, bottom := a.insets()
	ui.ScrollView().Key(a.route).TrackScroll(a.pageScroll).Style(style.Grow(1), a.pagePadding(top+pageGap, pagePad-12, bottom+32)).ScrollbarInsets(style.Pad(top, 0, bottom, 0)).Children(content)
}

// emptyAction 是空态里的恢复入口：图标、文案和点击后要做的事。
type emptyAction struct {
	icon  *ui.SVG
	label string
	key   string
	click func()
}

// emptySearch 是「去搜索歌曲」这个入口，几个空态共用。
func (a *app) emptySearch(key string) emptyAction {
	return emptyAction{icon: iconSearch, label: T("Search Songs"), key: key, click: func() { a.searchBox.Focus() }}
}

// empty 画空态：图标、说明和可选的恢复入口。只留一行灰字时用户不知道下一步能做什么。
func (a *app) empty(msg string, actions ...emptyAction) {
	p := a.pal
	ui.Column().Style(style.Gap(12), style.Padding(40, 0), style.AlignSelf(style.Center), style.Align(style.Center)).Children(func() {
		ui.Icon(iconNote).Style(style.Width(30), style.Height(30), style.TextColor(p.faint))
		ui.Text(msg).Style(style.FontSize(13), style.TextColor(p.muted))
		for _, act := range actions {
			pillButton(act.icon, act.label, p.text.Alpha(0.08), p.text).Key(act.key).OnClick(act.click)
		}
	})
}

func (a *app) artistHeader(d *artistData) {
	p := a.collectionPalette()
	ar := &d.page.Artist
	songs := d.page.Tracks
	lib := a.library
	size := collectionArtSize
	ui.Row().Style(style.Gap(16), style.Align(style.Center), style.Padding(12, 16), style.When(compactCollection, style.PaddingY(6)), style.Radius(16), style.TextColor(p.text), style.Background(a.detailColor(ar.ImageURL)), hoverColor120).Children(func() {
		ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(999), style.Shadow(style.BoxShadow{Y: 9, Blur: 24, Spread: -6, Color: p.cardShade})).Children(func() {
			a.coverFillWith(ar.ImageURL, 600, 999, iconUser)
		})
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(3)).Children(func() {
			ui.Text(lib.name()+" · "+T("Artist")).Style(style.FontSize(12), style.TextColor(p.muted), style.FontWeight(600), style.SingleLine(true))
			ui.Text(ar.Name).Style(style.Font(titleFont), style.FontSize(func() float32 { return min(30, max(26, size()*.21+5)) }), style.FontWeight(600), style.LetterSpacing(-0.6), style.SingleLine(true)).TooltipTruncated()
			var meta []string
			if len(songs) > 0 {
				meta = append(meta, i18n.Songs(len(songs)))
			}
			if n := len(d.page.Albums); n == 1 {
				meta = append(meta, T("1 album"))
			} else if n > 1 {
				meta = append(meta, Tf("%d albums", n))
			}
			if len(meta) > 0 {
				ui.Text(strings.Join(meta, " · ")).Style(style.FontSize(13), style.TextColor(p.muted))
			}
			ui.DynamicOn(compactCollection, func(bool) {
				ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(6), style.MarginTop(4)).Children(func() {
					if len(songs) > 0 {
						a.playButtons(songs)
					}
					if a.can("followArtist") {
						icon, label := iconPlus, T("Follow")
						if ar.Following {
							icon, label = iconCheck, T("Following")
						}
						capsuleButton(icon, label, p.text.Alpha(.12), p.text).Style(style.Hover(style.Background(p.text.Alpha(.2)))).Key("follow").OnClick(func() {
							a.toggleFollow(lib, d)
						})
					}
				})
			})
		})
	})
	title := T("Songs")
	if d.tab == artistAlbums || len(songs) == 0 {
		title = T("Albums")
	}
	// 矮窗让页头和分区间距先收紧，第五首仍完整留在底栏渐隐区上方。
	ui.Row().Style(style.Align(style.Center), style.Margin(16, 0, 8, 0), style.When(compactCollection, style.Margin(10, 0, 6, 0))).Children(func() {
		ui.Text(title).Style(style.FontSize(19), style.FontWeight(600), style.LetterSpacing(-0.3))
		ui.Spacer()
		if len(songs) > 0 && len(d.page.Albums) > 0 {
			a.browseTabs(&d.tab, func(i int) {
				d.tab = i
				bump(a.pageRev)
			}, T("Songs"), T("Albums")).Key("tab")
		}
	})
}

func (a *app) artistHeaderSkeleton(s shimmer) {
	ui.Row().Style(style.Gap(16), style.Align(style.Center), style.Padding(12, 16), style.When(compactCollection, style.PaddingY(6))).Children(func() {
		s.bone(999).Style(style.Width(collectionArtSize), style.Height(collectionArtSize))
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(func() {
			s.text(12, 1.3).Style(style.Width(24))
			s.text(30, 1.2).Style(style.Width(style.Percent(32)))
			s.text(13, 1.3).Style(style.Width(160))
			ui.Row().Style(style.Gap(10), style.MarginTop(4)).Children(func() {
				s.bone(18).Style(style.Width(92), style.Height(36))
				s.bone(18).Style(style.Width(120), style.Height(36))
			})
		})
	})
	a.section(T("Songs"))
}

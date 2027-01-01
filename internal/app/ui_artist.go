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
				link := a.link(ar.Name, color, hover, route{page: pageArtist, src: lib.id, id: ar.ID}, words)
				a.artistHint(link, lib, ar)
			default:
				name := a.markedText(ar.Name, words)
				if interactive && tr.ShowID == "" {
					a.artistHint(name, lib, ar)
				}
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
				link := a.link(tr.Album.Name, color, hover, route{page: pageAlbum, src: lib.id, id: tr.Album.ID}, words)
				a.albumHint(link, lib, tr.Album)
			default:
				a.markedText(tr.Album.Name, words)
			}
		}
	}).Style(style.TextColor(color))
}

// link is text in a RichText that opens a page.
func (a *app) link(text string, color, hover style.Color, r route, words []string) ui.Element {
	var link ui.Element
	if runs := markRuns(text, words, a.pal.accent.Alpha(0.22)); runs != nil {
		// 命中的片段带着标记仍是链接，键盘和读屏照常能到达。
		link = ui.Spans(runs).Focusable().Role(ui.RoleLink)
	} else {
		link = ui.Link(text, "")
	}
	return link.Style(style.TextColor(color), style.Hover(style.TextColor(hover))).OnClick(func() { a.openPage(r) })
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
	// 概览里合作人的头像：按 ID 记补查到的地址（空串是查过但没有），一次只查一位，失败即停。
	partnerAvatars map[string]string
	avatarBusy     bool
	avatarStop     bool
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
	// 歌手页不再分出左栏面板：视觉区、概览和列表同在一列，内容占满宽度。
	tab := d.tab
	switch {
	case len(d.page.Tracks) == 0:
		tab = artistAlbums
	case len(d.page.Albums) == 0:
		tab = artistSongs
	}
	// 歌曲与专辑的切换：宽窗留在页头下方，窄窗并入视觉区，省下一整行。
	tabs := func() {
		if len(d.page.Tracks) > 0 && len(d.page.Albums) > 0 {
			a.browseTabs(&d.tab, func(i int) {
				d.tab = i
				bump(a.pageRev)
			}, T("Songs"), T("Albums")).Key("tab")
		}
	}
	header := func() {
		a.artistHeader(d, tabs)
		// 概览只在歌曲页给一次，专辑页不再重复热门和最新发行。
		if tab != artistAlbums {
			a.artistShowcase(d)
		}
		ui.Show(func() bool { return !compactCollection() }, func() {
			if len(d.page.Tracks) > 0 && len(d.page.Albums) > 0 {
				ui.Box().Style(style.Margin(0, 12, 10, 12), style.AlignSelf(style.Start)).Children(tabs)
			} else if len(d.page.Tracks) > 0 {
				a.section(T("Songs")).Style(style.Margin(0, 12, 10, 12))
			}
		})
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

// artistHeader 是歌手页的视觉区：圆头像、名字、资料、简介和操作行。
// 头像按圆形裁切不拉伸；没有图时由 coverFillWith 画类别图标占位。
func (a *app) artistHeader(d *artistData, tabs func()) {
	p := a.pal
	ar := &d.page.Artist
	songs := d.page.Tracks
	lib := a.library
	info := func() {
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
			ui.Text(strings.Join(meta, " · ")).Style(a.collectionMetaStyle())
		}
	}
	actions := func() {
		// 窄窗只留播放键，星图和关注进同一行的图标位；宽窗播放和关注给文字，其余走图标。
		if compactCollection() {
			if len(songs) > 0 {
				a.playButtons(songs)
			}
			if ar.ID != "" || ar.Name != "" {
				iconButton(iconCollab, 16, p.muted, T("Collaborations")).Key("collaborations").OnClick(func() {
					a.openCollaborations(lib, *ar, nil)
				})
			}
			if a.can("followArtist") {
				icon, label := iconPlus, T("Follow")
				if ar.Following {
					icon, label = iconCheck, T("Following")
				}
				iconButton(icon, 16, p.muted, label).Key("follow").OnClick(func() {
					a.toggleFollow(lib, d)
				})
			}
			return
		}
		if len(songs) > 0 {
			a.playButtons(songs)
		}
		if ar.ID != "" || ar.Name != "" {
			// 星图入口只留这一处，合作人那一行只作展示。
			// 宽窗主操作是播放和关注，星图入口弱化成图标。
			iconButton(iconCollab, 16, p.muted, T("Collaborations")).Key("collaborations").OnClick(func() {
				a.openCollaborations(lib, *ar, nil)
			})
		}
		if a.can("followArtist") {
			icon, label := iconPlus, T("Follow")
			if ar.Following {
				icon, label = iconCheck, T("Following")
			}
			// 宽窗关注与播放同排，用文字胶囊；可访问名称和点击回调都留在按钮上。
			pillButton(icon, label, style.Transparent, p.muted).Style(style.Padding(0, 10)).Key("follow").Label(label).OnClick(func() {
				a.toggleFollow(lib, d)
			})
		}
	}
	// 窄窗收紧头像和留白，列表里至少五首完整曲目可见。
	size := func() float32 {
		if compactCollection() {
			return 64
		}
		// 宽窗头像落在参考稿的 130–148 区间，窗口再大也不继续放大。
		return min(148, max(130, collectionArtSize()))
	}
	// 高度不够时收紧视觉区下方的留白，正文首屏才有完整曲目。
	ui.Box().Key("artist-hero").Style(style.Margin(0, 12, 8, 12), style.Radius(12), style.Overflow(style.Clip)).Children(func() {
		// 宽窗用中性底；窄窗才铺封面氛围。写成响应式 Show，缩放时与整栏一起重建。
		ui.Show(compactCollection, func() { a.collectionWash(ar.ImageURL) })
		ui.Row().Style(style.Gap(16), style.Align(style.Center), style.Padding(func() style.Edges {
			// 高度不够时收紧视觉区的上下留白，正文首屏才有完整曲目。
			if compactCollection() || artistShowcaseTier() > 0 {
				return style.Pad(8)
			}
			return style.Pad(12)
		})).Children(func() {
			ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(999), a.coverShadow(ar.ImageURL)).Children(func() {
				a.coverFillWith(ar.ImageURL, 600, 999, iconUser)
			})
			title := func() {
				ui.Dynamic(func() {
					// 宽窗大标题 42–52，随头像大小自适应；窄窗沿用原来的收紧字号。
					titleSize := min(30, max(26, size()*.21+5))
					if !compactCollection() {
						titleSize = min(52, max(42, size()*.32))
					}
					ui.Text(ar.Name).Style(collectionTitleStyle(titleSize), style.SingleLine(true)).TooltipTruncated()
				})
			}
			// 跨过窄窗断点时整栏重建：窄窗把名字、操作和歌曲/专辑切换压进两行，列表里留出五首完整曲目。
			ui.DynamicOn(compactCollection, func(compact bool) {
				ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(3)).Children(func() {
					if compact {
						ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.Box().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(title)
							ui.Row().Style(style.NoShrink(true), style.Gap(2), style.Align(style.Center)).Children(actions)
						})
						ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.Box().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(info)
							ui.Box().Style(style.NoShrink(true)).Children(tabs)
						})
						return
					}
					ui.Row().Style(style.Gap(20), style.Align(style.Center)).Children(func() {
						ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(3)).Children(func() {
							ui.Text(lib.name() + " · " + T("Artist")).Style(a.collectionKindStyle())
							title()
							info()
							if bio := artistBio(d); bio != "" {
								// 高度不够时简介只留一行，给正文让位。
								ui.Show(func() bool { return artistShowcaseTier() == 0 }, func() {
									ui.Text(bio).Style(style.FontSize(13), style.TextColor(p.muted), style.MaxLines(2)).TooltipTruncated()
								}, func() {
									ui.Text(bio).Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
								})
							}
						})
						// 主按钮右置；动作行限宽靠右，窄到放不下才换行兜底。
						ui.Row().Style(style.MaxWidth(420), style.NoShrink(true), style.Gap(6), style.Align(style.Center), style.Justify(style.End), style.Wrap(true)).Children(actions)
					})
				})
			})
		})
	})
}

func (a *app) artistHeaderSkeleton(s shimmer) {
	ui.Row().Style(style.Gap(16), style.Align(style.Center), style.Padding(12, 16), style.When(compactCollection, style.PaddingY(6))).Children(func() {
		s.bone(10).Style(style.Width(collectionArtSize), style.Height(collectionArtSize))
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

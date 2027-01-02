package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// albumData is what the app has of an album.
type albumData struct {
	album    *music.AlbumPage
	loading  bool
	saving   bool
	err      string
	loadedAt time.Time
}

func (a *app) loadAlbum(lib *library, id string) {
	d := lib.albums[id]
	if d == nil {
		d = &albumData{}
		lib.albums[id] = d
	}
	if d.loading || d.saving || d.album != nil && (d.loadedAt.IsZero() || time.Since(d.loadedAt) <= listsFresh) {
		return
	}
	d.loading, d.err = true, ""
	epoch := lib.pageEpoch
	rev := lib.savedAlbumsRev
	go func() {
		al, err := answered(lib.src.Album(id))
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) || lib.albums[id] != d {
				return
			}
			defer bump(a.pageRev)
			d.loading = false
			if d.saving || rev != lib.savedAlbumsRev && d.album != nil {
				return
			}
			if err != nil {
				d.err = a.problem(lib, err, T("Couldn't load this album"), "Album")
				return
			}
			a.sourceResult(lib, "Album", nil)
			d.album = al
			d.loadedAt = time.Now()
		})
	}()
}

func (a *app) albumPage() {
	id := a.route.id
	lib := a.library
	d := a.albums[id]
	if d == nil {
		a.loadAlbum(lib, id)
		d = a.albums[id]
	}
	if d.album == nil {
		if !d.loading {
			a.centered(d.err, func() { a.loadAlbum(lib, id) })
			return
		}
		s := a.pageShimmer()
		a.trackSkeleton(s, false, func() { a.playlistHeaderSkeleton(s) })
		return
	}
	// 背景是整页内容的非交互底层：通栏铺在左信息栏和右曲目之下，顶部最浓、向下多段渐隐到透明。
	url := d.album.Album.ImageURL
	ui.Column().Style(style.Position(style.Relative), style.Grow(1), style.MinHeight(0)).Children(func() {
		if a.settings.CoverBackdrop && url != "" {
			ui.DynamicOn(func() *artwork { return a.art.watch(sized(url, 600), false) }, func(art *artwork) {
				if art == nil || art.failed {
					return
				}
				ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
					if r.W <= 0 || r.H <= 0 {
						return
					}
					p.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
						{Color: art.tint.Alpha(.34), At: 0},
						{Color: art.tint.Alpha(.2), At: .28},
						{Color: art.tint.Alpha(.08), At: .58},
						{Color: art.tint.Alpha(.02), At: .82},
						{Color: style.Transparent, At: 1},
					}}, 0)
				})
			})
		}
		sections := []func(){}
		if credits := a.albumCreditsSection(d); credits != nil {
			sections = append(sections, credits)
		}
		a.collectionRows(func() []music.Track { return d.album.Tracks }, func(tracks []music.Track, split bool) {
			a.albumHeader(d, tracks, split)
		}, sections...)
	})
}

// albumHeader 是专辑页的专属构图：完整方封面、作品名与发行信息；背景由 albumPage 整页铺底。
func (a *app) albumHeader(d *albumData, tracks []music.Track, split bool) {
	p := a.pal
	al := &d.album.Album
	url := al.ImageURL
	info := func() {
		if len(al.Artists) > 0 {
			ui.RichText(func() {
				for i, ar := range al.Artists {
					if i > 0 {
						ui.Text(", ")
					}
					if ar.ID != "" && a.can("artist") {
						link := a.link(ar.Name, p.text, p.muted, route{page: pageArtist, id: ar.ID}, nil)
						a.artistHint(link, a.library, ar)
					} else {
						ui.Text(ar.Name)
					}
				}
			}).Style(style.FontSize(14), style.FontWeight(600), style.MaxLines(2)).Tooltip(artistNames(al.Artists))
		}
		// 发行日期和「曲数 · 时长」各是一整块：窄分栏里日期单独一行，数字和单位不拆开。
		parts := []string{i18n.Songs(len(d.album.Tracks))}
		if duration := detailDuration(len(d.album.Tracks), d.album.Tracks); duration != "" {
			parts = append(parts, duration)
		}
		stats := strings.Join(parts, " · ")
		if al.Released == "" {
			ui.Text(stats).Style(a.collectionMetaStyle(), style.SingleLine(true)).TooltipTruncated()
			return
		}
		// 窄分栏：日期一行，曲数与完整时长一行；宽栏仍连成一行。
		ui.Show(func() bool { return split && detailPanelWidth() < albumMetaNarrow }, func() {
			ui.Text(al.Released).Style(a.collectionMetaStyle(), style.SingleLine(true)).TooltipTruncated()
			ui.Text(stats).Style(a.collectionMetaStyle(), style.SingleLine(true)).TooltipTruncated()
		}, func() {
			ui.Text(al.Released+" · "+stats).Style(a.collectionMetaStyle(), style.SingleLine(true)).TooltipTruncated()
		})
	}
	actions := func() {
		a.playButtons(tracks)
		if len(d.album.Tracks) > 0 && !a.trackSelectActive() {
			// 搜索和排序只影响当前视图，分享始终取原始专辑顺序。
			lib, page := a.library, d.album
			a.collectionAction(iconShareCard, T("Share Album")).Key("share-album").OnClick(func() { a.openAlbumShare(lib, page) })
		}
		a.resourceCommentsButton("album", al.ID, al.Name)
		if a.can("saveAlbum") {
			icon, label := iconPlus, TC("Save", "library")
			if al.Saved {
				icon, label = iconCheck, T("Saved")
			}
			a.collectionAction(icon, label).Key("save").OnClick(func() {
				a.toggleAlbumSaved(a.library, d)
			})
		}
	}
	kind := a.library.name() + " · " + T("Album")
	if split {
		top, bottom := a.insets()
		size := ui.Current().Size()
		// 封面始终是完整的正方形，占满左栏可用宽度；窗口太矮时由栏内滚动兜底，不压扁封面。
		width := func() float32 { return detailPanelWidth() }
		ui.Column().Style(style.Width(width), style.MaxHeight(func() float32 { return size.Get().Height - top - bottom - 2*pageGap }),
			style.AlignSelf(style.Start), style.NoShrink(true), style.Margin(top+pageGap, 0, bottom+pageGap, pagePad), style.TextColor(p.text)).Children(func() {
			ui.ScrollView().Style(style.Shrink(1), style.MinHeight(0)).Children(func() {
				// 背景已在整页底层通栏铺开，这里不再套染色盒；封面用满左栏宽度。
				ui.Column().Children(func() {
					art := ui.Box().Style(style.Width(width), style.AspectRatio(1), style.Radius(albumCoverRadius), a.coverShadow(url), style.Overflow(style.Clip))
					a.flyHeader(art, url, albumCoverRadius)
					art.Children(func() {
						zoom := ui.Box().Style(style.Grow(1))
						if !ui.Current().Preferences().ReduceMotion {
							zoom.Style(style.Hover(style.Scale(1.025)), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
						}
						zoom.Children(func() { a.coverFillWith(url, 600, albumCoverRadius, iconAlbum) })
					})
					ui.Text(kind).Style(a.collectionKindStyle(), style.Margin(16, 0, 5, 0)).TooltipTruncated()
					ui.Text(al.Name).Style(collectionTitleStyleDyn(func() float32 { return albumTitleSize(al.Name, width()) }), style.LineHeight(1.2), style.MaxLines(2)).TooltipTruncated()
					ui.Column().Style(style.MarginTop(8), style.Gap(5)).Children(info)
				})
			})
			collectionPanelActionRow(actions)
		})
		return
	}
	size, gap := playlistCoverLayout(ui.Untrack(compactCollection))
	ui.Row().Style(style.Gap(gap), style.Align(style.Center), style.Padding(6, 12, 8, 12)).Children(func() {
		cover := a.cover(url, 600, size, albumCoverRadius)
		a.flyHeader(cover, url, albumCoverRadius)
		cover.Style(style.NoShrink(true), a.coverShadow(url))
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(al.Name).Style(collectionTitleStyleDyn(func() float32 { return min(38, max(30, detailPanelWidth()*.1+18)) }), style.SingleLine(true)).TooltipTruncated()
			info()
			collectionActionRow(actions)
		})
	})
}

// albumTitleMinSize 是标题为保住年份区间能缩到的最小字号。
// 各平台的中文字体度量不同，Linux 下极窄的左栏要比 20 更小才放得下整段年份区间。
const albumTitleMinSize = 12

// albumTitleSize 按左栏宽度给标题定字号：年份区间被自动折行拆开时逐级缩小，
// 优先让整个区间留在同一行；到下限仍放不下就只保证单组数字完整，允许在连字符后断。
func albumTitleSize(name string, width float32) float32 {
	size := min(38, max(30, width*.1+18))
	for size > albumTitleMinSize && albumTitleSplitsYear(name, width, size) {
		size--
	}
	return size
}

// albumTitleSplitsYear 用 MyGo 自己的排版测量：按 width 折行后，是否有行边界
// 落在年份区间内（数字与数字之间，或数字与区间连字符之间）。
func albumTitleSplitsYear(name string, width, size float32) bool {
	lay := ui.ShapeText(name, collectionTitleStyle(size), width)
	digit := func(r rune) bool { return r >= '0' && r <= '9' }
	dash := func(r rune) bool { return r == '-' || r == '–' || r == '—' }
	for i := 1; i < len(lay.Lines); i++ {
		at := lay.Lines[i].Start
		if at <= 0 || at >= len(lay.Runes) {
			continue
		}
		before, after := lay.Runes[at-1], lay.Runes[at]
		if digit(before) && digit(after) || digit(before) && dash(after) || dash(before) && digit(after) {
			return true
		}
	}
	return false
}

// albumCoverRadius 是专辑封面的圆角：比歌单更方，接近作品原图的比例。
const albumCoverRadius = 9

// albumMetaNarrow 是分栏左栏放不下「日期 · 曲数 · 时长」一行的宽度；窄于它时日期单独一行。
const albumMetaNarrow = 240

// toggleAlbumSaved saves an album or lets it go, at once in the app and then
// with its source, going back if it refuses.
func (a *app) toggleAlbumSaved(lib *library, d *albumData) {
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	if d.saving {
		return
	}
	al := &d.album.Album
	save := !al.Saved
	al.Saved, d.saving = save, true
	id := al.ID
	epoch := lib.pageEpoch
	bump(a.pageRev)
	go func() {
		err := lib.src.SaveAlbum(id, save)
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) || lib.albums[id] != d {
				return
			}
			defer bump(a.pageRev)
			d.saving = false
			if err != nil {
				al.Saved = !save
				a.actionFailed(lib, err, T("That didn't work. Try again later."), "Save Album")
				return
			}
			a.sourceResult(lib, "Save Album", nil)
			// Their page lists it, or doesn't, once it loads anew.
			d.loadedAt = time.Now()
			lib.savedAlbumsRev++
			lib.savedAlbums, lib.savedAlbumsPaged = nil, paged{}

			lib.homeAlbums, lib.homeAlbumsAt = nil, time.Time{}
			if a.route.page == pageSavedAlbums && a.route.src == lib.id {
				a.loadSavedAlbums(lib)
			}
		})
	}()
}

// loadSavedAlbums loads the next page of the albums the listener saved.
func (a *app) loadSavedAlbums(lib *library) {
	a.fetchSavedAlbums(lib, len(lib.savedAlbums))
}

// 重新进入收藏页时从第一页更新，失败仍保留上次加载的内容。
func (a *app) fetchSavedAlbums(lib *library, offset int) {
	if lib.savedAlbumsPaged.loading {
		return
	}
	lib.savedAlbumsPaged.loading, lib.savedAlbumsPaged.err = true, ""
	epoch := lib.pageEpoch
	rev := lib.savedAlbumsRev
	go func() {
		page, err := answered(lib.src.SavedAlbums(offset))
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) || lib.savedAlbumsRev != rev {
				return
			}
			defer bump(a.pageRev)
			lib.savedAlbumsPaged.loading = false
			if err != nil {
				lib.savedAlbumsPaged.err = a.problem(lib, err, T("Couldn't load your albums"), "Saved Albums")
				return
			}
			a.sourceResult(lib, "Saved Albums", nil)
			if offset == 0 {
				lib.savedAlbumsAt = time.Now()
				lib.savedAlbums = nil
				lib.homeAlbums, lib.homeAlbumsAt = page.Albums, lib.savedAlbumsAt
				lib.savedAlbumsRev++
			}
			lib.savedAlbums = append(lib.savedAlbums, page.Albums...)
			lib.savedAlbumsPaged.loaded, lib.savedAlbumsPaged.more = true, page.More && len(page.Albums) > 0
			// 分页没取完，只能确认本页已收藏的专辑，不能推断其余的已取消。
			for _, album := range page.Albums {
				if d := lib.albums[album.ID]; d != nil && d.album != nil && !d.saving {
					d.album.Album.Saved = true
				}
			}
			if !lib.savedAlbumsPaged.more {
				saved := make(map[string]bool, len(lib.savedAlbums))
				for _, album := range lib.savedAlbums {
					saved[album.ID] = true
				}
				for id, d := range lib.albums {
					if d.album != nil && !d.saving {
						d.album.Album.Saved = saved[id]
					}
				}
			}
		})
	}()
}

// savedAlbumsPage lists the albums the listener saved.
func (a *app) savedAlbumsPage() {
	lib := a.library
	a.scrollPage(func() {
		ui.Box().Style(style.Padding(0, 12, 0, 12)).Children(func() { a.heading(a.builtinTitle("savedAlbums"), "") })
		ui.Box().Style(style.Padding(0, 12, 0, 12)).Children(func() {
			if len(lib.savedAlbums) > 0 {
				q := ensureSignal(&lib.albumFilter)
				a.shelfTools(q, T("Filter loaded albums"), func() { a.recordSwitcher(&lib.savedRecords, T("Album grid")) })
				ui.Dynamic(func() { a.savedRecordViews(lib) })
			}
		})
		a.pageFoot(func() paged { return lib.savedAlbumsPaged }, func() { a.loadSavedAlbums(lib) })
		if lib.savedAlbumsPaged.loaded && len(lib.savedAlbums) == 0 {
			a.empty(T("Albums you save will show here"), a.emptySearch("albums-empty-search"))
		}
	})
}

// albumGrid shows albums as cards, each opening its page.
func (a *app) albumGrid(albums []music.Album) {
	ui.Box().Style(a.cardGrid(len(albums), 192), style.GapX(20), style.GapY(28)).Children(func() {
		for i := range albums {
			a.albumCard(&albums[i])
		}
	})
}

// artistNames joins the names of an album's artists.
func artistNames(artists []music.Artist) string {
	names := make([]string, len(artists))
	for i, ar := range artists {
		names[i] = ar.Name
	}
	return strings.Join(names, ", ")
}

// 专辑与歌单共享封面交互，标题允许两行。
func (a *app) albumCard(al *music.Album) {
	p := a.pal
	var art ui.Element
	card := a.coverTile(al.ImageURL, iconAlbum, 8, nil, func(got ui.Element) {
		art = got
		a.flyCard(got, route{page: pageAlbum, id: al.ID}, al.ImageURL)
	}).Label(al.Name)
	a.albumHint(card, a.library, *al)
	card.Children(func() {
		ui.Text(al.Name).Style(style.FontSize(14), style.FontWeight(600), style.MaxLines(2), style.LineHeight(1.35)).TooltipTruncated()
		var meta []string
		if a.route.page != pageArtist && len(al.Artists) > 0 {
			meta = append(meta, artistNames(al.Artists))
		}
		if len(al.Released) >= 4 {
			meta = append(meta, al.Released[:4])
		}
		if len(meta) > 0 {
			ui.Text(strings.Join(meta, " · ")).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Margin(-6, 0, 0, 0)).TooltipTruncated()
		}
	})
	card.OnClick(func() {
		if a.can("album") {
			r := route{page: pageAlbum, id: al.ID}
			a.flyFrom(art, al.ImageURL, r, a.albums[al.ID] != nil && a.albums[al.ID].album != nil)
			a.open(r)
		}
	})
}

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
	a.collectionRows(func() []music.Track { return d.album.Tracks }, func(tracks []music.Track, split bool) {
		a.albumHeader(d, tracks, split)
	})
}

func (a *app) albumHeader(d *albumData, tracks []music.Track, split bool) {
	p := a.pal
	al := &d.album.Album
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
		meta := []string{i18n.Songs(len(d.album.Tracks))}
		if al.Released != "" {
			meta = append([]string{al.Released}, meta...)
		}
		if duration := detailDuration(len(d.album.Tracks), d.album.Tracks); duration != "" {
			meta = append(meta, duration)
		}
		ui.Text(strings.Join(meta, " · ")).Style(style.FontSize(13), style.TextColor(p.muted), style.MaxLines(2))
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
	if split {
		a.detailPanel(al.ImageURL, a.library.name()+" · "+T("Album"), al.Name, info, actions)
		return
	}
	size, gap := playlistCoverLayout(ui.Untrack(compactCollection))
	ui.Row().Style(style.Gap(gap), style.Align(style.Center), style.PaddingY(6), style.Margin(0, 12, 8, 12)).Children(func() {
		cover := a.cover(al.ImageURL, 600, size, 9)
		a.flyHeader(cover, al.ImageURL, 9)
		cover.Style(style.NoShrink(true), a.coverShadow(al.ImageURL))
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(al.Name).Style(style.Font(titleFont), style.FontSize(26), style.FontWeight(600), style.LetterSpacing(-0.4), style.SingleLine(true)).TooltipTruncated()
			info()
			ui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center), style.MarginTop(2)).Children(actions)
		})
	})
}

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

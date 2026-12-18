package app

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// albumData is what the app has of an album.
type albumData struct {
	album   *music.AlbumPage
	loading bool
	saving  bool
	err     string
}

func (a *app) loadAlbum(lib *library, id string) {
	d := lib.albums[id]
	if d == nil {
		d = &albumData{}
		lib.albums[id] = d
	}
	if d.album != nil || d.loading {
		return
	}
	d.loading, d.err = true, ""
	epoch := lib.pageEpoch
	go func() {
		al, err := answered(lib.src.Album(id))
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) || lib.albums[id] != d {
				return
			}
			defer bump(a.pageRev)
			d.loading = false
			if err != nil {
				d.err = a.problem(lib, err, T("Couldn't load this album"), "Album")
				return
			}
			a.sourceResult(lib, "Album", nil)
			d.album = al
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
	a.detailPage(func() { a.albumHeader(d, true) }, func(split bool) {
		a.trackRows(d.album.Tracks, false, func() {
			if !split {
				a.albumHeader(d, false)
			}
		})
	})
}

func (a *app) albumHeader(d *albumData, split bool) {
	p := a.collectionPalette()
	al := &d.album.Album
	tracks := d.album.Tracks
	info := func() {
		if len(al.Artists) > 0 {
			ui.RichText(func() {
				for i, ar := range al.Artists {
					if i > 0 {
						ui.Text(", ")
					}
					if ar.ID != "" && a.can("artist") {
						a.link(ar.Name, p.text, p.muted, route{page: pageArtist, id: ar.ID})
					} else {
						ui.Text(ar.Name)
					}
				}
			}).Style(style.FontSize(14), style.FontWeight(600), style.MaxLines(2)).Tooltip(artistNames(al.Artists))
		}
		meta := []string{i18n.Songs(len(tracks))}
		if al.Released != "" {
			meta = append([]string{al.Released}, meta...)
		}
		if duration := detailDuration(len(tracks), tracks); duration != "" {
			meta = append(meta, duration)
		}
		ui.Text(strings.Join(meta, " · ")).Style(style.FontSize(13), style.TextColor(p.muted), style.MaxLines(2))
	}
	actions := func() {
		a.playButtons(tracks)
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
	ui.Row().Style(style.Gap(gap), style.Align(style.Center), style.Padding(8, 14), style.Margin(0, 12, 6, 12),
		style.Radius(16), style.TextColor(p.text), style.Background(a.detailColor(al.ImageURL)), hoverColor120).Children(func() {
		a.cover(al.ImageURL, 600, size, 9).Style(style.NoShrink(true), style.Shadow(style.BoxShadow{Y: 6, Blur: 16, Spread: -4, Color: p.cardShade}))
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(al.Name).Style(style.FontSize(24), style.FontWeight(700), style.LetterSpacing(-0.4), style.SingleLine(true)).TooltipTruncated()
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
	go func() {
		err := lib.src.SaveAlbum(id, save)
		a.post(func() {
			d.saving = false
			if err != nil {
				al.Saved = !save
				a.actionFailed(lib, err, T("That didn't work. Try again later."), "Save Album")
				return
			}
			a.sourceResult(lib, "Save Album", nil)
			// Their page lists it, or doesn't, once it loads anew.
			lib.savedAlbums, lib.savedAlbumsPaged = nil, paged{}

			lib.homeAlbums, lib.homeAlbumsTried = nil, false
			if a.route.page == pageSavedAlbums && a.route.src == lib.id {
				a.loadSavedAlbums(lib)
			}
		})
	}()
}

// loadSavedAlbums loads the next page of the albums the listener saved.
func (a *app) loadSavedAlbums(lib *library) {
	if lib.savedAlbumsPaged.loading {
		return
	}
	lib.savedAlbumsPaged.loading, lib.savedAlbumsPaged.err = true, ""
	offset := len(lib.savedAlbums)
	epoch := lib.pageEpoch
	go func() {
		page, err := answered(lib.src.SavedAlbums(offset))
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) {
				return
			}
			defer bump(a.pageRev)
			lib.savedAlbumsPaged.loading = false
			if err != nil {
				lib.savedAlbumsPaged.err = a.problem(lib, err, T("Couldn't load your albums"), "Saved Albums")
				return
			}
			a.sourceResult(lib, "Saved Albums", nil)
			lib.savedAlbums = append(lib.savedAlbums, page.Albums...)
			lib.savedAlbumsPaged.loaded, lib.savedAlbumsPaged.more = true, page.More && len(page.Albums) > 0
		})
	}()
}

// savedAlbumsPage lists the albums the listener saved.
func (a *app) savedAlbumsPage() {
	lib := a.library
	a.scrollPage(func() {
		ui.Box().Style(style.Padding(0, 12, 0, 12)).Children(func() { a.heading(a.builtinTitle("savedAlbums"), "") })
		ui.Box().Style(style.Padding(0, 12, 0, 12)).Children(func() {
			ui.Dynamic(func() { a.savedRecordViews(lib) })
		})
		a.pageFoot(func() paged { return lib.savedAlbumsPaged }, func() { a.loadSavedAlbums(lib) })
		if lib.savedAlbumsPaged.loaded && len(lib.savedAlbums) == 0 {
			a.empty(T("Albums you save will show here"))
		}
	})
}

// albumGrid shows albums as cards, each opening its page.
func (a *app) albumGrid(albums []music.Album) {
	ui.Box().Style(a.cardGrid(len(albums), 156), style.GapX(20), style.GapY(28)).Children(func() {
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

// albumCard is an album's cover, lifting under the pointer, over its name
// and the year it came out.
func (a *app) albumCard(al *music.Album) {
	p := a.pal
	card := ui.ButtonBase().Style(style.Direction(style.Vertical), style.Gap(10), style.Align(style.Stretch)).FocusRing(false).Label(al.Name)
	hovered := ui.NewSignal(false)
	card.OnHover(hovered.Set)
	card.Children(func() {
		art := ui.Box().Style(style.AspectRatio(1), style.Radius(10))
		art.Style(style.Y(func() float32 { return -3 * b2f(hovered.Get()) }), style.Shadow(func() style.BoxShadow {
			if hovered.Get() {
				return style.BoxShadow{Y: 12, Blur: 28, Spread: -6, Color: p.cardShade}
			}
			return style.BoxShadow{Y: 2, Blur: 8, Spread: -2, Color: p.cardShade}
		}), ui.Animate(&ui.Transition{Pose: true, Shadow: true, Animation: ui.Snappy}))
		art.Children(func() { a.coverFill(al.ImageURL, 400, 10) })
		ui.Text(al.Name).Style(style.FontSize(13), style.FontWeight(500), style.MaxLines(2), style.LineHeight(1.35))
		var meta []string
		if a.route.page != pageArtist && len(al.Artists) > 0 {
			meta = append(meta, artistNames(al.Artists))
		}
		if len(al.Released) >= 4 {
			meta = append(meta, al.Released[:4])
		}
		ui.Text(strings.Join(meta, " · ")).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Margin(-6, 0, 0, 0))
	})
	card.OnClick(func() {
		if a.can("album") {
			a.open(route{page: pageAlbum, id: al.ID})
		}
	})
}

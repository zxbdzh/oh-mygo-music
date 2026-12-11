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
	a.trackRows(d.album.Tracks, false, func() { a.albumHeader(d) })
}

func (a *app) albumHeader(d *albumData) {
	c := ui.Current()
	p := a.pal
	al := &d.album.Album
	tracks := d.album.Tracks
	ui.Row().Style(style.Gap(28), style.Align(style.End), style.Padding(0, 0, 26, 0)).Children(func() {
		// TODO(mygo 1.0): .Shadow(p.cardShade) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(212), style.Height(212), style.Radius(14), style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade})).Children(func() {
			a.coverFill(al.ImageURL, 600, 14)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Album")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.accent))
			ui.Text(al.Name).Style(style.FontSize(30), style.FontWeight(800), style.LetterSpacing(-0.6), style.MaxLines(2), style.LineHeight(1.2))
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.RichText(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i, ar := range al.Artists {
					if i > 0 {
						ui.Text(", ")
					}
					if ar.ID != "" && a.can("artist") {
						// TODO(mygo 1.0): link no longer takes a context: give the key to the element it makes with .Key
						a.link(ar.Name, p.muted, p.text, route{page: pageArtist, id: ar.ID})
					} else {
						ui.Text(ar.Name)
					}
				}
				meta := []string{i18n.Songs(len(tracks))}
				if al.Released != "" {
					meta = append([]string{al.Released}, meta...)
				}
				sep := ""
				if len(al.Artists) > 0 {
					sep = " · "
				}
				ui.Text(sep + strings.Join(meta, " · "))
			}).Style(style.FontSize(13), style.TextColor(p.muted))
			ui.Row().Style(style.Wrap(true), style.Gap(10), style.Margin(10, 0, 0, 0)).Children(func() {
				a.playButtons(tracks)
				a.resourceCommentsButton("album", al.ID, al.Name)
				if a.can("saveAlbum") {
					icon, label := iconPlus, TC("Save", "library")
					if al.Saved {
						icon, label = iconCheck, T("Saved")
					}
					// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
					pillButton(icon, label, p.hover.Over(p.bg), p.text).Key("save").OnClick(func() {
						a.toggleAlbumSaved(a.library, d)
					})
				}
			})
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
		ui.Box().Style(style.Padding(0, 12, 0, 12)).Children(func() { a.albumGrid(lib.savedAlbums) })
		a.pageFoot(&lib.savedAlbumsPaged, func() { a.loadSavedAlbums(lib) })
		if lib.savedAlbumsPaged.loaded && len(lib.savedAlbums) == 0 {
			a.empty(T("Albums you save will show here"))
		}
	})
}

// albumGrid shows albums as cards, each opening its page.
func (a *app) albumGrid(albums []music.Album) {
	// TODO(mygo 1.0): .Columns(a.columns(156)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(style.Columns(style.Repeat(a.columns(156), style.Fr(1))), style.GapX(20), style.GapY(28)).Children(func() {
		for i := range albums {
			// TODO(mygo 1.0): albumCard no longer takes a context: give the key to the element it makes with .Key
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
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hovered := card.Hovered()
	card.Children(func() {
		art := ui.Box().Style(style.AspectRatio(1), style.Radius(10))
		lift := style.Transform{}
		if hovered {
			lift = style.Transform{Y: -3}
			// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(…) in the element's Style, given a signal or a function of the state
			art.Style(style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 28, Spread: -6, Color: p.cardShade}))
		} else {
			// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(…) in the element's Style, given a signal or a function of the state
			art.Style(style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: -2, Color: p.cardShade}))
		}
		// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
		art.AnimatePose(lift, ui.Snappy)
		art.Children(func() { a.coverFill(al.ImageURL, 400, 10) })
		ui.Text(al.Name).Style(style.FontSize(13), style.FontWeight(500), style.MaxLines(2), style.LineHeight(1.35))
		var meta []string
		if a.route.page != pageArtist && len(al.Artists) > 0 {
			meta = append(meta, artistNames(al.Artists))
		}
		if len(al.Released) >= 4 {
			meta = append(meta, al.Released[:4])
		}
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(strings.Join(meta, " · ")).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Margin(-6, 0, 0, 0))
	})
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	if card.Clicked() && a.can("album") {
		a.open(route{page: pageAlbum, id: al.ID})
	}
}

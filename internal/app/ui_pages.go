package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

const pagePad = 40

// columns returns how many cards of at least min DIPs fit across the page.
func (a *app) columns(min float32) int {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, _ := sz.Width, sz.Height
	inner := w - sidebarWidth - 2*pagePad
	return max(2, int((inner+20)/(min+20)))
}

func (a *app) heading(title, sub string) {
	ui.Column().Style(style.Gap(4), style.Margin(0, 0, 18, 0)).Children(func() {
		if sub != "" {
			// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(sub).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(a.pal.muted), style.LetterSpacing(0.4))
		}
		ui.Text(title).Style(style.FontSize(30), style.FontWeight(700), style.LetterSpacing(-0.6))
	})
}

func (a *app) section(title string) ui.Element {
	return ui.Text(title).Style(style.FontSize(19), style.FontWeight(700), style.LetterSpacing(-0.3), style.Margin(34, 0, 14, 0))
}

// homeHello is the heading of Home: a greeting, to whoever is signed in, and
// the day.
func (a *app) homeHello(now time.Time) {
	hello := greeting(now)
	if a.account != nil && a.account.Name != "" {
		hello = Tf("%s, %s", hello, a.account.Name)
	}
	a.heading(hello, i18n.Today(now))
}

// homePage is what the source makes up itself, if it does; else what it played
// lately and its playlists; else, with nothing yet, a way to get started.
func (a *app) homePage() {
	c := ui.Current()
	now := c.Now()
	lib := a.library
	if lib.home != nil && len(lib.home.Sections) > 0 {
		a.browseRows(lib.home, "", func() { a.homeHello(now) })
		return
	}
	cached := len(lib.recent) > 0 || len(lib.mine) > 0 || len(lib.saved) > 0
	loading := lib.homeLoading || !lib.started || (lib.accountUnknown() && !cached)
	// 账号查询只影响个人操作；已有缓存先展示，空白首屏仍等待账号结果再决定空状态。
	nothing := !cached || lib.can("home") && loading
	if nothing && !loading {
		if lib.homeErr != "" {
			a.centered(lib.homeErr, func() { a.loadHome(lib) })
			return
		}
		a.emptyHome()
		return
	}
	top, bottom := a.insets()
	// TODO(mygo 1.0): .Padding(top + pageGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Key(a.route).TrackScroll(&a.pageScroll).Style(style.Grow(1), style.Padding(top+pageGap, pagePad-12, bottom+48, pagePad-12)).ScrollbarInsets(style.Pad(top, 0, bottom, 0)).Children(func() {
		a.startMark()
		defer a.endMark()
		ui.Box().Style(style.Padding(0, 12, 0, 12)).Children(func() { a.homeHello(now) })
		if nothing {
			a.homeSkeleton(a.pageShimmer(), lib.can("home"))
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(lib.recent) > 0 {
			ui.Box().Style(style.Padding(0, 12, 0, 12)).Children(func() { a.section(T("Recently Played")).Style(style.Margin(0, 0, 8, 0)) })
			recent := lib.recent[:min(len(lib.recent), 8)]
			a.trackListSelection(recent)
			for i := range recent {
				a.trackRow(recent, i, true, "")
			}
		}
		lists := append(append([]music.Playlist(nil), lib.mine...), lib.saved...)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(lists) > 0 {
			ui.Column().Style(style.Padding(0, 12, 0, 12)).Children(func() {
				a.section(T("Playlists"))
				// TODO(mygo 1.0): .Columns(a.columns(168)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Columns(style.Repeat(a.columns(168), style.Fr(1))), style.GapX(20), style.GapY(28)).Children(func() {
					for i := range lists {
						// TODO(mygo 1.0): playlistCard no longer takes a context: give the key to the element it makes with .Key
						a.playlistCard(&lists[i])
					}
				})
			})
		}
	})
}

// pickFolders asks the listener for folders with a native dialog, on a
// goroutine, for it blocks; tests replace it.
var pickFolders = func(a *app, got func([]string)) {
	go func() {
		paths, err := mygoOpenFolders(a)
		if err == nil && len(paths) > 0 {
			a.post(func() { got(paths) })
		}
	}()
}

// addMusicFolder asks for folders of music and starts looking through them.
func (a *app) addMusicFolder() {
	pickFolders(a, func(paths []string) {
		if a.local != nil {
			a.local.AddFolders(paths...)
		}
	})
}

// emptyHome invites the listener to do what gets the source going.
func (a *app) emptyHome() {
	c := ui.Current()
	p := a.pal
	lib := a.library
	top, bottom := a.insets()
	// TODO(mygo 1.0): .Padding(top) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("empty-home").Style(style.Grow(1), style.Padding(top, 40, bottom, 40), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
		// TODO(mygo 1.0): .Background(p.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(72), style.Height(72), style.Radius(20), style.Align(style.Center), style.Justify(style.Center), style.Background(p.hover), style.Margin(0, 0, 8, 0)).Children(func() {
			icon := iconNote
			if lib.id == local.ID {
				icon = iconFolder
			}
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(icon).Style(style.Width(32), style.Height(32), style.TextColor(p.muted))
		})
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case lib.id == local.ID && a.local != nil && a.local.Scanning():
			ui.Text(T("Looking for music…")).Style(style.FontSize(22), style.FontWeight(700), style.LetterSpacing(-0.3))
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Songs will show here as they're found.")).Style(style.FontSize(13.5), style.TextColor(p.muted), style.TextAlign(style.Center))
		case lib.id == local.ID:
			title, sub := T("Add a music folder"), T("Choose where your music lives, and it will all be here: MP3, FLAC, Ogg, WAV and M4A files, with their tags, covers and lyrics.")
			if a.local != nil && len(a.local.Folders()) > 0 {
				title, sub = T("No music found"), T("There are no music files in the folders you chose. Try another.")
			}
			ui.Text(title).Style(style.FontSize(22), style.FontWeight(700), style.LetterSpacing(-0.3))
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(sub).Style(style.FontSize(13.5), style.TextColor(p.muted), style.TextAlign(style.Center), style.MaxWidth(420), style.LineHeight(1.45))
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			pillButton(iconPlus, T("Add a Music Folder"), p.accent, p.onAccent).Key("add-folder").Style(style.Margin(10, 0, 0, 0)).OnClick(func() {
				a.addMusicFolder()
			})
		case lib.signedOut():
			ui.Text(Tf("Sign in to %s", lib.name())).Style(style.FontSize(22), style.FontWeight(700), style.LetterSpacing(-0.3))
			pillButton(iconUser, T("Sign In"), p.accent, p.onAccent).Key("sign-in").Style(style.Margin(10, 0, 0, 0)).OnClick(func() {
				a.promptSignIn(lib)
			})
		default:
			ui.Text(T("Nothing here yet")).Style(style.FontSize(22), style.FontWeight(700), style.LetterSpacing(-0.3))
			if a.can("search") {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Search for something to play.")).Style(style.FontSize(13.5), style.TextColor(p.muted))
			}
		}
	})
}

// playlistCard is a square cover with the playlist's name below: it lifts
// under the pointer, where a play button shows on it.
func (a *app) playlistCard(pl *music.Playlist) {
	lib := a.library
	id := pl.ID
	if a.coverCard(pl.Name, pl.ImageURL, playlistLine(pl), func() { a.loadPlaylist(lib, id, true) }) {
		a.open(route{page: pagePlaylist, id: id})
	}
}

// playlistLine is what a playlist's card says under its name: how many songs
// it has and who made it, as strangers' playlists are told apart by their
// makers.
func playlistLine(pl *music.Playlist) string {
	var meta []string
	if pl.TrackCount > 0 {
		meta = append(meta, i18n.Songs(pl.TrackCount))
	}
	if pl.Owner != "" {
		meta = append(meta, pl.Owner)
	}
	return strings.Join(meta, " · ")
}

// coverCard is a playlist's card, or a show's or a station's: its cover over
// its name and a line under that. The button on the cover, if there's something
// for it to call, calls play; it reports whether the rest was clicked.
func (a *app) coverCard(name, cover, sub string, play func()) bool {
	return a.coverCardWith(name, cover, iconNote, sub, play)
}

// coverCardWith is a card that shows icon if there's no cover to show, as a
// source needn't have one.
func (a *app) coverCardWith(name, cover string, icon *ui.SVG, sub string, play func()) bool {
	p := a.pal
	// From the top: a grid stretches the cards of a row as tall as the
	// tallest, whose name or line under it takes two lines.
	card := ui.ButtonBase().Style(style.Direction(style.Vertical), style.Gap(10), style.Align(style.Stretch), style.Justify(style.Start)).FocusRing(false).Label(name)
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
		art.Children(func() {
			a.coverFill(cover, 400, 10)
			if cover == "" {
				ui.Row().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
					// TODO(mygo 1.0): .TextColor(p.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(icon).Style(style.Width(40), style.Height(40), style.TextColor(p.faint))
				})
			}
			if play != nil {
				a.coverPlayButton(hovered, play)
			}
		})
		ui.Text(name).Style(style.FontSize(13), style.FontWeight(500), style.MaxLines(2), style.LineHeight(1.35))
		if sub != "" {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(sub).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Margin(-6, 0, 0, 0))
		}
	})
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	return card.Clicked()
}

// coverFill fills its parent with a cover, its corners rounded by radius.
// The cover rounds itself rather than its parent clipping it: a clip moved
// by a transform, as a card lifting under the pointer, is drawn on the CPU.
func (a *app) coverFill(url string, px int, radius float32) {
	bmp := bitmap(a.art.get(sized(url, px), false))
	box := ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius))
	in := artIn(box, bmp)
	if in < 1 {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		box.Style(style.Background(a.pal.hover))
	}
	box.Children(func() { artImage(bmp, radius, in) })
}

// coverPlayButton plays a playlist or a show from its card, without
// opening it.
func (a *app) coverPlayButton(shown bool, play func()) {
	// TODO(mygo 1.0): .Background(a.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Key("play").Style(style.Position(style.Absolute), style.Bottom(10), style.Right(10), style.Width(38), style.Height(38), style.Radius(999), style.Align(style.Center), style.Justify(style.Center), style.Background(a.pal.accent), style.TextColor(style.RGB(255, 255, 255)), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: style.RGBA(0, 0, 0, 0.3)})).Label(T("Play")).FocusRing(false)

	// TODO(mygo 1.0): style.Transform has no Fade: fade with s.Opacity(1 - fade) (Fade 1 was left out)
	pose := style.Transform{Scale: 0.8, Y: 6}
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if shown || b.Hovered() {
		pose = style.Transform{Scale: 1}
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if b.Hovered() {
			pose.Scale = 1.05
		}
	}
	// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
	b.AnimatePose(pose, ui.Snappy)
	b.Children(func() { ui.Icon(iconPlay).Style(style.Width(15), style.Height(15), style.Margin(0, 0, 0, 2)) })
	b.OnClick(func() {
		play()
	})
}

func (a *app) playlistPage() {
	id := a.route.id
	pl := a.playlists[id]
	if pl == nil {
		if !a.loadingPl[id] {
			a.centered(a.plErr[id], func() { a.loadPlaylist(a.library, id, false) })
			return
		}
		s := a.pageShimmer()
		a.trackSkeleton(s, true, func() { a.playlistHeaderSkeleton(s) })
		return
	}
	// 查找栏从页头的放大镜展开，默认不占页面顶部；展开后列表是这一帧
	// 过滤后的结果，页头的播放按钮也作用于它。
	s := a.localSearchFor()
	var tracks []music.Track
	header := func() { a.playlistHeader(pl, tracks, a.toggleLocalSearch) }
	if !s.open {
		tracks = pl.Tracks
		// 推荐只追加到普通列表；搜索结果与继续搜索操作保留自己的页尾。
		a.trackRows(tracks, true, header, a.resourceSectionRows(pl.Sections)...)
		return
	}
	ui.Column().Style(style.Grow(1)).Children(func() {
		top, _ := a.insets()
		// TODO(mygo 1.0): .Padding(top + pageGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Padding(top+pageGap, pagePad-12, pageGap, pagePad-12)).Children(func() {
			a.pageSearchRow(pl.Tracks, &tracks, false, T("Search in This Playlist"))
		})
		a.trackRowsFixed(tracks, true, header, func() {
			a.playlistSearchFoot(pl, s, tracks)
		})
	})
}

func (a *app) playlistHeader(pl *music.Playlist, tracks []music.Track, onSearch func()) {
	c := ui.Current()
	p := a.pal
	ui.Row().Style(style.Gap(28), style.Align(style.End), style.Padding(0, 0, 26, 0)).Children(func() {
		// TODO(mygo 1.0): .Shadow(p.cardShade) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(212), style.Height(212), style.Radius(14), style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade})).Children(func() {
			a.coverFill(pl.ImageURL, 600, 14)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Playlist")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.accent))
			ui.Text(pl.Name).Style(style.FontSize(30), style.FontWeight(800), style.LetterSpacing(-0.6), style.MaxLines(2), style.LineHeight(1.2))
			var meta []string
			if pl.Owner != "" {
				meta = append(meta, pl.Owner)
			}
			// 长歌单首屏只载入一部分，头部仍报歌单的真实总数。
			count := len(pl.Tracks)
			if pl.TrackCount > count {
				count = pl.TrackCount
			}
			meta = append(meta, i18n.Songs(count))
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(strings.Join(meta, " · ")).Style(style.FontSize(13), style.TextColor(p.muted))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if d := strings.TrimSpace(pl.Description); d != "" {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(strings.ReplaceAll(d, "\n", " ")).Style(style.FontSize(12.5), style.TextColor(p.muted), style.MaxLines(2), style.LineHeight(1.45), style.Margin(2, 0, 0, 0))
			}
			ui.Row().Style(style.Wrap(true), style.Gap(10), style.Margin(10, 0, 0, 0)).Children(func() {
				a.playButtons(tracks)
				a.resourceCommentsButton("playlist", pl.ID, pl.Name)
				if a.savable(pl) {
					icon, label := iconPlus, TC("Save", "library")
					if a.isSaved(pl) {
						icon, label = iconCheck, T("Saved")
					}
					// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
					pillButton(icon, label, p.hover.Over(p.bg), p.text).Key("save").OnClick(func() {
						a.toggleSaved(*pl)
					})
				}
				if len(tracks) > 0 {
					color := p.muted
					if a.localSearch.open {
						color = p.accent
					}
					iconButton(iconSearch, 16, color, T("Search Songs")).Key("search-songs").OnClick(func() {
						onSearch()
					})
				}
				if mine := a.editable(pl.ID); mine != nil && (a.can("renamePlaylist") || a.can("deletePlaylist")) {
					more := iconButton(iconMore, 18, p.muted, T("More")).Key("more")
					more.Menu(func(m *ui.Menu) { a.playlistMenu(m, mine) })
				}
			})
		})
	})
}

// playButtons are the buttons of a page that play what it lists, in order or
// shuffled.
func (a *app) playButtons(tracks []music.Track) {
	// 列表被搜空时不摆播放和随机播放，免得点了没有任何可放的歌。
	c := ui.Current()
	if len(tracks) == 0 {
		return
	}
	p := a.pal
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	pillButton(iconPlay, T("Play"), p.accent, p.onAccent).Key("play").OnClick(func() {
		if a.pl.Shuffle() {
			a.pl.ToggleShuffle()
		}
		a.playQueueFrom(a.playSourceName(), tracks, firstPlayable(tracks))
	})
	// TODO(mygo 1.0): this handler changes a.playSource, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	pillButton(iconShuffle, T("Shuffle"), p.hover.Over(p.bg), p.text).Key("shuffle").OnClick(func() {
		a.playSource = &playSource{title: a.playSourceName(), r: a.route}
		a.pl.PlayShuffled(tracks)
	})
	a.batchDownloadButtons(tracks)
}

func (a *app) batchDownloadButtons(tracks []music.Track) {
	c := ui.Current()
	if len(tracks) == 0 {
		return
	}
	p := a.pal
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	if a.countDownloadable(tracks) > 0 && pillButton(iconDownload, T("Batch Download"), p.hover.Over(p.bg), p.text).Key("batch-download").Clicked() {
		a.downloadBatch(tracks)
	}
	a.trackSelectButton()
}

// 没有播放工具栏的曲目列表也需要同一套选择入口和操作栏。
func (a *app) trackListSelection(tracks []music.Track) {
	if len(tracks) == 0 {
		return
	}
	ui.Row().Style(style.Padding(0, 12, 0, 12), style.Margin(0, 0, 8, 0)).Children(func() { a.trackSelectButton() })
	if a.trackSelectActive() {
		a.trackSelectionBar(tracks)
	}
}

func (a *app) trackSelectButton() {
	c := ui.Current()
	p := a.pal
	label, icon := T("Select"), iconCheck
	if a.trackSelectActive() {
		label, icon = T("Done"), iconX
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	pillButton(icon, label, p.hover.Over(p.bg), p.text).Key("select-tracks").OnClick(func() {
		if a.trackSelectActive() {
			a.exitTrackSelect()
		} else {
			a.enterTrackSelect()
		}
	})
}

func (a *app) trackSelectionBar(tracks []music.Track) {
	p := a.pal
	selected := a.selectedTracks(tracks)
	downloadable := a.selectedDownloadableTracks(tracks)
	allSelected := true
	for i := range tracks {
		allSelected = allSelected && a.isTrackSelected(&tracks[i])
	}
	// TODO(mygo 1.0): .Background(p.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Key("track-selection-bar").Style(style.Wrap(true), style.Gap(8), style.Align(style.Center), style.Padding(10, 12), style.Margin(0, 12, 10, 12), style.Radius(10), style.Background(p.hover)).Children(func() {
		// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(Tf("%d selected", len(selected))).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(p.text))
		ui.Spacer()
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !allSelected {
			ui.Button(T("Select All")).Key("select-all").Style(style.FontSize(12), style.Padding(5, 10)).OnClick(func() {
				a.selectAllTracks(tracks)
			})
		} else if len(selected) > 0 {
			ui.Button(T("Clear Selection")).Key("clear-selection").Style(style.FontSize(12), style.Padding(5, 10)).OnClick(a.clearTrackSelection)
		}
		ui.Button(T("Play Next")).Key("play-next-selected").Style(style.FontSize(12), style.Padding(5, 10)).
			Disabled(len(selected) == 0).OnClick(func() { a.pl.PlayNextAll(selected) })
		ui.PrimaryButton(T("Download Selected")).Key("download-selected").
			Style(style.FontSize(12), style.Padding(5, 12)).Disabled(len(downloadable) == 0).OnClick(func() {
			a.downloadBatch(downloadable)
		})
		// TODO(mygo 1.0): batchAddButton no longer takes a context: give the key to the element it makes with .Key
		a.batchAddButton(selected)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.route.page == pagePlaylist {
			ui.Button(T("Remove from Playlist")).Key("remove-selected").Style(style.FontSize(12), style.Padding(5, 10)).
				Disabled(len(selected) == 0 || a.playlistBatchBusy || !a.can("removeFromPlaylist") || a.signedOut() || a.editable(a.route.id) == nil).
				OnClick(func() { a.batchPlaylistTracks(a.library, a.route.id, selected, true) })
		}
		ui.Button(T("Copy Track List")).Key("copy-selected").Style(style.FontSize(12), style.Padding(5, 10)).
			Disabled(len(selected) == 0).OnClick(func() { a.copyTrackList(selected) })
		ui.Button(T("Cancel Selection")).Key("cancel-selection").Style(style.FontSize(12), style.Padding(5, 10)).OnClick(a.exitTrackSelect)
	})
}

// likedPage lists the songs the listener likes, loaded a page at a time.
func (a *app) likedPage() {
	c := ui.Current()
	lib := a.library
	// 查找栏从页头的放大镜展开；播放按钮作用于这一帧过滤后的列表。
	s := a.localSearchFor()
	var tracks []music.Track
	header := func() {
		c := ui.Current()
		p := a.pal
		ui.Row().Style(style.Gap(28), style.Align(style.End), style.Padding(0, 0, 26, 0)).Children(func() {
			// TODO(mygo 1.0): .Shadow(p.cardShade) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(212), style.Height(212), style.Radius(14), style.Align(style.Center), style.Justify(style.Center), style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade}), style.TextColor(white), ui.GradientFill(ui.LinearGradient{Angle: 135, Oklab: true, From: style.Oklch(0.72, 0.17, 10), To: style.Oklch(0.58, 0.22, 350)})).
				Children(func() { ui.Icon(iconHeartFill).Style(style.Width(84), style.Height(84)) })
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Playlist")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.accent))
				ui.Text(a.builtinTitle("liked")).Style(style.FontSize(30), style.FontWeight(800), style.LetterSpacing(-0.6))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if lib.likedPaged.loaded {
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(i18n.Songs(len(lib.likedList))).Style(style.FontSize(13), style.TextColor(p.muted))
				}
				if len(tracks) > 0 {
					ui.Row().Style(style.Wrap(true), style.Gap(10), style.Margin(10, 0, 0, 0)).Children(func() {
						a.playButtons(tracks)
						color := p.muted
						if s.open {
							color = p.accent
						}
						// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
						iconButton(iconSearch, 16, color, T("Search Songs")).Key("search-songs").OnClick(func() {
							a.toggleLocalSearch()
						})
					})
				}
			})
		})
	}
	if !lib.likedPaged.loaded {
		if lib.likedPaged.err != "" {
			a.centered(lib.likedPaged.err, func() { a.loadLikedPage(lib) })
			return
		}
		a.trackSkeleton(a.pageShimmer(), true, header)
		return
	}
	footer := func() {
		a.pageFoot(&lib.likedPaged, func() { a.loadLikedPage(lib) })
		if len(lib.likedList) == 0 {
			a.empty(T("Songs you like will show here"))
		} else if s.open && len(tracks) == 0 && strings.TrimSpace(s.query) != "" {
			a.noMatchNote()
		}
	}
	if !s.open {
		tracks = lib.likedList
		a.trackRows(tracks, true, header, footer)
		return
	}
	ui.Column().Style(style.Grow(1)).Children(func() {
		top, _ := a.insets()
		// TODO(mygo 1.0): .Padding(top + pageGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Padding(top+pageGap, pagePad-12, pageGap, pagePad-12)).Children(func() {
			a.pageSearchRow(lib.likedList, &tracks, lib.likedPaged.loading || lib.likedPaged.more, T("Search in Liked Songs"))
		})
		// 有查询时把剩下的页也加载完，搜索才覆盖整个喜欢列表。
		if strings.TrimSpace(s.query) != "" && lib.likedPaged.more &&
			!lib.likedPaged.loading && lib.likedPaged.err == "" {
			a.loadLikedPage(lib)
		}
		a.trackRowsFixed(tracks, true, header, footer)
	})
}

// loadLikedPage loads the next page of the songs the listener likes.
func (a *app) loadLikedPage(lib *library) {
	if lib.likedPaged.loading {
		return
	}
	lib.likedPaged.loading, lib.likedPaged.err = true, ""
	offset := len(lib.likedList)
	if offset == 0 {
		lib.likedAt = time.Now()
	}
	epoch := lib.pageEpoch
	go func() {
		page, err := answered(lib.src.Liked(offset))
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) {
				return
			}
			lib.likedPaged.loading = false
			if err != nil {
				lib.likedPaged.err = a.problem(lib, err, T("Couldn't load your liked songs"), "Liked Songs")
				return
			}
			a.sourceResult(lib, "Liked Songs", nil)
			lib.likedList = append(lib.likedList, page.Tracks...)
			lib.likedPaged.loaded, lib.likedPaged.more = true, page.More && len(page.Tracks) > 0
			if lib.liked == nil {
				lib.liked = map[string]bool{}
			}
			for i := range page.Tracks {
				lib.liked[page.Tracks[i].ID] = true
			}
		})
	}()
}

// freshenLiked asks for the first page of the liked songs anew, a while after
// it was: it takes the place of what's listed, which shows until it comes.
// Songs listed before and not now are asked about again as their hearts show.
func (a *app) freshenLiked(lib *library) {
	if lib.likedFresh || lib.likedPaged.loading || time.Since(lib.likedAt) <= listsFresh {
		return
	}
	lib.likedFresh, lib.likedAt = true, time.Now()
	was := lib.likedList
	who := lib.listener()
	epoch := lib.pageEpoch
	go func() {
		page, err := answered(lib.src.Liked(0))
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) {
				return
			}
			lib.likedFresh = false
			// Liked or not in the app meanwhile, or more of it loaded, or
			// forgotten: what's there is newer than what was asked for.
			if err != nil || !sameList(lib.likedList, was) || lib.likedPaged.loading || lib.listener() != who {
				return
			}
			lib.likedList = page.Tracks
			lib.likedPaged.more = page.More && len(page.Tracks) > 0
			if lib.liked == nil {
				lib.liked = map[string]bool{}
			}
			now := make(map[string]bool, len(page.Tracks))
			for i := range page.Tracks {
				now[page.Tracks[i].ID] = true
				lib.liked[page.Tracks[i].ID] = true
			}
			for i := range was {
				if !now[was[i].ID] {
					delete(lib.liked, was[i].ID)
				}
			}
		})
	}()
}

// trackRows lists tracks under a header, which scrolls with them; a click
// plays the list from the track clicked.
func (a *app) trackRows(tracks []music.Track, covers bool, header func(), footer ...func()) {
	a.trackRowsIn(false, tracks, covers, header, footer...)
}

// trackRowsFixed is trackRows under a bar that stays at the top of the page:
// the list takes the room the bars over the page would otherwise leave it.
func (a *app) trackRowsFixed(tracks []music.Track, covers bool, header func(), footer ...func()) {
	a.trackRowsIn(true, tracks, covers, header, footer...)
}

func (a *app) trackRowsIn(fixed bool, tracks []music.Track, covers bool, header func(), footer ...func()) {
	// A song's menu can take it out of the playlist it is listed in.
	c := ui.Current()
	var pid string
	if a.route.page == pagePlaylist {
		pid = a.route.id
	}
	top, bottom := a.insets()
	if fixed {
		top = 0
	}
	// Rows out of view are not built, their marks with them: a list
	// scrolled away from its start or end has content under the bars.
	a.underTop, a.underBottom = true, true
	// 仅排行数据需要次数表头，普通曲目列表不额外占列。
	plays := false
	for _, tr := range tracks {
		if tr.PlayCount > 0 {
			plays = true
			break
		}
	}
	rows := len(tracks) + 1 + len(footer)
	a.rowKeys.update(tracks)
	keys := a.rowKeys.keys
	a.trackList.Key = func(row int) any {
		if row == 0 {
			return "header"
		}
		if row > 0 && row <= len(keys) {
			return keys[row-1]
		}
		return row - len(keys) // 页头与页尾不与歌曲键共用身份。
	}
	// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
	// TODO(mygo 1.0): .Padding(top + pageGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.List(&a.trackList, rows, func(i int) {
		if i == 0 {
			ui.Column().Children(func() {
				a.startMark()
				header()
				if a.trackSelectActive() {
					a.trackSelectionBar(tracks)
				}
				// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
				sz := c.Size().Get()
				w, _ := sz.Width, sz.Height
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if len(tracks) > 0 && w-sidebarWidth > 820 && a.route.page != pageAlbum {
					ui.Column().Style(style.Gap(6), style.Padding(0, 12, 0, 12), style.Margin(0, 0, 6, 0)).Children(func() {
						// 表头复用歌曲行的列宽与间距，使专辑作为元数据自然对齐。
						// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(style.Height(28), style.Gap(14), style.Align(style.Center), style.TextColor(a.pal.muted), style.FontSize(12)).Children(func() {
							ui.Text("#").Style(style.Width(26), style.TextAlign(style.Center))
							if covers {
								ui.Box().Style(style.Width(38))
							}
							ui.Text(T("Songs")).Style(style.Grow(3), style.Basis(0), style.MinWidth(0))
							ui.Text(T("Album")).Style(style.Grow(2), style.Basis(0), style.MinWidth(0))
							ui.Box().Style(style.Width(32))
							if plays {
								ui.Text(T("Plays")).Style(style.Width(76), style.TextAlign(style.End), style.SingleLine(true))
							}
							ui.Text(T("Duration")).Style(style.Width(52), style.TextAlign(style.End), style.SingleLine(true))
						})
						// TODO(mygo 1.0): .Background(a.pal.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Style(style.Height(0.5), style.Background(a.pal.hairline))
					})
				}
			})
			return
		}
		if i == rows-1 {
			defer a.endMark()
		}
		if i > len(tracks) {
			footer[i-len(tracks)-1]()
			return
		}
		a.trackRow(tracks, i-1, covers, pid)
	}).Key(a.route).
		Style(style.Grow(1), style.Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12)).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
}

// sameTrack reports whether two tracks are one: IDs are their source's.
func sameTrack(x, y *music.Track) bool {
	return x != nil && y != nil && x.ID == y.ID && x.Source == y.Source
}

// trackKey 区分不同来源的同号歌曲，列表与行键不会互相顶掉。
type trackKey struct{ source, id string }

// trackRow is a row of the list tracks, its track i, which plays the list from
// there as it's clicked.
func (a *app) trackRow(tracks []music.Track, i int, covers bool, pid string) {
	a.trackRowPlay(tracks, i, covers, pid, false, func() { a.playTrackFrom(a.playSourceName(), tracks, i) })
}

// fadeLayer 是一层常驻的纯色叠层，用姿态的淡入淡出来表现状态变化。
// AnimatePose 只在绘制的帧里跑，不像 AnimateColor 那样每帧重建视图。
func fadeLayer(color style.Color, shown bool, radius float32) {
	fade := float32(1)
	if shown {
		fade = 0
	}
	layer := ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius), style.Background(color)).PassThrough(true)

	// TODO(mygo 1.0): style.Transform has no Fade: fade with s.Opacity(1 - fade) (Fade fade was left out)
	// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
	layer.AnimatePose(style.Transform{}, ui.Animation{Duration: 120 * time.Millisecond})
}

// 列表可单独准备入队身份，行展示与菜单仍使用原始来源记录。
func (a *app) trackRowPlay(tracks []music.Track, i int, covers bool, pid string, ranked bool, play func()) {
	c := ui.Current()
	p := a.pal
	tr := &tracks[i]
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, _ := sz.Width, sz.Height
	// An album's page has no column of the album its songs are on.
	wide := w-sidebarWidth > 820 && a.route.page != pageAlbum
	playing := sameTrack(a.pl.Current(), tr)
	selecting := a.trackSelectActive()
	selected := selecting && a.isTrackSelected(tr)
	// 歌曲行内有独立入口，以组合控件暴露子项，避免专辑和收藏被父按钮折叠。
	row := ui.ButtonBase().Key(trackKey{tr.Source, tr.ID}).Role(ui.RoleGroup).Style(style.Height(54), style.Padding(0, 12, 0, 12), style.Gap(14), style.Radius(10), style.Align(style.Center)).FocusRing(false).Label(tr.Name).
		ContextMenu(a.songItems(tr, pid))
	a.trackFocus(row, tracks, i)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hovered := row.Hovered()
	// 行底色用三层常驻叠层：选中、播放中、悬停各一层，按状态淡入淡出。
	// 它们只在绘制帧里变化，不像 AnimateColor 那样每帧重建整份视图。
	// 选中优先于播放中，播放中优先于悬停：叠层只开一层，避免颜色叠加变深。
	selectedLayer := selected
	playingLayer := playing && !selected
	hoverLayer := (hovered || row.Focused()) && !selected && !playing
	if tr.Unavailable && !selecting {
		// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
		row.Style(ui.LiveOpacity(0.42))
	}
	a.wantLike(tr)
	row.Children(func() {
		fadeLayer(p.accent.Alpha(0.12), selectedLayer, 10)
		fadeLayer(p.accent.Alpha(0.09), playingLayer, 10)
		fadeLayer(p.hover, hoverLayer, 10)
		ui.Box().Style(style.Width(26), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch {
			case selecting:
				a.trackSelectionMark(selected)
			case ranked:
				// 月榜的名次是报告数据；鼠标移入或开始播放也不替换成播放图标。
				ink := p.muted
				if i < 3 {
					ink = a.reportBlue()
				}
				// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Textf("%02d", i+1).Style(style.FontSize(17), style.FontWeight(700), style.FontFeatures("tnum"), style.TextColor(ink))
			case playing:
				a.nowPlayingBars()
			case hovered && !tr.Unavailable:
				// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(iconPlay).Style(style.Width(13), style.Height(13), style.TextColor(p.text))
			default:
				// TODO(mygo 1.0): .TextColor(p.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Textf("%d", i+1).Style(style.FontSize(13), style.FontFeatures("tnum"), style.TextColor(p.faint))
			}
		})
		if covers {
			cover := a.cover(tr.Album.ImageURL, 96, 38, 6)
			if b := cover.LayoutBounds(); b.W > 0 {
				if a.rowCovers == nil {
					a.rowCovers = map[trackKey]ui.Rect{}
				}
				a.rowCovers[trackKey{tr.Source, tr.ID}] = b
			}
		}
		ui.Column().Style(style.Grow(3), style.Basis(0), style.MinWidth(0), style.Gap(3)).Children(func() {
			name := p.text
			if playing {
				name = p.accent
			}
			title := ui.Text(tr.Name).Style(style.FontSize(14), style.FontWeight(500), style.SingleLine(true))
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): animations keyed on an element are gone: ui.AnimateColorTo(func() style.Color { … }, a) or ui.NewAnimatedColor, made once (see docs/ui/migration.md#animation)
			title.Style(style.TextColor(title.AnimateColor("name", name, ui.Animation{Duration: 120 * time.Millisecond})))
			// 音源给的副标题优先，比如续播卡的「上次听到 3:52」。
			if tr.Description != "" {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr.Description).Style(style.FontSize(12.5), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(p.muted))
			} else {
				a.artistLinks(tr, p.muted, p.text).Style(style.FontSize(12.5), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if wide {
			if tr.Album.ID == "" || !a.trackLib(tr).can("album") {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr.Album.Name).Style(style.Grow(2), style.Basis(0), style.MinWidth(0), style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true))
			} else {
				album := ui.ButtonBase().Key("album").Style(style.Grow(2), style.Basis(0), style.MinWidth(0), style.Height(32), style.Radius(4)).
					Label(tr.Album.Name).Tooltip(Tf("Go to Album: %s", tr.Album.Name))
				color := p.muted
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if album.Hovered() || album.Focused() {
					color = p.text
				}
				album.Children(func() {
					// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr.Album.Name).Style(style.Grow(1), style.MinWidth(0), style.FontSize(12.5), style.TextColor(color), style.SingleLine(true))
				})
				album.OnClick(func() {
					a.openPage(route{page: pageAlbum, src: tr.Source, id: tr.Album.ID})
				})
			}
		}
		// A liked song's heart shows; the others' as the pointer is on them.
		ui.Box().Style(style.Width(32), style.Height(32), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			if a.isLiked(tr) || hovered {
				// TODO(mygo 1.0): likeButton no longer takes a context: give the key to the element it makes with .Key
				a.likeButton(tr, 15, p.muted)
			}
		})
		if tr.PlayCount > 0 {
			ink := p.faint
			if ranked {
				ink = p.text
			}
			// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(Tf("%d plays", tr.PlayCount)).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(ink), style.Width(76), style.TextAlign(style.End), style.SingleLine(true))
		}
		// TODO(mygo 1.0): .TextColor(p.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(clock(tr.Length())).Style(style.FontSize(12.5), style.FontFeatures("tnum"), style.TextColor(p.faint), style.Width(52), style.TextAlign(style.End))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if selecting {
			ui.Box().Style(style.Width(30), style.NoShrink(true))
		} else {
			// TODO(mygo 1.0): songMoreButton no longer takes a context: give the key to the element it makes with .Key
			a.songMoreButton(tr, pid, 16, p.muted, Tf("More: %s", tr.Name)).Style(style.Width(30), style.Height(32), style.NoShrink(true))
		}
	})
	row.OnClick(func() {
		if selecting {
			a.toggleTrackSelected(tr)
		} else if !tr.Unavailable {
			// 播放栏的封面从这一行飞过去，行与栏之间连起来。
			if b, ok := a.rowCovers[trackKey{tr.Source, tr.ID}]; ok && covers {
				a.startCoverFlight(tr.Album.ImageURL, b, a.npFrom)
			}
			play()
		}
	})
}

func (a *app) trackSelectionMark(selected bool) {
	p := a.pal
	box := ui.Box().Style(style.Width(18), style.Height(18), style.Radius(5), style.NoShrink(true))
	if selected {
		// TODO(mygo 1.0): .Center is an attribute now: put s.Align(s.Center), s.Justify(s.Center) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		box.Style(style.Background(p.accent)).Center().Children(func() {
			// TODO(mygo 1.0): .TextColor(p.onAccent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconCheck).Style(style.Width(12), style.Height(12), style.TextColor(p.onAccent))
		})
	} else {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		box.Style(style.BorderWidth(1.5), style.BorderColor(p.muted))
	}
}

// nowPlayingBars dance in the row of the track playing.
func (a *app) nowPlayingBars() {
	color := a.pal.accent
	ui.Box().Style(style.Width(16), style.Height(14)).Draw(func(p *ui.Painter, r ui.Rect) {
		lv, live := a.pl.Levels()
		a.rowBars.step(p.Now(), lv, live)
		drawBars(p, r, &a.rowBars, 4, color, 2.5)
		if live || a.rowBars.group(0, player.Bands) > 0.01 {
			p.AnimationFrame()
		}
	})
}

// sized names a cover by the size it shows at: the cache keeps it no bigger.
func sized(url string, px int) string {
	if url == "" {
		return ""
	}
	return fmt.Sprintf("%s#%d", url, px)
}

package app

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// Radios play on without end: a station of a source, whose StationNext goes on
// giving tracks. The player knows one by a name, which says all the app needs
// after a restart: the source, the station, and what it's called.

// radioName names a station for the player.
func radioName(src string, st *music.Station) string {
	return src + "\x00" + st.ID + "\x00" + st.Name
}

// radioParts takes a radio's name apart.
func radioParts(name string) (src, id, label string) {
	parts := strings.SplitN(name, "\x00", 3)
	if len(parts) != 3 {
		return "", "", ""
	}
	return parts[0], parts[1], parts[2]
}

// radioLabel names a radio as the listener knows it.
func radioLabel(name string) string {
	_, _, label := radioParts(name)
	return label
}

func playable(tracks []music.Track) []music.Track {
	var out []music.Track
	for _, t := range tracks {
		if !t.Unavailable {
			out = append(out, t)
		}
	}
	return out
}

// radioFeed returns what gives the radio name more tracks: it loads them
// on a goroutine, and gives them to got on the main thread, none if it
// cannot.
func (a *app) radioFeed(name string) func(got func([]music.Track)) {
	return func(got func([]music.Track)) {
		src, id, _ := radioParts(name)
		// 聚合漫游是跨来源的合成电台，按当前的来源配置续取。
		if src == roamSourceID {
			a.roamFeed(got)
			return
		}
		lib := a.libOf(src)
		if lib == nil {
			got(nil)
			return
		}
		go func() {
			// A batch may hold only what the listener can't play: ask again
			// for those.
			var tracks []music.Track
			var err error
			for tries := 0; tries < 3 && len(tracks) == 0; tries++ {
				var more []music.Track
				more, err = lib.src.StationNext(id)
				if err != nil {
					break
				}
				tracks = playable(more)
			}
			a.post(func() {
				if err != nil {
					a.problem(lib, err, T("The station didn't answer"), "Radio")
				} else {
					a.sourceResult(lib, "Radio", nil)
				}
				got(tracks)
			})
		}()
	}
}

// playStation plays a station, or goes on playing it.
func (a *app) playStation(lib *library, st *music.Station) {
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	name := radioName(lib.id, st)
	if a.pl.Radio() == name {
		if !a.pl.Playing() {
			a.pl.TogglePlay()
		}
		return
	}
	a.radioStarting = name
	feed := a.radioFeed(name)
	feed(func(tracks []music.Track) {
		if a.radioStarting != name {
			return
		}
		a.radioStarting = ""
		if len(tracks) == 0 {
			a.toast = T("This station can't play right now. Try again later.")
			return
		}
		a.pl.PlayRadio(name, tracks, feed)
	})
}

// exitRadio stops the radio playing, but not the song it plays.
func (a *app) exitRadio() {
	name := a.pl.Radio()
	if name == "" {
		return
	}
	a.pl.EndRadio()
	a.toast = Tf("Left %s", radioLabel(name))
}

// loadStations loads a source's stations, once.
func (a *app) loadStations(lib *library) {
	if lib.stationsBusy || lib.stationsOnce {
		return
	}
	lib.stationsBusy, lib.stationsErr = true, ""
	epoch := lib.pageEpoch
	go func() {
		stations, err := lib.src.Stations()
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) {
				return
			}
			lib.stationsBusy = false
			if err != nil {
				lib.stationsErr = a.problem(lib, err, T("Couldn't load the stations"), "Stations")
				return
			}
			a.sourceResult(lib, "Stations", nil)
			lib.stations, lib.stationsOnce = stations, true
		})
	}()
}

// stationsPage is what a station of this source plays, large, over its cover's
// colors, with its controls, or how to start one, and the source's stations.
func (a *app) stationsPage() {
	lib := a.library
	if !lib.stationsOnce && !lib.stationsBusy {
		a.centered(lib.stationsErr, func() { a.loadStations(lib) })
		return
	}
	top, bottom := a.insets()
	// TODO(mygo 1.0): .Padding(top + pageGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Key(a.route).TrackScroll(&a.pageScroll).Style(s.Grow(1), s.Padding(top+pageGap, pagePad, bottom+48, pagePad)).ScrollbarInsets(s.Pad(top, 0, bottom, 0)).Children(func() {
		a.startMark()
		defer a.endMark()
		// A few stations are ways of one radio, chosen with a switch by the heading;
		// more are a grid of their own under the card.
		few := len(lib.stations) > 1 && len(lib.stations) <= maxSwitchedStations
		ui.Row().Style(s.Align(s.End)).Children(func() {
			ui.Box().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() { a.heading(a.builtinTitle("stations"), T("Music without end")) })
			if few {
				a.stationSwitch(lib)
			}
		})
		if !lib.stationsOnce {
			a.playlistCardsSkeleton(a.pageShimmer(), a.columns(156), 156, false)
			return
		}
		if len(lib.stations) == 0 {
			a.empty(T("No stations yet"))
			return
		}
		a.radioCard(lib)
		if len(lib.stations) <= maxSwitchedStations {
			return
		}
		a.section(T("Stations"))
		// TODO(mygo 1.0): .Columns(a.columns(156)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Columns(s.Repeat(a.columns(156), s.Fr(1))), s.GapX(20), s.GapY(28)).Children(func() {
			for i := range lib.stations {
				// TODO(mygo 1.0): stationCard no longer takes a context: give the key to the element it makes with .Key
				a.stationCard(&lib.stations[i])
			}
		})
	})
}

// maxSwitchedStations is how many stations fit a switch. The NetEase source
// offers five (four roam modes and Private DJ) and they still fit one row.
const maxSwitchedStations = 5

// stationSwitch chooses among a few stations. It shows the one playing, and
// playing one, choosing another changes to it at once.
func (a *app) stationSwitch(lib *library) {
	c := ui.Current()
	src, playing, _ := radioParts(a.pl.Radio())
	labels := make([]string, len(lib.stations))
	for i, st := range lib.stations {
		labels[i] = st.Name
		if src == lib.id && st.ID == playing {
			a.stationAt = i
		}
	}
	a.stationAt = min(a.stationAt, len(labels)-1)
	at := a.stationAt
	ui.Box().Style(s.Margin(0, 0, 22, 0)).Children(func() {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		if segmented(c.Key("station"), &at, labels...) {
			a.stationAt = at
			if src == lib.id {
				a.playStation(lib, &lib.stations[at])
			}
		}
	})
}

// stationCard is a station's cover over its name: a click plays it.
func (a *app) stationCard(st *music.Station) {
	a.stationCardFor(a.library, st)
}

// stationCardFor is a station card of lib, for pages that mix sources.
func (a *app) stationCardFor(lib *library, st *music.Station) {
	if a.coverCardWith(st.Name, st.ImageURL, iconRadio, st.Description, func() { a.playStation(lib, st) }) {
		a.playStation(lib, st)
	}
}

// radioCard shows the song the station plays, or how to start the first.
func (a *app) radioCard(lib *library) {
	c := ui.Current()
	pl := a.pl
	src, _, _ := radioParts(pl.Radio())
	onRadio := src == lib.id
	var tr *music.Track
	if onRadio {
		tr = pl.Current()
	}
	var art *artwork
	if tr != nil {
		art = a.art.get(sized(tr.Album.ImageURL, 600), true)
	}
	// TODO(mygo 1.0): .Shadow(a.pal.cardShade) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	card := ui.Box().Key("radio-card").Style(s.Height(320), s.Radius(24), s.Background(s.Hex("#232328")), s.TextColor(white), s.Shadow(s.BoxShadow{X: 0, Y: 18, Blur: 44, Spread: -16, Color: a.pal.cardShade}))
	in := artIn(card, backdrop(art))
	card.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if in < 1 {
			ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Radius(24), ui.GradientFill(ui.LinearGradient{Angle: 135, Oklab: true, From: s.Oklch(0.42, 0.14, 20), To: s.Oklch(0.3, 0.1, 300)}))
		}
		artImage(backdrop(art), 24, in)
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Radius(24), ui.GradientFill(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
			{Color: s.RGBA(0, 0, 0, 0.35), At: 0},
			{Color: s.RGBA(0, 0, 0, 0.1), At: 1},
		}}))
		ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Padding(36, 40), s.Gap(40), s.Align(s.Center)).Children(func() {
			a.radioCovers(tr)
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(8)).Children(func() {
				first := &lib.stations[min(a.stationAt, len(lib.stations)-1)]
				label := first.Name
				if onRadio {
					label = radioLabel(pl.Radio())
				}
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Icon(iconRadio).Style(s.Width(14), s.Height(14), s.TextColor(white.Alpha(0.75)))
					ui.Text(label).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(white.Alpha(0.75)))
				})
				if tr == nil {
					ui.Text(T("Hear something new")).Style(s.FontSize(30), s.FontWeight(800), s.LetterSpacing(-0.6))
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if first.Description != "" {
						ui.Text(first.Description).Style(s.FontSize(13.5), s.TextColor(white.Alpha(0.75)), s.MaxLines(2))
					}
					ui.Row().Style(s.Margin(18, 0, 0, 0)).Children(func() {
						label := T("Start Listening")
						if a.radioStarting != "" {
							label = T("Tuning in…")
						}
						// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
						pillButton(c.Key("start"), iconPlay, label, white, s.Hex("#1d1d1f")).OnClick(func() {
							a.playStation(lib, first)
						})
					})
					return
				}
				// 菜单绑定展示的单曲，沿用重复入队约定，不重新请求或替换整批漫游。
				ui.Text(tr.Name).Style(s.FontSize(30), s.FontWeight(800), s.LetterSpacing(-0.6), s.MaxLines(2), s.LineHeight(1.2)).ContextMenu(a.songItems(tr, ""))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if sub, isErr := a.playbackStatusText(pl.Feedback()); sub != "" {
					color := white.Alpha(0.7)
					if isErr {
						color = white
					}
					ui.Text(sub).Style(s.FontSize(14), s.TextColor(color), s.SingleLine(true))
				} else {
					a.artistLinks(tr, white.Alpha(0.7), white, true).Style(s.FontSize(14), s.SingleLine(true))
				}
				ui.Row().Style(s.Gap(14), s.Align(s.Center), s.Margin(20, 0, 0, -8)).Children(func() {
					// TODO(mygo 1.0): likeButton no longer takes a context: give the key to the element it makes with .Key
					a.likeButton(tr, 20, white.Alpha(0.8))
					play := ui.ButtonBase().Key("play").Style(s.Width(56), s.Height(56), s.Align(s.Center), s.Justify(s.Center), s.Radius(999), s.Background(white), s.TextColor(s.Hex("#1d1d1f"))).Label(T("Play/Pause"))
					pose := s.Transform{}
					// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
					// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
					if play.Pressed() {
						pose.Scale = 0.92
					} else if play.Hovered() {
						pose.Scale = 1.05
					}
					// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
					play.AnimatePose(pose, ui.Snappy)
					play.Children(func() { playPause(play, pl.Playing(), 22) })
					play.OnClick(func() {
						pl.TogglePlay()
					})
					iconButton(c.Key("next"), iconNext, 20, white.Alpha(0.8), T("Next")).OnClick(func() {
						pl.Next()
					})
				})
			})
		})
	})
}

// radioCovers stacks the cover playing over the next one's, which peeks out
// behind it, tilted.
func (a *app) radioCovers(tr *music.Track) {
	const size = 232
	ui.Box().Style(s.Width(size+36), s.Height(size), s.NoShrink(true)).Children(func() {
		var next *music.Track
		if tr != nil {
			if order, at := a.pl.PlayOrder(); at >= 0 && at+1 < len(order) {
				next = &a.pl.Queue()[order[at+1]]
			}
		}
		if next != nil {
			back := ui.Box().Key(next.ID).Style(s.Position(s.Absolute), s.Top(16), s.Left(36), s.Width(size-32), s.Height(size-32), s.Radius(14), s.Opacity(0.55), s.Background(white.Alpha(0.12)), s.Shadow(s.BoxShadow{X: 0, Y: 10, Blur: 24, Spread: -8, Color: s.RGBA(0, 0, 0, 0.4)}))
			// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
			back.AnimatePose(s.Transform{Rotate: 6, X: 14}, ui.Animation{Spring: ui.SpringOptions{Duration: 500 * time.Millisecond, Bounce: 0.2}})
			back.Children(func() { a.coverFill(next.Album.ImageURL, 400, 14) })
		}
		front := ui.Box().Key("front").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(size), s.Height(size), s.Radius(16), s.Background(white.Alpha(0.12)), s.Shadow(s.BoxShadow{X: 0, Y: 20, Blur: 44, Spread: -10, Color: s.RGBA(0, 0, 0, 0.55)}))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if tr == nil {
			// TODO(mygo 1.0): .Center is an attribute now: put s.Align(s.Center), s.Justify(s.Center) in the element's Style, given a signal or a function of the state
			front.Center().Children(func() {
				ui.Icon(iconRadio).Style(s.Width(64), s.Height(64), s.TextColor(white.Alpha(0.85)))
			})
			return
		}
		scale := float32(1)
		if !a.pl.Playing() {
			scale = 0.94
		}
		front.AnimatePose(s.Transform{Scale: scale}, ui.Animation{Spring: ui.SpringOptions{Duration: 600 * time.Millisecond, Bounce: 0.25}})
		front.Children(func() {
			// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
			// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
			// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
			ui.Box().Key(tr.ID).Style(s.Width(s.Fill), s.Height(s.Fill)).Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.92}}).
				Children(func() { a.coverFill(tr.Album.ImageURL, 600, 16) })
		})
	})
}

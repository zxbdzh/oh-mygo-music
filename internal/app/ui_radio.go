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
			a.say(T("This station can't play right now. Try again later."))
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
	a.playNotice(Tf("Left %s", radioLabel(name)))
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
			if a.route.page == pageRoam || (a.route.page == pageStations && a.library == lib) {
				defer bump(a.pageRev)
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
	ui.ScrollView().Key(a.route).TrackScroll(a.pageScroll).Style(s.Grow(1), a.pagePadding(top+pageGap, pagePad, bottom+48)).ScrollbarInsets(s.Pad(top, 0, bottom, 0)).Children(func() {
		// A few stations are ways of one radio, chosen with a switch by the heading;
		// more are a grid of their own under the card.
		few := len(lib.stations) > 1 && len(lib.stations) <= maxSwitchedStations
		// 先把整组选台按钮移到下一行，不能把页标题挤成竖排。
		ui.Row().Style(s.Align(s.End), s.Wrap(true)).Children(func() {
			ui.Box().Style(s.Grow(1), s.MinWidth(160)).Children(func() { a.heading(a.builtinTitle("stations"), T("Music without end")) })
			if few {
				ui.DynamicOn(a.ps.radio.Get, func(string) { a.stationSwitch(lib) })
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
		compact := ui.NewMemo(func() bool {
			// 下方还有选台区时，先为整排封面和台名留出空间。
			return compactCollection() || len(lib.stations) > maxSwitchedStations && ui.Current().Size().Get().Height < 860
		})
		ui.Dynamic(func() {
			if src, _, _ := radioParts(a.ps.radio.Get()); src == lib.id {
				a.ps.track.Get()
				a.ps.loading.Get()
				a.ps.err.Get()
			}
			a.radioCard(lib, compact.Get())
		})
		if len(lib.stations) <= maxSwitchedStations {
			return
		}
		ui.Box().Style(s.Height(20))
		a.stationGrid(lib, false)
	})
}

// maxSwitchedStations is how many stations fit a switch. The NetEase source
// offers five (four roam modes and Private DJ) and they still fit one row.
const maxSwitchedStations = 5

// stationSwitch chooses among a few stations. It shows the one playing, and
// playing one, choosing another changes to it at once.
func (a *app) stationSwitch(lib *library) {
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
	// 站名来自插件，按实际页宽限制每一格；选中条和按钮共用同一宽度。
	ideal := segmentWidth(labels)
	ui.DynamicOn(func() float32 { return min(ideal, (a.pageWidth()-4)/float32(len(labels))) }, func(width float32) {
		sizedSegments(&at, func(i int) {
			at = i
			a.stationAt = at
			if src == lib.id {
				a.playStation(lib, &lib.stations[at])
			} else {
				// 未开播时不会收到切歌通知，卡片和开始按钮要同步换到新电台。
				bump(a.pageRev)
			}
		}, nil, width, labels).Key("station").Style(s.MarginBottom(18))
	})
}

// 矮窗和缺封面的来源用同一组紧凑行，切换来源时各列仍然对齐。
func (a *app) stationGrid(lib *library, rowsOnly bool) {
	ui.DynamicOn(func() bool { return rowsOnly || ui.Current().Size().Get().Height < 780 }, func(short bool) {
		width, gap := float32(156), float32(20)
		if short {
			width, gap = 184, 10
			if a.route.page == pageRoam {
				width = 220
			}
		}
		ui.Box().Style(a.cardGrid(len(lib.stations), width), s.Gap(gap)).Children(func() {
			for i := range lib.stations {
				st := &lib.stations[i]
				if !short {
					a.stationCardFor(lib, st)
					continue
				}
				a.coverChoice(a.pal, iconRadio, st.ImageURL, st.Name, st.Description).
					Key(st.ID).Style(s.Background(a.pal.subtle), s.Hover(s.Background(a.pal.hover)), hoverColor120).
					OnClick(func() { a.playStation(lib, st) })
			}
		})
	})
}

// stationCard is a station's cover over its name: a click plays it.
func (a *app) stationCard(st *music.Station) {
	a.stationCardFor(a.library, st)
}

// stationCardFor is a station card of lib, for pages that mix sources.
func (a *app) stationCardFor(lib *library, st *music.Station) {
	a.coverCardWith(st.Name, st.ImageURL, iconRadio, st.Description, func() { a.playStation(lib, st) }).OnClick(func() {
		a.playStation(lib, st)
	})
}

// radioCard shows the song the station plays, or how to start the first.
func (a *app) radioCard(lib *library, compact bool) {
	pl := a.pl
	src, _, _ := radioParts(pl.Radio())
	onRadio := src == lib.id
	var tr *music.Track
	if onRadio {
		tr = pl.Current()
	}
	bg := ui.NewMemo(func() *ui.Bitmap {
		if tr == nil {
			return nil
		}
		return backdrop(a.art.watch(sized(tr.Album.ImageURL, 600), true))
	})
	size, pad, height := float32(232), float32(40), float32(320)
	titleSize, controlsGap := float32(30), float32(18)
	if compact {
		size, pad, height = 148, 16, 196
		titleSize, controlsGap = 24, 6
	}
	first := &lib.stations[min(a.stationAt, len(lib.stations)-1)]
	card := ui.Box().Key("radio-card").Style(s.Height(height), s.Radius(24), s.Background(s.Hex("#232328")), s.TextColor(white), s.Shadow(s.BoxShadow{X: 0, Y: 18, Blur: 44, Spread: -16, Color: a.pal.cardShade}))
	in := artIn(bg.Get)
	card.Children(func() {
		ui.Show(func() bool { return in.Get() < 1 }, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Radius(24), ui.GradientFill(ui.LinearGradient{Angle: 135, Oklab: true, From: s.Oklch(0.42, 0.14, 20), To: s.Oklch(0.3, 0.1, 300)}))
		})
		artImage(bg.Get, 24, in)
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Radius(24), ui.GradientFill(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
			{Color: s.RGBA(0, 0, 0, 0.35), At: 0},
			{Color: s.RGBA(0, 0, 0, 0.1), At: 1},
		}}))
		ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Padding(pad), s.Gap(pad), s.Align(s.Center)).Children(func() {
			a.radioCovers(tr, first.ImageURL, size)
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(8)).Children(func() {
				label := first.Name
				if onRadio {
					label = radioLabel(pl.Radio())
				}
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Icon(iconRadio).Style(s.Width(14), s.Height(14), s.TextColor(white.Alpha(0.75)))
					ui.Text(label).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(white.Alpha(0.75)), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
				})
				if tr == nil {
					pageTitle(T("Hear something new")).Style(s.FontSize(titleSize), s.SingleLine(true))
					if first.Description != "" {
						ui.Text(first.Description).Style(s.FontSize(13.5), s.TextColor(white.Alpha(0.75)), s.MaxLines(2))
					}
					ui.Row().Style(s.Margin(controlsGap, 0, 0, 0)).Children(func() {
						label := T("Start Listening")
						if a.radioStarting != "" {
							label = T("Tuning in…")
						}
						capsuleButton(iconPlay, label, white, s.Hex("#1d1d1f")).Key("start").OnClick(func() {
							a.playStation(lib, first)
						})
					})
					return
				}
				// 菜单绑定展示的单曲，沿用重复入队约定，不重新请求或替换整批漫游。
				pageTitle(tr.Name).Style(s.FontSize(titleSize), s.MaxLines(2), s.LineHeight(1.2)).ContextMenu(a.songItems(tr, ""))
				if sub, isErr := a.playbackStatusText(pl.Feedback()); sub != "" {
					color := white.Alpha(0.7)
					if isErr {
						color = white
					}
					ui.Text(sub).Style(s.FontSize(14), s.TextColor(color), s.SingleLine(true))
				} else {
					a.artistLinks(tr, white.Alpha(0.7), white, true).Style(s.FontSize(14), s.SingleLine(true))
				}
				ui.Row().Style(s.Gap(14), s.Align(s.Center), s.Margin(controlsGap, 0, 0, -8)).Children(func() {
					a.likeButton(tr, 20, white.Alpha(0.8))
					play := pressGlass(ui.ButtonBase(), 999).Key("play").Style(s.Width(56), s.Height(56), s.Align(s.Center), s.Justify(s.Center), s.Radius(999), s.Background(white), s.TextColor(s.Hex("#1d1d1f"))).Label(T("Play/Pause"))
					play.Style(s.Pressed(s.Scale(0.92)), s.Hover(s.Scale(1.05)), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
					play.Children(func() { playPause(a.ps.playing.Get, 22) })
					play.OnClick(func() {
						pl.TogglePlay()
					})
					iconButton(iconNext, 20, white.Alpha(0.8), T("Next")).Key("next").OnClick(func() {
						pl.Next()
					})
				})
			})
		})
	})
}

// radioCovers stacks the cover playing over the next one's, which peeks out
// behind it, tilted.
func (a *app) radioCovers(tr *music.Track, stationArt string, size float32) {
	ui.Box().Style(s.Width(size+36), s.Height(size), s.NoShrink(true)).Children(func() {
		var next *music.Track
		if tr != nil {
			if order, at := a.pl.PlayOrder(); at >= 0 && at+1 < len(order) {
				next = &a.pl.Queue()[order[at+1]]
			}
		}
		if next != nil {
			back := ui.Box().Key(next.ID).Style(s.Position(s.Absolute), s.Top(16), s.Left(36), s.Width(size-32), s.Height(size-32), s.Radius(14), s.Opacity(0.55), s.Background(white.Alpha(0.12)), s.Shadow(s.BoxShadow{X: 0, Y: 10, Blur: 24, Spread: -8, Color: s.RGBA(0, 0, 0, 0.4)}))
			back.Style(s.Pose(s.Transform{Rotate: 6, X: 14}), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 500 * time.Millisecond, Bounce: 0.2}}}))
			back.Children(func() { a.coverFill(next.Album.ImageURL, 400, 14) })
		}
		front := ui.Box().Key("front").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(size), s.Height(size), s.Radius(16), s.Background(white.Alpha(0.12)), s.Shadow(s.BoxShadow{X: 0, Y: 20, Blur: 44, Spread: -10, Color: s.RGBA(0, 0, 0, 0.55)}))
		if tr == nil {
			if stationArt != "" {
				front.Children(func() { a.coverFill(stationArt, 600, 16) })
				return
			}
			front.Style(s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(iconRadio).Style(s.Width(64), s.Height(64), s.TextColor(white.Alpha(0.85)))
			})
			return
		}
		scale := float32(1)
		if !a.pl.Playing() {
			scale = 0.94
		}
		front.Style(s.Pose(s.Transform{Scale: scale}), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 600 * time.Millisecond, Bounce: 0.25}}}))
		front.Children(func() {
			ui.Box().Key(tr.ID).Style(s.Width(s.Fill), s.Height(s.Fill)).Style(s.Enter(s.Scale(0.92)), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true})).
				Children(func() { a.coverFill(tr.Album.ImageURL, 600, 16) })
		})
	})
}

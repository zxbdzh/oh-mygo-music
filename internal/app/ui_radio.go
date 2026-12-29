package app

import (
	"slices"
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

// 站点少时先选台再试听，长目录直接播放点中的站点，保持筛选框可用。
func (a *app) stationsPage() {
	lib := a.library
	if !lib.stationsOnce && !lib.stationsBusy {
		a.centered(lib.stationsErr, func() { a.loadStations(lib) })
		return
	}
	top, bottom := a.insets()
	ui.ScrollView().Key(a.route).TrackScroll(a.pageScroll).Style(s.Grow(1), a.pagePadding(top+pageGap, pagePad, bottom+48)).ScrollbarInsets(s.Pad(top, 0, bottom, 0)).Children(func() {
		// 少量模式保留选台后试听的开关，目录较长时直接展示可搜索的站点。
		many := len(lib.stations) > maxSwitchedStations
		query := ui.NewSignal("")
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.MarginBottom(18), s.Wrap(true)).Children(func() {
			pageTitle(a.builtinTitle("stations")).Style(s.Grow(1), s.Shrink(1), s.MinWidth(120), s.SingleLine(true))
			if many {
				a.filterField(a.pal, 34).Style(s.Width(196)).Children(func() {
					filterInput(a.pal, query, T("Filter stations"), nil, nil)
				})
			}
			a.sectionMore(T("Mixed Radio")).Key("to-roam").OnClick(func() { a.open(route{page: pageRoam}) })
		})
		if !many && len(lib.stations) > 1 {
			ui.DynamicOn(a.ps.radio.Get, func(string) { a.stationSwitch(lib) })
		}
		if !lib.stationsOnce {
			a.playlistCardsSkeleton(a.pageShimmer(), a.columns(156), 156, false)
			return
		}
		if len(lib.stations) == 0 {
			a.empty(T("No stations yet"))
			return
		}
		ui.Dynamic(func() {
			if src, _, _ := radioParts(a.ps.radio.Get()); src == lib.id {
				a.ps.track.Get()
				a.ps.loading.Get()
				a.ps.err.Get()
			} else if many {
				return
			}
			a.radioCard(lib, compactCollection() || many)
			if many {
				ui.Box().Style(s.Height(18))
			}
		})
		if many {
			ui.Dynamic(func() {
				q := strings.TrimSpace(strings.ToLower(query.Get()))
				stations := lib.stations
				if q != "" {
					stations = nil
					for _, st := range lib.stations {
						if playlistMatch(q, st.Name) || strings.Contains(strings.ToLower(st.Description), q) {
							stations = append(stations, st)
						}
					}
				}
				if len(stations) == 0 {
					a.empty(T("Nothing found"))
					return
				}
				a.stationGrid(stations)
			})
		}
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

// 矮窗和没有封面的站点用紧凑行，给选台和说明留出空间。
func (a *app) stationGrid(stations []music.Station) {
	rowsOnly := slices.ContainsFunc(stations, func(st music.Station) bool { return st.ImageURL == "" })
	ui.DynamicOn(func() bool { return rowsOnly || ui.Current().Size().Get().Height < 780 }, func(short bool) {
		width, gap := float32(192), float32(20)
		if short {
			width, gap = 184, 10
		}
		ui.Box().Style(a.cardGrid(len(stations), width), s.Gap(gap)).Children(func() {
			for i := range stations {
				st := &stations[i]
				if !short {
					a.stationCard(st)
					continue
				}
				card := a.coverChoice(a.pal, iconRadio, st.ImageURL, st.Name, st.Description).
					Key(st.ID).Style(s.Background(a.pal.subtle), s.Hover(s.Background(a.pal.hover)), hoverColor120).
					OnClick(func() { a.playStation(a.library, st) })
				a.stationHint(card, a.library, st)
			}
		})
	})
}

// stationCard is a station's cover over its name: a click plays it.
func (a *app) stationCard(st *music.Station) {
	lib := a.library
	card := a.coverCardWith(st.Name, st.ImageURL, iconRadio, st.Description, func() { a.playStation(lib, st) }).OnClick(func() {
		a.playStation(lib, st)
	})
	a.stationHint(card, lib, st)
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
	p := a.pal
	size, pad := float32(206), float32(32)
	titleSize, controlsGap := float32(30), float32(14)
	if compact {
		size, pad = 136, 16
		titleSize, controlsGap = 23, 6
	}
	first := &lib.stations[min(a.stationAt, len(lib.stations)-1)]
	ui.Row().Key("radio-card").Style(s.Radius(16), s.Background(p.subtle), s.Padding(pad), s.Gap(pad), s.Align(s.Center)).Children(func() {
		art := ui.Box()
		a.stationHint(art, lib, first)
		art.Children(func() { a.radioCovers(tr, first.ImageURL, size) })
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(8)).Children(func() {
			label := first.Name
			if onRadio {
				label = radioLabel(pl.Radio())
			}
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Icon(iconRadio).Style(s.Width(14), s.Height(14), s.TextColor(p.muted))
				ui.Text(label).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.muted), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
			})
			if tr == nil {
				pageTitle(T("Hear something new")).Style(s.FontSize(titleSize), s.SingleLine(true)).TooltipTruncated()
				if first.Description != "" {
					ui.Text(first.Description).Style(s.FontSize(13.5), s.TextColor(p.muted), s.MaxLines(2))
				}
				ui.Row().Style(s.Margin(controlsGap, 0, 0, 0)).Children(func() {
					label := T("Start Listening")
					if a.radioStarting != "" {
						label = T("Tuning in…")
					}
					capsuleButton(iconPlay, label, p.text, p.bg).Key("start").OnClick(func() {
						a.playStation(lib, first)
					})
				})
				return
			}
			// 菜单绑定展示的单曲，沿用重复入队约定，不重新请求或替换整批漫游。
			a.trackHint(pageTitle(tr.Name).Style(s.FontSize(titleSize), s.MaxLines(2), s.LineHeight(1.2)).ContextMenu(a.songItems(tr, "")), tr, false)
			if sub, isErr := a.playbackStatusText(pl.Feedback()); sub != "" {
				color := p.muted
				if isErr {
					color = alertInk
				}
				ui.Text(sub).Style(s.FontSize(14), s.TextColor(color), s.SingleLine(true))
			} else {
				a.artistLinks(tr, p.muted, p.text, true).Style(s.FontSize(14), s.SingleLine(true))
			}
			ui.Row().Style(s.Gap(14), s.Align(s.Center), s.Margin(controlsGap, 0, 0, -8)).Children(func() {
				a.likeButton(tr, 20, p.text)
				play := pressGlass(ui.ButtonBase(), 999).Key("play").Style(s.Width(56), s.Height(56), s.Align(s.Center), s.Justify(s.Center), s.Radius(999), s.Background(p.text), s.TextColor(p.bg)).Label(T("Play/Pause"))
				play.Style(s.Pressed(s.Scale(0.92)), s.Hover(s.Scale(1.05)), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
				play.Children(func() { playPause(a.ps.playing.Get, 22) })
				play.OnClick(func() {
					pl.TogglePlay()
				})
				next := iconButton(iconNext, 20, p.text, T("Next")).Key("next")
				a.skipHint(next, false, T("Next"))
				next.OnClick(func() {
					pl.Next()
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
		url := stationArt
		if tr != nil {
			url = tr.Album.ImageURL
		}
		front := ui.Box().Key("front").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(size), s.Height(size), s.Radius(16), s.Background(a.pal.sidebar), a.coverShadow(url))
		if tr == nil {
			if stationArt != "" {
				front.Children(func() { a.coverFill(stationArt, 600, 16) })
				return
			}
			front.Style(s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(iconRadio).Style(s.Width(64), s.Height(64), s.TextColor(a.pal.muted))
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

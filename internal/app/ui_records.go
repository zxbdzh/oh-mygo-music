package app

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

type recordView struct {
	mode *ui.Signal[int]
	// 刷新、切换主题和返回时按当前来源下的作品恢复，不能沿用旧列表下标。
	page route
	id   string
	by   int
}

func (a *app) recordSwitcher(v *recordView, first string) {
	mode := ensureSignal(&v.mode)
	selected := mode.Peek()
	a.browseTabs(&selected, mode.Set, first, T("Record shelf"), T("Coverflow")).Key("record-mode")
}

func (a *app) localRecordSwitch(pl *music.Playlist) {
	if a.library.id == local.ID && len(pl.Tracks) > 0 {
		ui.Row().Style(s.Margin(4, 0, 12, 0), s.Gap(10), s.Align(s.Center)).Children(func() {
			a.recordSwitcher(&a.localRecords, T("Songs"))
			if query := strings.TrimSpace(a.localSearch.query); a.localRecords.mode.Peek() != 0 && query != "" {
				ui.Text(query).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.TextColor(a.pal.muted)).TooltipTruncated()
				iconButton(iconX, 14, a.pal.muted, T("Clear Search")).OnClick(a.closeLocalSearch)
			}
		})
	}
}

func (a *app) localRecordPage(pl *music.Playlist) bool {
	if a.library.id != local.ID || len(pl.Tracks) == 0 {
		return false
	}
	mode := ensureSignal(&a.localRecords.mode).Get()
	if mode == 0 {
		return false
	}
	search := a.localSearchFor()
	open := ensureSignal(&search.open).Get()
	a.scrollPage(func() {
		ui.Column().Style(s.Padding(0, 12)).Children(func() {
			pageTitle(pl.Name)
			a.localRecordSwitch(pl)
			tracks := pl.Tracks
			if open {
				tracks = filterTracks(search.query, tracks)
			}
			if len(tracks) == 0 {
				a.noMatchNote()
				return
			}
			a.trackRecords(&a.localRecords, pl.Name, tracks, mode)
		})
	})
	return true
}

func (a *app) savedRecordViews(lib *library) {
	mode := ensureSignal(&lib.savedRecords.mode).Get()
	albums := shelfMatches(lib.albumFilter.Get(), lib.savedAlbums, func(al *music.Album) string {
		return al.Name + " " + artistNames(al.Artists)
	})
	if len(albums) == 0 {
		a.empty(T("Nothing found"))
		return
	}
	if mode == 0 {
		a.albumGrid(albums)
		return
	}
	a.records(&lib.savedRecords, mode, len(albums), func(i int) music.Album { return albums[i] }, func(i int) {
		if a.can("album") && albums[i].ID != "" {
			a.open(route{page: pageAlbum, id: albums[i].ID, src: lib.id})
		}
	})
}

func (a *app) trackRecords(v *recordView, title string, tracks []music.Track, mode int) {
	a.records(v, mode, len(tracks), func(i int) music.Album {
		tr := &tracks[i]
		return music.Album{ID: tr.ID, Name: tr.Name, Artists: tr.Artists, ImageURL: tr.Album.ImageURL, Released: tr.Album.Released}
	}, func(i int) { a.playTrackFrom(title, tracks, i) })
}

func recordYear(date string) string {
	if len(date) < 4 || date[0] < '1' || date[0] > '9' {
		return ""
	}
	if _, err := strconv.Atoi(date[:4]); err != nil {
		return ""
	}
	return date[:4]
}

// 排序只移动索引，播放沿用筛选后的原始队列和来源。
func (a *app) records(v *recordView, mode, count int, item func(int) music.Album, activate func(int)) {
	if count == 0 {
		return
	}
	lib, r := a.library, a.route
	order := make([]int, count)
	selected := 0
	var years bool
	for i := range order {
		order[i] = i
		al := item(i)
		years = years || recordYear(al.Released) != ""
		if v.page == r && v.id != "" && v.id == al.ID {
			selected = i
		}
	}
	sortBy := func(by int) {
		slices.SortFunc(order, func(i, j int) int {
			x, y := item(i), item(j)
			if by == 1 {
				if c := cmp.Compare(recordYear(y.Released), recordYear(x.Released)); c != 0 {
					return c
				}
			}
			return cmp.Or(cmp.Compare(x.Name, y.Name), cmp.Compare(i, j))
		})
	}
	by := 0
	if mode == 1 {
		if years {
			by = v.by
		}
		sortBy(by)
	}
	at := ui.NewSignal(slices.Index(order, selected))
	sorted := ui.NewSignal(by)
	selectAt := func(i int) {
		i = max(0, min(count-1, i))
		v.page, v.id = r, item(order[i]).ID
		at.Set(i)
	}
	turn := func(delta int) { selectAt(at.Peek() + delta) }
	open := func() {
		if a.library == lib && a.route == r {
			activate(order[at.Peek()])
		}
	}
	ui.Shortcut(0, ui.KeyLeft, func() { turn(-1) })
	ui.Shortcut(0, ui.KeyRight, func() { turn(1) })
	ui.Shortcut(0, ui.KeyEnter, open)
	if mode == 1 && years {
		row := ui.Row().Style(s.AlignSelf(s.Center)).Focusable()
		row.Children(func() {
			a.browseTabs(&by, func(i int) {
				current := order[at.Peek()]
				v.by = i
				sortBy(i)
				selectAt(slices.Index(order, current))
				sorted.Set(i)
				// 排序完成后，方向键继续翻唱片。
				row.Focus()
			}, T("By title"), T("By year")).Key("record-sort")
		})
	}
	p := a.pal
	var wheel float32
	ui.Dynamic(func() {
		sorted.Get()
		pos := at.Get()
		w := min(1440, a.pageWidth())
		h := ui.Current().Size().Get().Height
		size := min(w*.38, max(130, min(520, (h-382)*.8)))
		height := size + 42
		area := ui.Box().Key("records").Style(s.Width(w), s.Height(height), s.AlignSelf(s.Center), s.MarginTop(max(0, min(110, (h-height-370)*.28))), s.Overflow(s.Clip))
		area.OnScroll(func(ev ui.ScrollEvent) bool {
			delta := ev.DY
			if ev.DX*ev.DX > delta*delta {
				delta = ev.DX
			}
			if ev.Momentum {
				return true
			}
			wheel += delta
			if !ev.Precise || wheel*wheel >= wallWheelNotch*wallWheelNotch {
				turn(cmp.Compare(wheel, float32(0)))
				wheel = 0
			}
			return true
		})
		area.Children(func() {
			if mode == 1 {
				ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(12), s.Height(10), s.Radius(4), s.Background(p.press), s.Shadow(s.BoxShadow{Y: 6, Blur: 10, Color: p.cardShade}))
			}
			step := size * .34
			if mode == 1 {
				step = size * .19
			}
			for d := int(w/(2*step)) + 1; d >= 0; d-- {
				for _, side := range []int{-1, 1} {
					i := pos + side*d
					if i < 0 || i >= count || d == 0 && side < 0 {
						continue
					}
					edge, x, y, angle := size, w/2, float32(16), float32(0)
					if d > 0 {
						edge = size * max(.45, .87-.08*float32(d))
						y = (height - edge) / 2
						angle = -float32(side) * 52
						if mode == 1 {
							edge = size * .82
							y = height - 22 - edge
							angle = -float32(side) * 68
						}
						x += float32(side) * (size*.65 + step*float32(d-1))
					}
					if x+edge/2 < 0 || x-edge/2 > w {
						continue
					}
					al := item(order[i])
					card := ui.ButtonBase().Key(order[i]).Label(al.Name).Style(
						s.Position(s.Absolute), s.Left(x-edge/2), s.Top(y), s.Width(edge), s.Height(edge),
						s.Align(s.Center), s.Justify(s.Center), s.Radius(7), s.Background(p.press.Over(p.bg)),
						s.Shadow(s.BoxShadow{Y: 7, Blur: 14, Color: p.cardShade}),
						s.Pose(s.Transform{Scale: 1, RotateY: angle, Perspective: 4 * size}))
					var start float32
					var dragged bool
					card.OnPointer(func(ev ui.PointerEvent) {
						switch ev.Kind {
						case ui.PointerPress:
							start, dragged = ev.X, false
						case ui.PointerRelease:
							if dx := start - ev.X; dx*dx > 24*24 {
								dragged = true
								turn(cmp.Compare(dx, float32(0)))
							}
						}
					}).OnClick(func() {
						if dragged {
							return
						}
						if i == pos {
							open()
						} else {
							selectAt(i)
						}
					}).Children(func() {
						ui.Text("♫").Style(s.FontSize(edge*.27), s.TextColor(p.muted))
						if al.ImageURL != "" {
							a.coverFill(al.ImageURL, 400, 7)
						}
					})
				}
			}
		})
		al := item(order[pos])
		ui.Row().Style(s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
			iconButton(iconBack, 16, p.muted, T("Previous record")).OnClick(func() { turn(-1) })
			ui.Column().Style(s.Width(min(580, w*.64)), s.Align(s.Center), s.Gap(3)).Children(func() {
				ui.Text(al.Name).Style(s.MaxWidth(min(580, w*.64)), s.FontWeight(600), s.FontSize(16), s.SingleLine(true))
				meta := []string{artistNames(al.Artists), recordYear(al.Released), fmt.Sprintf("%d / %d", pos+1, count)}
				ui.Text(strings.Join(slices.DeleteFunc(meta, func(v string) bool { return v == "" }), " · ")).Style(s.MaxWidth(min(580, w*.64)), s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
			})
			iconButton(iconForward, 16, p.muted, T("Next record")).OnClick(func() { turn(1) })
		})
	})
}

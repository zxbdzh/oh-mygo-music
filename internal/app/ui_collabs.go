package app

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

var iconCollab = strokeIcon(`<circle cx="5" cy="15" r="3"/><circle cx="13" cy="5" r="3"/><circle cx="19" cy="18" r="3"/><path d="M7 12.5l4-5m3.5 0 3 8M8 16l8 1.5"/>`)
var iconCollabMinus = strokeIcon(`<path d="M5 12h14"/>`)

// 合作人的头像只在歌手页里，曲目署名不带。一次只补查一位，隔几秒再查下一位；
// 任何一次失败（含平台限流）都立即停止，不再自动重试，由用户点重试决定。
const collabAvatarGap = 4 * time.Second

func (a *app) collabAvatars(lib *library, d *collabState, g *collabMap) {
	if a.route.page != pageCollabs || a.route.src != lib.id || a.library != lib || lib.id == local.ID || !lib.can("artist") {
		return
	}
	if d.avatarTried == nil {
		d.avatarTried = map[string]bool{}
	}
	if key := d.avatarBusy; key != "" {
		ar := lib.artists[g.people[key].ID]
		if ar == nil || ar.loading {
			return
		}
		d.avatarBusy, d.avatarTried[key] = "", true
		if ar.page == nil {
			d.avatarStopped = true
			return
		}
		sessionAfter(collabAvatarGap, func() {
			if a.route.page == pageCollabs && a.route.src == lib.id && a.library == lib && &lib.connections == d {
				bump(a.pageRev)
			}
		})
		return
	}
	if d.avatarStopped {
		return
	}
	names := g.neighbors(d.view)
	for _, key := range names[:min(9, len(names))] {
		if d.avatarTried[key] {
			continue
		}
		ar := g.people[key]
		if ar.ID == "" || lib.artists[ar.ID] != nil {
			d.avatarTried[key] = true
			continue
		}
		d.avatarBusy = key
		a.loadArtist(lib, ar.ID)
		return
	}
}

func (a *app) collaborationPage() {
	lib, p, r := a.library, a.pal, a.route
	d := &lib.connections
	if d.route != r {
		*d = collabState{route: r, root: music.Artist{ID: r.id, Name: r.query}, avatarBusy: d.avatarBusy, avatarStopped: d.avatarStopped, avatarTried: d.avatarTried}
	}
	g := lib.collabIndex(d.seed)
	root := g.artist(d.root)
	if d.view.center == "" || g.people[d.view.center].Name == "" {
		d.view = collabView{center: root, zoom: 1}
	}
	a.collabAvatars(lib, d, g)
	state := ui.NewSignal(d.view)
	set := func(v collabView) {
		d.view = v
		state.Set(v)
	}
	move := func(v collabView) {
		if v == d.view {
			return
		}
		d.previous = append(d.previous, d.view)
		if len(d.previous) > 48 {
			d.previous = d.previous[1:]
		}
		set(v)
	}
	review := a.atlasReview(lib)
	size := ui.Current().Size()
	top, bottom := a.insets()
	ui.Column().Style(s.Grow(1), s.MinHeight(0), a.pagePadding(top+pageGap, pagePad, bottom+12), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
			toolPageTitle(T("Collaborations"))
			ui.Spacer()
			ui.DynamicOn(func() int { return state.Get().kind }, func(kind int) {
				segmented(&kind, func(i int) {
					move(collabView{center: d.view.center, kind: i, zoom: 1})
				}, T("Co-performers"), T("Songwriters"), T("Producers"))
			})
		})
		ui.Text(T("Loaded songs from this source · Select a line for songs or an artist to recenter")).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
		ui.Dynamic(func() {
			w := a.pageWidth()
			h := max(210, size.Get().Height-top-bottom-156)
			panel := min(390, max(233, w*.335))
			width := w - panel - 22
			ui.Row().Style(s.Align(s.Start), s.Gap(20), s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Column().Style(s.Width(width), s.Gap(7)).Children(func() {
					a.collabCanvas(g, state, width, h, func(key string) {
						v := d.view
						if key == v.center {
							v.zoom, v.x, v.y = 1, 0, 0
							set(v)
							return
						}
						move(collabView{center: key, kind: v.kind, pair: partners(key, v.center), zoom: 1})
						ar := g.people[key]
						if lib.id != local.ID && ar.ID != "" && lib.can("artist") {
							a.loadArtist(lib, ar.ID)
						}
					}, func(pair creditPair) { v := d.view; v.pair = pair; move(v) }, set)
					ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						iconButton(iconBack, 15, p.muted, T("Previous view")).Disabled(func() bool { state.Get(); return len(d.previous) == 0 }).OnClick(func() {
							if n := len(d.previous); n > 0 {
								v := d.previous[n-1]
								d.previous = d.previous[:n-1]
								set(v)
							}
						})
						iconButton(iconTarget, 16, p.muted, T("Return to first artist")).OnClick(func() { move(collabView{center: root, kind: d.view.kind, zoom: 1}) })
						if d.avatarBusy != "" {
							ui.Text(T("Loading avatars…")).Style(s.FontSize(12), s.TextColor(p.muted), s.Margin(6, 0, 0, 4))
						} else if d.avatarStopped {
							ui.Text(T("Avatar loading paused")).Style(s.FontSize(12), s.TextColor(p.muted), s.Margin(6, 0, 0, 4))
							actionButton(T("Retry")).OnClick(func() {
								// 重试只重发失败的歌手：清掉它们的加载记录，重新排队。
								for key := range d.avatarTried {
									if id := g.people[key].ID; id != "" {
										if ar := lib.artists[id]; ar != nil && ar.page == nil && !ar.loading {
											delete(lib.artists, id)
										}
									}
								}
								d.avatarStopped, d.avatarTried = false, map[string]bool{}
								bump(a.pageRev)
							})
						}
						ui.Spacer()
						for _, step := range []float32{-.2, .2} {
							if step > 0 {
								ui.Text(func() string { return fmt.Sprintf("%.0f%%", 100*state.Get().zoom) }).Style(s.FontSize(12), s.TextColor(p.muted))
							}
							icon, label := iconPlus, T("Zoom in on map")
							if step < 0 {
								icon, label = iconCollabMinus, T("Zoom out of map")
							}
							iconButton(icon, 15, p.muted, label).Key(label).OnClick(func() { v := d.view; v.zoom = max(.65, min(2.4, v.zoom+step)); set(v) })
						}
						actionButton(T("Reset")).OnClick(func() { v := d.view; v.zoom, v.x, v.y = 1, 0, 0; set(v) })
					})
				})
				ui.Column().Style(s.Width(panel), s.Height(h+38), s.MinHeight(0), s.Gap(9)).Children(func() {
					// 平移、缩放不重建作品列表，不丢失滚动位置。
					ui.DynamicOn(func() collabView { v := state.Get(); v.x, v.y, v.zoom = 0, 0, 0; return v }, func(v collabView) {
						neighbors := g.neighbors(v)
						if len(neighbors) == 0 {
							if ar := lib.artists[g.people[v.center].ID]; ar != nil && ar.loading || lib.id == local.ID && lib.browses["songs"] != nil && lib.browses["songs"].loading {
								ui.Text(T("Loading…"))
								return
							}
							ui.Text(T("No matching credits in loaded songs")).Style(s.TextColor(p.muted), s.FontSize(14))
							if ar := lib.artists[g.people[v.center].ID]; ar != nil && ar.err != "" {
								ui.Text(ar.err).Style(s.MaxLines(3))
								actionButton(T("Retry")).OnClick(func() { a.loadArtist(lib, g.people[v.center].ID); bump(a.pageRev) })
							}
							return
						}
						if len(g.works[v.kind][v.pair]) == 0 {
							v.pair = partners(v.center, neighbors[0])
						}
						u, y := v.pair.left, v.pair.right
						if y == v.center {
							u, y = y, u
						}
						title := g.people[u].Name + " × " + g.people[y].Name
						tracks := g.tracks(v, lib.id)
						ui.Text(title).Style(s.FontSize(20), s.FontWeight(650), s.SingleLine(true)).TooltipTruncated()
						ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.Text(i18n.Songs(len(tracks))).Style(s.TextColor(p.muted), s.FontSize(13))
							ui.Spacer()
							actionButton(T("Change pair")).Menu(func(m *ui.Menu) {
								for _, name := range neighbors {
									pair := partners(v.center, name)
									m.Item(g.people[name].Name + " · " + i18n.Songs(len(g.works[v.kind][pair]))).Checked(pair == v.pair).OnClick(func() { next := d.view; next.pair = pair; move(next) })
								}
							})
						})
						ui.List(tracks, func(tr music.Track) string { return tr.ID }, func(tr music.Track, row ui.ListRow) {
							ui.ButtonBase().Label(tr.Name).Disabled(tr.Unavailable).ContextMenu(a.songItems(&tr, "")).Style(s.Height(51), s.Align(s.Center), s.PaddingX(5), s.Gap(9), s.Radius(8), s.Hover(s.Background(p.hover))).OnClick(func() {
								a.playTrackFrom(title, tracks, row.Index())
							}).Children(func() {
								a.cover(tr.Album.ImageURL, 96, 37, 6)
								ui.Text(tr.Name).Style(s.FontSize(14), s.MinWidth(0), s.Grow(1), s.SingleLine(true)).TooltipTruncated()
								ui.Text(recordYear(tr.Album.Released)).Style(s.FontSize(12), s.TextColor(p.muted))
							})
						}).Key(v.pair).Style(s.Height(float32(max(1, int((h-108)/51))*51)), s.MinHeight(0))
						playable := atlasTracks(lib.id, tracks)
						ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
							capsuleButton(iconPlay, T("Play All"), p.text, p.bg).Style(s.PaddingX(10)).Disabled(len(playable) == 0).OnClick(func() { a.playQueueFrom(title, playable, 0) })
							if lib.can("addToPlaylist") {
								capsuleButton(iconPlus, T("Save as playlist"), p.hover, p.text).Style(s.PaddingX(10)).Disabled(len(playable) == 0).OnClick(func() { review(title, playable) })
							}
						})
					})
				})
			})
		})
	})
}

package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// A section whose cards come as a pager shows them a page at a time, as wide as
// the row: the pointer turns the pages, as do Left and Right, and the arrows
// beside the section's title. The last page asks the source for the next batch
// of them, which pages that come after it hold, so the row pages on without
// leaving the page it is on.

// pagerGlide is how a pager goes to the page it was turned to.
var pagerGlide = ui.Animation{Spring: ui.SpringOptions{Duration: 420 * time.Millisecond, Bounce: 0.08}}

const modeRowGap = 16

// pagerState is a pager's place, and the cards its pages hold beyond the first
// batch, which is what the section came with.
type pagerState struct {
	width    float32
	capacity int
	cards    []any    // music.Station, music.Playlist, or music.Link in batch order
	next     string   // the page of the next batch of cards, none at the end
	loading  bool     // the next batch is being asked for
	err      string   // why the next batch didn't come
	off      ui.Point // where the cards rest, dragged sideways
	by       float32  // how far a swipe across them has gone
}

// seed takes the cards the section came with, once.
func (ps *pagerState) seed(sec *music.Section) {
	if sec == nil {
		return
	}
	for _, card := range sec.Stations {
		ps.cards = append(ps.cards, card)
	}
	for _, card := range sec.Playlists {
		ps.cards = append(ps.cards, card)
	}
	for _, card := range sec.Links {
		ps.cards = append(ps.cards, card)
	}
	ps.next = sec.NextPage
}

// count is how many cards the pager holds.
func (ps *pagerState) count() int { return len(ps.cards) }

// pages is how many pages the cards make, cols across.
func (ps *pagerState) pages(capacity int) int {
	capacity = max(1, capacity)
	return max(1, (ps.count()+capacity-1)/capacity)
}

// page is the page shown: the one the cards rest nearest to.
func (ps *pagerState) page(width float32, pages int) int {
	if width <= 0 {
		return 0
	}
	at := int((-ps.off.X + width/2) / width)
	return min(max(at, 0), pages-1)
}

// turn goes dir pages on, or back, as far as the pages reach.
func (ps *pagerState) turn(dir int, width float32, pages int) {
	at := min(max(ps.page(width, pages)+dir, 0), pages-1)
	ps.off = ui.Point{X: -float32(at) * width}
	ps.by = 0
}

// 缩放后按原页首卡重新对齐；旧像素偏移不能直接当作新宽度的整页。
func (ps *pagerState) reflow(width float32, capacity int) {
	if ps.width == width && ps.capacity == capacity {
		return
	}
	if ps.capacity > 0 {
		first := ps.page(ps.width, ps.pages(ps.capacity)) * ps.capacity
		ps.off = ui.Point{X: -float32(first/capacity) * width}
		ps.by = 0
	}
	ps.width, ps.capacity = width, capacity
}

// swipe turns a page once a swipe across the cards has gone far enough: to the
// left for the one after, to the right for the one before.
func (ps *pagerState) swipe(dx, width float32, pages int) {
	if width <= 0 {
		return
	}
	ps.by -= dx
	switch {
	case ps.by <= -width/4:
		ps.turn(1, width, pages)
	case ps.by >= width/4:
		ps.turn(-1, width, pages)
	}
}

// pagerSnap comes to rest a page at a time.
func pagerSnap(width float32, pages int) func(ui.Point) ui.Point {
	if pages < 2 {
		return func(ui.Point) ui.Point { return ui.Point{} }
	}
	points := make([]ui.Point, pages)
	for i := range points {
		points[i] = ui.Point{X: -float32(i) * width}
	}
	return ui.Nearest(points...)
}

// pageWidth is how wide a pager's page is: the row's cards across, from edge to
// edge of the page.
// pageWidth 在窗口刚创建、尺寸还没测出来时会是负数；取正值，
// 否则分页器的可拖动范围会得到负宽度而 panic。
func (a *app) pageWidth() float32 {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, _ := sz.Width, sz.Height
	return max(1, w-sidebarWidth-2*pagePad)
}

// pagerStores is where a page's pagers keep their places, made as it shows.
func (a *app) pagerStores(lib *library, pageID string) map[int]*pagerState {
	if lib == nil {
		return nil
	}
	if pageID == "" {
		if lib.homePagers == nil {
			lib.homePagers = map[int]*pagerState{}
		}
		return lib.homePagers
	}
	d := lib.browses[pageID]
	if d == nil {
		return nil
	}
	if d.pagers == nil {
		d.pagers = map[int]*pagerState{}
	}
	return d.pagers
}

// pagerOf is the place of a section's pager, made with the cards it came with.
func (a *app) pagerOf(lib *library, pageID string, section int, sec *music.Section) *pagerState {
	store := a.pagerStores(lib, pageID)
	if store == nil {
		return nil
	}
	ps := store[section]
	if ps == nil {
		ps = &pagerState{}
		ps.seed(sec)
		store[section] = ps
	}
	return ps
}

// loadPager asks the source for the next batch of a pager's cards, which its
// pages go on with once it comes.
func (a *app) loadPager(lib *library, pageID string, section int, page string) {
	store := a.pagerStores(lib, pageID)
	ps := store[section]
	if ps == nil || ps.loading || page == "" {
		return
	}
	ps.loading, ps.err = true, ""
	epoch := lib.pageEpoch
	go func() {
		b, err := answered(lib.src.Browse(page))
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) || a.pagerStores(lib, pageID)[section] != ps {
				return
			}
			ps.loading = false
			if err != nil {
				ps.err = a.problem(lib, err, T("Couldn't load more of these cards"), "Browse")
				return
			}
			a.sourceResult(lib, "Browse", nil)
			ps.err = ""
			if b != nil {
				for _, sec := range b.Sections {
					// The page is the next batch of the rows that page: those
					// of them a source marks as pages, not a row of modes
					// above them.
					if !sec.Pager || len(sec.Stations)+len(sec.Playlists)+len(sec.Links) == 0 {
						continue
					}
					// A source that expired the cards behind them starts the
					// pages over rather than showing them after the new first
					// batch.
					if sec.ResetPager {
						ps.cards, ps.off, ps.by = nil, ui.Point{}, 0
					}
					ps.seed(&sec)
					return
				}
			}
			ps.next = ""
		})
	}()
}

// cardPager shows a section's cards a page at a time.
func (a *app) cardPager(pageID string, section, cols, capacity int, sec *music.Section) {
	c := ui.Current()
	lib := a.library
	ps := a.pagerOf(lib, pageID, section, sec)
	if ps == nil {
		return
	}
	n, width := ps.count(), a.pageWidth()
	pages := ps.pages(capacity)
	at := ps.page(width, pages)
	// What comes after the last page is asked for as it shows, so turning to
	// it finds the cards there. A batch that failed waits for the arrow to ask
	// for it again rather than asking every frame.
	if ps.next != "" && !ps.loading && ps.err == "" && at >= pages-1 {
		a.loadPager(lib, pageID, section, ps.next)
	}
	// No room under it: the list keeps its own, and the page's rows fit a
	// window with the one the row above takes already.
	// TODO(mygo 1.0): .Width(width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	box := ui.Box().Key(pagerKey{pageID, section}).Style(s.Width(width), s.NoShrink(true), s.Overflow(s.Clip), s.Margin(0, 12, 0, 12))
	// The keys turn the pages of the pager a page shows, whatever the focus is
	// on, as the app's own keys do. A field taking them still comes first.
	// TODO(mygo 1.0): c.OnWindowShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown
	c.OnWindowShortcut(0, ui.KeyLeft, func() { ps.turn(-1, width, pages) })
	c.OnWindowShortcut(0, ui.KeyRight, func() { ps.turn(1, width, pages) })
	box.Children(func() {
		// TODO(mygo 1.0): .Width(float32(pages) * width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		row := ui.Row().Key(pagerRowKey{pageID, section}).Style(s.Width(float32(pages)*width), s.NoShrink(true))
		if ps.capacity > 0 {
			// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
			row.AlignItems(s.Start) // 续批末页只有一行时也从标题下方开始，不随前页高度垂直居中。
		}
		row.Draggable(&ps.off, ui.DraggableOptions{
			Axis:      ui.Horizontal,
			Bounds:    &ui.Rect{X: -float32(pages-1) * width, W: float32(pages-1) * width},
			Snap:      pagerSnap(width, pages),
			Animation: pagerGlide,
		})
		// A swipe across the cards, two fingers on the trackpad, turns them too.
		// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
		row.HandleInput(func(ev ui.InputEvent) bool {
			// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
			if ev.Kind != ui.InputScroll || ev.Momentum || ev.DX*ev.DX <= ev.DY*ev.DY {
				return false
			}
			ps.swipe(ev.DX, width, pages)
			return true
		})
		row.Children(func() {
			var tracks []s.Track
			if ps.capacity > 0 {
				for range (min(capacity, n) + cols - 1) / cols {
					tracks = append(tracks, s.Fixed(modeRowHeight(width, cols)))
				}
			}
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for p := range pages {
				from, to := p*capacity, min((p+1)*capacity, n)
				// TODO(mygo 1.0): .Width(width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(s.Width(width), s.NoShrink(true)).Children(func() {
					grid := ui.Box().Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.GapX(20), s.GapY(modeRowGap))
					if len(tracks) != 0 {
						// TODO(mygo 1.0): .RowTracks is an attribute now: put s.Rows(s.Tracks(…)) in the element's Style, given a signal or a function of the state
						grid.RowTracks(tracks[:(to-from+cols-1)/cols]...)
					}
					grid.Children(func() {
						a.pagerCards(ps, from, to)
					})
				})
			}
		})
	})
}

// pagerCards shows the cards of a page, from up to, those of the section first
// and then those of the batches asked for after it.
func (a *app) pagerCards(ps *pagerState, from, to int) {
	for i := from; i < to && i < ps.count(); i++ {
		switch card := ps.cards[i].(type) {
		case music.Station:
			// TODO(mygo 1.0): stationCard no longer takes a context: give the key to the element it makes with .Key
			a.stationCard(&card)
		case music.Playlist:
			// TODO(mygo 1.0): playlistCard no longer takes a context: give the key to the element it makes with .Key
			a.playlistCard(&card)
		case music.Link:
			// TODO(mygo 1.0): coverCard no longer takes a context: give the key to the element it makes with .Key
			if a.coverCard(card.Title, card.ImageURL, card.Subtitle, nil) {
				a.open(route{page: pageBrowse, id: card.Page})
			}
		}
	}
}

// pagerKey names a pager among the elements of a page.
type pagerKey struct {
	page    string
	section int
}

// pagerRowKey names the row a pager drags, which keeps its own state as it goes.
type pagerRowKey struct {
	page    string
	section int
}

// pagerControls are the arrows that turn a pager's pages, and the page it shows
// of them, beside the section's title.
func (a *app) pagerControls(pageID string, section, capacity int, sec *music.Section) {
	lib := a.library
	ps := a.pagerOf(lib, pageID, section, sec)
	if ps == nil {
		return
	}
	width := a.pageWidth()
	pages := ps.pages(capacity)
	at := ps.page(width, pages)
	// More cards may come, so the last page is still a page to turn to.
	more := ps.next != "" || ps.loading || ps.err != ""
	if pages < 2 && !more {
		return
	}
	a.pageArrows("", at, pages, ps.err, at < pages-1 || (more && !ps.loading), func(dir int) {
		if dir > 0 && ps.err != "" {
			a.loadPager(lib, pageID, section, ps.next)
			return
		}
		ps.turn(dir, width, pages)
	})
}

func (a *app) pageArrows(prefix string, at, pages int, problem string, next bool, turn func(int)) {
	p := a.pal
	arrow := func(key, label, glyph string, on bool, dir int) {
		b := ui.ButtonBase().Key(key).Style(s.Padding(2, 8), s.Radius(6)).FocusRing(false).Label(prefix + T(label))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if !on {
			b.Disabled(true)
		} else if b.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Style(s.Background(p.hover))
		}
		b.Children(func() {
			color := p.muted
			if !on {
				color = p.faint
			}
			// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(glyph).Style(s.FontSize(15), s.TextColor(color))
		})
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if on && b.Clicked() {
			turn(dir)
		}
	}
	ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		arrow("pager-back", "Previous page", "‹", at > 0, -1)
		if problem != "" {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(problem).Style(s.FontSize(12), s.TextColor(p.muted), s.MaxLines(1), s.Margin(0, 8, 0, 0))
		}
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Textf("%d / %d", at+1, pages).Style(s.FontSize(12), s.TextColor(p.muted), s.Margin(0, 6, 0, 6))
		arrow("pager-on", "Next page", "›", next, 1)
	})
}

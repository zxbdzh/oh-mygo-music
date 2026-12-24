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
	wheel    float32  // accumulated wheel distance
	gesture  pagerGesture
	// offSig is the row's place as the view sees it: the arrows and swipes
	// move it too, or nothing redraws and the page label stays behind.
	offSig *ui.Signal[ui.Point]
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
	ps.rest(ui.Point{X: -float32(at) * width})
}

// rest puts the cards down at p, which the view hears of: a place written
// behind its back leaves the page label and the arrows as they were.
func (ps *pagerState) rest(p ui.Point) {
	ps.off, ps.wheel, ps.gesture = p, 0, pagerGesture{}
	if ps.offSig != nil {
		ps.offSig.Set(p)
	}
}

// 缩放后按原页首卡重新对齐；旧像素偏移不能直接当作新宽度的整页。
func (ps *pagerState) reflow(width float32, capacity int) {
	if ps.width == width && ps.capacity == capacity {
		return
	}
	if ps.capacity > 0 {
		first := ps.page(ps.width, ps.pages(ps.capacity)) * ps.capacity
		ps.off = ui.Point{X: -float32(first/capacity) * width}
		ps.wheel, ps.gesture = 0, pagerGesture{}
	}
	ps.width, ps.capacity = width, capacity
	// 尺寸变化时页码和卡片一起重建，避免把旧拖动动画带进新布局。
	ps.offSig = ui.NewSignal(ps.off)
}

// ScrollEvent has no phase. A pause or reversal starts a new gesture.
const pagerSwipeGap = 150 * time.Millisecond

type pagerGesture struct {
	last   time.Time
	dir    int
	by     float32
	turned bool
}

func (ps *pagerState) scroll(ev ui.ScrollEvent, now time.Time, width float32, pages int) bool {
	if ev.Momentum {
		ps.gesture = pagerGesture{}
		return false
	}
	if width <= 0 || ev.DX*ev.DX <= ev.DY*ev.DY {
		return false
	}
	if !ev.Precise {
		ps.gesture = pagerGesture{}
		ps.wheel += ev.DX
		switch {
		case ps.wheel >= width/4:
			ps.turn(1, width, pages)
		case ps.wheel <= -width/4:
			ps.turn(-1, width, pages)
		}
		return true
	}
	ps.wheel = 0
	if dir := ps.gesture.swipe(ev.DX, width/4, now); dir != 0 {
		ps.turn(dir, width, pages)
		// turn 会清空手势，保留锁直到这次横滑结束。
		ps.gesture = pagerGesture{last: now, dir: dir, turned: true}
	}
	return true
}

// ScrollEvent 没有结束事件；连续的尾段只延长锁定，不重复翻页。
func (g *pagerGesture) swipe(dx, threshold float32, now time.Time) int {
	dir := 1
	if dx < 0 {
		dir = -1
	}
	if g.dir != dir || now.Sub(g.last) >= pagerSwipeGap {
		*g = pagerGesture{dir: dir}
	}
	g.last = now
	if !g.turned {
		g.by += float32(dir) * dx
		if g.by >= threshold {
			g.turned = true
			return dir
		}
	}
	return 0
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
func (a *app) pagerOf(lib *library, pageID string, section, capacity int, sec *music.Section) *pagerState {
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
	// 外层按窗口宽度计算列数并更新列表，虚拟行只取这一轮的宽度。
	ps.reflow(ui.Untrack(a.listWidth), capacity)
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
			defer bump(a.pageRev)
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
						ps.cards = nil
						ps.rest(ui.Point{})
					}
					ps.seed(&sec)
					return
				}
			}
			ps.next = ""
		})
	}()
}

// askPager asks for the batch after the last page once that page shows, once.
// A batch that failed waits for the arrow to ask for it again rather than
// asking every frame.
func (a *app) askPager(lib *library, pageID string, section int, ps *pagerState, width float32, pages int) {
	if ps.next == "" || ps.loading || ps.err != "" || ps.page(width, pages) < pages-1 {
		return
	}
	a.loadPager(lib, pageID, section, ps.next)
}

// cardPager shows a section's cards a page at a time.
func (a *app) cardPager(pageID string, section, cols, capacity int, rowHeight float32, sec *music.Section) {
	lib := a.library
	ps := a.pagerOf(lib, pageID, section, capacity, sec)
	if ps == nil {
		return
	}
	n, width := ps.count(), ps.width
	pages := ps.pages(capacity)
	// What comes after the last page is asked for as it shows, so turning to
	// it finds the cards there.
	a.askPager(lib, pageID, section, ps, width, pages)
	// No room under it: the list keeps its own, and the page's rows fit a
	// window with the one the row above takes already.
	box := ui.Box().Key(pagerKey{pageID, section}).Style(s.Width(width), s.NoShrink(true), s.Overflow(s.Clip), s.Margin(0, 12, 0, 12))
	// The keys turn the pages of the pager a page shows, whatever the focus is
	// on, as the app's own keys do. A field taking them still comes first.
	ui.Shortcut(0, ui.KeyLeft, func() {
		ps.turn(-1, width, pages)
		a.askPager(lib, pageID, section, ps, width, pages)
	})
	ui.Shortcut(0, ui.KeyRight, func() {
		ps.turn(1, width, pages)
		a.askPager(lib, pageID, section, ps, width, pages)
	})
	box.Children(func() {
		row := ui.Row().Key(pagerRowKey{pageID, section}).Style(s.Width(float32(pages)*width), s.NoShrink(true))
		if rowHeight > 0 {
			row.Style(s.Align(s.Start)) // 续批末页只有一行时也从标题下方开始，不随前页高度垂直居中。
		}
		offset := ps.offSig
		ui.Watch(offset.Get, func(at, _ ui.Point) { ps.off = at })
		row.Draggable(offset, ui.DraggableOptions{
			Axis:      s.Horizontal,
			Bounds:    &ui.Rect{X: -float32(pages-1) * width, W: float32(pages-1) * width},
			Snap:      pagerSnap(width, pages),
			Animation: pagerGlide,
		})
		// A swipe across the cards, two fingers on the trackpad, turns them too.
		c := ui.Current()
		row.OnScroll(func(ev ui.ScrollEvent) bool {
			return ps.scroll(ev, c.Now(), width, pages)
		})
		row.Children(func() {
			var tracks []s.Track
			if rowHeight > 0 {
				for range (min(capacity, n) + cols - 1) / cols {
					tracks = append(tracks, s.Fixed(rowHeight))
				}
			}
			for p := range pages {
				from, to := p*capacity, min((p+1)*capacity, n)
				ui.Box().Style(s.Width(width), s.NoShrink(true)).Children(func() {
					grid := ui.Box().Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.GapX(20), s.GapY(modeRowGap))
					if len(tracks) != 0 {
						grid.Style(s.Rows(s.Tracks(tracks[:(to-from+cols-1)/cols]...)))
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
			a.stationCard(&card)
		case music.Playlist:
			a.playlistCard(&card)
		case music.Link:
			a.coverCard(card.Title, card.ImageURL, card.Subtitle, nil).OnClick(func() {
				a.open(route{page: pageBrowse, id: card.Page})
			})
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
	ps := a.pagerOf(lib, pageID, section, capacity, sec)
	if ps == nil {
		return
	}
	width := ps.width
	pages := ps.pages(capacity)
	// More cards may come, so the last page is still a page to turn to.
	more := ps.next != "" || ps.loading || ps.err != ""
	if pages < 2 && !more {
		return
	}
	// 箭头和页码跟着卡片的位移走：翻页只写信号，行自己滑过去，页面不必重建。
	ui.Dynamic(func() {
		if ps.offSig != nil {
			ps.offSig.Get()
		}
		at := ps.page(width, pages)
		a.pageArrows("", at, pages, ps.err, at < pages-1 || (more && !ps.loading), func(dir int) {
			if dir > 0 && ps.err != "" {
				a.loadPager(lib, pageID, section, ps.next)
				return
			}
			ps.turn(dir, width, pages)
			a.askPager(lib, pageID, section, ps, width, pages)
		})
	})
}

func (a *app) pageArrows(prefix string, at, pages int, problem string, next bool, turn func(int)) {
	p := a.pal
	arrow := func(key, label, glyph string, on bool, dir int) {
		b := pressGlass(ui.ButtonBase(), 6).Key(key).Style(s.Padding(2, 8), s.Radius(6)).FocusRing(false).Label(prefix + T(label))
		if !on {
			b.Disabled(true)
		} else {
			b.Style(s.Hover(s.Background(p.hover)))
		}
		b.Children(func() {
			color := p.muted
			if !on {
				color = p.faint
			}
			ui.Text(glyph).Style(s.FontSize(15), s.TextColor(color))
		})
		if on {
			b.OnClick(func() {
				turn(dir)
			})
		}
	}
	ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		arrow("pager-back", "Previous page", "‹", at > 0, -1)
		if problem != "" {
			ui.Text(problem).Style(s.FontSize(12), s.TextColor(p.muted), s.MaxLines(1), s.Margin(0, 8, 0, 0))
		}
		ui.Textf("%d / %d", at+1, pages).Style(s.FontSize(12), s.TextColor(p.muted), s.Margin(0, 6, 0, 6))
		arrow("pager-on", "Next page", "›", next, 1)
	})
}

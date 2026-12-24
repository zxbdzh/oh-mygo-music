package app

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// wallApp is an app showing the wall of a queue of n songs, the at-th
// playing.
func wallApp(t *testing.T, n, at int) (*app, *ui.Tester) {
	t.Helper()
	a := newTestApp()
	var tracks []music.Track
	for i := range n {
		tracks = append(tracks, song(fmt.Sprint(i+1), fmt.Sprintf("歌%03d", i)))
	}
	a.pl.Cue(tracks)
	if at > 0 {
		a.pl.Jump(at)
	}
	a.pl.SetLyrics(nil)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneWall)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	return a, tt
}

// find returns where the cover of the song named s shows, failing the
// test if it is not built.
func find(t *testing.T, tt *ui.Tester, s string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("no cover of %s", s)
	}
	return r
}

// wallRectInView returns where a copy of song shows inside the window,
// for tests to click and drag it: the copies found by label may be off
// screen or move as the block reflows. 墙铺满整窗（顶部页签是浮层），
// 这里不再加顶部偏移，否则点到的是卡片下方的空白。
func wallRectInView(t *testing.T, a *app, song int) ui.Rect {
	t.Helper()
	ws := &a.wallState
	order, at := a.pl.PlayOrder()
	vis := a.wallVisible(a.pl.Queue(), order, at)
	p, gap := wallPitch(1200, 800-playerBarHeight, a.settings.wallScaleOf())
	for k, pos := range vis {
		if pos == song {
			if r := wallScreenRect(ws, k, p, gap); wallClickable(r) {
				return r
			}
		}
	}
	t.Fatalf("no copy of song %d in view", song+1)
	return ui.Rect{}
}

// wallScreenRect 是第 k 首的卡在窗口里的矩形，按它真正坐的格子算。
func wallScreenRect(ws *wallState, k int, p, gap float32) ui.Rect {
	ref := ws.cellAt(k)
	cells := ws.targetCells(ref.bx, ref.by)
	w := wallWorldF(ref.bx, ref.by, cells[ref.slot], p, gap)
	return ui.Rect{
		X: float32(float64(w.X) - ws.cam.x),
		Y: float32(float64(w.Y) - ws.cam.y),
		W: w.W, H: w.H,
	}
}

// 双曲并排时普通封面也能宽过 460，按展开项身份区分，不再用宽度猜。
func wallClickable(r ui.Rect) bool {
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	return cx > 8 && cx < 1192 && cy > 72 && cy < 792-playerBarHeight
}

// wallSongOnScreen 是从播放位置 from 起，第一张点得到的卡的播放位置；away
// 为真时跳过《正在播放》所在的那一块。真实落位下哪一首在视野里不固定，
// 测试得问墙要，不能假定第几首一定在中间。
func wallSongOnScreen(t *testing.T, a *app, from int, away bool) int {
	t.Helper()
	ws := &a.wallState
	order, at := a.pl.PlayOrder()
	vis := a.wallVisible(a.pl.Queue(), order, at)
	p, gap := wallPitch(1200, 800-playerBarHeight, a.settings.wallScaleOf())
	play := wallRef{}
	for k, pos := range vis {
		if pos == at {
			play = ws.cellAt(k)
		}
	}
	for k, pos := range vis {
		if pos < from {
			continue
		}
		ref := ws.cellAt(k)
		if ws.expanded && ref == (wallRef{ws.expBX, ws.expBY, ws.expSlot, true}) {
			continue
		}
		if away && ref.bx == play.bx && ref.by == play.by {
			continue
		}
		if wallClickable(wallScreenRect(ws, k, p, gap)) {
			return pos
		}
	}
	t.Fatalf("no card from song %d on screen", from+1)
	return 0
}

// wallEmptySlot 是离墙中心最近的一个还没坐歌的格子。
func wallEmptySlot(t *testing.T, ws *wallState) wallRef {
	t.Helper()
	for r := 0; r <= 2; r++ {
		for by := -r; by <= r; by++ {
			for bx := -r; bx <= r; bx++ {
				for s := range wallSlots {
					ref := wallRef{bx, by, s, true}
					if _, used := ws.slotOf(ref); !used {
						return ref
					}
				}
			}
		}
	}
	t.Fatal("every slot on the wall holds a song")
	return wallRef{}
}

// The wall opens with the song playing as a 6×6 card in the middle.
func TestWallOpensOnTheSongPlaying(t *testing.T) {
	a, tt := wallApp(t, 300, 150)
	if !a.wallState.expanded {
		t.Fatal("the wall opened with no card")
	}
	r := find(t, tt, "歌150")
	if r.W < 460 || r.H < 460 {
		t.Fatalf("the card of the song playing is %v×%v, want 6×6 cells", r.W, r.H)
	}
	if r.X < 0 || r.Y < 0 || r.X+r.W > 1200 || r.Y+r.H > 800 {
		t.Errorf("the card is off screen: %v", r)
	}
}

// 短队列原本全挤在中央，长队列从末曲打开也会空出半屏；两侧都应能直接点到眼前的歌。
func TestWallCoversAtBothEdges(t *testing.T) {
	for _, tc := range []struct{ n, at int }{{12, 0}, {12, 9}, {120, 119}} {
		t.Run(fmt.Sprintf("%d-of-%d", tc.at+1, tc.n), func(t *testing.T) {
			a, tt := wallApp(t, tc.n, tc.at)
			for _, size := range [][2]float32{{2560, 1392}, {880, 580}} {
				w, h := size[0], size[1]-playerBarHeight
				tt.Resize(w, size[1])
				settled(tt)
				for _, x := range []float32{w * 0.06, w * 0.94} {
					var hit bool
					for i, tr := range a.pl.Queue() {
						r, ok := tt.Find(tr.Name)
						if !ok || i == tc.at || r.X > x || r.X+r.W < x || r.Y+r.H < 120 || r.Y > h-120 {
							continue
						}
						y := (max(64, r.Y) + min(h-64, r.Y+r.H)) / 2
						tt.ClickAt(ui.Point{X: x, Y: y})
						settled(tt)
						if a.wallState.expID != a.pl.QueueEntryID(i) || a.pl.Current().ID != a.pl.Queue()[tc.at].ID {
							t.Fatalf("click at %.0f,%.0f should preview %s and keep the playing song", x, y, tr.Name)
						}
						tt.Key(0, ui.KeyEscape)
						settled(tt)
						if a.wallState.expID != a.pl.QueueEntryID(tc.at) {
							t.Fatal("Escape did not return to the current song")
						}
						hit = true
						break
					}
					if !hit {
						t.Errorf("no cover to preview at x=%.0f in %.0f×%.0f", x, w, h)
					}
				}
			}
		})
	}
}

// 一屏能看完的短队列仍可被滚到只剩空白，移除预览项后也要重新排好当前歌。
func TestWallShortQueueStaysInView(t *testing.T) {
	a, tt := wallApp(t, 12, 0)
	tt.Scroll(ui.Point{X: 210, Y: 260}, -2000, 1000)
	settled(tt)
	before := find(t, tt, "歌000")
	preview := find(t, tt, "歌005")
	tt.ClickAt(preview.Center())
	settled(tt)
	if a.wallState.expID != a.pl.QueueEntryID(5) {
		t.Fatal("scrolling the short queue moved the preview out of reach")
	}
	a.pl.RemoveQueued(a.pl.QueueEntryID(5))
	bump(a.ps.queueRev)
	settled(tt)
	if r := find(t, tt, "歌000"); math.Abs(float64(r.Center().X-600)) > 1 || r.W != before.W || a.pl.Current().ID != "1" {
		t.Fatalf("current song lost its spot after preview removal: %v -> %v", before, r)
	}
}

// 缩放窗口曾把已展开的歌留在角落。保持视野中心，也要保留用户滚过的距离。
func TestWallResizeKeepsView(t *testing.T) {
	a, tt := wallApp(t, 180, 83)
	view := func() wallPoint {
		ws := &a.wallState
		return wallPoint{
			X: (ws.cam.x + float64(ws.viewW+ws.gap)/2) / float64(ws.pitch),
			Y: (ws.cam.y + float64(ws.viewH+ws.gap)/2) / float64(ws.pitch),
		}
	}
	center := view()
	tt.Resize(2560, 1392)
	settled(tt)
	r := find(t, tt, "歌083")
	if math.Abs(float64(r.X+r.W/2)-1280) > 1 || math.Abs(float64(r.Y+r.H/2)-(1392-playerBarHeight)/2) > 1 {
		t.Fatalf("expanded cover moved away from the center: %+v", r)
	}
	tt.Scroll(ui.Point{X: 800, Y: 520}, 0, 180)
	settled(tt)
	panned := view()
	tt.Resize(880, 580)
	settled(tt)
	if got := view(); panned == center || math.Abs(got.X-panned.X) > 0.01 || math.Abs(got.Y-panned.Y) > 0.01 {
		t.Fatalf("lost manually browsed location: %v -> %v", panned, got)
	}
}

// 空位只是提前占好的格子：点它不展开任何卡，也不换歌。
func TestWallEmptySlotsAreNotCovers(t *testing.T) {
	a, tt := wallApp(t, 7, 0)
	// 普通短队列会铺满整屏，电台仍需给后续歌曲留出空位。
	a.pl.AttachRadio("fake\x00station\x00Station", func(got func([]music.Track)) { got(nil) })
	bump(a.ps.queueRev)
	tt.Frame()
	ws := &a.wallState
	want := ws.expID
	// 只有 7 首，中心块里空着的那些格子都还没坐歌。
	ref := wallEmptySlot(t, ws)
	cells := wallBlockCells(ref.bx, ref.by, ws)
	p, gap := wallPitch(1200, 800-playerBarHeight, a.settings.wallScaleOf())
	w := wallWorld(ref.bx, ref.by, cells[ref.slot], p, gap)
	pt := ui.Point{X: float32(float64(w.X)-ws.cam.x) + w.W/2, Y: float32(float64(w.Y)-ws.cam.y) + w.H/2}
	if pt.X < 0 || pt.X >= ws.viewW || pt.Y < 60 || pt.Y >= ws.viewH-60 {
		t.Fatalf("empty cell outside the interactive area: %v", pt)
	}
	tt.ClickAt(pt)
	tt.Frame()
	if ws.expID != want || a.pl.Current().ID != "1" {
		t.Errorf("a click on an empty slot opened entry %d, want %d", ws.expID, want)
	}
}

// A click on another cover opens it large without changing the song; the
// card's play button changes it.
func TestWallClickExpandsThenPlays(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	r := wallRectInView(t, a, 5)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if got := a.pl.Current().Name; got != "歌000" {
		t.Fatalf("a click played %s, want the song already playing", got)
	}
	if !a.wallState.expanded {
		t.Fatal("the click did not open a card")
	}
	// 预览卡从原位置放大，等按钮落位后再按它的屏幕坐标点击。
	settled(tt)
	if err := tt.Click(T("Play")); err != nil {
		t.Fatalf("no play button on the preview card: %v", err)
	}
	tt.Frame()
	if got := a.pl.Current().Name; got != "歌005" {
		t.Errorf("playing %s after the card's play, want 歌005", got)
	}
}

// 换歌时整套配色从旧封面渐变到新封面，不直接跳色。
func TestWallPaletteFadesBetweenCovers(t *testing.T) {
	var ws wallState
	start := time.Unix(1, 0)
	red, blue := style.RGB(220, 40, 60), style.RGB(40, 90, 220)
	from, moving := ws.paletteFor(start, red, 0.52)
	if moving {
		t.Fatal("the first palette faded in")
	}
	to, moving := ws.paletteFor(start.Add(time.Second), blue, 0.52)
	if !moving {
		t.Fatal("a new cover did not start a fade")
	}
	mid, moving := ws.paletteFor(start.Add(time.Second+225*time.Millisecond), blue, 0.52)
	if !moving {
		t.Fatal("the fade ended after half its time")
	}
	if sameRGB(mid.accent, from.accent) || sameRGB(mid.accent, to.accent) {
		t.Errorf("the middle accent %v is already an end color", mid.accent)
	}
}

// 预览卡点播放后，卡内内容重新进场一次，不把预览直接硬切成播控。
// 按下后悬停重建会换掉按下的节点：在大卡里抖一下指针再松开，仍然要算一次
// 点击，否则大墙上的播放和下一首得点好几下才生效。
func TestWallCardPlayClicksWhilePointerDrifts(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	r := wallRectInView(t, a, 5)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	settled(tt)
	rb, ok := tt.Find(T("Play"))
	if !ok {
		t.Fatal("no play button on the preview card")
	}
	at := rb.Center()
	tt.Press(at, 0)
	tt.Advance(16 * time.Millisecond)
	tt.MoveTo(ui.Point{X: at.X + 2, Y: at.Y})
	tt.Release(at)
	tt.Frame()
	if got := a.pl.Current().Name; got != "歌005" {
		t.Errorf("playing %s after a drifting click on the card's play, want 歌005", got)
	}
}

func TestWallPreviewSettlesIntoPlaying(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	r := wallRectInView(t, a, 5)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	for range 40 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	if f := a.wallState.cardFade(); f < 0.99 {
		t.Fatalf("the preview had not settled: %v", f)
	}
	if err := tt.Click(T("Play")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pl.Current().Name != "歌005" || a.wallState.cardFade() >= 0.5 {
		t.Errorf("after Play the content is %v opaque, want it settling in", a.wallState.cardFade())
	}
}

// 顶栏的准星把镜头带回正在播放的那张卡，和 Esc 走同一条路。
func TestWallLocateButtonReturnsToTheSong(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	r := wallRectInView(t, a, wallSongOnScreen(t, a, 1, false))
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	for range 40 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	if a.wallState.expID == a.pl.QueueEntryID(0) {
		t.Fatal("the click did not open another card")
	}
	if err := tt.Click(T("Back to Now Playing")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, want := a.wallState.expID, a.pl.QueueEntryID(0); got != want {
		t.Errorf("the locate button opened entry %d, want %d", got, want)
	}
}

// 远处的块也能点：命中用和渲染同一套世界坐标，不只第一块管用。
func TestWallClicksACoverInAnotherBlock(t *testing.T) {
	a, tt := wallApp(t, 300, 40)
	song := wallSongOnScreen(t, a, 1, true)
	r := wallRectInView(t, a, song)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if got, want := a.wallState.expID, a.pl.QueueEntryID(song); got != want {
		t.Fatalf("the click opened entry %d, want %d", got, want)
	}
}

// 展开不是瞬间跳：大卡从原格子用弹簧长大，先快后慢、略过目标再收住；
// 镜头同时走，不等卡片到位。
func TestWallExpandSpringsIntoPlace(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	r := wallRectInView(t, a, 1)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	width := func() float32 {
		t.Helper()
		got, ok := tt.Find("歌001")
		if !ok {
			t.Fatal("no big card")
		}
		return got.W
	}
	// ClickAt 和 Advance 已各自画一帧，额外 Frame 会令取样点偏后。
	w0 := width()
	tt.Advance(80 * time.Millisecond)
	w80 := width()
	if !a.wallState.cam.moving() {
		t.Error("the camera had settled 80ms into the expansion")
	}
	tt.Advance(80 * time.Millisecond)
	w160 := width()
	tt.Advance(110 * time.Millisecond)
	w270 := width()
	for range 40 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	end := width()
	t.Logf("card width 0/80/160/270/settled: %v %v %v %v %v", w0, w80, w160, w270, end)
	// 起点是那张 2×2 小卡（152），终点是 6×6 大卡（472）。
	if w0 > 200 {
		t.Errorf("the card started at %v wide, want the small cell", w0)
	}
	if w80 <= w0 || w80 > 400 {
		t.Errorf("80ms into the expansion the card is %v wide (%v at start)", w80, w0)
	}
	if w160 < 400 {
		t.Errorf("160ms in the card is still %v wide, want most of the way", w160)
	}
	if w270 < 470 {
		t.Errorf("the card reached only %v by 270ms", w270)
	}
	if got := absF(end - 472); got > 2 {
		t.Errorf("the card settled at %v wide, want 472", end)
	}
	if a.wallState.cam.moving() || len(a.wallState.anims) > 0 {
		t.Error("the wall kept animating after it settled")
	}
}

// Esc 从预览回到当前歌的大卡，走动画而不是瞬间跳，也不经过空展开态。
func TestWallEscapeReturnsToCurrentCard(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	r := wallRectInView(t, a, 5)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if got, want := a.wallState.expID, a.pl.QueueEntryID(5); got != want {
		t.Fatalf("the click opened entry %d, want %d", got, want)
	}
	// 等卡片让位走了一段再按 Esc，才看得出回当前卡是动画过去的。
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if got, want := a.wallState.expID, a.pl.QueueEntryID(0); got != want {
		t.Fatalf("Esc left entry %d open, want the song playing %d", got, want)
	}
	if len(a.wallState.anims) == 0 {
		t.Error("Esc jumped to the current card instead of animating to it")
	}
	for range 40 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	if len(a.wallState.anims) > 0 {
		t.Error("the card kept animating")
	}
}

// 滚轮接管镜头后，旧弹簧不能把墙拉回去。
func TestWallWheelStopsTheCamera(t *testing.T) {
	a, tt := wallApp(t, 300, 0)
	r := wallRectInView(t, a, 5)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Advance(30 * time.Millisecond)
	tt.Frame()
	tt.Scroll(ui.Point{X: 600, Y: 400}, 400, 0)
	tt.Frame()
	at := a.wallState.cam.position()
	for range 8 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	if got := a.wallState.cam.position(); got != at {
		t.Errorf("the wheel scrolled to %v, then the wall drifted to %v", at, got)
	}
}

// 滚轮把镜头推向系统的滚动方向：上滚看上、下滚看下，Shift+滚轮则上滚
// 看左、下滚看右；触控板本来就带横向分量时不改，跟手。
func TestWallWheelScrollsTheRightWay(t *testing.T) {
	for _, c := range []struct {
		name   string
		ev     ui.ScrollEvent
		dx, dy float32
	}{
		{"wheel down", ui.ScrollEvent{DY: 40}, 0, -40},
		{"wheel up", ui.ScrollEvent{DY: -40}, 0, 40},
		{"shift wheel down", ui.ScrollEvent{Mods: ui.Shift, DY: 40}, -40, 0},
		{"shift wheel up", ui.ScrollEvent{Mods: ui.Shift, DY: -40}, 40, 0},
		{"trackpad", ui.ScrollEvent{Mods: ui.Shift, DX: 12, DY: 3}, 12, 3},
	} {
		dx, dy := wallScrollDelta(c.ev)
		if dx != c.dx || dy != c.dy {
			t.Errorf("%s scrolls by (%v, %v), want (%v, %v)", c.name, dx, dy, c.dx, c.dy)
		}
	}
}

// 拉近视角曾把当前卡的播控推出窗口，拉远后也要能点中两侧的封面并从预览播放。
func TestWallZoomKeepsControlsInView(t *testing.T) {
	for _, n := range []int{12, 120} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			a, tt := wallApp(t, n, 0)
			tt.Resize(2560, 1392)
			settled(tt)
			a.wallSetScale(1.25)
			settled(tt)
			settled(tt)
			next := find(t, tt, "wall-card-next")
			if next.Y+next.H > 1392-playerBarHeight {
				t.Fatalf("next button below the wall: %v", next)
			}
			tt.ClickAt(next.Center())
			settled(tt)
			if a.pl.Current().ID != "2" {
				t.Fatal("zoomed next button did not advance playback")
			}
			if n == 12 {
				tt.Resize(880, 580)
				a.wallSetScale(0.5)
				settled(tt)
				settled(tt)
				tt.ClickAt(find(t, tt, "歌011").Center())
				settled(tt)
				if a.wallState.expID != a.pl.QueueEntryID(11) || a.pl.Current().ID != "2" {
					t.Fatal("zoomed-out cover did not preview the last track")
				}
				clickPlaying(t, tt, "Play")
				clickPlaying(t, tt, "Queue")
				if a.pl.Current().ID != "12" || len(a.pl.Queue()) != n || a.npDrawer.Peek() != paneQueue {
					t.Fatal("the queue did not return with the selected song")
				}
			}
		})
	}
}

// Ctrl+滚轮换视角档：上滚拉近、下滚拉远，一格一档，到头就停；触控板的
// 小步攒够一格才换。
func TestWallCtrlWheelZooms(t *testing.T) {
	a, _ := wallApp(t, 40, 0)
	a.wallZoomWheel(40, 600, 400)
	if got := a.settings.wallScaleOf(); got != 0.75 {
		t.Fatalf("one wheel down is %v, want 0.75", got)
	}
	a.wallZoomWheel(-40, 600, 400)
	a.wallZoomWheel(-40, 600, 400)
	if got := a.settings.wallScaleOf(); got != 1.25 {
		t.Fatalf("two wheel ups are %v, want 1.25", got)
	}
	for range 5 {
		a.wallZoomWheel(40, 600, 400)
	}
	if got := a.settings.wallScaleOf(); got != 0.5 {
		t.Errorf("scrolling past the far end is %v, want 0.5", got)
	}
	// 触控板的小步先只攒行程，够一格才换。
	a.settings.WallScale = 1
	a.wallState.zoomAccum = 0
	a.wallZoomWheel(12, 600, 400)
	a.wallZoomWheel(12, 600, 400)
	if got := a.settings.wallScaleOf(); got != 1 {
		t.Errorf("24 DIP of trackpad already changed the view to %v", got)
	}
	a.wallZoomWheel(20, 600, 400)
	if got := a.settings.wallScaleOf(); got != 0.75 {
		t.Errorf("40 DIP of trackpad is %v, want 0.75", got)
	}
}

// Ctrl+滚轮缩放围绕鼠标位置：光标下的封面缩放前后停在原处，不被拉回中心。
func TestWallCtrlWheelZoomsAtThePointer(t *testing.T) {
	a, tt := wallApp(t, 300, 0)
	tt.Frame()
	px, py := float32(760), float32(300)
	p0, _ := wallPitch(1200, 800-playerBarHeight, a.settings.wallScaleOf())
	before := wallPoint{X: a.wallState.cam.x + float64(px), Y: a.wallState.cam.y + float64(py)}
	a.wallZoomWheel(40, px, py)
	for range 20 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
	}
	if got := a.settings.wallScaleOf(); got != 0.75 {
		t.Fatalf("the wheel zoomed to %v, want 0.75", got)
	}
	p1, _ := wallPitch(1200, 800, 0.75)
	after := wallPoint{X: a.wallState.cam.x + float64(px), Y: a.wallState.cam.y + float64(py)}
	if dx := math.Abs(before.X/float64(p0) - after.X/float64(p1)); dx > 0.01 {
		t.Errorf("the point under the pointer moved %.3f cells sideways", dx)
	}
	if dy := math.Abs(before.Y/float64(p0) - after.Y/float64(p1)); dy > 0.01 {
		t.Errorf("the point under the pointer moved %.3f cells vertically", dy)
	}
}

// 滚轮真的把镜头推对方向：上滚看上、下滚看下。无头测试没法给滚轮带上
// Shift，横向的方向由 TestWallWheelScrollsTheRightWay 的映射保证。
func TestWallWheelMovesTheView(t *testing.T) {
	a, tt := wallApp(t, 300, 0)
	cam := func() wallPoint { return a.wallState.cam.position() }
	start := cam()
	tt.Scroll(ui.Point{X: 600, Y: 400}, 0, -40)
	tt.Frame()
	up := cam()
	if up.Y >= start.Y {
		t.Errorf("wheel up moved the view to y %v, want above %v", up.Y, start.Y)
	}
	tt.Scroll(ui.Point{X: 600, Y: 400}, 0, 40)
	tt.Frame()
	if down := cam(); down.Y <= up.Y {
		t.Errorf("wheel down moved the view to y %v, want below %v", down.Y, up.Y)
	}
}

// 悬停提亮在 120ms 内缓出到位，指针移到别的卡时从当前值淡回，不跳。
func TestWallHoverFades(t *testing.T) {
	ws := &wallState{now: time.Unix(0, 0)}
	ref, other := wallRef{0, 0, 1, true}, wallRef{0, 0, 2, true}
	if v, moving := ws.hoverProgress(ref, 1); v != 0 || !moving {
		t.Fatalf("hover starts at %v moving %v", v, moving)
	}
	ws.now = ws.now.Add(60 * time.Millisecond)
	if v, _ := ws.hoverProgress(ref, 1); v <= 0 || v >= 1 {
		t.Errorf("hover at 60ms is %v, want partway", v)
	}
	ws.now = ws.now.Add(60 * time.Millisecond)
	if v, moving := ws.hoverProgress(ref, 1); v != 1 || moving {
		t.Errorf("hover at 120ms is %v moving %v, want 1", v, moving)
	}
	// 指针移到另一张：第一张从 1 淡回，第二张从头淡入。
	was, _ := ws.hoverProgress(ref, 0)
	now, _ := ws.hoverProgress(other, 1)
	if was != 1 || now != 0 {
		t.Errorf("leaving starts at %v and entering at %v, want 1 and 0", was, now)
	}
	ws.now = ws.now.Add(120 * time.Millisecond)
	if v, moving := ws.hoverProgress(ref, 0); v != 0 || moving {
		t.Errorf("the old card faded to %v moving %v", v, moving)
	}
}

// 卡片重叠时命中画在上面的那张：普通卡倒序找，展开的大卡最先找。
func TestWallHitPrefersTheCardOnTop(t *testing.T) {
	a := newTestApp()
	ws := &a.wallState
	ws.now = time.Now()
	an := &wallBlockAnim{start: ws.now}
	// 12 位全都落在一起，点哪都在所有卡上；to 与 from 相同，取当前帧不跳。
	for i := range an.from {
		an.from[i] = wallCellF{X: 0, Y: 0, W: 2, H: 2}
		an.to[i] = an.from[i]
	}
	ws.anims = map[wallBlock]*wallBlockAnim{{0, 0}: an}
	// 命中只认真正坐了歌的格子，先按普通落位把这一块占上。
	for slot := range wallSlots {
		ws.place(wallRef{bx: 0, by: 0, slot: slot, ok: true})
	}
	if ref := wallRefWorld(80, 80, 80, 8, ws); ref.slot != 11 {
		t.Fatalf("hit slot %d under overlapping covers, want the last drawn slot 11", ref.slot)
	}
	// 展开的大卡最后绘制，同一个点先归它。
	ws.expanded, ws.expBX, ws.expBY, ws.expSlot = true, 0, 0, 0
	if ref := wallRefWorld(80, 80, 80, 8, ws); !ref.ok || ref.slot != 0 {
		t.Fatalf("hit %+v, want the expanded card at slot 0", ref)
	}
}

// 弹簧越过块边界的卡片也能点：命中不只看点落在哪一块。
func TestWallHitCoversOvershootAcrossBlocks(t *testing.T) {
	a := newTestApp()
	ws := &a.wallState
	ws.now = time.Now()
	an := &wallBlockAnim{start: ws.now}
	for i := range an.from {
		an.from[i] = wallCellF{Y: 3, W: 1, H: 1}
		an.to[i] = an.from[i]
	}
	// slot 4 的左边缘越过块边界 0.1 格，伸进左边一块。
	an.from[4] = wallCellF{X: -0.1, Y: 3, W: 1, H: 1}
	an.to[4] = an.from[4]
	ws.anims = map[wallBlock]*wallBlockAnim{{0, 0}: an}
	for slot := range wallSlots {
		ws.place(wallRef{bx: 0, by: 0, slot: slot, ok: true})
	}
	if ref := wallRefWorld(-2, 3.5*80, 80, 8, ws); !ref.ok || ref.bx != 0 || ref.slot != 4 {
		t.Fatalf("hit %+v, want the overshooting card in block (0,0)", ref)
	}
}

// 歌词等的是大卡自己那格落定，不是整块 12 格都停。
func TestWallCardSettlesBeforeTheBlock(t *testing.T) {
	ws := &wallState{expanded: true, expBX: 0, expBY: 0, expSlot: 0}
	an := &wallBlockAnim{start: time.Unix(0, 0)}
	for i := range an.from {
		an.from[i] = wallCellF{W: 2, H: 2}
		an.to[i] = an.from[i]
	}
	// 只有第 3 位还在往 6 格长，大卡那格没动。
	an.to[3] = wallCellF{W: 6, H: 6}
	ws.anims = map[wallBlock]*wallBlockAnim{{0, 0}: an}
	at := an.start.Add(100 * time.Millisecond)
	if !ws.cardSettled(at) {
		t.Error("the card waited for the neighbours instead of its own slot")
	}
	if an.settled(at) {
		t.Error("the test needs the block to still be moving")
	}
}

// 系统开启「减少动画」时，点卡直接到位，不起弹簧也不移镜头。
func TestWallReduceMotionSnaps(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	r := wallRectInView(t, a, 5)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if got, want := a.wallState.expID, a.pl.QueueEntryID(5); got != want {
		t.Fatalf("the click opened entry %d, want %d", got, want)
	}
	if len(a.wallState.anims) > 0 || a.wallState.cam.moving() {
		t.Error("with reduced motion the card and camera should be in place at once")
	}
	if len(a.wallState.exits) > 0 {
		t.Error("with reduced motion the old cover should be dimmed at once")
	}
}

// 小窗拉远时曾让下一句挤掉当前句；拉近后译文仍要听从墙自己的开关。
func TestWallLyricsFitAndFollowTranslationSwitch(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	const current = "Don't stop don't stop come on baby don't you stop"
	const translation = "不要停，宝贝不要停"
	a.pl.SetLyrics(lyrics.Build("[00:00]"+current+"\n[00:50]Next line", "[00:00]"+translation))
	tt.Resize(880, 580)
	a.wallSetScale(0.5)
	settled(tt)
	settled(tt)
	if !tt.HasText(current) || tt.HasText("Next line") || tt.HasText(translation) {
		t.Fatal("the far card did not reserve its lyric area for the current line")
	}
	a.wallSetScale(1)
	settled(tt)
	settled(tt)
	if !tt.HasText(translation) {
		t.Fatal("translation did not return after zooming in")
	}
	if err := tt.Click(T("Wall Settings")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	clickSettingRole(t, tt, ui.RoleSwitch, T("Show Lyrics Translation"))
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if !a.settings.WallTranslationOff || a.settings.HidePlaybackTranslation || tt.HasText(translation) || !tt.HasText(current) {
		t.Fatal("the wall switch should hide only the wall translation")
	}
}

// 歌词等卡框落定后才开始淡入；扩展开头不先亮出来。
func TestWallLyricsWaitForTheCard(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	a.pl.SetLyrics(lyrics.Build("[00:00]让风慢慢经过", ""))
	tt.Frame()
	r := wallRectInView(t, a, 5)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	for range 3 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	if !a.wallState.lyricAt.IsZero() {
		t.Error("the lyrics started fading before the card settled")
	}
	for i := 0; i < 100 && a.wallState.lyricAt.IsZero(); i++ {
		tt.Advance(10 * time.Millisecond)
		tt.Frame()
	}
	if a.wallState.lyricAt.IsZero() {
		t.Error("the lyrics never started fading in")
	}
}

// 首句还没到时歌词保持隐藏，播放位置到点后自己开始淡入。
func TestWallLyricsStartAtTheFirstLine(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	a.pl.SetLyrics(lyrics.Build("[00:10]让风慢慢经过", ""))
	tt.Frame()
	ws := &a.wallState
	if !ws.lyricAt.IsZero() {
		t.Fatal("the lyrics appeared before their first line")
	}
	a.pl.Seek(10 * time.Second)
	tt.Frame()
	if ws.lyricAt.IsZero() {
		t.Error("the lyrics did not start when the first line arrived")
	}
}

// 换句时旧句留在 prev 里淡出，新句从这一刻开始淡入，不直接跳字。
func TestWallLyricsCrossfadeLineChange(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	a.pl.SetLyrics(lyrics.Build("[00:00]第一句\n[00:05]第二句", ""))
	tt.Frame()
	ws := &a.wallState
	for i := 0; i < 100 && ws.lyricAt.IsZero(); i++ {
		tt.Advance(10 * time.Millisecond)
		tt.Frame()
	}
	if ws.lyricCur != 0 {
		t.Fatalf("showing line %d first", ws.lyricCur)
	}
	a.pl.Seek(6 * time.Second)
	tt.Frame()
	if ws.lyricCur != 1 || ws.lyricPrev != 0 {
		t.Errorf("crossfade from %d to %d, want 0 to 1", ws.lyricPrev, ws.lyricCur)
	}
	// Seek 现在立即通知视图，Frame 再推进一帧，淡入应从这次跳转开始。
	if ws.lyricSwap.IsZero() || ws.now.Sub(ws.lyricSwap) > time.Second/60+time.Millisecond {
		t.Error("the line change did not start its crossfade")
	}
}

// 旧卡退出展开后，遮罩在 300ms 里渐渐加回来；连着换两张时各走各的，
// 别的卡不受影响。
func TestWallOldCoverDimsIn(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	r := wallRectInView(t, a, 5)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	ws := &a.wallState
	if len(ws.exits) != 1 {
		t.Fatalf("%d covers left the expansion, want 1", len(ws.exits))
	}
	var old wallRef
	for ref := range ws.exits {
		old = ref
	}
	if m := ws.posterDimMul(old); m >= 1 {
		t.Errorf("the old cover was dimmed at once (%v), want it to fade in", m)
	}
	if m := ws.posterDimMul(wallRef{bx: 99}); m != 1 {
		t.Errorf("an untouched cover's dim multiplier is %v, want 1", m)
	}
	// 上一张还没暗完就再换一张，两张都从自己的进度继续。
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	r = wallRectInView(t, a, 7)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if len(ws.exits) != 2 {
		t.Fatalf("%d covers are dimming after two switches, want 2", len(ws.exits))
	}
	for ref := range ws.exits {
		if m := ws.posterDimMul(ref); m >= 1 {
			t.Errorf("cover %+v jumped straight to its dim (%v)", ref, m)
		}
	}
	for range 8 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	if len(ws.exits) != 0 {
		t.Errorf("%d covers are still dimming after 400ms", len(ws.exits))
	}
	if m := ws.posterDimMul(old); m != 1 {
		t.Errorf("the first old cover's dim multiplier is %v after it finished", m)
	}
}

// absF is the distance between two lengths.
func absF(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// Dragging the wall moves it and plays nothing.
func TestWallDragDoesNotPlay(t *testing.T) {
	a, tt := wallApp(t, 300, 0)
	from := a.wallState.cam.position()
	r := wallRectInView(t, a, 5)
	drag(tt, r, -300, 200*time.Millisecond)
	tt.Frame()
	if got := a.pl.Current().Name; got != "歌000" {
		t.Fatalf("a drag played %s", got)
	}
	if to := a.wallState.cam.position(); to.X <= from.X+100 {
		t.Errorf("dragged 300 left, the camera went from %v to %v", from, to)
	}
}

// Thrown, the wall glides on after the pointer lets go, then stops.
func TestWallGlidesAfterAThrow(t *testing.T) {
	a, tt := wallApp(t, 300, 0)
	r := wallRectInView(t, a, 5)
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	for i := 1; i <= 5; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.MoveTo(ui.Point{X: x - float32(i)*40, Y: y})
	}
	atRelease := a.wallState.cam.position()
	tt.Advance(16 * time.Millisecond)
	tt.Release(ui.Point{X: x - 280, Y: y})
	tt.Frame()
	for range 30 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	if a.wallState.cam.moving() {
		t.Error("the wall kept moving two seconds after the throw")
	}
	// 内容向左甩出，镜头朝相反方向继续走。
	if got := a.wallState.cam.position(); got.X <= atRelease.X {
		t.Errorf("thrown left, the wall stopped at %v from %v", got, atRelease)
	}
}

// The wall follows to the next song played once the pointer has been still,
// and stays put when following is off.
func TestWallFollowsTheSong(t *testing.T) {
	a, tt := wallApp(t, 300, 250)
	in := func(s string) bool {
		r, ok := tt.Find(s)
		return ok && r.X >= 0 && r.X+r.W <= 1200 && r.Y >= 0 && r.Y+r.H <= 800
	}
	if !in("歌250") {
		t.Fatal("the wall opened away from the song playing")
	}
	a.pl.Jump(20)
	// 归位要等指针静置 1.5 秒，再留出镜头弹簧的时间。
	for range 70 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	if !in("歌020") {
		t.Error("the wall stayed away from the song played next")
	}
	a.settings.WallFollowOff = true
	before := a.wallState.cam.position()
	a.pl.Jump(120)
	for range 70 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	if after := a.wallState.cam.position(); after != before {
		t.Errorf("with following off the wall moved from %v to %v", before, after)
	}
}

// 墙上的“更多”按钮必须真的弹出歌曲菜单，不能点了没反应。
func TestWallMoreOpensSongMenu(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	r := wallRectInView(t, a, 5)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	settled(tt)
	if err := tt.Click(T("More")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	items := menuItems(tt)
	if len(items) == 0 {
		t.Fatal("the wall more button opened no menu")
	}
	closeMenu(tt)
}

// 「下一首播放」插入一份副本后，展开的大卡跟着原来那一项走，不会突然
// 换成另一首歌。
func TestWallPlayNextKeepsTheCard(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	r := wallRectInView(t, a, 5)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	settled(tt)
	ws := &a.wallState
	id := ws.expID
	if id != a.pl.QueueEntryID(5) {
		t.Fatalf("the click opened entry %d, want %d", id, a.pl.QueueEntryID(5))
	}
	if err := tt.Click(T("Play Next")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.pl.Queue()[1].Name; got != "歌005" {
		t.Fatalf("Play Next queued %s, want 歌005", got)
	}
	if got := ws.expID; got != id {
		t.Fatalf("the card switched to entry %d after Play Next, want %d", got, id)
	}
	here := wallRef{ws.expBX, ws.expBY, ws.expSlot, true}
	if got := a.wallRefID(here); got != id {
		t.Errorf("the big card's cell holds entry %d, want %d", got, id)
	}
	queue := a.pl.Queue()
	order, at := a.pl.PlayOrder()
	vis := a.wallVisible(queue, order, at)
	if k, ok := ws.slotOf(here); !ok || queue[order[vis[k]]].Name != "歌005" {
		t.Errorf("the big card no longer shows 歌005")
	}
}

// 选完下一首后不立刻换卡：指针静置一会儿才回到当前播放，一动就顺延。
func TestWallReturnWaitsForIdle(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	r := wallRectInView(t, a, 5)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	settled(tt)
	preview := a.wallState.expID
	if err := tt.Click(T("Play Next")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(wallFollowIdle - 200*time.Millisecond)
	tt.Frame()
	if a.wallState.expID != preview {
		t.Fatal("the wall returned before the pointer had been still")
	}
	// 指针一动就重新计时，不在用户还在看的时候抢走大卡。
	tt.MoveTo(ui.Point{X: 30, Y: 800 - playerBarHeight - 30})
	tt.Frame()
	tt.Advance(wallFollowIdle - 200*time.Millisecond)
	tt.Frame()
	if a.wallState.expID != preview {
		t.Fatal("moving the pointer did not postpone the return")
	}
	for range 3 {
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
	}
	if got, want := a.wallState.expID, a.pl.QueueEntryID(0); got != want {
		t.Fatalf("the wall settled on entry %d, want the song playing %d", got, want)
	}
}

// 墙按播放器的实际播放顺序铺：洗牌后当前歌在第一位，计数跟着变。
func TestWallUsesThePlayOrder(t *testing.T) {
	a, tt := wallApp(t, 20, 5)
	a.pl.ToggleShuffle()
	tt.Frame()
	label := Tf("%d of %d · %d to come", 1, 20, 19)
	if _, ok := tt.Find(label); !ok {
		t.Fatalf("the wall did not follow the play order: %q", tt.Texts())
	}
	for range 10 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	// 大卡的身份胶囊按播放顺序编号，当前歌现在是第 1 首。
	if _, ok := tt.Find(fmt.Sprintf("%s · 01", T("Now Playing"))); !ok {
		t.Fatalf("the big card still shows another position: %q", tt.Texts())
	}
}

// 浅色窗口从网格切到沉浸墙时，深色底必须铺满白色播控下方，切回后不能残留。
func TestWallBarFollowsSurface(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.pl.Cue([]music.Track{song("1", "甲"), song("2", "乙")})
	a.settings.WallMode = false
	a.openQueueWall()
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(false)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	for _, label := range []string{"Immersive Wall", "Cover Grid"} {
		if err := tt.Click(T(label)); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		img := tt.Image()
		// 检查三组控件之间和左右边缘的底色覆盖，不依赖玻璃的具体着色。
		for _, x := range []int{4, 250, 630, 875} {
			pixel := img.RGBAAt(x, 580-playerBarHeight/2)
			if dark := pixel.R < 128; dark != (label == "Immersive Wall") {
				t.Errorf("%s: bar at x=%d has the wrong backdrop: %v", label, x, pixel)
			}
		}
	}
}

// 顶栏的「切歌时重排」打开就重排待播并记进设置；当前歌和已播不动。
func TestWallReshuffleToggleKeepsCurrent(t *testing.T) {
	a, tt := wallApp(t, 20, 5)
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	before := a.pl.Current().ID
	if err := tt.Click(T("Reshuffle on Song Change")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.pl.ReshuffleOnSwitch() || !a.settings.WallReshuffle {
		t.Fatal("the wall switch did not turn rerolling on")
	}
	if a.pl.Current().ID != before {
		t.Fatal("turning rerolling on changed the song")
	}
	order, at := a.pl.PlayOrder()
	if at != 5 {
		t.Fatalf("the song playing moved to %d", at)
	}
	for k := 0; k <= at; k++ {
		if order[k] != k {
			t.Fatalf("the played order %v changed", order[:at+1])
		}
	}
	b, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	var got settings
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !got.WallReshuffle {
		t.Error("the wall switch was not written to the settings")
	}

	// 关掉只停重排，保留当下顺序。
	keptOrder, _ := a.pl.PlayOrder()
	kept := append([]int(nil), keptOrder...)
	if err := tt.Click(T("Reshuffle on Song Change")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pl.ReshuffleOnSwitch() {
		t.Fatal("the switch stayed on")
	}
	now, _ := a.pl.PlayOrder()
	for k := range kept {
		if now[k] != kept[k] {
			t.Fatalf("turning rerolling off reordered the queue: %v, was %v", now, kept)
		}
	}
}

// 大卡上的三点直接弹出曲目菜单。以前在点击回调里另建按钮，菜单挂到
// 一个没画出来的元素上，点了没有反应。
func TestWallBigCardMoreOpensTheMenu(t *testing.T) {
	for _, c := range []struct {
		name string
		open func(t *testing.T, a *app, tt *ui.Tester)
	}{
		{"playing", func(t *testing.T, a *app, tt *ui.Tester) {}},
		{"preview", func(t *testing.T, a *app, tt *ui.Tester) {
			r := wallRectInView(t, a, 5)
			tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
			settled(tt)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, tt := wallApp(t, 40, 0)
			c.open(t, a, tt)
			if err := tt.Click(T("More")); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if menu := menuItems(tt); len(menu) == 0 {
				t.Fatalf("the %s card's More opened no menu", c.name)
			} else if !hasMenuItem(menu, T("Remove from Queue")) {
				t.Fatalf("the %s card's More has no removing from the queue: %q", c.name, menu)
			}
		})
	}
}

// A cover's right click opens the song menu, with removing its queue position
// added on the wall.
func TestWallRightClickMenu(t *testing.T) {
	a, tt := wallApp(t, 20, 0)
	a.npPane.Set(paneQueue)
	tt.Frame()
	if err := tt.RightClick("歌003"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	inList := menuItems(tt)
	if len(inList) == 0 {
		t.Fatal("the list opened no menu")
	}
	if hasMenuItem(inList, T("Remove from Queue")) {
		t.Error("the list's menu offers removing from the queue")
	}
	closeMenu(tt)
	a.npPane.Set(paneWall)
	tt.Frame()
	if err := tt.RightClick("歌003"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	onWall := menuItems(tt)
	if !hasMenuItem(onWall, T("Remove from Queue")) {
		t.Errorf("the wall menu %q has no removing from the queue", onWall)
	}
	for _, item := range inList {
		if !hasMenuItem(onWall, item) {
			t.Errorf("the wall menu %q lost the list's %q", onWall, item)
		}
	}
}

// hasMenuItem tells whether a menu's labels include label.
func hasMenuItem(items []string, label string) bool {
	for _, item := range items {
		if item == label {
			return true
		}
	}
	return false
}

// 墙上的右键菜单只移除点中的那个队列位置，播放不受影响。
func TestWallMenuRemovesTheClickedEntry(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "第一首"), song("2", "第二首"), song("3", "第三首")})
	a.pl.Hold(18 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneWall)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetMenuPresentation(ui.PopoverMenus)
		a.view()
	}, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.RightClick("第二首"); err != nil {
		t.Fatal(err)
	}
	// 等悬停动画重画封面后再点，确保弹出的菜单不会被连带卸载。
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	if err := tt.Click(T("Remove from Queue")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.pl.Queue()) != 2 || a.pl.Queue()[1].ID != "3" {
		t.Fatalf("the wall removed the wrong entry: %v", a.pl.Queue())
	}
	if a.pl.Current().ID != "1" || a.pl.Position() != 18*time.Second {
		t.Fatal("removing a cover interrupted playback")
	}
}

// 墙设置改了立即生效，也写进本机设置；开关默认开，存反向字段。
func TestWallSettingsApply(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	if err := tt.Click(T("Wall Settings")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find(T("Cover Tint")); !ok {
		t.Fatalf("no settings panel: %q", tt.Texts())
	}
	beforeP, _ := wallPitch(1200, 800-playerBarHeight, a.settings.wallScaleOf())
	if err := tt.Click(T("Far")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.WallScale != 0.75 {
		t.Fatalf("the view is %v, want 0.75", a.settings.WallScale)
	}
	if farP, _ := wallPitch(1200, 800, 0.75); farP >= beforeP {
		t.Errorf("the far view's pitch is %v, the default's %v", farP, beforeP)
	}
	if a.wallState.zoomAt.IsZero() {
		t.Error("the view snapped to the new pitch instead of easing")
	}
	if err := tt.Click(T("Strong")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.WallTintLevel != "strong" {
		t.Errorf("the tint is %q, want strong", a.settings.WallTintLevel)
	}
	// 预设和滑杆必须共享同一档位，越过最后一档仍吸附在最近视角。
	settled(tt)
	zoom, ok := tt.AccessByRole(ui.RoleSlider, T("View"))
	if !ok {
		t.Fatal("no wall zoom slider")
	}
	tt.Drag(zoom.Bounds.Center(), ui.Point{X: zoom.Bounds.X + zoom.Bounds.W + 4, Y: zoom.Bounds.Center().Y})
	tt.Frame()
	if a.settings.WallScale != 1.25 {
		t.Fatalf("zoom after drag = %v, want 1.25", a.settings.WallScale)
	}
	for _, label := range []string{T("Lights Out"), T("Show Numbers"), T("Follow the Song")} {
		clickSettingRole(t, tt, ui.RoleSwitch, label)
		tt.Frame()
	}
	if !a.settings.WallLightsOut || !a.settings.WallIndexOff || !a.settings.WallFollowOff {
		t.Errorf("settings after the switches: lights out %v, numbers off %v, follow off %v",
			a.settings.WallLightsOut, a.settings.WallIndexOff, a.settings.WallFollowOff)
	}
}

// Esc 关设置抽屉时先滑出再消失，不瞬间不见。
func TestWallSettingsSlidesOut(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	if err := tt.Click(T("Wall Settings")); err != nil {
		t.Fatal(err)
	}
	for range 14 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
	}
	if _, ok := tt.Find(T("Cover Tint")); !ok {
		t.Fatal("no settings drawer")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.wallState.settingsOpen {
		t.Fatal("Esc left the drawer open")
	}
	if _, ok := tt.Find(T("Cover Tint")); !ok {
		t.Fatal("the drawer vanished instead of sliding out")
	}
	for range 12 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
	}
	if _, ok := tt.Find(T("Cover Tint")); ok {
		t.Error("the drawer is still there after sliding out")
	}
}

// 墙设置写进 settings.json，重新读出来还在。
func TestWallSettingsPersist(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settings.WallScale = 1.25
	a.settings.WallLightsOut = true
	a.settings.WallTintLevel = "strong"
	if err := a.settings.save(); err != nil {
		t.Fatal(err)
	}
	var got settings
	b, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.WallScale != 1.25 || !got.WallLightsOut || got.WallTintLevel != "strong" {
		t.Errorf("read back scale %v, lights out %v, tint %q", got.WallScale, got.WallLightsOut, got.WallTintLevel)
	}
}

// 墙格按格子大小取图：小格 240，大格 400，大卡 600。
func TestWallCoverPixels(t *testing.T) {
	for _, c := range []struct {
		size float32
		want int
	}{{152, 240}, {472, 600}, {232, 400}} {
		if got := wallCoverPixels(c.size); got != c.want {
			t.Errorf("%v covers are fetched at %d px, want %d", c.size, got, c.want)
		}
	}
}

// With MM_FRAMES set, saves the wall of a long queue and a short one.
func TestWallFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	for _, n := range []int{300, 7} {
		a, tt := wallApp(t, n, min(n-1, 40))
		colors := []style.Color{style.RGB(220, 120, 160), style.RGB(90, 140, 220), style.RGB(240, 200, 110), style.RGB(120, 200, 170), style.RGB(170, 120, 230)}
		for i := range a.pl.Queue() {
			url := fmt.Sprintf("art%d", i)
			a.pl.Queue()[i].Album.ImageURL = url
			giveCover(a, url, coverImage(colors[i%len(colors)], colors[(i+2)%len(colors)]))
		}
		// 测试直接填入封面缓存，模拟正式加载完成后的通知。
		bump(a.wallState.tick)
		if n == 300 {
			if a.art.get(sized("art0", 600), false) == nil {
				t.Fatal("the fixture cover is not in the cache")
			}
		}
		tt.Advance(time.Second)
		tt.Frame()
		saveFrame(t, dir, fmt.Sprintf("wall-%d.png", n), tt.Image())
		if n == 7 {
			// 单屏队列滚动到边缘时仍应留在屏幕里。
			tt.Scroll(ui.Point{X: 600, Y: 400}, -900, -700)
			tt.Advance(200 * time.Millisecond)
			tt.Frame()
			saveFrame(t, dir, "wall-empty.png", tt.Image())
			continue
		}
		if n == 300 {
			// 展开另一张封面：记录弹簧长大的几帧和落定后的预览形态。
			r := wallRectInView(t, a, wallSongOnScreen(t, a, 0, false))
			tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
			tt.Frame()
			saveFrame(t, dir, "wall-grow-0.png", tt.Image())
			steps := []struct {
				at time.Duration
				d  time.Duration
			}{
				{80 * time.Millisecond, 80 * time.Millisecond},
				{160 * time.Millisecond, 80 * time.Millisecond},
				{270 * time.Millisecond, 110 * time.Millisecond},
			}
			for _, s := range steps {
				tt.Advance(s.d)
				tt.Frame()
				saveFrame(t, dir, fmt.Sprintf("wall-grow-%d.png", s.at.Milliseconds()), tt.Image())
			}
			for range 40 {
				tt.Advance(50 * time.Millisecond)
				tt.Frame()
			}
			saveFrame(t, dir, "wall-preview.png", tt.Image())
			// 底部设置抽屉滑入后的一帧，以及关灯后的整面墙。
			if err := tt.Click(T("Wall Settings")); err == nil {
				for range 14 {
					tt.Advance(20 * time.Millisecond)
					tt.Frame()
				}
				saveFrame(t, dir, "wall-settings.png", tt.Image())
				// Esc 关抽屉：先存滑出中的一帧，再等它走完。
				tt.Key(0, ui.KeyEscape)
				tt.Advance(100 * time.Millisecond)
				tt.Frame()
				saveFrame(t, dir, "wall-settings-closing.png", tt.Image())
				for range 8 {
					tt.Advance(20 * time.Millisecond)
					tt.Frame()
				}
				a.settings.WallLightsOut = true
				tt.Frame()
				saveFrame(t, dir, "wall-lights-out.png", tt.Image())
				a.settings.WallLightsOut = false
				// 在右下角按 Ctrl+滚轮拉远一档：以指针为中心缩放。
				a.settings.WallScale = 1
				a.wallState.zoomAt, a.wallState.zoomPoint = time.Time{}, false
				a.wallSetScaleAt(0.5, 900, 300)
				for range 20 {
					tt.Advance(20 * time.Millisecond)
					tt.Frame()
				}
				saveFrame(t, dir, "wall-far.png", tt.Image())
			}
		}
	}
}

// giveWallCovers puts a gradient cover on every song of the wall.
func giveWallCovers(a *app) {
	colors := []style.Color{style.RGB(220, 120, 160), style.RGB(90, 140, 220), style.RGB(240, 200, 110), style.RGB(120, 200, 170), style.RGB(170, 120, 230)}
	for i := range a.pl.Queue() {
		url := fmt.Sprintf("art%d", i)
		a.pl.Queue()[i].Album.ImageURL = url
		giveCover(a, url, coverImage(colors[i%len(colors)], colors[(i+2)%len(colors)]))
	}
}

// With MM_FRAMES set, saves a wide, flat cover with a long title growing:
// the case where scaling by width alone would clip the text.
func TestWallWideCardFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	a, tt := wallApp(t, 7, 0)
	for i := range a.pl.Queue() {
		a.pl.Queue()[i].Name = fmt.Sprintf("歌%03d 一个很长的名字", i)
	}
	giveWallCovers(a)
	tt.Frame()
	// 七首队列两侧有横向封面，直接按真实卡片查找，不假定它属于某个模板块。
	var r ui.Rect
	for i := 1; i < len(a.pl.Queue()); i++ {
		if card := wallRectInView(t, a, i); card.W > card.H {
			r = card
			break
		}
	}
	if r.W == 0 {
		t.Fatal("no wide card in view")
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	saveFrame(t, dir, "wall-wide-0.png", tt.Image())
	for _, ms := range []int{40, 80} {
		tt.Advance(40 * time.Millisecond)
		tt.Frame()
		saveFrame(t, dir, fmt.Sprintf("wall-wide-%d.png", ms), tt.Image())
	}
	for range 40 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	saveFrame(t, dir, "wall-wide-settled.png", tt.Image())
}

// With MM_FRAMES set, saves Esc going back to the song playing, whose
// lyrics wait for the card to settle.
func TestWallLyricsFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	a, tt := wallApp(t, 40, 0)
	a.pl.SetLyrics(lyrics.Build("[00:00]让风慢慢经过\n[00:30]这一刻，唱给你听", ""))
	giveWallCovers(a)
	tt.Frame()
	r := wallRectInView(t, a, 5)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	for range 3 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	saveFrame(t, dir, "wall-lyrics-160.png", tt.Image())
	// 等大卡自己落定，再取一张歌词刚开始出现后 40ms 的帧，分清淡入和瞬显。
	for i := 0; i < 200 && a.wallState.lyricAt.IsZero(); i++ {
		tt.Advance(10 * time.Millisecond)
		tt.Frame()
	}
	tt.Advance(40 * time.Millisecond)
	tt.Frame()
	saveFrame(t, dir, "wall-lyrics-fade-40.png", tt.Image())
	for range 40 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	saveFrame(t, dir, "wall-lyrics-settled.png", tt.Image())
	// 换到第二句：取交叉淡变中间和结束的两帧，看旧句淡出、新句淡入。
	a.pl.Seek(30 * time.Second)
	tt.Frame()
	for _, ms := range []int{80, 180} {
		tt.Advance(time.Duration(ms) * time.Millisecond)
		tt.Frame()
		saveFrame(t, dir, fmt.Sprintf("wall-lyrics-swap-%d.png", ms), tt.Image())
	}
}

// 点当前卡上的下一首：大卡和镜头都不立刻跳走，指针静置后才跟到新歌。
// 以前切歌是当场重展开，下一首一点整张卡就换了。
func TestWallNextButtonWaitsForIdle(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	before := a.wallState.cam.position()
	old := a.wallState.expID
	if err := tt.Click("wall-card-next"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.pl.Current().Name; got != "歌001" {
		t.Fatalf("next played %s, want 歌001", got)
	}
	if a.wallState.expID != old {
		t.Fatal("the big card switched to the new song at once")
	}
	if got := a.wallState.cam.position(); got != before {
		t.Fatalf("the camera moved before the pointer had been still: %v → %v", before, got)
	}
	for i := 0; i < 40 && a.wallState.expID == old; i++ {
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
	}
	if got, want := a.wallState.expID, a.pl.QueueEntryID(1); got != want {
		t.Fatalf("the wall settled on entry %d, want the song playing %d", got, want)
	}
}

// With MM_FRAMES set, saves the big card sliding to its new cell after
// Play Next, then returning to the song playing once the pointer is still.
func TestWallNextFrames(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	a, tt := wallApp(t, 40, 0)
	giveWallCovers(a)
	tt.Frame()
	r := wallRectInView(t, a, 5)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	for range 10 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	saveFrame(t, dir, "wall-next-0.png", tt.Image())
	preview := a.wallState.expID
	if err := tt.Click(T("Play Next")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	saveFrame(t, dir, "wall-next-reflow-0.png", tt.Image())
	for _, ms := range []int{40, 80} {
		tt.Advance(40 * time.Millisecond)
		tt.Frame()
		saveFrame(t, dir, fmt.Sprintf("wall-next-reflow-%d.png", ms), tt.Image())
	}
	for range 20 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	saveFrame(t, dir, "wall-next-reflow-settled.png", tt.Image())
	// 等到归位那一帧再取图：一次 Advance 太久会把回程动画也走完。
	for i := 0; i < 40 && a.wallState.expID == preview; i++ {
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
	}
	saveFrame(t, dir, "wall-next-return-0.png", tt.Image())
	for _, ms := range []int{80, 160} {
		tt.Advance(80 * time.Millisecond)
		tt.Frame()
		saveFrame(t, dir, fmt.Sprintf("wall-next-return-%d.png", ms), tt.Image())
	}
	for range 30 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	saveFrame(t, dir, "wall-next-return-settled.png", tt.Image())
}

// 墙滚到尽头的空位上时向电台续取：新歌接在队列后面，墙跟着变长；看着
// 全是封面时不伸手要。普通队列没有电台可续，到边就是到头。
func TestWallAsksTheRadioAtItsEdge(t *testing.T) {
	a := newTestApp()
	// 中心一块加第 1 圈正好 108 首，坐满后视野里没有空位。
	tracks := make([]music.Track, 108)
	for i := range tracks {
		tracks[i] = song(fmt.Sprintf("s%d", i), fmt.Sprintf("歌%03d", i))
	}
	a.pl.Cue(tracks)
	asked := 0
	a.pl.AttachRadio("fake\x00station\x00Station", func(got func([]music.Track)) {
		asked++
		more := make([]music.Track, 8)
		for i := range more {
			id := 108 + asked*8 + i
			more[i] = song(fmt.Sprintf("s%d", id), fmt.Sprintf("歌%03d", id))
		}
		got(more)
	})
	a.nowPlaying.Set(true)
	a.npPane.Set(paneWall)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if got := len(a.pl.Queue()); got != 108 {
		t.Fatalf("the wall asked for more with no gap in view: %d songs", got)
	}
	// 滚到墙的尽头，第 2 圈的空位进入视野，续取的歌随后接在队列末尾。
	tt.Scroll(ui.Point{X: 600, Y: 400}, -4000, 0)
	tt.Scroll(ui.Point{X: 600, Y: 400}, 0, 4000)
	tt.Frame()
	tt.Frame()
	if got := len(a.pl.Queue()); got != 116 {
		t.Fatalf("the wall did not ask for more at its edge: %d songs", got)
	}
	// 每首歌正好占一格，新歌没有把旧歌重铺一遍。
	ws := &a.wallState
	order, at := a.pl.PlayOrder()
	if want, got := len(a.wallVisible(a.pl.Queue(), order, at)), len(ws.cells); got != want {
		t.Errorf("the wall placed %d of %d songs", got, want)
	}
	seen := map[[3]int]bool{}
	for _, ref := range ws.cells {
		key := [3]int{ref.bx, ref.by, ref.slot}
		if seen[key] {
			t.Fatalf("cell %v holds more than one song", key)
		}
		seen[key] = true
	}
}

// 中心一块坐满、视野旁边还有空位时也向电台续取：新歌落进眼前那一圈的空位，
// 已经上墙的封面原地不动；往别的方向看也照样补。
func TestWallFeedsAroundTheGapInView(t *testing.T) {
	a := newTestApp()
	tracks := make([]music.Track, 12)
	for i := range tracks {
		tracks[i] = song(fmt.Sprintf("s%d", i), fmt.Sprintf("歌%03d", i))
	}
	a.pl.Cue(tracks)
	asked := 0
	a.pl.AttachRadio("fake\x00station\x00Station", func(got func([]music.Track)) {
		asked++
		more := make([]music.Track, 8)
		for i := range more {
			id := 12 + asked*8 + i
			more[i] = song(fmt.Sprintf("s%d", id), fmt.Sprintf("歌%03d", id))
		}
		got(more)
	})
	a.nowPlaying.Set(true)
	a.npPane.Set(paneWall)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	// 中心一块的 12 首坐满了，但四邻还空着，视野里看得见空位。
	if got := len(a.pl.Queue()); got != 20 {
		t.Fatalf("the wall did not ask with gaps in view: %d songs", got)
	}
	// 新歌就铺在视野边上，不跳到更外面去。
	ws := &a.wallState
	if ref := ws.cellAt(19); max(abs(ref.bx), abs(ref.by)) > 1 {
		t.Errorf("the new songs went to block (%d,%d), off the visible ring", ref.bx, ref.by)
	}
	// 还看得见空位就接着补；补进来的歌不挪已经上墙的卡。
	stayed := wallSongOnScreen(t, a, 1, false)
	moved := wallRectInView(t, a, stayed)
	// Tester 会逐帧执行定时回调，在第一个续取周期内观察，避免跨过两次到期。
	tt.Advance(time.Second)
	tt.Frame()
	if got := len(a.pl.Queue()); got != 28 {
		t.Fatalf("the wall stopped asking while the gap was still in view: %d songs", got)
	}
	if now := wallRectInView(t, a, stayed); now != moved {
		t.Errorf("the cover moved from %v to %v when the wall grew", moved, now)
	}
	// 换个方向看，空位照样算墙的尽头。
	tt.Scroll(ui.Point{X: 600, Y: 400}, 4000, 0)
	tt.Frame()
	tt.Advance(2 * time.Second)
	tt.Frame()
	if got := len(a.pl.Queue()); got != 36 {
		t.Fatalf("looking the other way left %d songs, want the wall to keep filling", got)
	}
}

// With MM_FRAMES set, saves one viewport before and after the wall fills the
// gap around the card playing. The radio is a stand-in, not a real source.
func TestWallGapFillFrames(t *testing.T) {
	dir := framesDir(t)
	a := newTestApp()
	colors := []style.Color{style.RGB(220, 120, 160), style.RGB(90, 140, 220), style.RGB(240, 200, 110), style.RGB(120, 200, 170), style.RGB(170, 120, 230)}
	cover := func(i int) string {
		url := fmt.Sprintf("gap%d", i)
		giveCover(a, url, coverImage(colors[i%len(colors)], colors[(i+2)%len(colors)]))
		return url
	}
	tracks := make([]music.Track, 12)
	for i := range tracks {
		tracks[i] = song(fmt.Sprintf("s%d", i), fmt.Sprintf("歌%03d", i), "歌手")
		tracks[i].Album.ImageURL = cover(i)
	}
	a.pl.Cue(tracks)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneWall)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	// 镜头挪到中心块右边：视野里除了左边那一条卡，其余都是右邻那一块的空槽。
	// 续取的新歌该填进这片空白，而不是回到墙中心去。
	tt.Scroll(ui.Point{X: 600, Y: 400}, -600, 0)
	tt.Frame()
	saveFrame(t, dir, "wall-gap-before.png", tt.Image())

	// 接上电台（替身）：只回来 8 首，也要落在这一屏里。
	for i := 12; i < 36; i++ {
		cover(i)
	}
	asked := 0
	a.pl.AttachRadio("fake\x00station\x00Station", func(got func([]music.Track)) {
		asked++
		more := make([]music.Track, 8)
		for i := range more {
			id := 12 + (asked-1)*8 + i
			more[i] = song(fmt.Sprintf("s%d", id), fmt.Sprintf("歌%03d", id), "歌手")
			more[i].Album.ImageURL = fmt.Sprintf("gap%d", id)
		}
		got(more)
	})
	tt.Advance(time.Second)
	tt.Frame()
	// 续取的歌在下一帧才上墙：队列和播放顺序不是同一刻更新的。
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if asked == 0 {
		t.Fatal("the wall did not ask for more with gaps in view")
	}
	p, gap := wallPitch(1200, 800-playerBarHeight, a.settings.wallScaleOf())
	ws := &a.wallState
	shown, inView := wallShown(a), 0
	for k := 12; k < len(shown); k++ {
		ref := ws.cellAt(k)
		cells := ws.cellsAt(ref.bx, ref.by)
		w := wallWorldF(ref.bx, ref.by, cells[ref.slot], p, gap)
		x, y := float64(w.X)-ws.cam.x, float64(w.Y)-ws.cam.y
		if x+float64(w.W) > 0 && x < 1200 && y+float64(w.H) > 0 && y < 800 {
			inView++
		}
	}
	if inView == 0 {
		t.Fatalf("none of the %d new covers landed in the viewport", len(shown)-12)
	}
	saveFrame(t, dir, "wall-gap-after.png", tt.Image())
}

// 镜头挪到哪一侧，续取的新歌就落进那一侧看得见的空槽，不是落在视野外；
// 只回来一小批也看得见，已经上墙的封面原地不动。四个方向都试。
func TestWallFillsVisibleGapsFirst(t *testing.T) {
	for _, dir := range []struct {
		name   string
		dx, dy float32
	}{{"right", -4000, 0}, {"left", 4000, 0}, {"down", 0, -4000}, {"up", 0, 4000}} {
		t.Run(dir.name, func(t *testing.T) {
			a := newTestApp()
			tracks := make([]music.Track, 12)
			for i := range tracks {
				tracks[i] = song(fmt.Sprintf("s%d", i), fmt.Sprintf("歌%03d", i))
			}
			a.pl.Cue(tracks)
			a.nowPlaying.Set(true)
			a.npPane.Set(paneWall)
			tt := ui.NewTester(a.view, 1200, 800)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			// 中心块填满后固定环序下一次填的是左上那一块；镜头挪开之后再续取，
			// 新歌得跟着眼睛走。
			tt.Scroll(ui.Point{X: 600, Y: 400}, dir.dx, dir.dy)
			tt.Frame()
			before := slices.Clone(a.wallState.cells)
			asked := 0
			a.pl.AttachRadio("fake\x00station\x00Station", func(got func([]music.Track)) {
				asked++
				more := make([]music.Track, 8)
				for i := range more {
					id := 12 + (asked-1)*8 + i
					more[i] = song(fmt.Sprintf("s%d", id), fmt.Sprintf("歌%03d", id))
				}
				got(more)
			})
			tt.Advance(time.Second)
			tt.Frame()
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
			shown := wallShown(a)
			if len(shown) <= 12 {
				t.Fatalf("the wall never grew: %d songs", len(shown))
			}
			// 追加只在末尾，旧卡一个格子都不改。
			for k, ref := range before {
				if got := a.wallState.cellAt(k); got != ref {
					t.Fatalf("cover %d moved from %v to %v", k+1, ref, got)
				}
			}
			// 新卡至少有一张落在当前视口里。
			p, gap := wallPitch(1200, 800-playerBarHeight, a.settings.wallScaleOf())
			ws := &a.wallState
			inView := 0
			for k := 12; k < len(shown); k++ {
				ref := ws.cellAt(k)
				cells := ws.cellsAt(ref.bx, ref.by)
				w := wallWorldF(ref.bx, ref.by, cells[ref.slot], p, gap)
				x, y := float64(w.X)-ws.cam.x, float64(w.Y)-ws.cam.y
				if x+float64(w.W) <= 0 || x >= 1200 || y+float64(w.H) <= 0 || y >= 800 {
					continue
				}
				inView++
			}
			if inView == 0 {
				t.Fatalf("none of the %d new covers landed in the viewport", len(shown)-12)
			}
		})
	}
}

// 普通队列没有电台续取：滚到墙边也不会有新歌进来。
func TestWallDoesNotFeedAPlainQueue(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	tt.Scroll(ui.Point{X: 600, Y: 400}, -4000, 0)
	tt.Scroll(ui.Point{X: 600, Y: 400}, 0, 4000)
	tt.Frame()
	tt.Frame()
	if got := len(a.pl.Queue()); got != 40 {
		t.Errorf("a plain queue grew to %d songs at the wall's end", got)
	}
}

// wallShown is the play positions the wall actually lays out.
func wallShown(a *app) []int {
	queue := a.pl.Queue()
	order, at := a.pl.PlayOrder()
	return a.wallVisible(queue, order, at)
}

// 队列里两条同一录音时，墙只画一条；点它展开的是那一条，移除后另一条接上来。
func TestWallShowsOneCopyOfARecording(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{
		song("a1", "同一首", "歌手"),
		song("a2", "同一首", "歌手"),
		song("b1", "另一首", "歌手"),
	})
	a.pl.Hold(18 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneWall)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetMenuPresentation(ui.PopoverMenus)
		a.view()
	}, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	if got := wallShown(a); !slices.Equal(got, []int{0, 2}) {
		t.Fatalf("the wall lays out %v, want the recording once and 另一首", got)
	}
	// 点「另一首」展开的是它自己的队列项，不是被去重藏起来的那条。
	r := wallRectInView(t, a, 2)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if got, want := a.wallState.expID, a.pl.QueueEntryID(2); got != want {
		t.Fatalf("the click opened entry %d, want %d", got, want)
	}
	// 移除墙上那唯一一张「同一首」；同一录音的第二份接上来，队列本身不被改写。
	if err := tt.RightClick("同一首"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(T("Remove from Queue")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if q := a.pl.Queue(); len(q) != 2 || q[0].ID != "a2" {
		t.Fatalf("removing the cover left %v, want a2 and b1", q)
	}
	if got := len(wallShown(a)); got != 2 {
		t.Errorf("the wall shows %d songs after the removal, want 2", got)
	}
}

// 电台续取带回同一录音的另一份时不上墙，新歌照常接上；全是重复时退避，
// 不每帧伸手要。
func TestWallFeedsPastDuplicateRecordings(t *testing.T) {
	a := newTestApp()
	// 108 首坐满中心一块和第 1 圈：视野里没有空位，滚到尽头才要第一批。
	tracks := make([]music.Track, 108)
	for i := range tracks {
		tracks[i] = song(fmt.Sprintf("s%d", i), fmt.Sprintf("歌%03d", i), "歌手")
	}
	a.pl.Cue(tracks)
	asked := 0
	a.pl.AttachRadio("fake\x00station\x00Station", func(got func([]music.Track)) {
		asked++
		more := make([]music.Track, 16)
		if asked == 1 {
			for i := range 8 {
				// 与队列里已有的歌同录音，来源条目不同：播放器照常追加，墙不画。
				more[i] = song(fmt.Sprintf("dup%d-%d", asked, i), fmt.Sprintf("歌%03d", i), "歌手")
			}
			for i := 8; i < 16; i++ {
				more[i] = song(fmt.Sprintf("new%d-%d", asked, i), fmt.Sprintf("新歌%d-%d", asked, i), "歌手")
			}
		} else {
			// 之后全是重复录音，墙没有可铺的新东西。
			for i := range 16 {
				more[i] = song(fmt.Sprintf("dup%d-%d", asked, i), fmt.Sprintf("歌%03d", i%8), "歌手")
			}
		}
		got(more)
	})
	a.nowPlaying.Set(true)
	a.npPane.Set(paneWall)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	// 滚到墙的尽头：第一批 8 条重复进队列但不上墙，8 条新歌上墙。
	tt.Scroll(ui.Point{X: 600, Y: 400}, -4000, 0)
	tt.Scroll(ui.Point{X: 600, Y: 400}, 0, 4000)
	tt.Frame()
	tt.Frame()
	if got := len(a.pl.Queue()); got != 124 {
		t.Fatalf("the first batch left %d queue entries, want 124", got)
	}
	vis := wallShown(a)
	if len(vis) != 116 {
		t.Fatalf("the wall lays out %d songs, want 116", len(vis))
	}
	order, _ := a.pl.PlayOrder()
	if got := a.pl.Queue()[order[vis[len(vis)-1]]].Name; got != "新歌1-15" {
		t.Errorf("the wall ends at %s, want the new song", got)
	}

	// 还在末尾，节流过后再要一次；这批全是重复，墙不再变长，也不连着要。
	tt.Advance(2 * time.Second)
	tt.Frame()
	if asked != 2 {
		t.Fatalf("the wall asked %d times, want a second try after the throttle", asked)
	}
	if got := len(wallShown(a)); got != 116 {
		t.Fatalf("duplicate recordings grew the wall to %d songs", got)
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	tt.Advance(30 * time.Second)
	tt.Frame()
	if asked != 2 {
		t.Errorf("the wall kept asking with nothing new: %d times", asked)
	}
}

// 聚合漫游入口同样适用：缓冲里与队列同录音的歌被混排过滤，新歌才接上墙。
func TestWallRoamFeedSkipsDuplicateRecordings(t *testing.T) {
	a := newTestApp()
	// 108 首坐满中心一块和第 1 圈：滚到尽头才轮到漫游续取。
	tracks := make([]music.Track, 108)
	for i := range tracks {
		tracks[i] = song(fmt.Sprintf("s%d", i), fmt.Sprintf("歌%03d", i), "歌手")
	}
	a.pl.Cue(tracks)
	buf := make([]music.Track, 16)
	for i := range 8 {
		buf[i] = song(fmt.Sprintf("dup%d", i), fmt.Sprintf("歌%03d", i), "歌手")
		buf[i].Source = "fake"
	}
	for i := 8; i < 16; i++ {
		buf[i] = song(fmt.Sprintf("new%d", i), fmt.Sprintf("新歌%d", i), "歌手")
		buf[i].Source = "fake"
	}
	a.roam = roamState{
		picks:   map[string][]string{"fake": {"station"}},
		weights: map[string]int{roamLane("fake", "station"): 1},
		buf:     map[string][]music.Track{roamLane("fake", "station"): buf},
		seen:    map[string]bool{},
	}
	a.pl.AttachRadio(roamRadioName(), a.radioFeed(roamRadioName()))
	a.nowPlaying.Set(true)
	a.npPane.Set(paneWall)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	tt.Scroll(ui.Point{X: 600, Y: 400}, -4000, 0)
	tt.Scroll(ui.Point{X: 600, Y: 400}, 0, 4000)
	tt.Frame()
	tt.Frame()
	// 缓冲里的 8 条重复被混排挡在队列外，只有 8 条新歌进来，全部上墙。
	if got := len(a.pl.Queue()); got != 116 {
		t.Fatalf("the roam feed left %d songs, want 116", got)
	}
	if got := len(wallShown(a)); got != 116 {
		t.Errorf("the wall lays out %d songs, want 116", got)
	}
}

// 同源同 ID 的 Live 重复项只画一份；播放第二份时它顶替第一份，墙打开的就是
// 正在播的那一份，点另一首展开的也是它自己的队列项。
func TestWallShowsOneCopyOfARepeatedLive(t *testing.T) {
	a := newTestApp()
	live := song("live", "同一首（Live）", "歌手")
	live.Source = "fake"
	b := song("b", "另一首", "歌手")
	b.Source = "fake"
	a.pl.Cue([]music.Track{live, live, b})
	a.pl.Jump(1)
	a.pl.Hold(18 * time.Second)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneWall)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if got := wallShown(a); !slices.Equal(got, []int{1, 2}) {
		t.Fatalf("the wall lays out %v, want the playing copy and 另一首", got)
	}
	if got, want := a.wallState.expID, a.pl.QueueEntryID(1); got != want {
		t.Fatalf("the wall opened entry %d, want the playing %d", got, want)
	}
	r := wallRectInView(t, a, 2)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if got, want := a.wallState.expID, a.pl.QueueEntryID(2); got != want {
		t.Fatalf("the click opened entry %d, want %d", got, want)
	}
}

// 电台回包为空时不连着要：等够退避时间再试。
func TestWallDoesNotKeepAskingAnEmptyRadio(t *testing.T) {
	a := newTestApp()
	// 108 首坐满中心一块和第 1 圈：那一声要，是滚到尽头的那一次。
	tracks := make([]music.Track, 108)
	for i := range tracks {
		tracks[i] = song(fmt.Sprintf("s%d", i), fmt.Sprintf("歌%03d", i), "歌手")
	}
	a.pl.Cue(tracks)
	asked := 0
	a.pl.AttachRadio("fake\x00station\x00Station", func(got func([]music.Track)) {
		asked++
		got(nil)
	})
	a.nowPlaying.Set(true)
	a.npPane.Set(paneWall)
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	tt.Scroll(ui.Point{X: 600, Y: 400}, -4000, 0)
	tt.Scroll(ui.Point{X: 600, Y: 400}, 0, 4000)
	tt.Frame()
	tt.Frame()
	if asked != 1 {
		t.Fatalf("the wall asked %d times, want 1", asked)
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	tt.Advance(30 * time.Second)
	tt.Frame()
	if asked != 1 {
		t.Errorf("the wall re-asked an empty radio %d times", asked)
	}
}

// solidBitmap is a cover of col, lighter toward its foot.
func solidBitmap(col style.Color) *ui.Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		c := col.Mix(style.RGB(255, 255, 255), float32(y)/64)
		for x := range 32 {
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, 255
		}
	}
	return ui.NewBitmap(img)
}

// 开着「切歌时重排」点大卡里的播放，重排把卡挪到新格时卡要留在指针下面：
// 镜头跟着卡走，不能让卡跳走。
func TestWallCardStaysUnderPointerWhenQueueReorders(t *testing.T) {
	a, tt := wallApp(t, 1691, 0)
	a.pl.SetReshuffleOnSwitch(true)
	settled(tt)
	r := wallRectInView(t, a, 5)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	settled(tt)
	before := wallBigCardRect(a)
	rb, ok := tt.Find(T("Play"))
	if !ok {
		t.Fatal("no play button on the preview card")
	}
	tt.ClickAt(rb.Center())
	tt.Frame()
	var worst float32
	for range 45 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		got := wallBigCardRect(a)
		worst = max(worst, float32(math.Abs(float64(got.X-before.X))), float32(math.Abs(float64(got.Y-before.Y))))
	}
	if worst > 1 {
		t.Errorf("the card moved %.1fpx on screen after the click, want it to stay under the pointer", worst)
	}
}

// wallBigCardRect 是展开的大卡这一帧在屏幕上的矩形，过渡中取弹簧的中间值。
func wallBigCardRect(a *app) ui.Rect {
	ws := &a.wallState
	cells := ws.cellsAt(ws.expBX, ws.expBY)
	r := wallWorldF(ws.expBX, ws.expBY, cells[ws.expSlot], ws.pitch, ws.gap)
	return ui.Rect{X: float32(float64(r.X) - ws.cam.x), Y: float32(float64(r.Y) - ws.cam.y), W: r.W, H: r.H}
}

// 按住一张普通卡时它有按下进度；拖成拖动后消失，松手后弹回。
func TestWallCardPressFades(t *testing.T) {
	a, tt := wallApp(t, 40, 0)
	settled(tt)
	ws := &a.wallState
	r := wallRectInView(t, a, 5)
	at := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.MoveTo(at)
	tt.Advance(120 * time.Millisecond)
	tt.Frame()
	ref := ws.hover
	if !ref.ok {
		t.Fatal("the pointer is not over a card")
	}
	tt.Press(at, 0)
	tt.Advance(120 * time.Millisecond)
	tt.Frame()
	if v, _ := ws.pressProgress(ref, 1); v != 1 {
		t.Errorf("the pressed card is at %v, want 1", v)
	}
	tt.MoveTo(ui.Point{X: at.X + 40, Y: at.Y})
	tt.Advance(120 * time.Millisecond)
	tt.Frame()
	if v, moving := ws.pressProgress(ref, 0); v != 0 || moving {
		t.Errorf("the dragged card is at %v moving %v, want it back at 0", v, moving)
	}
	tt.Release(ui.Point{X: at.X + 40, Y: at.Y})
}

package app

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// 封面墙：12×8 单元的模板拼贴，当前歌在墙里放大成 6×6 大卡，点别的封面
// 原位展开、周围让位，镜头用弹簧跟过去。版式与手感和 MyMusic 的墙一致。
//
// 墙的世界坐标以格距 p 为单位，镜头位置是可见区域左上角。卡片每帧按
// 世界坐标减镜头摆放，命中用同一套换算，动画中也不会点错。

// wallState 是墙的镜头、展开位置和手势。
type wallState struct {
	gridScroll *ui.ScrollState
	gridCols   int
	gridStride float32
	gridY      float32
	gridAnchor int // 手动浏览时的播放顺序下标，-1 跟随当前歌曲。

	tick    *ui.Signal[int]
	pointer ui.Point
	over    bool
	next    time.Duration
	panel   *ui.Signal[bool]
	cam     wallCamera
	last    time.Time

	// expanded 是墙里展开的大卡：块坐标、块内位、队列项身份。
	expanded bool
	expBX    int
	expBY    int
	expSlot  int
	expID    uint64

	// playingID 是上次看到的播放项，用来识别真正的切歌。
	playingID uint64

	// drag 是这次按下的手势，nil 表示没有按着。
	drag *wallDrag

	// hover 是悬停的卡片，用来提亮。
	hover wallRef

	// focus 是键盘选中的卡；focusID 是它的队列项身份，队列重排后焦点跟着卡走。
	// focusSet 表示键盘已经进过墙，鼠标按下后交还给指针。
	focus    wallRef
	focusID  uint64
	focusSet bool
	// 键盘回调在帧之间执行，要用上一帧算好的格距、缝和视口大小。
	pitch, gap   float32
	viewW, viewH float32
	animate      bool

	// anims 是正在重排的块：展开/换卡时旧块复原、新块让位，用弹簧过渡。
	anims map[wallBlock]*wallBlockAnim

	// cells 是墙位序号（可见序列下标）→ 真正坐的格子：渲染、点击和镜头都
	// 按它取，不另算一套。队列变长时只在末尾追加，已经上墙的格子不动；新歌
	// 先填视野里的空槽，视野里没空槽了再填视野附近最近的空槽。
	cells []wallRef
	// fit 按可见序号保存单屏排布的目标矩形。电台和放不下的队列仍按原模板延伸。
	fit      []wallCellF
	fitCount int
	// taken 是 cells 的反查（块坐标 + 块内位 → 墙位序号）：没有条目就是空槽。
	taken map[[3]int]int
	// now 是当前帧的时间，命中与动画都按它取几何。
	now time.Time
	// lyricAt 是这轮歌词开始淡入的时刻，lyricSeen 表示已经起过淡入。
	lyricAt   time.Time
	lyricSeen bool
	// cardAt 是大卡内容的出现时刻；同一张卡被队列重排挪位时不重置，
	// 文字和按钮不会在滑动途中闪一下。
	cardAt time.Time
	// lyricCur / lyricPrev 是换句前后的歌词行，lyricSwap 是换上的时刻：
	// 160ms 里旧句淡出、新句淡入。
	lyricCur, lyricPrev int
	lyricSwap           time.Time
	// exits 是刚退出展开的卡片和时刻：各自的遮罩在 300ms 里加回来。
	exits map[wallRef]time.Time
	// hovers 是普通卡悬停提亮的进度，移开时淡回。
	hovers map[wallRef]wallHover
	// presses 是普通卡被按下的进度：按下时缩小，松手或拖走时弹回。
	presses map[wallRef]wallHover
	// followNow 是 Esc 从预览回到当前歌大卡的请求，在下一帧按实际格距执行。
	followNow bool
	// followAt 是回到当前播放的时刻：切歌或「下一首播放」后先等指针静置，
	// 一动就顺延；到点还没动才归位，不打断正在看的卡。
	followAt time.Time

	settingsOpen bool

	// pal 是这一帧的墙配色；palSet 之前用中性色。paletteFor 从当前封面
	// 主色推目标色，换歌时 450ms 渐变。
	pal            wallPalette
	palSet         bool
	palFrom, palTo wallPalette
	palTint        style.Color
	palAlpha       float32
	palAt          time.Time
	// zoomAccum 是 Ctrl+滚轮累计的行程，攒够一格才换视角档，触控板不会
	// 一次滑过好几档。
	zoomAccum float32
	// zoomFrom / zoomAt 是视角换档的过渡：格距在 240ms 里从 old 倍率
	// 走到新倍率，镜头随后再居中，不整面墙硬跳一下。
	zoomFrom float64
	zoomAt   time.Time
	// zoomPoint 表示这次换档要钉住鼠标下的点（Ctrl+滚轮）：记下屏幕坐标和
	// 换档前的镜头，每帧按格距比例换算，光标下的封面不跑。
	zoomPoint bool
	zoomAX    float32
	zoomAY    float32
	zoomACam  wallPoint
	// expPlaying 是上次看到的「展开卡是不是正在播放」：从预览点播放、
	// 或自动播到这张卡时，内容重新进场一次。
	expPlaying bool

	// feedAt 是墙在末尾向电台要歌的时刻，feedWant 是那一刻墙上的歌数：
	// 回包后变多说明还有新歌，没变说明回包是空的或全是重复录音，别连着发请求。
	feedAt   time.Time
	feedWant int

	// vis 是这一帧墙实际铺开的播放顺序（wallVisibleOrder），按队列项身份
	// 缓存：sameRecording 要逐项比较，长队列逐帧重算太重。
	vis    []int
	visKey uint64
	visSet bool
	// tiles 是这一帧墙上的卡：队列墙是可见播放顺序，浏览墙是外部列表。
	tiles []wallTile
}

// wallBrowse 是墙的一次浏览：搜索结果、推荐等列表。点了歌就改用这份列表
// 播放，墙随之回到队列。
type wallBrowse struct {
	title  string
	tracks []music.Track
}

// wallTile 是墙上的一个位置：歌曲、稳定身份和显示的序号。
type wallTile struct {
	tr      *music.Track
	id      uint64
	pos     int
	playing bool
}

// wallFollowIdle 是归位前的静置时间。短到选完歌很快就回当前播放，长到
// 不会在鼠标还没停时把大卡抢走。
const wallFollowIdle = 1500 * time.Millisecond

// wallDrag 是一次按下：起点、当时的镜头、最后移动的位置和时间。
type wallDrag struct {
	at       ui.Point
	down     wallRef
	cam      wallPoint
	time     time.Time
	last     ui.Point
	lastAt   time.Time
	maxDist  float32
	dragging bool
}

// wallHover 是一张普通卡的悬停提亮：从 from 到 to，120ms 缓出。
type wallHover struct {
	from, to float32
	start    time.Time
}

// wallRef 指向墙上的一个海报位。
type wallRef struct {
	bx, by, slot int
	ok           bool
}

// 按视口限制展开卡的六格边长，给小窗的顶部工具和底部操作留出位置。
func wallPitch(w, h float32, scale float64) (p, gap float32) {
	p = min(max(80, min(w/15, (h-300)/6.25)), 124, max(60, (h-116)/6))
	if scale <= 0 {
		scale = 1
	}
	return p * float32(scale), 8
}

// wallCenterTarget 是把 r 放到墙面区域 w×h 中央时的镜头位置。
func wallCenterTarget(r wallRect, w, h float32) wallPoint {
	return wallPoint{float64(r.centerX() - w/2), float64(r.centerY() - h/2)}
}

// wallBlockCells 是一块的 12 个位：展开的那块用重排，其余用模板。
func wallBlockCells(bx, by int, ws *wallState) [wallSlots]wallCell {
	if ws.expanded && ws.expBX == bx && ws.expBY == by {
		return wallReflowCells(wallTemplateOf(bx, by), wallMirrorOf(bx, by), ws.expSlot)
	}
	return wallSlotCells(bx, by)
}

// cellsAt 是这一帧画在哪：重排的块取弹簧的中间值，其余用目标布局。
func (ws *wallState) cellsAt(bx, by int) [wallSlots]wallCellF {
	if an := ws.anims[wallBlock{bx, by}]; an != nil {
		cells, _ := an.cells(ws.now)
		return cells
	}
	return ws.targetCells(bx, by)
}

// startBlockAnim 让一块从 from 弹到当前布局；目标没变就撤掉旧动画。
// 同一块还在动时沿用当帧速度，改目标不跳也不顿。
func (ws *wallState) startBlockAnim(bx, by int, from [wallSlots]wallCellF) {
	to := ws.targetCells(bx, by)
	key := wallBlock{bx, by}
	same := true
	for i := range from {
		if from[i] != to[i] {
			same = false
			break
		}
	}
	if same {
		delete(ws.anims, key)
		return
	}
	var vel [wallSlots][4]float64
	if old := ws.anims[key]; old != nil {
		_, vel = old.cells(ws.now)
	}
	if ws.anims == nil {
		ws.anims = map[wallBlock]*wallBlockAnim{}
	}
	ws.anims[key] = &wallBlockAnim{from: from, to: to, vel: vel, start: ws.now}
}

// wallRefWorld 在世界坐标里找点下的海报位，渲染和命中共用。wallWorldF 给的
// 是整张墙上的绝对坐标，所以这里要和 wx/wy 比，不能和块内坐标比。
// 动画中的卡片会略微越过块边界，所以连同相邻块一起找；命中取绘制顺序最上面
// 的那张：普通卡按块 (by, bx) 与 slot 先后，大卡在所有卡之后画。
func wallRefWorld(wx, wy float64, p, gap float32, ws *wallState) wallRef {
	bw, bh := float64(wallBlockW)*float64(p), float64(wallBlockH)*float64(p)
	pbx, pby := int(math.Floor(wx/bw)), int(math.Floor(wy/bh))
	var best wallRef
	var bestOrder [4]int
	top := func(order [4]int) bool {
		if !best.ok {
			return true
		}
		for i := range order {
			if order[i] != bestOrder[i] {
				return order[i] > bestOrder[i]
			}
		}
		return false
	}
	x0, x1, y0, y1 := pbx-1, pbx+1, pby-1, pby+1
	if ws.fit != nil {
		x0, x1, y0, y1 = ws.fitBounds()
	}
	for by := y0; by <= y1; by++ {
		for bx := x0; bx <= x1; bx++ {
			cells := ws.cellsAt(bx, by)
			bigSlot := -1
			if ws.expanded && bx == ws.expBX && by == ws.expBY {
				bigSlot = ws.expSlot
			}
			for s, c := range cells {
				// 空位只是占着格子，点了不展开也不切歌。
				if _, used := ws.slotOf(wallRef{bx, by, s, true}); !used {
					continue
				}
				r := wallWorldF(bx, by, c, p, gap)
				if wx < float64(r.X) || wx > float64(r.X+r.W) || wy < float64(r.Y) || wy > float64(r.Y+r.H) {
					continue
				}
				order := [4]int{0, by, bx, s}
				if s == bigSlot {
					order = [4]int{1, by, bx, s}
				}
				if top(order) {
					best, bestOrder = wallRef{bx, by, s, true}, order
				}
			}
		}
	}
	return best
}

// cellAt 是可见序列第 k 首这一帧真正坐的格子：渲染、点击和镜头都从这里取，
// 谁也不另算一套，滑过的位置和点中的卡片永远是同一张。
func (ws *wallState) cellAt(k int) wallRef {
	if k < 0 || k >= len(ws.cells) {
		return wallRef{}
	}
	return ws.cells[k]
}

// slotOf 是格子坐的墙位序号；没有条目就是还没坐歌的空槽。
func (ws *wallState) slotOf(ref wallRef) (int, bool) {
	if !ref.ok {
		return 0, false
	}
	k, ok := ws.taken[[3]int{ref.bx, ref.by, ref.slot}]
	return k, ok
}

// place 把第 k 首放进一个空槽，两边的表一起写。
func (ws *wallState) place(ref wallRef) {
	if ws.taken == nil {
		ws.taken = map[[3]int]int{}
	}
	ws.cells = append(ws.cells, ref)
	ws.taken[[3]int{ref.bx, ref.by, ref.slot}] = len(ws.cells) - 1
}

// syncCells 把落位跟到 n 首。已经上墙的格子一律不动，队列变长只在末尾追加；
// 新歌先填视野里的空槽，视野里坐满了再填视野附近最近的空槽，正在看的地方
// 补了歌就看得见，不会落到视野外的墙尽头。
func (ws *wallState) syncCells(n int, camX, camY float64, viewW, viewH, p, gap float32) {
	for len(ws.cells) > n {
		ref := ws.cells[len(ws.cells)-1]
		delete(ws.taken, [3]int{ref.bx, ref.by, ref.slot})
		ws.cells = ws.cells[:len(ws.cells)-1]
	}
	if len(ws.cells) >= n {
		return
	}
	for _, ref := range ws.viewGaps(camX, camY, viewW, viewH, p, gap) {
		ws.place(ref)
		if len(ws.cells) == n {
			return
		}
	}
	ws.fillOuterRings(n, camX+float64(viewW)/2, camY+float64(viewH)/2, p, gap)
}

// viewGaps 是视野（四周留一格余量）里还没坐歌的格子：先给和视口有面积重叠
// 的那些，再给只有余量盖住的；同组里按到视野中心的远近排，等距按块和位的
// 先后，同样的画面每次落位都一样。余量只是给新歌留个落脚处，不能抢在
// 看得见的空格前面——离视野中心近不等于画在框里。
func (ws *wallState) viewGaps(camX, camY float64, viewW, viewH, p, gap float32) []wallRef {
	pad := float64(p)
	x0, y0 := camX-pad, camY-pad
	x1, y1 := camX+float64(viewW)+pad, camY+float64(viewH)+pad
	cx, cy := camX+float64(viewW)/2, camY+float64(viewH)/2
	// 不扣余量的视口：只有和它重叠出面积的格子才真的画在框里。
	vx1, vy1 := camX+float64(viewW), camY+float64(viewH)
	bw, bh := float64(wallBlockW)*float64(p), float64(wallBlockH)*float64(p)
	var refs []wallRef
	var dist []float64
	var seen []bool
	for by := int(math.Floor(y0 / bh)); by <= int(math.Floor(y1/bh)); by++ {
		for bx := int(math.Floor(x0 / bw)); bx <= int(math.Floor(x1/bw)); bx++ {
			for s, c := range wallSlotCells(bx, by) {
				ref := wallRef{bx, by, s, true}
				if _, used := ws.slotOf(ref); used {
					continue
				}
				r := wallWorld(bx, by, c, p, gap)
				if float64(r.right()) < x0 || float64(r.X) > x1 ||
					float64(r.bottom()) < y0 || float64(r.Y) > y1 {
					continue
				}
				dx, dy := float64(r.centerX())-cx, float64(r.centerY())-cy
				refs = append(refs, ref)
				dist = append(dist, dx*dx+dy*dy)
				seen = append(seen, float64(r.right()) > camX && float64(r.X) < vx1 &&
					float64(r.bottom()) > camY && float64(r.Y) < vy1)
			}
		}
	}
	// 视野里就几十个格子，插入排序够用，也不额外分配。
	for i := 1; i < len(refs); i++ {
		for j := i; j > 0 && beforeGap(seen, dist, j, j-1); j-- {
			refs[j], refs[j-1] = refs[j-1], refs[j]
			dist[j], dist[j-1] = dist[j-1], dist[j]
			seen[j], seen[j-1] = seen[j-1], seen[j]
		}
	}
	return refs
}

// beforeGap 比的是第 i 个空槽该不该排到第 j 个前面：看得见的先于余量里的，
// 同类再比离视野中心的远近。
func beforeGap(seen []bool, dist []float64, i, j int) bool {
	if seen[i] != seen[j] {
		return seen[i]
	}
	return dist[i] < dist[j]
}

// 每次打开都按当前歌曲铺墙。逐圈排好空位，避免为每首歌重新扫描已填满的内圈。
func (ws *wallState) fillOuterRings(n int, cx, cy float64, p, gap float32) {
	bw, bh := float64(wallBlockW)*float64(p), float64(wallBlockH)*float64(p)
	bx0, by0 := int(math.Floor(cx/bw)), int(math.Floor(cy/bh))
	type slot struct {
		ref  wallRef
		dist float64
	}
	var ring []slot
	for r := 0; len(ws.cells) < n; r++ {
		ring = ring[:0]
		for by := by0 - r; by <= by0+r; by++ {
			for bx := bx0 - r; bx <= bx0+r; bx++ {
				if max(abs(bx-bx0), abs(by-by0)) != r {
					continue // 只看这一圈，里面的圈已经找过了
				}
				for s, c := range wallSlotCells(bx, by) {
					ref := wallRef{bx, by, s, true}
					if _, used := ws.slotOf(ref); used {
						continue
					}
					world := wallWorld(bx, by, c, p, gap)
					dx, dy := float64(world.centerX())-cx, float64(world.centerY())-cy
					ring = append(ring, slot{ref, dx*dx + dy*dy})
				}
			}
		}
		// 等距时沿用模板的遍历顺序，分批追加和一次铺完的结果相同。
		slices.SortStableFunc(ring, func(a, b slot) int { return cmp.Compare(a.dist, b.dist) })
		for _, s := range ring[:min(len(ring), n-len(ws.cells))] {
			ws.place(s.ref)
		}
	}
}

// wallExtent 是墙在块坐标里的半宽：看到已坐的格子最外那一圈，再留一圈空槽，
// 镜头能滚到空槽边上，看得见墙还长着。
func (ws *wallState) wallExtent() int {
	if len(ws.cells) == 0 {
		return 1
	}
	ring := 0
	for _, ref := range ws.cells {
		ring = max(ring, abs(ref.bx), abs(ref.by))
	}
	return ring + 1
}

// wallGapNear 报告视野（四周留一格余量）里还有没有没坐歌的空槽：还有就别
// 停，接着向电台要；看到的都是封面就不伸手，免得队列在没人看的地方长。
func (ws *wallState) wallGapNear(camX, camY float64, viewW, viewH, p, gap float32) bool {
	pad := float64(p)
	x0, y0 := camX-pad, camY-pad
	x1, y1 := camX+float64(viewW)+pad, camY+float64(viewH)+pad
	bw, bh := float64(wallBlockW)*float64(p), float64(wallBlockH)*float64(p)
	for by := int(math.Floor(y0 / bh)); by <= int(math.Floor(y1/bh)); by++ {
		for bx := int(math.Floor(x0 / bw)); bx <= int(math.Floor(x1/bw)); bx++ {
			for s, c := range wallSlotCells(bx, by) {
				if _, used := ws.slotOf(wallRef{bx, by, s, true}); used {
					continue
				}
				r := wallWorld(bx, by, c, p, gap)
				if float64(r.right()) < x0 || float64(r.X) > x1 ||
					float64(r.bottom()) < y0 || float64(r.Y) > y1 {
					continue
				}
				return true
			}
		}
	}
	return false
}

// wallVisible 返回这一帧墙要铺的播放顺序。队列项和播放位置都没变就沿用
// 上次算好的结果；队列项身份按 QueueEntryID 取，重排和增删都会让它变。
func (a *app) wallVisible(queue []music.Track, order []int, at int) []int {
	ws := &a.wallState
	key := uint64(14695981039346656037) // FNV-1a 的起点
	mix := func(v uint64) { key = (key ^ v) * 1099511628211 }
	mix(uint64(len(order)))
	mix(uint64(at + 2))
	for _, qidx := range order {
		mix(a.pl.QueueEntryID(qidx))
	}
	if ws.visSet && ws.visKey == key {
		return ws.vis
	}
	ws.vis, ws.visKey, ws.visSet = wallVisibleOrder(queue, order, at), key, true
	return ws.vis
}

// wallEnd 管墙的尽头：镜头能滚到墙外那一圈空位上，空位进入视野就向电台
// 再要一批，新歌正好落进这些空格子。漫游和聚合漫游都是电台，走各自的续取。
func (a *app) wallEnd(now time.Time, ws *wallState, n int, p, gap, w, h float32) {
	// 墙的块坐标边界是 [−ext, ext]，镜头停在边界内；墙比窗口小时两边各补
	// 一半，镜头停在中间，不贴着左上角。
	ext := float64(ws.wallExtent())
	minX, maxX := -ext*float64(wallBlockW)*float64(p), (ext+1)*float64(wallBlockW)*float64(p)
	minY, maxY := -ext*float64(wallBlockH)*float64(p), (ext+1)*float64(wallBlockH)*float64(p)
	center := func(lo, hi *float64, size float64) {
		if *hi-*lo < size {
			pad := (size - (*hi - *lo)) / 2
			*lo, *hi = *lo-pad, *hi+pad
		}
	}
	center(&minX, &maxX, float64(w))
	center(&minY, &maxY, float64(h))
	ws.cam.clampTo(minX, maxX-float64(w), minY, maxY-float64(h))

	// 视野里或紧挨着视野有空位就算走到墙的尽头：续取的歌正好落进这些空格子，
	// 墙从这一圈接着往外长。只要求中心那一格空着的话，看着半满的块（视野里
	// 明明有空位）就不续取，墙看着像长到一半停了。看到的都是封面时不续取，
	// 免得队列在没人看的地方一直长。
	reach := ws.wallGapNear(ws.cam.x, ws.cam.y, w, h, p, gap)
	if !reach || a.pl.Radio() == "" {
		// 离开末尾（或没有电台可续）：下次到边马上可以再要。
		ws.feedAt, ws.feedWant = time.Time{}, 0
		return
	}
	switch {
	case ws.feedAt.IsZero():
	case now.Sub(ws.feedAt) < 1500*time.Millisecond:
		ws.schedule(1500*time.Millisecond - now.Sub(ws.feedAt))
		return
	case n > ws.feedWant:
		// 上一批带回了能上墙的新歌，墙还在末尾，可以接着要。
	default:
		// 回包还没到，或者电台只有重复录音：等一会儿再试，不做空转。
		if now.Sub(ws.feedAt) < time.Minute {
			ws.schedule(time.Minute - now.Sub(ws.feedAt))
			return
		}
	}
	// 同步返回的电台会立即修改队列，等本次布局计算完再发起续取。
	ui.Effect(func() {
		if a.pl.FeedMore() {
			ws.feedAt, ws.feedWant = now, n
		}
	})
	ws.schedule(1500 * time.Millisecond)
}

// wallExpand 在 ref 原位展开大卡，并把镜头移到它上面。animate 时旧块
// 复原、新块让位各走一条弹簧，从当帧显示的矩形接着走，位置不跳。
func (a *app) wallExpand(ref wallRef, viewW, viewH float32, p, gap float32, id uint64, animate bool) {
	ws := &a.wallState
	oldBX, oldBY, oldSlot, was := ws.expBX, ws.expBY, ws.expSlot, ws.expanded
	// 同一项被队列重排挪了位：大卡是同一张，从旧卡框滑过去，不缩成
	// 普通卡再长回来。
	sameEntry := was && ws.expID == id
	var fromOld [wallSlots]wallCellF
	if was {
		fromOld = ws.cellsAt(oldBX, oldBY)
	}
	fromNew := ws.cellsAt(ref.bx, ref.by)
	if ws.fit != nil {
		// 只交换预览卡和原大卡，其他封面不跟着跳动。
		old, _ := ws.slotOf(wallRef{oldBX, oldBY, oldSlot, was})
		next, _ := ws.slotOf(ref)
		ws.fit[old], ws.fit[next] = ws.fit[next], ws.fit[old]
	}
	ws.expanded, ws.expBX, ws.expBY, ws.expSlot = true, ref.bx, ref.by, ref.slot
	// 换了一张卡才重走内容进场和歌词；同一项被队列重排挪位时内容不重来。
	if !sameEntry {
		ws.cardAt = time.Time{}
		if animate {
			ws.cardAt = ws.now
		}
		// 卡框换了，歌词重新等一次落定；旧卡的遮罩从零开始加回来。
		ws.lyricAt, ws.lyricSeen = time.Time{}, false
	}
	ws.expID = id
	if animate && was && (oldBX != ref.bx || oldBY != ref.by || oldSlot != ref.slot) {
		if ws.exits == nil {
			ws.exits = map[wallRef]time.Time{}
		}
		ws.exits[wallRef{oldBX, oldBY, oldSlot, true}] = ws.now
	}
	target := ws.expansionTarget(ref, viewW, viewH, p, gap)
	if animate {
		if was && (oldBX != ref.bx || oldBY != ref.by) {
			ws.startBlockAnim(oldBX, oldBY, fromOld)
		}
		if sameEntry {
			fromNew[ref.slot] = wallCellShift(fromOld[oldSlot], oldBX-ref.bx, oldBY-ref.by)
		}
		ws.startBlockAnim(ref.bx, ref.by, fromNew)
		if sameEntry && ws.fit == nil && (oldBX != ref.bx || oldBY != ref.by || oldSlot != ref.slot) {
			// 同一张卡被重排挪了格：镜头跟着这张卡的弹簧走，卡在屏幕上原地不动，
			// 只有周围的墙滑过去。卡和镜头各走各的弹簧，卡会从指针下跳走。
			ws.cam.startRide(&wallRide{
				cam0: wallPoint{ws.cam.x / float64(ws.pitch), ws.cam.y / float64(ws.pitch)},
				from: wallPoint{float64(oldBX*wallBlockW) + fromOld[oldSlot].X, float64(oldBY*wallBlockH) + fromOld[oldSlot].Y},
				bx:   ref.bx, by: ref.by, slot: ref.slot,
			})
		} else {
			ws.cam.animateTo(target)
		}
	} else {
		ws.anims = nil
		ws.cam.snapTo(target)
	}
}

// bigOnScreen 报告展开的大卡是否还和视口相交。
func (ws *wallState) bigOnScreen(w, h float32) bool {
	if !ws.expanded {
		return false
	}
	cells := ws.cellsAt(ws.expBX, ws.expBY)
	r := wallWorldF(ws.expBX, ws.expBY, cells[ws.expSlot], ws.pitch, ws.gap)
	x, y := float32(float64(r.X)-ws.cam.x), float32(float64(r.Y)-ws.cam.y)
	return x < w && x+r.W > 0 && y < h && y+r.H > 0
}

// 顶栏给队列位置留出弹性空间；长列表名截短，不能把墙工具挤到窗口按钮下。
func (a *app) wallPosition(offscreen bool) {
	var label string
	switch {
	case a.wallBrowse != nil:
		label = a.wallBrowse.title + " · " + i18n.Songs(len(a.wallBrowse.tracks))
	case offscreen && a.pl.Current() != nil:
		label = Tf("Now playing: %s", a.pl.Current().Name)
		b := pressGlass(ui.ButtonBase(), 15).Key("wall-now").Label(label).Style(style.MinWidth(0), style.Height(30), style.PaddingX(10), style.Radius(15), style.Align(style.Center), style.Background(white.Alpha(0.10)), style.Hover(style.Background(white.Alpha(0.16))))
		b.Children(func() {
			ui.Text(label).Style(style.FontSize(13), style.FontWeight(550), style.TextColor(white), style.SingleLine(true)).TooltipTruncated()
		})
		b.OnClick(a.wallLocate)
		return
	default:
		order, at := a.pl.PlayOrder()
		if at < 0 || at >= len(order) {
			return
		}
		label = Tf("%d of %d · %d to come", at+1, len(order), len(order)-at-1)
	}
	ui.Text(label).Key("wall-count").Style(style.FontSize(13), style.FontWeight(500), style.TextColor(white.Alpha(0.8)), style.SingleLine(true), style.MinWidth(0)).TooltipTruncated()
}

func (a *app) wallLocate() {
	a.wallState.followNow = true
	bump(a.wallState.tick)
}

func (a *app) openQueueWall() {
	a.npWallFromPlaying = a.nowPlaying.Peek()
	a.npWallReturn = a.npPane.Peek()
	a.npWallReturnDrawer = a.npDrawer.Peek()
	a.queueOpen.Set(false)
	a.setQueueWallMode(a.settings.WallMode)
	a.nowPlaying.Set(true)
}

// 入口共用墙模式偏好，待播按钮仍然只开右栏。
func (a *app) setQueueWallMode(immersive bool) {
	if a.settings.WallMode != immersive {
		a.settings.WallMode = immersive
		if err := a.settings.save(); err != nil {
			a.say(T("Could not save display preferences"))
		}
	}
	a.closeNowPlayingDrawer()
	if immersive {
		a.wallReset()
		a.npPane.Set(paneWall)
	} else {
		a.wallState.gridScroll = nil
		a.npPane.Set(paneWallGrid)
	}
}

func (a *app) backFromQueueWall() {
	a.closeNowPlayingDrawer()
	a.npPane.Set(a.npWallReturn)
	if a.npWallFromPlaying {
		// 顶栏直达时不凭空打开待播，原来有右栏时才恢复它。
		if a.drawerAvailable(a.pl.Current(), a.npWallReturnDrawer) {
			a.setNowPlayingDrawer(a.npWallReturnDrawer)
		}
	} else {
		a.nowPlaying.Set(false)
		a.queueDrawer.current = 0
		a.queueOpen.Set(true)
	}
}

func (a *app) queueWall(w, h float32) {
	p := a.pal
	bar := ui.Current().TitleBar().Get()
	if a.settings.CoverBackdrop && a.npArt != nil && a.npArt.tint.A != 0 {
		p.bg = p.bg.Mix(a.npArt.tint, 0.09)
	}
	ui.Column().Key("queue-wall").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(playerBarHeight), style.Background(p.bg), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Smooth}), style.TextColor(p.text)).Children(func() {
		ui.Row().Key("queue-wall-tools").Style(style.Height(max(62, topBar())), style.Padding(0, max(24, bar.Right+12), 0, max(24, bar.Left+12)), style.Align(style.Center), style.Gap(8)).DragWindow().Children(func() {
			iconButton(iconBack, 18, p.muted, T("Back")).Key("back").OnClick(a.backFromQueueWall)
			ui.Text(T("Cover Wall")).Style(style.FontSize(18), style.FontWeight(700))
			ui.Spacer()
			pillButton(iconWall, T("Immersive Wall"), style.Transparent, p.muted).Key("immersive-wall").Label(T("Immersive Wall")).OnClick(func() {
				a.setQueueWallMode(true)
			})
			ui.DynamicOn(a.npDrawer.Get, func(drawer int) {
				ink := p.muted
				if drawer == paneQueue {
					ink = p.accent
				}
				pillButton(iconQueue, T("Up Next"), style.Transparent, ink).Key("wall-queue").Label(T("Up Next")).OnClick(func() { a.toggleNowPlayingDrawer(paneQueue) })
			})
		})
		ui.Box().Style(style.Height(1), style.Background(p.hairline))
		ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Align(style.Center)).Children(func() {
				ui.DynamicOn(a.ps.queueRev.Get, func(int) {
					order, at := a.pl.PlayOrder()
					// 右栏可以拖动改宽：网格按右栏此刻的宽度重排，封面不会钻到右栏下面。
					ui.DynamicOn(func() float32 {
						if a.npDrawer.Get() == 0 {
							return w
						}
						return w - a.railWidth(w)
					}, func(width float32) {
						a.queueWallGrid(order, at, width, h-playerBarHeight-max(62, topBar()))
					})
				})
			})
			ui.DynamicOn(a.npDrawer.Get, func(drawer int) {
				if drawer != 0 && a.pl.Current() != nil {
					a.nowPlayingDrawer(a.pl.Current(), w)
				}
			})
		})
	})
}

// MyGo 的 GridView 在每格四周各留 6 DIP。
const wallGridInset = 6

// 连续缩放时固定手动浏览的那一首，只有滚动位置真的变了才重新取参照。
func (ws *wallState) gridTarget(at, n int) int {
	if ws.gridScroll == nil {
		ws.gridScroll = ui.NewScrollState()
		ws.gridAnchor = -1
		return at
	}
	end, y := ui.Untrack(ws.gridScroll.MaxY), ui.Untrack(ws.gridScroll.Y)
	// 首次布局和主动定位的动画都可能暂时还没到请求的位置。
	if end > 0 && !ui.Untrack(ws.gridScroll.Scrolling) && math.Abs(float64(y-min(end, ws.gridY))) > 1 {
		switch {
		case y <= 1:
			ws.gridAnchor = 0
		case y >= end-1:
			ws.gridAnchor = n - 1
		default:
			// 取第一排完整封面中间的歌曲，过滤只露出下半截的行。
			row := int(math.Ceil(float64((y - wallGridInset) / ws.gridStride)))
			ws.gridAnchor = row*ws.gridCols + ws.gridCols/2
		}
	}
	if ws.gridAnchor < 0 {
		return at
	}
	return min(n-1, ws.gridAnchor)
}

func (a *app) queueWallGrid(order []int, at int, w, h float32) {
	p := a.pal
	const gap, inset, caption = 8, 2 * wallGridInset, 46
	w -= 2 * (gap + wallGridInset) // 窗口两侧和相邻封面之间各留 20。
	available := h - 53            // 来源行、间距和顶栏分隔线
	n := max(1, len(order))
	// 只比较屏内能放下的行数。封面面积相近时优先铺宽，避免多加一排却空出两侧。
	var cols int
	var cell, score float32
	for rows := 1; rows <= n; rows++ {
		height := (available+gap)/float32(rows) - gap - caption
		if height < 120+inset {
			break
		}
		c := (n + rows - 1) / rows
		side := min(600+inset, height, (w+gap)/float32(c)-gap)
		if value := side * side / float32(rows); side >= 120+inset && value > score {
			cols, cell, score = c, side, value
		}
	}
	if cols == 0 {
		// 长队列保留可读尺寸，矮窗和打开待播后的窄栏尽量看全两排。
		limit := max(126, (available-gap)/2-caption)
		ideal := min(204, max(148, w*0.12), limit)
		cols = max(1, int(math.Round(float64((w+gap)/(ideal+gap)))))
		cell = min((w+gap)/float32(cols)-gap, limit)
	}
	rows := (n + cols - 1) / cols
	// 大封面下同步放大两行文字，额外行高从空余高度或封面中预留。
	scale := min(1, max(0, (cell-220)/180))
	textHeight := caption + scale*10
	if score > 0 {
		cell = min(cell, (available+gap)/float32(rows)-gap-textHeight)
	}
	width := float32(cols)*(cell+gap) - gap
	stride := cell + textHeight + gap
	lift := max(0, (available+gap-float32(rows)*stride)/2)
	ui.Column().Style(style.Width(width), style.Grow(1), style.MinHeight(0), style.Padding(10+lift, 0, 0, 0), style.Gap(10)).Children(func() {
		ws := &a.wallState
		// 偶数排时优先露出下一排，居中到半排会把下一首的歌名推到底栏后。
		rowOffset := func(index int) float32 {
			visible := max(1, int((available+gap)/stride))
			return float32(max(0, index/cols-(visible-1)/2)) * stride
		}
		ui.Row().Style(style.Align(style.Center), style.Padding(0, 6), style.Gap(10)).Children(func() {
			if a.playSource != nil && a.playSource.title != "" {
				ui.Text(Tf("Playing from %s", a.playSource.title)).Style(style.FontSize(16), style.FontWeight(600), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).TooltipTruncated()
			}
			ui.Text(i18n.Songs(len(order))).Style(style.FontSize(13), style.TextColor(p.muted), style.NoShrink(true))
			ui.Spacer()
			label := T("Locate Current Track")
			iconButton(iconTarget, 16, p.muted, label).Tooltip(label).OnClick(func() {
				ws.gridAnchor = -1
				ws.gridY = rowOffset(at)
				ws.gridScroll.ScrollTo(0, ws.gridY, ui.Smooth)
			})
		})
		grid := ui.GridView(order, a.pl.QueueEntryID, func(index int, _ ui.ListRow) {
			a.queueWallTile(index, at >= 0 && index == order[at], cell-inset, scale)
		}).CellSize(cell-1, stride-gap).Style(style.Grow(1), style.MinHeight(0), style.Padding(0), style.Gap(gap))
		ws.gridY = rowOffset(ws.gridTarget(at, n))
		ws.gridCols, ws.gridStride = cols, stride
		ws.gridScroll.ScrollTo(0, ws.gridY)
		grid.TrackScroll(ws.gridScroll)
	})
}

func (a *app) queueWallTile(index int, current bool, size, scale float32) {
	track := a.pl.Queue()[index]
	entry := a.pl.QueueEntryID(index)
	p := a.pal
	button := ui.ButtonBase().Key(entry).Style(style.Direction(style.Vertical), style.Width(style.Fill), style.Align(style.Stretch), style.Gap(5)).Label(track.Name).Disabled(track.Unavailable).ContextMenu(a.wallSongItems(&track, entry))
	button.Children(func() {
		art := ui.Box().Style(style.Height(size), style.Radius(10))
		if !ui.Current().Preferences().ReduceMotion {
			art.Style(style.Hover(style.Y(-2)), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
		}
		art.Children(func() {
			a.coverFill(track.Album.ImageURL, wallCoverPixels(size), 10)
			if current {
				mark := 17 + 6*scale
				ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(10), style.BorderWidth(2+scale), style.BorderColor(p.accent)).PassThrough(true)
				ui.Box().Style(style.Position(style.Absolute), style.Right(9), style.Bottom(9), style.Padding(6+2*scale), style.Radius(20), style.Background(p.accent)).PassThrough(true).Children(func() {
					ui.Icon(iconCharts).Style(style.Width(mark), style.Height(mark), style.TextColor(p.onAccent))
				})
			}
		})
		ink := p.text
		if current {
			ink = p.accent
		}
		playbackTitleRow(track.Name, 14+scale*4, 1, ink, p)
		ui.Text(a.queueTrackDetail(&track, false)).Style(style.FontSize(12+scale*2), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
	})
	button.OnClick(func() {
		if current {
			a.pl.TogglePlay()
		} else {
			a.pl.JumpQueued(entry)
		}
	})
}

// wallPane 用墙填满正在播放页签以下的区域。
func (a *app) wallPane(tr *music.Track, w, h float32, pointerIn *ui.Signal[bool]) {
	offscreen := ui.NewSignal(false)
	a.wall(0, w, h, offscreen)
	bar := ui.Current().TitleBar()
	head := ui.Row().Key("wall-head").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0),
		style.Height(topBar()), style.PaddingLeft(func() float32 { return max(20, bar.Get().Left+12) }),
		style.PaddingRight(func() float32 { return max(20, bar.Get().Right+12) }),
		style.Align(style.Center), style.Gap(5), style.Background(style.RGBA(8, 10, 14, 0.94))).DragWindow()
	a.npRise(reveal(head, pointerIn), 0).Children(func() {
		tool := func(key string, icon *ui.SVG, label string) ui.Element {
			return iconButton(icon, 18, white.Alpha(0.9), label).Key(key).Tooltip(label)
		}
		if a.wallBrowse == nil && a.npWallFromPlaying {
			tool("back", iconBack, T("Back")).OnClick(a.backFromQueueWall)
		} else {
			tool("close", iconDown, T("Close")).OnClick(func() { a.nowPlaying.Set(false) })
		}
		ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Align(style.Center), style.PaddingX(6)).Children(func() {
			ui.Dynamic(func() {
				a.ps.queueRev.Get()
				a.wallPosition(offscreen.Get())
			})
		})
		// 浏览墙只展示这份列表，没有正在播放的队列可定位或重排。
		if a.wallBrowse == nil {
			tool("wall-grid", iconWall, T("Cover Grid")).OnClick(func() { a.setQueueWallMode(false) })
			tool("wall-locate", iconTarget, T("Back to Now Playing")).OnClick(a.wallLocate)
			on := ui.NewSignal(a.pl.ReshuffleOnSwitch())
			ui.DynamicOn(on.Get, func(enabled bool) {
				b := tool("wall-reshuffle", iconShuffle, T("Reshuffle on Song Change"))
				if enabled {
					b.Style(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText), style.Hover(style.Background(style.Palette.AccentHover)))
				}
				b.OnClick(func() {
					a.pl.SetReshuffleOnSwitch(!enabled)
					on.Set(!enabled)
					a.settings.WallReshuffle = !enabled
					if err := a.settings.save(); err != nil {
						a.say(T("Could not save display preferences"))
					}
				})
			})
		}
		tool("wall-settings", iconSettings, T("Wall Settings")).OnClick(a.wallToggleSettings)
		if tr != nil {
			ui.Box().Style(style.Width(1), style.Height(16), style.Margin(0, 8), style.Background(white.Alpha(0.2)))
			a.playingViewTabs(white)
		}
	})
	panel := ensureSignal(&a.wallState.panel)
	// 退场时保留抽屉到动画结束，期间再次打开可从当前位置折返。
	slide := ui.AnimateTo(func() float32 {
		if panel.Get() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut})
	ui.Show(func() bool { return panel.Get() || slide.Get() > 0 }, func() { a.wallSettings(w, slide) })
}

// wallStep 把键盘焦点移到方向上最近的一张卡；镜头只在焦点卡要离开视口时跟过去。
func (a *app) wallStep(key ui.Key) {
	ws := &a.wallState
	if ws.viewW <= 0 || ws.viewH <= 0 || ws.pitch <= 0 || len(ws.tiles) == 0 {
		return
	}
	center := func(ref wallRef) (float32, float32, bool) {
		if !ref.ok {
			return 0, 0, false
		}
		cells := ws.cellsAt(ref.bx, ref.by)
		r := wallWorldF(ref.bx, ref.by, cells[ref.slot], ws.pitch, ws.gap)
		return r.X + r.W/2, r.Y + r.H/2, true
	}
	// 第一次按键以视口中心为基准，之后的按键从现有焦点出发。
	fx, fy := float32(ws.cam.x)+ws.viewW/2, float32(ws.cam.y)+ws.viewH/2
	if ws.focusSet {
		if cx, cy, ok := center(ws.focus); ok {
			fx, fy = cx, cy
		}
	}
	best, bestScore := wallRef{}, float64(1e18)
	for k := 0; k < len(ws.tiles) && k < len(ws.cells); k++ {
		ref := ws.cells[k]
		if !ref.ok || (ws.focusSet && ref == ws.focus) {
			continue
		}
		// 展开的大卡已经有自己的强调色边框，方向键不停在它上面。
		if ws.expanded && ref.bx == ws.expBX && ref.by == ws.expBY && ref.slot == ws.expSlot {
			continue
		}
		cx, cy, ok := center(ref)
		if !ok {
			continue
		}
		dx, dy := cx-fx, cy-fy
		var main, cross float64
		switch key {
		case ui.KeyRight:
			main, cross = float64(dx), float64(abs32(dy))
		case ui.KeyLeft:
			main, cross = float64(-dx), float64(abs32(dy))
		case ui.KeyDown:
			main, cross = float64(dy), float64(abs32(dx))
		case ui.KeyUp:
			main, cross = float64(-dy), float64(abs32(dx))
		default:
			return
		}
		// 只看这条轴前方的卡；交叉轴偏移折半计入，尽量走在同一行。
		if main <= 1 {
			continue
		}
		if score := main + cross*0.5; score < bestScore {
			best, bestScore = ref, score
		}
	}
	if !best.ok {
		return
	}
	id := a.wallRefID(best)
	if id == 0 {
		return
	}
	ws.focus, ws.focusID, ws.focusSet = best, id, true
	bump(ws.tick)
	// 待归位会跟键盘抢镜头。
	ws.followAt = time.Time{}
	if cx, cy, ok := center(best); ok {
		const margin = float32(80)
		sx, sy := cx-float32(ws.cam.x), cy-float32(ws.cam.y)
		if sx < margin || sx > ws.viewW-margin || sy < margin || sy > ws.viewH-margin {
			cells := ws.cellsAt(best.bx, best.by)
			ws.cam.animateTo(wallCenterTarget(wallWorldF(best.bx, best.by, cells[best.slot], ws.pitch, ws.gap), ws.viewW, ws.viewH))
		}
	}
}

// wallOpenFocused 展开键盘选中的卡；在浏览墙上再按一次就开始播放。
func (a *app) wallOpenFocused() {
	ws := &a.wallState
	if !ws.focusSet || !ws.focus.ok {
		return
	}
	id := a.wallRefID(ws.focus)
	if id == 0 {
		return
	}
	if ws.expanded && ws.expID == id {
		if a.wallBrowse != nil {
			a.wallPlayID(id)
		}
		return
	}
	a.wallExpand(ws.focus, ws.viewW, ws.viewH, ws.pitch, ws.gap, id, ws.animate)
	bump(ws.tick)
}

// wallToggleSettings 开或关设置抽屉，都从这一刻开始滑。
func (a *app) wallToggleSettings() {
	ws := &a.wallState
	ws.settingsOpen = !ws.settingsOpen
	ensureSignal(&ws.panel).Set(ws.settingsOpen)
}

// wallCloseSettings 关掉设置抽屉；已经关着时不动。
func (a *app) wallCloseSettings() {
	ws := &a.wallState
	if !ws.settingsOpen {
		return
	}
	ws.settingsOpen = false
	ensureSignal(&ws.panel).Set(ws.settingsOpen)
}

// wallScrollDelta 是滚轮推动镜头的量：上滚看上、下滚看下，Shift+滚轮
// 改为上滚看左、下滚看右，和系统的滚动方向一致。触控板本来就带横向
// 分量时保持原样，跟手。
func wallScrollDelta(ev ui.ScrollEvent) (dx, dy float32) {
	if ev.DX != 0 {
		return ev.DX, ev.DY
	}
	if ev.Mods&ui.Shift != 0 {
		return -ev.DY, 0
	}
	return 0, -ev.DY
}

// wallOnCard 报告屏幕上的点是否落在展开的大卡里。卡内的按钮和进度条自己
// 收下指针，墙不为这几次移动重建，按下和松开才落在同一个节点上。
func (ws *wallState) wallOnCard(p ui.Point) bool {
	if !ws.expanded || ws.pitch <= 0 {
		return false
	}
	cells := ws.cellsAt(ws.expBX, ws.expBY)
	r := wallWorldF(ws.expBX, ws.expBY, cells[ws.expSlot], ws.pitch, ws.gap)
	sx, sy := float32(float64(r.X)-ws.cam.x), float32(float64(r.Y)-ws.cam.y)
	return p.X >= sx && p.X <= sx+r.W && p.Y >= sy && p.Y <= sy+r.H
}

// wall 是墙的渲染与输入：镜头推进、可见卡片、大卡和手势。
// 镜头动画、歌词换行和自动跟随共用最近的唤醒时间，静止时不请求帧。
func (ws *wallState) schedule(wait time.Duration) {
	if wait > 0 && (ws.next == 0 || wait < ws.next) {
		ws.next = wait
	}
}

func (a *app) wall(y, w, h float32, offscreen *ui.Signal[bool]) {
	c, ws := ui.Current(), &a.wallState
	tick := ui.NewSignal(0)
	ws.tick = tick
	ui.OnCleanup(func() {
		if ws.tick == tick {
			ws.tick = nil
			ws.drag = nil
			ws.over = false
		}
	})
	area := ui.Box().Key("wall").Style(style.Position(style.Absolute), style.Top(y), style.Left(0), style.Right(0), style.Bottom(0), style.Overflow(style.Clip))
	// 让手势归属于稳定的外框。重建可见海报时仍能收到同一次按下的移动与松开。
	activity := func() {
		if !ws.followAt.IsZero() {
			ws.followAt = c.Now().Add(wallFollowIdle)
		}
		bump(tick)
	}
	area.OnHover(func(in bool) {
		if !in && ws.over {
			ws.over = false
			bump(tick)
		}
	})
	var hoverCancel func()
	ui.OnCleanup(func() {
		if hoverCancel != nil {
			hoverCancel()
		}
	})
	area.OnPointerMove(func(x, y float32) {
		if ws.over && x == ws.pointer.X && y == ws.pointer.Y {
			return
		}
		// 在大卡里移动只为卡内的按钮，不重建整面墙：重建会换掉按下的节点，
		// 松开就落空，大墙里的播放和下一首因此要点好几下。归位仍按指针静置
		// 顺延，只是不为卡内的移动重画墙。
		inside := ws.wallOnCard(ui.Point{X: x, Y: y})
		if inside && ws.over && ws.wallOnCard(ws.pointer) {
			ws.pointer = ui.Point{X: x, Y: y}
			if !ws.followAt.IsZero() {
				ws.followAt = c.Now().Add(wallFollowIdle)
			}
			return
		}
		ws.over, ws.pointer = true, ui.Point{X: x, Y: y}
		// 同一次点击先移动再按下，悬停高亮留到下一帧，避免命中尚未布局的新按钮。
		if hoverCancel == nil {
			hoverCancel = c.After(16*time.Millisecond, func() {
				hoverCancel = nil
				if ws.wallOnCard(ws.pointer) {
					return
				}
				activity()
			})
		}
	})
	area.OnPointer(func(ev ui.PointerEvent) {
		if ws.pitch <= 0 {
			return
		}
		p, gap, now, animate := ws.pitch, ws.gap, c.Now(), ws.animate
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			// 指针接管墙，键盘焦点不再显示。
			ws.focusSet = false
			// 大卡里的按钮和进度条自己收下按下；墙的手势让开，免得抢走点击。
			if ws.wallOnCard(ui.Point{X: ev.X, Y: ev.Y}) {
				return
			}
			defer activity()
			ws.drag = &wallDrag{
				at: ui.Point{X: ev.X, Y: ev.Y}, cam: ws.cam.position(), time: now,
				last: ui.Point{X: ev.X, Y: ev.Y}, lastAt: now,
				down: wallRefWorld(float64(ev.X)+ws.cam.x, float64(ev.Y)+ws.cam.y, p, gap, ws),
			}
		case ui.PointerMove:
			d := ws.drag
			if d == nil {
				return
			}
			defer activity()
			dx, dy := ev.X-d.at.X, ev.Y-d.at.Y
			if dist := float32(math.Hypot(float64(dx), float64(dy))); dist > d.maxDist {
				d.maxDist = dist
			}
			if !d.dragging && d.maxDist > 6 {
				// 越过拖动阈值才接管镜头：自动居中还在走时，按下不该先把它停住；
				// 从这一刻 1:1 跟手，前面几像素算容错。
				d.dragging = true
				d.at = ui.Point{X: ev.X, Y: ev.Y}
				d.cam = ws.cam.beginDrag()
			}
			if d.dragging {
				ws.cam.dragTo(wallPoint{X: d.cam.X - float64(ev.X-d.at.X), Y: d.cam.Y - float64(ev.Y-d.at.Y)})
			}
			d.last, d.lastAt = ui.Point{X: ev.X, Y: ev.Y}, now
		case ui.PointerRelease, ui.PointerCancel:
			d := ws.drag
			ws.drag = nil
			if d == nil {
				return
			}
			defer activity()
			if ev.Kind == ui.PointerCancel {
				return
			}
			if d.dragging {
				// 松手前 80ms 的移动才带速度，停住再松手不甩。
				if now.Sub(d.lastAt) < 80*time.Millisecond {
					if span := now.Sub(d.lastAt).Seconds(); span > 1e-4 {
						ws.cam.flingFrom(
							float64(ev.X-d.last.X)/span,
							float64(ev.Y-d.last.Y)/span,
						)
					}
				}
				return
			}
			if now.Sub(d.time) > 500*time.Millisecond {
				return
			}
			// 用按下时的点与镜头找目标：镜头在按压期间继续走，也不会点错卡片。
			up := wallRefWorld(float64(d.at.X)+d.cam.X, float64(d.at.Y)+d.cam.Y, p, gap, ws)
			if up.ok && up == d.down {
				if !ws.expanded || up.bx != ws.expBX || up.by != ws.expBY || up.slot != ws.expSlot {
					if id := a.wallRefID(up); id != 0 {
						// 点击可能发生在闲置很久以后，弹簧从松手时刻起算。
						ws.now = now
						a.wallExpand(up, w, h, p, gap, id, animate)
					}
				}
			}

		}
	})
	// 卡片会随镜头和悬停重建，右键菜单要由常驻外框持有。打开时就锁定队列项。
	area.ContextMenu(func(m *ui.Menu) {
		ref := ws.focus
		if ws.over && ws.pitch > 0 {
			ref = wallRefWorld(float64(ws.pointer.X)+ws.cam.x, float64(ws.pointer.Y)+ws.cam.y, ws.pitch, ws.gap, ws)
		} else if !ws.focusSet {
			return
		}
		if k, ok := ws.slotOf(ref); ok && k < len(ws.tiles) {
			tile := ws.tiles[k]
			a.wallSongItems(tile.tr, tile.id)(m)
		}
	})
	area.OnScroll(func(ev ui.ScrollEvent) bool {
		defer activity()
		if ev.Mods&ui.Ctrl != 0 {
			ws.now = c.Now()
			a.wallZoomWheel(ev.DY, ev.X, ev.Y+y)
			return true
		}
		ws.cam.beginDrag()
		dx, dy := wallScrollDelta(ev)
		ws.cam.dragTo(wallPoint{X: ws.cam.x - float64(dx), Y: ws.cam.y - float64(dy)})
		return true
	})
	area.Children(func() {
		ui.Dynamic(func() {
			tick.Get()
			a.ps.queueRev.Get()
			a.ps.radio.Get()
			a.ps.playing.Get()
			a.ps.lyricsRev.Get()
			a.ps.seekRev.Get()
			ws.next = 0
			a.wallFrame(w, h)
			// 镜头在 wallFrame 中推进。只在进出视口时通知顶栏，回调按最新镜头判断。
			if outside := !ws.bigOnScreen(w, h); a.wallBrowse == nil && outside != offscreen.Peek() {
				c.Post(func() {
					if ws.tick == tick {
						offscreen.Set(!ws.bigOnScreen(w, h))
					}
				})
			}
			// 队列跟随可能在本帧末尾才启动镜头运动。
			if ws.cam.moving() || len(ws.anims) > 0 {
				ws.schedule(16 * time.Millisecond)
			}
			if !c.WindowHidden().Get() {
				scheduleIn(tick, ws.next)
			}
		})
	})
}

func (a *app) wallFrame(w, h float32) {
	c := ui.Current()
	pl, ws := a.pl, &a.wallState
	now := c.Now()
	ws.now = now
	// 系统「减少动画」下卡片和镜头直接到位，文字也直接显示。
	animate := !c.Preferences().ReduceMotion
	dt := 0.0
	if !ws.last.IsZero() {
		dt = now.Sub(ws.last).Seconds()
	}
	ws.last = now
	ws.cam.step(dt)
	// 停稳的块撤掉动画；镜头或任一卡片还在动就继续要帧。
	for k, an := range ws.anims {
		if an.settled(now) {
			delete(ws.anims, k)
		}
	}

	tiles := a.wallTiles()
	ws.tiles = tiles
	n := len(tiles)
	// 键盘焦点跟着卡的身份走：重排后同一张卡换了格子，焦点不落到邻居身上。
	if ws.focusSet {
		if ref, ok := a.wallRefOfID(ws.focusID); ok {
			ws.focus = ref
		} else {
			ws.focus, ws.focusID, ws.focusSet = wallRef{}, 0, false
		}
	}
	// 整套配色跟着正在播放的封面走；封面还没到就用中性色，到了再渐变。
	tint := style.Hex(wallNeutralTint)
	if art := a.npArt; art != nil && art.tint.A != 0 {
		tint = art.tint
	}
	pal, palMoving := ws.paletteFor(now, tint, a.settings.wallTintAlphaOf())
	ws.pal = pal
	if palMoving {
		ws.schedule(16 * time.Millisecond)
	}
	a.wallBackdrop(0, w, h, pal)
	area := ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0))
	if n == 0 {
		area.Children(func() {
			ui.Text(T("Up Next")).Style(style.FontSize(14), style.TextColor(white.Alpha(0.4)), style.Position(style.Absolute), style.Left(w/2-40), style.Top(h/2-10))
		})
		return
	}

	// 视角换档时格距连续走过去；设置里换档走完再居中，滚轮换档则一直
	// 钉住鼠标下的封面，不把画面抢回中间。
	scale := a.settings.wallScaleOf()
	zooming := !ws.zoomAt.IsZero()
	if zooming {
		k := float32(now.Sub(ws.zoomAt).Seconds() / 0.24)
		if k < 1 {
			scale = ws.zoomFrom + (scale-ws.zoomFrom)*float64(wallEaseOut(k))
			ws.schedule(16 * time.Millisecond)
		}
	}
	p, gap := wallPitch(w, h, scale)
	// 窗口尺寸变化不等于用户换视角。按格距换算视野中心，保留手动平移和进行中的居中目标。
	resized := ws.viewW != w || ws.viewH != h
	if ws.pitch > 0 && resized {
		ratio := float64(p) / float64(ws.pitch)
		move := func(x, y float64) (float64, float64) {
			// 格子从左上角起算，右下各扣一道缝，缩放时补回半道缝才能让卡片中心不漂移。
			return (x+float64(ws.viewW+ws.gap)/2)*ratio - float64(w+gap)/2,
				(y+float64(ws.viewH+ws.gap)/2)*ratio - float64(h+gap)/2
		}
		ws.cam.x, ws.cam.y = move(ws.cam.x, ws.cam.y)
		if target := ws.cam.target; target != nil {
			target.X, target.Y = move(target.X, target.Y)
		}
	}
	reflow := resized || ws.pitch != p
	ws.pitch, ws.gap, ws.viewW, ws.viewH, ws.animate = p, gap, w, h, animate
	// 世界坐标随格距等比缩放，镜头按同一比例换算，光标下的点就留在原处。
	if zooming && ws.zoomPoint && ws.zoomFrom > 0 {
		r := scale / ws.zoomFrom
		ws.cam.snapTo(wallPoint{
			X: ws.zoomACam.X*r + float64(ws.zoomAX)*(r-1),
			Y: ws.zoomACam.Y*r + float64(ws.zoomAY)*(r-1),
		})
	}
	// 墙铺到队列末尾为止，尽头那一圈是空位。
	if zooming && now.Sub(ws.zoomAt) >= 240*time.Millisecond {
		anchored := ws.zoomPoint
		ws.zoomAt, ws.zoomPoint = time.Time{}, false
		if ws.expanded && !anchored {
			if ref, ok := a.wallRefOfID(ws.expID); ok {
				a.wallExpand(ref, w, h, p, gap, ws.expID, animate)
			}
		}
	}
	// 先给曲目分配格子再定位镜头，首帧也能直接展开长队列中靠后的歌。
	opening := len(ws.cells) == 0
	if opening {
		first := wallReflowCells(wallTemplateOf(0, 0), wallMirrorOf(0, 0), 0)[0]
		ws.cam.snapTo(wallCenterTarget(wallWorld(0, 0, first, p, gap), w, h))
	}
	// 跟着同一张卡走的镜头（见 wallExpand）：每帧按卡当帧的弹簧位置推，卡在
	// 屏幕上不动；这块的动画撤掉后镜头就停在卡的新位置。
	if r := ws.cam.ride; r != nil {
		if an := ws.anims[wallBlock{r.bx, r.by}]; an != nil {
			cells, _ := an.cells(now)
			c := cells[r.slot]
			ws.cam.x = (r.cam0.X + float64(r.bx*wallBlockW) + c.X - r.from.X) * float64(p)
			ws.cam.y = (r.cam0.Y + float64(r.by*wallBlockH) + c.Y - r.from.Y) * float64(p)
		} else {
			ws.cam.ride = nil
		}
	}
	ws.syncCells(n, ws.cam.x, ws.cam.y, w, h, p, gap)
	// 墙上的顺序就是播放顺序：playing 是当前歌在墙上的下标。
	playing, playingID := -1, uint64(0)
	for i := range tiles {
		if tiles[i].playing {
			playing, playingID = i, tiles[i].id
			break
		}
	}
	if opening {
		ws.placeAround(playing)
	}
	if a.wallBrowse != nil || pl.Radio() == "" {
		ws.fitToView(n, reflow)
	} else {
		ws.fitToView(0, reflow)
	}
	// Esc 从预览回到当前歌：走同一条展开动画，不经过空态。
	if ws.followNow {
		ws.followNow = false
		if playing >= 0 {
			a.wallExpand(ws.cellAt(playing), w, h, p, gap, playingID, ws.expanded && animate)
		}
	}
	// 队列重排（例如「下一首播放」）后，大卡按身份挪到新格：格子换歌时
	// 大卡不跟着换内容，整张卡从旧卡框滑到新位置。
	if ws.expanded {
		ref, ok := a.wallRefOfID(ws.expID)
		switch {
		case ok && (ref.bx != ws.expBX || ref.by != ws.expBY || ref.slot != ws.expSlot):
			a.wallExpand(ref, w, h, p, gap, ws.expID, animate)
		case !ok:
			// 展开的那份被同一录音的当前播放挤下墙：收起，回到正在播的歌。
			if playing >= 0 {
				// 单屏排布要知道旧大卡占的是哪一格，才能把当前位置换回去。
				a.wallExpand(ws.cellAt(playing), w, h, p, gap, playingID, false)
			} else {
				ws.expanded = false
			}
		}
	}
	follow := !a.settings.WallFollowOff
	// 初次进入直接展开；真的切歌时只记下归位时刻，等指针静置再跟过去。
	if playing >= 0 {
		switch {
		case !ws.expanded:
			// 刚进墙时直接到位，不从旧视角飞过来。
			a.wallExpand(ws.cellAt(playing), w, h, p, gap, playingID, false)
		case follow && playingID != ws.playingID:
			ws.followAt = now.Add(wallFollowIdle)
		}
	}
	// 到点且指针一直没动：回到当前播放。拖动中或指针停在卡内进度条上时继续顺延（进度条自己监听移动，墙收不到条上的移动），不让镜头从
	// 手里抢走卡片。
	if !ws.followAt.IsZero() {
		switch {
		case ws.drag != nil || a.npScrub.over:
			ws.followAt = now.Add(wallFollowIdle)
		case now.Before(ws.followAt):
			ws.schedule(ws.followAt.Sub(now) + 10*time.Millisecond)
		default:
			ws.followAt = time.Time{}
			if follow && playing >= 0 && (!ws.expanded || ws.expID != playingID) {
				a.wallExpand(ws.cellAt(playing), w, h, p, gap, playingID, animate)
			}
		}
	}
	// 展开项已不在队列里：回到当前曲目。
	if ws.expanded && !a.wallHasID(ws.expID) {
		ws.expanded = false
		if playing >= 0 {
			a.wallExpand(ws.cellAt(playing), w, h, p, gap, playingID, false)
		}
	}
	// 镜头和展开卡都定下来以后再收边界：看到尽头那些空位就向电台再要
	// 一批，新歌落进空位，墙接着往外长，而不是把队列从头再铺一遍。
	// 浏览墙不向电台续取：它只铺这一份列表。
	if ws.fit != nil {
		// 一屏内没有待加载的空位。放大后仍可平移到最外侧的封面。
		center := ws.expansionTarget(wallRef{}, w, h, p, gap)
		dx := float64(w) * max(0, scale-1) / 2
		ws.cam.clampTo(center.X-dx, center.X+dx, center.Y, center.Y)
	} else if a.wallBrowse == nil {
		a.wallEnd(now, ws, n, p, gap, w, h)
	}
	ws.playingID = playingID
	// 预览卡变成正在播放（点了播放，或自动播到这张）时，卡内内容重新
	// 进场一次：封面从清晰变成模糊、按钮换成播控，不硬切。
	expNow := ws.expanded && playingID != 0 && ws.expID == playingID
	if expNow && !ws.expPlaying && animate {
		ws.cardAt = now
		ws.lyricAt, ws.lyricSeen = time.Time{}, false
		ws.lyricCur, ws.lyricPrev = -1, -1
	}
	ws.expPlaying = expNow
	// 歌词等大卡自己落定、且真的有一句可唱时再淡入；晚到的歌词不会被
	// 直接亮出来，旁边的卡片还在动也不耽误。
	lyricAlpha := float32(1)
	if !animate {
		ws.lyricAt, ws.lyricSeen = time.Time{}, false
		ws.lyricCur, ws.lyricPrev = -1, -1
	} else if ws.expanded {
		cur := -1
		if tr := pl.Current(); tr != nil {
			lines, _ := pl.Lyrics()
			cur = lyrics.Index(a.displayedLyrics(tr, lines), a.lyricPosition())
		}
		switch {
		case cur < 0:
			ws.lyricAt, ws.lyricSeen, lyricAlpha = time.Time{}, false, 0
			ws.lyricCur, ws.lyricPrev = -1, -1
		case !ws.cardSettled(now):
			ws.lyricAt, ws.lyricSeen, lyricAlpha = time.Time{}, false, 0
			ws.lyricCur, ws.lyricPrev = -1, -1
		default:
			if !ws.lyricSeen {
				ws.lyricSeen, ws.lyricAt = true, now
				ws.lyricCur, ws.lyricPrev, ws.lyricSwap = cur, -1, now
			} else if ws.lyricCur != cur {
				// 换句时旧句还留着淡出，不直接跳字。
				ws.lyricPrev, ws.lyricCur, ws.lyricSwap = ws.lyricCur, cur, now
			}
			lyricAlpha = wallSettleSpring(now.Sub(ws.lyricAt).Seconds())
			if lyricAlpha < 1 || now.Sub(ws.lyricSwap) < 160*time.Millisecond {
				ws.schedule(16 * time.Millisecond)
			}
		}
	}
	// 刚退出展开的卡，遮罩在 300ms 里各自渐渐加回来。
	for ref, at := range ws.exits {
		if now.Sub(at) >= 300*time.Millisecond {
			delete(ws.exits, ref)
		}
	}
	if len(ws.exits) > 0 {
		ws.schedule(16 * time.Millisecond)
	}
	// 淡回 0 的悬停和按下记录用完就清掉，别让地图一直涨。
	for _, m := range []map[wallRef]wallHover{ws.hovers, ws.presses} {
		for ref, h := range m {
			if h.to == 0 && now.Sub(h.start) >= 120*time.Millisecond {
				delete(m, ref)
			}
		}
	}

	ws.hover = wallRef{}
	if ws.over && !ws.cam.moving() && (ws.drag == nil || !ws.drag.dragging) {
		ws.hover = wallRefWorld(float64(ws.pointer.X)+ws.cam.x, float64(ws.pointer.Y)+ws.cam.y, p, gap, ws)
	}

	// 只构建与视口相交的块，四周多留两个格距，拖动时不露边。
	bw, bh := float64(wallBlockW)*float64(p), float64(wallBlockH)*float64(p)
	ov := 2 * float64(p)
	bx0 := int(math.Floor((ws.cam.x - ov) / bw))
	bx1 := int(math.Floor((ws.cam.x + float64(w) + ov) / bw))
	by0 := int(math.Floor((ws.cam.y - ov) / bh))
	by1 := int(math.Floor((ws.cam.y + float64(h) + ov) / bh))
	if ws.fit != nil {
		bx0, bx1, by0, by1 = ws.fitBounds()
	}

	area.Children(func() {
		// 大卡最后画：重排途中周围卡片可能压到它，MyMusic 里大卡始终在最上层。
		var big struct {
			tr         *music.Track
			pos        int    // 在播放顺序里的位置，序号和「第几首」都按它
			entry      uint64 // 稳定的队列项身份，移除与选播都按它
			ref        wallRef
			r, final   wallRect
			playing    bool
			lyricAlpha float32
			radius     float32
			alpha      float32
			show       bool
		}
		// 悬停放大的卡最后画，盖住邻居。
		var lifted []func()
		pressed := wallRef{}
		if d := ws.drag; d != nil && !d.dragging {
			pressed = d.down
		}
		for by := by0; by <= by1; by++ {
			for bx := bx0; bx <= bx1; bx++ {
				cells := ws.cellsAt(bx, by)
				target := ws.targetCells(bx, by)
				for s, cell := range cells {
					world := wallWorldF(bx, by, cell, p, gap)
					r := wallRect{
						float32(float64(world.X) - ws.cam.x),
						float32(float64(world.Y) - ws.cam.y),
						world.W, world.H,
					}
					if r.right() < -p || r.X > w+p || r.bottom() < -p || r.Y > h+p {
						continue
					}
					ref := wallRef{bx, by, s, true}
					k, used := ws.slotOf(ref)
					if !used {
						if ws.fit != nil {
							continue
						}
						// 空位：墙提前把格子占好，新歌就落在这里，墙的尽头
						// 不会是一道硬边。
						a.wallPlaceholder(ref, r, wallRadius(cell, p))
						continue
					}
					tile := tiles[k]
					if ws.expanded && bx == ws.expBX && by == ws.expBY && s == ws.expSlot {
						// 内容按终态大卡排版，整体缩进当前卡框，扩张时不换行、不闪空。
						big.tr, big.pos, big.entry = tile.tr, tile.pos, tile.id
						big.ref, big.r = ref, r
						big.final = wallWorldF(bx, by, target[s], p, gap)
						big.playing = tile.playing
						big.lyricAlpha = lyricAlpha
						big.radius = wallRadius(cell, p)
						big.alpha = ws.cardFade()
						big.show = true
						continue
					}
					hvTarget, prTarget := float32(0), float32(0)
					if ref == ws.hover {
						hvTarget = 1
					}
					if ref == pressed {
						prTarget = 1
					}
					hv, hvMoving := ws.hoverProgress(ref, hvTarget)
					pr, prMoving := ws.pressProgress(ref, prTarget)
					if hvMoving || prMoving {
						ws.schedule(16 * time.Millisecond)
					}
					draw := func() {
						a.wallPoster(tile.tr, tile.pos, ref, r, tile.playing,
							ws.focusSet && ref == ws.focus, hv, pr, wallRadius(cell, p), ws.posterDimMul(ref))
					}
					if hv > 0.01 {
						lifted = append(lifted, draw)
						continue
					}
					draw()
				}
			}
		}
		for _, draw := range lifted {
			draw()
		}
		if big.show {
			a.wallBigCard(big.tr, big.pos, big.entry, big.ref, big.r, big.final,
				big.playing, big.lyricAlpha, big.radius, big.alpha)
		}
	})
}

// posterDimMul 是刚退出展开的卡片遮罩的进场系数：300ms 里从 0 加到 1。
// MyMusic 的旧卡不跟卡框共用弹簧，单独把染色遮罩淡回来。
func (ws *wallState) posterDimMul(ref wallRef) float32 {
	at, ok := ws.exits[ref]
	if !ok {
		return 1
	}
	return clamp01(float32(ws.now.Sub(at).Seconds() / 0.3))
}

// wallEaseOut 是 CSS ease-out 的近似：开头快、后面收住。
func wallEaseOut(t float32) float32 {
	t = clamp01(t)
	return 1 - (1-t)*(1-t)*(1-t)
}

// wallProgress 把一张卡的某个状态（悬停、按下）推向 target，120ms 缓出；
// 中途变目标时从当前值继续，不会跳。返回当前进度和是否还要下一帧。
func wallProgress(m *map[wallRef]wallHover, ref wallRef, target float32, now time.Time) (float32, bool) {
	h, ok := (*m)[ref]
	if !ok && target == 0 {
		return 0, false
	}
	value := func(h wallHover) float32 {
		return h.from + (h.to-h.from)*wallEaseOut(float32(now.Sub(h.start).Seconds()/0.12))
	}
	// 目标没变就沿用这一段，不每帧重开动画。
	if ok && h.to == target {
		v := value(h)
		return v, v != target
	}
	from := float32(0)
	if ok {
		from = value(h)
	}
	if *m == nil {
		*m = map[wallRef]wallHover{}
	}
	(*m)[ref] = wallHover{from: from, to: target, start: now}
	return from, from != target
}

// hoverProgress 把一张普通卡的悬停提亮推向 target；pressProgress 是按下。
func (ws *wallState) hoverProgress(ref wallRef, target float32) (float32, bool) {
	return wallProgress(&ws.hovers, ref, target, ws.now)
}

func (ws *wallState) pressProgress(ref wallRef, target float32) (float32, bool) {
	return wallProgress(&ws.presses, ref, target, ws.now)
}

// wallRefID 是海报位对应卡的稳定身份：墙这一帧铺的卡按格位排好，直接取。
func (a *app) wallRefID(ref wallRef) uint64 {
	ws := &a.wallState
	if !ref.ok {
		return 0
	}
	k, used := ws.slotOf(ref)
	if !used || k >= len(ws.tiles) {
		return 0
	}
	return ws.tiles[k].id
}

// wallHasID 报告展开的卡是否还在墙里。
func (a *app) wallHasID(id uint64) bool {
	for k := range a.wallState.tiles {
		if a.wallState.tiles[k].id == id {
			return true
		}
	}
	return false
}

// wallRefOfID 找卡 id 现在坐在哪一格：重排后焦点和大卡按身份跟过去。
func (a *app) wallRefOfID(id uint64) (wallRef, bool) {
	if id == 0 {
		return wallRef{}, false
	}
	for k := range a.wallState.tiles {
		if a.wallState.tiles[k].id == id {
			return a.wallState.cellAt(k), true
		}
	}
	return wallRef{}, false
}

// wallTiles 是墙这一帧要铺的卡：浏览源直接是它的列表，否则是播放队列
// 去掉同一录音后的可见顺序。
func (a *app) wallTiles() []wallTile {
	if b := a.wallBrowse; b != nil {
		tiles := make([]wallTile, len(b.tracks))
		for i := range b.tracks {
			tiles[i] = wallTile{tr: &b.tracks[i], id: uint64(i + 1), pos: i}
		}
		return tiles
	}
	queue := a.pl.Queue()
	order, at := a.pl.PlayOrder()
	vis := a.wallVisible(queue, order, at)
	tiles := make([]wallTile, 0, len(vis))
	for _, pos := range vis {
		if pos < 0 || pos >= len(order) {
			continue
		}
		qidx := order[pos]
		if qidx < 0 || qidx >= len(queue) {
			continue
		}
		tiles = append(tiles, wallTile{tr: &queue[qidx], id: a.pl.QueueEntryID(qidx), pos: pos, playing: pos == at})
	}
	return tiles
}

// wallPlayID 播放墙上的卡：队列墙跳到这一项，浏览墙用整份列表开播并回到队列。
func (a *app) wallPlayID(id uint64) {
	if b := a.wallBrowse; b != nil {
		idx := int(id) - 1
		if idx < 0 || idx >= len(b.tracks) {
			return
		}
		tracks := b.tracks
		a.wallBrowse = nil
		a.wallReset()
		a.playQueueFrom(b.title, tracks, idx)
		return
	}
	a.pl.JumpQueued(id)
}

// wallReset 让墙按新的来源重新铺：收起大卡，忘掉焦点和镜头。
func (a *app) wallReset() {
	ws := &a.wallState
	ws.expanded, ws.expID, ws.focusSet, ws.focusID = false, 0, false, 0
	ws.anims = nil
	ws.cells, ws.taken = nil, nil
	ws.fit, ws.fitCount = nil, 0
	ws.pitch = 0
	ws.cam.snapTo(wallPoint{})
}

// browseWall 以墙浏览一份列表：搜索结果、推荐等。点歌前不改变播放。
func (a *app) browseWall(title string, tracks []music.Track) {
	if len(tracks) == 0 {
		return
	}
	a.wallBrowse = &wallBrowse{title: title, tracks: tracks}
	a.wallReset()
	a.nowPlaying.Set(true)
	a.npPane.Set(paneWall)
}

// 预览卡比普通卡更早压暗，避免远景时白字落在亮图上。
var (
	wallPosterScrim = []ui.GradientStop{
		{Color: style.Transparent, At: 0.40},
		{Color: style.RGBA(0, 0, 0, 0.10), At: 0.60},
		{Color: style.RGBA(0, 0, 0, 0.42), At: 0.80},
		{Color: style.RGBA(0, 0, 0, 0.82), At: 1},
	}
	wallPreviewScrim = []ui.GradientStop{
		{Color: style.Transparent, At: 0.28},
		{Color: style.RGBA(0, 0, 0, 0.52), At: 0.60},
		{Color: style.RGBA(0, 0, 0, 0.82), At: 1},
	}
)

// wallScrim 铺满封面的一层渐变，不挡指针。
func wallScrim(radius float32, stops []ui.GradientStop) {
	ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius), ui.GradientFill(ui.LinearGradient{Angle: 180, Stops: stops})).PassThrough(true)
}

// wallPlaceholder 是墙尽头的空位：一块压得很淡的玻璃，说明这里还会长歌，
// 新歌就落在这几格里。它只是占位，不收指针，点了也不展开。
func (a *app) wallPlaceholder(ref wallRef, r wallRect, radius float32) {
	ui.Box().Key(fmt.Sprintf("wall-empty-%d-%d-%d", ref.bx, ref.by, ref.slot)).
		Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y), style.Width(r.W), style.Height(r.H), style.Radius(radius), style.Background(white.Alpha(0.045)), style.BorderWidth(1), style.BorderColor(white.Alpha(0.06))).PassThrough(true)
}

// wallPoster 是墙上的一张普通封面：图、压暗、序号、底部歌名和歌手。
// radius 由调用方按动画中的格子算，重排时圆角跟着连续变化；dimMul 是
// 旧卡退出展开后遮罩的进场系数；hover 和 press 是 0..1 的悬停、按下进度；pos 是
// 播放顺序里的位置，序号按它显示。
func (a *app) wallPoster(tr *music.Track, pos int, ref wallRef, r wallRect, playing, focused bool, hover, press, radius, dimMul float32) {
	// 远景同样的三格可能只剩 87 像素，按实际尺寸决定显示多少信息。
	roomy := r.W >= 144 && r.H >= 110
	detail := focused || hover > 0.01 || playing
	pad, titleSize, artistSize := float32(8), float32(13), float32(11)
	if roomy {
		pad, titleSize, artistSize = 12, 15, 12
		if min(r.W, r.H) >= 220 {
			pad, titleSize, artistSize = 16, 19, 14
		}
	}
	key := fmt.Sprintf("wall-%d-%d-%d", ref.bx, ref.by, ref.slot)
	pal := a.wallState.pal
	card := ui.Box().Key(key).Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y), style.Width(r.W), style.Height(r.H), style.Radius(radius))
	if a.wallState.animate && (hover > 0.01 || press > 0.01) {
		// 悬停放大上浮、按下缩小；系统要求减少动态效果时只留提亮。
		card.Style(style.Scale(1+0.06*hover-0.09*press), style.Y(-4*hover))
	}
	card.Label(tr.Name)
	card.Children(func() {
		px := wallCoverPixels(max(r.W, r.H))
		art := bitmap(a.art.watch(sized(tr.Album.ImageURL, px), false))
		wallCover(art, radius)
		// 压暗：关灯时整面墙只剩 18%，其他时候普通卡按染色强度叠同色相的
		// 深色，悬停淡出一部分。不可用的歌和正在播的副本仍用黑遮罩。
		dim := float32(0)
		overlay := style.RGBA(0, 0, 0, 1)
		switch {
		case tr.Unavailable:
			dim = 0.66
		case a.settings.WallLightsOut:
			dim = 0.82
		case playing:
			dim = 0.30
		case pal.tint > 0:
			dim = pal.tint * (1 - 0.45*hover)
			overlay = pal.tintColor
		}
		dim *= dimMul
		if dim > 0 {
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius), style.Background(overlay.Alpha(dim))).PassThrough(true)
		}
		// 边缘只画能完整露出的文字，不留半截歌名。
		showArtist := roomy || detail && r.H >= 96
		captionTop := r.bottom() - pad - titleSize*1.33
		if showArtist {
			captionTop -= artistSize*1.33 + 4
		}
		inside := r.X >= 0 && r.right() <= a.wallState.viewW
		visible := inside && r.bottom() <= a.wallState.viewH && captionTop >= topBar()
		if visible && (art == nil || detail || r.W >= 112 && r.H >= 68) {
			wallScrim(radius, wallPosterScrim)
			ui.Column().Key("caption").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Padding(pad), style.Gap(4)).
				PassThrough(true).Children(func() {
				nameColor := white.Alpha(0.96)
				artistColor := pal.sub
				if tr.Unavailable {
					nameColor, artistColor = white.Alpha(0.55), white.Alpha(0.40)
				}
				ui.Text(tr.Name).Style(style.FontSize(titleSize), style.LineHeight(1.33), style.FontWeight(700), style.TextColor(nameColor), style.MaxLines(1), style.SingleLine(true))
				if names := tr.ArtistNames(); names != "" && showArtist {
					ui.Text(names).Style(style.FontSize(artistSize), style.LineHeight(1.33), style.FontWeight(500), style.TextColor(artistColor), style.MaxLines(1), style.SingleLine(true))
				}
			})
		}
		badgeFits := inside && r.Y+8 >= topBar() && r.Y+28 <= a.wallState.viewH
		if !a.settings.WallIndexOff && badgeFits && (roomy || detail && r.W >= 64 && r.H >= 68) {
			ui.Row().Key("badge").Style(style.Position(style.Absolute), style.Top(8), style.Left(8), style.Height(20), style.Padding(0, 7), style.Radius(6), style.Background(pal.chip.Alpha(0.76)), style.Align(style.Center)).Children(func() {
				ui.Textf("%02d", pos+1).Style(style.FontSize(11), style.FontWeight(650), style.TextColor(pal.chipInk))
			})
		}
		if playing || focused {
			// 正在播放的卡用强调色，键盘焦点的卡用白环；同一张时强调色优先。
			edge := white.Alpha(0.92)
			if playing {
				edge = pal.accent
			}
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius), style.BorderWidth(2), style.BorderColor(edge)).PassThrough(true)
			if playing {
				a.wallPlayingMark()
			}
		} else if hover > 0.01 {
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius), style.BorderWidth(2), style.BorderColor(white.Alpha(0.85*hover))).PassThrough(true)
		}
	})
}

// wallSourceName 是卡片上显示的来源名，例如「网易云音乐」；取不到时为空，
// 胶囊只显示序号。
func (a *app) wallSourceName(tr *music.Track) string {
	if lib := a.trackLib(tr); lib != nil {
		return lib.name()
	}
	return ""
}

// wallSongItems 是墙上的曲目菜单：在通用条目后多一项「从队列移除」。
// entry 是这一格对应的队列位置，队列里重复同一首歌时也只删点中的那份。
func (a *app) wallSongItems(tr *music.Track, entry uint64) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		a.songItems(tr, "")(m)
		m.Separator()
		m.Item(T("Remove from Queue")).OnClick(func() {
			a.pl.RemoveQueued(entry)
		})
	}
}

// wallPlayingMark 是当前副本右上角的静态播放标记：播放中三根竖条，
// 暂停时是暂停图标，和 MyMusic 一样不跟着动。
func (a *app) wallPlayingMark() {
	pal := a.wallState.pal
	ui.Row().Key("wall-playing").Style(style.Position(style.Absolute), style.Top(10), style.Right(10), style.Width(12), style.Height(12), style.Gap(2), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		if !a.pl.Playing() {
			ui.Icon(iconPause).Style(style.Width(12), style.Height(12), style.TextColor(pal.chipInk))
			return
		}
		for range 3 {
			ui.Box().Style(style.Width(2), style.Height(8), style.Radius(1), style.Background(pal.chipInk))
		}
	})
}

// wallButtonFace 是按钮的样子：悬停提亮并放大，按下压暗并缩小，弹簧过渡，
// 和 MyMusic 大卡按钮的反馈一致。
func wallButtonFace(b ui.Element, base style.Color) {
	b.Style(
		style.Background(base),
		style.Hover(style.Background(base.Mix(white, 0.12)), style.Scale(1.06)),
		style.Pressed(style.Background(base.Mix(style.RGBA(0, 0, 0, 1), 0.10)), style.Scale(0.92)),
		ui.Animate(&ui.Transition{Colors: true, Pose: true, Animation: ui.Snappy}),
	)
}

// wallBigCard 是墙里展开的 6×6 大卡：正在播的带歌词、进度和播控，别的
// 歌是预览，点卡内播放才切歌。r 是这一刻的矩形，final 是落定后的矩形：
// 内容按 final 排版再等比缩进 r（宽高取较小比例），展开途中文字不折行。
// lyricAlpha 是歌词自己的淡入进度，卡框落定后才从 0 开始。
func (a *app) wallBigCard(tr *music.Track, pos int, entry uint64, ref wallRef, r, final wallRect, playing bool, lyricAlpha, radius, alpha float32) {
	pl := a.pl
	// 展开动画仍按终态排版；只为极端尺寸兜底，不把远景强行画成 352 像素再缩小。
	final.W, final.H = max(168, final.W), max(168, final.H)
	pad, titleSize, artistSize := float32(24), float32(46), float32(18)
	switch {
	case min(final.W, final.H) < 320:
		pad, titleSize, artistSize = 10, min(24, final.W/9), 12
	case min(final.W, final.H) < 464:
		pad, titleSize, artistSize = 16, min(36, final.W/10), 15
	case final.W >= 520:
		pad, titleSize, artistSize = 28, 56, 20
	}
	key := fmt.Sprintf("wall-card-%d-%d-%d", ref.bx, ref.by, ref.slot)
	pal := a.wallState.pal
	// 大卡外描边向内 2 DIP：正在播放全亮，预览同色 85%。
	edge := pal.accent
	if !playing {
		edge = edge.Alpha(0.85)
	}
	card := ui.Box().Key(key).Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y), style.Width(r.W), style.Height(r.H), style.Radius(radius), style.Overflow(style.Clip), style.BorderWidth(2), style.BorderColor(edge), style.Shadow(style.BoxShadow{X: 0, Y: 16, Blur: 40, Spread: -8, Color: style.RGBA(0, 0, 0, 0.48)})).Label(tr.Name)

	card.Children(func() {
		bmp := bitmap(a.art.watch(sized(tr.Album.ImageURL, 600), false))
		if bmp == nil {
			// 大图还没取回来时先用小档垫底，扩张途中不闪空。
			for _, px := range []int{400, 240} {
				if bmp = bitmap(a.art.watch(sized(tr.Album.ImageURL, px), false)); bmp != nil {
					break
				}
			}
		}
		if playing {
			// 有歌词时再虚化并加深遮罩，无歌词时保留清晰封面。
			lines, _ := pl.Lyrics()
			cover := float32(0.48)
			if len(lines) > 0 {
				cover = 0.62
			}
			if bmp != nil {
				img := ui.Image(bmp).
					Fit(ui.Cover).Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius))
				if len(lines) > 0 {
					img.Style(style.Scale(1.06)).Blur(12)
				}
			} else {
				ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius), style.Background(pal.chip)).PassThrough(true)
			}
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius), style.Background(pal.bg.Alpha(cover))).PassThrough(true)
		} else {
			// 预览卡封面保持清晰，只用底部渐变托住文字。
			if bmp == nil {
				ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius), style.Background(pal.chip)).PassThrough(true)
			}
			wallCover(bmp, radius)
			wallScrim(radius, wallPreviewScrim)
		}
		// 宽扁的起点卡也要整块装下：两轴取较小比例，只缩不放。
		k := float32(1)
		if final.W > 0 && final.H > 0 {
			k = min(r.W/final.W, r.H/final.H, 1)
		}
		content := ui.Box().Key("wall-card-content").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(final.W), style.Height(final.H), style.Opacity(alpha)).Style(style.Origin(0, 0)).Style(style.Scale(k))
		content.Children(func() {
			// 小窗口拉近时卡片上缘伸进标题栏，只给卡内排版让位，不改缩放和鼠标定位。
			inset := max(0, topBar()+8-(a.wallState.viewH-final.H)/2)
			final.H -= inset
			// 从下方 12 DIP 升到位，和淡入同一条弹簧。
			inner := ui.Box().Key("wall-card-settle").Style(style.Position(style.Absolute), style.Left(0), style.Top(inset), style.Right(0), style.Bottom(0)).
				Style(style.Translate(0, 12*(1-alpha)))
			inner.Children(func() {
				if playing {
					a.wallBigPlaying(tr, pos, entry, final, pad, radius, lyricAlpha)
				} else {
					a.wallBigPreview(tr, pos, entry, final, pad, titleSize, artistSize)
				}
			})
		})
	})
}

// wallBigPreview 是别的歌的预览卡：来源胶囊在顶上，大标题、歌手和三个
// 操作贴在底部，和 MyMusic 的展开卡一致。
func (a *app) wallBigPreview(tr *music.Track, pos int, entry uint64, r wallRect, pad, titleSize, artistSize float32) {
	pl := a.pl
	large := r.W >= 520
	h, titleLH, arLH, btnText := float32(56), float32(1.22), float32(1.44), float32(16)
	capH, capRadius, capSize := float32(28), float32(8), float32(13)
	playW, nextW, moreW := float32(128), float32(216), float32(56)
	if large {
		h, titleLH, arLH, btnText = 60, 1.14, 1.4, 17
		capH, capRadius, capSize = 32, 9, 14
		playW, nextW, moreW = 152, 276, 60
	}
	gap, space := float32(12), float32(20)
	if min(r.W, r.H) < 464 {
		h, btnText, capH, capSize = 40, 13, 22, 11
		moreW = h
		playW = min(104, (r.W-2*pad-2*gap-moreW)*0.4)
		if min(r.W, r.H) < 320 {
			gap, space, h, btnText = 5, 10, 32, 12
			playW, moreW = h, h
		}
	}
	nextW = min(nextW, r.W-2*pad-2*gap-moreW-playW)
	ui.Row().Style(style.Position(style.Absolute), style.Left(pad), style.Top(pad), style.MaxWidth(r.W-2*pad), style.Height(capH), style.Padding(0, 12), style.Radius(capRadius), style.Background(a.wallState.pal.chip.Alpha(0.86)), style.Align(style.Center)).Children(func() {
		label := fmt.Sprintf("%02d", pos+1)
		if src := a.wallSourceName(tr); src != "" {
			label = Tf("Track %d · %s", pos+1, src)
		}
		ui.Text(label).Style(style.FontSize(capSize), style.FontWeight(600), style.TextColor(a.wallState.pal.chipInk), style.SingleLine(true))
	})
	ui.Column().Style(style.Position(style.Absolute), style.Left(pad), style.Right(pad), style.Bottom(pad)).Children(func() {
		ui.Text(tr.Name).Style(style.FontSize(titleSize), style.LineHeight(titleLH), style.FontWeight(750), style.TextColor(a.wallState.pal.ink), style.MaxLines(1), style.SingleLine(true))
		if names := tr.ArtistNames(); names != "" {
			ui.Text(names).Style(style.FontSize(artistSize), style.LineHeight(arLH), style.FontWeight(500), style.TextColor(a.wallState.pal.sub), style.MaxLines(1), style.SingleLine(true), style.Margin(6, 0, 0, 0))
		}
		ui.Row().Style(style.Gap(gap), style.Align(style.Center), style.Margin(space, 0, 0, 0)).Children(func() {
			pal := a.wallState.pal
			play := pressGlass(ui.ButtonBase(), h/2).Key("wall-card-play").Style(style.Width(playW), style.Height(h), style.Radius(h/2), style.Background(pal.accent), style.Align(style.Center), style.Justify(style.Center)).Label(T("Play")).FocusRing(false)
			wallButtonFace(play, pal.accent)
			play.Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Icon(iconPlay).Style(style.Width(20), style.Height(20), style.TextColor(pal.accentInk))
					if playW > h {
						ui.Text(T("Play")).Style(style.FontSize(btnText), style.FontWeight(600), style.TextColor(pal.accentInk))
					}
				})
			})
			play.OnClick(func() {
				a.wallPlayID(entry)
				a.say(Tf("Playing %s", tr.Name))
			})
			next := pressGlass(ui.ButtonBase(), h/2).Key("wall-card-next").Style(style.Width(nextW), style.Height(h), style.Radius(h/2), style.Background(pal.deep), style.Align(style.Center), style.Justify(style.Center)).Label(T("Play Next")).FocusRing(false)
			wallButtonFace(next, pal.deep)
			next.Children(func() {
				ui.Text(T("Play Next")).Style(style.FontSize(btnText), style.FontWeight(600), style.TextColor(pal.deepInk))
			})
			next.OnClick(func() {
				pl.PlayNext(*tr)
				// 选完下一首不立刻换卡：指针静置一会儿再回到当前播放，
				// 期间一动就顺延。
				a.wallState.followAt = ui.Current().Now().Add(wallFollowIdle)
				a.say(Tf("Queued %s to play next", tr.Name))
			})
			more := pressGlass(ui.ButtonBase(), h/2).Key("wall-card-more").Style(style.Width(moreW), style.Height(h), style.Radius(h/2), style.Background(pal.chip.Alpha(0.9)), style.Align(style.Center), style.Justify(style.Center)).Label(T("More")).FocusRing(false)
			wallButtonFace(more, pal.chip.Alpha(0.9))
			more.Children(func() {
				ui.Icon(iconMore).Style(style.Width(22), style.Height(22), style.TextColor(pal.chipInk))
			})
			// 菜单必须挂在按钮本身；在点击回调里再建一个按钮只会画出看不见的元素。
			more.Menu(a.wallSongItems(tr, entry))
		})
	})
}

// wallBigPlaying 是正在播放的卡：身份、歌词、进度和播控都在封面上。
// 歌词等卡框落定后单独淡入并上移 12 DIP，不跟卡片一起缩放变形。
func (a *app) wallBigPlaying(tr *music.Track, pos int, entry uint64, r wallRect, pad, radius float32, lyricAlpha float32) {
	pl := a.pl
	compact := min(r.W, r.H) < 464
	far := min(r.W, r.H) < 320
	large := !compact && r.W >= 520
	state := T("Now Playing")
	if !pl.Playing() {
		state = T("Paused")
	}
	// 远景给当前句和播放按钮留位置，时间仍可从窗口底栏读取。
	capH, capRadius, capSize := float32(28), float32(8), float32(12)
	idSize, idLH, arSize, arLH := float32(20), float32(1.4), float32(14), float32(1.57)
	titleGap := float32(16)
	lyricTop := float32(150)
	curSize, curLH, trSize, trLH, nextSize, nextLH := float32(28), float32(1.29), float32(13), float32(1.54), float32(16), float32(1.38)
	nameSize, nameLH := float32(44), float32(1.23)
	timeSize, timeLH := float32(11), float32(1.45)
	if large {
		capH, capRadius, capSize = 32, 9, 14
		idSize, idLH, arSize, arLH = 22, 1.36, 16, 1.5
		titleGap = 18
		lyricTop = 164
		curSize, curLH, trSize, trLH, nextSize, nextLH = 34, 1.29, 16, 1.5, 20, 1.4
		nameSize, nameLH = 54, 1.19
		timeSize, timeLH = 12, 1.5
	}
	lyricH := r.H - lyricTop - 155
	if compact {
		capH, capSize, titleGap = 22, 11, 6
		idSize, arSize = 16, 12
		curSize, trSize, nextSize = min(24, r.W/16), 12, 13
		nameSize = min(34, r.W/10)
		lyricTop, lyricH = 98, max(0, r.H-220)
	}
	if far {
		idSize, arSize, titleGap = 14, 12, 0
		curSize, nameSize = min(17, r.W/12, r.H/12), min(23, r.W/9)
		lyricTop, lyricH = 54, r.H-130
		if r.H < 210 {
			lyricTop, lyricH = 36, r.H-112
		}
	}
	lines, _ := pl.Lyrics()
	lines = a.displayedLyrics(tr, lines)
	lyricPos := a.lyricPosition()
	cur := lyrics.Index(lines, lyricPos)
	// 有歌词时身份在顶部，和歌词、播控分开，暂停时位置不跳；没有歌词时中央的大歌名已经写了名字，中央放不下才回退到顶部。
	pal := a.wallState.pal
	ui.Column().Style(style.Position(style.Absolute), style.Left(pad), style.Right(pad), style.Top(pad), style.Align(style.Start)).Children(func() {
		if !far || cur < 0 && r.H >= 210 {
			ui.Row().Style(style.Height(capH), style.Padding(0, 12), style.Radius(capRadius), style.Background(pal.chip.Alpha(0.86)), style.Align(style.Center)).Children(func() {
				ui.Textf("%s · %02d", state, pos+1).Style(style.FontSize(capSize), style.FontWeight(600), style.TextColor(pal.chipInk), style.SingleLine(true))
			})
		}
		if cur >= 0 || !far && lyricH < nameSize*nameLH {
			ui.Text(tr.Name).Style(style.FontSize(idSize), style.LineHeight(idLH), style.FontWeight(700), style.TextColor(pal.ink), style.MaxLines(1), style.SingleLine(true), style.Margin(titleGap, 0, 0, 0))
			if names := tr.ArtistNames(); names != "" && r.H >= 210 {
				ui.Text(names).Style(style.FontSize(arSize), style.LineHeight(arLH), style.TextColor(pal.sub), style.MaxLines(1), style.SingleLine(true), style.Margin(4, 0, 0, 0))
			}
		}
	})

	// 歌词在中部固定区域垂直居中；换句时旧句 160ms 淡出、新句淡入。
	// 预约下一句到点的刷新；首句还没到时 cur == -1，cur+1 正好指向它，
	// 墙静止也能到点开始显示，不用一直刷帧。
	if pl.Playing() && cur+1 < len(lines) {
		a.wallState.schedule(lines[cur+1].At - lyricPos + 20*time.Millisecond)
	}
	ws := &a.wallState
	swap := wallEaseOut(float32(ws.now.Sub(ws.lyricSwap).Seconds() / 0.16))
	// lyricGroup 画一句：当前句、译文和下一句作为一个整体淡入淡出。
	lyricGroup := func(index int, alpha, rise float32) {
		if index < 0 || index >= len(lines) || alpha <= 0 {
			return
		}
		ui.Column().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Height(lyricH), style.Justify(style.Center), style.Opacity(alpha)).Style(style.Translate(0, rise)).Children(func() {
			// 远景先留足当前句的行高，放得下才补译文和下一句。
			rows := 2
			if far {
				rows = 3
			}
			ui.Text(linesText(lines, index)).Lang(lyrics.Lang(lines)).Style(style.FontSize(curSize), style.LineHeight(curLH), style.FontWeight(700), style.TextColor(pal.ink), style.MaxLines(rows))
			space := lyricH - float32(rows)*curSize*curLH
			if text := lines[index].Translation; text != "" && space >= 6+trSize*trLH && !a.settings.WallTranslationOff && !a.settings.HidePlaybackTranslation {
				ui.Text(text).Lang(lyrics.Lang(lines)).Style(style.FontSize(trSize), style.LineHeight(trLH), style.TextColor(white.Alpha(0.62)), style.MaxLines(1), style.SingleLine(true), style.Margin(6, 0, 0, 0))
				space -= 6 + trSize*trLH
			}
			if space >= 8+nextSize*nextLH && index+1 < len(lines) {
				ui.Text(lines[index+1].Text).Lang(lyrics.Lang(lines)).Style(style.FontSize(nextSize), style.LineHeight(nextLH), style.TextColor(white.Alpha(0.42)), style.MaxLines(1), style.SingleLine(true), style.Margin(8, 0, 0, 0))
			}
		})
	}
	ui.Box().Key("wall-card-lyrics").Style(style.Position(style.Absolute), style.Left(pad), style.Right(pad), style.Top(lyricTop), style.Height(lyricH), style.Overflow(style.Clip)).
		Children(func() {
			if cur < 0 {
				// 没有歌词时封面中央改用大歌名，卡里不空着。
				ui.Column().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Height(lyricH), style.Justify(style.Center)).Children(func() {
					ui.Text(tr.Name).Style(style.FontSize(nameSize), style.LineHeight(nameLH), style.FontWeight(700), style.TextColor(pal.ink), style.MaxLines(2))
					if lyricH >= 80 && tr.ArtistNames() != "" {
						ui.Text(tr.ArtistNames()).Style(style.FontSize(arSize), style.TextColor(pal.sub), style.SingleLine(true))
					}
				})
				return
			}
			if swap < 1 && ws.lyricPrev >= 0 {
				lyricGroup(ws.lyricPrev, lyricAlpha*(1-swap), 0)
			}
			lyricGroup(cur, lyricAlpha*swap, 12*(1-lyricAlpha))
		})

	// 进度、时间和播控在底部；时间用等宽数字，走动时不左右晃。
	side, main := float32(44), float32(56)
	if large {
		side, main = 48, 60
	}
	if compact {
		side, main = 34, 42
	}
	if far {
		side, main = 30, 36
	}
	ui.Column().Style(style.Position(style.Absolute), style.Left(pad), style.Right(pad), style.Bottom(pad), style.Gap(8)).Children(func() {
		a.scrubber(&a.npScrub, white.Alpha(0.22), pal.accent, 12, pal.accent)
		if !far {
			shown := func() time.Duration {
				if a.npScrub.held.Get() {
					return secs(a.npScrub.v.Get())
				}
				return a.ps.pos.Get()
			}
			ui.Row().Style(style.Justify(style.SpaceBetween)).Children(func() {
				ui.Text(func() string { return clock(shown()) }).Style(style.FontSize(timeSize), style.LineHeight(timeLH), style.FontFeatures("tnum"), style.TextColor(white.Alpha(0.55)))
				ui.Text(func() string { return clock(max(a.ps.dur.Get()-shown(), 0)) }).Style(style.FontSize(timeSize), style.LineHeight(timeLH), style.FontFeatures("tnum"), style.TextColor(white.Alpha(0.55)))
			})
		}
		ui.Row().Style(style.Gap(max(4, min(20, (r.W-2*pad-3*side-main)/3))), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			a.wallRoundButton("wall-card-prev", iconPrev, side, false, pl.Prev)
			a.wallPlayPause(main, pl)
			a.wallRoundButton("wall-card-next", iconNext, side, false, pl.Next)
			more := pressGlass(ui.ButtonBase(), side/2).Key("wall-card-more").Style(style.Width(side), style.Height(side), style.Radius(side/2), style.Background(pal.chip.Alpha(0.9)), style.Align(style.Center), style.Justify(style.Center)).Label(T("More")).FocusRing(false)
			wallButtonFace(more, pal.chip.Alpha(0.9))
			more.Children(func() {
				ui.Icon(iconMore).Style(style.Width(side*0.45), style.Height(side*0.45), style.TextColor(pal.chipInk))
			})
			// 菜单必须挂在按钮本身；在点击回调里再建一个按钮只会画出看不见的元素。
			more.Menu(a.wallSongItems(tr, entry))
		})
	})
}

// wallPlayPause 是当前卡的主按钮：播放 / 暂停。
func (a *app) wallPlayPause(size float32, pl *player.Player) {
	pal := a.wallState.pal
	b := pressGlass(ui.ButtonBase(), size/2).Key("wall-card-toggle").Style(style.Width(size), style.Height(size), style.Radius(size/2), style.Background(pal.accent), style.Align(style.Center), style.Justify(style.Center)).Label(T("Play")).FocusRing(false)
	wallButtonFace(b, pal.accent)
	b.Children(func() {
		icon := iconPlay
		ico := float32(24)
		if pl.Playing() {
			icon = iconPause
		}
		if size >= 60 {
			ico = 26
		}
		ui.Icon(icon).Style(style.Width(ico), style.Height(ico), style.TextColor(pal.accentInk))
	})
	b.OnClick(func() {
		pl.TogglePlay()
	})
}

// wallRoundButton 是当前卡两侧的深色圆形按钮。
func (a *app) wallRoundButton(key string, icon *ui.SVG, size float32, _ bool, act func()) {
	pal := a.wallState.pal
	b := pressGlass(ui.ButtonBase(), size/2).Key(key).Style(style.Width(size), style.Height(size), style.Radius(size/2), style.Background(pal.chip.Alpha(0.9)), style.Align(style.Center), style.Justify(style.Center)).Label(key).FocusRing(false)
	wallButtonFace(b, pal.chip.Alpha(0.9))
	b.Children(func() {
		ico := float32(20)
		if size >= 48 {
			ico = 22
		}
		ui.Icon(icon).Style(style.Width(ico), style.Height(ico), style.TextColor(pal.chipInk))
	})
	b.OnClick(func() {
		act()
	})
}

// linesText 是当前歌词行，没有时为空。
func linesText(lines []lyrics.Line, cur int) string {
	if cur < 0 || cur >= len(lines) {
		return ""
	}
	return lines[cur].Text
}

// wallScaleSteps 是视角滑杆的四档倍率，拖过一档的一半才吸附到下一档。
var wallScaleSteps = []float64{0.5, 0.75, 1, 1.25}

// wallScaleIndex 把倍率对到最近的一档。
func wallScaleIndex(scale float64) int {
	best := 0
	for i := range wallScaleSteps {
		if math.Abs(wallScaleSteps[i]-scale) < math.Abs(wallScaleSteps[best]-scale) {
			best = i
		}
	}
	return best
}

// wallSetScale 从设置里换视角档位：格距在 240ms 里走过去，走完镜头再居中。
func (a *app) wallSetScale(scale float64) {
	a.wallChangeScale(scale, 0, 0, false)
}

// wallSetScaleAt 从鼠标位置换档：走完仍钉住这一点，封面不会在脚下被拉走。
func (a *app) wallSetScaleAt(scale float64, x, y float32) {
	a.wallChangeScale(scale, x, y, true)
}

// wallChangeScale 记下这次换档的起点和锚点；档位没变就什么都不做。
func (a *app) wallChangeScale(scale float64, x, y float32, anchored bool) {
	s, ws := &a.settings, &a.wallState
	if s.wallScaleOf() == scale {
		return
	}
	ws.zoomFrom = s.wallScaleOf()
	ws.zoomAt = ws.now
	ws.zoomPoint = anchored
	if anchored {
		ws.zoomAX, ws.zoomAY, ws.zoomACam = x, y, ws.cam.position()
	}
	s.WallScale = scale
	bump(ws.tick)
	s.save()
}

// wallWheelNotch 是鼠标滚轮一格的行程；触控板的小步攒够这么多才换档。
const wallWheelNotch = 40

// wallZoomWheel 把 Ctrl+滚轮折成视角档位：上滚拉近、下滚拉远，一格换一档，
// 到头就停；反向滚动重新累计，不会先抵消掉上一段。缩放始终围绕鼠标位置。
func (a *app) wallZoomWheel(dy, x, y float32) {
	ws := &a.wallState
	if dy == 0 {
		return
	}
	if ws.zoomAccum != 0 && (ws.zoomAccum > 0) != (dy > 0) {
		ws.zoomAccum = 0
	}
	ws.zoomAccum += dy
	if math.Abs(float64(ws.zoomAccum)) < wallWheelNotch {
		return
	}
	ws.zoomAccum = 0
	step := 1 // 上滚拉近
	if dy > 0 {
		step = -1 // 下滚拉远
	}
	idx := min(max(wallScaleIndex(a.settings.wallScaleOf())+step, 0), len(wallScaleSteps)-1)
	a.wallSetScaleAt(wallScaleSteps[idx], x, y)
}

// wallSettings 是墙的底部设置抽屉：封面染色四档、视角滑杆、关灯、序号、
// 歌词翻译和切歌跟随。改动立即生效，只存在本机。
func (a *app) wallSettings(w float32, slide *ui.Animated) {
	c := ui.Current()
	s, ws := &a.settings, &a.wallState
	pal := ws.pal
	ui.Overlay(func() {
		ui.Box().Key("wall-settings-scrim").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Background(style.RGBA(0, 0, 0, 0.4)), ui.LiveOpacity(slide.Get)).OnClick(a.wallCloseSettings)
		width := min(float32(520), w-48)
		panel := ui.Column().Key("wall-settings").Style(style.Position(style.Absolute), style.Left((w-width)/2), style.Bottom(playerBarHeight+12), style.Width(width), style.Padding(20), style.Gap(14), style.Radius(20), style.Background(style.Hex("#14181d")), style.BorderWidth(1), style.BorderColor(white.Alpha(0.10)), style.Shadow(style.BoxShadow{X: 0, Y: 24, Blur: 60, Spread: -16, Color: style.RGBA(0, 0, 0, 0.60)}), ui.LiveOpacity(slide.Get), ui.LivePose(func() style.Transform {
			return style.Transform{Y: 36 * (1 - slide.Get())}
		}))
		panel.Children(func() {
			ui.Column().Style(style.Gap(3)).Children(func() {
				ui.Text(T("Wall Settings")).Style(style.FontSize(16), style.FontWeight(700), style.TextColor(pal.ink))
				ui.Text(T("Shared with the queue and playlist; only this device")).
					Style(style.FontSize(11.5), style.TextColor(white.Alpha(0.50)))
			})
			tint := ui.NewSignal(s.tintLevelOrMedium())
			ui.Text(T("Cover Tint")).Style(style.FontSize(12), style.TextColor(white.Alpha(0.60)))
			ui.Row().Style(style.Gap(6)).Children(func() {
				for _, m := range []struct{ level, label string }{
					{"off", T("Off")}, {"weak", T("Weak")}, {"medium", T("Medium")}, {"strong", T("Strong")},
				} {
					level, label := m.level, m.label
					btn := choiceGlass(ui.ButtonBase(), 8, func() bool { return tint.Get() == level }).Key("wall-tint-"+level).Style(style.Grow(1), style.Height(30), style.Radius(8)).FocusRing(false)
					btn.Style(style.Background(func() style.Color {
						if tint.Get() == level {
							return pal.accent.Alpha(0.22)
						}
						return white.Alpha(0.06)
					}), style.BorderWidth(1), style.BorderColor(func() style.Color {
						if tint.Get() == level {
							return pal.accent.Alpha(0.55)
						}
						return style.Transparent
					}))
					btn.Children(func() {
						ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(white.Alpha(0.90)), style.SingleLine(true))
					})
					btn.OnClick(func() {
						tint.Set(level)
						s.WallTintLevel = level
						s.save()
						bump(ws.tick)
					})
				}
			})
			// 视角：四档吸附滑杆，右边保留远 / 默认 / 近三个快捷。
			v := ui.NewSignal(float64(wallScaleIndex(s.wallScaleOf())))
			ui.Row().Style(style.Align(style.Center)).Children(func() {
				ui.Text(T("View")).Style(style.FontSize(12), style.TextColor(white.Alpha(0.60)))
				ui.Spacer()
				ui.Text(func() string { return fmt.Sprintf("%d%%", int(math.Round(wallScaleSteps[int(v.Get())]*100))) }).Style(style.FontSize(11.5), style.FontFeatures("tnum"), style.TextColor(white.Alpha(0.70)))
				for _, m := range []struct {
					label string
					scale float64
				}{{T("Far"), 0.75}, {T("Default"), 1}, {T("Near"), 1.25}} {
					m := m
					btn := ui.ButtonBase().Key(fmt.Sprintf("wall-preset-%v", m.scale)).Style(style.Padding(6, 9), style.Radius(7)).FocusRing(false)
					step := float64(wallScaleIndex(m.scale))
					choiceGlass(btn, 7, func() bool { return v.Get() == step })
					btn.Style(style.Background(func() style.Color {
						if v.Get() == step {
							return white.Alpha(0.18)
						}
						return style.Transparent
					}))
					btn.Children(func() {
						ui.Text(m.label).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(white.Alpha(0.85)))
					})
					btn.OnClick(func() {
						v.Set(step)
					})
				}
			})

			slider := ui.SliderBase(v, 0, float64(len(wallScaleSteps)-1), ui.SliderOptions{Step: 1}).Key("wall-zoom").
				Style(style.Height(26)).FocusRing(false).Label(T("View"))
			var held glassTween
			slider.Draw(func(p *ui.Painter, r ui.Rect) {
				y := r.Y + r.H/2
				x0, x1 := r.X+10, r.X+r.W-10
				idx := min(max(int(math.Round(v.Peek())), 0), len(wallScaleSteps)-1)
				kx := x0 + (x1-x0)*float32(idx)/float32(len(wallScaleSteps)-1)
				p.Fill(ui.Rect{X: x0, Y: y - 2, W: x1 - x0, H: 4}, white.Alpha(0.14), 2)
				p.Fill(ui.Rect{X: x0, Y: y - 2, W: kx - x0, H: 4}, pal.accent, 2)
				for i := range wallScaleSteps {
					tx := x0 + (x1-x0)*float32(i)/float32(len(wallScaleSteps)-1)
					p.Fill(ui.Rect{X: tx - 2, Y: y - 2, W: 4, H: 4}, white.Alpha(0.40), 2)
				}
				if k := held.step(p, p.Pressed(), 140*time.Millisecond); controlGlass(p) && k > 0 && r.W > 0 {
					drawSliderLens(p, r, (kx-r.X)/r.W, k, 0, pal.accent, true)
				} else {
					p.Fill(ui.Rect{X: kx - 7, Y: y - 7, W: 14, H: 14}, pal.accent, 7)
				}
			})
			ui.Watch(v.Get, func(value, _ float64) {
				slider.Repaint()
				// 墙静止时可能很久没绘制，缩放要从操作这一刻开始计时。
				ws.now = c.Now()
				a.wallSetScale(wallScaleSteps[min(max(int(math.Round(value)), 0), len(wallScaleSteps)-1)])
			})
			ui.Text(T("Pull back to see more covers at once, pull in to make them bigger")).
				Style(style.FontSize(11), style.TextColor(white.Alpha(0.42)))
			// 左边统一排标题，右边开关只提供读屏名称。
			row := func(label string, sw func()) {
				ui.Row().Style(style.Height(26), style.Align(style.Center)).Children(func() {
					ui.Text(label).Style(style.FontSize(12), style.TextColor(white.Alpha(0.85)))
					ui.Spacer()
					sw()
				})
			}
			row(T("Lights Out"), func() {
				switchSetting(&s.WallLightsOut, "", func() {
					s.save()
					bump(ws.tick)
				}).Label(T("Lights Out")).Key("wall-lights-out")
			})
			index := ui.NewSignal(!s.WallIndexOff)
			row(T("Show Numbers"), func() {
				glassSwitch(index, "").Label(T("Show Numbers")).Key("wall-index").OnChange(func() {
					s.WallIndexOff = !index.Peek()
					s.save()
					bump(ws.tick)
				})
			})
			translation := ui.NewSignal(!s.WallTranslationOff)
			row(T("Show Lyrics Translation"), func() {
				glassSwitch(translation, "").Label(T("Show Lyrics Translation")).Key("wall-translation").OnChange(func() {
					s.WallTranslationOff = !translation.Peek()
					s.save()
					bump(ws.tick)
				})
			})
			follow := ui.NewSignal(!s.WallFollowOff)
			row(T("Follow the Song"), func() {
				glassSwitch(follow, "").Label(T("Follow the Song")).Key("wall-follow").OnChange(func() {
					s.WallFollowOff = !follow.Peek()
					s.save()
					bump(ws.tick)
				})
			})
		})
	})
}

// wallCoverPixels is how wide a wall cover is fetched: about twice its
// size, for the display's density, in the steps sources serve. A far
// view fetches smaller covers than a near one, and the card fetches a
// large one of its own, so a long queue fills in without pulling full
// covers for every cell.
func wallCoverPixels(size float32) int {
	switch {
	case size <= 160:
		return 240
	case size <= 320:
		return 400
	}
	return 600
}

// wallCover 铺满父元素。墙每帧按镜头重建卡片，不挂淡入动画，避免元素
// 身份变化让封面停在透明的第一帧。
func wallCover(bmp *ui.Bitmap, radius float32) {
	if bmp == nil {
		return
	}
	ui.Image(bmp).Fit(ui.Cover).Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius))
}

// smoothstep goes from 0 at a to 1 at b, easing in and out.
func smoothstep(a, b, t float32) float32 {
	t = clamp01((t - a) / (b - a))
	return t * t * (3 - 2*t)
}

// wallRect 是墙面上的矩形。
type wallRect struct{ X, Y, W, H float32 }

func (r wallRect) right() float32   { return r.X + r.W }
func (r wallRect) bottom() float32  { return r.Y + r.H }
func (r wallRect) centerX() float32 { return r.X + r.W/2 }
func (r wallRect) centerY() float32 { return r.Y + r.H/2 }

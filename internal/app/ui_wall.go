package app

import (
	"fmt"
	"math"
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
	cam  wallCamera
	last time.Time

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
	// followNow 是 Esc 从预览回到当前歌大卡的请求，在下一帧按实际格距执行。
	followNow bool
	// followAt 是回到当前播放的时刻：切歌或「下一首播放」后先等指针静置，
	// 一动就顺延；到点还没动才归位，不打断正在看的卡。
	followAt time.Time

	settingsOpen bool
	// settingsAt 是抽屉这次打开或关闭的开始时刻；滑入和滑出各 220ms。
	settingsAt time.Time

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

// wallPitch 是墙的格距和缝：窗口越大格子越大，1200×800 用 80，1440×900
// 用 96；视角倍率再乘上去，0.5 到 1.25 四档。
func wallPitch(w, h float32, scale float64) (p, gap float32) {
	p = max(80, min(min(w/15, (h-300)/6.25), 96))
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

// cellsAt 是这一帧画在哪：正在重排的块取弹簧的中间值，其余用整格布局。
func (ws *wallState) cellsAt(bx, by int) [wallSlots]wallCellF {
	if an := ws.anims[wallBlock{bx, by}]; an != nil {
		cells, _ := an.cells(ws.now)
		return cells
	}
	return wallCellsF(wallBlockCells(bx, by, ws))
}

// startBlockAnim 让一块从 from 弹到当前布局；目标没变就撤掉旧动画。
// 同一块还在动时沿用当帧速度，改目标不跳也不顿。
func (ws *wallState) startBlockAnim(bx, by int, from [wallSlots]wallCellF) {
	to := wallCellsF(wallBlockCells(bx, by, ws))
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
	for by := pby - 1; by <= pby+1; by++ {
		for bx := pbx - 1; bx <= pbx+1; bx++ {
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
	pool := ws.viewGaps(camX, camY, viewW, viewH, p, gap)
	for len(ws.cells) < n {
		if len(pool) > 0 {
			ws.place(pool[0])
			pool = pool[1:]
			continue
		}
		// shortcut: 每首从视野中心重新找起，队列上万首时偏慢；到那时再改成
		// 从上一格接着往外找。
		ws.place(ws.nearGap(camX, camY, viewW, viewH, p, gap))
	}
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

// nearGap 是视野外最近的空槽：从视野中心那一块起一圈圈往外找，第一圈找得到
// 就在那一圈里挑最近的。视野里坐满、四周也坐满时继续往外，总能落到空处。
func (ws *wallState) nearGap(camX, camY float64, viewW, viewH, p, gap float32) wallRef {
	cx, cy := camX+float64(viewW)/2, camY+float64(viewH)/2
	bw, bh := float64(wallBlockW)*float64(p), float64(wallBlockH)*float64(p)
	bx0, by0 := int(math.Floor(cx/bw)), int(math.Floor(cy/bh))
	var best wallRef
	bestD := math.Inf(1)
	for r := 0; ; r++ {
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
					if d := dx*dx + dy*dy; d < bestD {
						best, bestD = ref, d
					}
				}
			}
		}
		if best.ok {
			return best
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
		return
	case n > ws.feedWant:
		// 上一批带回了能上墙的新歌，墙还在末尾，可以接着要。
	default:
		// 回包还没到，或者电台只有重复录音：等一会儿再试，不做空转。
		if now.Sub(ws.feedAt) < time.Minute {
			return
		}
	}
	if a.pl.FeedMore() {
		ws.feedAt, ws.feedWant = now, n
	}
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
	cells := wallReflowCells(wallTemplateOf(ref.bx, ref.by), wallMirrorOf(ref.bx, ref.by), ref.slot)
	target := wallCenterTarget(wallWorldF(ref.bx, ref.by, wallCellsF(cells)[ref.slot], p, gap), viewW, viewH)
	if animate {
		if was && (oldBX != ref.bx || oldBY != ref.by) {
			ws.startBlockAnim(oldBX, oldBY, fromOld)
		}
		if sameEntry {
			fromNew[ref.slot] = wallCellShift(fromOld[oldSlot], oldBX-ref.bx, oldBY-ref.by)
		}
		ws.startBlockAnim(ref.bx, ref.by, fromNew)
		ws.cam.animateTo(target)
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

// wallPane 用墙填满正在播放页签以下的区域。
func (a *app) wallPane(tr *music.Track, art *artwork, accent style.Color, w, h float32, pointerIn bool) {
	// 墙铺满整窗，顶部不再露出 Now Playing 的封面染色带；关闭条和页签
	// 在墙之后画，浮在墙上。
	a.wall(0, w, h)
	a.npClose(pointerIn, true)
	if tr != nil {
		a.npRise(reveal(npTabsRow(w), pointerIn), 0).Children(func() { a.paneTabs() })
	}
	// 页签下面一行是队列位置：第几首、共几首、后面还有几首。它浮在墙上，
	// 不占卡片的位置。位置按播放器的实际播放顺序，重排后也跟着变。
	top := topBar() + npTabsHeight + 2
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if b := a.wallBrowse; b != nil {
		// 浏览墙只报这份列表的名字和数量，不报播放队列的位置。
		label := b.title + " · " + i18n.Songs(len(b.tracks))
		ui.Row().Key("wall-count").Style(style.Position(style.Absolute), style.Top(top), style.Left(npSideX(w)), style.Height(22), style.Padding(0, 10), style.Radius(11), style.Background(style.RGBA(0, 0, 0, 0.35)), style.Align(style.Center)).Children(func() {
			ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(white.Alpha(0.62)), style.SingleLine(true))
		})
	} else if cur := a.pl.Current(); cur != nil && !a.wallState.bigOnScreen(w, h) {
		// 当前歌被拖出视口：胶囊变成回程入口，点一下回到它。
		label := Tf("Now playing: %s", cur.Name)
		b := ui.ButtonBase().Key("wall-now").Style(style.Position(style.Absolute), style.Top(top), style.Left(npSideX(w)), style.Height(22), style.Padding(0, 10), style.Radius(11), style.Background(style.RGBA(0, 0, 0, 0.35)), style.Align(style.Center)).FocusRing(false).Label(label)
		b.Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(a.wallState.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("●").Style(style.FontSize(8), style.TextColor(a.wallState.pal.accent))
				ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(white.Alpha(0.72)), style.SingleLine(true))
			})
		})
		// TODO(mygo 1.0): this handler changes a.wallState.followNow, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		b.OnClick(func() {
			a.wallState.followNow = true
		})
	} else if order, at := a.pl.PlayOrder(); at >= 0 && at < len(order) {
		n := len(order)
		label := Tf("%d of %d · %d to come", at+1, n, max(n-at-1, 0))
		ui.Row().Key("wall-count").Style(style.Position(style.Absolute), style.Top(top), style.Left(npSideX(w)), style.Height(22), style.Padding(0, 10), style.Radius(11), style.Background(style.RGBA(0, 0, 0, 0.35)), style.Align(style.Center)).Children(func() {
			ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(white.Alpha(0.62)), style.SingleLine(true))
		})
	}
	// 右下角三枚玻璃圆钮：回到正在播放、切歌时重排、墙设置。
	a.npRise(reveal(ui.Row().Key("wall-tools").Style(style.Position(style.Absolute), style.Bottom(24), style.Right(24), style.Gap(10), style.Align(style.Center)), pointerIn), 0).Children(func() {
		// 浏览墙没有「当前播放」可回，也不聊切歌重排。
		if a.wallBrowse == nil {
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … }) (left as it is: the if has an init, an else, or leaves the function)
			if b := a.wallToolButton("wall-locate", iconTarget, T("Back to Now Playing")); b.Clicked() {
				a.wallState.followNow = true
			}
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … }) (left as it is: the if has an init, an else, or leaves the function)
			if b := a.wallReshuffleButton(); b.Clicked() {
				on := !a.pl.ReshuffleOnSwitch()
				a.pl.SetReshuffleOnSwitch(on)
				a.settings.WallReshuffle = on
				a.settings.save()
			}
		}
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … }) (left as it is: the if has an init, an else, or leaves the function)
		if b := a.wallToolButton("wall-settings", iconSettings, T("Wall Settings")); b.Clicked() {
			a.wallToggleSettings()
		}
	})
	if a.wallState.settingsOpen || a.wallState.settingsClosing() {
		a.wallSettings(w)
	}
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
}

// wallToggleSettings 开或关设置抽屉，都从这一刻开始滑。
func (a *app) wallToggleSettings() {
	ws := &a.wallState
	ws.settingsOpen = !ws.settingsOpen
	ws.settingsAt = ws.now
}

// wallCloseSettings 关掉设置抽屉；已经关着时不动。
func (a *app) wallCloseSettings() {
	ws := &a.wallState
	if !ws.settingsOpen {
		return
	}
	ws.settingsOpen = false
	ws.settingsAt = ws.now
}

// settingsClosing 报告抽屉关掉后是否还在滑出：这 220ms 里仍要画，也要帧。
func (ws *wallState) settingsClosing() bool {
	return !ws.settingsOpen && !ws.settingsAt.IsZero() &&
		ws.now.Sub(ws.settingsAt) < 220*time.Millisecond
}

// wallToolButton 是墙右下角的玻璃圆钮，悬停略提亮。
func (a *app) wallToolButton(key string, icon *ui.SVG, label string) ui.Element {
	base := style.RGBA(8, 12, 16, 0.55)
	b := ui.ButtonBase().Key(key).Style(style.Width(42), style.Height(42), style.Radius(21), style.BorderWidth(1), style.BorderColor(white.Alpha(0.14)), style.Background(base), style.Align(style.Center), style.Justify(style.Center)).Label(label).FocusRing(false)
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	b.Style(style.Background(wallButtonFace(b, "face", base)))
	b.Children(func() {
		// TODO(mygo 1.0): .TextColor(a.wallState.pal.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon).Style(style.Width(19), style.Height(19), style.TextColor(a.wallState.pal.ink))
	})
	return b
}

// wallReshuffleButton 是右下角的「切歌时重排」开关：开启时用强调色填满，
// 一眼能看出墙会不会在手动切歌后换一批待播。
func (a *app) wallReshuffleButton() ui.Element {
	pal := a.wallState.pal
	on := a.pl.ReshuffleOnSwitch()
	base, ink := style.RGBA(8, 12, 16, 0.55), pal.ink
	if on {
		base, ink = pal.accent, pal.accentInk
	}
	b := ui.ButtonBase().Key("wall-reshuffle").Style(style.Width(42), style.Height(42), style.Radius(21), style.BorderWidth(1), style.BorderColor(white.Alpha(0.14)), style.Background(base), style.Align(style.Center), style.Justify(style.Center)).
		Label(T("Reshuffle on Song Change")).FocusRing(false)
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	b.Style(style.Background(wallButtonFace(b, "face", base)))
	b.Children(func() {
		// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconShuffle).Style(style.Width(19), style.Height(19), style.TextColor(ink))
	})
	return b
}

// wallScrollDelta 是滚轮推动镜头的量：上滚看上、下滚看下，Shift+滚轮
// 改为上滚看左、下滚看右，和系统的滚动方向一致。触控板本来就带横向
// 分量时保持原样，跟手。
func wallScrollDelta(ev ui.InputEvent) (dx, dy float32) {
	if ev.DX != 0 {
		return ev.DX, ev.DY
	}
	if ev.Mods&ui.Shift != 0 {
		return -ev.DY, 0
	}
	return 0, -ev.DY
}

// wall 是墙的渲染与输入：镜头推进、可见卡片、大卡和手势。
func (a *app) wall(y, w, h float32) {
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
	if ws.cam.moving() || len(ws.anims) > 0 {
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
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
		c.Invalidate()
	}
	a.wallBackdrop(y, w, h, pal)
	area := ui.Box().Key("wall").Style(style.Position(style.Absolute), style.Top(y), style.Left(0), style.Right(0), style.Bottom(0), style.Overflow(style.Clip))
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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
			c.Invalidate()
		}
	}
	p, gap := wallPitch(w, h, scale)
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
	// 墙上的顺序就是播放顺序：playing 是当前歌在墙上的下标。
	playing, playingID := -1, uint64(0)
	for i := range tiles {
		if tiles[i].playing {
			playing, playingID = i, tiles[i].id
			break
		}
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
			ws.expanded = false
			if playing >= 0 {
				a.wallExpand(ws.cellAt(playing), w, h, p, gap, playingID, false)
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
	// 到点且指针一直没动：回到当前播放。拖动中继续顺延，不让镜头从
	// 手里抢走卡片。
	if !ws.followAt.IsZero() {
		switch {
		case ws.drag != nil:
			ws.followAt = now.Add(wallFollowIdle)
		case now.Before(ws.followAt):
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(ws.followAt.Sub(now) + 10*time.Millisecond)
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
	// 先把落位跟到这一帧的卡：新歌按当前视野挑空槽，后面的空位判定和
	// 渲染都读这张表，镜头边界也跟着已坐的格子走。浏览墙同样要落位。
	ws.syncCells(n, ws.cam.x, ws.cam.y, w, h, p, gap)
	// 浏览墙不向电台续取：它只铺这一份列表。
	if a.wallBrowse == nil {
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
				c.Invalidate()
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
		c.Invalidate()
	}
	// 淡回 0 的悬停记录用完就清掉，别让地图一直涨。
	for ref, h := range ws.hovers {
		if h.to == 0 && now.Sub(h.start) >= 120*time.Millisecond {
			delete(ws.hovers, ref)
		}
	}

	// 悬停：指针下的卡片，拖动时不提亮。
	ws.hover = wallRef{}
	if !ws.cam.moving() && ws.drag == nil {
		// TODO(mygo 1.0): PointerPosition is gone: .OnPointerMove(func(x, y float32) { … }), or X and Y of .OnPointer's ui.PointerEvent
		if px, py, over := area.PointerPosition(); over {
			if ref := wallRefWorld(float64(px)+ws.cam.x, float64(py)+ws.cam.y, p, gap, ws); ref.ok {
				ws.hover = ref
				// TODO(mygo 1.0): .Cursor is an attribute now: put s.Cursor(…) in the element's Style, given a signal or a function of the state
				area.Style(style.Cursor(style.CursorPointer))
			}
		}
	}

	// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
	area.HandleInput(func(ev ui.InputEvent) bool {
		// 指针一动，「归位」就往后推：用户还在看或拖的时候不抢大卡。
		// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
		switch ev.Kind {
		case ui.InputPointerDown, ui.InputPointerMove, ui.InputScroll:
			if !ws.followAt.IsZero() {
				ws.followAt = ev.Time.Add(wallFollowIdle)
			}
		}
		switch ev.Kind {
		case ui.InputPointerDown:
			if ev.Button != 0 {
				return false
			}
			// 指针接管墙，键盘焦点不再显示。
			ws.focusSet = false
			// 大卡里的按钮和进度条自己收下按下；墙的手势让开，免得抢走点击。
			if ws.expanded {
				cells := ws.cellsAt(ws.expBX, ws.expBY)
				r := wallWorldF(ws.expBX, ws.expBY, cells[ws.expSlot], p, gap)
				sx, sy := float32(float64(r.X)-ws.cam.x), float32(float64(r.Y)-ws.cam.y)
				if ev.X >= sx && ev.X <= sx+r.W && ev.Y >= sy && ev.Y <= sy+r.H {
					return false
				}
			}
			ws.drag = &wallDrag{
				at: ui.Point{X: ev.X, Y: ev.Y}, cam: ws.cam.position(), time: ev.Time,
				last: ui.Point{X: ev.X, Y: ev.Y}, lastAt: ev.Time,
				down: wallRefWorld(float64(ev.X)+ws.cam.x, float64(ev.Y)+ws.cam.y, p, gap, ws),
			}
			return true
		case ui.InputPointerMove:
			d := ws.drag
			if d == nil {
				return false
			}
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
			d.last, d.lastAt = ui.Point{X: ev.X, Y: ev.Y}, ev.Time
			return true
		case ui.InputPointerUp:
			d := ws.drag
			ws.drag = nil
			if d == nil {
				return false
			}
			if ev.Canceled {
				return true
			}
			if d.dragging {
				// 松手前 80ms 的移动才带速度，停住再松手不甩。
				if ev.Time.Sub(d.lastAt) < 80*time.Millisecond {
					if span := ev.Time.Sub(d.lastAt).Seconds(); span > 1e-4 {
						ws.cam.flingFrom(
							float64(ev.X-d.last.X)/span,
							float64(ev.Y-d.last.Y)/span,
						)
					}
				}
				return true
			}
			if ev.Time.Sub(d.time) > 500*time.Millisecond {
				return true
			}
			// 用按下时的点与镜头找目标：镜头在按压期间继续走，也不会点错卡片。
			up := wallRefWorld(float64(d.at.X)+d.cam.X, float64(d.at.Y)+d.cam.Y, p, gap, ws)
			if up.ok && up == d.down {
				if !ws.expanded || up.bx != ws.expBX || up.by != ws.expBY || up.slot != ws.expSlot {
					if id := a.wallRefID(up); id != 0 {
						a.wallExpand(up, w, h, p, gap, id, animate)
					}
				}
			}
			return true
		case ui.InputScroll:
			// Ctrl+滚轮换视角档：上滚拉近、下滚拉远，不推动镜头。
			if ev.Mods&ui.Ctrl != 0 {
				a.wallZoomWheel(ev.DY, ev.X, ev.Y+y)
				return true
			}
			// 先撤掉镜头旧目标，否则下一帧弹簧会把刚滚走的墙拉回去。
			ws.cam.beginDrag()
			dx, dy := wallScrollDelta(ev)
			ws.cam.dragTo(wallPoint{X: ws.cam.x - float64(dx), Y: ws.cam.y - float64(dy)})
			return true
		}
		return false
	})

	// 只构建与视口相交的块，四周多留两个格距，拖动时不露边。
	bw, bh := float64(wallBlockW)*float64(p), float64(wallBlockH)*float64(p)
	ov := 2 * float64(p)
	bx0 := int(math.Floor((ws.cam.x - ov) / bw))
	bx1 := int(math.Floor((ws.cam.x + float64(w) + ov) / bw))
	by0 := int(math.Floor((ws.cam.y - ov) / bh))
	by1 := int(math.Floor((ws.cam.y + float64(h) + ov) / bh))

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
		for by := by0; by <= by1; by++ {
			for bx := bx0; bx <= bx1; bx++ {
				cells := ws.cellsAt(bx, by)
				target := wallBlockCells(bx, by, ws)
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
						big.final = wallWorldF(bx, by, wallCellsF(target)[s], p, gap)
						big.playing = tile.playing
						big.lyricAlpha = lyricAlpha
						big.radius = wallRadius(cell, p)
						big.alpha = ws.cardFade()
						big.show = true
						continue
					}
					hvTarget := float32(0)
					if ref == ws.hover {
						hvTarget = 1
					}
					hv, hvMoving := ws.hoverProgress(ref, hvTarget)
					if hvMoving {
						c.Invalidate()
					}
					a.wallPoster(tile.tr, tile.pos, ref, r, target[s], tile.playing,
						ws.focusSet && ref == ws.focus, hv, wallRadius(cell, p), ws.posterDimMul(ref), tile.id)
				}
			}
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

// hoverProgress 把一张普通卡的提亮推向 target，120ms 缓出；指针中途离开
// 时从当前值继续淡回，不会跳。返回当前进度和是否还要下一帧。
func (ws *wallState) hoverProgress(ref wallRef, target float32) (float32, bool) {
	h, ok := ws.hovers[ref]
	if !ok && target == 0 {
		return 0, false
	}
	value := func(h wallHover) float32 {
		return h.from + (h.to-h.from)*wallEaseOut(float32(ws.now.Sub(h.start).Seconds()/0.12))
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
	if ws.hovers == nil {
		ws.hovers = map[wallRef]wallHover{}
	}
	ws.hovers[ref] = wallHover{from: from, to: target, start: ws.now}
	return from, from != target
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
	ws.cam.snapTo(wallPoint{})
}

// browseWall 以墙浏览一份列表：搜索结果、推荐等。点歌前不改变播放。
func (a *app) browseWall(title string, tracks []music.Track) {
	if len(tracks) == 0 {
		return
	}
	a.wallBrowse = &wallBrowse{title: title, tracks: tracks}
	a.wallReset()
	a.nowPlaying, a.npPane = true, paneWall
}

// wallBrowseButton 是「以墙浏览」入口：把一份列表铺到墙上。
func (a *app) wallBrowseButton(title string, tracks []music.Track) ui.Element {
	p := a.pal
	// TODO(mygo 1.0): .Background(p.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Key("browse-wall").Style(style.Direction(style.Horizontal), style.Gap(7), style.Padding(7, 12), style.Radius(9), style.Background(p.hover), style.Align(style.Center)).FocusRing(false).Label(T("Browse as Wall"))
	b.Children(func() {
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconWall).Style(style.Width(15), style.Height(15), style.TextColor(p.muted))
		// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Browse as Wall")).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true))
	})
	return b
}

// wallPosterScrim 和 wallPreviewScrim 是底部压暗：普通卡从四成高度开始，
// 预览大卡从四成二开始，越往下越暗，文字压在任何封面上都读得清。
var (
	wallPosterScrim = []ui.GradientStop{
		{Color: style.Transparent, At: 0.40},
		{Color: style.RGBA(0, 0, 0, 0.10), At: 0.60},
		{Color: style.RGBA(0, 0, 0, 0.42), At: 0.80},
		{Color: style.RGBA(0, 0, 0, 0.82), At: 1},
	}
	wallPreviewScrim = []ui.GradientStop{
		{Color: style.Transparent, At: 0.42},
		{Color: style.RGBA(0, 0, 0, 0.24), At: 0.72},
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
	// TODO(mygo 1.0): .Left(r.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Top(r.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Size(r.W) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(…), s.Height(…), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Key(fmt.Sprintf("wall-empty-%d-%d-%d", ref.bx, ref.by, ref.slot)).
		Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y), style.Width(r.W), style.Height(r.H), style.Radius(radius), style.Background(white.Alpha(0.045)), style.BorderWidth(1), style.BorderColor(white.Alpha(0.06))).PassThrough(true)
}

// wallPoster 是墙上的一张普通封面：图、压暗、序号、底部歌名和歌手。
// radius 由调用方按动画中的格子算，重排时圆角跟着连续变化；dimMul 是
// 旧卡退出展开后遮罩的进场系数；hover 是 0..1 的悬停提亮进度；pos 是
// 播放顺序里的位置，序号按它显示；entry 是这一格的队列项身份。
func (a *app) wallPoster(tr *music.Track, pos int, ref wallRef, r wallRect, cell wallCell, playing, focused bool, hover, radius, dimMul float32, entry uint64) {
	short := min(cell.W, cell.H)
	pad, titleSize, artistSize := float32(12), float32(15), float32(12)
	titleLH, artistLH := float32(1.33), float32(1.33)
	badgeTop, badgeH, badgeR, badgeSize, badgeMin := float32(10), float32(22), float32(7), float32(11), float32(32)
	if short >= 3 {
		pad, titleSize, artistSize = 16, 20, 14
		titleLH, artistLH = 1.3, 1.43
		badgeTop, badgeH, badgeR, badgeSize, badgeMin = 12, 24, 8, 12, 34
	}
	key := fmt.Sprintf("wall-%d-%d-%d", ref.bx, ref.by, ref.slot)
	pal := a.wallState.pal
	// TODO(mygo 1.0): .Left(r.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Top(r.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Size(r.W) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(…), s.Height(…), or the style s.Dynamic(func() s.Attr {…})
	card := ui.Box().Key(key).Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y), style.Width(r.W), style.Height(r.H), style.Radius(radius)).
		Label(tr.Name).ContextMenu(a.wallSongItems(tr, entry))
	card.Children(func() {
		px := wallCoverPixels(max(r.W, r.H))
		wallCover(bitmap(a.art.get(sized(tr.Album.ImageURL, px), false)), radius)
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
			// TODO(mygo 1.0): .Background(overlay.Alpha(dim)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius), style.Background(overlay.Alpha(dim))).PassThrough(true)
		}
		wallScrim(radius, wallPosterScrim)
		ui.Column().Key("caption").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Padding(pad), style.Gap(4)).
			PassThrough(true).Children(func() {
			nameColor := white.Alpha(0.96)
			artistColor := pal.sub
			if tr.Unavailable {
				nameColor, artistColor = white.Alpha(0.55), white.Alpha(0.40)
			}
			ui.Text(tr.Name).Style(style.FontSize(titleSize), style.LineHeight(titleLH), style.FontWeight(700), style.TextColor(nameColor), style.MaxLines(1), style.SingleLine(true))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if names := tr.ArtistNames(); names != "" {
				// TODO(mygo 1.0): .TextColor(artistColor) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(names).Style(style.FontSize(artistSize), style.LineHeight(artistLH), style.FontWeight(500), style.TextColor(artistColor), style.MaxLines(1), style.SingleLine(true))
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !a.settings.WallIndexOff {
			// TODO(mygo 1.0): .Background(pal.chip.Alpha(0.8)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Key("badge").Style(style.Position(style.Absolute), style.Top(badgeTop), style.Left(badgeTop), style.Height(badgeH), style.MinWidth(badgeMin), style.Padding(0, 8), style.Radius(badgeR), style.Background(pal.chip.Alpha(0.8)), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(pal.chipInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Textf("%02d", pos+1).Style(style.FontSize(badgeSize), style.FontWeight(700), style.TextColor(pal.chipInk))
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
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius), style.BorderWidth(1), style.BorderColor(white.Alpha(0.35*hover))).PassThrough(true)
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
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !a.pl.Playing() {
			// TODO(mygo 1.0): .TextColor(pal.chipInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconPause).Style(style.Width(12), style.Height(12), style.TextColor(pal.chipInk))
			return
		}
		for range 3 {
			// TODO(mygo 1.0): .Background(pal.chipInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(2), style.Height(8), style.Radius(1), style.Background(pal.chipInk))
		}
	})
}

// wallButtonFace 是按钮底色：悬停提亮 8%，按下压暗 8%，100ms 过渡，
// 和 MyMusic 大卡按钮的反馈一致。
func wallButtonFace(b ui.Element, key string, base style.Color) style.Color {
	target := float32(0)
	if b.Pressed() {
		target = -1
	} else if b.Hovered() {
		target = 1
	}
	face := b.AnimateTo(key, target, ui.Animation{Duration: 100 * time.Millisecond})
	switch {
	case face < 0:
		return base.Mix(style.RGBA(0, 0, 0, 1), -face*0.08)
	case face > 0:
		return base.Mix(white, face*0.08)
	}
	return base
}

// wallBigCard 是墙里展开的 6×6 大卡：正在播的带歌词、进度和播控，别的
// 歌是预览，点卡内播放才切歌。r 是这一刻的矩形，final 是落定后的矩形：
// 内容按 final 排版再等比缩进 r（宽高取较小比例），展开途中文字不折行。
// lyricAlpha 是歌词自己的淡入进度，卡框落定后才从 0 开始。
func (a *app) wallBigCard(tr *music.Track, pos int, entry uint64, ref wallRef, r, final wallRect, playing bool, lyricAlpha, radius, alpha float32) {
	pl := a.pl
	pad, titleSize, artistSize := float32(24), float32(46), float32(18)
	if final.W >= 520 {
		pad, titleSize, artistSize = 28, 56, 20
	}
	key := fmt.Sprintf("wall-card-%d-%d-%d", ref.bx, ref.by, ref.slot)
	pal := a.wallState.pal
	// 大卡外描边向内 2 DIP：正在播放全亮，预览同色 85%。
	edge := pal.accent
	if !playing {
		edge = edge.Alpha(0.85)
	}
	// TODO(mygo 1.0): .Left(r.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Top(r.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Size(r.W) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(…), s.Height(…), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(edge) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
	card := ui.Box().Key(key).Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y), style.Width(r.W), style.Height(r.H), style.Radius(radius), style.Overflow(style.Clip), style.BorderWidth(2), style.BorderColor(edge), style.Shadow(style.BoxShadow{X: 0, Y: 16, Blur: 40, Spread: -8, Color: style.RGBA(0, 0, 0, 0.48)})).Label(tr.Name)

	card.Children(func() {
		bmp := bitmap(a.art.get(sized(tr.Album.ImageURL, 600), false))
		if bmp == nil {
			// 大图还没取回来时先用小档垫底，扩张途中不闪空。
			for _, px := range []int{400, 240} {
				if bmp = bitmap(a.art.get(sized(tr.Album.ImageURL, px), false)); bmp != nil {
					break
				}
			}
		}
		if playing {
			// 有歌词才虚化封面（12 DIP、1.06 倍）并压到 62%；没歌词保持
			// 清晰封面、只盖 34%，歌名和控件照样读得清。
			lines, _ := pl.Lyrics()
			cover := float32(0.34)
			if len(lines) > 0 {
				cover = 0.62
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if bmp != nil {
				img := ui.Image(bmp).
					Fit(ui.Cover).Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius))
				if len(lines) > 0 {
					// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
					img.Scale(1.06, 1.06).Blur(12)
				}
			} else {
				// TODO(mygo 1.0): .Background(pal.chip) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius), style.Background(pal.chip)).PassThrough(true)
			}
			// TODO(mygo 1.0): .Background(pal.bg.Alpha(cover)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius), style.Background(pal.bg.Alpha(cover))).PassThrough(true)
		} else {
			// 预览卡封面保持清晰，只用底部渐变托住文字。
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if bmp == nil {
				// TODO(mygo 1.0): .Background(pal.chip) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
		// TODO(mygo 1.0): .Size(final.W) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(…), s.Height(…), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): a transform's origin is an attribute in 1.0 (s.Origin(x, y), fractions of the box, its center when not set)
		content := ui.Box().Key("wall-card-content").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(final.W), style.Height(final.H), style.Opacity(alpha)).TransformOrigin(0, 0).Scale(k, k)
		content.Children(func() {
			// 从下方 12 DIP 升到位，和淡入同一条弹簧。
			inner := ui.Box().Key("wall-card-settle").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0)).
				Translate(0, 12*(1-alpha))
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
	// TODO(mygo 1.0): .Background(a.wallState.pal.chip.Alpha(0.86)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Position(style.Absolute), style.Left(pad), style.Top(pad), style.Height(capH), style.Padding(0, 12), style.Radius(capRadius), style.Background(a.wallState.pal.chip.Alpha(0.86)), style.Align(style.Center)).Children(func() {
		label := fmt.Sprintf("%02d", pos+1)
		if src := a.wallSourceName(tr); src != "" {
			label = Tf("Track %d · %s", pos+1, src)
		}
		// TODO(mygo 1.0): .TextColor(a.wallState.pal.chipInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(style.FontSize(capSize), style.FontWeight(600), style.TextColor(a.wallState.pal.chipInk), style.SingleLine(true))
	})
	ui.Column().Style(style.Position(style.Absolute), style.Left(pad), style.Right(pad), style.Bottom(pad)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.wallState.pal.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr.Name).Style(style.FontSize(titleSize), style.LineHeight(titleLH), style.FontWeight(750), style.TextColor(a.wallState.pal.ink), style.MaxLines(1), style.SingleLine(true))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if names := tr.ArtistNames(); names != "" {
			// TODO(mygo 1.0): .TextColor(a.wallState.pal.sub) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(names).Style(style.FontSize(artistSize), style.LineHeight(arLH), style.FontWeight(500), style.TextColor(a.wallState.pal.sub), style.MaxLines(1), style.SingleLine(true), style.Margin(6, 0, 0, 0))
		}
		ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Margin(20, 0, 0, 0)).Children(func() {
			pal := a.wallState.pal
			// TODO(mygo 1.0): .Background(pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			play := ui.ButtonBase().Key("wall-card-play").Style(style.Width(playW), style.Height(h), style.Radius(h/2), style.Background(pal.accent), style.Align(style.Center), style.Justify(style.Center)).Label(T("Play")).FocusRing(false)
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			play.Style(style.Background(wallButtonFace(play, "face", pal.accent)))
			play.Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					// TODO(mygo 1.0): .TextColor(pal.accentInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(iconPlay).Style(style.Width(20), style.Height(20), style.TextColor(pal.accentInk))
					// TODO(mygo 1.0): .TextColor(pal.accentInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(T("Play")).Style(style.FontSize(btnText), style.FontWeight(600), style.TextColor(pal.accentInk))
				})
			})
			// TODO(mygo 1.0): this handler changes a.toast, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			play.OnClick(func() {
				a.wallPlayID(entry)
				a.toast = Tf("Playing %s", tr.Name)
			})
			// TODO(mygo 1.0): .Background(pal.deep) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			next := ui.ButtonBase().Key("wall-card-next").Style(style.Width(nextW), style.Height(h), style.Radius(h/2), style.Background(pal.deep), style.Align(style.Center), style.Justify(style.Center)).Label(T("Play Next")).FocusRing(false)
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			next.Style(style.Background(wallButtonFace(next, "face", pal.deep)))
			next.Children(func() {
				// TODO(mygo 1.0): .TextColor(pal.deepInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Play Next")).Style(style.FontSize(btnText), style.FontWeight(600), style.TextColor(pal.deepInk))
			})
			// TODO(mygo 1.0): this handler changes a.wallState.followAt, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			next.OnClick(func() {
				pl.PlayNext(*tr)
				// 选完下一首不立刻换卡：指针静置一会儿再回到当前播放，
				// 期间一动就顺延。
				a.wallState.followAt = a.wallState.now.Add(wallFollowIdle)
				a.toast = Tf("Queued %s to play next", tr.Name)
			})
			// TODO(mygo 1.0): .Background(pal.chip.Alpha(0.9)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			more := ui.ButtonBase().Key("wall-card-more").Style(style.Width(moreW), style.Height(h), style.Radius(h/2), style.Background(pal.chip.Alpha(0.9)), style.Align(style.Center), style.Justify(style.Center)).Label(T("More")).FocusRing(false)
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			more.Style(style.Background(wallButtonFace(more, "face", pal.chip.Alpha(0.9))))
			more.Children(func() {
				// TODO(mygo 1.0): .TextColor(pal.chipInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
	c := ui.Current()
	pl := a.pl
	large := r.W >= 520
	state := T("Now Playing")
	if !pl.Playing() {
		state = T("Paused")
	}
	// 字号分两档：6 格卡一档，1440 档的大卡再大一档。行高按字号倍数写，
	// 对应 MyMusic 的绝对行高。
	capH, capRadius, capSize := float32(28), float32(8), float32(12)
	idSize, idLH, arSize, arLH := float32(20), float32(1.4), float32(14), float32(1.57)
	titleGap := float32(16)
	lyricTop, lyricH := float32(150), float32(160)
	curSize, curLH, trSize, trLH, nextSize, nextLH := float32(28), float32(1.29), float32(13), float32(1.54), float32(16), float32(1.38)
	nameSize, nameLH := float32(44), float32(1.23)
	timeSize, timeLH := float32(11), float32(1.45)
	if large {
		capH, capRadius, capSize = 32, 9, 14
		idSize, idLH, arSize, arLH = 22, 1.36, 16, 1.5
		titleGap = 18
		lyricTop, lyricH = 164, 232
		curSize, curLH, trSize, trLH, nextSize, nextLH = 34, 1.29, 16, 1.5, 20, 1.4
		nameSize, nameLH = 54, 1.19
		timeSize, timeLH = 12, 1.5
	}
	// 身份在顶部，和歌词、播控分开，暂停时位置不跳。
	pal := a.wallState.pal
	ui.Column().Style(style.Position(style.Absolute), style.Left(pad), style.Right(pad), style.Top(pad), style.Align(style.Start)).Children(func() {
		// TODO(mygo 1.0): .Background(pal.chip.Alpha(0.86)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Height(capH), style.Padding(0, 12), style.Radius(capRadius), style.Background(pal.chip.Alpha(0.86)), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(pal.chipInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf("%s · %02d", state, pos+1).Style(style.FontSize(capSize), style.FontWeight(600), style.TextColor(pal.chipInk), style.SingleLine(true))
		})
		// TODO(mygo 1.0): .TextColor(pal.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr.Name).Style(style.FontSize(idSize), style.LineHeight(idLH), style.FontWeight(700), style.TextColor(pal.ink), style.MaxLines(1), style.SingleLine(true), style.Margin(titleGap, 0, 0, 0))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if names := tr.ArtistNames(); names != "" {
			// TODO(mygo 1.0): .TextColor(pal.sub) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(names).Style(style.FontSize(arSize), style.LineHeight(arLH), style.TextColor(pal.sub), style.MaxLines(1), style.SingleLine(true), style.Margin(4, 0, 0, 0))
		}
	})

	// 歌词在中部固定区域垂直居中；换句时旧句 160ms 淡出、新句淡入。
	lines, _ := pl.Lyrics()
	lines = a.displayedLyrics(tr, lines)
	lyricPos := a.lyricPosition()
	cur := lyrics.Index(lines, lyricPos)
	// 预约下一句到点的刷新；首句还没到时 cur == -1，cur+1 正好指向它，
	// 墙静止也能到点开始显示，不用一直刷帧。
	if pl.Playing() && cur+1 < len(lines) {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(lines[cur+1].At - lyricPos + 20*time.Millisecond)
	}
	ws := &a.wallState
	swap := wallEaseOut(float32(ws.now.Sub(ws.lyricSwap).Seconds() / 0.16))
	// lyricGroup 画一句：当前句、译文和下一句作为一个整体淡入淡出。
	lyricGroup := func(index int, alpha, rise float32) {
		if index < 0 || index >= len(lines) || alpha <= 0 {
			return
		}
		// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
		ui.Column().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Height(lyricH), style.Justify(style.Center), style.Opacity(alpha)).Translate(0, rise).Children(func() {
			// TODO(mygo 1.0): .TextColor(pal.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(linesText(lines, index)).Lang(lyrics.Lang(lines)).Style(style.FontSize(curSize), style.LineHeight(curLH), style.FontWeight(700), style.TextColor(pal.ink), style.MaxLines(2))
			if text := lines[index].Translation; text != "" && !a.settings.WallTranslationOff && !a.settings.HidePlaybackTranslation {
				ui.Text(text).Lang(lyrics.Lang(lines)).Style(style.FontSize(trSize), style.LineHeight(trLH), style.TextColor(white.Alpha(0.62)), style.MaxLines(1), style.SingleLine(true), style.Margin(6, 0, 0, 0))
			}
			if index+1 < len(lines) {
				ui.Text(lines[index+1].Text).Lang(lyrics.Lang(lines)).Style(style.FontSize(nextSize), style.LineHeight(nextLH), style.TextColor(white.Alpha(0.42)), style.MaxLines(1), style.SingleLine(true), style.Margin(8, 0, 0, 0))
			}
		})
	}
	ui.Box().Key("wall-card-lyrics").Style(style.Position(style.Absolute), style.Left(pad), style.Right(pad), style.Top(lyricTop), style.Height(lyricH)).
		Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if cur < 0 {
				// 没有歌词时封面中央改用大歌名，卡里不空着。
				ui.Column().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Height(lyricH), style.Justify(style.Center)).Children(func() {
					// TODO(mygo 1.0): .TextColor(pal.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr.Name).Style(style.FontSize(nameSize), style.LineHeight(nameLH), style.FontWeight(700), style.TextColor(pal.ink), style.MaxLines(2))
				})
				return
			}
			if swap < 1 && ws.lyricPrev >= 0 {
				lyricGroup(ws.lyricPrev, lyricAlpha*(1-swap), 0)
			}
			lyricGroup(cur, lyricAlpha*swap, 12*(1-lyricAlpha))
		})

	// 进度、时间和播控在底部；时间用等宽数字，走动时不左右晃。
	shown := pl.Position()
	if a.npScrub.active || a.npScrub.held {
		shown = secs(a.npScrub.v)
	}
	left := max(pl.Duration()-shown, 0)
	side, main := float32(44), float32(56)
	if large {
		side, main = 48, 60
	}
	ui.Column().Style(style.Position(style.Absolute), style.Left(pad), style.Right(pad), style.Bottom(pad), style.Gap(8)).Children(func() {
		// TODO(mygo 1.0): scrubber no longer takes a context: give the key to the element it makes with .Key
		a.scrubber(&a.npScrub, white.Alpha(0.22), pal.accent, 12, pal.accent)
		ui.Row().Style(style.Justify(style.SpaceBetween)).Children(func() {
			ui.Text(clock(shown)).Style(style.FontSize(timeSize), style.LineHeight(timeLH), style.FontFeatures("tnum"), style.TextColor(white.Alpha(0.55)))
			ui.Text(clock(left)).Style(style.FontSize(timeSize), style.LineHeight(timeLH), style.FontFeatures("tnum"), style.TextColor(white.Alpha(0.55)))
		})
		ui.Row().Style(style.Gap(20), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			a.wallRoundButton("wall-card-prev", iconPrev, side, false, pl.Prev)
			a.wallPlayPause(main, pl)
			a.wallRoundButton("wall-card-next", iconNext, side, false, pl.Next)
			// TODO(mygo 1.0): .Background(pal.chip.Alpha(0.9)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			more := ui.ButtonBase().Key("wall-card-more").Style(style.Width(side), style.Height(side), style.Radius(side/2), style.Background(pal.chip.Alpha(0.9)), style.Align(style.Center), style.Justify(style.Center)).Label(T("More")).FocusRing(false)
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			more.Style(style.Background(wallButtonFace(more, "face", pal.chip.Alpha(0.9))))
			more.Children(func() {
				// TODO(mygo 1.0): .TextColor(pal.chipInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
	// TODO(mygo 1.0): .Background(pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Key("wall-card-toggle").Style(style.Width(size), style.Height(size), style.Radius(size/2), style.Background(pal.accent), style.Align(style.Center), style.Justify(style.Center)).Label(T("Play")).FocusRing(false)
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	b.Style(style.Background(wallButtonFace(b, "face", pal.accent)))
	b.Children(func() {
		icon := iconPlay
		ico := float32(24)
		if pl.Playing() {
			icon = iconPause
		}
		if size >= 60 {
			ico = 26
		}
		// TODO(mygo 1.0): .TextColor(pal.accentInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon).Style(style.Width(ico), style.Height(ico), style.TextColor(pal.accentInk))
	})
	b.OnClick(func() {
		pl.TogglePlay()
	})
}

// wallRoundButton 是当前卡两侧的深色圆形按钮。
func (a *app) wallRoundButton(key string, icon *ui.SVG, size float32, _ bool, act func()) {
	pal := a.wallState.pal
	// TODO(mygo 1.0): .Background(pal.chip.Alpha(0.9)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Key(key).Style(style.Width(size), style.Height(size), style.Radius(size/2), style.Background(pal.chip.Alpha(0.9)), style.Align(style.Center), style.Justify(style.Center)).Label(key).FocusRing(false)
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	b.Style(style.Background(wallButtonFace(b, "face", pal.chip.Alpha(0.9))))
	b.Children(func() {
		ico := float32(20)
		if size >= 48 {
			ico = 22
		}
		// TODO(mygo 1.0): .TextColor(pal.chipInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
func (a *app) wallSettings(w float32) {
	c := ui.Current()
	s, ws := &a.settings, &a.wallState
	pal := ws.pal
	// 抽屉从下方 36 DIP 升上来、关掉时沿原路滑下去，遮罩一起淡入淡出。
	k := float32(0)
	if !ws.settingsAt.IsZero() {
		k = wallEaseOut(float32(ws.now.Sub(ws.settingsAt).Seconds() / 0.22))
	}
	progress, closing := k, !ws.settingsOpen
	if closing {
		progress = 1 - k
	}
	if (closing && progress > 0) || (!closing && progress < 1) {
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
	ui.Overlay(func() {
		// TODO(mygo 1.0): .Background(style.RGBA(0, 0, 0, 0.40*progress)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		scrim := ui.Box().Key("wall-settings-scrim").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Background(style.RGBA(0, 0, 0, 0.40*progress))).
			OnClick(func() { a.wallCloseSettings() })
		// 滑出途中不再拦住指针，底下的封面墙马上能点。
		if closing {
			scrim.PassThrough()
		}
		width := min(float32(520), w-48)
		// TODO(mygo 1.0): .Left((w - width) / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
		panel := ui.Column().Key("wall-settings").Style(style.Position(style.Absolute), style.Left((w-width)/2), style.Bottom(24), style.Width(width), style.Padding(20), style.Gap(14), style.Radius(20), style.Background(style.Hex("#14181d")), style.BorderWidth(1), style.BorderColor(white.Alpha(0.10)), style.Shadow(style.BoxShadow{X: 0, Y: 24, Blur: 60, Spread: -16, Color: style.RGBA(0, 0, 0, 0.60)}), style.Opacity(progress)).Translate(0, 36*(1-progress))
		if closing {
			panel.PassThrough()
		}
		panel.Children(func() {
			ui.Column().Style(style.Gap(3)).Children(func() {
				// TODO(mygo 1.0): .TextColor(pal.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Wall Settings")).Style(style.FontSize(16), style.FontWeight(700), style.TextColor(pal.ink))
				ui.Text(T("Shared with the queue and playlist; only this device")).
					Style(style.FontSize(11.5), style.TextColor(white.Alpha(0.50)))
			})
			// 染色四档，和 MyMusic 一样默认中档。
			ui.Text(T("Cover Tint")).Style(style.FontSize(12), style.TextColor(white.Alpha(0.60)))
			ui.Row().Style(style.Gap(6)).Children(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for _, m := range []struct{ level, label string }{
					{"off", T("Off")}, {"weak", T("Weak")}, {"medium", T("Medium")}, {"strong", T("Strong")},
				} {
					level, label := m.level, m.label
					btn := ui.ButtonBase().Key("wall-tint-"+level).Style(style.Grow(1), style.Height(30), style.Radius(8)).FocusRing(false)
					if level == s.tintLevelOrMedium() {
						// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
						// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
						btn.Style(style.Background(pal.accent.Alpha(0.18))).Border(1, pal.accent.Alpha(0.55))
					} else {
						// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
						btn.Style(style.Background(white.Alpha(0.06)))
					}
					btn.Children(func() {
						ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(white.Alpha(0.90)), style.SingleLine(true))
					})
					// TODO(mygo 1.0): this handler changes s.WallTintLevel, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
					btn.OnClick(func() {
						s.WallTintLevel = level
						s.save()
					})
				}
			})
			// 视角：四档吸附滑杆，右边保留远 / 默认 / 近三个快捷。
			scale := s.wallScaleOf()
			ui.Row().Style(style.Align(style.Center)).Children(func() {
				ui.Text(T("View")).Style(style.FontSize(12), style.TextColor(white.Alpha(0.60)))
				ui.Spacer()
				ui.Textf("%d%%", int(math.Round(scale*100))).Style(style.FontSize(11.5), style.FontFeatures("tnum"), style.TextColor(white.Alpha(0.70)))
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for _, m := range []struct {
					label string
					scale float64
				}{{T("Far"), 0.75}, {T("Default"), 1}, {T("Near"), 1.25}} {
					m := m
					btn := ui.ButtonBase().Key(fmt.Sprintf("wall-preset-%v", m.scale)).Style(style.Padding(6, 9), style.Radius(7)).FocusRing(false)
					if s.wallScaleOf() == m.scale {
						// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
						btn.Style(style.Background(white.Alpha(0.18)))
					}
					btn.Children(func() {
						ui.Text(m.label).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(white.Alpha(0.85)))
					})
					btn.OnClick(func() {
						a.wallSetScale(m.scale)
					})
				}
			})
			v := float64(wallScaleIndex(scale))
			// TODO(mygo 1.0): ui.SliderBase takes a signal in 1.0, not a pointer: keep v in a *ui.Signal and pass it
			slider := ui.SliderBase(&v, 0, float64(len(wallScaleSteps)-1), ui.SliderOptions{Step: 1}).Key("wall-zoom").
				Style(style.Height(26)).FocusRing(false).Label(T("View"))
			slider.Draw(func(p *ui.Painter, r ui.Rect) {
				y := r.Y + r.H/2
				x0, x1 := r.X+10, r.X+r.W-10
				idx := min(max(int(math.Round(v)), 0), len(wallScaleSteps)-1)
				kx := x0 + (x1-x0)*float32(idx)/float32(len(wallScaleSteps)-1)
				p.Fill(ui.Rect{X: x0, Y: y - 2, W: x1 - x0, H: 4}, white.Alpha(0.14), 2)
				p.Fill(ui.Rect{X: x0, Y: y - 2, W: kx - x0, H: 4}, pal.accent, 2)
				for i := range wallScaleSteps {
					tx := x0 + (x1-x0)*float32(i)/float32(len(wallScaleSteps)-1)
					p.Fill(ui.Rect{X: tx - 2, Y: y - 2, W: 4, H: 4}, white.Alpha(0.40), 2)
				}
				p.Fill(ui.Rect{X: kx - 7, Y: y - 7, W: 14, H: 14}, pal.accent, 7)
			})
			if idx := min(max(int(math.Round(v)), 0), len(wallScaleSteps)-1); idx != wallScaleIndex(scale) {
				a.wallSetScale(wallScaleSteps[idx])
			}
			ui.Text(T("Pull back to see more covers at once, pull in to make them bigger")).
				Style(style.FontSize(11), style.TextColor(white.Alpha(0.42)))
			// Switch 的 Label 只是读屏标签，文字要另放一行左边。
			row := func(label string, sw func()) {
				ui.Row().Style(style.Height(26), style.Align(style.Center)).Children(func() {
					ui.Text(label).Style(style.FontSize(12), style.TextColor(white.Alpha(0.85)))
					ui.Spacer()
					sw()
				})
			}
			row(T("Lights Out"), func() {
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep s.WallLightsOut in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if ui.Switch(&s.WallLightsOut, T("Lights Out")).Key("wall-lights-out").Changed() {
					s.save()
				}
			})
			index := !s.WallIndexOff
			row(T("Show Numbers"), func() {
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep index in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if ui.Switch(&index, T("Show Numbers")).Key("wall-index").Changed() {
					s.WallIndexOff = !index
					s.save()
				}
			})
			translation := !s.WallTranslationOff
			row(T("Show Lyrics Translation"), func() {
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep translation in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if ui.Switch(&translation, T("Show Lyrics Translation")).Key("wall-translation").Changed() {
					s.WallTranslationOff = !translation
					s.save()
				}
			})
			follow := !s.WallFollowOff
			row(T("Follow the Song"), func() {
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep follow in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if ui.Switch(&follow, T("Follow the Song")).Key("wall-follow").Changed() {
					s.WallFollowOff = !follow
					s.save()
				}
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

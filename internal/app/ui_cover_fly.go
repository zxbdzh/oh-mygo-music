package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 封面飞行：首页的封面卡和详情页的头图是同一张封面。点卡片时，封面从卡片滑到头图的位置，
// 正文照旧短切换，落地后头图接手；返回时只有原卡还在视野里才反向收回。
// 从侧栏进入、没有图片、页面还没加载好、途中又切页和精简动效都退回短切换。

var coverFlyEase = ui.Animation{Duration: 300 * time.Millisecond, Ease: ui.EaseOut}

// coverFlight 是一次飞行的两端，矩形都是窗口坐标。
type coverFlight struct {
	url     string     // 正在飞的封面图；空表示没有飞行
	route   route      // 卡片打开的页面
	home    route      // 卡片所在的页面
	pending route      // 飞行正要切过去的页面；别的导航会打断飞行
	card    ui.Element // 卡片上的封面；飞回时由重建后的页面登记
	header  ui.Element // 详情页头图；页面每次重建都会登记
	from    ui.Rect    // 起点：去程是卡片上的封面，回程是头图
	radius  float32    // 头图的圆角
	back    bool       // 正在飞回卡片
}

// flySame 报告两次导航是否去同一个页面：open 会补上音源，src 不参与比较。
func flySame(a, b route) bool { return a.page == b.page && a.id == b.id }

// flyFlying 报告是否有一张封面正在飞；浮层和头图的透明度都跟着它。
func (a *app) flyFlying() bool {
	ensureSignal(&a.flyRev).Get()
	f := &a.fly
	return f.url != "" && a.flyK != nil && a.flyK.Get() < 1
}

// flyVisible 报告矩形是否完整落在正文区域里、没被顶栏盖住。
func (a *app) flyVisible(r ui.Rect) bool {
	body := a.flyBody.Bounds()
	if body.W <= 0 || r.W <= 0 {
		return false
	}
	return r.X >= body.X && r.X+r.W <= body.X+body.W && r.Y >= body.Y+a.flyTop && r.Y+r.H <= body.Y+body.H
}

// flyFrom 让 art 这张卡片封面飞向它打开的页面；ready 是那个页面马上能画出头图。
func (a *app) flyFrom(art ui.Element, url string, r route, ready bool) {
	a.flyEnd()
	if !ready || url == "" || !a.motionOK || a.flyK == nil || flySame(r, a.route) {
		return
	}
	from := art.Bounds()
	if !a.flyVisible(from) {
		return
	}
	f := &a.fly
	f.url, f.route, f.home, f.pending, f.card, f.from, f.back = url, r, a.route, r, art, from, false
	a.flyK.Jump(0)
	a.flyK.Set(1)
	bump(ensureSignal(&a.flyRev))
}

// flyBack 让头图飞回卡片：只有从卡片进来、这次返回正好回到卡片所在的页面才飞。
func (a *app) flyBack(r route) {
	f := &a.fly
	if f.url == "" || f.back {
		return
	}
	from := f.header.Bounds()
	if !flySame(f.home, r) || !a.motionOK || a.flyK == nil || !a.flyVisible(from) || !a.flyVisible(f.from) {
		a.flyEnd()
		return
	}
	f.from, f.back, f.card, f.pending = from, true, ui.Element{}, r
	a.flyK.Jump(0)
	a.flyK.Set(1)
	bump(ensureSignal(&a.flyRev))
}

// flyEnd 结束飞行：浮层撤掉，头图恢复显示。
func (a *app) flyEnd() {
	if a.fly.url == "" {
		return
	}
	a.fly = coverFlight{}
	bump(ensureSignal(&a.flyRev))
}

// flyLeave 在切页时调用：只有飞行自己要去的那次导航不算打断。
func (a *app) flyLeave(r route) {
	if flySame(a.fly.pending, r) {
		a.fly.pending = route{}
		return
	}
	a.flyEnd()
}

// flyCard 登记页面重建后的那张卡片封面；只有封面正要飞回它时才记，
// 飞行期间它不画自己，由浮层代替。
func (a *app) flyCard(art ui.Element, r route, url string) {
	f := &a.fly
	if f.url != "" && f.back && f.route == r && f.url == url {
		f.card = art
		art.Style(s.Opacity(func() float32 {
			if a.flyFlying() {
				return 0
			}
			return 1
		}))
	}
}

// flyHeader 登记详情页头图；飞行期间它保持透明，由浮层代画。
func (a *app) flyHeader(header ui.Element, url string, radius float32) {
	f := &a.fly
	if f.url == "" || f.back || f.url != url {
		return
	}
	f.header, f.radius = header, radius
	header.Style(s.Opacity(func() float32 {
		if a.flyFlying() {
			return 0
		}
		return 1
	}))
}

// coverFlightView 画正在飞的那张封面：盒子摆在起点，位姿在绘制时把它移向终点，落地后撤掉。
// 位置不能写成样式函数：它在页面布局之前求值，那时新页面的头图还没有坐标。
func (a *app) coverFlightView() {
	f := &a.fly
	ui.Show(a.flyFlying, func() {
		from := f.from
		ui.Box().Label("cover-flight").Style(
			s.Position(s.Absolute),
			s.Left(from.X), s.Top(from.Y), s.Width(from.W), s.Height(from.H),
			s.Radius(8),
			s.Shadow(s.BoxShadow{Y: 6, Blur: 16, Spread: -4, Color: a.pal.cardShade}),
			ui.LivePose(func() s.Transform {
				// 先读进度：绑定靠它每帧重算，终点还没坐标时也不能跳过。
				k := a.flyK.Get()
				to := f.header.Bounds()
				if f.back {
					to = f.card.Bounds()
				}
				if from.W <= 0 || !a.flyVisible(to) {
					return s.Transform{Scale: 1}
				}
				return s.Transform{
					X: (to.X - from.X) * k, Y: (to.Y - from.Y) * k,
					Scale: lerp(1, to.W/from.W, k), OriginX: s.Frac(0), OriginY: s.Frac(0),
				}
			}),
		).Children(func() { a.coverFillWith(f.url, 600, 8, iconNote) })
	})
}

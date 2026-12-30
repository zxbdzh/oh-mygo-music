package app

import (
	"math"
	"slices"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
)

// 点击按线段距离取最近的边；不能按包住整条斜线的矩形拦截拖动。
func linkDistance(p, from, to ui.Point) float32 {
	dx, dy := to.X-from.X, to.Y-from.Y
	t := clamp01(((p.X-from.X)*dx + (p.Y-from.Y)*dy) / max(1, dx*dx+dy*dy))
	return float32(math.Hypot(float64(p.X-from.X-t*dx), float64(p.Y-from.Y-t*dy)))
}

func (a *app) collabCanvas(g *collabMap, state *ui.Signal[collabView], w, h float32, center func(string), pick func(creditPair), set func(collabView)) {
	p := a.pal
	var last map[string]ui.Point
	ui.DynamicOn(func() collabView { v := state.Get(); v.x, v.y, v.zoom = 0, 0, 0; return v }, func(view collabView) {
		neighbors := g.neighbors(view)
		works := g.works[view.kind]
		if len(neighbors) > 0 && len(works[view.pair]) == 0 {
			view.pair = partners(view.center, neighbors[0])
		}
		limit := min(len(neighbors), 9)
		if w < 480 || h < 320 {
			limit = min(limit, 6)
		}
		nodes := append([]string{view.center}, neighbors[:limit]...)
		// 从完整列表点到第十位以后的搭档也要看得见。
		for _, id := range []string{view.pair.left, view.pair.right} {
			if len(nodes) > 1 && id != "" && !slices.Contains(nodes, id) {
				nodes[len(nodes)-1] = id
			}
		}
		middle := ui.Point{X: w / 2, Y: h/2 - 10}
		positions := map[string]ui.Point{view.center: middle}
		size := min(76, max(36, min(w, h)*.152))
		for i, key := range nodes[1:] {
			angle := (float64(i)/float64(limit))*math.Pi*2 - .47
			positions[key] = ui.Point{X: middle.X + (w/2-size*.73-6)*float32(math.Cos(angle)), Y: middle.Y + (h/2-size*.6-23)*float32(math.Sin(angle))}
		}
		from := last
		last = positions
		// 换中心才播放一次过渡；选作品或首次打开时直接使用最终坐标。
		var fraction *ui.Animated
		if from != nil && from[view.center] != middle {
			fraction = ui.Keyframes([]ui.Keyframe{
				{Value: 0},
				{At: 320 * time.Millisecond, Value: 1, Ease: ui.EaseOut},
			})
		} else {
			fraction = ui.NewAnimated(1, ui.Animation{})
		}
		position := func(id string, v collabView, t float32) ui.Point {
			pt := positions[id]
			if t < 1 {
				start, ok := from[id]
				if !ok {
					start = middle
				}
				pt.X = start.X + (pt.X-start.X)*t
				pt.Y = start.Y + (pt.Y-start.Y)*t
			}
			return ui.Point{X: middle.X + (pt.X-middle.X)*v.zoom + v.x, Y: middle.Y + (pt.Y-middle.Y)*v.zoom + v.y}
		}
		var lines []creditPair
		for i, u := range nodes {
			for _, v := range nodes[i+1:] {
				if pair := partners(u, v); len(works[pair]) > 0 && pair != view.pair {
					lines = append(lines, pair)
				}
			}
		}
		if len(works[view.pair]) > 0 {
			lines = append(lines, view.pair)
		}
		plot := ui.Box().Key("collab-plot").Label(T("Collaborations")).Style(s.Width(w), s.Height(h), s.Overflow(s.Clip), s.Radius(12))
		var down, origin ui.Point
		var held, drag bool
		plot.OnPointer(func(ev ui.PointerEvent) {
			v := state.Peek()
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				held, drag = true, false
				down, origin = ui.Point{X: ev.X, Y: ev.Y}, ui.Point{X: v.x, Y: v.y}
			case ui.PointerMove:
				if !held {
					return
				}
				dx, dy := ev.X-down.X, ev.Y-down.Y
				if drag || dx*dx+dy*dy > 25 {
					drag = true
					v.x = max(-w/2, min(w/2, origin.X+dx))
					v.y = max(-h/2, min(h/2, origin.Y+dy))
					set(v)
				}
			case ui.PointerCancel:
				held = false
			case ui.PointerRelease:
				if !held {
					return
				}
				held = false
				if drag {
					return
				}
				best := float32(10)
				var found creditPair
				for _, e := range lines {
					dist := linkDistance(down, position(e.left, v, fraction.Peek()), position(e.right, v, fraction.Peek()))
					if dist <= best {
						best, found = dist, e
					}
				}
				if found.left != "" {
					pick(found)
				}
			}
		}).OnScroll(func(ev ui.ScrollEvent) bool {
			v := state.Peek()
			if ev.DY == 0 {
				return false
			}
			step := float32(.12)
			if ev.Precise {
				step = .03
			}
			if ev.DY > 0 {
				step = -step
			}
			v.zoom = max(.65, min(2.4, v.zoom+step))
			set(v)
			return true
		})
		plot.Draw(func(painter *ui.Painter, r ui.Rect) {
			v, t := state.Peek(), fraction.Peek()
			painter.Clip(r, 12, func() {
				for _, e := range lines {
					l, b := position(e.left, v, t), position(e.right, v, t)
					col := p.muted.Alpha(.42)
					thick := min(5, float32(.7)+float32(len(works[e]))*.63)
					if e == view.pair {
						col = p.accent
						thick = max(2.5, thick)
					}
					// 每帧都变的线用折线画，避免为整条线栅格化遮罩。端点与指针命中共用同一对坐标。
					painter.StrokePolyline([][2]float32{{r.X + l.X, r.Y + l.Y}, {r.X + b.X, r.Y + b.Y}}, thick, col)
				}
			})
		})
		ui.Effect(func() { state.Get(); fraction.Get(); plot.Repaint() })
		plot.Children(func() {
			if len(lines) > 0 {
				mid := func() ui.Point {
					v, t := state.Get(), fraction.Get()
					l, b := position(view.pair.left, v, t), position(view.pair.right, v, t)
					return ui.Point{X: (l.X + b.X) / 2, Y: (l.Y + b.Y) / 2}
				}
				ui.Text(i18n.Songs(len(works[view.pair]))).Style(s.Position(s.Absolute), s.Left(func() float32 { return mid().X - 24 }), s.Top(func() float32 { return mid().Y - 11 }), s.Padding(3, 8), s.Radius(12), s.Background(p.accent), s.TextColor(p.onAccent), s.FontSize(12), s.FontWeight(600)).IgnoreInput(true)
			}
			for i, id := range nodes {
				ar := g.people[id]
				diam := size
				if i == 0 {
					diam *= 1.52
				}
				chosen := view.pair.left == id || view.pair.right == id
				rim := p.hairline
				if chosen {
					rim = p.accent
				}
				if i == 0 {
					rim = p.text
				}
				button := ui.ButtonBase().Key(id).Label(Tf("Center on %s", ar.Name)).Tooltip(ar.Name).Style(
					s.Position(s.Absolute), s.Width(diam), s.Height(diam), s.Radius(diam/2), s.Align(s.Center), s.Justify(s.Center),
					s.Left(func() float32 { return position(id, state.Get(), fraction.Get()).X - diam/2 }), s.Top(func() float32 { return position(id, state.Get(), fraction.Get()).Y - diam/2 }),
					s.Background(p.bg), s.BorderColor(rim), s.BorderWidth(2), s.Hover(s.Scale(1.06)), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
				button.OnClick(func() { center(id) }).Children(func() {
					if ar.ImageURL != "" {
						a.coverWith(ar.ImageURL, 160, diam-8, diam/2, iconUser)
					} else if id == a.library.connections.avatarBusy {
						ui.Box().Style(s.Width(diam-8), s.Height(diam-8), s.Radius(diam/2), s.Background(p.hover), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Spinner().Style(s.FontSize(diam*.42), s.TextColor(p.accent)).Label(T("Loading…"))
						})
					} else {
						first, _ := utf8.DecodeRuneInString(ar.Name)
						color := hsvColor(float64((int(first)*47)%360), .47, .79)
						ui.Box().Style(s.Width(diam-8), s.Height(diam-8), s.Radius(diam/2), s.Background(color), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Text(string(first)).Style(s.FontSize(diam*.39), s.FontWeight(650), s.TextColor(readableOn(color, white)))
						})
					}
				})
				labelW := min(w*.28, diam+38, ui.ShapeText(ar.Name, s.Of(s.FontSize(13), s.FontWeight(600)), 0).Width+8)
				ui.Text(ar.Name).Key("name-"+id).Style(s.Position(s.Absolute), s.Width(labelW), s.TextAlign(s.Center), s.SingleLine(true), s.FontSize(13), s.FontWeight(600), s.TextColor(p.text), s.Background(p.bg), s.Radius(5),
					s.Left(func() float32 { return position(id, state.Get(), fraction.Get()).X - labelW/2 }), s.Top(func() float32 { return position(id, state.Get(), fraction.Get()).Y + diam/2 + 4 })).IgnoreInput(true)
			}
		})
	})
}

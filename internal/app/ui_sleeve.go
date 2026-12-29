package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"mygo-music/internal/music"
)

// 指针坐标取自静止外框，只变换内部图像，避免倾斜反过来改变命中区域。
func (a *app) sleeveArt(frame ui.Element, url string, icon *ui.SVG, hover *ui.Signal[bool]) {
	c := ui.Current()
	width := ui.NewSignal(float32(0))
	point := ui.NewSignal(ui.Point{})
	frame.OnPointerMove(func(x, y float32) {
		r := frame.Bounds()
		a.intent.move(c, r.X+x, r.Y+y)
		width.Set(r.W)
		if r.W > 0 && r.H > 0 {
			point.Set(ui.Point{X: clamp1(x/r.W*2 - 1), Y: clamp1(y/r.H*2 - 1)})
		}
	})
	lift := ui.AnimateTo(func() float32 {
		if hover.Get() && !c.Preferences().ReduceMotion {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 280 * time.Millisecond, Ease: ui.EaseOut})
	album := icon == iconAlbum && url != ""
	if album {
		ui.Show(func() bool { return lift.Get() > .002 }, func() {
			a.spinningRecord(url, lift.Peek).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill))
		})
	}
	ui.Box().Style(s.Grow(1), ui.LivePose(func() s.Transform {
		k := lift.Get()
		tr := s.Transform{Scale: 1 + .045*k}
		if k > 0 {
			p := point.Get()
			tr.RotateX, tr.RotateY, tr.Perspective = -p.Y*4*k, p.X*4*k, 850
			if album {
				tr.X = -width.Get() * .17 * k
			}
		}
		return tr
	})).Children(func() {
		a.coverFillWith(url, 400, 0, icon)
		if url == "" {
			return
		}
		ui.Show(func() bool { return lift.Get() > .002 && !c.Preferences().HighContrast }, func() {
			light := ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0))
			ui.Effect(func() {
				point.Get()
				lift.Get()
				light.Repaint()
			})
			light.Draw(func(p *ui.Painter, r ui.Rect) {
				pos := point.Peek()
				glareShader().Draw(p, r, shader.Options{Uniforms: map[string]any{
					"Center": [2]float32{(pos.X + 1) * r.W / 2, (pos.Y + 1) * r.H / 2},
					"Core":   r.W * .12, "Sigma": r.W * .24, "Alpha": .18 * lift.Peek(),
				}})
			})
		})
	})
}

// 以展开程度控制角速度，收回时减速；完全合上由 Show 卸载，不保留逐帧任务。
func (a *app) spinningRecord(url string, speed func() float32) ui.Element {
	c := ui.Current()
	last, angle := c.Now(), float32(0)
	return ui.Box().PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
		now := p.Now()
		if !c.Preferences().ReduceMotion {
			angle += float32(now.Sub(last).Seconds()) * 45 * speed()
			p.RepaintAfter(time.Second / 30)
		}
		last = now
		var bmp *ui.Bitmap
		for _, size := range []int{96, 400} {
			if art := a.art.art[sized(url, size)]; art != nil && art.bmp != nil {
				bmp = art.bmp
				break
			}
		}
		p.Transform(ui.Rotation(angle).Around(r.Center().X, r.Center().Y), func() { drawRecord(p, r, bmp, 0) })
	})
}

// 只取歌手页已有日期，不把来源返回顺序当发行顺序。
func albumNeighbors(al music.Album, albums []music.Album) (before, after *music.Album) {
	if recordYear(al.Released) == "" {
		return nil, nil
	}
	for i := range albums {
		x := &albums[i]
		if al.ID == x.ID || recordYear(x.Released) == "" {
			continue
		}
		if x.Released < al.Released && (before == nil || x.Released > before.Released) {
			before = x
		}
		if x.Released > al.Released && (after == nil || x.Released < after.Released) {
			after = x
		}
	}
	return before, after
}

func (a *app) albumTimeline(al music.Album) {
	if a.route.page != pageArtist {
		return
	}
	d := a.artists[a.route.id]
	if d == nil || d.page == nil {
		return
	}
	before, after := albumNeighbors(al, d.page.Albums)
	if before == nil && after == nil {
		return
	}
	for _, item := range []*music.Album{before, &al, after} {
		if item == nil {
			continue
		}
		ink := darkPalette.muted
		if item == &al {
			ink = white
		}
		ui.Row().Style(s.Gap(7), s.Align(s.Center), s.TextColor(ink), s.FontSize(12)).Children(func() {
			ui.Text(recordYear(item.Released)).Style(s.FontFeatures("tnum"))
			ui.Box().Style(s.Width(5), s.Height(5), s.Radius(3), s.Background(ink))
			ui.Text(item.Name).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		})
	}
}

func (a *app) coverColors(url string) {
	if url == "" || ui.Current().Preferences().HighContrast {
		return
	}
	ui.Dynamic(func() {
		art := a.art.watch(sized(url, 400), false)
		if art == nil || !tintIsColor(art.tint) {
			return
		}
		accent := a.coverAccent(art.tint, true)
		wash := darkPalette.bg.Mix(coverWash(accent, true), tintBgDark)
		ui.Row().Style(s.Gap(3), s.Radius(5), s.Overflow(s.Clip)).Children(func() {
			for i, color := range []s.Color{art.tint, accent, wash} {
				ui.Box().Style(s.Grow(float32(i+1)), s.Height(12), s.Background(color))
			}
		})
	})
}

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
	// 反光比指针慢半拍，折返时光带随移动方向翻转。
	trail := ui.AnimateTo(func() float32 { return point.Get().X }, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut})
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
				trail.Get()
				lift.Get()
				light.Repaint()
			})
			light.Draw(func(p *ui.Painter, r ui.Rect) {
				pos := point.Peek()
				lag := clamp1(pos.X - trail.Peek())
				center := .5 + .31*trail.Peek()
				p.FillGradient(r, ui.LinearGradient{Angle: 114 + lag*20, Stops: []ui.GradientStop{
					{At: center - .17, Color: white.Alpha(0)},
					{At: center, Color: white.Alpha((.055 + abs32(lag)*.14) * lift.Peek())},
					{At: center + .10, Color: white.Alpha(0)},
				}}, 0)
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
		// 反光固定在光源方向，只让印有封面的中心标签转动。
		drawRecord(p, r, bmp, angle)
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

// 两张侧封只取本页曲目中与主封面不同的图片；没有素材时保留普通标题。
func (a *app) playlistStack(name, url, note string, tracks []music.Track) {
	covers := []string{url}
	for _, tr := range tracks {
		image := tr.Album.ImageURL
		if image == "" || image == url || len(covers) > 1 && image == covers[1] {
			continue
		}
		covers = append(covers, image)
		if len(covers) == 3 {
			break
		}
	}
	if len(covers) == 1 {
		a.hintHeading(name, url, note, false)
		return
	}
	ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(56+float32(len(covers)-1)*15), s.Height(64), s.NoShrink(true)).Children(func() {
			for i := len(covers) - 1; i >= 0; i-- {
				k := float32(i)
				cover := a.coverWith(covers[i], 80, 54, 6, iconPlaylist)
				cover.Style(s.Position(s.Absolute), s.Left(k*15), s.Top(5), s.Rotate(k*5), s.Scale(1-k*.055), s.Shadow(s.BoxShadow{X: 2, Y: 1, Blur: 5, Color: s.RGBA(0, 0, 0, .34)}))
				if i > 0 && !ui.Current().Preferences().ReduceMotion {
					cover.Style(s.Enter(s.X(-k*15), s.Rotate(0)), ui.Animate(&ui.Transition{Pose: true, Animation: contentEase}))
				}
			}
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			a.hintTitle(name, 15)
			hintLine(note)
		})
	})
}

// 不用时钟伪造节拍。只有指针停在播放行且能读到实时频谱时才点亮。
func (a *app) rowEnergyLight() {
	c := ui.Current()
	var levels barState
	ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(1), s.Top(0), s.Bottom(0), s.Width(12)).Draw(func(p *ui.Painter, r ui.Rect) {
		if c.Preferences().ReduceMotion || c.Preferences().HighContrast {
			return
		}
		bands, live := a.pl.Levels()
		if !live {
			return
		}
		levels.step(p.Now(), bands, true)
		energy := clamp01(levels.group(0, len(bands)/3) * 1.5)
		ink := p.Theme().Accent
		for i := range 3 {
			radius := 1.5 + energy*float32(2-i)
			p.Fill(ui.Rect{X: r.X + 5 - radius, Y: r.Center().Y - radius, W: 2 * radius, H: 2 * radius}, ink.Alpha(.12+float32(i*i)*.2), radius)
		}
		p.RepaintAfter(time.Second / 30)
	})
}

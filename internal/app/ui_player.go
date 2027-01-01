package app

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/listening"
	"mygo-music/internal/local"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// scrubState is a progress bar's own: the value dragged, while it is, and
// the levels of the music its smoke follows.
type scrubState struct {
	v *ui.Signal[float64]
	// held is set while the pointer pressed on the bar is down, wherever
	// it has gone since: Pressed is false off the bar, which is thin.
	held   *ui.Signal[bool]
	active bool // dragged since press, to seek once let go
	level  barState
	// 预览：指针在条内的位置、它是否已停满停留时间，以及取消还没到点的计时。
	at      float32
	over    bool
	dwelled *ui.Signal[bool]
	cancel  func()
	// above 是预览气泡要让开的那一排控件（底栏的播放键），没有就贴着条上方。
	above, loopButton ui.Element
	wave              []float32
	waveFor           *music.Stream
}

func (st *scrubState) init() {
	if st.v == nil {
		st.v = ui.NewSignal(0.0)
	}
	if st.held == nil {
		st.held = ui.NewSignal(false)
	}
	if st.dwelled == nil {
		st.dwelled = ui.NewSignal(false)
	}
}

// rest 收起预览并重新计时：指针一动或刚松手，预览都要再停满 scrubDwell 才出现。
func (st *scrubState) rest() {
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.dwelled.Set(false)
	if st.over {
		st.cancel = ui.Current().After(scrubDwell, func() {
			if st.over && !st.held.Peek() {
				st.dwelled.Set(true)
			}
		})
	}
}

func secs(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// scrubber shows how far the track is, and seeks where it is dragged or
// clicked: the bar thickens under the pointer, and its knob shows. With a
// smoke color, the bar is a comet while music plays: what has played is a
// streak brightening to the playhead, which glows and trails smoke that
// rises and fades, thicker as the music is louder.
func (a *app) scrubber(st *scrubState, track, fill style.Color, height float32, smoke style.Color) ui.Element {
	st.init()
	if st.waveFor != a.pl.Stream() {
		st.waveFor, st.wave = nil, nil
	}
	pl := a.pl
	hovered := ui.NewSignal(false)

	durFn := func() float64 {
		a.ps.dur.Get()
		return max(pl.Duration().Seconds(), 1)
	}

	// Keep st.v synced to playback position when not dragging.
	ui.Watch(func() time.Duration {
		return a.ps.pos.Get()
	}, func(pos, _ time.Duration) {
		if !st.active && !st.held.Peek() {
			st.v.Set(pos.Seconds())
		}
	})

	s := ui.SliderBase(st.v, 0, durFn).Style(style.Height(height), style.Cursor(style.CursorPointer)).FocusRing(false).Label(T("Progress")).Disabled(func() bool { return a.ps.track.Get() == nil || a.ps.dur.Get() <= 0 })
	s.OnHover(func(in bool) {
		hovered.Set(in)
		st.over = in
		st.rest()
	})
	s.OnPointerMove(func(x, _ float32) {
		st.at = x
		st.rest()
	})
	cancelDrag := func() {
		if st.active || st.held.Peek() {
			st.active = false
			st.held.Set(false)
			st.v.Set(pl.Position().Seconds())
		}
		st.rest()
	}
	// 缩放会重建进度条，旧控件收不到松手事件；卸载时取消预览，不提交跳播。
	ui.OnCleanup(func() {
		st.over = false
		cancelDrag()
	})
	s.OnPointer(func(ev ui.PointerEvent) {
		st.at = ev.X
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button == 0 {
				st.held.Set(true)
				st.active = true
			}
		case ui.PointerCancel:
			cancelDrag()
		case ui.PointerRelease:
			if st.held.Peek() {
				st.held.Set(false)
			}
			if st.active {
				st.active = false
				dur := pl.Duration().Seconds()
				pl.Seek(secs(min(st.v.Peek(), max(0, dur-1))))
			}
			st.rest()
		}
	})
	s.OnChange(func() {
		if !st.active && !st.held.Peek() {
			dur := pl.Duration().Seconds()
			pl.Seek(secs(min(st.v.Peek(), max(0, dur-1))))
		}
		s.Repaint()
	})

	lens, trail := sliderLens(s, st.held, st.v)
	hot := ui.NewMemo(func() bool { return hovered.Get() || st.held.Get() })
	thick := ui.AnimateTo(func() float32 {
		if hot.Get() {
			return 6
		}
		return 4
	}, ui.Snappy)
	knob := ui.AnimateTo(func() float32 {
		if hot.Get() {
			return 1
		}
		return 0
	}, ui.Snappy)
	smoking := ui.AnimateTo(func() float32 {
		a.settingsRev.Get()
		if smoke.IsSet() && smoke.A > 0 && a.settings.Smoke && a.ps.playing.Get() && !a.ps.loading.Get() && !st.held.Get() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 600 * time.Millisecond})

	// 预览气泡的出现：停满停留时间或按下拖动时为 1。
	shown := ui.AnimateTo(func() float32 {
		if st.dwelled.Get() || st.held.Get() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 140 * time.Millisecond, NonMotion: true})
	// 先给时间和歌词；停稳后再分析同一音轨。取消和换歌都不能写回过期波形。
	waveRev := ui.NewSignal(0)
	ui.Watch(func() *music.Stream {
		if st == &a.barScrub && (st.dwelled.Get() || st.held.Get()) {
			return a.ps.stream.Get()
		}
		return nil
	}, func(stream, _ *music.Stream) {
		if stream == nil || stream == st.waveFor {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		pl.PreviewPeaks(ctx, func(peaks []float32) {
			a.post(func() {
				if ctx.Err() == nil && pl.Stream() == stream {
					st.waveFor, st.wave = stream, peaks
					bump(waveRev)
				}
			})
		})
	})
	// 播放时只绘制已算好的标记，不逐帧扫描歌词和收藏库。
	var marks scrubMarks
	ui.Effect(func() {
		if !hot.Get() {
			marks = scrubMarks{}
			return
		}
		a.ps.lyricsRev.Get()
		a.settingsRev.Get()
		a.pageRev.Get()
		ensureSignal(&a.book.rev).Get()
		lines, _ := pl.Lyrics()
		marks = a.timelineMarks(a.ps.track.Get(), lines, a.ps.dur.Get())
		s.Repaint()
	})
	// Repaint when animations or playback state change.
	ui.Effect(func() {
		thick.Get()
		knob.Get()
		smoking.Get()
		st.v.Get()
		a.ps.seekRev.Get()
		a.ps.dur.Get()
		a.ps.playing.Get()
		a.ps.loading.Get()
		shown.Get()
		waveRev.Get()
		st.dwelled.Get()
		a.ps.lyricsRev.Get()
		a.ps.lineLoop.Get()
		if st == &a.barScrub {
			a.loopStart.Get()
		}
		s.Repaint()
	})

	s.Draw(func(p *ui.Painter, r ui.Rect) {
		dur := pl.Duration().Seconds()
		thick, knob, smoking := thick.Peek(), knob.Peek(), smoking.Peek()
		// 主题色（播放页的强调色）不能直接混色：框架把主题色按黑色混，彗尾会变成一条黑。
		// 先解析成此刻主题下的实色，已播放的那段才是强调色。
		theme := p.Theme()
		fill, smoke := theme.Resolve(fill), theme.Resolve(smoke)
		mixProgress, mixRemaining, mixing := pl.Mixing()
		at := st.v.Peek()
		if !st.active {
			at = pl.Position().Seconds()
		}
		frac := float32(0)
		if dur > 0 {
			frac = float32(min(1, max(0, at/dur)))
		}
		y := r.Y + (r.H-thick)/2
		head, cy := r.X+r.W*frac, r.Y+r.H/2
		p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: thick}, track, thick/2)
		// What has downloaded, a shade lighter.
		if got, ok := pl.Downloaded(); ok && float32(got) < 1 {
			p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * float32(got), H: thick}, track, thick/2)
		}
		played := ui.Rect{X: r.X, Y: y, W: max(thick, head-r.X), H: thick}
		if smoking > 0.01 {
			// A streak of light, brightest at the head.
			p.FillGradient(played, ui.LinearGradient{Angle: 90, Oklab: true,
				From: fill.Mix(smoke, smoking).Alpha(0.3), To: fill.Mix(smoke, 0.8*smoking)}, thick/2)
			lv, live := pl.Levels()
			st.level.step(p.Now(), lv, live)
			bass := st.level.group(0, 6)
			drawSmoke(p, head, cy, p.Now(), bass, smoke, smoking)
			// The glow of the head, swelling with the bass, and its core.
			glow := 9 + 8*bass
			p.Shadow(ui.Rect{X: head, Y: cy}, 0, 0, 0, glow, 2.5+2.5*bass, smoke.Alpha(0.95*smoking))
			core := thick * (1 + 0.25*bass)
			p.Fill(ui.Rect{X: head - core/2, Y: cy - core/2, W: core, H: core}, white.Mix(smoke, 0.15).Alpha(smoking), core/2)
		} else if dur > 0 {
			p.Fill(played, fill, thick/2)
		}
		marks.draw(p, r, pl.Duration(), fill, knob)
		if loop := a.ps.lineLoop.Peek(); loop.Lines > 0 && dur > 0 {
			lo := r.X + r.W*float32(loop.Start.Seconds()/dur)
			hi := r.X + r.W*float32(loop.End.Seconds()/dur)
			p.Fill(ui.Rect{X: lo, Y: cy - 4, W: max(2, hi-lo), H: 8}, fill.Alpha(0.48), 3)
			for _, x := range []float32{lo, hi} {
				p.Fill(ui.Rect{X: x - 1, Y: cy - 6, W: 2, H: 12}, fill, 1)
			}
		}
		if mixing && !st.active && dur > 0 {
			// 交叉淡化区间画在播放头前方：新曲从这一刻开始在节拍上淡入。
			span := float32(mixRemaining.Seconds() / dur)
			span = min(max(span, 0.012), 1-frac)
			band := ui.Rect{X: head, Y: y - 2, W: r.W * span, H: thick + 4}
			p.FillGradient(band, ui.LinearGradient{Angle: 90, Oklab: true,
				From: fill.Alpha(float32(0.28 + 0.22*mixProgress)), To: fill.Alpha(0.03)}, (thick+4)/2)
			// 淡化终点的一颗呼吸点，随进度变亮。
			glow := float32(3) + 2*float32(mixProgress)
			p.Fill(ui.Rect{X: head + band.W - glow/2, Y: cy - glow/2, W: glow, H: glow}, fill.Alpha(0.55+0.45*float32(mixProgress)), glow/2)
			p.RepaintAfter(16 * time.Millisecond)
		}
		if t := lens.Peek(); t > 0.01 && dur > 0 && controlGlass(p) {
			drawSliderLens(p, r, frac, t, abs32(frac-trail.Peek()/float32(dur)), fill, true)
		} else if knob > 0.01 {
			k := 12 * knob
			p.Shadow(ui.Rect{X: head - k/2, Y: r.Y + (r.H-k)/2, W: k, H: k}, k/2, 0, 1, 3, 0, style.RGBA(0, 0, 0, 0.3))
			p.Fill(ui.Rect{X: head - k/2, Y: r.Y + (r.H-k)/2, W: k, H: k}, fill, k/2)
		}
		switch {
		case smoking > 0.01 && (pl.Playing() || smoking < 1):
			// The smoke drifts slowly, under a point a frame at 30 frames
			// a second, which show it smooth for a quarter of what a 120 Hz
			// display would draw.
			p.RepaintAfter(time.Second / 30)
		case pl.Playing() && !st.active && dur > 0:
			// Again when the fill has moved a pixel of the screen, which
			// takes a good part of a second, rather than every frame.
			perPixel := dur / float64(r.W*p.Scale())
			p.RepaintAfter(max(16*time.Millisecond, secs(perPixel)))
		}
		if dur > 0 && r.W > 0 && shown.Peek() > 0.01 {
			// 拖动时预览跟着拖到的位置，否则跟着指针。
			aim := float32(st.at / r.W)
			if st.held.Peek() {
				aim = float32(st.v.Peek() / dur)
			}
			a.scrubPreview(p, r, st, marks, min(max(aim, 0), 1), shown.Peek())
		}
	})
	return s
}

// scrubDwell 是指针停在条上多久才出预览：扫过不出，按下拖动则立即跟手。
const scrubDwell = 250 * time.Millisecond

// previewLyric 返回 pos 那一刻在唱的一句，间奏和制作名单为空：和歌词页同一把尺。
func previewLyric(lines []lyrics.Line, pos time.Duration) string {
	i := lyrics.Index(lines, pos)
	if i < 0 {
		return ""
	}
	if i+1 < len(lines) && lines[i+1].At-lines[i].End > 4*time.Second && pos >= lines[i].End+time.Second {
		return ""
	}
	text := strings.TrimSpace(lines[i].Text)
	if lyrics.IsCredit(text) {
		return ""
	}
	return text
}

// 进度预览气泡的高度和它离进度条顶边的间隙；展开的灵动岛按这两个值给标题行留位置。
const (
	scrubPreviewH    = 26
	scrubPreviewLift = 7
)

// scrubPreview 画出进度预览：气泡贴着指针停在条的上方，里面是目标时间和那一刻
// 在唱的一句。间奏、循环与收藏点只补充读数，不吸附指针或改变跳播位置。
func (a *app) scrubPreview(p *ui.Painter, r ui.Rect, st *scrubState, marks scrubMarks, aim, shown float32) {
	tr := a.pl.Current()
	at := secs(float64(aim) * a.pl.Duration().Seconds())
	lines, _ := a.pl.Lyrics()
	lines = a.displayedLyrics(tr, lines)
	pos := at - a.lyricOffset(tr)
	text := previewLyric(lines, pos)
	const pad, gap = 10, 9
	face := style.FontSize(13)
	clockFace := style.Of(style.FontSize(12), style.FontWeight(600), style.FontFeatures("tnum"))
	clockLay := p.ShapeText(clock(at), clockFace, 0)
	if label := marks.label(at, a.ps.lineLoop.Peek()); label != "" {
		withLabel := p.ShapeText(clock(at)+"  ·  "+label, clockFace, 0)
		if withLabel.Width+pad*2 <= r.W {
			clockLay = withLabel
		}
	}
	lay := p.ShapeText("", face, 0)
	w := pad*2 + clockLay.Width
	// 气泡不宽过进度条：一句太长只留第一行，句尾加省略号，放不下就只留时间。
	if room := min(r.W-w-gap, 260); room >= 48 && text != "" {
		lay = p.ShapeText(text, face, room)
		if len(lay.Lines) > 1 {
			// 先为省略号留宽，避免窄进度条把半句歌词当作整句显示。
			cut := p.ShapeText(text, face, room-p.ShapeText("…", face, 0).Width)
			first := strings.TrimSpace(string(cut.Runes[:cut.Lines[0].End]))
			lay = p.ShapeText(first+"…", face, 0)
		}
		w += gap + lay.Width
	}
	top := r.Y
	if b := st.above.LayoutBounds(); b.H > 0 {
		top = b.Y
	}
	h := float32(scrubPreviewH)
	var translated string
	var recent [48]float32
	full := st.waveFor == a.pl.Stream() && len(st.wave) > 0
	wave := st == &a.barScrub && (full || a.pl.RecentPeaks(at, recent[:]))
	if st == &a.barScrub && top > 100 {
		if text != "" {
			translated = lines[lyrics.Index(lines, pos)].Translation
		}
		if translated != "" || wave {
			w = max(w, min(244, max(150, r.W)))
		}
		if translated != "" {
			h += 18
		}
		if wave {
			h += 26
		}
	} else {
		wave = false
	}
	x := min(max(r.X+r.W*aim-w/2, r.X), max(r.X, r.X+r.W-w))
	// 只有与循环按钮水平相交时才抬高，保留关闭按钮和未完成选区的提示。
	if button := st.loopButton.LayoutBounds(); button.H > 0 && x < button.X+button.W && x+w > button.X {
		top = min(top, button.Y)
	}
	box := ui.Rect{X: x, Y: top - scrubPreviewLift - h, W: w, H: h}
	c := popoverColors(true)
	p.Shadow(box, 8, 0, 2, 8, -2, style.RGBA(0, 0, 0, 0.18*shown))
	p.Fill(box, c.fill.Alpha(shown), 8)
	p.Border(box, c.edge.Alpha(shown), 1, 8)
	p.Text(clockLay, box.X+pad, box.Y+(scrubPreviewH-clockLay.Height)/2, darkPalette.text.Alpha(shown))
	if len(lay.Lines) > 0 && lay.Width > 0 {
		p.Text(lay, box.X+pad+clockLay.Width+gap, box.Y+(scrubPreviewH-lay.Height)/2, darkPalette.text.Alpha(0.86*shown))
	}
	if translated != "" {
		room := w - pad*2
		line := p.ShapeText(translated, style.FontSize(12), room)
		if len(line.Lines) > 1 {
			cut := p.ShapeText(translated, style.FontSize(12), room-14)
			line = p.ShapeText(strings.TrimSpace(string(cut.Runes[:cut.Lines[0].End]))+"…", style.FontSize(12), 0)
		}
		p.Text(line, box.X+pad, box.Y+scrubPreviewH-2, darkPalette.muted.Alpha(shown))
	}
	if wave {
		// 每条柱取 100ms 的真实峰值，指针居中，越过首尾的部分留空。
		n := int(w-2*pad) / 4
		for i := range n {
			peak := float32(0)
			if full {
				start := int(at/player.ClipPeakInterval) + (i-n/2)*10
				if start < 0 || start >= len(st.wave) {
					continue
				}
				for _, v := range st.wave[start:min(start+10, len(st.wave))] {
					peak = max(peak, v)
				}
			} else {
				index := len(recent)/2 + i - n/2
				if index < 0 || index >= len(recent) || recent[index] < 0 {
					continue
				}
				peak = min(1, recent[index])
			}
			height, ink := max(2, 18*peak), darkPalette.muted
			if i == n/2 {
				height, ink = 21, darkPalette.accent
			}
			p.Fill(ui.Rect{X: x + pad + float32(i)*4, Y: box.Y + h - 16 - height/2, W: 2, H: height}, ink.Alpha(shown), 1)
		}
	}
}

// Smoke from the playhead: wisps shed one after another, each drifting
// back along the bar and rising, growing and fading over its life. Where a
// wisp is follows from the time alone, so nothing is kept between frames.
const (
	smokeLife  = 1.4 // seconds
	smokeWisps = 36  // alive at once, at most
)

// drawSmoke draws the smoke of a playhead at (x, y) at now, thicker as
// loud (0 to 1) is higher, at opacity shown.
func drawSmoke(p *ui.Painter, x, y float32, now time.Time, loud float32, color style.Color, shown float32) {
	t := float64(now.UnixMilli()) / 1000
	interval := smokeLife / smokeWisps
	first := math.Floor(t / interval)
	for j := range smokeWisps {
		k := first - float64(j)
		age := float32(t - k*interval)
		if age < 0 || age > smokeLife {
			continue
		}
		// A wisp of its own: how fast it drifts and rises, how it curls,
		// how large it grows. Quiet music sheds fewer of them.
		r := func(o float64) float32 { return lineRandom(k, o) }
		if r(5) > 0.6+0.4*loud {
			continue
		}
		f := age / smokeLife
		wx := x - age*(12+22*r(1))
		wy := y - age*(12+18*r(2)) + float32(math.Sin(float64(age)*(2.5+2*float64(r(3)))+float64(r(4))*2*math.Pi))*6*f
		size := 3 + f*(12+10*r(4))
		alpha := 0.5 * float32(math.Pow(float64(1-f), 1.4)) * shown * (0.75 + 0.5*loud)
		p.Shadow(ui.Rect{X: wx, Y: wy}, 0, 0, 0, size, size*0.45, color.Alpha(alpha))
	}
}

// 窗口首次挂载时音量已经从设置恢复，两个滑杆必须从这个值开始同步。
func (a *app) volumeSignal() *ui.Signal[float64] {
	if a.volumeValue == nil {
		a.volumeValue = ui.NewSignal(a.volume)
	}
	return a.volumeValue
}

// volumeButton is the speaker, which opens the volume in a popover above
// it, as an AppKit popover: a native slider standing up, the volume in
// percent over it. The wheel over the speaker turns it up and down
// without opening it.
func (a *app) volumeButton(color style.Color) {
	v := a.volumeSignal()
	b := barButton(iconButtonDyn(func() *ui.SVG { return volumeIcon(v.Get()) }, 16, func() style.Color { return color }, func() string { return T("Volume") })).Key("volume-button")
	b.OnClick(func() {
		a.volumeOpen.Set(!a.volumeOpen.Peek())
	})
	b.OnScroll(a.scrollVolume)
	a.outputHint(b, T("Volume"))
	// 弹层跟着它压着的表面取色：深色播放页上是深色的，文字和滑杆也换成播放页那一档。
	dark := a.npDarkSurface()
	p := a.pal
	if dark {
		p = a.readingPal()
	}
	pop := popoverColors(p.dark)
	a.popover(b, a.volumeOpen, func(panel ui.Element) {
		const arrow = 7
		if dark {
			a.npDarkGlass(panel)
		}
		panel.Style(style.Margin(0, 0, arrow+3, 0), style.Width(52), style.Padding(11, 0, 12, 0),
			style.Radius(12), style.Background(pop.fill), style.BorderWidth(0.5), style.BorderColor(pop.edge),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: -4, Color: style.RGBA(0, 0, 0, 0.2)}),
			style.Align(style.Center), style.Gap(8)).Label(T("Volume"))
		panel.Draw(func(p *ui.Painter, r ui.Rect) {
			// The arrow pointing at the speaker, its sides edged as the
			// panel is, over the panel's border.
			cx, foot := r.X+r.W/2, r.Y+r.H
			tip := (&ui.Path{}).MoveTo(cx-arrow-1, foot-0.75).LineTo(cx-1.2, foot+arrow-1.2).
				QuadTo(cx, foot+arrow, cx+1.2, foot+arrow-1.2).LineTo(cx+arrow+1, foot-0.75).Close()
			p.FillPath(tip, pop.fill)
			edge := (&ui.Path{}).MoveTo(cx-arrow-1, foot).LineTo(cx-1.2, foot+arrow-1.2).
				QuadTo(cx, foot+arrow, cx+1.2, foot+arrow-1.2).LineTo(cx+arrow+1, foot)
			p.StrokePath(edge, 0.5, pop.edge)
		})
		ui.Text(func() string { return fmt.Sprintf("%d%%", int(v.Get()*100+0.5)) }).Style(style.FontSize(11), style.FontWeight(500), style.FontFeatures("tnum"), style.TextColor(p.muted))
		a.nativeVolumeSlider(pop)
		panel.Key("volume-popover")
	}, popoverPlace(ui.SideTop, style.Center))

}

// popover holds the colors of a popover as AppKit draws them.
type popover struct {
	fill, edge, track, knob style.Color
}

func popoverColors(dark bool) popover {
	if dark {
		return popover{fill: style.Hex("#2b2b2e"), edge: style.RGBA(255, 255, 255, 0.14), track: style.RGBA(255, 255, 255, 0.16), knob: style.Hex("#ececec")}
	}
	return popover{fill: style.Hex("#f6f6f6"), edge: style.RGBA(0, 0, 0, 0.12), track: style.RGBA(0, 0, 0, 0.12), knob: style.Hex("#ffffff")}
}

// 双击松手才复位，避免第二次按下时滑杆又把默认值改回指针位置。
func (a *app) volumeInput(slider ui.Element) {
	var start ui.Point
	var twice bool
	v := a.volumeSignal()
	slider.OnScroll(a.scrollVolume).Tooltip(func() string {
		return fmt.Sprintf("%.0f%%  ·  %s", v.Get()*100, T("Double-click to reset volume"))
	}).ObserveInput(func(e ui.InputEvent) {
		if e.Button != 0 {
			return
		}
		switch e.Kind {
		case ui.InputPointerDown:
			twice, start = e.Clicks == 2, ui.Point{X: e.X, Y: e.Y}
		case ui.InputPointerUp:
			if twice && !e.Canceled && abs32(e.X-start.X) < 4 && abs32(e.Y-start.Y) < 4 {
				a.setPlayerVolume(defaultSettings().Volume)
			}
			twice = false
		}
	})
}

// nativeVolumeSlider is a vertical slider as AppKit draws one: a thin
// track, filled with the accent from the foot to a round knob.
func (a *app) nativeVolumeSlider(pop popover) {
	const knob, track = 20, 4
	v := a.volumeSignal()
	s := ui.SliderBase(v, 0, 1, ui.SliderOptions{Orientation: ui.Vertical, Step: 0.01}).Key("volume").Style(style.Width(knob+8), style.Height(124), style.Padding(knob/2, 0, knob/2, 0)).
		AutoFocus().FocusRing(false).Label(T("Volume"))
	s.OnChange(func() { a.setPlayerVolume(v.Peek()) })
	a.volumeInput(s)
	press := ui.NewSignal(false)
	s.OnPress(press.Set)
	reveal, trail := sliderLens(s, press, v)
	ui.Effect(func() { press.Get(); v.Get(); s.Repaint() })
	accent := a.pal.accent
	if a.npDarkSurface() {
		// 深色播放页上的弹层是深色的，强调色跟着播放页走。
		accent = a.readingPal().accent
	}
	s.Draw(func(p *ui.Painter, r ui.Rect) {
		v, pressed := float32(v.Peek()), press.Peek()
		top, foot := r.Y+knob/2, r.Y+r.H-knob/2
		x := r.X + (r.W-track)/2
		y := foot - (foot-top)*v
		p.Fill(ui.Rect{X: x, Y: top - track/2, W: track, H: foot - top + track}, pop.track, track/2)
		p.Fill(ui.Rect{X: x, Y: y, W: track, H: foot - y + track/2}, accent, track/2)
		// 竖向音量从下向上增加，只旋转透镜，滑杆的命中区和键盘方向保持不变。
		if t := reveal.Peek(); t > 0.01 && controlGlass(p) {
			p.Transform(ui.Rotation(-90).Then(ui.Translation(r.Center().X, foot)), func() {
				drawSliderLens(p, ui.Rect{W: foot - top}, v, t, abs32(v-trail.Peek()), p.Theme().Resolve(accent), true)
			})
			return
		}
		k := ui.Rect{X: r.X + (r.W-knob)/2, Y: y - knob/2, W: knob, H: knob}
		p.Shadow(k, knob/2, 0, 0.5, 1.5, 0, style.RGBA(0, 0, 0, 0.3))
		p.Shadow(k, knob/2, 0, 1, 4, 0, style.RGBA(0, 0, 0, 0.12))
		fill := pop.knob
		if pressed {
			fill = fill.Mix(style.RGB(0, 0, 0), 0.06)
		}
		p.Fill(k, fill, knob/2)
		p.Border(k, style.RGBA(0, 0, 0, 0.08), 0.5, knob/2)
	})
}

// wheelVolumeStep is how much one mouse-wheel event turns the volume.
const wheelVolumeStep = 0.03

// scrollVolume turns the volume up as the wheel or the fingers scroll up.
// Fingers on a touchpad turn it as far as they scroll; a mouse wheel turns
// it a fixed step per event, as how far a notch scrolls depends on the
// system's lines-per-notch setting, so a notch was a third of the volume
// on some machines.
func (a *app) scrollVolume(ev ui.ScrollEvent) bool {

	a.setPlayerVolume(a.volume - volumeScroll(ev))
	return true
}

// volumeScroll is how much a scroll turns the volume down.
func volumeScroll(ev ui.ScrollEvent) float64 {
	if ev.Precise {
		return float64(ev.DY) / 400
	}
	switch {
	case ev.DY > 0:
		return wheelVolumeStep
	case ev.DY < 0:
		return -wheelVolumeStep
	}
	return 0
}

// volumeIcon is the speaker for volume v: silent, or with one or two waves.
func volumeIcon(v float64) *ui.SVG {
	switch {
	case v == 0:
		return iconMute
	case v < 0.4:
		return iconVolumeLow
	default:
		return iconVolume
	}
}

// muteButton is the speaker, which mutes and unmutes.
func (a *app) muteButton(color style.Color) {
	v := a.volumeSignal()
	speaker := iconButtonDyn(func() *ui.SVG {
		if v.Get() == 0 {
			return iconMute
		}
		return iconVolume
	}, 16, func() style.Color { return color }, func() string { return T("Mute") }).Key("mute").OnClick(func() {
		a.toggleMute()
	})
	a.outputHint(speaker, T("Mute"))
}

// volumeSlider is a slim slider with the speaker before it, which mutes.
func (a *app) volumeSlider(color, track style.Color, width float32) {
	ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
		a.muteButton(color)
		v := a.volumeSignal()
		s := ui.SliderBase(v, 0, 1).Key("volume").Style(style.Width(width), style.Height(16)).FocusRing(false).Label(T("Volume"))
		s.OnChange(func() { a.setPlayerVolume(v.Peek()) })
		hover, press := ui.NewSignal(false), ui.NewSignal(false)
		s.OnHover(hover.Set).OnPress(press.Set)
		a.volumeInput(s)
		thick := ui.AnimateTo(func() float32 { return 4 + b2f(hover.Get() || press.Get()) }, ui.Snappy)
		a.holdStageControls(press)
		reveal, trail := sliderLens(s, press, v)
		glassy := a.glassOn(ui.Current())
		ui.Effect(func() { thick.Get(); v.Get(); s.Repaint() })
		s.Draw(func(p *ui.Painter, r ui.Rect) {
			thick, v := thick.Peek(), float32(v.Peek())
			y := r.Y + (r.H-thick)/2
			p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: thick}, track, thick/2)
			if v > 0 {
				p.Fill(ui.Rect{X: r.X, Y: y, W: max(thick, r.W*v), H: thick}, color, thick/2)
			}
			if t := reveal.Peek(); t > 0.01 {
				drawSliderLens(p, r, v, t, abs32(v-trail.Peek()), p.Theme().Resolve(color), glassy)
			}
		})
	})
}

// 只在按下时追踪拖动的滞后距离来估算拉伸。播放时钟、滚轮和快捷键不启动跟随动画。
func sliderLens(bar ui.Element, held *ui.Signal[bool], value *ui.Signal[float64]) (*ui.Animated, *ui.Animated) {
	reveal := ui.Spring(func() float32 { return b2f(held.Get()) }, ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0.16})
	trail := ui.NewAnimated(0, ui.Animation{Duration: 120 * time.Millisecond})
	ui.Watch(held.Get, func(_, _ bool) {
		trail.Jump(float32(value.Peek()))
	})
	ui.Watch(value.Get, func(v, _ float64) {
		if held.Peek() {
			trail.Set(float32(v))
		}
	})
	ui.Effect(func() { reveal.Get(); trail.Get(); bar.Repaint() })
	return reveal, trail
}

// 透镜只覆盖轨道，端点收在条内，以免压住旁边的静音和更多按钮。
func drawSliderLens(p *ui.Painter, r ui.Rect, value, t, lag float32, color style.Color, glassy bool) {
	stretch := min(1, lag*12)
	head, cy := r.X+r.W*value, r.Y+r.H/2
	if !glassy || p.Preferences().HighContrast {
		rad := 6 * t
		x := min(r.X+r.W-2*rad, max(r.X, head-rad))
		p.Fill(ui.Rect{X: x, Y: cy - rad, W: 2 * rad, H: 2 * rad}, color, rad)
		return
	}
	show := min(1, 2.4*t)
	scale := (1 + t) * (0.68 + 0.32*show)
	w, rad := min(r.W, 15*scale*(1+0.14*stretch)), 4*scale*(1-0.07*stretch)
	x := min(r.X+r.W-w, max(r.X, head-w/2-2.4*t))
	box := ui.Rect{X: x, Y: cy - rad, W: w, H: 2 * rad}
	p.Shadow(box, rad, 0, 1.4, 2.4, 0, style.RGBA(0, 0, 0, 0.34*show))

	// 只放大透镜内的已填充部分。轨道末端保持圆头，沿玻璃边缘向外弯。
	if head > x {
		h := rad * 0.42
		tip := min(h, (head-x)/2)
		bend := min(rad, head-tip-x)
		var path ui.Path
		path.MoveTo(x, cy-0.72*rad).QuadTo(x+0.48*bend, cy-h, x+bend, cy-h).LineTo(head-tip, cy-h)
		path.CubeTo(head+tip/3, cy-h, head+tip/3, cy+h, head-tip, cy+h)
		path.LineTo(x+bend, cy+h).QuadTo(x+0.48*bend, cy+h, x, cy+0.72*rad).Close()
		p.Clip(box, rad, func() { p.FillPath(&path, color.Alpha(show)) })
	}
	p.FillGradient(box, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{At: 0, Color: white.Alpha(0.27 * show)}, {At: 0.5, Color: white.Alpha(0.045 * show)}, {At: 1, Color: white.Alpha(0.2 * show)},
	}}, rad)
	p.Border(box, white.Alpha(0.31*show), 0.8, rad)
	for _, sign := range []float32{-1, 1} {
		cx, d := x+w/2+sign*(w/2-rad), sign*(rad-0.55)
		var glint ui.Path
		glint.MoveTo(cx+d, cy).CubeTo(cx+d, cy+0.55*d, cx+0.55*d, cy+d, cx, cy+d).LineTo(cx-d, cy+d)
		p.StrokePathGradient(&glint, 1, ui.LinearGradient{Angle: 90 - 20*sign, Stops: []ui.GradientStop{
			{At: 0, Color: style.Transparent}, {At: 0.5, Color: white.Alpha(show)}, {At: 1, Color: style.Transparent},
		}})
	}
}

// barButton 让底栏的按钮悬停时轻轻放大、按下时缩小：120ms 缓出，不回弹。
// 指针常常只是路过按钮，悬停要克制；按下才是明确的反馈。
func barButton(b ui.Element) ui.Element {
	return b.Style(
		style.Hover(style.Scale(1.05)),
		style.Pressed(style.Scale(0.93)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond}, Colors: true, Pose: true}),
	)
}

// transport is the row of controls: shuffle, previous, play, next, repeat.
func (a *app) transport(color, dim, on style.Color, size float32, neutral ...style.Color) ui.Element {
	pl := a.pl
	empty := pl.Current() == nil
	bg, face := lightPalette.accent, white
	playHover := pillHoverColor(bg)
	skip, modeSize := size*0.85, size*0.62
	if len(neutral) > 0 {
		bg, face = color, neutral[0]
		if len(neutral) > 1 {
			// 播放页的播放键用强调色作底。
			bg = neutral[1]
		}
		// 悬停色按播放键的底色和图标色算，不走主题色，否则播放页上的播放键一悬停就变色。
		playHover = bg.Mix(face, 0.12)
		if bg.Themed() {
			// 底色来自主题时悬停色取主题自己的，主题色不能直接混。
			playHover = pillHoverColor(bg)
		}
		skip, modeSize = size+2, 16
	}
	if empty {
		bg, face, dim, color = a.pal.hover, a.pal.faint, a.pal.faint, a.pal.faint
	}
	book := a.inAudiobook()
	prev, next := T("Previous"), T("Next")
	order, at := pl.PlayOrder()
	if book {
		prev, next = T("Previous chapter"), T("Next chapter")
	}
	return ui.Row().Style(style.Gap(size*0.5), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		ui.DynamicOn(a.ps.shuffle.Get, func(enabled bool) {
			if book {
				a.bookSkip(-15, dim)
				return
			}
			shuffle, status := dim, T("Off")
			if enabled {
				shuffle, status = on, T("On")
			}
			button := barButton(iconButton(iconShuffle, modeSize, shuffle, T("Shuffle"))).Key("shuffle").Disabled(empty).OnClick(pl.ToggleShuffle)
			a.shuffleHint(button, status)
		})
		back := barButton(iconButton(iconPrev, skip, color, prev)).Key("prev").Disabled(empty || book && at <= 0)
		a.skipHint(back, true, prev)
		back.OnClick(func() {
			a.skipBarCover(-1, pl.Prev)
		})
		barButton(a.playButton(a.ps.playing.Get, size, face)).Key("play").Disabled(empty).Style(
			style.Width(size+20), style.Height(size+20), style.NoShrink(true),
			style.Background(bg), style.Hover(style.Background(playHover)),
		).OnClick(func() {
			pl.TogglePlay()
		})
		forward := barButton(iconButton(iconNext, skip, color, next)).Key("next").Disabled(empty || book && at+1 >= len(order))
		a.skipHint(forward, false, next)
		forward.OnClick(func() {
			a.skipBarCover(1, pl.Next)
		})
		ui.DynamicOn(a.ps.repeat.Get, func(mode player.RepeatMode) {
			if book {
				a.bookSkip(15, dim)
				return
			}
			repeat, ricon, hint := dim, iconRepeat, Tf("%s · %s", T("Repeat"), T("Off"))
			switch mode {
			case player.RepeatAll:
				repeat, hint = on, T("Repeat all")
			case player.RepeatOne:
				repeat, ricon, hint = on, iconRepeat1, T("Repeat one")
			}
			barButton(iconButton(ricon, modeSize, repeat, T("Repeat"))).Key("repeat").Tooltip(hint).Disabled(empty).OnClick(func() {
				pl.CycleRepeat()
			})
		})
	})
}

// skipBarCover 记下上一首或下一首的方向，让底栏小封面按方向短滑；没换成另一首就不留方向。
func (a *app) skipBarCover(dir int, skip func()) {
	a.barSkip = dir
	before := a.pl.Current()
	skip()
	if sameTrack(before, a.pl.Current()) {
		a.barSkip = 0
	}
}

// swapBarCover 记下底栏小封面换歌要淡出的旧封面和方向：点歌和自动续播原位淡换，上一首或下一首按方向短滑。
func (a *app) swapBarCover(prev, next *music.Track) {
	dir := a.barSkip
	a.barSkip = 0
	a.barCoverPrev, a.barCoverDir = "", 0
	// 底栏没显示时不做换歌动画：舞台和 MV 看不到底栏，不该为它要帧。
	if prev == nil || next == nil || !a.usesPlayerBar() {
		return
	}
	a.barCoverPrev, a.barCoverDir = prev.Album.ImageURL, dir
	a.barCoverSwap.Set(1 - a.barCoverSwap.Peek())
}

// barCoverProgress 是底栏小封面换歌的进度，0 是刚换、1 是换完。
func (a *app) barCoverProgress() float32 {
	if a.barCoverK == nil {
		return 1
	}
	k := a.barCoverK.Get()
	if a.barCoverSwap.Peek() == 0 {
		k = 1 - k
	}
	return min(1, max(0, k))
}

// 共用底栏让播放模式切换和右栏开合都保留相同的点击位置。
// barCapsuleRadius 是底栏玻璃胶囊的圆角：胶囊高 60（底栏 84，上下各留 10），取满圆。
const barCapsuleRadius = 30

func (a *app) playerBar() {
	c := ui.Current()
	p := a.pal
	pl := a.pl
	tr := pl.Current()
	open := a.nowPlaying.Get()
	pane := a.npPane.Get()
	immersive := open && pane == paneWall
	grid := open && pane == paneWallGrid
	// 浅色舞台（网页舞台跟随应用明暗）上沿用应用色板，否则深色玻璃压在浅底上白字读不清。
	if open && !grid && !a.stageChromeLight() {
		p = a.readingPal()
	}
	onReading := open && regularPlayingPane(pane) && tr != nil
	w := c.Size().Get().Width
	pad, gap := float32(18), float32(10)
	if w < 700 {
		pad, gap = 12, 8
	}
	fb := pl.Feedback()
	if a.autoSwitch != nil {
		// 自动候选耗尽时反馈对象没变，仍需把“正在恢复”换回原始错误。
		a.candidatesRev.Get()
	}
	recovery := tr != nil && (fb.Failure != "" || tr.Unavailable)
	// 中间胶囊左右各 12；给两翼预留等宽，八字歌名和版本标签不用互相挤压。
	const centerPadding, minControls, maxControls = 24, 210, 450
	tag := w >= 820
	sideW := float32(244)
	if tag {
		sideW = 322
	}
	books, book := canResumeBooks(a.libOf(listening.Source)), a.inAudiobook()
	wide := w >= 1040
	if books && tag {
		sideW = 290
		if wide {
			sideW = 348
		}
	}
	pad = max(pad, (w-maxControls-centerPadding)/2-sideW-gap)
	available := w - 2*(pad+gap) - centerPadding
	sideW = min(sideW, (available-minControls)/2)
	// 评论占固定一格，数量变化不挤压音量和中间的进度条。
	volumeWidth := sideW - 158
	showComments := !book && a.drawerAvailable(tr, paneComments)
	if showComments {
		volumeWidth -= 34
	}
	if books {
		volumeWidth -= 36
		if wide {
			volumeWidth -= 50
		}
		if book {
			volumeWidth -= 24
		}
	}
	infoWidth := float32(0)
	// 窄窗左边多出制卡和菜单两枚按钮，从横向音量条借一点宽度。
	if tr != nil && !book && !recovery && tag && sideW < 322 && volumeWidth > 72 {
		extra := min(322-sideW, volumeWidth-72)
		infoWidth = sideW + extra
		volumeWidth -= extra
	}
	// 失败时左侧胶囊最多 300；恢复入口放到标题下面一行，并排会把歌名挤到只剩几个字。
	if recovery {
		sideW = min(300, (available-minControls)/2)
		if !tag {
			// 折叠音量后右侧只需 154，余量优先给换源与错误详情。
			sideW = min(300, available-minControls-154)
		}
		infoWidth = sideW
	}
	controlsWidth := min(maxControls, max(minControls, available-2*sideW))
	if tr == nil {
		sideW = 0
	}
	fill := style.Palette.Background
	if open {
		fill = p.bg
	}
	glassy := a.glassOn(c)
	// 舞台和 MV 铺满窗口、底栏没有自己的底色：胶囊改用固定暗底，不把画面提亮，和舞台顶栏按钮同一材质。
	overPicture := glassy && open && (pane == paneStage || pane == paneMV) && !a.stageChromeLight()
	// 玻璃胶囊：底栏上的三组控件各占一块；玻璃关掉时只是同样的内边距，没有材质。
	capsule := func(top, right, bottom, left, width float32, children func()) {
		e := ui.Row().Style(style.Padding(top, right, bottom, left), style.Radius(barCapsuleRadius), style.Align(style.Center), style.Gap(4), style.Shrink(1), style.MinWidth(0))
		if width > 0 {
			e.Style(style.Width(width))
		}
		if glassy {
			if overPicture {
				e.Material(forcedGlass{interactive: true, dark: true})
			} else {
				e.Material(glass.Glass{Interactive: true})
			}
		}
		e.Children(children)
	}
	var bar ui.Element = ui.Row()
	if glassy && open && !grid && !a.stageChromeLight() {
		// 播放页是深色的：底栏跟着用深色主题的玻璃，浅色模式下白字才读得清。
		bar = ui.Themed(func() *ui.Theme { ensureSignal(&a.themesRev).Get(); return a.themes[1] }).Style(style.Background(style.Transparent), style.Direction(style.Horizontal), style.Align(style.Center))
	}
	bar = bar.Key("player-bar").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(playerBarHeight), style.Padding(0, pad), style.Gap(gap), style.Align(style.Center))
	// 两种墙的画布都止于底栏上沿，不能让浏览页的浅色软边缘透到白字下面。
	if !glassy || immersive || grid {
		bar.Style(style.Background(fill))
	}
	if open && pane == paneStage {
		stageControlFade(bar)
	}
	if tr != nil && !book {
		bar.ContextMenu(func(m *ui.Menu) {
			if a.playingPlaylistRow(tr) >= 0 {
				m.Item(T("Locate in Playlist")).Icon(menuIcon(iconTarget)).OnClick(a.locatePlayingSong)
			}
			a.songItems(tr, "")(m)
		})
	}
	bar.Children(func() {
		if glassy && !open {
			// 只让浏览内容渐隐；舞台和 MV 铺满窗口，不能在侧栏右侧叠一层页面底色。
			ui.Box().Key("bar-edge").Style(style.Position(style.Absolute), style.Top(-24), style.Left(func() float32 {
				// 软边缘只盖主区：侧栏面板占着左边那一列，盖上去会把面板下沿也抹掉。
				a.pageRev.Get()
				if a.inSettings() || a.route.page == pageVideoEditor || a.route.page == pageVideoPublish {
					return 0
				}
				return a.sidebarWidth(c.Size().Get().Width)
			}), style.Right(0), style.Bottom(0)).PassThrough(true).
				Draw(func(cp *ui.Painter, r ui.Rect) {
					// 先在播控上方淡出滚动内容，避免玻璃间隙中露出半行歌名。
					bg := cp.Theme().Background
					cp.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
						{Color: bg.Alpha(0), At: 0}, {Color: bg, At: 0.19},
					}}, 0)
				})
		} else if !glassy {
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(1), style.Background(p.hairline)).PassThrough(true)
		}
		a.lineLoopControl(p)
		leftCluster := func() {
			if tr == nil {
				a.collectionBadge(p, false)
				if a.local != nil && w >= 600 {
					label := T("Add a music folder")
					pillButton(iconFolder, label, style.Transparent, p.muted).Key("add-music-folder").Label(label).OnClick(a.addMusicFolder)
				} else {
					ui.Text(T("Not Playing")).Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true))
				}
				return
			}
			st := pl.Stream()
			source := a.actualPlaybackSourceName(tr, st, fb)
			label, glyph := T("Open Now Playing"), float32(180)
			if open {
				label, glyph = T("Close Now Playing"), 0
			}
			hovered := ui.NewSignal(false)
			toggle := func() {
				if !a.nowPlaying.Peek() && a.npPane.Peek() == paneWallGrid {
					a.npPane.Set(a.songReadingPane(tr))
				}
				a.nowPlaying.Set(!a.nowPlaying.Peek())
			}
			// 封面和歌名各自是打开播放页的按钮：失败态的恢复入口不能嵌在按钮里，否则读屏和键盘拿不到它们。
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(func() {
				cover := ui.ButtonBase().Key("info").Style(style.NoShrink(true)).FocusRing(false).Label(label).Tooltip(label).OnHover(hovered.Set).OnClick(toggle)
				if !book {
					cover.ContextMenu(func(*ui.Menu) { a.locatePlayingSong() })
				}
				cover.Children(func() {
					// 共用底栏盖在播放页上方，背后的封面动画不能替代这里的小封面。
					mini := ui.Box().Key("mini-cover").Ref(&a.barCover).Style(style.Width(48), style.Height(48), style.NoShrink(true), style.Radius(npFromRadius), style.Overflow(style.Clip))
					mini.Children(func() {
						// 换歌：旧封面留在原位，新封面淡入；上一首或下一首时两者按方向短滑。
						dir := float32(a.barCoverDir) * 16
						slide := func(from, to float32) style.Attr {
							return ui.LivePose(func() style.Transform { return style.Transform{X: from + (to-from)*a.barCoverProgress()} })
						}
						if prev := a.barCoverPrev; prev != "" {
							a.cover(prev, 120, 48, npFromRadius).Style(style.Position(style.Absolute), style.Top(0), style.Left(0), slide(0, -dir))
						}
						a.cover(tr.Album.ImageURL, 120, 48, npFromRadius).Style(style.Position(style.Absolute), style.Top(0), style.Left(0), slide(dir, 0), ui.LiveOpacity(a.barCoverProgress))
						ui.Show(hovered, func() {
							ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(npFromRadius), style.Align(style.Center), style.Justify(style.Center), style.Background(style.RGBA(0, 0, 0, 0.38)), style.TextColor(white)).Children(func() {
								ui.Icon(iconDown).Style(style.Width(18), style.Height(18), style.Rotate(glyph))
							})
						})
					})
				})
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					title := ui.ButtonBase().Key("info-title").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).FocusRing(false).Label(label).OnHover(hovered.Set).OnClick(toggle)
					title.Children(func() {
						a.playbackTitleRow(tr, 14, 1, p.text, p, tag)
					})
					ui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
						if sub, isErr := a.playbackStatusText(fb); sub != "" {
							ink := p.muted
							if isErr {
								ink = p.accent
							}
							ui.Text(sub).TooltipTruncated().Style(style.FontSize(12), style.TextColor(ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
						} else if book && tr.Album.Name != "" {
							ui.Text(tr.Album.Name).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).TooltipTruncated()
						} else if !recovery {
							a.artistLinks(tr, p.muted, p.text).Style(style.FontSize(12), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
						}
						if recovery {
							// 失败态：详情、换源和其他版本放在标题下面一行，歌名占满整列；原因文字排在入口前面，挤不下时截断。
							if fb.Failure != "" {
								a.playbackDetailsTrigger("bar", tr, fb, p.accent, p.hover, "", true, p.dark, false)
							}
							if book {
								return
							}
							a.playbackSwitchButton(tr, fb, p.accent, p.hover)
							a.alternativeButton(tr, fb, p.accent, p.hover)
							return
						}
						if source != "" && fb.Failure == "" {
							if book && tr.Album.Name != "" || tr.ArtistNames() != "" || fb.Stage != "" {
								ui.Text("·").Style(style.FontSize(12), style.TextColor(p.muted))
							}
							// 在线歌曲需同时看清实际来源和音质，长来源名可悬停查看。
							sourceText := ui.Text(source).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.MaxWidth(func() float32 {
								if w < 1000 {
									return 84
								}
								return 124
							}), style.Shrink(1), style.MinWidth(0))
							if !book && tr.ShowID == "" && tr.Source != local.ID && st != nil {
								sourceText.Style(style.NoShrink(true), style.MaxWidth(54))
							}
							a.originHint(sourceText, source)
						}
						if !book && tr.ShowID == "" && tr.Source != local.ID {
							a.playbackSwitchButton(tr, fb, p.accent, p.hover)
							if st != nil {
								a.qualityButton(tr, st, p)
							}
						}
					})
				})
			})
			// 失败时直接保留详情和换源入口，不能藏到二级菜单里。
			a.syncPlaybackDetailsState(tr, fb)
			if book {
				return
			}
			if w >= 720 && !recovery {
				heart := p.muted
				if onReading {
					heart = p.accent
				}
				if a.canFavorite(a.favoriteLib(tr), tr) {
					ui.Box().Key("bar-heart").Style(style.Width(26), style.Height(32), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						barButton(a.likeButton(tr, 16, heart, heart)).Style(style.Width(26), style.NoShrink(true))
						a.collectionBadge(p, true)
					})
				} else {
					a.collectionBadge(p, false)
				}
			} else {
				a.collectionBadge(p, false)
			}
			ui.Show(func() bool {
				return !onReading || tr.ShowID != "" || !playingCoverVisible(w, c.Size().Get().Height-playerBarHeight) || a.npDrawer.Get() != 0
			}, func() {
				if tr.ShowID != "" || tr.Unavailable {
					barButton(a.songMenu(tr, 16, p.muted)).Label(T("Song actions")).Tooltip(T("Song actions")).Style(style.NoShrink(true))
					return
				}
				a.quickShareButton(tr, p, true)
				a.playingSongMenu(tr, p)
			})
		}
		ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(infoWidth), style.Align(style.Center)).Children(func() {
			capsule(6, 10, 6, 6, max(sideW, infoWidth), leftCluster)
		})

		centerCluster := func() {
			// 播放键和进度条用强调色：强调色跟着在播封面走，首页和播放页看到的是同一种颜色。
			playBG, playInk := p.accent, p.onAccent
			a.transport(p.text, p.muted, p.accent, 18, playInk, playBG).Ref(&a.barScrub.above)
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(func() string { return clock(a.ps.pos.Get()) }).Style(style.FontSize(11), style.FontFeatures("tnum"), style.TextColor(p.muted), style.Width(36), style.TextAlign(style.End))
				fill := p.accent
				a.scrubber(&a.barScrub, p.press, fill, 15, p.accent).Style(style.Grow(1))
				ui.Text(func() string { return clock(a.ps.dur.Get()) }).Style(style.FontSize(11), style.FontFeatures("tnum"), style.TextColor(p.muted), style.Width(36))
			})
		}
		capsule(5, 12, 5, 12, 0, func() {
			ui.Column().Style(style.Width(controlsWidth), style.NoShrink(true), style.Gap(3), style.Align(style.Stretch)).Children(centerCluster)
		})

		readingButton := func() {
			ink := p.muted
			if open && regularPlayingPane(pane) {
				ink = p.accent
			}
			label, glyph := T("Lyrics"), paneLyrics
			if tr != nil && tr.ShowID != "" {
				label, glyph = T("About This Episode"), paneShow
			}
			button := pressGlass(ui.ButtonBase(), 6).Key("lyrics").Label(label).Tooltip(label).Disabled(tr == nil).Style(style.Width(30), style.Height(30), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.TextColor(ink), style.Hover(style.Background(p.hover)))
			barButton(button)
			if tr != nil && tr.ShowID == "" {
				a.lyricsHint(button, tr)
			}
			button.Children(func() { paneGlyph(glyph, 16) })
			button.OnClick(func() {
				if a.nowPlaying.Peek() && regularPlayingPane(a.npPane.Peek()) {
					a.nowPlaying.Set(false)
					return
				}
				a.closeNowPlayingDrawer()
				a.npPane.Set(a.songReadingPane(tr))
				a.nowPlaying.Set(true)
			})
		}
		rightCluster := func() {
			if books {
				a.bookSwitch(p, wide)
			}
			if book {
				a.speedButton("book-bar", p.muted, p.dark, false)
			}
			for _, key := range a.settings.Layout.order(barKeys) {
				if !book && a.settings.Layout.Hidden[key] && key != "options" {
					continue
				}
				switch key {
				case "lyrics":
					if !book {
						readingButton()
					}
				case "comments":
					if showComments {
						a.barCommentsButton(tr, p, wide)
					}
				case "queue":
					a.queueDrawerButton(p)
				case "volume":
					if tag && volumeWidth >= 48 {
						vol := p.text
						if onReading {
							vol = p.accent
						}
						a.volumeSlider(vol, p.press, volumeWidth)
					} else {
						a.volumeButton(p.text)
					}
				case "options":
					a.playerOptions(tr, p)
				}
			}
		}
		ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Justify(style.End), style.Align(style.Center)).Children(func() {
			capsule(15, 8, 15, 8, 0, rightCluster)
		})
	})
}

// 只有正在播放的档位打勾。曲目声明和未探测的档位都不能视为已取流。
func (a *app) qualityButton(tr *music.Track, stream *music.Stream, p palette) {
	actual := a.streamQualityText(stream)
	label := actual
	if stream.Quality == "" {
		label = T("Quality")
	}
	fb := a.pl.Feedback()
	button := ui.ButtonBase().Key("bar-quality").Label(T("Switch quality"))
	// 标签在底栏第二行，额外上移一行让出当前曲名和操作键。
	a.qualityHint(button, tr, stream, 34)
	button.
		Style(style.NoShrink(true), style.Height(18), style.PaddingX(5), style.Radius(5), style.Align(style.Center),
			style.Background(p.hover), style.Hover(style.Background(p.press))).Children(func() {
		ui.Text(label).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(p.muted), style.SingleLine(true), style.MaxWidth(60))
	}).Menu(func(m *ui.Menu) {
		if tr != a.pl.Current() || stream != a.pl.Stream() {
			return
		}
		audio := a.pl.AudioTrack()
		for _, q := range qualityLevels {
			current := playbackQualityLevel(stream.Quality) == q.level
			status := T("Unverified · try this quality")
			switch {
			case current:
				status = T("Playing this quality")
			case a.pl.RequestedQuality() == q.level:
				status = Tf("Actual quality: %s", actual)
			case slices.Contains(audio.Qualities, q.level):
				status = T("Listed by source · unverified")
			}
			m.Item(T(q.label)).Subtitle(status).Checked(current).OnClick(func() {
				if tr != a.pl.Current() || stream != a.pl.Stream() || a.pl.RequestedQuality() == q.level && current {
					return
				}
				a.pl.SwitchQuality(fb, q.level, func(error) { a.say(T("Couldn't switch quality. The current audio is unchanged.")) })
			})
		}
	})
}

func (a *app) playerOptions(tr *music.Track, p palette) {
	label := T("More playback options")
	open := ui.NewSignal(ensureSignal(&a.sleep.open).Peek() && a.sleep.anchor == "bar" || a.playbackDetailsOpen && a.playbackDetailsAnchor == "bar-options")
	a.holdStageControls(open)
	button := barButton(iconButton(iconMore, 16, p.muted, label)).Key("playback-options").Tooltip(label).OnClick(func() { open.Set(!open.Peek()) })
	a.popover(button, open, func(panel ui.Element) {
		panel.Key("player-options").Style(style.Padding(10), style.Gap(4), style.Background(p.subtle), style.Radius(12), style.BorderWidth(1), style.BorderColor(p.hairline))
		if a.npDarkSurface() {
			// 压在深色播放页上时玻璃底色也要是深色的，否则浅色系统主题下底色和图标都是浅的。
			a.npDarkGlass(panel)
		}
		ui.OnCleanup(func() {
			if !open.Peek() {
				if a.sleep.anchor == "bar" {
					a.sleep.open.Set(false)
				}
				if a.playbackDetailsAnchor == "bar-options" {
					a.playbackDetailsOpen = false
				}
			}
		})
		ui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
			if a.inAudiobook() {
				a.voiceButton("bar", p.muted, p.dark, false)
			} else {
				a.speedButton("bar", p.muted, p.dark, false)
			}
			a.sleepTimerButton("bar", p.muted, p.dark, false)
			ui.Dynamic(func() {
				a.aiRev.Get()
				a.pageRev.Get()
				for _, r := range a.collections.rows {
					if r.valid(a) && r.section() >= 0 {
						iconButton(iconHistory, 16, p.muted, T("Open collection queue")).Key("show-collections").Tooltip(T("Collection queue")).OnClick(func() { open.Set(false); a.toggleCollections() })
						break
					}
				}
			})
			if tr != nil && !a.inAudiobook() {
				ui.Show(func() bool {
					return ui.Current().Size().Get().Width < 720 || tr.Unavailable || a.pl.Feedback().Failure != ""
				}, func() { a.likeButton(tr, 16, p.muted) })
			}
		})
		if tr != nil && !a.nowPlaying.Peek() {
			fb := a.pl.Feedback()
			if outcome := a.playbackOutcomeText(tr, a.pl.Stream(), fb); outcome != "" && fb.Failure == "" {
				a.playbackDetailsTrigger("bar-options", tr, fb, p.text, p.hover, outcome, true, p.dark, false)
			}
		}
	}, ui.Placement{Side: ui.SideTop, Align: style.End, Offset: (playerBarHeight-32)/2 + 8})
}

// 英文标记需要完整单词，否则 Alive、Liverpool 等也会被误判为 Live。
var versionMarker = regexp.MustCompile(`(?i)\b(live|acoustic|instrumental|remix|demo|remaster(ed)?|version)\b` +
	"|\u73b0\u573a|\u6f14\u5531\u4f1a|\u4e0d\u63d2\u7535|\u4f34\u594f|\u6df7\u97f3|\u7eaf\u97f3\u4e50|\u5f55\u97f3\u5ba4|\u7248$")

// 将短版本后缀单独排版，长歌名省略时仍能区分现场版和录音室版。
func playbackTitle(name string) (string, string) {
	stem, suffix := name, ""
	for _, pair := range [][2]string{{"(", ")"}, {"（", "）"}, {"[", "]"}, {"【", "】"}, {" - ", ""}} {
		if i := strings.LastIndex(name, pair[0]); i > 0 && strings.HasSuffix(name, pair[1]) {
			stem, suffix = strings.TrimSpace(name[:i]), strings.TrimSpace(strings.TrimSuffix(name[i+len(pair[0]):], pair[1]))
			break
		}
	}
	if suffix != "" && stem != "" && len([]rune(suffix)) <= 18 && versionMarker.MatchString(suffix) {
		return stem, suffix
	}
	return name, ""
}

// 不传 tag 时照旧拆出版本后缀；传 false 时整串歌名一起省略，留给歌名的位置不够时标签会把它挤没。
func (a *app) playbackTitleRow(tr *music.Track, size float32, lines int, ink style.Color, p palette, tag ...bool) {
	name, version := tr.Name, ""
	if len(tag) == 0 || tag[0] {
		name, version = playbackTitle(tr.Name)
	}
	ui.Row().Style(style.Align(style.Center), style.Gap(4), style.MinWidth(0)).Children(func() {
		label := ui.Text(name).Style(style.FontSize(size), style.FontWeight(600), style.TextColor(ink), style.SingleLine(lines == 1), style.MaxLines(lines), style.MinWidth(0), style.Shrink(1))
		a.trackHint(label, tr)
		if lines > 1 {
			label.Style(style.Font(titleFont))
		}
		if version != "" {
			badge := ui.Text(version).Style(style.FontSize(11), style.TextColor(p.muted), style.SingleLine(true), style.MaxWidth(68), style.NoShrink(true), style.Padding(0, 3), style.BorderWidth(1), style.BorderColor(p.hairline), style.Radius(3))
			a.versionHint(badge, tr)
		}
	})
}

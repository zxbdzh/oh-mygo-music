package app

import (
	"math"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// The stage shows lyrics as Folia's classic visualizer does: one line at a
// time, its words scattered a little, each springing in as it is sung,
// lighting up with a glow, then settling and drifting. Everything follows
// from where playback is, so seeking shows the same frame playing would.

// wordShape is where a word sits and leans, the same for a line each time;
// last says it ends its line.
type wordShape struct {
	x, y, rotate, scale, drift float32
	margin, width              float32
	last                       bool
}

// lineRandom is a small random number generator seeded by a line and a word,
// so a line is laid out the same way every time it shows.
func lineRandom(seed, offset float64) float32 {
	x := math.Sin(seed+offset) * 10000
	return float32(x - math.Floor(x))
}

// springStep is how far a critically-ish damped spring (stiffness 200,
// damping 20, Folia's) has gone towards its target t seconds after it set
// off: it overshoots a little and settles in about half a second.
func springStep(t float32) float32 {
	if t <= 0 {
		return 0
	}
	e := float32(math.Exp(-10 * float64(t)))
	return 1 - e*(float32(math.Cos(10*float64(t)))+float32(math.Sin(10*float64(t))))
}

func clamp01(v float32) float32 { return min(1, max(0, v)) }

func lerp(a, b, t float32) float32 { return a + (b-a)*t }

func easeOutCubic(t float32) float32 {
	t = clamp01(t)
	return 1 - (1-t)*(1-t)*(1-t)
}

// stageShapes lays out the words of a line at font size f.
func stageShapes(l *lyrics.Line, f float32) []wordShape {
	c := ui.Current()
	seed := float64(l.At / time.Millisecond)
	shapes := make([]wordShape, len(l.Words))
	widths := make([]float32, len(l.Words))
	for i, w := range l.Words {
		widths[i] = c.ShapeText(w.Text, mygostyle.Of(mygostyle.FontSize(f), mygostyle.FontWeight(800)), 0).Width
	}
	for i := range l.Words {
		ws := seed + float64(i)
		shapes[i] = wordShape{
			width:  widths[i],
			x:      (lineRandom(ws, 1) - 0.5) * 36,
			y:      (lineRandom(ws, 2) - 0.5) * 36,
			rotate: (lineRandom(ws, 3) - 0.5) * 10,
			scale:  1.1 + lineRandom(ws, 4)*0.2,
			drift:  (lineRandom(ws, 5) - 0.5) * 10,
		}
	}
	spaceWords(shapes, widths, f*0.08)
	if len(shapes) > 0 {
		shapes[len(shapes)-1].last = true
	}
	return shapes
}

// spaceWords leaves room after each word, so that a word swelling as it
// is sung does not run into the next: half of each one's growth, and how
// far it is moved towards the next, as Folia spaces them, and gap.
func spaceWords(shapes []wordShape, widths []float32, gap float32) {
	for i := range shapes {
		grow := widths[i] * (shapes[i].scale*1.4 - 1) / 2
		next, toward := float32(0), float32(0)
		if i+1 < len(shapes) {
			next = widths[i+1] * (shapes[i+1].scale*1.4 - 1) / 2
			toward = shapes[i].x - shapes[i+1].x
		}
		shapes[i].margin = max(2*gap, grow+next+toward+gap)
	}
}

// stage shows the lyrics of tr on the whole stage.
func (a *app) stage(tr *music.Track, accent mygostyle.Color) {
	// 歌词按时间推进，靠一条定时信号让下面的 Dynamic 重建，替代 0.9 的隐式重绘。
	tick := ui.NewSignal(0)
	ui.Dynamic(func() {
		tick.Get()
		a.stageTrialRev.Get()
		a.ps.lyricsRev.Get()
		a.ps.playing.Get()
		a.ps.seekRev.Get()
		a.stageView(tr, accent, tick)
	})
}

// stageView 画出舞台；每次重建都会为下一次换句/换字预约一次重建。
func (a *app) stageView(tr *music.Track, accent mygostyle.Color, tick *ui.Signal[int]) {
	c := ui.Current()
	pl := a.pl
	lines, loaded := pl.Lyrics()
	look := a.stageLookFor(tr)
	lines = a.stageLyricsWith(tr, lines, look.Language)
	sz := c.Size().Get()
	w, h := sz.Width, sz.Height
	left, right := a.stageEditorInset(w), a.playingDrawerInset(w)
	w -= left + right
	f := min(64, max(36, w*0.045)) * look.FontScale
	box := ui.Box().Key("stage").Style(mygostyle.Grow(1), mygostyle.MarginStart(left), mygostyle.MarginEnd(right), mygostyle.Overflow(mygostyle.Clip))
	if bounds := box.LayoutBounds(); bounds.W > 0 && bounds.H > 0 {
		h = bounds.H
	} else {
		h = max(1, h-160)
	}
	a.npRise(box, 1)
	if look.Style == "mod:blank:blank" {
		return
	}
	// 间奏短评单独绘制，避免与译文叠在一起。
	dim, quiet, quietWait := a.quietShown(tr, lines, loaded)
	scheduleIn(tick, quietWait)
	if len(lines) == 0 {
		box.Children(func() {
			defer a.stageQuiet(dim, f, w)
			if quiet && dim > 0.98 {
				return
			}
			quietUnder(ui.Column().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)), dim).Children(func() {
				if !loaded {
					stageSkeleton(npShimmer(), f, w)
					return
				}
				a.emptyLyricsView(tr, a.stagePalette.ink.primary)
			})
		})
		return
	}
	// 歌词、译文、热评和前奏共用校准后的时间；音频进度条仍读播放器。
	style := look.Style
	preparing := a.stageWeb.open && !a.stageWeb.presented
	pos := a.lyricPosition()
	cur := lyrics.Index(lines, pos)
	// Under a hot comment there is nothing to move: the quiet asks for
	// the frame where it ends.
	if pl.Playing() && !c.WindowHidden().Get() && !(quiet && dim > 0.98) {
		lead := 80 * time.Millisecond
		wait := 0 * time.Second
		switch {
		case preparing || c.Preferences().ReduceMotion:
			wait = time.Duration(float64(stageBoundaryWait(lines, cur, pos)) / max(0.5, pl.Speed()))
		case (style == "fume" || style == "cadenza") && cur >= 0 && pos < lines[cur].End+900*time.Millisecond:
			wait = time.Second / 30 // 逐字发光要跟上，按 30 帧预约
		default:
			wait = stageNextFrame(lines, cur, pos, lead, pl.Speed())
		}
		scheduleIn(tick, wait)
	}

	// Japanese lyrics are drawn in a Japanese font, kanji and kana alike;
	// their translations in the app's language.
	lang := a.stageDisplay.textLang
	box.Children(func() {
		defer a.stageQuiet(dim, f, w)
		if quiet && dim > 0.98 {
			return
		}
		quietUnder(ui.Box().Key("sung").Lang(lang).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Overflow(mygostyle.Clip)).PassThrough(true), dim).Children(func() {
			// 暂停在换句点时媒体时间不再前进，上一句会一直叠在当前句上。
			if !preparing && pl.Playing() && cur > 0 && !c.Preferences().ReduceMotion && style != "fume" && style != "cadenza" {
				gone := float32((pos - lines[cur].At).Seconds()) / 0.4
				if gone < 1 {
					a.stageLine(&lines[cur-1], pos, f, w, h, 1-easeOutCubic(gone), accent)
				}
			}
			switch {
			case cur < 0:
				a.interlude(tr, accent, pos, 0, lines[0].At)
			case cur+1 < len(lines) && pos > lines[cur].End+time.Second && lines[cur+1].At-lines[cur].End > 4*time.Second:
				// A long break before the next line.
				a.interlude(tr, accent, pos, lines[cur].End, lines[cur+1].At)
			case preparing:
				// 首绘前直接显示完整一句，避免只看见半截逐字入场，也不必预排另一套特效。
				ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Padding(0, 32), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center)).Children(func() {
					ui.Text(lines[cur].Text).Style(mygostyle.FontSize(f), mygostyle.FontWeight(700), mygostyle.TextAlign(mygostyle.Center), mygostyle.TextColor(a.stagePalette.ink.primary))
				})
			case style == "fume":
				// 底栏上方还有译文与下一句叠层，镜头区要让出这段，否则下一句的第二行会贴到译文上。
				room := float32(84)
				if lines[cur].Translation != "" || cur+1 < len(lines) {
					// 66：译文一行加下一句一行的高度，再留 16px。
					room = 24 + 66
					if ensureSignal(&a.controlsVisible).Peek() {
						room += playerBarHeight
					}
				}
				a.fumeStage(lines, cur, pos, w, max(1, h-84), look.FontScale, accent, room)
			default:
				if pl.Playing() && style == "cadenza" && cur > 0 && pos < lines[cur].At+220*time.Millisecond && !c.Preferences().ReduceMotion {
					// 旧字群向上远离并先淡出，当前句保持在焦点位置。
					k := clamp01(float32((pos - lines[cur].At).Seconds() / 0.22))
					prev := a.lineLayout(&lines[cur-1], f, w, h)
					ui.Box().Key("cloud-trace").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(66), mygostyle.Overflow(mygostyle.Clip)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
						r.Y -= h * (0.14 + 0.08*k)
						drawCadenza(p, r, prev.cloud, pos, lines[cur-1].WordsSource, 0.22*(1-k), 0, a.stagePalette.ink.primary, accent)
					})
				}
				a.stageLine(&lines[cur], pos, f, w, h, 1, accent)
				if style == "cadenza" && cur+1 < len(lines) {
					a.lineLayout(&lines[cur+1], f, w, h)
				}
			}

			// 原生律动铺满窗口，唤出公共底栏时要给译文和下一句留出位置。
			controls := ensureSignal(&a.controlsVisible)
			bottom := func() float32 {
				if controls.Get() {
					return 24 + playerBarHeight
				}
				return 24
			}
			ui.Column().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(bottom), mygostyle.Align(mygostyle.Center), mygostyle.Gap(8)).PassThrough(true).Children(func() {
				if cur >= 0 && lines[cur].Translation != "" {
					ui.Text(lines[cur].Translation).Key("translation").Lang(c.Locale()).Style(mygostyle.FontSize(18), mygostyle.FontWeight(600), mygostyle.TextColor(a.stagePalette.ink.secondary), mygostyle.TextAlign(mygostyle.Center))
				}
				// 律动舞台自己把下一句画成暗行，底部不再重复同一句。
				if cur+1 < len(lines) && style != "fume" {
					color := a.stagePalette.ink.secondary
					if a.stagePalette.ink.bg.A == 0 {
						color = white.Alpha(0.5)
					}
					ui.Text(lines[cur+1].Text).Key("next").Style(mygostyle.FontSize(14), mygostyle.TextColor(color), mygostyle.TextAlign(mygostyle.Center), mygostyle.SingleLine(true))
				}
			})
		})
	})
}

// Reduce Motion keeps lyric changes but sleeps between word boundaries.
func stageBoundaryWait(lines []lyrics.Line, current int, position time.Duration) time.Duration {
	wait := time.Second
	for index := max(current, 0); index <= min(current+1, len(lines)-1); index++ {
		line := lines[index]
		for _, word := range line.Words {
			for _, boundary := range []time.Duration{word.Start, word.End} {
				if boundary > position {
					wait = min(wait, boundary-position)
				}
			}
		}
		for _, boundary := range []time.Duration{line.At, line.End} {
			if boundary > position {
				wait = min(wait, boundary-position)
			}
		}
	}
	return max(20*time.Millisecond, wait+20*time.Millisecond)
}

// stageNextFrame 算出舞台下一次重算该等多长：词在弹入或发光时尽快，
// 只在漂移时一秒几次，其余等下一个词到来（提前 lead）。整首歌大部分是慢的那种。
func stageNextFrame(lines []lyrics.Line, cur int, pos, lead time.Duration, speed float64) time.Duration {
	if cur < 0 {
		if len(lines) > 0 {
			return min(100*time.Millisecond, time.Duration(float64(lines[0].At-pos)/max(0.5, speed)))
		}
		return 0
	}
	next, drifting := time.Duration(-1), false
	for i := max(cur-1, 0); i <= min(cur+1, len(lines)-1); i++ {
		for _, w := range lines[i].Words {
			start, end := w.Start-lead, max(w.End, w.Start+150*time.Millisecond)
			switch {
			case pos >= start && pos < max(start+700*time.Millisecond, end+900*time.Millisecond):
				// 弹入、填充或余晖期间按帧重算，等价于 0.9 的 AnimationFrame。
				return time.Second / 60
			case pos >= end && pos < end+5*time.Second:
				drifting = true
			case pos < start && (next < 0 || start-pos < next):
				next = start - pos
			}
		}
	}
	wait := 100 * time.Millisecond // the drift, and the breathing of a break
	if !drifting && next > 0 {
		wait = min(time.Duration(float64(next)/max(0.5, speed)), 250*time.Millisecond)
	}
	if !drifting && next < 0 && cur == len(lines)-1 {
		return 0 // 最后一句之后不再预约
	}
	return wait
}

// stageLine shows the words of l as they are at pos, the whole line at
// opacity fade.
func (a *app) stageLine(l *lyrics.Line, pos time.Duration, f, w, h, fade float32, accent mygostyle.Color) {
	if a.stageStyleFor(a.pl.Current()) == "cadenza" {
		layout := a.lineLayout(l, f, w, h)
		motion := a.stageMotion()
		ui.Box().Key(l).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(66), mygostyle.Overflow(mygostyle.Clip)).Label(l.Text).PassThrough(true).
			Draw(func(p *ui.Painter, r ui.Rect) {
				drawCadenza(p, r, layout.cloud, pos, l.WordsSource, fade, motion, a.stagePalette.ink.primary, accent)
			})
		return
	}
	if len(l.Words) == 0 {
		ui.Column().Key(l.At).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Padding(32, 64), mygostyle.Opacity(fade)).PassThrough(true).Children(func() {
			ui.Text(l.Text).Style(mygostyle.FontSize(f), mygostyle.FontWeight(700), mygostyle.TextAlign(mygostyle.Center), mygostyle.TextColor(a.stagePalette.ink.primary))
		})
		return
	}
	switch a.stageStyleFor(a.pl.Current()) {
	case "partita":
		a.partitaLine(l, pos, f, w, h, fade, accent)
		return
	}
	seed := float64(l.At / time.Millisecond)
	layout := a.lineLayout(l, f, w, h)
	shapes, f := layout.shapes, layout.size
	motion := a.stageMotion()
	// Where the line sits: to one side or the middle, a little up or down.
	justify := []mygostyle.Alignment{mygostyle.Start, mygostyle.Center, mygostyle.End}[int(seed)%3]
	lift := []float32{-0.14, 0, 0.12}[int(seed*2)%3] * h

	ui.Row().Key(l).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(60), mygostyle.Padding(0, w*0.1), mygostyle.Wrap(true), mygostyle.Justify(justify), mygostyle.AlignContent(mygostyle.Center), mygostyle.Align(mygostyle.Center), mygostyle.Opacity(fade), mygostyle.Translate(0, lift*motion)).
		PassThrough(true).Children(func() {
		for i, word := range l.Words {
			a.stageWord(word, shapes[i], pos, f, motion, accent, !l.WordsSource)
		}
	})
}

// stageWord shows a word as it is at pos: waiting to be sung, being sung,
// or sung.
func (a *app) stageWord(word lyrics.Word, s wordShape, pos time.Duration, f, motion float32, accent mygostyle.Color, estimated bool) {
	const lookahead = 80 * time.Millisecond
	start := word.Start - lookahead
	end := max(word.End, word.Start+150*time.Millisecond)
	since := float32((pos - start).Seconds())
	after := float32((pos - end).Seconds())
	singing := float32(max(0.08, (end - word.Start).Seconds()))

	// Waiting: small, off to the side, turned and unseen.
	x := s.x + float32(math.Sin(float64(s.y)))*100
	y := s.y + float32(math.Cos(float64(s.x)))*50
	scale, rotate, opacity, blur := float32(0.5), s.rotate+20, float32(0), float32(10)
	primary := a.stagePalette.ink.primary
	color := primary.Alpha(0.5)
	glow := float32(0)
	if since > 0 {
		// Sung: springing to its place, larger, sharp, filling with light.
		e := springStep(since)
		x, y = lerp(x, s.x, e), lerp(y, s.y, e)
		scale, rotate = lerp(0.5, s.scale*1.4, e), lerp(s.rotate+20, s.rotate, e)
		opacity = clamp01(since / 0.1)
		blur = 10 * (1 - clamp01(since/0.2))
		color = primary.Alpha(lerp(0.5, 1, clamp01(since/singing)))
		glow = clamp01(since / max(0.08, 0.3*singing))
	}
	if after > 0 {
		// Past: back to its size, a little dimmer, drifting as it rests.
		q := easeOutCubic(after / 0.5)
		scale = lerp(s.scale*1.4, s.scale, q)
		opacity = lerp(1, 0.82, q)
		rotate = s.rotate + s.drift*clamp01(after/5)
		color = primary.Alpha(lerp(1, 0.5, easeOutCubic(after/0.8)))
		glow = 1 - clamp01(after/0.9)
	}

	if motion == 0 || estimated && since <= 0 {
		color = a.stagePalette.ink.secondary
		if !estimated && pos >= word.Start && pos < word.End {
			color = accent
		}
		ui.Text(word.Text).Style(mygostyle.MarginEnd(s.margin), mygostyle.FontSize(f), mygostyle.FontWeight(800), mygostyle.NoWrap(true), mygostyle.TextColor(color))
		return
	}
	scale = 1 + (scale-1)*motion
	if estimated {
		opacity = max(0.72, opacity)
		x, y, rotate, blur = 0, 0, 0, 0
		scale = 1 + (scale-1)*0.25
	}
	if a.stagePalette.ink.bg.A != 0 {
		color = a.stagePalette.ink.secondary
		if pos >= word.Start && pos < word.End {
			color = primary
		}
	}
	// 极短词至少在自己的拍点出现；长快句不会因入场淡化尚未完成而漏读。
	if pos >= word.Start && pos < word.End && word.End-word.Start < 180*time.Millisecond {
		opacity = 1
		blur = 0
	}
	box := ui.Box().Style(mygostyle.MarginEnd(s.margin), mygostyle.Opacity(opacity)).Style(mygostyle.Translate(x*motion, y*motion), mygostyle.Rotate(rotate*motion), mygostyle.Scale(scale))
	box.Children(func() {
		if glow > 0.01 {
			// The glow: the word again, in light, blurred around it.
			ui.Text(word.Text).Key("glow").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.FontSize(f), mygostyle.FontWeight(800), mygostyle.NoWrap(true), mygostyle.TextColor(accent.Alpha(min(1, 0.85*glow*motion)))).Blur(f * 0.2).PassThrough(true)
		}
		// 柔光在后、正文在前，活跃字的字骨仍清晰。
		text := ui.Text(word.Text).Key("body").Style(mygostyle.FontSize(f), mygostyle.FontWeight(800), mygostyle.NoWrap(true), mygostyle.TextColor(color))
		if blur*motion > 0.3 {
			text.Blur(blur * motion)
		}
	})
	if a.settings.StageSparks && motion > 0 {
		stageSparks(box, float32((pos - word.Start).Seconds()), float64(word.Start/time.Millisecond), s.last, accent)
	}
}

// 间奏按播放位置衔接下一句；暂停或 Seek 不依赖壁钟，热评仍由上层淡入覆盖。
func (a *app) interlude(track *music.Track, accent mygostyle.Color, pos, from, to time.Duration) {
	progress := clamp01(float32((pos - from).Seconds() / max(0.1, (to-from).Seconds())))
	motion := a.stageMotion()
	energy := float32(0)
	if bands, available := a.pl.Levels(); available {
		for _, value := range bands {
			energy += value / float32(len(bands))
		}
	}
	breath := 1 + motion*(0.018*float32(math.Sin(pos.Seconds()*1.1))+0.045*clamp01(energy))
	ui.Column().Key("interlude").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(26)).PassThrough(true).Children(func() {
		ui.Box().Key("interlude-cover").Style(mygostyle.Scale(breath)).Children(func() { a.cover(track.Album.ImageURL, 400, 164, 18) })
		ui.Box().Style(mygostyle.Width(164), mygostyle.Height(2)).Draw(func(p *ui.Painter, bounds ui.Rect) {
			p.Fill(bounds, white.Alpha(0.15), 1)
			bounds.W *= progress
			p.Fill(bounds, accent.Alpha(0.8), 1)
		})
	})
}

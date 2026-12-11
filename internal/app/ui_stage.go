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
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		widths[i], _ = c.MeasureText(0, ui.Span{Text: w.Text, Style: mygostyle.Of(mygostyle.FontSize(f), mygostyle.FontWeight(800))})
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
	c := ui.Current()
	pl := a.pl
	lines, loaded := pl.Lyrics()
	lines = a.stageLyrics(tr, lines)
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, h := sz.Width, sz.Height
	f := min(64, max(36, w*0.045))
	box := ui.Box().Key("stage").Style(mygostyle.Grow(1))
	if bounds := box.LayoutBounds(); bounds.W > 0 && bounds.H > 0 {
		w, h = bounds.W, bounds.H
	} else {
		h = max(1, h-160)
	}
	a.npRise(box, 1)
	// In a quiet part a hot comment takes the middle, the lyrics nearly
	// gone under it (ui_quiet.go).
	dim, quiet := a.quietShown(box, tr, lines, loaded)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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
				// TODO(mygo 1.0): .TextColor(a.stagePalette.ink.secondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("No lyrics. Enjoy the music.")).Style(mygostyle.FontSize(28), mygostyle.FontWeight(800), mygostyle.TextColor(a.stagePalette.ink.secondary))
			})
		})
		return
	}
	// 歌词、译文、热评和前奏共用校准后的时间；音频进度条仍读播放器。
	// AI 为这首歌选过样式时以它的选择为准，否则用全局设置。
	style := a.stageStyleFor(tr)
	pos := a.lyricPosition()
	cur := lyrics.Index(lines, pos)
	// Under a hot comment there is nothing to move: the quiet asks for
	// the frame where it ends.
	// TODO(mygo 1.0): c.WindowHidden() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	if pl.Playing() && !c.WindowHidden() && !(quiet && dim > 0.98) {
		lead := 80 * time.Millisecond
		if c.Preferences().ReduceMotion {
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(time.Duration(float64(stageBoundaryWait(lines, cur, pos)) / max(0.5, pl.Speed())))
		} else if (style == "fume" || style == "cadenza") && cur >= 0 && pos < lines[cur].End+900*time.Millisecond {
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(time.Second / 30)
		} else {
			stageNextFrame(lines, cur, pos, lead, pl.Speed())
		}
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
			// The line before goes as the new one comes.
			if cur > 0 && !c.Preferences().ReduceMotion && style != "fume" && style != "cadenza" {
				gone := float32((pos - lines[cur].At).Seconds()) / 0.4
				if gone < 1 {
					a.stageLine(&lines[cur-1], pos, f, w, h, 1-easeOutCubic(gone), accent)
				}
			}
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch {
			case cur < 0:
				a.interlude(tr, accent, pos, 0, lines[0].At)
			case cur+1 < len(lines) && pos > lines[cur].End+time.Second && lines[cur+1].At-lines[cur].End > 4*time.Second:
				// A long break before the next line.
				a.interlude(tr, accent, pos, lines[cur].End, lines[cur+1].At)
			case style == "fume":
				a.fumeStage(lines, cur, pos, w, max(1, h-84), accent)
			default:
				if style == "cadenza" && cur > 0 && pos < lines[cur].At+220*time.Millisecond && !c.Preferences().ReduceMotion {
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

			// The translation, and the line coming next, along the foot.
			ui.Column().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(24), mygostyle.Align(mygostyle.Center), mygostyle.Gap(8)).PassThrough(true).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if cur >= 0 && lines[cur].Translation != "" {
					// TODO(mygo 1.0): .TextColor(a.stagePalette.ink.secondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(lines[cur].Translation).Key("translation").Lang(c.Locale()).Style(mygostyle.FontSize(18), mygostyle.FontWeight(600), mygostyle.TextColor(a.stagePalette.ink.secondary), mygostyle.TextAlign(mygostyle.Center))
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if cur+1 < len(lines) {
					color := a.stagePalette.ink.secondary
					if a.stagePalette.ink.bg.A == 0 {
						color = white.Alpha(0.32)
					}
					// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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

// stageNextFrame asks for the next frame of the stage as soon as it
// changes: at once while a word springs in or its glow changes, a few
// times a second while words only drift, and else when the next word is
// due, lead before it. Most of a song is the slow kind.
func stageNextFrame(lines []lyrics.Line, cur int, pos, lead time.Duration, speed float64) {
	c := ui.Current()
	if cur < 0 {
		if len(lines) > 0 {
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(min(100*time.Millisecond, time.Duration(float64(lines[0].At-pos)/max(0.5, speed))))
		}
		return
	}
	next, drifting := time.Duration(-1), false
	for i := max(cur-1, 0); i <= min(cur+1, len(lines)-1); i++ {
		for _, w := range lines[i].Words {
			start, end := w.Start-lead, max(w.End, w.Start+150*time.Millisecond)
			switch {
			case pos >= start && pos < max(start+700*time.Millisecond, end+900*time.Millisecond):
				// Springing in, filling, or its glow fading.
				// TODO(mygo 1.0): c.AnimationFrame is gone: an animated value (ui.NewAnimated, ui.Spring) or ui.OnFrame asks for frames while it moves; in a Draw, p.RepaintNext()
				c.AnimationFrame()
				return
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
		return
	}
	// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
	c.After(wait)
}

// stageLine shows the words of l as they are at pos, the whole line at
// opacity fade.
func (a *app) stageLine(l *lyrics.Line, pos time.Duration, f, w, h, fade float32, accent mygostyle.Color) {
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.stageStyleFor(a.pl.Current()) == "cadenza" {
		layout := a.lineLayout(l, f, w, h)
		motion := a.stageMotion()
		ui.Box().Key(l).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(66), mygostyle.Overflow(mygostyle.Clip)).Label(l.Text).PassThrough(true).
			Draw(func(p *ui.Painter, r ui.Rect) {
				drawCadenza(p, r, layout.cloud, pos, l.WordsSource, fade, motion, a.stagePalette.ink.primary, accent)
			})
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(l.Words) == 0 {
		ui.Column().Key(l.At).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Padding(32, 64), mygostyle.Opacity(fade)).PassThrough(true).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.stagePalette.ink.primary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
	// Where the line sits: to one side or the middle, a little up or down.
	justify := []mygostyle.Alignment{mygostyle.Start, mygostyle.Center, mygostyle.End}[int(seed)%3]
	lift := []float32{-0.14, 0, 0.12}[int(seed*2)%3] * h

	// TODO(mygo 1.0): .Justify(justify) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Justify(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
	ui.Row().Key(l).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(60), mygostyle.Padding(0, w*0.1), mygostyle.Wrap(true), mygostyle.Justify(justify), mygostyle.AlignContent(mygostyle.Center), mygostyle.Align(mygostyle.Center), mygostyle.Opacity(fade)).Translate(0, lift*a.stageMotion()).
		PassThrough(true).Children(func() {
		for i, word := range l.Words {
			// TODO(mygo 1.0): stageWord no longer takes a context: give the key to the element it makes with .Key
			a.stageWord(word, shapes[i], pos, f, accent, !l.WordsSource)
		}
	})
}

// stageWord shows a word as it is at pos: waiting to be sung, being sung,
// or sung.
func (a *app) stageWord(word lyrics.Word, s wordShape, pos time.Duration, f float32, accent mygostyle.Color, estimated bool) {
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

	motion := a.stageMotion()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if motion == 0 || estimated && since <= 0 {
		color = a.stagePalette.ink.secondary
		if !estimated && pos >= word.Start && pos < word.End {
			color = accent
		}
		// TODO(mygo 1.0): .MarginEnd(s.margin) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MarginEnd(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
	// TODO(mygo 1.0): .MarginEnd(s.margin) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MarginEnd(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
	box := ui.Box().Style(mygostyle.MarginEnd(s.margin), mygostyle.Opacity(opacity)).Translate(x*motion, y*motion).Rotate(rotate*motion).Scale(scale, scale)
	box.Children(func() {
		if glow > 0.01 {
			// The glow: the word again, in light, blurred around it.
			// TODO(mygo 1.0): .TextColor(accent.Alpha(min(1, 0.85*glow*motion))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(word.Text).Key("glow").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.FontSize(f), mygostyle.FontWeight(800), mygostyle.NoWrap(true), mygostyle.TextColor(accent.Alpha(min(1, 0.85*glow*motion)))).Blur(f * 0.2).PassThrough(true)
		}
		// 柔光在后、正文在前，活跃字的字骨仍清晰。
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
		// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
		ui.Box().Key("interlude-cover").Scale(breath, breath).Children(func() { a.cover(track.Album.ImageURL, 400, 164, 18) })
		ui.Box().Style(mygostyle.Width(164), mygostyle.Height(2)).Draw(func(p *ui.Painter, bounds ui.Rect) {
			p.Fill(bounds, white.Alpha(0.15), 1)
			bounds.W *= progress
			p.Fill(bounds, accent.Alpha(0.8), 1)
		})
	})
}

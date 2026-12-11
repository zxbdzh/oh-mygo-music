package app

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// wallPalette 是墙从当前封面推出来的整套配色：底色、两团光晕、按钮和
// 描边的强调色、文字色，以及普通封面叠的染色。换歌时整套在 450ms 里
// 渐变，和 MyMusic 换歌时整个界面换配色的观感一致。
type wallPalette struct {
	bg, glowA, glowB  style.Color
	accent, accentInk style.Color
	deep, deepInk     style.Color
	chip, chipInk     style.Color
	ink, sub          style.Color
	tintColor         style.Color
	tint              float32
}

const (
	// wallPaletteFade 是换歌后配色走完的时间。
	wallPaletteFade = 450 * time.Millisecond
	// wallNeutralTint 是还没有封面主色时的起点，保持原来的青色，等封面
	// 到了再渐变过去，不先闪成灰的。
	wallNeutralTint = "#8DEAF3"
)

// wallPaletteOf 把封面的主色推成墙的一套颜色。灰黑封面没有可用色相，
// 退回冷蓝；亮度压得很低，卡片和白色文字始终有足够对比。
func wallPaletteOf(tint style.Color, alpha float32) wallPalette {
	h, s, v := hsv(float64(tint.R)/255, float64(tint.G)/255, float64(tint.B)/255)
	if s < 0.10 || v < 0.10 {
		h, s, v = 194, 0.32, 0.9
	}
	// 色相保留，饱和度收进一个区间：太灰的封面撑不起颜色，太艳的封面
	// 会盖过封面本身。
	sat := min(max(s, 0.35), 0.88)
	accent := hsvColor(h, min(sat+0.05, 0.90), 0.92)
	return wallPalette{
		bg:        hsvColor(h, sat*0.30, 0.075),
		glowA:     hsvColor(h, min(sat*0.90, 0.80), 0.62),
		glowB:     hsvColor(h, min(sat*1.10, 0.95), 0.44),
		accent:    accent,
		accentInk: hsvColor(h, sat*0.90, 0.12),
		deep:      hsvColor(h, min(sat*0.80, 0.70), 0.32),
		deepInk:   hsvColor(h, 0.12, 0.97),
		chip:      hsvColor(h, sat*0.55, 0.14),
		chipInk:   hsvColor(h, min(sat*0.60, 0.55), 0.90),
		ink:       white.Mix(accent, 0.14),
		sub:       white.Mix(accent, 0.22).Alpha(0.72),
		tintColor: hsvColor(h, sat*0.50, 0.13),
		tint:      alpha,
	}
}

// lerp 在两套配色之间取中间值；alpha 和染色强度也一起走，不跳。
func (p wallPalette) lerp(to wallPalette, k float32) wallPalette {
	return wallPalette{
		bg:        p.bg.Mix(to.bg, k),
		glowA:     p.glowA.Mix(to.glowA, k),
		glowB:     p.glowB.Mix(to.glowB, k),
		accent:    p.accent.Mix(to.accent, k),
		accentInk: p.accentInk.Mix(to.accentInk, k),
		deep:      p.deep.Mix(to.deep, k),
		deepInk:   p.deepInk.Mix(to.deepInk, k),
		chip:      p.chip.Mix(to.chip, k),
		chipInk:   p.chipInk.Mix(to.chipInk, k),
		ink:       p.ink.Mix(to.ink, k),
		sub:       p.sub.Mix(to.sub, k),
		tintColor: p.tintColor.Mix(to.tintColor, k),
		tint:      p.tint + (to.tint-p.tint)*k,
	}
}

// sameRGB 只比颜色本身，忽略 alpha；封面的主色一直是不透明的。
func sameRGB(a, b style.Color) bool {
	return a.R == b.R && a.G == b.G && a.B == b.B
}

// paletteFor 记下当前该显示的一套颜色。封面主色变了就从这一刻正在显示
// 的颜色接着过渡；返回是否还在过渡，需要继续要帧。
func (ws *wallState) paletteFor(now time.Time, tint style.Color, alpha float32) (wallPalette, bool) {
	next := wallPaletteOf(tint, alpha)
	if !ws.palSet {
		ws.palSet, ws.palFrom, ws.palTo = true, next, next
		ws.palTint, ws.palAlpha, ws.palAt = tint, alpha, now
		return next, false
	}
	if !sameRGB(ws.palTint, tint) || ws.palAlpha != alpha {
		ws.palFrom = ws.paletteNow(now)
		ws.palTo = next
		ws.palTint, ws.palAlpha, ws.palAt = tint, alpha, now
	}
	return ws.paletteNow(now), now.Sub(ws.palAt) < wallPaletteFade
}

// paletteNow 是这一帧的配色：过渡中取中间值，其余取目标值。
func (ws *wallState) paletteNow(now time.Time) wallPalette {
	if !ws.palSet {
		return wallPaletteOf(style.Hex(wallNeutralTint), 0)
	}
	if ws.palAt.IsZero() || now.Sub(ws.palAt) >= wallPaletteFade {
		return ws.palTo
	}
	k := wallEaseOut(float32(now.Sub(ws.palAt).Seconds() / wallPaletteFade.Seconds()))
	return ws.palFrom.lerp(ws.palTo, k)
}

// wallBackdrop 画墙的底色：同色相的深底、右下和左上两团光晕，再压一圈
// 暗角。它和卡片分成两个元素，卡片重排或换歌时底色不用重建。
func (a *app) wallBackdrop(y, w, h float32, pal wallPalette) {
	// TODO(mygo 1.0): .Background(pal.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	bg := ui.Box().Key("wall-bg").Style(style.Position(style.Absolute), style.Top(y), style.Left(0), style.Right(0), style.Bottom(0), style.Background(pal.bg))
	bg.Children(func() {
		full := func() ui.Element {
			return ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0)).PassThrough(true)
		}
		// 右下的一团更亮，左上的只作补光，和 MyMusic 的两层容器色一致。
		full().RadialGradient(ui.RadialGradient{
			Center: ui.Point{X: 0.86, Y: 0.90}, Radius: max(w, h) * 0.90,
			Stops: []ui.GradientStop{
				{Color: pal.glowB.Alpha(0.52), At: 0},
				{Color: pal.glowB.Alpha(0), At: 1},
			},
		})
		full().RadialGradient(ui.RadialGradient{
			Center: ui.Point{X: 0.16, Y: 0.10}, Radius: max(w, h) * 0.62,
			Stops: []ui.GradientStop{
				{Color: pal.glowA.Alpha(0.26), At: 0},
				{Color: pal.glowA.Alpha(0), At: 1},
			},
		})
		// 暗角从画面中部开始，边上压暗四成，卡片不会亮得发飘。
		full().RadialGradient(ui.RadialGradient{
			Center: ui.Point{X: 0.5, Y: 0.42},
			Stops: []ui.GradientStop{
				{Color: style.Transparent, At: 0.52},
				{Color: style.RGBA(0, 0, 0, 0.40), At: 1},
			},
		})
	})
}

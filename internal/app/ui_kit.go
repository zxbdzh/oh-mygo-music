package app

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/player"
)

// palette holds the app's colors, for the light and the dark appearance.
type palette struct {
	dark      bool
	bg        style.Color // the content's background
	sidebar   style.Color // under the sidebar where no material shows
	text      style.Color
	muted     style.Color
	faint     style.Color
	hairline  style.Color
	hover     style.Color
	press     style.Color
	accent    style.Color
	onAccent  style.Color
	cardShade style.Color
	subtle    style.Color // hover.Over(bg), for secondary pill buttons
}

// 封面会在底色上叠一层光晕。次要文字也用实色，避免浅封面让时长和歌手名变淡。
var lightPalette = palette{
	bg:        style.Hex("#fafafa"),
	sidebar:   style.Hex("#f1f1f0"),
	text:      style.Hex("#191b20"),
	muted:     style.Hex("#505560"),
	faint:     style.Hex("#626773"),
	hairline:  style.RGBA(17, 24, 40, 0.09),
	hover:     style.RGBA(19, 37, 64, 0.05),
	press:     style.RGBA(19, 37, 64, 0.11),
	accent:    style.Hex("#1b59ac"),
	onAccent:  style.Hex("#ffffff"),
	cardShade: style.RGBA(19, 37, 64, 0.14),
	subtle:    style.Hex("#efeff0"),
}

var darkPalette = palette{
	dark:      true,
	bg:        style.Hex("#141517"),
	sidebar:   style.Hex("#0f1012"),
	text:      style.Hex("#f6f6f6"),
	muted:     style.Hex("#b2b5bd"),
	faint:     style.Hex("#9b9da5"),
	hairline:  style.RGBA(255, 255, 255, 0.075),
	hover:     style.RGBA(255, 255, 255, 0.055),
	press:     style.RGBA(255, 255, 255, 0.13),
	accent:    style.Hex("#94bbff"),
	onAccent:  style.Hex("#17181a"),
	cardShade: style.RGBA(0, 0, 0, 0.32),
	subtle:    style.Hex("#1c1d1f"),
}

// appPalette resolves to lightPalette or darkPalette at paint time, so styles
// follow theme changes without bindings.
var appPalette = palette{
	bg:        style.LightDark(lightPalette.bg, darkPalette.bg),
	sidebar:   style.LightDark(lightPalette.sidebar, darkPalette.sidebar),
	text:      style.LightDark(lightPalette.text, darkPalette.text),
	muted:     style.LightDark(lightPalette.muted, darkPalette.muted),
	faint:     style.LightDark(lightPalette.faint, darkPalette.faint),
	hairline:  style.LightDark(lightPalette.hairline, darkPalette.hairline),
	hover:     style.LightDark(lightPalette.hover, darkPalette.hover),
	press:     style.LightDark(lightPalette.press, darkPalette.press),
	accent:    style.LightDark(lightPalette.accent, darkPalette.accent),
	onAccent:  style.LightDark(lightPalette.onAccent, darkPalette.onAccent),
	cardShade: style.LightDark(lightPalette.cardShade, darkPalette.cardShade),
	subtle:    style.LightDark(lightPalette.subtle, darkPalette.subtle),
}

var (
	pillAccentHover = style.LightDark(
		lightPalette.accent.Mix(style.RGB(0, 0, 0), 0.1),
		darkPalette.accent.Mix(style.RGB(255, 255, 255), 0.12),
	)
	pillSubtleHover = style.LightDark(
		lightPalette.subtle.Mix(style.RGB(255, 255, 255), 0.12),
		darkPalette.subtle.Mix(style.RGB(255, 255, 255), 0.12),
	)
)

// switchSetting 把持久化的 bool 设置接给 1.0 的开关：控件读写信号，
// OnChange 在用户改动的那一刻把值写回字段再保存，避免读回旧值。
func switchSetting(v *bool, label string, save func()) ui.Element {
	sig := ui.NewSignal(*v)
	e := glassSwitch(sig, label).OnChange(func() {
		*v = sig.Peek()
		if save != nil {
			save()
		}
	})
	return e
}

// 原生输入框、弹窗与自绘区域使用相同的底色、边线和焦点色。
func applyPalette(t *ui.Theme, p palette) {
	t.TooltipDelay = hintDelay
	black, white := style.Hex("#000000"), style.Hex("#ffffff")
	t.Background, t.Text, t.TextMuted = p.bg, p.text, p.muted
	t.Surface, t.Border, t.Focus = p.subtle, p.hairline, p.accent
	t.SurfaceHover, t.SurfacePressed = p.hover.Over(p.subtle), p.press.Over(p.subtle)
	t.Accent, t.AccentText = p.accent, p.onAccent
	t.AccentHover, t.AccentPressed = p.accent.MixOklab(black, 0.1), p.accent.MixOklab(black, 0.2)
	if p.dark {
		t.AccentHover, t.AccentPressed = p.accent.MixOklab(white, 0.15), p.accent.MixOklab(black, 0.15)
	}
}

type accentPreset struct {
	id, label   string
	light, dark style.Color
}

var accentPresets = []accentPreset{
	{"", "Blue", lightPalette.accent, darkPalette.accent},
	{"jade", "Jade", style.Hex("#007359"), style.Hex("#79d6b9")},
	{"violet", "Violet", style.Hex("#7044b0"), style.Hex("#c9adff")},
	{"rose", "Rose", style.Hex("#ad3158"), style.Hex("#ff9fb8")},
}

// 每个窗口按自己的偏好取色，旧配置和未知值仍用原来的蓝色。
func (s *settings) accentPreset() accentPreset {
	for _, option := range accentPresets {
		if option.id == s.Accent {
			return option
		}
	}
	return accentPresets[0]
}

func (s *settings) playingPalette() palette {
	p := darkPalette
	// 强调色取窗口主题：播放页打开时主题已换成封面那一档颜色。
	p.accent, p.onAccent = style.Palette.Accent, style.Palette.AccentText
	return p
}

// readingPalette 返回普通播放页的色板：背景压暗时用深色，压暗后仍偏亮时用浅色。
func (s *settings) readingPalette(dark bool) palette {
	if dark {
		return s.playingPalette()
	}
	p := lightPalette
	p.accent, p.onAccent = style.Palette.Accent, style.Palette.AccentText
	return p
}

// readingLight 报告普通播放页的背景是否亮到该用深色字：模糊封面压暗后仍偏亮。舞台、MV 和封面墙始终是深色。
func (a *app) readingLight() bool {
	if !regularPlayingPane(a.npPane.Peek()) || !a.settings.CoverBackdrop || a.settings.Fog {
		return false
	}
	return a.readingBackdropBright(a.npArt)
}

// readingPal 返回普通播放页此刻的色板。
func (a *app) readingPal() palette { return a.settings.readingPalette(!a.readingLight()) }

// npDarkSurface 报告底栏此刻是否压在深色的播放页上：舞台、MV、封面墙和压暗的普通播放页都是，封面墙网格沿用应用主题。
// 底栏弹层的玻璃底色和文字据此取深色，浅色系统主题下也不会在深色页面上亮出一块浅灰。
func (a *app) npDarkSurface() bool {
	return a.nowPlaying.Peek() && a.npPane.Peek() != paneWallGrid && !a.readingLight()
}

// coverAccent 返回封面 tint 的强调色：深色下提亮到能在深底上读清，浅色下压深到能托住白字。
// 封面接近灰度时没有可取的颜色，用主题强调色。
func (a *app) coverAccent(tint style.Color, dark bool) style.Color {
	preset := a.settings.accentPreset()
	if !tintIsColor(tint) {
		if dark {
			return preset.dark
		}
		return preset.light
	}
	h, s, v := hsv(float64(tint.R)/255, float64(tint.G)/255, float64(tint.B)/255)
	if dark {
		return hsvColor(h, min(max(s*0.75, 0.35), 0.85), 1)
	}
	return hsvColor(h, min(max(s, 0.55), 0.9), min(max(v, 0.6), 0.78))
}

// tintIsColor 报告封面色里有没有可用的颜色：接近灰度或太暗的封面取不出强调色。
func tintIsColor(tint style.Color) bool {
	_, s, v := hsv(float64(tint.R)/255, float64(tint.G)/255, float64(tint.B)/255)
	return s >= 0.14 && v >= 0.2
}

// inkOn 返回压在 c 上的图标颜色：浅底用深墨，深底用白。
func inkOn(c style.Color) style.Color {
	if (0.299*float64(c.R)+0.587*float64(c.G)+0.114*float64(c.B))/255 > 0.6 {
		return darkPalette.onAccent
	}
	return white
}

func (a *app) viewAccent() string {
	a.settingsRev.Get()
	return a.settings.Accent
}

// 保留强调色的明度与辨识度，大面积背景只取同色相的低饱和色。
const (
	tintBgLight      = 0.32
	tintSurfaceLight = 0.24
	tintBgDark       = 0.10
	tintSurfaceDark  = 0.10
)

func coverWash(accent style.Color, dark bool) style.Color {
	h, sat, value := hsv(float64(accent.R)/255, float64(accent.G)/255, float64(accent.B)/255)
	if dark {
		return hsvColor(h, min(sat*0.56, 0.42), value)
	}
	return hsvColor(h, min(sat*0.32, 0.22), 1)
}

// themesWith returns the window's themes, each with the accent given; tint is how much of
// the accent goes into the background and the surface, from 0 to 1.
func (s *settings) themesWith(light, dark accentColors, onReading bool, tint float32) (l, d *ui.Theme) {
	lp, dp := s.readingPalette(false), s.readingPalette(true)
	lp.accent, lp.onAccent = light.accent, light.ink
	dp.accent, dp.onAccent = dark.accent, dark.ink
	// 播放页开着时两档都按深色规则算悬停和按下色，和强调色自身的深浅一致。
	lp.dark = lp.dark || onReading
	if tint > 0 && !onReading {
		// 底色和控件面兑进封面色调：强调色取自封面时整个窗口是同一种色调，玻璃和软边缘也跟着染上。
		lw, dw := coverWash(lp.accent, false), coverWash(dp.accent, true)
		lp.bg, lp.subtle = lp.bg.Mix(lw, tintBgLight*tint), lp.subtle.Mix(lw, tintSurfaceLight*tint)
		dp.bg, dp.subtle = dp.bg.Mix(dw, tintBgDark*tint), dp.subtle.Mix(dw, tintSurfaceDark*tint)
	}
	l, d = ui.LightTheme(), ui.DarkTheme()
	applyPalette(l, lp)
	l.Selection = lp.accent.Alpha(0.3)
	applyPalette(d, dp)
	d.Selection = dp.accent.Alpha(0.3)
	return l, d
}

// selectedTint 是侧栏选中项的底色：强调色兑淡一层，强调色跟着封面走时选中哪一页一眼能看出来。
func (p palette) selectedTint() style.Color {
	if p.dark {
		return p.accent.Alpha(0.2)
	}
	return p.accent.Alpha(0.14)
}

// accentColors is an accent and the ink that reads on it.
type accentColors struct{ accent, ink style.Color }

// playingTint 返回在播封面的颜色：新封面加载期间沿用上一张，没有封面或加载失败时为空。
func (a *app) playingTint() style.Color {
	tr := a.ps.track.Get()
	if tr == nil || tr.Album.ImageURL == "" {
		return style.Color{}
	}
	switch art := a.art.watch(sized(tr.Album.ImageURL, 600), true); {
	case art == nil:
		return a.accentTint
	case art.failed:
		return style.Color{}
	default:
		a.accentTint = art.tint
		return art.tint
	}
}

// coverTinted 报告此刻的强调色是否取自在播封面：底色只在这种情况下跟着染。
func (a *app) coverTinted() bool {
	a.settingsRev.Get()
	return a.settings.AccentFollowsCover && tintIsColor(a.playingTint())
}

// accentFor 返回一种外观此刻的强调色：有封面在播就用封面的颜色，否则用所选主题色。
// 新封面加载期间沿用上一张封面的颜色，避免两首歌之间闪回主题色。
func (a *app) accentFor(dark bool) accentColors {
	a.settingsRev.Get()
	tint := style.Color{}
	if a.settings.AccentFollowsCover {
		tint = a.playingTint()
	}
	// 网格墙用窗口底色；切回网格时，强调色也要重新按窗口明暗取值。
	if a.nowPlaying.Get() && a.npPane.Get() != paneWallGrid {
		dark = !a.readingLight()
	}
	accent := a.coverAccent(tint, dark)
	return accentColors{accent, inkOn(accent)}
}

// accentPair 是一种外观的强调色和其上的字色，两者一起滑向 accentFor 给出的颜色。
type accentPair struct{ accent, ink *ui.AnimatedColor }

func (p *accentPair) colors() accentColors { return accentColors{p.accent.Peek(), p.ink.Peek()} }

func newAccentPair(a *app, dark bool) *accentPair {
	anim := ui.Animation{Duration: 600 * time.Millisecond, Oklab: true}
	return &accentPair{
		accent: ui.AnimateColorTo(func() style.Color { return a.accentFor(dark).accent }, anim),
		ink:    ui.AnimateColorTo(func() style.Color { return a.accentFor(dark).ink }, anim),
	}
}

// followAccent 让窗口主题跟着在播封面走：强调色和字色平滑滑到新颜色，
// 整个窗口随每一帧重画，没有任何一处突然变色。返回把当前颜色写进主题的函数。
func (a *app) followAccent(c *ui.Context) func() {
	c.SetTooltipStyle(style.Of(hintSurface(8), style.MaxWidth(336), style.Padding(6, 10), style.FontSize(13), style.FontWeight(500)))
	light, dark := newAccentPair(a, false), newAccentPair(a, true)
	// 底色跟着强调色染的程度：有封面在播时升到 1，停播或封面取不出颜色时落回 0。
	tint := ui.AnimateTo(func() float32 {
		if a.coverTinted() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 600 * time.Millisecond})
	push := func() {
		l, d := a.settings.themesWith(light.colors(), dark.colors(), a.nowPlaying.Peek(), tint.Peek())
		a.themes = [2]*ui.Theme{l, d}
		bump(a.themesRev) // 用主题指针的地方要跟着换新
		c.SetThemes(l, d)
		a.windowAccent = ui.Untrack(func() style.Color { return c.Theme().Accent })
	}
	ui.Watch(func() accentFrame {
		return accentFrame{light.accent.Get(), light.ink.Get(), dark.accent.Get(), dark.ink.Get(), tint.Get()}
	}, func(accentFrame, accentFrame) { push() })
	push()
	return push
}

// accentFrame 是主题此刻的强调色和底色的染色程度，任一变化都要重推主题。
type accentFrame struct {
	light, lightInk, dark, darkInk style.Color
	tint                           float32
}

// themeAccent 返回窗口主题此刻的强调色，供需要字面颜色的地方混色。
func (a *app) themeAccent() style.Color { return a.windowAccent }

func paletteFor(t *ui.Theme) palette {
	if t.Dark {
		return darkPalette
	}
	return lightPalette
}

var (
	roundBtnTransition = ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true})
	pillBtnTransition  = ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true})
	hoverColor120      = ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond}, Colors: true})
	hoverColor100      = ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 100 * time.Millisecond}, Colors: true})
)

// iconButton is a borderless button showing an icon, which a soft circle
// marks under the pointer and which gives a little as it is pressed.
func iconButton(icon *ui.SVG, size float32, color style.Color, label string) ui.Element {
	return iconButtonWith(func() { ui.Icon(icon).Style(style.Width(size), style.Height(size)) }, size, color, label)
}

// iconButtonWith is an iconButton showing what icon draws.
func iconButtonWith(icon func(), size float32, color style.Color, label string) ui.Element {
	b := roundButton(size, color, label)
	b.Children(icon)
	return b
}

// 自动聚焦时不能弹提示，否则第一次 Esc 只会关提示，关不掉抽屉。指针移入图标仍可查看。
func autoFocusClose(size float32, color style.Color, label string) ui.Element {
	return iconButtonWith(func() {
		ui.Icon(iconX).Style(style.Width(size), style.Height(size)).Tooltip(label)
	}, size, color, "").Label(label).AutoFocus()
}

// iconButtonDyn is an iconButton whose icon, color, and label follow functions.
func iconButtonDyn(icon func() *ui.SVG, size float32, color func() style.Color, label func() string) ui.Element {
	b := pressGlass(ui.ButtonBase(), 999).Style(
		style.Width(size+16), style.Height(size+16),
		style.Align(style.Center), style.Justify(style.Center),
		style.Radius(999),
		style.TextColor(color),
		style.Background(style.Transparent),
		style.Hover(style.Background(style.RGBA(128, 128, 128, 0.14))),
		style.Pressed(style.Scale(0.88)),
		roundBtnTransition,
	).Label(label).Tooltip(label)
	b.Children(func() { ui.Icon(icon).Style(style.Width(size), style.Height(size)) })
	return b
}

// 唱片放在封面背后，拖动和点击仍由原封面处理。
func sleeveRecord(size, out float32) {
	d := size * 0.94
	ui.Box().Style(style.Position(style.Absolute), style.Top((size-d)/2), style.Left(size+out-d), style.Width(d), style.Height(d)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
		drawRecord(p, r, nil, 0)
	})
}

// playButton is the icon button that plays and pauses, its icon turning
// from one into the other.
func (a *app) playButton(playing func() bool, size float32, color style.Color) ui.Element {
	b := roundButton(size, color, T("Play/Pause"))
	label := func() string {
		if playing() {
			return T("Pause")
		}
		return T("Play")
	}
	ui.TooltipBase(b, label, func(panel ui.Element) {
		panel.Style(hintSurface(8), style.Padding(5, 9))
		a.animateHint(panel)
		key := "Space"
		if ui.Current().FocusTakesText() {
			key = ""
		}
		hintKeys(ui.Untrack(label), key)
	})
	b.Children(func() { playPause(playing, size) })
	return b
}

// playPause draws the icon of a button that plays and pauses: as it
// goes from one to the other, the icon going shrinks and fades as the one
// coming grows in, with a little spring.
func playPause(playing func() bool, size float32) {
	v := ui.AnimateTo(func() float32 {
		if playing() {
			return 1
		}
		return 0
	}, ui.Animation{Spring: ui.SpringOptions{Duration: 340 * time.Millisecond, Bounce: 0.3}})
	ui.Box().Style(style.Width(size), style.Height(size)).Children(func() {
		ui.Icon(iconPlay).Style(
			style.Position(style.Absolute), style.Top(0), style.Left(0),
			style.Width(size), style.Height(size),
			ui.LiveOpacity(func() float32 {
				shown := 1 - v.Get()
				if shown <= 0.01 {
					return 0
				}
				return min(shown, 1)
			}),
			ui.LivePose(func() style.Transform {
				sc := 0.4 + 0.6*(1-v.Get())
				return style.Transform{Scale: sc}
			}),
		)
		ui.Icon(iconPause).Style(
			style.Position(style.Absolute), style.Top(0), style.Left(0),
			style.Width(size), style.Height(size),
			ui.LiveOpacity(func() float32 {
				shown := v.Get()
				if shown <= 0.01 {
					return 0
				}
				return min(shown, 1)
			}),
			ui.LivePose(func() style.Transform {
				sc := 0.4 + 0.6*v.Get()
				return style.Transform{Scale: sc}
			}),
		)
	})
}

// roundButton is the button of iconButton, without its icon.
func roundButton(size float32, color style.Color, label string) ui.Element {
	return pressGlass(ui.ButtonBase(), 999).Style(
		style.Width(size+16), style.Height(size+16),
		style.Align(style.Center), style.Justify(style.Center),
		style.Radius(999),
		style.TextColor(color),
		style.Background(style.Transparent),
		style.Hover(style.Background(style.RGBA(128, 128, 128, 0.14))),
		style.Pressed(style.Scale(0.88)),
		roundBtnTransition,
	).Label(label).Tooltip(label)
}

func pillHoverColor(bg style.Color) style.Color {
	switch bg {
	case style.Transparent:
		return appPalette.hover
	case darkPalette.text, lightPalette.text, appPalette.text:
		return appPalette.text.Mix(appPalette.bg, 0.12)
	case lightPalette.accent, darkPalette.accent, appPalette.accent:
		return pillAccentHover
	case lightPalette.subtle, darkPalette.subtle, appPalette.subtle:
		return pillSubtleHover
	default:
		// 主题的强调色悬停取主题自己的悬停色，主题色不能直接混。
		if bg == style.Palette.Accent {
			return style.Palette.AccentHover
		}
		return bg.Mix(style.RGB(255, 255, 255), 0.12)
	}
}

// pillButton is a rounded button with an icon and a label.
func pillButton(icon *ui.SVG, label string, bg, fg style.Color) ui.Element {
	return pillButtonWith(7, pillIcon(icon), label, bg, fg)
}

// 胶囊和普通按钮的亮边都按实际圆角绘制，避免在外面另改半径后按压时露出方角。
func capsuleButton(icon *ui.SVG, label string, bg, fg style.Color) ui.Element {
	return pillButtonWith(999, pillIcon(icon), label, bg, fg)
}

func pillIcon(icon *ui.SVG) func() {
	if icon == nil {
		return nil
	}
	return func() { ui.Icon(icon).Style(style.Width(14), style.Height(14)) }
}

// pillButtonWith is a pillButton showing what icon draws before its label.
func pillButtonWith(radius float32, icon func(), label string, bg, fg style.Color) ui.Element {
	b := pressGlass(ui.ButtonBase(), radius).Style(
		style.Height(36), style.Padding(0, 15), style.Gap(8),
		style.Radius(radius), style.Align(style.Center),
		style.TextColor(fg), style.Background(bg),
		style.Hover(style.Background(pillHoverColor(bg))),
		style.Pressed(style.Scale(0.96)),
		pillBtnTransition,
	)
	b.Children(func() {
		if icon != nil {
			icon()
		}
		if label != "" {
			ui.Text(label).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
		}
	})
	return b
}

// pillButtonDyn is a pillButton whose icon and label can change reactively.
func pillButtonDyn(icon func() *ui.SVG, label func() string, bg, fg style.Color) ui.Element {
	b := pressGlass(ui.ButtonBase(), 7).Style(
		style.Height(36), style.Padding(0, 15), style.Gap(8),
		style.Radius(7), style.Align(style.Center),
		style.TextColor(fg), style.Background(bg),
		style.Hover(style.Background(pillHoverColor(bg))),
		style.Pressed(style.Scale(0.96)),
		pillBtnTransition,
	)
	b.Children(func() {
		if icon != nil {
			ui.Show(func() bool { return icon() != nil }, func() {
				ui.Icon(icon).Style(style.Width(14), style.Height(14))
			})
		}
		ui.Text(label).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
	})
	return b
}

// cover shows an artwork, or a placeholder of the same size while it loads.
func (a *app) cover(url string, px int, size, radius float32) ui.Element {
	return a.coverWith(url, px, size, radius, iconNote)
}

// coverWith is cover showing icon, not a note, while there's no artwork to show.
func (a *app) coverWith(url string, px int, size, radius float32, icon *ui.SVG) ui.Element {
	p := a.pal
	box := ui.Box().Style(
		style.Width(size), style.Height(size),
		style.Radius(radius),
		style.Align(style.Center), style.Justify(style.Center),
	)
	key := sized(url, px)
	if url == "" {
		box.Style(style.Background(p.hover)).Children(func() {
			ui.Icon(icon).Style(style.Width(size*0.3), style.Height(size*0.3), style.TextColor(p.faint))
		})
		return box
	}
	if art := a.art.get(key, false); art != nil {
		if art.bmp != nil {
			box.Children(func() {
				ui.Image(art.bmp).Fit(ui.Cover).Style(
					style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
					style.Radius(radius),
				)
			})
			return box
		}
		box.Style(style.Background(p.hover)).Children(func() {
			ui.Icon(icon).Style(style.Width(size*0.3), style.Height(size*0.3), style.TextColor(p.faint))
		})
		return box
	}
	// Still loading: subscribe to this cover's signal and fade in when ready.
	bmp := ui.NewMemo(func() *ui.Bitmap { return bitmap(a.art.watch(key, false)) })
	in := artIn(bmp.Get)
	showPlaceholder := ui.NewMemo(func() bool { return in.Get() < 1 })
	box.Style(style.Background(func() style.Color {
		if showPlaceholder.Get() {
			return p.hover
		}
		return style.Transparent
	})).Children(func() {
		ui.Show(showPlaceholder, func() {
			ui.Icon(icon).Style(
				style.Width(size*0.3), style.Height(size*0.3),
				style.TextColor(p.faint),
				ui.LiveOpacity(func() float32 { return 1 - in.Get() }),
			)
		})
		artImage(bmp.Get, radius, in)
	})
	return box
}

// clock formats a duration as minutes and seconds.
func clock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Round(time.Second) / time.Second)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// greeting returns what to say at this hour.
func greeting(now time.Time) string {
	switch h := now.Hour(); {
	case h < 5:
		return T("Good night")
	case h < 12:
		return T("Good morning")
	case h < 18:
		return T("Good afternoon")
	default:
		return T("Good evening")
	}
}

// bars draws n bars of an equalizer in r, from the levels of what plays,
// smoothed in st between frames; idle bars rest low.
type barState struct {
	h    [player.Bands]float32
	last time.Time
}

func (st *barState) step(now time.Time, target [player.Bands]float32, live bool) {
	dt := float32(now.Sub(st.last).Seconds())
	if st.last.IsZero() || dt > 0.2 {
		dt = 0.016
	}
	st.last = now
	for i := range st.h {
		tg := target[i]
		if !live {
			tg = 0
		}
		k := float32(18) // rises fast
		if tg < st.h[i] {
			k = 6 // falls slowly
		}
		st.h[i] += (tg - st.h[i]) * min(1, k*dt)
	}
}

// group returns the mean of bands [from, to).
func (st *barState) group(from, to int) float32 {
	var s float32
	for i := from; i < to; i++ {
		s += st.h[i]
	}
	return s / float32(to-from)
}

func drawBars(p *ui.Painter, r ui.Rect, st *barState, n int, color style.Color, minH float32) {
	gap := r.W / float32(n) * 0.38
	w := (r.W - gap*float32(n-1)) / float32(n)
	per := player.Bands / n
	for i := range n {
		// Shape the response: low bands are loud already.
		v := st.group(i*per, (i+1)*per)
		v = v * v * 1.15
		h := max(minH, min(r.H, r.H*v))
		x := r.X + float32(i)*(w+gap)
		p.Fill(ui.Rect{X: x, Y: r.Y + (r.H-h)/2, W: w, H: h}, color, w/2)
	}
}

// rowBarsRate is how often the bars of a playing row are redrawn.
const rowBarsRate = 30

// rowBarsPose is how tall each of a row's three bars stands, of the height
// they are drawn in, when they stand still: paused, and playing with less
// motion asked for.
var rowBarsPose = [...][]float32{{0.3, 0.52, 0.4}, {0.9, 1, 0.72}}

// rowBarsSway is how each bar rises and falls, out of step with the others,
// while the music is too quiet to move it.
var rowBarsSway = [...]struct{ period, phase float32 }{{1.1, 0}, {0.85, 2.2}, {1.3, 4.1}}

// alertInk marks what failed, in both appearances.
var alertInk = style.LightDark(style.Hex("#d0342c"), style.Hex("#ff6961"))

// rowBarsMode is what the bars of a playing row show.
type rowBarsMode int

const (
	rowBarsPaused rowBarsMode = iota // 暂停：三根高低不同的静止短柱
	rowBarsStill                     // 精简动效下播放：静止高柱
	rowBarsMoving                    // 播放：跟着音乐，安静时也轻微起伏
)

// rowBarsNow is what a row's bars show now: moving with the music, still
// under reduced motion, at rest while it is paused.
func rowBarsNow(playing bool) rowBarsMode {
	switch {
	case !playing:
		return rowBarsPaused
	case ui.Current().Preferences().ReduceMotion:
		return rowBarsStill
	}
	return rowBarsMoving
}

// drawRowBars draws the three bars of a playing row in r. Moving, they follow
// the levels in st and never fall under their sway, so that a row that is
// playing can't be read as one that waits or is paused.
func drawRowBars(p *ui.Painter, r ui.Rect, st *barState, color style.Color, mode rowBarsMode) {
	gap := r.W / 3 * 0.38
	w := (r.W - gap*2) / 3
	per := player.Bands / 3
	// The clock is cut to an hour, which keeps the sine precise to the frame.
	t := float32(p.Now().UnixNano()%int64(time.Hour)) / float32(time.Second)
	for i := range 3 {
		var h float32
		if mode == rowBarsMoving {
			v := st.group(i*per, (i+1)*per)
			v = min(1, v*v*1.15)
			sway := rowBarsSway[i]
			idle := 0.70 + 0.16*float32(math.Sin(2*math.Pi*float64(t/sway.period)+float64(sway.phase)))
			// 安静时也在起伏的底子上再跟着音乐长高：静止的一帧里，播放也比暂停高。
			h = r.H * min(1, idle+v*(1-idle))
		} else {
			h = rowBarsPose[mode][i] * r.H
		}
		x := r.X + float32(i)*(w+gap)
		p.Fill(ui.Rect{X: x, Y: r.Y + (r.H-h)/2, W: w, H: h}, color, w/2)
	}
	if mode == rowBarsMoving {
		p.AnimationFrameRate(rowBarsRate)
	}
}

var (
	segTrack   = style.LightDark(style.RGBA(0, 0, 0, 0.06), style.RGBA(255, 255, 255, 0.08))
	segCapsule = style.LightDark(style.RGB(255, 255, 255), style.RGBA(255, 255, 255, 0.24))
	segDivider = style.LightDark(style.RGBA(0, 0, 0, 0.13), style.RGBA(255, 255, 255, 0.13))
)

// popoverAlign lines a panel up with its anchor's middle, or with its end.
func popoverAlign(center bool) style.Alignment {
	if center {
		return style.Center
	}
	return style.End
}

// popoverPlace is where a panel goes beside its anchor: above it or below it,
// lined up with the anchor's start, middle or end.
func popoverPlace(side ui.Side, align style.Alignment) ui.Placement {
	return ui.Placement{Side: side, Align: align}
}

// 设置、画幅等同样能拖选，但滚动不能意外修改配置。
func segmented(value *int, onChange func(int), labels ...string) ui.Element {
	return segments(value, onChange, nil, labels...)
}

type segmentMark struct{ first, last string }

func (a *app) browseTabs(value *int, onChange func(int), labels ...string) ui.Element {
	previous := *value
	return segments(value, func(i int) {
		a.browseMotion.switchTab(previous, i)
		previous = i
		onChange(i)
	}, &a.pageSwipe, labels...)
}

func segmentWidth(labels []string) float32 {
	width := float32(0)
	for _, l := range labels {
		w := ui.ShapeText(l, style.FontSize(13), 0).Width
		width = max(width, w+26)
	}
	return width
}

func segments(value *int, onChange func(int), swipe *pagerGesture, labels ...string) ui.Element {
	return sizedSegments(value, onChange, swipe, segmentWidth(labels), labels)
}

func sizedSegments(value *int, onChange func(int), swipe *pagerGesture, width float32, labels []string) ui.Element {
	const height, inset, radius = 30, 2, 15
	sig := ui.NewSignal(*value)
	preview := newTabPreview()
	at := func() int {
		if i := preview.Get(); i >= 0 {
			return i
		}
		return sig.Get()
	}
	parts := ui.SegmentedBase(sig)
	buttons := make([]ui.Element, len(labels))
	parts.Group.Style(style.Height(height), style.Padding(inset), style.Radius(radius), style.Background(segTrack)).Children(func() {
		// 即使搜索结果从列表换成网格，滑块也从上帧实际位置出发。
		ui.DynamicOn(at, func(i int) {
			if i < 0 || i >= len(labels) {
				return
			}
			key := segmentMark{labels[0], labels[len(labels)-1]}
			mark := ui.Box().Key(i).Style(style.Position(style.Absolute), style.Width(width), style.Height(height-2*inset),
				style.Top(inset), style.Left(inset+float32(i)*width))
			preview.indicator(mark, key, segCapsule)
		})
		for i, l := range labels {
			seg := parts.Segment().Style(style.Width(width), style.Height(height-2*inset), style.Align(style.Center), style.Justify(style.Center),
				style.Radius(radius-inset), style.Hover(style.Background(style.RGBA(128, 128, 128, 0.09))), style.Pressed(style.Background(segDivider), style.Scale(0.97)),
				style.Checked(style.Background(style.Transparent)), roundBtnTransition)
			buttons[i] = seg
			seg.Children(func() {
				if i > 0 {
					ui.Box().Style(style.Position(style.Absolute), style.Left(-0.5), style.Width(1), style.Height(12), style.Background(func() style.Color {
						if i == at() || i == at()+1 {
							return style.Transparent
						}
						return segDivider
					})).PassThrough(true)
				}
				ui.Text(l).Style(style.FontSize(13), style.TextColor(appPalette.muted), style.MaxWidth(width-12), style.SingleLine(true),
					style.When(func() bool { return i == at() }, style.TextColor(style.Palette.Text), style.FontWeight(600))).TooltipTruncated()
			})
		}
	})
	tabGestures(parts.Group, buttons, preview, sig.Peek, func(i int) {
		// 方向键按焦点找相邻项；滚轮经过未聚焦的页签时不能抢走输入框焦点。
		if parts.Group.FocusWithin() {
			buttons[i].Focus(ui.FocusOptions{PreventScroll: true})
		}
		sig.Set(i)
		parts.Group.SetChanged()
	}, swipe)
	return parts.Group.OnChange(func() { onChange(sig.Peek()) })
}

// paged is how a list loaded a page at a time is coming along.
type paged struct {
	loaded  bool // whether the first page came
	loading bool
	more    bool   // whether there is a page after those loaded
	total   int    // 来源提供的总数，独立于已加载行数
	err     string // why the last page didn't load
}

// pageFoot ends a list loaded a page at a time, asking next for the next
// page once it is within a screen of coming into view: where the last
// failed, it says so, with a button to try again.
func (a *app) pageFoot(pg func() paged, next func()) {
	foot := ui.Row().Key("foot").Style(style.Height(56), style.Gap(12), style.Align(style.Center), style.Justify(style.Center))
	foot.Children(func() {
		ui.Dynamic(func() {
			st := pg()
			switch {
			case st.loading:
				ui.Text(T("Loading…")).Style(style.FontSize(12.5), style.TextColor(a.pal.muted))
			case st.err != "":
				ui.Text(st.err).Style(style.FontSize(12.5), style.TextColor(a.pal.muted))
				actionButton(T("Retry")).Key("retry").OnClick(func() {
					next()
				})
			}
		})
	})
	inView := foot.InView(ui.InViewOptions{Margin: style.Pad(800, 0, 800, 0)})
	ui.Watch(func() bool {
		st := pg()
		return inView.Get() && st.more && !st.loading && st.err == ""
	}, func(want, _ bool) {
		if want {
			next()
		}
	})
}

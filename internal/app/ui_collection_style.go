package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 歌手、专辑、歌单三页共用的页头视觉：排版、间距、操作行和封面附近的局部取色。
// 三页的业务逻辑、分栏、滚动和转场都不在这里；玻璃仍只留给导航与控制层（ADR 0010）。

// collectionTitleStyle 是三页的大标题：衬线、半粗，字号由调用方给出。
// 需要单行时由调用方补 style.SingleLine(true) 和 TooltipTruncated()。
func collectionTitleStyle(size float32) style.Attr {
	return style.Of(style.Font(titleFont), style.FontSize(size), style.FontWeight(600), style.LetterSpacing(-0.4))
}

// collectionTitleStyleDyn 是随窗口变化字号的同一标题，size 在每次布局时求值。
func collectionTitleStyleDyn(size func() float32) style.Attr {
	return style.Of(style.Font(titleFont), style.FontSize(size), style.FontWeight(600), style.LetterSpacing(-0.4))
}

// collectionKindStyle 是标题上方的来源与类型标签，例如「网易云音乐 · 专辑」。
func (a *app) collectionKindStyle() style.Attr {
	return style.Of(style.FontSize(12), style.FontWeight(600), style.TextColor(a.pal.muted), style.SingleLine(true))
}

// collectionMetaStyle 是标题下方的资料行：年份、曲数、时长、歌手，最多两行。
func (a *app) collectionMetaStyle() style.Attr {
	return style.Of(style.FontSize(13), style.TextColor(a.pal.muted), style.MaxLines(2))
}

// collectionActionRow 是横向页头的操作行：窄窗换行，按钮沿同一基线排列。
func collectionActionRow(actions func()) {
	ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(6), style.GapY(6), style.MarginTop(4)).Children(actions)
}

// collectionPanelActionRow 是分栏左栏的操作行：固定在封面下方，不随简介滚动。
func collectionPanelActionRow(actions func()) {
	ui.Row().Style(style.NoShrink(true), style.Wrap(true), style.Justify(style.SpaceBetween), style.Align(style.Center), style.GapY(6), style.MarginTop(16)).Children(actions)
}

// collectionWash 在当前容器里铺一层封面色，四边都渐隐到透明。
// 在单位正方形里画显式半径的圆，再用 Painter.Transform 拉成内接椭圆。
// 横向头图：椭圆宽 min(r.W*.64, r.H*2.8)、高占满整行、左对齐；竖向左栏：铺满容器。
func (a *app) collectionWash(url string) {
	if !a.settings.CoverBackdrop || url == "" {
		return
	}
	ui.DynamicOn(func() *artwork { return a.art.watch(sized(url, 600), false) }, func(art *artwork) {
		if art == nil || art.failed {
			return
		}
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
			if r.W <= 0 || r.H <= 0 {
				return
			}
			const unit = 100
			w, peak := r.W, float32(.26)
			cx, cy := float32(.5), float32(.52)
			if r.H <= r.W {
				w, peak, cy = min(r.W*.64, r.H*2.8), .14, .5
			}
			reach := min(cx, 1-cx, cy, 1-cy)
			p.Transform(ui.Matrix{A: w / unit, D: r.H / unit, X: r.X, Y: r.Y}, func() {
				p.FillRadialGradient(ui.Rect{W: unit, H: unit}, ui.RadialGradient{Center: ui.Point{X: cx, Y: cy}, Radius: unit * reach, Stops: []ui.GradientStop{
					{Color: art.tint.Alpha(peak), At: 0},
					{Color: art.tint.Alpha(peak * .54), At: .5},
					{Color: art.tint.Alpha(peak * .23), At: .8},
					{Color: style.Transparent, At: 1},
				}}, 0)
			})
		})
	})
}

// collectionGlow 在当前容器里从封面背后向外铺一圈封面色，四周都收到透明，没有矩形边。
// center 是最浓处的位置（占容器宽高的比例），容器需自带圆角和 Overflow(Clip)。
func (a *app) collectionGlow(url string, center ui.Point) {
	if !a.settings.CoverBackdrop || url == "" {
		return
	}
	ui.DynamicOn(func() *artwork { return a.art.watch(sized(url, 600), false) }, func(art *artwork) {
		if art == nil || art.failed {
			return
		}
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillRadialGradient(r, ui.RadialGradient{Center: center, Stops: []ui.GradientStop{
				{Color: art.tint.Alpha(.22), At: 0},
				{Color: art.tint.Alpha(.12), At: .45},
				{Color: style.Transparent, At: 1},
			}}, 0)
		})
	})
}

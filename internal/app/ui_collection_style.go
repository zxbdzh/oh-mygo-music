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

// collectionWash 在当前容器里铺一层封面色渐变，只染封面附近，文字和操作仍用主题色。
// 起点和终点都是透明，靠近起点处最浓，容器上下边不会出现硬线；angle 是渐变方向
// （度，自上顺时针）：180 从上往下，0 从下往上，90 从左往右，270 从右往左。
// 容器需自带圆角和 Overflow(Clip)。
func (a *app) collectionWash(url string, radius, angle float32) {
	if !a.settings.CoverBackdrop || url == "" {
		return
	}
	ui.DynamicOn(func() *artwork { return a.art.watch(sized(url, 600), false) }, func(art *artwork) {
		if art == nil || art.failed {
			return
		}
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillGradient(r, ui.LinearGradient{Angle: angle, Stops: []ui.GradientStop{
				{Color: style.Transparent, At: 0},
				{Color: art.tint.Alpha(.20), At: .16},
				{Color: art.tint.Alpha(.10), At: .5},
				{Color: style.Transparent, At: 1},
			}}, radius)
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

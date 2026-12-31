package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 歌手、专辑、歌单三页共用的页头视觉：排版、间距、操作行和封面附近的局部取色。
// 三页的业务逻辑、分栏、滚动和转场都不在这里；玻璃仍只留给导航与控制层（ADR 0010）。

// collectionTitleStyle 是三页的大标题：衬线、半粗，字号由调用方按封面或栏宽给出。
// 需要单行时由调用方补 style.SingleLine(true) 和 TooltipTruncated()。
func collectionTitleStyle(size float32) style.Attr {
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

// collectionTint 返回封面此刻的主色，随图片加载自动更新；没有图、加载失败或关掉封面氛围时透明。
// 只读已有缓存，不额外解码模糊图。
func (a *app) collectionTint(url string) func() style.Color {
	return func() style.Color {
		if !a.settings.CoverBackdrop || url == "" {
			return style.Transparent
		}
		if art := a.art.watch(sized(url, 600), false); art != nil && !art.failed {
			return art.tint
		}
		return style.Transparent
	}
}

// collectionWash 在当前容器里铺一层封面色渐变，只染封面附近，文字和操作仍用主题色。
// angle 是渐变方向（度，自上顺时针）：淡的一端在起点，浓的一端在终点，
// 0 朝上、90 朝右、180 朝下、270 朝左；容器需自带圆角和 Overflow(Clip)。
func (a *app) collectionWash(url string, radius, angle float32) {
	if !a.settings.CoverBackdrop || url == "" {
		return
	}
	ui.DynamicOn(func() *artwork { return a.art.watch(sized(url, 600), false) }, func(art *artwork) {
		if art == nil || art.failed {
			return
		}
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillGradient(r, ui.LinearGradient{Angle: angle, From: art.tint.Alpha(.05), To: art.tint.Alpha(.26)}, radius)
		})
	})
}

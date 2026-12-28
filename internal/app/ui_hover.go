package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 扫过行时只亮操作，停稳才展开提示。连续浏览工具栏与键盘聚焦沿用 MyGo 的即时切换。
const hintDelay = 280 * time.Millisecond

// 固定深色读数面，浅色曲库切进深色播放页时不闪白。只淡入，换目标时旧提示立即让位。
func hintSurface(radius float32) s.Attr {
	pop := popoverColors(true)
	return s.Of(s.Background(pop.fill), s.TextColor(darkPalette.text), s.Radius(radius),
		s.BorderWidth(1), s.BorderColor(pop.edge),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Spread: -2, Color: s.RGBA(0, 0, 0, 0.18)}),
		s.Enter(s.Opacity(0)), ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 90 * time.Millisecond}}))
}

// 富提示也走 TooltipBase 的无输入图层，避免与普通提示重叠或抢走滚轮。
func (a *app) previewPanel(panel ui.Element) {
	a.npDarkGlass(panel)
	panel.Style(hintSurface(12), s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(8), s.Padding(12))
}

// 常驻叠层只绑定透明度，悬停变化不重建整行，也不遮挡子控件的命中区。
func fadeLayer(color s.Color, shown func() bool, radius float32) {
	ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
		s.Radius(radius), s.Background(color), s.Opacity(func() float32 {
			if shown() {
				return 1
			}
			return 0
		}), ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}})).PassThrough(true)
}

// 跟手的悬停底色：指针进来这一帧就是满亮，移开才淡出，快扫时不拖在指针后面。
func followLayer(color s.Color, shown func() bool, radius float32) {
	ui.Show(shown, func() {
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
			s.Radius(radius), s.Background(color), s.Exit(s.Opacity(0)),
			ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 140 * time.Millisecond}})).PassThrough(true)
	})
}

// rowRestTime 是指针在行上停稳多久，未喜欢的心形才出现。
const rowRestTime = 100 * time.Millisecond

// rowRest 报告指针是否已在行上停稳 rowRestTime：进入时开始计时，离开或行被拆掉时取消。
func rowRest() (*ui.Signal[bool], func(bool)) {
	rested := ui.NewSignal(false)
	var cancel func()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	})
	return rested, func(in bool) {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		rested.Set(false)
		if in {
			cancel = ui.Current().After(rowRestTime, func() { rested.Set(true) })
		}
	}
}

// 按钮保持挂载和固定命中区；键盘聚焦时也要显示，避免 Tab 选中透明按钮。
func coverPlayLook(button ui.Element, shown func() bool) {
	button.Style(s.Opacity(func() float32 {
		if shown() {
			return 1
		}
		return 0
	}), s.Scale(func() float32 {
		if shown() {
			return 1
		}
		return 0.8
	}), s.Y(func() float32 {
		if shown() {
			return 0
		}
		return 6
	}), s.FocusVisible(s.Opacity(1), s.Scale(1), s.Y(0)), s.Hover(s.Opacity(1), s.Scale(1.05), s.Y(0)),
		s.Pressed(s.Scale(0.93)), ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: ui.Snappy}))
}

// 只缩进行内内容，不移动行的命中区，避免指针在边缘来回触发悬停。
func statsRankHover(row ui.Element, tint s.Color) {
	row.Style(s.Radius(6), s.Hover(s.Background(tint)))
	if !ui.Current().Preferences().ReduceMotion {
		hot := ui.NewSignal(false)
		row.OnHover(hot.Set)
		indent := ui.AnimateTo(func() float32 {
			if hot.Get() {
				return 3
			}
			return 0
		}, ui.Animation{Duration: 130 * time.Millisecond})
		row.Style(s.PaddingLeft(indent.Get))
	}
}

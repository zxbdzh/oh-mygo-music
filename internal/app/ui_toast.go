package app

import (
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// toastViewport 给窗口的提示条换成应用自己的样子：每条都带 ✕，点它只关掉这一条，
// 不触发撤销之类的回调。位置在顶栏下方居中，不挡搜索框，也不压住底部播放控制。
func (a *app) toastViewport() {
	ui.ToastViewportBase(func(v ui.Element) {
		// 上边距留出顶栏，下边距自动把这一列顶到窗口上方居中，盒子仍只包住提示条本身：
		// 旁边的控件照常可点，指针也只有停在提示条上才暂停计时。
		v.Style(s.MarginTop(func() float32 { top, _ := a.insets(); return top + 12 }), s.MarginBottom(s.AutoMargin), s.MarginX(s.AutoMargin), s.Align(s.Center), s.Gap(8))
	}, func(t ui.ToastParts) {
		p := a.pal
		// 玻璃开启时底色交给玻璃，文字改用主题正文色，在磨砂底上才读得清。
		ink := p.bg
		root := t.Root.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(8, 14), s.Radius(8), s.MaxWidth(480),
			s.Background(p.text), s.TextColor(p.bg), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: p.cardShade}))
		if a.glassOn(ui.Current()) {
			root.Material(glass.Glass{}).Style(s.TextColor(p.text))
			ink = p.text
		}
		root.Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
				ui.Text(t.Title).Style(s.FontWeight(s.Medium))
				if t.Description != "" {
					ui.Text(t.Description).Style(s.Opacity(0.75))
				}
			})
			if t.Action != "" {
				t.ActionButton().Style(s.Padding(4, 10), s.Radius(6), s.Background(ink.Alpha(0.15)), s.TextColor(ink),
					s.Hover(s.Background(ink.Alpha(0.25))), s.Pressed(s.Background(ink.Alpha(0.3)))).Children(func() { ui.Text(t.Action) })
			}
			t.CloseButton().Label(T("Close")).Style(s.Width(24), s.Height(24), s.Radius(12), s.TextColor(ink),
				s.Hover(s.Background(ink.Alpha(0.25))), s.Pressed(s.Background(ink.Alpha(0.3)))).Children(func() {
				ui.Icon(iconX).Style(s.Width(14), s.Height(14))
			})
		})
	})
}

package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/resources"
)

var brandMark = func() *ui.Bitmap {
	bitmap, err := ui.DecodeBitmap(resources.Icon)
	if err != nil {
		panic("decode app icon: " + err.Error())
	}
	return bitmap
}()

func (a *app) sidebarBrand() {
	ui.Row().Key("brand").Style(s.Height(40), s.NoShrink(true), s.Padding(0, 8, 0, 8), s.Gap(9), s.Align(s.Center), s.Margin(0, 0, 8, 0)).Children(func() {
		ui.Image(brandMark).Style(s.Width(28), s.Height(28), s.Radius(6), s.NoShrink(true))
		// TODO(mygo 1.0): .TextColor(a.pal.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text("Oh MyGo Music").Style(s.FontSize(18), s.FontWeight(700), s.LetterSpacing(-0.4), s.TextColor(a.pal.text), s.SingleLine(true))
	})
}

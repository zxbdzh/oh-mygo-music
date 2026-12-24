package app

import (
	"log"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/resources"
)

const productName = "Oh MyGo Music"

// 只为大标题注册一次，系统不支持这个字体时仍能正常显示歌名。
const titleFont = "Source Han Serif CN SemiBold"

// 随播放器分发的图标只解码一次，侧栏和插件管理页共用。
var sourceMarks = make(map[string]*ui.Bitmap)

func init() {
	if err := ui.RegisterFont(resources.TitleFont, titleFont); err != nil {
		log.Printf("register title font: %v", err)
	}
	for id, data := range map[string][]byte{
		"apple-music":  resources.AppleMusicIcon,
		"fanqie-novel": resources.FanqieNovelIcon,
	} {
		mark, err := ui.DecodeBitmap(data)
		if err != nil {
			log.Printf("decode %s icon: %v", id, err)
			continue
		}
		sourceMarks[id] = mark
	}
}

var brandMark = func() *ui.Bitmap {
	bitmap, err := ui.DecodeBitmap(resources.SmallIcon)
	if err != nil {
		panic("decode app icon: " + err.Error())
	}
	return bitmap
}()

func (a *app) sidebarBrand() {
	size := ui.Current().Size()
	mark := sidebarSize(28, 24)
	ui.Row().Key("brand").Style(s.Height(sidebarSize(44, 38)), s.NoShrink(true), s.PaddingX(sidebarSize(5, 2)), s.Gap(sidebarSize(8, 6)), s.Align(s.Center)).Children(func() {
		ui.Image(brandMark).Style(s.Width(mark), s.Height(mark), s.Radius(6), s.NoShrink(true))
		ui.Text(productName).Style(s.FontSize(func() float32 {
			if a.inSettings() || navWidth(size.Get().Width) < 210 {
				return 15
			}
			return 18
		}), s.FontWeight(700), s.LetterSpacing(-0.4), s.TextColor(a.pal.text), s.SingleLine(true))
	})
}

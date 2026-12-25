package app

import (
	"math"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/listening"
)

// playbackSpeeds 是播客/有声书常用的变速档位；宿主播放器支持 0.5–3。
var playbackSpeeds = []float64{0.75, 1, 1.25, 1.5, 1.75, 2, 2.5, 3}

func speedText(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64) + "×"
}

func (a *app) currentSpeed() float64 {
	if a.pl == nil {
		return 1
	}
	return a.pl.Speed()
}

// setPlaybackSpeed 保存倍率并让播放器从当前位置重建解码器；不改动队列。
func (a *app) setPlaybackSpeed(v float64) {
	v = min(3, max(0.5, v))
	if a.inAudiobook() {
		user := a.books.status.User
		if user == "" {
			return
		}
		old := a.bookSpeed(user)
		a.rememberBookSpeed(user, listening.Speed{Value: v, Updated: max(time.Now().UnixMilli(), old.Updated+1)})
		a.syncListening(true)
	} else {
		if a.settings.PlaybackSpeed == v {
			return
		}
		a.settings.PlaybackSpeed = v
	}
	if err := a.settings.save(); err != nil {
		a.say(err.Error())
	}
	if a.pl != nil {
		a.pl.SetSpeed(v)
	}
}

// speedButton 是播放页和底栏的倍率入口，弹层里点一下立刻生效。
func (a *app) speedButton(kind string, color s.Color, dark, centerAnchor bool) {
	speed := a.currentSpeed()
	active := math.Abs(speed-1) > 0.001
	var button ui.Element
	if !active {
		button = pressGlass(ui.ButtonBase(), 999).Key("speed").Style(s.Height(28), s.Padding(0, 8, 0, 8), s.Radius(999), s.TextColor(color)).Label(T("Playback speed")).Tooltip(T("Playback speed"))
	} else {
		button = pressGlass(ui.ButtonBase(), 999).Key("speed").Style(s.Height(28), s.Padding(0, 8, 0, 8), s.Radius(999), s.TextColor(a.pal.accent)).Label(T("Playback speed")).Tooltip(speedText(speed))
		bg := a.pal.accent.Alpha(0.14)
		button.Style(s.Background(bg), s.Hover(s.Background(a.pal.accent.Alpha(0.22))), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}}))
	}
	button.Children(func() {
		ui.Text(speedText(speed)).Style(s.FontSize(11.5), s.FontWeight(650), s.FontFeatures("tnum"), s.SingleLine(true))
	})
	button.OnClick(func() {
		if a.speedOpen.Peek() && a.speedAnchor == kind {
			a.speedOpen.Set(false)
		} else {
			a.speedOpen.Set(true)
			a.speedAnchor = kind
		}
	})
	a.popover(button, a.speedOpen, func(panel ui.Element) {
		a.speedPopover(panel, dark)
		panel.Key("speed-popover")
	}, popoverPlace(ui.SideTop, popoverAlign(centerAnchor)))

}

func (a *app) speedPopover(panel ui.Element, dark bool) {
	pop := popoverColors(dark)
	if dark {
		a.npDarkGlass(panel)
	}
	ink, muted, hover := a.pal.text, a.pal.muted, a.pal.hover
	if dark && !a.pal.dark {
		ink = s.Hex("#f5f5f7")
		muted = s.RGBA(235, 235, 245, 0.56)
		hover = s.RGBA(255, 255, 255, 0.08)
	}
	panel.Style(s.Margin(0, 0, 10, 0), s.Width(248), s.Padding(12), s.Gap(10), s.Radius(14), s.Background(pop.fill), s.BorderWidth(0.5), s.BorderColor(pop.edge), s.Shadow(s.BoxShadow{Y: 8, Blur: 28, Spread: -4, Color: s.RGBA(0, 0, 0, 0.24)}), s.TextColor(ink)).Label(T("Playback speed"))

	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(T("Playback speed")).Style(s.FontSize(13), s.FontWeight(650), s.Grow(1))
		ui.Text(speedText(a.currentSpeed())).Style(s.FontSize(12), s.FontWeight(650), s.FontFeatures("tnum"), s.TextColor(a.pal.accent))
	})
	current := a.currentSpeed()
	ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
		for _, v := range playbackSpeeds {
			selected := math.Abs(v-current) < 0.001
			btn := choiceGlass(ui.ButtonBase(), 8, func() bool { return selected }).Key(v).Style(s.Height(30), s.Padding(0, 12, 0, 12), s.Radius(8)).Label(speedText(v))
			bg, fg := s.Transparent, muted
			switch {
			case selected:
				bg, fg = a.pal.accent, a.pal.onAccent
			default:
				btn.Style(s.Hover(s.Background(hover), s.TextColor(ink)))
			}
			btn.Style(s.Background(bg), s.TextColor(fg)).Children(func() {
				ui.Text(speedText(v)).Style(s.FontSize(12.5), s.FontWeight(600), s.SingleLine(true))
			})
			btn.OnClick(func() {
				a.setPlaybackSpeed(v)
				a.speedOpen.Set(false)
			})
		}
	})
}

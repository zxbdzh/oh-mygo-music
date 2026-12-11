package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// toneKey 是音色设置的键：播放某本书时按书记，换书不会互相覆盖。
func toneKey(showID string) string {
	if showID == "" {
		return "tone"
	}
	return "tone:" + showID
}

// playingShowID 是当前播放章节所属的书；歌曲或没在播时为空。
func (a *app) playingShowID() string {
	if a.pl == nil {
		return ""
	}
	if tr := a.pl.Current(); tr != nil {
		return tr.ShowID
	}
	return ""
}

// voiceSetting 返回当前音源声明的音色设置，以及这本书生效的值和它的键。
func (a *app) voiceSetting() (music.Setting, string, string, bool) {
	lib := a.library
	if lib == nil || lib.src == nil {
		return music.Setting{}, "", "", false
	}
	for _, setting := range lib.src.Info().Settings {
		if setting.Key != "tone" || setting.Type != "select" || len(setting.Options) == 0 {
			continue
		}
		key := toneKey(a.playingShowID())
		current := lib.src.Setting(key)
		// 这本书还没单独选过，就显示全局默认，和真正会用的音色一致。
		if current == "" {
			current = lib.src.Setting("tone")
		}
		// "auto" 是书级「跟随默认」的哨兵值，界面上对应空值（自动）。
		if current == "auto" {
			current = ""
		}
		return setting, current, key, true
	}
	return music.Setting{}, "", "", false
}

func voiceOptionLabel(setting music.Setting, value string) string {
	for _, option := range setting.Options {
		if option.Value == value {
			return option.Label
		}
	}
	return value
}

// voiceButtonLabel 是按钮上显示的当前音色；没匹配上时才退回设置名，
// 不能永远显示「默认音色」，否则换过的声音看不出来。
func voiceButtonLabel(setting music.Setting, current string) string {
	for _, option := range setting.Options {
		if option.Value == current {
			return option.Label
		}
	}
	return setting.Label
}

// changeTone 写入这本书的音色后重载当前章：插件按音色分缓存，旧音频不会自动换声。
func (a *app) changeTone(setting music.Setting, key, value string) {
	lib := a.library
	if lib == nil {
		return
	}
	stored := value
	if stored == "" {
		// 书级「自动」要压过全局非默认值，用哨兵值表示明确选择。
		stored = "auto"
	}
	if stored == lib.src.Setting(key) {
		return
	}
	a.saveSetting(lib, key, stored, func(err error) {
		if err == nil && a.pl != nil && a.pl.Current().Source == lib.id {
			a.pl.Reload()
		}
	})
}

// voiceButton 是播放页的音色抽屉；只在音源声明了音色选项时出现。
func (a *app) voiceButton(kind string, color s.Color, dark, centerAnchor bool) {
	setting, current, key, ok := a.voiceSetting()
	if !ok {
		return
	}
	// 按钮直接写当前音色，选完立刻能看见换了什么。
	currentLabel := voiceButtonLabel(setting, current)
	button := ui.ButtonBase().Key("voice").Style(s.Height(28), s.Padding(0, 8, 0, 8), s.Radius(999), s.TextColor(color)).Label(currentLabel).Tooltip(setting.Label)
	button.Children(func() {
		ui.Text(currentLabel).Style(s.FontSize(11.5), s.FontWeight(650), s.SingleLine(true))
	})
	// TODO(mygo 1.0): this handler changes a.voiceOpen, a.voiceAnchor, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	button.OnClick(func() {
		if a.voiceOpen && a.voiceAnchor == kind {
			a.voiceOpen = false
		} else {
			a.voiceOpen, a.voiceAnchor = true, kind
		}
	})
	open := a.voiceOpen && a.voiceAnchor == kind
	wasOpen := open
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	ui.PopoverBase(button, &open, func(panel ui.Element) {
		a.voicePopover(panel, button, setting, current, key, dark, centerAnchor)
	}).Key("voice-popover")

	if wasOpen && !open {
		a.voiceOpen = false
	}
}

func (a *app) voicePopover(panel, anchor ui.Element, setting music.Setting, current, key string, dark, centerAnchor bool) {
	pop := popoverColors(dark)
	ink, muted, hover := a.pal.text, a.pal.muted, a.pal.hover
	if dark && !a.pal.dark {
		ink = s.Hex("#f5f5f7")
		muted = s.RGBA(235, 235, 245, 0.56)
		hover = s.RGBA(255, 255, 255, 0.08)
	}
	if centerAnchor {
		panel.AttachTo(anchor, s.AnchorTop, s.AnchorBottom)
	} else {
		panel.AttachTo(anchor, s.AnchorTopEnd, s.AnchorBottomEnd)
	}
	panel.Style(s.Margin(0, 0, 10, 0)).Width(240).Padding(12).Gap(8).Radius(14).
		Background(pop.fill).Border(0.5, pop.edge).
		Shadow(0, 8, 28, -4, s.RGBA(0, 0, 0, 0.24)).
		TextColor(ink).Label(setting.Label)
	ui.Text(setting.Label).Style(s.FontSize(13), s.FontWeight(650))
	for _, option := range setting.Options {
		selected := option.Value == current
		row := ui.ButtonBase().Key(option.Value).Style(s.Height(32), s.Padding(0, 10, 0, 10), s.Radius(8)).Label(option.Label)
		bg, fg := s.Transparent, muted
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		switch {
		case selected:
			bg, fg = a.pal.accent.Alpha(0.16), ink
		case row.Hovered():
			bg, fg = hover, ink
		}
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Style(s.Background(bg)).TextColor(fg)
		row.Children(func() {
			ui.Text(option.Label).Style(s.FontSize(12.5), s.FontWeight(600), s.Grow(1), s.SingleLine(true))
			if selected {
				// TODO(mygo 1.0): .TextColor(a.pal.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(a.pal.accent))
			}
		})
		// TODO(mygo 1.0): this handler changes a.voiceOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		row.OnClick(func() {
			a.voiceOpen = false
			a.changeTone(setting, key, option.Value)
		})
	}
}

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

func (a *app) voiceLibrary() *library {
	if a.inAudiobook() {
		return a.trackLib(a.pl.Current())
	}
	return a.library
}

// voiceSetting 返回当前音源声明的音色设置，以及这本书生效的值和它的键。
func (a *app) voiceSetting() (music.Setting, string, string, bool) {
	lib := a.voiceLibrary()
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
	lib := a.voiceLibrary()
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
		if err == nil && a.pl != nil && a.pl.Current() != nil && a.pl.Current().Source == lib.id {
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
	button := pressGlass(ui.ButtonBase(), 999).Key("voice").Style(s.Height(28), s.Padding(0, 8, 0, 8), s.Radius(999), s.TextColor(color)).Label(currentLabel).Tooltip(setting.Label)
	button.Children(func() {
		ui.Text(currentLabel).Style(s.FontSize(11.5), s.FontWeight(650), s.SingleLine(true))
	})
	button.OnClick(func() {
		if a.voiceOpen.Peek() && a.voiceAnchor == kind {
			a.voiceOpen.Set(false)
		} else {
			a.voiceOpen.Set(true)
			a.voiceAnchor = kind
		}
	})
	if kind == "np" {
		button = a.npGlassButton(button)
	}
	a.popover(button, a.voiceOpen, func(panel ui.Element) {
		a.voicePopover(panel, setting, current, key, dark)
		panel.Key("voice-popover")
	}, popoverPlace(ui.SideTop, popoverAlign(centerAnchor)))

}

func (a *app) voicePopover(panel ui.Element, setting music.Setting, current, key string, dark bool) {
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
	panel.Style(s.Margin(0, 0, 10, 0), s.Width(240), s.Padding(12), s.Gap(8), s.Radius(14), s.Background(pop.fill), s.BorderWidth(0.5), s.BorderColor(pop.edge), s.Shadow(s.BoxShadow{Y: 8, Blur: 28, Spread: -4, Color: s.RGBA(0, 0, 0, 0.24)}), s.TextColor(ink)).Label(setting.Label)
	ui.Text(setting.Label).Style(s.FontSize(13), s.FontWeight(650))
	for _, option := range setting.Options {
		selected := option.Value == current
		row := choiceGlass(ui.ButtonBase(), 8, func() bool { return selected }).Key(option.Value).Style(s.Height(32), s.Padding(0, 10, 0, 10), s.Radius(8)).Label(option.Label)
		if selected {
			row.Style(s.Background(a.pal.accent.Alpha(0.16)), s.TextColor(ink))
		} else {
			row.Style(s.TextColor(muted), s.Hover(s.Background(hover), s.TextColor(ink)))
		}
		row.Children(func() {
			ui.Text(option.Label).Style(s.FontSize(12.5), s.FontWeight(600), s.Grow(1), s.SingleLine(true))
			if selected {
				ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(a.pal.accent))
			}
		})
		row.OnClick(func() {
			a.voiceOpen.Set(false)
			a.changeTone(setting, key, option.Value)
		})
	}
}

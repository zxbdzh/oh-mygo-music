package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/player"
)

type equalizerSettings struct {
	Enabled   bool                  `json:"enabled"`
	Bands     player.EqualizerBands `json:"bands"`
	Custom    player.EqualizerBands `json:"custom"`
	HasCustom bool                  `json:"hasCustom"`
}

func (a *app) applyEqualizer() {
	eq := a.settings.Equalizer
	a.pl.SetEqualizer(eq.Enabled, eq.Bands)
}

func (a *app) saveEqualizer() {
	a.applyEqualizer()
	if err := a.settings.save(); err != nil {
		a.say(T("Could not save preferences"))
	}
	bump(a.settingsRev)
}

func (a *app) equalizerSettingsView(p palette, block settingsBlock) {
	eq := &a.settings.Equalizer
	presets := []struct {
		name  string
		bands player.EqualizerBands
	}{
		{T("Flat"), player.EqualizerBands{}},
		{T("Pop"), player.EqualizerBands{4, 2, 0, 2, 3}},
		{T("Rock"), player.EqualizerBands{5, 2, -1, 3, 4}},
		{T("Jazz"), player.EqualizerBands{3, 1, 0, 2, 3}},
		{T("Vocal"), player.EqualizerBands{-2, -1, 3, 2, 0}},
	}
	keywords := []string{T("Equalizer"), "EQ", T("Bass and treble"), T("Custom")}
	for _, preset := range presets {
		keywords = append(keywords, preset.name)
	}
	block(strings.Join(keywords, " "), func() {
		settingsRowView(p, T("Equalizer"), T("Applies to music decoded here. Remote playback and clip previews bypass EQ."), func() {
			switchSetting(&eq.Enabled, "", a.saveEqualizer).Label(T("Enable equalizer")).Key("equalizer")
		})
		if !eq.Enabled {
			return
		}
		curve := ui.NewSignal(eq.Bands)
		ui.Column().Key("equalizer-controls").Style(s.Gap(8), s.Padding(12, 16), s.Radius(10), s.Background(p.hover)).Children(func() {
			ui.Dynamic(func() {
				a.ps.track.Get()
				if a.pl.Remote() {
					ui.Text(T("The current source controls playback. EQ is inactive.")).Style(s.TextColor(p.muted), s.FontSize(13))
				}
			})
			ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
				for _, preset := range presets {
					actionButton(preset.name).Key(preset.name).Style(s.Height(28), s.Padding(0, 10),
						s.When(func() bool { return curve.Get() == preset.bands }, s.Background(p.accent), s.TextColor(p.onAccent))).OnClick(func() {
						eq.Bands = preset.bands
						a.saveEqualizer()
					})
				}
				actionButton(T("Custom")).Disabled(!eq.HasCustom).Style(s.When(func() bool {
					return eq.HasCustom && curve.Get() == eq.Custom
				}, s.Background(p.accent), s.TextColor(p.onAccent))).OnClick(func() {
					eq.Bands = eq.Custom
					a.saveEqualizer()
				})
				ui.Box().Style(s.Grow(1))
				actionButton(T("Save as Custom")).Disabled(func() bool { return eq.HasCustom && curve.Get() == eq.Custom }).OnClick(func() {
					// 保存失败时保留原槽位，让用户能重试或恢复原曲线。
					prev := *eq
					eq.Custom, eq.HasCustom = eq.Bands, true
					if err := a.settings.save(); err != nil {
						*eq = prev
						a.say(T("Could not save preferences"))
						return
					}
					bump(a.settingsRev)
				})
			})
			for i, hz := range player.EqualizerFrequencies() {
				label := fmt.Sprintf("%d Hz", hz)
				if hz >= 1000 {
					label = fmt.Sprintf("%g kHz", float64(hz)/1000)
				}
				ui.Row().Key(label).Style(s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Text(label).Style(s.Width(56), s.FontSize(13))
					v := ui.NewSignal(eq.Bands[i])
					bar := ui.StepSlider(v, -player.EqualizerLimit, player.EqualizerLimit, 0.5).Label(Tf("Gain at %s", label)).Style(s.Grow(1), s.MinWidth(0))
					// 拖动时只更新音频和选中态，避免重建页面中断拖动。
					a.saveSlider(bar, func() {
						eq.Bands[i] = v.Peek()
						curve.Set(eq.Bands)
						a.applyEqualizer()
					})
					ui.Text(func() string {
						if v.Get() == 0 {
							return "0 dB"
						}
						return fmt.Sprintf("%+.1f dB", v.Get())
					}).Style(s.Width(68), s.TextAlign(s.End), s.FontSize(13), s.TextColor(p.muted))
				})
			}
		})
	})
}

package app

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) savePlaybackTransitions() {
	a.playbackSettingsError = ""
	if err := a.settings.save(); err != nil {
		a.toast = T("Could not save playback settings")
		a.playbackSettingsError = a.toast
	}
	if a.pl != nil {
		a.pl.RefreshTransitions()
	}
	a.redraw()
}

func (a *app) playbackTransitionSettings(row settingsRow, block settingsBlock) {
	preferences := &a.settings
	settingsHeading(block, T("Audio transitions"), iconRepeat)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.playbackSettingsError != "" {
		block(a.playbackSettingsError, func() {
			ui.Text(a.playbackSettingsError).Style(s.FontSize(12), s.TextColor(s.RGB(184, 54, 54)), s.Margin(8, 16, 8, 16))
		})
	}
	row(T("Crossfade"), T("Blend the end of a song into the next on automatic track changes"), func() {
		// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep preferences.CrossfadeEnabled in a *ui.Signal and pass it
		// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
		ui.Switch(&preferences.CrossfadeEnabled).Key("crossfade").Label(T("Crossfade")).OnClick(func() { a.savePlaybackTransitions() })
	})
	a.transitionDuration(row, "crossfade-duration", T("Crossfade duration"), &preferences.CrossfadeDurationMs, 1000, 12000, 500, !preferences.CrossfadeEnabled)
	// 自动混音只改淡化长度，不做变速；节奏测不准时仍用上面的时长。
	row(T("Automatic mixing"), T("Fit the crossfade to the beat; falls back to the duration above when the beat is unclear"), func() {
		// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep preferences.AutoMixEnabled in a *ui.Signal and pass it
		// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
		ui.Switch(&preferences.AutoMixEnabled).Key("auto-mix").Label(T("Automatic mixing")).Disabled(!preferences.CrossfadeEnabled).OnClick(func() { a.savePlaybackTransitions() })
	})
	settingsHeading(block, T("Play and Pause"), iconVolumeLow)
	row(T("Fade playback and pause"), T("Fade in when starting or resuming, and fade out before pausing"), func() {
		// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep preferences.PlaybackFadeEnabled in a *ui.Signal and pass it
		// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
		ui.Switch(&preferences.PlaybackFadeEnabled).Key("playback-fade").Label(T("Fade playback and pause")).OnClick(func() { a.savePlaybackTransitions() })
	})
	a.transitionDuration(row, "pause-fade-duration", T("Pause fade out"), &preferences.PauseFadeOutMs, 50, 1000, 50, !preferences.PlaybackFadeEnabled)
	a.transitionDuration(row, "play-fade-duration", T("Playback fade in"), &preferences.PlayFadeInMs, 50, 1000, 50, !preferences.PlaybackFadeEnabled)
}

func (a *app) transitionDuration(row settingsRow, key, label string, value *int, minimum, maximum, step int, disabled bool) {
	row(label, "", func() {
		values := []int{*value}
		if maximum == 1000 {
			for _, preset := range []int{180, 260} {
				if preset != *value {
					values = append(values, preset)
				}
			}
		}
		for duration := minimum; duration <= maximum; duration += step {
			if duration != *value {
				values = append(values, duration)
			}
		}
		slices.Sort(values)
		labels := make([]string, len(values))
		selected := ""
		for index, duration := range values {
			if maximum > 1000 {
				labels[index] = fmt.Sprintf("%.1f s", float64(duration)/1000)
			} else {
				labels[index] = fmt.Sprintf("%d ms", duration)
			}
			if duration == *value {
				selected = labels[index]
			}
		}
		// 180/260ms 作为独立选项保留，不因控件的标准步进被隐式取整。
		// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep selected in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Select(&selected, labels).Key(key).Label(label).Style(s.Width(170)).Disabled(disabled).Changed() {
			for index, option := range labels {
				if option == selected {
					*value = values[index]
					a.savePlaybackTransitions()
					break
				}
			}
		}
	})
}

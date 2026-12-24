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
		a.say(T("Could not save playback settings"))
		a.playbackSettingsError = T("Could not save playback settings")
	}
	if a.pl != nil {
		a.pl.RefreshTransitions()
	}
	bump(a.settingsRev)
	a.redraw()
}

func (a *app) playbackTransitionSettings(row settingsRow, block settingsBlock) {
	preferences := &a.settings
	settingsHeading(block, T("Audio transitions"), iconRepeat)
	if a.playbackSettingsError != "" {
		block(a.playbackSettingsError, func() {
			ui.Text(a.playbackSettingsError).Style(s.FontSize(12), s.TextColor(s.RGB(184, 54, 54)), s.Margin(8, 16, 8, 16))
		})
	}
	row(T("Crossfade"), T("Blend the end of a song into the next on automatic track changes"), func() {
		switchSetting(&preferences.CrossfadeEnabled, "", a.savePlaybackTransitions).Label(T("Crossfade")).Key("crossfade")
	})
	a.transitionDuration(row, "crossfade-duration", T("Crossfade duration"), &preferences.CrossfadeDurationMs, 1000, 12000, 500, !preferences.CrossfadeEnabled)
	// 自动混音只改淡化长度，不做变速；节奏测不准时仍用上面的时长。
	row(T("Automatic mixing"), T("Fit the crossfade to the beat; falls back to the duration above when the beat is unclear"), func() {
		switchSetting(&preferences.AutoMixEnabled, "", a.savePlaybackTransitions).Label(T("Automatic mixing")).Key("auto-mix").Disabled(!preferences.CrossfadeEnabled)
	})
	settingsHeading(block, T("Play and Pause"), iconVolumeLow)
	row(T("Fade playback and pause"), T("Fade in when starting or resuming, and fade out before pausing"), func() {
		switchSetting(&preferences.PlaybackFadeEnabled, "", a.savePlaybackTransitions).Label(T("Fade playback and pause")).Key("playback-fade")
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
		selected := ui.NewSignal("")
		for index, duration := range values {
			if maximum > 1000 {
				labels[index] = fmt.Sprintf("%.1f s", float64(duration)/1000)
			} else {
				labels[index] = fmt.Sprintf("%d ms", duration)
			}
			if duration == *value {
				selected.Set(labels[index])
			}
		}
		// 180/260ms 作为独立选项保留，不因控件的标准步进被隐式取整。
		glassSelect(selected, labels).Key(key).Label(label).Style(s.Width(170)).Disabled(disabled).OnChange(func() {
			for index, option := range labels {
				if option == selected.Peek() {
					*value = values[index]
					a.savePlaybackTransitions()
					break
				}
			}
		})
	})
}

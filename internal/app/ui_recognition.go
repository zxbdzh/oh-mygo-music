package app

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/recognition"
)

// The entry sits under the search field, where a listener looks for things
// to play, and only on the systems that have a recorder. It opens the panel;
// it does not start listening by itself.
func (a *app) recognitionEntry() {
	if !recognitionAvailable() {
		return
	}
	p := a.pal
	b := ui.ButtonBase().Key("recognize-song").Style(style.Height(32), style.Radius(9), style.Padding(0, 10, 0, 10), style.Gap(8), style.Align(style.Center), style.Margin(0, 0, 14, 0)).FocusRing(false).
		Label(T("Listen for a song")).Tooltip(T("Recognize the song that's playing"))
	if a.recognition.open {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Style(style.Background(p.accent.Alpha(0.14))).Border(1, p.accent.Alpha(0.5))
	} else {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Style(style.Background(p.hover)).Border(1, p.hairline)
	}
	b.Children(func() {
		color := p.muted
		if a.recognition.open {
			color = p.accent
		}
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconMic).Style(style.Width(15), style.Height(15), style.TextColor(color))
		// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Listen for a song")).Style(style.FontSize(12.5), style.TextColor(p.text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
	})
	b.OnClick(func() {
		a.startRecognition()
	})
}

// recognitionDialog is the panel over the app: what the round is doing, what
// it found, or why it could not. Closing it by Esc, its backdrop or its
// button stops the round, so no recorder outlives the panel.
func (a *app) recognitionDialog() {
	wasOpen := a.recognition.open
	d := &a.recognition
	p := a.pal
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep d.open in a *ui.Signal and pass it
	ui.DialogBase(&d.open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		panel.Style(style.Width(440)).Padding(20).Radius(18).Gap(12).
			Background(p.bg).Border(1, p.hairline).Shadow(0, 24, 60, -12, style.RGBA(0, 0, 0, 0.4)).
			Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.94}, Exit: &ui.Motion{Scale: 0.96}})
		panel.Children(func() {
			ui.Column().Style(style.Gap(10)).Children(func() { a.recognitionBody(d) })
		})
	}).Key("recognition")

	if wasOpen && !a.recognition.open {
		a.stopRecognition()
	}
}

// recognitionBody is what the panel shows for the round's phase.
func (a *app) recognitionBody(d *recognitionState) {
	c := ui.Current()
	p := a.pal
	title := T("Listen for a song")
	switch d.phase {
	case recListening:
		title = T("Listening…")
	case recMatching:
		title = T("Recognizing…")
	case recDone:
		if !d.noMatch {
			title = T("Which song is this?")
		}
	case recFailed:
		title = T("Couldn't recognize the song")
	}
	ui.Text(title).Style(style.FontSize(17), style.FontWeight(700))
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch d.phase {
	case recListening:
		a.recognitionSourcePicker(d)
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(a.recognitionListeningText(d)).
			Style(style.FontSize(12.5), style.TextColor(p.muted))
		ui.ProgressBar(float64(d.progress))
		ui.Row().Style(style.Gap(10), style.Justify(style.End)).Children(func() {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			pillButton(nil, T("Cancel"), p.hover.Over(p.bg), p.text).Key("recognition-cancel").OnClick(func() {
				a.stopRecognition()
			})
		})
	case recMatching:
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("The fingerprint is computed on this computer. Only the fingerprint is sent, with no audio and no account.")).
			Style(style.FontSize(12.5), style.TextColor(p.muted))
		ui.Row().Style(style.Gap(10), style.Justify(style.End)).Children(func() {
			pillButton(nil, T("Cancel"), p.hover.Over(p.bg), p.text).Key("recognition-cancel").OnClick(func() {
				a.stopRecognition()
			})
		})
	case recDone:
		if d.noMatch {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Nothing was recognized. Try again with the music closer, or a quieter room.")).
				Style(style.FontSize(12.5), style.TextColor(p.muted))
		} else {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Found on NetEase Cloud Music. Choose a version to search for in your own sources.")).
				Style(style.FontSize(12.5), style.TextColor(p.muted))
			for _, cand := range d.candidates {
				a.recognitionCandidateRow(cand)
			}
		}
		a.recognitionFooter(d)
	case recFailed:
		// 失败后仍可换一路来源重试；切换会停掉旧采集并重开。
		a.recognitionSourcePicker(d)
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(a.recognitionFailureText(d)).Style(style.FontSize(12.5), style.TextColor(p.muted))
		a.recognitionFooter(d)
	}
}

// recognitionListeningText says which source the round is hearing. 系统声音
// 明说是输出混音，不暗示按进程隔离。
func (a *app) recognitionListeningText(d *recognitionState) string {
	switch d.active {
	case recSourceApp:
		return T("Listening to what's playing in this app for about 3 seconds. The audio is used here and not saved.")
	case recSourceSystem:
		return T("Listening to this computer's output mix for about 3 seconds. The audio is used here and not saved.")
	default:
		return T("Hold the music near this computer for about 3 seconds. The recording is used here and not saved.")
	}
}

// recognitionSourcePicker is the three sources a round can listen to. Picking
// one stops the current capture and starts the same round from that source;
// an explicit source is never swapped for another behind the listener's back.
func (a *app) recognitionSourcePicker(d *recognitionState) {
	p := a.pal
	sources := []struct {
		key, label, tooltip string
		src                 recSource
	}{
		{"recognition-source-app", T("This app"), T("Read the song this app is playing, without pausing it."), recSourceApp},
		{"recognition-source-system", T("System audio"), T("Record this computer's output mix. Other sounds and this app's own playback can be included; pause what you don't want to recognize."), recSourceSystem},
		{"recognition-source-ambient", T("Ambient"), T("Record the room with the microphone, for another device's sound."), recSourceAmbient},
	}
	ui.Row().Style(style.Gap(6)).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, s := range sources {
			selected := d.active == s.src
			bg, fg := p.hover, p.text
			if selected {
				bg, fg = p.accent.Alpha(0.16), p.accent
			}
			// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			b := ui.ButtonBase().Key(s.key).Style(style.Height(30), style.Radius(8), style.Padding(0, 12, 0, 12), style.Align(style.Center), style.Background(bg)).FocusRing(false).Label(s.label).Tooltip(s.tooltip)
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if b.Hovered() && !selected {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				b.Style(style.Background(p.hover.Over(p.bg)))
			}
			b.Children(func() {
				// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(s.label).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(fg), style.SingleLine(true))
			})
			b.OnClick(func() {
				a.switchRecognitionSource(s.src)
			})
		}
	})
}

// recognitionCandidateRow is one song the service named, as its own entry:
// the ID is the service's, and pressing it searches the listener's sources
// for a version they can play.
func (a *app) recognitionCandidateRow(cand recognition.Candidate) {
	p := a.pal
	key := "recognition-candidate:" + cand.ID
	// TODO(mygo 1.0): .Background(p.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.ButtonBase().Key(key).Style(style.Padding(10), style.Radius(10), style.Align(style.Center), style.Background(p.hover)).FocusRing(false).
		Label(cand.Name)
	row.Children(func() {
		ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
			ui.Text(cand.Name).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			if artists := strings.Join(cand.Artists, "、"); artists != "" {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(artists).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			}
			if cand.Album != "" {
				// TODO(mygo 1.0): .TextColor(p.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(cand.Album).Style(style.FontSize(11), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			}
		})
		// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Search")).Style(style.FontSize(12), style.TextColor(p.accent))
	})
	row.OnClick(func() {
		a.searchRecognitionCandidate(cand)
	})
}

// recognitionFooter is the buttons of a finished round: search again, or
// close. Nothing is played or queued from here.
func (a *app) recognitionFooter(d *recognitionState) {
	c := ui.Current()
	p := a.pal
	ui.Row().Style(style.Gap(10), style.Justify(style.End)).Children(func() {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		pillButton(nil, T("Try Again"), p.hover.Over(p.bg), p.text).Key("recognition-retry").OnClick(func() {
			a.restartRecognition()
		})
		pillButton(nil, T("Close"), p.accent, p.onAccent).Key("recognition-close").OnClick(func() {
			a.stopRecognition()
		})
	})
}

// restartRecognition closes the finished round and begins another from the
// same choice, explicit or implicit.
func (a *app) restartRecognition() {
	a.beginRecognition(a.recognition.source)
}

// recognitionFailureText says what went wrong, in words a listener can act
// on: a device problem, system audio, silence, audio a fingerprint cannot
// use, a timeout, or the service itself. 内录时的设备与格式问题不是麦克风
// 能解决的。
func (a *app) recognitionFailureText(d *recognitionState) string {
	switch d.failure {
	case recHost:
		return T("The song recognition component isn't available on this computer.")
	case recSystem:
		return T("System audio isn't available. Check the computer's output device, then try again.")
	case recSilence:
		if d.active == recSourceSystem {
			return T("Nothing was heard from the computer's output. Play some sound, then try again.")
		}
		return T("Nothing was heard. Check that the sound is playing and the volume is up, then try again.")
	case recDevice:
		if d.internal {
			return T("This app's audio could not be read. Start a song, or choose another source.")
		}
		return T("No microphone is available, or the system did not allow it. Check the microphone and its permission, then try again.")
	case recFormat:
		if d.internal {
			return T("This song is too short to recognize. Try another song.")
		}
		return T("The microphone's audio could not be used. Try another input device.")
	case recTimeout:
		return T("Recognizing took too long. Try again.")
	default:
		return T("The song recognition service is unavailable right now. Try again later.")
	}
}

package app

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
)

type sourceDiagnosticStep struct {
	label  string
	detail string
	failed bool
}

var diagnosticVersion = regexp.MustCompile(`^[vV]?[0-9]{1,9}(?:\.[0-9]{1,9}){0,3}$`)
var diagnosticProgram = regexp.MustCompile(`^(?:\*|[\pL\pN_][\pL\pN_. -]{0,79})$`)

func (a *app) sourceHealthSummary(lib *library, p palette) {
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if failure := lib.health.failure; !failure.at.IsZero() {
		// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(sourceFailureSummary(failure, a.currentTime())).Style(s.FontSize(11.5), s.TextColor(p.accent), s.SingleLine(true), s.MinWidth(0))
	}
}

func (a *app) sourceDiagnosisButton(lib *library, p palette) {
	c := ui.Current()
	label := T("Source diagnostics")
	// TODO(mygo 1.0): this handler changes a.sourceDiagnosis, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	iconButton(iconFlask, 16, p.muted, label).Key("diagnosis").Tooltip(label).OnClick(func() {
		a.sourceDiagnosis = lib
	})
}

func (a *app) sourceDiagnosticSteps(lib *library) []sourceDiagnosticStep {
	info := lib.src.Info()
	from, origin := pluginFrom(lib)
	switch {
	case lib.id == local.ID:
		from = T("Built-in")
	case from == "":
		from = T("From this computer")
	case origin != "":
		from = sourceDiagnosticHost(origin)
		if from == "" {
			from = T("From this computer")
		}
	}
	version := T("Version not reported")
	if diagnosticVersion.MatchString(info.Version) {
		version = info.Version
	}
	enabled := a.pluginEnabled(lib)
	status := T("Disabled")
	if enabled {
		status = T("Enabled")
	}
	steps := []sourceDiagnosticStep{
		{T("Installed"), version + " · " + from, false},
		{T("Enabled"), status, !enabled},
	}
	if lib.can("account") || lib.can("signIn") {
		status = T("Account status not checked")
		failed := lib.needsSignIn || lib.signedOut()
		if failed {
			status = T("Sign in required")
		} else if lib.account != nil {
			status = T("Signed in")
		} else if lib.accountAsked {
			status, failed = T("Sign in required"), true
		}
		steps = append(steps, sourceDiagnosticStep{T("Account"), status, failed})
	}
	status = T("No program permission required")
	pending := false
	if g, ok := lib.src.(guarded); ok {
		perms := g.Permissions()
		if len(perms.Process) > 0 {
			pending = !g.Granted()
			status = T("Programs allowed")
			if pending {
				status = T("Program permission needed")
			}
			for _, program := range perms.Process {
				// 仅列程序名，避免把本机目录和用户名带入剪贴板。
				if strings.Contains(program, "://") {
					continue
				}
				name := path.Base(strings.ReplaceAll(program, `\`, "/"))
				if diagnosticProgram.MatchString(name) {
					status += " · " + name
				}
			}
		}
	}
	capabilities := append([]string{sourcePlaybackModeText(lib, info)}, sourceCapabilityLabels(lib)...)
	if lib.needsSetup {
		capabilities = append(capabilities, T("Setup required"))
	}
	now := a.currentTime()
	last := sourceRequestText(lib.health.last, now)
	failed := lib.health.last.category != ""
	// 最近请求可能是无关的成功操作，仍保留尚未恢复的失败供排查。
	if f := lib.health.failure; !f.at.IsZero() && f != lib.health.last {
		last += "\n" + T("Unresolved failure") + " · " + sourceRequestText(f, now)
		failed = true
	}
	return append(steps,
		sourceDiagnosticStep{T("Permissions"), status, pending},
		sourceDiagnosticStep{T("Source capabilities"), strings.Join(capabilities, " · "), lib.needsSetup},
		sourceDiagnosticStep{T("Latest request"), last, failed},
	)
}

func (a *app) sourceDiagnostics(lib *library) string {
	var b strings.Builder
	for _, step := range a.sourceDiagnosticSteps(lib) {
		fmt.Fprintf(&b, "%s: %s\n", step.label, step.detail)
	}
	if !lib.health.last.at.IsZero() {
		fmt.Fprintf(&b, "%s: %s\n", T("Request time"), lib.health.last.at.Format(timeFormatDiagnostic))
	}
	if f := lib.health.failure; !f.at.IsZero() && f != lib.health.last {
		fmt.Fprintf(&b, "%s: %s\n", T("Failure time"), f.at.Format(timeFormatDiagnostic))
	}
	return b.String()
}

const timeFormatDiagnostic = "2006-01-02 15:04:05 -0700"

func (a *app) sourceDiagnosisView() {
	c := ui.Current()
	lib := a.sourceDiagnosis
	open := lib != nil
	p := a.pal
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	ui.DialogBase(&open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		sz := c.Size().Get()
		w, h := sz.Width, sz.Height
		// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		panel.Style(s.Width(min(560, w-24))).Height(min(460, h-24)).Padding(20).Radius(18).Gap(12).
			Background(p.bg).Border(1, p.hairline).Shadow(0, 24, 60, -12, s.RGBA(0, 0, 0, 0.4)).
			Label(T("Source diagnostics")).
			Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.94}, Exit: &ui.Motion{Scale: 0.96}})
		panel.Children(func() {
			if lib == nil {
				return
			}
			ui.Text(T("Source diagnostics")+" · "+lib.name()).Style(s.FontSize(17), s.FontWeight(700), s.SingleLine(true))
			ui.ScrollView().Key("steps").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Column().Style(s.Gap(14)).Children(func() {
					// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					for i, step := range a.sourceDiagnosticSteps(lib) {
						color := p.muted
						if step.failed {
							color = p.accent
						}
						ui.Column().Key(i).Style(s.Gap(4)).Children(func() {
							// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(step.label).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(color))
							// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(step.detail).Style(s.FontSize(12), s.TextColor(color), s.LineHeight(1.4))
						})
					}
				})
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				// TODO(mygo 1.0): this handler changes a.toast, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				pillButton(nil, T("Copy diagnostics"), p.hover.Over(p.bg), p.text).Key("copy").OnClick(func() {
					if err := copyText(a.sourceDiagnostics(lib)); err != nil {
						a.toast = T("Could not copy diagnostics")
					} else {
						a.toast = T("Copied diagnostics")
					}
				})
				// TODO(mygo 1.0): this handler changes open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				pillButton(nil, T("Close"), p.hover.Over(p.bg), p.text).Key("close").OnClick(func() {
					open = false
				})
			})
		})
	}).Key("source-diagnosis")

	if !open {
		a.sourceDiagnosis = nil
	}
}

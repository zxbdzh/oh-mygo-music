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
	if failure := lib.health.failure; !failure.at.IsZero() {
		if failure.operation == "Account" && (lib.accountBusy || lib.needsSignIn || lib.needsSetup) {
			return
		}
		ui.Text(sourceFailureSummary(failure, a.currentTime())).Style(s.FontSize(11.5), s.TextColor(p.accent), s.SingleLine(true), s.MinWidth(0))
	}
}

func (a *app) sourceDiagnosisButton(lib *library, p palette) {
	label := T("Source diagnostics")
	iconButton(iconFlask, 16, p.muted, label).Key("diagnosis").Tooltip(label).OnClick(func() {
		a.sourceDiagnosis = lib
		ensureSignal(&a.diagnosisOpen).Set(true)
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
		} else if lib.accountFailed {
			status, failed = T("Account check failed"), true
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
	open := a.diagnosisOpen
	ui.OnCleanup(func() { a.sourceDiagnosis = nil })
	p := a.pal
	a.dialog(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		panel.Style(s.Width(func() float32 { return min(560, c.Size().Get().Width-24) }), s.Height(func() float32 { return min(460, c.Size().Get().Height-24) }), s.Padding(20), s.Radius(18), s.Gap(12), s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.hairline), s.Shadow(s.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: s.RGBA(0, 0, 0, 0.4)})).
			Label(T("Source diagnostics")).Style(s.Enter(s.Scale(0.94)), s.Exit(s.Scale(0.96)), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
		panel.Children(func() {
			if lib == nil {
				return
			}
			// 插件名很长时标题折成两行，不再被截断在弹窗边上。
			ui.Text(T("Source diagnostics")+" · "+lib.name()).Style(s.FontSize(18), s.FontWeight(700), s.MaxLines(2), s.LineHeight(1.25))
			ui.ScrollView().Key("steps").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Column().Style(s.Gap(14)).Children(func() {
					for i, step := range a.sourceDiagnosticSteps(lib) {
						color := p.muted
						if step.failed {
							color = p.accent
						}
						ui.Column().Key(i).Style(s.Gap(4)).Children(func() {
							ui.Text(step.label).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(color))
							ui.Text(step.detail).Style(s.FontSize(13), s.TextColor(color), s.LineHeight(1.4))
						})
					}
				})
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				a.pillDoneButton("copy", T("Copy diagnostics"), p.hover.Over(p.bg), p.text).OnClick(func() {
					if err := copyText(a.sourceDiagnostics(lib)); err != nil {
						a.say(T("Could not copy diagnostics"))
					} else {
						a.markDone("copy")
					}
				})
				pillButton(nil, T("Close"), p.hover.Over(p.bg), p.text).Key("close").OnClick(func() {
					open.Set(false)
				})
			})
		})
	})
}

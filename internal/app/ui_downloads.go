package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) downloadSourceName(id string) string {
	if lib := a.libOf(id); lib != nil {
		return lib.name()
	}
	for _, lib := range a.allLibs {
		if lib.id == id {
			return lib.name()
		}
	}
	return id
}

func (a *app) downloadPage() {
	c := ui.Current()
	p := a.pal
	top, bottom := a.insets()

	var running, succeeded, failed, finished int
	for _, d := range a.downloads.tasks {
		switch d.card.state {
		case backgroundTaskRunning:
			running++
		case backgroundTaskSucceeded:
			succeeded++
			finished++
		case backgroundTaskFailed:
			failed++
			finished++
		case backgroundTaskCanceled:
			finished++
		}
	}

	sub := T("No download tasks")
	if len(a.downloads.tasks) > 0 {
		sub = Tf("%d active · %d completed · %d failed", running, succeeded, failed)
	}

	// TODO(mygo 1.0): .Padding(top + pageGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Key(a.route).TrackScroll(&a.pageScroll).Style(s.Grow(1), s.Padding(top+pageGap, pagePad, bottom+32, pagePad)).ScrollbarInsets(s.Pad(top, 0, bottom, 0)).Children(func() {
		a.startMark()
		defer a.endMark()

		a.heading(T("Downloads"), sub)

		ui.Row().Style(s.Wrap(true), s.Gap(10), s.Align(s.Center), s.Margin(0, 0, 20, 0)).Children(func() {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			segmented(c.Key("download-filter"), &a.downloads.tab, T("All"), T("In progress"), T("Completed"), T("Failed"))
			ui.Spacer()
			if running > 0 {
				ui.Button(T("Cancel All")).Key("cancel-all").OnClick(a.cancelAllDownloads)
			}
			if failed > 0 {
				ui.Button(T("Retry Failed")).Key("retry-failed").OnClick(a.retryFailedDownloads)
			}
			if finished > 0 {
				ui.Button(T("Clear Finished")).Key("clear-finished").OnClick(a.clearFinishedDownloads)
			}
		})

		if len(a.downloads.tasks) == 0 {
			a.empty(T("No download tasks"))
			return
		}

		// 按最新加入顺序从上到下展示，方便用户立即看到刚入队的单曲或批量任务。
		var shown []*downloadTask
		for i := len(a.downloads.tasks) - 1; i >= 0; i-- {
			d := a.downloads.tasks[i]
			if d.card.removed {
				continue
			}
			switch a.downloads.tab {
			case 1:
				if d.card.state != backgroundTaskRunning {
					continue
				}
			case 2:
				if d.card.state != backgroundTaskSucceeded {
					continue
				}
			case 3:
				if d.card.state != backgroundTaskFailed && d.card.state != backgroundTaskCanceled {
					continue
				}
			}
			shown = append(shown, d)
		}

		if len(shown) == 0 {
			a.empty(T("No matching download tasks"))
			return
		}

		ui.Column().Style(s.Gap(10)).Children(func() {
			for _, d := range shown {
				a.downloadDetailCard(d, p)
			}
		})
	})
}

func (a *app) downloadDetailCard(d *downloadTask, p palette) {
	c := ui.Current()
	task := d.card
	// TODO(mygo 1.0): .Background(p.sidebar) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(p.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key(fmt.Sprintf("download-detail-%d", task.id)).
		Style(s.Padding(14, 16), s.Gap(8), s.Radius(10), s.Background(p.sidebar), s.BorderWidth(1), s.BorderColor(p.hairline)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			// TODO(mygo 1.0): .Background(p.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(36), s.Height(36), s.Radius(10), s.Background(p.hover), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				switch {
				case task.waiting:
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(iconQueue).Style(s.Width(17), s.Height(17), s.TextColor(p.muted))
				case task.state == backgroundTaskRunning:
					// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Spinner().Style(s.FontSize(16), s.TextColor(p.accent)).Label(task.status)
				case task.state == backgroundTaskSucceeded:
					// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(iconCheck).Style(s.Width(17), s.Height(17), s.TextColor(p.accent))
				case task.state == backgroundTaskFailed:
					// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(iconX).Style(s.Width(16), s.Height(16), s.TextColor(p.accent))
				default:
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(iconX).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
				}
			})

			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(d.track.Name).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(p.text), s.SingleLine(true))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if d.artists != "" {
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(d.artists).Style(s.FontSize(12.5), s.TextColor(p.muted), s.SingleLine(true))
				}
			})

			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if task.state == backgroundTaskRunning && task.cancel != nil {
					ui.Button(T("Cancel")).Key("cancel").
						Label(Tf("Cancel download: %s", d.track.Name)).
						Style(s.FontSize(12), s.Padding(5, 10)).OnClick(task.cancel)
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if task.state == backgroundTaskSucceeded {
					ui.Button(T("Show in Folder")).Key("show").
						Label(Tf("Show in Folder: %s", d.track.Name)).
						Style(s.FontSize(12), s.Padding(5, 10)).OnClick(func() {
						if d.path == "" {
							task.status = T("Downloaded file is missing")
							return
						}
						if _, err := os.Stat(d.path); err != nil {
							task.status = T("Downloaded file is missing")
							return
						}
						showDownloadedFile(d.path)
					})
					// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
					iconButton(iconTrash, 15, p.muted, Tf("Remove download: %s", d.track.Name)).Key("remove").
						Tooltip(T("Remove")).OnClick(func() { a.removeBackgroundTask(task) })
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if task.state == backgroundTaskFailed || task.state == backgroundTaskCanceled {
					if task.state == backgroundTaskFailed && task.failureAction != nil {
						disabled := task.failureAction.disabled != nil && task.failureAction.disabled()
						ui.Button(task.failureAction.label).Key("guide").
							Style(s.FontSize(12), s.Padding(5, 10)).Disabled(disabled).OnClick(task.failureAction.run)
					}
					if task.retry != nil {
						ui.Button(T("Retry")).Key("retry").
							Label(Tf("Retry download: %s", d.track.Name)).
							Style(s.FontSize(12), s.Padding(5, 10)).OnClick(task.retry)
					}
					iconButton(iconTrash, 15, p.muted, Tf("Remove download: %s", d.track.Name)).Key("remove").
						Tooltip(T("Remove")).OnClick(func() { a.removeBackgroundTask(task) })
				}
			})
		})

		ui.Column().Style(s.Padding(0, 0, 0, 48), s.Gap(6)).Children(func() {
			var meta []string
			if src := a.downloadSourceName(d.track.Source); src != "" {
				meta = append(meta, src)
			}
			if d.quality != "" {
				meta = append(meta, d.quality)
			}
			if d.fileType != "" {
				meta = append(meta, strings.ToUpper(d.fileType))
			}
			switch {
			case d.path != "":
				meta = append(meta, filepath.Base(d.path), filepath.Dir(d.path))
			case d.dir != "":
				meta = append(meta, Tf("Folder: %s", d.dir))
			}
			if len(meta) > 0 {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(strings.Join(meta, " · ")).Style(s.FontSize(12), s.TextColor(p.muted), s.MaxLines(2))
			}

			statusColor := p.muted
			if task.state == backgroundTaskFailed {
				statusColor = p.accent
			}
			// TODO(mygo 1.0): .TextColor(statusColor) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(task.status).Style(s.FontSize(12.5), s.TextColor(statusColor))

			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if task.progress != nil && task.state == backgroundTaskRunning {
				ui.ProgressBar(max(0, min(1, *task.progress))).Label(task.status)
			}
		})
	})
}

func (a *app) downloadPromptDialog() {
	c := ui.Current()
	p := a.pal
	d := &a.downloadPrompt
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	width, _ := sz.Width, sz.Height
	panelWidth := float32(440)
	if width > 0 && width-32 < panelWidth {
		panelWidth = max(280, width-32)
	}
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep d.open in a *ui.Signal and pass it
	ui.DialogBase(&d.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		panel.Style(s.Width(panelWidth)).Padding(24).Radius(18).Gap(14).
			Background(p.bg).Border(1, p.hairline).Shadow(0, 24, 60, -12, s.RGBA(0, 0, 0, 0.4)).
			Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.94}, Exit: &ui.Motion{Scale: 0.96}})

		title := T("Download Song")
		sub := ""
		if d.batch {
			title = T("Batch Download")
			if d.skipped > 0 {
				sub = Tf("%d songs ready to download (%d unavailable skipped)", len(d.items), d.skipped)
			} else {
				sub = Tf("%d songs ready to download", len(d.items))
			}
		} else if len(d.items) == 1 {
			sub = d.items[0].track.Name
			if artists := d.items[0].track.ArtistNames(); artists != "" {
				sub += " · " + artists
			}
		}

		ui.Column().Style(s.Gap(4)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(title).Style(s.FontSize(17), s.FontWeight(700), s.TextColor(p.text))
			if sub != "" {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(sub).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true))
			}
		})

		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Download Quality")).Style(s.FontSize(13), s.TextColor(p.text), s.Grow(1))
			labels := make([]string, len(downloadQualityLevels))
			at := 0
			for i, q := range downloadQualityLevels {
				labels[i] = q.label
				if q.level == d.quality {
					at = i
				}
			}
			if i, ok := choice("prompt-download-quality", T("Download Quality"), labels, at); ok {
				d.quality = downloadQualityLevels[i].level
			}
		})

		ui.Column().Style(s.Gap(6)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Save to Folder")).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(p.text))
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				// TODO(mygo 1.0): .Background(p.sidebar) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Border(p.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Padding(8, 10), s.Radius(8), s.Background(p.sidebar), s.BorderWidth(1), s.BorderColor(p.hairline)).Children(func() {
					// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(d.folder).Style(s.FontSize(12.5), s.TextColor(p.text), s.SingleLine(true))
				})
				ui.Button(T("Browse…")).Key("browse-download-folder").OnClick(func() {
					a.browseDownloadPromptFolder()
				})
			})
		})

		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !d.batch {
			ui.Column().Style(s.Gap(6)).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("File Name")).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(p.text))
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.fileName in a *ui.Signal and pass it
				in := ui.TextInput(&d.fileName).
					Placeholder(d.defaultName).Key("download-filename").
					Label(T("File Name")).Style(s.FontSize(13.5)).AutoFocus()
				in.OnSubmit(func() {
					a.confirmDownloadPrompt()
				})
			})
		}

		ui.Column().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
			a.downloadPromptCheckbox("save-default", T("Save folder and quality as default"), &d.saveAsDefault, p)
			a.downloadPromptCheckbox("dont-ask-again", T("Don't ask again before downloading"), &d.dontAskAgain, p)
		})

		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.errorText != "" {
			// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(d.errorText).Key("download-prompt-error").Role(ui.RoleAlert).Style(s.FontSize(12.5), s.TextColor(p.accent))
		}

		ui.Row().Style(s.Gap(10), s.Justify(s.End), s.Margin(4, 0, 0, 0)).Children(func() {
			// TODO(mygo 1.0): this handler changes d.open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			pillButton(nil, T("Cancel"), p.hover.Over(p.bg), p.text).Key("cancel").OnClick(func() {
				d.open = false
			})
			pillButton(nil, T("Download"), p.accent, p.onAccent).Key("confirm").OnClick(func() {
				a.confirmDownloadPrompt()
			})
		})
	}).Key("download-prompt")

}

func (a *app) downloadPromptCheckbox(key, label string, checked *bool, p palette) {
	btn := ui.ButtonBase().Key(key).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(8), s.Padding(2, 0)).
		FocusRing(false).Label(label)
	btn.Children(func() {
		box := ui.Box().Style(s.Width(16), s.Height(16), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if *checked {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			box.Style(s.Background(p.accent)).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.onAccent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(iconCheck).Style(s.Width(11), s.Height(11), s.TextColor(p.onAccent))
			})
		} else {
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			box.Style(s.BorderWidth(1.5), s.BorderColor(p.muted.Alpha(0.55)))
		}
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(s.FontSize(12.5), s.TextColor(p.muted))
	})
	// TODO(mygo 1.0): this handler changes *checked, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	btn.OnClick(func() {
		*checked = !*checked
	})
}

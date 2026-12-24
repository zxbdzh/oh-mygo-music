package app

import (
	"fmt"
	"path/filepath"
	"slices"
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
	ui.Dynamic(func() { a.tasksRev.Get(); a.downloadPageContent() })
}

func (a *app) downloadPageContent() {
	p := a.pal
	top, bottom := a.insets()
	ui.ScrollView().Key(a.route).TrackScroll(a.pageScroll).Style(s.Grow(1), a.pagePadding(top+pageGap, pagePad, bottom+32)).ScrollbarInsets(s.Pad(top, 0, bottom, 0)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(22), s.MarginBottom(6)).Children(func() {
			toolPageTitle(T("Downloads")).Style(s.FontSize(26))
			a.browseTabs(&a.downloads.tab, func(i int) {
				a.downloads.tab = i
				bump(a.tasksRev)
				if i == 1 {
					a.refreshDownloadedFiles()
				}
			}, T("Download Tasks"), T("Downloaded")).Key("download-tabs")
		})
		if a.downloads.tab == 1 {
			a.downloadedPage()
			return
		}
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true), s.Margin(12, 0, 10, 0)).Children(func() {
			labels := []string{T("All"), T("In progress"), T("Failed"), T("Completed"), T("Canceled")}
			a.filterTabs(ui.Row().Style(s.Gap(8)), len(labels), a.downloads.filter, func(i int) {
				a.downloads.filter = i
				bump(a.tasksRev)
			}, func(i int, active func() bool) ui.Element {
				b := ui.ButtonBase().Key(labels[i]).Label(labels[i]).Style(s.Padding(5, 3), s.Hover(s.Background(p.hover)), s.Radius(6))
				if a.glassOn(ui.Current()) {
					b.Style(s.PaddingX(8), s.Checked(s.Background(p.selectedTint())))
				}
				return b.Children(func() {
					ui.Text(labels[i]).Style(s.FontSize(12.5), s.SingleLine(true), s.TextColor(func() s.Color {
						if active() {
							return p.accent
						}
						return p.muted
					}))
				})
			})
			ui.Spacer()
			running, paused := false, false
			for _, d := range a.downloads.tasks {
				running = running || d.card.state == backgroundTaskRunning
				paused = paused || d.paused
			}
			// 批量操作与筛选项同高同字号，状态变化时这一行不会跳动。
			batch := func(label string, run func()) {
				actionButton(label).Style(s.FontSize(12), s.Padding(5, 8)).OnClick(run)
			}
			if running && a.downloads.filter < 2 {
				batch(T("Pause All"), func() { a.pauseDownloads(a.downloads.tasks) })
				batch(T("Cancel All"), a.cancelAllDownloads)
			} else if paused && a.downloads.filter < 2 {
				batch(T("Resume All"), func() { a.resumeDownloads(a.downloads.tasks) })
			}
			if a.downloads.filter == 2 {
				batch(T("Retry Failed"), a.retryFailedDownloads)
			}
			if a.downloads.filter == 3 || a.downloads.filter == 4 {
				batch(T("Clear Finished"), func() { a.clearDownloadFilter() })
			}
		})
		groups := a.downloadGroups()
		if len(groups) == 0 {
			switch {
			case len(a.downloads.tasks) == 0:
				// 一条任务都没有：说清是还没有下载，并给出找歌的入口。
				a.empty(T("No download tasks"), a.emptySearch("downloads-empty-search"))
			case a.downloads.filter != 0:
				// 筛过才给「显示全部」；一条任务都没有时这个入口没有意义。
				a.empty(T("No matching download tasks"), emptyAction{icon: iconQueue, label: T("Show All"), key: "downloads-show-all", click: func() {
					a.downloads.filter = 0
					bump(a.tasksRev)
				}})
			default:
				a.empty(T("No matching download tasks"))
			}
			return
		}
		ui.Column().Style(s.Gap(2)).Children(func() {
			for _, group := range groups {
				a.downloadGroupCard(group, p)
			}
		})
	})
}

func (a *app) downloadDetailCard(d *downloadTask, p palette) {
	task := d.card
	key := fmt.Sprintf("details-%d", task.id)
	expanded := a.downloads.expanded[key]
	ui.Column().Key(fmt.Sprintf("download-detail-%d", task.id)).
		Style(s.Padding(8, 2), s.Gap(4), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.hairline)).Children(func() {
		// 窄窗放不下状态列和操作列时整组换行，歌名不会被挤成一两个字符。
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
			ui.Box().Style(s.Width(36), s.Height(36), s.Radius(10), s.Background(p.hover), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				switch {
				case task.waiting:
					ui.Icon(iconQueue).Style(s.Width(17), s.Height(17), s.TextColor(p.muted))
				case task.state == backgroundTaskRunning:
					ui.Spinner().Style(s.FontSize(16), s.TextColor(p.accent)).Label(task.status)
				case task.state == backgroundTaskSucceeded:
					ui.Icon(iconCheck).Style(s.Width(17), s.Height(17), s.TextColor(p.muted))
				case task.state == backgroundTaskFailed:
					ui.Icon(iconX).Style(s.Width(16), s.Height(16), s.TextColor(p.accent))
				default:
					ui.Icon(iconX).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
				}
			})

			ui.Column().Style(s.Grow(1), s.Basis(200), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(d.track.Name).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(p.text), s.SingleLine(true))
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					if d.artists != "" {
						ui.Text(d.artists).Style(s.FontSize(12), s.MinWidth(0), s.TextColor(p.muted), s.SingleLine(true))
					}
					detail := a.downloadSourceName(d.track.Source)
					if task.state == backgroundTaskSucceeded {
						detail += " · " + a.qualityDisplayName(d.actualQuality) + " " + strings.ToUpper(d.fileType)
					}
					ui.Text(detail).Style(s.FontSize(11), s.TextColor(p.muted), s.SingleLine(true))
				})
			})
			ui.Column().Style(s.Width(146), s.Gap(4), s.NoShrink(true)).Children(func() {
				color := p.muted
				if task.state == backgroundTaskFailed {
					color = p.accent
				}
				ui.Text(task.status).Style(s.FontSize(13), s.TextColor(color), s.MaxLines(2))
				if task.progress != nil && task.state == backgroundTaskRunning {
					ui.ProgressBar(max(0, min(1, *task.progress))).Label(task.status)
				}
				if d.paused {
					ui.Text(T("Resume will restart this file")).Style(s.FontSize(12), s.TextColor(p.muted), s.MaxLines(2))
				}
			})

			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(180), s.Justify(s.End), s.NoShrink(true)).Children(func() {
				if task.state == backgroundTaskRunning && task.cancel != nil {
					iconButton(iconPause, 15, p.text, Tf("Pause download: %s", d.track.Name)).Key("pause").
						Tooltip(T("Pause transfer")).OnClick(func() { a.pauseDownloads([]*downloadTask{d}) })
					iconButton(iconX, 15, p.muted, Tf("Cancel download: %s", d.track.Name)).Key("cancel").
						Tooltip(T("Cancel")).OnClick(task.cancel)
				}
				if task.state == backgroundTaskSucceeded {
					iconButton(iconFolder, 16, p.muted, Tf("Show in Folder: %s", d.track.Name)).Key("show").
						Tooltip(T("Show in Folder")).OnClick(task.actions[0].run)
					iconButton(iconTrash, 15, p.muted, Tf("Remove download: %s", d.track.Name)).Key("remove").
						Tooltip(T("Remove")).OnClick(func() { a.removeBackgroundTask(task) })
				}
				if task.state == backgroundTaskFailed || task.state == backgroundTaskCanceled {
					if task.state == backgroundTaskFailed && task.failureAction != nil {
						disabled := task.failureAction.disabled != nil && task.failureAction.disabled()
						actionButton(task.failureAction.label).Key("guide").
							Style(s.FontSize(12), s.Padding(5, 10)).Disabled(disabled).OnClick(task.failureAction.run)
					}
					if d.paused {
						iconButton(iconPlay, 15, p.text, Tf("Resume download: %s", d.track.Name)).
							Tooltip(T("Resume transfer")).OnClick(func() { a.resumeDownloads([]*downloadTask{d}) })
					} else if task.retry != nil {
						iconButton(iconRefresh, 15, p.text, Tf("Retry download: %s", d.track.Name)).Key("retry").
							Tooltip(T("Retry")).OnClick(task.retry)
					}
					iconButton(iconTrash, 15, p.muted, Tf("Remove download: %s", d.track.Name)).Key("remove").
						Tooltip(T("Remove")).OnClick(func() { a.removeBackgroundTask(task) })
				}
				iconButton(iconMore, 16, p.muted, Tf("Download details: %s", d.track.Name)).OnClick(func() {
					if a.downloads.expanded == nil {
						a.downloads.expanded = make(map[string]bool)
					}
					a.downloads.expanded[key] = !expanded
					bump(a.tasksRev)
				})
			})
		})

		if !expanded {
			return
		}
		ui.Column().Style(s.Padding(0, 0, 0, 48), s.Gap(6)).Children(func() {
			var meta []string
			if src := a.downloadSourceName(d.track.Source); src != "" {
				meta = append(meta, src)
			}
			if d.quality != "" {
				meta = append(meta, Tf("Requested %s", a.qualityDisplayName(d.quality)))
			}
			if d.fileType != "" {
				meta = append(meta, a.qualityDisplayName(d.actualQuality), strings.ToUpper(d.fileType))
			}
			switch {
			case d.path != "":
				meta = append(meta, filepath.Base(d.path), filepath.Dir(d.path))
			case d.dir != "":
				meta = append(meta, Tf("Folder: %s", d.dir))
			}
			if len(meta) > 0 {
				ui.Text(strings.Join(meta, " · ")).Style(s.FontSize(12), s.TextColor(p.muted), s.MaxLines(2))
			}

		})
	})
}

func (a *app) downloadPromptDialog() {
	c := ui.Current()
	p := a.pal
	d := &a.downloadPrompt
	// 弹窗关闭只更新局部视图，不能等外层窗口重建才报告账号变化或重名。
	confirm := func() {
		a.confirmDownloadPrompt()
		if a.toast != "" {
			ui.Current().Toast(a.toast)
			a.say("")
		}
	}
	a.dialog(ensureSignal(&d.open), func(backdrop, panel ui.Element) {
		panelWidth := func() float32 {
			return max(280, min(440, c.Size().Get().Width-32))
		}
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		panel.Style(s.Width(panelWidth), s.Padding(24), s.Radius(18), s.Gap(14),
			s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.hairline), s.Shadow(s.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: s.RGBA(0, 0, 0, 0.4)})).Style(s.Enter(s.Scale(0.94)), s.Exit(s.Scale(0.96)), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))

		title := T("Download Song")
		sub := ""
		if d.batch {
			title = T("Batch Download")
		} else if len(d.items) == 1 {
			sub = d.items[0].track.Name
			if artists := d.items[0].track.ArtistNames(); artists != "" {
				sub += " · " + artists
			}
		}

		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text(title).Style(s.FontSize(17), s.FontWeight(700), s.TextColor(p.text))
			if sub != "" {
				ui.Text(sub).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true))
			}
		})

		if d.batch {
			ui.Dynamic(func() {
				d.rev.Get()
				selected, reused, separate := 0, 0, 0
				quality := a.resolveDownloadQuality(d.quality)
				for _, item := range d.items {
					if !item.included {
						continue
					}
					selected++
					if item.reusable(d.folder, quality) != nil {
						reused++
					} else if len(item.copies) > 0 {
						separate++
					}
				}
				summary := Tf("Selected %d · Download %d · Reuse %d · Unavailable %d", selected+d.skipped, selected-reused, reused, d.skipped)
				if d.checking {
					summary = T("Checking existing downloads…")
				}
				ui.Text(summary).Style(s.FontSize(13), s.TextColor(p.text))
				if separate > 0 {
					ui.Text(Tf("Save separate copies for %d existing songs", separate)).Style(s.FontSize(12), s.TextColor(p.muted))
				}
				ui.ScrollView().Style(s.MaxHeight(100)).Children(func() {
					next := 0
					for i, track := range d.tracks {
						name := track.Name + " · " + a.downloadSourceName(track.Source)
						if track.Source == "" {
							name = track.Name + " · " + a.name()
						}
						if next == len(d.items) || d.items[next].position != i {
							downloadPromptNote(name+" · "+T("unavailable"), p.muted)
							continue
						}
						item := &d.items[next]
						next++
						if item.reusable(d.folder, quality) != nil {
							if !item.included {
								a.downloadPromptCheckbox(fmt.Sprintf("pick-%d", i), name, &item.included, p)
								continue
							}
							downloadPromptNote(name+" · "+T("Reuse saved file"), p.accent)
							continue
						}
						a.downloadPromptCheckbox(fmt.Sprintf("pick-%d", i), name, &item.included, p)
					}
				})
			})
		}

		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(T("Download Quality")).Style(s.FontSize(13), s.TextColor(p.text), s.Grow(1))
			labels := make([]string, len(downloadQualityLevels))
			at := 0
			for i, q := range downloadQualityLevels {
				labels[i] = q.label
				if q.level == d.quality {
					at = i
				}
			}
			choice("prompt-download-quality", T("Download Quality"), labels, at, func(i int) {
				d.quality = downloadQualityLevels[i].level
				bump(d.rev)
			})
		})

		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Text(T("Save to Folder")).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(p.text))
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Padding(8, 10), s.Radius(8), s.Background(p.sidebar), s.BorderWidth(1), s.BorderColor(p.hairline)).Children(func() {
					ui.Dynamic(func() {
						d.rev.Get()
						ui.Text(d.folder).Style(s.FontSize(12.5), s.TextColor(p.text), s.SingleLine(true)).Tooltip(d.folder)
					})
				})
				actionButton(T("Browse…")).Key("browse-download-folder").OnClick(func() {
					a.browseDownloadPromptFolder()
				})
			})
		})

		if !d.batch {
			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.Text(T("File Name")).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(p.text))
				in := draftInput(&d.fileName)
				in.
					Placeholder(d.defaultName).Key("download-filename").
					Label(T("File Name")).Style(s.FontSize(13.5)).AutoFocus()
				in.OnSubmit(confirm)
			})
		}

		ui.Dynamic(func() {
			d.rev.Get()
			ui.Column().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
				a.downloadPromptCheckbox("save-default", T("Save folder and quality as default"), &d.saveAsDefault, p)
				a.downloadPromptCheckbox("dont-ask-again", T("Skip confirmation for single songs"), &d.dontAskAgain, p)
			})
		})

		ui.Dynamic(func() {
			d.rev.Get()
			if d.errorText != "" {
				ui.Text(d.errorText).Key("download-prompt-error").Role(ui.RoleAlert).Style(s.FontSize(12.5), s.TextColor(p.accent))
			}
		})

		ui.Row().Style(s.Gap(10), s.Justify(s.End), s.Margin(4, 0, 0, 0)).Children(func() {
			pillButton(nil, T("Cancel"), p.hover.Over(p.bg), p.text).Key("cancel").OnClick(func() {
				ensureSignal(&d.open).Set(false)
			})
			ui.Dynamic(func() {
				d.rev.Get()
				disabled := d.checking || !slices.ContainsFunc(d.items, func(item downloadPromptItem) bool { return item.included })
				pillButton(nil, T("Download"), p.accent, p.onAccent).Key("confirm").Disabled(disabled).OnClick(confirm)
			})
		})
	})

}

// downloadPromptNote 是不带勾选框的说明行（不可用、复用已有文件）：左边留出勾选框的位置，文字和带勾选框的行对齐。
func downloadPromptNote(text string, color s.Color) ui.Element {
	return ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(2, 0)).Children(func() {
		ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true))
		ui.Text(text).Style(s.FontSize(12), s.TextColor(color), s.SingleLine(true))
	})
}

func (a *app) downloadPromptCheckbox(key, label string, checked *bool, p palette) {
	btn := ui.ButtonBase().Key(key).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(8), s.Padding(2, 0)).
		FocusRing(false).Label(label)
	btn.Children(func() {
		box := ui.Box().Style(s.Width(16), s.Height(16), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
		if *checked {
			checkboxLight(btn, func() bool { return *checked })
			box.Style(s.Background(p.accent)).Children(func() {
				ui.Icon(iconCheck).Style(s.Width(11), s.Height(11), s.TextColor(p.onAccent))
			})
		} else {
			box.Style(s.BorderWidth(1.5), s.BorderColor(p.muted.Alpha(0.55)))
		}
		ui.Text(label).Style(s.FontSize(12.5), s.TextColor(p.muted), s.SingleLine(true))
	})
	btn.OnClick(func() {
		*checked = !*checked
		bump(a.downloadPrompt.rev)
	})
}

package app

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	ds "mygo-music/internal/devicesync"
)

func (a *app) deviceSettings(row settingsRow, block settingsBlock) {
	d, p := &a.device, a.pal
	refresh := func() { bump(a.settingsRev) }
	line := func(label string) {
		block(label, func() {
			ui.Text(label).Style(s.FontSize(12.5), s.LineHeight(1.45), s.TextColor(p.muted), s.Margin(5, 0, 9, 0))
		})
	}
	buttons := func(fn func()) {
		block(T("WebDAV configuration sync"), func() { ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Margin(8, 0)).Children(fn) })
	}
	button := func(label string, fn func()) { actionButton(label).Key(label).Disabled(d.busy).OnClick(fn) }
	primary := func(label string, fn func()) {
		pillButton(nil, label, p.accent, p.onAccent).Key(label).Disabled(d.busy).OnClick(fn)
	}
	field := func(label, hint string, value *string, secret bool) {
		block(label, func() {
			ui.Row().Key(label).Style(s.Gap(10), s.Align(s.Center), s.Margin(5, 0)).Children(func() {
				ui.Text(label).Style(s.Width(92), s.FontSize(13), s.TextColor(p.muted))
				text := ui.NewSignal(*value)
				ui.TextInput(text).Password(secret).Placeholder(hint).Key(label).Label(label).Disabled(d.busy).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13)).OnChange(func() {
					*value = text.Peek()
					// 重试时只为原网盘保留登录密码，不能随地址或账号变化发送给另一个目标。
					if (value == &d.cfg.Server || value == &d.cfg.Username) && d.pass != "" {
						d.pass, d.message = "", ""
						refresh()
					}
				})
			})
		})
	}
	feedback := func() {
		switch {
		case d.busy:
			line(T("Checking settings…"))
		case d.message != "":
			block(d.message, func() {
				ui.Text(d.message).Style(s.FontSize(13), s.TextColor(alertInk), s.Margin(4, 0, 4, 102))
			})
		case d.confirm != "unlock":
			line(T("Use a different password to encrypt sync data (at least 10 bytes, e.g. 10 letters or digits)."))
		}
	}
	if d.plan != nil || d.enabled() && !d.rotate && d.confirm != "unlock" {
		if d.busy {
			line(T("Checking settings…"))
		} else if d.message != "" {
			line(d.message)
		}
	}
	if d.plan != nil && d.plan.mode != syncAuto {
		// 设置搜索只显示入口，不能把差异和恢复码带到搜索结果。
		if !d.plan.savingCode || a.settingsQuery != "" {
			buttons(func() {
				button(T("Open sync preview"), func() { a.open(route{page: pageSettings, id: "device-sync"}) })
			})
			return
		}
		line(T("Keep the recovery code offline. Anyone with it and the drive file can unlock all synced data."))
		block(T("Recovery code"), func() {
			ui.Text(d.plan.code).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(a.pal.text))
		})
		buttons(func() {
			button(T("Back to preview"), func() { d.plan.savingCode, d.message = false, ""; refresh() })
			button(T("Copy recovery code"), func() {
				if copyText(d.plan.code) != nil {
					d.message = T("Couldn't copy. Save manually.")
				} else {
					d.message = T("Copied. Keep it safe.")
				}
				refresh()
			})
			primary(T("Saved, confirm sync"), a.confirmDevice)
		})
		return
	}
	if d.confirm == "unlock" {
		line(T("Enter your new sync password or recovery code. Your settings and key will stay unchanged until you confirm."))
		field(T("Sync password"), T("Or enter a recovery code"), &d.secret, true)
		feedback()
		buttons(func() {
			button(T("Cancel"), a.cancelDevice)
			primary(T("Unlock and preview"), func() { a.beginDevice(syncJoin) })
		})
		return
	}
	if d.rotate {
		line(T("Revoke drive access on the lost device first. Other computers will need to unlock again. Old copies and service logins are unaffected."))
		field(T("New sync password"), T("Must differ from the drive password"), &d.secret, true)
		feedback()
		buttons(func() {
			button(T("Cancel"), a.cancelDevice)
			primary(T("Create new recovery code"), func() { a.beginDevice(syncRotate) })
		})
		return
	}
	if d.enabled() {
		status := T("Connected")
		if !d.base.Last.IsZero() {
			status = T("Last synced ") + d.base.Last.Local().Format("01-02 15:04")
		}
		if d.dirty && d.base.Common != nil && a.settingsPage == "device-sync" {
			// 通过上次基准统计，排除只保留在本机的账号、路径和停用分组。
			p := devicePlan{base: d.base, groups: d.base.Groups, original: a.deviceValues(d.base.Groups)}
			p.cloud.Items = d.base.Common
			p.compare()
			if n := len(p.diffs); n > 0 {
				status += Tf(" · %d local changes", n)
			}
		}
		if d.conflicts > 0 {
			status += Tf(" · %d conflicts", d.conflicts)
		}
		line(status + "  ·  " + d.cfg.Directory + "oh-mygo-sync/")
		buttons(func() {
			primary(T("Sync now"), func() { a.beginDevice(syncAuto) })
			button(T("Review differences"), func() { a.beginDevice(syncReview) })
		})
		line(T("Sync on startup, 10 seconds after changes, and every 5 minutes."))
	} else {
		line(T("First computer? Create a new space. On another computer, unlock the same folder to preview settings."))
		if a.settings.Listening != nil {
			row(T("Use audiobook connection"), T("Settings are stored separately from listening progress."), func() {
				switchSetting(&d.reuse, "", func() {
					d.message = ""
					if d.reuse {
						d.cfg = *a.settings.Listening
						d.pass = ""
					}
					refresh()
				}).Label(T("Use audiobook connection")).Disabled(d.busy)
			})
		}
		if !d.reuse {
			field(T("Drive URL"), "https://example.com/dav/", &d.cfg.Server, false)
			field(T("Directory"), T("Default: myMusic"), &d.cfg.Directory, false)
			field(T("Username"), T("WebDAV username"), &d.cfg.Username, false)
			field(T("Drive password"), T("Stored only in your system keychain"), &d.pass, true)
		}
		field(T("Sync password"), T("Separate encryption password, or a recovery code to unlock"), &d.secret, true)
		feedback()
		buttons(func() {
			primary(T("Create new space"), func() { a.beginDevice(syncCreate) })
			button(T("Unlock and preview"), func() { a.beginDevice(syncJoin) })
		})
	}
	settingsHeading(block, T("What to sync"), iconDatabase)
	group := func(label, desc string, skip *bool) {
		row(label, desc, func() {
			on := !*skip
			switchSetting(&on, "", func() {
				*skip = !on
				if d.enabled() {
					a.beginDevice(syncReview)
				} else {
					refresh()
				}
			}).Label(label).Key(label).Disabled(d.busy)
		})
	}
	group(T("Interface layout"), T("Startup page, sidebar and playback bar order, panel widths"), &d.groups.SkipLayout)
	group(T("Online song lyrics"), T("Version, style, timing and instrumental markers"), &d.groups.SkipSongs)
	if !d.enabled() {
		return
	}
	a.deviceRecords(row, line, buttons, button)
	settingsHeading(block, T("Security and devices"), iconSettings)
	buttons(func() {
		button(T("Change sync protection"), func() { d.rotate = true; d.message = ""; refresh() })
		button(T("Unlock again"), func() { d.confirm = "unlock"; d.message = ""; refresh() })
		button(T("Turn off sync"), a.disableDevice)
	})
	line(T("Remove the sync key on this computer. Local settings, service logins and drive data are kept."))
}

type deviceButtons func(func())
type deviceButton func(string, func())

func deviceReviewNotes(p *devicePlan) []string {
	var notes []string
	// 在线单曲可能有几千项，只有账号和音源清单需要额外说明。
	for k, v := range p.remote {
		if !recordKey(k) || v == "null" || p.local[k] != v {
			continue
		}
		if strings.HasPrefix(k, "source/") && p.original[k] == "" {
			notes = append(notes, Tf("Missing %s · %s. Review permissions separately after sync.", deviceLabel(k), syncDisplay(k, v)))
		}
		if strings.HasPrefix(k, "account/") && p.original[k] != v {
			if p.original[k] != "" {
				notes = append(notes, Tf("%s: keeping the local login. Bulk choices do not change accounts.", deviceLabel(k)))
			} else {
				notes = append(notes, Tf("%s · %s. Keeping local login. Verify if signed out.", deviceLabel(k), syncDisplay(k, v)))
			}
		}
	}
	slices.Sort(notes)
	return notes
}

func recordKey(k string) bool {
	return strings.HasPrefix(k, "account/") || strings.HasPrefix(k, "source/")
}
func (a *app) deviceRecords(row settingsRow, line func(string), buttons deviceButtons, button deviceButton) {
	d := &a.device
	current := a.deviceValues(syncGroups{SkipLayout: true, SkipSongs: true})
	change := func(k, x string) {
		d.editKey, d.editValue = k, x
		a.beginDevice(syncReview)
	}
	for _, k := range slices.Sorted(maps.Keys(d.base.Common)) {
		if !recordKey(k) {
			continue
		}
		v, local := d.base.Common[k], current[k]
		if v == "null" && local == "" {
			continue
		}
		name := deviceLabel(k)
		desc := syncDisplay(k, v)
		source := strings.HasPrefix(k, "source/")
		if local == "" {
			lib := a.libOf(strings.TrimPrefix(k, "account/music/"))
			if strings.HasPrefix(k, "account/music/") && lib != nil && (lib.accountFailed || lib.accountBusy) {
				desc += T(" · Can't verify the local account right now")
			} else if strings.HasPrefix(k, "account/mv/") && a.mvCredential != "" {
				desc += T(" · Keeping local login. Verify identity in MV settings.")
			} else if source {
				desc += T(" · Not installed here. Check origin and permissions first.")
			} else {
				desc += T(" · Sign in again on this computer")
			}
		} else if local != v {
			desc += T(" · Keeping local account: ") + syncDisplay(k, local)
		}
		row(name, desc, func() {
			ui.Row().Key(k).Style(s.Gap(5)).Children(func() {
				if source && local == "" {
					var src syncSource
					json.Unmarshal([]byte(v), &src)
					if src.Repo != "" {
						button(T("Review permissions"), func() {
							if a.installer.busy {
								return
							}
							a.cancelInstall()
							a.installer.github, a.installer.repo, a.installer.err = true, src.Repo, ""
							ensureSignal(&a.installer.open).Set(true)
							a.openPlugins()
							a.fetchInstall(strings.TrimPrefix(k, "source/"))
						})
					}
				}
				if local != "" && local != v {
					button(T("Use local record"), func() { d.confirm = "replace/" + k; bump(a.settingsRev) })
				}
				if v != "null" {
					button(T("Remove from sync"), func() { d.confirm = "remove/" + k; bump(a.settingsRev) })
				}
			})
		})
		if d.confirm == "remove/"+k || d.confirm == "replace/"+k {
			value := local
			warning := T("Replace the drive record with local details. Other computers will stay signed in.")
			if d.confirm == "remove/"+k {
				value = "null"
				warning = T("New devices won't restore this record. Installed plugins and logins will be kept.")
			}
			line(warning)
			buttons(func() {
				button(T("Cancel"), a.cancelDevice)
				button(T("Review changes"), func() { change(k, value) })
			})
		}
	}
}

type deviceResultRow struct {
	key, value string
	upload     bool
}

func deviceResults(p *devicePlan) []deviceResultRow {
	rows := make([]deviceResultRow, 0, len(p.diffs))
	for _, diff := range p.diffs {
		value := diff.There
		if diff.Choice == ds.Local {
			value = diff.Here
		}
		rows = append(rows, deviceResultRow{diff.Name, syncDisplay(diff.Name, value), diff.Choice == ds.Local})
	}
	return rows
}

func (a *app) deviceResultView() {
	d, p := &a.device, a.pal
	up := 0
	for _, r := range d.result {
		if r.upload {
			up++
		}
	}
	ui.Column().Key("sync-result").Style(s.Grow(1), s.MinHeight(0), s.Padding(12, 22), s.Gap(10)).Children(func() {
		toolPageTitle(T("Sync complete")).Style(s.FontSize(19))
		if d.message != "" {
			ui.Text(d.message).Style(s.TextColor(p.muted), s.FontSize(13))
		}
		if len(d.result) == 0 {
			ui.Text(T("No configuration changes")).Style(s.TextColor(p.muted), s.FontSize(13))
		}
		ui.List(d.result, func(r deviceResultRow) string { return r.key }, func(r deviceResultRow, _ ui.ListRow) {
			direction := T("Applied locally")
			if r.upload {
				direction = T("Uploaded to drive")
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Padding(9, 0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.hairline)).Children(func() {
				ui.Text(deviceLabel(r.key)).Style(s.Width(135), s.NoShrink(true), s.FontSize(13), s.TextColor(p.muted))
				ui.Text(r.value).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(p.text))
				ui.Text(direction).Style(s.NoShrink(true), s.FontSize(12), s.TextColor(p.muted))
			})
		}).Style(s.Grow(1), s.MinHeight(0))
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			ui.Text(Tf("Uploaded: %d · Applied: %d", up, len(d.result)-up)).Style(s.Grow(1), s.TextColor(p.muted), s.FontSize(13))
			pillButton(nil, T("Back to sync settings"), p.accent, p.onAccent).OnClick(func() {
				d.result = nil
				bump(a.settingsRev)
			})
		})
	})
}

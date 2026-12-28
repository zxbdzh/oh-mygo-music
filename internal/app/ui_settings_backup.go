package app

import (
	"errors"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type backupState struct {
	excludePrefs, excludeLayout, excludeSongs bool
	busy, overwrite                           bool
	preview                                   *settingsBackup
	file                                      string
	added, conflicts                          int
}

var chooseSettingsBackup = func(a *app, exporting bool) (string, error) {
	filters := []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}}
	if exporting {
		dir, _ := mygo.App.Path(mygo.PathDownloads)
		name := "oh-mygo-music-" + time.Now().Format("20060102-150405") + ".json"
		return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: T("Export backup"), DefaultPath: filepath.Join(dir, name), Filters: filters, CreateDirectories: true})
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: T("Open backup"), Filters: filters})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (a *app) selectedBackup() settingsBackup {
	d := &a.backup
	b := settingsBackup{Format: backupFormat}
	if d.preview != nil {
		b = *d.preview
	} else {
		if !d.excludePrefs {
			b.Preferences = a.settings.preferencesBackup()
		}
		if !d.excludeLayout {
			b.Layout = &backupLayout{a.settings.Layout, a.settings.SidebarWidth, a.settings.RailWidth}
		}
		if !d.excludeSongs {
			b.Songs = a.songsBackup()
		}
	}
	if d.excludePrefs {
		b.Preferences = nil
	}
	if d.excludeLayout {
		b.Layout = nil
	}
	if d.excludeSongs {
		b.Songs = nil
	}
	return b
}

func (a *app) backupFile(exporting bool) {
	d := &a.backup
	if d.busy {
		return
	}
	d.busy = true
	bump(a.settingsRev)
	var out settingsBackup
	if exporting {
		out = a.selectedBackup()
	}
	go func() {
		var preview *settingsBackup
		path, err := chooseSettingsBackup(a, exporting)
		if err != nil {
			path = ""
		} else if path == "" {
			// 取消选择也要回主线程解除忙碌状态。
		} else if exporting {
			err = out.write(path)
		} else {
			preview, err = readSettingsBackup(path)
		}
		a.post(func() {
			d.busy = false
			defer bump(a.settingsRev)
			switch {
			case path == "" && err == nil:
				return
			case path == "":
				a.say(T("Could not open the file picker"))
			case errors.Is(err, errInvalidBackup):
				a.say(T("Invalid backup or file larger than 32 MB"))
			case err != nil:
				a.say(T("Check file permissions and try again"))
			case exporting:
				a.say(T("Backup saved"))
			default:
				*d = backupState{preview: preview, file: filepath.Base(path), excludePrefs: preview.Preferences == nil, excludeLayout: preview.Layout == nil, excludeSongs: preview.Songs == nil}
				if preview.Songs != nil {
					d.added, d.conflicts = preview.Songs.counts(a.songsBackup())
				}
				a.settingsQuery = ""
				a.open(route{page: pageSettings, id: "backup"})
				a.pageScroll.ScrollTo(0, 0)
			}
		})
	}()
}

func (a *app) confirmBackup() {
	d := &a.backup
	if d.preview == nil {
		return
	}
	b := a.selectedBackup()
	if b.Songs != nil {
		added, conflicts := b.Songs.counts(a.songsBackup())
		if added != d.added || conflicts != d.conflicts {
			d.added, d.conflicts, d.overwrite = added, conflicts, false
			bump(a.settingsRev)
			a.say(T("Song settings changed. Review the updated counts."))
			return
		}
	}
	if err := a.restoreBackup(b, d.overwrite); err != nil {
		a.say(T("Could not restore backup. Check disk access and shortcut conflicts."))
		return
	}
	*d = backupState{}
	a.say(T("Settings restored"))
}

func (a *app) backupSettings(row settingsRow, block settingsBlock) {
	d, p := &a.backup, a.pal
	preview := d.preview
	heading := T("Choose what to export")
	if preview != nil {
		heading = Tf("Restore from %s", d.file)
	}
	block(T("Backup and restore"), func() {
		ui.Text(heading).Style(s.FontWeight(600), s.FontSize(15), s.SingleLine(true), s.Margin(6, 0, 4, 0)).TooltipTruncated()
	})
	group := func(label, desc string, excluded *bool) {
		row(label, desc, func() {
			included := !*excluded
			switchSetting(&included, "", func() {
				*excluded = !included
				if excluded == &d.excludeSongs {
					d.overwrite = false
				}
				bump(a.settingsRev)
			}).Label(label).Key(label).Disabled(d.busy)
		})
	}
	if preview == nil || preview.Preferences != nil {
		group(T("App preferences"), T("Appearance, playback, lyrics, cards, downloads and shortcuts"), &d.excludePrefs)
	}
	if preview == nil || preview.Layout != nil {
		group(T("Window layout"), T("Startup page, sidebar, playback bar and panel widths"), &d.excludeLayout)
	}
	if preview == nil || preview.Songs != nil {
		desc := T("Online songs only. Includes styles, timing, chosen lyrics and instrumental marks.")
		if preview != nil {
			desc = Tf("%d new songs · %d with conflicts", d.added, d.conflicts)
		}
		group(T("Per-song lyrics"), desc, &d.excludeSongs)
		if preview != nil && !d.excludeSongs && d.conflicts > 0 {
			row(T("Replace conflicting values"), T("Off keeps your existing values and adds missing ones."), func() {
				switchSetting(&d.overwrite, "", nil).Label(T("Replace conflicting values")).Key("overwrite-songs")
			})
		}
	}
	block(T("Export backup")+" "+T("Open backup")+" "+T("Restore selected"), func() {
		hint := T("Accounts, keys, local paths and listening history stay on this device.")
		if preview != nil {
			hint = T("Selected preferences and layout replace their current values. Unselected groups stay unchanged.")
		}
		ui.Text(hint).Style(s.Margin(12, 0, 14, 0), s.FontSize(12), s.TextColor(p.muted))
		disabled := d.busy || d.excludePrefs && d.excludeLayout && d.excludeSongs
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			if preview == nil {
				actionButton(T("Open backup")).Disabled(d.busy).OnClick(func() { a.backupFile(false) })
				pillButton(nil, T("Export backup"), p.accent, p.onAccent).Disabled(disabled).OnClick(func() { a.backupFile(true) })
			} else {
				actionButton(T("Cancel")).OnClick(func() { *d = backupState{}; bump(a.settingsRev) })
				pillButton(nil, T("Restore selected"), p.accent, p.onAccent).Disabled(disabled).OnClick(a.confirmBackup)
			}
		})
	})
}

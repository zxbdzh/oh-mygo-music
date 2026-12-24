package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type shortcutEditor struct {
	recording shortcutAction
	candidate string
	held      ui.Key
	confirm   bool
	error     error
	errors    map[shortcutAction]error
}

func (a *app) startShortcutRecording(id shortcutAction) {
	a.endShortcutRecording()
	a.globalShortcuts.pause()
	a.shortcutEdit.recording = id
	a.shortcutEdit.error = nil
	delete(a.shortcutEdit.errors, id)
	bump(a.settingsRev)
}

func (a *app) endShortcutRecording() {
	if a.shortcutEdit.recording == "" {
		return
	}
	a.shortcutEdit.recording, a.shortcutEdit.candidate = "", ""
	a.shortcutEdit.held = ui.KeyUnknown
	if a.quitting {
		a.globalShortcuts.stop()
	} else {
		a.globalShortcuts.resume()
	}
	bump(a.settingsRev)
}

func (a *app) recordShortcut(ev ui.InputEvent) bool {
	editor := &a.shortcutEdit
	if editor.recording == "" {
		return false
	}
	switch ev.Kind {
	case ui.InputKeyDown:
		if ev.Key == ui.KeyEscape {
			a.endShortcutRecording()
			return true
		}
		if ev.Repeat {
			return true
		}
		key := shortcutInputKey(ev)
		if key == ui.KeyUnknown {
			return true // 单独按修饰键继续等待，不当成一次无效提交。
		}
		candidate, err := shortcutFromInput(key, ev.Mods)
		if editor.errors == nil {
			editor.errors = map[shortcutAction]error{}
		}
		editor.errors[editor.recording] = err
		editor.candidate, editor.held = candidate, key
		bump(a.settingsRev)
		return true
	case ui.InputKeyUp:
		key := shortcutInputKey(ev)
		if key != editor.held || editor.candidate == "" {
			return true
		}
		id, candidate := editor.recording, editor.candidate
		cfg := a.globalShortcuts.config.clone()
		binding := cfg.Bindings[id]
		binding.Key = candidate
		cfg.Bindings[id] = binding
		// 主键释放后才登记新键，避免录入动作同时触发音乐控制。
		a.applyShortcutConfig(cfg, false, id)
		a.endShortcutRecording()
		return true
	case ui.InputText, ui.InputCommand:
		return true
	}
	return false
}

func (a *app) shortcutSettings(p palette, row settingsRow, block settingsBlock) {
	manager := a.globalShortcuts
	row(T("Global Shortcuts"), T("Control music while another app is in front"), func() {
		on := ui.NewSignal(manager.config.Enabled)
		glassSwitch(on, "").Label(T("Global Shortcuts")).Key("shortcuts-enabled").Disabled(a.shortcutEdit.recording != "").OnChange(func() {
			cfg := manager.config.clone()
			cfg.Enabled = on.Peek()
			a.applyShortcutConfig(cfg, true, "")
		})
	})
	block(T("Shortcut Help"), func() {
		ui.Column().Style(s.Padding(6, 16), s.Gap(3)).Children(func() {
			ui.Text(shortcutHelpText()).Style(s.FontSize(12), s.TextColor(p.muted))
			ui.Text(T("While recording, all global shortcuts are paused. Hold a key to trigger only once.")).Style(s.FontSize(12), s.TextColor(p.muted))
			if a.shortcutEdit.error != nil {
				ui.Text(a.shortcutEdit.error.Error()).Style(s.FontSize(12), s.TextColor(p.accent))
			}
		})
	})
	for _, def := range shortcutDefaults {
		def := def
		block(T(def.label), func() {
			a.shortcutSettingsRow(p, def.id, T(def.label))
		})
	}
	block(T("Restore All Default Keys"), func() {
		ui.Column().Key("restore-all").Style(s.Padding(12, 16), s.Gap(8)).Children(func() {
			if !a.shortcutEdit.confirm {
				actionButton(T("Restore All Default Keys")).Disabled(a.shortcutEdit.recording != "").OnClick(func() {
					a.shortcutEdit.confirm = true
					bump(a.settingsRev)
				})
				return
			}
			ui.Text(T("Restore all keys? Your enabled choices will be kept.")).Style(s.FontSize(12), s.TextColor(p.muted))
			ui.Row().Style(s.Gap(8)).Children(func() {
				actionButton(T("Cancel")).OnClick(func() { a.shortcutEdit.confirm = false; bump(a.settingsRev) })
				actionButton(T("Restore All")).OnClick(func() {
					cfg := manager.config.clone()
					for _, def := range shortcutDefaults {
						binding := cfg.Bindings[def.id]
						binding.Key = def.key
						cfg.Bindings[def.id] = binding
					}
					a.applyShortcutConfig(cfg, false, "")
					a.shortcutEdit.confirm = false
					if a.shortcutEdit.error == nil {
						clear(a.shortcutEdit.errors)
					}
				})
			})
		})
	})
}

func (a *app) shortcutSettingsRow(p palette, id shortcutAction, label string) {
	manager, editor := a.globalShortcuts, &a.shortcutEdit
	binding := manager.config.Bindings[id]
	recording := editor.recording == id
	status := T("Disabled")
	switch {
	case recording:
		status = T("Recording — press a combination, or Esc to cancel")
	case manager.paused:
		status = T("Paused while recording")
	case !manager.config.Enabled:
		status = T("Global shortcuts are off")
	case !binding.Enabled:
	case manager.active[id] != nil:
		status = T("Active")
	default:
		status = T("Not active")
	}
	problem := editor.errors[id]
	if problem == nil {
		problem = manager.failures[id]
	}
	ui.Column().Style(s.Padding(6, 16), s.Gap(3)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.Grow(1), s.Shrink(1), s.MinWidth(0))
			if recording {
				text := T("Press keys…")
				if editor.candidate != "" {
					text = shortcutDisplay(editor.candidate)
				}
				recorder := pressGlass(ui.ButtonBase(), 6).Key("recorder").Label(Tf("Record %s", label)).
					Style(s.MinWidth(136), s.Padding(6, 9), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.accent), s.Background(p.hover))
				recorder.Children(func() {
					ui.Text(text).Style(s.FontSize(12), s.TextColor(p.accent))
				})
				record := func(kind ui.InputKind, ev ui.KeyEvent) bool {
					return a.recordShortcut(ui.InputEvent{Kind: kind, Key: ev.Key, Physical: ev.Physical, Code: ev.Code, Mods: ev.Mods, Repeat: ev.Repeat})
				}
				recorder.OnKey(func(ev ui.KeyEvent) bool { return record(ui.InputKeyDown, ev) }).OnKeyUp(func(ev ui.KeyEvent) bool { return record(ui.InputKeyUp, ev) })
				recorder.Focus()
				actionButton(T("Cancel")).OnClick(a.endShortcutRecording)
			} else {
				actionButton(shortcutDisplay(binding.Key)).Key("key").Label(Tf("Change %s shortcut", label)).Style(s.MinWidth(136)).
					Disabled(editor.recording != "").OnClick(func() { a.startShortcutRecording(id) })
				on := ui.NewSignal(binding.Enabled)
				glassSwitch(on, "").Label(Tf("Enable %s shortcut", label)).Key("enabled").Disabled(editor.recording != "").OnChange(func() {
					cfg := manager.config.clone()
					next := cfg.Bindings[id]
					next.Enabled = on.Peek()
					cfg.Bindings[id] = next
					a.applyShortcutConfig(cfg, true, id)
				})
				iconButton(iconRefresh, 14, p.muted, Tf("Restore %s shortcut", label)).Key("restore").
					Disabled(editor.recording != "").OnClick(func() {
					cfg := manager.config.clone()
					next := cfg.Bindings[id]
					for _, def := range shortcutDefaults {
						if def.id == id {
							next.Key = def.key
						}
					}
					cfg.Bindings[id] = next
					a.applyShortcutConfig(cfg, false, id)
				})
			}
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(status).Style(s.FontSize(11.5), s.TextColor(p.muted))
			if manager.failures[id] != nil && manager.config.Enabled && binding.Enabled && editor.recording == "" {
				actionButton(T("Retry")).Key("retry").Label(Tf("Retry %s shortcut", label)).OnClick(func() {
					delete(editor.errors, id)
					manager.retry()
					bump(a.settingsRev)
				})
			}
		})
		if problem != nil {
			ui.Text(problem.Error()).Style(s.FontSize(12), s.TextColor(p.accent))
		}
	})
}

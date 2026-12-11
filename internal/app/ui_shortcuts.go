package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type shortcutEditor struct {
	recording shortcutAction
	candidate string
	held      ui.Key
	handle    ui.Handle
	hadFocus  bool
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
	a.shortcutEdit.handle.Focus()
}

func (a *app) endShortcutRecording() {
	if a.shortcutEdit.recording == "" {
		return
	}
	a.shortcutEdit.recording, a.shortcutEdit.candidate = "", ""
	a.shortcutEdit.held, a.shortcutEdit.hadFocus = ui.KeyUnknown, false
	if a.quitting {
		a.globalShortcuts.stop()
	} else {
		a.globalShortcuts.resume()
	}
	a.redraw()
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
		on := manager.config.Enabled
		// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
		// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if ui.Switch(&on).Key("shortcuts-enabled").Label(T("Global Shortcuts")).Disabled(a.shortcutEdit.recording != "").Changed() {
			cfg := manager.config.clone()
			cfg.Enabled = on
			a.applyShortcutConfig(cfg, true, "")
		}
	})
	block(T("Shortcut Help"), func() {
		ui.Column().Style(s.Padding(10, 16), s.Gap(5)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(shortcutHelpText()).Style(s.FontSize(12), s.TextColor(p.muted))
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("While recording, all global shortcuts are paused. Hold a key to trigger only once.")).Style(s.FontSize(12), s.TextColor(p.muted))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.shortcutEdit.error != nil {
				// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(a.shortcutEdit.error.Error()).Style(s.FontSize(12), s.TextColor(p.accent))
			}
		})
	})
	for _, def := range shortcutDefaults {
		def := def
		block(T(def.label), func() {
			// TODO(mygo 1.0): shortcutSettingsRow no longer takes a context: give the key to the element it makes with .Key
			a.shortcutSettingsRow(p, def.id, T(def.label))
		})
	}
	block(T("Restore All Default Keys"), func() {
		ui.Column().Key("restore-all").Style(s.Padding(12, 16), s.Gap(8)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if !a.shortcutEdit.confirm {
				ui.Button(T("Restore All Default Keys")).Disabled(a.shortcutEdit.recording != "").OnClick(func() {
					a.shortcutEdit.confirm = true
				})
				return
			}
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Restore all keys? Your enabled choices will be kept.")).Style(s.FontSize(12), s.TextColor(p.muted))
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button(T("Cancel")).OnClick(func() { a.shortcutEdit.confirm = false })
				ui.Button(T("Restore All")).OnClick(func() {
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
	c := ui.Current()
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
	ui.Column().Style(s.Padding(10, 16), s.Gap(5)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.Grow(1), s.Shrink(1), s.MinWidth(0))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if recording {
				text := T("Press keys…")
				if editor.candidate != "" {
					text = shortcutDisplay(editor.candidate)
				}
				// TODO(mygo 1.0): .Border(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(p.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
				recorder := ui.ButtonBase().Key("recorder").Bind(&editor.handle).Label(Tf("Record %s", label)).
					Style(s.MinWidth(136), s.Padding(6, 9), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.accent), s.Background(p.hover))
				recorder.Children(func() {
					// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(text).Style(s.FontSize(12), s.TextColor(p.accent))
				})
				// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
				recorder.HandleInput(a.recordShortcut)
				if editor.handle.Focused() {
					editor.hadFocus = true
				}
				ui.Button(T("Cancel")).OnClick(a.endShortcutRecording)
			} else {
				ui.Button(shortcutDisplay(binding.Key)).Key("key").Label(Tf("Change %s shortcut", label)).Style(s.MinWidth(136)).
					Disabled(editor.recording != "").OnClick(func() { a.startShortcutRecording(id) })
				on := binding.Enabled
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				if ui.Switch(&on).Key("enabled").Label(Tf("Enable %s shortcut", label)).Disabled(editor.recording != "").Changed() {
					cfg := manager.config.clone()
					next := cfg.Bindings[id]
					next.Enabled = on
					cfg.Bindings[id] = next
					a.applyShortcutConfig(cfg, true, id)
				}
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				iconButton(c.Key("restore"), iconRefresh, 14, p.muted, Tf("Restore %s shortcut", label)).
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
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(status).Style(s.FontSize(11.5), s.TextColor(p.muted))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if manager.failures[id] != nil && manager.config.Enabled && binding.Enabled && editor.recording == "" {
				ui.Button(T("Retry")).Key("retry").Label(Tf("Retry %s shortcut", label)).OnClick(func() {
					delete(editor.errors, id)
					manager.retry()
					a.redraw()
				})
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if problem != nil {
			// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(problem.Error()).Style(s.FontSize(12), s.TextColor(p.accent))
		}
	})
}

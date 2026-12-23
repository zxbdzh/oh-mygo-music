package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// ? 打开快捷键说明，再按 ?、Esc 或点关闭都能收起。
func TestShortcutHelpOpensAndCloses(t *testing.T) {
	a := newTestApp()
	a.globalShortcuts, _ = testShortcutManager()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	open := ensureSignal(&a.shortcutsHelp.open)
	openHelp := func() {
		tt.Key(ui.Shift, ui.KeySlash)
		settled(tt)
		if !open.Peek() {
			t.Fatal("Shift+/ did not open the shortcut help")
		}
	}
	openHelp()
	tt.Key(ui.Shift, ui.KeySlash)
	settled(tt)
	if open.Peek() {
		t.Fatal("? left the shortcut help open")
	}
	openHelp()
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if open.Peek() {
		t.Fatal("Escape left the shortcut help open")
	}
	openHelp()
	if err := tt.Click(T("Close Shortcut Help")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if open.Peek() {
		t.Fatal("the close button left the shortcut help open")
	}
}

// 输入框里按 ? 只是文字，不打开快捷键说明。
func TestShortcutHelpLeavesTextFields(t *testing.T) {
	a := newTestApp()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	a.searchBox.Focus()
	settled(tt)
	if !a.searchBox.Focused() {
		t.Fatal("the search field did not take the focus")
	}
	tt.Key(ui.Shift, ui.KeySlash)
	settled(tt)
	if ensureSignal(&a.shortcutsHelp.open).Peek() {
		t.Fatal("? opened the shortcut help while a field had the focus")
	}
	tt.Type("?")
	if a.query != "?" {
		t.Fatalf("the field typed %q, want %q", a.query, "?")
	}
}

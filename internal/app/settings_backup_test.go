package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/betterlyrics"
	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 备份迁移手选歌词、纯音乐、版本校准和显式关闭的偏好，不携带账号及本机路径。
func TestSettingsBackupRoundTrip(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	store, err := betterlyrics.NewOverrideStore(filepath.Join(dir, "from.json"))
	if err != nil {
		t.Fatal(err)
	}
	a.betterLyricsOverrides = store
	k := betterlyrics.SongKey{Source: "fake", StableID: "track"}
	quiet := betterlyrics.SongKey{Source: "fake", StableID: "quiet"}
	if err := store.Put(k, music.Lyrics{LRC: "[00:01]chosen"}); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkInstrumental(quiet); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkInstrumental(betterlyrics.LocalSongKey(filepath.Join(dir, "private.mp3"))); err != nil {
		t.Fatal(err)
	}
	a.settings.AIBaseURL = "private-url"
	a.settings.ShareServerURL = "private-server"
	a.settings.SearchHistory = []string{"private-query"}
	a.settings.DownloadDirectory = "private-folder"
	a.settings.LyricBindings = map[string]string{"private-account": "1"}
	a.settings.AutoMatchLyrics = false
	a.settings.Shortcuts = &shortcutConfig{Enabled: true}
	a.settings.SongLyricLayers = map[string]lyricLayers{"fake\x00track": {Order: [3]int{1, 0, 2}}, "local\x00private-id": {}}
	const version = `["fake","track","live"]`
	a.settings.SongLyricsOffsets = map[string]int{version: 0, `["local","private.mp3"]`: 34}
	a.settings.Layout = desktopLayout{Start: "wall", Hidden: map[string]bool{"shows": true}}
	file := filepath.Join(dir, "backup.json")
	if err := a.selectedBackup().write(file); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(data), "private") {
		t.Fatalf("sensitive fields exported or unreadable file: %v", err)
	}
	b, err := readSettingsBackup(file)
	if err != nil {
		t.Fatal(err)
	}
	target := newTestApp()
	target.settings.path = filepath.Join(dir, "settings.json")
	target.settings.AIBaseURL = "existing"
	target.settings.SongLyricsOffsets = map[string]int{version: 90}
	dest := filepath.Join(dir, "to.json")
	target.betterLyricsOverrides, err = betterlyrics.NewOverrideStore(dest)
	if err != nil {
		t.Fatal(err)
	}
	if err = target.betterLyricsOverrides.MarkInstrumental(k); err != nil {
		t.Fatal(err)
	}
	if added, conflicts := b.Songs.counts(target.songsBackup()); added != 1 || conflicts != 1 {
		t.Fatalf("counts = %d/%d", added, conflicts)
	}
	if err = target.restoreBackup(*b, false); err != nil {
		t.Fatal(err)
	}
	if target.settings.SongLyricsOffsets[version] != 90 || !target.betterLyricsOverrides.Instrumental(k) || !target.betterLyricsOverrides.Instrumental(quiet) {
		t.Fatal("restore lost local values or skipped a new song")
	}
	if err = target.restoreBackup(*b, true); err != nil {
		t.Fatal(err)
	}
	saved := defaultSettings()
	data, err = os.ReadFile(target.settings.path)
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.AutoMatchLyrics || saved.AIBaseURL != "existing" || saved.Shortcuts == nil || !saved.Shortcuts.Enabled || !saved.Layout.Hidden["shows"] || saved.SongLyricLayers["fake\x00track"].Order[0] != 1 {
		t.Fatal("settings didn't survive restart")
	}
	if v, ok := saved.SongLyricsOffsets[version]; !ok || v != 0 {
		t.Fatal("explicit zero timing was lost")
	}
	reopened, err := betterlyrics.NewOverrideStore(dest)
	if err != nil || reopened.Get(k) == nil || reopened.Get(k).LRC != "[00:01]chosen" {
		t.Fatal("override was not replaced")
	}
}

// 恢复第二个文件失败时，磁盘和内存里的歌词选择都要回到导入前。
func TestSettingsBackupRollback(t *testing.T) {
	a := newTestApp()
	path := filepath.Join(t.TempDir(), "overrides.json")
	store, err := betterlyrics.NewOverrideStore(path)
	if err != nil {
		t.Fatal(err)
	}
	a.betterLyricsOverrides = store
	k := betterlyrics.SongKey{Source: "fake", StableID: "keep"}
	if err := store.MarkInstrumental(k); err != nil {
		t.Fatal(err)
	}
	b := a.selectedBackup()
	b.Layout.Layout.Start = "playing"
	if err := store.Put(k, music.Lyrics{LRC: "[00:01]keep"}); err != nil {
		t.Fatal(err)
	}
	a.settings.path = t.TempDir()
	if a.restoreBackup(b, true) == nil || a.settings.Layout.Start != "" || store.Instrumental(k) {
		t.Fatal("partial restore after failed settings write")
	}
	after, err := betterlyrics.NewOverrideStore(path)
	if err != nil || after.Get(k) == nil || after.Get(k).LRC != "[00:01]keep" {
		t.Fatal("rollback not persisted")
	}
}

// 拒绝含私有字段、非法歌曲标识、未知版本或追加内容的文件。
func TestSettingsBackupRejectInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	for _, body := range []string{`"layout":{},"token":"secret"}`, `"songs":{"layers":{"local\u0000path":{}}}}`, `"layout":{"layout":{"order":{"bar":["volume","volume"]}}}}`, `"songs":{}}{}`, `"preferences":{}}`, `"format":"v99","layout":{}}`} {
		if err := os.WriteFile(path, []byte(`{"format":"`+backupFormat+`",`+body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readSettingsBackup(path); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}

// 打开文件先预览，取消不写入；仅恢复所选分组时要保留本机偏好。
func TestSettingsBackupControls(t *testing.T) {
	a := newTestApp()
	path := filepath.Join(t.TempDir(), "backup.json")
	real := chooseSettingsBackup
	chooseSettingsBackup = func(*app, bool) (string, error) { return path, nil }
	defer func() { chooseSettingsBackup = real }()
	a.settings.Layout.Start = "wall"
	a.settings.Appearance = "light"
	a.settings.SongLyricsOffsets = map[string]int{`["fake","live"]`: 77}
	a.settingsPage = "backup"
	a.openSettings()
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	ch := posts(a)
	click := func(label string) { clickShortcut(t, tt, T(label)); settled(tt) }
	file := func(label string) { click(label); until(t, ch, func() bool { return !a.backup.busy }); settled(tt) }
	file("Export backup")
	a.settings.Layout.Start = "recent"
	a.settings.Appearance = "dark"
	a.settings.SongLyricsOffsets[`["fake","live"]`] = 99
	file("Open backup")
	if a.backup.preview == nil || a.backup.conflicts != 1 || a.settings.Layout.Start != "recent" {
		t.Fatal("missing preview or premature restore")
	}
	click("Cancel")
	if a.settings.Layout.Start != "recent" || a.backup.preview != nil {
		t.Fatal("cancel changed layout")
	}
	file("Open backup")
	click("App preferences")
	click("Replace conflicting values")
	click("Restore selected")
	if a.settings.Layout.Start != "wall" || a.settings.Appearance != "dark" || a.settings.SongLyricsOffsets[`["fake","live"]`] != 77 {
		t.Fatal("wrong groups restored")
	}
}

// 检查小窗口导出和有冲突的导入预览。
func TestSettingsBackupFrames(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.Language())
	i18n.SetLanguage(i18n.Chinese)
	a := newTestApp()
	a.settingsPage = "backup"
	a.openSettings()
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "backup.png", tt.Image())
	b := a.selectedBackup()
	a.backup = backupState{file: "oh-mygo-music-20261228.json", preview: &b, added: 32, conflicts: 6}
	bump(a.settingsRev)
	settled(tt)
	saveFrame(t, dir, "restore.png", tt.Image())
}

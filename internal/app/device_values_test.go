package app

import (
	"mygo-music/internal/betterlyrics"
	"path/filepath"
	"strings"
	"testing"
)

// 两个配置目录只交换允许迁移的字段，删除在线覆盖时保留本地文件的选择。
func TestDeviceValuesRoundTrip(t *testing.T) {
	a, b := newTestApp(), newTestApp()
	for _, x := range []*app{a, b} {
		dir := t.TempDir()
		x.settings.path = filepath.Join(dir, "settings.json")
		var err error
		x.betterLyricsOverrides, err = betterlyrics.NewOverrideStore(filepath.Join(dir, "lyrics.json"))
		if err != nil {
			t.Fatal(err)
		}
	}
	k := betterlyrics.SongKey{Source: "fake", StableID: "42"}
	local := betterlyrics.LocalSongKey(filepath.Join(t.TempDir(), "song.mp3"))
	if err := b.betterLyricsOverrides.MarkInstrumental(local); err != nil {
		t.Fatal(err)
	}
	if err := a.betterLyricsOverrides.MarkInstrumental(k); err != nil {
		t.Fatal(err)
	}
	a.settings.Appearance = "light"
	a.settings.Layout = desktopLayout{Start: "wall", Hidden: map[string]bool{"shows": true}}
	a.settings.AIBaseURL = "private-data"
	a.settings.DownloadDirectory = "private-folder"
	a.mvCredential = "private-auth"
	a.settings.SongLyricsOffsets = map[string]int{"[\"fake\",\"42\"]": 45}
	g := syncGroups{}
	v := a.deviceValues(g)
	if strings.Contains(syncJSON(v), "private-") {
		t.Fatal("private field exported")
	}
	if err := b.applyDeviceValues(v, g); err != nil {
		t.Fatal(err)
	}
	if b.settings.Appearance != "light" || b.settings.Layout.Start != "wall" || !b.betterLyricsOverrides.Instrumental(k) {
		t.Fatal("incomplete restore")
	}
	if err := a.betterLyricsOverrides.Delete(k); err != nil {
		t.Fatal(err)
	}
	a.settings.SongLyricsOffsets = nil
	if err := b.applyDeviceValues(a.deviceValues(g), g); err != nil {
		t.Fatal(err)
	}
	if len(b.settings.SongLyricsOffsets) != 0 || b.betterLyricsOverrides.Has(k) || !b.betterLyricsOverrides.Has(local) {
		t.Fatal("incorrect removal")
	}
	v["pref/downloadDirectory"] = "\"private\""
	if b.applyDeviceValues(v, g) == nil {
		t.Fatal("unlisted field accepted")
	}
}

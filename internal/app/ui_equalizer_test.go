package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// 从播放设置选预设、拖动、保存、重置与恢复后，旁路应保留自定义曲线及响度偏好。
func TestEqualizerControls(t *testing.T) {
	a := newTestApp()
	a.settingsPage = "playback"
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settings.Normalize = false
	tt := ui.NewTester(a.settingsView, 940, 800)
	settled(tt)
	click := func(label string) {
		t.Helper()
		clickShortcut(t, tt, label)
		settled(tt)
	}
	read := func() settings {
		t.Helper()
		data, err := os.ReadFile(a.settings.path)
		if err != nil {
			t.Fatal(err)
		}
		saved := defaultSettings()
		if err := json.Unmarshal(data, &saved); err != nil {
			t.Fatal(err)
		}
		return saved
	}
	click("Enable equalizer")
	click("Rock")
	eq := &a.settings.Equalizer
	if !eq.Enabled || eq.Bands != (player.EqualizerBands{5, 2, -1, 3, 4}) {
		t.Fatalf("preset: %+v", eq)
	}
	bar, ok := tt.Find("Gain at 60 Hz")
	if !ok {
		t.Fatal("missing bass control")
	}
	start := bar.Center()
	start.X += (bar.W - 20) / 4
	end := bar.Center()
	end.X -= (bar.W - 20) / 4
	tt.PressButton(start, 0, 1)
	tt.MoveTo(end)
	if eq.Bands[0] != -5 || read().Equalizer.Bands[0] != 5 {
		t.Fatalf("drag preview: %+v", eq)
	}
	tt.ReleaseButton(end, 0)
	settled(tt)
	if read().Equalizer.Bands != eq.Bands {
		t.Fatal("release lost adjustment")
	}
	tt.Key(0, ui.KeyRight)
	adjusted := eq.Bands
	if adjusted[0] != -4.5 || read().Equalizer.Bands != adjusted {
		t.Fatal("keyboard adjustment was not saved in half dB steps")
	}
	click("Save as Custom")
	click("Vocal")
	click("Flat")
	if eq.Bands != (player.EqualizerBands{}) || eq.Custom != adjusted {
		t.Fatalf("flat: %+v", eq)
	}
	click("Custom")
	click("Enable equalizer")
	saved := read()
	if saved.Equalizer.Enabled || !saved.Equalizer.HasCustom || saved.Equalizer.Bands != adjusted || saved.Equalizer.Custom != adjusted || saved.Normalize {
		t.Fatalf("saved EQ: %+v normalize=%t", saved.Equalizer, saved.Normalize)
	}
}

// 设置搜索结果里也能直接开启均衡器并切换高低音曲线。
func TestEqualizerSearch(t *testing.T) {
	a := newTestApp()
	a.settingsQuery = "EQ"
	tt := ui.NewTester(a.settingsView, 880, 580)
	settled(tt)
	clickShortcut(t, tt, "Enable equalizer")
	settled(tt)
	clickShortcut(t, tt, "Vocal")
	if !a.settings.Equalizer.Enabled || a.settings.Equalizer.Bands != (player.EqualizerBands{-2, -1, 3, 2, 0}) {
		t.Fatal("search change not applied")
	}
}

// 保存失败要保留上一次的自定义曲线，允许再次尝试。
func TestEqualizerSaveFailure(t *testing.T) {
	a := newTestApp()
	a.settingsPage = "playback"
	a.settings.path = t.TempDir()
	previous := player.EqualizerBands{2, 1, 0, -1, -2}
	a.settings.Equalizer = equalizerSettings{Enabled: true, HasCustom: true, Custom: previous}
	tt := ui.NewTester(a.settingsView, 940, 800)
	settled(tt)
	clickShortcut(t, tt, "Save as Custom")
	if a.toast == "" || a.settings.Equalizer.Custom != previous {
		t.Fatal("failed save replaced custom EQ or was not reported")
	}
}

// 保存真实设置页与窄窗远程代播提示，检查两种主题下的按钮和滑杆。
func TestEqualizerFrames(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.Language())
	i18n.SetLanguage(i18n.Chinese)
	for _, compact := range []bool{false, true} {
		a := newTestApp()
		a.settingsPage = "playback"
		a.settings.Equalizer = equalizerSettings{Enabled: true, Bands: player.EqualizerBands{5, 2, -1, 3, 4}}
		name, w, h := "equalizer.png", float32(1100), float32(800)
		if compact {
			name, w, h = "equalizer-compact.png", 880, 580
			a.settingsQuery = T("Equalizer")
			fake(a).info.Playback = music.PlaybackRemote
			a.pl.Cue([]music.Track{{Source: "fake", ID: "r", Name: "Remote"}})
		}
		a.openSettings()
		tt := ui.NewTester(a.view, w, h)
		tt.SetDark(!compact)
		settled(tt)
		saveFrame(t, dir, name, tt.Image())
	}
}

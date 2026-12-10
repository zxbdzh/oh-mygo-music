package app

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// 关掉“在本机记录听歌”后，播放结算不再写统计文件。
func TestPlayStatsSwitchOff(t *testing.T) {
	a := newTestApp()
	withPlayStatsFile(t)
	a.setupPlayStats()
	a.settingsPage = "playstats"
	tt := ui.NewTester(a.settingsView, 780, 700)
	settled(tt)

	clickSettingRole(t, tt, ui.RoleSwitch, T("Record Listening on This Device"))
	settled(tt)
	if !a.settings.PlayStatsOff {
		t.Fatal("recording stayed on")
	}

	a.pl.Listened(player.PlayEnd{Track: music.Track{ID: "1", Name: "A"}, Heard: time.Minute})
	if _, err := os.Stat(playStatsFile()); !os.IsNotExist(err) {
		t.Errorf("a play was recorded with recording off: %v", err)
	}

	clickSettingRole(t, tt, ui.RoleSwitch, T("Record Listening on This Device"))
	settled(tt)
	a.pl.Listened(player.PlayEnd{Track: music.Track{ID: "1", Name: "A"}, Heard: time.Minute})
	events, err := readPlayStats()
	if err != nil || len(events) != 1 || events[0].Title != "A" {
		t.Fatalf("events %+v err %v", events, err)
	}
}

// With MM_FRAMES set, saves the listening stats settings.
func TestPlayStatsSettingsFrame(t *testing.T) {
	dir := os.Getenv("MM_FRAMES")
	if dir == "" {
		t.Skip("set MM_FRAMES for visual acceptance")
	}
	a := newTestApp()
	a.settingsPage = "playstats"
	tt := ui.NewTester(a.settingsView, 780, 700)
	settled(tt)
	saveFrame(t, dir, "listening-stats.png", tt.Image())
}

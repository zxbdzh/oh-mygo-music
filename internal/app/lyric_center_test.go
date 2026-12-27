package app

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 管理中心按当前音源和账号归集，重复 ID 只计一次，同名不同录音仍各自可选。
func TestLyricCenterCollection(t *testing.T) {
	a := newTestApp()
	if !instrumentalVersion("Rain（伴奏版）") || instrumentalVersion("Rain（钢琴版）") {
		t.Fatal("incorrect instrumental classification")
	}
	a.account = &music.Account{ID: "this"}
	one := song("one", "Cloud", "Dawn")
	one.Source = a.id
	two := one
	two.ID = "two"
	a.recentTracks = []music.Track{one, {Source: local.ID, ID: "local"}}
	a.likedList = []music.Track{one, {ID: "x", Source: "other"}}
	a.playlists["pl"] = &music.Playlist{Tracks: []music.Track{two, {ID: "show", ShowID: "show"}, {ID: "gone", Unavailable: true}}}
	a.book.items = []*savedLyric{{Listener: "another", Track: music.Track{Source: a.id, ID: "private"}}}
	if rows := a.centerTracks(); len(rows) != 2 || rows[0].ID != "one" || rows[1].ID != "two" {
		t.Fatalf("mixed sources or recordings: %v", rows)
	}
}

// 批量补全只记在线编号，跳过手选与纯音乐；取消关联不影响当前播放。
func TestLyricCenterBatch(t *testing.T) {
	prev := http.DefaultTransport
	http.DefaultTransport = lyricTransport{}
	defer func() { http.DefaultTransport = prev }()
	a, ch := lyricMatchApp(t)
	a.nowPlaying.Set(false)
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	tr := song("other", "长街的雨", "小满")
	tr.Source = a.id
	manual, quiet := tr, tr
	manual.ID = "manual"
	quiet.ID = "quiet"
	if err := a.betterLyricsOverrides.Put(a.betterLyricsSongKey(manual), music.Lyrics{LRC: "[00:01]mine"}); err != nil {
		t.Fatal(err)
	}
	if err := a.betterLyricsOverrides.MarkInstrumental(a.betterLyricsSongKey(quiet)); err != nil {
		t.Fatal(err)
	}
	a.likedList = []music.Track{tr, manual, quiet}
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	clickShare(t, tt, T("Lyrics manager"))
	settled(tt)
	clickShare(t, tt, Tf("Link this page (%d)", 1))
	until(t, ch, func() bool { return a.lyricBatch.cancel == nil })
	settled(tt)
	data, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	var saved settings
	if json.Unmarshal(data, &saved) != nil || len(saved.LyricBindings) != 1 || saved.LyricBindings[a.library.bindingKey(tr.ID)] != "7" || strings.Contains(string(data), "长街的雨") || a.betterLyricsOverrides.Has(a.betterLyricsSongKey(tr)) {
		t.Fatalf("unexpected binding: %v", saved.LyricBindings)
	}
	clickShare(t, tt, Tf("Unlink: %s", tr.Name))
	settled(tt)
	if len(a.settings.LyricBindings) != 0 || a.pl.Current().ID != "playing" {
		t.Fatal("link retained or playback changed")
	}
	clickShare(t, tt, Tf("Change lyrics: %s", tr.Name))
	settled(tt)
	clickShare(t, tt, T("Mark as instrumental"))
	until(t, ch, func() bool { return !a.lyricMatchOpen.Peek() })
	settled(tt)
	if !a.betterLyricsOverrides.Instrumental(a.betterLyricsSongKey(tr)) || a.pl.Current().ID != "playing" || a.betterLyricsOverrides.Has(a.betterLyricsSongKey(*a.pl.Current())) {
		t.Fatal("edited the playing song instead of the selected song")
	}
}

// 让网络回调迟到，停止、切账号或手选均不能被已发出的自动结果覆盖。
func TestLyricCenterLateResults(t *testing.T) {
	prev := http.DefaultTransport
	http.DefaultTransport = lyricTransport{}
	defer func() { http.DefaultTransport = prev }()
	for _, reason := range []string{"stop", "account", "override"} {
		a, ch := lyricMatchApp(t)
		tr := song("other", "长街的雨", "小满")
		tr.Source = a.id
		a.startLyricBatch([]music.Track{tr})
		if a.lyricBatch.cancel == nil {
			t.Fatal("not started")
		}
		switch reason {
		case "stop":
			a.lyricBatch.stop()
		case "account":
			a.account = &music.Account{ID: "different"}
		case "override":
			if err := a.betterLyricsOverrides.MarkInstrumental(a.betterLyricsSongKey(tr)); err != nil {
				t.Fatal(err)
			}
		}
		runPost(t, ch)
		if a.lyricBatch.cancel != nil || len(a.settings.LyricBindings) > 0 {
			t.Fatalf("accepted stale result after %s", reason)
		}
	}
}

// 已关联的曲目直接按编号取词，即使歌名变化也不重复检索；另一账号不复用此记录。
func TestLyricCenterPlayback(t *testing.T) {
	prev := http.DefaultTransport
	http.DefaultTransport = lyricTransport{}
	defer func() { http.DefaultTransport = prev }()
	a, ch := lyricMatchApp(t)
	tr := song("other", "Renamed", "Artist")
	tr.Source = a.id
	a.settings.LyricBindings = map[string]string{a.bindingKey(tr.ID): "7"}
	var provider string
	cancel := a.autoMatchLyrics(tr, nil, func(raw *music.Lyrics, _ []lyrics.Line) { provider = raw.Provider })
	if cancel == nil {
		t.Fatal("missing lookup")
	}
	defer cancel()
	until(t, ch, func() bool { return provider != "" })
	if provider != "AMLL" {
		t.Fatal(provider)
	}
	a.account = &music.Account{ID: "new"}
	if _, pending := a.lyricStatus(tr); !pending {
		t.Fatal("another listener inherited the online binding")
	}
}

// 验收小窗歌词管理、状态和歌手分组，不发起在线查询。
func TestLyricCenterFrame(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.Language())
	i18n.SetLanguage(i18n.Chinese)
	a, _ := lyricMatchApp(t)
	a.nowPlaying.Set(false)
	a.route = route{page: pageLyricCenter, src: a.id}
	a.likedList = []music.Track{song("one", "长街的雨", "小满"), song("two", "沿着海岸线", "南城来信"), song("three", "风穿过车站", "小满"), song("four", "二月的潮汐", "南城来信"), song("five", "月色", "极光小组")}
	a.settings.LyricBindings = map[string]string{a.library.bindingKey("one"): "7"}
	a.lyricBatch.results = map[string]string{"three": "Check manually"}
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	saveFrame(t, dir, "center.png", tt.Image())
	clickShare(t, tt, T("Group by"))
	if err := chooseMenuItem(tt, T("Artist")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	tt.SetDark(true)
	tt.Resize(1152, 768)
	settled(tt)
	if a.lyricBatch.group.Peek() != 1 {
		t.Fatal("lost artist grouping after resize")
	}
	saveFrame(t, dir, "groups.png", tt.Image())
}

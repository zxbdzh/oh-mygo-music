package app

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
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
	clickShare(t, tt, T("More pages"))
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
	if !a.lyricBatch.features[tr.ID].words {
		t.Fatal("lost confirmed word timing")
	}
	clickShare(t, tt, Tf("More: %s", tr.Name))
	if err := chooseMenuItem(tt, T("Unlink")); err != nil {
		t.Fatal(err)
	}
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
	if a.lyricStatus(tr).category != centerPending {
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
	for i := range a.likedList {
		tr := &a.likedList[i]
		tr.Album.Name = []string{"夏日来信", "海岸", "夏日来信", "浅蓝", "远方"}[i]
		tr.Album.ImageURL = "cover:" + tr.ID
		giveCover(a, tr.Album.ImageURL, coverImage([]s.Color{s.Hex("#2f4958"), s.Hex("#58819a"), s.Hex("#5a4037"), s.Hex("#2a4967"), s.Hex("#494057")}[i], s.Hex("#efcca2")))
	}
	a.lyricBatch.rememberFeatures("one", inspectLyricFeatures(duetFixture()))
	manual := a.likedList[1]
	manual.Source = a.id
	if err := a.betterLyricsOverrides.Put(a.betterLyricsSongKey(manual), music.Lyrics{Provider: "AMLL", LRC: "[00:01]海面上亮起了灯\n[00:05]沿着海岸线\n[00:10]望向远处的山", Translation: "[00:01]Lights across the water"}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	saveFrame(t, dir, "center.png", tt.Image())
	clickShare(t, tt, T("Select"))
	settled(tt)
	clickShare(t, tt, Tf("Select song: %s", a.likedList[3].Name))
	settled(tt)
	saveFrame(t, dir, "center-selection.png", tt.Image())
	clickShare(t, tt, T("Done"))
	settled(tt)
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
	clickShare(t, tt, Tf("Change lyrics: %s", manual.Name))
	settled(tt)
	saveFrame(t, dir, "center-preview.png", tt.Image())
	d := a.lyricMatch
	d.tracks = []music.Track{manual, song("stage", "沿着海岸线 (Live)", "南城来信")}
	d.selected = 0
	d.preview = a.betterLyricsOverrides.Get(d.key)
	bump(d.rev)
	tt.Resize(880, 580)
	settled(tt)
	saveFrame(t, dir, "center-options.png", tt.Image())
}

// 勾选只补全选中录音，打开另一首的预览与候选不会切换播放和队列。
func TestLyricCenterSelectionAndPreview(t *testing.T) {
	prev := http.DefaultTransport
	http.DefaultTransport = lyricTransport{}
	defer func() { http.DefaultTransport = prev }()
	a, ch := lyricMatchApp(t)
	a.nowPlaying.Set(false)
	a.route = route{page: pageLyricCenter, src: a.id}
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.likedList = []music.Track{song("one", "长街的雨", "小满"), song("other", "另一首", "小满")}
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	click := func(label string) { t.Helper(); clickShare(t, tt, label); settled(tt) }
	click(T("Select"))
	click(Tf("Select song: %s", "长街的雨"))
	click(Tf("Link selected (%d)", 1))
	until(t, ch, func() bool { return a.lyricBatch.cancel == nil })
	settled(tt)
	if a.lyricBatch.total != 1 || a.lyricBatch.matched != 1 || a.settings.LyricBindings[a.library.bindingKey("one")] != "7" {
		t.Fatal("wrong selection")
	}
	click(T("Done"))
	pos := a.pl.Position()
	click(Tf("Change lyrics: %s", "长街的雨"))
	d := a.lyricMatch
	until(t, ch, func() bool { return len(d.lines) > 0 || d.status != T("Loading…") })
	settled(tt)
	if len(d.lines) != 1 || !d.lines[0].WordsSource || d.preview != nil {
		t.Fatalf("expected read-only version, got %v %q", d.lines, d.status)
	}
	click(Tf("Source: %s", "AMLL"))
	if err := chooseMenuItem(tt, a.library.name()); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	click(T("Search"))
	until(t, ch, func() bool { return d.preview != nil })
	settled(tt)
	click("长街的雨 (Live)")
	until(t, ch, func() bool { return d.preview != nil })
	settled(tt)
	if d.lines[0].Text != "live" || a.pl.Current().ID != "playing" || a.pl.Position() != pos || len(a.pl.Queue()) != 2 || a.betterLyricsOverrides.Has(d.key) {
		t.Fatal("preview affected playback or stored lyrics")
	}
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if a.lyricMatch != nil || a.lyricMatchOpen.Peek() {
		t.Fatal("preview survived closing")
	}
}

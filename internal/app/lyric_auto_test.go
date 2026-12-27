package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

type lyricTransport struct{}

func (lyricTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	var body string
	switch {
	case r.URL.Path == "/v1/lyrics/search" && r.URL.Query().Get("q") == "长街的雨 小满":
		body = `{"status":200,"data":{"items":[{"id":7,"musicNames":["长街的雨"],"artistNames":["小满"]}]}}`
	case r.URL.Path == "/v1/lyrics/get" && r.URL.Query().Get("id") == "7":
		body = `{"status":200,"data":{"id":7,"lyrics":"<tt><body><p begin='1' end='2'><span begin='1' end='2'>雨</span></p></body></tt>"}}`
	default:
		return nil, music.ErrUnsupported
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}

// 从真实播放器重载入口走完模拟的 AMLL 元数据、TTML 和第三来源，结果只对本次播放生效。
func TestLyricMatchAutoPipeline(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = lyricTransport{}
	defer func() { http.DefaultTransport = old }()
	a, ch := lyricMatchApp(t)
	a.pl.MatchLyrics = a.autoMatchLyrics
	a.settingsPage = "lyrics"
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	extra := newFakeSource("alternate")
	extra.search = fake(a).search
	extra.lyrics = func(string) (*music.Lyrics, error) {
		return &music.Lyrics{Lines: []music.LyricLine{{Start: 1050, Text: "雨", Romanization: "ame"}}}, nil
	}
	a.settings.LyricSupplement = addFake(a, extra).id
	fake(a).lyrics = func(string) (*music.Lyrics, error) {
		return &music.Lyrics{LRC: "[00:01]雨", Translation: "[00:01]rain"}, nil
	}
	tt := ui.NewTester(a.settingsView, 880, 580)
	settled(tt)
	a.pl.ReloadLyrics()
	until(t, ch, func() bool {
		lines, _ := a.pl.Lyrics()
		return len(lines) == 1 && lines[0].WordsSource
	})
	lines, _ := a.pl.Lyrics()
	if lines[0].Translation != "rain" || lines[0].Romanization != "ame" || a.betterLyricsOverrides.Has(a.betterLyricsSongKey(*a.pl.Current())) {
		t.Fatalf("failed to combine sources without saving: %+v", lines)
	}
	if err := tt.Click(T("Match Lyrics Automatically")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	until(t, ch, func() bool { _, loaded := a.pl.Lyrics(); return loaded })
	lines, _ = a.pl.Lyrics()
	if len(lines) != 1 || lines[0].WordsSource || lines[0].Romanization != "" || a.pl.Position() != 2600*time.Millisecond {
		t.Fatal("turning off matching did not restore source lyrics in place")
	}
	// 旧写法会省略 false，重新读取时就会意外恢复联网匹配。
	data, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	restored := defaultSettings()
	if err := json.Unmarshal(data, &restored); err != nil || restored.AutoMatchLyrics {
		t.Fatalf("did not retain the disabled setting: %v", err)
	}
}

// 候选重名、版本冲突或时长不符时不冒险自动套用。
func TestLyricMatchUniqueRecording(t *testing.T) {
	tr := song("a", "Rain", "Singer")
	tr.Album.Name = "Studio"
	other := tr
	other.ID = "b"
	live, wrong, long := other, other, other
	live.Album.Name = "Live"
	wrong.Artists = []music.Artist{{Name: "Other"}}
	long.Duration += 3000
	if uniqueLyricID(tr, []music.Track{live, wrong, long, other}) != "b" || uniqueLyricID(tr, []music.Track{tr, other}) != "" {
		t.Fatal("did not isolate the unambiguous recording")
	}
}

// 音源先展示；用户标记纯音乐后，迟到的自动结果不得复活，也不能再发起匹配。
func TestLyricMatchAutoReload(t *testing.T) {
	a, ch := lyricMatchApp(t)
	var deliver func(*music.Lyrics, []lyrics.Line)
	var calls int
	var cancelled bool
	a.pl.MatchLyrics = func(_ music.Track, original []lyrics.Line, apply func(*music.Lyrics, []lyrics.Line)) context.CancelFunc {
		calls++
		if len(original) != 1 || original[0].Text != "playing" {
			t.Fatal("missing original lyrics")
		}
		deliver = apply
		return func() { cancelled = true }
	}
	a.pl.ReloadLyrics()
	until(t, ch, func() bool { return deliver != nil })
	raw := &music.Lyrics{LRC: "[00:01]enhanced"}
	deliver(raw, lyrics.FromSource(raw))
	if lines, _ := a.pl.Lyrics(); len(lines) != 1 || lines[0].Text != "enhanced" || a.pl.Position() != 2600*time.Millisecond {
		t.Fatal("enhancement did not preserve playback")
	}
	if err := a.betterLyricsOverrides.MarkInstrumental(a.betterLyricsSongKey(*a.pl.Current())); err != nil {
		t.Fatal(err)
	}
	a.pl.ReloadLyrics()
	until(t, ch, func() bool { _, loaded := a.pl.Lyrics(); return loaded })
	deliver(raw, lyrics.FromSource(raw))
	if lines, _ := a.pl.Lyrics(); !cancelled || calls != 1 || len(lines) != 0 {
		t.Fatal("automatic match superseded the manual choice")
	}
}

// 三个来源按原文和演唱时间配对，不能覆盖已有译文，也不能把后一次副歌的注音移到前面。
func TestLyricMatchThreeSources(t *testing.T) {
	original := lyrics.Build("[00:01]Rain!\n[00:05]Again\n[00:09]Rain", "[00:01]雨\n[00:05]重来")
	primary := &music.Lyrics{Lines: []music.LyricLine{
		{Start: 1150, End: 1910, Text: "rain", Words: []music.LyricWord{{Text: "rain", Start: 1150, End: 1910}}},
		{Start: 5100, Text: "Again", Translation: "再来"},
		{Start: 9000, Text: "Rain"},
	}}
	extra := &music.Lyrics{Lines: []music.LyricLine{{Start: 1000, Text: "Snow", Romanization: "wrong"}, {Start: 8900, Text: "Rain", Romanization: "last"}}}
	fused := fuseLyrics(12*time.Second, original, primary, extra, "Platform", "Extra")
	if fused == nil || fused.Provider != "AMLL" || fused.TranslationProvider != "AMLL + Platform" {
		t.Fatalf("lost provider: %+v", fused)
	}
	lines := lyrics.FromSource(fused)
	if len(lines) != 3 || !lines[0].WordsSource || lines[0].Words[0].End != 1910*time.Millisecond || lines[0].Translation != "雨" || lines[0].Romanization != "" || lines[1].Translation != "再来" || lines[1].WordsSource || lines[2].Romanization != "last" {
		t.Fatalf("incorrect fusion: %+v", lines)
	}
	if primary.Lines[0].Translation != "" || original[1].Translation != "重来" {
		t.Fatal("mutated source data")
	}
	if fuseLyrics(4*time.Second, nil, primary, nil, "Platform", "Extra") != nil || fuseLyrics(12*time.Second, original, nil, &music.Lyrics{LRC: "[00:03]Rain", Translation: "[00:03]wrong"}, "Platform", "Extra") != nil {
		t.Fatal("accepted the wrong timing")
	}
	if got := fuseLyrics(12*time.Second, original, nil, extra, "Platform", "Extra"); got == nil || len(got.Lines[0].Words) != 0 || got.Lines[0].End != 0 || got.Lines[2].Romanization != "last" {
		t.Fatal("lost fallback or promoted estimated timings to word timestamps")
	}
}

// 通过校准弹层点句应对准当前音频，撤销后继续跟随默认，普通点击仍按偏移跳转。
func TestLyricMatchTapSync(t *testing.T) {
	a, _ := lyricMatchApp(t)
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settings.LyricsOffsetMs = 300
	a.pl.SetLyrics(lyrics.Build("[00:01]First\n[00:03]Second\n[00:04]Third", ""))
	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	openLyricTiming(t, tt, paneLyrics)
	settled(tt)
	if err := tt.Click(Tf("Sync: %s", "Second")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.lyricPosition() != 3*time.Second || a.pl.Position() != 2600*time.Millisecond || a.pl.Playing() {
		t.Fatal("sync changed audio or applied the previous offset twice")
	}
	if err := tt.Click(T("Undo")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if len(a.settings.SongLyricsOffsets) != 0 || a.lyricPosition() != 2300*time.Millisecond {
		t.Fatal("undo did not resume default timing")
	}
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if err := tt.Click("Second"); err != nil {
		t.Fatal(err)
	}
	if a.pl.Position() != 3300*time.Millisecond {
		t.Fatal("ordinary lyric click did not seek")
	}
}

// 切换录音后旧撤销不能写到新录音，超出校准范围不截断保存。
func TestLyricMatchSyncBounds(t *testing.T) {
	a, _ := lyricMatchApp(t)
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	tr := a.pl.Current()
	if a.syncLyricLine(tr, 15*time.Second) != nil || len(a.settings.SongLyricsOffsets) != 0 {
		t.Fatal("accepted an out-of-range line")
	}
	a.setLyricOffset(tr, 0, false, false)
	undo := a.syncLyricLine(tr, time.Second)
	if undo == nil || a.lyricOffset(tr) != 1600*time.Millisecond {
		t.Fatal("could not sync")
	}
	undo()
	if v, ok := a.settings.SongLyricsOffsets[a.lyricTimingKey(tr)]; !ok || v != 0 {
		t.Fatal("lost explicit zero")
	}
	undo = a.syncLyricLine(tr, time.Second)
	a.pl.SetStream(&music.Stream{PlaybackID: "live"})
	a.setLyricOffset(tr, 1600, false, false)
	undo()
	if a.lyricOffset(tr) != 1600*time.Millisecond {
		t.Fatal("undo changed a different recording")
	}
}

// 检查最小窗口下逐字、注音和译文同屏时校准弹层是否完整。
func TestLyricMatchSyncFrame(t *testing.T) {
	dir := framesDir(t)
	lang := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(lang)
	a, _ := lyricMatchApp(t)
	a.pl.SetLyrics(lyrics.FromSource(&music.Lyrics{Lines: []music.LyricLine{
		{Start: 400, Text: "雨の街", Romanization: "ame no machi", Translation: "雨中的街道"},
		{Start: 2400, End: 4500, Text: "小さな明かり", Romanization: "chiisana akari", Translation: "一盏小灯", Words: []music.LyricWord{{Start: 2400, End: 3400, Text: "小さな"}, {Start: 3400, End: 4500, Text: "明かり"}}},
		{Start: 4900, Text: "窓のそば", Romanization: "mado no soba", Translation: "窗边"},
	}}))
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(true)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	saveFrame(t, dir, "lyric-fusion.png", tt.Image())
	openLyricTiming(t, tt, paneLyrics)
	settled(tt)
	saveFrame(t, dir, "lyric-sync.png", tt.Image())
}

// 小窗下自动匹配的联网说明和补充来源控件都不能被裁切。
func TestLyricMatchSettingsFrame(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.Language())
	i18n.SetLanguage(i18n.Chinese)
	a := newTestApp()
	a.settingsPage = "lyrics"
	a.openSettings()
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "lyric-settings.png", tt.Image())
}

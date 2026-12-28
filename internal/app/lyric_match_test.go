package app

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/betterlyrics"
	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

func lyricMatchApp(t *testing.T) (*app, chan func()) {
	t.Helper()
	a := newTestApp()
	ch := posts(a)
	usePostedPlayer(a)
	store, err := betterlyrics.NewOverrideStore(filepath.Join(t.TempDir(), "lyrics.json"))
	if err != nil {
		t.Fatal(err)
	}
	a.betterLyricsOverrides = store
	a.pl.LyricsOverride = func(tr music.Track) *music.Lyrics { return store.Get(a.betterLyricsSongKey(tr)) }
	tr := song("playing", "长街的雨", "小满")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr, song("next", "Next")})
	a.pl.SetLyrics(lyrics.Build("[00:01]original", ""))
	a.pl.Seek(2600 * time.Millisecond)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	fake(a).search = func(query string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
		if query != "长街的雨 小满" || kind != music.SearchTracks || offset != 0 {
			return nil, music.ErrUnsupported
		}
		return &music.SearchResult{Tracks: []music.Track{song("live", "长街的雨 (Live)", "小满"), song("studio", "长街的雨", "小满")}}, nil
	}
	fake(a).lyrics = func(id string) (*music.Lyrics, error) { return &music.Lyrics{LRC: "[00:01]" + id}, nil }
	return a, ch
}

// 换歌词只刷新当前录音的文本，预览不能提前生效，操作不应重播或修改待播队列。
func TestLyricMatchChooseAndRestore(t *testing.T) {
	a, ch := lyricMatchApp(t)
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	open := func() {
		t.Helper()
		if err := clickNPMore(tt, T("Change Lyrics")); err != nil {
			t.Fatal(err)
		}
		settled(tt)
	}
	open()
	click(Tf("Source: %s", "AMLL"))
	if err := chooseMenuItem(tt, a.library.name()); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	click(T("Search"))
	// 播放页也可能投递封面等无关回调，等候预览而不是假定回调顺序。
	awaitPreview := func() {
		t.Helper()
		for a.lyricMatch != nil && a.lyricMatch.preview == nil {
			runPost(t, ch)
		}
	}
	awaitPreview()
	settled(tt)
	if d := a.lyricMatch; d == nil || len(d.lines) == 0 || d.lines[0].Text != "studio" {
		t.Fatal("did not preview best match")
	}
	click("长街的雨 (Live)")
	awaitPreview()
	settled(tt)
	check := func(want string) {
		t.Helper()
		lines, loaded := a.pl.Lyrics()
		if !loaded || len(lines) != 1 || lines[0].Text != want || a.pl.Position() != 2600*time.Millisecond || len(a.pl.Queue()) != 2 || a.pl.Queue()[1].ID != "next" {
			t.Fatalf("%s: lines=%v, pos=%v, queue=%v", want, lines, a.pl.Position(), a.pl.Queue())
		}
	}
	check("original")
	apply := func(action string) {
		t.Helper()
		click(T(action))
		for a.lyricMatchOpen.Peek() {
			runPost(t, ch)
		}
		for _, loaded := a.pl.Lyrics(); !loaded; _, loaded = a.pl.Lyrics() {
			runPost(t, ch)
		}
		settled(tt)
	}
	apply("Use these lyrics")
	check("live")
	open()
	apply("Mark as instrumental")
	if lines, loaded := a.pl.Lyrics(); !loaded || len(lines) != 0 || !a.betterLyricsOverrides.Instrumental(a.betterLyricsSongKey(*a.pl.Current())) {
		t.Fatal("instrumental not retained")
	}
	open()
	apply("Restore original")
	check("playing")
}

// 旧音源无法取消请求时，切歌和第二次选择仍必须阻止迟到结果覆盖预览。
func TestLyricMatchRejectsLateResults(t *testing.T) {
	a, ch := lyricMatchApp(t)
	a.openLyricMatch(a.pl.Current())
	d := a.lyricMatch
	d.reset(a.library)
	hold := make(chan struct{})
	fake(a).lyrics = func(id string) (*music.Lyrics, error) {
		if id == "studio" {
			<-hold
		}
		return &music.Lyrics{LRC: "[00:01]" + id}, nil
	}
	a.searchLyrics(d)
	runPost(t, ch)
	a.previewLyrics(d, 1)
	runPost(t, ch)
	close(hold)
	runPost(t, ch)
	if len(d.lines) != 1 || d.lines[0].Text != "live" {
		t.Fatal(d.lines)
	}
	a.previewLyrics(d, 0)
	a.pl.Cue([]music.Track{{Source: "fake", ID: "other"}})
	runPost(t, ch)
	a.saveLyricMatch(d, markInstrumental)
	if d.preview != nil || d.saving || a.betterLyricsOverrides.Has(d.key) {
		t.Fatal("stale selection")
	}
}

// 长候选和双语预览曾撑出弹窗，滚轮应只移动指针所在一栏。
func TestLyricMatchLongLists(t *testing.T) {
	a, _ := lyricMatchApp(t)
	a.openLyricMatch(a.pl.Current())
	d := a.lyricMatch
	d.reset(a.library)
	d.selected = 0
	d.preview = &music.Lyrics{}
	for i := range 30 {
		d.tracks = append(d.tracks, song(fmt.Sprint(i), fmt.Sprintf("长街的雨 (Live %d)", i), "小满"))
		d.preview.Lines = append(d.preview.Lines, music.LyricLine{Start: int64(i * 3000), Text: fmt.Sprintf("预览第 %d 行", i), Translation: "Translation"})
	}
	d.lines = lyrics.FromSource(d.preview)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	locate := func(label string) ui.Point {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return r.Center()
	}
	track, line := d.tracks[2].Name, d.lines[2].Text
	left, right := locate(track), locate(line)
	tt.Wheel(left, 0, 80, true, 0)
	settled(tt)
	if locate(track).Y >= left.Y || locate(line) != right {
		t.Fatal("candidate list did not scroll independently")
	}
	left = locate(track)
	tt.Wheel(right, 0, 80, true, 0)
	settled(tt)
	if locate(line).Y >= right.Y || locate(track) != left {
		t.Fatal("lyrics preview did not scroll independently")
	}
}

// 在最小桌面尺寸检查候选、逐字预览和底部操作是否都在弹窗内。
func TestLyricMatchFrame(t *testing.T) {
	dir := framesDir(t)
	lang := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(lang)
	a, _ := lyricMatchApp(t)
	a.openLyricMatch(a.pl.Current())
	d := a.lyricMatch
	d.tracks = []music.Track{song("one", "长街的雨", "小满"), song("two", "长街的雨 (Live)", "小满"), song("three", "长街的雨 (翻唱)", "夏天的来信")}
	d.tracks[0].Album.Name = "夏日来信"
	d.selected = 0
	d.preview = &music.Lyrics{Lines: []music.LyricLine{{Start: 500, Text: "暮色穿过屋檐"}, {Start: 2500, End: 4800, Words: []music.LyricWord{{Start: 2500, End: 3200, Text: "小巷里"}, {Start: 3400, End: 4800, Text: "落下了雨"}}, Translation: "Rain falls in the alley"}, {Start: 5400, Text: "路灯映着脚印", Translation: "Footsteps under the streetlights"}, {Start: 8200, Text: "我们并肩慢慢走"}, {Start: 12000, Text: "纸船停靠在街角"}, {Start: 16000, Text: "明天会是个晴天"}}}
	for i := 1; i <= 18; i++ {
		d.tracks = append(d.tracks, song(fmt.Sprint(i), fmt.Sprintf("长街的雨 (现场版 %d)", i), "小满"))
		d.preview.Lines = append(d.preview.Lines, music.LyricLine{Start: 16000 + int64(i)*3000, Text: "微风吹过街角的花店", Translation: "A breeze passes the flower shop"})
	}
	d.lines = lyrics.FromSource(d.preview)
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetDark(true)
	settled(tt)
	saveFrame(t, dir, "lyric-match.png", tt.Image())
	tt.Resize(1872, 1189)
	tt.SetDark(false)
	settled(tt)
	saveFrame(t, dir, "lyric-match-wide.png", tt.Image())
}

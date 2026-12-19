package app

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/betterlyrics"
	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// stagePreviewLyricsZH 是歌词校准截图与舞台验收共用的三句样例。
var stagePreviewLyricsZH = []lyrics.Line{
	{At: 0, Text: "让晚风慢慢经过"},
	{At: 2 * time.Second, Text: "星光落在路上"},
	{At: 4 * time.Second, Text: "我们一起出发"},
}

// 单曲偏移覆盖默认，显式零、录音版本和恢复默认都不能串曲。
func TestLyricTimingOverridesPersistByVersion(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	track := music.Track{Source: "fake", ID: "song", Name: "Same name", PlaybackID: "studio"}
	a.pl.Cue([]music.Track{track})
	a.pl.Hold(time.Second)
	a.setLyricOffset(nil, 500, true, false)
	if got := a.lyricPosition(); got != 500*time.Millisecond {
		t.Fatalf("default time = %v", got)
	}
	a.setLyricOffset(a.pl.Current(), 0, false, false)
	if got := a.lyricPosition(); got != time.Second {
		t.Fatalf("zero override = %v", got)
	}
	a.setLyricOffset(a.pl.Current(), -500, false, false)
	if got := a.lyricPosition(); got != 1500*time.Millisecond {
		t.Fatalf("earlier time = %v", got)
	}
	if a.pl.Position() != time.Second {
		t.Fatal("editing moved audio")
	}
	live := track
	live.PlaybackID = "live"
	other := track
	other.Source = "other"
	otherID := track
	otherID.ID = "different"
	for _, version := range []music.Track{live, other, otherID} {
		a.pl.Cue([]music.Track{version})
		if got := a.lyricOffset(a.pl.Current()); got != 500*time.Millisecond {
			t.Fatalf("version inherited another recording: %+v %v", version, got)
		}
	}
	data, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	restored := newTestApp()
	if err := json.Unmarshal(data, &restored.settings); err != nil {
		t.Fatal(err)
	}
	restored.pl.Cue([]music.Track{track})
	restored.pl.Hold(9 * time.Second)
	if got := restored.lyricPosition(); got != 9500*time.Millisecond {
		t.Fatalf("restart lost timing: %v", got)
	}
	restored.setLyricOffset(restored.pl.Current(), 0, false, true)
	if got := restored.lyricOffset(restored.pl.Current()); got != 500*time.Millisecond || len(restored.settings.SongLyricsOffsets) != 0 {
		t.Fatalf("reset did not follow default: %v", got)
	}
}

// 曲首负时间、未知身份、越界值与保存失败均不能破坏已生效的校准。
func TestLyricTimingBoundariesAndSaveFailure(t *testing.T) {
	a := newTestApp()
	track := song("song", "A song")
	track.Source = "fake"
	a.pl.Cue([]music.Track{track})
	a.setLyricOffset(nil, 500, true, false)
	if got := a.lyricPosition(); got != -500*time.Millisecond {
		t.Fatalf("negative lead-in clamped: %v", got)
	}
	noID := track
	noID.ID = ""
	noID.Album.Name = "album"
	noID.Duration = 3000
	a.setLyricOffset(&noID, 100, false, false)
	if len(a.settings.SongLyricsOffsets) != 0 {
		t.Fatal("remembered ambiguous identity")
	}
	a.setLyricOffset(nil, 999999, true, false)
	if got := a.lyricOffset(&track); got != 10*time.Second {
		t.Fatalf("unbounded offset %v", got)
	}
	podcast := track
	podcast.ShowID = "episode"
	if a.lyricOffset(&podcast) != 0 {
		t.Fatal("song calibration leaked into captions")
	}
	a.settings.path = t.TempDir()
	a.setLyricOffset(nil, 100, true, false)
	if a.settings.LyricsOffsetMs != lyricOffsetLimit || a.toast == "" {
		t.Fatal("failed save changed effective timing")
	}
}

// 当前流的实际录音身份优先于目录身份，续播恢复后仍能找到同一份覆盖。
func TestLyricTimingUsesResolvedRecording(t *testing.T) {
	a := newTestApp()
	track := music.Track{Source: "fake", ID: "catalog", PlaybackID: "old"}
	a.pl.Cue([]music.Track{track})
	a.pl.SetStream(&music.Stream{PlaybackID: "actual"})
	a.setLyricOffset(a.pl.Current(), 700, false, false)
	a.pl.SetStream(&music.Stream{PlaybackID: "other"})
	if a.lyricOffset(a.pl.Current()) != 0 {
		t.Fatal("resolved recordings shared timing")
	}
	track.PlaybackID = "actual"
	a.pl.SetStream(nil)
	a.pl.Cue([]music.Track{track})
	if a.lyricOffset(a.pl.Current()) != 700*time.Millisecond {
		t.Fatal("restored recording lost timing")
	}
}

// 录音尚未解析时保存的偏移，在首次解析后绑定该录音，不再泄漏给同曲其他版本。
func TestLyricTimingPendingRecordingBecomesSpecific(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	track := music.Track{Source: "fake", ID: "catalog"}
	a.pl.Cue([]music.Track{track})
	a.setLyricOffset(a.pl.Current(), 700, false, false)
	if got := a.lyricOffset(a.pl.Current()); got != 700*time.Millisecond {
		t.Fatalf("pending timing = %v", got)
	}
	a.pl.SetStream(&music.Stream{PlaybackID: "studio"})
	a.bindLyricOffsetToRecording(a.pl.Current())
	if got := a.lyricOffset(a.pl.Current()); got != 700*time.Millisecond {
		t.Fatalf("resolved timing = %v", got)
	}
	if len(a.settings.SongLyricsOffsets) != 1 {
		t.Fatalf("pending key was not migrated: %#v", a.settings.SongLyricsOffsets)
	}
	a.pl.SetStream(&music.Stream{PlaybackID: "live"})
	if got := a.lyricOffset(a.pl.Current()); got != 0 {
		t.Fatalf("timing leaked to another recording: %v", got)
	}
	a.pl.SetStream(nil)
	a.pl.Cue([]music.Track{track})
	a.setLyricOffset(a.pl.Current(), 0, false, false)
	a.pl.SetStream(&music.Stream{PlaybackID: "studio"})
	a.bindLyricOffsetToRecording(a.pl.Current())
	if got := a.lyricOffset(a.pl.Current()); got != 0 || len(a.settings.SongLyricsOffsets) != 1 {
		t.Fatalf("explicit zero override was lost: %v", got)
	}
}

func openLyricTiming(t *testing.T, tester *ui.Tester, pane int) {
	t.Helper()
	if pane == paneStage {
		if err := clickNPMore(tester, T("Lyric Timing")); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := clickNPMore(tester, T("Lyrics Display")); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tester, T("Lyric Timing")); err != nil {
		t.Fatal(err)
	}
}

// 暂停时调整偏移立即预览，点击歌词时才反向换算定位。
func TestLyricTimingPausedControlsAndSeek(t *testing.T) {
	for _, pane := range []int{paneLyrics, paneStage} {
		t.Run(map[int]string{paneLyrics: "lyrics", paneStage: "stage"}[pane], func(t *testing.T) {
			a := newTestApp()
			track := music.Track{Source: "fake", ID: "song", Name: "A song", Duration: 20000}
			a.pl.Cue([]music.Track{track})
			a.pl.SetLyrics(lyrics.Build("[00:01]first line\n[00:02]second line", "[00:01]第一句\n[00:02]第二句"))
			a.pl.Seek(1950 * time.Millisecond)
			a.nowPlaying.Set(true)
			a.npPane.Set(pane)
			a.settings.StageStyle = "classic"
			tester := ui.NewTester(a.view, 1200, 800)
			tester.SetPreferences(ui.Preferences{ReduceMotion: true})
			settled(tester)
			tester.MoveTo(ui.Point{X: 600, Y: 400}) // 律动的校准入口随播控在鼠标移动后出现。
			tester.Advance(250 * time.Millisecond)
			openLyricTiming(t, tester, pane)
			tester.Frame()
			if err := tester.Click("Earlier 100 ms"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if a.pl.Playing() || a.pl.Position() != 1950*time.Millisecond {
				t.Fatal("calibration changed playback")
			}
			lines, _ := a.pl.Lyrics()
			if lyrics.Index(lines, a.lyricPosition()) != 1 {
				t.Fatal("preview did not advance to second line")
			}
			if pane == paneLyrics && a.lyricAt != 1 {
				t.Fatalf("paused list still at %d", a.lyricAt)
			}
			if pane == paneStage && !tester.HasText("第二句") {
				t.Fatal("stage subtitle still follows uncalibrated audio time")
			}
			if err := tester.Click("Later 100 ms"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if lyrics.Index(lines, a.lyricPosition()) != 0 {
				t.Fatal("later did not undo earlier")
			}
			if err := tester.Click("Restore Default Timing"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if len(a.settings.SongLyricsOffsets) != 0 {
				t.Fatal("reset left an override")
			}
			// 旧版舞台的歌词不接点击跳转，只有歌词页验证点句定位。
			if pane == paneLyrics {
				a.setLyricOffset(a.pl.Current(), 500, false, false)
				tester.Key(0, ui.KeyEscape)
				settled(tester)
				if err := tester.Click("second line"); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
				if a.pl.Position() != 2500*time.Millisecond {
					t.Fatalf("lyric click sought to %v", a.pl.Position())
				}
			}
		})
	}
}

// 校准后逐字高亮前进，译文焦点不变，音频播放位置不受影响。
func TestLyricTimingWordAndTranslationPreview(t *testing.T) {
	a := newTestApp()
	track := music.Track{Source: "fake", ID: "word-timing", Duration: 10000}
	a.pl.Cue([]music.Track{track})
	lines := lyrics.FromSource(&music.Lyrics{Lines: []music.LyricLine{
		{Start: 1000, End: 2000, Text: "First", Translation: "First translation"},
		{Start: 2000, End: 3000, Text: "Sing now", Translation: "Second translation", Words: []music.LyricWord{
			{Start: 2000, End: 2100, Text: "Sing "}, {Start: 2100, End: 2200, Text: "now"},
		}},
	}})
	a.pl.SetLyrics(lines)
	tester := ui.NewTester(func() { a.lyricsPane(a.pl.Current(), 480) }, 640, 480)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	measure := func(pos time.Duration, offset int) {
		t.Helper()
		a.pl.Seek(pos)
		a.setLyricOffset(a.pl.Current(), offset, false, false)
		settled(tester)
		if _, ok := tester.Find("Second translation"); !ok || a.lyricAt < 0 {
			t.Fatalf("lyric preview not rendered: focused line %d", a.lyricAt)
		}
	}
	pos := 1950 * time.Millisecond
	measure(pos, 0)
	if a.lyricAt != 0 {
		t.Fatalf("unadjusted line focus = %d; want first line", a.lyricAt)
	}
	measure(pos, -100)
	if a.lyricAt != 1 {
		t.Fatalf("calibrated line focus = %d; want second line", a.lyricAt)
	}
	// 校准只推进同一句内的逐字高亮，不能移动音频位置。
	pos = 2020 * time.Millisecond
	measure(pos, 0)
	before := lyricWordProgress(a.lyricPosition(), lines[1].Words[0].Start, lines[1].Words[0].End)
	measure(pos, -100)
	after := lyricWordProgress(a.lyricPosition(), lines[1].Words[0].Start, lines[1].Words[0].End)
	if after <= before || a.lyricAt != 1 || a.pl.Position() != pos {
		t.Fatalf("word highlight=%v → %v, line=%d, audio=%v", before, after, a.lyricAt, a.pl.Position())
	}
}

// 全局控件更新默认值并立即持久化。
func TestLyricTimingDefaultControls(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	tester := ui.NewTester(func() { a.lyricTimingControls(nil, true, false) }, 600, 100)
	if err := tester.Click("Later 100 ms"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if a.settings.LyricsOffsetMs != 100 {
		t.Fatal("global control did not change default")
	}
	if err := tester.Click("Reset Timing to Zero"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if a.settings.LyricsOffsetMs != 0 {
		t.Fatal("global reset failed")
	}
}

// 提前校准到曲尾时，BetterLyrics 不能用音频总长截断歌词时钟，分享仍使用源时间戳。
func TestLyricTimingBetterLyricsAndShareBoundaries(t *testing.T) {
	a := newTestApp()
	posted := posts(a)
	original := &music.Lyrics{Lines: []music.LyricLine{
		{Start: 1000, End: 2000, Text: "first", Translation: "第一句", Words: []music.LyricWord{{Start: 1000, End: 2000, Text: "first"}}},
		{Start: 2000, End: 3000, Text: "second", Translation: "第二句", Words: []music.LyricWord{{Start: 2000, End: 3000, Text: "second"}}},
	}}
	// 单独复制逐字切片，才能发现对源对象的原地修改。
	want := *original
	want.Lines = slices.Clone(original.Lines)
	for i := range want.Lines {
		want.Lines[i].Words = slices.Clone(original.Lines[i].Words)
	}
	fake(a).lyrics = func(string) (*music.Lyrics, error) { return original, nil }
	a.pl = player.New(a.post)
	a.pl.Source = a.sourceByID
	a.pl.Cue([]music.Track{{Source: "fake", ID: "timed", Name: "Timing", Duration: 10000}})
	a.pl.ReloadLyrics()
	until(t, posted, func() bool { _, loaded := a.pl.LyricsSource(); return loaded })
	a.pl.Seek(1950 * time.Millisecond)
	a.betterLyricsServer = betterlyrics.NewServer()
	handler := a.betterLyricsServer.Handler()
	read := func(t *testing.T, path string, dst any) {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
		if response.Code != 200 {
			t.Fatalf("GET %s: %d %s", path, response.Code, response.Body.String())
		}
		if err := json.Unmarshal(response.Body.Bytes(), dst); err != nil {
			t.Fatal(err)
		}
	}
	checkStatus := func(t *testing.T, position int64, playing bool) {
		t.Helper()
		var status betterlyrics.Status
		read(t, "/status", &status)
		if status.PositionMs != position || status.Playing != playing {
			t.Fatalf("status position=%d playing=%t, want %d %t", status.PositionMs, status.Playing, position, playing)
		}
	}
	a.setLyricOffset(a.pl.Current(), 100, false, false)
	checkStatus(t, 1850, false)
	a.setLyricOffset(a.pl.Current(), -100, false, false)
	checkStatus(t, 2050, false)
	a.pl.Seek(10 * time.Second)
	a.setLyricOffset(a.pl.Current(), 0, false, false)
	var unadjusted betterlyrics.Status
	read(t, "/status", &unadjusted)
	if unadjusted.PositionMs != 10000 || unadjusted.DurationMs != 10000 {
		t.Fatalf("zero-offset song end = %d / %d; want 10000 / 10000", unadjusted.PositionMs, unadjusted.DurationMs)
	}
	a.setLyricOffset(a.pl.Current(), -400, false, false)
	var tail betterlyrics.Status
	read(t, "/status", &tail)
	if tail.Playing || tail.PositionMs != 10400 || tail.DurationMs != 10000 || a.lyricPosition() != 10400*time.Millisecond || a.pl.Position() != 10*time.Second {
		t.Fatalf("song end: BetterLyrics position=%d duration=%d, app lyric=%v, audio=%v, playing=%t; want 10400, 10000, 10400ms, 10s, false", tail.PositionMs, tail.DurationMs, a.lyricPosition(), a.pl.Position(), tail.Playing)
	}
	synctest.Test(t, func(t *testing.T) {
		a.pl.Hold(10 * time.Second)
		a.publishBetterLyrics()
		var status betterlyrics.Status
		read(t, "/status", &status)
		if status.PositionMs != 10400 || status.DurationMs != 10000 {
			t.Fatalf("calibrated song-end status = %d / %d", status.PositionMs, status.DurationMs)
		}
		time.Sleep(500 * time.Millisecond)
		read(t, "/status", &status)
		if status.PositionMs != 10400 || status.DurationMs != 10000 {
			t.Fatalf("calibrated song-end extrapolation = %d / %d", status.PositionMs, status.DurationMs)
		}
	})
	a.pl.Seek(1950 * time.Millisecond)
	a.setLyricOffset(a.pl.Current(), -100, false, false)
	synctest.Test(t, func(t *testing.T) {
		// 固定音频位置并显式进入播放，虚拟时间只推进 BetterLyrics 的进度外推。
		a.pl.Hold(1950 * time.Millisecond)
		a.publishBetterLyrics()
		checkStatus(t, 2050, true)
		time.Sleep(250 * time.Millisecond)
		checkStatus(t, 2300, true)
		a.pl.Hold(2300 * time.Millisecond)
		a.publishBetterLyrics()
		checkStatus(t, 2400, true)
	})
	var published betterlyrics.Lyrics
	read(t, "/lyrics?trackId=1", &published)
	if !reflect.DeepEqual(published.Lines, want.Lines) {
		t.Fatalf("published lyrics changed: %+v", published.Lines)
	}
	// 回到两句之间的校准边界：按音频时间会预选第一句，按歌词时间才会选第二句。
	a.pl.Seek(1950 * time.Millisecond)
	a.openShare(*a.pl.Current())
	until(t, posted, func() bool { return !a.sharing.loading })
	if len(a.sharing.selected) != 1 || !a.sharing.selected[1] {
		t.Fatalf("share selection = %v, want only the second line", a.sharing.selected)
	}
	fragment := a.shareFragment(a.sharing)
	if len(fragment) != 1 || fragment[0].Text != "second" || fragment[0].Translation != "第二句" {
		t.Fatalf("export fragment = %+v", fragment)
	}
	metadata, err := a.onlineShareMetadata(a.sharing)
	if err != nil {
		t.Fatal(err)
	}
	if len(metadata.Lyrics) != len(want.Lines) {
		t.Fatalf("share lyrics = %+v", metadata.Lyrics)
	}
	for i, line := range metadata.Lyrics {
		source := want.Lines[i]
		if line.AtMs != source.Start || line.EndMs != source.End || line.Translation != source.Translation ||
			len(line.Words) != 1 || line.Words[0].StartMs != source.Words[0].Start || line.Words[0].EndMs != source.Words[0].End {
			t.Fatalf("share line %d changed: %+v", i, line)
		}
	}
	start, end, ok := a.sharing.clipRange()
	// 分享裁剪按原句的 2–3 秒取区间，并在两端各留一秒。
	if !ok || start != time.Second || end != 4*time.Second {
		t.Fatalf("clip range = %v–%v (%t)", start, end, ok)
	}
	source, _ := a.pl.LyricsSource()
	if !reflect.DeepEqual(source, &want) || !reflect.DeepEqual(original, &want) {
		t.Fatal("calibration mutated source lyrics")
	}
}

// 无头保存校准浮层在普通歌词和舞台的真实布局。
func TestLyricTimingFrames(t *testing.T) {
	dir := framesDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(language) })
	for _, size := range []struct {
		w, h int
		name string
	}{{1200, 800, "wide"}, {900, 680, "compact"}} {
		for _, pane := range []int{paneLyrics, paneStage} {
			a := newTestApp()
			a.pl.Cue([]music.Track{{ID: "timing-frame", Source: "fake", Name: "春日影", Duration: 180000}})
			a.pl.SetLyrics(stagePreviewLyricsZH)
			a.pl.Seek(4200 * time.Millisecond)
			a.nowPlaying.Set(true)
			a.npPane.Set(pane)
			a.settings.StageStyle = "classic"
			tester := ui.NewTester(a.view, float32(size.w), float32(size.h))
			tester.SetLocale("zh-CN")
			tester.SetDark(true)
			tester.SetPreferences(ui.Preferences{ReduceMotion: true})
			settled(tester)
			if pane == paneStage {
				// 律动页初始隐藏播控，先移动指针唤出校准入口。
				tester.MoveTo(ui.Point{X: float32(size.w) / 2, Y: float32(size.h) / 2})
				tester.Advance(250 * time.Millisecond)
			}
			openLyricTiming(t, tester, pane)
			settled(tester)
			saveFrame(t, dir, fmt.Sprintf("lyric-timing-%s-%d.png", size.name, pane), tester.Image())
		}
	}
}

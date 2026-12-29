package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/mv"
)

// 短停留只给动作，停稳展开目标；相邻按钮间移动不等第二次，Esc 不触发切歌。
func TestPreviewFlow(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	tt := ui.NewTester(a.view, 980, 640)
	tt.SetDark(true)
	settled(tt)
	next := barButtonBounds(t, tt, T("Next"))
	prev := barButtonBounds(t, tt, T("Previous"))
	tt.MoveTo(next.Center())
	tt.Advance(305 * time.Millisecond)
	if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); !ok {
		t.Fatal("missing first stage")
	}
	saveHoverFrame(t, tt, "first-stage")
	tt.Advance(290 * time.Millisecond)
	saveHoverFrame(t, tt, "full-stage")
	tt.MoveTo(prev.Center())
	tt.Advance(50 * time.Millisecond)
	if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); !ok || a.previewFlow.box.W < 100 {
		t.Fatal("switch lost the previous panel geometry")
	}
	saveHoverFrame(t, tt, "moving")
	settled(tt)
	saveHoverFrame(t, tt, "arrived")
	tt.Key(0, ui.KeyEscape)
	settled(tt)
	if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); ok || a.pl.Current().ID != tracks[0].ID {
		t.Fatal("dismissal changed playback or left a preview")
	}
	captureHint(t, tt, barButtonBounds(t, tt, T("Play/Pause")).Center(), "keycap")
}

// 悬停不打开 MV，也不应用舞台试调；同一首歌的已选视频和收藏句使用已有内容。
func TestMediaHoverHints(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	tr := tracks[0]
	a.settings.StageStyle = "monet"
	a.mvStore = newTestMVStore(t, tr.Source, tr.ID)
	url := "https://example.invalid/poster.jpg"
	a.art.art[sized(url, 400)] = a.art.art[sized("cover:1", 400)]
	if err := a.mvStore.PutBinding(mv.Binding{Source: tr.Source, TrackID: tr.ID, VideoID: "demo", Title: "Northern Lights · Live Session", Thumbnail: url, DurationMs: 194000}); err != nil {
		t.Fatal(err)
	}
	if mvThumbnail(url+"?signature=private#extra") != url || mvThumbnail("file:///secret") != "" {
		t.Fatal("unsafe poster address")
	}
	a.pl.SetLyrics(lyrics.Build("[00:01]港口的第一班车\n[00:08]沿着海岸向北\n[00:14]窗外有一盏灯", "[00:08]North along the coast"))
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 1180, 760)
	settled(tt)
	captureHint(t, tt, barButtonBounds(t, tt, T("Stage")).Center(), "stage")
	text := captureHint(t, tt, barButtonBounds(t, tt, T("MV")).Center(), "mv")
	if !strings.Contains(text, "3:14") || a.npPane.Peek() != paneLyrics || a.mv.loading || a.stagePanelOpen.Peek() {
		t.Fatal("MV hint missing duration or changed the view")
	}
	a.nowPlaying.Set(false)
	a.book.items = []*savedLyric{{Track: tr, At: 8 * time.Second, Listener: a.listener(), Text: "沿着海岸向北", Translation: "North along the coast"}}
	a.open(route{page: pageLyricBook, src: a.id})
	settled(tt)
	text = captureHint(t, tt, barButtonBounds(t, tt, Tf("Play from %s", clock(8*time.Second))).Center(), "saved-line")
	if !strings.Contains(text, "窗外有一盏灯") || !strings.Contains(text, "港口的第一班车") || a.pl.Position() != 30*time.Second {
		t.Fatal("missing adjacent lines or playback moved")
	}
}

// 入队预览按实际顺序和倍速计算，单曲循环不承诺时间；相似歌曲去重并排除当前歌曲。
func TestQueueAndSimilarHints(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	a.now = func() time.Time { return time.Date(2026, 5, 1, 8, 0, 0, 0, time.Local) }
	posted := posts(a)
	fake(a).similar = func(id string) ([]music.Track, error) {
		return []music.Track{tracks[0], tracks[4], tracks[4], tracks[5], tracks[6], tracks[7]}, nil
	}
	a.route = route{page: pageHome, src: "fake"}
	tt := ui.NewTester(a.view, 1180, 760)
	settled(tt)
	if err := tt.Click(T("Song actions")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	first := captureHint(t, tt, barButtonBounds(t, tt, T("Play Next")).Center(), "insert")
	last := captureHint(t, tt, barButtonBounds(t, tt, T("Add to Queue")).Center(), "enqueue")
	if !strings.Contains(first, "08:01:40") || !strings.Contains(last, "08:09:04") {
		t.Fatalf("queue estimates %q / %q", a.enqueueEstimate(true), a.enqueueEstimate(false))
	}
	tt.MoveTo(barButtonBounds(t, tt, T("Similar Songs")).Center())
	settled(tt)
	until(t, posted, func() bool { tt.Frame(); return tt.HasText(tracks[6].Name) })
	settled(tt)
	saveHoverFrame(t, tt, "similar")
	if tt.HasText(tracks[7].Name) || len(a.pl.Queue()) != 4 || a.route.page != pageHome {
		t.Fatal("hover loaded too many songs, navigated or mutated queue")
	}
	a.pl.CycleRepeat()
	a.pl.CycleRepeat()
	if strings.Contains(a.enqueueEstimate(true), "08:") {
		t.Fatal("promised a start time during repeat-one")
	}
}

// 历史预览不移动堆栈，今日统计只读取本地当天记录，按次数选歌，不打断导航。
func TestHistoryTodayAndEffectsHints(t *testing.T) {
	withPlayStatsFile(t)
	a, tracks := extraHintPlayer(t)
	posted := posts(a)
	now := time.Date(2026, 5, 1, 8, 0, 0, 0, time.Local)
	a.now = func() time.Time { return now }
	for i, title := range []string{"Old", "Frequent", "Long", "Frequent"} {
		at := now
		if i == 0 {
			at = now.AddDate(0, 0, -1)
		}
		if err := appendPlayStats(playStatsEvent{At: at, TrackID: title, Title: title, Heard: []int64{100, 60000, 500000, 30000}[i]}); err != nil {
			t.Fatal(err)
		}
	}
	a.history = []route{a.route}
	a.route = route{page: pageHome, src: a.id}
	a.forward = []route{{page: pageSettings}}
	tt := ui.NewTester(a.view, 1100, 720)
	settled(tt)
	captureHint(t, tt, barButtonBounds(t, tt, T("Back")).Center(), "back")
	captureHint(t, tt, barButtonBounds(t, tt, T("Forward")).Center(), "forward")
	if len(a.history) != 1 || len(a.forward) != 1 || a.route.page != pageHome {
		t.Fatal("hover navigated")
	}
	tt.MoveTo(barButtonBounds(t, tt, T("Listening Stats")).Center())
	settled(tt)
	until(t, posted, func() bool { tt.Frame(); return tt.HasText("Frequent") })
	settled(tt)
	if !tt.HasText(Tf("%s · %s", formatListenDuration(590000), pluralPlays(3))) || a.pl.Current().ID != tracks[0].ID {
		t.Fatal("included the previous day or changed playback")
	}
	saveHoverFrame(t, tt, "today")
	a.open(route{page: pageSettings, id: "common"})
	settled(tt)
	captureHint(t, tt, barButtonBounds(t, tt, T("Playback")).Center(), "effects")
}

// 只构建本地卡片，悬停分享不会创建正式草稿、发起上传或写剪贴板。
func TestTemplateAndWaveHints(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	posted := posts(a)
	a.settings.ShareServerURL = ""
	a.settings.CardTemplate = "vinyl"
	tr := tracks[0]
	load := a.art.hold(sized(tr.Album.ImageURL, 400))
	load.once.Do(func() { load.img = coverImage(lightPalette.accent, darkPalette.accent) })
	a.pl.SetLyrics(lyrics.Build("[00:02]Along the coast\n[00:12]Daybreak", "[00:02]沿着海岸"))
	stream := &music.Stream{Type: "wav"}
	a.pl.SetStream(stream)
	tt := ui.NewTester(a.view, 1180, 760)
	tt.SetDark(true)
	settled(tt)
	tt.MoveTo(barButtonBounds(t, tt, T("Copy lyric card")).Center())
	settled(tt)
	until(t, posted, func() bool { tt.Frame(); _, ok := tt.Find(T("Card Preview")); return ok })
	settled(tt)
	saveHoverFrame(t, tt, "template")
	if a.sharing != nil || a.quickShare != nil || len(a.backgroundTasks) != 0 {
		t.Fatal("template hover started sharing")
	}
	// 只为截图给出确定的离散振幅；独立解码另由 player 的 WAV 测试验证。
	a.barScrub.waveFor, a.barScrub.wave = stream, make([]float32, 1200)
	for i := range a.barScrub.wave {
		a.barScrub.wave[i] = float32((i/10*73+i/80*9)%97) / 100
	}
	r := find(t, tt, T("Progress"))
	tt.MoveTo(ui.Point{X: r.X + r.W*0.04, Y: r.Center().Y})
	settled(tt)
	saveHoverFrame(t, tt, "wave")
	if a.pl.Position() != 30*time.Second || !a.barScrub.dwelled.Peek() {
		t.Fatal("scrubber hover moved playback")
	}
}

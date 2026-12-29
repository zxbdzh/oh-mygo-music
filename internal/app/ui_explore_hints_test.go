package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
)

// 旧播放排在新播放之前也要取真正的首次时间，同编号的其他来源不能参与累计。
func TestExploreListening(t *testing.T) {
	withPlayStatsFile(t)
	a, tracks := extraHintPlayer(t)
	posted := posts(a)
	first := time.Date(2024, 2, 8, 10, 0, 0, 0, time.Local)
	for _, ev := range []playStatsEvent{
		{Source: a.id, TrackID: tracks[0].ID, At: first.AddDate(1, 0, 0), Heard: 120000},
		{Source: a.id, TrackID: tracks[0].ID, At: first, Heard: 61000},
		{Source: "other", TrackID: tracks[1].ID, At: first, Heard: 4000},
	} {
		if err := appendPlayStats(ev); err != nil {
			t.Fatal(err)
		}
	}
	a.loadListeningHistory()
	runPost(t, posted)
	v := a.listenTotals[trackKey{a.id, tracks[0].ID}]
	if v.plays != 2 || v.ms != 181000 || !v.first.Equal(first) {
		t.Fatalf("incorrect totals: %+v", v)
	}
	a.clearPlayStats()
	if a.listenTotals != nil {
		t.Fatal("cleared plays remained in previews")
	}
}

// 悬停的三层歌词遵循当前歌曲的开关，不反写歌词显示偏好。
func TestExploreLanguages(t *testing.T) {
	a, _ := extraHintPlayer(t)
	a.pl.SetLyrics([]lyrics.Line{{At: time.Second, End: 60 * time.Second, Text: "朝の駅", Romanization: "asa no eki", Translation: "清晨的车站"}})
	a.settings.HideRomanization = false
	tt := ui.NewTester(a.view, 980, 680)
	tt.SetDark(true)
	settled(tt)
	text := captureHint(t, tt, barButtonBounds(t, tt, T("Lyrics")).Center(), "language-lines")
	if !strings.Contains(text, "asa no eki") || !strings.Contains(text, "清晨的车站") || a.nowPlaying.Peek() {
		t.Fatalf("incomplete language preview: %s", text)
	}
	a.settings.HideRomanization = true
	bump(a.settingsRev)
	settled(tt)
	if tt.HasText("asa no eki") || !tt.HasText("清晨的车站") {
		t.Fatal("hidden layer leaked or another was lost")
	}
}

// 播放器的设备列表只读，移出之后回来的旧查询不能重新打开音量面板。
func TestExploreOutputs(t *testing.T) {
	a, _ := extraHintPlayer(t)
	posted := posts(a)
	old := readOutputs
	defer func() { readOutputs = old }()
	readOutputs = func() outputList {
		return outputList{current: "Studio Speakers", others: []string{"USB Headphones", "Monitor Audio"}}
	}
	tt := ui.NewTester(a.view, 1320, 790)
	settled(tt)
	button, ok := tt.AccessByRole(ui.RoleButton, T("Mute"))
	if !ok {
		button, ok = tt.AccessByRole(ui.RoleButton, T("Volume"))
	}
	if !ok {
		t.Fatal("no speaker button")
	}
	volume := a.volume
	tt.MoveTo(button.Bounds.Center())
	settled(tt)
	until(t, posted, func() bool { tt.Frame(); return tt.HasText("USB Headphones") })
	settled(tt)
	saveHoverFrame(t, tt, "output-devices")
	if !tt.HasText("Studio Speakers") || a.volume != volume || a.volumeOpen.Peek() {
		t.Fatal("missing default or volume changed")
	}
}

// 本次操作先去重，预览不得改变选择范围或触发下载。
func TestExploreSelection(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	tracks[1].Unavailable = true
	tt := ui.NewTester(a.view, 1240, 800)
	settled(tt)
	clickDownloadUI(t, tt, T("Select"))
	clickDownloadUI(t, tt, T("Select All"))
	text := captureHint(t, tt, find(t, tt, Tf("%d selected", len(tracks))).Center(), "selection-summary")
	if !strings.Contains(text, Tf("Duplicates: %d · Unavailable: %d", 0, 1)) || len(a.selectedTracks(tracks)) != len(tracks) || len(a.downloads.pending) > 0 {
		t.Fatalf("selection changed or unavailable not counted: %s", text)
	}
}

// 从曲库拖到队尾和歌单只在松开时写入，移到空处取消后不留落点。
func TestExploreDrop(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	r, ok := tt.AccessByRole(ui.RoleGroup, tracks[5].Name)
	if !ok {
		t.Fatal("no source row")
	}
	from := ui.Point{X: r.Bounds.X + 130, Y: r.Bounds.Center().Y}
	queue := barButtonBounds(t, tt, T("Queue")).Center()
	playlist := barButtonBounds(t, tt, a.mine[1].Name).Center()
	tt.PressButton(from, 0, 1)
	tt.MoveTo(playlist)
	settled(tt)
	saveHoverFrame(t, tt, "drop-playlist")
	tt.MoveTo(queue)
	settled(tt)
	saveHoverFrame(t, tt, "drop-tail")
	if !tt.HasText(Tf("Drop at end · %d", 5)) || len(a.pl.Queue()) != 4 {
		t.Fatal("missing landing position or drag committed early")
	}
	tt.ReleaseButton(ui.Point{X: 600, Y: 665}, 0)
	settled(tt)
	if len(a.pl.Queue()) != 4 || tt.HasText(Tf("Drop at end · %d", 5)) {
		t.Fatal("canceled drag changed queue")
	}
	tt.Drag(from, queue)
	settled(tt)
	if q := a.pl.Queue(); len(q) != 5 || q[4].ID != tracks[5].ID || a.pl.Current().ID != tracks[0].ID {
		t.Fatalf("drop did not append exactly once: %d", len(q))
	}
}

// 待播抽屉中的落点跟随条目而非歌曲编号，松手只添加一份，不切换当前歌曲。
func TestExploreDropBetween(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	a.route = route{page: pageHome, src: a.id}
	tt := ui.NewTester(a.view, 1200, 780)
	settled(tt)
	tt.ClickAt(barButtonBounds(t, tt, T("Queue")).Center())
	settled(tt)
	from := barButtonBounds(t, tt, tracks[3].Name).Center()
	to := barButtonBounds(t, tt, tracks[1].Name).Center()
	tt.PressButton(from, 0, 1)
	tt.MoveTo(to)
	settled(tt)
	saveHoverFrame(t, tt, "drop-between")
	if !tt.HasText(Tf("Insert before · %d", 2)) || len(a.pl.Queue()) != 4 {
		t.Fatal("missing insertion marker or early queue change")
	}
	tt.ReleaseButton(to, 0)
	settled(tt)
	order, at := a.pl.PlayOrder()
	if len(order) != 5 || at != 0 || a.pl.Queue()[order[1]].ID != tracks[3].ID || a.pl.Queue()[order[2]].ID != tracks[1].ID {
		t.Fatalf("wrong order after drop: %v", order)
	}
}

// 调节延迟后同一窗口立即生效，不改变内容密度和播放队列。
func TestExploreDelay(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	a.settingsPage = "general"
	a.openSettings()
	tt := ui.NewTester(a.view, 880, 620)
	settled(tt)
	for _, slow := range []bool{true, false} {
		label := T("Fast · 160 ms")
		if slow {
			label = T("Slow · 560 ms")
		}
		clickShortcut(t, tt, label)
		settled(tt)
		if slow {
			saveHoverFrame(t, tt, "delay-settings")
		}
		tt.MoveTo(barButtonBounds(t, tt, T("Next")).Center())
		tt.Advance(220 * time.Millisecond)
		if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); ok == slow {
			t.Fatalf("delay not applied; slow=%v", slow)
		}
		settled(tt)
		if !tt.HasText(tracks[1].Name) || a.settings.HintDensity != "" || a.pl.Current().ID != tracks[0].ID {
			t.Fatal("delay changed preview data or playback")
		}
		tt.MoveTo(ui.Point{X: 2, Y: 2})
		settled(tt)
	}
}

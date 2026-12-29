package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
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
	artists := []music.Artist{{Name: "Polar"}, {Name: "Mira"}}
	tracks[0].Artists, tracks[1].Artists = artists, []music.Artist{artists[1], artists[0]}
	a.albums[tracks[0].Album.ID] = &albumData{album: &music.AlbumPage{Album: tracks[0].Album, Tracks: tracks[:3]}}
	if songs := a.collaborations(a.library, &tracks[0]); len(songs) != 1 || songs[0].ID != tracks[1].ID {
		t.Fatalf("wrong collaborations: %+v", songs)
	}
	tt := ui.NewTester(a.view, 1200, 760)
	settled(tt)
	text := captureHint(t, tt, barButtonBounds(t, tt, T("Open Now Playing")).Center(), "listening-memory")
	if !strings.Contains(text, "2024-02-08") || !strings.Contains(text, pluralPlays(2)) {
		t.Fatalf("no listening summary: %s", text)
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	point := barButtonBounds(t, tt, tracks[0].Album.Name).Center()
	text = captureHint(t, tt, point, "album-progress")
	if !strings.Contains(text, "1 / 3") || a.route.page != pagePlaylist {
		t.Fatal("album mixed sources or navigated")
	}
	a.clearPlayStats()
	if a.listenTotals != nil {
		t.Fatal("cleared plays remained in previews")
	}
}

// 歌单交并比按唯一歌曲计算，缺页、异源和未完成刷新都不冒充完整集合。
func TestExploreOverlap(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	pl := a.playlists["10"]
	pl.TrackCount = len(pl.Tracks)
	other := &music.Playlist{ID: "11", Name: a.mine[1].Name, TrackCount: 5, Tracks: []music.Track{tracks[0], tracks[1], tracks[2], tracks[3], tracks[3]}}
	a.playlists[other.ID] = other
	if name, n, total := playlistOverlap(a.library, pl); name != other.Name || n != 4 || total != 8 {
		t.Fatalf("wrong overlap %q %d/%d", name, n, total)
	}
	tt := ui.NewTester(a.view, 1160, 750)
	settled(tt)
	row := barButtonBounds(t, tt, pl.Name)
	text := captureHint(t, tt, ui.Point{X: row.X + 20, Y: row.Center().Y}, "playlist-stack")
	if !strings.Contains(text, "50%") {
		t.Fatalf("missing comparison: %s", text)
	}
	other.TrackCount++
	if _, n, _ := playlistOverlap(a.library, pl); n != 0 {
		t.Fatal("incomplete list counted")
	}
	other.TrackCount--
	other.Tracks[1].Source = "other"
	if _, n, _ := playlistOverlap(a.library, pl); n != 0 {
		t.Fatal("cross-source id counted")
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

// 以临时空缓存验证悬停不启动补流或缓存写入。
func TestExploreMissingCache(t *testing.T) {
	a, _ := extraHintPlayer(t)
	posted := posts(a)
	a.pl.Cache = player.NewCache(t.TempDir(), 8<<20)
	tt := ui.NewTester(a.view, 1080, 720)
	settled(tt)
	tt.MoveTo(barButtonBounds(t, tt, T("Open Now Playing")).Center())
	settled(tt)
	until(t, posted, func() bool { tt.Frame(); return tt.HasText(T("No complete cache at this quality")) })
	if a.pl.Cache.Size() != 0 || a.nowPlaying.Peek() {
		t.Fatal("cache hover wrote data or started playback")
	}
	saveHoverFrame(t, tt, "empty-cache")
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

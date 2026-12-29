package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 不按接口返回的顺序猜相邻作品，滑出唱片不能改变卡片命中框或拦截打开。
func TestMotionHintSleeve(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	albums := []music.Album{tracks[0].Album, tracks[1].Album, tracks[2].Album}
	albums[0].Name, albums[0].Released = "North Sea", "2025-03-12"
	albums[1].Name, albums[1].Released = "Harbor Lights", "2026-04-17"
	albums[2].Name, albums[2].Released = "Shoreline", "2023-09-08"
	before, after := albumNeighbors(albums[0], albums)
	if before != &albums[2] || after != &albums[1] {
		t.Fatal("artist albums not ordered by date")
	}
	a.artists["1"] = &artistData{page: &music.ArtistPage{Artist: tracks[0].Artists[0], Albums: albums}, tab: artistAlbums}
	a.albums[albums[0].ID] = &albumData{album: &music.AlbumPage{Album: albums[0], Tracks: tracks[:3]}}
	a.route = route{page: pageArtist, id: "1", src: a.id}
	tt := ui.NewTester(a.view, 1180, 800)
	settled(tt)
	r := barButtonBounds(t, tt, albums[0].Name)
	point := ui.Point{X: r.X + r.W*.72, Y: r.Y + r.W*.32}
	captureHint(t, tt, point, "artist-timeline")
	if barButtonBounds(t, tt, albums[0].Name) != r || a.route.page != pageArtist {
		t.Fatal("hover moved or opened the album")
	}
	tt.MoveTo(ui.Point{X: 6, Y: 6})
	tt.Advance(90 * time.Millisecond)
	saveHoverFrame(t, tt, "sleeve-return")
	settled(tt)
	tt.ClickAt(point)
	if a.route.page != pageAlbum || a.route.id != albums[0].ID {
		t.Fatal("tilted artwork intercepted click")
	}
}

// 选词制卡使用收藏快照，排序不改变勾选顺序，也不创建正式分享任务。
func TestMotionHintSavedCard(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	posted := posts(a)
	tr := tracks[0]
	load := a.art.hold(sized(tr.Album.ImageURL, 400))
	load.once.Do(func() { load.img = coverImage(lightPalette.accent, darkPalette.accent) })
	picks := []*savedLyric{
		{Track: tr, At: 8 * time.Second, Listener: a.listener(), Text: "沿着海岸向北"},
		{Track: tr, At: 2 * time.Second, Listener: a.listener(), Text: "小城灯火"},
	}
	d := a.savedLyricsDraft(picks)
	if d == nil || len(d.lines) != 2 || d.lines[0].Text != picks[1].Text || picks[0].At != 8*time.Second {
		t.Fatal("wrong card selection or mutated saved lines")
	}
	a.book.items = picks
	a.open(route{page: pageLyricBook, src: a.id})
	tt := ui.NewTester(a.view, 1080, 720)
	settled(tt)
	for _, pick := range picks {
		if err := tt.Click(Tf("Select line: %s", pick.Text)); err != nil {
			t.Fatal(err)
		}
		settled(tt)
	}
	tt.MoveTo(barButtonBounds(t, tt, Tf("Make card (%d)", 2)).Center())
	settled(tt)
	until(t, posted, func() bool { tt.Frame(); _, ok := tt.Find(T("Card Preview")); return ok })
	settled(tt)
	saveHoverFrame(t, tt, "chosen-lines")
	if a.sharing != nil || a.quickShare != nil || len(a.backgroundTasks) != 0 {
		t.Fatal("preview entered the share workflow")
	}
}

// 预览只读取已经排好的随机顺序，反复悬停也不能再抽一次。
func TestMotionHintShuffle(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	a.pl.Cue(tracks)
	a.pl.ToggleShuffle()
	order, at := a.pl.PlayOrder()
	before := slices.Clone(order)
	a.route = route{page: pageHome, src: a.id}
	tt := ui.NewTester(a.view, 1060, 680)
	settled(tt)
	captureHint(t, tt, barButtonBounds(t, tt, T("Shuffle")).Center(), "shuffle-order")
	for _, index := range before[at+1 : at+4] {
		if !tt.HasText(tracks[index].Name) {
			t.Fatalf("missing shuffled track %d", index)
		}
	}
	after, pos := a.pl.PlayOrder()
	if pos != at || !slices.Equal(before, after) {
		t.Fatal("hover rerolled the queue")
	}
}

// 跨曲到期要用真实倍速和插队顺序，待播时长缺失时不冒充确定结果。
func TestMotionHintSleep(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	a.settings.CrossfadeEnabled, a.settings.AutoMixEnabled = false, false
	now := time.Date(2026, 10, 8, 22, 10, 0, 0, time.Local)
	a.now = func() time.Time { return now }
	a.sleep.active, a.sleep.deadline = true, now.Add(2*time.Minute)
	tr, end := a.sleepForecast()
	if tr == nil || tr.ID != tracks[1].ID || end != 234*time.Second {
		t.Fatalf("unexpected timer target: %+v after %v", tr, end)
	}
	tt := ui.NewTester(a.view, 1080, 680)
	settled(tt)
	clickShortcut(t, tt, T("More playback options"))
	settled(tt)
	text := captureHint(t, tt, barButtonBounds(t, tt, T("Sleep Timer")).Center(), "sleep-target")
	if !strings.Contains(text, Tf("Expected at timer: %s", tr.Name)) || a.sleep.open.Peek() {
		t.Fatal("wrong timer prediction or timer opened")
	}
	a.pl.PlayNext(music.Track{Source: a.id, ID: "no-duration"})
	if tr, _ := a.sleepForecast(); tr != nil {
		t.Fatal("guessed across a missing duration")
	}
}

// 只统计选中且需要下载的音频，同档位可用真实大小，换档后必须改用标明的估算。
func TestMotionHintSpace(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	posted := posts(a)
	a.settings.DownloadDirectory = t.TempDir()
	a.settings.DownloadQuality = "high"
	a.pl.SetStream(&music.Stream{Quality: "high", Size: 7 << 20})
	items := []downloadPromptItem{{track: tracks[0], included: true}, {track: tracks[1]}, {included: true}}
	if n, rate, missing := a.downloadEstimate(items, "", "high"); n != 7<<20 || rate != 0 || missing != 1 {
		t.Fatalf("wrong byte count %v, %d, %d", n, rate, missing)
	}
	if n, rate, _ := a.downloadEstimate(items, "", "standard"); n != 2880000 || rate != 128 {
		t.Fatal("reused an unrelated quality")
	}
	tt := ui.NewTester(a.view, 1090, 730)
	settled(tt)
	tt.MoveTo(barButtonBounds(t, tt, T("Batch Download")).Center())
	settled(tt)
	if _, ok := diskAvailable(a.downloadFolder()); ok {
		until(t, posted, func() bool { tt.Frame(); return strings.Contains(strings.Join(tt.Texts(), " "), "GiB") })
	}
	settled(tt)
	saveHoverFrame(t, tt, "space")
	if len(a.downloads.pending) > 0 || a.downloads.active != nil || !strings.Contains(strings.Join(tt.Texts(), " "), "320 kbps") {
		t.Fatal("download started or estimate missing")
	}
}

// 部分重复的批量选择必须保留可添加状态，并只报告已确认的重合项。
func TestMotionHintMembership(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	pl := a.mine[1]
	a.setMember(pl.ID, tracks[0].ID, true)
	a.openPlaylistPick(a.library, "", tracks[:3]...)
	tt := ui.NewTester(a.view, 1080, 700)
	settled(tt)
	text := captureHint(t, tt, barButtonBounds(t, tt, pl.Name).Center(), "overlap")
	if !strings.Contains(text, "1 / 3") || !a.playlistPick.open.Peek() || playlistHasTracks(a.library, pl, tracks[:3]) {
		t.Fatalf("incorrect overlap or picker changed: %s", text)
	}
}

// 联搜对照排除失效账号，不能把同名不同歌手的质量算进来。
func TestMotionHintOtherSource(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	_, lib := addOther(a)
	other := tracks[0]
	other.Name = "Northern Lights (Remastered)"
	other.Source, other.Duration, other.Qualities = lib.id, 245000, []string{"standard"}
	g := &crossGroup{lib: lib, epoch: lib.pageEpoch, res: music.SearchResult{Tracks: []music.Track{other}}}
	a.settings.SearchAll = true
	a.route = route{page: pageSearch, src: a.id, query: "North", kind: music.SearchTracks}
	a.cross = &crossSearch{query: a.route.query, kind: music.SearchTracks, epoch: a.crossEpoch, groups: []*crossGroup{g}}
	tt := ui.NewTester(func() {
		button := ui.ButtonBase().Label("track").Style(s.Width(200), s.Height(40))
		a.trackHint(button, &tracks[0], false)
	}, 530, 400)
	settled(tt)
	point := ui.Point{X: 50, Y: 20}
	text := captureHint(t, tt, point, "cross-quality")
	if !strings.Contains(text, "4:05") || !strings.Contains(text, "Remastered") || !strings.Contains(text, lib.name()) {
		t.Fatalf("missing other source: %s", text)
	}
	tt.MoveTo(ui.Point{X: 490, Y: 380})
	lib.pageEpoch++
	settled(tt)
	if strings.Contains(captureHint(t, tt, point, "cross-expired"), "4:05") {
		t.Fatal("showed previous account results")
	}
}

// 快速穿过相邻操作时收起详情，停稳恢复；真实滚动也应隐藏指针下的预览。
func TestMotionHintRestAndScroll(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	a.route = route{page: pageHome, src: a.id}
	for i := range 20 {
		id := string(rune('A' + i))
		a.mine = append(a.mine, music.Playlist{ID: id, Name: id, Mine: true})
	}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	pos := barButtonBounds(t, tt, T("Next")).Center()
	captureHint(t, tt, pos, "intent-before")
	tt.MoveTo(ui.Point{X: pos.X - 12, Y: pos.Y})
	// MoveTo 自带一帧（16ms），两次移动之间不再额外推进时钟。
	tt.MoveTo(pos)
	tt.Frame()
	if !a.intent.busy.Peek() || tt.HasText(tracks[1].Name) {
		t.Fatalf("fast motion: busy=%v point=%v delta=%v target=%v visible=%v", a.intent.busy.Peek(), a.intent.point, a.intent.delta, pos, tt.HasText(tracks[1].Name))
	}
	settled(tt)
	if a.intent.busy.Peek() || !tt.HasText(tracks[1].Name) {
		t.Fatal("stayed hidden after resting")
	}
	tt.Scroll(ui.Point{X: 100, Y: 330}, 0, 110)
	tt.Advance(45 * time.Millisecond)
	tt.Frame()
	if !a.intent.busy.Peek() {
		t.Fatal("scroll did not suspend hover")
	}
	settled(tt)
	if a.intent.busy.Peek() || a.pl.Current().ID != tracks[0].ID {
		t.Fatal("scroll changed playback or left hints suspended")
	}
}

// 预览避开指针前进方向，窄窗没有可用空间时不强行移出边界。
func TestMotionHintClearPath(t *testing.T) {
	h := hintIntent{point: ui.Point{X: 440, Y: 160}, delta: ui.Point{Y: 6}}
	r := ui.Rect{X: 300, Y: 180, W: 260, H: 100}
	if moved := h.clearPath(r, 900, h.at); moved.X < 450 || moved.X+moved.W > 900 {
		t.Fatalf("still on pointer path: %+v", moved)
	}
	if moved := h.clearPath(r, 900, h.at.Add(time.Second)); moved != r {
		t.Fatal("stale motion still displaced preview")
	}
}

// 精简模式不创建详情，丰富模式直接给出五首；切换设置不改变待播顺序。
func TestMotionHintDensity(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	a.pl.Cue(tracks)
	a.route = route{page: pageHome, src: a.id}
	a.settings.HintDensity = "compact"
	tt := ui.NewTester(a.view, 1120, 760)
	settled(tt)
	point := barButtonBounds(t, tt, T("Queue")).Center()
	captureHint(t, tt, point, "compact")
	if tt.HasText(tracks[2].Name) || a.queueOpen.Peek() {
		t.Fatal("compact mode mounted queue details")
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	a.settingsPage = "general"
	a.openSettings()
	settled(tt)
	if err := tt.Click(T("Rich preview")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	saveHoverFrame(t, tt, "density-settings")
	if a.settings.HintDensity != "rich" {
		t.Fatal("density setting was not applied")
	}
	point = barButtonBounds(t, tt, T("Queue")).Center()
	captureHint(t, tt, point, "rich-queue")
	if !tt.HasText(tracks[5].Name) || tt.HasText(tracks[6].Name) || a.pl.Current().ID != tracks[0].ID {
		t.Fatal("wrong rich queue depth or playback changed")
	}
}

// 长曲名在原锚点停留后展开，底栏封面与标题不能跟着移动。
func TestMotionHintLongTitle(t *testing.T) {
	a, tracks := extraHintPlayer(t)
	tracks[0].Name = "A Long Way North — The Last Ferry from the Harbor to the Lights of the Sleeping City · Session at Dawn"
	a.pl.Cue(tracks)
	a.route = route{page: pageHome, src: a.id}
	tt := ui.NewTester(a.view, 1120, 740)
	settled(tt)
	cover := barButtonBounds(t, tt, T("Open Now Playing"))
	tt.MoveTo(cover.Center())
	tt.Advance(580 * time.Millisecond)
	tt.Frame()
	short, ok := tt.AccessByRole(ui.RoleTooltip, "")
	if !ok {
		t.Fatal("missing cover preview")
	}
	settled(tt)
	full, ok := tt.AccessByRole(ui.RoleTooltip, "")
	if !ok || full.Bounds.H <= short.Bounds.H || cover != barButtonBounds(t, tt, T("Open Now Playing")) {
		t.Fatalf("preview did not expand in place: %v -> %v", short.Bounds, full.Bounds)
	}
	saveHoverFrame(t, tt, "long-cover")
}

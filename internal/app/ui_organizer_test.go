package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

const organizeResponse = `{"title":"蓝色时刻","description":"从轻柔的吉他到傍晚的鼓点。","groups":[{"name":"傍晚散步","reason":"清亮的人声和轻快的吉他，适合步行时听。","songs":[1,3]},{"name":"现场录音","reason":"现场版的鼓点和观众声比其余两首突出。","outlier":true,"songs":[2]}],"order":[3,1,2]}`

func organizerTestApp(t *testing.T) (*app, *ui.Tester, chan func(), chan string) {
	t.Helper()
	a, ch, req := discoveryTestApp(t, organizeResponse)
	a.account = &music.Account{ID: "1"}
	a.mine = []music.Playlist{{ID: "10", Name: "下班路上", Mine: true}, {ID: "11", Name: "睡前", Mine: true}}
	pl := a.mine[0]
	pl.Tracks = []music.Track{song("a", "长街", "小满"), song("b", "长街 (Live)", "小满"), song("c", "云的影子", "蓝岸")}
	pl.Tracks[0].URL = "https://private.invalid"
	a.playlists[pl.ID] = &pl
	a.route = route{page: pagePlaylist, src: a.id, id: pl.ID}
	a.pl.Cue([]music.Track{song("current", "正在播放")})
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if err := tt.RightClick(pl.Name); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, T("Organize with AI…")); err != nil {
		t.Fatalf("%v: %q", err, menuItems(tt))
	}
	settled(tt)
	if len(req) != 0 || !a.organizer.open.Peek() {
		t.Fatal("local check must not contact the model")
	}
	return a, tt, ch, req
}

func previewOrganization(t *testing.T, a *app, tt *ui.Tester, ch chan func()) {
	t.Helper()
	clickShare(t, tt, T("Preview AI plan"))
	until(t, ch, func() bool { return a.organizer.request == nil })
	settled(tt)
	if a.organizer.plan == nil {
		t.Fatalf("preview missing: %s", a.organizer.notice)
	}
}

// 同一音源的相同 ID 才是重复，另一个歌手或不同版本不可当成同一首。
func TestOrganizerVersions(t *testing.T) {
	first := song("a", "Paper", "Band")
	pairs := playlistPairs([]music.Track{first, first, song("b", "Paper (Live)", "Band"), song("c", "Paper", "Another")})
	if len(pairs) != 2 || pairs[0] != (songPair{0, 1, true}) || pairs[1] != (songPair{0, 2, false}) {
		t.Fatalf("pairs: %+v", pairs)
	}
}

// 预览不操作队列；确认后只追加指定的顺序，不重排源歌单。
func TestOrganizerQueue(t *testing.T) {
	a, tt, ch, req := organizerTestApp(t)
	previewOrganization(t, a, tt, ch)
	if input := wait(t, req, "AI plan"); !strings.HasPrefix(input, "sort:") || strings.Contains(input, "private.invalid") || !strings.Contains(input, "长街") {
		t.Fatalf("sent %q", input)
	}
	clickShare(t, tt, T("Play order"))
	settled(tt)
	if len(a.pl.Queue()) != 1 {
		t.Fatal("preview changed queue")
	}
	clickShare(t, tt, T("Append in this order"))
	q := a.pl.Queue()
	if len(q) != 4 || q[0].ID != "current" || q[1].ID != "c" || q[2].ID != "a" || q[3].ID != "b" || a.playlists["10"].Tracks[0].ID != "a" {
		t.Fatalf("queue: %+v", q)
	}
}

// 分组勾选后只把选中的歌曲写到确认的歌单，不能改动原列表。
func TestOrganizerSelection(t *testing.T) {
	a, tt, ch, _ := organizerTestApp(t)
	a.playlists["11"] = &music.Playlist{ID: "11", Mine: true}
	writes := make(chan string, 3)
	fake(a).addTo = func(id string, ids []string) error { writes <- id + ":" + ids[0]; return nil }
	previewOrganization(t, a, tt, ch)
	clickShare(t, tt, Tf("Select song %d: %s", 1, "长街"))
	settled(tt)
	clickShare(t, tt, Tf("Add selection from %s", "傍晚散步"))
	settled(tt)
	if len(writes) != 0 || len(a.playlistPick.tracks) != 1 || a.playlistPick.tracks[0].ID != "c" {
		t.Fatalf("selection: %+v", a.playlistPick.tracks)
	}
	clickShare(t, tt, "睡前")
	if write := wait(t, writes, "playlist write"); write != "11:c" {
		t.Fatal(write)
	}
}

// 确认新建分组后应按预览顺序加入所选歌曲，不移动原歌单。
func TestOrganizerCreateGroup(t *testing.T) {
	a, tt, ch, _ := organizerTestApp(t)
	created := make(chan string, 1)
	writes := make(chan string, 3)
	fake(a).create = func(name string) (*music.Playlist, error) {
		created <- name
		return &music.Playlist{ID: "new", Name: name}, nil
	}
	fake(a).addTo = func(id string, ids []string) error {
		writes <- id + ":" + ids[0]
		return nil
	}
	previewOrganization(t, a, tt, ch)
	clickShare(t, tt, Tf("Add selection from %s", "傍晚散步"))
	settled(tt)
	clickShare(t, tt, T("New Playlist…"))
	settled(tt)
	if len(created) != 0 || len(writes) != 0 {
		t.Fatal("split applied before confirmation")
	}
	clickShare(t, tt, Tf("Create and add %s", i18n.Songs(2)))
	until(t, ch, func() bool { return a.route.id == "new" && !a.playlistBatchBusy })
	if wait(t, created, "new playlist") != "傍晚散步" || len(writes) != 2 || <-writes != "new:a" || <-writes != "new:c" || len(a.playlists["10"].Tracks) != 3 {
		t.Fatal("wrong split")
	}
}

// 部分成功后，重试只补失败的一首，不把已成功的歌曲再次写入。
func TestOrganizerRetry(t *testing.T) {
	a, tt, ch, _ := organizerTestApp(t)
	mine := a.mine
	fake(a).playlists = func() ([]music.Playlist, error) { return mine, nil }
	var writes []string
	fake(a).addTo = func(pid string, ids []string) error {
		writes = append(writes, pid+":"+ids[0])
		if len(writes) == 2 {
			return music.ErrUnsupported
		}
		return nil
	}
	previewOrganization(t, a, tt, ch)
	clickShare(t, tt, Tf("Add selection from %s", "傍晚散步"))
	settled(tt)
	clickShare(t, tt, "睡前")
	until(t, ch, func() bool { return !a.playlistBatchBusy })
	settled(tt)
	clickShare(t, tt, T("Retry failed songs"))
	until(t, ch, func() bool { return !a.playlistBatchBusy })
	if strings.Join(writes, ",") != "11:a,11:c,11:c" {
		t.Fatalf("retried %v", writes)
	}
}

// 返回同一个歌单可继续拆分其他组，歌单顺序改变后必须重新预览。
func TestOrganizerResume(t *testing.T) {
	a, tt, ch, requests := organizerTestApp(t)
	previewOrganization(t, a, tt, ch)
	pl := a.playlists["10"]
	a.organizer.open.Set(false)
	settled(tt)
	a.openOrganizer(pl)
	settled(tt)
	if a.organizer.plan == nil || len(requests) != 1 {
		t.Fatal("reopened the same playlist without its existing plan")
	}
	pl.Tracks[0], pl.Tracks[1] = pl.Tracks[1], pl.Tracks[0]
	a.openOrganizer(pl)
	if a.organizer.plan != nil {
		t.Fatal("reused a plan after track order changed")
	}
}

// 换账号后即使新账号有同名歌单，已展开的分组也不能继续新建或批量写入。
func TestOrganizerSplitGuard(t *testing.T) {
	a, tt, ch, _ := organizerTestApp(t)
	previewOrganization(t, a, tt, ch)
	clickShare(t, tt, Tf("Add selection from %s", "傍晚散步"))
	settled(tt)
	clickShare(t, tt, T("New Playlist…"))
	settled(tt)
	if len(a.naming.batch) != 2 || a.naming.name != "傍晚散步" {
		t.Fatal("split preview missing")
	}
	a.account = &music.Account{ID: "2"}
	a.submitName()
	if a.naming.busy.Peek() || a.naming.open.Peek() {
		t.Fatal("stale confirmation accepted")
	}
}

// 大歌单每次只发当前批，序号映射回该批，切回上一批后作废。
func TestOrganizerBatch(t *testing.T) {
	a, tt, ch, req := organizerTestApp(t)
	d := &a.organizer
	d.open.Set(false)
	settled(tt)
	pl := a.playlists["10"]
	first := make([]music.Track, 60)
	for i := range first {
		first[i] = song("first", "private")
	}
	pl.Tracks = append(first, pl.Tracks...)
	a.openOrganizer(pl)
	settled(tt)
	clickShare(t, tt, T("Next batch"))
	settled(tt)
	previewOrganization(t, a, tt, ch)
	if input := wait(t, req, "batch"); strings.Contains(input, "private") || !strings.Contains(input, "长街") {
		t.Fatalf("wrong batch: %s", input)
	}
	if songs := d.selectedSongs(d.plan.Groups[0].Songs); len(songs) != 2 || songs[0].ID != "a" || songs[1].ID != "c" {
		t.Fatalf("wrong songs: %+v", songs)
	}
	clickShare(t, tt, T("Previous batch"))
	if d.plan != nil || d.start != 0 {
		t.Fatal("previous batch kept stale plan")
	}
}

// 对照小窗口中重复歌曲、分组理由、顺序与改名确认入口的布局。
func TestOrganizerFrames(t *testing.T) {
	dir := framesDir(t)
	old := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(old)
	a, tt, ch, _ := organizerTestApp(t)
	saveFrame(t, dir, "versions.png", tt.Image())
	previewOrganization(t, a, tt, ch)
	saveFrame(t, dir, "groups.png", tt.Image())
	i18n.SetLanguage(i18n.English)
	en, compact, posts, _ := organizerTestApp(t)
	previewOrganization(t, en, compact, posts)
	saveFrame(t, dir, "groups-en.png", compact.Image())
	i18n.SetLanguage(i18n.Chinese)
	for i, label := range []string{T("Play order"), T("Playlist info")} {
		clickShare(t, tt, label)
		settled(tt)
		saveFrame(t, dir, []string{"order.png", "description.png"}[i], tt.Image())
	}
}

package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// roamSong 是一首聚合漫游测试要混排的歌。
func roamSong(id, src, name string) music.Track {
	return music.Track{ID: id, Source: src, Name: name, Artists: []music.Artist{{Name: "Band"}}, Duration: 200000}
}

// 混排按固定来源顺序和权重交错：每轮按每条轨道的配额取，配额到了就轮到下一条。
func TestRoamMixInterleavesByWeight(t *testing.T) {
	a := newTestApp()
	wave := addFake(a, newFakeSource("wave"))
	mine := roamPick{a.library, "fm"}
	theirs := roamPick{wave, "suixin"}
	a.roam = roamState{
		weights: map[string]int{mine.key(): 1, theirs.key(): 2},
		buf: map[string][]music.Track{
			mine.key(): {roamSong("f1", "fake", "F One"), roamSong("f2", "fake", "F Two")},
			theirs.key(): {roamSong("w1", "wave", "W One"), roamSong("w2", "wave", "W Two"),
				roamSong("w3", "wave", "W Three"), roamSong("w4", "wave", "W Four")},
		},
	}
	var names []string
	for _, tr := range a.roamMix([]roamPick{mine, theirs}) {
		names = append(names, tr.Name)
	}
	want := []string{"F One", "W One", "W Two", "F Two", "W Three", "W Four"}
	if len(names) != len(want) {
		t.Fatalf("mixed %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("mixed %v, want %v", names, want)
		}
	}
}

// 混排按设置的首数取歌：默认 8，可选 16 / 24 / 40。
func TestRoamMixUsesBatchSetting(t *testing.T) {
	a := newTestApp()
	pick := roamPick{a.library, "fm"}
	mix := func(batch int) int {
		a.settings.RoamBatch = batch
		buf := make([]music.Track, 60)
		for i := range buf {
			buf[i] = roamSong(fmt.Sprintf("s%d", i), "fake", fmt.Sprintf("S%02d", i))
		}
		a.roam = roamState{weights: map[string]int{pick.key(): 1}, buf: map[string][]music.Track{pick.key(): buf}}
		return len(a.roamMix([]roamPick{pick}))
	}
	for _, c := range []struct{ set, want int }{{0, 8}, {8, 8}, {16, 16}, {24, 24}, {40, 40}, {17, 8}} {
		if got := mix(c.set); got != c.want {
			t.Errorf("RoamBatch %d mixed %d songs, want %d", c.set, got, c.want)
		}
	}
}

// 刷新漫游只替换待播的漫游推荐：当前歌和手动插队留下，旧推荐换掉。
func TestRefreshRoamReplacesPendingOnly(t *testing.T) {
	a := newTestApp()
	var fresh []music.Track
	for i := range 16 {
		fresh = append(fresh, roamSong(fmt.Sprintf("n%d", i), "fake", fmt.Sprintf("N%02d", i)))
	}
	fake(a).stationNext = func(string) ([]music.Track, error) { return fresh, nil }
	tracks := []music.Track{
		roamSong("a", "fake", "A"), roamSong("b", "fake", "B"),
		roamSong("c", "fake", "C"), roamSong("d", "fake", "D"),
	}
	a.pl.PlayRadio(roamRadioName(), tracks, func(got func([]music.Track)) { got(nil) })
	a.pl.PlayNext(roamSong("manual", "fake", "Manual"))
	a.roam.picks = map[string][]string{"fake": {"fm"}}
	a.roam.weights = map[string]int{roamLane("fake", "fm"): 1}
	a.settings.RoamBatch = 16
	ch := posts(a)
	a.refreshRoam()
	until(t, ch, func() bool { return len(a.pl.Queue()) == 18 })

	if a.pl.Current().ID != "a" {
		t.Fatalf("refreshing interrupted the song playing: %s", a.pl.Current().ID)
	}
	if a.pl.Queue()[1].ID != "manual" {
		t.Fatalf("the hand-queued entry moved or went: %v", a.pl.Queue())
	}
	seen := map[string]bool{}
	for _, tr := range a.pl.Queue() {
		seen[tr.ID] = true
	}
	for _, old := range []string{"b", "c", "d"} {
		if seen[old] {
			t.Errorf("the old recommendation %s was kept", old)
		}
	}
	for i := range 16 {
		if id := fmt.Sprintf("n%d", i); !seen[id] {
			t.Errorf("the refreshed recommendation %s is missing", id)
		}
	}
}

// 一条轨道取推荐失败，不挡住其他轨道，失败只记在它自己身上。
func TestRoamKeepsPlayingWhenOneSourceFails(t *testing.T) {
	a := newTestApp()
	wave := addFake(a, newFakeSource("wave"))
	fake(a).stationNext = func(string) ([]music.Track, error) {
		return []music.Track{song("f1", "F One", "Band")}, nil
	}
	wave.src.(*fakeSource).stationNext = func(string) ([]music.Track, error) {
		return nil, errors.New("the source did not answer")
	}
	a.roam = roamState{
		picks:   map[string][]string{"fake": {"fm"}, "wave": {"suixin"}},
		weights: map[string]int{roamLane("fake", "fm"): 1, roamLane("wave", "suixin"): 1},
	}
	ch := posts(a)
	a.startRoam()
	// 两条轨道各自回包，等到工作轨道起播、失败轨道也记下错误为止。
	until(t, ch, func() bool { return a.roamLive() && a.roam.errs[roamLane("wave", "suixin")] != "" })

	if len(a.pl.Queue()) != 1 || a.pl.Queue()[0].Name != "F One" {
		t.Fatalf("queue = %v, want only the working source's song", a.pl.Queue())
	}
	if a.roam.errs[roamLane("fake", "fm")] != "" {
		t.Fatalf("the working source was marked failed: %q", a.roam.errs[roamLane("fake", "fm")])
	}
}

// 一个来源只有部分站点失败时不进顶部汇总，只有全失败才算这个来源失败。
func TestRoamErrorNoteOnlyWhenTheWholeSourceFails(t *testing.T) {
	a := newTestApp()
	wave := addFake(a, newFakeSource("wave"))
	a.roam = roamState{
		picks: map[string][]string{"fake": {"fm", "heart"}, "wave": {"suixin"}},
		errs: map[string]string{
			roamLane("fake", "fm"):      "推荐暂不可用",
			roamLane("wave", "suixin"): "登录已过期",
		},
	}
	if note := a.roamErrorNote(); note != wave.name()+"：登录已过期" {
		t.Fatalf("note = %q, want only the source that failed everywhere", note)
	}
	a.roam.errs[roamLane("fake", "heart")] = "推荐暂不可用"
	if note := a.roamErrorNote(); !strings.Contains(note, a.library.name()+"：") {
		t.Fatalf("note = %q, want the source whose stations all failed", note)
	}
}

// 重复的曲目跳过且不占配额：一条轨道跳过一首，还会从自己的缓冲里再补一首。
func TestRoamMixSkipsRepeats(t *testing.T) {
	a := newTestApp()
	pick := roamPick{a.library, "fm"}
	a.roam = roamState{
		weights: map[string]int{pick.key(): 1},
		buf: map[string][]music.Track{pick.key(): {
			roamSong("f1", "fake", "F One"), roamSong("f1", "fake", "F One"),
			roamSong("f2", "fake", "F Two"), roamSong("f3", "fake", "F Three"),
		}},
	}
	first := a.roamMix([]roamPick{pick})
	var names []string
	for _, tr := range first {
		names = append(names, tr.Name)
	}
	want := []string{"F One", "F Two", "F Three"}
	if len(names) != len(want) {
		t.Fatalf("mixed %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("mixed %v, want %v", names, want)
		}
	}

	// 已经入队过的歌不会再给一次。
	if again := a.roamMix([]roamPick{pick}); len(again) != 0 {
		t.Fatalf("mixed %d songs again, want none", len(again))
	}
}

// 旧配置每个来源只存一个站点和一份频率：读进来就变成一条轨道，不用手动迁移。
func TestRoamReadsOldSinglePickSettings(t *testing.T) {
	var old settings
	if err := json.Unmarshal([]byte(`{"roamPicks":{"fake":"fm"},"roamWeights":{"fake":2}}`), &old); err != nil {
		t.Fatal(err)
	}
	a := newTestApp()
	a.settings.RoamPicks = old.RoamPicks
	a.settings.RoamWeights = old.RoamWeights
	a.library.stations = []music.Station{{ID: "fm", Name: "Late Night"}, {ID: "heart", Name: "Dawn"}}
	a.ensureRoam()
	if got := a.roam.picks["fake"]; !slices.Equal(got, []string{"fm"}) {
		t.Fatalf("picks = %v, want the one station of the old settings", got)
	}
	if got := a.roam.weights[roamLane("fake", "fm")]; got != 2 {
		t.Fatalf("weight = %d, want the source's old 2", got)
	}
	if _, ok := a.roam.weights["fake"]; ok {
		t.Fatal("the source-wide weight was kept beside the station's")
	}
}

// 在来源弹层里勾站点、调频率要真的生效：多选后站点都进混排，频率按轨道记。
func TestRoamConfigPicksStations(t *testing.T) {
	a := newTestApp()
	a.route = route{page: pageRoam, src: "fake"}
	a.library.account = &music.Account{ID: "1", Name: "Me"}
	a.library.stations = []music.Station{{ID: "fm", Name: "Late Night"}, {ID: "heart", Name: "Dawn"}}
	lane := roamLane("fake", "fm")
	a.roam = roamState{
		picks:   map[string][]string{"fake": {"fm"}},
		weights: map[string]int{lane: 1},
	}
	ensureSignal(&a.roam.config).Set(true)
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)

	// 勾上第二个站点：两个都在混排里。
	if err := tt.Click("Dawn"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if !slices.Equal(a.roam.picks["fake"], []string{"fm", "heart"}) || !slices.Equal(a.settings.RoamPicks["fake"], []string{"fm", "heart"}) {
		t.Fatalf("picked %v and saved %v, want both stations", a.roam.picks["fake"], a.settings.RoamPicks["fake"])
	}
	// 再点一次取消它，回到只剩一个。
	if err := tt.Click("Dawn"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if !slices.Equal(a.roam.picks["fake"], []string{"fm"}) {
		t.Fatalf("picks = %v, want only the one left", a.roam.picks["fake"])
	}

	// 按站点选择频率，不依赖其他行当前的档位。
	if err := tt.Click(T("How often") + " · Late Night"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if err := tt.Click(roamWeightLabel(2)); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.roam.weights[lane] != 2 || a.settings.RoamWeights[lane] != 2 {
		t.Fatalf("weight %d and saved %d, want 2", a.roam.weights[lane], a.settings.RoamWeights[lane])
	}
	if texts := strings.Join(tt.Texts(), "\n"); !strings.Contains(texts, "（"+roamWeightLabel(2)+"）") {
		t.Fatalf("the page summary did not follow the pick: %q", texts)
	}

	// 更换批量和关闭来源立即保存，重新启用时只选第一站。
	if err := tt.Click(Tf("%d songs", 24)); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	enabled := T("Enabled") + " · " + a.library.name()
	if err := tt.Click(enabled); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.settings.RoamBatch != 24 || !a.settings.RoamClosed["fake"] || len(a.settings.RoamPicks["fake"]) != 0 {
		t.Fatal("refresh size or source switch was not saved")
	}
	if err := tt.Click(enabled); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.settings.RoamClosed["fake"] || !slices.Equal(a.settings.RoamPicks["fake"], []string{"fm"}) {
		t.Fatal("turning a source back on should choose its first station")
	}
}

package app

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// 只有这个包装实现可选接口，普通 fake 仍能验证旧来源的实际菜单。
type alternativesFake struct{ *fakeSource }

func (s alternativesFake) Alternatives(id string) ([]music.Track, error) {
	return s.alternativesFn(id)
}

// 灰显曲目可用菜单找其他版本，正常曲目和不支持的来源都不显示入口。
func TestAlternativesUnavailableMenu(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		unavailable, supports bool
	}{
		{"unavailable", true, true}, {"playable", false, true}, {"unsupported", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := editTestApp()
			ch := posts(a)
			track := &a.playlists["10"].Tracks[0]
			track.Unavailable = tc.unavailable
			queries := make(chan string, 1)
			if tc.supports {
				src := fake(a)
				src.alternativesFn = func(id string) ([]music.Track, error) {
					queries <- id
					return nil, nil
				}
				a.library.src = alternativesFake{src}
			}
			tt := ui.NewTester(a.view, 1200, 800)
			settled(tt)
			if err := tt.RightClick(track.Name); err != nil {
				t.Fatal(err)
			}
			err := chooseMenuItem(tt, T("Other versions"))
			if !tc.unavailable || !tc.supports {
				if err == nil || a.alternatives != nil {
					t.Fatal("这首歌不应显示其他版本操作")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := wait(t, queries, "灰显曲目的查询 ID"); got != track.ID {
				t.Fatalf("查询 ID 为 %q，应为 %q", got, track.ID)
			}
			until(t, ch, func() bool { return a.alternatives != nil && !a.alternatives.loading })
			if a.pl.Current() != nil {
				t.Fatal("仅打开列表就开始了播放")
			}
		})
	}
}

// 对真实取流失败的曲目选择第二个候选，队列只包含可播放的版本，并从所选项点播。
func TestAlternativesSelectReplacesQueue(t *testing.T) {
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(language)
	a := editTestApp()
	ch := posts(a)
	a.pl = player.New(a.post)
	a.pl.Source = a.sourceByID
	queries := make(chan string, 1)
	studio, live := song("studio", "一张相片（录音室版）", "林宥嘉"), song("live", "一张相片（现场版）", "林宥嘉")
	live.Album.Name = "不插电现场"
	unavailable := song("blocked", "不可播")
	unavailable.Unavailable = true
	original, oldNext := a.playlists["10"].Tracks[0], a.playlists["10"].Tracks[1]
	original.Source = "fake"
	a.pl.PlayTrack([]music.Track{original, oldNext}, 0)
	until(t, ch, func() bool { return a.pl.Err() != "" })
	tt := ui.NewTester(a.view, 1280, 800)
	settled(tt)
	if _, ok := tt.Find(T("Other versions")); ok {
		t.Fatal("普通来源在失败后显示了其他版本入口")
	}
	src := fake(a)
	src.alternativesFn = func(id string) ([]music.Track, error) {
		queries <- id
		return []music.Track{{}, unavailable, studio, live}, nil
	}
	a.library.src = alternativesFake{src}
	// 测试直接替换音源，与真实播放器的状态通知保持一致。
	a.syncPlayer()
	tt.Frame()
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, "alternatives-entry.png", tt.Image())
	}
	if err := tt.Click(T("Other versions")); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, queries, "失败曲目的查询 ID"); got != original.ID {
		t.Fatalf("查询 ID 为 %q，应为 %q", got, original.ID)
	}
	until(t, ch, func() bool { return a.alternatives != nil && !a.alternatives.loading })
	settled(tt)
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		saveFrame(t, dir, "alternatives.png", tt.Image())
	}
	requested := make(chan string, 1)
	src.stream = func(id, _ string) (*music.Stream, error) {
		requested <- id
		return nil, music.ErrUnavailable
	}
	if err := tt.Click(live.Name); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, requested, "所选版本的取流 ID"); got != live.ID {
		t.Fatalf("取流 ID 为 %q，应为 %q", got, live.ID)
	}
	until(t, ch, func() bool { return a.pl.Err() != "" })
	queue := a.pl.Queue()
	if len(queue) != 2 || queue[0].ID != studio.ID || queue[1].ID != live.ID || queue[1].Source != "fake" || a.pl.Current().ID != live.ID || a.alternatives != nil {
		t.Fatalf("点播没有替换队列或未选中现场版：queue=%v current=%v", queue, a.pl.Current())
	}
}

// 尚未开始取流的灰显曲目也能从播放条找版本，离开再返回原页面会使在途请求失效。
func TestAlternativesUnavailableCueAndNavigation(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	src := fake(a)
	src.alternativesFn = func(string) ([]music.Track, error) { return []music.Track{song("live", "现场版")}, nil }
	a.library.src = alternativesFake{src}
	original := a.playlists["10"].Tracks[0]
	original.Unavailable = true
	a.pl.Cue([]music.Track{original})
	tester := ui.NewTester(a.view, 1200, 800)
	settled(tester)
	if err := tester.Click(T("Other versions")); err != nil {
		t.Fatal(err)
	}
	d := a.alternatives
	apply := wait(t, ch, "灰显曲目候选")
	a.open(route{page: pageDownloads})
	a.back()
	apply()
	if a.alternatives != nil || len(d.tracks) != 0 || a.pl.Current().ID != original.ID {
		t.Fatal("返回原页面后仍接受了旧候选")
	}
}

// 即使切回同一来源的同一首歌，上一播放实例的回调仍不能写入或操作新队列。
func TestAlternativesDiscardLateResult(t *testing.T) {
	a := newTestApp()
	ch := posts(a)
	a.pl = player.New(func(func()) {})
	a.pl.Source = a.sourceByID
	src := fake(a)
	src.alternativesFn = func(string) ([]music.Track, error) {
		return []music.Track{song("live", "Original Live")}, nil
	}
	a.library.src = alternativesFake{src}
	original, next := song("a", "Original"), song("b", "Next")
	original.Source, next.Source = "fake", "fake"
	original.Unavailable = true
	a.pl.Cue([]music.Track{original})
	a.openAlternatives(a.pl.Current())
	d := a.alternatives
	apply := wait(t, ch, "可用版本回调")
	a.pl.PlayTrack([]music.Track{next, original}, 0)
	a.pl.JumpQueued(a.pl.QueueEntryID(1))
	apply() // 故意在重绘清理弹窗之前执行旧回调。
	if len(d.tracks) != 0 || a.pl.Current().ID != original.ID || len(a.pl.Queue()) != 2 {
		t.Fatalf("迟到回调改变了候选或当前队列：%v %v", d.tracks, a.pl.Queue())
	}
	tt := ui.NewTester(a.alternativesView, 800, 500)
	tt.Frame()
	if a.alternatives != nil {
		t.Fatal("切歌后仍能操作旧弹窗")
	}
}

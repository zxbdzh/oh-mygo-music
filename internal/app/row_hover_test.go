package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 未喜欢的心形等指针在行上停稳约 100ms 才出现：快扫三行不闪心形，停稳后淡入，
// 淡入途中点击立即生效；已喜欢的心形和键盘焦点下的心形不隐藏。
func TestRowHeartWaitsForThePointerToRest(t *testing.T) {
	a := newTestApp()
	post := posts(a)
	fake(a).like = func(string, bool) error { return nil }
	a.account = &music.Account{ID: "1"}
	tracks := []music.Track{song("1", "甲", "乙"), song("2", "丙", "丁"), song("3", "戊", "己")}
	playingMarkPage(a, tracks)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	rows := make([]ui.Rect, 0, len(tracks))
	for _, name := range []string{"甲", "丙", "戊"} {
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("没有 %s 这一行", name)
		}
		rows = append(rows, r)
	}
	mid := func(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2} }
	// 快扫：每行只停 30ms 就走，心形不该出现。
	for _, r := range rows {
		tt.MoveTo(mid(r))
		tt.Advance(30 * time.Millisecond)
	}
	if _, ok := tt.Find("Like"); ok {
		t.Fatal("快扫时心形出现了")
	}
	// 离开再回到第三行重新计时：只过一半时间还没有，再过 100ms 才有。
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	tt.MoveTo(mid(rows[2]))
	tt.Advance(rowRestTime / 2)
	if _, ok := tt.Find("Like"); ok {
		t.Fatal("指针还没停稳心形就出现了")
	}
	tt.Advance(rowRestTime)
	if _, ok := tt.Find("Like"); !ok {
		t.Fatal("停稳后心形没有出现")
	}
	// 淡入途中点击不用等动画。
	if err := tt.Click("Like"); err != nil {
		t.Fatal(err)
	}
	if !a.isLiked(&tracks[2]) {
		t.Fatal("淡入途中点击没有喜欢成功")
	}
	until(t, post, func() bool { return len(a.likeWrites) == 0 })
	tt.Frame()
	// 指针移开：已喜欢的心形还在，未喜欢的不再出现。
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	tt.Advance(time.Second)
	tt.Frame()
	if _, ok := tt.Find("Unlike"); !ok {
		t.Fatal("已喜欢的心形在指针移开后消失了")
	}
	if _, ok := tt.Find("Like"); ok {
		t.Fatal("指针移开后未喜欢的心形还在")
	}
	// 键盘焦点落在第二行：不经悬停也有心形。
	if err := tt.Focus("丙"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if _, ok := tt.Find("Like"); !ok {
		t.Fatal("键盘焦点下没有心形")
	}
}

// 悬停底色立即跟手：指针进到行上的这一帧就是满亮，移开才淡出。
func TestRowHoverBackgroundFollowsAtOnce(t *testing.T) {
	a := newTestApp()
	playingMarkPage(a, []music.Track{song("1", "甲", "乙")})
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	row, ok := tt.Find("甲")
	if !ok {
		t.Fatal("没有这一行")
	}
	scale := float32(tt.Image().Bounds().Dx()) / 1180
	x, y := int((row.X+4)*scale), int((row.Y+row.H/2)*scale)
	base := tt.Image().RGBAAt(x, y)
	tt.MoveTo(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	tt.Frame()
	atOnce := tt.Image().RGBAAt(x, y)
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	full := tt.Image().RGBAAt(x, y)
	if full == base {
		t.Fatal("悬停时行没有底色")
	}
	if atOnce != full {
		t.Fatal("悬停底色不是这一帧就满亮")
	}
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	tt.Frame()
	if tt.Image().RGBAAt(x, y) == base {
		t.Fatal("移开后底色没有淡出")
	}
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if tt.Image().RGBAAt(x, y) != base {
		t.Fatal("淡出结束后底色没有回到原样")
	}
}

// 指针刚进到行上就点行首：不等序号换成播放键的过渡，立即播放这一首，行的位置也不动。
func TestRowPlaysAtOnceUnderThePointer(t *testing.T) {
	a := newTestApp()
	tracks := []music.Track{song("1", "甲", "乙"), song("2", "丙", "丁")}
	playingMarkPage(a, tracks)
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	defer out.Close()
	a.pl.Attach(out)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	row, ok := tt.Find("丙")
	if !ok {
		t.Fatal("没有这一行")
	}
	lead := ui.Point{X: row.X + 12 + 13, Y: row.Y + row.H/2}
	tt.MoveTo(lead)
	tt.ClickAt(lead)
	tt.Frame()
	if cur := a.pl.Current(); cur == nil || cur.ID != "2" {
		t.Fatalf("点行首没有立即播放这一首：%v", cur)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if after, ok := tt.Find("丙"); !ok || after != row {
		t.Fatalf("播放键出现后行的位置变了：%v → %v", row, after)
	}
}

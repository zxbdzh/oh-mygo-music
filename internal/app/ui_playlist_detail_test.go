package app

import (
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 窄窗页头不能挤掉歌曲：880×580 下第五首仍在底栏上方，点它就开始播。
func TestPlaylistCompactKeepsFiveSongsOperable(t *testing.T) {
	a := editTestApp()
	var tracks []music.Track
	for i := range 8 {
		n := strconv.Itoa(i + 1)
		tracks = append(tracks, song(n, "第"+n+"首", "歌手"))
	}
	pl := a.playlists["10"]
	pl.Tracks, pl.TrackCount = tracks, len(tracks)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	row, ok := tt.AccessByRole(ui.RoleGroup, tracks[4].Name)
	if !ok || row.Offscreen || row.Bounds.Y+row.Bounds.H > 580-playerBarHeight {
		t.Fatalf("第五首被页头或底栏挡住：%+v", row.Bounds)
	}
	tt.ClickAt(row.Bounds.Center())
	if cur := a.pl.Current(); cur == nil || cur.ID != tracks[4].ID {
		t.Fatalf("点第五首没有播放：%v", cur)
	}
}

// 窄窗展开查找栏就地替换入口，歌曲行不被往下推，输入焦点留在原控件上。
func TestPlaylistCompactSearchKeepsRowsInPlace(t *testing.T) {
	a := editTestApp()
	a.playlists["10"].Tracks = []music.Track{
		song("1", "晴天", "周杰伦"),
		song("2", "雨天", "孙燕姿"),
	}
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	before, ok := tt.Find("晴天")
	if !ok {
		t.Fatal("列表里没有第一首")
	}
	if err := tt.Click(T("Search Songs")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	after, ok := tt.Find("晴天")
	if !ok || after.Y != before.Y {
		t.Fatalf("展开查找栏后第一首从 y=%v 移到 %v", before.Y, after)
	}
	tt.Type("qingtian")
	settled(tt)
	if a.localSearch.query != "qingtian" {
		t.Fatalf("输入后查找栏丢了焦点：%q", a.localSearch.query)
	}
	if !tt.HasText("晴天") || tt.HasText("雨天") {
		t.Error("筛选结果不对")
	}
}

// 窄窗页头仍带自己的歌单管理入口，重命名对话框认的是当前歌单。
func TestPlaylistCompactKeepsEditEntries(t *testing.T) {
	a := editTestApp()
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Rename…"); err != nil {
		t.Fatalf("%v；菜单是 %q", err, menuItems(tt))
	}
	if a.naming.rename != "10" || !a.naming.open.Peek() {
		t.Fatalf("重命名对话框是 %+v", a.naming)
	}
}

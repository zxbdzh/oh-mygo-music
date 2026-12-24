package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

func folderApp(t *testing.T) *app {
	t.Helper()
	a := localApp(t)
	tracks := framesTracks(a)
	for i := range tracks {
		tracks[i].Source = local.ID
	}
	a.route = route{page: pageBrowse, src: local.ID, id: "songs"}
	a.browses["songs"] = &browseData{
		page: &music.Browse{Sections: []music.Section{{Tracks: tracks}}},
		folders: []local.SongFolder{
			{Path: "Music/Live", Rows: []int{0, 1, 4, 6}},
			{Path: "Library/Night", Rows: []int{2, 3, 5}},
		},
	}
	return a
}

// 宽窗点目录、窄窗切目录都要与关键词取交集；全部歌曲仍包含扫描目录外的下载。
func TestLocalSongFoldersAndQuery(t *testing.T) {
	a := folderApp(t)
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	clickShortcut(t, tt, "Night")
	settled(tt)
	clickShortcut(t, tt, T("Search Songs"))
	settled(tt)
	tt.Type("north")
	settled(tt)
	clickShortcut(t, tt, T("Shuffle"))
	if q := a.pl.Queue(); len(q) != 1 || q[0].ID != "3" {
		t.Fatalf("wrong folder or query: %+v", q)
	}
	tt.Resize(760, 580)
	settled(tt)
	clickShortcut(t, tt, T("Music Folders"))
	settled(tt)
	if err := chooseMenuItem(tt, "Live"); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	clickShortcut(t, tt, T("Shuffle"))
	if q := a.pl.Queue(); len(q) != 1 || q[0].ID != "1" {
		t.Fatalf("folder switch lost the search: %+v", q)
	}
	tt.Resize(1243, 790)
	settled(tt)
	clickShortcut(t, tt, T("Clear Search"))
	settled(tt)
	clickShortcut(t, tt, T("All Songs"))
	settled(tt)
	clickShortcut(t, tt, T("Shuffle"))
	if len(a.pl.Queue()) != 8 {
		t.Fatal("all songs lost a track outside watched folders")
	}
}

// 先全选再过滤，批量追加只取仍可见的歌，保留原待播尾项的先后顺序。
func TestLocalSongSelectionQueue(t *testing.T) {
	a := folderApp(t)
	a.pl.Cue([]music.Track{song("now", "Now"), song("tail", "Tail")})
	tt := ui.NewTester(a.view, 880, 580)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settled(tt)
	for _, label := range []string{T("Select"), T("Select All"), T("Search Songs")} {
		clickShortcut(t, tt, label)
		settled(tt)
	}
	tt.Type("north")
	settled(tt)
	saveHoverFrame(t, tt, "local-selection")
	clickShortcut(t, tt, T("Add to Queue"))
	q := a.pl.Queue()
	if len(q) != 4 || a.pl.Current().ID != "now" || q[1].ID != "tail" || q[2].ID != "1" || q[3].ID != "3" || q[3].Source != local.ID {
		t.Fatalf("filtered selection appended %+v", q)
	}
	clickShortcut(t, tt, T("Clear Selection"))
	settled(tt)
	clickShortcut(t, tt, T("Clear Search"))
	settled(tt)
	tracks := a.browses["songs"].page.Sections[0].Tracks
	if len(a.selectedTracks(tracks)) != 6 || a.isTrackSelected(&tracks[0]) || a.isTrackSelected(&tracks[2]) {
		t.Fatal("清除筛选中的勾选时改动了隐藏项")
	}
}

// 对照目录列表和窄窗目录菜单，检查歌曲首屏、查找和播放操作。
func TestLocalSongFrames(t *testing.T) {
	dir := framesDir(t)
	prev := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	tt := ui.NewTester(folderApp(t).view, 1243, 790)
	for _, width := range []int{1243, 880, 760} {
		if width != 1243 {
			tt.Resize(float32(width), 580)
		}
		tt.SetDark(width == 880)
		settled(tt)
		saveFrame(t, dir, fmt.Sprintf("local-%d.png", width), tt.Image())
	}
}

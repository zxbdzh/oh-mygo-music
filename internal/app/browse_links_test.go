package app

import (
	"os"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 指定列数同时控制带图、圆形和胶囊链接的分行与 OneRow 截断，未指定时保留原布局。
func TestBrowseLinkColumns(t *testing.T) {
	for _, style := range []struct {
		name    string
		kind    rowKind
		circles bool
	}{
		{"cards", rowLinks, false},
		{"circles", rowLinks, true},
		{"chips", rowTextLinks, false},
	} {
		links := make([]music.Link, 6)
		for i := range links {
			if style.name == "cards" {
				links[i].ImageURL = "fixture-cover"
			}
		}
		autoRows := [][2]int{{0, 4}, {4, 6}}
		if style.kind == rowTextLinks {
			autoRows = [][2]int{{0, 6}}
		}
		for _, tc := range []struct {
			name    string
			columns int
			oneRow  bool
			want    [][2]int
		}{
			{"six", 6, false, [][2]int{{0, 6}}},
			{"auto", 0, false, autoRows},
			{"negative", -1, false, autoRows},
			{"two", 2, false, [][2]int{{0, 2}, {2, 4}, {4, 6}}},
			{"partial", 4, false, [][2]int{{0, 4}, {4, 6}}},
			{"one-row-six", 6, true, [][2]int{{0, 6}}},
			{"one-row-two", 2, true, [][2]int{{0, 2}}},
			{"one-row-auto", 0, true, [][2]int{{0, 4}}},
			{"more-columns-than-links", 8, false, [][2]int{{0, 6}}},
		} {
			t.Run(style.name+"/"+tc.name, func(t *testing.T) {
				page := &music.Browse{Sections: []music.Section{{Links: links, Circles: style.circles, Columns: tc.columns, OneRow: tc.oneRow}}}
				rows := browseLayout(page, "", 4, 3)
				if len(rows) != len(tc.want) {
					t.Fatalf("分行为 %+v，期望范围为 %v", rows, tc.want)
				}
				for i, span := range tc.want {
					want := browseRow{style.kind, 0, span[0], span[1]}
					if rows[i] != want {
						t.Fatalf("第 %d 行为 %+v，期望 %+v", i+1, rows[i], want)
					}
				}
			})
		}
	}
}

// 链接指定列数不能改变其他卡片的 OneRow 容量，歌手仍使用独立的列数。
func TestBrowseLinkColumnsLeaveOtherCardsUnchanged(t *testing.T) {
	page := &music.Browse{Sections: []music.Section{{
		Columns: 6, OneRow: true,
		Albums:    make([]music.Album, 6),
		Artists:   make([]music.Artist, 6),
		Playlists: make([]music.Playlist, 6),
		Shows:     make([]music.Show, 6),
		Stations:  make([]music.Station, 6),
		Links:     make([]music.Link, 6),
	}}}
	rows := browseLayout(page, "", 4, 3)
	want := []browseRow{
		{rowAlbums, 0, 0, 4},
		{rowArtists, 0, 0, 3},
		{rowPlaylists, 0, 0, 4},
		{rowShows, 0, 0, 4},
		{rowStations, 0, 0, 4},
		{rowTextLinks, 0, 0, 6},
	}
	if len(rows) != len(want) {
		t.Fatalf("分行为 %+v，期望 %+v", rows, want)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Fatalf("第 %d 行为 %+v，期望 %+v", i+1, rows[i], want[i])
		}
	}
}

// 六列链接的最后一个入口仍能直接点击，截图用于检查 Grid 没有再次换行。
func TestBrowseLinkColumnsOpenLastPage(t *testing.T) {
	links := []music.Link{
		{Title: "每日推荐", Page: "daily", ImageURL: "fixture-cover"},
		{Title: "私人雷达", Page: "radar", ImageURL: "fixture-cover"},
		{Title: "私人 DJ", Page: "dj", ImageURL: "fixture-cover"},
		{Title: "推荐歌单", Page: "playlists", ImageURL: "fixture-cover"},
		{Title: "推荐新音乐", Page: "new-music", ImageURL: "fixture-cover"},
		{Title: "关注新歌", Page: "followed", ImageURL: "fixture-cover"},
	}
	a, ch, asked := browseApp()
	a.home = &music.Browse{Sections: []music.Section{{Title: "为你推荐", Links: links, Columns: 6, OneRow: true}}}
	giveCover(a, "fixture-cover", coverImage(s.RGB(20, 30, 40), s.RGB(60, 70, 80)))
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		saveFrame(t, dir, "browse-link-columns.png", tt.Image())
	}
	if err := tt.Click("关注新歌"); err != nil {
		t.Fatal(err)
	}
	if a.route != (route{page: pageBrowse, src: "fake", id: "followed"}) {
		t.Fatalf("点击第六个入口后路由为 %+v", a.route)
	}
	if page := wait(t, asked, "the sixth linked page"); page != "followed" {
		t.Fatalf("音源收到 %q，期望 followed", page)
	}
	runPost(t, ch)
}

// 圆形入口无论有无封面都按列分行、可点击跳转，OneRow 只展示首行入口。
func TestBrowseCircleLinksOpenPages(t *testing.T) {
	links := []music.Link{
		{Title: "每日推荐", Page: "daily", ImageURL: "fixture-cover"},
		{Title: "排行榜", Page: "charts"},
		{Title: "歌单广场", Page: "playlists", ImageURL: "fixture-cover"},
		{Title: "新歌速递", Page: "new-tracks"},
		{Title: "新碟上架", Page: "new-albums", ImageURL: "fixture-cover"},
		{Title: "电台", Page: "stations"},
		{Title: "播客", Page: "shows", ImageURL: "fixture-cover"},
		{Title: "云盘", Page: "cloud"},
	}
	const cols = 5
	for _, oneRow := range []bool{false, true} {
		page := &music.Browse{Sections: []music.Section{{Circles: true, OneRow: oneRow, Links: links}}}
		rows := browseLayout(page, "", cols, cols)
		wantRows := 2
		if oneRow {
			wantRows = 1
		}
		if len(rows) != wantRows {
			t.Fatalf("OneRow=%v: 行数为 %d，期望 %d", oneRow, len(rows), wantRows)
		}
		for i, row := range rows {
			if row != (browseRow{rowLinks, 0, i * cols, min((i+1)*cols, len(links))}) {
				t.Fatalf("OneRow=%v: 第 %d 行为 %+v", oneRow, i+1, row)
			}
		}
	}
	for i, link := range links {
		t.Run(link.Title, func(t *testing.T) {
			a, ch, asked := browseApp()
			a.home = &music.Browse{Sections: []music.Section{{Circles: true, Links: links}}}
			giveCover(a, "fixture-cover", coverImage(s.RGB(20, 30, 40), s.RGB(60, 70, 80)))
			tt := ui.NewTester(a.view, 1200, 1000)
			tt.Frame()
			if i == 0 {
				if dir := os.Getenv("MM_FRAMES"); dir != "" {
					if err := os.MkdirAll(dir, 0o755); err != nil {
						t.Fatal(err)
					}
					settled(tt)
					saveFrame(t, dir, "browse-circle-links.png", tt.Image())
				}
			}
			if err := tt.Click(link.Title); err != nil {
				t.Fatal(err)
			}
			if a.route != (route{page: pageBrowse, src: "fake", id: link.Page}) {
				t.Fatalf("点击 %s 后路由为 %+v", link.Title, a.route)
			}
			if page := wait(t, asked, "the linked page"); page != link.Page {
				t.Fatalf("音源收到 %q，期望 %q", page, link.Page)
			}
			runPost(t, ch)
		})
	}
}

// 筛选项和无图入口都能从紧凑按钮跳转，同组的有图链接仍使用封面卡片。
func TestBrowseFiltersAndLinksOpenPages(t *testing.T) {
	for _, tc := range []struct{ label, page string }{
		{"华语", "albums:ZH:0"}, {"云盘", "cloud:0"}, {"每日推荐", "daily"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			a, ch, asked := browseApp()
			a.home = &music.Browse{Sections: []music.Section{{
				Title:   "发现",
				Filters: []music.Link{{Title: "全部", Page: "albums:ALL:0", Active: true}, {Title: "华语", Page: "albums:ZH:0"}},
				Links:   []music.Link{{Title: "云盘", Page: "cloud:0"}, {Title: "每日推荐", Page: "daily", ImageURL: "fixture-cover"}},
			}}}
			giveCover(a, "fixture-cover", coverImage(s.RGB(20, 30, 40), s.RGB(60, 70, 80)))
			tt := ui.NewTester(a.view, 1200, 800)
			tt.Frame()
			filter, hasFilter := tt.Find("华语")
			entry, hasEntry := tt.Find("云盘")
			card, hasCard := tt.Find("每日推荐")
			if !hasFilter || !hasEntry || !hasCard || card.H <= 2*max(filter.H, entry.H) {
				t.Fatalf("筛选项 %v，无图入口 %v，封面卡片 %v", filter, entry, card)
			}
			if err := tt.Click(tc.label); err != nil {
				t.Fatal(err)
			}
			if a.route != (route{page: pageBrowse, src: "fake", id: tc.page}) {
				t.Fatalf("点击 %s 后路由为 %+v", tc.label, a.route)
			}
			if page := wait(t, asked, "the linked page"); page != tc.page {
				t.Fatalf("音源收到 %q，期望 %q", page, tc.page)
			}
			runPost(t, ch)
		})
	}
}

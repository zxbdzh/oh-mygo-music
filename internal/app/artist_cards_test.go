package app

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 歌手卡片使用更宽列时，浏览页和搜索结果都应变大，其他卡片仍维持原宽度。
func TestArtistCardsAreWider(t *testing.T) {
	const width, height = 1200, 900
	artists := []music.Artist{
		{ID: "artist-1", Name: "歌手甲"},
		{ID: "artist-2", Name: "歌手乙"},
		{ID: "artist-3", Name: "歌手丙"},
		{ID: "artist-4", Name: "歌手丁"},
		{ID: "artist-5", Name: "第五位歌手"},
	}
	albums := []music.Album{
		{ID: "album-1", Name: "专辑甲"},
		{ID: "album-2", Name: "专辑乙"},
		{ID: "album-3", Name: "专辑丙"},
		{ID: "album-4", Name: "专辑丁"},
		{ID: "album-5", Name: "第五张专辑"},
	}

	browseApp := newTestApp()
	browseApp.library.home = &music.Browse{Sections: []music.Section{{
		Title: "新歌手", Artists: artists, OneRow: true,
	}, {
		Title: "新专辑", Albums: albums, OneRow: true,
	}}}
	browseTester := ui.NewTester(browseApp.view, width, height)
	browseTester.Frame()
	artistCard, ok := browseTester.Find("歌手甲")
	if !ok {
		t.Fatal("浏览页没有歌手卡片")
	}
	albumCard, ok := browseTester.Find("专辑甲")
	if !ok {
		t.Fatal("浏览页没有专辑卡片")
	}
	if artistCard.W <= albumCard.W {
		t.Fatalf("浏览页歌手卡片宽度为 %v，专辑卡片宽度为 %v", artistCard.W, albumCard.W)
	}

	// 同一窗口里单行推荐应只显示四位歌手，但仍能放下第五张专辑。
	if _, ok := browseTester.Find(artists[4].Name); ok {
		t.Fatal("单行歌手推荐多显示了第五张卡片")
	}
	if last, ok := browseTester.Find(albums[4].Name); !ok || last.Y != albumCard.Y {
		t.Fatal("第五张专辑未出现在原来的首行")
	}

	searchApp := newTestApp()
	searchRoute := route{page: pageSearch, src: "fake", query: "歌手", kind: music.SearchArtists}
	searchApp.searches[searchRoute] = &searchData{
		res:  music.SearchResult{Artists: artists},
		page: paged{loaded: true},
	}
	searchApp.open(searchRoute)
	searchTester := ui.NewTester(searchApp.view, width, height)
	searchTester.Frame()
	searchCard, ok := searchTester.Find("歌手甲")
	if !ok {
		t.Fatal("搜索页没有歌手卡片")
	}
	if searchCard.W <= albumCard.W {
		t.Fatalf("搜索页歌手卡片宽度为 %v，专辑卡片宽度为 %v", searchCard.W, albumCard.W)
	}

	if last, ok := searchTester.Find(artists[4].Name); !ok || last.Y <= searchCard.Y {
		t.Fatal("搜索结果中的第五位歌手应换到第二行")
	}
	detailApp := newTestApp()
	detailApp.artists["main"] = &artistData{page: &music.ArtistPage{
		Artist: music.Artist{ID: "main", Name: "主唱"},
		Sections: []music.Section{{
			Title: "相似歌手", Artists: artists, OneRow: true,
		}},
	}}
	detailApp.open(route{page: pageArtist, src: "fake", id: "main"})
	detailTester := ui.NewTester(detailApp.view, width, height)
	detailTester.Frame()
	detailCard, ok := detailTester.Find(artists[0].Name)
	// 分栏后推荐只占右栏。此宽度能放三张宽卡，不能把第四张挤进来或换行。
	if !ok || detailCard.W < artistCardMinWidth {
		t.Fatalf("详情页没有为歌手留足宽度：%v", detailCard)
	}
	// 详情页不再分栏，推荐占满整页宽度：第四张完整且同排，第五张不显示。
	fourth, ok := detailTester.Find(artists[3].Name)
	if !ok || fourth.Y != detailCard.Y || fourth.X+fourth.W > width {
		t.Fatalf("第四位歌手未完整出现在详情页首行：%v", fourth)
	}
	if _, ok := detailTester.Find(artists[4].Name); ok {
		t.Fatal("详情页单行歌手推荐多显示了第五张卡片")
	}
	t.Logf("宽度（DIP）：首页歌手 %.1f，首页专辑 %.1f，搜索歌手 %.1f，详情歌手 %.1f", artistCard.W, albumCard.W, searchCard.W, detailCard.W)

	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		saveFrame(t, dir, "artist-cards-home.png", browseTester.Image())
		saveFrame(t, dir, "artist-cards-search.png", searchTester.Image())
	}
}

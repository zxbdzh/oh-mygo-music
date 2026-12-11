package app

import (
	"fmt"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// pagerFramePage is a page of a source's own, whose modes show one row and
// whose discoveries page, as the qishui plugin's does.
func pagerFramePage(a *app) *music.Browse {
	names := []string{"粤语慵懒夜晚热爱", "水手精神逆风翱翔", "情歌教父黄昏暴击", "旧日金曲慢慢听", "深夜独处城市霓虹", "清晨通勤清醒提神", "雨天窗边安静阅读", "公路旅行一路向北"}
	mode := func(i int) music.Station {
		url := fmt.Sprintf("https://example.invalid/mode-%d.png", i)
		giveCover(a, url, coverImage(s.Oklch(0.55, 0.12, float32(i)*40), s.Oklch(0.32, 0.08, float32(i)*40+60)))
		return music.Station{ID: fmt.Sprintf("radio:%d", i), Name: names[i], ImageURL: url, Description: "点击模式持续播放"}
	}
	var modes []music.Station
	for i := range names {
		modes = append(modes, mode(i))
	}
	discover := []struct{ name, desc string }{
		{"胡彦斌", "红颜佚骨 柔情中国风"}, {"LISA", "动画主题曲 魅力摇滚"}, {"TK from 凛として時雨", "暗黑摇滚 诠释另类摇滚"},
		{"Sakabe Go", "根据你的喜好推荐歌手"}, {"陈奕迅", "粤语经典 声线醇厚"}, {"薛之谦", "情歌叙事 都市心事"},
		{"告五人", "民谣摇滚 温暖治愈"}, {"梁博", "独立摇滚 真挚表达"}, {"毛不易", "生活叙事 平淡动人"}, {"张惠妹", "华语天后 爆发力强"},
	}
	var cards []music.Station
	for i, d := range discover {
		url := fmt.Sprintf("https://example.invalid/card-%d.png", i)
		giveCover(a, url, coverImage(s.Oklch(0.6, 0.1, float32(i)*33+15), s.Oklch(0.28, 0.06, float32(i)*33+200)))
		cards = append(cards, music.Station{ID: fmt.Sprintf("radio:9%d", i), Name: d.name, ImageURL: url, Description: d.desc})
	}
	lurl := "https://example.invalid/list-1.png"
	giveCover(a, lurl, coverImage(s.Oklch(0.58, 0.1, 300), s.Oklch(0.3, 0.08, 30)))
	return &music.Browse{
		Title:    "听歌模式",
		Subtitle: "选择常用模式，或用图片发现更多音乐",
		Sections: []music.Section{
			{Title: "常用模式", OneRow: true, MorePage: "all-modes", Stations: modes},
			{Title: "探索更多新模式", Pager: true, NextPage: "listening-modes:more:1",
				Stations: cards, Playlists: []music.Playlist{{ID: "72", Name: "深夜写作", ImageURL: lurl, TrackCount: 40}}},
		},
	}
}

// 使用音源导航与 Browse 回调，不预置当前路由、目录缓存或翻页位置。
func openListeningFixture(t *testing.T, w, h int) (*app, *ui.Tester, chan func()) {
	t.Helper()
	a := listeningApp()
	ch := posts(a)
	page := pagerFramePage(a)
	common, explore := &page.Sections[0], &page.Sections[1]
	all := append(common.Stations[:len(common.Stations):len(common.Stations)], modeCards("场景", 9, 10)...)
	extra := modeCards("发现", 12, 17)
	for i := range extra {
		url := fmt.Sprintf("https://example.invalid/discovery-%d.png", i)
		giveCover(a, url, coverImage(s.Oklch(0.68, 0.10, float32(i)*25), s.Oklch(0.35, 0.08, float32(i)*25+120)))
		extra[i].ImageURL, extra[i].Description = url, "根据喜好推荐"
	}
	explore.Stations = append(explore.Stations, extra...)
	fake(a).browse = func(id string) (*music.Browse, error) {
		switch id {
		case "listening-modes":
			return page, nil
		case common.MorePage:
			return &music.Browse{Sections: []music.Section{{Stations: all}}}, nil
		case explore.NextPage:
			return &music.Browse{Sections: []music.Section{{Pager: true, Stations: modeCards("续批", 1, 3)}}}, nil
		}
		return nil, fmt.Errorf("unexpected browse %q", id)
	}
	tt := ui.NewTester(a.view, w, h)
	settled(tt)
	clickListening(t, tt, "听歌模式")
	runPost(t, ch)
	settled(tt)
	runPost(t, ch)
	settled(tt)
	return a, tt, ch
}

func clickListening(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	settled(tt)
}

// 两种窗口都实际翻动上下箭头；截图保留整窗，末页不足时可直接检查留白与底栏。
func TestListeningModesFrames(t *testing.T) {
	dir := framesDir(t)
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(language)
	for _, size := range [][2]int{{1200, 800}, {1600, 1200}} {
		a, tt, ch := openListeningFixture(t, size[0], size[1])
		name := fmt.Sprintf("ui-tester-%dx%d-", size[0], size[1])
		saveFrame(t, dir, name+"first.png", tt.Image())
		clickListening(t, tt, "常用模式 · "+T("Next page"))
		clickListening(t, tt, T("Next page"))
		ps := a.browses[a.route.id].pagers[1]
		if ps.loading {
			runPost(t, ch)
			settled(tt)
		}
		saveFrame(t, dir, name+"turned.png", tt.Image())
		if size[1] > 800 {
			clickListening(t, tt, T("Next page"))
			saveFrame(t, dir, name+"last.png", tt.Image())
		}
		t.Logf("%dx%d：探索每页 %d 张", size[0], size[1], ps.capacity)
	}
}

// With MM_FRAMES set, saves a page whose cards page, and the page it turns to,
// in the light and the dark.
func TestBrowsePagerFrames(t *testing.T) {
	dir := framesDir(t)
	for _, dark := range []bool{false, true} {
		a := newTestApp()
		without(a, "isLiked")
		page := pagerFramePage(a)
		a.library.browses = map[string]*browseData{"listening-modes": {page: page}}
		a.route = route{page: pageBrowse, src: "fake", id: "listening-modes"}
		tt := ui.NewTester(a.view, 1200, 800)
		tt.SetDark(dark)
		settled(tt)
		theme := "light"
		if dark {
			theme = "dark"
		}
		saveFrame(t, dir, "pager-"+theme+".png", tt.Image())
		if tt.FramePending() {
			t.Error("the page asks for frames while idle")
		}
		if err := tt.Click("Next page"); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		saveFrame(t, dir, "pager-turned-"+theme+".png", tt.Image())
	}
}

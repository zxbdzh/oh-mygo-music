package app

import (
	"fmt"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

const (
	listenFixtureWidth  = 1200
	listenFixtureHeight = 800
	listenMonthBar      = "周六，37 分钟"
	listenReportTitle   = "最近报告 · 11月23日–11月29日"
)

// 模拟插件 Browse 返回的原始区块顺序；专页应自行组织章节，而不是依赖 fixture 预先排好。
func openListenReportFixture(t *testing.T) *app {
	t.Helper()
	language := i18n.Language()
	i18n.SetLanguage(i18n.Chinese)
	t.Cleanup(func() { i18n.SetLanguage(language) })

	a := newTestApp()
	without(a, "isLiked")
	f := fake(a)
	f.info.ID, f.info.Name = "netease", "网易云音乐"
	f.info.Navigation = []music.NavItem{{Builtin: "home"}, {Title: "听歌足迹", Page: "listen", Icon: "chart"}}
	a.library.id, a.route.src = f.info.ID, f.info.ID
	a.library.account = &music.Account{ID: "1", Name: "夜航听众"}

	track := func(id, name, artist, album string, ms int64, plays int, color s.Color) music.Track {
		// 使用内存封面，渲染曲目行和播放栏都不请求网络。
		url := "fixture:listen-" + id
		giveCover(a, url, coverImage(color, s.RGB(29, 35, 49)))
		return music.Track{ID: id, Source: f.info.ID, Name: name, Artists: []music.Artist{{Name: artist}},
			Album: music.Album{Name: album, ImageURL: url}, Duration: ms, PlayCount: plays}
	}
	today := []music.Track{
		track("186016", "雨落在旧街", "林屿", "潮汐来信", 231000, 4, s.RGB(51, 111, 133)),
		track("186017", "去海边的末班车", "南舟", "沿岸夜行", 246000, 3, s.RGB(176, 99, 72)),
		track("186018", "空白站台", "雾岛乐队", "回南天", 193000, 2, s.RGB(126, 107, 158)),
		track("186019", "城市的绿灯", "白霁", "凌晨公路", 254000, 2, s.RGB(72, 128, 112)),
	}
	rank := []music.Track{
		track("186021", "夜航船", "岑野", "漫长的蓝", 278000, 13, s.RGB(57, 107, 172)),
		track("186022", "山谷来信", "山与鹭", "写给风的信", 212000, 9, s.RGB(75, 125, 101)),
		track("186023", "远方有微光", "顾遥", "旧日星图", 264000, 5, s.RGB(166, 117, 91)),
	}
	// 插件输出的月分布也用星期标签；柱值为秒，显示的是已格式化时长。
	days := func(first int, minutes ...int) []music.Bar {
		bars := make([]music.Bar, len(minutes))
		weekdays := []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}
		for i, minute := range minutes {
			text := fmt.Sprintf("%d 分钟", minute)
			if minute == 0 {
				text = "0 秒"
			}
			bars[i] = music.Bar{Label: weekdays[(first+i)%len(weekdays)], Value: float64(minute * 60), Text: text}
		}
		return bars
	}
	page := &music.Browse{Title: "听歌足迹", Subtitle: "累计收听 8 小时 49 分", Sections: []music.Section{
		{Title: "总收听", Kind: "listen.total", Stats: []music.Stat{
			{Label: "累计", Value: "8 小时 49 分"}, {Label: "今天", Value: "48 分钟"},
			{Label: "本周", Value: "2 小时 29 分", Hint: "听了 6 天"}, {Label: "本月", Value: "2 小时 10 分", Hint: "听了 4 天"},
		}},
		{Title: "今日收听", Kind: "listen.today", Tracks: today},
		{Title: "本周分布", Kind: "listen.week", Bars: days(0, 19, 15, 0, 18, 17, 32, 48)},
		{Title: "本月分布", Kind: "listen.month", Bars: days(2, 0, 17, 28, 37, 48)},
		{Title: "本月排行", Kind: "listen.rank", Tracks: rank},
		{Title: "年度足迹", Kind: "listen.years", Bars: []music.Bar{
			{Label: "2018", Value: 3, Text: "3 次 · 8 分钟"},
			{Label: "2019", Value: 13, Text: "13 次 · 39 分钟"},
			{Label: "2020", Value: 0, Text: "0 次 · 0 秒"},
			{Label: "2021", Value: 10, Text: "10 次 · 31 分钟"},
			{Label: "2022", Value: 9, Text: "9 次 · 24 分钟"},
			{Label: "2023", Value: 24, Text: "24 次 · 1 小时 16 分"},
			{Label: "2024", Value: 31, Text: "31 次 · 1 小时 32 分"},
			{Label: "2025", Value: 18, Text: "18 次 · 51 分钟"},
			{Label: "2026", Value: 70, Text: "70 次 · 3 小时 28 分"},
		}},
		{Title: listenReportTitle, Kind: "listen.recap", Empty: "这周还没有生成报告", Stats: []music.Stat{
			{Label: "本周共听", Value: "59 分钟", Hint: "比上周多听 12 分钟"},
			{Label: "最爱歌曲", Value: "夜航船", Hint: "岑野", Kind: "song"}, {Label: "最爱歌手", Value: "雾岛乐队", Kind: "artist"},
			{Label: "最爱风格", Value: "独立流行", Kind: "style"},
		}, Bars: []music.Bar{
			{Label: "清晨", Value: 3, Text: "3 分钟"}, {Label: "上午", Value: 8, Text: "8 分钟"},
			{Label: "中午", Value: 2, Text: "2 分钟"}, {Label: "下午", Value: 12, Text: "12 分钟"},
			{Label: "夜晚", Value: 25, Text: "25 分钟"}, {Label: "深夜", Value: 9, Text: "9 分钟"},
		}},
	}}
	f.browse = func(id string) (*music.Browse, error) {
		if id != "listen" {
			return nil, fmt.Errorf("报告请求了意外页面 %q", id)
		}
		return page, nil
	}
	ch := posts(a)
	a.open(route{page: pageBrowse, src: f.info.ID, id: "listen"})
	runPost(t, ch)
	if d := a.library.browses["listen"]; d == nil || d.page == nil {
		t.Fatal("网易云报告未加载")
	}

	return a
}

func listenReportTester(a *app, width, height int) (*ui.Tester, ui.Rect) {
	var viewport ui.Rect
	tt := ui.NewTester(func() {
		viewport = listenViewport(a)
		a.view()
	}, float32(width), float32(height))
	settled(tt)
	return tt, viewport
}

func listenViewport(a *app) ui.Rect {
	// 内容从悬浮顶栏和播放栏底下滚过；只在两者之间点击和找目标。
	c := ui.Current()
	top, bottom := a.insets()
	sz := c.Size().Get()
	w, h := sz.Width, sz.Height
	return ui.Rect{X: sidebarWidth, Y: top, W: w - sidebarWidth, H: h - top - bottom}
}

func listenVisible(viewport, r ui.Rect) bool {
	return r.W > 0 && r.H > 0 && r.X >= viewport.X && r.Y >= viewport.Y &&
		r.X+r.W <= viewport.X+viewport.W && r.Y+r.H <= viewport.Y+viewport.H
}

func scrollListen(t *testing.T, tt *ui.Tester, viewport ui.Rect, role ui.AccessRole, label string) ui.AccessInfo {
	t.Helper()
	// 按半屏向下找，避免跳过短区块，也不依赖各章节的排版高度。
	for range 16 {
		node, ok := tt.AccessByRole(role, label)
		if ok && !node.Offscreen && listenVisible(viewport, node.Bounds) {
			return node
		}
		tt.Scroll(ui.Point{X: viewport.X + viewport.W/2, Y: viewport.Y + viewport.H/2}, 0, viewport.H/2)
		settled(tt)
	}
	t.Fatalf("沿报告向下滚动后，仍未看见 %q（角色 %v）", label, role)
	return ui.AccessInfo{}
}

func clickListen(tt *ui.Tester, r ui.Rect) {
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	settled(tt)
}

func switchListenPeriod(t *testing.T, tt *ui.Tester, viewport ui.Rect, label string) {
	t.Helper()
	// 同名的总收听分项不是分段按钮，按无障碍角色区分。
	segment := scrollListen(t, tt, viewport, ui.RoleRadio, label)
	clickListen(tt, segment.Bounds)
	if current, ok := tt.AccessByRole(ui.RoleRadio, label); !ok || !current.Checked {
		t.Fatalf("切换后未选中分段 %q", label)
	}
}

// 周/月切换替换柱形数据；先后点击两根不同的周柱会更新可见的详情。
func TestListenReportPeriodAndBarDetail(t *testing.T) {
	a := openListenReportFixture(t)
	tt, viewport := listenReportTester(a, listenFixtureWidth, listenFixtureHeight)
	switchListenPeriod(t, tt, viewport, "本月")
	scrollListen(t, tt, viewport, ui.RoleButton, listenMonthBar)
	switchListenPeriod(t, tt, viewport, "本周")
	if _, ok := tt.AccessByRole(ui.RoleButton, listenMonthBar); ok {
		t.Fatal("切回本周后仍显示本月的柱形数据")
	}
	var previous string
	for _, item := range []struct{ label, text string }{{"周二", "15 分钟"}, {"周六", "32 分钟"}} {
		bar := scrollListen(t, tt, viewport, ui.RoleButton, item.label+"，"+item.text)
		clickListen(tt, bar.Bounds)
		// 移出图表，确认明细是点击后的选择，而不是指针停留的提示。
		tt.MoveTo(ui.Point{X: viewport.X / 2, Y: viewport.Y / 2})
		settled(tt)
		if detail, ok := tt.AccessByRole(ui.RoleText, item.text); !ok || !listenVisible(viewport, detail.Bounds) {
			t.Fatalf("点击 %s 后未显示对应时长 %s", item.label, item.text)
		}
		if previous != "" {
			if detail, ok := tt.AccessByRole(ui.RoleText, previous); ok && listenVisible(viewport, detail.Bounds) {
				t.Fatalf("点击 %s 后仍保留上一根柱的时长 %s", item.label, previous)
			}
		}
		previous = item.text
	}
}

// 年度图离屏建好后滚进视口，悬停柱子时读数行仍排在图下方，而不是挤在图表原点。
func TestListenReportYearsReadoutAfterScroll(t *testing.T) {
	a := openListenReportFixture(t)
	tt, viewport := listenReportTester(a, listenFixtureWidth, listenFixtureHeight)
	bar := scrollListen(t, tt, viewport, ui.RoleButton, "2022，9 次 · 24 分钟")
	tt.MoveTo(ui.Point{X: bar.Bounds.X + bar.Bounds.W/2, Y: bar.Bounds.Y + bar.Bounds.H/2})
	settled(tt)
	readout, ok := tt.AccessByRole(ui.RoleText, "9 次 · 24 分钟")
	if !ok {
		t.Fatal("悬停年度柱后未显示它的读数")
	}
	if readout.Bounds.W == 0 || readout.Bounds.Y < bar.Bounds.Y+bar.Bounds.H {
		t.Fatalf("读数没有排在图下方：%+v", readout.Bounds)
	}
}

// 今日收听与本月排行各用自己的曲目顺序入队，并从实际点击的第二首开始。
func TestListenReportPlaybackQueues(t *testing.T) {
	a := openListenReportFixture(t)
	tt, viewport := listenReportTester(a, listenFixtureWidth, listenFixtureHeight)
	asked := make(chan string, 2)
	fake(a).stream = func(id, _ string) (*music.Stream, error) {
		asked <- id
		return nil, music.ErrUnavailable
	}
	for _, section := range []struct {
		track string
		ids   []string
	}{
		{"去海边的末班车", []string{"186016", "186017", "186018", "186019"}},
		{"山谷来信", []string{"186021", "186022", "186023"}},
	} {
		row := scrollListen(t, tt, viewport, ui.RoleGroup, section.track)
		// 点歌名而非行中心，避免宽窗口中的专辑等独立入口截获点击。
		if err := tt.Click(section.track); err != nil {
			t.Fatalf("点击 %q（%v）：%v", section.track, row.Bounds, err)
		}
		if id := wait(t, asked, "报告中点播的曲目"); id != section.ids[1] {
			t.Fatalf("点播 %q 实际请求了 %s，期望 %s", section.track, id, section.ids[1])
		}
		q, current := a.pl.Queue(), a.pl.Current()
		if len(q) != len(section.ids) || current == nil || current.ID != section.ids[1] {
			t.Fatalf("点播 %q 后队列长度 %d，当前曲目 %+v", section.track, len(q), current)
		}
		for i, id := range section.ids {
			if q[i].ID != id || q[i].Source != "netease" {
				t.Fatalf("点播 %q 后队列第 %d 首为 %s/%s，期望 netease/%s", section.track, i+1, q[i].Source, q[i].ID, id)
			}
		}
	}
}

// 设置 MM_FRAMES 后保存三种窗口外观，以及月图、周报和排行的预览。
func TestListenReportFrames(t *testing.T) {
	dir := framesDir(t)
	for _, variant := range []struct {
		name          string
		width, height int
		dark          bool
	}{
		{"dark", listenFixtureWidth, listenFixtureHeight, true},
		{"light", listenFixtureWidth, listenFixtureHeight, false},
		{"narrow", 680, 760, true},
	} {
		t.Run(variant.name, func(t *testing.T) {
			a := openListenReportFixture(t)
			tt, viewport := listenReportTester(a, variant.width, variant.height)
			tt.SetDark(variant.dark)
			settled(tt)
			saveFrame(t, dir, "listen-report-"+variant.name+".png", tt.Image())
			if variant.name == "dark" {
				switchListenPeriod(t, tt, viewport, "本月")
				scrollListen(t, tt, viewport, ui.RoleButton, listenMonthBar)
				saveFrame(t, dir, "listen-report-monthly.png", tt.Image())
				heading := scrollListen(t, tt, viewport, ui.RoleText, "最近一周报告")
				saveFrame(t, dir, "listen-report-years.png", tt.Image())
				// 把周报标题对齐到可读区域顶部，截图同时覆盖偏好卡和时段图。
				tt.Scroll(ui.Point{X: viewport.X + viewport.W/2, Y: viewport.Y + viewport.H/2}, 0, heading.Bounds.Y-viewport.Y-16)
				tt.MoveTo(ui.Point{X: viewport.X / 2, Y: viewport.Y / 2})
				settled(tt)
				saveFrame(t, dir, "listen-report-weekly.png", tt.Image())
				scrollListen(t, tt, viewport, ui.RoleGroup, "山谷来信")
				saveFrame(t, dir, "listen-report-ranking.png", tt.Image())
			}
		})
	}
}

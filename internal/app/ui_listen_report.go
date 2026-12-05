package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 浏览历史仍由宿主 ListState 管理；周期和图表选择只属于当前报告，不能泄漏给另一音源。
type listenView struct {
	period int
	seen   map[string]bool
}

func (a *app) listenReport(c *ui.Context, page *music.Browse) bool {
	s, ok := listenSectionsOf(page)
	if !ok {
		return false
	}
	root := ui.Column(c.Key(a.route)).Grow(1)
	view := ui.Local(root, "report", func() listenView { return listenView{seen: map[string]bool{}} })
	root.Children(func() {
		// 每首歌仍是一个虚拟行，较长的月排行不会在读封面时加载全部封面。
		type reportRow struct {
			part  string
			index int
		}
		rows := []reportRow{{part: "cover"}}
		add := func(part string) { rows = append(rows, reportRow{part: part}) }
		if s.week != nil || s.month != nil {
			add("rhythm")
		}
		if s.years != nil {
			add("years")
		}
		if s.recap != nil {
			add("recap")
		}
		for _, sec := range []*music.Section{s.today, s.rank} {
			if sec == nil {
				continue
			}
			add(sec.Title)
			for i := range sec.Tracks {
				rows = append(rows, reportRow{sec.Title, i + 1})
			}
		}
		top, bottom := a.insets(c)
		pad := float32(pagePad)
		if a.pageWidth(c) < 490 {
			pad = 16
		}
		a.underTop, a.underBottom = true, true
		a.rowKeys = trackRowKeys{}
		a.trackList.Key = func(i int) any { return rows[i] }
		ui.List(c.Key("pressing"), &a.trackList, len(rows), func(i int) {
			r := rows[i]
			if i == 0 {
				a.startMark(c)
			}
			if i == len(rows)-1 {
				defer a.endMark(c)
			}
			box := ui.Column(c.Key(r))
			if r.index == 0 && i != 0 {
				box.Margin(26, 0, 0, 0)
			}
			shown := a.reportReveal(c, box, view, r.part)
			box.Children(func() {
				switch r.part {
				case "cover":
					a.reportCover(c, page.Title, s.total.Stats, shown)
				case "rhythm":
					a.reportRhythm(c, view, s.week, s.month, shown)
				case "years":
					bars := s.years.Bars
					byYear := func(x, y music.Bar) int { return cmp.Compare(x.Label, y.Label) }
					// API 也可能从最近年份倒排；时间轴固定由早到晚，不改音源缓存。
					if !slices.IsSortedFunc(bars, byYear) {
						bars = slices.Clone(bars)
						slices.SortStableFunc(bars, byYear)
					}
					ui.Column(c).Gap(14).Children(func() {
						note := T("Plays")
						if len(bars) > 1 {
							note = bars[0].Label + "—" + bars[len(bars)-1].Label + "  /  " + T("Plays")
						}
						a.reportHeading(c, T("Year in listening"), note)
						a.reportChart(c, bars, shown)
					})
				case "recap":
					a.reportRecap(c, s.recap, shown)
				default:
					sec := s.today
					if s.rank != nil && r.part == s.rank.Title {
						sec = s.rank
					}
					if r.index > 0 {
						i := r.index - 1
						a.trackRowPlay(c, sec.Tracks, i, true, "", sec == s.rank, func() { a.pl.PlayTrack(sec.Tracks, i) })
						return
					}
					a.reportHeading(c, sec.Title, Tf("%d songs", len(sec.Tracks)))
					if sec == s.today || s.today == nil {
						tracks := sec.Tracks
						if sec != s.rank && s.rank != nil {
							tracks = append(slices.Clip(tracks), s.rank.Tracks...)
						}
						a.trackListSelection(c, tracks)
					}
				}
			})
		}).Grow(1).Padding(top+pageGap, pad, bottom+32, pad).ScrollbarInsets(top, 0, bottom, 0)
	})
	return true
}

func (a *app) reportReveal(c *ui.Context, box ui.Element, view *listenView, part string) bool {
	if c.Preferences().ReduceMotion {
		return true
	}
	shown := view.seen[part]
	if !shown {
		top, bottom := a.insets(c)
		_, h := c.Size()
		svc := c.Services()
		// List 会预构建视口外的行。等到实际绘制且越过播放器边缘才起片，每一章只触发一次。
		box.Draw(func(_ *ui.Painter, r ui.Rect) {
			if !view.seen[part] && r.Y < h-bottom && r.Y+r.H > top {
				view.seen[part] = true
				svc.Invalidate()
			}
		})
	}
	box.AnimatePose(ui.Pose{Fade: 0.82 * b2f(!shown)}, ui.Animation{Duration: 400 * time.Millisecond})
	return shown
}

func (a *app) reportPanel(c *ui.Context, body func()) {
	ui.Column(c).Radius(16).Padding(20).Gap(12).Border(1, a.pal.hairline).Background(a.pal.sidebar.Mix(a.pal.bg, 0.55)).Children(body)
}

func (a *app) reportHeading(c *ui.Context, title, note string) {
	ui.Row(c).Wrap().Gap(10).AlignItems(ui.Baseline).Children(func() {
		ui.Text(c, title).FontSize(21).FontWeight(700).LetterSpacing(-0.5)
		if note != "" {
			ui.Text(c, note).FontSize(12).TextColor(a.pal.muted)
		}
	})
}

// 封套与唱片只画一次静态背景；主数字淡入放大，但不拆算插件已经格式化的单位。
func (a *app) reportCover(c *ui.Context, title string, stats []music.Stat, shown bool) {
	narrow := a.pageWidth(c) < 500
	inset, size := float32(30), float32(57)
	if narrow {
		inset, size = 18, 40
	}
	ink := ui.Hex("#F7F9FF")
	ui.Column(c).Radius(18).Clip().Background(ui.Hex("#182C49")).Children(func() {
		ui.Column(c).Padding(inset).Gap(7).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Clip(r, 0, func() {
				p.FillGradient(r, ui.LinearGradient{Angle: 110, From: ui.Hex("#162742"), To: ui.Hex("#366B9C")}, 0)
				d := r.H * 1.52
				x := r.X + r.W - d*0.78
				if narrow {
					x = r.X + r.W - d*0.59
				}
				disc := ui.Rect{X: x, Y: r.Y + (r.H-d)*0.4, W: d, H: d}
				drawRecord(p, disc, nil, 0)
				lr := d * 0.18
				cx, cy := disc.X+d/2, disc.Y+d/2
				label := ui.Rect{X: cx - lr, Y: cy - lr, W: 2 * lr, H: 2 * lr}
				p.FillGradient(label, ui.LinearGradient{Angle: 135, From: ui.Hex("#FFE3A6"), To: ui.Hex("#FF967D")}, lr)
				p.Stroke(circle(cx, cy, lr*0.78), ui.Hex("#794D4A"), lr, 1)
				p.Fill(circle(cx, cy, 3), ui.Hex("#192436"), 3)
			})
		}).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconAlbum).Size(18, 18).TextColor(ink)
				ui.Text(c, title).FontSize(17).FontWeight(650).TextColor(ink)
			})
			ui.Text(c, T("Total listening")).Margin(15, 0, 0, 0).FontSize(13).TextColor(ink.Alpha(0.83))
			metric := ui.RichText(c).FontSize(size).FontWeight(750).TextColor(ink).FontFeatures("tnum").LineHeight(1.2)
			metric.TransformOrigin(0, 1).AnimatePose(ui.Pose{Scale: 1 - 0.07*b2f(!shown), Fade: 0.8 * b2f(!shown)}, ui.Snappy)
			metric.Children(func() {
				for _, token := range strings.Fields(stats[0].Value) {
					text := ui.Text(c, token+" ")
					if _, err := strconv.Atoi(token); err != nil {
						text.FontSize(size * 0.44).FontWeight(550)
					}
				}
			})
		})
		if len(stats) > 1 {
			ui.Row(c).Wrap().Padding(14, inset).Gap(10).Children(func() {
				for i, stat := range stats[1:] {
					ui.Column(c.Key(i)).Basis(88).Grow(1).Gap(4).Children(func() {
						caption := Tf("%s listening", stat.Label)
						ui.Text(c, caption).TextColor(ink.Alpha(0.75)).FontSize(12)
						ui.Text(c, stat.Value).FontSize(16).FontWeight(650).TextColor(ink)
						if stat.Hint != "" {
							ui.Text(c, stat.Hint).FontSize(11).TextColor(ink.Alpha(0.75))
						}
					})
				}
			})
		}
	})
}

func (a *app) reportRecap(c *ui.Context, sec *music.Section, shown bool) {
	_, dates, _ := strings.Cut(sec.Title, " · ")
	a.reportHeading(c, T("Last week's report"), dates)
	if len(sec.Stats)+len(sec.Bars) == 0 {
		a.empty(c, sec.Empty)
		return
	}
	// 周报先说这一周听得怎样，再把歌曲、歌手和风格排在一起，不让普通数字拆散偏好卡。
	var facts, favorites []music.Stat
	for _, stat := range sec.Stats {
		if isFavoriteStat(stat.Label) {
			favorites = append(favorites, stat)
		} else {
			facts = append(facts, stat)
		}
	}
	if len(facts) > 0 {
		ui.Row(c).Wrap().Gap(12).Margin(14, 0, 0, 0).Children(func() {
			for i, stat := range facts {
				ui.Column(c.Key(i)).Basis(152).Grow(1).MinWidth(0).Padding(5, 12).Gap(4).Children(func() {
					ui.Box(c).Absolute().Left(0).Top(4).Bottom(4).Width(3).Radius(2).Background(a.reportBlue())
					ui.Text(c, stat.Label).FontSize(13).TextColor(a.pal.muted)
					ui.Text(c, stat.Value).FontSize(24).FontWeight(700)
					if stat.Hint != "" {
						ui.Text(c, stat.Hint).FontSize(12).TextColor(a.pal.muted)
					}
				})
			}
		})
	}
	cols := max(1, min(3, int(a.pageWidth(c)/185)))
	if len(favorites) > 0 {
		ui.Grid(c).Columns(cols).Gap(10).Margin(14, 0, 0, 0).Children(func() {
			for i, stat := range favorites {
				icon := favoriteStatIcon(stat.Label)
				ui.Column(c.Key(i)).MinWidth(0).Padding(16).Gap(7).Radius(12).Background(a.reportBlue().Alpha(0.09).Over(a.pal.bg)).Children(func() {
					ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icon).Size(15, 15).TextColor(a.reportBlue())
						ui.Text(c, stat.Label).FontSize(12).TextColor(a.pal.muted)
					})
					ui.Text(c, stat.Value).FontSize(21).FontWeight(650).LineHeight(1.25)
					if stat.Hint != "" {
						ui.Text(c, stat.Hint).FontSize(12).TextColor(a.pal.muted)
					}
				})
			}
		})
	}
	if len(sec.Bars) > 0 {
		ui.Column(c).Margin(12, 0, 0, 0).Children(func() {
			a.reportPanel(c, func() {
				a.reportHeading(c, T("Listening time"), T("Minutes"))
				a.reportChart(c, sec.Bars, shown)
			})
		})
	}
}

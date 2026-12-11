package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 0.6.12 用标题而非类型标识分区。只认本页的契约，陌生内容交回 browse，不将它当空数据吞掉。
type listenSections struct {
	total, week, month, years, recap, today, rank *music.Section
}

func listenSectionsOf(page *music.Browse) (s listenSections, ok bool) {
	for i := range page.Sections {
		sec := &page.Sections[i]
		var dest **music.Section
		// 新音源按稳定 kind 认分区；旧音源没有 kind 时回退到本地化标题。
		switch listenSectionKind(sec) {
		case "listen.total":
			dest = &s.total
		case "listen.week":
			dest = &s.week
		case "listen.month":
			dest = &s.month
		case "listen.years":
			dest = &s.years
		case "listen.today":
			dest = &s.today
		case "listen.rank":
			dest = &s.rank
		case "listen.recap":
			dest = &s.recap
		default:
			return s, false
		}
		if *dest != nil || len(sec.Links)+len(sec.Filters)+len(sec.Albums)+len(sec.Artists)+len(sec.Shows)+len(sec.Stations)+len(sec.Playlists) != 0 || sec.MorePage != "" || sec.Input != nil || sec.Pager {
			return s, false
		}
		if len(sec.Tracks) > 0 && dest != &s.today && dest != &s.rank ||
			len(sec.Bars) > 0 && dest != &s.years && dest != &s.recap && dest != &s.week && dest != &s.month ||
			len(sec.Stats) > 0 && dest != &s.total && dest != &s.recap {
			return s, false
		}
		*dest = sec
	}
	return s, s.total != nil && len(s.total.Stats) > 0
}

// 浏览历史仍由宿主 ListState 管理；周期和图表选择只属于当前报告，不能泄漏给另一音源。
type listenView struct {
	period int
	seen   map[string]bool
}

func (a *app) listenReport(page *music.Browse) bool {
	s, ok := listenSectionsOf(page)
	if !ok {
		return false
	}
	root := ui.Column().Key(a.route).Style(style.Grow(1))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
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
		top, bottom := a.insets()
		pad := float32(pagePad)
		if a.pageWidth() < 490 {
			pad = 16
		}
		a.underTop, a.underBottom = true, true
		a.rowKeys = trackRowKeys{}
		a.trackList.Key = func(i int) any { return rows[i] }
		// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
		// TODO(mygo 1.0): .Padding(top + pageGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.List(&a.trackList, len(rows), func(i int) {
			r := rows[i]
			if i == 0 {
				a.startMark()
			}
			if i == len(rows)-1 {
				defer a.endMark()
			}
			box := ui.Column().Key(r)
			if r.index == 0 && i != 0 {
				// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
				box.Style(style.Margin(26, 0, 0, 0))
			}
			shown := a.reportReveal(box, view, r.part)
			box.Children(func() {
				switch r.part {
				case "cover":
					a.reportCover(page.Title, s.total.Stats, shown)
				case "rhythm":
					a.reportRhythm(view, s.week, s.month, shown)
				case "years":
					bars := s.years.Bars
					byYear := func(x, y music.Bar) int { return cmp.Compare(x.Label, y.Label) }
					// API 也可能从最近年份倒排；时间轴固定由早到晚，不改音源缓存。
					if !slices.IsSortedFunc(bars, byYear) {
						bars = slices.Clone(bars)
						slices.SortStableFunc(bars, byYear)
					}
					ui.Column().Style(style.Gap(14)).Children(func() {
						note := T("Plays")
						if len(bars) > 1 {
							note = Tf("%s–%s  /  Plays", bars[0].Label, bars[len(bars)-1].Label)
						}
						a.reportHeading(s.years.Title, note)
						a.reportChart(bars, shown)
					})
				case "recap":
					a.reportRecap(s.recap, shown)
				default:
					sec := s.today
					if s.rank != nil && r.part == s.rank.Title {
						sec = s.rank
					}
					if r.index > 0 {
						i := r.index - 1
						a.trackRowPlay(sec.Tracks, i, true, "", sec == s.rank, func() { a.pl.PlayTrack(sec.Tracks, i) })
						return
					}
					a.reportHeading(sec.Title, Tf("%d songs", len(sec.Tracks)))
					if sec == s.today || s.today == nil {
						tracks := sec.Tracks
						if sec != s.rank && s.rank != nil {
							tracks = append(slices.Clip(tracks), s.rank.Tracks...)
						}
						a.trackListSelection(tracks)
					}
				}
			})
		}).Key("pressing").
			Style(style.Grow(1), style.Padding(top+pageGap, pad, bottom+32, pad)).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
	})
	return true
}

func (a *app) reportReveal(box ui.Element, view *listenView, part string) bool {
	c := ui.Current()
	if c.Preferences().ReduceMotion {
		return true
	}
	shown := view.seen[part]
	if !shown {
		top, bottom := a.insets()
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		sz := c.Size().Get()
		_, h := sz.Width, sz.Height
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		svc := c.Services()
		// List 会预构建视口外的行。等到实际绘制且越过播放器边缘才起片，每一章只触发一次。
		box.Draw(func(_ *ui.Painter, r ui.Rect) {
			if !view.seen[part] && r.Y < h-bottom && r.Y+r.H > top {
				view.seen[part] = true
				svc.Invalidate()
			}
		})
	}
	// TODO(mygo 1.0): style.Transform has no Fade: fade with s.Opacity(1 - fade) (Fade 0.82 * b2f(!shown) was left out)
	box.AnimatePose(style.Transform{}, ui.Animation{Duration: 400 * time.Millisecond})
	return shown
}

func (a *app) reportPanel(body func()) {
	// TODO(mygo 1.0): .Border(a.pal.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(a.pal.sidebar.Mix(a.pal.bg, 0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Radius(16), style.Padding(20), style.Gap(12), style.BorderWidth(1), style.BorderColor(a.pal.hairline), style.Background(a.pal.sidebar.Mix(a.pal.bg, 0.55))).Children(body)
}

func (a *app) reportHeading(title, note string) {
	ui.Row().Style(style.Wrap(true), style.Gap(10), style.Align(style.Baseline)).Children(func() {
		ui.Text(title).Style(style.FontSize(21), style.FontWeight(700), style.LetterSpacing(-0.5))
		if note != "" {
			// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(note).Style(style.FontSize(12), style.TextColor(a.pal.muted))
		}
	})
}

// 封套与唱片只画一次静态背景；主数字淡入放大，但不拆算插件已经格式化的单位。
func (a *app) reportCover(title string, stats []music.Stat, shown bool) {
	narrow := a.pageWidth() < 500
	inset, size := float32(30), float32(57)
	if narrow {
		inset, size = 18, 40
	}
	ink := style.Hex("#F7F9FF")
	ui.Column().Style(style.Radius(18), style.Overflow(style.Clip), style.Background(style.Hex("#182C49"))).Children(func() {
		ui.Column().Style(style.Padding(inset), style.Gap(7)).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Clip(r, 0, func() {
				p.FillGradient(r, ui.LinearGradient{Angle: 110, From: style.Hex("#162742"), To: style.Hex("#366B9C")}, 0)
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
				p.FillGradient(label, ui.LinearGradient{Angle: 135, From: style.Hex("#FFE3A6"), To: style.Hex("#FF967D")}, lr)
				p.Border(circle(cx, cy, lr*0.78), style.Hex("#794D4A"), 1, lr)
				p.Fill(circle(cx, cy, 3), style.Hex("#192436"), 3)
			})
		}).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Icon(iconAlbum).Style(style.Width(18), style.Height(18), style.TextColor(ink))
				ui.Text(title).Style(style.FontSize(17), style.FontWeight(650), style.TextColor(ink))
			})
			// TODO(mygo 1.0): .TextColor(ink.Alpha(0.83)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Total listening")).Style(style.Margin(15, 0, 0, 0), style.FontSize(13), style.TextColor(ink.Alpha(0.83)))
			metric := ui.RichText(func() {}).Style(style.FontSize(size), style.FontWeight(750), style.TextColor(ink), style.FontFeatures("tnum"), style.LineHeight(1.2))
			// TODO(mygo 1.0): style.Transform has no Fade: fade with s.Opacity(1 - fade) (Fade 0.8 * b2f(!shown) was left out)
			// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
			// TODO(mygo 1.0): a transform's origin is an attribute in 1.0 (s.Origin(x, y), fractions of the box, its center when not set)
			metric.TransformOrigin(0, 1).AnimatePose(style.Transform{Scale: 1 - 0.07*b2f(!shown)}, ui.Snappy)
			metric.Children(func() {
				for _, token := range strings.Fields(stats[0].Value) {
					text := ui.Text(token + " ")
					if _, err := strconv.Atoi(token); err != nil {
						// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
						// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
						text.FontSize(size * 0.44).FontWeight(550)
					}
				}
			})
		})
		if len(stats) > 1 {
			ui.Row().Style(style.Wrap(true), style.Padding(14, inset), style.Gap(10)).Children(func() {
				for i, stat := range stats[1:] {
					ui.Column().Key(i).Style(style.Basis(88), style.Grow(1), style.Gap(4)).Children(func() {
						caption := Tf("%s listening", stat.Label)
						// TODO(mygo 1.0): .TextColor(ink.Alpha(0.75)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(caption).Style(style.TextColor(ink.Alpha(0.75)), style.FontSize(12))
						ui.Text(stat.Value).Style(style.FontSize(16), style.FontWeight(650), style.TextColor(ink))
						if stat.Hint != "" {
							// TODO(mygo 1.0): .TextColor(ink.Alpha(0.75)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(stat.Hint).Style(style.FontSize(11), style.TextColor(ink.Alpha(0.75)))
						}
					})
				}
			})
		}
	})
}

func (a *app) reportRecap(sec *music.Section, shown bool) {
	_, dates, _ := strings.Cut(sec.Title, " · ")
	a.reportHeading(T("Latest weekly report"), dates)
	if len(sec.Stats)+len(sec.Bars) == 0 {
		a.empty(sec.Empty)
		return
	}
	// 周报先说这一周听得怎样，再把歌曲、歌手和风格排在一起，不让普通数字拆散偏好卡。
	var facts, favorites []music.Stat
	for _, stat := range sec.Stats {
		if stat.Kind != "" {
			switch stat.Kind {
			case "song", "artist", "style":
				favorites = append(favorites, stat)
			default:
				facts = append(facts, stat)
			}
			continue
		}
		if isFavoriteStat(stat.Label) {
			favorites = append(favorites, stat)
		} else {
			facts = append(facts, stat)
		}
	}
	if len(facts) > 0 {
		ui.Row().Style(style.Wrap(true), style.Gap(12), style.Margin(14, 0, 0, 0)).Children(func() {
			for i, stat := range facts {
				ui.Column().Key(i).Style(style.Basis(152), style.Grow(1), style.MinWidth(0), style.Padding(5, 12), style.Gap(4)).Children(func() {
					// TODO(mygo 1.0): .Background(a.reportBlue()) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(4), style.Bottom(4), style.Width(3), style.Radius(2), style.Background(a.reportBlue()))
					// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(stat.Label).Style(style.FontSize(13), style.TextColor(a.pal.muted))
					ui.Text(stat.Value).Style(style.FontSize(24), style.FontWeight(700))
					if stat.Hint != "" {
						// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(stat.Hint).Style(style.FontSize(12), style.TextColor(a.pal.muted))
					}
				})
			}
		})
	}
	cols := max(1, min(3, int(a.pageWidth()/185)))
	if len(favorites) > 0 {
		// TODO(mygo 1.0): .Columns(cols) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(10), style.Margin(14, 0, 0, 0)).Children(func() {
			for i, stat := range favorites {
				icon := iconCharts
				switch statKind(&stat) {
				case "artist":
					icon = iconUser
				case "song":
					icon = iconNote
				case "style":
					icon = iconRadio
				}
				// TODO(mygo 1.0): .Background(a.reportBlue().Alpha(0.09).Over(a.pal.bg)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Key(i).Style(style.MinWidth(0), style.Padding(16), style.Gap(7), style.Radius(12), style.Background(a.reportBlue().Alpha(0.09).Over(a.pal.bg))).Children(func() {
					ui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
						// TODO(mygo 1.0): .TextColor(a.reportBlue()) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Icon(icon).Style(style.Width(15), style.Height(15), style.TextColor(a.reportBlue()))
						// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(stat.Label).Style(style.FontSize(12), style.TextColor(a.pal.muted))
					})
					ui.Text(stat.Value).Style(style.FontSize(21), style.FontWeight(650), style.LineHeight(1.25))
					if stat.Hint != "" {
						// TODO(mygo 1.0): .TextColor(a.pal.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(stat.Hint).Style(style.FontSize(12), style.TextColor(a.pal.muted))
					}
				})
			}
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(sec.Bars) > 0 {
		ui.Column().Style(style.Margin(12, 0, 0, 0)).Children(func() {
			a.reportPanel(func() {
				a.reportHeading(T("Listening by hour"), T("minutes"))
				a.reportChart(sec.Bars, shown)
			})
		})
	}
}

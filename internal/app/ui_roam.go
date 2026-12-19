package app

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// roamState 是聚合漫游页上的选择：每个来源勾了哪些站点、每条轨道每轮取几首，
// 以及取数与混排的临时状态。播放仍由播放器的电台队列承担，这里只保存配置和展示状态。
type roamState struct {
	picks    map[string][]string      // 来源 -> 勾选的站点 ID，按目录顺序混排；
	weights  map[string]int           // 轨道键 -> 每轮取几首，1–3
	closed   map[string]bool          // 用户主动关掉的来源，站点晚到也不自动补回
	config   *ui.Signal[bool]         // 来源配置弹层打开
	starting bool                     // 正在等第一批推荐
	started  bool                     // 首批已开播
	epoch    uint64                   // 本轮启动，丢弃上一轮迟到的回包
	buf      map[string][]music.Track // 每条轨道尚未用完的批次
	seen     map[string]bool          // 已入队的曲目键，避免续取重复
	errs     map[string]string        // 每条轨道最近一次失败，只影响该行
}

// roamSources 是能提供站点续流的已启用来源。
func (a *app) roamSources() []*library {
	var out []*library
	for _, lib := range a.libs {
		if lib.can("stations") && lib.can("stationNext") {
			out = append(out, lib)
		}
	}
	return out
}

// ensureRoam 给还没勾过站点的来源勾上第一个、每条轨道频率 1；站点异步加载完后
// 也能自动补上。用户主动关掉的来源记在 closed 里，不再补默认值。选择跨重启保留。
func (a *app) ensureRoam() {
	st := &a.roam
	if st.picks == nil {
		st.picks = map[string][]string{}
		for id, picks := range a.settings.RoamPicks {
			if len(picks) > 0 {
				st.picks[id] = append([]string(nil), picks...)
			}
		}
	}
	if st.weights == nil {
		st.weights = map[string]int{}
		for key, weight := range a.settings.RoamWeights {
			st.weights[key] = weight
		}
	}
	if st.closed == nil {
		st.closed = map[string]bool{}
		for id, closed := range a.settings.RoamClosed {
			st.closed[id] = closed
		}
	}
	changed := false
	for _, lib := range a.roamSources() {
		// 旧版按来源记频率，搬到这个来源的每条轨道上，旧键随即删掉。
		legacy, hadLegacy := st.weights[lib.id]
		if hadLegacy {
			delete(st.weights, lib.id)
			changed = true
		}
		if st.closed[lib.id] {
			continue
		}
		if len(st.picks[lib.id]) == 0 && len(lib.stations) > 0 {
			st.picks[lib.id] = []string{lib.stations[0].ID}
			changed = true
		}
		for _, id := range st.picks[lib.id] {
			key := roamLane(lib.id, id)
			if _, ok := st.weights[key]; !ok {
				weight := 1
				if hadLegacy {
					weight = min(3, max(1, legacy))
				}
				st.weights[key] = weight
				changed = true
			}
		}
	}
	if changed {
		a.saveRoamConfig()
	}
}

// saveRoamConfig 把来源选择写回设置，重启后接着用同一套来源。
func (a *app) saveRoamConfig() {
	a.settings.RoamPicks = a.roam.picks
	a.settings.RoamWeights = a.roam.weights
	a.settings.RoamClosed = a.roam.closed
	a.settings.save()
}

// roamSelected 是参与漫游的来源，按侧栏顺序。
func (a *app) roamSelected() []*library {
	var out []*library
	for _, lib := range a.roamSources() {
		if len(a.roam.picks[lib.id]) > 0 {
			out = append(out, lib)
		}
	}
	return out
}

// roamPicksOf 是一个来源勾选的站点，按目录顺序；目录里没有的旧选择排在后面，
// 免得换目录时静默丢掉听众的选择。
func (a *app) roamPicksOf(lib *library) []roamPick {
	ids := a.roam.picks[lib.id]
	if len(ids) == 0 {
		return nil
	}
	out := make([]roamPick, 0, len(ids))
	for _, st := range lib.stations {
		if slices.Contains(ids, st.ID) {
			out = append(out, roamPick{lib, st.ID})
		}
	}
	for _, id := range ids {
		if !slices.ContainsFunc(out, func(p roamPick) bool { return p.stID == id }) {
			out = append(out, roamPick{lib, id})
		}
	}
	return out
}

// roamPickName 是轨道在界面上的站点名，目录里没有时退回站点 ID。
func (a *app) roamPickName(pick roamPick) string {
	for _, st := range pick.lib.stations {
		if st.ID == pick.stID {
			return st.Name
		}
	}
	return pick.stID
}

// roamOff 关掉一个来源：清空它的站点和频率，记下关闭免得站点晚到又自动补回。
func (a *app) roamOff(lib *library) {
	for _, pick := range a.roamPicksOf(lib) {
		delete(a.roam.weights, pick.key())
		delete(a.roam.errs, pick.key())
	}
	delete(a.roam.picks, lib.id)
	a.roam.closed[lib.id] = true
	a.saveRoamConfig()
}

// roamToggle 勾上或取消一个站点；取消到空就等于关掉这个来源。
func (a *app) roamToggle(lib *library, stationID string) {
	key := roamLane(lib.id, stationID)
	picks := a.roam.picks[lib.id]
	if !slices.Contains(picks, stationID) {
		a.roam.picks[lib.id] = append(picks, stationID)
		if _, ok := a.roam.weights[key]; !ok {
			a.roam.weights[key] = 1
		}
		delete(a.roam.closed, lib.id)
		a.saveRoamConfig()
		return
	}
	delete(a.roam.weights, key)
	delete(a.roam.errs, key)
	rest := slices.DeleteFunc(slices.Clone(picks), func(id string) bool { return id == stationID })
	if len(rest) == 0 {
		a.roamOff(lib)
		return
	}
	a.roam.picks[lib.id] = rest
	a.saveRoamConfig()
}

// roamWeightLabel 是权重档位的文字，和 myMusic 一样用“普通/较多/更多”。
func roamWeightLabel(weight int) string {
	switch {
	case weight >= 3:
		return T("Most often")
	case weight == 2:
		return T("More often")
	default:
		return T("Normal")
	}
}

// roamStatus 是卡片标题下的一句话状态。
func (a *app) roamStatus() string {
	switch {
	case a.roam.starting:
		return T("Getting recommendations…")
	case a.roamLive():
		return T("Roaming")
	case len(a.roamSelected()) == 0:
		return T("No sources selected yet")
	default:
		return T("Sources play in turn, one after another")
	}
}

// roamPage 是聚合漫游页：顶部状态卡，漫游中再显示当前歌曲，下方是各平台自己的漫游入口。
func (a *app) roamPage() {
	a.ensureRoam()
	a.scrollPage(func() {
		// 矮窗直接用状态卡上的页名，避免重复标题挤掉首屏的选台入口。
		// 页面只随 pageRev 重建；换歌、换电台和队列变化要靠这里让舞台跟着换。
		ui.Dynamic(func() {
			a.ps.radio.Get()
			a.ps.track.Get()
			a.ps.queueRev.Get()
			a.roamStage()
		})
		a.roamPlatforms()
	})
}

// roamStage 是页首的封面舞台：左边是标题、状态、来源和操作，右边叠着参与混排的封面——
// 闲置时是各站点的封面，漫游中是当前歌曲和下一首；底色取自同一张封面的光晕。
func (a *app) roamStage() {
	size, pad := float32(176), float32(28)
	if compactCollection() {
		size, pad = 124, 20
	}
	var tr *music.Track
	if a.roamLive() {
		tr = a.pl.Current()
	}
	picks := a.roamPicks()
	// 底色跟着封面走：漫游中取当前歌曲，闲置时取第一条轨道的站点。
	art := ""
	switch {
	case tr != nil:
		art = tr.Album.ImageURL
	case len(picks) > 0:
		art = a.roamPickArt(picks[0])
	}
	bg := ui.NewMemo(func() *ui.Bitmap { return backdrop(a.art.watch(sized(art, 600), true)) })
	in := artIn(bg.Get)
	stage := ui.Box().Key("roam-stage").Style(s.Padding(pad), s.Radius(24), s.Background(s.Hex("#232328")), s.TextColor(white), s.Shadow(s.BoxShadow{X: 0, Y: 18, Blur: 44, Spread: -16, Color: a.pal.cardShade}))
	stage.Children(func() {
		artImage(bg.Get, 24, in)
		// 压一层暗角，亮封面上文字和按钮也读得清。
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Radius(24), ui.GradientFill(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
			{Color: s.RGBA(0, 0, 0, 0.5), At: 0},
			{Color: s.RGBA(0, 0, 0, 0.2), At: 1},
		}}))
		ui.Row().Style(s.Gap(pad), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Text(T("Blend your sources into one endless station")).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(white.Alpha(0.72)))
				pageTitle(T("Mixed Radio"))
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Icon(iconRadio).Style(s.Width(14), s.Height(14), s.TextColor(white.Alpha(0.75)))
					ui.Text(a.roamStatus()).Style(s.FontSize(13), s.TextColor(white.Alpha(0.75)), s.SingleLine(true))
				})
				if tr != nil {
					a.roamUpcomingLine()
				} else {
					a.roamSummary(white.Alpha(0.92), white.Alpha(0.62), white)
				}
				ui.Row().Style(s.Wrap(true), s.Gap(10), s.Align(s.Center), s.Margin(10, 0, 0, 0)).Children(func() {
					label := T("Start Roaming")
					switch {
					case a.roam.starting:
						label = T("Getting ready…")
					case a.roamLive():
						label = T("View Playing")
					case len(a.roamSelected()) == 0:
						label = T("Choose Sources")
					}
					pillButton(iconPlay, label, white, s.Hex("#1d1d1f")).Key("roam-start").Style(s.Radius(999), s.Hover(s.Background(s.RGB(232, 232, 236)))).OnClick(func() {
						switch {
						case a.roam.starting:
							// 第一批还在路上，再点没有意义。
						case a.roamLive():
							a.nowPlaying.Set(true)
						case len(a.roamSelected()) == 0:
							ensureSignal(&a.roam.config).Set(true)
						default:
							a.startRoam()
						}
					})
					if len(picks) > 0 || a.roamLive() || a.roam.starting {
						pillButton(nil, T("Configure Sources"), white.Alpha(0.16), white).Key("roam-configure").Style(s.Radius(999)).OnClick(func() {
							ensureSignal(&a.roam.config).Set(true)
						})
					}
					if a.roamLive() {
						pillButtonWith(func() { refreshIcon(14, a.refreshing("roam")) }, T("Refresh"), white.Alpha(0.16), white).Key("roam-refresh").Style(s.Radius(999)).Disabled(a.refreshing("roam")).OnClick(func() {
							a.refreshRoam()
						})
					}
				})
				if note := a.roamErrorNote(); note != "" {
					ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Margin(4, 0, 0, 0)).Children(func() {
						ui.Text(note).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(12), s.TextColor(s.RGB(240, 190, 110)), s.MaxLines(2))
						retry := ui.ButtonBase().Key("roam-retry").Style(s.Height(28), s.Padding(0, 10, 0, 10), s.Radius(7), s.Align(s.Center), s.Background(white.Alpha(0.16))).Label(T("Retry"))
						retry.Children(func() {
							ui.Text(T("Retry")).Style(s.FontSize(12), s.TextColor(white))
						})
						retry.OnClick(func() {
							a.retryRoam()
						})
					})
				}
			})
			ui.Box().Style(s.NoShrink(true)).Children(func() {
				switch {
				case tr != nil:
					a.radioCovers(tr, "", size)
				case len(picks) > 0:
					a.roamLaneCovers(picks, size)
				default:
					a.radioCovers(nil, "", size)
				}
			})
		})
	})
}

// roamSummary 是参与漫游的来源和站点，一行写完：来源名用淡色，站点名用亮色。
func (a *app) roamSummary(ink, dim, mark s.Color) {
	ui.Row().Style(s.Wrap(true), s.Gap(7), s.Align(s.Center)).Children(func() {
		for i, lib := range a.roamSelected() {
			if i > 0 {
				ui.Text("·").Style(s.FontSize(12), s.TextColor(dim))
			}
			picks := a.roamPicksOf(lib)
			ui.Text(lib.name()).Style(s.FontSize(12), s.TextColor(dim))
			ui.Text(a.roamPickName(picks[0])).Style(s.FontSize(13), s.TextColor(ink))
			if len(picks) == 1 && a.roam.weights[picks[0].key()] > 1 {
				ui.Text("（"+roamWeightLabel(a.roam.weights[picks[0].key()])+"）").Style(s.FontSize(12), s.TextColor(dim))
			}
			if len(picks) > 1 {
				ui.Text(fmt.Sprintf("+%d", len(picks)-1)).Style(s.FontSize(11), s.TextColor(mark), s.Padding(2, 6), s.Radius(999), s.Background(mark.Alpha(0.16)))
			}
		}
	})
}

// roamUpcomingLine 写出接下来几首来自哪些平台：聚合漫游的重点就是交错，舞台上直接看得见。
func (a *app) roamUpcomingLine() {
	next := a.roamUpcoming(3)
	if len(next) == 0 {
		return
	}
	ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text(T("Up next")).Style(s.FontSize(12), s.TextColor(white.Alpha(0.62)))
		for i, tr := range next {
			if i > 0 {
				ui.Text("›").Style(s.FontSize(12), s.TextColor(white.Alpha(0.45)))
			}
			ui.Text(a.roamSourceName(tr.Source)).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(white.Alpha(0.92)), s.SingleLine(true))
		}
	})
}

// roamUpcoming 是接下来要播的几首歌，按播放顺序。
func (a *app) roamUpcoming(n int) []music.Track {
	order, at := a.pl.PlayOrder()
	queue := a.pl.Queue()
	var out []music.Track
	for i := at + 1; i < len(order) && len(out) < n; i++ {
		out = append(out, queue[order[i]])
	}
	return out
}

// roamSourceName 是歌曲所属平台的显示名。
func (a *app) roamSourceName(src string) string {
	if lib := a.libOf(src); lib != nil {
		return lib.name()
	}
	return src
}

// roamPickArt 是一条轨道的站点封面，没有封面时返回空串。
func (a *app) roamPickArt(pick roamPick) string {
	for _, st := range pick.lib.stations {
		if st.ID == pick.stID {
			return st.ImageURL
		}
	}
	return ""
}

// roamLaneCovers 把参与混排的站点封面叠成一排：每张压住前一张的一截，多出来的记成 +N。
// 点它等于点「调整来源」。
func (a *app) roamLaneCovers(picks []roamPick, size float32) {
	const shown = 4
	step := size * 0.46
	n := min(len(picks), shown)
	tiles := n
	if len(picks) > n {
		tiles++
	}
	stack := ui.ButtonBase().Key("roam-lanes").Style(s.Width(size+step*float32(tiles-1)), s.Height(size)).Label(T("Configure Sources")).FocusRing(false)
	stack.Style(s.Hover(s.Scale(1.02)), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
	stack.Children(func() {
		// 从后往前画，前面的盖住后面的。
		for i := tiles - 1; i >= 0; i-- {
			// 后面的牌只露出右边一条，没有封面的图标和 +N 记在露出的这一条里居中。
			inset := float32(0)
			if i > 0 {
				inset = size - step
			}
			tile := ui.Box().Key(picks[i].widgetKey()).Style(s.Position(s.Absolute), s.Left(step*float32(i)), s.Top(0), s.Width(size), s.Height(size), s.PaddingLeft(inset), s.Radius(16), s.Align(s.Center), s.Justify(s.Center), s.Background(white.Alpha(0.12)), s.Shadow(s.BoxShadow{X: 0, Y: 14, Blur: 30, Spread: -10, Color: s.RGBA(0, 0, 0, 0.5)}))
			tile.Children(func() {
				switch {
				case i >= n:
					ui.Text(fmt.Sprintf("+%d", len(picks)-n)).Style(s.FontSize(size*0.22), s.FontWeight(700), s.TextColor(white.Alpha(0.9)))
				case a.roamPickArt(picks[i]) != "":
					a.coverFill(a.roamPickArt(picks[i]), 400, 16)
				default:
					ui.Icon(iconRadio).Style(s.Width(size*0.36), s.Height(size*0.36), s.TextColor(white.Alpha(0.8)))
				}
			})
		}
	})
	stack.OnClick(func() {
		ensureSignal(&a.roam.config).Set(true)
	})
}

// amber 是来源错误提示的颜色，浅色下深些，深色下亮些。
func amber(p palette) s.Color {
	if p.dark {
		return s.RGB(230, 176, 96)
	}
	return s.RGB(150, 100, 20)
}

// roamErrorNote 把各来源的错误合成一段，格式与 myMusic 一致：来源：错误。
// roamErrorNote 把整条来源都取不到歌的错误合成一段，格式与 myMusic 一致：来源：错误。
// 只有部分站点失败时不占这条汇总，各自的卡片里已经有一行。
func (a *app) roamErrorNote() string {
	var lines []string
	for _, lib := range a.roamSources() {
		if msg := a.roamSourceErr(lib); msg != "" {
			lines = append(lines, lib.name()+"："+msg)
		}
	}
	return strings.Join(lines, "\n")
}

// roamSourceErr 是整条来源都失败时的错误；还有任一站点能给歌就不算。
func (a *app) roamSourceErr(lib *library) string {
	picks := a.roamPicksOf(lib)
	if len(picks) == 0 {
		return ""
	}
	for _, pick := range picks {
		if a.roam.errs[pick.key()] == "" {
			return ""
		}
	}
	return a.roam.errs[picks[0].key()]
}

// roamPlatforms 是各平台自己的漫游入口：每个有站点的来源一组站点卡，点了播单源电台。
// 没有站点的平台不在这里占位，要改它们去「调整来源」。
func (a *app) roamPlatforms() {
	libs := a.roamSources()
	if len(libs) == 0 {
		return
	}
	p := a.pal
	heading, reading := false, false
	for _, lib := range libs {
		if len(lib.stations) == 0 && lib.stationsErr == "" {
			reading = reading || !lib.stationsOnce
			continue
		}
		if !heading {
			a.section(T("Roam One Source"))
			heading = true
		}
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Margin(0, 6, 10, 0)).Children(func() {
			ui.Text(lib.name()).Style(s.FontSize(14), s.FontWeight(600))
			if lib.signedOut() {
				ui.Text(T("Sign in to use this source")).Style(s.FontSize(12), s.TextColor(p.muted))
			} else if len(lib.stations) > 0 {
				ui.Text(Tf("%d stations", len(lib.stations))).Style(s.FontSize(12), s.TextColor(p.faint))
			}
		})
		if len(lib.stations) == 0 {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(lib.stationsErr).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12.5), s.TextColor(p.muted), s.MaxLines(2))
				ui.Button(T("Retry")).Label(T("Retry") + " · " + lib.name()).OnClick(func() {
					a.loadStations(lib)
					bump(a.pageRev)
				})
			})
			continue
		}
		// 站点没有封面时不摆灰色大方块，改成紧凑的行。
		if slices.ContainsFunc(lib.stations, func(st music.Station) bool { return st.ImageURL == "" }) {
			a.roamStationRows(lib)
		} else {
			a.stationGrid(lib)
		}
		ui.Box().Style(s.Height(18))
	}
	if heading {
		return
	}
	msg := T("No source has stations yet")
	if reading {
		msg = T("Reading stations…")
	}
	ui.Text(msg).Style(s.FontSize(13), s.TextColor(p.muted), s.Padding(24, 6))
}

// roamStationRows 是没有封面的站点的入口：一排紧凑的行，点一行播这个站点。
func (a *app) roamStationRows(lib *library) {
	ui.Box().Style(a.cardGrid(len(lib.stations), 220), s.Gap(8)).Children(func() {
		for i := range lib.stations {
			st := &lib.stations[i]
			a.coverChoice(a.pal, iconRadio, st.ImageURL, st.Name, st.Description).
				Key(st.ID).Style(s.Background(a.pal.subtle), s.Hover(s.Background(a.pal.hover)), hoverColor120).
				OnClick(func() { a.playStation(lib, st) })
		}
	})
}

// roamConfigView 是来源配置弹层：每个平台一张卡，选站点、频率或关闭。
func (a *app) roamConfigView() {
	c := ui.Current()
	p := a.pal
	a.dialog(ensureSignal(&a.roam.config), func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		// 深色下内容底与遮罩几乎同色，用侧栏底色把面板托起来。
		surface := p.bg
		if p.dark {
			surface = p.sidebar
		}
		panel.Style(s.Width(func() float32 { return min(560, max(1, c.Size().Get().Width-40)) }), s.Padding(18), s.Gap(12), s.Radius(18),
			s.Background(surface), s.BorderWidth(1), s.BorderColor(p.hairline), s.Shadow(s.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: s.RGBA(0, 0, 0, 0.4)}))
		ui.Row().Key("roam-config-title").Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(T("Mixed Radio Sources")).Style(s.FontSize(16), s.FontWeight(700))
				ui.Text(T("One or more stations per source, saved as you choose")).Style(s.FontSize(12), s.TextColor(p.muted))
			})
			iconButton(iconX, 16, p.muted, T("Close")).Key("roam-config-close").OnClick(func() { ensureSignal(&a.roam.config).Set(false) })
		})
		ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(T("Songs per Refresh")).Style(s.FontSize(13), s.FontWeight(600))
			labels := make([]string, len(roamBatchOptions))
			for i, n := range roamBatchOptions {
				labels[i] = Tf("%d songs", n)
			}
			at := slices.Index(roamBatchOptions, a.settings.roamBatchOf())
			segmented(&at, func(i int) {
				a.settings.RoamBatch = roamBatchOptions[i]
				a.settings.save()
			}, labels...).Label(T("Songs per Refresh"))
		})
		// 让站点列表独立滚动，来源再多也留出标题和关闭按钮。
		ui.ScrollView().Key("roam-config-list").Style(s.MaxHeight(func() float32 {
			return min(480, max(80, c.Size().Get().Height-212))
		}), s.Gap(10), s.MarginRight(-10), s.PaddingRight(10)).Children(func() {
			// 选中、错误和新加载的站点都随目录刷新。
			ui.Dynamic(func() {
				a.pageRev.Get()
				sources := a.roamSources()
				for _, lib := range sources {
					a.roamSourceCard(lib)
				}
				if len(sources) == 0 {
					ui.Text(T("No source can roam yet")).Style(s.FontSize(13), s.TextColor(p.muted), s.Padding(8, 10))
				}
			})
		})
		note := T("Personal recommendations need a signed-in account; sources that can't answer are skipped and the rest keep playing.")
		if a.roamLive() {
			note = T("Changing sources won't interrupt the song playing; it applies to the next songs.")
		}
		ui.Text(note).Style(s.FontSize(12), s.TextColor(p.muted))
	})
}

// roamSourceCard 是配置弹层里的一个来源：开关、勾选的站点、每条轨道的频率。
func (a *app) roamSourceCard(lib *library) {
	p := a.pal
	picks := a.roam.picks[lib.id]
	ui.Column().Key(lib.id).Style(s.Padding(10, 12), s.Gap(4), s.Radius(12), s.Background(p.subtle), s.BorderWidth(1), s.BorderColor(p.hairline)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			if len(lib.stations) > 0 || len(picks) > 0 {
				// 开关是来源的总闸：打开先选第一个站点，关掉清空这个来源的站点。
				on := ui.NewSignal(len(picks) > 0)
				ui.Switch(on, "").Label(T("Enabled") + " · " + lib.name()).Key("roam-on-" + lib.id).OnChange(func() {
					if on.Peek() {
						if len(a.roam.picks[lib.id]) == 0 && len(lib.stations) > 0 {
							a.roamToggle(lib, lib.stations[0].ID)
						}
					} else {
						a.roamOff(lib)
					}
					bump(a.pageRev)
				})
			}
			a.sourceIcon(lib, p.muted)
			ui.Text(lib.name()).Style(s.FontSize(14), s.FontWeight(650), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
			if len(picks) > 0 {
				ui.Text(T("How often")).Style(s.Width(140), s.FontSize(12), s.TextColor(p.muted), s.TextAlign(s.Center))
			}
		})
		if len(lib.stations) == 0 && len(picks) == 0 {
			msg := T("This source has no stations")
			if lib.stationsErr != "" {
				msg = lib.stationsErr
			} else if !lib.stationsOnce {
				msg = T("Reading stations…")
			}
			ui.Text(msg).Style(s.FontSize(12), s.TextColor(p.muted), s.MaxLines(2)).TooltipTruncated()
			return
		}
		if lib.signedOut() {
			ui.Text(T("Not signed in, recommendations need an account")).Style(s.FontSize(12), s.TextColor(p.muted))
		}
		for _, st := range lib.stations {
			a.roamStationRow(roamPick{lib, st.ID}, st.Name, st.Description, slices.Contains(picks, st.ID))
		}
		// 插件换目录后保留旧选择，也要能在这里取消它。
		for _, id := range picks {
			if !slices.ContainsFunc(lib.stations, func(st music.Station) bool { return st.ID == id }) {
				a.roamStationRow(roamPick{lib, id}, id, "", true)
			}
		}
	})
}

func (a *app) roamStationRow(pick roamPick, name, description string, checked bool) {
	p := a.pal
	key := pick.key()
	ui.Row().Key(pick.widgetKey()).Style(s.Align(s.Center), s.PaddingLeft(20), s.Gap(8), s.MinHeight(32)).Children(func() {
		station := ui.Checkbox(ui.NewSignal(checked), "").Label(name).Style(s.Grow(1), s.MinWidth(0), s.Shrink(1)).Children(func() {
			ui.Text(name).Style(s.FontSize(13), s.MinWidth(0), s.Shrink(1), s.SingleLine(true)).TooltipTruncated()
		}).OnChange(func() {
			a.roamToggle(pick.lib, pick.stID)
			bump(a.pageRev)
		})
		if description != "" {
			station.Tooltip(description)
		}
		if !checked {
			return
		}
		labels := []string{roamWeightLabel(1), roamWeightLabel(2), roamWeightLabel(3)}
		value := ui.NewSignal(labels[min(3, max(1, a.roam.weights[key]))-1])
		ui.Select(value, labels).Label(T("How often") + " · " + name).Style(s.Width(120)).OnChange(func() {
			i := slices.Index(labels, value.Peek())
			if i < 0 {
				return
			}
			a.roam.weights[key] = i + 1
			a.saveRoamConfig()
			bump(a.pageRev)
		})
	})
	if msg := a.roam.errs[key]; checked && msg != "" {
		ui.Text(msg).Style(s.PaddingLeft(44), s.FontSize(12), s.TextColor(amber(p)), s.MaxLines(2)).Tooltip(msg)
	}
}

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

const roamColumnGap = 28

func roamStageWidth(w float32) float32 { return min(344, w*.36) }

// 选台和待播共用右栏。只有漫游时才订阅队列变化，播放进度不重建整页。
func (a *app) roamPage() {
	a.ensureRoam()
	a.scrollPage(func() {
		ui.Dynamic(func() {
			a.ps.radio.Get()
			live := a.roamLive()
			if live {
				a.ps.track.Get()
				a.ps.queueRev.Get()
			}
			w := a.pageWidth()
			small := w < 570
			short := ui.Current().Size().Get().Height < 700
			width, gap := roamStageWidth(w), float32(roamColumnGap)
			layout := ui.Row().Style(s.Align(s.Start), s.MarginX(12))
			if small {
				layout.Style(s.Direction(s.Vertical), s.Align(s.Stretch))
				width, gap = w, 14
			}
			layout.Style(s.Gap(gap)).Children(func() {
				a.roamStage(width, small, short)
				remaining := w
				body := ui.Column().Style(s.MinWidth(0), s.Gap(12))
				if !small {
					body.Style(s.Grow(1), s.Basis(0))
					remaining -= width + gap
				}
				body.Children(func() {
					if live {
						a.roamUpcomingList()
					}
					a.roamPlatforms(remaining, short)
				})
			})
		})
	})
}

func (a *app) roamStage(width float32, horizontal, short bool) {
	p, picks := a.pal, a.roamPicks()
	var tr *music.Track
	if a.roamLive() {
		tr = a.pl.Current()
	}
	pad, size, font := float32(22), min(188, width*.55), float32(30)
	if short || width < 280 {
		pad, size, font = 14, min(120, width*.52), 22
	}
	if horizontal {
		size = min(105, width*.23)
	}
	card := ui.Column().Key("roam-stage").Style(s.Width(width), s.NoShrink(true), s.Background(p.subtle), s.Radius(18), s.Padding(pad), s.Gap(pad), s.Align(s.Center))
	if horizontal {
		card.Style(s.Direction(s.Horizontal))
	}
	card.Children(func() {
		a.roamLaneCovers(picks, tr, size)
		details := ui.Column().Style(s.Gap(7), s.MinWidth(0), s.Align(s.Center))
		if horizontal {
			details.Style(s.Grow(1), s.Basis(0), s.Align(s.Start))
		} else {
			details.Style(s.Width(s.Fill))
		}
		details.Children(func() {
			title, sub := T("Mixed Radio"), T("No sources selected yet")
			if len(picks) > 0 {
				sub = Tf("%d stations · %d songs per refresh", len(picks), a.settings.roamBatchOf())
			}
			if tr != nil {
				ui.Text(T("Roaming")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.accent))
				title, sub = tr.Name, a.roamSourceName(tr.Source)
				if artist := tr.ArtistNames(); artist != "" {
					sub = artist + " · " + sub
				}
			}
			pageTitle(title).Style(s.FontSize(font), s.MaxWidth(s.Percent(100)), s.SingleLine(true)).TooltipTruncated()
			ui.Text(sub).Style(s.MaxWidth(s.Percent(100)), s.SingleLine(true), s.FontSize(12), s.TextColor(p.muted)).TooltipTruncated()
			ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(6), s.MarginTop(5)).Children(func() {
				label := T("Start Roaming")
				switch {
				case a.roam.starting:
					label = T("Getting ready…")
				case a.roamLive():
					label = T("View Playing")
				case len(picks) == 0:
					label = T("Choose Sources")
				}
				capsuleButton(iconPlay, label, p.text, p.bg).Key("roam-start").Disabled(a.roam.starting).OnClick(func() {
					if a.roamLive() {
						a.nowPlaying.Set(true)
					} else {
						a.startRoam()
					}
				})
				if a.roamLive() && len(picks) > 0 {
					busy := a.refreshing("roam")
					iconButtonWith(func() { refreshIcon(15, busy) }, 15, p.muted, T("Refresh")).Key("roam-refresh").Disabled(busy).OnClick(func() { a.refreshRoam() })
				}
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.MarginTop(5)).Children(func() {
				ui.Box().Style(s.Height(1), s.Background(p.hairline))
				ui.Row().Style(s.Align(s.Center)).Children(func() {
					ui.Text(T("How often")).Style(s.FontSize(12), s.TextColor(p.muted), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
					ui.Spacer()
					a.sectionMore(T("Configure Sources")).Key("roam-configure").OnClick(func() { ensureSignal(&a.roam.config).Set(true) })
				})
				if len(picks) > 0 {
					a.roamRatio(picks)
				}
			})
			if note := a.roamErrorNote(); note != "" {
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
					ui.Text(note).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(amber(p)), s.MaxLines(2)).TooltipTruncated()
					actionButton(T("Retry")).Key("roam-retry").OnClick(a.retryRoam)
				})
			}
		})
	})
}

// 刻度表示各站每轮的推荐权重。歌曲不足、去重时的实际播放比例会有差异。
func (a *app) roamRatio(picks []roamPick) {
	total := 0
	for _, pick := range picks {
		total += min(3, max(1, a.roam.weights[pick.key()]))
	}
	p := a.pal
	colors := []s.Color{p.accent, s.RGB(164, 119, 181), s.RGB(211, 112, 74), s.RGB(40, 158, 143)}
	ui.Box().Style(s.Height(22)).Draw(func(painter *ui.Painter, r ui.Rect) {
		x := r.X
		for i, pick := range picks {
			n := min(3, max(1, a.roam.weights[pick.key()]))
			end := x + r.W*float32(n)/float32(total)
			for tick := x; tick < end-1; tick += 5 {
				painter.Fill(ui.Rect{X: tick, Y: r.Y, W: min(2, end-tick), H: r.H}, colors[i%len(colors)], 1)
			}
			x = end
		}
	})
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		for i, pick := range picks[:min(len(picks), 3)] {
			ui.Box().Style(s.Width(5), s.Height(5), s.NoShrink(true), s.Radius(3), s.Background(colors[i]))
			ui.Text(a.roamPickName(pick)).Style(s.FontSize(12), s.TextColor(p.muted), s.Grow(1), s.MinWidth(0), s.Shrink(1), s.SingleLine(true)).Tooltip(pick.lib.name() + " · " + a.roamPickName(pick))
			if weight := a.roam.weights[pick.key()]; weight > 1 && len(picks) == 1 {
				ui.Text("（"+roamWeightLabel(weight)+"）").Style(s.FontSize(12), s.TextColor(p.muted))
			}
			if i == 2 && len(picks) > 3 {
				ui.Text(fmt.Sprintf("+%d", len(picks)-3)).Style(s.FontSize(12), s.TextColor(p.accent))
			}
		}
	})
}

func (a *app) roamUpcomingList() {
	order, at := a.pl.PlayOrder()
	if at < 0 || at+1 >= len(order) {
		return
	}
	ui.Row().Style(s.Align(s.Center)).Children(func() {
		pageTitle(T("Up next")).Style(s.FontSize(19))
		ui.Spacer()
		a.sectionMore(T("See All")).OnClick(func() {
			a.queueDrawer.shown, a.queueDrawer.topID = 0, 0
			a.queueOpen.Set(true)
		})
	})
	ui.Column().Style(s.Gap(2), s.MarginBottom(16)).Children(func() {
		queue := a.pl.Queue()
		for _, i := range order[at+1 : min(at+9, len(order))] {
			tr, id := &queue[i], a.pl.QueueEntryID(i)
			ui.Row().Key(id).Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				// 同一首可能在队列中出现多次，跳转须绑定这一次入队的位置。
				b := a.coverChoice(a.pal, iconNote, tr.Album.ImageURL, tr.Name, tr.ArtistNames()).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Hover(s.Background(a.pal.hover)))
				b.ContextMenu(a.songItems(tr, "")).OnClick(func() { a.pl.JumpQueued(id) })
				ui.Text(a.roamSourceName(tr.Source)).Style(s.FontSize(12), s.TextColor(a.pal.muted), s.MaxWidth(100), s.SingleLine(true)).TooltipTruncated()
				if tr.Length() > 0 {
					ui.Text(clock(tr.Length())).Style(s.Width(38), s.FontSize(12), s.TextAlign(s.End), s.TextColor(a.pal.muted))
				}
				a.songMoreButton(tr, "", 14, a.pal.muted, T("More"), false)
			})
		}
	})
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

// 用前三张站点封面做唱片叠放，漫游中显示实际正在播放的封面。
func (a *app) roamLaneCovers(picks []roamPick, tr *music.Track, size float32) {
	if tr != nil {
		url := tr.Album.ImageURL
		a.cover(url, 600, size, 14).Style(a.coverShadow(url)).ContextMenu(a.songItems(tr, ""))
		return
	}
	if len(picks) == 0 {
		a.coverWith("", 0, size, 14, iconRadio)
		return
	}
	n := min(3, len(picks))
	step := size * .12
	stack := ui.ButtonBase().Key("roam-lanes").Style(s.Width(size+step*float32(n-1)), s.Height(size+12), s.Radius(14)).Label(T("Choose Station"))
	if !ui.Current().Preferences().ReduceMotion {
		stack.Style(s.Hover(s.Scale(1.025)), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
	}
	stack.Children(func() {
		for i := n - 1; i >= 0; i-- {
			url := a.roamPickArt(picks[i])
			angle := float64(0)
			if n > 1 {
				angle = float64(i*8 - 4)
			}
			a.coverWith(url, 400, size, 13, iconRadio).Key(picks[i].widgetKey()).Style(s.Position(s.Absolute), s.Top(6), s.Left(step*float32(i)), s.Rotate(angle), s.Background(a.pal.sidebar), a.coverShadow(url))
		}
	})
	stack.OnClick(func() { ensureSignal(&a.roam.config).Set(true) })
}

// amber 是来源错误提示的颜色，浅色下深些，深色下亮些。
func amber(p palette) s.Color {
	if p.dark {
		return s.RGB(230, 176, 96)
	}
	return s.RGB(150, 100, 20)
}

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

// 单独播放与加入混排分开命中，选台不打断当前播放。
func (a *app) roamPlatforms(width float32, short bool) {
	p := a.pal
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		pageTitle(T("Listen separately")).Style(s.FontSize(19), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
		if a.can("stations") {
			a.sectionMore(T("Radio")).OnClick(func() { a.open(route{page: pageStations}) })
		}
	})
	reading, failed := false, false
	type entry struct {
		lib *library
		st  *music.Station
	}
	var stations []entry
	for _, lib := range a.roamSources() {
		if len(lib.stations) == 0 {
			if lib.stationsErr == "" {
				reading = reading || !lib.stationsOnce
				continue
			}
			failed = true
			ui.Row().Key(lib.id).Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(lib.name()+" · "+lib.stationsErr).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12.5), s.TextColor(p.muted), s.MaxLines(2)).TooltipTruncated()
				actionButton(T("Retry")).Label(T("Retry") + " · " + lib.name()).OnClick(func() {
					a.loadStations(lib)
					bump(a.pageRev)
				})
			})
			continue
		}
		for i := range lib.stations {
			stations = append(stations, entry{lib, &lib.stations[i]})
		}
	}
	if len(stations) == 0 {
		if reading {
			ui.Text(T("Reading stations…")).Style(s.TextColor(p.muted))
		} else if !failed {
			ui.Text(T("No source has stations yet")).Style(s.TextColor(p.muted))
		}
		return
	}
	compact := short || width < 420
	cols, gap := max(2, int((width+16)/180)), float32(16)
	if compact {
		cols, gap = max(1, int((width+8)/232)), 8
	}
	ui.Box().Style(s.Columns(s.Repeat(cols, s.Fr(1))), s.Gap(gap)).Children(func() {
		for _, item := range stations {
			a.roamStation(item.lib, item.st, compact)
		}
	})
}

func (a *app) roamStation(lib *library, st *music.Station, compact bool) {
	p := a.pal
	play := func() { a.playStation(lib, st) }
	source := lib.name()
	if lib.signedOut() {
		source += " · " + T("Sign in to use this source")
	}
	add := func() {
		icon, ink, label := iconPlus, p.muted, Tf("Add to mix: %s", st.Name)
		if slices.Contains(a.roam.picks[lib.id], st.ID) {
			icon, ink, label = iconCheck, p.accent, Tf("Remove from mix: %s", st.Name)
		}
		b := iconButton(icon, 15, ink, label).Key("mix").Tooltip(label)
		if icon == iconCheck {
			b.Style(s.Background(p.accent.Alpha(.1)))
		}
		b.OnClick(func() {
			a.roamToggle(lib, st.ID)
			bump(a.pageRev)
		})
	}
	tile := ui.Column().Key(roamPick{lib, st.ID}.widgetKey()).Style(s.Gap(8), s.MinWidth(0))
	if compact {
		tile.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.PaddingRight(6), s.Radius(10), s.Background(p.subtle))
	}
	tile.Children(func() {
		if compact {
			card := a.coverChoice(p, iconRadio, st.ImageURL, st.Name, source).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Hover(s.Background(p.hover))).OnClick(play)
			a.stationHint(card, lib, st)
			add()
			return
		}
		card := a.coverTile(st.ImageURL, iconRadio, 12, play).Label(st.Name).OnClick(play)
		a.stationHint(card, lib, st)
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Basis(0), s.Gap(2)).Children(func() {
				ui.Text(st.Name).Style(s.FontSize(14), s.FontWeight(600), s.SingleLine(true)).TooltipTruncated()
				ui.Text(source).Style(s.TextColor(p.muted), s.FontSize(12), s.SingleLine(true)).TooltipTruncated()
			})
			add()
		})
	})
}

// roamConfigView 是来源配置弹层：每个平台一张卡，选站点、频率或关闭。
func (a *app) roamConfigView() {
	c := ui.Current()
	p := a.pal
	a.dialog(ensureSignal(&a.roam.config), func(backdrop, panel ui.Element) {
		// 宽窗让配置面板落在站点栏上，保留封面和混排比例。窄窗居中，仍由对话框管理焦点和 Esc。
		side := func() bool { return a.route.page == pageRoam && a.pageWidth() >= 860 }
		backdrop.Style(s.PaddingLeft(func() float32 {
			if !side() {
				return 0
			}
			return a.sidebarWidth(c.Size().Get().Width) + roamStageWidth(a.pageWidth()) + roamColumnGap
		}), s.Background(func() s.Color {
			if side() {
				return s.RGBA(0, 0, 0, 0.18)
			}
			return s.RGBA(0, 0, 0, 0.35)
		}))
		// 深色下内容底与遮罩几乎同色，用侧栏底色把面板托起来。
		surface := p.bg
		if p.dark {
			surface = p.sidebar
		}
		panel.Style(s.Width(func() float32 {
			if side() {
				w := a.pageWidth()
				return min(620, w-roamStageWidth(w)-roamColumnGap-24)
			}
			return min(560, max(1, c.Size().Get().Width-40))
		}), s.Padding(18), s.Gap(12), s.Radius(18),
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
				bump(a.pageRev)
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
				glassSwitch(on, "").Label(T("Enabled") + " · " + lib.name()).Key("roam-on-" + lib.id).OnChange(func() {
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
		station := glassCheckbox(ui.NewSignal(checked), "").Label(name).Style(s.Grow(1), s.MinWidth(0), s.Shrink(1)).Children(func() {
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
		glassSelect(value, labels).Label(T("How often") + " · " + name).Style(s.Width(120)).OnChange(func() {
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
		ui.Text(msg).Style(s.PaddingLeft(44), s.FontSize(12), s.TextColor(amber(p)), s.MaxLines(2)).TooltipTruncated()
	}
}

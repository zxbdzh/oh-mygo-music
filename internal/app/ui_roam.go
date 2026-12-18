package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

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
	openFreq map[string]bool          // 展开着频率三档的轨道，只在本次运行里有效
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
	// 频率行按轨道记住展开，写进这张表前得先有它。
	if st.openFreq == nil {
		st.openFreq = map[string]bool{}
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

// roamStationLabel 是卡片标题旁的选择状态，如“私人漫游 +2”。
func (a *app) roamStationLabel(lib *library) string {
	picks := a.roamPicksOf(lib)
	if len(picks) == 0 {
		return ""
	}
	// 站点还没加载时先不写站名，免得闪一下站点 ID。
	name := ""
	for _, st := range lib.stations {
		if st.ID == picks[0].stID {
			name = st.Name
			break
		}
	}
	if name == "" {
		name = T("Choose Station")
	}
	if len(picks) > 1 {
		name += fmt.Sprintf(" +%d", len(picks)-1)
	}
	return name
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
		ui.Show(func() bool { return ui.Current().Size().Get().Height >= 780 }, func() {
			a.heading(T("Mixed Radio"), T("Blend your sources into one endless station"))
		})
		a.roamCard()
		a.roamPlatforms()
	})
}

// roamCard 是顶部状态卡：状态、来源摘要、开始/查看播放与调整来源、错误与重试。
func (a *app) roamCard() {
	p := a.pal
	ui.Column().Key("roam-card").Style(s.Padding(22), s.Gap(12), s.Radius(24), s.Background(p.accent.Alpha(0.10)), s.BorderWidth(1), s.BorderColor(p.accent.Alpha(0.18))).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Icon(iconRadio).Style(s.Width(30), s.Height(30), s.TextColor(p.accent))
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(T("Mixed Radio")).Style(s.FontSize(21), s.FontWeight(800), s.LetterSpacing(-0.3))
				ui.Text(a.roamStatus()).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true))
			})
			if a.roamLive() {
				b := ui.ButtonBase().Key("roam-refresh").Style(s.Height(32), s.Padding(0, 12, 0, 12), s.Gap(6), s.Radius(999), s.Background(p.hover)).Label(T("Refresh"))
				b.Children(func() {
					ui.Icon(iconRefresh).Style(s.Width(14), s.Height(14), s.TextColor(p.text))
					ui.Text(T("Refresh")).Style(s.FontSize(12.5), s.TextColor(p.text))
				})
				b.OnClick(func() {
					a.refreshRoam()
				})
			}
		})
		ui.Row().Style(s.Wrap(true), s.Gap(7), s.Align(s.Center)).Children(func() {
			for i, lib := range a.roamSelected() {
				if i > 0 {
					ui.Text("·").Style(s.FontSize(12), s.TextColor(p.faint))
				}
				picks := a.roamPicksOf(lib)
				ui.Text(lib.name()).Style(s.FontSize(12), s.TextColor(p.muted))
				for i, pick := range picks {
					if i == 0 {
						ui.Text(a.roamPickName(pick)).Style(s.FontSize(13), s.TextColor(p.text))
					}
					if len(picks) == 1 && a.roam.weights[pick.key()] > 1 {
						ui.Text("（"+roamWeightLabel(a.roam.weights[pick.key()])+"）").Style(s.FontSize(12), s.TextColor(p.muted))
					}
				}
				if len(picks) > 1 {
					ui.Text(fmt.Sprintf("+%d", len(picks)-1)).Style(s.FontSize(11), s.TextColor(p.accent), s.Padding(2, 6), s.Radius(999), s.Background(p.accent.Alpha(0.10)))
				}
			}
		})
		ui.Row().Style(s.Wrap(true), s.Gap(10), s.Align(s.Center)).Children(func() {
			label := T("Start Roaming")
			switch {
			case a.roam.starting:
				label = T("Getting ready…")
			case a.roamLive():
				label = T("View Playing")
			case len(a.roamSelected()) == 0:
				label = T("Choose Sources")
			}
			a.playAction(label).Key("roam-start").OnClick(func() {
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
			configure := ui.ButtonBase().Key("roam-configure").Style(s.Height(36), s.Padding(0, 16, 0, 16), s.Gap(6), s.Radius(999), s.Align(s.Center), s.BorderWidth(1), s.BorderColor(p.hairline)).Label(T("Configure Sources"))
			configure.Children(func() {
				ui.Text(T("Configure Sources")).Style(s.FontSize(13), s.TextColor(p.text))
			})
			configure.OnClick(func() {
				ensureSignal(&a.roam.config).Set(true)
			})
		})
		if note := a.roamErrorNote(); note != "" {
			ui.Text(note).Style(s.FontSize(12), s.TextColor(amber(p)), s.MaxLines(4))
			retry := ui.ButtonBase().Key("roam-retry").Style(s.Height(28), s.Padding(0, 10, 0, 10), s.Radius(7), s.AlignSelf(s.Start)).Label(T("Retry"))
			retry.Children(func() {
				ui.Text(T("Retry")).Style(s.FontSize(12), s.TextColor(p.accent))
			})
			retry.OnClick(func() {
				a.retryRoam()
			})
		}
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

// roamPlatforms 是各平台自己的漫游入口：每个来源一组站点卡，点了播单源电台。
func (a *app) roamPlatforms() {
	libs := a.roamSources()
	if len(libs) == 0 {
		return
	}
	p := a.pal
	ui.Text(T("Roam One Source")).Style(s.FontSize(19), s.FontWeight(700), s.LetterSpacing(-0.3), s.Margin(34, 0, 12, 0))
	for _, lib := range libs {
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Margin(0, 6, 10, 0)).Children(func() {
			ui.Text(lib.name()).Style(s.FontSize(14), s.FontWeight(600))
			if lib.signedOut() {
				ui.Text(T("Sign in to use this source")).Style(s.FontSize(12), s.TextColor(p.muted))
			} else if len(lib.stations) > 0 {
				ui.Text(Tf("%d stations", len(lib.stations))).Style(s.FontSize(12), s.TextColor(p.faint))
			}
		})
		switch {
		case len(lib.stations) > 0:
			a.stationGrid(lib)
			ui.Box().Style(s.Height(18))
		case lib.stationsErr != "":
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(lib.stationsErr).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12.5), s.TextColor(p.muted), s.MaxLines(2))
				ui.Button(T("Retry")).Label(T("Retry") + " · " + lib.name()).OnClick(func() {
					a.loadStations(lib)
					bump(a.pageRev)
				})
			})
		case !lib.stationsOnce:
			ui.Text(T("Reading stations…")).Style(s.FontSize(12.5), s.TextColor(p.muted), s.Padding(4, 8))
		default:
			ui.Text(T("This source has no stations")).Style(s.FontSize(12.5), s.TextColor(p.muted), s.Padding(4, 8))
		}
	}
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
		ui.Text(T("Personal recommendations need a signed-in account; sources that can't answer are skipped and the rest keep playing.")).
			Style(s.FontSize(11.5), s.TextColor(p.muted))
		if a.roamLive() {
			ui.Text(T("Changing sources won't interrupt the song playing; it applies to the next songs.")).
				Style(s.FontSize(11.5), s.TextColor(p.muted))
		}
		// 每次刷新的首数：歌多时封面墙更满，不再是几首来回铺。
		ui.Text(T("Songs per Refresh")).Style(s.FontSize(12), s.TextColor(p.muted))
		ui.Dynamic(func() {
			a.pageRev.Get() // 选中哪一档要立刻换成选中样式
			ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
				for _, n := range roamBatchOptions {
					n := n
					a.sourceChip(fmt.Sprintf("roam-batch-%d", n), Tf("%d songs", n), a.settings.roamBatchOf() == n).OnClick(func() {
						a.settings.RoamBatch = n
						a.settings.save()
						bump(a.pageRev)
					})
				}
			})
		})
		// 内容少时不撑满：按来源数估一个高度，来源多时再在固定高度里滚动。
		listHeight := float32(min(460, max(180, 40+len(a.roamSources())*170)))
		ui.ScrollView().Key("roam-config-list").Style(s.Height(listHeight)).Children(func() {
			// 站点和频率存在普通 map 里，只有重建才换得出选中样式。
			ui.Dynamic(func() {
				a.pageRev.Get()
				for _, lib := range a.roamSources() {
					a.roamSourceCard(lib)
				}
				if len(a.roamSources()) == 0 {
					ui.Text(T("No source can roam yet")).Style(s.FontSize(13), s.TextColor(p.muted), s.Padding(8, 10))
				}
			})
		})
	})

}

// roamSourceCard 是配置弹层里的一个来源：勾选的站点、每条轨道的频率，或关闭。
func (a *app) roamSourceCard(lib *library) {
	p := a.pal
	picks := a.roam.picks[lib.id]
	ui.Column().Style(s.Padding(14), s.Gap(10), s.Radius(14), s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.hairline), s.Margin(0, 0, 10, 0)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(lib.name()).Style(s.FontSize(14), s.FontWeight(700), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
			status := T("Off")
			if label := a.roamStationLabel(lib); label != "" {
				status = T("Enabled") + " · " + label
			}
			ui.Text(status).Style(s.FontSize(11.5), s.TextColor(p.muted), s.SingleLine(true))
		})
		hint := T("Signed in")
		if lib.signedOut() {
			hint = T("Not signed in, recommendations need an account")
		}
		ui.Text(hint).Style(s.FontSize(11.5), s.TextColor(p.muted))
		// 站点多选：再点一次取消它，取消到空就等于关闭这个来源。
		ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
			a.sourceChip("roam-off-"+lib.id, T("Off"), len(picks) == 0).OnClick(func() {
				a.roamOff(lib)
				bump(a.pageRev)
			})
			for _, st := range lib.stations {
				st := st
				a.sourceChip("roam-st-"+lib.id+"-"+st.ID, st.Name, slices.Contains(picks, st.ID)).OnClick(func() {
					a.roamToggle(lib, st.ID)
					bump(a.pageRev)
				})
			}
		})
		// 只勾一个站点时照旧给出它的说明；多选时不铺一长串。
		if len(picks) == 1 {
			for _, st := range lib.stations {
				if st.ID == picks[0] && st.Description != "" {
					ui.Text(st.Description).Style(s.FontSize(11.5), s.TextColor(p.muted), s.MaxLines(2))
				}
			}
		}
		for _, pick := range a.roamPicksOf(lib) {
			a.roamFreqRow(pick)
		}
		if len(lib.stations) == 0 {
			msg := T("This source has no stations")
			if lib.stationsErr != "" {
				msg = lib.stationsErr
			} else if !lib.stationsOnce {
				msg = T("Reading stations…")
			}
			ui.Text(msg).Style(s.FontSize(11.5), s.TextColor(p.muted))
		}
	})
}

// roamFreqRow 是一条轨道的频率：平时收起，点开才出普通/较多/更多。
func (a *app) roamFreqRow(pick roamPick) {
	p := a.pal
	key := pick.key()
	weight := min(3, max(1, a.roam.weights[key]))
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(a.roamPickName(pick)).Style(s.FontSize(12.5), s.TextColor(p.text), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
			label := T("How often") + " · " + roamWeightLabel(weight)
			freq := ui.ButtonBase().Key("roam-freq-"+pick.widgetKey()).Style(s.Height(26), s.Padding(0, 11, 0, 11), s.Radius(999), s.Align(s.Center), s.Background(p.hover), s.BorderWidth(1), s.BorderColor(p.hairline), s.Hover(s.BorderColor(p.accent.Alpha(0.35)))).Label(label)
			freq.Children(func() {
				ui.Text(label+"  ⌄").Style(s.FontSize(11.5), s.TextColor(p.muted), s.SingleLine(true))
			})
			freq.OnClick(func() {
				a.roam.openFreq[key] = !a.roam.openFreq[key]
				bump(a.pageRev)
			})
		})
		ui.Show(func() bool { return a.roam.openFreq[key] }, func() {
			// 只做进入时的淡入上浮：改动会重建整个弹层，退出动作来不及播。
			row := ui.Row().Style(s.Wrap(true), s.Gap(8), s.PaddingLeft(12), s.Margin(0, 0, 6, 0))
			row.Style(s.Enter(s.Opacity(0), s.Y(-3)), ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}}))
			row.Children(func() {
				ui.Box().Style(s.Width(2), s.Height(22), s.Radius(999), s.Background(p.accent.Alpha(0.25)))
				for _, value := range []int{1, 2, 3} {
					value := value
					chip := a.sourceChip(fmt.Sprintf("roam-weight-%s-%d", pick.widgetKey(), value), roamWeightLabel(value), weight == value)
					chip.OnClick(func() {
						a.roam.weights[key] = value
						a.saveRoamConfig()
						bump(a.pageRev)
					})
				}
			})
		})

		if msg := a.roam.errs[key]; msg != "" {
			ui.Text(a.roamPickName(pick)+"："+msg).Style(s.FontSize(11.5), s.TextColor(amber(p)), s.MaxLines(2))
		}
	})
}

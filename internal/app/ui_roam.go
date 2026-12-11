package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// roamState 是聚合漫游页上的选择：每个来源用哪个站点、每轮取几首，以及取数与混排的临时状态。
// 播放仍由播放器的电台队列承担，这里只保存页面配置和展示状态。
type roamState struct {
	picks    map[string]string        // 来源 -> 站点 ID；有值即参与
	weights  map[string]int           // 每个来源每轮取几首，1–3
	closed   map[string]bool          // 用户主动关掉的来源，站点晚到也不自动补回
	config   bool                     // 来源配置弹层打开
	starting bool                     // 正在等第一批推荐
	started  bool                     // 首批已开播
	epoch    uint64                   // 本轮启动，丢弃上一轮迟到的回包
	buf      map[string][]music.Track // 各来源尚未用完的批次
	seen     map[string]bool          // 已入队的曲目键，避免续取重复
	errs     map[string]string        // 各来源最近一次失败，只影响该行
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

// ensureRoam 给还没选过的来源选第一个站点、权重 1；站点异步加载完后也能自动补上。
// 用户主动关掉的来源记在 closed 里，不再补默认值。选择跨重启保留。
func (a *app) ensureRoam() {
	st := &a.roam
	if st.picks == nil {
		st.picks = map[string]string{}
		for id, pick := range a.settings.RoamPicks {
			st.picks[id] = pick
		}
	}
	if st.weights == nil {
		st.weights = map[string]int{}
		for id, weight := range a.settings.RoamWeights {
			st.weights[id] = weight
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
		if st.closed[lib.id] {
			continue
		}
		if _, ok := st.weights[lib.id]; !ok {
			st.weights[lib.id] = 1
			changed = true
		}
		if _, ok := st.picks[lib.id]; !ok && len(lib.stations) > 0 {
			st.picks[lib.id] = lib.stations[0].ID
			changed = true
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
		if a.roam.picks[lib.id] != "" {
			out = append(out, lib)
		}
	}
	return out
}

// roamStationName 是这一行当前选中的站点名，未选或站点还没加载时为空。
func (a *app) roamStationName(lib *library) string {
	id := a.roam.picks[lib.id]
	for _, st := range lib.stations {
		if st.ID == id {
			return st.Name
		}
	}
	return ""
}

// roamSummary 把已选组合读成一行，如“网易云音乐 · 私人漫游 · QQ 音乐 · 随心听（较多）”。
func (a *app) roamSummary() string {
	var parts []string
	for _, lib := range a.roamSelected() {
		name := a.roamStationName(lib)
		if name == "" {
			name = T("Choose Station")
		}
		weight := a.roam.weights[lib.id]
		if weight > 1 {
			name += "（" + roamWeightLabel(weight) + "）"
		}
		parts = append(parts, lib.name()+" · "+name)
	}
	if len(parts) == 0 {
		return T("No sources selected yet")
	}
	return strings.Join(parts, " · ")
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
	for _, lib := range a.roamSources() {
		a.loadStations(lib)
	}
	a.scrollPage(func() {
		a.heading(T("Mixed Radio"), T("Blend your sources into one endless station"))
		a.roamCard()
		a.roamPlatforms()
	})
}

// roamCard 是顶部状态卡：状态、来源摘要、开始/查看播放与调整来源、错误与重试。
func (a *app) roamCard() {
	c := ui.Current()
	p := a.pal
	// TODO(mygo 1.0): .Background(p.accent.Alpha(0.10)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(p.accent.Alpha(0.18)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("roam-card").Style(s.Padding(22), s.Gap(12), s.Radius(24), s.Background(p.accent.Alpha(0.10)), s.BorderWidth(1), s.BorderColor(p.accent.Alpha(0.18))).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconRadio).Style(s.Width(30), s.Height(30), s.TextColor(p.accent))
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(T("Mixed Radio")).Style(s.FontSize(21), s.FontWeight(800), s.LetterSpacing(-0.3))
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(a.roamStatus()).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true))
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.roamLive() {
				// TODO(mygo 1.0): .Background(p.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				b := ui.ButtonBase().Key("roam-refresh").Style(s.Height(32), s.Padding(0, 12, 0, 12), s.Gap(6), s.Radius(999), s.Background(p.hover)).Label(T("Refresh"))
				b.Children(func() {
					// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(iconRefresh).Style(s.Width(14), s.Height(14), s.TextColor(p.text))
					// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(T("Refresh")).Style(s.FontSize(12.5), s.TextColor(p.text))
				})
				b.OnClick(func() {
					a.refreshRoam()
				})
			}
		})
		// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(a.roamSummary()).Style(s.FontSize(13), s.TextColor(p.text))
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
			// TODO(mygo 1.0): this handler changes a.nowPlaying, a.roam.config, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			pillButton(iconPlay, label, p.accent, p.onAccent).Key("roam-start").OnClick(func() {
				switch {
				case a.roam.starting:
					// 第一批还在路上，再点没有意义。
				case a.roamLive():
					a.nowPlaying = true
				case len(a.roamSelected()) == 0:
					a.roam.config = true
				default:
					a.startRoam()
				}
			})
			// TODO(mygo 1.0): .Border(p.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
			configure := ui.ButtonBase().Key("roam-configure").Style(s.Height(36), s.Padding(0, 16, 0, 16), s.Gap(6), s.Radius(999), s.Align(s.Center), s.BorderWidth(1), s.BorderColor(p.hairline)).Label(T("Configure Sources"))
			configure.Children(func() {
				// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Configure Sources")).Style(s.FontSize(13), s.TextColor(p.text))
			})
			configure.OnClick(func() {
				a.roam.config = true
			})
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if note := a.roamErrorNote(); note != "" {
			// TODO(mygo 1.0): .TextColor(amber(p)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(note).Style(s.FontSize(12), s.TextColor(amber(p)), s.MaxLines(4))
			retry := ui.ButtonBase().Key("roam-retry").Style(s.Height(28), s.Padding(0, 10, 0, 10), s.Radius(7), s.AlignSelf(s.Start)).Label(T("Retry"))
			retry.Children(func() {
				// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
func (a *app) roamErrorNote() string {
	var lines []string
	for _, lib := range a.roamSources() {
		if msg := a.roam.errs[lib.id]; msg != "" {
			lines = append(lines, lib.name()+"："+msg)
		}
	}
	return strings.Join(lines, "\n")
}

// roamPlatforms 是各平台自己的漫游入口：每个来源一组站点卡，点了播单源电台。
func (a *app) roamPlatforms() {
	libs := a.roamSources()
	if len(libs) == 0 {
		return
	}
	p := a.pal
	ui.Text(T("Roam One Source")).Style(s.FontSize(19), s.FontWeight(700), s.LetterSpacing(-0.3), s.Margin(34, 0, 12, 0))
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, lib := range libs {
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Margin(0, 6, 10, 0)).Children(func() {
			ui.Text(lib.name()).Style(s.FontSize(14), s.FontWeight(600))
			if lib.signedOut() {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Sign in to use this source")).Style(s.FontSize(12), s.TextColor(p.muted))
			} else if len(lib.stations) > 0 {
				// TODO(mygo 1.0): .TextColor(p.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(Tf("%d stations", len(lib.stations))).Style(s.FontSize(12), s.TextColor(p.faint))
			}
		})
		switch {
		case len(lib.stations) > 0:
			// TODO(mygo 1.0): .Columns(a.columns(156)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Columns(s.Repeat(a.columns(156), s.Fr(1))), s.GapX(20), s.GapY(20)).Children(func() {
				for i := range lib.stations {
					a.stationCardFor(lib, &lib.stations[i])
				}
			})
			ui.Box().Style(s.Height(18))
		case !lib.stationsOnce:
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Reading stations…")).Style(s.FontSize(12.5), s.TextColor(p.muted), s.Padding(4, 8))
		default:
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("This source has no stations")).Style(s.FontSize(12.5), s.TextColor(p.muted), s.Padding(4, 8))
		}
	}
}

// roamConfigView 是来源配置弹层：每个平台一张卡，选站点、频率或关闭。
func (a *app) roamConfigView() {
	c := ui.Current()
	if !a.roam.config {
		return
	}
	p := a.pal
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep a.roam.config in a *ui.Signal and pass it
	ui.DialogBase(&a.roam.config, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		sz := c.Size().Get()
		w, _ := sz.Width, sz.Height
		// 深色下内容底与遮罩几乎同色，用侧栏底色把面板托起来。
		surface := p.bg
		if p.dark {
			surface = p.sidebar
		}
		panel.Style(s.Width(min(560, max(1, w-40)))).Padding(18).Gap(12).Radius(18).
			Background(surface).Border(1, p.hairline).Shadow(0, 24, 60, -12, s.RGBA(0, 0, 0, 0.4))
		ui.Row().Key("roam-config-title").Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(T("Mixed Radio Sources")).Style(s.FontSize(16), s.FontWeight(700))
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("One station per source, saved as you choose")).Style(s.FontSize(12), s.TextColor(p.muted))
			})
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			iconButton(iconX, 16, p.muted, T("Close")).Key("roam-config-close").OnClick(func() { a.roam.config = false })
		})
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Personal recommendations need a signed-in account; sources that can't answer are skipped and the rest keep playing.")).
			Style(s.FontSize(11.5), s.TextColor(p.muted))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.roamLive() {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Changing sources won't interrupt the song playing; it applies to the next songs.")).
				Style(s.FontSize(11.5), s.TextColor(p.muted))
		}
		// 每次刷新的首数：歌多时封面墙更满，不再是几首来回铺。
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Songs per Refresh")).Style(s.FontSize(12), s.TextColor(p.muted))
		ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
			for _, n := range roamBatchOptions {
				n := n
				if a.sourceChip(fmt.Sprintf("roam-batch-%d", n), Tf("%d songs", n), a.settings.roamBatchOf() == n) {
					a.settings.RoamBatch = n
					a.settings.save()
				}
			}
		})
		// 内容少时不撑满：按来源数估一个高度，来源多时再在固定高度里滚动。
		listHeight := float32(min(460, max(180, 40+len(a.roamSources())*150)))
		// TODO(mygo 1.0): .Height(listHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Key("roam-config-list").Style(s.Height(listHeight)).Children(func() {
			for _, lib := range a.roamSources() {
				a.roamSourceCard(lib)
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(a.roamSources()) == 0 {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("No source can roam yet")).Style(s.FontSize(13), s.TextColor(p.muted), s.Padding(8, 10))
			}
		})
	}).Key("roam-config")

}

// roamSourceCard 是配置弹层里的一个来源：启用状态、账号提示、站点与频率选择。
func (a *app) roamSourceCard(lib *library) {
	p := a.pal
	selected := a.roam.picks[lib.id]
	// TODO(mygo 1.0): .Background(p.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(p.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Padding(14), s.Gap(8), s.Radius(14), s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.hairline), s.Margin(0, 0, 10, 0)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(lib.name()).Style(s.FontSize(14), s.FontWeight(700), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
			status := T("Off")
			if selected != "" {
				status = T("Enabled")
				if name := a.roamStationName(lib); name != "" {
					status += " · " + name
				}
			}
			// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(status).Style(s.FontSize(12), s.TextColor(p.accent), s.SingleLine(true))
		})
		hint := T("Signed in")
		if lib.signedOut() {
			hint = T("Not signed in, recommendations need an account")
		}
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(hint).Style(s.FontSize(11.5), s.TextColor(p.muted))
		ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
			if a.sourceChip("roam-off-"+lib.id, T("Off"), selected == "") {
				delete(a.roam.picks, lib.id)
				a.roam.closed[lib.id] = true
				a.saveRoamConfig()
			}
			for _, st := range lib.stations {
				st := st
				if a.sourceChip("roam-st-"+lib.id+"-"+st.ID, st.Name, selected == st.ID) {
					a.roam.picks[lib.id] = st.ID
					delete(a.roam.closed, lib.id)
					a.saveRoamConfig()
				}
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if selected != "" {
			for _, st := range lib.stations {
				if st.ID == selected && st.Description != "" {
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(st.Description).Style(s.FontSize(11.5), s.TextColor(p.muted), s.MaxLines(2))
				}
			}
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("How often")).Style(s.FontSize(11.5), s.TextColor(p.muted))
			ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
				for _, weight := range []int{1, 2, 3} {
					if a.sourceChip("roam-weight-"+lib.id+"-"+string(rune('0'+weight)), roamWeightLabel(weight), a.roam.weights[lib.id] == weight) {
						a.roam.weights[lib.id] = weight
						a.saveRoamConfig()
					}
				}
			})
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(lib.stations) == 0 {
			msg := T("This source has no stations")
			if !lib.stationsOnce {
				msg = T("Reading stations…")
			}
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(msg).Style(s.FontSize(11.5), s.TextColor(p.muted))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if msg := a.roam.errs[lib.id]; msg != "" {
			// TODO(mygo 1.0): .TextColor(amber(p)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(msg).Style(s.FontSize(11.5), s.TextColor(amber(p)))
		}
	})
}

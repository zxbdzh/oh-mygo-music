package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	ds "mygo-music/internal/devicesync"
)

// 每个预览计划独立保存筛选、折叠和滚动位置，不带到下次同步。
type deviceReviewUI struct {
	pendingOnly bool
	folded      map[string]bool
	detail      int // p.diffs 的原索引，-1 表示还在列表
	list        *ui.ScrollState
	nav         *ui.ScrollState
	article     *ui.ScrollState
}

var (
	iconReviewUndo   = strokeIcon(`<path d="M3 10h11a6 6 0 0 1 0 12h-3"/><path d="m7 6-4 4 4 4"/>`)
	iconReviewUpload = strokeIcon(`<path d="M12 17V3"/><path d="m6 9 6-6 6 6"/><path d="M4 16v5h16v-5"/>`)
	iconReviewCloud  = strokeIcon(`<path d="M7 18a4 4 0 0 1-.6-7.95A6 6 0 0 1 18 9.5a4.25 4.25 0 0 1-.5 8.5z"/>`)
	iconReviewLock   = strokeIcon(`<rect x="5" y="11" width="14" height="9" rx="2"/><path d="M8 11V8a4 4 0 0 1 8 0v3"/>`)
)

// 保留、替换和待选三档颜色，深浅外观各取一档，底色只做淡染以免盖住文字。
var (
	reviewKeepInk = s.LightDark(s.Hex("#0d7a4d"), s.Hex("#7fe3b4"))
	reviewKeepBg  = s.LightDark(s.RGBA(16, 150, 96, 0.14), s.RGBA(40, 170, 110, 0.22))
	reviewDropInk = s.LightDark(s.Hex("#b02a41"), s.Hex("#ff9db0"))
	reviewDropBg  = s.LightDark(s.RGBA(200, 60, 90, 0.10), s.RGBA(200, 60, 90, 0.20))
	reviewWarnInk = s.LightDark(s.Hex("#a86400"), s.Hex("#f5c57a"))
)

// deviceReviewRow 是列表里的一行：分组标题、一条差异，或一条账号与插件提示。
type deviceReviewRow struct {
	key         string
	group, note string
	index       int // p.diffs 的原索引，-1 表示不是差异行
	count, left int
}

type deviceReviewCtx struct {
	a                 *app
	p                 *devicePlan
	rv                *deviceReviewUI
	pal               palette
	busy, narrow      bool
	up, down, pending int
	refresh           func()
	undo              func()
	open              func(int)
	back, next        func()
}

func (a *app) deviceReviewView() {
	d, p, rv := &a.device, a.device.plan, &a.device.review
	up, down, pending := p.reviewCounts()
	v := deviceReviewCtx{a: a, p: p, rv: rv, pal: a.pal, busy: d.busy, up: up, down: down, pending: pending}
	if rv.list == nil {
		rv.detail = -1
		rv.list, rv.nav, rv.article = ui.NewScrollState(), ui.NewScrollState(), ui.NewScrollState()
	}
	v.narrow = ui.Current().Size().Get().Width < 1020
	v.refresh = func() { bump(a.settingsRev) }
	v.undo = func() {
		if !d.busy && p.reviewCanUndo() {
			p.reviewUndo()
			v.refresh()
		}
	}
	v.open = func(i int) {
		rv.detail = i
		rv.article.ScrollTo(0, 0)
		v.refresh()
	}
	v.back = func() {
		rv.detail = -1
		// 待选筛选下已无未决项时回到全部差异，列表才不会空着。
		if _, _, left := p.reviewCounts(); rv.pendingOnly && left == 0 {
			rv.pendingOnly, rv.folded = false, nil
		}
		v.refresh()
	}
	v.next = func() {
		for k := 1; k < len(p.diffs); k++ {
			i := (rv.detail + k) % len(p.diffs)
			if i != rv.detail && p.diffs[i].Conflict && p.diffs[i].Choice == ds.Pending {
				v.open(i)
				return
			}
		}
	}
	root := ui.Column().Key("device-review").Style(s.Grow(1), s.MinHeight(0), s.Padding(2, 22, 8, 22))
	root.OnShortcut(ui.Cmd, ui.KeyZ, v.undo).OnShortcut(0, ui.KeyEscape, func() {
		if rv.detail >= 0 {
			v.back()
		}
	})
	root.Children(func() {
		v.head()
		if rv.detail >= 0 {
			v.detail()
			return
		}
		v.tools()
		v.list()
		v.foot()
	})
}

func (v deviceReviewCtx) head() {
	title := T("Difference preview")
	if v.rv.detail >= 0 {
		title = T("Conflict details")
	}
	ui.Row().Style(s.Height(40), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(T("Configuration Sync")).Style(s.NoShrink(true), s.SingleLine(true), s.FontSize(13), s.TextColor(v.pal.muted))
		ui.Icon(iconForward).Style(s.Width(12), s.Height(12), s.TextColor(v.pal.faint))
		ui.Text(title).Style(s.NoShrink(true), s.SingleLine(true), s.FontSize(19), s.FontWeight(650), s.TextColor(v.pal.text))
		ui.Spacer()
		ui.Icon(iconReviewLock).Style(s.Width(13), s.Height(13), s.TextColor(v.pal.faint))
		ui.Text(v.p.cfg.Server+v.p.cfg.Directory+"oh-mygo-sync/").
			Style(s.FontSize(12), s.TextColor(v.pal.muted), s.MinWidth(0), s.Shrink(1), s.SingleLine(true)).TooltipTruncated()
	})
}

// chip 是工具栏里的文字按钮，选中时用强调色，禁用时只变淡。
func (v deviceReviewCtx) chip(name string, on, disabled bool, fn func()) {
	ink, bg := v.pal.muted, s.Transparent
	if on {
		ink, bg = v.pal.accent, v.pal.selectedTint()
	}
	ui.ButtonBase().Key("device-review-chip:"+name).Label(name).Disabled(disabled).OnClick(fn).
		Style(s.Height(30), s.Padding(0, 10), s.Radius(6), s.TextColor(ink), s.Background(bg),
			s.Hover(s.Background(v.pal.hover)), s.Disabled(s.Opacity(0.4))).
		Children(func() {
			ui.Text(name).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(ink), s.SingleLine(true))
		})
}

func (v deviceReviewCtx) undoButton() {
	iconButton(iconReviewUndo, 15, v.pal.muted, T("Undo last step")).Key("device-review-undo").
		Disabled(v.busy || !v.p.reviewCanUndo()).OnClick(v.undo)
}

// tools 是筛选、撤销和批量选边，只在列表页出现。
func (v deviceReviewCtx) tools() {
	p, pal, rv := v.p, v.pal, v.rv
	ui.Row().Style(s.Height(40), s.NoShrink(true), s.Align(s.Center), s.Gap(4)).Children(func() {
		v.chip(Tf("All differences %d", len(p.diffs)), !rv.pendingOnly, false, func() {
			rv.pendingOnly, rv.folded = false, nil
			rv.list.ScrollTo(0, 0)
			v.refresh()
		})
		v.chip(Tf("To choose %d", v.pending), rv.pendingOnly, false, func() {
			rv.pendingOnly, rv.folded = true, nil
			rv.list.ScrollTo(0, 0)
			v.refresh()
		})
		if !v.narrow {
			ui.Text(T("Click the value to keep")).Style(s.FontSize(11.5), s.TextColor(pal.muted), s.Margin(0, 0, 0, 6))
		}
		ui.Spacer()
		v.undoButton()
		ui.Box().Style(s.Width(1), s.Height(16), s.Background(pal.hairline), s.Margin(0, 6))
		empty := len(p.diffs) == 0 || rv.pendingOnly && v.pending == 0
		v.chip(T("Prefer local"), false, v.busy || empty, func() {
			p.reviewPrefer(ds.Local, rv.pendingOnly)
			v.refresh()
		})
		v.chip(T("Prefer drive"), false, v.busy || empty, func() {
			p.reviewPrefer(ds.Remote, rv.pendingOnly)
			v.refresh()
		})
	})
}

func (v deviceReviewCtx) widths() (label, state float32) {
	if v.narrow {
		return 118, 128
	}
	return 166, 128
}

// deviceReviewRows 把差异按分组摊平成列表行，索引仍是 p.diffs 的原索引。
func deviceReviewRows(p *devicePlan, rv *deviceReviewUI) []deviceReviewRow {
	var rows []deviceReviewRow
	var order []string
	byGroup := map[string][]int{}
	for i, x := range p.diffs {
		if rv.pendingOnly && x.Choice != ds.Pending {
			continue
		}
		g := deviceReviewGroup(x.Name)
		if _, ok := byGroup[g]; !ok {
			order = append(order, g)
		}
		byGroup[g] = append(byGroup[g], i)
	}
	for _, g := range order {
		list := byGroup[g]
		left := 0
		for _, i := range list {
			if p.diffs[i].Choice == ds.Pending {
				left++
			}
		}
		rows = append(rows, deviceReviewRow{key: "g:" + g, group: g, index: -1, count: len(list), left: left})
		if rv.folded[g] {
			continue
		}
		for _, i := range list {
			rows = append(rows, deviceReviewRow{key: "d:" + p.diffs[i].Name, index: i})
		}
	}
	if !rv.pendingOnly {
		for n, note := range deviceReviewNotes(p) {
			rows = append(rows, deviceReviewRow{key: fmt.Sprintf("n:%d", n), index: -1, note: note})
		}
	}
	return rows
}

// list 是表头加虚拟列表：长列表只构建可见的若干行。
func (v deviceReviewCtx) list() {
	p, pal, rv := v.p, v.pal, v.rv
	rows := deviceReviewRows(p, rv)
	if len(rows) == 0 {
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
			ui.Icon(iconCheck).Style(s.Width(28), s.Height(28), s.TextColor(reviewKeepInk))
			if len(p.diffs) == 0 {
				ui.Text(T("No configuration changes")).Style(s.FontSize(15), s.TextColor(pal.text))
				return
			}
			ui.Text(T("All conflicts resolved")).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(pal.text))
			actionButton(T("Show all differences")).Key("device-review-all").OnClick(func() {
				rv.pendingOnly, rv.folded = false, nil
				v.refresh()
			})
		})
		return
	}
	labelW, stateW := v.widths()
	ui.Row().Key("device-review-columns").Style(s.Height(32), s.NoShrink(true), s.Align(s.Center), s.Background(pal.hover), s.Radius(6, 6, 0, 0)).Children(func() {
		ui.Text(T("Setting")).Style(s.Width(labelW), s.Padding(0, 10), s.FontSize(12), s.TextColor(pal.muted))
		side := func(glyph *ui.SVG, name string) {
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(6), s.Align(s.Center), s.Padding(0, 10)).Children(func() {
				ui.Icon(glyph).Style(s.Width(13), s.Height(13), s.TextColor(pal.muted))
				ui.Text(name).Style(s.FontSize(12), s.TextColor(pal.muted), s.SingleLine(true))
			})
		}
		side(iconLaptop, T("Local"))
		side(iconReviewCloud, T("Drive"))
		ui.Text(T("Direction")).Style(s.Width(stateW), s.FontSize(12), s.TextColor(pal.muted), s.TextAlign(s.Center))
	})
	list := ui.List(rows, func(r deviceReviewRow) string { return r.key }, func(r deviceReviewRow, _ ui.ListRow) {
		switch {
		case r.group != "":
			v.groupRow(r)
		case r.note != "":
			ui.Row().Style(s.Padding(8, 10), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconReviewLock).Style(s.Width(13), s.Height(13), s.TextColor(pal.faint))
				ui.Text(r.note).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11.5), s.TextColor(pal.muted))
			})
		default:
			v.row(r.index)
		}
	})
	list.Key("device-review-list").Style(s.Grow(1), s.MinHeight(0)).TrackScroll(rv.list)
}

func (v deviceReviewCtx) groupRow(r deviceReviewRow) {
	pal, rv := v.pal, v.rv
	folded := rv.folded[r.group]
	ui.ButtonBase().Key("device-review-group:"+r.group).Label(Tf("Group %s (%d)", r.group, r.count)).Expanded(!folded).
		Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 8), s.Gap(6), s.Justify(s.Start), s.Radius(0),
			s.Hover(s.Background(pal.hover))).
		OnClick(func() {
			if rv.folded == nil {
				rv.folded = map[string]bool{}
			}
			rv.folded[r.group] = !rv.folded[r.group]
			v.refresh()
		}).Children(func() {
		glyph := iconDown
		if folded {
			glyph = iconForward
		}
		ui.Icon(glyph).Style(s.Width(13), s.Height(13), s.TextColor(pal.muted))
		ui.Text(r.group).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(pal.text))
		ui.Text(fmt.Sprint(r.count)).Style(s.FontSize(11.5), s.TextColor(pal.muted))
		if folded && r.left > 0 {
			ui.Text(Tf("%d to choose", r.left)).Style(s.FontSize(11.5), s.TextColor(reviewWarnInk))
		}
	})
}

// row 是一条差异：名称、两端的值和同步方向。短值左右并排，长值上下叠放。
func (v deviceReviewCtx) row(i int) {
	p, pal := v.p, v.pal
	x := p.diffs[i]
	here, there := syncDisplay(x.Name, x.Here), syncDisplay(x.Name, x.There)
	long := strings.HasPrefix(x.Name, "layout/order/") || x.Name == "sources/order" || len([]rune(here)) > 12 || len([]rune(there)) > 12
	labelW, _ := v.widths()
	ui.Row().Key("device-review-row:"+x.Name).Style(s.Align(s.Stretch), s.MinHeight(35),
		s.BorderWidth(s.Pad(0, 0, 1, 0)), s.BorderColor(pal.hairline)).Children(func() {
		label := ui.Column().Style(s.Width(labelW), s.NoShrink(true), s.Padding(6, 10), s.Justify(s.Center))
		if x.Choice == ds.Pending {
			label.Style(s.BorderWidth(s.Pad(0, 0, 0, 2)), s.BorderColor(reviewWarnInk))
		}
		if prev, ok := p.reviewPrevious(i); ok {
			label.Tooltip(T("Last synced") + ": " + syncDisplay(x.Name, prev))
		}
		label.Children(func() {
			ui.Text(deviceLabel(x.Name)).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(pal.text), s.LineHeight(1.3))
		})
		if long {
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				v.cell(i, ds.Local, here, true)
				v.cell(i, ds.Remote, there, true)
			})
		} else {
			v.cell(i, ds.Local, here, false)
			v.cell(i, ds.Remote, there, false)
		}
		v.state(i)
	})
}

// cell 是可选的值。标签写成「设置项, 本机|网盘, 值」，同一屏里不重复，方便按标签点选。
func (v deviceReviewCtx) cell(i int, c ds.Choice, value string, showSide bool) {
	p, pal := v.p, v.pal
	x := p.diffs[i]
	side, glyph := T("Local"), iconLaptop
	if c == ds.Remote {
		side, glyph = T("Drive"), iconReviewCloud
	}
	if x.Conflict && c == ds.Local && x.Here == "" {
		value = T("Local deletion")
	} else if x.Conflict && c == ds.Remote && x.There == "" {
		value = T("Drive deletion")
	}
	chosen := x.Choice == c
	pending := x.Choice == ds.Pending
	ink, bg := pal.text, s.Transparent
	switch {
	case pending:
		ink, bg = reviewWarnInk, reviewWarnInk.Alpha(0.06)
	case chosen:
		ink, bg = reviewKeepInk, reviewKeepBg
	case p.reviewCanPick(i, c):
		ink, bg = reviewDropInk, reviewDropBg
	default:
		bg = pal.hover
	}
	ui.ButtonBase().Key(fmt.Sprintf("device-review-cell:%d:%d", i, c)).
		Label(Tf("%s, %s, %s", deviceLabel(x.Name), side, value)).
		Checked(chosen).Disabled(v.busy || !p.reviewCanPick(i, c)).
		OnClick(func() {
			p.reviewPick(i, c)
			v.refresh()
		}).
		Style(s.When(!showSide, s.Grow(1), s.Basis(0)), s.MinWidth(0), s.MinHeight(34), s.Padding(5, 8), s.Gap(6), s.Justify(s.Start), s.Align(s.Center),
			s.BorderWidth(s.Pad(0, 0, 0, 1)), s.BorderColor(pal.hairline), s.Background(bg),
			s.When(v.rv.detail >= 0, s.Radius(6), s.MarginBottom(8), s.MinHeight(54), s.BorderWidth(1)),
			s.Hover(s.BorderColor(pal.accent)), s.Disabled(s.Opacity(1))).
		Children(func() {
			if showSide {
				ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					if !v.narrow || v.rv.detail >= 0 {
						ui.Icon(glyph).Style(s.Width(13), s.Height(13), s.TextColor(pal.muted))
					}
					ui.Text(side).Style(s.FontSize(11.5), s.TextColor(pal.muted))
				})
			}
			strike := !chosen && !pending && p.reviewCanPick(i, c)
			var text ui.Element
			if strings.HasPrefix(x.Name, "layout/order/") || x.Name == "sources/order" {
				// 总览对比两端的顺序，详情改用上次同步顺序作基准，只标出位置变化的入口。
				ref := x.There
				if c == ds.Remote {
					ref = x.Here
				}
				if prev, ok := p.reviewPrevious(i); v.rv.detail >= 0 && ok && prev != "" {
					ref = prev
				}
				other := strings.Split(syncDisplay(x.Name, ref), " → ")
				text = ui.RichText(func() {
					for n, part := range strings.Split(value, " → ") {
						if n > 0 {
							ui.Text(" › ").Style(s.TextColor(pal.faint))
						}
						item := ui.Text(part)
						if n >= len(other) || other[n] != part {
							item.Style(s.TextColor(ink), s.FontWeight(600), s.Background(ink.Alpha(0.12)), s.Radius(3), s.Strikethrough(strike))
						}
					}
				}).Style(s.TextColor(pal.muted))
			} else {
				text = ui.Text(value).Style(s.TextColor(ink), s.Strikethrough(strike))
			}
			text.Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.FontWeight(500), s.LineHeight(1.35))
			if !chosen && !p.reviewCanPick(i, c) {
				return
			}
			tick := ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(1))
			if chosen {
				tick.Style(s.Background(reviewKeepInk), s.BorderColor(reviewKeepInk)).Children(func() {
					ui.Icon(iconCheck).Style(s.Width(11), s.Height(11), s.TextColor(pal.bg))
				})
			} else {
				tick.Style(s.BorderColor(pal.faint))
			}
		})
}

// state 是同步方向一栏。冲突项在这里进入详情，标签写成「Review conflict: 设置项」。
func (v deviceReviewCtx) state(i int) {
	p, pal := v.p, v.pal
	x := p.diffs[i]
	_, stateW := v.widths()
	action, glyph := T("Upload to drive"), iconReviewUpload
	if x.Choice == ds.Remote {
		action, glyph = T("Apply locally"), iconDownload
	}
	if !x.Conflict {
		ui.Row().Style(s.Width(stateW), s.NoShrink(true), s.Padding(4, 6), s.Gap(5), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(glyph).Style(s.Width(13), s.Height(13), s.TextColor(pal.muted))
			ui.Text(action).Style(s.FontSize(12.5), s.TextColor(pal.muted), s.SingleLine(true))
		})
		return
	}
	text, ink := action, pal.muted
	if x.Choice == ds.Pending {
		text, ink = T("Review conflict"), reviewWarnInk
	}
	ui.ButtonBase().Key(fmt.Sprintf("device-review-open:%d", i)).Label(Tf("Review conflict: %s", deviceLabel(x.Name))).
		OnClick(func() { v.open(i) }).
		Style(s.Width(stateW), s.NoShrink(true), s.Padding(4, 6), s.Gap(4), s.Align(s.Center), s.Justify(s.Center), s.TextColor(ink),
			s.Hover(s.Background(pal.hover))).
		Children(func() {
			ui.Text(text).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(ink), s.SingleLine(true))
			ui.Icon(iconForward).Style(s.Width(12), s.Height(12), s.TextColor(ink))
		})
}

// track 是底栏的方向统计。
func (v deviceReviewCtx) track() {
	count := func(glyph *ui.SVG, text string) {
		ui.Row().Style(s.Align(s.Center), s.Gap(5), s.NoShrink(true)).Children(func() {
			ui.Icon(glyph).Style(s.Width(14), s.Height(14), s.TextColor(v.pal.muted))
			ui.Text(text).Style(s.FontSize(12.5), s.TextColor(v.pal.muted), s.SingleLine(true))
		})
	}
	count(iconReviewUpload, Tf("%d to upload", v.up))
	count(iconDownload, Tf("%d to apply", v.down))
}

func (v deviceReviewCtx) foot() {
	d, p, pal := &v.a.device, v.p, v.pal
	if d.busy {
		ui.Text(T("Checking settings…")).Style(s.FontSize(12.5), s.TextColor(pal.muted), s.Padding(6, 0))
	} else if d.message != "" {
		ui.Text(d.message).Style(s.FontSize(12.5), s.TextColor(pal.muted), s.Padding(6, 0))
	}
	ui.Row().Style(s.Height(46), s.NoShrink(true), s.Align(s.Center), s.Gap(8),
		s.BorderWidth(s.Pad(1, 0, 0, 0)), s.BorderColor(pal.hairline), s.Padding(8, 0, 0, 0)).Children(func() {
		v.track()
		if v.pending > 0 {
			// 待选入口直接跳到第一处未决冲突的详情。
			ui.ButtonBase().Key("device-review-remaining").Label(Tf("Choose %d more", v.pending)).
				OnClick(v.openPending).
				Style(s.Height(30), s.Padding(0, 6), s.Radius(6), s.Hover(s.Background(pal.hover))).
				Children(func() {
					ui.Text(Tf("Choose %d more", v.pending)).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(reviewWarnInk), s.SingleLine(true))
				})
		}
		ui.Spacer()
		actionButton(T("Cancel")).Key("device-review-cancel").Disabled(d.busy).OnClick(v.a.cancelDevice)
		if p.code == "" {
			pillButton(nil, T("Confirm sync"), pal.accent, pal.onAccent).Key("device-review-confirm").
				Disabled(d.busy || v.pending > 0).OnClick(v.a.confirmDevice)
			return
		}
		// 新空间和换密钥都需先进入恢复码保存页。
		pillButton(nil, T("Save recovery code"), pal.accent, pal.onAccent).Key("device-review-save-code").
			Disabled(d.busy || v.pending > 0).OnClick(func() {
			p.savingCode, d.message = true, ""
			v.refresh()
		})
	})
}

func (v deviceReviewCtx) openPending() {
	for i, x := range v.p.diffs {
		if x.Conflict && x.Choice == ds.Pending {
			v.open(i)
			return
		}
	}
}

func (v deviceReviewCtx) hasOtherPending() bool {
	for i, x := range v.p.diffs {
		if i != v.rv.detail && x.Conflict && x.Choice == ds.Pending {
			return true
		}
	}
	return false
}

// detail 是冲突详情：左侧冲突项列表，右侧上次值、两端可选的值和选完的结果。
func (v deviceReviewCtx) detail() {
	p, pal, rv := v.p, v.pal, v.rv
	var conflicts []int
	resolved := 0
	for i, x := range p.diffs {
		if x.Conflict {
			conflicts = append(conflicts, i)
			if x.Choice != ds.Pending {
				resolved++
			}
		}
	}
	ui.Row().Style(s.Height(44), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.ButtonBase().Key("device-review-back").Label(T("Back to differences")).OnClick(v.back).
			Style(s.Height(30), s.Padding(0, 8), s.Gap(6), s.Radius(6), s.TextColor(pal.accent), s.Hover(s.Background(pal.hover))).
			Children(func() {
				ui.Icon(iconBack).Style(s.Width(14), s.Height(14))
				ui.Text(T("Back to differences")).Style(s.FontSize(13), s.FontWeight(600))
			})
		ui.Spacer()
		ui.Text(Tf("Resolved %d / %d", resolved, len(conflicts))).Style(s.FontSize(12.5), s.TextColor(pal.muted))
		ui.Box().Style(s.Width(1), s.Height(16), s.Background(pal.hairline), s.Margin(0, 6))
		v.undoButton()
	})
	navW := float32(200)
	if v.narrow {
		navW = 160
	}
	ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch),
		s.BorderWidth(s.Pad(1, 0, 0, 0)), s.BorderColor(pal.hairline)).Children(func() {
		nav := ui.List(conflicts, func(i int) int { return i }, func(i int, _ ui.ListRow) { v.navRow(i) })
		nav.Key("device-review-nav").Style(s.Width(navW), s.MinHeight(0), s.Padding(8, 8, 0, 0)).TrackScroll(rv.nav)
		ui.Box().Style(s.Width(1), s.Background(pal.hairline))
		ui.ScrollView().Key("device-review-article").TrackScroll(rv.article).
			Style(s.Grow(1), s.MinWidth(0), s.Padding(14, 24)).Children(func() { v.article(rv.detail) })
	})
	ui.Row().Style(s.Height(52), s.NoShrink(true), s.Align(s.Center), s.Gap(14),
		s.BorderWidth(s.Pad(1, 0, 0, 0)), s.BorderColor(pal.hairline), s.Padding(8, 0, 0, 0)).Children(func() {
		v.track()
		ui.Spacer()
		switch {
		case v.hasOtherPending():
			pillButton(nil, T("Next conflict"), pal.accent, pal.onAccent).Key("device-review-next").OnClick(v.next)
		case v.pending == 0:
			pillButton(nil, T("Check all differences"), pal.accent, pal.onAccent).Key("device-review-check").OnClick(v.back)
		}
	})
}

func (v deviceReviewCtx) navRow(i int) {
	p, pal := v.p, v.pal
	x := p.diffs[i]
	active := i == v.rv.detail
	b := ui.ButtonBase().Key(fmt.Sprintf("device-review-nav:%d", i)).Label(Tf("Conflict: %s", deviceLabel(x.Name))).
		OnClick(func() { v.open(i) }).
		Style(s.Width(s.Fill), s.MinHeight(38), s.Padding(6, 10), s.Gap(8), s.Justify(s.Start), s.Radius(6),
			s.Hover(s.Background(pal.hover)),
			s.When(active, s.Background(pal.selectedTint()), s.TextColor(pal.accent)))
	if active {
		b.Current(ui.CurrentItem)
	}
	b.Children(func() {
		ui.Text(deviceLabel(x.Name)).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.FontWeight(500), s.SingleLine(true)).TooltipTruncated()
		if x.Choice == ds.Pending {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.NoShrink(true), s.Background(reviewWarnInk))
			return
		}
		ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(reviewKeepInk))
	})
}

func (v deviceReviewCtx) article(i int) {
	p, pal := v.p, v.pal
	x := p.diffs[i]
	ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Margin(0, 0, 8, 0)).Children(func() {
		ui.Text(deviceReviewGroup(x.Name)).Style(s.FontSize(12.5), s.TextColor(pal.muted))
		ui.Icon(iconForward).Style(s.Width(12), s.Height(12), s.TextColor(pal.faint))
		ui.Text(deviceLabel(x.Name)).Style(s.Grow(1), s.MinWidth(0), s.FontSize(18), s.FontWeight(650), s.TextColor(pal.text))
	})
	if prev, ok := p.reviewPrevious(i); ok {
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true), s.Padding(8, 0, 12, 0)).Children(func() {
			ui.Text(T("Last synced")).Style(s.FontSize(12.5), s.TextColor(pal.muted))
			ui.Text(syncDisplay(x.Name, prev)).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(pal.text))
		})
	} else {
		ui.Text(T("No previous sync")).Style(s.TextColor(pal.muted), s.FontSize(12), s.MarginBottom(12))
	}
	v.cell(i, ds.Local, syncDisplay(x.Name, x.Here), true)
	v.cell(i, ds.Remote, syncDisplay(x.Name, x.There), true)
	ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true), s.Padding(12, 0)).Children(func() {
		if x.Choice == ds.Pending {
			ui.Text(T("Choose the value to keep on both sides.")).Style(s.FontSize(13), s.TextColor(reviewWarnInk))
			return
		}
		side, action, glyph, value := T("this computer"), T("upload to drive"), iconReviewUpload, syncDisplay(x.Name, x.Here)
		if x.Choice == ds.Remote {
			side, action, glyph, value = T("drive"), T("apply to this computer"), iconDownload, syncDisplay(x.Name, x.There)
		}
		ui.Icon(glyph).Style(s.Width(14), s.Height(14), s.TextColor(pal.muted))
		ui.Text(Tf("Keep %s, %s", side, action)).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(pal.text))
		if x.Choice == ds.Local && x.Here == "" || x.Choice == ds.Remote && x.There == "" {
			ui.Text(T("Will remove this setting on both sides.")).Style(s.FontSize(13), s.TextColor(pal.muted))
		} else if len([]rune(value)) <= 12 {
			ui.Text(Tf("Both sides will use “%s”", value)).Style(s.FontSize(13), s.TextColor(pal.muted))
		}
	})
}

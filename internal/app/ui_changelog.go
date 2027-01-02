package app

import (
	"embed"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/buildinfo"
	"mygo-music/internal/i18n"
)

// whatsNewVersion 是这次运行的版本，测试替换它：未打包时框架报不出版本。
var whatsNewVersion = func() string { return mygo.App.Version() }

// whatsNewDialog 是升级后第一次打开时弹出的变化摘要，和设置页里各版本
// 是否展开。
type whatsNewDialog struct {
	open    *ui.Signal[bool]
	entries []changelogVersion // 上次运行的版本之后，到当前版本，新的在前
}

// checkWhatsNew 记下这次运行的版本，并在比上次更新的版本第一次打开时
// 准备弹窗。跨几个版本升级时中间所有版本一起显示；全新安装不弹，带这个
// 功能之前就在用的安装补弹一次当前版本。
func (a *app) checkWhatsNew() {
	version := strings.TrimSpace(whatsNewVersion())
	last := a.settings.LastRunVersion
	if version == "" || version == last {
		return
	}
	a.settings.LastRunVersion = version
	a.settings.save()
	// 关掉时也记下版本：重新打开只对以后的升级生效，不补发积压的变化。
	if a.settings.WhatsNewOff {
		return
	}
	// 全新安装不弹；带这个功能之前就在用的安装补弹一次当前版本的变化。
	if last == "" && !oldInstall() {
		return
	}
	entries := releaseNotesSince(a.releaseNotes, version, last)
	if len(entries) == 0 {
		return
	}
	a.whatsNew.entries = entries
	a.openWhatsNew()
}

// whatsNewDelay 让弹窗等首页画好再开，别盖在还没载入内容的页面上。
var whatsNewDelay = 600 * time.Millisecond

// openWhatsNew 打开弹窗。有窗口时稍等再开；测试里没有窗口，直接开。
func (a *app) openWhatsNew() {
	open := func() { ensureSignal(&a.whatsNew.open).Set(true) }
	if a.win == nil {
		open()
		return
	}
	time.AfterFunc(whatsNewDelay, func() { mygo.RunOnMain(open) })
}

// updateHeader keeps the version and manual check together, ahead of preferences.
func (a *app) updateHeader(version, check string) {
	p := appPalette
	if version == "" {
		version = buildinfo.Version()
	}
	size := ui.Current().Size()
	narrow := func() bool { return size.Get().Width-settingsNavWidth() < 530 }
	ui.Row().Style(style.Align(style.Center), style.Gap(16), style.Padding(16), style.Margin(4, 0, 12, 0),
		style.Radius(12), style.Background(p.subtle), style.When(narrow, style.Direction(style.Vertical), style.Align(style.Start))).Children(func() {
		ui.Row().Style(style.Grow(1), style.Gap(16), style.Align(style.Center)).Children(func() {
			updater.ReleaseCover(brandMark, 52)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
				ui.Text(productName).Style(style.FontSize(19), style.FontWeight(700), style.TextColor(p.text))
				ui.Row().Style(style.Align(style.Center), style.Gap(12), style.Wrap(true)).Children(func() {
					ui.Text(Tf("Current Version %s", version)).Style(style.FontSize(13), style.TextColor(p.muted))
					ui.Link(T("Website"), "https://github.com/zxbdzh/oh-mygo-music").Style(style.FontSize(13))
				})
			})
		})
		if !a.updates {
			return
		}
		ui.Column().Style(style.Gap(5), style.Align(style.End), style.When(narrow, style.Align(style.Start))).Children(func() {
			pillButton(iconRefresh, check, p.accent, p.onAccent).Key("check-updates").OnClick(func() { checkForUpdates() })
			if next := availableUpdate(); next != "" {
				ui.Text(Tf("New version %s", next)).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.accent))
			} else if t := lastUpdateCheck(); !t.IsZero() {
				ui.Text(Tf("Last checked: %s", i18n.Ago(t, time.Now()))).Style(style.FontSize(12), style.TextColor(p.muted))
			}
		})
	})
}

// 功能图按 Markdown 小标题复用；只从内嵌资源取图，旧版无图仍可阅读全文。
//
//go:embed releaseart/*.jpg
var releaseArtFS embed.FS

var releaseArt = sync.OnceValue(func() map[string]*ui.Bitmap {
	art := make(map[string]*ui.Bitmap)
	entries, _ := releaseArtFS.ReadDir("releaseart")
	for _, entry := range entries {
		data, err := releaseArtFS.ReadFile("releaseart/" + entry.Name())
		if err != nil {
			continue
		}
		if img, err := ui.DecodeBitmap(data); err == nil {
			art[strings.TrimSuffix(entry.Name(), ".jpg")] = img
		}
	}
	return art
})

// 只滚动内容。跨版本升级时，先显示本版，再按版本展开之前错过的变化。
func (a *app) whatsNewDialogView() {
	p, d := a.pal, &a.whatsNew
	a.dialog(ensureSignal(&d.open), func(backdrop, panel ui.Element) {
		window := ui.Current().Size()
		backdrop.Style(style.Background(style.RGBA(10, 16, 30, 0.42)))
		panel.Style(style.Width(func() float32 { return min(684, window.Get().Width-40) }), style.MaxHeight(func() float32 { return min(622, window.Get().Height-64) }), style.Padding(16, 20), style.Radius(16), style.Gap(12), style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline), style.Shadow(style.BoxShadow{Y: 18, Blur: 52, Spread: -10, Color: style.RGBA(0, 0, 0, 0.32)}))
		ui.Row().Style(style.Align(style.Center), style.Gap(12), style.NoShrink(true)).Children(func() {
			title := T("What's New")
			if len(d.entries) > 0 {
				title = Tf("What's new in %s", "v"+d.entries[0].Version)
			}
			ui.Text(title).Style(style.FontSize(19), style.FontWeight(700), style.TextColor(p.text))
			if len(d.entries) > 1 {
				ui.Text(Tf("Changes in %d versions", len(d.entries))).Style(style.FontSize(12), style.TextColor(p.muted))
			}
			ui.Spacer()
			iconButton(iconX, 16, p.muted, T("Close")).OnClick(func() { d.open.Set(false) })
		})
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Column().Style(style.Gap(8)).Children(func() {
				for i, v := range d.entries {
					if i == 0 {
						releaseHighlights(v, p, false)
						continue
					}
					releaseDisclosure("v"+v.Version, v.Summary, nil, p, func() { releaseHighlights(v, p, false) })
				}
			})
		})
		ui.Row().Style(style.Gap(10), style.NoShrink(true), style.Align(style.Center)).Children(func() {
			pillButton(iconHistory, T("All Release Notes"), style.Transparent, p.accent).Key("whatsnew-all").OnClick(func() {
				d.open.Set(false)
				a.settingsPage, a.settingsQuery = "changelog", ""
				a.openSettings()
			})
			ui.Spacer()
			pillButton(nil, T("Got it"), p.hover.Over(p.bg), p.text).Key("whatsnew-close").OnClick(func() { d.open.Set(false) })
		})
	})
}

// 预览只截第一句，完整说明始终由同一组原文展开。
func releasePreview(line string) string {
	for i, r := range line {
		if strings.ContainsRune("。！？", r) {
			return line[:i+len(string(r))]
		}
	}
	return line
}

func releaseHighlights(v changelogVersion, p palette, history bool) {
	groups := v.Groups
	plain := len(groups) < 2 || groups[0].Title == ""
	if (history || plain) && v.Summary != "" {
		ui.Text(v.Summary).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(p.text), style.LineHeight(1.45))
	}
	// 单类修复不用教程；未分组旧版直接展示，混排仍保留原分类。
	if plain {
		if len(groups) < 2 {
			releaseLines(v.Lines, p)
		} else {
			releaseGroups(groups, p)
		}
		return
	}
	// 首屏最多展示三个分组，剩余条目按原顺序折叠，不丢弃正文。
	start := 0
	if !history {
		g := groups[0]
		teaser := g.preview()
		if intro := releasePreview(v.Summary); strings.Contains(intro, g.Title) {
			teaser = intro
		}
		releaseHero(g, teaser, p)
		start = 1
	} else if releaseArt()[groups[0].Title] != nil && releaseArt()[groups[1].Title] != nil {
		releaseTiles(groups[:2], p)
		start = 2
	}
	n := min(3, len(groups))
	for _, g := range groups[start:n] {
		releaseDisclosure(g.Title, g.preview(), releaseArt()[g.Title], p, func() { releaseLines(g.Lines, p) })
	}
	if len(groups) > n {
		releaseDisclosure(T("Other improvements and fixes"), "", nil, p, func() { releaseGroups(groups[n:], p) })
	}
}

func (g releaseGroup) preview() string {
	if len(g.Lines) == 0 {
		return ""
	}
	return releasePreview(g.Lines[0])
}

func releaseHero(g releaseGroup, teaser string, p palette) {
	expanded := ui.NewSignal(false)
	ui.Row().Style(style.Align(style.Center), style.Padding(12, 16), style.Gap(12), style.Radius(12), style.Background(style.LightDark(style.Hex("#eef1f6"), style.Hex("#0c0c0d")))).Children(func() {
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(9), style.Align(style.Start)).Children(func() {
			ui.Text(g.Title).Style(style.FontSize(25), style.FontWeight(700), style.TextColor(p.text), style.MaxLines(2))
			ui.Text(teaser).Style(style.FontSize(14), style.TextColor(p.text), style.LineHeight(1.45), style.MaxLines(3)).TooltipTruncated()
			pillButtonDyn(nil, func() string {
				if expanded.Get() {
					return T("Collapse")
				}
				return T("See how it works")
			}, p.accent, p.onAccent).OnClick(func() { expanded.Set(!expanded.Peek()) })
		})
		if art := releaseArt()[g.Title]; art != nil {
			ui.Image(art).Fit(ui.Contain).Style(style.Width(272), style.Height(150), style.Radius(9)).Label(g.Title)
		} else {
			updater.ReleaseCover(brandMark, 80)
		}
	})
	ui.Show(expanded.Get, func() { releaseLines(g.Lines, p) })
}

func releaseTiles(groups []releaseGroup, p palette) {
	active := ui.NewSignal(-1)
	window := ui.Current().Size()
	// 图片有自己的固有尺寸，直接设宽高比仍会按原图高度布局；两列共用一个随窗口变化的高度。
	height := func() float32 {
		return min(220, max(112, (window.Get().Width-settingsNavWidth()-100)/4))
	}
	ui.Row().Style(style.Gap(14)).Children(func() {
		for i, g := range groups {
			pressGlass(ui.ButtonBase(), 8).Key(i).Label(g.Title).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Direction(style.Vertical), style.Align(style.Stretch), style.Gap(6), style.Radius(8), style.Hover(style.Background(p.subtle))).OnClick(func() {
				if active.Peek() == i {
					active.Set(-1)
				} else {
					active.Set(i)
				}
			}).Children(func() {
				ui.Image(releaseArt()[g.Title]).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(height), style.Background(style.Hex("#0c0c0d")), style.Radius(8))
				ui.Row().Style(style.Align(style.Center)).Children(func() {
					ui.Text(g.Title).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.text))
					ui.Spacer()
					releaseChevron(func() bool { return active.Get() == i }, p)
				})
			})
		}
	})
	ui.Dynamic(func() {
		if i := active.Get(); i >= 0 {
			releaseLines(groups[i].Lines, p)
		}
	})
}

func releaseChevron(open func() bool, p palette) {
	ui.Icon(iconDown).Style(style.Width(13), style.Height(13), style.TextColor(p.muted), style.Rotate(func() float64 {
		if open() {
			return 180
		}
		return -90
	})).IgnoreInput(true)
}

func releaseDisclosure(title, description string, art *ui.Bitmap, p palette, details func()) {
	open := ui.NewSignal(false)
	pressGlass(ui.ButtonBase(), 8).Label(title).Style(style.Align(style.Center), style.Padding(7, 9), style.Gap(12), style.Radius(8), style.Hover(style.Background(p.subtle))).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
		if art != nil {
			ui.Image(art).Fit(ui.Cover).Style(style.Width(74), style.Height(42), style.Radius(6))
		} else if description != "" {
			ui.Box().Style(style.Width(74), style.Height(42), style.Align(style.Center), style.Justify(style.Center), style.Background(p.accent.Alpha(0.10)), style.Radius(6)).Children(func() {
				ui.Icon(iconSparkles).Style(style.Width(22), style.Height(22), style.TextColor(p.accent))
			})
		}
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(3)).Children(func() {
			ui.Text(title).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.text))
			if description != "" {
				ui.Text(description).Style(style.FontSize(13), style.TextColor(p.muted), style.MaxLines(1)).TooltipTruncated()
			}
		})
		releaseChevron(open.Get, p)
	})
	ui.Show(open.Get, details)
}

func releaseGroups(groups []releaseGroup, p palette) {
	for _, g := range groups {
		if g.Title != "" {
			ui.Text(g.Title).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.text))
		}
		releaseLines(g.Lines, p)
	}
}

func releaseLines(lines []string, p palette) {
	ui.Column().Style(style.Gap(7), style.Padding(4, 8)).Children(func() {
		for _, line := range lines {
			ui.Row().Style(style.Align(style.Start), style.Gap(10)).Children(func() {
				ui.Box().Style(style.Width(5), style.Height(5), style.Radius(3), style.MarginTop(8), style.Background(p.accent), style.NoShrink(true))
				ui.Text(line).Style(style.Grow(1), style.MinWidth(0), style.FontSize(14), style.TextColor(p.text), style.LineHeight(1.5)).Selectable()
			})
		}
	})
}

func (a *app) releaseNotesPage(block settingsBlock) {
	if len(a.releaseNotes) == 0 {
		block(T("Release Notes"), func() {
			ui.Text(T("The release notes aren't included in this build.")).Style(style.Padding(16, 12), style.FontSize(12.5), style.TextColor(appPalette.muted))
		})
		return
	}
	version := strings.TrimPrefix(whatsNewVersion(), "v")
	if version == "" {
		version = buildinfo.Version()
	}
	for i, v := range a.releaseNotes {
		block(Tf("Version %s", v.Version)+" "+v.Summary, func() { a.releaseNotesRow(v, v.Version == version, i == len(a.releaseNotes)-1) })
	}
}

func (a *app) releaseNotesRow(v changelogVersion, current, last bool) {
	p := appPalette
	open := a.releaseNotesOpen[v.Version]
	dot := p.faint
	if current {
		dot = p.accent
	}
	ui.Row().Key(v.Version).Style(style.Gap(14), style.Align(style.Stretch)).Children(func() {
		ui.Column().Style(style.Align(style.Center), style.Width(14), style.NoShrink(true)).Children(func() {
			ui.Box().Style(style.Width(1), style.Height(15), style.Background(p.hairline))
			ui.Box().Style(style.Width(10), style.Height(10), style.Radius(5), style.Background(dot))
			if !last {
				ui.Box().Style(style.Width(1), style.Grow(1), style.Background(p.hairline))
			}
		})
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(8), style.PaddingBottom(14)).Children(func() {
			pressGlass(ui.ButtonBase(), 8).Label("v"+v.Version).Style(style.Height(40), style.Align(style.Center), style.Gap(10), style.PaddingX(6), style.Radius(8), style.Hover(style.Background(p.hover.Over(p.bg)))).OnClick(func() {
				a.releaseNotesOpen[v.Version] = !open
				bump(a.settingsRev)
			}).Children(func() {
				ui.Text("v"+v.Version).Style(style.FontSize(16), style.FontWeight(700), style.TextColor(p.text))
				if current {
					ui.Text(T("Current version")).Style(style.FontSize(12), style.TextColor(p.accent), style.Background(p.accent.Alpha(0.12)), style.Radius(6), style.Padding(3, 7))
				}
				ui.Text(v.Date).Style(style.FontSize(12), style.TextColor(p.muted))
				ui.Spacer()
				releaseChevron(func() bool { return open }, p)
			})
			if open {
				releaseHighlights(v, p, true)
			} else if v.Summary != "" {
				ui.Text(v.Summary).Style(style.FontSize(13), style.TextColor(p.muted), style.MaxLines(1)).TooltipTruncated()
			}
		})
	})
}

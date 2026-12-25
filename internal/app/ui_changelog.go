package app

import (
	"strings"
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

// Only the changes scroll, even when several releases were installed at once.
func (a *app) whatsNewDialogView() {
	p, d := a.pal, &a.whatsNew
	a.dialog(ensureSignal(&d.open), func(backdrop, panel ui.Element) {
		window := ui.Current().Size()
		backdrop.Style(style.Background(style.RGBA(10, 16, 30, 0.38)))
		panel.Style(style.Width(func() float32 { return min(588, window.Get().Width-40) }),
			style.MaxHeight(func() float32 { return min(540, window.Get().Height-72) }),
			style.Padding(24), style.Radius(18), style.Gap(18), style.Background(p.bg),
			style.BorderWidth(1), style.BorderColor(p.hairline),
			style.Shadow(style.BoxShadow{Y: 18, Blur: 52, Spread: -10, Color: style.RGBA(0, 0, 0, 0.32)}))
		ui.Row().Style(style.Gap(16), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			updater.ReleaseCover(brandMark, 56)
			ui.Column().Style(style.Gap(4), style.Grow(1)).Children(func() {
				title, subtitle := T("What's New"), ""
				if len(d.entries) > 0 {
					title = Tf("Updated to %s", "v"+d.entries[0].Version)
					subtitle = d.entries[0].Date
				}
				if len(d.entries) > 1 {
					subtitle = Tf("Changes in %d versions", len(d.entries))
				}
				ui.Text(title).Style(style.FontSize(20), style.FontWeight(700), style.TextColor(p.text))
				if subtitle != "" {
					ui.Text(subtitle).Style(style.FontSize(13), style.TextColor(p.muted))
				}
			})
		})
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Radius(10), style.Padding(16, 18),
			style.Background(style.LightDark(style.Hex("#eef1f6"), style.Hex("#202329")))).Children(func() {
			ui.Column().Style(style.Gap(20)).Children(func() {
				for _, v := range d.entries {
					ui.Column().Style(style.Gap(10)).Children(func() {
						ui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
							if len(d.entries) == 1 {
								ui.Text(T("What's New")).Style(style.FontSize(15), style.FontWeight(650), style.TextColor(p.text))
							} else {
								releaseTitle(v, p)
							}
							ui.Spacer()
							ui.Text(changeCount(len(v.Lines))).Style(style.FontSize(12), style.TextColor(p.muted))
						})
						releaseLines(v, p)
					})
				}
			})
		})
		ui.Row().Style(style.Gap(10), style.NoShrink(true), style.Align(style.Center)).Children(func() {
			pillButton(iconHistory, T("All Release Notes"), p.subtle, p.text).Key("whatsnew-all").OnClick(func() {
				d.open.Set(false)
				a.settingsPage, a.settingsQuery = "changelog", ""
				a.openSettings()
			})
			ui.Spacer()
			pillButton(nil, T("Done"), p.accent, p.onAccent).Key("whatsnew-close").OnClick(func() { d.open.Set(false) })
		})
	})
}

func releaseTitle(v changelogVersion, p palette) {
	ui.Text("v"+v.Version).Style(style.FontSize(15), style.FontWeight(650), style.TextColor(p.text))
	if v.Date != "" {
		ui.Text(v.Date).Style(style.FontSize(12), style.TextColor(p.muted))
	}
}

// Keep wrapped text aligned with the first line instead of with the bullet.
func releaseLines(v changelogVersion, p palette) {
	ui.Column().Style(style.Gap(10)).Children(func() {
		for _, line := range v.Lines {
			ui.Row().Style(style.Align(style.Start), style.Gap(10)).Children(func() {
				ui.Box().Style(style.Width(5), style.Height(5), style.Radius(3), style.MarginTop(8), style.Background(p.accent), style.NoShrink(true))
				ui.Text(line).Style(style.Grow(1), style.MinWidth(0), style.FontSize(14), style.TextColor(p.text), style.LineHeight(1.5)).Selectable()
			})
		}
	})
}

// releaseNotesPage 是设置里的「更新日志」：每个版本一行，点开看具体变化。
// 默认只展开最新的一个，整份历史才不用一口气画完。
func (a *app) releaseNotesPage(block settingsBlock) {
	if len(a.releaseNotes) == 0 {
		block(T("Release Notes"), func() {
			ui.Text(T("The release notes aren't included in this build.")).Style(style.Padding(16, 12), style.FontSize(12.5), style.TextColor(appPalette.muted))
		})
		return
	}
	for _, v := range a.releaseNotes {
		block(Tf("Version %s", v.Version), func() { a.releaseNotesRow(v) })
	}
}

// releaseNotesRow 画一个版本：版本号、日期和条目数，展开后逐条列出变化。
func (a *app) releaseNotesRow(v changelogVersion) {
	p := appPalette
	open := a.releaseNotesOpen[v.Version]
	ui.Column().Style(style.Gap(6), style.Margin(0, 0, 6, 0)).Children(func() {
		head := pressGlass(ui.ButtonBase(), 8).Style(style.Gap(10), style.Align(style.Center), style.Padding(12), style.Radius(8),
			style.Hover(style.Background(p.hover.Over(p.bg))))
		if open {
			head.Style(style.Background(p.subtle))
		}
		head.OnClick(func() {
			a.releaseNotesOpen[v.Version] = !open
			bump(a.settingsRev)
		})
		head.Children(func() {
			releaseTitle(v, p)
			ui.Box().Style(style.Grow(1))
			ui.Text(changeCount(len(v.Lines))).Style(style.FontSize(11.5), style.TextColor(p.faint))
			turn := 0.0
			if open {
				turn = 180
			}
			ui.Icon(iconDown).Style(style.Width(12), style.Height(12), style.TextColor(p.faint), style.Rotate(turn)).IgnoreInput(true)
		})
		if !open {
			return
		}
		ui.Column().Style(style.Padding(6, 12, 12, 12)).Children(func() { releaseLines(v, p) })
	})
}

// changeCount is how many changes a version has, in the singular for one.
func changeCount(n int) string {
	if n == 1 {
		return T("1 change")
	}
	return Tf("%d changes", n)
}

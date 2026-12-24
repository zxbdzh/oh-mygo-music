package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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

// whatsNewDialogView 是升级后的「更新内容」：从上次运行到现在，跨过的
// 每个版本各一段，关掉后本次运行不再出现。
func (a *app) whatsNewDialogView() {
	p := a.pal
	d := &a.whatsNew
	a.dialog(ensureSignal(&d.open), func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		panel.Style(style.Width(460), style.MaxHeight(560), style.Padding(24), style.Radius(18), style.Gap(10),
			style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline), style.Shadow(style.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: style.RGBA(0, 0, 0, 0.4)})).Style(style.Enter(style.Scale(0.94)), style.Exit(style.Scale(0.96)), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
		ui.Text(T("What's New")).Style(style.FontSize(17), style.FontWeight(700))
		if len(d.entries) == 1 {
			ui.Text(Tf("Updated to %s", versionLabel(d.entries[0]))).Style(style.FontSize(12.5), style.TextColor(p.muted))
		} else if len(d.entries) > 1 {
			ui.Text(Tf("Updated to %s · changes in %d versions", versionLabel(d.entries[0]), len(d.entries))).Style(style.FontSize(12.5), style.TextColor(p.muted))
		}
		ui.ScrollView().Style(style.Grow(1), style.MaxHeight(360)).Children(func() {
			for _, v := range d.entries {
				ui.Column().Style(style.Gap(5), style.Margin(0, 0, 14, 0)).Children(func() {
					ui.Text("v"+v.Version).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.text))
					for _, line := range v.Lines {
						ui.Text("• "+line).Style(style.FontSize(12.5), style.TextColor(p.muted), style.LineHeight(1.5))
					}
				})
			}
		})
		ui.Row().Style(style.Gap(10), style.Justify(style.End)).Children(func() {
			pillButton(nil, T("All Release Notes"), p.hover.Over(p.bg), p.text).Key("whatsnew-all").OnClick(func() {
				ensureSignal(&d.open).Set(false)
				a.settingsPage = "changelog"
				a.openSettings()
				bump(a.settingsRev)
			})
			pillButton(nil, T("Done"), p.accent, p.onAccent).Key("whatsnew-close").OnClick(func() {
				ensureSignal(&d.open).Set(false)
			})
		})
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
	ui.Column().Style(style.Padding(16, 10, 16, 12), style.Gap(6)).Children(func() {
		head := pressGlass(ui.ButtonBase(), 6).Style(style.Gap(8), style.Align(style.Center), style.Padding(0), style.Radius(6), style.Hover(style.Background(p.hover.Over(p.bg))))
		head.OnClick(func() {
			a.releaseNotesOpen[v.Version] = !open
			bump(a.settingsRev)
		})
		head.Children(func() {
			ui.Text("v"+v.Version).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(p.text))
			if v.Date != "" {
				ui.Text(v.Date).Style(style.FontSize(12), style.TextColor(p.faint))
			}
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
		for _, line := range v.Lines {
			ui.Text("• "+line).Style(style.FontSize(12.5), style.TextColor(p.muted), style.LineHeight(1.5))
		}
	})
}

// changeCount is how many changes a version has, in the singular for one.
func changeCount(n int) string {
	if n == 1 {
		return T("1 change")
	}
	return Tf("%d changes", n)
}

// versionLabel is a version with its date, as the dialogs name it.
func versionLabel(v changelogVersion) string {
	if v.Date == "" {
		return "v" + v.Version
	}
	return "v" + v.Version + " · " + v.Date
}

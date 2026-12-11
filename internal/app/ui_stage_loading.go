package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// stageLoading 盖住网页舞台创建和首帧呈现之间的空隙。WebView 是独立原生
// 子视图，布局、字体或显卡初始化时会把下面的浏览页和半成品逐帧露出来。
func (a *app) stageLoading() {
	s := &a.stageWeb
	if !a.nowPlaying || a.npPane != paneStage || a.pl.Current() == nil || !s.open || s.presented || s.failed {
		return
	}
	ink := a.stagePalette.ink
	bg, fg, muted := a.pal.bg, a.pal.text, a.pal.muted
	if ink.bg.A != 0 {
		bg, fg, muted = ink.bg, ink.primary, ink.secondary
	}
	tr := a.pl.Current()
	loading := T("Preparing lyric stage…")
	// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Key("stage-loading").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Background(bg), style.TextColor(fg)).
		Label(loading).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !a.stageControls.fullScreen {
			ui.Box().Key("stage-loading-drag").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(topBar())).DragWindow()
		}
		ui.Column().Key("stage-loading-content").Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(14), style.Padding(32)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if art := a.npArt; art != nil && !art.failed && art.bmp != nil {
				ui.Image(art.bmp).Fit(ui.Cover).Key("stage-loading-cover").Style(style.Width(88), style.Height(88), style.Radius(18)).
					Label(T("Album Cover"))
				ui.Text(tr.Name).Style(style.FontSize(22), style.FontWeight(700), style.TextAlign(style.Center), style.MaxWidth(560))
				// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr.ArtistNames()).Style(style.FontSize(13), style.TextColor(muted), style.TextAlign(style.Center), style.MaxWidth(560))
			}
			ui.Row().Key("stage-loading-progress").Style(style.Align(style.Center), style.Gap(9)).Children(func() {
				// 等待通常只有一两帧，用静态色点说明状态，避免再开一条动画刷新链。
				// TODO(mygo 1.0): .Background(ink.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(ink.accent))
				// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(loading).Style(style.FontSize(13.5), style.TextColor(muted))
			})
		})
	})
}

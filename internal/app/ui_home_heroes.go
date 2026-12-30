package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// 电台在首页内容区展示，登录与添加目录只在需要时作为快捷入口。
func (a *app) homeEntries() {
	p, lib := a.pal, a.library
	if !lib.signedOut() && lib.id != local.ID {
		return
	}
	ui.Row().Style(s.Height(32), s.MarginBottom(12), s.Align(s.Center), s.Gap(8)).Children(func() {
		if lib.signedOut() {
			capsuleButton(iconUser, T("Sign In"), p.text, p.bg).Style(s.Height(32)).OnClick(func() { a.promptSignIn(lib) })
		} else if lib.id == local.ID {
			capsuleButton(iconFolder, T("Add Local Music"), p.subtle, p.text).Label(T("Add a Music Folder")).Style(s.Height(32)).OnClick(a.addMusicFolder)
		}
	})
}

// 歌名和主操作沿左侧对齐，右边保留完整的方封面。
func (a *app) homeHero(tr *music.Track) {
	hovered := ui.NewSignal(false)
	p := a.pal
	top, bottom := a.insets()
	// 矮窗先给登录或添加目录的入口留位，再给三行最近播放和底部渐隐留足高度。
	if a.library.signedOut() || a.id == local.ID {
		top += 44
	}
	height := func() float32 {
		return min(258, max(156, ui.Current().Size().Get().Height-top-bottom-pageGap-242))
	}
	pad := func() float32 { return height() * .11 }
	hero := ui.Row().Key("resume").Style(s.Height(height), s.Radius(14), s.Align(s.Center), s.Gap(20), s.PaddingX(pad), s.TextColor(p.text), s.Background(p.subtle))
	hero.ContextMenu(a.songItems(tr, ""))
	hero.Children(func() {
		// 复用方封面的取色，靠封面的一侧更浓，文字一侧保留主题对比度。
		if a.settings.CoverBackdrop && tr.Album.ImageURL != "" {
			ui.DynamicOn(func() *artwork { return a.art.watch(sized(tr.Album.ImageURL, 600), false) }, func(art *artwork) {
				if art == nil || art.failed {
					return
				}
				ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0)).PassThrough(true).Draw(func(cp *ui.Painter, r ui.Rect) {
					cp.FillGradient(r, ui.LinearGradient{Angle: 90, From: art.tint.Alpha(.06), To: art.tint.Alpha(.42)}, 14)
				})
			})
		}
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(func() string {
					kicker := T("Continue Listening")
					if a.ps.playing.Get() {
						kicker = T("Now Playing")
					}
					if pos := a.ps.pos.Get(); pos > 0 {
						return kicker + " · " + clock(pos)
					}
					return kicker
				}).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
			})
			a.trackHint(ui.Text(tr.Name).Style(s.MarginTop(6), s.FontSize(func() float32 { return min(40, 15+height()*.095) }), s.FontWeight(700), s.LetterSpacing(-.8), s.SingleLine(true)), tr)
			sub := tr.ArtistNames()
			if tr.Album.Name != "" {
				if sub != "" {
					sub += " · "
				}
				sub += tr.Album.Name
			}
			ui.Text(sub).TooltipTruncated().Style(s.Margin(4, 0, 0, 0), s.FontSize(14), s.TextColor(p.muted), s.SingleLine(true))
			ui.Row().Style(s.MarginTop(func() float32 { return pad() - 8 }), s.Gap(16), s.Align(s.Center)).Children(func() {
				ui.DynamicOn(a.ps.playing.Get, func(playing bool) {
					icon, text := iconPlay, T("Resume")
					if playing {
						icon, text = iconPause, T("Pause")
					}
					capsuleButton(icon, text, p.text, p.bg).Label(text).Style(s.Height(36), s.Padding(0, 20, 0, 14)).OnClick(a.pl.TogglePlay)
				})
				ui.DynamicOn(func() *playSource { a.ps.queueRev.Get(); return a.playSource }, func(src *playSource) {
					// 最近播放已在紧邻的标题里，使用和侧栏相同的历史图标。
					short := src != nil && src.r.page == pageRecent
					a.sourceLink(p.muted, short, short)
				})
			})
		})
		coverSize := func() float32 { return height() - 2*pad() }
		cover := ui.ButtonBase().Key("resume-cover").Label(T("Now Playing")+" · "+tr.Name).Tooltip(T("Open Now Playing")).OnHover(hovered.Set).
			OnClick(func() {
				a.closeNowPlayingDrawer()
				a.npPane.Set(a.songReadingPane(tr))
				a.nowPlaying.Set(true)
			}).Style(s.Width(coverSize), s.Height(coverSize), s.Radius(10), s.NoShrink(true))
		if !ui.Current().Preferences().ReduceMotion {
			cover.Style(s.Scale(func() float32 { return 1 + 0.02*b2f(hovered.Get()) }))
		}
		cover.Style(a.coverShadow(tr.Album.ImageURL), ui.Animate(&ui.Transition{Pose: true, Shadow: true, Animation: ui.Animation{Duration: 220 * time.Millisecond}}))
		cover.Children(func() { a.coverFill(tr.Album.ImageURL, 600, 10) })
	})
}

// 电台一行：三个入口排成一行，封面在左，名称和简介在右。
func (a *app) homeStations() {
	p, lib := a.pal, a.library
	if len(lib.stations) == 0 {
		return
	}
	a.homeHeading(T("Stations"), func() { a.open(route{page: pageStations}) }, 24)
	ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.GapX(16)).Children(func() {
		for i := range min(3, len(lib.stations)) {
			st := &lib.stations[i]
			hovered := ui.NewSignal(false)
			card := ui.ButtonBase().Key(st.ID).Label(st.Name).OnHover(hovered.Set).OnClick(func() { a.playStation(lib, st) }).
				Style(s.Align(s.Center), s.Gap(12), s.Padding(8), s.Radius(12), s.Background(p.subtle), s.Hover(s.Background(p.hover)),
					s.Y(func() float32 { return -2 * b2f(hovered.Get()) }), pillBtnTransition).
				Children(func() {
					a.cover(st.ImageURL, 96, 56, 8).Style(s.NoShrink(true))
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
						ui.Text(st.Name).Style(s.FontSize(14), s.FontWeight(600), s.SingleLine(true))
						ui.Text(st.Description).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
					})
				})
			a.stationHint(card, lib, st)
		}
	})
}

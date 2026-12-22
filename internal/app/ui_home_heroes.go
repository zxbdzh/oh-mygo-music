package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// 顶部的入口一行：电台、以墙浏览、登录或添加本地音乐。没有入口就不占位置。
func (a *app) homeEntries(feature *music.Section) {
	p, lib := a.pal, a.library
	station := len(lib.stations) > 0
	if !station && feature == nil && !lib.signedOut() && lib.id != local.ID {
		return
	}
	ui.Row().Style(s.Height(32), s.Align(s.Center), s.Gap(8)).Children(func() {
		if station {
			st := &lib.stations[0]
			pillButton(iconWaveform, st.Name, p.subtle, p.text).Style(s.Height(32), s.Radius(999), s.MaxWidth(200)).OnClick(func() { a.playStation(lib, st) })
		}
		if feature != nil {
			pillButton(iconWall, T("Browse as Wall"), p.subtle, p.text).Style(s.Height(32), s.Radius(999)).OnClick(func() { a.browseWall(feature.Title, feature.Tracks) })
		}
		if lib.signedOut() {
			pillButton(iconUser, T("Sign In"), p.text, p.bg).Style(s.Height(32), s.Radius(999)).OnClick(func() { a.promptSignIn(lib) })
		} else if lib.id == local.ID {
			pillButton(iconFolder, T("Add Local Music"), p.subtle, p.text).Label(T("Add a Music Folder")).Style(s.Height(32), s.Radius(999)).OnClick(a.addMusicFolder)
		}
	})
}

// 歌名和主操作沿左侧对齐，右边保留完整的方封面。
func (a *app) homeHero(tr *music.Track) {
	hovered := ui.NewSignal(false)
	blurred := ui.NewMemo(func() *ui.Bitmap { return backdrop(a.art.watch(sized(tr.Album.ImageURL, 600), true)) })
	top, bottom := a.insets()
	// 矮窗在入口和底栏之间留出三行历史，宽高变化时不切掉主封面。
	height := func() float32 {
		return min(252, max(156, ui.Current().Size().Get().Height-top-bottom-pageGap-274))
	}
	pad := func() float32 { return height() / 8 }
	full := []s.Attr{s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Radius(16)}
	hero := ui.Row().Key("resume").Style(s.Height(height), s.Margin(12, 0, 0, 0), s.Radius(16), s.Align(s.Center), s.Gap(24), s.PaddingX(pad), s.TextColor(white))
	hero.ContextMenu(a.songItems(tr, ""))
	hero.Children(func() {
		// 封面没加载好或没有封面时，底先是一块中性的深色渐变。
		ui.Box().Style(full...).Style(ui.GradientFill(ui.LinearGradient{Angle: 135, Oklab: true, From: s.RGB(84, 84, 92), To: s.RGB(38, 38, 44)}))
		ui.Box().Style(full...).Children(func() { artImage(blurred.Get, 16, artIn(blurred.Get)) })
		// 左侧压暗，白字在亮封面上也读得清。
		ui.Box().Style(full...).Style(ui.GradientFill(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
			{Color: s.RGBA(0, 0, 0, 0.70), At: 0}, {Color: s.RGBA(0, 0, 0, 0.58), At: 0.52}, {Color: s.RGBA(0, 0, 0, 0.06), At: 1},
		}}))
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
				}).Style(s.FontSize(12), s.TextColor(white.Alpha(0.78)), s.SingleLine(true))
			})
			ui.Text(tr.Name).Tooltip(tr.Name).Style(s.Margin(4, 0, 0, 0), s.FontSize(func() float32 { return min(38, 16+height()*0.08) }), s.FontWeight(600), s.SingleLine(true))
			sub := tr.ArtistNames()
			if tr.Album.Name != "" {
				if sub != "" {
					sub += " · "
				}
				sub += tr.Album.Name
			}
			ui.Text(sub).TooltipTruncated().Style(s.Margin(4, 0, 0, 0), s.FontSize(14), s.TextColor(white.Alpha(0.88)), s.SingleLine(true))
			ui.Row().Style(s.MarginTop(func() float32 { return pad() - 8 }), s.Gap(16), s.Align(s.Center)).Children(func() {
				ui.DynamicOn(a.ps.playing.Get, func(playing bool) {
					icon, text := iconPlay, T("Resume")
					if playing {
						icon, text = iconPause, T("Pause")
					}
					pillButton(icon, text, white, darkPalette.bg).Label(text).Style(s.Height(36), s.Radius(999), s.Padding(0, 20, 0, 14)).OnClick(a.pl.TogglePlay)
				})
				ui.DynamicOn(func() *playSource { a.ps.queueRev.Get(); return a.playSource }, func(src *playSource) {
					// 最近播放已在紧邻的标题里，使用和侧栏相同的历史图标。
					short := src != nil && src.r.page == pageRecent
					a.sourceLink(white.Alpha(0.9), short, short)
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
		cover.Style(s.Shadow(func() s.BoxShadow {
			if hovered.Get() {
				return s.BoxShadow{Y: 10, Blur: 28, Color: s.RGBA(0, 0, 0, 0.38)}
			}
			return s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.30)}
		}), ui.Animate(&ui.Transition{Pose: true, Shadow: true, Animation: ui.Animation{Duration: 220 * time.Millisecond}}))
		cover.Children(func() { a.coverFill(tr.Album.ImageURL, 600, 10) })
	})
}

// 电台一行：三个入口排成一行，封面在左，名称和简介在右。
func (a *app) homeStations() {
	p, lib := a.pal, a.library
	if len(lib.stations) == 0 {
		return
	}
	a.homeHeading(T("Stations"), func() { a.open(route{page: pageStations}) })
	ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.GapX(16)).Children(func() {
		for i := range min(3, len(lib.stations)) {
			st := &lib.stations[i]
			hovered := ui.NewSignal(false)
			ui.ButtonBase().Key(st.ID).Label(st.Name).OnHover(hovered.Set).OnClick(func() { a.playStation(lib, st) }).
				Style(s.Align(s.Center), s.Gap(12), s.Padding(8), s.Radius(12), s.Background(p.subtle), s.Hover(s.Background(p.hover)),
					s.Y(func() float32 { return -2 * b2f(hovered.Get()) }), pillBtnTransition).
				Children(func() {
					a.cover(st.ImageURL, 96, 56, 8).Style(s.NoShrink(true))
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
						ui.Text(st.Name).Style(s.FontSize(14), s.FontWeight(600), s.SingleLine(true))
						ui.Text(st.Description).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
					})
				})
		}
	})
}

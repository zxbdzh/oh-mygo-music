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

// 继续听大卡：底是这首歌封面自己的模糊放大，中间带阴影的封面，歌名、歌手和播放键。
func (a *app) homeHero(tr *music.Track) {
	hovered := ui.NewSignal(false)
	blurred := ui.NewMemo(func() *ui.Bitmap { return backdrop(a.art.watch(sized(tr.Album.ImageURL, 600), true)) })
	top, bottom := a.insets()
	// 大卡之外，首屏还要放下入口、标题和一排封面（约 360）；窗口矮时大卡先让位。
	height := func() float32 {
		return min(280, max(200, ui.Current().Size().Get().Height-top-bottom-pageGap-360))
	}
	full := []s.Attr{s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Radius(12)}
	hero := ui.Row().Key("resume").Style(s.Height(height), s.Margin(16, 0, 0, 0), s.Radius(12), s.Align(s.Center), s.Gap(32), s.Padding(0, 40), s.TextColor(white))
	hero.OnHover(hovered.Set)
	hero.ContextMenu(a.songItems(tr, ""))
	hero.Children(func() {
		// 封面没加载好或没有封面时，底先是一块中性的深色渐变。
		ui.Box().Style(full...).Style(ui.GradientFill(ui.LinearGradient{Angle: 135, Oklab: true, From: s.RGB(84, 84, 92), To: s.RGB(38, 38, 44)}))
		ui.Box().Style(full...).Children(func() { artImage(blurred.Get, 12, artIn(blurred.Get)) })
		// 左侧压暗，白字在亮封面上也读得清。
		ui.Box().Style(full...).Style(ui.GradientFill(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
			{Color: s.RGBA(0, 0, 0, 0.5), At: 0}, {Color: s.RGBA(0, 0, 0, 0.3), At: 0.5}, {Color: s.RGBA(0, 0, 0, 0.12), At: 1},
		}}))
		coverSize := func() float32 { return height() - 80 }
		cover := ui.Box().Style(s.Width(coverSize), s.Height(coverSize), s.Radius(8), s.NoShrink(true))
		cover.Style(coverZoom(hovered)...)
		cover.Style(s.Shadow(func() s.BoxShadow {
			if hovered.Get() {
				return s.BoxShadow{Y: 16, Blur: 40, Color: s.RGBA(0, 0, 0, 0.6)}
			}
			return s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.5)}
		}), ui.Animate(&ui.Transition{Pose: true, Shadow: true, Animation: ui.Animation{Duration: 300 * time.Millisecond}}))
		cover.Children(func() { a.coverFill(tr.Album.ImageURL, 400, 8) })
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
				ui.Box().Style(s.Grow(1))
				a.queueSourceLink(white.Alpha(0.78))
			})
			ui.Text(tr.Name).Tooltip(tr.Name).Style(s.Margin(4, 0, 0, 0), s.FontSize(24), s.FontWeight(600), s.SingleLine(true))
			sub := tr.ArtistNames()
			if tr.Album.Name != "" {
				sub += " · " + tr.Album.Name
			}
			ui.Text(sub).Style(s.Margin(4, 0, 0, 0), s.FontSize(14), s.TextColor(white.Alpha(0.88)), s.SingleLine(true))
			ui.Row().Style(s.Margin(20, 0, 0, 0)).Children(func() {
				ui.DynamicOn(a.ps.playing.Get, func(playing bool) {
					icon, text := iconPlay, T("Resume")
					if playing {
						icon, text = iconPause, T("Pause")
					}
					pillButton(icon, text, white, darkPalette.bg).Label(text).Style(s.Height(40), s.Radius(999), s.Padding(0, 20, 0, 14)).OnClick(a.pl.TogglePlay)
				})
			})
		})
	})
}

// coverZoom 让封面在卡片悬停时放大 2%；圆角跟着图片走，不裁切邻居。
func coverZoom(hovered *ui.Signal[bool]) []s.Attr {
	if ui.Current().Preferences().ReduceMotion {
		return nil
	}
	return []s.Attr{
		s.Scale(func() float32 { return 1 + 0.02*b2f(hovered.Get()) }),
		ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 400 * time.Millisecond}}),
	}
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

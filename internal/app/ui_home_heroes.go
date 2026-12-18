package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// 大卡的尺寸：封面是正方形，文字在右侧，整行同高。
const (
	heroCover  = float32(96)
	heroHeight = heroCover + 32
)

// 顶部的入口一行：电台（窗口矮时）、以墙浏览、登录或添加本地音乐。没有入口就不占位置。
func (a *app) homeEntries(l homeLayout, feature *music.Section) {
	p, lib := a.pal, a.library
	station := !l.stations && len(lib.stations) > 0
	if !station && feature == nil && !lib.signedOut() && lib.id != local.ID {
		return
	}
	ui.Row().Style(s.Height(36), s.Align(s.Center), s.Gap(8), s.Margin(0, 0, 12, 0)).Children(func() {
		if station {
			st := &lib.stations[0]
			pillButton(iconWaveform, st.Name, p.subtle, p.text).Style(s.Height(32), s.MaxWidth(200)).OnClick(func() { a.playStation(lib, st) })
		}
		if feature != nil {
			pillButton(iconWall, T("Browse as Wall"), p.subtle, p.text).Style(s.Height(32)).OnClick(func() { a.browseWall(feature.Title, feature.Tracks) })
		}
		if lib.signedOut() {
			pillButton(iconUser, T("Sign In"), p.text, p.bg).Style(s.Height(32)).OnClick(func() { a.promptSignIn(lib) })
		} else if lib.id == local.ID {
			pillButton(iconFolder, T("Add Local Music"), p.subtle, p.text).Label(T("Add a Music Folder")).Style(s.Height(32)).OnClick(a.addMusicFolder)
		}
	})
}

// 最近播放的大卡一行：续播卡在左，后面跟最近播放；窄窗少排几张。
// 返回已经排在卡上的最近播放下标，列表不再重复它们。
func (a *app) homeCards(l homeLayout, recent []music.Track, tr *music.Track) []int {
	avail := 0
	for i := range recent {
		if !recent[i].Unavailable && !sameTrack(&recent[i], tr) {
			avail++
		}
	}
	if tr == nil && avail == 0 {
		return nil
	}
	a.homeHeading(T("Recently Played"), l.scale, func() { a.open(route{page: pageRecent}) }, 0)
	// 一行最多三张卡；续播卡占一份半，其余的最近播放卡各占一份。
	total := 1
	if l.width >= 900 {
		total = 3
	} else if l.width >= 560 {
		total = 2
	}
	slots := total
	if tr == nil {
		slots = min(total, avail)
	} else {
		slots = total - 1
	}
	const gap = float32(16)
	var cw, rw float32 // 续播卡和最近播放卡的宽度
	switch {
	case tr != nil && total > 1:
		rw = min((l.width-gap*float32(total-1))/(float32(total)+0.5), 300)
		cw = rw * 1.5
	case tr != nil:
		cw = min(l.width, 560)
	default:
		rw = min((l.width-gap*float32(slots-1))/float32(slots), 440)
		if slots == 1 {
			rw = min(l.width, 560) // 只剩一张时不留空格
		}
	}
	var shown []int
	ui.Row().Style(s.Gap(gap)).Children(func() {
		if tr != nil {
			a.homeResume(tr, cw)
		}
		for i := range recent {
			if len(shown) == slots {
				break
			}
			if recent[i].Unavailable || sameTrack(&recent[i], tr) {
				continue
			}
			shown = append(shown, i)
			a.homeRecentCard(&recent[i], rw, func() {
				a.playSource = &playSource{title: T("Recently Played"), r: route{page: pageRecent, src: a.id}, row: i}
				a.pl.PlayTrack(recent, i)
			})
		}
	})
	return shown
}

// homeCard 是大卡的底：比页面深一档的底色，指针下抬起 2px 并带一层软阴影。
func (a *app) homeCard(cw float32, hovered *ui.Signal[bool], body func()) ui.Element {
	p := a.pal
	card := ui.ButtonBase().FocusRing(false).Style(s.Width(cw), s.Height(heroHeight), s.Padding(16), s.Gap(14), s.Align(s.Center), s.Radius(14), s.Background(p.subtle))
	card.OnHover(hovered.Set)
	card.Style(cardLift(hovered, p)...)
	card.Children(body)
	return card
}

// cardLift 让卡片在指针下抬起 2px 并带一层软阴影；系统要求减少动效时只换底色。
func cardLift(hovered *ui.Signal[bool], p palette) []s.Attr {
	if ui.Current().Preferences().ReduceMotion {
		return []s.Attr{s.Hover(s.Background(p.hover))}
	}
	return []s.Attr{
		s.Y(func() float32 { return -2 * b2f(hovered.Get()) }),
		s.Shadow(func() s.BoxShadow {
			if hovered.Get() {
				return s.BoxShadow{Y: 8, Blur: 24, Spread: -6, Color: p.cardShade}
			}
			return s.BoxShadow{}
		}),
		ui.Animate(&ui.Transition{Pose: true, Shadow: true, Animation: ui.Animation{Duration: 180 * time.Millisecond}}),
	}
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

// 最近播放的大卡：点一下从这首歌起顺着整段历史听，右键是单曲菜单。
func (a *app) homeRecentCard(tr *music.Track, cw float32, play func()) {
	p := a.pal
	hovered := ui.NewSignal(false)
	card := a.homeCard(cw, hovered, func() {
		ui.Box().Style(s.Width(heroCover), s.Height(heroCover), s.NoShrink(true)).Children(func() {
			a.cover(tr.Album.ImageURL, 200, heroCover, 10).Style(coverZoom(hovered)...)
			a.coverPlayButton(hovered, play)
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(tr.Name).Tooltip(tr.Name).Style(s.FontSize(17), s.FontWeight(600), s.SingleLine(true))
			ui.Text(tr.ArtistNames()).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true))
		})
	})
	card.Key(trackKey{tr.Source, tr.ID}).Label(tr.Name).OnClick(play).ContextMenu(a.songItems(tr, ""))
}

// 窗口够高时，三个电台入口排成一行。
func (a *app) homeStations(l homeLayout) {
	p, lib := a.pal, a.library
	a.homeHeading(T("Stations"), l.scale, nil, 26)
	ui.Row().Style(s.Gap(12)).Children(func() {
		for i := range min(3, len(lib.stations)) {
			st := &lib.stations[i]
			ui.ButtonBase().Key(st.ID).Label(st.Name).Style(s.Height(56), s.Grow(1), s.Basis(0), s.MaxWidth(l.width/3), s.MinWidth(0), s.Padding(0, 12), s.Align(s.Center), s.Gap(10), s.Background(p.subtle), s.Radius(12), s.Hover(s.Background(p.hover))).OnClick(func() { a.playStation(lib, st) }).Children(func() {
				if st.ImageURL != "" {
					a.cover(st.ImageURL, 96, 36, 6)
				} else {
					ui.Icon(iconWaveform).Style(s.Width(20), s.Height(20), s.TextColor(p.accent))
				}
				ui.Text(st.Name).Style(s.FontSize(14), s.FontWeight(600), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				ui.Icon(iconPlay).Style(s.Width(14), s.Height(14))
			})
		}
	})
}

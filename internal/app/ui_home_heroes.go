package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// 问候语一行：音源名、电台入口（窗口矮时只留一枚胶囊）和登录、添加本地音乐的入口。
func (a *app) homeGreeting(l homeLayout, feature *music.Section) {
	p, lib := a.pal, a.library
	scale := l.scale
	ui.Row().Style(s.Height(36+22*scale), s.Align(s.Center), s.Gap(8), s.Padding(0, 0, 6, 0)).Children(func() {
		ui.Text(greeting(ui.Current().Now())).Style(s.FontSize(23+8*scale), s.FontWeight(700), s.SingleLine(true))
		name := lib.name()
		if lib.account != nil && lib.account.Name != "" {
			name = lib.account.Name
		}
		ui.Text(name).Style(s.FontSize(15), s.TextColor(p.muted), s.Grow(1), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
		if !l.stations && len(lib.stations) > 0 {
			st := &lib.stations[0]
			pillButton(iconWaveform, st.Name, p.subtle, p.text).Style(s.Height(29), s.MaxWidth(150)).OnClick(func() { a.playStation(lib, st) })
		}
		if feature != nil {
			pillButton(iconWall, T("Browse as Wall"), p.subtle, p.text).Style(s.Height(29)).OnClick(func() { a.browseWall(feature.Title, feature.Tracks) })
		}
		if lib.signedOut() {
			pillButton(iconUser, T("Sign In"), p.text, p.bg).Style(s.Height(29)).OnClick(func() { a.promptSignIn(lib) })
		} else if lib.id == local.ID {
			pillButton(iconFolder, T("Add Local Music"), p.subtle, p.text).Label(T("Add a Music Folder")).Style(s.Height(29)).OnClick(a.addMusicFolder)
		}
	})
}

// 大卡一行最多三张，窄窗少排几张；返回已经排在卡上的最近播放下标，列表不再重复它们。
func (a *app) homeCards(l homeLayout, recent []music.Track, tr *music.Track) []int {
	if tr == nil && len(recent) == 0 {
		return nil
	}
	// 一行最多三张，续播卡占掉一格；只剩一张时不留空格，卡片放宽到半屏以内。
	slots := 1
	if l.width >= 900 {
		slots = 3
	} else if l.width >= 560 {
		slots = 2
	}
	cols := slots
	if tr != nil {
		cols--
	}
	if tr != nil && len(recent) == 0 || tr == nil && len(recent) == 1 {
		cols, slots = 1, 1
	}
	const gap = float32(12)
	cw := min((l.width-gap*float32(slots-1))/float32(slots), 420)
	if slots == 1 {
		cw = min(l.width, 560)
	}
	ch := max(132, min(cw*.62, 220))
	var shown []int
	ui.Row().Style(s.Gap(gap), s.Margin(0, 0, 10, 0)).Children(func() {
		if tr != nil {
			a.homeResume(tr, cw, ch)
		}
		for i := range recent {
			if len(shown) == cols {
				break
			}
			if recent[i].Unavailable || sameTrack(&recent[i], tr) {
				continue
			}
			shown = append(shown, i)
			a.homeRecentCard(&recent[i], cw, ch, func() {
				a.playSource = &playSource{title: T("Recently Played"), r: route{page: pageRecent, src: a.id}, row: i}
				a.pl.PlayTrack(recent, i)
			})
		}
	})
	return shown
}

// homeCard 是一张以封面为底的大卡：封面加载前先铺深色，白字压在底部渐变上；没有封面时退成普通卡片。
// body 拿到的是卡上的文字色，以及压在文字色上的按钮底色。
func (a *app) homeCard(cw, ch float32, url string, body func(ink, dim, fill s.Color)) ui.Element {
	p := a.pal
	ink, dim, fill, base := p.text, p.muted, p.bg, p.subtle
	if url != "" {
		ink, dim, fill, base = white, white.Alpha(0.78), s.RGB(28, 28, 32), s.RGB(28, 28, 32)
	}
	card := ui.ButtonBase().Style(s.Width(cw), s.Height(ch), s.Radius(12), s.Background(base)).FocusRing(false)
	card.Children(func() {
		if url != "" {
			bmp := ui.NewMemo(func() *ui.Bitmap { return bitmap(a.art.watch(sized(url, 400), false)) })
			ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Radius(12)).Children(func() {
				artImage(bmp.Get, 12, artIn(bmp.Get))
			})
			ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0)).PassThrough(true).Draw(func(q *ui.Painter, r ui.Rect) {
				q.FillGradient(r, ui.LinearGradient{From: s.Transparent, To: s.RGBA(0, 0, 0, 0.66), Angle: 180, Start: 0.3}, 12)
			})
		}
		body(ink, dim, fill)
	})
	return card
}

// 最近播放的大卡：点一下从这首歌起顺着整段历史听，右键是单曲菜单。
func (a *app) homeRecentCard(tr *music.Track, cw, ch float32, play func()) {
	hovered := ui.NewSignal(false)
	card := a.homeCard(cw, ch, tr.Album.ImageURL, func(ink, dim, _ s.Color) {
		ui.Column().Style(s.Position(s.Absolute), s.Left(14), s.Right(14), s.Bottom(12), s.Gap(2)).Children(func() {
			ui.Text(T("Recently Played")).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(dim), s.LetterSpacing(0.4), s.SingleLine(true))
			ui.Text(tr.Name).Style(s.FontSize(17), s.FontWeight(700), s.TextColor(ink), s.SingleLine(true))
			ui.Text(tr.ArtistNames()).Style(s.FontSize(12.5), s.TextColor(dim), s.SingleLine(true))
		})
		a.coverPlayButton(hovered, play)
	})
	card.Key(trackKey{tr.Source, tr.ID}).Label(tr.Name).OnHover(hovered.Set).OnClick(play).ContextMenu(a.songItems(tr, ""))
}

// 窗口够高时，三个电台入口排成一行。
func (a *app) homeStations(l homeLayout) {
	p, lib := a.pal, a.library
	ui.Row().Style(s.Gap(12), s.Margin(14, 0, 0, 0)).Children(func() {
		for i := range min(3, len(lib.stations)) {
			st := &lib.stations[i]
			ui.ButtonBase().Key(st.ID).Label(st.Name).Style(s.Height(52), s.Grow(1), s.Basis(0), s.MaxWidth(l.width/3), s.MinWidth(0), s.Padding(0, 12), s.Align(s.Center), s.Gap(10), s.Background(p.subtle), s.Radius(10), s.Hover(s.Background(p.hover))).OnClick(func() { a.playStation(lib, st) }).Children(func() {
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

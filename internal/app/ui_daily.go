package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 推荐卡负责进入详情，右侧的单曲独立响应点播和右键操作。
func (a *app) featureCard(sec *music.Section, pageID string, at int) {
	songs := sec.Tracks
	if len(songs) == 0 {
		return
	}
	p := a.pal
	ours := ui.NewMemo(func() bool {
		a.ps.queueRev.Get()
		a.ps.track.Get()
		o, _ := a.dailyPlaying(songs)
		return o
	})
	playing := ui.NewMemo(func() bool {
		return ours.Get() && a.ps.playing.Get()
	})

	ui.Row().Style(style.Align(style.Center), style.Gap(24)).Children(func() {
		card := ui.ButtonBase().Key("daily").Label(sec.Title).Style(
			style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(dailyHeight), style.Padding(0, 20), style.Gap(16), style.Radius(dailyRadius),
			style.Align(style.Center), style.TextColor(p.text), style.Background(p.subtle), style.Hover(style.Background(p.hover)),
		)
		a.discoveryHint(card, sec.Title, songs[0].Album.ImageURL, func() {
			ui.Text(sec.Title).Style(style.FontSize(15), style.FontWeight(600), style.MaxLines(2))
			hintLine(i18n.Songs(len(songs)))
			hintLine(sec.Reason)
			for i := range min(hintRows(), len(songs)) {
				a.hintTrack(&songs[i], false)
			}
		})
		card.Children(func() {
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(5)).Children(func() {
				ui.Text(sec.Title).Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
				a.trackHint(pageTitle(songs[0].Name).Style(style.FontSize(26), style.SingleLine(true)).ContextMenu(a.songItems(&songs[0], "")), &songs[0], false)
				ui.Text(dailyArtists(songs)).Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
				ui.Row().Style(style.Gap(10), style.Align(style.Center), style.MarginTop(10)).Children(func() {
					a.dailyPlayButton(sec.Title, songs, ours, playing)
					wall := T("Browse as Wall")
					iconButton(iconWall, 19, p.text, wall).Key("browse-wall").Tooltip(wall).OnClick(func() { a.browseWall(sec.Title, songs) })
				})
			})
			url := songs[0].Album.ImageURL
			size := func() float32 { return min(144, a.pageWidth()*.18) }
			cover := ui.Box().Style(style.Width(size), style.AspectRatio(1), style.Radius(10), style.NoShrink(true), a.coverShadow(url))
			cover.Label(Tf("%s cover", songs[0].Name)).ContextMenu(a.songItems(&songs[0], ""))
			cover.Children(func() { a.coverFill(url, 600, 10) })
		})
		card.OnClick(func() {
			if sec.MorePage != "" {
				a.open(route{page: pageBrowse, id: sec.MorePage})
			} else {
				a.open(route{page: pageSection, id: pageID, query: strconv.Itoa(at)})
			}
		})
		ui.Show(func() bool { return a.pageWidth() >= 606 }, func() {
			a.dailyPicks(sec.Title, songs, ours)
		})
	})
}

// dayCover heads the page of the feature card's songs as the card is: the
// first cover blurred through its colors, the day's number set large over
// it.
func (a *app) dayCover(songs []music.Track, now time.Time) {
	var artKey string
	if len(songs) > 0 {
		artKey = sized(songs[0].Album.ImageURL, 600)
	}
	art := ui.NewMemo(func() *artwork {
		if artKey == "" {
			return nil
		}
		return a.art.watch(artKey, true)
	})
	fade := ui.Animation{Duration: 600 * time.Millisecond}
	deep := ui.AnimateColorTo(func() style.Color {
		d, _ := dailyColors(art.Get())
		return d
	}, fade)
	rich := ui.AnimateColorTo(func() style.Color {
		_, r := dailyColors(art.Get())
		return r
	}, fade)
	box := ui.Box().Style(
		style.Width(collectionArtSize), style.Height(collectionArtSize), style.NoShrink(true), style.Radius(14),
		style.Align(style.Center), style.Justify(style.Center),
		style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: a.pal.cardShade}),
	)
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		blurred := backdrop(art.Peek())
		p.Clip(r, 14, func() {
			p.FillGradient(r, ui.LinearGradient{Angle: 135, Oklab: true, Stops: []ui.GradientStop{
				{Color: deep.Peek(), At: 0}, {Color: rich.Peek(), At: 1},
			}}, 0)
			if blurred != nil {
				p.ImageRegion(blurred, ui.Rect{W: 48, H: 48}, coverRect(r, 48, 48), ui.ImageOptions{Tint: white.Alpha(0.34)})
			}
		})
		p.Border(r, white.Alpha(0.1), 1, 14)
	}).Children(func() {
		ui.Text(fmt.Sprint(now.Day())).Style(style.FontSize(func() float32 { return collectionArtSize() * .53 }), style.FontWeight(800), style.LetterSpacing(-5), style.TextColor(white), style.LineHeight(1))
	})
	ui.Effect(func() {
		art.Get()
		deep.Get()
		rich.Get()
		box.Repaint()
	})
}

const (
	dailyHeight = 184
	dailyRadius = 14
)

// dailyPlaying reports whether songs are what plays, and whether they play now
// rather than paused.
func (a *app) dailyPlaying(songs []music.Track) (ours, playing bool) {
	q, cur := a.pl.Queue(), a.pl.Current()
	if cur == nil || len(q) != len(songs) || len(q) == 0 {
		return false, false
	}
	for i := range q {
		if !sameTrack(&q[i], &songs[i]) {
			return false, false
		}
	}
	return true, a.pl.Playing()
}

// 深底用于浅色标题，灰度封面默认取蓝灰色。
func dailyColors(art *artwork) (deep, rich style.Color) {
	h, s := 214.0, 0.5
	if art != nil && !art.failed {
		th, ts, _ := hsv(float64(art.tint.R)/255, float64(art.tint.G)/255, float64(art.tint.B)/255)
		if ts > 0.15 {
			h, s = th, min(max(ts*1.2, 0.5), 0.78)
		}
	}
	ink := style.Hex("#151920")
	return ink.Mix(hsvColor(h, s, 0.26), 0.24), ink.Mix(hsvColor(h, s, 0.55), 0.54)
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// dailyArtists names the first few singers of songs, and how many songs.
func dailyArtists(songs []music.Track) string {
	var names []string
	seen := map[string]bool{}
	for i := range songs {
		if len(songs[i].Artists) == 0 {
			continue
		}
		n := songs[i].Artists[0].Name
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		names = append(names, n)
		if len(names) == 3 {
			break
		}
	}
	if len(names) == 0 {
		return i18n.Songs(len(songs))
	}
	return Tf("%s and more · %s", strings.Join(names, ", "), i18n.Songs(len(songs)))
}

// dailyPlayButton plays the songs; while they play it says so, its
// bars dancing, and pauses them; paused, it goes on.
func (a *app) dailyPlayButton(title string, songs []music.Track, ours, playing *ui.Memo[bool]) {
	ink := a.pal.bg
	// As wide hovered as not: narrower, it would leave the pointer, and flicker
	// between the two.
	b := pressGlass(ui.ButtonBase(), 19).Style(style.Height(38), style.MinWidth(112), style.Padding(0, 20, 0, 20), style.Gap(8), style.Radius(19), style.Align(style.Center), style.TextColor(ink), style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 16, Spread: -6, Color: style.RGBA(0, 0, 0, 0.35)}))
	hot := ui.NewSignal(false)
	b.OnHover(hot.Set)
	fill := ui.AnimateColorTo(func() style.Color {
		if hot.Get() {
			return a.pal.text.Alpha(.88)
		}
		return a.pal.text
	}, ui.Animation{Duration: 120 * time.Millisecond})
	b.Style(style.Background(fill.Get), style.Pressed(style.Scale(0.95)),
		ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
	label := func() string {
		switch {
		case playing.Get() && hot.Get():
			return T("Pause")
		case playing.Get():
			return T("Playing")
		case ours.Get():
			return T("Resume")
		default:
			return T("Play")
		}
	}
	b.Label(label)
	b.Children(func() {
		// 图标位沿用播放键的位置，状态和其他列表一致：播放时音柱跟着音乐，暂停时是静止短柱，等满 200ms 才转圈。
		ui.Dynamic(func() {
			switch {
			case hot.Get():
				ui.Icon(func() *ui.SVG {
					if playing.Get() {
						return iconPause
					}
					return iconPlay
				}).Style(style.Width(14), style.Height(14))
			case ours.Get() && a.ps.loading.Get() && a.markWaited.Get():
				ui.Spinner().Style(style.FontSize(11), style.TextColor(a.pal.accent)).Label(T("Loading"))
			case ours.Get() && a.ps.loading.Get():
			case playing.Get(), ours.Get():
				a.nowPlayingBars(rowBarsNow(playing.Get()))
			default:
				ui.Icon(iconPlay).Style(style.Width(14), style.Height(14))
			}
		})
		ui.Text(label).Style(style.FontSize(14), style.FontWeight(650), style.SingleLine(true))
	})
	b.OnClick(func() {
		if ours.Peek() {
			a.pl.TogglePlay()
		} else {
			a.playQueueFrom(title, songs, firstPlayable(songs))
		}
	})
}

// 点预览从该首开始，保留推荐歌单中没有展示的后续曲目。
func (a *app) dailyPicks(title string, songs []music.Track, ours *ui.Memo[bool]) {
	ui.Column().Key("picks").Style(style.Width(func() float32 { return min(278, a.pageWidth()*.33) }), style.NoShrink(true), style.Gap(2)).Children(func() {
		for i := range min(3, len(songs)) {
			tr := &songs[i]
			row := ui.ButtonBase().Key(tr.ID).Style(style.Direction(style.Horizontal), style.Gap(12), style.Padding(6, 8), style.Radius(12), style.Align(style.Center)).Label(tr.Name).
				ContextMenu(a.songItems(tr, ""))
			row.Style(style.Background(white.Alpha(0)), style.Hover(style.Background(a.pal.hover)),
				ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}}))
			current := func() bool { return ours.Get() && sameTrack(a.ps.track.Get(), tr) }
			row.Children(func() {
				ui.Box().Style(style.Width(42), style.Height(42), style.NoShrink(true)).Children(func() {
					a.coverFill(tr.Album.ImageURL, 120, 6)
					ui.Show(current, func() {
						ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(0), style.Right(0), style.Radius(6), style.Background(style.RGBA(0, 0, 0, .42)), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
							ui.Icon(iconPlay).Style(style.Width(12), style.Height(12), style.TextColor(white))
						})
					})
				})
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					a.trackHint(ui.Text(tr.Name).Style(style.FontSize(13), style.FontWeight(600), style.MaxLines(1)), tr, false)
					a.artistLinks(tr, a.pal.muted, a.pal.text).Style(style.FontSize(11.5), style.MaxLines(1))
				})
			})
			row.OnClick(func() {
				a.playTrackFrom(title, songs, i)
			})
		}
	})
}

// drawRecord paints a vinyl record in r, its label the cover bmp, turned
// to angle: grooves catching the light, which stays where it is as the
// record turns, round a label that turns with it.
func drawRecord(p *ui.Painter, r ui.Rect, bmp *ui.Bitmap, angle float32) {
	d := r.W
	cx, cy := r.X+d/2, r.Y+d/2
	p.Fill(r, style.Hex("#0e0e10"), d/2)
	for i, rr := 0, d*0.21; rr < d*0.48; i, rr = i+1, rr+2.2 {
		a := float32(0.035)
		if i%3 == 0 {
			a = 0.07
		}
		p.Border(ui.Rect{X: cx - rr, Y: cy - rr, W: 2 * rr, H: 2 * rr}, white.Alpha(a), 0.7, rr)
	}
	// The light on it, in two opposite fans.
	p.FillConicGradient(r, ui.ConicGradient{Angle: 20, Stops: []ui.GradientStop{
		{Color: white.Alpha(0), At: 0}, {Color: white.Alpha(0.13), At: 0.08}, {Color: white.Alpha(0), At: 0.2},
		{Color: white.Alpha(0), At: 0.5}, {Color: white.Alpha(0.13), At: 0.58}, {Color: white.Alpha(0), At: 0.7},
		{Color: white.Alpha(0), At: 1},
	}}, d/2)
	p.Border(r, white.Alpha(0.1), 1, d/2)
	// The label, turning: clipped still, its cover turning inside.
	lr := d * 0.18
	label := ui.Rect{X: cx - lr, Y: cy - lr, W: 2 * lr, H: 2 * lr}
	p.Fill(label, style.Hex("#e64a2e"), lr)
	if bmp != nil {
		p.Clip(label, lr, func() {
			p.Transform(ui.Rotation(angle).Around(cx, cy), func() { p.Image(bmp, label, ui.Cover) })
		})
	}
	p.Border(label, style.RGBA(0, 0, 0, 0.35), 1.5, lr)
	// The spindle hole.
	p.Fill(ui.Rect{X: cx - 2.5, Y: cy - 2.5, W: 5, H: 5}, style.Hex("#0e0e10"), 2.5)
}

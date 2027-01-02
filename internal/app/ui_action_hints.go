package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/player"
	"mygo-music/internal/sharecard"
)

// 历史只看对应音源的现有页面数据，不提前导航或请求详情。
func (a *app) historyTarget(r route) (string, string) {
	lib := a.libOf(r.src)
	if r.src == "" {
		lib = a.library
	}
	if lib != nil {
		switch r.page {
		case pagePlaylist:
			pl := lib.playlists[r.id]
			if pl == nil {
				pl = lib.playlistSummary(r.id)
			}
			if pl != nil {
				return pl.Name, lib.playlistDisplay(pl).ImageURL
			}
		case pageAlbum:
			if d := lib.albums[r.id]; d != nil && d.album != nil {
				return d.album.Album.Name, d.album.Album.ImageURL
			}
		case pageArtist:
			if d := lib.artists[r.id]; d != nil && d.page != nil {
				return d.page.Artist.Name, d.page.Artist.ImageURL
			}
		case pageBrowse:
			if d := lib.browses[r.id]; d != nil && d.page != nil {
				return d.page.Title, d.page.ImageURL
			}
		case pageSection:
			if lib == a.library {
				if sec := a.sectionOf(r); sec != nil {
					return sec.Title, ""
				}
			}
		case pageShow:
			if d := lib.shows[r.id]; d != nil && d.show != nil {
				return d.show.Name, d.show.ImageURL
			}
		case pageSongDossier:
			if tr, ok := lib.dossiers[r.id]; ok {
				return tr.Name, tr.Album.ImageURL
			}
		}
	}
	if r.page == pageSearch && r.query != "" {
		return Tf("%s · %s", T("Search Results"), r.query), ""
	}
	for _, page := range builtinPages {
		if r.page == page.page {
			return T(page.label), ""
		}
	}
	names := map[pageKind]string{
		pageRecent: T("Recently Played"), pageSearch: T("Search Results"), pageDiscover: T("Discover"),
		pageRoam: T("Mixed Radio"), pageLyricBook: T("Saved lyrics"), pageLyricCenter: T("Lyrics manager"),
		pageSettings: T("Settings"), pagePlugins: T("Plugins"), pageDownloads: T("Downloads"),
		pageSimilar: T("Similar Songs"), pagePlaylist: T("Playlist"), pagePlaylists: T("Playlists"),
		pageAlbum: T("Album"), pageArtist: T("Artist"), pageShow: T("Podcasts"),
		pagePlayStats: T("Listening Stats"), pageStatsRecap: T("Listening review"),
		pageVideoWorks: T("Video Projects"), pageVideoEditor: T("Video Projects"), pageVideoPublish: T("Video Projects"),
		pageBrowse: T("Discover"), pageSection: T("Discover"),
		pageSongDossier: T("Song dossier"),
	}
	return names[r.page], ""
}

func (a *app) historyHint(button ui.Element, forward bool) {
	label, key := T("Back"), paletteShortcut("[")
	if forward {
		label, key = T("Forward"), paletteShortcut("]")
	}
	hoverTip(a, button, label, func(panel ui.Element) {
		stack := a.history
		if forward {
			stack = a.forward
		}
		if len(stack) == 0 {
			return
		}
		name, cover := a.historyTarget(stack[len(stack)-1])
		a.previewPanel(panel)
		panel.Style(s.MaxWidth(hintWidth(276)))
		hintKeys(label, key)
		if cover != "" {
			a.hintHeading(name, cover, "", false)
		} else {
			hintLine(name)
		}
	})
}

// 手动插队紧随当前项，普通入队在实际播放顺序的末尾。无法确定播出时间时只报位置。
func (a *app) enqueueEstimate(next bool) string {
	pl := a.pl
	order, at := pl.PlayOrder()
	if a.inAudiobook() {
		return T("Unavailable")
	}
	if pl.Current() == nil || at < 0 || at >= len(order) {
		return T("Play now")
	}
	position := len(order) + 1
	if next {
		position = at + 2
	}
	label := Tf("Queue position %d", position)
	if pl.Remote() || pl.Duration() <= 0 || pl.Repeat() == player.RepeatOne || pl.StopAfterTrack() || pl.LineLoop().Lines > 0 {
		return label
	}
	remaining := a.listeningLeft()
	queue := pl.Queue()
	for _, i := range order[at+1 : position-1] {
		if queue[i].Duration <= 0 || queue[i].Unavailable {
			return label
		}
		remaining += time.Duration(float64(queue[i].Length()) / max(.5, pl.Speed()))
	}
	if pl.Playing() {
		return Tf("%s · %s", label, Tf("Around %s", a.currentTime().Add(remaining).Format("15:04:05")))
	}
	return Tf("%s · %s", label, Tf("About %s after resuming", formatSleepClock(remaining)))
}

// 数的是播放顺序中的位置（包括已播和当前项），不是底层切片下标。
// 同一位置只算一次；重复选中和不同音源的同号歌曲都不能放大计数。
func (a *app) queuedMatches(source string, tracks []music.Track) string {
	order, _ := a.pl.PlayOrder()
	if len(tracks) == 0 || len(order) == 0 || a.inAudiobook() {
		return ""
	}
	wanted := make(map[trackKey]bool, len(tracks))
	for i := range tracks {
		tr := &tracks[i]
		if tr.Unavailable || tr.ID == "" {
			continue
		}
		src := tr.Source
		if src == "" {
			src = source
		}
		wanted[trackKey{src, tr.ID}] = false
	}
	queue := a.pl.Queue()
	var positions []string
	count, songs := 0, 0
	for i, index := range order {
		tr := &queue[index]
		key := trackKey{tr.Source, tr.ID}
		if key.source == "" {
			key.source = a.id
		}
		seen, match := wanted[key]
		if !match {
			continue
		}
		if !seen {
			wanted[key] = true
			songs++
		}
		count++
		if len(positions) < 6 {
			positions = append(positions, fmt.Sprint(i+1))
		}
	}
	if count == 0 {
		return ""
	}
	where := strings.Join(positions, ", ")
	if count > len(positions) {
		where += "…"
	}
	if len(wanted) == 1 {
		return Tf("Queue entries: %d · Positions: %s", count, where)
	}
	return Tf("In queue: %d songs · %d entries · Positions: %s", songs, count, where)
}

func (a *app) queueMenuHint(next bool, matches string) string {
	text := a.enqueueEstimate(next)
	if matches != "" {
		text += "\n" + matches
	}
	return text
}

func (a *app) enqueueHint(button ui.Element, next bool, tracks ...music.Track) {
	label := T("Add to Queue")
	if next {
		label = T("Play Next")
	}
	hoverTip(a, button, label, func(panel ui.Element) {
		a.previewPanel(panel)
		panel.Style(s.MaxWidth(hintWidth(280)), s.Gap(4))
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(600))
		ui.Text(func() string {
			a.ps.rev.Get()
			a.ps.pos.Get()
			a.sleep.rev.Get()
			return a.enqueueEstimate(next)
		}).Style(s.FontSize(12), s.TextColor(darkPalette.muted), s.FontFeatures("tnum"))
		// 位置只在队列变化时重算，播放进度刷新不重复扫长队列。
		ui.Dynamic(func() {
			a.ps.queueRev.Get()
			hintLine(a.queuedMatches(a.id, tracks))
		})
	})
}

// 模板预览只渲染本地快照，不改草稿、剪贴板或分享任务。首选已生成的成品。
func (a *app) templateHint(button ui.Element, tr *music.Track, label string) {
	a.cardHint(button, label, func() *shareDraft {
		d := &shareDraft{track: *tr, selected: map[int]bool{}}
		if sameTrack(tr, a.pl.Current()) && tr.PlaybackID == a.pl.Current().PlaybackID {
			d.lines, _ = a.pl.Lyrics()
			if i := initialShareLine(d.lines, a.lyricPosition(), true); i >= 0 {
				d.selected[i] = true
			}
		}
		return d
	})
}

func (a *app) cardHint(button ui.Element, label string, draft func() *shareDraft) {
	hoverTip(a, button, label, func(panel ui.Element) {
		d := draft()
		if d == nil {
			return
		}
		tr := &d.track
		a.previewPanel(panel)
		panel.Style(s.MaxWidth(hintWidth(224)), s.Align(s.Center), s.Gap(6))
		card := a.shareImageCard(d)
		preview := ui.NewSignal[*ui.Bitmap](nil)
		ui.Text(shareTemplateName(card.Template)).Style(s.FontWeight(600), s.FontSize(13))
		ui.Show(func() bool { return preview.Get() != nil }, func() {
			h := float32(200)
			if card.Square {
				h = 150
			}
			ui.Image(preview.Peek()).Fit(ui.Contain).Style(s.Width(150), s.Height(h), s.Radius(6)).Label(T("Card Preview"))
		})
		hintLine(label)
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		ui.OnCleanup(ui.Current().After(150*time.Millisecond, func() {
			key := sized(tr.Album.ImageURL, 400)
			var load *artLoad
			if tr.Album.ImageURL != "" {
				load = a.art.hold(key)
			}
			go func() {
				if load != nil {
					a.art.load(key, load)
					card.Cover = load.img
					a.post(func() { a.art.letGo(key, load) })
				}
				if ctx.Err() != nil {
					return
				}
				data, err := sharecard.Render(card)
				if err != nil || ctx.Err() != nil {
					return
				}
				bmp, err := decodeShareThumb(data)
				a.post(func() {
					if ctx.Err() == nil && err == nil {
						preview.Set(bmp)
					}
				})
			}()
		}))
	})
}

func (a *app) effectsHint(button ui.Element) {
	hoverTip(a, button, T("Sound and Quality"), func(panel ui.Element) {
		a.previewPanel(panel)
		panel.Style(s.Width(hintWidth(244)))
		ui.Text(T("Sound and Quality")).Style(s.FontSize(14), s.FontWeight(600))
		// 当前引擎不做分频增益。平直线只代表本应用，不推测外部设备的均衡器。
		hintLine(T("Flat EQ · 0 dB"))
		ui.Box().Style(s.Height(28), s.Radius(5), s.Background(darkPalette.hover)).Draw(func(p *ui.Painter, r ui.Rect) {
			for i := range 7 {
				x := r.X + 10 + float32(i)*(r.W-20)/6
				p.Fill(ui.Rect{X: x, Y: r.Y + 4, W: 1, H: r.H - 8}, darkPalette.press, 0)
				p.Fill(ui.Rect{X: x - 2, Y: r.Center().Y - 2, W: 5, H: 5}, darkPalette.accent, 3)
			}
			p.Fill(ui.Rect{X: r.X + 10, Y: r.Center().Y, W: r.W - 20, H: 1}, darkPalette.accent, 0)
		})
		ui.Dynamic(func() {
			a.settingsRev.Get()
			var enabled []string
			if a.settings.Normalize {
				enabled = append(enabled, T("Even Out Loudness"))
			}
			cfg := a.settings.playbackTransitions()
			if cfg.Crossfade {
				enabled = append(enabled, fmt.Sprintf("%s %gs", T("Crossfade"), cfg.CrossfadeDuration.Seconds()))
				if cfg.AutoMix {
					enabled = append(enabled, T("Automatic mixing"))
				}
			}
			if cfg.PlaybackFade {
				enabled = append(enabled, T("Fade playback and pause"))
			}
			if len(enabled) == 0 {
				enabled = append(enabled, T("Off"))
			}
			hintLine(strings.Join(enabled, " · "))
		})
	})
}

func (a *app) todayHint(button ui.Element) {
	hoverTip(a, button, T("Listening Stats"), func(panel ui.Element) {
		a.previewPanel(panel)
		panel.Style(s.Width(hintWidth(228)))
		ui.Text(Tf("%s · %s", T("Today"), T("Listening Stats"))).Style(s.FontSize(13), s.FontWeight(600))
		if a.settings.PlayStatsOff {
			hintLine(T("Off"))
			return
		}
		from, to := playStatsRange(playStatsToday, a.currentTime())
		gen := a.recentGeneration
		result := ui.NewSignal[*playStatsSum](nil)
		ui.Dynamic(func() {
			sum := result.Get()
			if sum == nil {
				hintLine(T("Loading…"))
				return
			}
			if sum.Plays < 0 {
				hintLine(T("Listening history unavailable"))
				return
			}
			if sum.Plays == 0 {
				hintLine(T("No listening history yet"))
				return
			}
			ui.Text(Tf("%s · %s", formatListenDuration(sum.TotalMs), pluralPlays(sum.Plays))).Style(s.FontWeight(600), s.FontSize(15))
			if song := sum.mostPlayed; song.Name != "" {
				hintLine(T("Most Played Song"))
				a.hintTrack(&music.Track{Name: song.Name, Album: music.Album{ImageURL: song.Cover}, Artists: []music.Artist{{Name: song.Artist}}}, false)
			}
		})
		// 读取结算记录，不切换统计页的筛选条件。
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		ui.OnCleanup(ui.Current().After(140*time.Millisecond, func() {
			go func() {
				events, err := readPlayStats()
				if ctx.Err() != nil {
					return
				}
				sum := summarizePlayStats(filterPlayStats(events, from, to))
				if err != nil {
					sum.Plays = -1
				}
				a.post(func() {
					if ctx.Err() == nil && gen == a.recentGeneration && !a.settings.PlayStatsOff {
						result.Set(&sum)
					}
				})
			}()
		}))
	})
}

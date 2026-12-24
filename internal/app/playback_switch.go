package app

import (
	"errors"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

type playbackSwitchDialog struct {
	failure player.PlaybackFeedback
	search  crossSearch
}

func (a *app) playbackSwitchButton(tr *music.Track, fb player.PlaybackFeedback, fg, bg s.Color) {
	if tr == nil || tr != a.pl.Current() || !a.pl.CanSwitchSource(fb) || strings.TrimSpace(tr.Name) == "" {
		return
	}
	btn := pressGlass(ui.ButtonBase(), 6).Key("switch-source").Style(s.Height(24), s.Padding(0, 8, 0, 8), s.Radius(6), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Background(bg), s.TextColor(fg)).Label(T("Switch source"))
	btn.Children(func() { ui.Text(T("Switch source")).Style(s.FontSize(11), s.FontWeight(600), s.SingleLine(true)) })
	btn.OnClick(func() {
		a.playbackDetailsOpen = false
		d := &playbackSwitchDialog{failure: fb}
		d.search.query = strings.TrimSpace(tr.Name + " " + tr.ArtistNames())
		d.search.kind = music.SearchTracks
		a.playbackSwitch = d
		bump(a.candidatesRev)
		for _, lib := range a.libs {
			// 外部播放器可能另行接管队列，此处只提供应用内可验证的音频。
			if lib.id != tr.Source && lib.id != fb.Source && lib.can("search") && lib.can("stream") && lib.src.Info().Playback != music.PlaybackRemote {
				g := &crossGroup{lib: lib, epoch: lib.pageEpoch, page: paged{loading: true}}
				d.search.groups = append(d.search.groups, g)
				go a.loadCrossGroup(&d.search, g, 0, func() bool {
					return a.playbackSwitch == d && a.libraryCurrent(lib, g.epoch) && a.playbackSwitchCurrent(d)
				}, func(err error) string {
					a.sourceResult(lib, "Search", err)
					return T("The search failed")
				})
			}
		}
	})
}

func (a *app) playbackSwitchCurrent(d *playbackSwitchDialog) bool {
	return a.pl.CanSwitchSource(d.failure)
}

func (a *app) playbackSwitchView() {
	ui.DynamicOn(a.candidatesRev.Get, func(int) {
		c := ui.Current()
		d := a.playbackSwitch
		if d == nil {
			return
		}
		open := ui.NewSignal(a.playbackSwitchCurrent(d))
		// 切歌或重试后使旧候选失效，迟到的结果仍按原播放代次校验。
		ui.Watch(a.ps.rev.Get, func(_, _ int) {
			if !a.playbackSwitchCurrent(d) {
				open.Set(false)
			}
		})
		ui.Watch(open.Get, func(show, _ bool) {
			if !show && a.playbackSwitch == d {
				a.playbackSwitch = nil
				bump(a.candidatesRev)
			}
		})
		p := a.pal
		if a.npDarkSurface() {
			// 压在深色播放页上，卡片也要是深色的，否则浅色主题下它是周围唯一一块白。
			p = darkPalette
		}
		a.dialogWith(open, p, func(backdrop, panel ui.Element) {
			backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
			panel.Style(s.Width(func() float32 { return min(480, c.Size().Get().Width-24) }), s.Height(func() float32 { return min(380, c.Size().Get().Height-24) }), s.Padding(16), s.Gap(10), s.Radius(12), s.Background(p.bg), s.TextColor(p.text), s.BorderWidth(1), s.BorderColor(p.hairline)).Label(T("Switch source"))
			panel.Children(func() {
				ui.Text(T("Switch source")).Style(s.FontSize(15), s.FontWeight(700))
				ui.Text(T("The selected version will play from the beginning.")).Style(s.FontSize(13), s.TextColor(p.muted))
				ui.ScrollView().Key("switch-candidates").Style(s.Grow(1), s.MinHeight(0), s.Gap(6)).Children(func() {
					found, searching := false, false
					for _, g := range d.search.groups {
						if !a.libraryCurrent(g.lib, g.epoch) {
							continue
						}
						ui.Text(g.lib.name()).Key("source:"+g.lib.id).Style(s.FontSize(12), s.FontWeight(700))
						switch {
						case g.page.loading:
							searching = true
							ui.Text(T("Searching…")).Style(s.FontSize(12), s.TextColor(p.muted))
						case g.page.err != "":
							ui.Text(g.page.err).Style(s.FontSize(12), s.TextColor(p.muted))
						}
						for i, track := range g.res.Tracks {
							if track.ID == "" || track.Source != g.lib.id || track.Unavailable {
								continue
							}
							found = true
							meta := []string{g.lib.name()}
							for _, value := range []string{track.ArtistNames(), track.Album.Name} {
								if value != "" {
									meta = append(meta, value)
								}
							}
							if track.Duration > 0 {
								meta = append(meta, clock(track.Length()))
							}
							label := strings.Join(meta, " · ")
							row := ui.ButtonBase().Key(fmt.Sprintf("candidate:%s:%d", g.lib.id, i)).Style(s.Width(s.Fill), s.Direction(s.Vertical), s.Align(s.Start), s.Padding(6, 8), s.Radius(6), s.Gap(2)).Label(track.Name + " · " + label)
							row.Style(s.Hover(s.Background(p.hover)))
							row.Children(func() {
								ui.Text(track.Name).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
								ui.Text(label).Style(s.FontSize(11), s.TextColor(p.muted), s.SingleLine(true))
							})
							row.OnClick(func() {
								if open.Peek() && a.pl.SwitchSource(d.failure, track, func(err error) {
									if errors.Is(err, player.ErrSourceSwitchRemoteNotStopped) {
										a.say(T("Couldn't confirm the original source stopped. Pause it and try switching again."))
									} else {
										a.say(T("Couldn't play the selected source."))
									}
								}) {
									a.playNotice(T("Switching source…"))
									open.Set(false)
								}
							})
						}
					}
					if !found && !searching {
						ui.Text(T("No playable alternatives found.")).Style(s.FontSize(13), s.TextColor(p.muted))
					}
				})
				ui.Row().Style(s.Justify(s.End)).Children(func() {
					actionButton(T("Close")).Key("close").OnClick(func() {
						open.Set(false)
					})
				})
			})
		})
	})
}

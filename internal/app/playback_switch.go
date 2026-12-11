package app

import (
	"errors"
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
	btn := ui.ButtonBase().Key("switch-source").Style(s.Height(24), s.Padding(0, 8, 0, 8), s.Radius(6), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Background(bg), s.TextColor(fg)).Label(T("Switch source"))
	btn.Children(func() { ui.Text(T("Switch source")).Style(s.FontSize(11), s.FontWeight(600), s.SingleLine(true)) })
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	if !btn.Clicked() {
		return
	}
	a.playbackDetailsOpen = false
	d := &playbackSwitchDialog{failure: fb}
	d.search.query = strings.TrimSpace(tr.Name + " " + tr.ArtistNames())
	d.search.kind = music.SearchTracks
	a.playbackSwitch = d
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
}

func (a *app) playbackSwitchCurrent(d *playbackSwitchDialog) bool {
	return a.pl.CanSwitchSource(d.failure)
}

func (a *app) playbackSwitchView() {
	c := ui.Current()
	d := a.playbackSwitch
	open := d != nil && a.playbackSwitchCurrent(d)
	p := a.pal
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	ui.DialogBase(&open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		sz := c.Size().Get()
		w, h := sz.Width, sz.Height
		panel.Style(s.Width(min(480, w-24))).Height(min(380, h-24)).Padding(16).Gap(10).Radius(12).
			Background(p.bg).Border(1, p.hairline).Label(T("Switch source"))
		panel.Children(func() {
			ui.Text(T("Switch source")).Style(s.FontSize(15), s.FontWeight(700))
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("The selected version will play from the beginning.")).Style(s.FontSize(13), s.TextColor(p.muted))
			ui.ScrollView().Key("switch-candidates").Style(s.Grow(1), s.MinHeight(0), s.Gap(6)).Children(func() {
				found, searching := false, false
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for _, g := range d.search.groups {
					if !a.libraryCurrent(g.lib, g.epoch) {
						continue
					}
					// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
					group := c.Key(g.lib.id)
					ui.Text(group, g.lib.name()).Style(s.FontSize(12), s.FontWeight(700))
					switch {
					case g.page.loading:
						searching = true
						// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(group, T("Searching…")).Style(s.FontSize(12), s.TextColor(p.muted))
					case g.page.err != "":
						// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(group, g.page.err).Style(s.FontSize(12), s.TextColor(p.muted))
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
						row := ui.ButtonBase(group.Key(i)).Style(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical), s.Align(s.Start), s.Padding(6, 8), s.Radius(6), s.Gap(2)).Label(track.Name + " · " + label)
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						if row.Hovered() {
							// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
							row.Style(s.Background(p.hover))
						}
						row.Children(func() {
							ui.Text(group, track.Name).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
							// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(group, label).Style(s.FontSize(11), s.TextColor(p.muted), s.SingleLine(true))
						})
						// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
						if open && row.Clicked() && a.pl.SwitchSource(d.failure, track, func(err error) {
							if errors.Is(err, player.ErrSourceSwitchRemoteNotStopped) {
								a.toast = T("Couldn't confirm the original source stopped. Pause it and try switching again.")
							} else {
								a.toast = T("Couldn't play the selected source.")
							}
						}) {
							a.toast = T("Switching source…")
							open = false
						}
					}
				}
				if !found && !searching {
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(T("No playable alternatives found.")).Style(s.FontSize(13), s.TextColor(p.muted))
				}
			})
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				// TODO(mygo 1.0): this handler changes open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button(T("Close")).Key("close").OnClick(func() {
					open = false
				})
			})
		})
	}).Key("playback-source-switch")

	if !open {
		a.playbackSwitch = nil
	}
}

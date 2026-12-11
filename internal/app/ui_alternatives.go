package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

type alternativeState struct {
	lib     *library
	epoch   uint64
	seed    music.Track
	current *music.Track
	attempt int
	tracks  []music.Track
	loading bool
	err     string
}

func (a *app) alternativeSource(tr *music.Track) (*library, music.AlternativeFinder) {
	if tr == nil || tr.ID == "" {
		return nil, nil
	}
	lib := a.library
	if tr.Source != "" {
		lib = a.libOf(tr.Source)
	}
	if lib == nil {
		return nil, nil
	}
	finder, _ := lib.src.(music.AlternativeFinder)
	// 插件桥接类型统一有此方法，旧插件仍须按实际导出能力隐藏入口。
	if p := pluginOf(lib); p != nil && !p.Can("alternatives") {
		return nil, nil
	}
	return lib, finder
}

func (a *app) alternativeButton(tr *music.Track, fb player.PlaybackFeedback, fg, bg s.Color) {
	if tr == nil || tr != a.pl.Current() || (!tr.Unavailable && fb.Failure == "") {
		return
	}
	if _, finder := a.alternativeSource(tr); finder == nil {
		return
	}
	label := T("Other versions")
	btn := ui.ButtonBase().Key("other-versions").Style(s.Height(24), s.Padding(0, 8, 0, 8), s.Radius(6), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Background(bg), s.TextColor(fg)).Label(label)
	btn.Children(func() { ui.Text(label).Style(s.FontSize(11), s.FontWeight(600), s.SingleLine(true)) })
	btn.OnClick(func() {
		a.openAlternatives(tr)
	})
}

func (a *app) openAlternatives(tr *music.Track) {
	lib, finder := a.alternativeSource(tr)
	if finder == nil {
		return
	}
	d := &alternativeState{
		lib: lib, epoch: lib.pageEpoch, seed: *tr,
		current: a.pl.Current(), attempt: a.pl.Feedback().Attempt,
	}
	d.seed.Source = lib.id // 列表里的曲目可能省略来源，重试仍须查询最初打开的来源。
	a.alternatives = d
	a.playbackDetailsOpen = false
	a.loadAlternatives(d, finder)
}

func (a *app) alternativesCurrent(d *alternativeState) bool {
	// 播放代次也须一致，防止切走又切回同一首歌后接受旧请求或旧点击。
	return a.alternatives == d && a.libraryCurrent(d.lib, d.epoch) &&
		a.pl.Current() == d.current && a.pl.Feedback().Attempt == d.attempt
}

func (a *app) loadAlternatives(d *alternativeState, finder music.AlternativeFinder) {
	if d.loading {
		return
	}
	d.loading, d.err = true, ""
	go func() {
		tracks, err := finder.Alternatives(d.seed.ID)
		a.post(func() {
			if !a.alternativesCurrent(d) {
				return
			}
			d.loading = false
			if err != nil {
				a.sourceResult(d.lib, "Alternatives", err)
				d.err = T("Couldn't load other versions")
				return
			}
			a.sourceResult(d.lib, "Alternatives", nil)
			d.tracks = nil
			for _, track := range tracks {
				if track.ID == "" || track.Unavailable {
					continue
				}
				if track.Source == "" {
					track.Source = d.lib.id
				} else if a.libOf(track.Source) == nil {
					continue
				}
				d.tracks = append(d.tracks, track)
			}
		})
	}()
}

func (a *app) alternativesView() {
	c := ui.Current()
	d := a.alternatives
	open := d != nil && a.alternativesCurrent(d)
	p := a.pal
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep open in a *ui.Signal and pass it
	ui.DialogBase(&open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		sz := c.Size().Get()
		w, h := sz.Width, sz.Height
		panel.Style(s.Width(min(480, w-24))).Height(min(380, h-24)).Padding(16).Gap(10).Radius(12).
			Background(p.bg).Border(1, p.hairline).Label(T("Other versions"))
		panel.Children(func() {
			ui.Text(T("Other versions")).Style(s.FontSize(15), s.FontWeight(700))
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(d.seed.Name).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true))
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Choosing a version replaces Up Next and starts from the beginning.")).Style(s.FontSize(12), s.TextColor(p.muted))
			ui.ScrollView().Key("alternative-tracks").Style(s.Grow(1), s.MinHeight(0), s.Gap(6)).Children(func() {
				// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				switch {
				case d.loading:
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(T("Loading…")).Style(s.FontSize(13), s.TextColor(p.muted))
				case d.err != "":
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(d.err).Style(s.FontSize(13), s.TextColor(p.muted))
					ui.Button(T("Retry")).Key("retry-alternatives").OnClick(func() {
						_, finder := a.alternativeSource(&d.seed)
						if finder != nil && a.alternativesCurrent(d) {
							a.loadAlternatives(d, finder)
						}
					})
				case len(d.tracks) == 0:
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(T("No playable alternatives found.")).Style(s.FontSize(13), s.TextColor(p.muted))
				}
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i, track := range d.tracks {
					row := ui.ButtonBase().Key(i).Style(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical), s.Align(s.Start), s.Padding(8), s.Radius(6), s.Gap(3)).Label(track.Name)
					// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
					if row.Hovered() {
						// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
						row.Style(s.Background(p.hover))
					}
					row.Children(func() {
						ui.Text(track.Name).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
						var meta []string
						for _, text := range []string{track.ArtistNames(), track.Album.Name} {
							if text != "" {
								meta = append(meta, text)
							}
						}
						if track.Duration > 0 {
							meta = append(meta, clock(track.Length()))
						}
						if len(meta) != 0 {
							// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(strings.Join(meta, " · ")).Style(s.FontSize(11), s.TextColor(p.muted), s.SingleLine(true))
						}
					})
					// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
					if row.Clicked() && a.alternativesCurrent(d) {
						// shortcut: 其他版本直接替换队列，需要保留原队列时再升级为插入或单项替换。
						a.pl.PlayTrack(d.tracks, i)
						open = false
					}
				}
			})
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				// TODO(mygo 1.0): this handler changes open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button(T("Close")).Key("close").OnClick(func() {
					open = false
				})
			})
		})
	}).Key("other-versions-dialog")

	if !open {
		a.alternatives = nil
	}
}

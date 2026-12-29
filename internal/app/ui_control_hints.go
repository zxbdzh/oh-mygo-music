package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 历史项只存关键词。只读当前范围内、当前账号已经返回的结果，不重放搜索。
func (a *app) searchHistoryHint(row ui.Element, query string) {
	a.discoveryHint(row, query, "", func() {
		a.pageRev.Get()
		ui.Text(query).Style(s.FontSize(14), s.FontWeight(600), s.MaxLines(2))
		shown := 0
		show := func(label string, res *music.SearchResult) {
			if shown >= 3 {
				return
			}
			shown++
			hintLine(Tf("Loaded: %s", fmt.Sprintf("%s  ·  %d", label, res.Len())))
			if shown == 1 {
				for i := range min(2, len(res.Tracks)) {
					a.hintTrack(&res.Tracks[i], true)
				}
			}
		}
		if a.settings.SearchAll {
			if cs := a.cross; cs != nil && cs.epoch == a.crossEpoch && cs.query == query {
				for _, g := range cs.groups {
					if g.page.loaded && a.libraryCurrent(g.lib, g.epoch) {
						show(g.lib.name(), &g.res)
					}
				}
			}
		} else {
			hintLine(a.library.name())
			for _, k := range searchKinds {
				r := route{page: pageSearch, src: a.id, query: query, kind: k.kind}
				if d := a.searches[r]; d != nil && d.page.loaded {
					show(T(k.label), &d.res)
				}
			}
		}
		if shown == 0 {
			hintLine(T("No cached results"))
		}
	}, row)
}

func (a *app) videoHint(anchor ui.Element, w *videoWork) {
	a.discoveryHint(anchor, w.Track.Name, w.Track.Album.ImageURL, func() {
		if bmp := a.videoWorkThumbnail(w); bmp != nil {
			ui.Image(bmp).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(hintVideoHeight(290)), s.Radius(7), s.Background(darkPalette.bg))
		}
		ui.Text(w.Track.Name).Style(s.FontSize(14), s.FontWeight(600), s.MaxLines(2))
		for i, v := range w.Versions {
			info := videoShape(i == 1) + "  ·  " + videoResolution(v, i == 1) + "  ·  "
			if v.State == videoReady && v.Size > 0 {
				info += fmt.Sprintf("%.1f MiB", float64(v.Size)/(1<<20))
			} else {
				info += T(v.State)
			}
			hintLine(info)
		}
	})
}

type settingPreview int

const (
	previewGlass settingPreview = iota
	previewLyrics
	previewBackdrop
	previewFog
)

// 两幅等大的局部样张共用同一封面色，不临时切换全局主题、播放状态或玻璃插件。
func (a *app) settingHint(anchor ui.Element, title string, kind settingPreview) {
	a.discoveryHint(anchor, title, "", func() {
		ui.Text(title).Style(s.FontSize(14), s.FontWeight(600))
		ui.Row().Style(s.Gap(10)).Children(func() {
			for i, label := range []string{T("Off"), T("On")} {
				on := i == 1
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Gap(5)).Children(func() {
					ui.Box().Style(s.Width(s.Fill), s.Height(76), s.Radius(9), s.Background(s.Hex("#14151b")), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						if kind == previewLyrics {
							for j, line := range []string{T("Previous line"), T("Current line"), T("Next line")} {
								text := ui.Text(line).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(white))
								if j == 1 {
									text.Style(s.FontWeight(650), s.Margin(3, 0))
								} else {
									text.Style(s.Opacity(.65))
									if on && !ui.Current().Preferences().HighContrast {
										text.Style(s.Blur(1.2))
									}
								}
							}
							return
						}
						if on || kind == previewGlass {
							for k, color := range []s.Color{a.pal.accent, s.Hex("#db8454")} {
								blur := float32(12)
								if kind == previewFog {
									blur = 24
								}
								ui.Box().Style(s.Position(s.Absolute), s.Left(float32(k*84-20)), s.Top(float32(18-k*48)), s.Width(80), s.Height(86), s.Radius(44), s.Background(color.Alpha(.8)), s.Blur(blur))
							}
						}
						bar := ui.Row().Style(s.Padding(9, 14), s.Gap(12), s.Radius(18), s.Align(s.Center))
						if kind == previewGlass {
							if on && !ui.Current().Preferences().HighContrast {
								bar.Style(s.Background(white.Alpha(.16)), s.BorderWidth(1), s.BorderColor(white.Alpha(.42)))
							} else {
								bar.Style(s.Background(s.Hex("#36363b")))
							}
						}
						bar.Children(func() {
							for _, icon := range []*ui.SVG{iconPrev, iconPlay, iconNext} {
								ui.Icon(icon).Style(s.Width(15), s.Height(15), s.TextColor(white))
							}
						})
					})
					ui.Text(label).Style(s.FontSize(12), s.TextColor(darkPalette.muted))
				})
			}
		})
	})
}

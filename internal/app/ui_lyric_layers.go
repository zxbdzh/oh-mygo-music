package app

import (
	"fmt"
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

func (a *app) lyricSources(tr *music.Track) string {
	lines, loaded := a.pl.Lyrics()
	if len(lines) == 0 {
		if !loaded {
			return T("Loading…")
		}
		return a.emptyLyricsLabel(tr)
	}
	name, translation := a.trackLib(tr).name(), ""
	if a.betterLyricsOverrides.Has(a.betterLyricsSongKey(*tr)) {
		name = T("Manual selection")
	}
	if raw, _ := a.pl.LyricsSource(); raw != nil && raw.Provider != "" {
		name, translation = raw.Provider, raw.TranslationProvider
	}
	timing := T("Line timing")
	if slices.ContainsFunc(lines, func(l lyrics.Line) bool { return l.WordsSource }) {
		timing = T("Word timing")
	}
	title := Tf("Source: %s", name) + " · " + timing
	if !hasTranslation(lines) {
		return title + " · " + T("No translation available")
	}
	if translation == "" {
		translation = name
	}
	return title + " · " + Tf("Translation: %s", translation)
}

func (a *app) lyricLayersDialog() {
	open := ensureSignal(&a.lyricLayersOpen)
	p := a.pal
	a.dialog(open, func(backdrop, panel ui.Element) {
		tr := a.pl.Current()
		if tr == nil {
			return
		}
		ui.Watch(a.ps.rev.Get, func(_, _ int) {
			if tr != a.pl.Current() {
				open.Set(false)
			}
		})
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, .42)))
		panel.Label(T("Languages and style")).Style(s.Width(556), s.Padding(18, 22), s.Gap(12), s.Radius(20), s.Background(p.bg), s.TextColor(p.text), s.BorderWidth(.5), s.BorderColor(p.hairline), s.Shadow(s.BoxShadow{Y: 10, Blur: 32, Color: s.RGBA(0, 0, 0, .18)})).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Text(T("Languages and style")).Style(s.FontSize(17), s.FontWeight(700))
				ui.Text(tr.Name).Style(s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				iconButton(iconX, 16, p.muted, T("Close")).Key("close-layers").OnClick(func() { open.Set(false) })
			})
			ui.DynamicOn(a.ps.lyricsRev.Get, func(int) {
				if tr != a.pl.Current() {
					return
				}
				v, song := a.playbackLayers(tr)
				draft := ui.NewSignal(v)
				save := func() { a.saveLayers(tr, draft.Peek(), song, false) }
				lines, _ := a.pl.Lyrics()
				// 优先用正在演唱的句子；缺语言时改用本曲信息更全的样本。
				lines = lyrics.Display(lines, a.lyricOptions(tr, false))
				var sample lyrics.Line
				if len(lines) > 0 {
					sample = lines[max(0, lyrics.Index(lines, a.lyricPosition()))]
					for _, l := range lines {
						if sample.Translation != "" && sample.Romanization != "" {
							break
						}
						if sample.Translation != "" && l.Translation == "" || sample.Romanization != "" && l.Romanization == "" {
							continue
						}
						if l.Translation != "" || l.Romanization != "" {
							sample = l
						}
					}
				}
				ui.Column().Style(s.Height(122), s.Padding(0, 16), s.Gap(3), s.Align(s.Center), s.Justify(s.Center), s.Background(p.subtle), s.Radius(12)).Children(func() {
					ui.DynamicOn(draft.Get, func(d lyricLayers) {
						words := [3]string{sample.Text, sample.Romanization, sample.Translation}
						shown := false
						for _, k := range d.Order {
							if d.Hidden[k] || words[k] == "" {
								continue
							}
							shown = true
							size := [3]float32{24, 14, 17}[k] * float32(d.Scale[k]) / 100
							ui.Text(words[k]).Key(k).Style(s.SingleLine(true), s.MaxWidth(s.Percent(100)), s.FontSize(size), s.LineHeight(1.2), s.FontWeight([3]s.Weight{700, 400, 500}[k]), s.TextColor(p.text.Alpha(float32(d.Alpha[k])/100))).TooltipTruncated()
						}
						if !shown {
							ui.Text(T("No lyrics")).Style(s.TextColor(p.muted))
						}
					})
				})
				ui.Text(a.lyricSources(tr)).Style(s.SingleLine(true), s.FontSize(12), s.TextColor(p.muted), s.AlignSelf(s.Center), s.MaxWidth(s.Percent(100))).TooltipTruncated()
				row := func(fn func()) { ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(fn) }
				row(func() {
					ui.Text(T("Drag or use the arrow keys to reorder")).Style(s.Width(176), s.SingleLine(true), s.FontSize(12), s.TextColor(p.muted)).TooltipTruncated()
					for _, label := range []string{T("Text size"), T("Opacity")} {
						ui.Text(label).Style(s.Width(156), s.FontSize(12), s.TextColor(p.muted))
					}
				})
				ui.Column().Children(func() {
					names := [3]string{T("Original lyrics"), T("Romanization"), T("Translation")}
					for n, k := range v.Order {
						name := names[k]
						// 只移动绘制位置，拖动中的手柄保持原来的指针捕获。
						ui.Row().Key(k).Style(s.Height(layerRowHeight), s.Align(s.Center), s.Gap(10), s.Radius(8), ui.LivePose(func() s.Transform {
							order := draft.Get().Order
							return s.Transform{Y: float32(slices.Index(order[:], k)-n) * layerRowHeight}
						}), s.Background(func() s.Color {
							if draft.Get().Order[n] != k {
								return p.selectedTint()
							}
							return s.Transparent
						})).Children(func() {
							lyricLayerGrip(p, n, name, v, draft, save)
							ui.Text(name).Style(s.Width(84), s.FontSize(13), s.FontWeight(550), s.SingleLine(true)).TooltipTruncated()
							glassSwitch(ui.NewSignal(!v.Hidden[k]), "").Label(name).Key("visible").Disabled(!v.Hidden[k] && v.Hidden[(k+1)%3] && v.Hidden[(k+2)%3]).OnChange(func() { v.Hidden[k] = !v.Hidden[k]; draft.Set(v); save() })
							lyricLayerSlider(p, name+" · "+T("Text size"), k, true, draft, save, v.Hidden[k])
							lyricLayerSlider(p, name+" · "+T("Opacity"), k, false, draft, save, v.Hidden[k])
						})
					}
				})
				ui.Box().Style(s.Height(1), s.Background(p.hairline))
				row(func() {
					scope, caption := T("Customize this song"), T("All songs")
					if song {
						scope, caption = T("Use global settings"), T("This song only")
					}
					ui.Text(caption).Style(s.FontSize(13), s.TextColor(p.muted))
					actionButton(scope).Key("scope").Label(scope).Disabled(tr.ID == "").OnClick(func() { a.saveLayers(tr, v, true, song) })
					ui.Spacer()
					pillButton(nil, T("Done"), p.text, p.bg).Key("done").Label(T("Done")).OnClick(func() { open.Set(false) })
				})
			})
		})
	})
}

const layerRowHeight = 44

var layerGrip = fillIcon(`<circle cx="8" cy="5" r="2"/><circle cx="16" cy="5" r="2"/><circle cx="8" cy="12" r="2"/><circle cx="16" cy="12" r="2"/><circle cx="8" cy="19" r="2"/><circle cx="16" cy="19" r="2"/>`)

func lyricLayerGrip(p palette, n int, name string, v lyricLayers, draft *ui.Signal[lyricLayers], save func()) {
	move := func(to int) {
		d := v
		to = min(2, max(0, to))
		for i := n; i != to; {
			j := i + 1
			if to < i {
				j = i - 1
			}
			d.Order[i], d.Order[j] = d.Order[j], d.Order[i]
			i = j
		}
		draft.Set(d)
	}
	reorderGrip(p, n, name, layerRowHeight, move, func() {
		if draft.Peek() != v {
			save()
		}
	})
}

func reorderGrip(p palette, n int, name string, height float64, move func(int), save func()) {
	var start float32
	iconButton(layerGrip, 16, p.muted, Tf("Reorder: %s", name)).Tooltip(T("Drag or use the arrow keys to reorder")).OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			start = ev.Window.Y
		case ui.PointerMove:
			move(n + int(math.Round(float64(ev.Window.Y-start)/height)))
		case ui.PointerCancel:
			move(n)
		case ui.PointerRelease:
			save()
		}
	}).OnKey(func(ev ui.KeyEvent) bool {
		switch ev.Key {
		case ui.KeyUp:
			move(n - 1)
		case ui.KeyDown:
			move(n + 1)
		default:
			return false
		}
		save()
		return true
	})
}

// 拖动只更新预览。松手再保存，避免歌词全栏重建打断滑块捕获。
func lyricLayerSlider(p palette, label string, k int, scale bool, draft *ui.Signal[lyricLayers], save func(), disabled bool) {
	lo, hi, value := 20., 100., draft.Peek().Alpha[k]
	if scale {
		lo, hi, value = 70, 150, draft.Peek().Scale[k]
	}
	sig := ui.NewSignal(float64(value))
	down, dirty := false, false
	commit := func() {
		if dirty && !down {
			dirty = false
			save()
		}
	}
	ui.Row().Key(label).Style(s.Width(156), s.Gap(6), s.Align(s.Center)).Children(func() {
		glassSlider(sig, lo, hi).Label(label).Step(5).Style(s.Width(110)).Disabled(disabled).OnPress(func(on bool) { down = on; commit() }).OnChange(func() {
			d := draft.Peek()
			if scale {
				d.Scale[k] = int(sig.Peek() + .5)
			} else {
				d.Alpha[k] = int(sig.Peek() + .5)
			}
			draft.Set(d)
			dirty = true
			commit()
		})
		ui.Text(func() string { return fmt.Sprintf("%.0f%%", sig.Get()) }).Style(s.FontSize(12), s.TextColor(p.muted), s.Width(38), s.TextAlign(s.End))
	})
}

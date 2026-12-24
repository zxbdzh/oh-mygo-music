package app

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) clipButton(label string, click func()) ui.Element {
	p := a.pal
	return pressGlass(ui.ButtonBase(), 6).Label(label).OnClick(click).Style(
		s.Height(26), s.MinWidth(24), s.PaddingX(6), s.Radius(6), s.Background(p.hover), s.TextColor(p.text),
		s.Hover(s.Background(p.press)), s.Pressed(s.Background(p.hairline)),
		s.Checked(s.Background(p.selectedTint()), s.TextColor(p.accent))).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).TooltipTruncated()
	})
}

func (t *clipTimeline) escape() {
	if ui.Current().ShortcutRepeated() {
		return
	}
	if t.expanded {
		t.expanded = false
		t.changed()
	} else if t.onCancel != nil {
		t.onCancel()
	}
}

func (a *app) clipTimelineView(t *clipTimeline, width, height float32) {
	p, rev := a.pal, ensureSignal(&t.rev)
	open := ensureSignal(&t.help)
	ui.Column().Key("clip-controls").Style(s.Width(width), s.Height(height), s.NoShrink(true), s.Padding(5, 12), s.Gap(4), s.Background(p.subtle)).
		OverlayShortcut(0, ui.KeyEscape, t.escape).Children(func() {
		ui.Row().Style(s.Height(32), s.NoShrink(true), s.Align(s.Center), s.Gap(5)).Children(func() {
			iconButtonDyn(func() *ui.SVG {
				rev.Get()
				if t.playing {
					return iconPause
				}
				return iconPlay
			}, 15, func() s.Color { return p.bg }, func() string {
				rev.Get()
				if t.playing {
					return T("Pause Preview")
				}
				return T("Play Preview")
			}).Style(s.Background(p.text), s.Hover(s.Background(p.muted))).OnClick(func() { t.listen(0) })
			ui.Text(func() string {
				rev.Get()
				return shareClipTime(t.head) + " / " + clock(t.duration)
			}).Style(s.FontSize(12), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(p.text), s.SingleLine(true))
			a.clipButton(T("Hear start"), func() { t.listen(-1) })
			a.clipButton(T("Hear end"), func() { t.listen(1) })
			a.clipButton(T("Loop clip"), func() {
				t.loop = !t.loop
				t.changed()
			}).Checked(func() bool { rev.Get(); return t.loop })
			ui.Spacer()
			a.clipButton(T("Snap lyrics"), func() {
				t.unsnapped = !t.unsnapped
				t.redraw()
			}).Checked(func() bool { rev.Get(); return !t.unsnapped && t.hasLyrics() }).Disabled(func() bool { rev.Get(); return !t.hasLyrics() })
			a.clipZoom(t, width)
			// 帮助按钮常驻；DialogBase 关闭时把焦点还给它。
			help := a.clipButton("?", func() { open.Set(true) }).Key("clip-help").Label(T("Clip shortcuts")).Tooltip(T("Clip shortcuts"))
			help.Style(s.Width(26), s.Radius(13), s.BorderWidth(1), s.BorderColor(p.faint), s.Background(s.Transparent))
			iconButtonDyn(func() *ui.SVG {
				rev.Get()
				if t.expanded {
					return iconExitFullScreen
				}
				return iconFullScreen
			}, 14, func() s.Color { return p.text }, func() string {
				rev.Get()
				if t.expanded {
					return T("Collapse timeline")
				}
				return T("Expand timeline")
			}).OnClick(func() { t.expanded = !t.expanded; t.changed() })
		})
		track := ui.Box().Key("clip-track").Label(T("Clip timeline")).Focusable().AutoFocus(ui.FocusOptions{PreventScroll: true}).
			Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).OnKey(t.trackKey)
		track.Draw(func(painter *ui.Painter, r ui.Rect) { t.paintTrack(painter, r, p) })
		ui.Effect(func() { rev.Get(); track.Repaint() })
		track.OnPointer(func(ev ui.PointerEvent) {
			r := track.LayoutBounds()
			t.trackPointer(ev, r.W, r.H)
		}).OnScroll(func(ev ui.ScrollEvent) bool {
			r := track.LayoutBounds()
			if r.W <= 0 || ev.DY == 0 || ev.Y >= r.H-clipOverview || ev.Y >= clipRulerH && ev.Y < clipWaveTop {
				return false
			}
			_, span := t.window()
			factor := math.Exp2(max(-1, min(1, float64(ev.DY)/100)))
			t.zoom(time.Duration(float64(span)*factor), ev.X/r.W)
			return true
		})
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Height(32), s.NoShrink(true)).Children(func() {
			a.clipButton(T("Zoom to clip"), t.fit)
			ui.Text(func() string {
				rev.Get()
				return Tf("%.3f s", (t.end - t.start).Seconds())
			}).Style(s.FontSize(12), s.TextColor(p.accent), s.FontFeatures("tnum"), s.NoShrink(true))
			ui.Text(func() string {
				rev.Get()
				switch {
				case t.problem != "":
					return t.problem
				case t.coverOutside():
					return T("Cover outside clip · reselect or reset")
				case t.playError != "":
					return t.playError
				case t.waveError != "":
					return t.waveError
				case t.duration <= 0:
					return T("Track duration unknown")
				default:
					return shareClipTime(t.start) + " – " + shareClipTime(t.end)
				}
			}).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.TextColor(p.muted), s.FontSize(12)).TooltipTruncated()
			ui.Show(func() bool { rev.Get(); return t.loading }, func() {
				ui.Spinner().Style(s.FontSize(14), s.TextColor(p.accent)).Label(T("Loading waveform…"))
			})
			ui.Show(func() bool { rev.Get(); return t.waveError != "" && !t.loading && t.onRetryWave != nil }, func() {
				a.clipButton(T("Retry waveform"), t.onRetryWave)
			})
			a.clipButton(T("Cancel"), t.onCancel).Disabled(t.onCancel == nil)
			primaryButton(T("Finish clip")).Style(s.Height(30), s.FontSize(12)).OnClick(t.done).Disabled(t.onDone == nil)
		})
	})
	a.clipHelp(t)
}

func (a *app) clipZoom(t *clipTimeline, width float32) {
	zoom := func(in bool) {
		_, span := t.window()
		if in {
			t.zoom(span/2, .5)
		} else {
			t.zoom(span*2, .5)
		}
	}
	a.clipButton("−", func() { zoom(false) }).Label(T("Zoom out")).Tooltip(T("Zoom out"))
	if width >= 740 {
		// 等距拖动对应倍数缩放；只有滚轮按鼠标位置锚定，滑块围绕视窗中心。
		v := ui.NewSignal(0.0)
		ui.Watch(func() float64 {
			t.rev.Get()
			_, span := t.window()
			if t.duration <= time.Second {
				return 0
			}
			return math.Log2(float64(t.duration)/float64(span)) / math.Log2(t.duration.Seconds())
		}, func(n, _ float64) { v.Set(n) })
		glassSlider(v, 0, 1).Style(s.Width(84)).Label(T("Zoom")).Disabled(func() bool { t.rev.Get(); return t.duration <= time.Second }).OnChange(func() {
			t.zoom(time.Duration(float64(t.duration)/math.Pow(max(1, t.duration.Seconds()), v.Peek())), .5)
		})
	}
	a.clipButton("+", func() { zoom(true) }).Label(T("Zoom in")).Tooltip(T("Zoom in"))
}

func (a *app) clipHelp(t *clipTimeline) {
	p, c := a.pal, ui.Current()
	a.dialog(t.help, func(back, panel ui.Element) {
		back.Style(s.Background(s.RGBA(0, 0, 0, .48)))
		panel.Label(T("Clip shortcuts")).Style(s.Width(func() float32 { return min(490, c.Size().Get().Width-32) }),
			s.Height(func() float32 { return min(490, c.Size().Get().Height-32) }), s.Padding(18), s.Gap(12), s.Radius(16),
			s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.hairline))
		ui.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(T("Clip shortcuts")).Style(s.Grow(1), s.FontWeight(700), s.FontSize(17))
			iconButton(iconX, 14, p.text, T("Close Shortcut Help")).AutoFocus().OnClick(func() { t.help.Set(false) })
		})
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(5), s.Padding(0, 10, 0, 0)).Children(func() {
			section := func(title string) {
				ui.Text(title).Style(s.Margin(4, 0), s.FontWeight(650), s.FontSize(13), s.TextColor(p.accent))
			}
			row := func(action, keys string) {
				ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(action).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12))
					ui.Text(keys).Style(s.NoShrink(true), s.FontSize(11.5), s.Padding(3, 7), s.Radius(5), s.Background(p.subtle))
				})
			}
			section(T("Listen and locate"))
			if t.duration <= 0 {
				ui.Text(T("Track duration unknown")).Style(s.TextColor(p.muted), s.FontSize(12))
			} else {
				if t.onPlay != nil {
					row(T("Play or pause preview"), "Space")
				} else {
					ui.Text(T("Could not preview clip"))
				}
				row(T("Move one step"), "← / →")
				row(T("Move ten steps"), "Shift + ← / →")
				if t.video {
					ui.Text(Tf("Frame step: 1/%d second", stageVideoFPS)).Style(s.FontSize(12), s.TextColor(p.muted))
				}
			}
			section(T("Select and zoom"))
			if t.duration > 0 {
				row(T("Set start / end here"), "I / O")
				if t.hasLyrics() {
					row(T("Extend from lyric anchor"), T("Shift + lyric click"))
				} else {
					ui.Text(T("No reliable lyric timing")).Style(s.FontSize(12), s.TextColor(p.muted))
				}
				row(T("Zoom at pointer"), T("Wheel / Ctrl + wheel"))
			}
			section(T("Edit and exit"))
			row(T("Undo / redo clip edit"), "Ctrl + Z / Ctrl + Shift + Z")
			row(T("Close help, collapse, cancel"), "Esc")
		})
		ui.Text(T("Focus the timeline for shortcuts. Esc closes this help first.")).Style(s.NoShrink(true), s.FontSize(12), s.TextColor(p.muted))
	})
}

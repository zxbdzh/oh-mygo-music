package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) clipInspector(t *clipTimeline, width, height float32) {
	p, rev := a.pal, ensureSignal(&t.rev)
	if t.scroll == nil {
		t.scroll = ui.NewScrollState()
	}
	ui.ScrollView().Key("clip-inspector").TrackScroll(t.scroll).Style(s.Width(width), s.Height(height), s.NoShrink(true), s.Gap(5), s.Padding(4, 12, 8, 6)).Children(func() {
		// 最矮的 112px 先露出两端和步长，其余设置随右栏滚动。
		a.clipTimeField(t, false, T("Clip start"))
		a.clipTimeField(t, true, T("Clip end"))
		steps := []string{T("0.01 s"), T("0.1 s"), T("1 s")}
		if t.video {
			steps = append(steps, T("1 frame"))
		}
		sizedSegments(&t.step, func(i int) { t.step = i }, nil, (width-22)/float32(len(steps)), steps).Label(T("Nudge step"))
		ui.Row().Style(s.Align(s.Center), s.Gap(3)).Children(func() {
			a.clipButton("«", func() { t.stepHead(-10) }).Label(T("Back ten steps")).Tooltip(T("Back ten steps"))
			a.clipButton("‹", func() { t.stepHead(-1) }).Label(T("Back one step")).Tooltip(T("Back one step"))
			ui.Text(func() string { rev.Get(); return shareClipTime(t.head) }).Label(T("Preview Playhead")).
				Style(s.Grow(1), s.TextAlign(s.Center), s.FontSize(12), s.FontFeatures("tnum"), s.SingleLine(true))
			a.clipButton("›", func() { t.stepHead(1) }).Label(T("Forward one step")).Tooltip(T("Forward one step"))
			a.clipButton("»", func() { t.stepHead(10) }).Label(T("Forward ten steps")).Tooltip(T("Forward ten steps"))
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
			a.clipButton(T("Start here"), func() { t.setEdge(false, t.head) }).Style(s.Grow(1)).Tooltip("I")
			a.clipButton(T("End here"), func() { t.setEdge(true, t.head) }).Style(s.Grow(1)).Tooltip("O")
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
			a.clipButton("↶", func() { t.history(false) }).Label(T("Undo")).Tooltip(T("Undo")).Disabled(func() bool { rev.Get(); return len(t.past) == 0 })
			a.clipButton("↷", func() { t.history(true) }).Label(T("Redo")).Tooltip(T("Redo")).Disabled(func() bool { rev.Get(); return len(t.future) == 0 })
			ui.Spacer()
			if t.onFollow != nil {
				ui.Text(func() string {
					rev.Get()
					if t.manual {
						return T("Manually locked")
					}
					return T("Following lyric selection")
				}).Style(s.FontSize(12), s.TextColor(p.accent), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
			}
		})
		if t.video {
			ui.Text(func() string {
				rev.Get()
				if t.coverOutside() {
					return T("Cover outside clip · reselect or reset")
				}
				if t.coverSet {
					return T("Cover") + " · " + shareClipTime(t.coverAt)
				}
				return Tf("Frame step: 1/%d second", stageVideoFPS)
			}).Style(s.FontSize(12), s.TextColor(p.muted))
			ui.Row().Style(s.Gap(4)).Children(func() {
				a.clipButton(T("Set cover frame"), func() { t.cover(true) }).Style(s.Grow(1))
				a.clipButton(T("Reset"), func() { t.cover(false) }).Disabled(func() bool { rev.Get(); return !t.coverSet })
			})
		}
		if t.onFollow != nil {
			a.clipButton(T("Follow lyric selection"), func() { t.follow(t.lead, t.tail, true) }).Disabled(func() bool { rev.Get(); return !t.hasLyrics() })
			for i, label := range []string{T("Lead-in"), T("Tail pad")} {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Disabled(func() bool { rev.Get(); return !t.hasLyrics() }).Children(func() {
					adjust := func(n time.Duration) {
						if i == 0 {
							t.follow(t.lead+n, t.tail, false)
						} else {
							t.follow(t.lead, t.tail+n, false)
						}
					}
					ui.Text(label).Style(s.Grow(1), s.FontSize(12), s.TextColor(p.muted))
					a.clipButton("−", func() { adjust(-100 * time.Millisecond) }).Label(label + " −")
					ui.Text(func() string {
						rev.Get()
						return Tf("%.1f s", [...]time.Duration{t.lead, t.tail}[i].Seconds())
					}).Style(s.Width(55), s.TextAlign(s.Center), s.FontSize(12), s.FontFeatures("tnum"))
					a.clipButton("+", func() { adjust(100 * time.Millisecond) }).Label(label + " +")
				})
			}
		}
		ui.Text(T("Fixed length from playhead")).Style(s.FontSize(12), s.TextColor(p.muted), s.Margin(4, 0, 0, 0))
		ui.Row().Style(s.Gap(4)).Children(func() {
			for _, seconds := range []int{15, 30, 60} {
				a.clipButton(Tf("%d s", seconds), func() { t.fixed(seconds) }).Style(s.Grow(1))
			}
		})
		ui.Row().Style(s.Gap(4)).Disabled(!t.fadeSupported).Children(func() {
			a.clipButton(T("Fade in"), func() { t.fade(false) }).Style(s.Grow(1)).Checked(func() bool { rev.Get(); return t.fadeInMs > 0 })
			a.clipButton(T("Fade out"), func() { t.fade(true) }).Style(s.Grow(1)).Checked(func() bool { rev.Get(); return t.fadeOutMs > 0 })
		})
		if !t.fadeSupported {
			ui.Text(T("Fades unavailable for this output")).Style(s.FontSize(11), s.TextColor(p.muted))
		}
		a.clipButton(T("Mark beats"), t.toggleBeats).Checked(func() bool { rev.Get(); return len(t.beats) > 0 }).
			Disabled(func() bool { rev.Get(); return !t.hasWave() })
		ui.Row().Style(s.Gap(4)).Children(func() {
			a.clipButton(T("Find chorus"), func() { t.suggest(true) }).Style(s.Grow(1))
			a.clipButton(T("Smart cuts"), func() { t.suggest(false) }).Style(s.Grow(1))
		})
		ui.Show(func() bool { rev.Get(); return t.candidate != nil }, func() {
			ui.Text(func() string {
				rev.Get()
				if c := t.candidate; c != nil {
					return shareClipTime(c.start) + " – " + shareClipTime(c.end)
				}
				return ""
			}).Style(s.FontSize(12), s.TextColor(p.accent))
			ui.Row().Style(s.Gap(4)).Children(func() {
				a.clipButton(T("Dismiss cut"), func() { t.candidate = nil; t.redraw() }).Style(s.Grow(1))
				a.clipButton(T("Apply cut"), t.acceptSuggestion).Style(s.Grow(1))
			})
		})
	})
}

func (a *app) clipTimeField(t *clipTimeline, right bool, label string) {
	ui.Row().Style(s.Height(28), s.Align(s.Center), s.Gap(3), s.NoShrink(true)).Children(func() {
		caption := T("Start")
		if right {
			caption = T("End")
		}
		ui.Text(caption).Style(s.Width(42), s.FontSize(12), s.TextColor(a.pal.muted), s.SingleLine(true))
		a.clipButton("−", func() { t.nudge(right, -1) }).Label(label + " −")
		// 保留原生双击选字和输入法；外部进度变化不能覆盖还没提交的时间。
		text := ui.NewSignal(shareClipTime(t.edge(right)))
		ui.Watch(func() time.Duration { t.rev.Get(); return t.edge(right) }, func(v, _ time.Duration) {
			text.Set(shareClipTime(v))
		})
		commit := func() {
			if value := text.Peek(); value != shareClipTime(t.edge(right)) {
				t.enterTime(right, value)
				text.Set(shareClipTime(t.edge(right)))
			}
		}
		ui.TextInput(text).OnTextKey(func(k ui.TextKey) bool {
			if k.Mods == 0 && k.Key == ui.KeyEscape && k.Text() != shareClipTime(t.edge(right)) {
				text.Set(shareClipTime(t.edge(right)))
				return true
			}
			if k.Mods == 0 && k.Key == ui.KeyEnter {
				commit()
				return true
			}
			return false
		}).Label(label).Style(s.Grow(1), s.MinWidth(0), s.Padding(3, 5), s.FontSize(12), s.FontFeatures("tnum")).OnFocus(func(focused bool) {
			if !focused {
				commit()
			}
		})
		a.clipButton("+", func() { t.nudge(right, 1) }).Label(label + " +")
	})
}

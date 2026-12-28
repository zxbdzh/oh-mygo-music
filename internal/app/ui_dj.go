package app

import (
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

func (a *app) djPane(p palette) {
	d := a.dj
	if d == nil {
		return
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
		iconButton(iconBack, 15, p.muted, T("Back")).Key("dj-back").OnClick(func() { a.djOpen.Set(false) })
		ui.Text(T("Personal DJ")).Style(s.FontSize(15), s.FontWeight(650), s.TextColor(p.text), s.NoShrink(true))
		ui.Text(d.model).Style(s.FontSize(12), s.TextColor(p.muted), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
		iconButton(iconRefresh, 14, p.muted, T("Pick a new mood")).Key("dj-reset").Tooltip(T("Pick a new mood")).OnClick(func() {
			d.cancelRequest()
			d.requests, d.preview, d.notice = nil, nil, ""
			d.refills, d.autoFill = 0, false
			d.draft.Set("")
			bump(a.assistant.rev)
		})
		iconButton(iconSettings, 15, p.muted, T("AI settings")).OnClick(a.assistantSettings)
	})
	if !d.current(a) {
		ui.Text(T("Playback changed. Reopen Personal DJ.")).Style(s.FontSize(13), s.TextColor(p.muted))
		return
	}
	ui.DynamicOn(a.assistant.rev.Get, func(int) {
		busy := d.request != nil
		preview := len(d.preview) > 0
		ui.ScrollView().Key("dj-list").Style(s.Grow(1), s.MinHeight(0), s.Padding(4, 8, 4, 2), s.Gap(9)).Children(func() {
			if len(d.requests) == 0 {
				ui.Text(T("What are you in the mood for?")).Style(s.FontSize(17), s.FontWeight(650), s.TextColor(p.text))
				moods := []string{T("Deep focus"), T("Late night"), T("Commute"), T("Something new"), T("Nostalgia"), T("Surprise me")}
				for pair := range slices.Chunk(moods, 2) {
					ui.Row().Style(s.Gap(7)).Children(func() {
						for _, mood := range pair {
							pillButton(nil, mood, p.hover, p.text).Key(mood).Style(s.Height(32), s.Grow(1), s.Basis(0), s.PaddingX(5)).Disabled(busy).OnClick(func() { d.draft.Set(mood) })
						}
					})
				}
				ui.Text(T("Preview sends your request and song details from playback, likes, history, short listens and search to the model. No audio or account IDs.")).Style(s.LineHeight(1.5), s.FontSize(12), s.TextColor(p.muted))
			} else {
				ui.Text(d.requests[len(d.requests)-1]).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.text), s.SingleLine(true)).TooltipTruncated()
			}
			if busy {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Spinner().Style(s.FontSize(14), s.TextColor(p.accent))
					ui.Text(T("Picking songs…")).Style(s.FontSize(13), s.TextColor(p.muted))
				})
			} else if d.notice != "" {
				ui.Text(d.notice).Style(s.FontSize(12.5), s.TextColor(p.muted), s.LineHeight(1.4))
			}
			tracks := d.preview
			if !preview && len(d.requests) > 0 && d.entries != nil {
				order, at := a.pl.PlayOrder()
				for _, index := range order[at+1:] {
					if d.entries[a.pl.QueueEntryID(index)] {
						tracks = append(tracks, a.pl.Queue()[index])
					}
				}
			}
			if len(tracks) > 0 {
				var duration time.Duration
				for _, tr := range tracks {
					duration += tr.Length()
				}
				summary := i18n.Songs(len(tracks))
				if duration > 0 {
					summary += "  /  " + clock(duration)
				}
				ui.Text(summary).Style(s.FontSize(12), s.TextColor(p.muted))
				for i, tr := range tracks {
					a.djRow(d, p, tr, i, preview && !busy)
				}
			}
		})
		if preview && !busy {
			auto := ui.NewSignal(d.autoFill)
			ui.Row().Style(s.Gap(8), s.NoShrink(true), s.Align(s.Center)).Children(func() {
				label := T("Auto-fill up to 3 more mixes")
				glassSwitch(auto, "").Key("dj-auto").Label(label).OnChange(func() {
					d.autoFill = auto.Peek()
				})
				ui.Text(label).Style(s.FontSize(12), s.TextColor(p.muted), s.Grow(1), s.MinWidth(0))
			})
			if d.entries != nil {
				pillButton(iconReplaceQueue, T("Replace upcoming DJ picks"), p.accent, p.onAccent).Key("dj-replace").Style(s.NoShrink(true), s.Height(34)).OnClick(func() {
					a.queueDJ(d, d.preview, true)
				})
			} else {
				ui.Row().Style(s.NoShrink(true), s.Gap(6)).Children(func() {
					pillButton(iconPlayNext, T("Play mix next"), p.accent, p.onAccent).Key("dj-next").Style(s.Height(34), s.PaddingX(8), s.Grow(1)).OnClick(func() {
						d.next = true
						a.queueDJ(d, d.preview, true)
					})
					pillButton(iconEnqueue, T("Queue at end"), p.hover, p.text).Key("dj-end-queue").Style(s.Height(34), s.PaddingX(8), s.Grow(1)).OnClick(func() {
						d.next = false
						a.queueDJ(d, d.preview, true)
					})
				})
			}
		} else if !busy && d.refills > 0 {
			pillButton(nil, Tf("Stop auto-fill (%d left)", d.refills), p.hover, p.text).Key("dj-end").OnClick(func() {
				d.refills = 0
				bump(a.assistant.rev)
			})
		}
	})
	busy := func() bool { a.assistant.rev.Get(); return d.request != nil }
	ui.Row().Key("dj-edit").Style(s.NoShrink(true), s.Gap(6), s.Align(s.Center)).Children(func() {
		input := ui.TextInput(d.draft).MaxLength(320).OnSubmit(func() { a.askDJ(d, false) })
		prompt := T("Describe or adjust the mix…")
		input.Placeholder(prompt).Label(prompt).Key("dj-prompt").Disabled(busy).Style(s.Height(36), s.FontSize(13), s.Grow(1), s.MinWidth(0), s.Radius(9), s.Background(p.bg), s.TextColor(p.text), s.PlaceholderColor(p.muted), s.CaretColor(p.text), s.BorderColor(p.hairline), s.Focused(s.BorderColor(p.accent)))
		ui.DynamicOn(busy, func(waiting bool) {
			if waiting {
				pillButton(nil, T("Stop"), p.hover, p.text).Key("dj-cancel").OnClick(func() {
					d.cancelRequest()
					d.refills = 0
					bump(a.assistant.rev)
				})
				return
			}
			pillButton(nil, T("Preview mix"), p.accent, p.onAccent).Key("dj-preview").Style(s.PaddingX(10)).Disabled(func() bool { return strings.TrimSpace(d.draft.Get()) == "" }).OnClick(func() { a.askDJ(d, false) })
		})
	})
}

func (a *app) djRow(d *personalDJ, p palette, tr music.Track, i int, edit bool) {
	ui.Row().Key(tr.ID).Style(s.Align(s.Center), s.Height(38), s.Gap(9)).Children(func() {
		if tr.Album.ImageURL != "" {
			a.cover(tr.Album.ImageURL, 96, 34, 6).Style(s.NoShrink(true))
		} else {
			ui.Text(strconv.Itoa(i+1)).Style(s.Width(20), s.FontSize(12), s.TextColor(p.muted))
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(tr.Name).Style(s.FontSize(13.5), s.FontWeight(550), s.TextColor(p.text), s.SingleLine(true)).TooltipTruncated()
			ui.Text(tr.ArtistNames()).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
		})
		if edit {
			iconButton(iconX, 13, p.muted, Tf("Remove %s", tr.Name)).Key("omit").Tooltip(T("Remove")).OnClick(func() {
				d.preview = slices.Delete(d.preview, i, i+1)
				bump(a.assistant.rev)
			})
		}
	})
}

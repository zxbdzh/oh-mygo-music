package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) lyricBookPage() {
	p := a.pal
	query, tab := ui.NewSignal(""), ui.NewSignal(0)
	var picks []*savedLyric
	changed := ui.NewSignal(0)
	a.scrollPage(func() {
		// 折叠只属于当前页面。筛选、勾选导致行重建时，保留每首歌的展开状态。
		open := make(map[lyricSongKey]*ui.Signal[bool])
		visible := ui.NewMemoFunc(func() [][]*savedLyric {
			a.pageRev.Get()
			ensureSignal(&a.book.rev).Get()
			groups := a.book.groups(a.id, a.listener(), strings.ToLower(strings.TrimSpace(query.Get())), tab.Get())
			for _, lines := range groups {
				key := lines[0].songKey()
				if len(lines) > 1 && open[key] == nil {
					open[key] = ui.NewSignal(true)
				}
			}
			return groups
		}, nil)
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.MarginBottom(16)).Children(func() {
			pageTitle(T("Saved lyrics")).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			ui.Dynamic(func() {
				var panels []*ui.Signal[bool]
				for _, lines := range visible.Get() {
					if len(lines) > 1 {
						panels = append(panels, open[lines[0].songKey()])
					}
				}
				if len(panels) == 0 {
					return
				}
				anyOpen := func() bool {
					return slices.ContainsFunc(panels, func(panel *ui.Signal[bool]) bool { return panel.Get() })
				}
				pillButtonDyn(nil, func() string {
					if anyOpen() {
						return T("Collapse all")
					}
					return T("Expand all")
				}, p.subtle, p.text).Style(s.Height(34), s.PaddingX(10)).OnClick(func() {
					expand := !anyOpen()
					for _, panel := range panels {
						panel.Set(expand)
					}
				})
			})
			a.filterField(p, 34).Style(s.Width(func() float32 { return min(210, a.pageWidth()*0.38) })).Children(func() { filterInput(p, query, T("Search saved lyrics"), nil, nil) })
		})
		labels := []string{T("All"), T("Last 7 days"), T("Song"), T("Artist")}
		ui.DynamicOn(func() float32 { return min(segmentWidth(labels), (a.pageWidth()-4)/4) }, func(width float32) {
			selected := tab.Peek()
			sizedSegments(&selected, tab.Set, &a.pageSwipe, width, labels).Style(s.AlignSelf(s.Start), s.MarginBottom(12))
		})
		ui.Dynamic(func() {
			groups := visible.Get()
			changed.Get()
			if a.book.unreadable {
				a.empty(T("Could not open saved lyrics"))
				return
			}
			mode := tab.Get()
			// 搜索不清空同曲勾选，切换账号或取消收藏则移除失效项。
			picks = slices.DeleteFunc(picks, func(l *savedLyric) bool {
				return l.Track.Source != a.id || l.Listener != a.listener() || !slices.Contains(a.book.items, l)
			})
			if len(picks) > 0 {
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MarginBottom(8)).Children(func() {
					ui.Text(picks[0].Track.Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontWeight(600), s.TextColor(p.text))
					pillButton(nil, T("Cancel"), p.hover, p.text).OnClick(func() { picks = nil; bump(changed) })
					label := Tf("Make card (%d)", len(picks))
					makeCard := pillButton(iconEditCard, label, p.text, p.bg).Label(label).OnClick(func() { a.shareSavedLyrics(slices.Clone(picks)) })
					a.cardHint(makeCard, label, func() *shareDraft { return a.savedLyricsDraft(picks) })
				})
			}
			if len(groups) == 0 {
				if strings.TrimSpace(query.Get()) != "" || mode == 1 {
					a.empty(T("No matching lyrics"))
				} else {
					a.empty(T("Hover over a lyric and click the heart to save it here."))
				}
				return
			}
			lineRow := func(l *savedLyric, single bool) {
				padding := float32(4)
				if single {
					padding = 10
				}
				ui.Row().Key(l).Style(s.Gap(8), s.Padding(padding, 6), s.Radius(10), s.Align(s.Center), s.Hover(s.Background(p.hover))).Children(func() {
					index := slices.Index(picks, l)
					check := ui.NewSignal(index >= 0)
					glassCheckbox(check, "").Label(Tf("Select line: %s", l.Text)).Disabled(len(picks) > 0 && !l.sameSong(picks[0])).OnClick(func() {
						if index >= 0 {
							picks = slices.Delete(picks, index, index+1)
						} else {
							picks = append(picks, l)
						}
						bump(changed)
					})
					play := Tf("Play from %s", clock(l.At))
					line := ui.ButtonBase().Style(s.Align(s.Center), s.Gap(12), s.Grow(1), s.MinWidth(0)).Label(play).Tooltip(play).OnClick(func() { a.replayLyric(l) }).Children(func() {
						if single {
							a.cover(l.Track.Album.ImageURL, 120, 48, 7)
						}
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							ui.Text(l.Text).Style(s.FontSize(16), s.FontWeight(600), s.TextColor(p.text))
							if l.Translation != "" {
								ui.Text(l.Translation).Style(s.FontSize(13), s.TextColor(p.muted))
							}
							if single {
								ui.Text(l.Track.Name+" · "+l.Track.ArtistNames()).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
							}
						})
						ui.Text(clock(l.At)).Style(s.TextColor(p.muted), s.FontSize(12))
					})
					a.savedLineHint(line, l, play)
					copyKey := fmt.Sprintf("copy-saved-%p", l)
					a.doneIconButton(copyKey, iconCopy, 15, p.muted, T("Copy Lyrics")).Tooltip(T("Copy Lyrics")).OnClick(func() {
						if copyText(l.Text) != nil {
							a.say(T("Could not copy lyrics"))
							return
						}
						a.markDone(copyKey)
					})
					edit := iconButton(iconEditCard, 16, p.text, T("Edit lyric card")).Tooltip(T("Edit lyric card")).OnClick(func() { a.shareSavedLyrics([]*savedLyric{l}) })
					a.cardHint(edit, T("Edit lyric card"), func() *shareDraft { return a.savedLyricsDraft([]*savedLyric{l}) })
					iconButton(iconHeartFill, 15, p.accent, T("Unsave this line")).Tooltip(T("Only this saved line. No undo; you can save it again.")).OnClick(func() { a.toggleSavedLyric(l) })
				})
			}
			for i, lines := range groups {
				l := lines[0]
				if mode == 3 && (i == 0 || l.Track.ArtistNames() != groups[i-1][0].Track.ArtistNames()) {
					ui.Text(l.Track.ArtistNames()).Style(s.FontSize(17), s.FontWeight(600), s.Margin(14, 0, 6, 0), s.TextColor(p.text))
				} else if i > 0 && (len(lines) > 1 || len(groups[i-1]) > 1) {
					ui.Box().Style(s.Height(1), s.MarginY(6), s.Background(p.hairline))
				}
				if len(lines) == 1 {
					lineRow(l, true)
					continue
				}
				a.lyricSongPanel(lines, open[l.songKey()], lineRow)
			}
		})
	})
}

func (a *app) lyricSongPanel(lines []*savedLyric, open *ui.Signal[bool], row func(*savedLyric, bool)) {
	p, tr := a.pal, &lines[0].Track
	count := Tf("%d lines", len(lines))
	ui.Column().Key([2]string{tr.ID, tr.PlaybackID}).Children(func() {
		panel := ui.CollapsibleBase(open)
		panel.Trigger.Label(tr.Name+" · "+count).Style(s.Align(s.Center), s.Gap(8), s.Padding(8, 6), s.Radius(10), s.Hover(s.Background(p.hover))).Children(func() {
			ui.Icon(func() *ui.SVG {
				if open.Get() {
					return iconDown
				}
				return iconForward
			}).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
			a.cover(tr.Album.ImageURL, 120, 48, 7)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3), s.MarginLeft(4)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Text(tr.Name).Style(s.MinWidth(0), s.Shrink(1), s.FontSize(17), s.FontWeight(600), s.SingleLine(true), s.TextColor(p.text)).TooltipTruncated()
					ui.Text(count).Style(s.FontSize(13), s.NoShrink(true), s.TextColor(p.muted))
				})
				ui.Text(tr.ArtistNames()).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
			})
		})
		panel.Panel(func(body ui.Element) {
			body.Style(s.MarginLeft(60), s.Enter(s.Collapse(true)), s.Exit(s.Collapse(true)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut}}))
			for _, l := range lines {
				row(l, false)
			}
		})
	})
}

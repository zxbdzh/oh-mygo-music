package app

import (
	"cmp"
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
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.MarginBottom(16)).Children(func() {
			pageTitle(T("Saved lyrics")).Style(s.Grow(1), s.SingleLine(true))
			a.filterField(p, 34).Style(s.Width(210)).Children(func() { filterInput(p, query, T("Search saved lyrics"), nil, nil) })
		})
		labels := []string{T("All"), T("Last 7 days"), T("Song"), T("Artist")}
		ui.DynamicOn(func() float32 { return min(segmentWidth(labels), (a.pageWidth()-4)/4) }, func(width float32) {
			selected := tab.Peek()
			sizedSegments(&selected, tab.Set, &a.pageSwipe, width, labels).Style(s.AlignSelf(s.Start), s.MarginBottom(12))
		})
		ui.Dynamic(func() {
			a.pageRev.Get()
			ensureSignal(&a.book.rev).Get()
			changed.Get()
			if a.book.unreadable {
				a.empty(T("Could not open saved lyrics"))
				return
			}
			q := strings.ToLower(strings.TrimSpace(query.Get()))
			mode := tab.Get()
			var rows []*savedLyric
			cutoff := time.Now().AddDate(0, 0, -7)
			for _, l := range a.book.items {
				if l.Track.Source != a.id || l.Listener != a.listener() || mode == 1 && l.Saved.Before(cutoff) {
					continue
				}
				if q == "" || strings.Contains(strings.ToLower(l.Text+"\n"+l.Translation+"\n"+l.Track.Name+"\n"+l.Track.ArtistNames()), q) {
					rows = append(rows, l)
				}
			}
			// 搜索不清空同曲勾选，切换账号或取消收藏则移除失效项。
			picks = slices.DeleteFunc(picks, func(l *savedLyric) bool {
				return l.Track.Source != a.id || l.Listener != a.listener() || !slices.Contains(a.book.items, l)
			})
			if len(picks) > 0 {
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MarginBottom(8)).Children(func() {
					ui.Text(picks[0].Track.Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontWeight(600), s.TextColor(p.text))
					pillButton(nil, T("Cancel"), p.hover, p.text).OnClick(func() { picks = nil; bump(changed) })
					label := Tf("Make card (%d)", len(picks))
					pillButton(iconCopyImage, label, p.text, p.bg).Label(label).OnClick(func() { a.shareSavedLyrics(slices.Clone(picks)) })
				})
			}
			if len(rows) == 0 {
				if q != "" || mode == 1 {
					a.empty(T("No matching lyrics"))
				} else {
					a.empty(T("Hover over a lyric and click the heart to save it here."))
				}
				return
			}
			group := func(l *savedLyric) string {
				if mode == 2 {
					return l.Track.Name + " · " + l.Track.ArtistNames()
				}
				if mode == 3 {
					return l.Track.ArtistNames()
				}
				return ""
			}
			if mode >= 2 {
				slices.SortStableFunc(rows, func(x, y *savedLyric) int {
					if n := strings.Compare(group(x), group(y)); n != 0 {
						return n
					}
					if n := strings.Compare(x.Track.ID, y.Track.ID); n != 0 {
						return n
					}
					return cmp.Compare(x.At, y.At)
				})
			}
			for i, l := range rows {
				if mode >= 2 && (i == 0 || group(l) != group(rows[i-1])) {
					ui.Text(group(l)).Style(s.FontSize(17), s.FontWeight(600), s.Margin(14, 0, 6, 0), s.TextColor(p.text))
				}
				ui.Row().Key(l).Style(s.Gap(8), s.Padding(10, 6), s.Radius(10), s.Align(s.Center), s.Hover(s.Background(p.hover))).Children(func() {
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
					ui.ButtonBase().Style(s.Align(s.Center), s.Gap(12), s.Grow(1), s.MinWidth(0)).Label(play).Tooltip(play).OnClick(func() { a.replayLyric(l) }).Children(func() {
						a.cover(l.Track.Album.ImageURL, 100, 48, 7)
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							ui.Text(l.Text).Style(s.FontSize(16), s.FontWeight(600), s.TextColor(p.text))
							if l.Translation != "" {
								ui.Text(l.Translation).Style(s.FontSize(13), s.TextColor(p.muted))
							}
							ui.Text(l.Track.Name+" · "+l.Track.ArtistNames()).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
						})
						ui.Text(clock(l.At)).Style(s.TextColor(p.muted), s.FontSize(12))
					})
					copyKey := fmt.Sprintf("copy-saved-%p", l)
					a.doneIconButton(copyKey, iconCopy, 15, p.muted, T("Copy Lyrics")).Tooltip(T("Copy Lyrics")).OnClick(func() {
						if copyText(l.Text) != nil {
							a.say(T("Could not copy lyrics"))
							return
						}
						a.markDone(copyKey)
					})
					iconButton(iconCopyImage, 16, p.text, T("Edit lyric card")).Tooltip(T("Edit lyric card")).OnClick(func() { a.shareSavedLyrics([]*savedLyric{l}) })
					iconButton(iconHeartFill, 15, p.accent, T("Unsave this line")).Tooltip(T("Unsave this line")).OnClick(func() { a.toggleSavedLyric(l) })
				})
			}
		})
	})
}

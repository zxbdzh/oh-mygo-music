package app

import (
	"cmp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

func centerGroup(tr music.Track, mode int) string {
	if mode == 1 {
		return tr.ArtistNames()
	}
	if mode == 2 {
		return tr.Album.Name
	}
	return ""
}

func (a *app) lyricCenterPage() {
	if a.id == local.ID || isBooks(a.library) {
		a.centered(T("No matching songs"), nil)
		return
	}
	p, b := a.pal, &a.lyricBatch
	query, tab, group, page := ensureSignal(&b.query), ensureSignal(&b.tab), ensureSignal(&b.group), ensureSignal(&b.page)
	labels := []string{T("All"), T("Not linked"), T("Linked"), T("Needs review")}
	groups := []string{T("Song"), T("Artist"), T("Album")}
	a.scrollPage(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.MarginBottom(12)).Children(func() {
			pageTitle(T("Lyrics manager")).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			a.filterField(p, 34).Style(s.Width(212)).Children(func() { filterInput(p, query, T("Song, artist or album"), func() { page.Set(0) }, nil) })
		})
		ui.Text(T("Recently played, liked songs, loaded playlists and saved lyrics from this source.")).Style(s.FontSize(12), s.TextColor(p.muted), s.MarginBottom(12))
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MarginBottom(12)).Children(func() {
			ui.DynamicOn(func() float32 { return min(segmentWidth(labels), (a.pageWidth()-132)/4) }, func(w float32) {
				selected := tab.Peek()
				sizedSegments(&selected, func(n int) { tab.Set(n); page.Set(0) }, &a.pageSwipe, w, labels)
			})
			ui.Spacer()
			ui.DynamicOn(group.Get, func(mode int) {
				pillButton(iconDown, groups[mode], p.subtle, p.text).Label(T("Group by")).Key("group").PopoverMenuButton(func(menu *ui.Menu) {
					for i, name := range groups {
						menu.Item(name).Radio(mode == i).OnClick(func() { group.Set(i); page.Set(0) })
					}
				})
			})
		})
		tracks := ui.NewMemoFunc(func() []music.Track {
			a.pageRev.Get()
			ensureSignal(&a.book.rev).Get()
			ensureSignal(&a.likesRev).Get()
			rows := a.centerTracks()
			mode := group.Get()
			if mode != 0 {
				slices.SortStableFunc(rows, func(x, y music.Track) int { return cmp.Compare(centerGroup(x, mode), centerGroup(y, mode)) })
			}
			return rows
		}, nil)
		ui.Dynamic(func() {
			ensureSignal(&b.rev).Get()
			words := strings.Fields(strings.ToLower(query.Get()))
			mode, filter := group.Get(), tab.Get()
			var rows []music.Track
			for _, tr := range tracks.Get() {
				if !trackMatches(words, &tr) {
					continue
				}
				if filter != 0 {
					_, pending := a.lyricStatus(tr)
					linked := a.betterLyricsOverrides.Has(a.betterLyricsSongKey(tr)) || a.settings.LyricBindings[a.library.bindingKey(tr.ID)] != ""
					if filter == 1 && !pending || filter == 2 && !linked || filter == 3 && (linked || pending && b.results[tr.ID] == "") {
						continue
					}
				}
				rows = append(rows, tr)
			}
			last := max(0, (len(rows)-1)/lyricPageSize)
			n := min(page.Get(), last)
			start := n * lyricPageSize
			visible := rows[start:min(start+lyricPageSize, len(rows))]
			count := 0
			for _, tr := range visible {
				if _, ok := a.lyricStatus(tr); ok {
					count++
				}
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MarginBottom(8)).Children(func() {
				if last > 0 {
					iconButton(iconBack, 15, p.text, T("Previous page")).Disabled(n == 0).OnClick(func() { page.Set(n - 1) })
					ui.Textf("%d / %d", n+1, last+1).Style(s.FontSize(12), s.TextColor(p.muted))
					iconButton(iconForward, 15, p.text, T("Next page")).Disabled(n >= last).OnClick(func() { page.Set(n + 1) })
				}
				status := Tf("%d songs", len(rows))
				if b.total > 0 {
					status = Tf("Checked %d/%d · Linked %d", b.done, b.total, b.matched)
				}
				ui.Text(status).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(13), s.TextColor(p.muted))
				if b.cancel != nil {
					actionButton(T("Stop")).Label(T("Stop")).OnClick(b.stop)
				} else {
					title := Tf("Link this page (%d)", count)
					pillButton(nil, title, p.accent, p.onAccent).Key("batch").Label(title).Disabled(count == 0 || !a.settings.AutoMatchLyrics).OnClick(func() { a.startLyricBatch(visible) })
				}
			})
			hint := T("Send titles and artists to AMLL. Only online IDs are saved.")
			if !a.settings.AutoMatchLyrics {
				hint = T("Enable automatic lyric matching in Settings to link songs.")
			}
			if b.message != "" {
				hint = b.message
			}
			ui.Text(hint).Style(s.FontSize(12), s.TextColor(p.muted), s.MarginBottom(10))
			if len(rows) == 0 {
				a.empty(T("No matching songs"))
				return
			}
			for i, tr := range visible {
				if mode != 0 && (i == 0 || centerGroup(visible[i-1], mode) != centerGroup(tr, mode)) {
					name := centerGroup(tr, mode)
					if name == "" {
						name = T("Missing metadata")
					}
					ui.Text(name).Style(s.FontSize(14), s.FontWeight(650), s.SingleLine(true), s.Margin(10, 0, 5, 0))
				}
				a.lyricCenterRow(tr)
			}
		})
	})
}

func (a *app) lyricCenterRow(tr music.Track) {
	p := a.pal
	label, _ := a.lyricStatus(tr)
	ui.Row().Key(tr.ID).Style(s.Height(54), s.Padding(0, 6), s.Align(s.Center), s.Gap(10), s.Radius(7), s.Hover(s.Background(p.hover))).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(tr.Name).Style(s.FontSize(14), s.FontWeight(600), s.SingleLine(true)).TooltipTruncated()
			info := tr.ArtistNames()
			if tr.Album.Name != "" {
				info += " · " + tr.Album.Name
			}
			ui.Text(info).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
		})
		ui.Text(label).Style(s.FontSize(12), s.TextColor(p.muted))
		if a.settings.LyricBindings[a.library.bindingKey(tr.ID)] != "" && !a.betterLyricsOverrides.Has(a.betterLyricsSongKey(tr)) {
			actionButton(T("Unlink")).Key("unlink").Label(Tf("Unlink: %s", tr.Name)).OnClick(func() { a.setLyricBinding(tr, "") })
		}
		actionButton(T("Change Lyrics")).Key("edit").Label(Tf("Change lyrics: %s", tr.Name)).OnClick(func() { a.beginLyricMatch(&tr, a.library) })
	})
}

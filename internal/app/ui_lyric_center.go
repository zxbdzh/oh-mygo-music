package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/local"
	"mygo-music/internal/lyrics"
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
	labels := []string{T("All"), T("Linked"), T("Pending match"), T("Needs review")}
	groups := []string{T("Song"), T("Artist"), T("Album")}
	a.scrollPage(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.MarginBottom(12)).Children(func() {
			toolPageTitle(T("Lyrics manager")).Style(s.FontSize(24), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(T("Recently played, liked songs, loaded playlists and saved lyrics from this source."))
			ui.DynamicOn(group.Get, func(mode int) {
				pillButton(iconDown, groups[mode], p.subtle, p.text).Label(T("Group by")).Key("group").Style(s.Height(30), s.Padding(0, 10)).PopoverMenuButton(func(menu *ui.Menu) {
					for i, name := range groups {
						menu.Item(name).Radio(mode == i).OnClick(func() { group.Set(i); page.Set(0) })
					}
				})
			})
			ui.DynamicOn(a.pageRev.Get, func(int) { a.trackSelectButton() })
			a.filterField(p, 34).Style(s.Width(212)).Children(func() { filterInput(p, query, T("Song, artist or album"), func() { page.Set(0) }, nil) })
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
			a.ps.lyricsRev.Get()
			words := strings.Fields(strings.ToLower(query.Get()))
			mode, filter := group.Get(), tab.Get()
			var rows []music.Track
			var counts [4]int
			for _, tr := range tracks.Get() {
				if !trackMatches(words, &tr) {
					continue
				}
				category := a.lyricStatus(tr).category
				counts[0]++
				counts[category]++
				if filter == 0 || filter == category {
					rows = append(rows, tr)
				}
			}
			last := max(0, (len(rows)-1)/lyricPageSize)
			n := min(page.Get(), last)
			start := n * lyricPageSize
			visible := rows[start:min(start+lyricPageSize, len(rows))]
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MarginBottom(6)).Children(func() {
				titles := make([]string, len(labels))
				for i, name := range labels {
					titles[i] = fmt.Sprintf("%s  %d", name, counts[i])
				}
				selected := filter
				sizedSegments(&selected, func(i int) { tab.Set(i); page.Set(0) }, &a.pageSwipe, min(segmentWidth(titles), max(40, (a.pageWidth()-184)/4)), titles)
				ui.Spacer()
				a.lyricBatchButton(visible)
			})
			if a.trackSelectActive() || last > 0 || b.total > 0 {
				a.lyricCenterToolbar(visible, n, last)
			}
			hint := b.message
			if !a.settings.AutoMatchLyrics {
				hint = T("Enable automatic lyric matching in Settings to link songs.")
			}
			if hint != "" {
				ui.Text(hint).Style(s.FontSize(12), s.TextColor(p.muted), s.MarginBottom(8))
			}
			if len(rows) == 0 {
				a.empty(T("No matching songs"))
				return
			}
			ui.Row().Style(s.Padding(6, 8), s.Gap(12), s.Align(s.Center), s.FontSize(12), s.TextColor(p.muted)).Children(func() {
				ui.Text(T("Song")).Style(s.Grow(1))
				ui.Text(T("Lyrics source")).Style(s.Width(112))
				ui.Text(T("Lyric details")).Style(s.Width(160))
				ui.Box().Style(s.Width(32))
			})
			ui.Box().Style(s.Height(1), s.Background(p.hairline))
			for i, tr := range visible {
				if mode != 0 && (i == 0 || centerGroup(visible[i-1], mode) != centerGroup(tr, mode)) {
					name := centerGroup(tr, mode)
					if name == "" {
						name = T("Missing metadata")
					}
					ui.Text(name).Style(s.FontSize(17), s.FontWeight(700), s.SingleLine(true), s.Margin(14, 8, 5, 8)).TooltipTruncated()
				}
				a.lyricCenterRow(tr)
			}
		})
	})
}

func (a *app) lyricBatchButton(visible []music.Track) {
	p, b := a.pal, &a.lyricBatch
	selecting := a.trackSelectActive()
	targets := visible
	if selecting {
		targets = a.selectedTracks(visible)
	}
	count := 0
	for _, tr := range targets {
		if a.lyricStatus(tr).pending {
			count++
		}
	}
	if b.cancel != nil {
		actionButton(T("Stop")).Label(T("Stop")).OnClick(b.stop)
		return
	}
	title := Tf("Link this page (%d)", count)
	if selecting {
		title = Tf("Link selected (%d)", count)
	}
	pillButton(nil, title, p.accent, p.onAccent).Key("batch").Label(title).Style(s.Height(32)).Tooltip(T("Send titles and artists to AMLL. Only online IDs are saved.")).Disabled(count == 0 || !a.settings.AutoMatchLyrics).OnClick(func() { a.startLyricBatch(targets) })
}

func (a *app) lyricCenterToolbar(visible []music.Track, n, last int) {
	p, b := a.pal, &a.lyricBatch
	ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MarginBottom(6), s.Wrap(true)).Children(func() {
		if a.trackSelectActive() {
			targets := a.selectedTracks(visible)
			all := len(visible) > 0 && len(targets) == len(visible)
			label := T("Select All")
			if all {
				label = T("Clear Selection")
			}
			ui.ButtonBase().Role(ui.RoleCheckBox).Checked(all).Label(label).Tooltip(label).Style(s.Padding(8)).OnClick(func() { a.setTracksSelected(visible, !all) }).Children(func() { a.trackSelectionMark(all) })
			ui.Text(Tf("%d selected", len(targets))).Style(s.FontSize(13), s.FontWeight(600))
		}
		if last > 0 {
			iconButton(iconBack, 15, p.text, T("Previous page")).Disabled(n == 0).OnClick(func() { b.page.Set(n - 1) })
			ui.Textf("%d / %d", n+1, last+1).Style(s.FontSize(12), s.TextColor(p.muted))
			iconButton(iconForward, 15, p.text, T("Next page")).Disabled(n >= last).OnClick(func() { b.page.Set(n + 1) })
		}
		ui.Spacer()
		if b.total > 0 {
			ui.Text(Tf("Checked %d/%d · Linked %d", b.done, b.total, b.matched)).Style(s.FontSize(12), s.TextColor(p.muted))
		}
	})
}

func (f lyricFeatures) label() string {
	var parts []string
	if f.words {
		parts = append(parts, T("Word timing"))
	} else if f.timed {
		parts = append(parts, T("Line timing"))
	}
	if f.translation {
		parts = append(parts, T("Translation"))
	}
	if f.roman {
		parts = append(parts, T("Romanization"))
	}
	if len(parts) == 0 {
		return "—"
	}
	return strings.Join(parts, " · ")
}

func (a *app) lyricCenterRow(tr music.Track) {
	p := a.pal
	label := a.lyricStatus(tr).label
	key := a.betterLyricsSongKey(tr)
	features := a.lyricBatch.features[tr.ID]
	if raw := a.betterLyricsOverrides.Get(key); raw != nil {
		features = inspectLyricFeatures(lyrics.FromSource(raw))
		if raw.Provider != "" {
			label = raw.Provider
		}
	} else if current := a.pl.Current(); current != nil && a.betterLyricsSongKey(*current) == key {
		if lines, _ := a.pl.Lyrics(); len(lines) > 0 {
			features = inspectLyricFeatures(lines)
			if raw, _ := a.pl.LyricsSource(); raw != nil && raw.Provider != "" {
				label = raw.Provider
			}
		}
	}
	selecting, selected := a.trackSelectActive(), a.isTrackSelected(&tr)
	open := func() { a.beginLyricMatch(&tr, a.library) }
	name := Tf("Change lyrics: %s", tr.Name)
	if selecting {
		name = Tf("Select song: %s", tr.Name)
	}
	hot := ui.NewSignal(false)
	row := ui.Row().Key(tr.ID).Style(s.Height(54), s.Padding(0, 8), s.Align(s.Center), s.Gap(12), s.Radius(8), s.Hover(s.Background(p.hover)), s.Background(func() s.Color {
		if ensureSignal(&a.lyricMatchOpen).Get() && a.lyricMatch != nil && a.lyricMatch.center == a.library && a.lyricMatch.key == key {
			return p.selectedTint()
		}
		return s.Transparent
	})).OnHover(hot.Set)
	if selected {
		row.Style(s.Background(p.selectedTint()))
	}
	row.Children(func() {
		body := ui.ButtonBase().Label(name).Style(s.Grow(1), s.MinWidth(0), s.Height(54), s.Gap(12), s.Align(s.Center))
		if selecting {
			body.Role(ui.RoleCheckBox).Checked(selected).OnClick(func() { a.toggleTrackSelected(&tr) })
		} else {
			body.OnClick(open)
		}
		body.Children(func() {
			if selecting {
				a.trackSelectionMark(selected)
			}
			a.cover(tr.Album.ImageURL, 96, 40, 6).Style(s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(tr.Name).Style(s.FontSize(14), s.FontWeight(600), s.SingleLine(true)).TooltipTruncated()
				info := tr.ArtistNames()
				if tr.Album.Name != "" {
					info = strings.Trim(tr.ArtistNames()+" · "+tr.Album.Name, " ·")
				}
				ui.Text(info).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
			})
			ui.Text(label).Style(s.Width(112), s.FontSize(13), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
			ui.Text(features.label()).Style(s.Width(160), s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
		})
		if selecting {
			ui.Box().Style(s.Width(32))
			return
		}
		menu := func(m *ui.Menu) {
			m.Item(T("Change Lyrics")).OnClick(open)
			if a.settings.LyricBindings[a.library.bindingKey(tr.ID)] != "" && !a.betterLyricsOverrides.Has(key) {
				m.Item(T("Unlink")).OnClick(func() { a.setLyricBinding(tr, "") })
			}
		}
		body.ContextMenu(menu)
		iconButton(iconMore, 16, p.muted, Tf("More: %s", tr.Name)).Key("options").Style(s.Opacity(func() float32 {
			if hot.Get() || row.FocusWithin() {
				return 1
			}
			return .45
		})).PopoverMenuButton(menu)
	})
}

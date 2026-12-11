package app

import (
	"slices"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/mozillazg/go-pinyin"

	"mygo-music/internal/music"
)

// 歌单搜索与歌单内搜索都接受拼音：名字转成无声调全拼和首字母串，输入任意
// 一段都能匹配，「hcj」「hongchenkezhan」都能搜到「红尘客栈」。转换结果按
// 名字缓存。
var pinyinIndexes sync.Map // map[string][2]string

func pinyinIndex(name string) (full, initials string) {
	if v, ok := pinyinIndexes.Load(name); ok {
		p := v.([2]string)
		return p[0], p[1]
	}
	var fullBuilder, initialsBuilder strings.Builder
	for _, syllable := range pinyin.LazyPinyin(name, pinyin.NewArgs()) {
		fullBuilder.WriteString(syllable)
		if r := []rune(syllable); len(r) > 0 {
			initialsBuilder.WriteRune(r[0])
		}
	}
	p := [2]string{strings.ToLower(fullBuilder.String()), strings.ToLower(initialsBuilder.String())}
	pinyinIndexes.Store(name, p)
	return p[0], p[1]
}

// pinyinContains reports whether word is part of text's pinyin, run together
// or by initials.
func pinyinContains(text, word string) bool {
	full, initials := pinyinIndex(text)
	return strings.Contains(full, word) || strings.Contains(initials, word)
}

func playlistMatch(query, name string) bool {
	if settingsMatch(query, name) {
		return true
	}
	q := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(query), " ", ""))
	if q == "" {
		return true
	}
	return pinyinContains(name, q)
}

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// playlistPickState is the dialog that puts songs in one of the listener's
// playlists: searchable for a long list, which a submenu overflowed, and
// saying which playlists the songs are already in.
type playlistPickState struct {
	open   bool
	lib    *library
	tracks []music.Track
	pid    string // the playlist the songs are listed in, if any
	query  string
	box    ui.Handle
}

// openPlaylistPick asks which playlist to put tracks in.
func (a *app) openPlaylistPick(lib *library, pid string, tracks ...music.Track) {
	if lib == nil || len(tracks) == 0 || !lib.can("addToPlaylist") {
		return
	}
	a.playlistPick = playlistPickState{open: true, lib: lib, pid: pid, tracks: slices.Clone(tracks)}
}

// playlistPickChoices are the playlists the dialog offers for query: the listener's
// own, without the fixed ones a source keeps itself, matching by name or pinyin.
func playlistPickChoices(lib *library, query string) []music.Playlist {
	var choices []music.Playlist
	for _, pl := range lib.mine {
		if pl.Fixed {
			continue
		}
		if query != "" && !playlistMatch(query, pl.Name) {
			continue
		}
		choices = append(choices, pl)
	}
	return choices
}

// playlistHasTracks reports whether pl is known to hold all of tracks. Only a
// playlist loaded in this session knows: the source has no query for it, so
// playlists not visited yet show no mark rather than a wrong one.
func playlistHasTracks(lib *library, pl music.Playlist, tracks []music.Track) bool {
	loaded := lib.playlists[pl.ID]
	if loaded == nil || len(tracks) == 0 {
		return false
	}
	for _, tr := range tracks {
		if !slices.ContainsFunc(loaded.Tracks, func(t music.Track) bool { return t.ID == tr.ID }) {
			return false
		}
	}
	return true
}

func (a *app) playlistPickView() {
	c := ui.Current()
	d := &a.playlistPick
	if !d.open {
		return
	}
	lib := d.lib
	if lib == nil || !a.pluginEnabled(lib) {
		d.open = false // 来源被停用或移除后，不再往它写
		return
	}
	p := a.pal
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep d.open in a *ui.Signal and pass it
	ui.DialogBase(&d.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		sz := c.Size().Get()
		w, h := sz.Width, sz.Height
		// 深色下内容底与遮罩几乎同色，用侧栏底色把面板托起来。
		surface := p.bg
		if p.dark {
			surface = p.sidebar
		}
		panel.Style(s.Width(min(520, max(1, w-40)))).Padding(18).Gap(12).Radius(18).
			Background(surface).Border(1, p.hairline).Shadow(0, 24, 60, -12, s.RGBA(0, 0, 0, 0.4))
		ui.Row().Key("title").Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(T("Add to Playlist")).Style(s.FontSize(16), s.FontWeight(700), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			iconButton(iconX, 16, p.muted, T("Close")).Key("close").OnClick(func() { d.open = false })
		})
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.query in a *ui.Signal and pass it
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		ui.TextInput(&d.query).Placeholder(T("Search Playlists")).Key("search").Bind(&d.box).
			Label(T("Search Playlists")).Style(s.FontSize(13))
		query := strings.ToLower(strings.TrimSpace(d.query))
		shown := 0
		// TODO(mygo 1.0): .Height(float32(min(520, max(220, h-240)))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Key("playlists").Style(s.Height(float32(min(520, max(220, h-240))))).Children(func() {
			if lib.can("createPlaylist") && lib == a.library && len(d.tracks) == 1 &&
				(query == "" || playlistMatch(query, T("New Playlist…"))) {
				shown++
				if a.playlistPickRow(p, "new", iconPlus, "", T("New Playlist…"), "", false) {
					tr := d.tracks[0]
					d.open = false
					a.newPlaylist(&tr)
				}
			}
			for _, pl := range playlistPickChoices(lib, query) {
				shown++
				added := pl.ID == d.pid || playlistHasTracks(lib, pl, d.tracks)
				note := ""
				if pl.TrackCount > 0 {
					note = Tf("%d songs", pl.TrackCount)
				}
				if a.playlistPickRow(p, pl.ID, iconPlaylist, pl.ImageURL, pl.Name, note, added) {
					pid := pl.ID
					tracks := slices.Clone(d.tracks)
					d.open = false
					if len(tracks) == 1 {
						a.addTo(lib, pid, &tracks[0])
					} else {
						a.batchPlaylistTracks(lib, pid, tracks, false)
					}
				}
			}
			if shown == 0 {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("No playlists match")).Style(s.FontSize(13), s.TextColor(p.muted), s.Padding(8, 10))
			}
		})
	}).Key("playlist-pick")

}

// playlistPickRow draws one choice of the dialog; it reports a click on one
// the songs aren't in yet. A playlist shows its cover, the row taller for it.
func (a *app) playlistPickRow(p palette, key string, glyph *ui.SVG, imageURL, label, note string, added bool) bool {
	b := ui.ButtonBase().Key("pick-"+key).Style(s.Height(56), s.Radius(10), s.Padding(0, 12, 0, 12), s.Gap(12), s.Align(s.Center), s.Justify(s.Start)).FocusRing(false).Label(label).Disabled(added)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() && !added {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Style(s.Background(p.hover))
	}
	color := p.muted
	b.Children(func() {
		if imageURL != "" {
			a.cover(imageURL, 96, 40, 8).Style(s.NoShrink(true))
		} else {
			// TODO(mygo 1.0): .Background(p.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(40), s.Height(40), s.Radius(8), s.Background(p.hover), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(glyph).Style(s.Width(16), s.Height(16), s.TextColor(color))
			})
		}
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(label).Style(s.FontSize(13.5), s.FontWeight(500), s.SingleLine(true))
			if note != "" {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(note).Style(s.FontSize(11), s.TextColor(p.muted), s.SingleLine(true))
			}
		})
		if added {
			// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(p.accent))
			// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Added")).Style(s.FontSize(11.5), s.TextColor(p.accent))
		}
	})
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	return !added && b.Clicked()
}

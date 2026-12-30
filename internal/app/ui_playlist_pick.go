package app

import (
	"context"
	"slices"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/mozillazg/go-pinyin"

	"mygo-music/internal/ai"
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
	if strings.Contains(strings.ToLower(name), query) {
		return true
	}
	q := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(query), " ", ""))
	if q == "" {
		return true
	}
	return pinyinContains(name, q)
}

// playlistPickState is the dialog that puts songs in one of the listener's
// playlists: searchable for a long list, which a submenu overflowed, and
// saying which playlists the songs are already in.
type playlistPickState struct {
	open      *ui.Signal[bool]
	lib       *library
	tracks    []music.Track
	pid       string // the playlist the songs are listed in, if any
	query     string
	box       ui.Element
	offer     *collectionOffer
	groupName string
	valid     func() bool
	epoch     uint64
	listener  string
	// ai 记录本次弹窗是否请求过 AI 分类及那次请求，结果只认自己的。
	ai        bool
	aiRequest context.Context
}

// openPlaylistPick asks which playlist to put tracks in.
func (a *app) openPlaylistPick(lib *library, pid string, tracks ...music.Track) {
	if lib == nil || len(tracks) == 0 || !lib.can("addToPlaylist") {
		return
	}
	open := ensureSignal(&a.playlistPick.open)
	a.playlistPick = playlistPickState{open: open, lib: lib, epoch: lib.pageEpoch, listener: lib.listener(), pid: pid, tracks: slices.Clone(tracks)}
	open.Set(true)
	if len(tracks) == 1 && lib.can("playlist") && a.playlistPick.current(a) {
		lib.indexWanted = true
		if !lib.mineLoaded && len(lib.mine) == 0 {
			a.loadMine(lib)
		} else {
			a.syncPlaylistIndex(lib)
		}
	}
}

func (a *app) rememberPlaylistAdd(lib *library, id string) {
	key := lib.id + "\x00" + lib.listener()
	if a.settings.RecentPlaylistAdds == nil {
		a.settings.RecentPlaylistAdds = make(map[string][]string)
	}
	recent := []string{id}
	for _, old := range a.settings.RecentPlaylistAdds[key] {
		if old != id && len(recent) < 3 {
			recent = append(recent, old)
		}
	}
	a.settings.RecentPlaylistAdds[key] = recent
	if err := a.settings.save(); err != nil {
		a.say(T("Could not save display preferences"))
	}
}

// 从可写列表中提取最近项，已删除或失去权限的歌单不能被历史重新带回。
func (a *app) playlistTargets(lib *library, query string) ([]music.Playlist, int) {
	choices := playlistPickChoices(lib, query)
	n := 0
	if query == "" {
		for _, id := range a.settings.RecentPlaylistAdds[lib.id+"\x00"+lib.listener()] {
			if i := slices.IndexFunc(choices[n:], func(p music.Playlist) bool { return p.ID == id }); i >= 0 {
				pl := choices[n+i]
				copy(choices[n+1:n+i+1], choices[n:n+i])
				choices[n] = pl
				n++
			}
		}
	}
	return choices, n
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
		pl = *lib.playlistDisplay(&pl)
		pl.TrackCount = lib.playlistCount(&pl)
		choices = append(choices, pl)
	}
	return choices
}

func (d playlistPickState) current(a *app) bool {
	return a.libraryCurrent(d.lib, d.epoch) && d.lib.listener() == d.listener && !d.lib.signedOut()
}

// 只信同音源的曲目和本账号已核实的添加；未加载不代表没有加入。
func playlistHasTracks(lib *library, pl music.Playlist, tracks []music.Track) bool {
	loaded := lib.playlists[pl.ID]
	row := lib.membership(pl.ID)
	for _, tr := range tracks {
		if tr.Source != "" && tr.Source != lib.id {
			return false
		}
		if lib.plMembers[pl.ID][tr.ID] {
			continue
		}
		if row != nil {
			// 新检查结果优先于可能已过时的详情；未读完不推断后续页。
			if !row.IDs[tr.ID] {
				return false
			}
			continue
		}
		if loaded == nil || !slices.ContainsFunc(loaded.Tracks, func(t music.Track) bool { return t.ID == tr.ID && (t.Source == "" || t.Source == lib.id) }) {
			return false
		}
	}
	return len(tracks) > 0
}

func (a *app) playlistPickView() {
	c := ui.Current()
	d := &a.playlistPick
	lib := d.lib
	// 来源停用时关掉原弹窗，不能将已选择的曲目提交给其他来源。
	ui.Watch(func() bool {
		a.settingsRev.Get()
		a.pageRev.Get()
		return lib != nil && a.pluginEnabled(lib) && d.current(a)
	}, func(enabled, _ bool) {
		if !enabled {
			d.open.Set(false)
		}
	})
	if lib == nil {
		return
	}
	p := a.pal
	a.dialog(ensureSignal(&d.open), func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		// 深色下内容底与遮罩几乎同色，用侧栏底色把面板托起来。
		surface := p.bg
		if p.dark {
			surface = p.sidebar
		}
		panel.Style(s.Width(func() float32 { return min(520, max(1, c.Size().Get().Width-40)) }), s.Padding(18), s.Gap(12), s.Radius(18),
			s.Background(surface), s.BorderWidth(1), s.BorderColor(p.hairline), s.Shadow(s.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: s.RGBA(0, 0, 0, 0.4)}))
		ui.Row().Key("title").Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(T("Add to Playlist")).Style(s.FontSize(16), s.FontWeight(700), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
			// AI 只给单曲分类；建议直接排进下面的列表，不另开弹窗。
			if len(d.tracks) == 1 && a.settings.AIEnabled && a.settings.aiReady(a.settings.AICollectionModel) && lib.can("addToPlaylist") && !lib.signedOut() {
				ui.Dynamic(func() {
					a.aiRev.Get()
					aiState := &a.aiSuggestion
					busy := d.ai && aiState.request == d.aiRequest && aiState.busy
					label := T("AI Classify")
					if busy {
						label = aiStageStatus(aiState.stage)
					}
					capsuleButton(iconSparkles, label, p.hover, p.text).Key("ai-classify").Disabled(busy).OnClick(func() {
						if !d.current(a) {
							return
						}
						tr := d.tracks[0]
						if ctx := a.startAISuggestion(&tr, false); ctx != nil {
							d.aiRequest, d.ai = ctx, true
						}
					})
				})
			}
			if len(d.tracks) == 1 && lib.can("playlist") {
				ui.Dynamic(func() {
					a.pageRev.Get()
					lib.membersRev.Get()
					idx := lib.locations
					checking := idx != nil && (idx.loading || idx.busy)
					label := T("Refresh playlist locations")
					paused := a.scanPaused(lib, scanPlaylists)
					if checking {
						label = T("Checking playlists…")
					} else if paused {
						label = T("Continue")
					} else if idx != nil && len(idx.failed) > 0 {
						label = Tf("Retry %d playlists", len(idx.failed))
					}
					capsuleButton(nil, label, p.hover, p.text).Key("check-playlists").Label(label).Disabled(checking).OnClick(func() {
						if !d.current(a) {
							return
						}
						if len(lib.mine) == 0 {
							a.loadMine(lib)
						} else if paused {
							a.setScanPaused(lib, scanPlaylists, false)
						} else {
							lib.scans[scanPlaylists].retried = false
							a.checkPlaylistIndex(lib, idx == nil || len(idx.failed) == 0)
						}
					})
				})
			}
			iconButton(iconX, 16, p.muted, T("Close")).Key("close").OnClick(func() { ensureSignal(&d.open).Set(false) })
		})
		input := ui.NewSignal(d.query)
		a.filterField(p, 34).Children(func() {
			filterInput(p, input, T("Search Playlists"), func() { d.query = input.Peek() }, nil).Key("search").Ref(&d.box)
		})
		ui.Dynamic(func() {
			a.pageRev.Get()
			lib.membersRev.Get()
			a.aiRev.Get()
			query := strings.ToLower(strings.TrimSpace(input.Get()))
			shown := 0
			ui.ScrollView().Key("playlists").Style(s.Height(func() float32 {
				// 行高 56：高度取整行数，最后一行才不会被切成半截。
				return max(56, float32(int(min(520, max(1, c.Size().Get().Height-240))/56))*56)
			})).Children(func() {
				if lib.can("createPlaylist") && lib == a.library && (len(d.tracks) == 1 || d.groupName != "") &&
					(query == "" || playlistMatch(query, T("New Playlist…"))) {
					shown++
					a.playlistPickRow(p, "new", iconPlus, "", T("New Playlist…"), "", false).OnClick(func() {
						if !d.current(a) || d.valid != nil && !d.valid() || d.offer != nil && !d.offer.valid() {
							return
						}
						tr := d.tracks[0]
						ensureSignal(&d.open).Set(false)
						a.newPlaylist(&tr)
						a.naming.offer = d.offer
						if d.groupName != "" {
							a.naming.name, a.naming.valid = d.groupName, d.valid
							a.naming.add, a.naming.batch = nil, d.tracks
						}
					})
				}
				choices, recent := a.playlistTargets(lib, query)
				// 点击逻辑只有一份：AI 建议和普通歌单都走同一处确认与写入。
				pickRow := func(pl music.Playlist, note string, added bool) {
					shown++
					row := a.playlistPickRow(p, pl.ID, iconPlaylist, pl.ImageURL, pl.Name, note, added).OnClick(func() {
						if !d.current(a) || !writableTarget(lib, pl.ID) || playlistHasTracks(lib, pl, d.tracks) || d.valid != nil && (!d.valid() || a.editable(pl.ID) == nil) {
							d.open.Set(false)
							a.say(T("The playlist changed. Open it again."))
							return
						}
						pid := pl.ID
						tracks := slices.Clone(d.tracks)
						ensureSignal(&d.open).Set(false)
						if len(tracks) == 1 {
							if d.offer != nil && !d.offer.canChoose(pid) {
								return
							}
							a.pickCheckedPlaylist(*d, pid)
						} else {
							a.batchPlaylistTracks(lib, pid, tracks, false)
						}
					})
					a.membershipHint(row, lib, pl, d.tracks)
				}
				suggested := map[string]bool{}
				if aiState := &a.aiSuggestion; d.ai && aiState.request == d.aiRequest && !aiState.busy {
					if aiState.failed {
						ui.Text(T("Couldn't guess a playlist. Choose one yourself.")).Style(s.Padding(8, 12, 4, 12), s.FontSize(13), s.TextColor(p.muted))
					} else {
						d.offer = aiState.offer
						if aiState.pick.PlaylistID != "" {
							ui.Text(T("AI suggestions")).Style(s.Padding(8, 12, 4, 12), s.FontSize(12), s.FontWeight(600), s.TextColor(p.muted))
							for _, pick := range append([]ai.Suggestion{aiState.pick}, aiState.pick.Alternatives...) {
								i := slices.IndexFunc(choices, func(pl music.Playlist) bool { return pl.ID == pick.PlaylistID })
								if i < 0 || suggested[choices[i].ID] {
									continue
								}
								pl := choices[i]
								suggested[pl.ID] = true
								note := strings.TrimSpace(pick.Reason)
								if note == "" {
									note = Tf("%d percent confident", int(pick.Confidence*100))
								}
								added := pl.ID == d.pid || playlistHasTracks(lib, pl, d.tracks) || d.offer != nil && (d.offer.added[pl.ID] || d.offer.pending[pl.ID])
								pickRow(pl, note, added)
							}
						}
					}
				}
				var groups [3][]music.Playlist
				for i, pl := range choices {
					group := 2
					if pl.ID == d.pid || playlistHasTracks(lib, pl, d.tracks) || d.offer != nil && (d.offer.added[pl.ID] || d.offer.pending[pl.ID]) {
						group = 0
					} else if i < recent {
						group = 1
					}
					groups[group] = append(groups[group], pl)
				}
				for group, lists := range groups {
					if len(lists) == 0 {
						continue
					}
					if group != 2 || len(groups[0])+len(groups[1]) > 0 {
						heading := []string{T("Already added"), T("Recently used"), T("Other playlists")}[group]
						ui.Text(heading).Style(s.Padding(8, 12, 4, 12), s.FontSize(12), s.FontWeight(600), s.TextColor(p.muted))
					}
					for _, pl := range lists {
						if suggested[pl.ID] {
							continue
						}
						note := ""
						if pl.TrackCount > 0 {
							note = Tf("%d songs", pl.TrackCount)
						}
						pickRow(pl, note, group == 0)
					}
				}
				if shown == 0 {
					ui.Text(T("No playlists match")).Style(s.FontSize(13), s.TextColor(p.muted), s.Padding(8, 10))
				}
			})
		})
	})

}

// playlistPickRow draws one choice of the dialog; it reports a click on one
// the songs aren't in yet. A playlist shows its cover, the row taller for it.
func (a *app) playlistPickRow(p palette, key string, glyph *ui.SVG, imageURL, label, note string, added bool) ui.Element {
	b := a.coverChoice(p, glyph, imageURL, label, note).Key("pick-" + key).FocusRing(false).Disabled(added)
	if added {
		b.Children(func() {
			ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(p.accent))
			ui.Text(T("Added")).Style(s.FontSize(11.5), s.TextColor(p.accent))
		})
	} else {
		b.Style(s.Hover(s.Background(p.hover)))
	}
	return b
}

func (a *app) coverChoice(p palette, glyph *ui.SVG, imageURL, label, note string) ui.Element {
	b := pressGlass(ui.ButtonBase(), 10).Style(s.Height(56), s.Radius(10), s.Padding(0, 12), s.Gap(12), s.Align(s.Center), s.Justify(s.Start)).Label(label)
	b.Children(func() {
		if imageURL != "" {
			a.cover(imageURL, 96, 40, 8).Style(s.NoShrink(true))
		} else {
			ui.Box().Style(s.Width(40), s.Height(40), s.Radius(8), s.Background(p.hover), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(glyph).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
			})
		}
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(label).Style(s.FontSize(13.5), s.FontWeight(500), s.SingleLine(true)).TooltipTruncated()
			if note != "" {
				ui.Text(note).Style(s.FontSize(11), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
			}
		})
	})
	return b
}

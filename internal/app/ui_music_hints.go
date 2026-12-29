package app

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

func hintLine(value string) {
	if value != "" {
		ui.Text(value).Style(s.FontSize(12), s.TextColor(darkPalette.muted), s.MaxLines(2))
	}
}

// 只读取同一资源已展示的评论，不切换正在编辑的歌曲，也不触发登录。
func (a *app) hintComments(lib *library, key hintKey) *commentState {
	if key.comment == "song" {
		if cs := &a.comments; cs.lib == lib && cs.id == key.id && cs.kind == "" {
			return cs
		}
	} else if d := a.resourceComments; d != nil && d.epoch == lib.pageEpoch {
		if cs := &d.comments; cs.lib == lib && cs.kind == key.comment && cs.id == key.id {
			return cs
		}
	}
	return nil
}

func (a *app) commentHint(button ui.Element, lib *library, kind, id string) {
	if lib == nil || id == "" || kind == "song" && !lib.can("comments") {
		return
	}
	hoverTip(a, button, T("Comments"), func(panel ui.Element) {
		cover := ""
		if kind == "song" {
			panel.Style(s.Y(-14))
			if tr := a.pl.Current(); tr != nil && tr.ID == id && a.trackLib(tr) == lib {
				cover = tr.Album.ImageURL
			}
		}
		a.catalogPreview(panel, lib, hintKey{comment: kind, id: id}, cover, func(h *catalogHint) {
			page := h.comments
			heading := T("Comments")
			if page != nil && (page.Total > 0 || !page.More) {
				heading = Tf("%s · %s", heading, i18n.Count(max(page.Total, len(page.Comments))))
			}
			ui.Text(heading).Style(s.FontSize(14), s.FontWeight(600))
			if page == nil {
				if h.ready != nil && h.ready.Peek() {
					hintLine(T("Couldn't load the comments"))
				}
				return
			}
			cs := commentState{list: page.Comments}
			top := cs.topComments()
			if len(top) == 0 && len(page.Comments) == 0 && !page.More {
				hintLine(T("No comments yet"))
			}
			// 没有获赞记录时只展示首屏留言，不给它们标热评。
			if len(top) == 0 {
				for i := range min(2, len(page.Comments)) {
					top = append(top, &page.Comments[i])
				}
			}
			for _, cm := range top[:min(2, len(top))] {
				ui.Column().Style(s.Gap(3)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(5), s.TextColor(darkPalette.muted)).Children(func() {
						ui.Text(cm.Author).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11), s.SingleLine(true))
						if cm.Likes > 0 {
							ui.Icon(iconHeart).Style(s.Width(12), s.Height(12))
							ui.Text(i18n.Count(cm.Likes)).Style(s.FontSize(11), s.NoShrink(true))
						}
					})
					ui.Text(strings.TrimSpace(cm.Text)).Style(s.FontSize(13), s.MaxLines(3))
				})
			}
		})
	})
}

// 入队顺序和原歌单位置是两回事。插播曲及重复项未能唯一匹配时不猜行号。
func (a *app) sourcePosition(tr *music.Track) string {
	src := a.playSource
	if src == nil || tr == nil || tr.ID == "" {
		return ""
	}
	lib := a.libOf(src.r.src)
	if lib == nil || tr.Source != "" && tr.Source != lib.id {
		return ""
	}
	var tracks []music.Track
	var total int
	switch src.r.page {
	case pagePlaylist:
		if p := lib.playlists[src.r.id]; p != nil {
			tracks, total = p.Tracks, p.TrackCount
		}
	case pageLiked:
		tracks, total = lib.likedList, lib.likedPaged.total
	case pageAlbum:
		if d := lib.albums[src.r.id]; d != nil && d.album != nil {
			tracks = d.album.Tracks
		}
	}
	row := -1
	for i := range tracks {
		if tracks[i].ID == tr.ID && (tracks[i].Source == "" || tracks[i].Source == lib.id) {
			if row >= 0 {
				return ""
			}
			row = i
		}
	}
	if row < 0 {
		return ""
	}
	return fmt.Sprintf("%d / %d", row+1, max(total, len(tracks)))
}

func (a *app) originHint(button ui.Element, title string) {
	hoverTip(a, button, title, func(panel ui.Element) {
		a.previewPanel(panel)
		panel.Style(s.MaxWidth(hintWidth(288)))
		ui.Dynamic(func() {
			a.ps.queueRev.Get()
			tr := a.ps.track.Get()
			src := a.playSource
			if src == nil || src.title == "" || tr == nil {
				ui.Text(title).Style(s.FontSize(13))
				return
			}
			ui.Text(Tf("Playing from %s", src.title)).Style(s.FontSize(14), s.FontWeight(600), s.MaxLines(2))
			if order, at := a.pl.PlayOrder(); at >= 0 && at < len(order) && a.pl.Inserted(a.pl.QueueEntryID(order[at])) {
				hintLine(T("Inserted"))
			} else if pos := a.sourcePosition(tr); pos != "" {
				hintLine(Tf("%s · %s", pos, tr.Name))
			}
			if lib := a.libOf(src.r.src); lib != nil {
				hintLine(lib.name())
			}
		})
	})
}

// 不为悬停解析音频或逐档试播；只认本曲元数据明确返回的档位。
func (a *app) searchQualities(tr *music.Track) string {
	if tr.Unavailable {
		return T("Unavailable")
	}
	var names []string
	for _, q := range music.Qualities {
		if slices.Contains(tr.Qualities, q) {
			names = append(names, a.qualityDisplayName(q))
		}
	}
	if len(names) == 0 {
		return T("Not reported")
	}
	return strings.Join(names, " / ")
}

func (a *app) trackHint(anchor ui.Element, tr *music.Track, large bool) {
	lib := a.trackLib(tr)
	search := a.route.page == pageSearch && !large
	hoverTip(a, anchor, tr.Name, func(panel ui.Element) {
		a.revealHint(panel, tr.Name, func(panel ui.Element) {
			a.previewPanel(panel)
			a.musicTint(panel, tr.Album.ImageURL)
			panel.Style(s.Width(hintWidth(276)), s.Gap(6))
			if large {
				panel.Style(s.Width(hintWidth(232)), s.Y(-9))
				if tr.Album.ImageURL != "" {
					edge := hintWidth(206)
					a.cover(tr.Album.ImageURL, 400, 206, 8).Style(s.Width(edge), s.Height(edge))
					a.coverColors(tr.Album.ImageURL)
				}
				a.hintTitle(tr.Name, 15)
				hintLine(tr.ArtistNames())
			} else {
				a.hintHeading(tr.Name, tr.Album.ImageURL, tr.ArtistNames(), false)
			}
			album := tr.Album.Name
			date := tr.Album.Released
			if date == "" && lib != nil {
				if d := lib.albums[tr.Album.ID]; d != nil && d.album != nil {
					date = d.album.Album.Released
				}
			}
			if !large {
				date = recordYear(date)
			}
			hintLine(strings.TrimSpace(album + "  " + date))
			if search {
				hintLine(Tf("Available quality: %s", a.searchQualities(tr)))
				a.sourceComparison(tr)
			}
			ui.Dynamic(func() {
				a.likesRev.Get()
				var meta []string
				if lib != nil && (tr.Source == "" || tr.Source == lib.id) {
					meta = append(meta, lib.name())
					liked, known := lib.liked[tr.ID]
					if lib.canLike(tr) && !lib.likesFailed[tr.ID] && !lib.likesPending[tr.ID] && (known || lib.likedComplete()) {
						if liked {
							meta = append(meta, T("Already liked"))
						} else {
							meta = append(meta, T("Not liked"))
						}
					} else if search && lib.canLike(tr) {
						meta = append(meta, T("Like status unknown"))
					}
				}
				if tr.Duration > 0 {
					meta = append(meta, clock(tr.Length()))
				}
				hintLine(strings.Join(meta, " · "))
			})
			a.listeningHint(lib, tr)
			a.cacheHint(lib, tr)
			if songs := a.collaborations(lib, tr); len(songs) > 0 {
				hintLine(T("More collaborations"))
				for i := range songs {
					a.hintTrack(&songs[i], true)
				}
			}
		})
	})
}

package app

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 歌单页专属的页头。宽窗左栏像一张个人收藏：完整封面、作者、简介和数量时长，
// 主操作与辅助操作分层；窄窗横排，高度与改版前一致，小窗首屏仍能操作足够多的歌曲。
// 曲目行、查找栏和分页仍由共用的 collectionRows 提供，这里不改。

// playlistHeader 画歌单页的页头：宽窗走分栏左栏，窄窗走横排。
func (a *app) playlistHeader(pl *music.Playlist, tracks []music.Track, split bool) {
	pl = a.library.playlistDisplay(pl)
	meta, stats := a.playlistMeta(pl)
	actions := func() { a.playlistHeaderActions(pl, tracks) }
	if split {
		a.detailPanel(pl.ImageURL, strings.Join(meta[:2], " · "), pl.Name, func() {
			if pl.Owner != "" {
				ui.Text(pl.Owner).Style(style.FontWeight(600), style.SingleLine(true)).TooltipTruncated()
			}
			ui.Text(strings.Join(meta[stats:], " · ")).Style(a.collectionMetaStyle()).TooltipTruncated()
			if desc := strings.TrimSpace(pl.Description); desc != "" {
				size := ui.Current().Size()
				lines := func() int {
					if size.Get().Height < 760 {
						return 1
					}
					return 3
				}
				ui.Text(desc).Style(style.TextColor(a.pal.muted), style.MaxLines(lines), style.LineHeight(1.45)).TooltipTruncated()
			}
		}, actions)
		return
	}
	p := a.pal
	compact := ui.Untrack(compactCollection)
	size, gap := playlistCoverLayout(compact)
	title, pad, margin := float32(28), float32(12), float32(14)
	if compact {
		title, pad, margin = 21, 5, 8
	}
	ui.Row().Style(style.Gap(gap), style.Align(style.Center), style.PaddingY(pad), style.Margin(0, 12, margin, 12)).Children(func() {
		cover := a.cover(pl.ImageURL, 600, size, 8)
		a.flyHeader(cover, pl.ImageURL, 8)
		a.playlistHint(cover, a.library, pl)
		cover.Style(style.NoShrink(true), a.coverShadow(pl.ImageURL)).ContextMenu(func(m *ui.Menu) { a.playlistMenu(m, pl) })
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(pl.Name).Style(collectionTitleStyle(title), style.SingleLine(true)).TooltipTruncated()
			ui.Text(strings.Join(meta, " · ")).Style(a.collectionMetaStyle(), style.SingleLine(true)).TooltipTruncated()
			if d := strings.TrimSpace(pl.Description); d != "" {
				ui.Text(strings.ReplaceAll(d, "\n", " ")).Style(style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
			}
			collectionActionRow(actions)
		})
	})
}

// playlistMeta 是页头资料行的各段：来源、类型、作者，以及数量和时长。
// stats 是作者之后的起点，宽窗把作者单独提出来，窄窗连成一行。
func (a *app) playlistMeta(pl *music.Playlist) (meta []string, stats int) {
	meta = []string{a.library.name(), T("Playlist")}
	if pl.Owner != "" {
		meta = append(meta, pl.Owner)
	}
	stats = len(meta)
	count := max(pl.TrackCount, len(pl.Tracks))
	if count > len(pl.Tracks) {
		meta = append(meta, Tf("Loaded %d / %d songs", len(pl.Tracks), count))
	} else {
		meta = append(meta, i18n.Songs(count))
	}
	if duration := detailDuration(count, pl.Tracks); duration != "" {
		meta = append(meta, duration)
	}
	return meta, stats
}

// playlistHeaderActions 是页头的操作：播放与随机播放是主操作，其余按音源能力给。
// 入口和权限与改版前一致，AI 整理仍在「更多」菜单里。
func (a *app) playlistHeaderActions(pl *music.Playlist, tracks []music.Track) {
	a.playButtons(tracks)
	a.resourceCommentsButton("playlist", pl.ID, pl.Name)
	if a.savable(pl) {
		icon, label := iconPlus, TC("Save", "library")
		if a.isSaved(pl) {
			icon, label = iconCheck, T("Saved")
		}
		a.collectionAction(icon, label).Key("save").OnClick(func() { a.toggleSaved(*pl) })
	}
	if len(pl.Tracks) > 0 || a.editable(pl.ID) != nil && (a.can("renamePlaylist") || a.can("deletePlaylist")) {
		a.collectionAction(iconMore, T("More")).Key("more").Menu(func(m *ui.Menu) { a.playlistMenu(m, pl) })
	}
}

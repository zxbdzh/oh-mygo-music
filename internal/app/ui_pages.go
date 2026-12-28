package app

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

const pagePad = 32

const (
	trackColumnsMin   = 594
	artistColumnWidth = 132
	trackRowHeight    = 48
	trackArtSize      = 35
	trackColumnGap    = 11
)

// 滚动区仍铺满窗口。正文、翻页距离和网格用同一宽度，两侧留白也能滚动。
func (a *app) pageArea() (width, extra float32) {
	w := ui.Current().Size().Get().Width
	room := max(1, w-a.sidebarWidth(w)-2*pagePad)
	if a.route.localSongs() {
		return room, 0
	}
	limit := float32(detailListMax)
	switch a.route.page {
	case pageHome, pagePlaylist, pageAlbum, pageArtist, pageShow, pageSimilar, pageLiked, pageStatsRecap:
		// 首页按实际空间排版，作品详情和回顾页已有独立的分栏或宽度上限。
		return room, 0
	case pageSettings, pagePlugins:
		room = max(1, w-settingsNavWidth()-48)
		limit = 900
	case pagePlayStats:
		limit = 1040
	case pageSearch, pageSavedAlbums, pagePlaylists, pageBrowse, pageDiscover, pageShows, pageStations, pageVideoWorks:
		limit = 1440
	}
	width = min(room, limit)
	return width, (room - width) / 2
}

func (a *app) pageWidth() float32 {
	w, _ := a.pageArea()
	return w
}

func (a *app) pagePadding(top, side, bottom float32) style.Attr {
	return style.Padding(func() style.Edges {
		_, extra := a.pageArea()
		return style.Pad(top, side+extra, bottom)
	})
}

func (a *app) wideTrackLayout() bool {
	w := ui.Current().Size().Get().Width
	return w-a.sidebarWidth(w) > 820
}

func (a *app) showTrackColumns() bool {
	if a.route.page == pageAlbum {
		return false
	}
	if a.splitDetail() {
		return a.listWidth() >= trackColumnsMin
	}
	return a.wideTrackLayout()
}

func (a *app) trackArtistWidth() float32 {
	if a.splitDetail() {
		return a.listWidth() * .195
	}
	return max(artistColumnWidth, a.listWidth()*0.19)
}

// 充足的高度用来放大封面；宽而矮的窗口优先保留可见曲数。
func (a *app) largeTrackRows() bool {
	size := ui.Current().Size().Get()
	if a.splitDetail() {
		return size.Height >= 740
	}
	return size.Height >= 780 && size.Width >= 1320
}

func (a *app) trackHeight() float32 {
	if a.largeTrackRows() {
		return 54
	}
	return trackRowHeight
}

func (a *app) trackCoverSize() float32 {
	if a.largeTrackRows() {
		return 40
	}
	return trackArtSize
}

// columns returns how many cards of at least min DIPs fit across the page.
func (a *app) columns(min float32) int {
	inner := a.listWidth()
	return max(2, int((inner+20)/(min+20)))
}

// 独立网格可均分短列表，分页推荐则始终沿用完整的每页容量。
func (a *app) cardColumns(count int, minWidth float32) int {
	cols := a.columns(minWidth)
	if count == 0 || count >= 3*cols {
		return cols
	}
	rows := (count + cols - 1) / cols
	// 只有一两张专辑时也保留空列，避免封面被拉成整屏。
	minCols := (int(a.listWidth()) + 20 + 259) / 260
	return min(cols, max(minCols, (count+rows-1)/rows))
}

func (a *app) cardGrid(count int, minWidth float32) style.Attr {
	return style.Columns(func() style.TrackList {
		return style.Repeat(a.cardColumns(count, minWidth), style.Fr(1))
	})
}

func pageTitle(title string) ui.Element {
	return ui.Text(title).Style(style.Font(titleFont), style.FontSize(30), style.FontWeight(600), style.LetterSpacing(-0.4))
}

// 工具页的标题用系统黑体，衬线只留给内容页的大标题。
func toolPageTitle(title string) ui.Element {
	return ui.Text(title).Style(style.FontSize(30), style.FontWeight(600), style.LetterSpacing(-0.4))
}
func (a *app) heading(title, sub string) {
	ui.Column().Style(style.Gap(4), style.Margin(0, 0, 18, 0)).Children(func() {
		if sub != "" {
			ui.Text(sub).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(a.pal.muted), style.LetterSpacing(0.4))
		}
		pageTitle(title)
	})
}

func (a *app) section(title string) ui.Element {
	return ui.Text(title).Style(style.FontSize(19), style.FontWeight(600), style.LetterSpacing(-0.3), style.Margin(24, 0, 12, 0))
}

// pickFolders asks the listener for folders with a native dialog, on a
// goroutine, for it blocks; tests replace it.
var pickFolders = func(a *app, got func([]string)) {
	go func() {
		paths, err := mygoOpenFolders(a)
		if err == nil && len(paths) > 0 {
			a.post(func() { got(paths) })
		}
	}()
}

// addMusicFolder asks for folders of music and starts looking through them.
func (a *app) addMusicFolder() {
	pickFolders(a, func(paths []string) {
		if a.local != nil {
			a.local.AddFolders(paths...)
		}
	})
}

// 歌单封面与详情页共享固定的起飞位置，悬停时只放大框内的图片。
func (a *app) playlistCard(pl *music.Playlist) {
	lib := a.library
	id := pl.ID
	r := route{page: pagePlaylist, id: id}
	var art ui.Element
	card := a.coverCard(pl.Name, pl.ImageURL, lib.playlistLine(pl), func() { a.loadPlaylist(lib, id, true) }, func(got ui.Element) { art = got; a.flyCard(got, r, pl.ImageURL) })
	card.ContextMenu(func(m *ui.Menu) { a.playlistMenu(m, pl) })
	card.OnClick(func() {
		a.flyFrom(art, pl.ImageURL, r, a.playlists[id] != nil)
		a.open(r)
	})
}

// 详情比首页、侧栏的摘要更准确，只查询本音源、本账号的缓存。
func (lib *library) playlistCount(pl *music.Playlist) int {
	if detail := lib.playlists[pl.ID]; detail != nil {
		pl = detail
	}
	return max(pl.TrackCount, len(pl.Tracks))
}

func (lib *library) playlistLine(pl *music.Playlist) string {
	var meta []string
	if count := lib.playlistCount(pl); count > 0 {
		meta = append(meta, i18n.Songs(count))
	}
	if pl.Owner != "" {
		meta = append(meta, pl.Owner)
	}
	return strings.Join(meta, " · ")
}

// coverCard is a playlist's card, or a show's or a station's: its cover over
// its name and a line under that. The button on the cover, if there's something
// for it to call, calls play; it reports whether the rest was clicked.
func (a *app) coverCard(name, cover, sub string, play func(), onArt ...func(ui.Element)) ui.Element {
	return a.coverCardWith(name, cover, iconNote, sub, play, onArt...)
}

// coverCardWith is a card that shows icon if there's no cover to show, as a
// source needn't have one. onArt, when given, gets the card's cover as it is
// made, for what needs a handle of its own.
func (a *app) coverCardWith(name, cover string, icon *ui.SVG, sub string, play func(), onArt ...func(ui.Element)) ui.Element {
	card := a.coverTile(cover, icon, 8, play, onArt...).Label(name)
	card.Children(func() {
		ui.Text(name).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true), style.LineHeight(1.35)).TooltipTruncated()
		if sub != "" {
			ui.Text(sub).Style(style.FontSize(12), style.TextColor(a.pal.muted), style.SingleLine(true), style.Margin(-6, 0, 0, 0)).TooltipTruncated()
		}
	})
	return card
}

// 封面外框、文字和播放键各自保持原位，虚拟列表滚动和详情转场共用这块固定区域。
func (a *app) coverTile(cover string, icon *ui.SVG, radius float32, play func(), onArt ...func(ui.Element)) ui.Element {
	hovered := ui.NewSignal(false)
	card := ui.ButtonBase().Style(style.Direction(style.Vertical), style.Gap(10), style.Align(style.Stretch), style.Justify(style.Start), style.Radius(8)).OnHover(hovered.Set)
	card.Children(func() {
		art := ui.Box().Style(style.AspectRatio(1), style.Radius(radius), style.Overflow(style.Clip),
			style.Shadow(func() style.BoxShadow {
				if hovered.Get() {
					return style.BoxShadow{Y: 6, Blur: 18, Spread: -5, Color: a.pal.cardShade}
				}
				return style.BoxShadow{}
			}), ui.Animate(&ui.Transition{Shadow: true, Animation: contentEase}))
		for _, fn := range onArt {
			fn(art)
		}
		art.Children(func() {
			c := ui.Current()
			ui.Box().Style(style.Grow(1), style.Scale(func() float32 {
				if hovered.Get() && !c.Preferences().ReduceMotion {
					return 1.045
				}
				return 1
			}), ui.Animate(&ui.Transition{Pose: true, Animation: contentEase})).Children(func() {
				a.coverFillWith(cover, 400, 0, icon)
			})
			if play != nil {
				a.coverPlayButton(hovered, play)
			}
		})
	})
	return card
}

// coverFill fills its parent with a cover, its corners rounded by radius.
func (a *app) coverFill(url string, px int, radius float32) {
	a.coverFillWith(url, px, radius, iconNote)
}

func (a *app) coverFillWith(url string, px int, radius float32, icon *ui.SVG) {
	box := ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.Radius(radius))
	// 音源没有提供图片时直接画类别图标，不挂载加载动效。
	if url == "" {
		box.Style(style.Background(a.pal.hover), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(icon).Style(style.Width(style.Percent(26)), style.Height(style.Percent(26)), style.MaxWidth(56), style.MaxHeight(56), style.TextColor(a.pal.faint))
		})
		return
	}
	bmp := ui.NewMemo(func() *ui.Bitmap { return bitmap(a.art.watch(sized(url, px), false)) })
	in := artIn(bmp.Get)
	box.Style(style.Background(func() style.Color {
		if in.Get() < 1 {
			return a.pal.hover
		}
		return style.Transparent
	}))
	box.Children(func() { artImage(bmp.Get, radius, in) })
}

// coverPlayButton plays a playlist or a show from its card, without
// opening it.
func (a *app) coverPlayButton(shown *ui.Signal[bool], play func()) {
	b := ui.ButtonBase().Key("play").Style(style.Position(style.Absolute), style.Bottom(8), style.Right(8), style.Width(48), style.Height(48), style.Radius(999), style.Align(style.Center), style.Justify(style.Center), style.Background(style.RGBA(0, 0, 0, 0.5)), style.TextColor(white), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: style.RGBA(0, 0, 0, 0.3)})).Label(T("Play"))

	coverPlayLook(b, shown.Get)
	pressGlass(b, 999)
	// 只有露出封面图像的按钮需要采样背景，静止和悬停时沿用原来的暗底。
	held := ui.NewSignal(false)
	c := ui.Current()
	b.OnPress(held.Set).MaterialFunc(func() ui.Material {
		if held.Get() && a.glassOn(c) {
			return glass.Glass{Style: glass.Clear, Tint: style.RGBA(0, 0, 0, 0.38)}
		}
		return nil
	})
	b.Children(func() { ui.Icon(iconPlay).Style(style.Width(18), style.Height(18), style.Margin(0, 0, 0, 2)) })
	b.OnClick(func() {
		play()
	})
}

func (a *app) playlistPage() {
	id := a.route.id
	pl := a.playlists[id]
	if pl == nil {
		if !a.loadingPl[id] {
			a.centered(a.plErr[id], func() { a.loadPlaylist(a.library, id, false) })
			return
		}
		s := a.pageShimmer()
		a.trackSkeleton(s, true, func() { a.playlistHeaderSkeleton(s) })
		return
	}
	if a.localRecordPage(pl) {
		return
	}
	a.collectionRows(func() []music.Track { return pl.Tracks }, func(tracks []music.Track, split bool) {
		a.playlistHeader(pl, tracks, split)
	}, a.resourceSectionRows(pl.Sections)...)
}

// 曲库与播放历史共用查找栏。续查会替换曲目切片，必须在结果失效时重新取。
func (a *app) collectionRows(all func() []music.Track, render func([]music.Track, bool), sections ...func()) {
	s := a.localSearchFor()
	var pl *music.Playlist
	if a.route.page == pagePlaylist {
		pl = a.playlists[a.route.id]
		// 刷新后即使歌单 ID 不变，新的首批也不能沿用旧游标或末页标记。
		if s.playlist != pl {
			s.playlist, s.nextOffset, s.noMore, s.moreErr = pl, 0, false, ""
		}
	}
	// 两栏共用同一份结果，避免每次输入都做两遍拼音匹配。
	results := ui.NewMemo(func() *[]music.Track {
		s.results.Get()
		tracks := filterTracks(s.query, all())
		if s.recentDay != 0 {
			now := ui.Current().Now()
			var byDay []music.Track
			for _, tr := range tracks {
				if recentDay(a.recentAt[trackKey{tr.Source, tr.ID}], now) == s.recentDay {
					byDay = append(byDay, tr)
				}
			}
			tracks = byDay
		}
		return &tracks
	})
	a.detailPage(func() {
		ui.DynamicOn(results.Get, func(tracks *[]music.Track) {
			render(*tracks, true)
		})
	}, func(split bool) {
		header := func() {
			if !split {
				render(*results.Peek(), false)
			}
			if pl != nil {
				a.localRecordSwitch(pl)
			}
		}
		// 操作栏和列头固定在列表上方，查找框展开、往下滚动时都看得见。
		pin := func() {
			if len(all()) > 0 || pl != nil && pl.TrackCount > 0 {
				a.collectionTools(pl, s, results, all)
			}
		}
		noMatch := func() {
			if len(*results.Get()) == 0 {
				a.noMatchNote()
			}
		}
		// 搜索时只留「没有匹配」，普通推荐区块不参与。
		footers := func() []func() {
			if s.recentDay != 0 || strings.TrimSpace(s.query) != "" {
				if a.route.page == pageLiked {
					// 喜欢列表的页脚还承载续查和失败重试，筛选时也要保留。
					return append([]func(){noMatch}, sections...)
				}
				return []func(){noMatch}
			}
			return sections
		}
		a.trackRowsOf(pin, func() []music.Track { return *results.Get() }, footers, a.route.page != pageAlbum, header)
	})
}

func compactCollection() bool {
	size := ui.Current().Size().Get()
	return size.Width-sidebarWidth <= 820 || size.Height < 680
}

func playlistCoverLayout(compact bool) (size, gap float32) {
	if compact {
		return 82, 14
	}
	return 111, 20
}

func (a *app) playlistHeader(pl *music.Playlist, tracks []music.Track, split bool) {
	p := a.pal
	count := max(pl.TrackCount, len(pl.Tracks))
	meta := []string{a.library.name(), T("Playlist")}
	if pl.Owner != "" {
		meta = append(meta, pl.Owner)
	}
	stats := len(meta)
	if count > len(pl.Tracks) {
		meta = append(meta, Tf("Loaded %d / %d songs", len(pl.Tracks), count))
	} else {
		meta = append(meta, i18n.Songs(count))
	}
	if duration := detailDuration(count, pl.Tracks); duration != "" {
		meta = append(meta, duration)
	}
	actions := func() {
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
	if split {
		a.detailPanel(pl.ImageURL, strings.Join(meta[:2], " · "), pl.Name, func() {
			if pl.Owner != "" {
				ui.Text(pl.Owner).Style(style.FontWeight(600), style.SingleLine(true)).TooltipTruncated()
			}
			ui.Text(strings.Join(meta[stats:], " · ")).Style(style.TextColor(p.muted), style.MaxLines(2)).TooltipTruncated()
			if desc := strings.TrimSpace(pl.Description); desc != "" {
				size := ui.Current().Size()
				lines := func() int {
					if size.Get().Height < 760 {
						return 1
					}
					return 3
				}
				ui.Text(desc).Style(style.TextColor(p.muted), style.MaxLines(lines), style.LineHeight(1.45)).TooltipTruncated()
			}
		}, actions)
		return
	}
	compact := ui.Untrack(compactCollection)
	size, gap := playlistCoverLayout(compact)
	title, pad, margin := float32(28), float32(12), float32(14)
	if compact {
		title, pad, margin = 21, 5, 8
	}
	ui.Row().Style(style.Gap(gap), style.Align(style.Center), style.PaddingY(pad), style.Margin(0, 12, margin, 12)).Children(func() {
		cover := a.cover(pl.ImageURL, 600, size, 8)
		a.flyHeader(cover, pl.ImageURL, 8)
		cover.Style(style.NoShrink(true), a.coverShadow(pl.ImageURL)).ContextMenu(func(m *ui.Menu) { a.playlistMenu(m, pl) })
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(pl.Name).Style(style.Font(titleFont), style.FontSize(title), style.FontWeight(600), style.LetterSpacing(-0.4), style.SingleLine(true)).TooltipTruncated()
			info := strings.Join(meta, " · ")
			ui.Text(info).Style(style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
			if d := strings.TrimSpace(pl.Description); d != "" {
				ui.Text(strings.ReplaceAll(d, "\n", " ")).Style(style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
			}
			ui.Row().Style(style.Wrap(true), style.Gap(5), style.Align(style.Center), style.Margin(2, 0, 0, 0)).Children(actions)
		})
	})
}

func playlistActionSize() float32 {
	return min(36, max(28, detailPanelWidth()/6))
}

func (a *app) collectionAction(icon *ui.SVG, label string) ui.Element {
	p := a.pal
	if ui.Untrack(a.splitDetail) || (a.route.orderedCollection() || a.route.page == pageArtist) && ui.Untrack(compactCollection) {
		return iconButton(icon, 16, p.muted, label).Tooltip(label).Style(style.Width(playlistActionSize), style.Height(playlistActionSize))
	}
	return pillButton(icon, label, style.Transparent, p.muted).Style(style.Padding(0, 10))
}

func (a *app) playAction(label string) ui.Element {
	p := a.pal
	b := capsuleButton(iconPlay, label, p.text, p.bg)
	if a.route.orderedCollection() || a.route.localSongs() || a.route.page == pageArtist || a.route.page == pageShow || a.route.page == pageSimilar {
		b.Style(style.Hover(style.Background(p.text.Mix(p.bg, .10))))
		if ui.Untrack(a.splitDetail) {
			b.Style(style.Width(style.Fill), style.Justify(style.Center), style.Padding(0, 8))
		}
		if !ui.Current().Preferences().ReduceMotion {
			b.Style(style.Hover(style.Scale(1.025)))
		}
	}
	return b
}

// playButtons are the buttons of a page that play what it lists, in order or
// shuffled.
func (a *app) playButtons(tracks []music.Track) {
	// 列表被搜空时不摆播放和随机播放，免得点了没有任何可放的歌。
	if len(tracks) == 0 {
		return
	}
	label := T("Play")
	selecting := a.trackSelectActive() && a.localSearchKey() != ""
	if selecting {
		tracks = a.selectedTracks(tracks)
	}
	if selecting || a.insertOnPick() || a.route.page == pagePlaylist && a.playlists[a.route.id].TrackCount > len(tracks) {
		label = Tf("Play %s", i18n.Songs(len(tracks)))
	} else if a.route.page == pagePlaylist {
		label = T("Play All")
	}
	a.playAction(label).Key("play").Disabled(len(tracks) == 0).OnClick(func() {
		if a.pl.Shuffle() && !a.route.orderedCollection() {
			a.pl.ToggleShuffle()
		}
		a.playQueueFrom(a.playSourceName(), tracks, firstPlayable(tracks))
	})
	shuffle := a.collectionAction(iconShuffle, T("Shuffle"))
	shuffle.Key("shuffle").Disabled(len(tracks) == 0).OnClick(func() {
		a.playSource = &playSource{title: a.playSourceName(), r: a.route}
		a.pl.PlayShuffled(tracks)
	})
	a.batchDownloadButtons(tracks)
}

func (a *app) batchDownloadButtons(tracks []music.Track) {
	if !a.trackSelectActive() && a.countDownloadable(tracks) > 0 {
		a.collectionAction(iconDownload, T("Batch Download")).Key("batch-download").OnClick(func() {
			a.downloadBatch(tracks)
		})
	}
	// 有页内查找时，固定工具栏已提供多选入口，不能在推荐页头再放一份。
	if a.localSearchKey() == "" {
		a.trackSelectButton()
	}
}

// 没有播放工具栏的曲目列表也需要同一套选择入口和操作栏。
func (a *app) trackListSelection(tracks []music.Track) {
	if len(tracks) == 0 {
		return
	}
	if a.trackSelectActive() {
		a.trackSelectionBar(tracks)
		return
	}
	ui.Row().Style(style.Padding(0, 12, 0, 12), style.Margin(0, 0, 8, 0)).Children(func() { a.trackSelectButton() })
}

func (a *app) trackSelectButton() {
	label, icon := T("Select"), iconCheck
	if a.trackSelectActive() {
		label, icon = T("Done"), iconX
	}
	var b ui.Element
	if a.route.page == pageArtist {
		b = a.collectionAction(icon, label)
	} else {
		b = pillButton(icon, label, style.Transparent, a.pal.muted).Style(style.Padding(0, 7), style.Height(30))
	}
	b.Key("select-tracks").OnClick(func() {
		if a.trackSelectActive() {
			a.exitTrackSelect()
		} else {
			a.enterTrackSelect()
		}
	})
}

func (a *app) trackSelectionBar(tracks []music.Track) {
	p := a.pal
	selected := a.selectedTracks(tracks)
	allSelected := len(tracks) > 0
	for i := range tracks {
		allSelected = allSelected && a.isTrackSelected(&tracks[i])
	}
	ui.Row().Key("track-selection-bar").Style(style.Wrap(true), style.Gap(5), style.Align(style.Center), style.Padding(5, 8), style.Margin(0, 12, 8, 12), style.Radius(8), style.Background(p.hover)).Children(func() {
		// 勾选框与行首对齐，给窄栏中的入队和取消操作留出一整行。
		label := T("Select All")
		if allSelected {
			label = T("Clear Selection")
		}
		ui.ButtonBase().Key("select-all").Role(ui.RoleCheckBox).Checked(allSelected).Label(label).Tooltip(label).
			Disabled(len(tracks) == 0).Style(style.Padding(5), style.Radius(5), style.Hover(style.Background(p.hover))).
			OnClick(func() { a.setTracksSelected(tracks, !allSelected) }).Children(func() { a.trackSelectionMark(allSelected) })
		ui.Text(Tf("%d selected", len(selected))).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(p.text))
		ui.Spacer()
		// 所有批量操作只看当前结果。给入队副本补齐音源，不改动曲库或复制清单。
		queued := playable(selected)
		for i := range queued {
			if queued[i].Source == "" && a.library != nil {
				queued[i].Source = a.id
			}
		}
		primaryButton(T("Add to Queue")).Key("queue-selected").Style(style.FontSize(12), style.Padding(5, 10)).
			Disabled(len(queued) == 0).OnClick(func() {
			a.pl.EnqueueAll(queued)
			a.queueNotice(Tf("Added %s to queue", i18n.Songs(len(queued))))
		})
		// 分栏后的宽度可能只有半个窗口，次要操作收起文字但保留键盘焦点和读屏名称。
		ui.DynamicOn(func() bool { return a.listWidth() < 970 }, func(compact bool) {
			tool := func(icon *ui.SVG, label string) ui.Element {
				if compact {
					return iconButton(icon, 14, p.text, label).Tooltip(label)
				}
				return actionButton(label).Style(style.FontSize(12), style.Padding(5, 9))
			}
			tool(iconPlayNext, T("Play Next")).Key("play-next-selected").Disabled(len(queued) == 0).OnClick(func() { a.pl.PlayNextAll(queued) })
			tool(iconDownload, T("Download Selected")).Key("download-selected").Disabled(len(selected) == 0).OnClick(func() { a.downloadBatch(selected) })
			a.batchAddButton(tool(iconPlus, T("Add to Playlist")), selected)
			if a.route.page == pagePlaylist {
				tool(iconTrash, T("Remove from Playlist")).Key("remove-selected").
					Disabled(len(selected) == 0 || a.playlistBatchBusy || !a.can("removeFromPlaylist") || a.signedOut() || a.editable(a.route.id) == nil).
					OnClick(func() { a.batchPlaylistTracks(a.library, a.route.id, selected, true) })
			}
			tool(iconCopy, T("Copy Track List")).Key("copy-selected").Disabled(len(selected) == 0).OnClick(func() { a.copyTrackList(selected) })
			tool(iconX, T("Cancel Selection")).Key("cancel-selection").OnClick(a.exitTrackSelect)
		})
	})
}

// likedPage lists the songs the listener likes, loaded a page at a time.
func (a *app) likedPage() {
	lib := a.library
	if !lib.likedPaged.loaded {
		if lib.likedPaged.err != "" {
			a.centered(lib.likedPaged.err, func() { a.loadLikedPage(lib) })
			return
		}
		s := a.pageShimmer()
		a.trackSkeleton(s, true, func() { a.playlistHeaderSkeleton(s) })
		return
	}
	a.collectionRows(func() []music.Track { return lib.likedList }, func(tracks []music.Track, split bool) {
		title := a.builtinTitle("liked")
		info := func() {
			loaded := len(lib.likedList)
			label := i18n.Songs(loaded)
			if lib.likedPaged.more && lib.likedPaged.total > loaded {
				label = Tf("Loaded %d / %d songs", loaded, lib.likedPaged.total)
			}
			ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
				ui.Text(label).Style(style.FontSize(13), style.TextColor(a.pal.muted))
				key, title := "liked:"+lib.id, T("Refresh Liked Songs")
				busy := a.refreshing(key)
				iconButtonWith(func() { refreshIcon(15, busy) }, 15, a.pal.muted, title).Tooltip(title).Disabled(busy).OnClick(func() {
					if !lib.likedFresh && !lib.likedPaged.loading && a.beginRefresh(key) {
						lib.likedAt = time.Time{}
						a.freshenLiked(lib)
					}
				})
			})
		}
		actions := func() { a.playButtons(tracks) }
		if split {
			a.detailPanel("", lib.name(), title, info, actions)
			return
		}
		ui.Row().Style(style.Gap(18), style.Align(style.Center), style.Padding(0, 12, 14, 12)).Children(func() {
			ui.Box().Style(style.Width(collectionArtSize), style.AspectRatio(1), style.NoShrink(true)).Children(a.likedCover)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(collectionInfoGap)).Children(func() {
				pageTitle(title).Style(style.SingleLine(true))
				info()
				ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(actions)
			})
		})
	}, func() {
		a.pageFoot(func() paged { return lib.likedPaged }, func() { a.loadLikedPage(lib) })
		if len(lib.likedList) == 0 {
			a.empty(T("Songs you like will show here"), a.emptySearch("liked-empty-search"))
		}
	})
}

// loadLikedPage loads the next page of the songs the listener likes.
func (a *app) loadLikedPage(lib *library) {
	if lib.likedPaged.loading || lib.likedFresh || lib.likedPaged.loaded && !lib.likedPaged.more {
		return
	}
	if !lib.likedPaged.loaded {
		a.restoreLikedCache(lib)
		if lib.likedCache.reading || lib.accountBusy && lib.listener() == "" {
			lib.likedCache.requested = true
			return
		}
	}
	lib.likedPaged.loading, lib.likedPaged.err = true, ""
	was, rev := lib.likedList, lib.likedListRev
	offset := len(was)
	if !lib.likedPaged.loaded {
		offset = 0
		lib.likedAt = time.Now()
	}
	epoch := lib.pageEpoch
	go func() {
		page, err := answered(lib.src.Liked(offset))
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) {
				return
			}
			defer bump(a.pageRev)
			lib.likedPaged.loading = false
			// 点赞回执改变了分页偏移，重新按当前列表取这一页。
			if lib.likedListRev != rev {
				a.loadLikedPage(lib)
				return
			}
			if err != nil {
				lib.likedPaged.err = a.problem(lib, err, T("Couldn't load your liked songs"), "Liked Songs")
				return
			}
			a.sourceResult(lib, "Liked Songs", nil)
			if offset == 0 {
				lib.likedList = page.Tracks
				a.syncLikedPage(lib, page.Tracks, was)
			} else {
				lib.likedList = append(lib.likedList, page.Tracks...)
				a.syncLikedPage(lib, page.Tracks, nil)
			}
			lib.likedPaged.loaded, lib.likedPaged.more = true, page.More && len(page.Tracks) > 0
			lib.likedPaged.total = page.Total
			a.rememberLikedPage(lib, offset == 0)
		})
	}()
}

// freshenLiked asks for the first page of the liked songs anew, a while after
// it was: it takes the place of what's listed, which shows until it comes.
// Songs listed before and not now are asked about again as their hearts show.
func (a *app) freshenLiked(lib *library) {
	if lib.likedFresh || lib.likedPaged.loading || !lib.likedCache.stale && time.Since(lib.likedAt) <= listsFresh {
		return
	}
	wasAt := lib.likedAt
	lib.likedFresh, lib.likedAt = true, time.Now()
	was, rev := lib.likedList, lib.likedListRev
	who := lib.listener()
	epoch := lib.pageEpoch
	go func() {
		page, err := answered(lib.src.Liked(0))
		a.post(func() {
			a.endRefresh("liked:" + lib.id)
			if !a.libraryCurrent(lib, epoch) {
				return
			}
			lib.likedFresh = false
			if err != nil {
				// 旧内容留着，提示里给重试入口；把询问时间退回，重试不必等冷却。
				lib.likedAt = wasAt
				a.refreshFailed(route{page: pageLiked, src: lib.id}, T("Couldn't refresh your liked songs"), func() { a.freshenLiked(lib) })
				return
			}
			// Liked or not in the app meanwhile, or more of it loaded, or
			// forgotten: what's there is newer than what was asked for.
			if lib.likedListRev != rev || !sameList(lib.likedList, was) || lib.likedPaged.loading || lib.listener() != who {
				return
			}
			a.syncLikedPage(lib, page.Tracks, was)
			// 音源说的和眼前的一样：页面不动。
			more := page.More && len(page.Tracks) > 0
			if more == lib.likedPaged.more && page.Total == lib.likedPaged.total && reflect.DeepEqual(page.Tracks, lib.likedList) {
				a.rememberLikedPage(lib, true)
				return
			}
			defer bump(a.pageRev)
			lib.likedList = page.Tracks
			lib.likedPaged.more = more
			lib.likedPaged.total = page.Total
			a.rememberLikedPage(lib, true)
		})
	}()
}

// trackRows lists tracks under a header, which scrolls with them; a click
// plays the list from the track clicked.
func (a *app) trackRows(tracks []music.Track, covers bool, header func(), footer ...func()) {
	a.trackRowsOf(nil, func() []music.Track { return tracks }, func() []func() { return footer }, covers, header)
}

// listRowKey 让歌曲行和页脚在结果变化后整体重做：它们记着当时的列表和位置。
type listRowKey struct {
	key any
	gen int
}

// trackRowsOf 列出 tracks 给出的歌。列表只建一次：结果变化时歌曲行和页脚整体重做，
// 表头行和固定行留在原位，固定行里的查找框不会随输入重建。
func (a *app) trackRowsOf(pin func(), tracks func() []music.Track, footers func() []func(), covers bool, header func()) {
	// A song's menu can take it out of the playlist it is listed in.
	var pid string
	if a.route.page == pagePlaylist {
		pid = a.route.id
	}
	top, bottom := a.insets()
	// 固定行排在表头之后、歌曲之前；没有固定行时歌曲紧跟表头。
	lead := 1
	if pin != nil {
		lead = 2
	}
	// 有固定行时列表顶到顶栏下面，固定行贴住顶栏，中间不漏出滚上来的歌曲；
	// 表头自己补上原来那段间距。
	padTop, leadGap := float32(pageGap), float32(0)
	if pin != nil {
		padTop, leadGap = 0, pageGap
	}
	// 结果每变一次代号加一；歌曲行和页脚带上代号，表头和固定行不带。
	var cur []music.Track
	var foot []func()
	plays := false
	gen := 0
	version := ui.NewMemo(func() int {
		cur = tracks()
		foot = footers()
		// 仅排行数据需要次数表头，普通曲目列表不额外占列。
		plays = false
		for _, tr := range cur {
			if tr.PlayCount > 0 {
				plays = true
				break
			}
		}
		a.rowKeys.update(cur)
		gen++
		return gen
	})
	keys := func() []any {
		g := version.Get()
		rows := make([]any, 0, len(cur)+lead+len(foot))
		rows = append(rows, "header")
		if pin != nil {
			rows = append(rows, "pin")
		}
		for _, key := range a.rowKeys.keys {
			rows = append(rows, listRowKey{key, g})
		}
		for i := range foot {
			rows = append(rows, listRowKey{i, g})
		}
		return rows
	}
	// 列头在普通列表里跟着表头滚走，在固定行里跟着操作栏留在顶部。
	columns := func() {
		ui.Show(func() bool { return len(cur) > 0 && a.showTrackColumns() }, func() {
			ui.Column().Style(style.Gap(6), style.Padding(0, 12, 0, 12), style.Margin(0, 0, 6, 0)).Children(func() {
				// 表头复用歌曲行的列宽与间距，使专辑作为元数据自然对齐。
				ui.Row().Style(style.Height(28), style.Gap(trackColumnGap), style.Align(style.Center), style.TextColor(a.pal.muted), style.FontSize(12)).Children(func() {
					ui.Text("#").Style(style.Width(26), style.TextAlign(style.Center))
					if covers {
						ui.Box().Style(style.Width(a.trackCoverSize))
					}
					title := T("Songs")
					if a.route.page == pagePlaylist {
						title = T("Title")
					}
					ui.Text(title).Style(style.Grow(3), style.Basis(0), style.MinWidth(0))
					ui.Text(T("Artist")).Style(style.Width(a.trackArtistWidth))
					album := T("Album")
					if a.route.page == pageSearch {
						album = T("Album / Version")
					}
					ui.Text(album).Style(style.Grow(2), style.Basis(0), style.MinWidth(0))
					if a.route.page == pageSearch && a.settings.SearchAll {
						ui.Text(T("Source")).Style(style.Width(102))
					}
					if a.route.page == pageRecent && a.localSearch.hasDates {
						ui.Text(T("Last played")).Style(style.Width(104), style.SingleLine(true))
					}
					ui.Box().Style(style.Width(32))
					if plays {
						ui.Text(T("Plays")).Style(style.Width(76), style.TextAlign(style.End), style.SingleLine(true))
					}
					ui.Text(T("Duration")).Style(style.Width(52), style.TextAlign(style.End), style.SingleLine(true))
					ui.Box().Style(style.Width(30)) // 留给每行末尾的更多菜单。
				})
				ui.Box().Style(style.Height(0.5), style.Background(a.pal.hairline))
			})
		})
	}
	list := ui.List(keys, func(key any) any { return key }, func(_ any, row ui.ListRow) {
		// List 的回调接收行数据，位置从当前行读取。
		i := ui.Untrack(row.Index)
		switch {
		case i == 0:
			ui.Column().Style(style.Padding(leadGap, 0, 0, 0)).Children(func() {
				// 使用页内筛选的页面只在跨过紧凑布局边界或结果变化时重建操作。
				if pin != nil {
					ui.DynamicOn(compactCollection, func(bool) { ui.DynamicOn(version.Get, func(int) { header() }) })
				} else {
					header()
				}
				if pin == nil {
					if a.trackSelectActive() {
						a.trackSelectionBar(cur)
					}
					columns()
				}
			})
		case pin != nil && i == 1:
			// 固定的这一行盖住从下面滚上来的歌曲，自己带底色；有歌滚到它下面时，底边落下一道只朝下的阴影，交代上下关系。
			scroll := a.pageScroll
			under := ui.AnimateTo(func() float32 {
				if scroll.Y() > leadGap {
					return 1
				}
				return 0
			}, ui.Animation{Duration: 140 * time.Millisecond, Ease: ui.EaseOut})
			ui.Column().Style(style.Position(style.Relative), style.Background(style.Palette.Background), style.Shadow(func() style.BoxShadow {
				return style.BoxShadow{Y: 8, Blur: 16, Spread: -8, Color: style.RGBA(0, 0, 0, 0.18*under.Get())}
			})).Children(func() {
				pin()
				ui.DynamicOn(version.Get, func(int) {
					if a.trackSelectActive() {
						a.trackSelectionBar(cur)
					}
					columns()
				})
				// 细线只在有歌滚到下面时出现；宽列表的表头自带一条，不重复画。
				ui.Box().Style(style.Height(0.5), style.Background(func() style.Color {
					if len(cur) > 0 && a.showTrackColumns() {
						return a.pal.hairline.Alpha(0)
					}
					return a.pal.hairline.Alpha(under.Get())
				}))
				// 栏底再向下渐隐一小段：滑进去的歌在栏下淡出，不被硬切。
				ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(-14), style.Height(14),
					ui.GradientFill(ui.LinearGradient{Angle: 180, From: style.Palette.Background, To: style.Palette.Background.Alpha(0)}),
					style.Opacity(func() float32 { return under.Get() })).PassThrough(true)
			})
		case i >= lead+len(cur):
			foot[i-lead-len(cur)]()
		default:
			// 查找栏打开且有输入时，结果行标出命中的片段。
			a.trackRow(cur, i-lead, covers, pid, a.searchWords())
		}
	})
	if pin != nil {
		list.Header(func(item any) bool { return item == "pin" })
	}
	list.Key(a.route).
		Style(style.Grow(1), a.pagePadding(top+padTop, pagePad-12, bottom+32)).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
	list.TrackScroll(a.pageScroll)
	a.trackList = list
}

// sameTrack reports whether two tracks are one: IDs are their source's.
func sameTrack(x, y *music.Track) bool {
	return x != nil && y != nil && x.ID == y.ID && x.Source == y.Source
}

// trackKey 区分不同来源的同号歌曲，列表与行键不会互相顶掉。
type trackKey struct{ source, id string }

func (a *app) trackRow(tracks []music.Track, i int, covers bool, pid string, words []string) {
	a.trackRowPlay(tracks, i, covers, pid, false, words, func() { a.playTrackFrom(a.playSourceName(), tracks, i) })
}

// 列表可单独准备入队身份，行展示与菜单仍使用原始来源记录。
func (a *app) trackRowPlay(tracks []music.Track, i int, covers bool, pid string, ranked bool, words []string, play func()) {
	p := a.pal
	tr := &tracks[i]
	playing := ui.NewMemo(func() bool { return sameTrack(a.ps.track.Get(), tr) })
	selecting := a.trackSelectActive()
	selected := selecting && a.isTrackSelected(tr)
	// 歌曲行内有独立入口，以组合控件暴露子项，避免专辑和收藏被父按钮折叠。
	row := ui.ButtonBase().Key(trackKey{tr.Source, tr.ID}).Role(ui.RoleGroup).Style(style.Height(a.trackHeight), style.Padding(0, 12, 0, 12), style.Gap(trackColumnGap), style.Radius(6), style.Align(style.Center)).FocusRing(false).Label(tr.Name).
		ContextMenu(a.songItems(tr, pid))
	// 多选时整行是一个勾选框，子链接、收藏和拖放不能截走操作。
	if selecting {
		row.Role(ui.RoleCheckBox).Checked(selected).FocusRing(true)
	} else {
		row.Drag(tr)
	}
	var playHint string
	if !selecting && !tr.Unavailable {
		if a.insertOnPick() {
			playHint = T("Play one song, then resume the queue")
		} else if a.route.orderedCollection() {
			playHint = T("Play from here in order")
		}
	}
	a.trackFocus(row, tracks, i)
	hovered, focused := ui.NewSignal(false), ui.NewSignal(false)
	// 未喜欢的心形等指针在行上停稳约 100ms 再出现，快扫时不闪一列心形。
	rested, rest := rowRest()
	row.OnHover(func(in bool) { hovered.Set(in); rest(in) }).OnFocus(focused.Set)
	// 选中、播放中、悬停只亮一层，避免叠色。
	selectedLayer := func() bool { return selected }
	playingLayer := func() bool { return playing.Get() && !selected }
	hoverLayer := func() bool { return (hovered.Get() || focused.Get()) && !selected && !playing.Get() }
	if tr.Unavailable && !selecting {
		row.Style(ui.LiveOpacity(0.42))
	}
	if !selecting {
		a.wantLike(tr)
	}
	row.Children(func() {
		fadeLayer(p.accent.Alpha(0.12), selectedLayer, 6)
		fadeLayer(p.accent.Alpha(0.09), playingLayer, 6)
		followLayer(p.hover, hoverLayer, 6)
		searchActions := a.route.page == pageSearch && !selecting && !tr.Unavailable && tr.ShowID == ""
		var lead ui.Element
		if searchActions {
			lead = ui.ButtonBase().Key("play-now").Label(T("Play now")).Tooltip(playHint).OnClick(play)
		} else {
			lead = ui.Box()
		}
		lead.Style(style.Width(26), style.Height(32), style.Align(style.Center), style.Justify(style.Center))
		onLead := ui.NewSignal(false)
		lead.OnHover(onLead.Set)
		if playHint != "" {
			// 读屏仍能读到整行的播放方式，鼠标浏览歌名时不遮挡上一行。
			row.Description(playHint)
		}
		lead.Children(func() {
			ui.Dynamic(func() {
				switch {
				case selecting:
					a.trackSelectionMark(selected)
				case ranked:
					ink := p.muted
					if i < 3 {
						ink = a.reportBlue()
					}
					ui.Textf("%02d", i+1).Style(style.FontSize(17), style.FontWeight(700), style.FontFeatures("tnum"), style.TextColor(ink))
				case playing.Get():
					a.nowPlayingMark(tr, onLead)
				default:
					// 序号留在原位，播放键叠在它上面只换透明度：指针扫过时短暂交替，文字和命中区都不动。
					ready := func() bool { return (hovered.Get() || focused.Get()) && !tr.Unavailable }
					fade := ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 100 * time.Millisecond}})
					ui.Textf("%d", i+1).Style(style.FontSize(13), style.FontFeatures("tnum"), style.TextColor(p.faint),
						style.Opacity(func() float32 {
							if ready() {
								return 0
							}
							return 1
						}), fade).Tooltip(playHint)
					ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
						style.Align(style.Center), style.Justify(style.Center),
						style.Opacity(func() float32 {
							if ready() {
								return 1
							}
							return 0
						}), fade).Children(func() {
						ui.Icon(iconPlay).Style(style.Width(13), style.Height(13), style.TextColor(p.text)).Tooltip(playHint)
					})
				}
			})
		})
		if covers {
			a.cover(tr.Album.ImageURL, 96, trackArtSize, 5).Style(style.Width(a.trackCoverSize), style.Height(a.trackCoverSize))
		}
		ui.Column().Style(style.Grow(3), style.Basis(0), style.MinWidth(0), style.Gap(1)).Children(func() {
			name := func() style.Color {
				if playing.Get() {
					return p.accent
				}
				return p.text
			}
			title, version := tr.Name, ""
			if a.route.page == pageSearch || a.route.page == pageArtist || a.route.orderedCollection() {
				title, version = playbackTitle(tr.Name)
			}
			ui.Row().Style(style.Align(style.Center), style.Gap(6)).TooltipTruncated().Children(func() {
				a.markedText(title, words).Style(style.FontSize(func() float32 {
					if a.largeTrackRows() {
						return 15
					}
					return 14
				}), style.FontWeight(500), style.SingleLine(true), style.Shrink(1), style.MinWidth(0),
					style.TextColor(name), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}}))
				if version != "" {
					ui.Text(version).Style(style.FontSize(11), style.TextColor(p.muted), style.Padding(0, 4), style.Radius(3), style.SingleLine(true), style.MaxWidth(80), style.BorderWidth(1), style.BorderColor(p.hairline), style.NoShrink(true))
				}
			})
			// 窄窗没有独立专辑列，搜索结果仍要能分清同名的不同场次。
			if tr.Description != "" && (a.route.page != pageSearch || tr.Album.Name == "") {
				ui.Text(tr.Description).Style(style.FontSize(12.5), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(p.muted))
			} else {
				ui.Show(func() bool { return !a.showTrackColumns() }, func() {
					a.artistCredits(tr, p.muted, p.text, words, !selecting, a.route.page == pageSearch).Style(style.FontSize(12.5), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				})
			}
		})
		ui.Show(a.showTrackColumns, func() {
			a.artistCredits(tr, p.muted, p.text, words, !selecting).Style(style.Width(a.trackArtistWidth), style.FontSize(13), style.SingleLine(true)).TooltipTruncated()
		})
		// 专辑列与歌手列同进退：窄窗只留标题和歌手，避免同一行出现两套层级。
		ui.Show(a.showTrackColumns, func() {
			if selecting || tr.Album.ID == "" || !a.trackLib(tr).can("album") {
				a.markedText(tr.Album.Name, words).Style(style.Grow(2), style.Basis(0), style.MinWidth(0), style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true))
			} else {
				album := ui.ButtonBase().Key("album").Style(style.Grow(2), style.Basis(0), style.MinWidth(0), style.Height(32), style.Radius(4)).
					Label(tr.Album.Name).Tooltip(Tf("Go to Album: %s", tr.Album.Name))
				album.Style(style.TextColor(p.muted), style.Hover(style.TextColor(p.text)), style.Focused(style.TextColor(p.text)))
				album.Children(func() {
					a.markedText(tr.Album.Name, words).Style(style.Grow(1), style.MinWidth(0), style.FontSize(12.5), style.SingleLine(true))
				})
				album.OnClick(func() {
					a.openPage(route{page: pageAlbum, src: tr.Source, id: tr.Album.ID})
				})
			}
		})
		if a.route.page == pageSearch && a.settings.SearchAll {
			lib := a.trackLib(tr)
			source := lib.name()
			ui.Row().Style(style.Width(102), style.Align(style.Center), style.Gap(6)).TooltipTruncated().Children(func() {
				if pluginOf(lib) != nil || lib.id == local.ID {
					a.sourceIcon(lib, p.muted)
				}
				ui.Text(source).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			})
		}
		if a.route.page == pageRecent && a.localSearch.hasDates {
			at := a.recentAt[trackKey{tr.Source, tr.ID}].Local()
			ui.Show(a.showTrackColumns, func() {
				label, detail := "—", ""
				if !at.IsZero() {
					label, detail = i18n.Ago(at, ui.Current().Now()), at.Format("2006-01-02 15:04")
				}
				ui.Text(label).Style(style.Width(104), style.SingleLine(true), style.FontSize(12.5), style.TextColor(p.muted)).Tooltip(detail)
			})
		}
		a.rowHeart(row, tr, rested, selecting)
		if tr.PlayCount > 0 {
			ink := p.faint
			if ranked {
				ink = p.text
			}
			ui.Text(Tf("%d plays", tr.PlayCount)).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(ink), style.Width(76), style.TextAlign(style.End), style.SingleLine(true))
		}
		duration := func() {
			ui.Text(clock(tr.Length())).Style(style.FontSize(12.5), style.FontFeatures("tnum"), style.TextColor(p.faint), style.Width(52), style.TextAlign(style.End))
		}
		if searchActions {
			// 借用时长这一列，悬停时不推动曲名、来源和更多菜单。
			ui.Show(func() bool { return rested.Get() || row.FocusWithin() }, func() {
				ui.Row().Key("search-tools").Style(style.Width(52), style.Align(style.Center)).Children(func() {
					iconButton(iconPlayNext, 14, p.muted, T("Play Next")).Key("next").Style(style.Width(26)).Tooltip(T("Play Next")).OnClick(func() { a.queueSong(tr, true) })
					iconButton(iconShareCard, 15, p.muted, T("Share Card…")).Key("share").Style(style.Width(26)).Tooltip(T("Share Card…")).OnClick(func() { a.openShare(*tr) })
				})
			}, duration)
		} else {
			duration()
		}
		if selecting {
			ui.Box().Style(style.Width(30), style.NoShrink(true))
		} else {
			a.songMoreButton(tr, pid, 16, p.muted, Tf("More: %s", tr.Name), false).Style(style.Width(30), style.Height(32), style.NoShrink(true))
		}
	})
	row.OnClick(func() {
		if selecting {
			a.toggleTrackSelected(tr)
		} else if !tr.Unavailable {
			play()
		}
	})
}

func (a *app) rowHeart(row ui.Element, tr *music.Track, rested *ui.Signal[bool], selecting bool) {
	ui.Box().Style(style.Width(32), style.Height(32), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		if selecting {
			return
		}
		// Tab 从整行移到爱心时行本身会失焦，焦点仍在行内就要保留按钮。
		ui.Show(func() bool { return a.isLiked(tr) || row.FocusWithin() || rested.Get() }, func() {
			a.likeButton(tr, 15, a.pal.muted).Style(style.Enter(style.Opacity(0)),
				ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.Linear}}))
		})
	})
}

func (a *app) trackSelectionMark(selected bool) {
	p := a.pal
	box := ui.Box().Style(style.Width(18), style.Height(18), style.Radius(5), style.NoShrink(true))
	if selected {
		box.Style(style.Background(p.accent), style.Align(style.Center), style.Justify(style.Center)).Draw(func(p *ui.Painter, r ui.Rect) {
			if controlGlass(p) {
				glassHighlight(p, r, 5, 0.42, ui.Point{X: 0.25, Y: 0.12})
			}
		}).Children(func() {
			ui.Icon(iconCheck).Style(style.Width(12), style.Height(12), style.TextColor(p.onAccent))
		})
	} else {
		box.Style(style.BorderWidth(1.5), style.BorderColor(p.muted))
	}
}

// nowPlayingMark shows in the lead of the row of the track playing what it is
// doing: bars that follow the music, the button that pauses or resumes it
// under the pointer, a spinner once it has waited, or what failed.
func (a *app) nowPlayingMark(tr *music.Track, onLead *ui.Signal[bool]) {
	p := a.pal
	switch {
	case a.ps.err.Get() != "" && !a.pl.Feedback().FailedAhead():
		a.rowPlaybackFailure(tr)
	case a.ps.loading.Get() && a.markWaited.Get():
		ui.Spinner().Style(style.FontSize(11), style.TextColor(p.accent)).Label(T("Loading"))
	case a.ps.loading.Get():
		// 点歌后不到 200ms：行已亮起，等它开播，不画会让人误读的静止音柱。
	case onLead.Get():
		icon, label := iconPause, Tf("Pause: %s", tr.Name)
		if !a.ps.playing.Get() {
			icon, label = iconPlay, Tf("Resume: %s", tr.Name)
		}
		b := iconButtonWith(func() { ui.Icon(icon).Style(style.Width(13), style.Height(13)) }, 10, p.text, label)
		b.OnHover(onLead.Set)
		b.OnClick(func() { a.pl.TogglePlay() })
	default:
		a.nowPlayingBars(rowBarsNow(a.ps.playing.Get()))
	}
}

// nowPlayingBars is the three bars of the track playing, in the row's color:
// moving with the music, or at rest while it is paused.
func (a *app) nowPlayingBars(mode rowBarsMode) ui.Element {
	return ui.Box().Style(style.Width(16), style.Height(14)).Draw(func(p *ui.Painter, r ui.Rect) {
		if mode == rowBarsMoving {
			lv, live := a.pl.Levels()
			a.rowBars.step(p.Now(), lv, live)
		}
		drawRowBars(p, r, &a.rowBars, a.pal.accent, mode)
	})
}

// rowPlaybackFailure marks the row of the track that failed to play: the
// reason in its tooltip, and a click that does what would make it play.
func (a *app) rowPlaybackFailure(tr *music.Track) {
	fb := a.pl.Feedback()
	b := iconButtonWith(func() { ui.Icon(iconAlert).Style(style.Width(14), style.Height(14)) }, 10, alertInk, Tf("Playback failed: %s", tr.Name))
	b.Tooltip(a.playbackFailureTitle(fb.Failure) + " · " + a.playbackFailureDetail(fb))
	b.OnClick(func() { a.retryPlayback(fb) })
}

// sized names a cover by the size it shows at: the cache keeps it no bigger.
func sized(url string, px int) string {
	if url == "" {
		return ""
	}
	return fmt.Sprintf("%s#%d", url, px)
}

package app

import (
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 菜单每次打开都会重建条目，而把 SVG 栅格化成菜单图标并不便宜，按图标缓存一份共用。
var menuIcons sync.Map // map[*ui.SVG]*mygo.MenuIcon

// menuIcon 返回菜单条目用的图标。template 为 true，系统菜单按自身文字色染色，
// 亮色和暗色主题下都不需要另配图标。
func menuIcon(svg *ui.SVG) *mygo.MenuIcon {
	if ic, ok := menuIcons.Load(svg); ok {
		return ic.(*mygo.MenuIcon)
	}
	ic, err := mygo.NewMenuIconSVG(svg, true)
	if err != nil {
		return nil // 画不出来就不带图标，不影响菜单本身
	}
	menuIcons.Store(svg, ic)
	return ic
}

// copyText puts text on the clipboard; tests replace it.
var copyText = func(text string) error { return mygo.Clipboard.Write(transfer.TextData(text)) }

func (a *app) copyTrackList(tracks []music.Track) {
	lines := make([]string, 0, len(tracks))
	for _, tr := range tracks {
		line := tr.Name
		if artists := tr.ArtistNames(); artists != "" {
			line += " - " + artists
		}
		lines = append(lines, line)
	}
	if err := copyText(strings.Join(lines, "\n")); err != nil {
		ui.Current().Toast(T("Could not copy track list"))
		return
	}
	ui.Current().Toast(Tf("Copied %d tracks", len(lines)))
}

func (a *app) songMenu(tr *music.Track, size float32, color s.Color) ui.Element {
	// 播客和不可用曲目保留节目跳转、其他版本等专属入口。
	return a.songMoreButton(tr, "", size, color, T("More"), true)
}

// songMoreButton 的三点入口和曲目的右键一致，弹菜单，不打开侧栏；alignEnd 让菜单与按钮右对齐。
func (a *app) songMoreButton(tr *music.Track, pid string, size float32, color s.Color, label string, alignEnd bool) ui.Element {
	button := iconButton(iconMore, size, color, label)
	if a.nowPlaying.Peek() && a.npPane.Peek() == paneStage {
		return a.stageControlMenu(button, a.songItems(tr, pid))
	}
	if alignEnd {
		return button.PopoverMenuButton(a.songItems(tr, pid), ui.PopoverMenuButtonOptions{Placement: ui.Placement{Align: s.End}})
	}
	return button.Menu(a.songItems(tr, pid))
}

func (a *app) queueSong(tr *music.Track, next bool) {
	track := *tr
	if track.Source == "" {
		track.Source = a.trackLib(tr).id
	}
	if next {
		// 没有当前曲时 PlayNext 会直接开播，不能再提示等待下一首。
		hadCurrent := a.pl.Current() != nil
		a.pl.PlayNext(track)
		if hadCurrent {
			a.queueNotice(T("Playing next"))
		}
	} else {
		a.pl.EnqueueAll([]music.Track{track})
		a.queueNotice(T("Added to the queue"))
	}
}

// 播放中的歌曲操作只展开一层，和列表菜单共用入队、歌单、下载和导出逻辑。
func (a *app) playingSongMenu(tr *music.Track, p palette) {
	label := T("Song actions")
	open := ui.NewSignal(false)
	a.holdStageControls(open)
	more := iconButton(iconMore, 16, p.text, label).Key("song-actions").Tooltip(label).Style(s.Width(28), s.NoShrink(true))
	more.OnClick(func() { open.Set(!open.Peek()) })
	a.popover(more, open, func(panel ui.Element) {
		lib := a.trackLib(tr)
		pop := popoverColors(p.dark)
		if a.npDarkSurface() {
			a.npDarkGlass(panel)
		}
		panel.Style(s.Width(358), s.Padding(10), s.Gap(3), s.Background(pop.fill), s.Radius(16), s.BorderWidth(1), s.BorderColor(pop.edge),
			s.Shadow(s.BoxShadow{Y: 8, Blur: 26, Spread: -4, Color: s.RGBA(0, 0, 0, 0.28)}))
		button := func(label string, run func()) ui.Element {
			return pressGlass(ui.ButtonBase(), 8).Label(label).Tooltip(label).Style(s.Height(32), s.PaddingX(8), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(p.hover)), s.TextColor(p.text)).OnClick(func() {
				open.Set(false)
				run()
			})
		}
		ui.Row().Style(s.Gap(4)).Children(func() {
			top := func(label string, icon *ui.SVG, run func()) ui.Element {
				return button(label, run).Style(s.Height(56), s.Direction(s.Vertical), s.Gap(5), s.Grow(1), s.Basis(0)).Disabled(tr.Unavailable || lib == nil).Children(func() {
					ui.Icon(icon).Style(s.Width(17), s.Height(17), s.TextColor(p.accent))
					ui.Text(label).Style(s.FontSize(13), s.SingleLine(true))
				})
			}
			next := top(T("Play Next"), iconPlayNext, func() { a.queueSong(tr, true) })
			last := top(T("Add to Queue"), iconEnqueue, func() { a.queueSong(tr, false) })
			if !tr.Unavailable {
				a.enqueueHint(next, true, *tr)
				a.enqueueHint(last, false, *tr)
			}
			if lib.can("similar") {
				similar := top(T("Similar Songs"), iconSimilar, func() { a.openSimilar(lib, *tr) })
				a.similarHint(similar, tr, func() string { return T("Similar Songs") })
			}
		})
		// 整行一个入口，图标加文字，小窗也放得下；不挤占上面三个播放动作。
		if a.songDossierLib(tr) != nil {
			button(T("Song dossier"), func() { a.openSongDossier(*tr) }).Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Icon(iconNote).Style(s.Width(15), s.Height(15), s.TextColor(p.accent))
				ui.Text(T("Song dossier")).Style(s.FontSize(13), s.SingleLine(true))
			})
		}
		ui.Box().Style(s.Height(1), s.Background(pop.edge), s.Margin(3, 6))
		row := func(title string, actions func()) {
			ui.Row().Style(s.Align(s.Center), s.Gap(3)).Children(func() {
				ui.Text(title).Style(s.Width(70), s.SingleLine(true), s.PaddingStart(8), s.TextColor(p.muted), s.FontSize(12))
				actions()
			})
		}
		item := func(label, title string, run func()) ui.Element {
			return button(label, run).Style(s.MinWidth(0), s.Shrink(1)).Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
			})
		}
		ui.Show(func() bool {
			size := ui.Current().Size().Get()
			return !a.nowPlaying.Get() || !regularPlayingPane(a.npPane.Get()) || !playingCoverVisible(size.Width, size.Height-playerBarHeight) || a.npDrawer.Get() != 0
		}, func() {
			row(T("Share Card"), func() {
				edit := item(T("Edit lyric card"), T("Edit lyric card"), func() { a.openShare(*tr) })
				a.templateHint(edit, tr, T("Edit lyric card"))
			})
		})
		row(T("Copy"), func() {
			item(T("Copy Title"), T("Song title"), func() { copyText(tr.Name) })
			if names := tr.ArtistNames(); names != "" {
				item(T("Copy Title and Artists"), T("Title and artists"), func() { copyText(tr.Name + " - " + names) })
			}
			if tr.URL != "" {
				item(T("Copy Link"), T("Original link"), func() { copyText(tr.URL) })
			}
		})
		if lib.can("addToPlaylist") && !lib.signedOut() {
			row(T("Playlist"), func() {
				item(T("Add to Playlist…"), T("Add to Playlist…"), func() { a.openPlaylistPick(lib, "", *tr) })
				if a.settings.AIEnabled && a.settings.aiReady(a.settings.AICollectionModel) {
					item(T("AI Add to Playlist…"), T("AI Add to Playlist…"), func() { a.openAISuggestion(tr) })
				}
			})
		}
		if a.canDownload(tr) || tr.Album.ImageURL != "" {
			row(T("Save"), func() {
				if a.canDownload(tr) {
					download := item(T("Download…"), T("Download Song"), func() { a.download(*tr) })
					a.spaceHint(download, []music.Track{*tr}, nil)
				}
				if tr.Album.ImageURL != "" {
					item(T("Save Cover…"), T("Save Cover…"), func() { a.saveCover(tr) })
				}
			})
		}
		row(T("Stage"), func() {
			item(T("Export Stage Video…"), T("Export video…"), func() { a.openStageVideoExport(*tr) })
			item(T("Export Stage Video Now"), T("Export Stage Video Now"), func() { a.exportStageVideoNow() })
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 8})
}

// songItems builds the menu of what can be done with tr, behind its dots
// or a right click on its row: playing it next or last, copying its title, its title with its
// artists, or the link to its page, downloading it, opening its artists',
// album's or show's, and adding it to a playlist or taking it out of pid, the
// playlist it is listed in, if set; as far as its source can.
func (a *app) songItems(tr *music.Track, pid string) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		lib := a.trackLib(tr)
		matches := a.queuedMatches(a.id, []music.Track{*tr})
		m.Item(T("Play Next")).Icon(menuIcon(iconPlayNext)).Tooltip(a.queueMenuHint(true, matches)).Disabled(tr.Unavailable || lib == nil).OnClick(func() {
			a.queueSong(tr, true)
		})
		m.Item(T("Add to Queue")).Icon(menuIcon(iconEnqueue)).Tooltip(a.queueMenuHint(false, matches)).Disabled(tr.Unavailable || lib == nil).OnClick(func() {
			a.queueSong(tr, false)
		})
		// 档案靠前但排在两个播放动作之后；节目、缺 ID 和来源已离线的曲目不显示。
		if a.songDossierLib(tr) != nil {
			m.Item(T("Song dossier")).Icon(menuIcon(iconNote)).OnClick(func() {
				a.openSongDossier(*tr)
			})
		}
		// 灰显曲目不能直接点播，仍可从菜单选择来源提供的其他版本。
		if tr.Unavailable {
			if _, finder := a.alternativeSource(tr); finder != nil {
				m.Item(T("Other versions")).OnClick(func() {
					a.openAlternatives(tr)
				})
			}
		}
		// 相似歌曲属于歌曲自己，不属于播客单集；来源没有这个能力时不显示入口。
		if lib.can("similar") && tr.ShowID == "" {
			m.Item(T("Similar Songs")).Icon(menuIcon(iconSimilar)).OnClick(func() {
				a.openSimilar(lib, *tr)
			})
		}
		if tr.ShowID == "" {
			m.Item(T("Share Card…")).Icon(menuIcon(iconShareCard)).OnClick(func() {
				a.openShare(*tr)
			})
		}
		if tr.ShowID == "" {
			m.Item(T("Export Stage Video…")).Icon(menuIcon(iconExportVideo)).OnClick(func() {
				a.openStageVideoExport(*tr)
			})
		}
		// 直接导出只对正在播放的歌出现：它导出的是当前舞台的画面。
		if tr.ShowID == "" && sameTrack(a.pl.Current(), tr) {
			m.Item(T("Export Stage Video Now")).Icon(menuIcon(iconQuickExport)).OnClick(func() {
				a.exportStageVideoNow()
			})
		}
		m.Item(T("Copy Title")).Icon(menuIcon(iconCopyTitle)).OnClick(func() {
			copyText(tr.Name)
		})
		if names := tr.ArtistNames(); names != "" {
			m.Item(T("Copy Title and Artists")).Icon(menuIcon(iconCopyArtists)).OnClick(func() {
				copyText(tr.Name + " - " + names)
			})
		}
		if tr.URL != "" {
			m.Separator()
			m.Item(T("Copy Link")).Icon(menuIcon(iconLink)).OnClick(func() {
				copyText(tr.URL)
			})
		}
		// 下载与保存封面都是存到本机，排在一起；封面不依赖能不能取流。
		m.Separator()
		if a.canDownload(tr) {
			m.Item(T("Download…")).Icon(menuIcon(iconDownload)).OnClick(func() {
				a.download(*tr)
			})
		}
		a.saveCoverItem(m, tr)
		// Its artists', album's and show's pages, those the source has.
		if tr.ShowID == "" && lib != nil && (tr.Source == "" || tr.Source == lib.id) && len(tr.Artists) > 0 && (len(tr.Artists) > 1 || tr.Credits != nil) {
			m.Item(T("Collaborations")).Icon(menuIcon(iconCollab)).OnClick(func() { a.openCollaborations(lib, tr.Artists[0], tr) })
		}
		linked := tr.Album.ID != "" && lib.can("album") || tr.ShowID != "" && lib.can("show")
		for _, ar := range tr.Artists {
			linked = linked || ar.ID != "" && lib.can("artist")
		}
		if linked {
			m.Separator()
		}
		if tr.ShowID != "" && lib.can("show") {
			m.Item(T("Go to Podcast")).Icon(menuIcon(iconPodcast)).OnClick(func() {
				a.openPage(route{page: pageShow, src: lib.id, id: tr.ShowID})
			})
		}
		for _, ar := range tr.Artists {
			if ar.ID != "" && lib.can("artist") {
				m.Item(Tf("Go to Artist: %s", ar.Name)).Icon(menuIcon(iconUser)).OnClick(func() {
					a.openArtist(lib.id, ar.ID)
				})
			}
		}
		if tr.Album.ID != "" && lib.can("album") {
			m.Item(Tf("Go to Album: %s", tr.Album.Name)).Icon(menuIcon(iconAlbum)).OnClick(func() {
				a.openPage(route{page: pageAlbum, src: lib.id, id: tr.Album.ID})
			})
		}
		if a.settings.AIEnabled && a.settings.aiReady(a.settings.AICollectionModel) && lib.can("addToPlaylist") {
			m.Separator()
			m.Item(T("AI Add to Playlist…")).Icon(menuIcon(iconSparkles)).OnClick(func() {
				a.openAISuggestion(tr)
			})
		}
		a.playlistItems(m, tr, pid)
	}
}

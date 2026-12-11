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
		a.toast = T("Could not copy track list")
		return
	}
	a.toast = Tf("Copied %d tracks", len(lines))
}

func (a *app) songMenu(tr *music.Track, size float32, color s.Color) ui.Element {
	return a.songMoreButton(tr, "", size, color, T("More"))
}

// songMoreButton 的三点入口和曲目的右键一致，弹原生菜单，不打开侧栏。
func (a *app) songMoreButton(tr *music.Track, pid string, size float32, color s.Color, label string) ui.Element {
	button := iconButton(iconMore, size, color, label)
	if a.nowPlaying && a.npPane == paneStage {
		return a.stageControlMenu(button, a.songItems(tr, pid))
	}
	return button.Menu(a.songItems(tr, pid))
}

// songItems builds the right-click menu of tr: copying its title, its title with its
// artists, or the link to its page, downloading it, opening its artists',
// album's or show's, and adding it to a playlist or taking it out of pid, the
// playlist it is listed in, if set; as far as its source can.
func (a *app) songItems(tr *music.Track, pid string) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		lib := a.trackLib(tr)
		// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … }) (left as it is: the if has an init, an else, or leaves the function)
		if m.Item(T("Play Next")).Icon(menuIcon(iconNext)).Disabled(tr.Unavailable || lib == nil).Chosen() {
			next := *tr
			if next.Source == "" {
				next.Source = lib.id
			}
			a.pl.PlayNext(next)
			return
		}
		// 灰显曲目不能直接点播，仍可从菜单选择来源提供的其他版本。
		if tr.Unavailable {
			// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
			if _, finder := a.alternativeSource(tr); finder != nil && m.Item(T("Other versions")).Chosen() {
				a.openAlternatives(tr)
				return
			}
		}
		// 相似歌曲属于歌曲自己，不属于播客单集；来源没有这个能力时不显示入口。
		// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
		if lib.can("similar") && tr.ShowID == "" && m.Item(T("Similar Songs")).Icon(menuIcon(iconRadio)).Chosen() {
			a.openSimilar(lib, *tr)
			return
		}
		// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
		if tr.ShowID == "" && m.Item(T("Share Card…")).Icon(menuIcon(iconCopyImage)).Chosen() {
			a.openShare(*tr)
		}
		// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
		if tr.ShowID == "" && m.Item(T("Export Stage Video…")).Icon(menuIcon(iconDownload)).Chosen() {
			a.openStageVideoExport(*tr)
		}
		// 直接导出只对正在播放的歌出现：它导出的是当前舞台的画面。
		// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
		if tr.ShowID == "" && sameTrack(a.pl.Current(), tr) && m.Item(T("Export Stage Video Now")).Icon(menuIcon(iconDownload)).Chosen() {
			a.exportStageVideoNow()
		}
		m.Item(T("Copy Title")).Icon(menuIcon(iconCopy)).OnClick(func() {
			copyText(tr.Name)
		})
		// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
		if names := tr.ArtistNames(); names != "" && m.Item(T("Copy Title and Artists")).Icon(menuIcon(iconCopy)).Chosen() {
			copyText(tr.Name + " - " + names)
		}
		if tr.URL != "" {
			m.Separator()
			m.Item(T("Copy Link")).Icon(menuIcon(iconLink)).OnClick(func() {
				copyText(tr.URL)
			})
		}
		// 下载与保存封面都是存到本机，排在一起；封面不依赖能不能取流。
		m.Separator()
		// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
		if a.canDownload(tr) && m.Item(T("Download…")).Icon(menuIcon(iconDownload)).Chosen() {
			a.download(*tr)
		}
		a.saveCoverItem(m, tr)
		// Its artists', album's and show's pages, those the source has.
		linked := tr.Album.ID != "" && lib.can("album") || tr.ShowID != "" && lib.can("show")
		for _, ar := range tr.Artists {
			linked = linked || ar.ID != "" && lib.can("artist")
		}
		if linked {
			m.Separator()
		}
		// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
		if tr.ShowID != "" && lib.can("show") && m.Item(T("Go to Podcast")).Icon(menuIcon(iconPodcast)).Chosen() {
			a.openPage(route{page: pageShow, src: lib.id, id: tr.ShowID})
		}
		for _, ar := range tr.Artists {
			// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
			if ar.ID != "" && lib.can("artist") && m.Item(Tf("Go to Artist: %s", ar.Name)).Icon(menuIcon(iconUser)).Chosen() {
				a.openArtist(lib.id, ar.ID)
			}
		}
		// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
		if tr.Album.ID != "" && lib.can("album") && m.Item(Tf("Go to Album: %s", tr.Album.Name)).Icon(menuIcon(iconAlbum)).Chosen() {
			a.openPage(route{page: pageAlbum, src: lib.id, id: tr.Album.ID})
		}
		if a.settings.AIEnabled && a.settings.AIBaseURL != "" && a.settings.AIModel != "" && lib.can("addToPlaylist") {
			m.Separator()
			m.Item(T("AI Add to Playlist…")).Icon(menuIcon(iconSparkles)).OnClick(func() {
				a.openAISuggestion(tr)
			})
		}
		a.playlistItems(m, tr, pid)
	}
}

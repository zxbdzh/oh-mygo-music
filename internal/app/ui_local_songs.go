package app

import (
	"path/filepath"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

func (r route) localSongs() bool {
	return r.page == pageBrowse && r.src == local.ID && r.id == "songs"
}

// 行号随索引刷新而变化，只按完整路径恢复目录。已移除的目录回到全部歌曲。
func (a *app) localSongsPage(d *browseData) {
	all := d.page.Sections[0].Tracks
	tracks := all
	label := T("All Songs")
	selected := ""
	for _, f := range d.folders {
		if f.Path == d.folder {
			selected, label = f.Path, filepath.Base(f.Path)
			tracks = make([]music.Track, len(f.Rows))
			for i, row := range f.Rows {
				tracks[i] = all[row]
			}
			break
		}
	}
	d.folder = selected
	choose := func(path string) {
		if path == d.folder {
			return
		}
		d.folder = path
		a.exitTrackSelect()
		a.pageScroll.ScrollTo(0, 0)
		bump(a.pageRev)
	}
	p := a.pal
	a.collectionRows(func() []music.Track { return tracks }, func(result []music.Track, split bool) {
		actions := func() {
			a.playButtons(result)
			if len(result) > 0 && !a.trackSelectActive() {
				iconButton(iconWall, 17, p.muted, T("Browse as Wall")).Tooltip(T("Browse as Wall")).OnClick(func() { a.browseWall(label, result) })
			}
		}
		if !split {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Margin(0, 12, 12, 12)).Children(func() {
				pillButton(iconFolder, label, p.subtle, p.text).Label(T("Music Folders")).Style(s.MinWidth(0), s.Shrink(1)).Menu(func(menu *ui.Menu) {
					menu.Item(T("All Songs")).Checked(selected == "").OnClick(func() { choose("") })
					for _, f := range d.folders {
						menu.Item(filepath.Base(f.Path)).Subtitle(f.Path).Checked(selected == f.Path).OnClick(func() { choose(f.Path) })
					}
				})
				iconButton(iconPlus, 16, p.muted, T("Add a Music Folder")).Tooltip(T("Add Folder…")).OnClick(a.addMusicFolder)
				ui.Spacer()
				actions()
			})
			return
		}
		top, bottom := a.insets()
		ui.Column().Style(s.Width(detailPanelWidth), s.NoShrink(true), s.Margin(top+pageGap, 0, bottom+pageGap, pagePad), s.Gap(12)).Children(func() {
			pageTitle(T("Local Music")).Style(s.FontSize(24), s.SingleLine(true)).TooltipTruncated()
			ui.Row().Style(s.Align(s.Center), s.Gap(4), s.Wrap(true)).Children(actions)
			ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Text(T("Music Folders")).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
				iconButton(iconPlus, 16, p.muted, T("Add a Music Folder")).Tooltip(T("Add Folder…")).OnClick(a.addMusicFolder)
			})
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				row := func(path, name string, n int) {
					b := ui.ButtonBase().Key(path).Label(name).Checked(path == selected).Style(s.Height(38), s.PaddingX(8), s.Gap(8), s.Radius(7), s.Align(s.Center), s.TextColor(p.muted), s.Hover(s.Background(p.hover)), s.Checked(s.Background(p.selectedTint()), s.TextColor(p.accent)))
					if path != "" {
						b.Tooltip(path)
					}
					b.OnClick(func() { choose(path) }).Children(func() {
						ui.Icon(iconFolder).Style(s.Width(14), s.Height(14))
						ui.Text(name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(13))
						ui.Text(strconv.Itoa(n)).Style(s.FontSize(12))
					})
				}
				row("", T("All Songs"), len(all))
				for _, f := range d.folders {
					row(f.Path, filepath.Base(f.Path), len(f.Rows))
				}
			})
		})
	}, func() {
		if len(tracks) == 0 {
			a.empty(T("No music found"))
		}
	})
}

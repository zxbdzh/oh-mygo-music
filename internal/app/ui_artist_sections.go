package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// artistBio 是歌手页的简介：详情页单独给的字段优先，其次是歌手自带的简介。
func artistBio(d *artistData) string {
	if bio := strings.TrimSpace(d.page.Description); bio != "" {
		return bio
	}
	return strings.TrimSpace(d.page.Artist.Description)
}

// artistPartner 是一位合作人：与本页歌手同唱或署名词曲制作的人，以及他们的合作曲数。
type artistPartner struct {
	artist music.Artist
	works  int
}

// 别的音源、空名字和播客都不算；同一首只数一次，顺序按合作曲数从多到少。
func artistPartners(d *artistData, src string) []artistPartner {
	self := artistKey(d.page.Artist)
	if self == "" {
		return nil
	}
	people := map[string]*artistPartner{}
	order := map[string]int{}
	counted := map[string]bool{}
	credits := func(t *music.Track, others []music.Artist) bool {
		for _, other := range others {
			if artistKey(other) == self {
				return true
			}
		}
		return false
	}
	note := func(t *music.Track, others []music.Artist) {
		for _, other := range others {
			key := artistKey(other)
			if key == "" || key == self || strings.TrimSpace(other.Name) == "" {
				continue
			}
			if p := people[key]; p == nil {
				people[key] = &artistPartner{artist: other}
				order[key] = len(order)
			} else if p.artist.ImageURL == "" {
				p.artist.ImageURL = other.ImageURL
			}
			// 同一人在同一首里兼任多个角色只数一次；先到的简略署名会被后面的补全。
			pair := t.ID + "\x00" + key
			if counted[pair] {
				continue
			}
			counted[pair] = true
			people[key].works++
		}
	}
	for _, tracks := range [][]music.Track{d.page.Tracks, d.page.HotTracks} {
		for i := range tracks {
			t := &tracks[i]
			// 别的音源的曲目和播客不算；同一首在热门和普通列表里重复出现时不重复计。
			if t.ID == "" || t.ShowID != "" || t.Source != "" && t.Source != src {
				continue
			}
			if !credits(t, t.Artists) && (t.Credits == nil || !credits(t, t.Credits.Writers) && !credits(t, t.Credits.Producers)) {
				continue
			}
			note(t, t.Artists)
			if t.Credits != nil {
				note(t, t.Credits.Writers)
				note(t, t.Credits.Producers)
			}
		}
	}
	out := make([]artistPartner, 0, len(people))
	for _, p := range people {
		if p.works > 0 {
			out = append(out, *p)
		}
	}
	slices.SortFunc(out, func(x, y artistPartner) int {
		return cmp.Or(cmp.Compare(y.works, x.works), cmp.Compare(order[artistKey(x.artist)], order[artistKey(y.artist)]))
	})
	return out
}

// artistPartner 是一位合作人的入口：圆形头像、名字和合作曲数，点开对方的歌手页。
// 没有 ID 或音源不支持歌手页时只作展示，不可点。
func (a *app) artistPartner(p artistPartner) {
	ar := p.artist
	row := ui.ButtonBase().Key("artist-partner-"+ar.ID+ar.Name).Label(ar.Name).Tooltip(ar.Name).
		Style(style.Gap(8), style.Align(style.Center), style.Padding(4), style.Radius(8),
			style.Hover(style.Background(a.pal.hover)))
	if !a.can("artist") || ar.ID == "" {
		row.Disabled(true)
	} else {
		row.OnClick(func() {
			a.open(route{page: pageArtist, src: a.route.src, id: ar.ID})
		})
	}
	row.Children(func() {
		ui.Box().Style(style.Width(40), style.Height(40), style.NoShrink(true), style.Radius(999)).Children(func() {
			a.coverFillWith(ar.ImageURL, 160, 999, iconUser)
		})
		ui.Column().Style(style.Width(96), style.Gap(1)).Children(func() {
			// 名字和数量各限一行并截断，长名不把这一行撑宽。
			ui.Text(ar.Name).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true)).TooltipTruncated()
			ui.Text(i18n.Songs(p.works)).Style(style.FontSize(12), style.TextColor(a.pal.muted), style.SingleLine(true))
		})
	})
}

// artistLatestAlbum 只在每张专辑的发行日期都写成同一种可解析的完整日期时返回最新的一张。
// 日期缺失、格式不一或解析失败都返回 false：页面不声称「最新」，也不按年份乱排。
func artistLatestAlbum(albums []music.Album) (music.Album, bool) {
	if len(albums) == 0 {
		return music.Album{}, false
	}
	var latest music.Album
	var at time.Time
	for i, al := range albums {
		when, err := time.Parse("2006-01-02", strings.TrimSpace(al.Released))
		if err != nil {
			return music.Album{}, false
		}
		if i == 0 || when.After(at) {
			latest, at = al, when
		}
	}
	return latest, true
}

// artistShowcaseTier 按窗口高度给概览分档：0 宽裕，1 和 2 逐步收紧。
// 1243×790 原样只给正文首行留 15px；收紧后首屏至少留出一首完整可点的曲目。
// 窄窗分支不画概览，880×580 的六首不受影响。
func artistShowcaseTier() int {
	h := ui.Current().Size().Get().Height
	switch {
	case h >= 860:
		return 0
	case h >= 720:
		return 1
	}
	return 2
}

// artistShowcase 是页头下方的概览：热门曲预览、最新发行和已加载的合作人。
// 窄窗不画，列表里至少五首完整曲目可见；热门只来自音源单独给出的 HotTracks，不拿普通曲目顺序冒充。
func (a *app) artistShowcase(d *artistData) {
	// 窄窗不画概览，列表里至少五首完整曲目可见；窗口跨过断点时重新决定。
	ui.DynamicOn(compactCollection, func(compact bool) {
		if compact {
			return
		}
		a.artistShowcaseRows(d)
	})
}

// artistShowcaseRows 画概览本身，只在宽窗调用。
func (a *app) artistShowcaseRows(d *artistData) {
	hot := d.page.HotTracks
	latest, newest := artistLatestAlbum(d.page.Albums)
	partners := artistPartners(d, a.route.src)
	if len(hot) == 0 && len(partners) == 0 {
		return
	}
	// 高度不够时收紧概览：热门行数和最新发行预览一起缩，正文首屏至少留出一首完整曲目。
	ui.DynamicOn(artistShowcaseTier, func(tier int) {
		rows, cover, rowHeight := 5, float32(196), float32(44)
		switch tier {
		case 1:
			rows, cover, rowHeight = 4, 140, 40
		case 2:
			rows, cover, rowHeight = 3, 120, 40
		}
		ui.Column().Key("artist-showcase").Style(style.Margin(0, 12, 4, 12), style.Gap(12)).Children(func() {
			// 没有热门曲时最新发行不单独占一整排，回到完整列表里看。
			if len(hot) > 0 {
				ui.Row().Style(style.Gap(24), style.Align(style.Start)).Children(func() {
					ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
						a.section(T("Top songs")).Style(style.Margin(0, 0, 6, 0))
						for i := range min(rows, len(hot)) {
							a.artistHotRow(d, hot, i, rowHeight)
						}
					})
					if newest {
						ui.Column().Style(style.Width(cover), style.NoShrink(true)).Children(func() {
							a.section(T("Newest") + " · " + T("Albums")).Style(style.Margin(0, 0, 6, 0))
							a.albumCard(&latest)
						})
					}
				})
			}
			if len(partners) > 0 {
				ui.Row().Style(style.Gap(14), style.Align(style.Center)).Children(func() {
					// 合作人一行只作展示，星图入口在页头。
					ui.Text(T("Collaborations")).Style(a.collectionKindStyle(), style.NoShrink(true))
					for i := range min(3, len(partners)) {
						a.artistPartner(partners[i])
					}
				})
			}
		})
	})
}

// artistHotRow 是热门曲预览的一行：点行从热门列表播放，右键菜单与完整列表一致。
func (a *app) artistHotRow(d *artistData, hot []music.Track, i int, height float32) {
	p := a.pal
	tr := &hot[i]
	row := ui.ButtonBase().Key("artist-hot-"+tr.ID+"-"+strconv.Itoa(i)).Label(tr.Name).ContextMenu(a.songItems(tr, "")).
		Style(style.Height(height), style.Gap(10), style.Padding(0, 8), style.Radius(6), style.Align(style.Center),
			style.Hover(style.Background(p.hover)))
	row.Disabled(tr.Unavailable)
	row.OnClick(func() {
		// 队列仍是热门列表，来源位置记这首在页面曲目里的下标，找不到就指回页头。
		a.playTrackFrom(a.playSourceName(), hot, i)
		if a.playSource != nil {
			a.playSource.row = -1
			for j := range d.page.Tracks {
				if sameTrack(&d.page.Tracks[j], tr) {
					a.playSource.row = j
					break
				}
			}
		}
	})
	row.Children(func() {
		ui.Textf("%d", i+1).Style(style.Width(18), style.FontSize(13), style.FontFeatures("tnum"), style.TextColor(p.faint), style.TextAlign(style.Center))
		a.cover(tr.Album.ImageURL, 96, 36, 5).Style(style.NoShrink(true))
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(1)).Children(func() {
			ui.Text(tr.Name).Style(style.FontSize(14), style.FontWeight(500), style.SingleLine(true)).TooltipTruncated()
			if tr.Album.Name != "" {
				ui.Text(tr.Album.Name).Style(style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
			}
		})
		ui.Text(clock(tr.Length())).Style(style.FontSize(12.5), style.FontFeatures("tnum"), style.TextColor(p.faint))
	})
}

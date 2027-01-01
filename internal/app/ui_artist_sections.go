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
	"mygo-music/internal/local"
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

// 概览里合作人的头像一次只补查一位：每次都隔星图同样的间隔，接口出错或没有结果才整组停止。
// 有歌手搜索的音源只查同名的轻量条目，不拉整页歌手——开页后立刻拉整页会被平台限流。

// partnerAvatar 是合作人头像的地址：署名自带或已载入的歌手页有图就直接用，否则用补查到的。
func (a *app) partnerAvatar(d *artistData, ar music.Artist) string {
	if ar.ImageURL != "" {
		return ar.ImageURL
	}
	if got := a.library.artists[ar.ID]; got != nil && got.page != nil && got.page.Artist.ImageURL != "" {
		return got.page.Artist.ImageURL
	}
	return d.partnerAvatars[ar.ID]
}

// partnerAvatars 给概览里画出来的合作人补查头像：只发一位的请求，结果回来后由重建接着排下一位。
// 走只读入口，不弹登录框，不写搜索记录，也不写对方的歌手页。
func (a *app) partnerAvatars(d *artistData, shown []artistPartner) {
	lib := a.library
	current := func() bool {
		return a.route.page == pageArtist && a.route.src == lib.id && a.library == lib && lib.artists[a.route.id] == d
	}
	if !current() || d.avatarBusy || d.avatarStop || lib.id == local.ID || !lib.can("artist") {
		return
	}
	for _, p := range shown {
		ar := p.artist
		if ar.ID == "" || a.partnerAvatar(d, ar) != "" {
			continue
		}
		if _, tried := d.partnerAvatars[ar.ID]; tried {
			continue
		}
		id, name, src := ar.ID, ar.Name, lib.src
		bySearch := canSearchKind(lib, music.SearchArtists)
		d.avatarBusy = true
		sessionAfter(collabAvatarGap, func() {
			if !current() {
				// 页面已换：这次不查，留给回到本页时的重建重新排。
				d.avatarBusy = false
				return
			}
			if d.tab == artistAlbums || a.partnerAvatar(d, ar) != "" {
				// 排队期间已切到专辑页或图已到手：这次不查，让重建接着排下一位。
				d.avatarBusy = false
				bump(a.pageRev)
				return
			}
			go func() {
				var url string
				var answered bool
				if bySearch {
					// 只认 ID 非空且与本人相同的条目，同名的人不算，也不回退整页。
					if res, err := src.Search(name, music.SearchArtists, 0); err == nil && res != nil {
						answered = true
						for _, got := range res.Artists {
							if got.ID != "" && got.ID == id {
								url = got.ImageURL
								break
							}
						}
					}
				} else if data := catalogHintData(src, hintKey{page: pageArtist, id: id}); data.artist != nil {
					answered = true
					url = data.artist.Artist.ImageURL
				}
				a.post(func() {
					d.avatarBusy = false
					if !current() {
						return
					}
					if !answered {
						// 接口失败或没结果：整组停下，不拿别人的图顶替。
						d.avatarStop = true
						bump(a.pageRev)
						return
					}
					if d.partnerAvatars == nil {
						d.partnerAvatars = map[string]string{}
					}
					// 结果已回来但没有同 ID 的图：记空值当作这人无图，接着排下一位。
					d.partnerAvatars[id] = url
					bump(a.pageRev)
				})
			}()
		})
		return
	}
}

// nameInitial 是名字的首字，圆形头像里没有图时用它占位。
func nameInitial(name string) string {
	for _, r := range strings.TrimSpace(name) {
		return strings.ToUpper(string(r))
	}
	return ""
}

// artistPartner 是一位合作人的入口：圆形头像、名字和合作曲数，点开对方的歌手页。
// 没有 ID 或音源不支持歌手页时只作展示，不可点。
func (a *app) artistPartner(d *artistData, p artistPartner) {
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
		ui.Box().Style(style.Position(style.Relative), style.Width(40), style.Height(40), style.NoShrink(true), style.Radius(999), style.Background(a.pal.hover),
			style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			// 没有头像时先画姓名首字，图到了再盖在上面。
			ui.Text(nameInitial(ar.Name)).Style(style.FontSize(16), style.FontWeight(600), style.TextColor(a.pal.muted))
			if url := a.partnerAvatar(d, ar); url != "" {
				bmp := ui.NewMemo(func() *ui.Bitmap { return bitmap(a.art.watch(sized(url, 160), false)) })
				artImage(bmp.Get, 999, nil)
			}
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
	if len(hot) == 0 && len(partners) == 0 && !newest {
		return
	}
	// 只给实际画出来的合作人补头像：有热门曲时他们只占一行三位。
	shown := min(4, len(partners))
	if len(hot) > 0 {
		shown = min(3, len(partners))
	}
	a.partnerAvatars(d, partners[:shown])
	ui.DynamicOn(artistShowcaseTier, func(tier int) {
		rows, rowHeight := 5, float32(44)
		switch tier {
		case 1:
			rows, rowHeight = 4, 40
		case 2:
			rows, rowHeight = 3, 40
		}
		ui.Column().Key("artist-showcase").Style(style.Margin(0, 12, 4, 12), style.Gap(12)).Children(func() {
			// 概览只有两种形状：最新发行单列通栏；左栏最新发行，右侧热门或合作人二选一。
			// 热门只来自音源单独给出的 HotTracks，没有就不拿普通曲目充数。
			if newest && len(hot) == 0 && len(partners) == 0 {
				ui.Column().Style(style.Gap(6)).Children(func() {
					a.section(T("Latest release"))
					a.artistNewestCard(&latest, 132)
				})
			} else {
				ui.Row().Style(style.Gap(24), style.Align(style.Start)).Children(func() {
					if newest {
						ui.Column().Style(style.Width(func() float32 { return min(400, a.pageWidth()*.36) }), style.NoShrink(true)).Children(func() {
							a.section(T("Latest release")).Style(style.Margin(0, 0, 6, 0))
							a.artistNewestCard(&latest, float32(rows)*rowHeight)
						})
					}
					ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
						if len(hot) > 0 {
							a.section(T("Top songs")).Style(style.Margin(0, 0, 6, 0))
							for i := range min(rows, len(hot)) {
								a.artistHotRow(d, hot, i, rowHeight)
							}
							return
						}
						if len(partners) == 0 {
							return
						}
						// 合作人最多四位：主区够宽时排两列，窄了每行一位自动换行。
						a.section(T("Collaborators")).Style(style.Margin(0, 0, 6, 0))
						ui.Row().Style(style.Wrap(true), style.Gap(14), style.GapY(6)).Children(func() {
							for i := range min(4, len(partners)) {
								ui.Box().Style(style.Width(func() style.Length {
									if a.pageWidth() > 850 {
										return style.Percent(48)
									}
									return style.Percent(100)
								})).Children(func() { a.artistPartner(d, partners[i]) })
							}
						})
					})
				})
				// 有热门时合作人仍单独一行只作展示，星图入口在页头，这里不再重复标题。
				if len(hot) > 0 && len(partners) > 0 {
					ui.Row().Style(style.Gap(14), style.Align(style.Center)).Children(func() {
						for i := range min(3, len(partners)) {
							a.artistPartner(d, partners[i])
						}
					})
				}
			}
		})
	})
}

// artistNewestCard 是概览左栏的最新发行卡：左方封面、右边纵排日期与标题，
// 专辑曲目已加载且至少一首可播时再加播放键。height 与右侧热门行数对齐。
func (a *app) artistNewestCard(latest *music.Album, height float32) {
	p := a.pal
	coverSize := max(40, height*.7)
	// 整卡底色用封面主色混主题底，不用局部光晕；封面没取到色时退回次要按钮底。
	ui.DynamicOn(func() *artwork {
		if !a.settings.CoverBackdrop || latest.ImageURL == "" {
			return nil
		}
		return a.art.watch(sized(latest.ImageURL, 600), false)
	}, func(tint *artwork) {
		fill := p.subtle
		if tint != nil && !tint.failed {
			fill = p.bg.Mix(tint.tint, .22)
		}
		r := route{page: pageAlbum, src: a.route.src, id: latest.ID}
		var cover ui.Element
		// 外层是普通容器：专辑详情按钮铺满整卡，播放键作为并列兄弟浮在右下角，
		// 两者都能被无障碍树独立读到，播放键的点击也不会落到详情按钮上。
		ui.Box().Key("artist-newest").Style(style.Position(style.Relative), style.Height(height), style.Radius(18),
			style.Overflow(style.Clip), style.Background(fill)).Children(func() {
			detail := ui.ButtonBase().Label(T("Album")+" · "+latest.Name).
				Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
					style.Padding(14), style.Gap(14), style.Align(style.Center))
			if !a.can("album") {
				// 音源不支持专辑页时整卡不可点，只作展示。
				detail.Disabled(true)
			} else {
				detail.OnClick(func() {
					a.flyFrom(cover, latest.ImageURL, r, a.albums[latest.ID] != nil && a.albums[latest.ID].album != nil)
					a.open(r)
				})
			}
			detail.Children(func() {
				cover = ui.Box().Style(style.Width(coverSize), style.Height(coverSize), style.NoShrink(true), style.Radius(10),
					style.Overflow(style.Clip), a.coverShadow(latest.ImageURL)).Children(func() {
					a.coverFillWith(latest.ImageURL, 600, 10, iconAlbum)
				})
				if !ui.Current().Preferences().ReduceMotion {
					cover.Style(style.Hover(style.Scale(1.03)), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
				}
				a.flyCard(cover, r, latest.ImageURL)
				ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(4)).Children(func() {
					ui.Text(latest.Released).Style(style.FontSize(12), style.TextColor(p.faint), style.SingleLine(true)).TooltipTruncated()
					ui.Text(latest.Name).Style(collectionTitleStyle(min(26, max(16, height*.11))), style.MaxLines(3), style.LineHeight(1.2)).TooltipTruncated()
				})
			})
			// 只有确切可播（曲目已加载且至少一首可播）才给入口，队列来源指向专辑本身。
			if ad := a.albums[latest.ID]; ad != nil && ad.album != nil && slices.ContainsFunc(ad.album.Tracks, func(t music.Track) bool { return !t.Unavailable }) {
				tracks := ad.album.Tracks
				iconButton(iconPlay, 16, p.text, Tf("Play %s", latest.Name)).Key("artist-newest-play").
					Style(style.Position(style.Absolute), style.Right(10), style.Bottom(10)).OnClick(func() {
					a.playQueueFromRoute(r, latest.Name, tracks, firstPlayable(tracks))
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
		ui.Textf("%d", i+1).Style(style.Width(28), style.FontSize(20), style.FontWeight(700), style.FontFeatures("tnum"), style.TextColor(p.muted), style.TextAlign(style.Center))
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

package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 歌曲档案只读入口快照和本音源已载入的曲目：署名、资料行和关联作品都来自模型，
// 页面自己不发起查询、不播放、不改队列；点关联作品只打开下一份档案。

// songDossierPage 是整页渲染：快照缺失时只说明没有资料，不去别处补查。
func (a *app) songDossierPage() {
	seed, ok := a.library.dossiers[a.route.id]
	if !ok || seed.ID == "" {
		a.centered(T("Song details unavailable"), nil)
		return
	}
	// 模型每构建一次页面算一遍；档案页没有逐帧动效，不会随动画反复遍历音源。
	tr, works := a.library.songDossier(seed)
	people := albumCreditsOf([]music.Track{tr}).people
	lib := a.library

	a.scrollPage(func() {
		// 只有演唱者、没有词曲或制作等额外角色时，署名区只是复述左边的演唱者。
		extra := false
		for _, person := range people {
			for _, role := range person.roles {
				if role != albumCreditRoles()[0] {
					extra = true
				}
			}
		}
		// 没有额外署名也没有关联作品时用横向的简洁档案，不留空着的右栏。
		plain := !extra && len(works) == 0
		ui.DynamicOn(func() dossierLayout { return dossierLayout{wide: a.wideDossier(), plain: plain} }, func(l dossierLayout) {
			wide := l.wide && !l.plain
			// 资料块在宽窗落在封面下方，窄窗落在封面右侧；顶部留白随排法变。
			info := func(top float32) {
				ui.Column().Style(style.Margin(top, 0, 0, 0), style.MinWidth(0)).Children(func() {
					ui.Text(lib.name()+" · "+T("Song dossier")).Style(a.collectionKindStyle(), style.Margin(0, 0, 5, 0)).TooltipTruncated()
					ui.Text(tr.Name).Style(collectionTitleStyleDyn(func() float32 { return a.dossierTitleSize(wide) }), style.MaxLines(2)).TooltipTruncated()
					ui.Column().Style(style.MarginTop(8), style.Gap(5)).Children(func() { a.dossierInfo(tr) })
					a.dossierCollabEntry(tr)
				})
			}
			header := func() {
				ui.DynamicOn(func() float32 { return a.dossierCoverSize(wide) }, func(cover float32) {
					art := func() {
						a.dossierCover(tr.Album.ImageURL, tr.Name, cover, 9, 600).Style(a.coverShadow(tr.Album.ImageURL))
					}
					if wide {
						ui.Column().Children(func() {
							art()
							info(14)
						})
						return
					}
					// 窄窗横排：左侧方封面，右侧标题与资料，下方内容才看得见。
					ui.Row().Style(style.Gap(16), style.Align(style.Start)).Children(func() {
						ui.Box().Style(style.Width(cover), style.NoShrink(true)).Children(art)
						ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() { info(0) })
					})
				})
			}
			body := func() {
				if len(people) > 0 && !l.plain {
					ui.Column().Key("dossier-credits").Style(style.Gap(12)).Children(func() {
						ui.Text(T("Credits")).Style(style.FontSize(17), style.FontWeight(650), style.SingleLine(true))
						// 窄窗换行成多列；只有一位署名者也照样列出。
						ui.Row().Style(style.Wrap(true), style.GapX(28), style.GapY(14)).Children(func() {
							for _, person := range people {
								a.albumCreditChip(person)
							}
						})
					})
				}
				if len(works) > 0 {
					ui.Column().Key("dossier-works").Style(style.Gap(4), style.Margin(28, 0, 0, 0)).Children(func() {
						ui.Text(T("Related tracks · already loaded")).Style(style.FontSize(17), style.FontWeight(650), style.SingleLine(true), style.Margin(0, 0, 8, 0))
						for i := range works {
							a.dossierWorkRow(works[i].track, works[i].reason)
						}
					})
				}
			}
			if !wide {
				ui.Column().Style(style.Gap(18)).Children(func() {
					header()
					body()
				})
				return
			}
			left := func() float32 { return max(a.dossierCoverSize(true), 240) }
			ui.Row().Style(style.Gap(40), style.Align(style.Start)).Children(func() {
				ui.Column().Style(style.Width(left), style.NoShrink(true)).Children(func() { header() })
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() { body() })
			})
		})
	})
}

// wideDossier 报告窗口是否够宽放双栏：左侧封面与资料，右侧署名与关联作品。
func (a *app) wideDossier() bool {
	size := ui.Current().Size().Get()
	return size.Width-a.sidebarWidth(size.Width) >= 900 && size.Height >= 560
}

// dossierLayout 是档案页此刻的排法：宽窗且有署名或关联作品时才分两栏。
type dossierLayout struct{ wide, plain bool }

// dossierCoverSize 是封面的边长：窄窗取 120–148 的方封面，和右侧资料横排。
func (a *app) dossierCoverSize(wide bool) float32 {
	w := a.pageWidth()
	if wide {
		return min(260, max(180, w*.28))
	}
	return min(148, max(120, w*.2))
}

// dossierTitleSize 让标题字号跟着可用宽度走，宽窗不放大到超出封面栏。
func (a *app) dossierTitleSize(wide bool) float32 {
	if wide {
		return min(32, max(24, a.dossierCoverSize(true)*.13+8))
	}
	return min(24, max(20, a.pageWidth()*.04))
}

// dossierCover 画封面；音源没给图时用歌名首字，不猜封面。
func (a *app) dossierCover(url, name string, size, radius float32, px int) ui.Element {
	if url != "" {
		return a.coverWith(url, px, size, radius, iconNote)
	}
	// 没有图时用已有的首字占位和主题浅底，不按名字算颜色。
	p := a.pal
	return ui.Box().Style(style.Width(size), style.Height(size), style.Radius(radius), style.NoShrink(true),
		style.Background(p.hover), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		if initial := nameInitial(name); initial != "" {
			ui.Text(initial).Style(style.FontSize(size*.36), style.FontWeight(600), style.TextColor(p.muted))
			return
		}
		ui.Icon(iconNote).Style(style.Width(size*.3), style.Height(size*.3), style.TextColor(p.faint))
	})
}

// dossierInfo 是标题下的资料行：署名、专辑、发布日期、时长，以及音源明确给出的音质。
// 缺省的不补：没给发布日期或时长就不写这一行，音质没给就不写这一行。
func (a *app) dossierInfo(tr music.Track) {
	p := a.pal
	lib := a.library
	if len(tr.Artists) > 0 {
		ui.RichText(func() {
			for i, ar := range tr.Artists {
				if i > 0 {
					ui.Text(", ")
				}
				if ar.ID != "" && lib.can("artist") {
					a.link(ar.Name, p.text, p.muted, route{page: pageArtist, src: lib.id, id: ar.ID}, nil)
				} else {
					ui.Text(ar.Name)
				}
			}
		}).Style(style.FontSize(14), style.FontWeight(600), style.MaxLines(2)).Tooltip(artistNames(tr.Artists))
	}
	if tr.Album.Name != "" {
		if tr.Album.ID != "" && lib.can("album") {
			a.link(tr.Album.Name, p.muted, p.text, route{page: pageAlbum, src: lib.id, id: tr.Album.ID}, nil).
				Style(style.FontSize(13), style.SingleLine(true))
		} else {
			ui.Text(tr.Album.Name).Style(style.FontSize(13), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
		}
	}
	var meta []string
	if tr.Album.Released != "" {
		meta = append(meta, tr.Album.Released)
	}
	if tr.Length() > 0 {
		meta = append(meta, clock(tr.Length()))
	}
	if len(meta) > 0 {
		ui.Text(strings.Join(meta, " · ")).Style(a.collectionMetaStyle(), style.SingleLine(true)).TooltipTruncated()
	}
	// 只列音源明确给出的档位；没给且可播时整行省略，不留空标签。
	if tr.Unavailable || len(tr.Qualities) > 0 {
		ui.Text(Tf("Available quality: %s", a.searchQualities(&tr))).Style(a.collectionMetaStyle(), style.SingleLine(true)).TooltipTruncated()
	}
}

// dossierCollabEntry 按能力给合作星图入口：只在音源能看歌手、且这首歌有带 ID 的演唱者时出现。
// 入口本身不补查，点击后的星图页才按它自己的规则取数。
func (a *app) dossierCollabEntry(tr music.Track) {
	lib := a.library
	if !lib.can("artist") {
		return
	}
	var seed *music.Artist
	for i, ar := range tr.Artists {
		if ar.ID != "" {
			seed = &tr.Artists[i]
			break
		}
	}
	if seed == nil {
		return
	}
	artist, track := *seed, tr
	pillButton(iconCollab, T("Collaborations"), a.pal.subtle, a.pal.text).Key("collaborations").Label(T("Collaborations")).
		Style(style.Margin(10, 0, 0, 0), style.Height(30), style.Padding(0, 10), style.AlignSelf(style.Start)).
		OnClick(func() { a.openCollaborations(lib, artist, &track) })
}

// dossierWorkRow 是一首关联作品：小封面、歌名、署名和它与这首歌的依据。点击只打开它的档案。
func (a *app) dossierWorkRow(tr music.Track, reason string) {
	p := a.pal
	ui.ButtonBase().Key("dossier-work-"+tr.ID).Label(tr.Name).
		Style(style.Align(style.Center), style.Gap(12), style.Padding(4, 8), style.Radius(8), style.Hover(style.Background(p.hover))).
		OnClick(func() { a.openSongDossier(tr) }).
		Children(func() {
			a.dossierCover(tr.Album.ImageURL, tr.Name, 44, 6, 96)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(tr.Name).Style(style.FontSize(14), style.SingleLine(true)).TooltipTruncated()
				// 依据里已经写明的人不再重复署名；整名与依据的分段原样比较，不拆姓名猜身份。
				named := strings.Split(reason, " · ")
				var others []string
				for _, ar := range tr.Artists {
					if name := strings.TrimSpace(ar.Name); name != "" && !slices.Contains(named, name) {
						others = append(others, name)
					}
				}
				note := reason
				if len(others) > 0 {
					note = strings.Join(others, ", ") + " · " + reason
				}
				ui.Text(note).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
			})
			// 轻量箭头只提示这一行点开的是下一份档案。
			ui.Icon(iconForward).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(p.faint))
		})
}

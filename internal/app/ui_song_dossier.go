package app

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 歌曲档案由模型给出入口快照、已载入曲目和按需补查的同源资料；页面自己不发查询、不播放、
// 不改队列，点关联作品只打开下一份档案。
// songDossierPage 是整页渲染：快照缺失时只说明没有资料，不去别处补查。
func (a *app) songDossierPage() {
	seed, ok := a.library.dossiers[a.route.id]
	if !ok || seed.ID == "" {
		a.centered(T("Song details unavailable"), nil)
		return
	}
	// 模型每构建一次页面算一遍；档案页没有逐帧动效，不会随动画反复遍历音源。
	tr, works := a.library.songDossier(seed)
	people := dossierShownCredits(albumCreditsOf([]music.Track{tr}).people)
	lib := a.library
	// 补查只排队，不阻塞；歌词署名不写回 tr.Credits，缺哪个角色才另行呈现。
	e := a.enrichDossier(lib, tr, works)

	a.scrollPage(func() {
		lyric := dossierLyricLines(tr, e)
		listening := a.dossierListening(tr)
		// 只有真正撑得起右栏的资料才用双栏：一个歌手加一行小字不值得把头图拉到两端。
		rich := len(works) > 0 || len(people) >= 2
		empty := len(people) == 0 && len(lyric) == 0 && len(works) == 0 && listening == ""
		ui.DynamicOn(a.wideDossier, func(wide bool) {
			wide = wide && rich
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
				// 只有有内容的模块才画标题和区块；缺项不写「未提供」。
				if len(people) > 0 {
					ui.Column().Key("dossier-credits").Style(style.Gap(12)).Children(func() {
						ui.Text(T("Credits")).Style(style.FontSize(17), style.FontWeight(650), style.SingleLine(true))
						// 窄窗换行成多列；只有一位署名者也照样列出。
						ui.Row().Style(style.Wrap(true), style.GapX(28), style.GapY(14)).Children(func() {
							for _, person := range people {
								a.dossierCreditChip(person)
							}
						})
					})
				}
				if len(lyric) > 0 {
					ui.Column().Key("dossier-lyric-credits").Style(style.Gap(3), style.Margin(12, 0, 0, 0)).Children(func() {
						for _, line := range lyric {
							// 每个角色一行，名字多了自然换行，不在窄窗被截成半句。
							ui.Text(line).Style(style.FontSize(12), style.TextColor(a.pal.muted))
						}
					})
				}
				if len(works) > 0 {
					ui.Column().Key("dossier-works").Style(style.Gap(4), style.Margin(28, 0, 0, 0)).Children(func() {
						ui.Text(T("Related tracks")).Style(style.FontSize(17), style.FontWeight(650), style.SingleLine(true), style.Margin(0, 0, 8, 0))
						for i := range works {
							a.dossierWorkRow(works[i].track, works[i].reason)
						}
					})
				}
				if listening != "" {
					ui.Text(listening).Style(a.collectionMetaStyle(), style.Margin(20, 0, 0, 0), style.SingleLine(true)).TooltipTruncated()
				}
				a.dossierExplore(tr)
				a.dossierExtraState(e, lib, tr, works, empty)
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
	// 音源没报档位就不写这一行，不把「未提供」摆进档案。
	if len(tr.Qualities) > 0 && !tr.Unavailable {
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

// dossierCreditChip 是一位署名者和他在这首歌里的角色；没有头像时用姓名首字，不补查。
func (a *app) dossierCreditChip(person albumCredit) {
	p := a.pal
	ar := person.artist
	roles := strings.Join(person.roles, " / ")
	ui.Row().Key("dossier-credit-"+artistKey(ar)).Label(ar.Name+" · "+roles).
		Style(style.Align(style.Center), style.Gap(10), style.MinWidth(180), style.MaxWidth(260)).Children(func() {
		ui.Box().Style(style.Width(36), style.Height(36), style.NoShrink(true), style.Radius(999), style.Overflow(style.Clip),
			style.Background(p.hover), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			if ar.ImageURL != "" {
				a.coverFillWith(ar.ImageURL, 96, 999, iconUser)
				return
			}
			ui.Text(nameInitial(ar.Name)).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(p.muted))
		})
		ui.Column().Style(style.Gap(2), style.MinWidth(0)).Children(func() {
			if ar.ID != "" && a.library.can("artist") {
				a.link(ar.Name, p.text, p.muted, route{page: pageArtist, src: a.library.id, id: ar.ID}, nil).
					Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true)).TooltipTruncated()
			} else {
				ui.Text(ar.Name).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true)).TooltipTruncated()
			}
			ui.Text(roles).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
		})
	})
}

// dossierShownCredits 决定参与人员区列出谁：只有创作角色（词曲、制作）或核实过的头像才列。
// 仅有歌手身份、又没有头像的人标题下已经给过链接，不再在这里复述一遍。
func dossierShownCredits(people []albumCredit) []albumCredit {
	roles := albumCreditRoles()
	out := make([]albumCredit, 0, len(people))
	for _, person := range people {
		creative := false
		for _, role := range person.roles {
			if role == roles[1] || role == roles[2] {
				creative = true
				break
			}
		}
		if !creative && person.artist.ImageURL == "" {
			continue
		}
		out = append(out, person)
	}
	return out
}

// dossierLyricLines 只在结构化署名缺对应角色时补歌词头署名，按角色分行；
// 只有名字，不猜 ID、不跳转。
func dossierLyricLines(tr music.Track, e *dossierExtra) []string {
	if e == nil || e.credits == nil {
		return nil
	}
	roles := albumCreditRoles()
	names := func(list []music.Artist) string {
		var out []string
		for _, ar := range list {
			if name := strings.TrimSpace(ar.Name); name != "" {
				out = append(out, name)
			}
		}
		return strings.Join(out, ", ")
	}
	var lines []string
	if (tr.Credits == nil || len(tr.Credits.Writers) == 0) && names(e.credits.Writers) != "" {
		lines = append(lines, Tf("Lyric credits · %s: %s", roles[1], names(e.credits.Writers)))
	}
	if (tr.Credits == nil || len(tr.Credits.Producers) == 0) && names(e.credits.Producers) != "" {
		lines = append(lines, Tf("Lyric credits · %s: %s", roles[2], names(e.credits.Producers)))
	}
	return lines
}

// dossierExtraState 是补查状态的局部提示：补查中只写一行小字，失败给手动重试，
// 完全没有相关资料时才留一句说明；已有内容不清掉。
func (a *app) dossierExtraState(e *dossierExtra, lib *library, tr music.Track, works []dossierWork, empty bool) {
	busy, failed := e != nil && e.busy, e != nil && e.failed
	if !busy && !failed && !empty {
		return
	}
	ui.Column().Key("dossier-extra-state").Style(style.Gap(6), style.Margin(14, 0, 0, 0), style.AlignSelf(style.Start), style.MinWidth(0)).Children(func() {
		switch {
		case busy:
			ui.Text(T("Loading more details…")).Style(style.FontSize(12), style.TextColor(a.pal.muted), style.SingleLine(true))
		case failed:
			ui.Text(T("Couldn't load more details")).Style(style.FontSize(12), style.TextColor(a.pal.muted), style.SingleLine(true))
			actionButton(T("Retry")).Key("dossier-retry").OnClick(func() { a.retryDossier(lib, tr, works) })
		case empty:
			ui.Text(T("No further details for this song")).Style(style.FontSize(12), style.TextColor(a.pal.muted))
		}
	})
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
				// 依据里已经写明的人不再重复署名；只按整段比较，不拆姓名猜身份。
				_, who, _ := strings.Cut(reason, " · ")
				var others []string
				for _, ar := range tr.Artists {
					if name := strings.TrimSpace(ar.Name); name != "" && name != who {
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

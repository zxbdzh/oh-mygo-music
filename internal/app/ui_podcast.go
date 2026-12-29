package app

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// showData is what the app has of a show: what it is, and its episodes, as far
// as they have loaded. An episode is a track, which plays like any other.
type showData struct {
	show        *music.Show
	episodes    []music.Track
	related     []music.Show // 首屏附带的「猜你喜欢」
	page        paged
	refreshing  bool // the first page is being re-read after a chapter switch
	subscribing bool // a subscription or its end is on its way
	thenPlay    bool // its card's play button waits for it to load
}

// loadShow loads a show's page, unless it has.
func (a *app) loadShow(lib *library, id string) {
	d := lib.shows[id]
	if d == nil {
		d = &showData{}
		lib.shows[id] = d
	}
	if !d.page.loaded {
		a.loadEpisodes(lib, id)
	}
}

// loadEpisodes loads the next page of a show's episodes.
func (a *app) loadEpisodes(lib *library, id string) {
	d := lib.shows[id]
	if d.page.loading {
		return
	}
	d.page.loading, d.page.err = true, ""
	offset := len(d.episodes)
	epoch := lib.pageEpoch
	go func() {
		page, err := answered(lib.src.Show(id, offset))
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) || lib.shows[id] != d {
				return
			}
			defer bump(a.pageRev)
			d.page.loading = false
			if err != nil {
				d.page.err, d.thenPlay = a.problem(lib, err, T("Couldn't load this podcast"), "Podcast"), false
				return
			}
			a.sourceResult(lib, "Podcast", nil)
			show := page.Show
			d.show = &show
			d.episodes = append(d.episodes, page.Episodes...)
			if offset == 0 {
				d.related = page.Related
			}
			d.page.loaded, d.page.more = true, page.More && len(page.Episodes) > 0
			a.playLoaded(d)
		})
	}()
}

// resumeIndex finds the episode the source marked to resume from, or -1.
func resumeIndex(episodes []music.Track) int {
	for i := range episodes {
		if episodes[i].Resume || episodes[i].StartAt > 0 {
			return i
		}
	}
	return -1
}

// playEpisodes plays the episodes loaded, from the source's resume point when
// there is one, otherwise from the first that can play.
func (a *app) playEpisodes(d *showData) {
	if len(d.episodes) == 0 {
		return
	}
	start := resumeIndex(d.episodes)
	if start < 0 {
		start = 0
	}
	if a.resumeBook(d.episodes[start], func() { a.playQueueFrom(a.playSourceName(), d.episodes, start) }) {
		return
	}
	episodes := d.episodes
	// 点的就是正在播的那一章：接着当前秒数放，不退回本章开头。
	if cur := a.pl.Current(); cur != nil && sameTrack(cur, &d.episodes[start]) {
		if at := a.pl.Position().Milliseconds(); at > 0 {
			episodes = append([]music.Track(nil), d.episodes...)
			episodes[start].StartAt = at
			episodes[start].Resume = true
		}
	}
	a.playQueueFrom(a.playSourceName(), episodes, start)
}

// refreshShowOf re-reads a visited show page after playback moves to another
// episode, so "last heard" and the resume button are not a snapshot from when
// the page opened.
func (a *app) refreshShowOf(track music.Track) {
	if track.ShowID == "" {
		return
	}
	a.post(func() {
		for _, lib := range a.libs {
			if lib.id != track.Source {
				continue
			}
			if d := lib.shows[track.ShowID]; d != nil && d.page.loaded {
				a.refreshShow(lib, track.ShowID)
			}
			return
		}
	})
}

// refreshShow replaces a show's first page with a fresh read, keeping the pages
// already loaded after it.
func (a *app) refreshShow(lib *library, id string) {
	d := lib.shows[id]
	if d == nil || !d.page.loaded || d.page.loading || d.refreshing {
		return
	}
	d.refreshing = true
	epoch := lib.pageEpoch
	go func() {
		page, err := answered(lib.src.Show(id, 0))
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) || lib.shows[id] != d {
				return
			}
			d.refreshing = false
			if err != nil {
				return
			}
			show := page.Show
			d.show = &show
			var rest []music.Track
			if len(d.episodes) > len(page.Episodes) {
				rest = d.episodes[len(page.Episodes):]
			}
			d.episodes = append(append([]music.Track(nil), page.Episodes...), rest...)
			d.page.more = page.More
			if len(page.Related) > 0 {
				d.related = page.Related
			}
		})
	}()
}

// playShow plays a show's episodes from its first, from its card, once it and
// they have loaded.
func (a *app) playShow(lib *library, id string) {
	a.loadShow(lib, id)
	d := lib.shows[id]
	d.thenPlay = true
	a.playLoaded(d)
}

// playLoaded plays a show its card asked to play, once it can.
func (a *app) playLoaded(d *showData) {
	if d.thenPlay && d.show != nil && d.page.loaded {
		d.thenPlay = false
		a.playEpisodes(d)
	}
}

// toggleSubscribe subscribes the listener to a show, or unsubscribes them, at
// once, going back if the source refuses. Signed out, it asks the listener to
// sign in.
func (a *app) toggleSubscribe(lib *library, d *showData) {
	if d.show == nil || d.subscribing {
		return
	}
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	show := d.show
	sub := !show.Subscribed
	show.Subscribed, d.subscribing = sub, true
	id := show.ID
	epoch := lib.pageEpoch
	bump(a.pageRev)
	go func() {
		err := lib.src.SubscribeShow(id, sub)
		a.post(func() {
			d.subscribing = false
			if !a.libraryCurrent(lib, epoch) || lib.shows[id] != d {
				return
			}
			// 请求期间可能刷新过章节，结果也要同步到当前页持有的节目。
			defer bump(a.pageRev)
			if err != nil {
				d.show.Subscribed = !sub
				a.actionFailed(lib, err, T("That didn't work. Try again later."), "Subscribe Podcast")
				return
			}
			d.show.Subscribed = sub
			a.sourceResult(lib, "Subscribe Podcast", nil)
			lib.subscribed = slices.DeleteFunc(lib.subscribed, func(s music.Show) bool { return s.ID == id })
			// 成功只由按钮上的「已订阅」状态说明，不再弹提示。
			if sub {
				lib.subscribed = append([]music.Show{*d.show}, lib.subscribed...)
			}
		})
	}()
}

func (a *app) showPage() {
	p := a.pal
	id := a.route.id
	lib := a.library
	d := lib.shows[id]
	if d == nil {
		a.loadShow(lib, id)
		d = lib.shows[id]
	}
	if d.show == nil {
		if !d.page.loading {
			a.centered(d.page.err, func() { a.loadShow(lib, id) })
			return
		}
		s := a.pageShimmer()
		a.trackSkeleton(s, true, func() { a.playlistHeaderSkeleton(s) })
		return
	}
	show := d.show
	cur := a.pl.Current()
	info := func() {
		// Who publishes it opens their page, if the source has one.
		ui.RichText(func() {
			if show.Publisher != "" {
				if show.PublisherPage != "" {
					a.link(show.Publisher, p.muted, p.text, route{page: pageBrowse, id: show.PublisherPage}, nil)
				} else {
					ui.Text(show.Publisher)
				}
				if show.EpisodeCount > 0 {
					ui.Text(" · ")
				}
			}
			if n := show.EpisodeCount; n > 0 {
				ui.Text(episodeCount(n))
			}
		}).Style(style.FontSize(13), style.TextColor(p.muted))
		if desc := strings.TrimSpace(show.Description); desc != "" {
			ui.Text(strings.ReplaceAll(desc, "\n", " ")).Style(style.FontSize(12.5), style.TextColor(p.muted), style.MaxLines(2), style.LineHeight(1.45), style.Margin(2, 0, 0, 0)).TooltipTruncated()
		}
	}
	actions := func() {
		// 有续播章时大按钮直接写章节名，点一下从上次的位置开始。
		playLabel := T("Play")
		if i := resumeIndex(d.episodes); i >= 0 {
			playLabel = d.episodes[i].Name
		}
		a.playAction(playLabel).Key("play").Style(style.MaxWidth(style.Fill)).TooltipTruncated().OnClick(func() {
			a.playEpisodes(d)
		})
		a.resourceCommentsButton("show", show.ID, show.Name)
		if a.can("subscribeShow") {
			icon, label := iconPlus, T("Subscribe")
			if show.Subscribed {
				icon, label = iconCheck, T("Subscribed")
			}
			a.collectionAction(icon, label).Key("subscribe").Disabled(d.subscribing).OnClick(func() {
				a.toggleSubscribe(lib, d)
			})
		}
	}
	a.detailPage(func() {
		a.detailPanel(show.ImageURL, lib.name()+" · "+T("Podcast"), show.Name, info, actions)
	}, func(split bool) {
		a.scrollPage(func() {
			if !split {
				ui.Row().Style(style.Gap(18), style.Align(style.Center), style.Margin(0, 12, 8, 12)).Children(func() {
					ui.Box().Style(style.Width(collectionArtSize), style.Height(collectionArtSize), style.NoShrink(true), style.Radius(14), a.coverShadow(show.ImageURL)).Children(func() {
						a.coverFillWith(show.ImageURL, 600, 14, iconPodcast)
					})
					ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(collectionInfoGap)).Children(func() {
						ui.Text(T("Podcast")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.accent))
						pageTitle(show.Name).Style(style.MaxLines(2), style.LineHeight(1.2)).TooltipTruncated()
						info()
						ui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center), style.MarginTop(2)).Children(actions)
					})
				})
			}
			ui.Row().Style(style.Align(style.Center), style.Margin(0, 12, 8, 12)).Children(func() {
				a.section(T("Episodes")).Style(style.Margin(0), style.Grow(1))
				if len(d.episodes) > 0 && !a.trackSelectActive() {
					a.trackSelectButton()
				}
			})
			if a.trackSelectActive() && len(d.episodes) > 0 {
				a.trackSelectionBar(d.episodes)
			}
			for i := range d.episodes {
				a.episodeRow(d, i, cur)
			}
			a.pageFoot(func() paged { return d.page }, func() { a.loadEpisodes(lib, id) })
			if d.page.loaded && len(d.episodes) == 0 {
				a.empty(T("No episodes yet"))
			}
			// 猜你喜欢放在目录之后；来源没给就整段不出现。
			if len(d.related) > 0 {
				a.section(T("You might also like"))
				ui.Box().Style(a.cardGrid(len(d.related), 150), style.GapX(20), style.GapY(24), style.Margin(0, 12, 12, 0)).Children(func() {
					for i := range d.related {
						a.showCard(&d.related[i])
					}
				})
			}
		})
	})
}

// episodeCount says how many episodes there are.
func episodeCount(n int) string {
	if n == 1 {
		return T("1 episode")
	}
	return Tf("%d episodes", n)
}

// episodeRow is an episode in its show's list, which a click plays.
func (a *app) episodeRow(d *showData, i int, cur *music.Track) {
	p := a.pal
	tr := &d.episodes[i]
	playing := sameTrack(cur, tr)
	selecting := a.trackSelectActive()
	selected := selecting && a.isTrackSelected(tr)
	// 与歌曲行一致，普通状态让读屏能访问行内的收藏按钮。
	row := ui.ButtonBase().Role(ui.RoleGroup).Style(style.Height(60), style.Padding(0, 12, 0, 12), style.Gap(14), style.Radius(8), style.Align(style.Center)).
		Label(tr.Name).Disabled(tr.Unavailable && !selecting).ContextMenu(a.songItems(tr, ""))
	if selecting {
		row.Role(ui.RoleCheckBox).Checked(selected)
	}
	rested, rest := rowRest()
	row.OnHover(rest)
	switch {
	case selected:
		row.Style(style.Background(p.accent.Alpha(0.12)))
	case playing:
		row.Style(style.Background(p.accent.Alpha(0.08)))
	default:
		row.Style(style.Hover(style.Background(p.hover)))
	}
	if !selecting {
		a.wantLike(tr)
	}
	row.Children(func() {
		cover := tr.Album.ImageURL
		if cover == "" {
			cover = d.show.ImageURL
		}
		if selecting {
			a.trackSelectionMark(selected)
		}
		a.coverWith(cover, 96, 40, 6, iconPodcast)
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(3)).Children(func() {
			title := ui.Text(tr.Name).Style(style.FontSize(13.5), style.FontWeight(500), style.SingleLine(true))
			if !selecting {
				a.showHint(title, a.library, d.show, tr)
			}
			if playing {
				title.Style(style.TextColor(p.accent))
			}
			if tr.Published != "" {
				ui.Text(tr.Published).Style(style.FontSize(12), style.TextColor(p.muted))
			}
		})
		if playing && !selecting {
			onLead := ui.NewSignal(false)
			ui.Box().OnHover(onLead.Set).Children(func() {
				ui.Dynamic(func() { a.nowPlayingMark(tr, onLead) })
			})
		}
		a.rowHeart(row, tr, rested, selecting)
		ui.Text(clock(time.Duration(tr.Duration)*time.Millisecond)).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(p.muted))
	})
	row.OnClick(func() {
		if selecting {
			a.toggleTrackSelected(tr)
		} else {
			a.playTrackFrom(a.playSourceName(), d.episodes, i)
		}
	})
}

// showRow is a show in a list, opening its page.
func (a *app) showRow(show *music.Show) {
	p := a.pal
	row := ui.ButtonBase().Style(style.Padding(10, 12), style.Gap(14), style.Radius(10), style.Align(style.Center)).FocusRing(false).Label(show.Name)
	row.Style(style.Hover(style.Background(p.hover)))
	row.Children(func() {
		a.coverWith(show.ImageURL, 160, 64, 8, iconPodcast)
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(func() {
			ui.Text(show.Name).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
			var meta []string
			if show.Publisher != "" {
				meta = append(meta, show.Publisher)
			}
			if show.EpisodeCount > 0 {
				meta = append(meta, episodeCount(show.EpisodeCount))
			}
			ui.Text(strings.Join(meta, " · ")).Style(style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true))
			if show.Description != "" {
				ui.Text(show.Description).Style(style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true))
			}
		})
	})
	row.OnClick(func() {
		a.open(route{page: pageShow, id: show.ID})
	})
}

// showPane is what the episode playing is about, in Now Playing, in place of a
// song's lyrics.
func (a *app) showPane(tr *music.Track) {
	ui.ScrollView().Key(tr.ID).Style(style.Grow(1), style.Padding(4, 12, 48, 0)).Children(func() {
		desc := strings.TrimSpace(tr.Description)
		// 整本目录只在第一章附一份简介，避免长篇在会话文件中重复数千次。
		if q := a.pl.Queue(); desc == "" && a.inAudiobook() && len(q) > 0 && q[0].ShowID == tr.ShowID {
			desc = strings.TrimSpace(q[0].Description)
		}
		if desc == "" {
			desc = T("This episode has no description")
		}
		ui.Text(desc).Style(style.FontSize(15), style.LineHeight(1.7), style.TextColor(white.Alpha(0.75)))
	})
}

// loadSubscribed loads the shows the listener subscribes to, once.
func (a *app) loadSubscribed(lib *library) {
	if lib.subscribedOnce || lib.subscribedBusy {
		return
	}
	lib.subscribedBusy, lib.subscribedErr = true, ""
	epoch := lib.pageEpoch
	go func() {
		shows, err := lib.src.Shows()
		a.post(func() {
			if !a.libraryCurrent(lib, epoch) {
				return
			}
			defer bump(a.pageRev)
			lib.subscribedBusy = false
			if err != nil {
				lib.subscribedErr = a.problem(lib, err, T("Couldn't load your podcasts"), "Podcasts")
				return
			}
			a.sourceResult(lib, "Podcasts", nil)
			lib.subscribed, lib.subscribedOnce = shows, true
		})
	}()
}

// showsPage lists the shows the listener subscribes to.
func (a *app) showsPage() {
	lib := a.library
	if !lib.subscribedOnce && !lib.subscribedBusy {
		a.centered(lib.subscribedErr, func() { a.loadSubscribed(lib) })
		return
	}
	top, bottom := a.insets()
	ui.ScrollView().Key(a.route).TrackScroll(a.pageScroll).Style(style.Grow(1), a.pagePadding(top+pageGap, pagePad, bottom+48)).ScrollbarInsets(style.Pad(top, 0, bottom, 0)).Children(func() {
		a.heading(a.builtinTitle("shows"), "")
		if !lib.subscribedOnce {
			a.playlistCardsSkeleton(a.pageShimmer(), a.columns(150)*2, 150, true)
			return
		}
		if len(lib.subscribed) == 0 {
			a.empty(T("Podcasts you subscribe to will show here"), a.emptySearch("podcasts-empty-search"))
			return
		}
		q := ensureSignal(&lib.showFilter)
		a.shelfTools(q, T("Filter podcasts"), func() {
			ui.Text(T("Subscribed")).Style(style.FontWeight(600), style.FontSize(15))
		})
		ui.Dynamic(func() {
			shows := shelfMatches(q.Get(), lib.subscribed, func(show *music.Show) string { return show.Name + " " + show.Publisher })
			if len(shows) == 0 {
				a.empty(T("Nothing found"))
				return
			}
			ui.Box().Style(a.cardGrid(len(shows), 192), style.GapX(20), style.GapY(cardRowGap)).Children(func() {
				for i := range shows {
					a.showCard(&shows[i])
				}
			})
		})
	})
}

// showCard is a show's cover over its name and who publishes it.
func (a *app) showCard(show *music.Show) {
	id := show.ID
	lib := a.library
	card := a.coverCardWith(show.Name, show.ImageURL, iconPodcast, show.Publisher, func() { a.playShow(lib, id) }).OnClick(func() {
		a.open(route{page: pageShow, id: id})
	})
	a.showHint(card, lib, show, nil)
}

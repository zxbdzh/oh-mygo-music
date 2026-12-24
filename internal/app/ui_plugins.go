package app

import (
	"hash/fnv"
	"log"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
	"mygo-music/internal/plugin"
)

// 音源列表、添加入口、社区和详情都复用主窗口历史，详情只记录目标插件。
const (
	communityTab = "community"
	addSourceTab = "add-source"
	sourcePrefix = "source:"
)

// fetchCommunity lists a page of the plugins on GitHub; tests replace it.
var fetchCommunity = plugin.Community

// communityFresh is how long a list stays good. GitHub's search allows few
// requests a minute without the listener's token.
const communityFresh = time.Hour

// communityState is what the Plugins page has of the plugins on GitHub: those a
// search found, or all of them, a page at a time.
type communityState struct {
	rev      *ui.Signal[int]
	query    string    // what's written in the search field
	searched string    // what the list is of: "" for all
	at       time.Time // when its first page came, zero until it has
	list     []plugin.Listing
	pages    int // how many pages of it came
	paged    paged
	gen      int        // counts the lists asked for, for an answer about one before to be dropped
	box      ui.Element // the search field's input
}

// loadCommunity shows the list of the Community tab, asking GitHub for it anew
// unless it did a while ago.
func (a *app) loadCommunity() {
	d := &a.community
	if d.paged.loading || !d.at.IsZero() && time.Since(d.at) < communityFresh {
		return
	}
	a.searchCommunity(d.searched)
}

// searchCommunity lists the plugins query finds, all of them for "", from their
// first page.
func (a *app) searchCommunity(query string) {
	d := &a.community
	d.searched, d.list, d.pages, d.paged, d.at = strings.TrimSpace(query), nil, 0, paged{}, time.Time{}
	d.gen++
	a.moreCommunity()
}

// moreCommunity asks GitHub for the next page of the list.
func (a *app) moreCommunity() {
	d := &a.community
	if d.paged.loading {
		return
	}
	d.paged.loading, d.paged.err = true, ""
	bump(d.rev)
	query, gen := d.searched, d.gen
	page := d.pages + 1
	fetch := fetchCommunity // here, for a test may change it as one before it waits
	go func() {
		got, err := fetch(query, page)
		a.post(func() {
			if d.gen != gen {
				return // the list asked for since takes its place
			}
			defer bump(d.rev)
			d.paged.loading = false
			if err != nil {
				log.Printf("listing plugins: %v", err)
				d.paged.err = T("Couldn't load the plugins")
				return
			}
			if page == 1 {
				d.at = time.Now()
			}
			// The stars, which order the list, may have moved one already listed
			// onto this page.
			for _, l := range got.Listings {
				if !slices.ContainsFunc(d.list, func(m plugin.Listing) bool { return strings.EqualFold(m.Repo, l.Repo) }) {
					d.list = append(d.list, l)
				}
			}
			d.pages = page
			d.paged.loaded, d.paged.more = true, got.More && len(got.Listings) > 0
		})
	}()
}

// installedRepos are the repositories the plugins installed came from, in lower
// case, as GitHub takes owner/repo in any.
func (a *app) installedRepos() map[string]bool {
	repos := map[string]bool{}
	for _, lib := range a.allLibs {
		if p := pluginOf(lib); p != nil {
			if o := p.Origin(); o != nil {
				repos[strings.ToLower(o.Repo)] = true
			}
		}
	}
	return repos
}

// 音源管理和设置共用分类栏与搜索框。
func (a *app) pluginsPage() {
	p := a.pal
	ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(playerBarHeight)).Children(func() {
		a.settingsLayout(p, func() {
			ui.ScrollView().Key(a.route).TrackScroll(a.pageScroll).Style(style.Grow(1), style.MinHeight(0), a.pagePadding(pageGap, 24, 32)).Children(func() {
				var detail *library
				if id, ok := strings.CutPrefix(a.route.id, sourcePrefix); ok {
					for _, lib := range a.allLibs {
						if lib.id == id {
							detail = lib
							break
						}
					}
				}
				adding := a.route.id == communityTab || a.route.id == addSourceTab
				title := T("Sources and Plugins")
				if adding {
					title = T("Add Source")
				}
				if detail != nil {
					title = detail.name()
				}
				ui.Row().Style(style.Align(style.Center), style.Wrap(true), style.Gap(12), style.MarginBottom(12)).Children(func() {
					toolPageTitle(title).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.FontSize(23))
					if adding {
						actionButton(T("Installed")).OnClick(a.openPlugins)
					} else if detail == nil {
						pillButton(iconPlus, T("Add Source"), p.text, p.bg).OnClick(func() { a.open(route{page: pagePlugins, id: addSourceTab}) })
					}
				})
				switch {
				case detail != nil:
					if detail.id == local.ID && a.local != nil {
						a.localCard(detail, p)
					} else {
						a.pluginCard(detail, p)
					}
				case a.route.id == communityTab:
					a.communityPlugins(p)
				case a.route.id == addSourceTab:
					a.sourcePicker(p)
				default:
					a.installedPlugins(p)
				}
			})
		})
	})
}

func (a *app) sourcePicker(p palette) {
	settingsHeading(func(_ string, draw func()) { draw() }, T("Local Files"), iconFolder)
	settingsRowView(p, T("Music Folders"), T("Add the folders where your music lives"), func() {
		actionButton(T("Add Folder…")).Disabled(a.local == nil).OnClick(a.addMusicFolder)
	})
	ui.Row().Style(style.Margin(12, 0, 4, 0), style.Align(style.Center)).Children(func() {
		ui.Text(T("Online Platforms")).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(p.text))
		ui.Spacer()
		actionButton(T("Community")).OnClick(func() { a.open(route{page: pagePlugins, id: communityTab}) })
	})
	for _, platform := range []struct{ name, query string }{
		{"NetEase Cloud Music", "netease"}, {"QQ Music", "qq"}, {"Bilibili", "bilibili"}, {"Soda Music", "soda"},
	} {
		settingsRowView(p, T(platform.name), "", func() {
			actionButton(T("Find Plugins")).Label(Tf("Find %s plugins", T(platform.name))).OnClick(func() {
				a.community.query = platform.query
				a.searchCommunity(platform.query)
				a.open(route{page: pagePlugins, id: communityTab})
			})
		})
	}
	ui.Row().Style(style.Gap(8), style.MarginTop(4), style.Align(style.Center)).Children(func() {
		ui.Text(T("Other Ways to Add")).Style(style.FontSize(12), style.TextColor(p.muted))
		a.installMenu(p)
	})
}

// 仅打开目标音源的管理页，保留正在浏览和播放的音源。
func (a *app) openPluginDetails(lib *library) {
	a.showMain()
	a.open(route{page: pagePlugins, id: sourcePrefix + lib.id})
}

// communityPlugins is the plugins on GitHub, or those a search found, as cards
// with a button to install each, more loading as the page nears its end.
func (a *app) communityPlugins(p palette) {
	d := &a.community
	ui.Row().Style(style.Gap(16), style.Align(style.Center), style.Margin(0, 0, 18, 0)).Children(func() {
		ui.Text(T("Plugins made by others bring music from more places. Install only those you trust.")).
			Style(style.FontSize(13), style.TextColor(p.muted), style.LineHeight(1.45), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		a.communitySearch(p)
	})
	// 加载和翻页只替换结果，避免中断正在输入的关键词。
	ui.DynamicOn(ensureSignal(&d.rev).Get, func(int) { a.communityResults(p) })
}

func (a *app) communityResults(p palette) {
	d := &a.community
	switch {
	case !d.paged.loaded && d.paged.loading:
		s := a.pageShimmer()
		ui.Box().Style(a.cardGrid(0, 260), style.GapX(16), style.GapY(16)).Children(func() {
			for range 6 {
				s.bone(14).Style(style.Height(150))
			}
		})
	case !d.paged.loaded && d.paged.err != "":
		ui.Column().Style(style.Padding(40, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Text(d.paged.err).Style(style.FontSize(13), style.TextColor(p.muted))
			actionButton(T("Retry")).Key("retry").OnClick(func() {
				a.moreCommunity()
			})
		})
	case !d.paged.loaded:
	case len(d.list) == 0 && d.searched != "":
		a.empty(Tf("No plugins found for “%s”", d.searched))
	case len(d.list) == 0:
		a.empty(T("No plugins yet"))
	default:
		installed := a.installedRepos()
		ui.Box().Key(d.gen).Style(a.cardGrid(0, 260), style.GapX(16), style.GapY(16)).Children(func() {
			for i := range d.list {
				l := &d.list[i]
				a.listingCard(l, installed[strings.ToLower(l.Repo)])
			}
		})
		a.pageFoot(func() paged { return d.paged }, a.moreCommunity)
	}
}

// communitySearch is the field that searches the plugins on GitHub, as Enter
// is pressed, its few searches a minute not going on each letter. Emptied, by
// its button or by hand, the list is of them all again.
func (a *app) communitySearch(p palette) {
	d := &a.community
	// The input fills the field, under its icon, so a click anywhere on the field
	// focuses it.
	field := ui.Row().Style(style.Width(240), style.Height(30), style.Radius(8), style.Align(style.Stretch), style.NoShrink(true))
	field.Style(style.Background(p.hover), style.BorderWidth(1), style.BorderColor(p.hairline),
		style.Hover(style.BorderColor(p.muted.Alpha(0.45))),
		style.FocusWithin(style.Background(p.bg), style.BorderColor(p.accent), style.Shadow(style.BoxShadow{Spread: 3, Color: p.accent.Alpha(0.2)})))

	field.Children(func() {
		query := ui.NewSignal(d.query)
		in := ui.TextInputBase(query)
		in.Key("search-plugins").Ref(&d.box)
		in.OnSubmit(func() {
			if q := strings.TrimSpace(d.query); q != d.searched {
				a.searchCommunity(q)
			}
		})
		in.OnChange(func() {
			d.query = query.Peek()
			if strings.TrimSpace(d.query) == "" && d.searched != "" {
				a.searchCommunity("")
			}
		})
		in.Placeholder(T("Search Plugins")).Style(style.Grow(1), style.MinWidth(0), style.PaddingStart(29), style.PaddingEnd(28), style.FontSize(13)).Label(T("Search Plugins"))
		ui.Icon(iconSearch).Style(style.Width(13), style.Height(13), style.TextColor(p.muted), style.Position(style.Absolute), style.Left(9), style.Top(8.5)).IgnoreInput(true)
		ui.Show(func() bool { return query.Get() != "" }, func() {
			x := pressGlass(ui.ButtonBase(), 11).Key("clear").Style(style.Width(22), style.Height(22), style.Align(style.Center), style.Justify(style.Center), style.Position(style.Absolute), style.Right(4), style.Top(4)).
				KeepFocus().FocusRing(false).Label(T("Clear Search"))

			x.Children(func() {
				ui.Box().Style(style.Width(14), style.Height(14), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Background(p.faint), style.Hover(style.Background(p.muted))).Children(func() {
					ui.Icon(iconX).Style(style.Width(8), style.Height(8), style.TextColor(p.bg))
				})
			})
			x.OnClick(func() {
				d.query = ""
				query.Set("")
				a.searchCommunity("")
			})
		})
	})
}

// 账号、授权和版本变化同时刷新筛选计数和音源列表。
func (a *app) installedPlugins(p palette) {
	ui.Dynamic(func() {
		a.settingsRev.Get()
		ensureSignal(&a.installer.updateRev).Get()
		for _, lib := range a.allLibs {
			ensureSignal(&lib.cardRev).Get()
		}
		a.installedSourceRows(p)
	})
}

func (a *app) installedSourceRows(p palette) {
	counts := [3]int{len(a.allLibs)}
	for _, lib := range a.allLibs {
		if a.sourceNeedsAttention(lib) {
			counts[1]++
		}
		if a.settings.PluginUpdates[lib.id] != "" {
			counts[2]++
		}
	}
	ui.Row().Style(style.Wrap(true), style.Gap(12), style.MarginBottom(4), style.Align(style.Center)).Children(func() {
		filter := a.pluginFilter
		a.browseTabs(&filter, func(i int) { a.pluginFilter = i; bump(a.pageRev) }, Tf("All %d", counts[0]), Tf("Needs Attention %d", counts[1]), Tf("Updates %d", counts[2])).Key("source-filter")
		ui.Box().Style(style.Grow(1))
		a.installMenu(p)
	})
	ui.Column().Key("installed").Children(func() {
		for group, title := range []string{T("My Sources"), T("Other Plugins"), T("Disabled")} {
			shown := false
			for _, lib := range a.allLibs {
				if a.pluginFilter == 1 && !a.sourceNeedsAttention(lib) || a.pluginFilter == 2 && a.settings.PluginUpdates[lib.id] == "" {
					continue
				}
				at := 0
				if !a.pluginEnabled(lib) {
					at = 2
				} else if lib.id != local.ID && !lib.can("stream") && lib.src.Info().Playback != music.PlaybackRemote {
					at = 1
				}
				if at != group {
					continue
				}
				if !shown {
					ui.Text(title).Style(style.FontSize(16), style.FontWeight(600), style.TextColor(p.text), style.Margin(16, 0, 8, 0))
					shown = true
				}
				ui.Box().Key(lib.id).Children(func() {
					a.sourceRow(lib, p)
				})
			}
		}
	})
}

func (a *app) sourceNeedsAttention(lib *library) bool {
	if !a.pluginEnabled(lib) {
		return false
	}
	if g, ok := lib.src.(guarded); ok && len(g.Permissions().Process) > 0 && !g.Granted() {
		return true
	}
	return lib.accountFailed || lib.signedOut() || lib.needsSignIn || lib.needsSetup || !lib.health.failure.at.IsZero()
}

func (a *app) sourceRow(lib *library, p palette) {
	enabled := a.pluginEnabled(lib)
	row := ui.Column()
	if a.installer.marked == lib.id {
		row.Style(style.Background(p.accent.Alpha(0.08)))
		if a.installer.reveal {
			a.installer.reveal = false
			row.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Center})
		}
	}
	row.Children(func() {
		ui.Row().Style(style.Padding(12, 0), style.Gap(14), style.Align(style.Center), style.Wrap(true), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.hairline)).Children(func() {
			a.pluginTile(lib)
			ui.Column().Style(style.Grow(1), style.Basis(180), style.MinWidth(0), style.Gap(4)).Children(func() {
				ui.Text(lib.name()).Style(style.FontSize(14), style.FontWeight(600))
				if enabled && lib.account != nil {
					ui.Text(lib.account.Name).Style(style.FontSize(13), style.TextColor(p.muted))
				}
				a.sourceStatusSummary(lib, enabled, p)
				a.sourceHealthSummary(lib, p)
			})
			// 版本提示和操作合成一组，放不下时整组换行，不会把「管理」单独甩到下一行。
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				if version := a.settings.PluginUpdates[lib.id]; version != "" {
					ui.Text(Tf("New version %s", version)).Style(style.FontSize(12), style.TextColor(p.muted), style.MaxWidth(144), style.SingleLine(true)).TooltipTruncated()
				}
				if enabled && lib.accountFailed && !lib.needsSignIn && !lib.needsSetup {
					actionButton(T("Retry")).Key("retry-account").Disabled(lib.accountBusy).OnClick(func() { a.loadAccount(lib) })
				} else if !enabled {
					actionButton(T("Enable")).Label(Tf("Enable %s", lib.name())).OnClick(func() { a.setPluginEnabled(lib, true) })
				}
				label := T("Manage")
				if lib.needsSetup {
					label = T("Configure")
				}
				actionButton(label).Label(Tf("Manage %s", lib.name())).OnClick(func() { a.openPluginDetails(lib) })
			})
		})
		if enabled && lib.needsSetup {
			notice(p, setupNotice(lib, lib.src.Info()))
		}
		if enabled && lib.accountUnknown() && !lib.accountAsked {
			a.loadAccount(lib)
		}
	})
}

// pluginTileSize is the size of the square at the start of a plugin's card.
const pluginTileSize = 40

// pluginCard is a plugin: what it is, where it came from and who's signed in, and
// its controls, in its head; and under it, while it's on, what it can reach and
// what it asks of the listener.
func (a *app) pluginCard(lib *library, p palette) {
	ui.DynamicOn(ensureSignal(&lib.cardRev).Get, func(int) { a.pluginCardContent(lib, p) })
}

func (a *app) pluginCardContent(lib *library, p palette) {
	info := lib.src.Info()
	enabled := a.pluginEnabled(lib)
	g, guards := lib.src.(guarded)
	asks := guards && (len(g.Permissions().Network) > 0 || len(g.Permissions().Process) > 0)
	// 能力来自插件清单，停用时也可展示，不需要启动插件探测；权限同样先看清楚再决定是否开启。
	capabilities := a.capabilitiesOpen[lib.id]
	var body func()
	if capabilities || asks || enabled && len(info.Settings) > 0 {
		body = func() {
			if capabilities {
				a.sourceCapabilities(lib, info, p)
			}
			if asks {
				a.pluginPermissions(lib, g, p)
			}
			if enabled && len(info.Settings) > 0 {
				ui.Box().Key("settings").Style(style.Columns(style.Repeat(a.settingColumns(), style.Fr(1))), style.GapX(24), style.GapY(14)).Children(func() {
					for _, st := range info.Settings {
						a.sourceSetting(lib, st, p)
					}
				})
			}
			if enabled && isBooks(lib) {
				a.listeningButton(lib, p)
			}
		}
	}
	a.pluginFrame(p, enabled, func() {
		a.pluginTile(lib)
	}, func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Baseline), style.MinWidth(0)).Children(func() {
			ui.Text(lib.name()).Style(style.FontSize(14.5), style.FontWeight(600), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			if info.Version != "" {
				ui.Text(info.Version).Style(style.FontSize(12), style.TextColor(p.faint), style.SingleLine(true), style.NoShrink(true))
			}
		})
		// Where it came from, a link to its repository, and who's signed in.
		from, url := pluginFrom(lib)
		signedIn := ""
		if enabled && !lib.needsSetup && lib.account != nil {
			signedIn = Tf("Signed in as %s", lib.account.Name)
		}
		if from != "" || signedIn != "" {
			ui.Row().Style(style.MinWidth(0)).Children(func() {
				if url != "" {
					ui.Link(from, url).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.NoShrink(true)).Tooltip(T("Open on GitHub"))
				} else if from != "" {
					ui.Text(from).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.NoShrink(true))
				}
				if signedIn != "" {
					if from != "" {
						signedIn = " · " + signedIn
					}
					ui.Text(signedIn).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				}
			})
		}
		if enabled && lib.needsSetup {
			notice(p, setupNotice(lib, info))
		}
		a.sourceStatusSummary(lib, enabled, p)
		a.sourceHealthSummary(lib, p)
		ui.DynamicOn(ensureSignal(&a.installer.updateRev).Get, func(int) { a.pluginUpdateError(lib, p) })
	}, func() {
		ui.DynamicOn(ensureSignal(&a.installer.updateRev).Get, func(int) { a.pluginUpdateButton(lib) })
		a.sourceDiagnosisButton(lib, p)
		if enabled && lib.accountFailed && !lib.needsSignIn && !lib.needsSetup {
			actionButton(T("Retry")).Key("retry-account").Disabled(lib.accountBusy).OnClick(func() {
				a.loadAccount(lib)
			})
		}
		switch {
		case !enabled:
		case lib.account == nil && lib.accountUnknown():
			// 只在首次展示时自动查询，避免每次刷新失败卡片都再次请求。
			if !lib.accountAsked {
				a.loadAccount(lib)
			} else if lib.can("signIn") && !lib.needsSetup {
				actionButton(T("Sign in manually")).Key("sign-in").Disabled(lib.accountBusy).OnClick(func() {
					a.promptSignIn(lib)
				})
			}
		case lib.account != nil && lib.can("signOut"):
			actionButton(T("Sign Out")).Key("sign-out").OnClick(func() {
				a.signOut(lib)
			})
		case lib.account == nil && lib.can("signIn"):
			primaryButton(T("Sign In")).Key("sign-in").OnClick(func() {
				a.promptSignIn(lib)
			})
		}
		a.pluginMenu(lib, p)
		a.pluginSwitch(lib)
		if a.capabilitiesOpen == nil {
			a.capabilitiesOpen = map[string]bool{}
		}
		actionButton(T("Source capabilities")).Key("capabilities").OnClick(func() {
			a.capabilitiesOpen[lib.id] = !a.capabilitiesOpen[lib.id]
			bump(lib.cardRev)
		})
	}, body)
}

// localCard is the built-in source: how much music it found, and the folders it
// looks in, each to take away.
func (a *app) localCard(lib *library, p palette) {
	folders := a.local.Folders()
	enabled := a.pluginEnabled(lib)
	status := T("Add the folders where your music lives")
	if a.local.Scanning() {
		status = T("Looking for music…")
	} else if len(folders) > 0 {
		status = Tf("%d songs found", a.local.TrackCount())
	}
	var body func()
	if enabled && len(folders) > 0 {
		body = func() {
			ui.Column().Style(style.Gap(2), style.Margin(-6, -8)).Children(func() {
				for _, dir := range folders {
					row := ui.Row().Key(dir).Style(style.Height(36), style.Padding(0, 8, 0, 8), style.Gap(10), style.Radius(8), style.Align(style.Center))
					row.Style(style.Hover(style.Background(p.hover)))
					row.Children(func() {
						ui.Icon(iconFolder).Style(style.Width(15), style.Height(15), style.TextColor(p.muted), style.NoShrink(true))
						ui.Text(dir).Style(style.FontSize(12.5), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
						iconButton(iconX, 13, p.muted, Tf("Remove %s", dir)).Key("remove").Tooltip(T("Remove")).OnClick(func() {
							a.local.RemoveFolder(dir)
						})
					})
				}
			})
		}
	}
	a.pluginFrame(p, enabled, func() {
		ui.Box().Style(style.Width(pluginTileSize), style.Height(pluginTileSize), style.Radius(10), style.Background(p.accent), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
			ui.Icon(iconNote).Style(style.Width(20), style.Height(20), style.TextColor(p.onAccent))
		})
	}, func() {
		ui.Text(T("Local Files")).Style(style.FontSize(14.5), style.FontWeight(600), style.SingleLine(true))
		ui.Text(T("Built-in")+" · "+status).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
	}, func() {
		if enabled && len(folders) > 0 {
			actionButton(T("Rescan")).Key("rescan").Disabled(a.local.Scanning()).OnClick(func() {
				a.local.Rescan()
			})
		}
		if enabled {
			actionButton(T("Add Folder…")).Key("add-folder").OnClick(func() {
				a.addMusicFolder()
			})
		}
		a.pluginSwitch(lib)
	}, body)
}

// 音源详情保留所有操作，停用时仅淡化图标和简介。
func (a *app) pluginFrame(p palette, enabled bool, tile, about, controls, body func()) {
	fade := float32(1)
	if !enabled {
		fade = 0.5
	}
	card := ui.Column().Style(style.Radius(14), style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline))
	card.Children(func() {
		// 为插件名和账号状态留出可读宽度，更新、重试等操作放不下时整组换行。
		ui.Row().Style(style.Padding(14, 16), style.Gap(12), style.Align(style.Center), style.Wrap(true), style.MinHeight(pluginTileSize+28)).Children(func() {
			ui.Box().Style(style.NoShrink(true), style.Opacity(fade)).Children(tile)
			ui.Column().Style(style.Grow(1), style.Basis(200), style.MinWidth(0), style.Gap(3), style.Opacity(fade)).Children(about)
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true), style.MinWidth(0), style.Shrink(1)).Children(controls)
		})
		if body == nil {
			return
		}
		ui.Box().Style(style.Height(1), style.Background(p.hairline))
		ui.Column().Style(style.Padding(14, 16, 16, 16+pluginTileSize+12), style.Gap(14)).Children(body)
	})
}

// pluginPermissions says what a plugin can reach, and asks before it may start
// programs, which can do anything the listener can. It may not until they say.
func (a *app) pluginPermissions(lib *library, g guarded, p palette) {
	perms := g.Permissions()
	ui.Column().Style(style.Gap(10)).Children(func() {
		// 只有程序权限的插件也要说明联网情况，否则监听者不知道它是否访问网络。
		reach := T("Asks for no network")
		if len(perms.Network) > 0 {
			reach = Tf("Can reach %s", strings.Join(perms.Network, ", "))
			if slices.Contains(perms.Network, "*") {
				reach = T("Can reach any website")
			}
		}
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Icon(iconGlobe).Style(style.Width(14), style.Height(14), style.TextColor(p.muted), style.NoShrink(true))
			ui.Text(reach).Style(style.FontSize(12.5), style.TextColor(p.muted), style.LineHeight(1.4), style.Shrink(1), style.MinWidth(0))
		})
		if len(perms.Process) == 0 {
			return
		}
		// Allowed, it's a line as the network's is; not yet, it asks, in the
		// accent's tint, for it may be what the plugin needs to work.
		granted := g.Granted()
		box := ui.Row().Style(style.Gap(10), style.Align(style.Center))
		color := p.muted
		if !granted {
			box.Style(style.Padding(10, 12), style.Radius(10), style.Background(p.accent.Alpha(0.08)), style.BorderWidth(1), style.BorderColor(p.accent.Alpha(0.18)), style.Margin(2, 0, 0, 0))
			color = p.text
		}
		box.Children(func() {
			ui.Icon(iconTerminal).Style(style.Width(14), style.Height(14), style.TextColor(color), style.NoShrink(true))
			text := programsWarning(perms.Process)
			if granted {
				text = T("Allowed to start programs")
			}
			ui.Text(text).Style(style.FontSize(12.5), style.TextColor(color), style.LineHeight(1.4), style.Grow(1), style.Shrink(1), style.MinWidth(0))
			label := T("Allow Programs")
			if granted {
				label = T("Stop Allowing")
			}
			actionButton(label).Key("grant").OnClick(func() {
				a.grantPrograms(lib, g, !granted)
			})
		})
	})
}

// sourceStatusSummary is what a source is up to, in a word: off, wanting a
// program allowed, a sign-in, a setting, or ready to play.
func (a *app) sourceStatusSummary(lib *library, enabled bool, p palette) {
	ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
		if !enabled {
			ui.Text(T("Disabled")).Style(style.FontSize(11.5), style.TextColor(p.muted))
			if lib.accountUnknown() {
				ui.Text(T("Account status not checked")).Style(style.FontSize(11.5), style.TextColor(p.muted))
			}
			return
		}
		if g, ok := lib.src.(guarded); ok && len(g.Permissions().Process) > 0 {
			if g.Granted() {
				ui.Text(T("Programs allowed")).Style(style.FontSize(11.5), style.TextColor(p.muted))
			} else {
				ui.Text(T("Program permission needed")).Style(style.FontSize(11.5), style.TextColor(p.accent))
			}
		}
		switch {
		case lib.needsSetup:
			// 具体配置原因已在上方提示。
		case lib.needsSignIn || lib.signedOut():
			ui.Text(T("Sign in required")).Style(style.FontSize(11.5), style.TextColor(p.accent))
		case lib.accountBusy:
			ui.Text(T("Checking account…")).Style(style.FontSize(11.5), style.TextColor(p.muted))
		case lib.accountFailed:
			// 诊断行已有这次失败和时间时，只显示一次。其他操作报错不应覆盖账号状态。
			if lib.health.failure.operation != "Account" {
				ui.Text(T("Account check failed")).Style(style.FontSize(11.5), style.TextColor(p.accent))
			}
		case lib.accountUnknown():
			ui.Text(T("Account status not checked")).Style(style.FontSize(11.5), style.TextColor(p.muted))
		case lib.homeErr != "":
			ui.Text(T("Last load failed")).Style(style.FontSize(11.5), style.TextColor(p.accent))
		default:
			ui.Text(T("Ready")).Style(style.FontSize(11.5), style.TextColor(p.muted))
		}
	})
}

// sourceCapabilities says how a source plays and what it can do, from what its
// plugin says of itself: nothing is asked of it, so it shows while it's off too.
func (a *app) sourceCapabilities(lib *library, info music.Info, p palette) {
	ui.Column().Style(style.Gap(6), style.Padding(8, 10), style.Radius(8), style.Background(p.hover)).Children(func() {
		ui.Text(sourcePlaybackModeText(lib, info)).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.text))
		ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
			for _, label := range sourceCapabilityLabels(lib) {
				ui.Text(label).Style(style.FontSize(11.5), style.TextColor(p.muted), style.Padding(2, 7), style.Radius(4), style.Background(p.bg))
			}
		})
	})
}

func sourcePlaybackModeText(lib *library, info music.Info) string {
	if info.Playback == music.PlaybackRemote {
		return T("Plays in external app · Download unavailable")
	}
	if lib.can("stream") {
		return T("Plays in app · Supports single-track download")
	}
	return T("Browse only · Streaming unavailable")
}

func sourceCapabilityLabels(lib *library) []string {
	var out []string
	add := func(label string) {
		if !slices.Contains(out, label) {
			out = append(out, label)
		}
	}
	if lib.can("search") {
		add(T("Search"))
	}
	if lib.can("home") || lib.can("browse") {
		add(T("Home"))
	}
	if lib.can("playlists") || lib.can("playlist") {
		add(T("Playlists"))
	}
	if lib.can("createPlaylist") || lib.can("addToPlaylist") || lib.can("savePlaylist") {
		add(T("Manage Playlists"))
	}
	if lib.can("album") || lib.can("artist") {
		add(T("Albums & Artists"))
	}
	if lib.can("liked") || lib.can("like") {
		add(T("Liked Songs"))
	}
	if lib.can("recent") {
		add(T("Recently Played"))
	}
	if lib.can("shows") || lib.can("show") {
		add(T("Podcasts"))
	}
	if lib.can("stations") || lib.can("stationNext") {
		add(T("Radio"))
	}
	if lib.can("similar") {
		add(T("Similar Songs"))
	}
	if lib.can("lyrics") {
		add(T("Lyrics"))
	}
	if lib.can("comments") {
		add(T("Comments"))
	}
	if lib.can("account") || lib.can("signIn") {
		add(T("Account"))
	}
	if lib.can("stream") {
		add(T("In-app Audio"))
	}
	return out
}

// boolTo is 1 for true and 0 for false, as an animation's target.
func boolTo(on bool) float32 {
	if on {
		return 1
	}
	return 0
}

// settingColumns is how many of a plugin's settings fit side by side in its card.
func (a *app) settingColumns() int {
	c := ui.Current()
	sz := c.Size().Get()
	w, _ := sz.Width, sz.Height
	inner := w - narrowNavWidth - 2*pagePad - (16 + pluginTileSize + 12) - 16
	if inner >= 2*320+24 {
		return 2
	}
	return 1
}

// ownerAvatar is the picture of an account on GitHub, at the size of a plugin's
// tile; tests replace it, to reach no network.
var ownerAvatar = func(owner string) string {
	return "https://github.com/" + url.PathEscape(owner) + ".png?size=120"
}

// 插件自带图标优先。已有内置图标时留空交给 pluginBadge，避免请求作者头像。
func pluginIcon(lib *library) string {
	plug := pluginOf(lib)
	if plug == nil {
		return ""
	}
	if icon := plug.Icon(); icon != "" || sourceMarks[lib.id] != nil {
		return icon
	}
	if o := plug.Origin(); o != nil {
		owner, _, _ := strings.Cut(o.Repo, "/")
		return ownerAvatar(owner)
	}
	return ""
}

// pluginTile draws the icon at the start of a plugin's card.
func (a *app) pluginTile(lib *library) {
	a.pluginBadge(lib, pluginIcon(lib), pluginTileSize)
}

func (a *app) pluginBadge(lib *library, icon string, size float32) {
	fallback := func() {
		if mark := sourceMarks[lib.id]; mark != nil {
			ui.Image(mark).Style(style.Width(size), style.Height(size), style.Radius(size/4), style.NoShrink(true))
			return
		}
		monogram(lib.name(), lib.id, size)
	}
	if icon == "" {
		fallback()
		return
	}
	// 侧栏和插件页共用同一份缩略图，避免切页时重复解码。
	bmp := ui.NewMemo(func() *ui.Bitmap { return bitmap(a.art.watch(sized(icon, pluginTileSize*3), false)) })
	box := ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size/4), style.NoShrink(true))
	in := artIn(bmp.Get)
	box.Children(func() {
		ui.Show(func() bool { return in.Get() < 1 }, fallback)
		artImage(bmp.Get, size/4, in)
	})
}

// monogram is a plugin's tile: the first letter of its name, on a color of its
// own, which its ID chooses, to stay the same as it's renamed.
func monogram(name, id string, size float32) {
	letter := "?"
	for _, r := range strings.TrimSpace(name) {
		letter = strings.ToUpper(string(r))
		break
	}
	h := fnv.New32a()
	h.Write([]byte(id))
	hue := float32(h.Sum32() % 360)
	top, bottom := style.Oklch(0.7, 0.14, hue), style.Oklch(0.56, 0.16, hue+20)
	ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size/4), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), ui.GradientFill(ui.LinearGradient{From: top, To: bottom, Angle: 180})).
		Children(func() {
			ui.Text(letter).Style(style.FontSize(max(11, size*0.45)), style.FontWeight(700), style.TextColor(style.RGB(255, 255, 255)))
		})
}

// notice says what a plugin wants before it works, in the accent's color, by a
// dot of it.
func notice(p palette, text string) {
	ui.Row().Style(style.Gap(6), style.Align(style.Start), style.Margin(2, 0, 0, 0)).Children(func() {
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(p.accent), style.Margin(5, 0, 0, 0), style.NoShrink(true))
		ui.Text(text).Style(style.FontSize(12), style.TextColor(p.accent), style.LineHeight(1.4), style.Shrink(1), style.MinWidth(0))
	})
}

// listingCard is a plugin on GitHub: who made it and what it does, a link to its
// repository, and Install, or that it is.
func (a *app) listingCard(l *plugin.Listing, installed bool) {
	p := a.pal
	ui.Column().Style(style.Padding(16), style.Gap(10), style.Radius(14), style.Background(p.hover), style.BorderWidth(0.5), style.BorderColor(p.hairline)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			a.avatar(l.Avatar, 36, p.press)
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Link(l.Name, l.URL).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true)).Tooltip(T("Open on GitHub"))
				ui.Text(l.Owner).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
			})
		})
		desc := l.Description
		if desc == "" {
			desc = l.Repo
		}
		ui.Text(desc).Style(style.FontSize(12.5), style.TextColor(p.muted), style.LineHeight(1.4), style.Grow(1), style.MaxLines(2))
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Icon(iconStar).Style(style.Width(13), style.Height(13), style.TextColor(p.faint))
			ui.Text(count(l.Stars)).Style(style.FontSize(12), style.TextColor(p.muted), style.Grow(1))
			if installed {
				ui.Row().Style(style.Gap(4), style.Align(style.Center), style.Height(28)).Children(func() {
					ui.Icon(iconCheck).Style(style.Width(13), style.Height(13), style.TextColor(p.muted))
					ui.Text(T("Installed")).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(p.muted))
				})
				return
			}
			busy := a.installer.busy && strings.EqualFold(a.installer.repo, l.Repo)
			label := T("Install")
			if busy {
				label = T("Downloading…")
			}
			b := actionButton(label).Key("install").Label(Tf("Install %s", l.Name)).Disabled(busy)
			b.OnClick(func() {
				if !busy {
					a.installRepo(l.Repo)
				}
			})
		})
	})
}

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

// The Plugins page has two tabs, and a + to install a plugin by hand: the plugins
// installed, each with what it asks of the listener; and those others made, as
// the website's plugins page lists them: public repositories on GitHub with the
// plugins' topic. Install on one asks about it, as a link to install it does.

// communityTab is the id of the Plugins page's route on its Community tab; on
// Installed, it has none. In the route, back goes to the tab it was on.
const communityTab = "community"

// fetchCommunity lists a page of the plugins on GitHub; tests replace it.
var fetchCommunity = plugin.Community

// communityFresh is how long a list stays good. GitHub's search allows few
// requests a minute without the listener's token.
const communityFresh = time.Hour

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// communityState is what the Plugins page has of the plugins on GitHub: those a
// search found, or all of them, a page at a time.
type communityState struct {
	query    string    // what's written in the search field
	searched string    // what the list is of: "" for all
	at       time.Time // when its first page came, zero until it has
	list     []plugin.Listing
	pages    int // how many pages of it came
	paged    paged
	gen      int       // counts the lists asked for, for an answer about one before to be dropped
	box      ui.Handle // the search field's input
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
	query, gen := d.searched, d.gen
	page := d.pages + 1
	fetch := fetchCommunity // here, for a test may change it as one before it waits
	go func() {
		got, err := fetch(query, page)
		a.post(func() {
			if d.gen != gen {
				return // the list asked for since takes its place
			}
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

// pluginsPage is the plugins installed, or those on GitHub, by its tab.
func (a *app) pluginsPage() {
	c := ui.Current()
	p := a.pal
	top, bottom := a.insets()
	// Keyed by the page, not its tab, for the tabs' capsule to slide over.
	// TODO(mygo 1.0): .Padding(top + pageGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Key("plugins").TrackScroll(&a.pageScroll).Style(style.Grow(1), style.Padding(top+pageGap, pagePad, bottom+48, pagePad)).ScrollbarInsets(style.Pad(top, 0, bottom, 0)).Children(func() {
		a.startMark()
		defer a.endMark()
		ui.Row().Style(style.Align(style.Center), style.Gap(12), style.Margin(0, 0, 18, 0)).Children(func() {
			ui.Text(T("Plugins")).Style(style.FontSize(30), style.FontWeight(700), style.LetterSpacing(-0.6), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
			tab := 0
			if a.route.id == communityTab {
				tab = 1
			}
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			if segmented(c.Key("tab"), &tab, T("Installed"), T("Community")) {
				a.choosePluginsTab(tab == 1)
			}
			ui.Box().Style(style.Margin(0, -8, 0, 0)).Children(func() { a.installMenu(p) })
		})
		if a.route.id == communityTab {
			a.communityPlugins(p)
		} else {
			a.installedPlugins(p)
		}
	})
}

// choosePluginsTab shows the Plugins page's Community tab, or else Installed, in
// place of the one showing: back goes to the page before, not the other tab.
func (a *app) choosePluginsTab(community bool) {
	r := a.route
	r.id = ""
	if community {
		r.id = communityTab
	}
	a.route = r
	a.installer.marked = ""
	a.load(r)
}

// communityPlugins is the plugins on GitHub, or those a search found, as cards
// with a button to install each, more loading as the page nears its end.
func (a *app) communityPlugins(p palette) {
	d := &a.community
	ui.Row().Style(style.Gap(16), style.Align(style.Center), style.Margin(0, 0, 18, 0)).Children(func() {
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Plugins made by others bring music from more places. Install only those you trust.")).
			Style(style.FontSize(13), style.TextColor(p.muted), style.LineHeight(1.45), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		a.communitySearch(p)
	})
	cols := a.columns(260)
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch {
	case !d.paged.loaded && d.paged.loading:
		s := a.pageShimmer()
		// TODO(mygo 1.0): .Columns(cols) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.GapX(16), style.GapY(16)).Children(func() {
			for i := range 6 {
				// TODO(mygo 1.0): bone no longer takes a context: give the key to the element it makes with .Key
				s.bone(14).Style(style.Height(150))
			}
		})
	case !d.paged.loaded && d.paged.err != "":
		ui.Column().Style(style.Padding(40, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(d.paged.err).Style(style.FontSize(13), style.TextColor(p.muted))
			ui.Button(T("Retry")).Key("retry").OnClick(func() {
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
		// TODO(mygo 1.0): .Columns(cols) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Key(d.gen).Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.GapX(16), style.GapY(16)).Children(func() {
			for i := range d.list {
				l := &d.list[i]
				// TODO(mygo 1.0): listingCard no longer takes a context: give the key to the element it makes with .Key
				a.listingCard(l, installed[strings.ToLower(l.Repo)])
			}
		})
		a.pageFoot(&d.paged, a.moreCommunity)
	}
}

// communitySearch is the field that searches the plugins on GitHub, as Enter
// is pressed, its few searches a minute not going on each letter. Emptied, by
// its button or by hand, the list is of them all again.
func (a *app) communitySearch(p palette) {
	c := ui.Current()
	d := &a.community
	// The input fills the field, under its icon, so a click anywhere on the field
	// focuses it.
	field := ui.Row().Style(style.Width(240), style.Height(30), style.Radius(8), style.Align(style.Stretch), style.NoShrink(true))
	// TODO(mygo 1.0): c.Focused(h) is gone: el.Focused() in a binding, or .OnFocus(fn), on the ui.Element itself
	if c.Focused(d.box) {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		field.Style(style.Background(p.bg)).Shadow(0, 0, 0, 3, p.accent.Alpha(0.25)).Border(1, p.accent.Alpha(0.6))
	} else {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		field.Style(style.Background(p.hover)).Border(1, p.hairline)
	}
	clearable := d.query != ""
	end := float32(10)
	if clearable {
		end = 28
	}
	submitted := false
	field.Children(func() {
		// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep d.query in a *ui.Signal and pass it
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		in := ui.TextInputBase(&d.query).Key("search-plugins").Bind(&d.box)
		// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
		submitted = in.Submitted()
		// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .PaddingEnd is an attribute now: put s.PaddingEnd(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .PaddingStart is an attribute now: put s.PaddingStart(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
		in.Grow(1).MinWidth(0).PaddingStart(29).PaddingEnd(end).Placeholder(T("Search Plugins")).FontSize(13).Label(T("Search Plugins"))
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconSearch).Style(style.Width(13), style.Height(13), style.TextColor(p.muted), style.Position(style.Absolute), style.Left(9), style.Top(8.5)).IgnoreInput(true)
		if !clearable {
			return
		}
		x := ui.ButtonBase().Key("clear").Style(style.Width(22), style.Height(22), style.Align(style.Center), style.Justify(style.Center), style.Position(style.Absolute), style.Right(4), style.Top(4)).
			KeepFocus().FocusRing(false).Label(T("Clear Search"))
		fill := p.faint
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if x.Hovered() {
			fill = p.muted
		}
		x.Children(func() {
			// TODO(mygo 1.0): .Background(fill) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(14), style.Height(14), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Background(fill)).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(iconX).Style(style.Width(8), style.Height(8), style.TextColor(p.bg))
			})
		})
		// TODO(mygo 1.0): this handler changes d.query, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		x.OnClick(func() {
			d.query = ""
		})
	})
	q := strings.TrimSpace(d.query)
	switch {
	case submitted && q != d.searched:
		a.searchCommunity(q)
	case q == "" && d.searched != "":
		a.searchCommunity("")
	}
}

// installedPlugins are the plugins installed, a card each, in the order the
// source switcher has them: the built-in source's first.
func (a *app) installedPlugins(p palette) {
	ui.Column().Key("installed").Style(style.Gap(12)).Children(func() {
		for _, lib := range a.allLibs {
			if lib.id == local.ID {
				if a.local != nil {
					// TODO(mygo 1.0): localCard no longer takes a context: give the key to the element it makes with .Key
					a.localCard(lib, p)
				}
				continue
			}
			// TODO(mygo 1.0): pluginCard no longer takes a context: give the key to the element it makes with .Key
			a.pluginCard(lib, p)
		}
	})
}

// pluginTileSize is the size of the square at the start of a plugin's card.
const pluginTileSize = 40

// pluginCard is a plugin: what it is, where it came from and who's signed in, and
// its controls, in its head; and under it, while it's on, what it can reach and
// what it asks of the listener.
func (a *app) pluginCard(lib *library, p palette) {
	info := lib.src.Info()
	enabled := a.pluginEnabled(lib)
	g, guards := lib.src.(guarded)
	asks := guards && (len(g.Permissions().Network) > 0 || len(g.Permissions().Process) > 0)
	// 能力来自插件清单，停用时也可展示，不需要启动插件探测；权限同样先看清楚再决定是否开启。
	capabilities := a.capabilitiesOpen[lib.id]
	var body func()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if capabilities || asks || enabled && len(info.Settings) > 0 {
		body = func() {
			if capabilities {
				// TODO(mygo 1.0): sourceCapabilities no longer takes a context: give the key to the element it makes with .Key
				a.sourceCapabilities(lib, info, p)
			}
			if asks {
				// TODO(mygo 1.0): pluginPermissions no longer takes a context: give the key to the element it makes with .Key
				a.pluginPermissions(lib, g, p)
			}
			if enabled && len(info.Settings) > 0 {
				// TODO(mygo 1.0): .Columns(a.settingColumns()) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Key("settings").Style(style.Columns(style.Repeat(a.settingColumns(), style.Fr(1))), style.GapX(24), style.GapY(14)).Children(func() {
					for _, st := range info.Settings {
						// TODO(mygo 1.0): sourceSetting no longer takes a context: give the key to the element it makes with .Key
						a.sourceSetting(lib, st, p)
					}
				})
			}
		}
	}
	a.pluginFrame(p, lib, enabled, func() {
		a.pluginTile(lib)
	}, func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Baseline), style.MinWidth(0)).Children(func() {
			ui.Text(lib.name()).Style(style.FontSize(14.5), style.FontWeight(600), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if info.Version != "" {
				// TODO(mygo 1.0): .TextColor(p.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(info.Version).Style(style.FontSize(12), style.TextColor(p.faint), style.SingleLine(true), style.NoShrink(true))
			}
		})
		// Where it came from, a link to its repository, and who's signed in.
		from, url := pluginFrom(lib)
		signedIn := ""
		if enabled && !lib.needsSetup && lib.account != nil {
			signedIn = Tf("Signed in as %s", lib.account.Name)
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if from != "" || signedIn != "" {
			ui.Row().Style(style.MinWidth(0)).Children(func() {
				if url != "" {
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Link(from, url).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.NoShrink(true)).Tooltip(T("Open on GitHub"))
				} else if from != "" {
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(from).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.NoShrink(true))
				}
				if signedIn != "" {
					if from != "" {
						signedIn = " · " + signedIn
					}
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(signedIn).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				}
			})
		}
		if enabled && lib.needsSetup {
			notice(p, setupNotice(lib, info))
		}
		a.sourceStatusSummary(lib, enabled, p)
		a.sourceHealthSummary(lib, p)
		a.pluginUpdateError(lib, p)
	}, func() {
		a.pluginUpdateButton(lib)
		a.sourceDiagnosisButton(lib, p)
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case !enabled:
		case lib.account == nil && lib.accountUnknown():
			// A source not yet used hasn't said who's signed in: asked now, its
			// card offers no sign-in to someone who already is.
			a.loadAccount(lib)
		case lib.account != nil && lib.can("signOut"):
			ui.Button(T("Sign Out")).Key("sign-out").OnClick(func() {
				a.signOut(lib)
			})
		case lib.account == nil && lib.can("signIn"):
			ui.PrimaryButton(T("Sign In")).Key("sign-in").OnClick(func() {
				a.promptSignIn(lib)
			})
		}
		a.pluginMenu(lib, p)
		a.pluginSwitch(lib)
		if a.capabilitiesOpen == nil {
			a.capabilitiesOpen = map[string]bool{}
		}
		// TODO(mygo 1.0): this handler changes a.capabilitiesOpen[lib.id], which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Button(T("Source capabilities")).Key("capabilities").OnClick(func() {
			a.capabilitiesOpen[lib.id] = !a.capabilitiesOpen[lib.id]
		})
	}, body)
}

// localCard is the built-in source: how much music it found, and the folders it
// looks in, each to take away.
func (a *app) localCard(lib *library, p palette) {
	c := ui.Current()
	folders := a.local.Folders()
	enabled := a.pluginEnabled(lib)
	status := T("Add the folders where your music lives")
	if a.local.Scanning() {
		status = T("Looking for music…")
	} else if len(folders) > 0 {
		status = Tf("%d songs found", a.local.TrackCount())
	}
	var body func()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if enabled && len(folders) > 0 {
		body = func() {
			ui.Column().Style(style.Gap(2), style.Margin(-6, -8)).Children(func() {
				for _, dir := range folders {
					row := ui.Row().Key(dir).Style(style.Height(36), style.Padding(0, 8, 0, 8), style.Gap(10), style.Radius(8), style.Align(style.Center))
					// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
					if row.Hovered() {
						// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
						row.Style(style.Background(p.hover))
					}
					row.Children(func() {
						// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Icon(iconFolder).Style(style.Width(15), style.Height(15), style.TextColor(p.muted), style.NoShrink(true))
						ui.Text(dir).Style(style.FontSize(12.5), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
						// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
						iconButton(iconX, 13, p.muted, Tf("Remove %s", dir)).Key("remove").Tooltip(T("Remove")).OnClick(func() {
							a.local.RemoveFolder(dir)
						})
					})
				}
			})
		}
	}
	a.pluginFrame(p, lib, enabled, func() {
		// TODO(mygo 1.0): .Background(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(pluginTileSize), style.Height(pluginTileSize), style.Radius(10), style.Background(p.accent), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.onAccent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconNote).Style(style.Width(20), style.Height(20), style.TextColor(p.onAccent))
		})
	}, func() {
		ui.Text(T("Local Files")).Style(style.FontSize(14.5), style.FontWeight(600), style.SingleLine(true))
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(T("Built-in")+" · "+status).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
	}, func() {
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if enabled && len(folders) > 0 && ui.Button(T("Rescan")).Key("rescan").Disabled(a.local.Scanning()).Clicked() {
			a.local.Rescan()
		}
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if enabled && ui.Button(T("Add Folder…")).Key("add-folder").Clicked() {
			a.addMusicFolder()
		}
		a.pluginSwitch(lib)
	}, body)
}

// pluginFrame is a plugin's card: in its head, its tile, what's said of it, and
// its controls at the end; and under a hairline, body, if there's one, lined up
// with what's said. One that's off fades, but for its controls. One just
// installed is ringed in the accent, and scrolled to as it first shows.
func (a *app) pluginFrame(p palette, lib *library, enabled bool, tile, about, controls, body func()) {
	fade := float32(1)
	if !enabled {
		fade = 0.5
	}
	in := &a.installer
	// TODO(mygo 1.0): .Background(p.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	card := ui.Column().Style(style.Radius(14), style.Background(p.bg))
	// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
	marked := card.AnimateTo("marked", boolTo(in.marked == lib.id), ui.Animation{Duration: 240 * time.Millisecond})
	// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	card.Style(style.BorderWidth(1), style.BorderColor(p.hairline.Mix(p.accent, marked))).
		Shadow(0, 1, 2, 0, style.RGBA(0, 0, 0, 0.03)).
		Shadow(0, 0, 0, 3*marked, p.accent.Alpha(0.18*marked))
	if in.marked == lib.id && in.reveal {
		in.reveal = false
		card.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Center, Animation: &ui.Smooth})
	}
	card.Children(func() {
		ui.Row().Style(style.Padding(14, 16), style.Gap(12), style.Align(style.Center), style.MinHeight(pluginTileSize+28)).Children(func() {
			ui.Box().Style(style.NoShrink(true), style.Opacity(fade)).Children(tile)
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(3), style.Opacity(fade)).Children(about)
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(controls)
		})
		if body == nil {
			return
		}
		// TODO(mygo 1.0): .Background(p.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconGlobe).Style(style.Width(14), style.Height(14), style.TextColor(p.muted), style.NoShrink(true))
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
			// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			box.Style(style.Padding(10, 12)).Radius(10).Background(p.accent.Alpha(0.08)).Border(1, p.accent.Alpha(0.18)).Margin(2, 0, 0, 0)
			color = p.text
		}
		box.Children(func() {
			// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconTerminal).Style(style.Width(14), style.Height(14), style.TextColor(color), style.NoShrink(true))
			text := programsWarning(perms.Process)
			if granted {
				text = T("Allowed to start programs")
			}
			// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(text).Style(style.FontSize(12.5), style.TextColor(color), style.LineHeight(1.4), style.Grow(1), style.Shrink(1), style.MinWidth(0))
			label := T("Allow Programs")
			if granted {
				label = T("Stop Allowing")
			}
			ui.Button(label).Key("grant").OnClick(func() {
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
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Disabled")).Style(style.FontSize(11.5), style.TextColor(p.muted))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if lib.accountUnknown() {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Account status not checked")).Style(style.FontSize(11.5), style.TextColor(p.muted))
			}
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if g, ok := lib.src.(guarded); ok && len(g.Permissions().Process) > 0 {
			if g.Granted() {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Programs allowed")).Style(style.FontSize(11.5), style.TextColor(p.muted))
			} else {
				// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(T("Program permission needed")).Style(style.FontSize(11.5), style.TextColor(p.accent))
			}
		}
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case lib.needsSetup:
			// 具体配置原因已在上方提示。
		case lib.needsSignIn || lib.signedOut():
			// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Sign in required")).Style(style.FontSize(11.5), style.TextColor(p.accent))
		case lib.accountUnknown():
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Account status not checked")).Style(style.FontSize(11.5), style.TextColor(p.muted))
		case lib.homeErr != "":
			// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Last load failed")).Style(style.FontSize(11.5), style.TextColor(p.accent))
		default:
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Ready")).Style(style.FontSize(11.5), style.TextColor(p.muted))
		}
	})
}

// sourceCapabilities says how a source plays and what it can do, from what its
// plugin says of itself: nothing is asked of it, so it shows while it's off too.
func (a *app) sourceCapabilities(lib *library, info music.Info, p palette) {
	// TODO(mygo 1.0): .Background(p.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Gap(6), style.Padding(8, 10), style.Radius(8), style.Background(p.hover)).Children(func() {
		// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(sourcePlaybackModeText(lib, info)).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.text))
		ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, label := range sourceCapabilityLabels(lib) {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(p.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, _ := sz.Width, sz.Height
	inner := w - sidebarWidth - 2*pagePad - (16 + pluginTileSize + 12) - 16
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

// pluginIcon is the picture on a plugin's tile: the icon it names, or else, for
// one installed from GitHub, its owner's picture; or "" for none.
func pluginIcon(lib *library) string {
	plug := pluginOf(lib)
	if plug == nil {
		return ""
	}
	if icon := plug.Icon(); icon != "" {
		return icon
	}
	if o := plug.Origin(); o != nil {
		owner, _, _ := strings.Cut(o.Repo, "/")
		return ownerAvatar(owner)
	}
	return ""
}

// pluginTile is the square at the start of a plugin's card: its icon, fading in
// over its monogram, which stays where there's none, or it doesn't load.
func (a *app) pluginTile(lib *library) {
	var bmp *ui.Bitmap
	if icon := pluginIcon(lib); icon != "" {
		bmp = bitmap(a.art.get(sized(icon, pluginTileSize*3), false))
	}
	box := ui.Box().Style(style.Width(pluginTileSize), style.Height(pluginTileSize), style.Radius(10), style.NoShrink(true))
	in := artIn(box, bmp)
	box.Children(func() {
		if in < 1 {
			monogram(lib.name(), lib.id)
		}
		artImage(bmp, 10, in)
	})
}

// monogram is a plugin's tile: the first letter of its name, on a color of its
// own, which its ID chooses, to stay the same as it's renamed.
func monogram(name, id string) {
	letter := "?"
	for _, r := range strings.TrimSpace(name) {
		letter = strings.ToUpper(string(r))
		break
	}
	h := fnv.New32a()
	h.Write([]byte(id))
	hue := float32(h.Sum32() % 360)
	top, bottom := style.Oklch(0.7, 0.14, hue), style.Oklch(0.56, 0.16, hue+20)
	// TODO(mygo 1.0): .Gradient(top) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, ui.GradientFill(ui.LinearGradient{…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(style.Width(pluginTileSize), style.Height(pluginTileSize), style.Radius(10), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), ui.GradientFill(ui.LinearGradient{From: top, To: bottom, Angle: 180})).
		Children(func() {
			ui.Text(letter).Style(style.FontSize(18), style.FontWeight(700), style.TextColor(style.RGB(255, 255, 255)))
		})
}

// notice says what a plugin wants before it works, in the accent's color, by a
// dot of it.
func notice(p palette, text string) {
	ui.Row().Style(style.Gap(6), style.Align(style.Start), style.Margin(2, 0, 0, 0)).Children(func() {
		// TODO(mygo 1.0): .Background(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(p.accent), style.Margin(5, 0, 0, 0), style.NoShrink(true))
		// TODO(mygo 1.0): .TextColor(p.accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(text).Style(style.FontSize(12), style.TextColor(p.accent), style.LineHeight(1.4), style.Shrink(1), style.MinWidth(0))
	})
}

// listingCard is a plugin on GitHub: who made it and what it does, a link to its
// repository, and Install, or that it is.
func (a *app) listingCard(l *plugin.Listing, installed bool) {
	p := a.pal
	// TODO(mygo 1.0): .Background(p.hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(p.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(…), s.BorderColor(…), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Padding(16), style.Gap(10), style.Radius(14), style.Background(p.hover), style.BorderWidth(0.5), style.BorderColor(p.hairline)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			a.avatar(l.Avatar, 36, p.press)
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Link(l.Name, l.URL).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true)).Tooltip(T("Open on GitHub"))
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(l.Owner).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
			})
		})
		desc := l.Description
		if desc == "" {
			desc = l.Repo
		}
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(desc).Style(style.FontSize(12.5), style.TextColor(p.muted), style.LineHeight(1.4), style.Grow(1)).Lines(2, 2)
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(iconStar).Style(style.Width(13), style.Height(13), style.TextColor(p.faint))
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(count(l.Stars)).Style(style.FontSize(12), style.TextColor(p.muted), style.Grow(1))
			if installed {
				ui.Row().Style(style.Gap(4), style.Align(style.Center), style.Height(28)).Children(func() {
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(iconCheck).Style(style.Width(13), style.Height(13), style.TextColor(p.muted))
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(T("Installed")).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(p.muted))
				})
				return
			}
			busy := a.installer.busy && strings.EqualFold(a.installer.repo, l.Repo)
			label := T("Install")
			if busy {
				label = T("Downloading…")
			}
			b := ui.Button(label).Key("install").Label(Tf("Install %s", l.Name)).Disabled(busy)
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if b.Clicked() && !busy {
				a.installRepo(l.Repo)
			}
		})
	})
}

package app

import (
	"maps"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/local"
)

// 只存稳定标识，不把插件提供的标题、能力或当前账号写进布局。
type desktopLayout struct {
	Start  string              `json:"start,omitempty"`
	Order  map[string][]string `json:"order,omitempty"`
	Hidden map[string]bool     `json:"hidden,omitempty"`
}

// 常用浏览和个人收藏先露出，低频入口仍能从“更多页面”和布局设置访问。
func (l desktopLayout) isHidden(key string) bool {
	if hidden, set := l.Hidden[key]; set {
		return hidden
	}
	return key == "roam" || key == "stations" || key == "shows" || key == "savedLyrics" || key == "manager"
}

const barKeys = "bar"

var layoutGroups = map[string][]string{
	"top":    {"home", "discover", "recent", "roam"},
	"source": {"liked", "savedAlbums", "stations", "shows", "savedLyrics", "manager"},
	barKeys:  {"lyrics", "comments", "queue", "volume", "options"},
}

var layoutNames = map[string]string{
	"home": N("Home"), "discover": N("Discover"), "recent": N("Recently Played"), "roam": N("Mixed Radio"),
	"liked": N("Liked Songs"), "savedAlbums": N("Saved Albums"), "stations": N("Radio"), "shows": N("Podcasts"),
	"savedLyrics": N("Saved lyrics"), "manager": N("Lyrics manager"),
	"lyrics": N("Lyrics"), "comments": N("Comments"), "queue": N("Queue"), "volume": N("Volume"), "options": N("More playback options"),
}

func (l desktopLayout) order(group string) []string {
	keys := layoutGroups[group]
	if len(l.Order[group]) == 0 {
		return keys
	}
	// 老配置缺少的新入口补到末尾，未知和重复标识不生成控件。
	var result []string
	for _, key := range l.Order[group] {
		if slices.Contains(keys, key) && !slices.Contains(result, key) {
			result = append(result, key)
		}
	}
	for _, key := range keys {
		if !slices.Contains(result, key) {
			result = append(result, key)
		}
	}
	return result
}

func (a *app) layoutNavigation() (top, source, hidden []sidebarItem) {
	layout := a.settings.Layout
	items := map[string]sidebarItem{
		"home":        {iconHome, a.builtinTitle("home"), route{page: pageHome}},
		"recent":      {iconHistory, T("Recently Played"), route{page: pageRecent}},
		"savedLyrics": {iconSavedLyrics, T("Saved lyrics"), route{page: pageLyricBook}},
	}
	if len(a.roamSources()) > 0 {
		items["roam"] = sidebarItem{iconGlobe, T("Mixed Radio"), route{page: pageRoam}}
	}
	if a.id != local.ID && !isBooks(a.library) {
		items["manager"] = sidebarItem{iconLyricsManager, T("Lyrics manager"), route{page: pageLyricCenter}}
	}
	var original []string
	for _, item := range a.sidebarItems() {
		switch item.route.page {
		case pageHome:
		case pageDiscover:
			items["discover"] = item
		case pageBrowse:
			// 插件专属页面留在音源自己的位置。
			key := "browse:" + item.route.id
			items[key] = item
			original = append(original, key)
		default:
			for key, b := range builtinPages {
				if b.page == item.route.page {
					items[key] = item
					original = append(original, key)
				}
			}
		}
	}
	original = append(original, "savedLyrics", "manager")
	if len(layout.Order["source"]) > 0 {
		var available []string
		for _, key := range layout.order("source") {
			if _, ok := items[key]; ok {
				available = append(available, key)
			}
		}
		for i, key := range original {
			if layoutNames[key] != "" && len(available) > 0 {
				original[i], available = available[0], available[1:]
			}
		}
	}
	visible := func(keys []string) []sidebarItem {
		var result []sidebarItem
		for _, key := range keys {
			if item, ok := items[key]; ok {
				if layout.isHidden(key) {
					hidden = append(hidden, item)
				} else {
					result = append(result, item)
				}
			}
		}
		return result
	}
	top, source = visible(layout.order("top")), visible(original)
	return
}

func (a *app) lastDesktopPage() string {
	if a.nowPlaying.Peek() {
		if pane := a.npPane.Peek(); pane == paneWall || pane == paneWallGrid {
			return "wall"
		}
		return "playing"
	}
	return lastPageKeys[a.route.page]
}

var lastPageKeys = map[pageKind]string{
	pageRecent: "recent", pageLiked: "liked", pageSavedAlbums: "savedAlbums", pageStations: "stations",
	pageShows: "shows", pageLyricBook: "savedLyrics", pageLyricCenter: "manager", pageDownloads: "downloads", pageRoam: "roam",
}

func (a *app) openStartupPage() {
	start := a.settings.Layout.Start
	if start == "last" {
		start = a.settings.LastPage
	}
	switch start {
	case "", "home":
	case "playing", "wall":
		// 启动只切视图，沿用已恢复的暂停状态。没有可用曲目就留在首页。
		if tr := a.pl.Current(); tr != nil && !a.inAudiobook() {
			if start == "wall" {
				a.openQueueWall()
			} else {
				a.npPane.Set(a.songReadingPane(tr))
				a.nowPlaying.Set(true)
			}
		}
	case "downloads":
		a.open(route{page: pageDownloads})
	default:
		top, source, hidden := a.layoutNavigation()
		for _, n := range slices.Concat(top, source, hidden) {
			if lastPageKeys[n.route.page] == start {
				a.open(n.route)
				return
			}
		}
	}
}

func (a *app) saveLayout(layout desktopLayout, reset bool) {
	next := a.settings
	next.Layout = layout
	if reset {
		next.SidebarWidth, next.RailWidth, next.LastPage = 0, 0, ""
	}
	if err := next.save(); err != nil {
		a.say(T("Could not save display preferences"))
		bump(a.settingsRev)
		return
	}
	a.settings = next
	bump(a.widthRev)
	bump(a.settingsRev)
	bump(a.pageRev)
}

func (a *app) layoutSettings(row settingsRow, block settingsBlock) {
	layout := a.settings.Layout
	row(T("Startup page"), T("Unavailable pages open Home instead."), func() {
		keys := []string{"", "last", "recent", "playing", "wall"}
		choice("startup", T("Startup page"), []string{N("Home"), N("Last main page"), N("Recently Played"), N("Now Playing"), N("Cover wall")}, slices.Index(keys, layout.Start), func(i int) {
			layout.Start = keys[i]
			a.saveLayout(layout, false)
		})
	})
	block(T("Sidebar and playback bar"), func() {
		p := a.pal
		ui.Row().Style(s.Align(s.Center), s.Margin(12, 0, 6, 0)).Children(func() {
			segmented(&a.layoutTab, func(i int) { a.layoutTab = i; bump(a.settingsRev) }, T("Sidebar"), T("Playback bar")).Key("layout-tab")
			ui.Box().Style(s.Grow(1))
			actionButton(T("Reset layout")).OnClick(func() { a.saveLayout(desktopLayout{}, true) })
		})
		hint := T("Hidden pages move to More pages. Each source shows only what it supports.")
		if a.layoutTab == 1 {
			hint = T("Arrange music controls on the right. More options stays available.")
		}
		ui.Text(hint).Style(s.TextColor(p.muted), s.FontSize(12))
	})
	if a.layoutTab == 1 {
		settingsHeading(block, T("Playback bar"), iconVolume)
		a.layoutRows(block, barKeys)
	} else {
		settingsHeading(block, T("Main pages"), iconHome)
		a.layoutRows(block, "top")
		settingsHeading(block, T("Source pages"), iconQueue)
		a.layoutRows(block, "source")
	}
}

func (a *app) layoutRows(block settingsBlock, group string) {
	const height = 38
	layout, p := a.settings.Layout, a.pal
	keys := layout.order(group)
	// 拖动期间只平移绘制位置，松开才保存，避免重建手柄丢失指针。
	var draft *ui.Signal[[]string]
	for n, key := range keys {
		name := T(layoutNames[key])
		block(name, func() {
			if draft == nil {
				draft = ui.NewSignalFunc(keys, slices.Equal[[]string])
			}
			ui.Row().Key(key).Style(s.Height(height), s.Align(s.Center), s.Gap(8), s.Radius(7), s.PaddingX(6), s.Hover(s.Background(p.hover)), ui.LivePose(func() s.Transform {
				return s.Transform{Y: float32(slices.Index(draft.Get(), key)-n) * height}
			})).Children(func() {
				reorderGrip(p, n, name, height, func(to int) {
					order := slices.Delete(slices.Clone(keys), n, n+1)
					draft.Set(slices.Insert(order, min(len(order), max(0, to)), key))
				}, func() {
					if !slices.Equal(keys, draft.Peek()) {
						layout.Order = maps.Clone(layout.Order)
						if layout.Order == nil {
							layout.Order = map[string][]string{}
						}
						layout.Order[group] = draft.Peek()
						a.saveLayout(layout, false)
					}
				})
				ui.Text(name).Style(s.Grow(1), s.FontSize(13), s.TextColor(p.text))
				visible := !layout.isHidden(key)
				switchSetting(&visible, "", func() {
					layout.Hidden = maps.Clone(layout.Hidden)
					if layout.Hidden == nil {
						layout.Hidden = map[string]bool{}
					}
					layout.Hidden[key] = !visible
					a.saveLayout(layout, false)
				}).Label(Tf("Show: %s", name)).Disabled(key == "options")
			})
		})
	}
}

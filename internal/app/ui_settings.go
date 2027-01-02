package app

import (
	"log"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
	"mygo-music/internal/mv"
	"mygo-music/internal/plugin"
)

func (a *app) inSettings() bool {
	return a.route.page == pageSettings || a.route.page == pagePlugins
}

// 设置与音源管理都进入主窗口的导航历史。
func (a *app) openSettings() {
	a.showMain()
	a.measureCache()
	a.open(route{page: pageSettings, id: a.settingsPage, query: a.settingsQuery})
}

func (a *app) openPlugins() {
	a.showMain()
	a.open(route{page: pagePlugins})
}

// changed applies the settings everywhere and keeps them.
func (a *app) changed() {
	bump(a.settingsRev)
	a.settings.applyGlass()
	a.settings.save()
	// 原生主题切换同步等待窗口线程，无窗口渲染由 Tester 的主题控制。
	if a.win != nil {
		a.settings.applyAppearance()
	}
	if a.notch != nil {
		a.notch.setEnabled(a.settings.Notch)
	}
	a.redraw()
}

// 拖动时预览，松开后再写盘。键盘调整没有按压阶段，直接保存。
func (a *app) saveSlider(slider ui.Element, apply func()) {
	var down, dirty bool
	save := func() {
		if !dirty || down {
			return
		}
		dirty = false
		if err := a.settings.save(); err != nil {
			a.say(T("Could not save display preferences"))
		}
	}
	slider.OnPress(func(pressed bool) { down = pressed; save() }).OnChange(func() {
		apply()
		// 仅刷新预览，重建设置面板会让正在拖动的滑杆丢失指针。
		bump(a.previewRev)
		dirty = true
		a.redraw()
		save()
	})
}

func (a *app) coverBackdropSlider(key, label string, value *float64, disabled bool) {
	ui.Row().Key(key).Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
		v := ui.NewSignal(float64(*value))
		slider := glassSlider(v, 0, 100).Key("slider").Step(5).Style(mygostyle.Width(150)).Label(label).Disabled(disabled)
		a.saveSlider(slider, func() { *value = v.Peek() })
		ui.Text(func() string { return strconv.Itoa(int(v.Get()+0.5)) + "%" }).Style(mygostyle.Width(36), mygostyle.FontSize(12), mygostyle.TextAlign(mygostyle.End))
	})
}

func (a *app) mvSettingSlider(key, label string, value *float64, low, high float64) {
	ui.Row().Key(key).Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
		v := ui.NewSignal(float64(*value))
		slider := glassSlider(v, low, high).Key("slider").Step(1).Style(mygostyle.Width(150)).Label(label)
		a.saveSlider(slider, func() { *value = v.Peek() })
		ui.Text(func() string { return strconv.Itoa(int(v.Get() + 0.5)) }).Style(mygostyle.Width(34), mygostyle.FontSize(12), mygostyle.TextAlign(mygostyle.End))
	})
}

// intSettingSlider 把整数设置接到滑块上：拖动时只更新数字，松开后再写盘，
// 键盘调整则立即保存。
func (a *app) intSettingSlider(key, label string, value *int, low, high, step float64) {
	ui.Row().Key(key).Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
		v := ui.NewSignal(min(high, max(low, float64(*value))))
		slider := glassSlider(v, low, high).Key("slider").Step(step).Style(mygostyle.Width(150)).Label(label)
		a.saveSlider(slider, func() { *value = int(v.Peek() + 0.5) })
		ui.Text(func() string { return strconv.Itoa(int(v.Get() + 0.5)) }).Style(mygostyle.Width(34), mygostyle.FontSize(12), mygostyle.TextAlign(mygostyle.End))
	})
}

// systemLanguages are the languages the system prefers; tests replace it.
var systemLanguages = func() []string { return mygo.App.PreferredLanguages() }

// 自启由系统持有状态，避免本地设置覆盖用户在系统设置里的选择。
var (
	openAtLogin = func() bool {
		// 无头视图没有原生事件循环，应用就绪后才能同步读取系统状态。
		return mygo.App.IsReady() && mygo.App.OpenAtLogin()
	}
	setOpenAtLogin = mygo.App.SetOpenAtLogin
)

// setLanguage speaks another language from now on: the views say it as they
// redraw; the menus, and what the sources wrote out in it, are made anew.
func (a *app) setLanguage(code string) {
	a.settings.Language = code
	i18n.SetLanguage(i18n.Resolve(code, systemLanguages()))
	a.changed()
	if a.win != nil {
		a.setMenu()
		a.refreshTray()
	}
	if lib := a.libOf(local.ID); lib != nil {
		a.libraryChanged(lib)
	}
	// A plugin's pages are in the language it was asked in.
	if lib := a.library; pluginOf(lib) != nil {
		a.libraryChanged(lib)
	}
}

// 跟随系统时设置值本身不能代表实际显示语言。
func (a *app) viewLanguage() string {
	a.settingsRev.Get()
	return i18n.Language()
}

// choice is a select of labels, to translate, reporting the index of the one
// chosen once it changes.
func choice(key, label string, labels []string, at int, apply func(int)) {
	names := make([]string, len(labels))
	for i, l := range labels {
		names[i] = T(l)
	}
	chosen := ui.NewSignal(names[max(at, 0)])
	glassSelect(chosen, names).Key(key).Label(label).Style(mygostyle.Width(170)).OnChange(func() {
		for i, n := range names {
			if n == chosen.Peek() {
				apply(i)
				return
			}
		}
	})
}

// settingsRow is a setting: what it is, what it means,
// and its control. It shows if a search finds it.
type settingsRow func(label, desc string, control func())

// settingsBlock is anything else in the settings, which a search finds by text.
type settingsBlock func(text string, draw func())

// settingsSection is a page of the settings. Its build only says what it has
// through row and block, for a search to go through them without drawing.
type settingsSection struct {
	id, title string
	icon      *ui.SVG
	group     int
	build     func(row settingsRow, block settingsBlock)
}

// 设置标题为中英文之间留了空格，搜索「B站」和「B 站」应当得到相同的账号入口。
func settingsMatch(query string, texts ...string) bool {
	query = strings.ReplaceAll(query, " ", "")
	for _, t := range texts {
		if strings.Contains(strings.ReplaceAll(strings.ToLower(t), " ", ""), query) {
			return true
		}
	}
	return false
}

func (a *app) settingsView() {
	c := ui.Current()
	p := appPalette
	accent := a.settings.accentPreset()
	p.accent = mygostyle.LightDark(accent.light, accent.dark)
	ui.Watch(c.WindowActive().Get, func(active, _ bool) {
		if !active {
			a.endShortcutRecording()
		} else if a.settingsPage == "general" || a.settingsQuery != "" {
			bump(a.settingsRev)
		}
	})
	ui.OnCleanup(a.endShortcutRecording)
	ui.DynamicOn(a.settingsRev.Get, func(int) {
		if a.route.page != pageSettings && a.shortcutEdit.recording == "" {
			ui.Shortcut(ui.Cmd, ui.KeyF, func() { a.settingsSearchBox.Focus() })
		}
	})
	ui.DynamicOn(a.viewLanguage, func(string) { a.settingsContent(p) })
	a.collectionDialog(p)
}

func (a *app) settingsPageView() {
	ui.Box().Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Bottom(playerBarHeight)).Children(a.settingsView)
}

func settingsNavWidth() float32 {
	if i18n.Language() == i18n.English {
		// 218 会把 "General and Appearance" 截成 "General and Appeara…"，加宽到放得下最长的分类名。
		return 236
	}
	return narrowNavWidth
}

// 分类栏和搜索框在设置与音源管理间共用。
func (a *app) settingsLayout(p palette, body func()) {
	c := ui.Current()
	sections := a.settingsSections(p)
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill), mygostyle.Align(mygostyle.Stretch)).Children(func() {
		width := settingsNavWidth()
		// 和曲库侧栏共用实底，选中标记的亮度不会叠加在整块磨砂玻璃上。
		nav := ui.Column().Style(mygostyle.Width(width-16), mygostyle.Margin(8, 8, 0, 8), mygostyle.NoShrink(true),
			mygostyle.Padding(8, 6), mygostyle.Gap(6), mygostyle.Radius(12), mygostyle.Overflow(mygostyle.Clip),
			mygostyle.Background(func() mygostyle.Color { return sidebarSurface(c.Theme()) }))
		nav.Children(func() {
			ui.Box().Style(mygostyle.PaddingTop(func() float32 {
				if c.TitleBar().Get().Left > 0 {
					return topBar() - 10
				}
				return 0
			})).DragWindow().Children(func() {
				ui.ButtonBase().Label(T("Home")).OnClick(func() { a.open(route{page: pageHome}) }).Children(a.sidebarBrand)
			})
			ui.ScrollView().Key("settings-navigation").Style(mygostyle.Grow(1), mygostyle.MinHeight(0), mygostyle.PaddingEnd(6), mygostyle.Gap(func() float32 {
				if c.Size().Get().Height < 620 {
					return 0
				}
				return 2
			})).Children(func() {
				ui.Dynamic(func() {
					a.settingsRev.Get()
					margin := float32(12)
					if c.Size().Get().Height <= 705 {
						margin = 5
					}
					groups := []string{T("Listening Experience"), T("Sources and Sharing"), T("Application")}
					selected := a.settingsPage
					if selected == "" {
						selected = "common"
					}
					if a.route.page == pagePlugins {
						selected = "plugins"
					}
					previous := -1
					for _, sec := range sections {
						if sec.id != "common" && sec.group != previous {
							ui.Text(groups[sec.group]).Style(mygostyle.FontSize(11), mygostyle.TextColor(p.faint), mygostyle.Margin(margin, 9, 3, 9))
							previous = sec.group
						}
						a.settingsNavItem(sec, a.settingsQuery == "" && selected == sec.id)
					}
				})
			})
		})
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Background(mygostyle.Palette.Background)).Children(func() {
			ui.Row().Style(mygostyle.Height(topBar()), mygostyle.NoShrink(true), mygostyle.PaddingLeft(func() float32 {
				_, extra := a.pageArea()
				return 24 + extra
			}),
				mygostyle.PaddingRight(func() float32 { return max(24, c.TitleBar().Get().Right+8) }),
				mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).DragWindow().Children(func() {
				toolbarGroup(a.glassOn(c), func() {
					back := iconButton(iconBack, 16, p.muted, T("Back")).Key("settings-back").Disabled(len(a.history) == 0).OnClick(a.back)
					forward := iconButton(iconForward, 16, p.muted, T("Forward")).Key("settings-forward").Disabled(len(a.forward) == 0).OnClick(a.goForward)
					a.historyHint(back, false)
					a.historyHint(forward, true)
					iconButton(iconHome, 16, p.text, T("Back to Home")).Tooltip(T("Back to Home")).OnClick(func() { a.open(route{page: pageHome}) })
				})
				a.settingsSearch(p)
			})
			body()
		})
	})
}

func (a *app) settingsContent(p palette) {
	a.settingsLayout(p, func() {
		ui.Dynamic(func() {
			a.settingsRev.Get()
			a.updaterRev.Get()
			sections := a.settingsSections(p)
			current := sections[0]
			for _, sec := range sections {
				if sec.id == a.settingsPage {
					current = sec
				}
			}
			query := strings.ToLower(strings.TrimSpace(a.settingsQuery))
			if query == "bilibili" {
				query = strings.ToLower(T("Bilibili"))
			}
			if current.id == "device-sync" && query == "" {
				d := &a.device
				if d.plan != nil && d.plan.mode != syncAuto && !d.plan.savingCode {
					a.deviceReviewView()
					return
				}
				if d.result != nil && d.plan == nil {
					a.deviceResultView()
					return
				}
			}
			ui.ScrollView().Key(current.id+"\x00"+query).TrackScroll(a.pageScroll).Style(mygostyle.Grow(1), mygostyle.MinHeight(0), a.pagePadding(pageGap, 24, 32)).Children(func() {
				title := current.title
				if query != "" {
					title = T("Search Results")
				}
				toolPageTitle(title).Style(mygostyle.FontSize(23), mygostyle.MarginBottom(10))
				if query == "" {
					a.settingsGroup(p, current, "", "")
					return
				}
				found := false
				// 先放音源账号，避免被同平台的长投稿模板挤出首屏。
				for _, lib := range a.allLibs {
					desc := T("Sources and Plugins")
					if (lib.can("stream") || lib.src.Info().Playback == music.PlaybackRemote) && (lib.can("account") || lib.can("signIn")) {
						desc = T("Music account")
					}
					if lib.account != nil {
						desc += " · " + lib.account.Name
					}
					alias := ""
					if lib.id == "bilibili" {
						alias = T("Bilibili")
					}
					if !settingsMatch(query, lib.name(), lib.id, alias, desc) {
						continue
					}
					found = true
					settingsRowView(p, lib.name(), desc, func() {
						actionButton(T("Manage")).Label(Tf("Manage %s", lib.name())).OnClick(func() { a.openPluginDetails(lib) })
					})
				}
				for _, sec := range sections {
					if sec.id != "common" && a.settingsFinds(sec, query) {
						found = true
						a.settingsGroup(p, sec, sec.title, query)
					}
				}
				if !found {
					ui.Text(T("No settings found")).Style(mygostyle.FontSize(13), mygostyle.TextColor(p.muted))
				}
			})
		})
	})
}

func (a *app) settingsSearch(p palette) {
	query := ui.NewSignal(a.settingsQuery)
	change := func() {
		a.settingsQuery = query.Peek()
		if a.settingsQuery != "" {
			a.mobileLists.leaveDAV()
		}
		if a.route.page == pagePlugins {
			a.settingsSearchFocus = true
			a.open(route{page: pageSettings, id: a.settingsPage, query: a.settingsQuery})
		} else if a.route.page == pageSettings {
			if a.scrolled.route == a.route {
				a.scrolled.query = a.settingsQuery
			}
			a.route.query = a.settingsQuery
		}
		a.pageScroll.ScrollTo(0, 0)
		bump(a.settingsRev)
	}
	a.toolbarSearch(p).Style(mygostyle.Grow(1), mygostyle.MaxWidth(380)).Children(func() {
		input := filterInput(p, query, T("Search settings, sources and accounts"), change, nil)
		input.Key("settings-search").Ref(&a.settingsSearchBox).Label(T("Search Settings"))
		if a.settingsSearchFocus {
			input.Focus()
			a.settingsSearchFocus = false
		}
	})
}

func (a *app) settingsNavItem(sec settingsSection, selected bool) {
	button := a.navButton(sec.icon, sec.title, selected).Key(sec.id)
	if sec.id == "playback" {
		a.effectsHint(button)
	}
	button.OnClick(func() {
		a.endShortcutRecording()
		a.shortcutEdit.confirm = false
		a.settingsQuery = ""
		if sec.id == "plugins" {
			a.openPlugins()
			return
		}
		if a.inSettings() {
			a.open(route{page: pageSettings, id: sec.id})
			return
		}
		a.settingsPage = sec.id
		a.pageScroll.ScrollTo(0, 0)
		bump(a.settingsRev)
	})
}

func (a *app) settingsFinds(sec settingsSection, query string) bool {
	if settingsMatch(query, sec.title) {
		return true
	}
	found := false
	sec.build(func(label, desc string, _ func()) { found = found || settingsMatch(query, label, desc) }, func(text string, _ func()) { found = found || settingsMatch(query, text) })
	return found
}

func (a *app) settingsGroup(p palette, sec settingsSection, title, query string) {
	if title != "" {
		ui.Text(title).Style(mygostyle.FontSize(15), mygostyle.FontWeight(600), mygostyle.TextColor(p.text), mygostyle.Margin(20, 0, 8, 0))
	}
	all := query == "" || settingsMatch(query, sec.title)
	ui.Column().Key(sec.id).Children(func() {
		sec.build(func(label, desc string, control func()) {
			if all || settingsMatch(query, label, desc) {
				settingsRowView(p, label, desc, control)
			}
		}, func(text string, draw func()) {
			if all || settingsMatch(query, text) {
				draw()
			}
		})
	})
}

func settingsHeading(block settingsBlock, title string, glyph *ui.SVG) {
	block(title, func() {
		ui.Row().Style(mygostyle.Padding(16, 0, 6, 0), mygostyle.Gap(7), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Icon(glyph).Style(mygostyle.Width(15), mygostyle.Height(15), mygostyle.TextColor(appPalette.muted)).IgnoreInput(true)
			ui.Text(title).Style(mygostyle.FontSize(15), mygostyle.FontWeight(650), mygostyle.TextColor(appPalette.text))
			ui.Box().Style(mygostyle.Grow(1), mygostyle.Height(1), mygostyle.MarginStart(6), mygostyle.Background(appPalette.hairline))
		})
	})
}

// 只改排列方向，缩放时不重建输入控件所在的容器。
func settingsRowView(p palette, label, desc string, control func()) {
	size := ui.Current().Size()
	narrow := func() bool { return size.Get().Width-settingsNavWidth() < 520 }
	row := ui.Row().Style(mygostyle.Margin(0, -8), mygostyle.Padding(9, 8), mygostyle.Gap(20), mygostyle.Align(mygostyle.Center), mygostyle.MinHeight(46),
		mygostyle.Radius(8), mygostyle.Hover(mygostyle.Background(p.hover)),
		mygostyle.When(func() bool { return size.Get().Height <= 705 }, mygostyle.PaddingY(6)),
		mygostyle.When(narrow, mygostyle.Direction(mygostyle.Vertical), mygostyle.Gap(8), mygostyle.Align(mygostyle.Start)))
	row.Children(func() {
		ui.Column().Style(mygostyle.Grow(1), mygostyle.Shrink(1), mygostyle.MinWidth(0), mygostyle.Gap(3)).Children(func() {
			ui.Text(label).Style(mygostyle.FontSize(14), mygostyle.FontWeight(500))
			if desc != "" {
				ui.Text(desc).Style(mygostyle.FontSize(12.5), mygostyle.TextColor(p.muted), mygostyle.LineHeight(1.35))
			}
		})
		control()
	})
}

// settingsSections are the pages of the settings, those that apply here.
func (a *app) settingsSections(p palette) []settingsSection {
	s := &a.settings
	var sections []settingsSection
	add := func(id, title string, icon *ui.SVG, group int, build func(settingsRow, settingsBlock)) {
		sections = append(sections, settingsSection{id: id, title: title, icon: icon, group: group, build: build})
	}
	// 常用设置与各分类共用控件和保存逻辑，搜索只遍历原分类。
	appearance := func(row settingsRow) {
		row(T("Appearance"), "", func() {
			modes := []string{"system", "light", "dark"}
			i := 0
			for k, m := range modes {
				if m == s.Appearance {
					i = k
				}
			}
			segmented(&i, func(v int) {
				i = v
				s.Appearance = modes[i]
				a.changed()
			}, T("System"), T("Light"), T("Dark")).Key("appearance")
		})
	}
	playback := func(row settingsRow) {
		row(T("Quality"), T("What's asked of plugins that have a choice, from the next song on"), func() {
			labels := make([]string, len(qualityLevels))
			at := 1
			for i, q := range qualityLevels {
				labels[i] = q.label
				if q.level == s.Quality {
					at = i
				}
			}
			choice("quality", T("Quality"), labels, at, func(i int) {
				s.Quality = qualityLevels[i].level
				a.changed()
			})
		})
		row(T("Even Out Loudness"), T("Adjust each song's volume by what its plugin measured of it, for them to sound as loud as each other"), func() {
			normalize := switchSetting(&s.Normalize, "", func() {
				a.setPlayerVolume(a.volume)
				a.changed()
			}).Label(T("Even Out Loudness")).Key("normalize")
			a.effectsHint(normalize)
		})
	}
	lyricScript := func(row settingsRow) {
		row(T("Chinese Lyrics"), T("Use the same text in lyrics, visualizers and share cards"), func() {
			labels, selected := make([]string, len(lyricScripts)), 0
			for index, option := range lyricScripts {
				labels[index] = option.label
				if s.LyricsScript == option.id {
					selected = index
				}
			}
			choice("lyrics-script", T("Chinese Lyrics"), labels, selected, func(index int) {
				s.LyricsScript = lyricScripts[index].id
				a.saveLyricChoices()
			})
		})
	}
	downloads := func(row settingsRow) {
		row(T("Download Quality"), T("Default quality requested from plugins when downloading songs"), func() {
			labels := make([]string, len(downloadQualityLevels))
			at := 0
			for i, q := range downloadQualityLevels {
				labels[i] = q.label
				if q.level == s.DownloadQuality {
					at = i
				}
			}
			choice("download-quality", T("Download Quality"), labels, at, func(i int) {
				s.DownloadQuality = downloadQualityLevels[i].level
				a.changed()
			})
		})
		folderDesc := strings.TrimSpace(s.DownloadDirectory)
		if folderDesc == "" {
			if sysDir := defaultSystemDownloadDir(); sysDir != "" {
				folderDesc = Tf("Default: %s", sysDir)
			} else {
				folderDesc = T("System downloads folder")
			}
		}
		row(T("Download Folder"), folderDesc, func() {
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				if s.DownloadDirectory != "" {
					actionButton(T("Reset")).Key("reset-download-folder").OnClick(func() {
						s.DownloadDirectory = ""
						a.changed()
					})
				}
				actionButton(T("Browse…")).Key("choose-download-folder").OnClick(func() {
					go func() {
						picked := pickDownloadFolder(a)
						if picked == "" {
							return
						}
						dir, err := downloadDir(picked)
						a.post(func() {
							if a.quitting {
								return
							}
							if err != nil {
								a.say(T("Check the download location"))
								return
							}
							s.DownloadDirectory = dir
							a.changed()
						})
					}()
				})
			})
		})
	}
	sources := func(row settingsRow, _ settingsBlock) {
		row(T("Source accounts and permissions"), T("Manage music sources, sign-in and plugin permissions"), func() {
			actionButton(T("Manage")).OnClick(a.openPlugins)
		})
	}
	add("common", T("Common Settings"), iconPrefsCommon, 0, func(row settingsRow, block settingsBlock) {
		appearance(row)
		playback(row)
		lyricScript(row)
		downloads(row)
		sources(row, block)
	})
	add("general", T("General and Appearance"), iconPrefsAppearance, 0, func(row settingsRow, block settingsBlock) {
		row(T("Language"), "", func() {
			follow := T("Follow System")
			names := []string{follow}
			chosen := ui.NewSignal(follow)
			for _, l := range i18n.Languages {
				names = append(names, l.Name)
				if l.Code == s.Language {
					chosen.Set(l.Name)
				}
			}
			glassSelect(chosen, names).Key("language").Label(T("Language")).Style(mygostyle.Width(170)).OnChange(func() {
				code := i18n.System
				for _, l := range i18n.Languages {
					if l.Name == chosen.Peek() {
						code = l.Code
					}
				}
				a.setLanguage(code)
			})
		})
		appearance(row)
		row(T("Liquid Glass"), T("Frosted, see-through bars and controls"), func() {
			modes := []string{"on", "system", "off"}
			i := 0
			for k, m := range modes {
				if m == s.glassMode() {
					i = k
				}
			}
			control := segmented(&i, func(v int) {
				i = v
				s.Glass = modes[i]
				a.changed()
			}, T("On"), T("Follow System"), T("Off")).Key("liquid-glass")
			a.settingHint(control, T("Liquid Glass"), previewGlass)
		})
		row(T("Reduce Motion"), T("No sliding, bouncing or pulsing effects"), func() {
			switchSetting(&s.ReduceMotion, "", func() {
				a.changed()
			}).Label(T("Reduce Motion")).Key("reduce-motion")
		})
		row(T("Hover previews"), T("Choose how much to show when the pointer rests."), func() {
			modes := []string{"compact", "", "rich"}
			at := slices.Index(modes, s.HintDensity)
			if at < 0 {
				at = 1
			}
			segmented(&at, func(i int) {
				s.HintDensity = modes[i]
				a.changed()
			}, T("Text only"), T("Standard"), T("Rich preview")).Key("hint-density")
		})
		row(T("Hover delay"), T("Wait before showing a preview. Keyboard focus stays immediate."), func() {
			modes := []string{"fast", "", "slow"}
			at := slices.Index(modes, s.HintTiming)
			if at < 0 {
				at = 1
			}
			segmented(&at, func(i int) {
				s.HintTiming = modes[i]
				a.changed()
			}, T("Fast · 160 ms"), T("Standard · 280 ms"), T("Slow · 560 ms")).Key("hint-delay")
		})
		settingsHeading(block, T("Playback Display"), iconAlbum)
		row(T("Accent Color"), T(s.accentPreset().label), func() {
			ui.Row().Style(mygostyle.Gap(10)).Children(func() {
				for _, option := range accentPresets {
					color := mygostyle.LightDark(option.light, option.dark)
					choiceGlass(ui.ButtonBase(), 14, func() bool { return option.id == s.accentPreset().id }).Key(option.label).Label(T(option.label)).Tooltip(T(option.label)).
						Style(mygostyle.Width(28), mygostyle.Height(28), mygostyle.Radius(14), mygostyle.Background(color), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).
						OnClick(func() {
							if s.Accent != option.id {
								s.Accent = option.id
								a.changed()
							}
						}).Children(func() {
						if option.id == s.accentPreset().id {
							ui.Icon(iconCheck).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.TextColor(p.onAccent))
						}
					})
				}
			})
		})
		row(T("Follow Cover Accent"), T("Use the playing cover's color across the app"), func() {
			switchSetting(&s.AccentFollowsCover, "", func() {
				a.changed()
			}).Label(T("Follow Cover Accent")).Key("follow-cover-accent")
		})
		row(T("Cover Backdrop"), T("Use cover colors in the header and behind Now Playing"), func() {
			control := switchSetting(&s.CoverBackdrop, "", func() {
				a.changed()
			}).Label(T("Cover Backdrop")).Key("cover-backdrop")
			a.settingHint(control, T("Cover Backdrop"), previewBackdrop)
		})
		coverStyleDisabled := !s.CoverBackdrop || s.Fog
		presetHint := T("For Now Playing")
		if s.Fog && s.CoverBackdrop {
			presetHint = T("Turn off Fog Backdrop to adjust the cover")
		}
		row(T("Backdrop Presets"), presetHint, func() {
			ui.Row().Key("backdrop-presets").Style(mygostyle.Wrap(true), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				for _, preset := range []struct {
					key, label string
					style      coverBackdropStyle
				}{
					{"crisp", T("Crisp"), coverBackdropStyle{Blur: 10, Shade: 30}},
					{"soft", T("Soft"), coverBackdropStyle{Blur: 85, Shade: 50}},
					{"dark", T("Dark"), coverBackdropStyle{Blur: 70, Shade: 80}},
					{"reset", T("Reset"), defaultCoverBackdropStyle()},
				} {
					button := actionButton(preset.label).Key(preset.key).Style(mygostyle.Height(28), mygostyle.Padding(0, 8, 0, 8)).Disabled(coverStyleDisabled)
					if preset.key != "reset" && s.CoverBackdropStyle == preset.style {
						button.Style(mygostyle.Background(p.press))
					}
					button.OnClick(func() {
						s.CoverBackdropStyle = preset.style
						a.changed()
					})
				}
			})
		})
		row(T("Backdrop Blur"), "", func() {
			a.coverBackdropSlider("backdrop-blur", T("Backdrop Blur"), &s.CoverBackdropStyle.Blur, coverStyleDisabled)
		})
		row(T("Backdrop Shade"), "", func() {
			a.coverBackdropSlider("backdrop-shade", T("Backdrop Shade"), &s.CoverBackdropStyle.Shade, coverStyleDisabled)
		})
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			settingsHeading(block, T("Desktop"), iconLaptop)
			label := T("Launch at login")
			startupEnabled := openAtLogin()
			row(label, "", func() {
				enabled := startupEnabled
				switchSetting(&enabled, "", func() {
					err := setOpenAtLogin(enabled)
					a.startupFailed = err != nil
					if err != nil {
						log.Printf("launch at login: %v", err)
					}
					bump(a.settingsRev)
				}).Label(label).Key("open-at-login")
			})
			if a.startupFailed {
				// 搜索结果按开关名称保留提示，且不会依赖系统错误的语言。
				block(label, func() {
					message := T("Could not change launch at login. Check Settings > Apps > Startup.")
					if runtime.GOOS == "darwin" {
						message = T("Could not change launch at login. Check System Settings > General > Login Items.")
					}
					ui.Text(message).Key("startup-error").Role(ui.RoleAlert).Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.RGB(184, 54, 54)), mygostyle.Margin(8, 16, 8, 16))
				})
			}
			row(T("Start in background at login"), T("Do not open the main window when the app starts at login"), func() {
				switchSetting(&s.LaunchAtLoginBackground, "", func() {
					err := s.save()
					a.startupBackgroundFailed = err != nil
					if err != nil {
						s.LaunchAtLoginBackground = !s.LaunchAtLoginBackground
						log.Printf("save background startup setting: %v", err)
					}
					bump(a.settingsRev)
				}).Label(T("Start in background at login")).Key("open-at-login-background").Disabled(!startupEnabled)
			})
			if a.startupBackgroundFailed {
				block(T("Start in background at login"), func() {
					ui.Text(T("Could not save background startup setting. Try again.")).Key("startup-background-error").
						Role(ui.RoleAlert).Style(mygostyle.FontSize(12), mygostyle.TextColor(mygostyle.RGB(184, 54, 54)), mygostyle.Margin(8, 16, 8, 16))
				})
			}
		}
		// Only on macOS: elsewhere the icon is always in the notification
		// area.
		if runtime.GOOS == "darwin" {
			row(T("App Icon"), T("Shown in the menu bar, it opens the window again after you close it"), func() {
				labels := make([]string, len(appIcons))
				at := 0
				for i, ic := range appIcons {
					labels[i] = ic.label
					if ic.id == s.AppIcon {
						at = i
					}
				}
				choice("app-icon", T("App Icon"), labels, at, func(i int) {
					s.AppIcon = appIcons[i].id
					a.changed()
					a.changeAppIcon()
				})
			})
		}
		if a.notch != nil {
			settingsHeading(block, T("Notch Player"), iconLaptop)
			row(T("Show the Notch Player"), T("A small player at the notch on top of the screen, which opens as the pointer rests on it"), func() {
				switchSetting(&s.Notch, "", func() {
					a.changed()
				}).Label(T("Show the Notch Player")).Key("notch")
			})
			row(T("Show Activity While Playing"), T("The cover and levels beside the notch, which can cover menu bar icons there"), func() {
				switchSetting(&s.NotchActivity, "", func() {
					a.changed()
				}).Label(T("Show Activity While Playing")).Key("activity").Disabled(!s.Notch)
			})
			row(T("Keep It Showing Without a Notch"), T("When off, move the pointer to the top center of the screen to bring it up, without covering the menu bar"), func() {
				switchSetting(&s.NotchVirtual, "", func() {
					a.changed()
				}).Label(T("Keep It Showing Without a Notch")).Key("virtual").Disabled(!s.Notch)
			})
		}
	})
	add("layout", T("Interface layout"), iconPrefsLayout, 0, a.layoutSettings)
	add("playback", T("Playback"), iconPrefsPlayback, 0, func(row settingsRow, block settingsBlock) {
		settingsHeading(block, T("Sound and Quality"), iconVolume)
		playback(row)
		a.playbackTransitionSettings(row, block)
	})
	add("favorites", T("Song favorites"), iconHeart, 0, a.favoriteSettings)
	add("lyrics", T("Lyrics and Visualizers"), iconPrefsLyrics, 0, func(row settingsRow, block settingsBlock) {
		settingsHeading(block, T("Playback Display"), iconLyrics)
		row(T("Match Lyrics Automatically"), T("Search AMLL by title and artist for word timing. Manual choices and instrumental tracks are skipped."), func() {
			switchSetting(&s.AutoMatchLyrics, "", func() {
				a.changed()
				a.reloadMatchedLyrics()
			}).Label(T("Match Lyrics Automatically")).Key("auto-match-lyrics")
		})
		row(T("Extra Lyric Source"), T("When automatic matching is on, also search this source by title and artist to fill missing translations or romanization."), func() {
			ids, labels := []string{""}, []string{T("Off")}
			for _, lib := range a.libs {
				if canSearchKind(lib, music.SearchTracks) && lib.can("lyrics") {
					ids, labels = append(ids, lib.id), append(labels, lib.name())
				}
			}
			choice("lyric-supplement", T("Extra Lyric Source"), labels, max(0, slices.Index(ids, s.LyricSupplement)), func(i int) {
				s.LyricSupplement = ids[i]
				a.changed()
				if s.AutoMatchLyrics {
					a.reloadMatchedLyrics()
				}
			})
		})
		row(T("Default Lyric Timing"), T("Used unless this song version has its own timing. Audio and MV stay unchanged."), func() {
			ui.Column().Style(mygostyle.Gap(6)).Children(func() {
				ui.Text(func() string { a.ps.lyricsRev.Get(); return lyricOffsetLabel(s.LyricsOffsetMs) }).Style(mygostyle.FontSize(12))
				a.lyricTimingControls(nil, true, false)
			})
		})
		lyricScript(row)
		row(T("Blur surrounding lyrics"), T("Keep the current line sharp during playback."), func() {
			on := !s.ClearLyricNeighbors
			control := switchSetting(&on, "", func() {
				s.ClearLyricNeighbors = !on
				a.changed()
			}).Label(T("Blur surrounding lyrics")).Key("blur-lyrics")
			a.settingHint(control, T("Blur surrounding lyrics"), previewLyrics)
		})
		row(T("Now Playing Style"), T("Show the song playing as its cover, or as a record or a cassette turning as it plays"), func() {
			labels := make([]string, len(playerStyles))
			at := 0
			for i, ps := range playerStyles {
				labels[i] = ps.label
				if ps.id == s.PlayerStyle {
					at = i
				}
			}
			choice("player-style", T("Now Playing Style"), labels, at, func(i int) {
				s.PlayerStyle = playerStyles[i].id
				a.changed()
			})
		})
		betterLyricsDescription := T("Share the current track, position and source lyrics on this computer")
		if a.betterLyricsStatus != "" {
			betterLyricsDescription = a.betterLyricsStatus
		}
		row(T("Share with BetterLyrics"), betterLyricsDescription, func() {
			switchSetting(&s.BetterLyricsIntegration, "", func() {
				a.changed()
				a.setBetterLyricsIntegration()
			}).Label(T("Share with BetterLyrics")).Key("betterlyrics")
		})
		row(T("Allow BetterLyrics to Change Lyrics"), T("Save manually selected lyrics on this computer"), func() {
			switchSetting(&s.BetterLyricsLyricsWrite, "", func() {
				a.changed()
				a.setBetterLyricsIntegration()
			}).Label(T("Allow BetterLyrics to Change Lyrics")).Key("betterlyrics-write").Disabled(!s.BetterLyricsIntegration)
		})
		row(T("Restore Current Song Lyrics"), T("Clear the manual choice and use the original source"), func() {
			hasOverride := a.betterLyricsOverrides != nil && a.pl != nil && a.pl.Current() != nil &&
				a.betterLyricsOverrides.Has(a.betterLyricsSongKey(*a.pl.Current()))
			actionButton(T("Restore Current Song Lyrics")).Key("betterlyrics-clear").Disabled(!hasOverride).OnClick(func() {
				a.clearBetterLyricsOverride()
			})
		})
		if a.anyCan("comments") {
			settingsHeading(block, T("Playback Content"), iconComment)
			row(T("Top Comments in Quiet Parts"), T("In intros, breaks and outros, a song's top comments show in place of the lyrics"), func() {
				switchSetting(&s.HotComments, "", func() {
					a.changed()
				}).Label(T("Top Comments in Quiet Parts")).Key("hot-comments")
			})
		}
		settingsHeading(block, T("Experiments"), iconFlask)
		row(T("Smoke on the Progress Bar"), T("The progress bar turns into a light trailing smoke, moving with the music. Uses a little more power."), func() {
			switchSetting(&s.Smoke, "", func() {
				a.changed()
			}).Label(T("Smoke on the Progress Bar")).Key("smoke")
		})
		row(T("Fog Backdrop"), T("Now Playing's backdrop turns into fog in the cover's colors, rising with the bass. Still being polished; uses a little more power."), func() {
			control := switchSetting(&s.Fog, "", func() {
				a.changed()
			}).Label(T("Fog Backdrop")).Key("fog")
			a.settingHint(control, T("Fog Backdrop"), previewFog)
		})
		row(T("Grow From the Cover"), T("Now Playing opens out of the cover in the player bar and shrinks back into it, rather than sliding up from the bottom"), func() {
			switchSetting(&s.GrowFromCover, "", func() {
				a.changed()
			}).Label(T("Grow From the Cover")).Key("grow-from-cover")
		})
	})
	add("mv", T("MV and Podcasts"), iconPrefsMV, 0, func(row settingsRow, block settingsBlock) {
		settingsHeading(block, T("MV"), iconVideo)
		row(T("MV Background"), T("Show video in the MV tab. Reduce Motion keeps the lyrics and stops video loading."), func() {
			switchSetting(&s.MVBackground, "", func() {
				if !s.MVBackground {
					a.closeMV()
				}
				a.changed()
			}).Label(T("MV Background")).Key("mv-background")
		})
		row(T("Preferred MV Source"), T("Search and automatic matching try this source first; the other is the fallback when it has nothing playable."), func() {
			values := []string{string(mv.SourceNetease), string(mv.SourceBilibili)}
			labels := []string{T("NetEase Cloud Music"), T("Bilibili")}
			preferred := s.MVSource
			if preferred == "" {
				preferred = string(mv.SourceNetease)
			}
			at := slices.Index(values, preferred)
			choice("mv-source", T("Preferred MV Source"), labels, at, func(selected int) {
				s.MVSource = values[selected]
				a.closeMV()
				a.changed()
			})
		})
		row(T("Find MVs Automatically"), T("When a song's MV page opens without an MV yet, pick the best match that agrees on title and length, or the first result of a search by song name. Uses the network."), func() {
			switchSetting(&s.MVAutoMatch, "", func() {
				a.changed()
			}).Label(T("Find MVs Automatically")).Key("mv-auto-match")
		})
		account := T("Sign in to get higher quality MV streams.")
		if a.mvFromPlugin {
			account = T("Using the Bilibili plugin's sign-in.")
		} else if a.mvCredential != "" {
			account = T("Signed in.")
			if a.mvAccount != "" {
				account = Tf("Signed in as %s", a.mvAccount)
			}
		} else if a.mvPluginAvailable {
			account = T("The Bilibili plugin is signed in.")
		}
		row(T("Bilibili Account"), account, func() {
			if a.mvCredential != "" {
				pillButton(nil, a.mvSignOutLabel(), p.hover.Over(p.bg), p.text).Key("mv-account-out").OnClick(func() {
					a.signOutMV()
				})
				return
			}
			ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
				// 插件登录只作建议，用户点了才复用。
				if a.mvPluginAvailable {
					pillButton(nil, T("Use the plugin's sign-in"), p.hover.Over(p.bg), p.text).Key("mv-account-plugin").OnClick(func() {
						a.useMVPluginLogin()
					})
				}
				pillButton(nil, T("Sign In"), p.accent, p.onAccent).Key("mv-account-in").OnClick(func() {
					a.openMVLoginInline()
				})
			})
		})
		// 登录在当前分类内展开，保留 Cookie 输入与取消状态。
		block(T("Bilibili Account"), func() {
			ui.Show(ensureSignal(&a.mvLogin.open), func() {
				if !a.mvLogin.inline {
					return
				}
				ui.Column().Style(mygostyle.Padding(12, 16), mygostyle.Gap(10)).Children(func() {
					a.mvLoginBody(p, T("Done"), func() {
						ensureSignal(&a.mvLogin.open).Set(false)
						a.mvLogin.inline = false
					})
				})
			})
		})
		row(T("MV Quality Limit"), T("Actual quality depends on the video and your sign-in status."), func() {
			levels := []int{480, 720, 1080}
			labels := []string{"480p", "720p", "1080p"}
			at := slices.Index(levels, a.mvQualityOptions().Limit())
			choice("mv-quality", T("MV Quality Limit"), labels, at, func(selected int) {
				s.MVQuality = levels[selected]
				a.closeMV()
				a.changed()
			})
		})
		row(T("Prefer 60 fps for MV"), T("Choose the higher frame rate when the same resolution offers both."), func() {
			switchSetting(&s.MV60FPS, "", func() {
				a.closeMV()
				a.changed()
			}).Label(T("Prefer 60 fps for MV")).Key("mv-60fps")
		})
		row(T("MV Scale"), T("Zoom the MV background. Drag the video to reposition it."), func() {
			a.mvSettingSlider("mv-scale", T("MV Scale"), &s.MVScale, 100, 220)
		})
		row(T("MV Blur"), T("Soften the moving background."), func() {
			a.mvSettingSlider("mv-blur", T("MV Blur"), &s.MVBlur, 0, 16)
		})
		row(T("MV Brightness"), T("Adjust the MV background brightness."), func() {
			a.mvSettingSlider("mv-brightness", T("MV Brightness"), &s.MVBrightness, 60, 140)
		})
		row(T("MV Overlay"), T("Darken the MV background behind its controls."), func() {
			a.mvSettingSlider("mv-overlay", T("MV Overlay"), &s.MVOverlay, 0, 60)
		})
		row(T("Hide MV Lyrics"), T("Show the video without lyrics on the MV page."), func() {
			switchSetting(&s.MVHideLyrics, "", func() {
				a.changed()
			}).Label(T("Hide MV Lyrics")).Key("mv-hide-lyrics")
		})
		row(T("Reset MV Position"), T("Return the MV background to the center."), func() {
			actionButton(T("Reset")).Key("reset-mv-position").OnClick(func() {
				s.MVPanX, s.MVPanY = 0, 0
				a.mv.pan = ui.Point{}
				a.mv.panKey = a.mv.key
				a.changed()
			})
		})
		if a.captionsShown() && a.anyCan("shows") {
			settingsHeading(block, T("Podcasts"), iconPodcast)
			a.captionSettings(row)
		}
	})
	add("downloads", T("Downloads and Storage"), iconPrefsDownloads, 0, func(row settingsRow, block settingsBlock) {
		downloads(row)
		row(T("Ask Before Downloading"), T("Choose a folder and quality for single songs. Always review batches."), func() {
			switchSetting(&s.PromptDownload, "", func() {
				a.changed()
			}).Label(T("Ask Before Downloading")).Key("prompt-download")
		})
		row(T("Download File Name"), T("Naming used for new single and batch downloads"), func() {
			labels := []string{"Artist - Title", "Title - Artist", "Title Only"}
			values := []string{"", downloadNameTitleArtist, downloadNameTitleOnly}
			at := 0
			for i, value := range values {
				if s.DownloadName == value {
					at = i
				}
			}
			choice("download-name", T("Download File Name"), labels, at, func(i int) {
				s.DownloadName = values[i]
				a.changed()
			})
		})
		row(T("Save Lyrics With Downloads"), T("Save a matching LRC when available, using the source's timestamps"), func() {
			switchSetting(&s.DownloadLyrics, "", func() {
				a.changed()
			}).Label(T("Save Lyrics With Downloads")).Key("download-lyrics")
		})
		row(T("Save Cover With Downloads"), T("Write the cover beside each download, named after the song and keeping the source's format"), func() {
			on := ui.NewSignal(!s.DownloadCoverOff)
			glassSwitch(on, "").Label(T("Save Cover With Downloads")).Key("download-cover").OnChange(func() {
				s.DownloadCoverOff = !on.Peek()
				a.changed()
			})
		})
		row(T("Download Tags"), T("MP3 and FLAC support song, artist, album and cover tags. Other formats keep their original tags."), func() {})
		settingsHeading(block, T("Cache"), iconDatabase)
		row(T("Song Cache"), Tf("Songs from elsewhere are kept here to play again at once, without the network. %s", a.cacheUsage()), func() {
			labels := make([]string, len(cacheLimits))
			at := 2
			for i, l := range cacheLimits {
				labels[i] = l.label
				if l.mb == s.CacheMB {
					at = i
				}
			}
			choice("cache", T("Song Cache"), labels, at, func(i int) {
				s.CacheMB = cacheLimits[i].mb
				a.changed()
				a.applyCacheLimit()
			})
		})
		row(T("Clear the Cache"), T("Delete all the songs kept here"), func() {
			actionButton(T("Clear")).Key("clear-cache").Disabled(a.cacheUsed <= 0).OnClick(func() {
				a.clearCache()
			})
		})
	})
	add("backup", T("Backup and restore"), iconPrefsBackup, 0, a.backupSettings)
	add("mobile-playlists", T("Online Playlist Transfer"), iconPlaylist, 0, a.mobileListSettings)
	add("device-sync", T("Configuration Sync"), iconPrefsSync, 0, a.deviceSettings)
	add("agents", T("Coding Agents"), iconPrefsAgents, 1, func(row settingsRow, block settingsBlock) {
		a.agentSettings(p, row, block)
	})
	add("plugins", T("Sources and Plugins"), iconPrefsPlugins, 1, sources)
	add("ai", T("AI and Online Sharing"), iconPrefsAI, 1, func(row settingsRow, block settingsBlock) {
		a.aiSettings(p, s, row, block)
		settingsHeading(block, T("Online Sharing"), iconLink)
		a.onlineShareSettings(p, row, block)
	})
	add("upload", T("Video Publishing"), iconPrefsUpload, 1, func(row settingsRow, block settingsBlock) {
		a.uploadSettings(p, row, block)
	})
	if (runtime.GOOS == "windows" || runtime.GOOS == "darwin") && a.globalShortcuts != nil {
		add("shortcuts", T("Shortcuts"), iconPrefsShortcuts, 2, func(row settingsRow, block settingsBlock) {
			a.shortcutSettings(p, row, block)
		})
	}
	add("playstats", T("History and Privacy"), iconPrefsPrivacy, 2, func(row settingsRow, block settingsBlock) {
		row(T("Record Listening on This Device"), T("Keep a local record of what you play, for stats and export. It stays on this device and is never uploaded."), func() {
			on := ui.NewSignal(!s.PlayStatsOff)
			glassSwitch(on, "").Label(T("Record Listening on This Device")).Key("play-stats").OnChange(func() {
				s.PlayStatsOff = !on.Peek()
				a.changed()
			})
		})
		row(T("Export Listening Stats"), T("Save every play as JSON or CSV, or copy a prompt for an AI annual report."), func() {
			ui.Row().Style(mygostyle.Gap(8)).Children(func() {
				a.doneButton("export-play-stats", T("JSON")).OnClick(func() {
					if a.exportPlayStats() {
						a.markDone("export-play-stats")
					}
				})
				a.doneButton("export-play-stats-csv", T("CSV")).OnClick(func() {
					if a.exportPlayStatsCSV() {
						a.markDone("export-play-stats-csv")
					}
				})
				a.doneButton("copy-play-stats-prompt", T("Copy AI Prompt")).OnClick(func() {
					if a.copyStatsPrompt() {
						a.markDone("copy-play-stats-prompt")
					}
				})
			})
		})
		row(T("Clear Listening Stats"), T("Delete every play recorded on this device. This can't be undone."), func() {
			if a.clearStatsConfirm {
				ui.Row().Style(mygostyle.Gap(8), mygostyle.Align(mygostyle.Center)).Children(func() {
					ui.Text(T("Clear all listening history?")).Style(mygostyle.FontSize(12), mygostyle.TextColor(p.muted))
					actionButton(T("Cancel")).Key("clear-stats-cancel").OnClick(func() {
						a.clearStatsConfirm = false
						bump(a.settingsRev)
					})
					actionButton(T("Clear")).Key("clear-stats-confirm").OnClick(func() {
						a.clearPlayStats()
						bump(a.settingsRev)
					})
				})
				return
			}
			actionButton(T("Clear")).Key("clear-play-stats").OnClick(func() {
				a.clearStatsConfirm = true
				bump(a.settingsRev)
			})
		})
		if a.canReportPlay() {
			settingsHeading(block, T("Playback Reporting"), iconGlobe)
			row(T("Report Plays to the Source"), T("Let a plugin tell its service how much of a song you heard, so it shows in your listening history there. What's sent is the track and how long it played."), func() {
				on := ui.NewSignal(!s.PlayReportOff)
				glassSwitch(on, "").Label(T("Report Plays to the Source")).Key("play-report").OnChange(func() {
					s.PlayReportOff = !on.Peek()
					a.changed()
				})
			})
			for _, lib := range a.libs {
				if !lib.src.Can("played") && !lib.src.Can("stopped") {
					continue
				}
				name := lib.src.Info().Name
				row(name, T("Report plays from this source"), func() {
					on := ui.NewSignal(!slices.Contains(s.PlayReportOffSources, lib.id))
					glassSwitch(on, "").Label(name).Key("play-report-" + lib.id).Disabled(s.PlayReportOff).OnChange(func() {
						if on.Peek() {
							s.PlayReportOffSources = slices.DeleteFunc(s.PlayReportOffSources, func(id string) bool { return id == lib.id })
						} else {
							s.PlayReportOffSources = append(s.PlayReportOffSources, lib.id)
						}
						a.changed()
					})
				})
			}
		}
	})
	add("updates", T("Updates and About"), iconPrefsUpdates, 2, func(row settingsRow, block settingsBlock) {
		check := T("Check for Updates")
		version := strings.TrimSpace(whatsNewVersion())
		block(strings.Join([]string{productName, Tf("Current Version %s", version), check, T("Website")}, " "), func() {
			a.updateHeader(version, check)
		})
		if a.updates {
			row(T("Check for Updates Automatically"), T("Check at startup and daily. Show a window when an update is available"), func() {
				on := ui.NewSignal(updateChecks())
				glassSwitch(on, "").Label(T("Check for Updates Automatically")).Key("update-checks").OnChange(func() {
					setUpdateChecks(on.Peek())
					bump(a.settingsRev)
				})
			})
			row(T("Download and Install Automatically"), T("Download new versions in the background, to take effect the next time the app opens"), func() {
				on := ui.NewSignal(updateDownloads())
				glassSwitch(on, "").Label(T("Download and Install Automatically")).Key("update-downloads").Disabled(!updateChecks()).OnChange(func() {
					setUpdateDownloads(on.Peek())
				})
			})
			row(T("Show What's New After an Update"), T("List what changed since the version you last opened, the first time the app runs a new version"), func() {
				on := ui.NewSignal(!s.WhatsNewOff)
				glassSwitch(on, "").Label(T("Show What's New After an Update")).Key("whats-new").OnChange(func() {
					s.WhatsNewOff = !on.Peek()
					a.changed()
				})
			})
			row(T("Update Plugins Automatically"), T("Install new versions of plugins from GitHub in the background. Updates wait for playback to stop, and ones that ask for new permissions wait for you."), func() {
				on := ui.NewSignal(!s.PluginAutoUpdateOff)
				glassSwitch(on, "").Label(T("Update Plugins Automatically")).Key("plugin-auto-update").OnChange(func() {
					s.PluginAutoUpdateOff = !on.Peek()
					a.changed()
				})
			})
		}
		row(T("Release Notes"), T("What changed in every version, newest first"), func() {
			actionButton(T("Open")).Key("open-release-notes").OnClick(func() {
				a.settingsPage = "changelog"
				bump(a.settingsRev)
			})
		})
	})
	add("changelog", T("Release Notes"), iconPrefsChangelog, 2, func(_ settingsRow, block settingsBlock) { a.releaseNotesPage(block) })
	return sections
}

// anyCan reports whether any source does what's named.
func (a *app) anyCan(what string) bool {
	for _, lib := range a.libs {
		if lib.can(what) {
			return true
		}
	}
	return false
}

// revealFolder shows a folder in the file manager, making it if need be;
// tests replace it.
var revealFolder = func(dir string) {
	os.MkdirAll(dir, 0o755)
	mygo.Shell.OpenPath(dir)
}

// setupNotice says what a plugin that needs setting up wants: what it said, or
// else the settings still empty, or else only that it does. A plugin may need
// something no field holds, such as a program installed or allowed, so the
// fields alone aren't the answer.
func setupNotice(lib *library, info music.Info) string {
	if lib.setupReason != "" {
		return lib.setupReason
	}
	var empty []string
	for _, st := range info.Settings {
		if strings.TrimSpace(lib.src.Setting(st.Key)) == "" {
			empty = append(empty, st.Label)
		}
	}
	if len(empty) > 0 {
		return Tf("Fill in %s for it to work", strings.Join(empty, ", "))
	}
	return Tf("%s needs setting up first", lib.name())
}

// pluginEnabled reports whether a plugin is on.
func (a *app) pluginEnabled(lib *library) bool {
	// 仅提供 MV 的插件不进音乐侧栏，启停状态仍以插件设置为准。
	return slices.Contains(a.libs, lib) || slices.Contains(a.allLibs, lib) && !slices.Contains(a.settings.DisabledPlugins, lib.id)
}

// pluginSwitch turns a plugin on or off; the last one on stays.
func (a *app) pluginSwitch(lib *library) {
	enabled := a.pluginEnabled(lib)
	on := ui.NewSignal(enabled)
	last := len(a.libs) == 1 && a.libs[0] == lib
	glassSwitch(on, "").Label(Tf("Enable %s", lib.name())).Key("enabled").Disabled(last).OnChange(func() {
		a.setPluginEnabled(lib, on.Peek())
	})
}

// guarded is a source with permissions: a plugin.
type guarded interface {
	Permissions() plugin.Permissions
	Granted() bool
	Grant(on bool) error
}

// programsWarning says which programs a plugin wants to start, before the
// listener lets it.
func programsWarning(programs plugin.Programs) string {
	if programs.Any() {
		return T("This plugin wants to start programs, which can do anything you can. Only allow it if you trust it.")
	}
	return Tf("This plugin wants to start %s, which can do anything you can. Only allow it if you trust it.", strings.Join(programs, ", "))
}

// grantPrograms changes the choice off the main thread, as the plugin starts
// over for it, and has the source load again with what it can do now.
func (a *app) grantPrograms(lib *library, g guarded, on bool) {
	go func() {
		err := g.Grant(on)
		a.post(func() {
			defer bump(lib.cardRev)
			if err != nil {
				a.actionFailed(lib, err, T("Couldn't change that"), "Permissions")
				return
			}
			a.sourceResult(lib, "Permissions", err)
			// Starting programs may be what it needed setting up for.
			lib.needsSetup, lib.askedSetup, lib.setupReason = false, false, ""
			if a.pl != nil {
				a.pl.InvalidateSource(lib.id)
			}
			a.invalidateDownloads(lib.id)
			if a.pluginEnabled(lib) {
				a.libraryChanged(lib)
			} else {
				a.redraw()
			}
		})
	}()
}

// sourceSetting draws the control a source asks for, falling back to a text
// field saved on submission or blur for legacy or unsupported metadata.
func (a *app) sourceSetting(lib *library, st music.Setting, p palette) {
	if a.typedSourceSetting(lib, st, p) {
		return
	}
	key := lib.id + "\x00" + st.Key
	text := a.settingText[key]
	if text == nil {
		v := lib.src.Setting(st.Key)
		text = &v
		a.settingText[key] = text
	}
	ui.Column().Style(mygostyle.Gap(4)).Children(func() {
		ui.Text(st.Label).Style(mygostyle.FontSize(13), mygostyle.FontWeight(500))
		in := draftInput(text)
		in.Key("value").Style(mygostyle.AlignSelf(mygostyle.Start), mygostyle.Width(320), mygostyle.MaxWidth(mygostyle.Percent(100)), mygostyle.FontSize(13)).Label(st.Label)
		in.OnSubmit(func() { a.keepSetting(lib, st.Key, *text) })
		in.OnFocusLeave(func() {
			if *text != a.pendingSetting(lib, st.Key) {
				a.keepSetting(lib, st.Key, *text)
			}
		})
		if st.Help != "" {
			ui.Text(st.Help).Style(mygostyle.FontSize(12.5), mygostyle.TextColor(p.muted), mygostyle.LineHeight(1.4))
		}
		if st.Link != "" {
			ui.RichText(func() { ui.Link(st.Link, st.Link) }).Style(mygostyle.FontSize(11.5))
		}
	})
}

// keepSetting gives a source a setting, off the main thread, and loads anew
// what it may now be able to show.
func (a *app) keepSetting(lib *library, key, value string) {
	a.saveSetting(lib, key, value, nil)
}

type settingWrite struct{ value string }

// pendingSetting includes a queued edit, even before the source starts saving it.
func (a *app) pendingSetting(lib *library, key string) string {
	if pending := a.settingPending[lib.id+"\x00"+key]; pending != nil {
		return pending.value
	}
	return lib.src.Setting(key)
}

// saveSetting runs completion on the main thread. Typed controls suppress
// duplicate writes themselves and must be able to retry a failed persistence
// or plugin callback even if SetSetting already changed the in-memory value.
func (a *app) saveSetting(lib *library, key, value string, done func(error)) {
	if done == nil && a.pendingSetting(lib, key) == value {
		return
	}
	if a.settingPending == nil {
		a.settingPending = map[string]*settingWrite{}
	}
	pendingKey := lib.id + "\x00" + key
	pending := &settingWrite{value: value}
	a.settingPending[pendingKey] = pending
	// SetSetting persists the whole source map. Keep UI writes in initiation
	// order so controls cannot race the same settings.json temporary file.
	if a.settingSaves == nil {
		a.settingSaves = map[*library]<-chan struct{}{}
	}
	previous := a.settingSaves[lib]
	finished := make(chan struct{})
	a.settingSaves[lib] = finished
	go func() {
		if previous != nil {
			<-previous
		}
		err := lib.src.SetSetting(key, value)
		close(finished)
		a.post(func() {
			if a.settingSaves[lib] == finished {
				delete(a.settingSaves, lib)
			}
			if a.settingPending[pendingKey] == pending {
				delete(a.settingPending, pendingKey)
			}
			if done != nil {
				done(err)
			}
			if err != nil {
				a.say(Tf("Couldn't keep the setting: %s", err.Error()))
				return
			}
			wasNeedsSetup := lib.needsSetup
			lib.needsSetup, lib.askedSetup, lib.setupReason = false, false, ""
			if wasNeedsSetup && a.pl != nil {
				a.pl.InvalidateSource(lib.id)
			}
			a.libraryChanged(lib)
			a.loadAccount(lib)
		})
	}()
}

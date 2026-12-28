package app

import (
	"encoding/json"
	"image/jpeg"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var stagePreviews = sync.OnceValue(func() map[string]*ui.Bitmap {
	previews := make(map[string]*ui.Bitmap, len(stageStyles))
	for _, style := range stageStyles {
		id := style.id
		if id == "" {
			id = "classic"
		}
		// 模组样式的 ID 带冒号（mod:<目录>:<名字>），文件名里换成短横线。
		file, err := stagePreviewFiles.Open("stagepreviews/" + strings.ReplaceAll(id, ":", "-") + ".jpg")
		if err != nil {
			continue
		}
		img, err := jpeg.Decode(file)
		file.Close()
		if err == nil {
			previews[style.id] = ui.NewBitmap(img)
		}
	}
	return previews
})

func (a *app) saveStageDisplay() {
	a.stagePalette.picks = nil
	bump(a.webStageRev)
	if err := a.settings.save(); err != nil {
		a.say(T("Could not save display preferences"))
	}
}

const stageTwoColumnWidth = 584

func stageSideWidth(width float32) float32 { return min(368, max(300, width*.28)) }

// 打开待播或评论时，暂停显示左侧编辑器，舞台只需给右栏留空。
func (a *app) stageEditorInset(width float32) float32 {
	if a.npDrawer.Get() == 0 && a.stagePanelOpen.Get() && !a.stagePreviewExpanded() {
		return stageSideWidth(width)
	}
	return 0
}

func (a *app) stagePreviewExpanded() bool {
	a.stageTrialRev.Get()
	return a.stageTrial != nil && a.stageTrial.expanded
}

// stagePanelPalette 让样式面板和舞台顶栏用同一套明暗判据：舞台是浅色配色时面板跟着浅，否则保持深色。
func (a *app) stagePanelPalette() palette {
	return a.settings.readingPalette(!a.stageChromeLightPeek())
}

func (a *app) stagePanel() {
	c := ui.Current()
	previous := ui.NewSignal[*stageTrialState](nil)
	ui.Watch(func() stageSong {
		if !a.stagePanelOpen.Get() || !a.nowPlaying.Get() || a.npPane.Get() != paneStage {
			return stageSong{}
		}
		a.ps.stream.Get()
		return a.stageSong(a.ps.track.Get())
	}, func(song, _ stageSong) {
		if song == (stageSong{}) {
			if a.stageTrial != nil {
				a.beginStageTrial(nil)
				bump(a.webStageRev)
			}
			previous.Set(nil)
			a.stagePanelOpen.Set(false)
			return
		}
		if a.tryingStage(song) {
			return
		}
		// 上一首只保留一次显式保存的机会，不能自动写入下一首。
		previous.Set(nil)
		if old := a.stageTrial; old != nil && old.changed && old.song.key != "" {
			previous.Set(old)
		}
		a.beginStageTrial(a.pl.Current())
	})
	ui.Show(a.stagePanelOpen, func() {
		tab := ui.NewSignal(0)
		motion := newContentMotion()
		group, query := ui.NewSignal("all"), ui.NewSignal("")
		keyboard, saving := ui.NewSignal(false), ui.NewSignal(false)
		catalog := ui.NewSignal(0)
		scroll := ui.NewScrollState()
		showPanel := func() {
			// 窗口与舞台可以一明一暗，按钮、输入框和菜单也要用面板的主题。
			p := a.stagePanelPalette()
			panel := ui.Themed(func() *ui.Theme {
				ensureSignal(&a.themesRev).Get()
				if p.dark {
					return a.themes[1]
				}
				return a.themes[0]
			}).Key("stage-side").Style(s.Position(s.Absolute), s.Top(a.playingToolsHeight()), s.Bottom(playerBarHeight), s.Left(0),
				s.Width(func() float32 { return stageSideWidth(c.Size().Get().Width) }), s.Padding(12, 15), s.Gap(10), s.Background(p.bg), s.TextColor(p.text), s.BorderWidth(1), s.BorderColor(p.hairline))
			panel.OnPointerMove(func(_, _ float32) { keyboard.Set(false) })
			panel.OnHover(func(in bool) {
				if !in {
					keyboard.Set(false)
				}
			})
			panel.ObserveInput(func(ev ui.InputEvent) {
				if ev.Kind == ui.InputKeyDown {
					keyboard.Set(true)
				}
			})
			panel.Children(func() {
				// 字更宽的平台上选项和尾部图标放不进一行，整行会溢出把按钮推出面板；放不下时让尾部图标换行。
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
					preview := newTabPreview()
					choose := func(i int) {
						motion.switchTab(tab.Peek(), i)
						tab.Set(i)
					}
					row := ui.Row().Style(s.Gap(6))
					var buttons []ui.Element
					row.Children(func() {
						for i, label := range []string{T("Styles"), T("Background"), T("Adjust")} {
							active := func() bool { return preview.Get() == i || preview.Get() < 0 && tab.Get() == i }
							b := a.stageOption(label, active).Style(s.Pressed(s.Scale(0.97)), roundBtnTransition).OnClick(func() { choose(i) })
							buttons = append(buttons, b)
						}
					})
					tabGestures(row, buttons, preview, tab.Peek, choose, &a.pageSwipe)
					ui.Spacer()
					iconButton(iconExportVideo, 16, p.text, T("Create Video")).Tooltip(T("Create Video")).OnClick(func() {
						if tr := a.pl.Current(); tr != nil && tr.ShowID == "" {
							a.openStageVideoExport(*tr)
						}
					})
					iconButton(iconX, 16, p.muted, T("Discard trial")).Tooltip(T("Discard trial")).OnClick(func() { a.stagePanelOpen.Set(false) })
				})
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Dynamic(func() {
						a.stageTrialRev.Get()
						tr := a.stageTrial
						if tr == nil {
							return
						}
						// 换过样式的试用用正文字色，一眼区分「已改」和「还没改」。
						color := p.muted
						name := T(stageStyleChoice(tr.look.Style).label)
						if tr.look.Style != tr.original {
							color = p.text
							name = Tf("Trying %s · was %s", name, T(stageStyleChoice(tr.original).label))
						}
						ui.Text(name).Style(s.FontSize(13), s.TextColor(color), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					})
					iconButton(iconShuffle, 15, p.text, T("Try another style")).Tooltip(T("Try another style")).OnClick(a.nextStageTrial)
					actionButton(T("Expand preview")).Style(s.FontSize(12)).OnClick(func() {
						a.stageTrial.expanded = true
						bump(a.stageTrialRev)
					})
				})
				body := ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(10))
				motion.apply(body).Children(func() {
					ui.DynamicOn(tab.Get, func(current int) {
						switch current {
						case 0:
							ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
								a.filterField(p, 32).Style(s.Grow(1)).Children(func() {
									filterInput(p, query, T("Search stage styles"), nil, nil).Key("stage-search").Style(s.FontSize(12))
								})
								groups := []struct{ id, label string }{{"all", N("All")}, {"favorites", N("Favorites")}}
								groups = append(groups, stageStyleGroups...)
								groups = append(groups, struct{ id, label string }{"looks", N("My looks")})
								filter := pillButtonDyn(func() *ui.SVG { return iconDown }, func() string {
									for _, option := range groups {
										if group.Get() == option.id {
											return T(option.label)
										}
									}
									return T("All")
								}, p.sidebar, p.text).Label(T("Filter")).Style(s.Height(32), s.PaddingX(8))
								a.stageControlMenu(filter, func(menu *ui.Menu) {
									for _, option := range groups {
										menu.Item(T(option.label)).Radio(group.Peek() == option.id).OnClick(func() { group.Set(option.id) })
									}
								})
							})
							ui.Dynamic(func() {
								catalog.Get()
								q := strings.ToLower(strings.TrimSpace(query.Get()))
								if group.Get() == "looks" {
									a.stageSavedLooks(q, catalog)
									return
								}
								a.stageStyleGrid("stage-trial-grid", true, "", keyboard, scroll, func(id string) {
									a.stageTrial.look.Style, a.stageTrial.look.Name = id, ""
									a.changeStageTrial()
								}, &stageStyleFilter{group.Get(), q, catalog})
							})
						case 1:
							a.stageBackgroundOptions()
						case 2:
							a.stageTrialAdjustments()
						}
					})
				})
				ui.DynamicOn(previous.Get, func(old *stageTrialState) {
					if old != nil {
						actionButton(Tf("Save previous trial for %s", old.title)).Style(s.FontSize(12), s.SingleLine(true)).OnClick(func() {
							a.saveStageTrial(old)
							previous.Set(nil)
						})
					}
				})
				ui.Row().Style(s.Gap(8)).Children(func() {
					pillButton(nil, T("Save look"), p.sidebar, p.text).Style(s.Grow(1), s.Basis(100), s.PaddingX(6), s.Justify(s.Center)).OnClick(func() { saving.Set(true) })
					pillButton(nil, T("Apply to this song"), p.accent, p.onAccent).Style(s.Grow(1), s.Basis(142), s.PaddingX(6), s.Justify(s.Center)).OnClick(a.applyStageTrial)
				})
			})
		}
		ui.Overlay(func() {
			ui.Shortcut(0, ui.KeyEscape, a.stageBack)
			// 只临时移开编辑控件，试用、当前页签、搜索词和滚动位置仍归编辑栏持有。
			ui.Show(func() bool { return a.npDrawer.Get() == 0 }, func() {
				ui.DynamicOn(a.stagePreviewExpanded, func(expanded bool) {
					if expanded {
						p := a.stagePanelPalette()
						pillButton(iconBack, T("Back to adjustments"), p.bg, p.text).
							Style(s.Position(s.Absolute), s.Left(18), s.Top(a.playingToolsHeight()+8)).OnClick(a.stageBack)
						return
					}
					showPanel()
				})
			})
		})
		a.dialog(saving, func(backdrop, panel ui.Element) {
			look := a.stageLookSnapshot()
			name := ui.NewSignal(look.Name)
			backdrop.Style(s.Background(s.RGBA(0, 0, 0, .4)))
			panel.Style(s.Width(340), s.Padding(20), s.Gap(14), s.Radius(14), s.Background(a.pal.bg), s.TextColor(a.pal.text))
			ui.Text(T("Save look")).Style(s.FontSize(17), s.FontWeight(700))
			save := func() {
				if text := strings.TrimSpace(name.Peek()); text != "" {
					look.Name = text
				}
				a.settings.StageLooks = append(a.settings.StageLooks, look)
				a.saveStageDisplay()
				bump(catalog)
				saving.Set(false)
			}
			in := ui.TextInput(name).MaxLength(22).OnSubmit(save)
			in.Label(T("Look name")).AutoFocus()
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				actionButton(T("Cancel")).OnClick(func() { saving.Set(false) })
				actionButton(T("Save")).OnClick(save)
			})
		})
	})
}

func (a *app) stageOption(label string, selected func() bool) ui.Element {
	p := a.stagePanelPalette()
	button := choiceGlass(ui.ButtonBase(), 7, selected).Label(label).Checked(selected).Style(s.Padding(7, 8), s.Radius(7), s.TextColor(p.text), s.Background(p.sidebar),
		s.Hover(s.Background(p.hover)), s.Checked(s.Background(p.selectedTint())))
	button.Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
	})
	return button
}

func (a *app) stageBackgroundOptions() {
	p, c := a.stagePanelPalette(), ui.Current()
	ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Gap(10)).Children(func() {
		ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(8)).Children(func() {
			for _, item := range stageBackgrounds {
				picked := func() bool {
					a.stageTrialRev.Get()
					return a.stageTrial != nil && a.stageTrial.look.Background == item.id
				}
				button := a.stageOption(T(item.label), picked).Style(s.Height(60)).Disabled(func() bool {
					a.stageTrialRev.Get()
					return item.id == "url" && a.stageBackgroundURL(a.stageSong(a.pl.Current())) == ""
				})
				button.OnClick(func() { a.stageTrial.look.Background = item.id; a.changeStageTrial() })
			}
		})
		ui.Text(T("The webpage loads only after applying. Its address is shared by all songs.")).Style(s.FontSize(12), s.TextColor(p.muted))
		actionButton(T("Use HTTPS address from clipboard")).OnClick(func() { a.setStageBackgroundURL(c.Clipboard().Text()) })
	})
}

func (a *app) stageTrialAdjustments() {
	p := a.stagePanelPalette()
	ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Gap(6), s.Padding(1, 4, 4, 1)).Children(func() {
		ui.Dynamic(func() {
			a.stageTrialRev.Get()
			a.webStageRev.Get()
			if a.stageTrial == nil {
				return
			}
			look := &a.stageTrial.look
			ui.Text(T("Motion Intensity")).Style(s.FontSize(12), s.TextColor(p.muted))
			ui.Row().Style(s.Gap(5)).Children(func() {
				for _, option := range stageIntensities {
					a.stageOption(T(option.label), func() bool { return look.Intensity == option.id || look.Intensity == "" && option.id == "standard" }).Style(s.Grow(1)).OnClick(func() { look.Intensity = option.id; a.changeStageTrial() })
				}
			})
			ui.Text(T("Lyric size")).Style(s.FontSize(12), s.TextColor(p.muted))
			ui.Row().Style(s.Gap(5)).Children(func() {
				for _, option := range []struct {
					label string
					scale float32
				}{{N("Small"), .84}, {N("Medium"), 1}, {N("Large"), 1.18}} {
					a.stageOption(T(option.label), func() bool { return look.FontScale == option.scale }).Style(s.Grow(1)).OnClick(func() { look.FontScale = option.scale; a.changeStageTrial() })
				}
			})
			ui.Text(T("Stage Language")).Style(s.FontSize(12), s.TextColor(p.muted))
			ui.Row().Style(s.Gap(5), s.Wrap(true)).Children(func() {
				for _, option := range stageLanguages {
					a.stageOption(T(option.label), func() bool { return look.Language == option.id }).Style(s.Grow(1)).OnClick(func() { look.Language = option.id; a.changeStageTrial() })
				}
			})
			if a.stageWeb.ready {
				a.stageQuickTuning()
			}
			ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
				a.stageControlMenu(actionButton(T("Song Colors")), a.stagePaletteMenu)
				if a.stageWeb.failed {
					actionButton(T("Retry full lyric stage")).OnClick(func() { a.stageWeb.failed = false; bump(a.webStageRev) })
				} else if a.stageWeb.ready {
					actionButton(T("Style settings")).OnClick(func() { a.stageWeb.settingsOpen = !a.stageWeb.settingsOpen; bump(a.webStageRev) })
				}
				actionButton(T("Restore song look")).OnClick(func() { a.beginStageTrial(a.pl.Current()); bump(a.webStageRev) })
			})
			if a.stageTrial.palette.Locked {
				actionButton(T("Reset this song's stage")).OnClick(a.resetStageChoice)
			}
		})
		ui.Text(T("Global settings · saved immediately")).Style(s.FontSize(12), s.TextColor(p.muted), s.MarginTop(4))
		a.stageControlMenu(actionButton(T("Beat effects")), a.stageBeatMenu)
		ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
			switchSetting(&a.settings.StageRandom, T("Assign by song"), func() {
				if !a.stageTrial.changed {
					a.beginStageTrial(a.pl.Current())
				}
				a.saveStageDisplay()
			})
			ui.Show(func() bool { a.webStageRev.Get(); return !a.stageWeb.ready }, func() {
				switchSetting(&a.settings.StageSparks, T("Sparks"), a.saveStageDisplay)
			})
		})
	})
}

func (a *app) stageSavedLooks(query string, catalog *ui.Signal[int]) {
	p := a.stagePanelPalette()
	ui.ScrollView().Key("stage-saved-looks").Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Gap(8)).Children(func() {
		found := false
		for i, look := range a.settings.StageLooks {
			if !strings.Contains(strings.ToLower(look.Name), query) {
				continue
			}
			found = true
			ui.Row().Key(i).Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				pressGlass(ui.ButtonBase(), 6).Label(look.Name).Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Padding(6), s.Gap(8), s.Radius(6), s.Hover(s.Background(p.hover))).OnClick(func() { a.tryStageLook(look) }).Children(func() {
					style := stageStyleChoice(look.Style)
					if bmp := stagePreviews()[style.id]; bmp != nil {
						ui.Image(bmp).Fit(ui.Cover).Style(s.Width(60), s.Height(34), s.Radius(4))
					}
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
						ui.Text(look.Name).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
						ui.Text(T(style.label)+" · "+stageBackgroundLabel(look.Background)).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
					})
				})
				iconButton(iconX, 14, p.muted, T("Delete look")+" "+look.Name).OnClick(func() {
					a.settings.StageLooks = append(a.settings.StageLooks[:i], a.settings.StageLooks[i+1:]...)
					a.saveStageDisplay()
					bump(catalog)
				})
			})
		}
		if !found {
			ui.Text(T("No matching looks")).Style(s.FontSize(13), s.TextColor(p.muted))
		}
	})
}

func (a *app) stageQuickTuning() {
	look := a.stageTrial.look
	style := look.Style
	var tuning map[string]json.RawMessage
	_ = json.Unmarshal(a.stageTuning(look, style), &tuning)
	if tuning == nil {
		tuning = make(map[string]json.RawMessage)
	}
	var key, caption string
	var value json.RawMessage
	switch style {
	case "fume":
		key, caption, value = "cameraTrackingMode", "Camera: Smooth", json.RawMessage(`"stepped"`)
		if string(tuning[key]) == `"stepped"` {
			caption, value = "Camera: Stepped", json.RawMessage(`"smooth"`)
		}
	case "partita":
		key, caption, value = "showGuideLines", "Guide lines: On", json.RawMessage(`false`)
		if string(tuning[key]) == "false" {
			caption, value = "Guide lines: Off", json.RawMessage(`true`)
		}
	default:
		return
	}
	p := a.stagePanelPalette()
	pillButton(nil, T(caption), p.sidebar, p.text).Key("stage-quick-tuning").OnClick(func() {
		tuning[key] = value
		if encoded, err := json.Marshal(tuning); err == nil {
			a.saveStageTuning(style, encoded)
		}
	})
}

type stageStyleFilter struct {
	group, query string
	catalog      *ui.Signal[int]
}

// 试用与导出共用分组和动态预览，仅右栏需要搜索与收藏。
func (a *app) stageStyleGrid(key string, wide bool, selected string, keyboard *ui.Signal[bool], scroll *ui.ScrollState, onPick func(string), filter *stageStyleFilter) {
	groupFilter, query := "all", ""
	if filter != nil {
		groupFilter, query = filter.group, filter.query
	}
	current := func() string {
		if filter != nil {
			a.stageTrialRev.Get()
			if a.stageTrial != nil {
				return a.stageTrial.look.Style
			}
		}
		return selected
	}
	p := a.stagePanelPalette()
	cols := 1
	if wide {
		cols = 2
	}
	previews := stagePreviews()
	hovered, focused := ui.NewSignal(""), ui.NewSignal("")
	previewFrame := watchStagePreview(&a.stagePreview, keyboard, hovered, focused)
	ui.ScrollView().Key(key).TrackScroll(scroll).Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Gap(8), s.Padding(1, 5, 1, 1)).Children(func() {
		// 按表现方式分节：组标题可折叠，收起后只留这一行。
		found := false
		for gi, group := range stageStyleGroups {
			var styles []struct{ id, label, group string }
			for _, style := range stageStyles {
				id := stageStyleID(style.id)
				if style.group != group.id || groupFilter != "all" && groupFilter != style.group && !(groupFilter == "favorites" && a.settings.StageFavorites[id]) {
					continue
				}
				if query != "" && !strings.Contains(strings.ToLower(T(style.label)), query) && !strings.Contains(strings.ToLower(style.label), query) {
					continue
				}
				styles = append(styles, style)
			}
			if len(styles) == 0 {
				continue
			}
			found = true
			title := func() s.Color {
				if stageStyleChoice(current()).group == group.id {
					return p.text
				}
				return p.muted
			}
			header := pressGlass(ui.ButtonBase(), 5).Key("stage-group-"+group.id).Style(s.Height(24), s.Gap(4), s.Padding(0), s.Align(s.Center), s.AlignSelf(s.Start)).Label(T(group.label))
			collapsed := ui.NewSignal(a.stageCollapsed[group.id])
			header.Children(func() {
				ui.DynamicOn(collapsed.Get, func(closed bool) {
					icon := iconDown
					if closed {
						icon = iconForward
					}
					ui.Icon(icon).Style(s.Width(12), s.Height(12), s.TextColor(p.muted))
				})
				ui.Text(T(group.label)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(title))
			})
			header.OnClick(func() {
				if a.stageCollapsed == nil {
					a.stageCollapsed = make(map[string]bool)
				}
				a.stageCollapsed[group.id] = !collapsed.Peek()
				collapsed.Set(a.stageCollapsed[group.id])
			})
			ui.Show(func() bool { return !collapsed.Get() }, func() {
				for first := 0; first < len(styles); first += cols {
					ui.Row().Key(gi*1000 + first).Style(s.Gap(8)).Children(func() {
						for _, style := range styles[first:min(first+cols, len(styles))] {
							ui.Column().Key(style.id).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
								id := stageStyleID(style.id)
								picked := func() bool { return id == stageStyleID(current()) }
								card := choiceGlass(ui.ButtonBase(), 8, picked).Key(style.id).Style(s.Width(s.Fill), s.Height(68), s.Gap(12), s.Padding(5, 12, 5, 5), s.Radius(8), s.Align(s.Center)).Label(T(style.label)).Checked(picked)
								if filter != nil {
									card.Style(s.Direction(s.Vertical), s.Height(106), s.Gap(4), s.Align(s.Stretch), s.Padding(2))
								}
								card.OnHover(func(in bool) {
									if in {
										hovered.Set(id)
									} else if hovered.Peek() == id {
										hovered.Set("")
									}
								}).OnFocus(func(in bool) {
									if in {
										focused.Set(id)
									} else if focused.Peek() == id {
										focused.Set("")
									}
								})
								card.Style(s.Background(p.sidebar), s.Hover(s.Background(p.hover)), s.FocusVisible(s.Background(p.hover)), s.BorderWidth(2), s.BorderColor(s.Transparent), s.Checked(s.BorderColor(p.accent)))
								card.Children(func() {
									if bmp := previews[style.id]; bmp != nil {
										preview := ui.Box().Key("preview").Style(s.Width(104), s.Height(56), s.NoShrink(true), s.Overflow(s.Clip), s.Radius(5)).PassThrough(true)
										if filter != nil {
											preview.Style(s.Width(s.Fill), s.Height(72))
										}
										preview.Children(func() {
											ui.Image(bmp).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
											ui.DynamicOn(func() stagePreviewMotion {
												frame := previewFrame.Get()
												if frame.candidate != id {
													return stagePreviewMotion{}
												}
												return frame
											}, func(frame stagePreviewMotion) {
												if frame.strip != nil {
													ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill)).PassThrough(true).Draw(func(p *ui.Painter, dst ui.Rect) {
														p.Clip(dst, 5, func() { p.ImageRegion(frame.strip, frame.src, dst, ui.ImageOptions{}) })
													})
												}
											})
										})
									}
									label := ui.Text(T(style.label)).Style(s.Grow(1), s.MinWidth(0), s.FontSize(14), s.FontWeight(600), s.TextColor(p.text), s.SingleLine(true))
									if filter != nil {
										label.Style(s.FontSize(12), s.Margin(0, 24, 0, 3))
									} else if id == stageStyleID(selected) {
										ui.Icon(iconCheck).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(p.accent))
									}
								})
								card.OnClick(func() { onPick(id) })
								if filter != nil {
									label := T("Favorite style") + " " + T(style.label)
									color := p.muted
									if a.settings.StageFavorites[id] {
										label, color = T("Unfavorite style")+" "+T(style.label), p.accent
									}
									iconButton(iconStar, 14, color, label).Checked(a.settings.StageFavorites[id]).Tooltip(label).
										Style(s.Position(s.Absolute), s.Right(1), s.Bottom(0)).OnClick(func() {
										if a.settings.StageFavorites == nil {
											a.settings.StageFavorites = make(map[string]bool)
										}
										if a.settings.StageFavorites[id] {
											delete(a.settings.StageFavorites, id)
										} else {
											a.settings.StageFavorites[id] = true
										}
										a.saveStageDisplay()
										bump(filter.catalog)
									})
								}
							})
						}
						if cols == 2 && first+1 == len(styles) {
							ui.Box().Style(s.Grow(1), s.Basis(0))
						}
					})
				}
			})
		}
		if !found {
			ui.Text(T("No matching styles")).Style(s.FontSize(13), s.TextColor(p.muted))
		}
	})
}

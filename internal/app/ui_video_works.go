package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/upload"
)

func videoShape(portrait bool) string {
	if portrait {
		return T("Portrait")
	}
	return T("Landscape")
}

func videoResolution(v videoWorkVersion, portrait bool) string {
	w, h := v.Height*16/9, v.Height
	if portrait {
		w, h = h, w
	}
	return fmt.Sprintf("%d × %d", w, h)
}

func videoTimeRange(w *videoWork, v videoWorkVersion) string {
	if v.Clip {
		return shareClipTime(v.ClipStart) + " – " + shareClipTime(v.ClipEnd)
	}
	return T("Full song") + " · " + clock(w.Track.Length())
}

func videoCoverLabel(v videoWorkVersion) string {
	switch v.Cover {
	case "album":
		return T("Album Cover")
	case "frame":
		return T("Video frame") + " · " + shareClipTime(v.CoverAt)
	}
	return T("Automatic")
}

func (w *videoWork) category() int {
	for _, r := range w.Results {
		if r.State == uploadUncertain || r.State == uploadFailed {
			return 3
		}
	}
	if w.busy() {
		return 2
	}
	category := 1
	for _, v := range w.Versions {
		switch v.State {
		case videoFailed, videoInterrupted:
			return 3
		case videoReady:
			category = 4
		}
	}
	return category
}

func videoResultLabel(r *uploadResult) string {
	switch r.State {
	case uploadConfirmed:
		return T("Submitted")
	case uploadUncertain:
		return T("Needs review")
	case uploadQueued:
		return T("Queued for upload")
	case uploadActive:
		return uploadStepText(r.Step)
	case uploadCanceled:
		return T("Canceled")
	}
	return uploadResultText(r)
}

// 成片封面会覆盖同一路径；用成片时间区分缓存，复用曲库的异步缩略图加载。
func (a *app) videoWorkThumbnail(w *videoWork) *ui.Bitmap {
	for i, v := range w.Versions {
		if v.State != videoReady || !v.HasCover || a.videoWorkPath == "" {
			continue
		}
		url := music.FileURL(a.videoCoverPath(w, i == 1)) + fmt.Sprintf("?v=%d", v.Modified)
		if art := a.art.watch(sized(url, 480), false); art == nil || !art.failed {
			return bitmap(art)
		}
	}
	// 与制作页复用专辑图；只有确定加载失败才换成样式预览，加载中不闪换。
	if url := w.Track.Album.ImageURL; url != "" {
		if art := a.art.watch(sized(url, 600), false); art == nil || !art.failed {
			return bitmap(art)
		}
	}
	return stagePreviews()[stageStyleChoice(w.Versions[0].Style).id]
}

// newStageVideo 用当前播放的歌开一个视频导出；没有可导出的歌时只提示。
func (a *app) newStageVideo() {
	tr := a.pl.Current()
	if tr == nil || tr.ShowID != "" {
		a.say(T("No song to export"))
		return
	}
	a.openStageVideoExport(*tr)
}

func (a *app) videoWorksPage() {
	p := a.pal
	filter, expanded := ui.NewSignal(0), ui.NewSignal(uint64(0))
	a.scrollPage(func() {
		ui.Row().Style(s.Align(s.Center), s.Margin(0, 0, 18, 0)).Children(func() {
			toolPageTitle(T("Video Projects")).Style(s.Grow(1))
			pillButton(iconPlus, T("Create Video"), p.text, p.bg).Key("video-new").OnClick(a.newStageVideo)
		})
		labels := []string{T("All"), T("Draft"), T("In Progress"), T("Needs Attention"), T("Completed")}
		ideal := segmentWidth(labels)
		// 英文筛选项在窄窗会超出右边界，和电台页一样让滑块与选项共用实际宽度。
		ui.DynamicOn(func() float32 { return min(ideal, (a.pageWidth()-4)/float32(len(labels))) }, func(width float32) {
			selected := filter.Peek()
			sizedSegments(&selected, func(i int) {
				a.browseMotion.switchTab(filter.Peek(), i)
				filter.Set(i)
			}, &a.pageSwipe, width, labels).Style(s.AlignSelf(s.Start), s.Margin(0, 0, 16, 0))
		})
		ui.Dynamic(func() {
			a.tasksRev.Get()
			category := filter.Get()
			count := 0
			ui.Box().Style(a.cardGrid(0, 260), s.GapX(20), s.GapY(24)).Children(func() {
				for _, w := range a.videoWorks {
					if category == 0 || w.category() == category {
						// 只重建展开状态发生变化的卡片，其余封面不重新加载。
						ui.DynamicOn(func() bool { return expanded.Get() == w.ID }, func(open bool) {
							a.videoWorkCard(w, open, expanded)
						})
						count++
					}
				}
			})
			if count == 0 {
				if category != 0 && len(a.videoWorks) > 0 {
					a.empty(T("Nothing here yet"))
					return
				}
				a.empty(T("No video projects yet"), emptyAction{icon: iconPlus, label: T("Create Video"), key: "video-empty-new", click: a.newStageVideo})
			}
		})
	})
}

// 版本操作借用预览位，展开不会把同一排的其他作品和下一行按钮挤走。
func (a *app) videoWorkCard(w *videoWork, open bool, expanded *ui.Signal[uint64]) {
	p := a.pal
	ui.Column().Key(w.id()).Style(s.MinWidth(0), s.Gap(8)).Children(func() {
		art := ui.Column().Style(s.AspectRatio(16.0/9), s.MinHeight(136), s.Radius(9), s.Overflow(s.Clip), s.Background(p.sidebar))
		if open {
			art.Style(s.Padding(8, 10), s.Justify(s.SpaceBetween)).Children(func() {
				for i, v := range w.Versions {
					portrait := i == 1
					ui.Column().Key(i).Style(s.Gap(4)).Children(func() {
						ui.Text(videoShape(portrait)+" · "+videoResolution(v, portrait)).Style(s.FontSize(12), s.FontWeight(600))
						ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
							ui.Text(videoTimeRange(w, v)).Style(s.FontSize(12), s.TextColor(p.muted), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
							if v.State == videoReady {
								iconButton(iconPlay, 14, p.text, T("Play Video")).Tooltip(T("Play Video")).OnClick(func() { a.openVideoFile(v) })
							}
							actionButton(Tf("Edit %s", videoShape(portrait))).Style(s.Padding(5, 8), s.FontSize(12)).OnClick(func() { a.editVideoWork(w, portrait) })
						})
					})
				}
			})
		} else {
			a.videoHint(art, w)
			art.Children(func() {
				bmp := ui.NewMemo(func() *ui.Bitmap { return a.videoWorkThumbnail(w) })
				artImage(bmp.Get, 9, artIn(bmp.Get))
			})
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			arrow := iconForward
			if open {
				arrow = iconDown
			}
			pressGlass(ui.ButtonBase(), 5).Role(ui.RoleDisclosure).Expanded(open).
				Label(T("Show versions")+" · "+w.Track.Name).
				Style(s.AlignSelf(s.Start), s.Gap(6), s.Align(s.Center), s.MaxWidth(s.Fill), s.Hover(s.Background(p.hover))).OnClick(func() {
				if open {
					expanded.Set(0)
				} else {
					expanded.Set(w.ID)
				}
			}).Children(func() {
				ui.Text(w.Track.Name).Style(s.FontSize(16), s.FontWeight(650), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).TooltipTruncated()
				ui.Icon(arrow).Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(p.muted))
			})
			ui.Text(w.Track.ArtistNames()+" · "+T(stageStyleChoice(w.Versions[0].Style).label)).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
			ui.Row().Style(s.Gap(12), s.Wrap(true)).Children(func() {
				for i, v := range w.Versions {
					state := T(v.State)
					if v.State == videoRunning && v.task != nil {
						state = v.task.status
					}
					// 状态用语义色：失败和中断要一眼看出来，草稿与已取消保持次要。
					color := p.muted
					switch v.State {
					case videoFailed, videoInterrupted:
						color = alertInk
					case videoRunning, videoQueued:
						color = p.accent
					case videoReady:
						color = p.text
					}
					ui.Text(videoShape(i == 1)+" · "+state).Style(s.FontSize(12), s.TextColor(color), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).TooltipTruncated()
				}
			})
			for _, platform := range uploadPlatforms {
				if r := w.Results[platform.id]; r != nil {
					// 待核对和失败用告警色，已提交回到正文色，不再一律用强调色。
					color := p.accent
					switch r.State {
					case uploadUncertain, uploadFailed:
						color = alertInk
					case uploadConfirmed:
						color = p.text
					case uploadCanceled:
						color = p.muted
					}
					ui.Text(T(platform.name)+" · "+videoResultLabel(r)).Style(s.FontSize(12), s.TextColor(color))
				}
			}
		})
		ui.Row().Style(s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(4)).Children(func() {
			pillButton(nil, T("Continue Editing"), s.Transparent, p.muted).Style(s.Padding(0, 6)).Key("edit").OnClick(func() { a.editVideoWork(w, false) })
			target, review := w.publishTarget()
			label, bg, fg := T("Post Preview"), p.hover.Over(p.bg), p.text
			if review {
				// 结果待核对时突出动作文字，实心主按钮留给页头的制作入口。
				label, fg = T("Check submission"), p.accent
			}
			pillButton(nil, label, bg, fg).Style(s.PaddingX(10)).Key("publish").OnClick(func() {
				a.openVideoPost(w, target.id)
				if review {
					a.reviewVideoWorkUpload(w, target)
				}
			})
		})
	})
}

func (a *app) openVideoFile(v videoWorkVersion) {
	if !v.fileReady() {
		a.say(uploadProblem(errUploadFile, ""))
		return
	}
	if err := mygo.Shell.OpenPath(v.Output); err != nil {
		a.say(T("Could not open the video"))
	}
}

// width 已扣除外边距和列间距，给预览区留出展示画面的空间。
func (a *app) videoPanelWidth(width float32) float32 {
	if a.route.page == pageVideoPublish {
		return min(width*.54, max(390, min(width*.26, 496)))
	}
	return min(width*.51, max(352, min(width*.24, 448)))
}

// 两页共用预览区，窄窗口只滚动表单，导出和确认按钮始终可见。
func (a *app) videoWorkspace(w *videoWork, title string, choices *ui.Signal[int], body func(float32, float32)) {
	if w == nil {
		a.centered(T("Video project not found"), nil)
		return
	}
	top, bottom := a.insets()
	c := ui.Current()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(top+pageGap, 18, bottom+16, 18), s.Gap(16)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(16)).Children(func() {
			toolPageTitle(title).Style(s.FontSize(26), s.NoShrink(true))
			ui.Text(w.Track.Name+" · "+w.Track.ArtistNames()).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0), s.TextColor(a.pal.muted), s.SingleLine(true)).TooltipTruncated()
			ui.Dynamic(func() {
				a.tasksRev.Get()
				counts, total := a.backgroundTaskCounts()
				if total > 0 {
					bg, fg := s.Transparent, a.pal.muted
					if a.backgroundTasksOpen {
						bg, fg = a.pal.hover, a.pal.text
					}
					label := fmt.Sprintf("%s (%d)", T("Background Tasks"), total)
					pillButton(iconQueue, label, bg, fg).Key("video-tasks").Tooltip(backgroundTaskCountSummary(counts)).OnClick(a.toggleBackgroundTasks)
				}
			})
			pillButton(iconVideoProjects, T("View Projects"), s.Transparent, a.pal.muted).Key("works").OnClick(func() { a.open(route{page: pageVideoWorks}) })
		})
		ui.Dynamic(func() {
			choices.Get()
			sz := c.Size().Get()
			ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Gap(16), s.Align(s.Stretch)).Children(func() { body(sz.Width-52, sz.Height-top-bottom-80) })
		})
	})
}

func (a *app) videoCanvas(w *videoWork, portrait bool, width, height float32, cover *ui.Bitmap, guide bool, preview *videoPreview) {
	v := w.Versions[videoVersionIndex(portrait)]
	width = min(width-24, (height-16)*16/9)
	h := width * 9 / 16
	if portrait {
		h = min(height-12, width*16/9)
		width = h * 9 / 16
	}
	ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Background(a.pal.sidebar), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip)).Children(func() {
		ui.Box().Style(s.Width(width), s.Height(h), s.Radius(8), s.Background(s.RGB(21, 24, 32)), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			if preview != nil {
				preview.canvas(a, width, portrait)
			} else if cover != nil {
				ui.Image(cover).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
			} else if bmp := stagePreviews()[stageStyleChoice(v.Style).id]; bmp != nil {
				if portrait {
					ui.Image(bmp).Fit(ui.Cover).Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.Opacity(.28))
				}
				ui.Image(bmp).Fit(ui.Cover).Style(s.Width(width), s.Height(width*9/16))
			} else {
				a.cover(w.Track.Album.ImageURL, 240, min(width, h)*.65, 8)
			}
			if portrait && guide {
				ui.Box().Style(s.Position(s.Absolute), s.Bottom(0), s.Height(s.Percent(22)), s.Width(s.Fill), s.Background(s.RGBA(0, 0, 0, .55)), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Text(T("Platform overlay")).Style(s.FontSize(11), s.TextColor(s.RGB(255, 255, 255))) })
			}
		})
		ui.Dynamic(func() { a.backgroundTasksView(true) })
	})
}

func (a *app) videoEditorPage() {
	w := a.findVideoWork(a.route.id)
	d := &a.stageVideoDraft
	if w != nil && d.work != w {
		*d = w.draft(false)
	}
	choices := ui.NewSignal(0)
	scroll := ui.NewScrollState()
	guide := false
	var preview *videoPreview
	if w != nil {
		preview = a.mountVideoPreview(d, choices)
	}
	a.videoWorkspace(w, T("Create Video"), choices, func(width, height float32) {
		if e := preview.editor; e != nil {
			// 常规工作区预留了两栏之间的 16px，精剪的下方轨道独占整行。
			a.videoClipWorkspace(e, d, choices, width+16, height, guide)
			return
		}
		p := a.pal
		i := videoVersionIndex(d.portrait)
		v := w.Versions[i]
		panel := a.videoPanelWidth(width)
		refresh := func() { a.saveVideoEditorDraft(d); bump(choices) }
		ui.Column().Style(s.Width(panel), s.NoShrink(true), s.Gap(12), s.Padding(14), s.Radius(12), s.Background(p.sidebar)).Children(func() {
			ui.DynamicOn(func() bool { a.tasksRev.Get(); return w.busy() }, func(busy bool) {
				if busy {
					ui.Text(T("Task in progress")).Style(s.FontSize(17), s.FontWeight(650))
					for i := range w.Versions {
						ui.Text(func() string {
							a.tasksRev.Get()
							v := w.Versions[i]
							status := T(v.State)
							if v.State == videoRunning && v.task != nil {
								status = v.task.status
							}
							return videoShape(i == 1) + " · " + status
						}).Style(s.FontSize(13))
					}
					return
				}
				gap := float32(8)
				if height < 440 {
					gap = 6 // 矮窗首屏完整露出开关，固定导出区不遮住轨道下沿。
				}
				ui.ScrollView().Key("video-controls").TrackScroll(scroll).Style(s.Grow(1), s.MinHeight(0), s.Gap(gap), s.Padding(0, 12, 6, 0)).Children(func() {
					ui.Text(T("Video")).Style(s.FontSize(16), s.FontWeight(700))
					videoField(T("Format"), func() {
						segmented(&i, func(n int) { *d = w.draft(n == 1); bump(choices) }, T("Wide 16:9"), T("Tall 9:16"))
					})
					res := videoVersionIndex(d.height == 720)
					videoField(T("Resolution"), func() { segmented(&res, func(n int) { d.height = []int{1080, 720}[n]; refresh() }, "1080p", "720p") })
					var names []string
					for _, style := range stageStyles {
						names = append(names, T(style.label))
					}
					videoField(T("Stage Style"), func() {
						videoSelect(T("Stage Style"), T(stageStyleChoice(d.style).label), names, func(n int) { d.style = stageStyleID(stageStyles[n].id); refresh() })
					})
					var backgrounds []string
					for _, bg := range stageBackgrounds {
						backgrounds = append(backgrounds, T(bg.label))
					}
					videoField(T("Background"), func() {
						videoSelect(T("Stage background"), stageBackgroundLabel(d.bg), backgrounds, func(n int) { d.bg = stageBackgrounds[n].id; refresh() })
					})
					videoField(T("Motion"), func() {
						labels := []string{T("Off"), T("Gentle"), T("Balanced"), T("Lively")}
						ids := []string{"", "gentle", "standard", "lively"}
						videoSelect(T("Motion"), labels[max(0, slices.Index(ids, d.intensity))], labels, func(n int) { d.intensity = ids[n]; refresh() })
					})
					videoField(T("Lyrics"), func() {
						labels := []string{T("Off")}
						for _, lang := range stageLanguages {
							labels = append(labels, T(lang.label))
						}
						selected := stageVideoLanguageLabel(d.language)
						if !d.lyrics {
							selected = labels[0]
						}
						videoSelect(T("Stage Language"), selected, labels, func(n int) {
							d.lyrics = n > 0
							if n > 0 {
								d.language = stageLanguages[n-1].id
							}
							refresh()
						})
					})
					ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
						switchSetting(&d.beats, T("Beat effects"), refresh)
						switchSetting(&w.Linked, T("Link styles"), refresh)
					})
					ui.Text(T("Timing and cover")).Style(s.FontSize(16), s.FontWeight(700), s.Margin(6, 0, 0, 0))
					if w.Track.Length() > 0 {
						clip := videoVersionIndex(d.clip)
						videoField(T("Duration"), func() {
							segmented(&clip, func(n int) {
								if n == 1 {
									a.beginVideoClip(d, preview, choices)
									return
								}
								d.clip = false
								refresh()
							}, T("Full song"), T("Clip"))
						})
						if d.clip {
							actionButton(T("Edit Clip")).Key("video-clip-edit").OnClick(func() { a.beginVideoClip(d, preview, choices) })
						}
					}
					videoField(T("Cover"), func() {
						actionButton(videoCoverLabel(w.Versions[i])).Key("video-cover").Menu(func(menu *ui.Menu) {
							menu.Item(T("Automatic")).OnClick(func() { d.cover = ""; refresh() })
							menu.Item(T("Album Cover")).Disabled(w.Track.Album.ImageURL == "").OnClick(func() { d.cover = "album"; refresh() })
						})
					})
				})
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Justify(s.End)).Children(func() {
					actionButton(T("Export Both")).Key("video-both").OnClick(func() { a.exportVideoWork(d, -1) })
					pillButton(iconExportVideo, Tf("Export %s", videoShape(d.portrait)), p.text, p.bg).Key("video-one").OnClick(func() { a.exportVideoWork(d, videoVersionIndex(d.portrait)) })
				})
			})
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Height(30), s.Align(s.Center)).Children(func() {
				ui.Text(videoShape(d.portrait)).Style(s.FontSize(14), s.FontWeight(650))
				ui.Text(videoResolution(v, d.portrait)).Style(s.FontSize(12), s.TextColor(p.muted), s.NoShrink(true), s.SingleLine(true))
				ui.Spacer()
				if d.portrait {
					ui.Text(T("Fit landscape video")).Style(s.FontSize(12), s.TextColor(p.muted), s.MinWidth(0), s.Shrink(1), s.SingleLine(true)).TooltipTruncated()
					switchSetting(&guide, T("Show overlays"), func() { bump(choices) })
				} else {
					ui.Text("30 FPS").Style(s.FontSize(12), s.TextColor(p.muted))
				}
			})
			a.videoCanvas(w, d.portrait, width-panel-16, height-144, nil, guide, preview)
			start, end := d.previewRange()
			position := preview.position
			if end > start {
				preview.timeline(a)
				ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(func() string { return clock(clipSliderTime(position.Get())) }).Style(s.FontSize(12))
					glassSlider(position, start.Seconds(), end.Seconds()).Key("video-position").Label(T("Video preview position")).Style(s.Grow(1)).OnChange(func() {
						preview.seek(a, clipSliderTime(position.Peek()))
					})
					ui.Text(clock(end)).Style(s.FontSize(12), s.TextColor(p.muted))
				})
			}
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(videoTimeRange(w, w.Versions[i])).Style(s.FontSize(12), s.TextColor(p.muted), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
				if d.cover == "frame" {
					ui.Text(T("Cover")+" · "+shareClipTime(d.coverAt)).Style(s.FontSize(12), s.FontWeight(600), s.SingleLine(true))
				}
				actionButton(T("Use Frame as Cover")).Key("video-frame").Disabled(end <= start || w.busy()).OnClick(func() {
					if w.busy() {
						return
					}
					d.cover = "frame"
					d.coverAt = max(start, min(clipSliderTime(position.Peek()), end-(time.Second/stageVideoFPS+time.Millisecond-1).Truncate(time.Millisecond)))
					refresh()
				})
			})
		})
	})
}

func (a *app) videoClipWorkspace(e *clipEditor, d *stageVideoDraft, choices *ui.Signal[int], width, height float32, guide bool) {
	t, w := e.t, d.work
	ui.Column().Key("video-clip-workspace").Style(s.Width(width), s.Height(height)).Children(func() {
		e.workspace(a, width, height, func(wide, high float32) {
			ui.Column().Style(s.Width(wide), s.Height(high), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Height(30), s.Align(s.Center), s.Gap(6)).Children(func() {
					for i, label := range []string{T("Wide 16:9"), T("Tall 9:16")} {
						portrait := i == 1
						a.clipButton(label, func() {
							if d.portrait == portrait {
								return
							}
							next := func() {
								*d = w.draft(portrait)
								bump(choices)
							}
							if !a.leaveVideoClip(next) {
								next()
							}
						}).Checked(d.portrait == portrait)
					}
					ui.Spacer()
					a.clipButton(T("Preview cover frame"), func() { t.stop(); t.seek(t.coverAt) }).Disabled(func() bool {
						t.rev.Get()
						return !t.coverSet || t.coverOutside()
					})
				})
				a.videoCanvas(w, d.portrait, wide, high-34, nil, guide, e.video)
			})
		})
	})
}

func videoField(label string, control func()) {
	ui.Row().Key(label).Style(s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Text(label).Style(s.Grow(1), s.FontSize(13))
		control()
	})
}

func videoSelect(label, value string, options []string, choose func(int)) {
	selected := ui.NewSignal(value)
	glassSelect(selected, options).Label(label).Style(s.Width(170)).OnChange(func() {
		if n := slices.Index(options, selected.Peek()); n >= 0 {
			choose(n)
		}
	})
}

func (a *app) videoPublishPage() {
	w := a.findVideoWork(a.route.id)
	index := max(0, slices.IndexFunc(uploadPlatforms, func(p uploadPlatform) bool { return p.id == a.route.query }))
	choices := ui.NewSignal(0)
	p := a.pal
	a.videoWorkspace(w, T("Post Preview"), choices, func(width, height float32) {
		platform := uploadPlatforms[index]
		post := w.Posts[platform.id]
		portrait := post.Portrait
		version := videoVersionIndex(portrait)
		panel := a.videoPanelWidth(width)
		title := ui.NewSignal(post.Title)
		description := ui.NewSignal(post.Description)
		tags := ui.NewSignal(post.Tags)
		var titleInput, tagsInput ui.Element
		save := func() {
			post.Title, post.Description, post.Tags = title.Peek(), description.Peek(), tags.Peek()
			a.saveVideoWorks()
		}
		panelGap := float32(12)
		if height < 440 {
			panelGap = 8
		}
		ui.Column().Style(s.Width(panel), s.Padding(14), s.Radius(12), s.Background(p.sidebar), s.Gap(panelGap)).Children(func() {
			segmented(&index, func(i int) {
				index = i
				a.route.query = uploadPlatforms[i].id
				bump(choices)
			}, T(uploadPlatforms[0].name), T(uploadPlatforms[1].name)).Style(s.AlignSelf(s.Start))
			gap := float32(10)
			if height < 440 {
				gap = 6 // 矮窗也给固定核对区上方留出完整的一行简介。
			}
			ui.ScrollView().Key(platform.id).Style(s.Grow(1), s.MinHeight(0), s.Gap(gap), s.Padding(0, 10, 4, 0)).Children(func() {
				ui.DynamicOn(a.settingsRev.Get, func(int) {
					acc := a.uploadAccount(platform.id)
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Text(a.uploadAccountStatus(platform.id, acc)).Style(s.Grow(1), s.FontSize(12), s.TextColor(p.muted), s.MaxLines(2))
						actionButton(T("Check")).Key("check").Disabled(acc.checking).OnClick(func() { a.checkUploadAccount(platform.id) })
						if !a.settings.UploadSignedIn[platform.id] {
							actionButton(T("Sign In")).Key("signin").OnClick(func() { a.openUploadSignIn(platform) })
						}
					})
				})
				videoField(T("Video version"), func() {
					segmented(&version, func(i int) { post.Portrait = i == 1; a.saveVideoWorks(); bump(choices) }, videoShape(false), videoShape(true))
				})
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MinHeight(24)).Children(func() {
					ui.Text(T("Title")+" *").Style(s.FontSize(13), s.FontWeight(550), s.Grow(1))
					if platform.id == "douyin" {
						ui.Dynamic(func() {
							n := upload.DouyinTitleLength(strings.TrimSpace(title.Get()))
							color := p.muted
							if n > upload.DouyinTitleLimit {
								color = p.accent
								if short := shortDouyinTitle(w.Track); short != "" {
									actionButton(T("Use short title")).Key("short-title").Style(s.FontSize(12), s.Padding(3, 8)).Tooltip(short).OnClick(func() {
										title.Set(short)
										save()
									})
								}
							}
							ui.Text(fmt.Sprintf("%d/%d", n, upload.DouyinTitleLimit)).Style(s.FontSize(12), s.TextColor(color))
						})
					}
				})
				ui.TextInput(title).Key("title").Label(T("Title")).Ref(&titleInput).Style(s.FontSize(13)).OnChange(save)
				// 固定核对按钮上方优先放必填项，矮窗也能看见标签输入框。
				tagsLabel := T("Tags")
				if platform.id == "bilibili" {
					tagsLabel += " *"
				}
				ui.Text(tagsLabel).Style(s.FontSize(13), s.FontWeight(550))
				ui.TextInput(tags).Key("tags").Label(T("Tags")).Ref(&tagsInput).Style(s.FontSize(13)).OnChange(save)
				ui.Text(T("Description")).Style(s.FontSize(13), s.FontWeight(550))
				ui.TextArea(description).Key("description").Label(T("Description")).Style(s.Height(74), s.FontSize(13)).OnChange(save)
				cover := videoCoverLabel(w.Versions[version])
				if platform.id == "douyin" {
					cover = T("Selected by platform")
				}
				ui.Text(T("Post cover") + " · " + cover).Style(s.FontSize(13))
				ui.Text(T("Edits apply only to this post")).Style(s.FontSize(12), s.TextColor(p.muted))
			})
			ui.Dynamic(func() {
				a.settingsRev.Get()
				a.tasksRev.Get()
				v := w.Versions[version]
				r := w.Results[platform.id]
				tooLong := false
				if platform.id == "douyin" {
					current := strings.TrimSpace(title.Get())
					tooLong = upload.DouyinTitleLength(current) > upload.DouyinTitleLimit
					// 标题修正后不再用上次失败覆盖当前校验，任务卡仍保留历史结果。
					if r != nil && r.State == uploadFailed && r.Title != current && (r.FormError == upload.FormTitle || r.FormError == upload.FormDouyinTitleLimit) {
						r = nil
					}
				}
				label, bg, fg := T("Review Post"), p.text, p.bg
				// 点这个按钮会重新走投稿检查，失败后不能还写着「核对投稿」让人以为只是去看看。
				if r != nil && r.retryable() && !tooLong {
					label, bg, fg = T("Retry upload"), p.bg, p.text
				}
				if r != nil && r.canReview() {
					ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text(videoResultLabel(r)).Style(s.FontSize(13), s.TextColor(p.accent), s.Grow(1))
						pillButton(nil, T("Check submission"), p.text, p.bg).Key("review").Style(s.Shrink(0)).OnClick(func() { a.reviewVideoWorkUpload(w, platform) })
					})
					label, bg, fg = T("Retry upload"), p.bg, p.text
				} else if r != nil && (!tooLong || !r.retryable()) {
					ui.Text(videoResultLabel(r)).Style(s.FontSize(13), s.TextColor(p.accent))
				}
				if r != nil && !r.retryable() {
					return
				}
				if tooLong {
					ui.Text(uploadProblem(upload.FormDouyinTitleLimit, "")).Style(s.FontSize(13), s.TextColor(p.accent))
				}
				if v.State != videoReady {
					actionButton(Tf("Export %s", videoShape(portrait))).Key("edit").Disabled(w.busy()).OnClick(func() { a.editVideoWork(w, portrait) })
					return
				}
				acc := a.uploadAccount(platform.id)
				ready := a.settings.UploadSignedIn[platform.id] && !acc.checking && acc.message == ""
				if !ready {
					ui.Text(T("Verify your publishing account first")).Style(s.FontSize(12), s.TextColor(p.muted))
				}
				// 按钮被导出或另一个平台的投稿挡住时要说明原因，否则看起来只是点不动。
				if w.busy() {
					ui.Text(T("Wait for the running export or upload to finish")).Style(s.FontSize(12), s.TextColor(p.muted))
				}
				pillButton(nil, label+" · "+T(platform.name), bg, fg).Key("confirm").Disabled(w.busy() || !ready || tooLong).OnClick(func() {
					if strings.TrimSpace(post.Title) == "" {
						titleInput.Focus()
						a.say(T("Enter a post title"))
						return
					}
					if platform.id == "bilibili" && len(uploadPresetTags(post.Tags)) == 0 {
						tagsInput.Focus()
						a.say(T("Add at least one tag"))
						return
					}
					a.confirmVideoWorkUpload(w, platform)
				})
			})
		})
		ui.DynamicOn(func() videoWorkVersion { a.tasksRev.Get(); return w.Versions[version] }, func(v videoWorkVersion) {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(12)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(T(v.State)+" · "+videoShape(portrait)).Style(s.FontSize(14), s.FontWeight(650), s.Grow(1))
					ui.Text(videoResolution(v, portrait)).Style(s.FontSize(12), s.TextColor(p.muted))
				})
				var cover *ui.Bitmap
				if v.State == videoReady && v.HasCover {
					cover, _ = ui.DecodeBitmap(a.videoWorkCover(w, portrait))
				}
				a.videoCanvas(w, portrait, width-panel-16, height-130, cover, false, nil)
				ui.Text(w.Track.Name).Style(s.FontSize(16), s.FontWeight(650), s.SingleLine(true)).TooltipTruncated()
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(videoTimeRange(w, v)).Style(s.FontSize(12), s.TextColor(p.muted), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
					if v.State == videoReady {
						actionButton(T("Play Video")).Key("preview").OnClick(func() { a.openVideoFile(v) })
					} else {
						actionButton(T("View Draft")).Key("draft").OnClick(func() { a.editVideoWork(w, portrait) })
					}
				})
			})
		})
	})
}

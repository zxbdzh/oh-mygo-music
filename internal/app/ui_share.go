package app

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/sharecard"
)

// 缩略图只解码到网格所需分辨率，预览仍使用成品 PNG。
const (
	shareThumbWidth  = 132
	shareThumbHeight = 176
	shareSideWidth   = 324
)

const (
	shareLyricsPage = iota
	shareTemplatesPage
	shareLooksPage
	shareAIPage
)

// 浏览位置和未应用输入随草稿保留；关闭只收起面板，不等于取消编辑。
type shareSheet struct {
	page, category  int
	fitsOnly        bool
	expanded, zoom  *ui.Signal[bool]
	links           *ui.Signal[bool]
	edit            *ui.Signal[*shareInlineEdit]
	lines, grid, ai *ui.ScrollState
}

func (draft *shareDraft) hasShareInput() bool {
	return draft.sheet != nil && draft.sheet.edit.Peek() != nil
}

func (a *app) shareDialog() {
	c := ui.Current()
	ui.DynamicOn(func() *shareDraft { a.shareRev.Get(); return a.sharing }, func(draft *shareDraft) {
		if draft == nil {
			return
		}
		open := ensureSignal(&draft.open)
		ui.Watch(open.Get, func(shown, was bool) {
			if !shown && was {
				// DialogBase 点遮罩会先关弹窗；保留未确认的时间线，等用户决定再离开。
				if draft.clipEditor.confirmLeave(func() { open.Set(false) }) {
					open.Set(true)
					return
				}
				a.closeShareClip(draft)
				draft.stopCardAI()
				draft.stopThumbFill()
			}
		})
		a.dialog(open, func(backdrop, panel ui.Element) {
			p := a.pal
			if draft.sheet == nil {
				draft.sheet = &shareSheet{
					expanded: ui.NewSignal(false), zoom: ui.NewSignal(false), links: ui.NewSignal(false), edit: ui.NewSignal[*shareInlineEdit](nil),
					lines: ui.NewScrollState(), grid: ui.NewScrollState(), ai: ui.NewScrollState(),
				}
			}
			sheet := draft.sheet
			if draft.album != nil {
				a.albumShareDialog(draft, backdrop, panel)
				return
			}
			// 助理只切换本次打开的页面，保留尚未确认的编辑或试排。
			if draft.openAdvisor {
				draft.openAdvisor = false
				if !sheet.locked(draft) {
					sheet.page = shareAIPage
					sheet.zoom = ui.NewSignal(false)
				}
			}
			size := fitWindowDialog(backdrop, panel, func() ui.Size {
				sz := c.Size().Get()
				margin := float32(18)
				if sz.Width < 1100 || sz.Height < 700 {
					margin = 10
				}
				if sheet.expanded.Get() || sheet.zoom.Get() {
					margin = 0
				}
				return ui.Size{Width: sz.Width - 2*margin, Height: sz.Height - 2*margin}
			})
			wide := func() bool { return size.Get().Width >= 1120 }
			backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.5)))
			panel.Label(T("Share Card")).Style(style.Background(p.bg), style.Overflow(style.Clip),
				style.BorderWidth(1), style.BorderColor(p.hairline), style.Radius(16))
			// 只在进出剪辑时换工作区，尺寸变化不能重建输入框、丢掉光标或触发 AI 请求。
			ui.DynamicOn(func() bool { a.shareRev.Get(); return draft.clipEditor != nil }, func(clip bool) {
				if clip {
					ui.Dynamic(func() {
						a.shareRev.Get()
						sz := size.Get()
						a.shareClipWorkspace(draft, sz.Width-2, sz.Height-2)
					})
					return
				}
				ui.Dynamic(func() {
					a.shareRev.Get()
					a.shareHeader(draft, sheet, wide())
				})
				ui.Box().Style(style.Height(1), style.Background(p.hairline))
				ui.Row().Style(style.Align(style.Stretch), style.Grow(1), style.MinHeight(0), style.Basis(0), style.Overflow(style.Clip)).Children(func() {
					// 两个侧栏在窄窗共用左侧位置；挪动而不重新挂载，保留输入法、选区及滚动位置。
					ui.Column().Key("share-lyrics").Style(style.Width(shareSideWidth), style.NoShrink(true)).Hidden(func() bool {
						a.shareRev.Get()
						return sheet.zoom.Get() || (!wide() && sheet.activePage(draft) != shareLyricsPage)
					}).Children(func() {
						ui.Dynamic(func() {
							a.shareRev.Get()
							if !wide() {
								a.shareTabs(draft, sheet, false)
							}
						})
						ui.Dynamic(func() {
							edit := sheet.edit.Get()
							if edit == nil {
								a.shareRev.Get()
							}
							a.shareLyricsPanel(draft, sheet, edit)
						})
					})
					ui.Column().Key("preview").Style(style.Grow(1), style.Basis(0), style.MinWidth(0),
						style.MarginLeft(func() float32 {
							a.shareRev.Get()
							if !sheet.zoom.Get() && !wide() && sheet.activePage(draft) != shareLyricsPage {
								return shareSideWidth
							}
							return 0
						}), style.MarginRight(func() float32 {
							if !sheet.zoom.Get() && wide() {
								return shareSideWidth
							}
							return 0
						})).Children(func() {
						ui.Dynamic(func() {
							a.shareRev.Get()
							a.shareStage(draft, sheet, wide())
						})
					})
					ui.Column().Key("share-tools").Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0),
						style.Width(shareSideWidth), style.Left(func() float32 {
							if wide() {
								return size.Get().Width - 2 - shareSideWidth
							}
							return 0
						})).Hidden(func() bool {
						a.shareRev.Get()
						return sheet.zoom.Get() || (!wide() && sheet.activePage(draft) == shareLyricsPage)
					}).Children(func() {
						ui.Dynamic(func() {
							a.shareRev.Get()
							a.shareTabs(draft, sheet, wide())
						})
						ui.Dynamic(func() {
							a.shareRev.Get()
							a.shareTools(draft, sheet)
						})
					})
				})
				ui.Show(func() bool { return !sheet.zoom.Get() }, func() {
					ui.Box().Style(style.Height(1), style.Background(p.hairline))
					ui.Dynamic(func() {
						a.shareRev.Get()
						a.shareFooter(draft, sheet, size.Get().Width)
					})
				})
			})
		})
	})
}

func (sheet *shareSheet) activePage(draft *shareDraft) int {
	if draft.inShareTrial() {
		return shareAIPage
	}
	if sheet.edit.Get() != nil {
		return shareLyricsPage
	}
	return sheet.page
}

func (sheet *shareSheet) locked(draft *shareDraft) bool {
	return draft.onlinePublishing || draft.exporting || draft.inShareTrial() || sheet.edit.Get() != nil
}

func (a *app) shareHeader(draft *shareDraft, sheet *shareSheet, wide bool) {
	p := a.pal
	zoom, expanded := sheet.zoom.Get(), sheet.expanded.Get()
	ui.Row().Style(style.Height(56), style.Align(style.Center), style.PaddingX(14), style.Gap(10)).Children(func() {
		a.cover(draft.track.Album.ImageURL, 1200, 34, 7)
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(draft.track.Name).Style(style.FontSize(15), style.FontWeight(700), style.SingleLine(true)).TooltipTruncated()
			if artist := draft.track.ArtistNames(); artist != "" {
				ui.Text(artist).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
			}
		})
		if zoom {
			a.shareAction(T("Back to Editor"), iconExitFullScreen, false, false).OnClick(func() { sheet.zoom.Set(false) })
		} else {
			presentation := a.sharePresentation(draft)
			ratio := 0
			if presentation.square {
				ratio = 1
			}
			sizedSegments(&ratio, func(i int) {
				if square := i == 1; square != presentation.square {
					presentation.square, a.settings.CardSquare = square, square
					draft.onlineRevision++
					a.saveLyricChoices()
				}
			}, nil, 60, []string{"3:4", "1:1"}).Label(T("Card Size")).Disabled(sheet.locked(draft))
			if wide {
				ui.Box().Style(style.Grow(1), style.MaxWidth(320))
			} else {
				a.shareAction(T("Enlarge Preview"), nil, false, false).OnClick(func() { sheet.zoom.Set(true) })
			}
			label, icon := T("Expand Editor"), iconFullScreen
			if expanded {
				label, icon = T("Restore Editor"), iconExitFullScreen
			}
			a.shareAction(label, icon, false, false).KeepFocus().OnClick(func() { sheet.expanded.Set(!sheet.expanded.Peek()) })
		}
		iconButton(iconX, 18, p.muted, T("Close Share Card")).Key("close-share").OnClick(func() { draft.open.Set(false) })
	})
}

func (a *app) shareTabs(draft *shareDraft, sheet *shareSheet, wide bool) {
	labels := []string{T("Lyrics"), T("Templates"), T("Style"), T("AI Picks")}
	start := 0
	if wide {
		labels = []string{T("Templates"), T("Appearance"), T("AI Picks")}
		start = 1
	}
	page := max(0, sheet.activePage(draft)-start)
	disabled := draft.inShareTrial() || sheet.edit.Get() != nil
	ui.Row().Style(style.Padding(12, 10, 6, 10), style.Justify(style.Center)).Children(func() {
		sizedSegments(&page, func(i int) {
			sheet.page = i + start
			bump(a.shareRev)
		}, nil, 300/float32(len(labels)), labels).Disabled(disabled)
	})
}

func (a *app) shareTools(draft *shareDraft, sheet *shareSheet) {
	disabled := sheet.locked(draft)
	switch sheet.activePage(draft) {
	case shareAIPage:
		ui.ScrollView().Key("share-ai").TrackScroll(sheet.ai).Style(style.Grow(1), style.MinHeight(0), style.Padding(8, 14)).
			Disabled(draft.onlinePublishing || draft.exporting).Children(func() {
			a.shareAIPanel(draft, shareSideWidth-28)
		})
	case shareLooksPage:
		ui.ScrollView().Key("share-looks").Style(style.Grow(1), style.MinHeight(0), style.Padding(10, 14), style.Gap(8)).Children(func() {
			a.shareAppearanceControls(draft, a.sharePresentation(draft), disabled)
		})
	default:
		a.shareLibrary(draft, sheet, disabled)
	}
}

func (a *app) shareStage(draft *shareDraft, sheet *shareSheet, wide bool) {
	p := a.pal
	bg := p.sidebar
	if p.dark {
		bg = style.Hex("#101114")
	}
	edit, zoom := sheet.edit.Get(), sheet.zoom.Get()
	preview := a.sharePreviewDraft(draft)
	if edit != nil {
		if trial := edit.preview.Get(); trial != nil {
			preview = trial
		}
	}
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Center), style.Justify(style.Center),
		style.Padding(14, 18), style.Background(bg), style.Gap(12)).Children(func() {
		if wide && !zoom {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
				ui.Text(shareTemplateName(a.sharePresentation(preview).template)).Style(style.FontSize(13), style.FontWeight(600))
				ui.Spacer()
				a.shareAction(T("Enlarge Preview"), nil, false, false).Style(style.Background(p.press)).OnClick(func() { sheet.zoom.Set(true) })
			})
		}
		ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.Basis(0), style.MinHeight(0), style.Gap(10),
			style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			switch {
			case preview.preview != nil:
				if edit != nil {
					// 手动试排不可拖码，不能借移动码修改已采用草稿。
					a.shareCardPreview(&shareDraft{preview: preview.preview})
				} else {
					a.shareCardPreview(a.sharePreviewDraft(draft))
				}
			case errors.Is(preview.renderError, sharecard.ErrCapacity):
				ui.Text(T("Too much text. Shorten your message or pick a different template.")).Style(style.FontSize(14), style.TextColor(p.muted))
				if !sheet.locked(draft) {
					a.shareAction(T("Find designs that fit"), nil, false, false).OnClick(func() {
						sheet.page, sheet.fitsOnly = shareTemplatesPage, true
						a.prioritizeShareThumbs(draft, shareCategoryIDs(sheet.category))
						bump(a.shareRev)
						sheet.zoom.Set(false)
					})
				}
			case preview.renderError != nil:
				ui.Text(T("Could not create the card")).Style(style.TextColor(p.muted))
				if !sheet.locked(draft) {
					actionButton(T("Retry Preview")).OnClick(a.requestShareRender)
				}
			default:
				ui.Text(T("Preparing preview…")).Style(style.TextColor(p.muted))
			}
		})
		if draft.coverError != nil {
			ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
				ui.Text(T("Cover unavailable; using a plain background")).Style(style.FontSize(11), style.TextColor(p.muted))
				actionButton(T("Retry Cover")).Disabled(sheet.locked(draft)).OnClick(func() {
					a.loadShareCover(draft)
					a.requestShareRender()
				})
			})
		}
		hint := draft.status
		switch {
		case edit != nil || draft.inShareTrial():
			hint = T("Apply or cancel the preview before exporting.")
		case draft.onlinePublishing || draft.exporting || draft.onlineError != nil:
		case draft.cardOnline && draft.onlineURL != "" && !a.onlineLinkMatchesDraft(draft):
			hint = T("Content changed; the old link will not be used")
		case hint != "":
		case draft.cardOnline && a.onlineLinkMatchesDraft(draft):
			hint = T("Content matches the link; availability is checked when exporting")
		case draft.cardOnline:
			hint = T("Create a listening link before copying or saving the image")
		case draft.qrRectOK:
			hint = T("Drag the QR code. Release to avoid text.")
		case sharecard.PageURL(draft.track.URL) == "":
			hint = T("No song link; QR code omitted")
		}
		ui.Row().Style(style.Width(style.Fill), style.Height(22), style.Align(style.Center), style.Justify(style.Center), style.Gap(8)).Children(func() {
			ui.Text(hint).Style(style.MinWidth(0), style.Shrink(1), style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
			if draft.qrRectOK && draft.qr != nil && edit == nil && !draft.inShareTrial() {
				actionButton(T("Reset QR Position")).Disabled(sheet.locked(draft)).OnClick(func() {
					draft.qr = nil
					draft.qrDrag, draft.qrGeneration = ui.Point{}, draft.qrGeneration+1
					a.requestShareRender()
				})
			}
		})
	})
}

// shareCardPreview 显示成品 PNG，并在二维码上盖一个可拖动的定位框。
// 图片按 Fit(Contain) 居中留白，必须用实际绘制矩形换算，窗口坐标不能当卡片像素。
func (a *app) shareCardPreview(draft *shareDraft) {
	bitmapW, bitmapH := draft.preview.Size()
	stage := ui.Column().Key("card-preview-stage").Style(style.Grow(1), style.Width(style.Fill), style.Overflow(style.Clip))
	stage.Children(func() {
		picture := ui.Image(draft.preview).Fit(ui.Contain).Style(style.Grow(1), style.Width(style.Fill)).Label(T("Card Preview"))
		if !draft.qrRectOK || draft.onlinePublishing || draft.exporting || a.sharing.inShareTrial() {
			return
		}
		// 测量后再挂载定位框，窗口缩放也会重新换算。
		ui.DynamicOn(picture.Size().Get, func(ui.Size) {
			b, s := picture.LayoutBounds(), stage.LayoutBounds()
			scale := min(b.W/float32(bitmapW), b.H/float32(bitmapH))
			if b.W <= 0 || b.H <= 0 || scale <= 0 {
				return
			}
			contentW, contentH := float32(bitmapW)*scale, float32(bitmapH)*scale
			baseX, baseY := b.X-s.X+(b.W-contentW)/2, b.Y-s.Y+(b.H-contentH)/2
			block := draft.qrRect
			left, top := baseX+float32(block.Min.X)*scale, baseY+float32(block.Min.Y)*scale
			size := float32(block.Dx()) * scale
			// 拖动时夹在安全边距内，松手后由渲染器按最终文字区域避让。
			minLeft := baseX + sharecard.QRMargin*scale
			maxLeft := baseX + float32(bitmapW-sharecard.QRMargin-block.Dx())*scale
			minTop := baseY + sharecard.QRMargin*scale
			maxTop := baseY + float32(bitmapH-sharecard.QRMargin-block.Dy())*scale
			bounds := ui.Rect{X: minLeft - left, Y: minTop - top, W: maxLeft - minLeft, H: maxTop - minTop}
			handle := ui.Box().Key(fmt.Sprintf("qr-move-%d", draft.qrGeneration)).
				Style(style.Position(style.Absolute), style.Left(left), style.Top(top), style.Width(size), style.Height(size), style.BorderWidth(1.5), style.BorderColor(a.pal.accent.Alpha(0.9)), style.Radius(6), style.Cursor(style.CursorMove)).Label(T("Move QR Code")).Tooltip(T("Drag the QR code. Release to avoid text."))
			offset := ui.NewSignal(draft.qrDrag)
			handle.Draggable(offset, ui.DraggableOptions{Bounds: &bounds, Rigid: true, OnDragEnd: func(ui.Point) {
				at := offset.Peek()
				a.moveShareQR(draft, left+at.X, top+at.Y, baseX, baseY, scale, bitmapW, bitmapH)
			}})
		})
	})
}

// moveShareQR 把预览里的落点换算成卡片比例，松手后重新渲染成品。
func (a *app) moveShareQR(draft *shareDraft, left, top, baseX, baseY, scale float32, bitmapW, bitmapH int) {
	draft.qr = &sharecard.QRPlacement{
		X:   (left - baseX) / scale / float32(bitmapW),
		Y:   (top - baseY) / scale / float32(bitmapH),
		Set: true,
	}
	// 换一个拖动节点，新位置从零偏移开始，松手后不会回弹一下。
	draft.qrDrag, draft.qrGeneration = ui.Point{}, draft.qrGeneration+1
	a.requestShareRender()
}

func clipSliderTime(seconds float64) time.Duration {
	return time.Duration(math.Round(seconds*1000)) * time.Millisecond
}

func shareClipTime(at time.Duration) string {
	seconds := int(at / time.Second)
	return fmt.Sprintf("%d:%02d.%03d", seconds/60, seconds%60, at.Milliseconds()%1000)
}

func (a *app) shareAction(label string, icon *ui.SVG, disabled, primary bool) ui.Element {
	return a.shareActionFace(label, icon, disabled, primary, nil)
}

// shareDoneAction 是成功后在原地短暂显示对勾的 shareAction。
func (a *app) shareDoneAction(key, label string, icon *ui.SVG, disabled, primary bool) ui.Element {
	return a.shareActionFace(label, icon, disabled, primary, func() {
		a.doneFace(key, label, style.FontSize(13), style.FontWeight(600))
	})
}

func (a *app) shareActionFace(label string, icon *ui.SVG, disabled, primary bool, face func()) ui.Element {
	palette := a.pal
	button := pressGlass(ui.ButtonBase(), 8).Label(label).Style(style.Height(34), style.Padding(0, 12, 0, 12), style.Gap(7), style.Radius(8)).
		Disabled(disabled).FocusRingColor(palette.accent)
	base, hover, pressed, text := style.Transparent, palette.hover, palette.press, palette.text
	if primary {
		// 主操作用主题的强调色及其悬停、按下色，字色取主题的强调色上文字色。
		base, text = style.Palette.Accent, style.Palette.AccentText
		hover, pressed = style.Palette.AccentHover, style.Palette.AccentPressed
	}
	shareButtonFace(button, base, hover, pressed)
	button.Style(style.TextColor(text)).Children(func() {
		if face != nil {
			face()
			return
		}
		if icon != nil {
			ui.Icon(icon).Style(style.Width(15), style.Height(15))
		}
		ui.Text(label).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true))
	})
	return button
}

// shareButtonFace 用状态样式表表达按下与悬停的底色，替掉 0.9 里逐帧
// 查询 Pressed()/Hovered() 再算颜色的写法。
func shareButtonFace(button ui.Element, base, hover, pressed style.Color) {
	button.Style(
		style.Background(base),
		style.Hover(style.Background(hover)),
		style.Pressed(style.Background(pressed)),
	)
}

func (a *app) shareMenu(title, value string, disabled bool, build func(*ui.Menu)) ui.Element {
	palette := a.pal
	button := pressGlass(ui.ButtonBase(), 8).Style(style.Height(46), style.PaddingX(10), style.Gap(6), style.Radius(8)).
		Label(title).Description(value).Disabled(disabled).FocusRingColor(palette.accent)
	shareButtonFace(button, style.Transparent, palette.hover, palette.press)
	button.Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			ui.Text(title).Style(style.FontSize(11), style.TextColor(palette.muted), style.SingleLine(true))
			ui.Text(value).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(palette.text), style.SingleLine(true))
		})
		ui.Icon(iconDown).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(palette.muted))
	})
	return button.PopoverMenuButton(build, ui.PopoverMenuButtonOptions{
		Panel: style.Of(style.Background(a.pal.bg), style.BorderWidth(1), style.BorderColor(a.pal.hairline), style.Radius(10)),
	})
}

func (a *app) shareFooter(draft *shareDraft, sheet *shareSheet, width float32) {
	p := a.pal
	locked := sheet.locked(draft)
	// 手调起止点单独保留，但不能让旧范围替代有效选句和可靠时间轴。
	_, _, clipAvailable := shareClipRange(draft.lines, draft.selected, draft.track.Length(), draft.timingReliable)
	invalidClip := draft.onlineMode == "clip" && !clipAvailable
	linkDisabled := locked || invalidClip || draft.loading || draft.coverLoading || draft.renderError != nil
	needsLink := draft.cardOnline && !a.shareLinkReady(draft)
	imageDisabled := locked || !a.shareImageReady(draft) || (draft.cardOnline && invalidClip)
	mode := T("Full Song")
	if draft.onlineMode == "clip" {
		mode = T("Selected Clip")
	}
	quality, ok := qualityLabel(qualityLevels, draft.onlineQuality)
	if !ok {
		quality = T(qualityLevels[1].label)
	}
	ui.Row().Style(style.Height(56), style.Align(style.Center), style.PaddingX(12), style.Gap(6)).Children(func() {
		title := T("Listening Link")
		if width >= 940 {
			title += "   " + mode + " · " + quality
		}
		button := a.shareAction(title, iconUp, locked, false).Label(T("Listening Link")).Description(mode + " · " + quality).
			OnClick(func() { sheet.links.Set(!sheet.links.Peek()) })
		a.popover(button, sheet.links, func(panel ui.Element) {
			panel.Style(style.Width(296), style.Padding(10), style.Radius(14), style.Gap(4), style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline))
			a.shareAudioControls(draft, mode, quality, locked, clipAvailable)
			if draft.onlineMode == "clip" && clipAvailable {
				start, end, _ := draft.clipRange()
				ui.Text(shareClipTime(start)+" – "+shareClipTime(end)).Style(style.FontSize(12), style.TextColor(p.muted), style.PaddingX(10))
			}
			a.shareAction(T("Edit Clip"), nil, locked || !clipAvailable || draft.onlineMode != "clip", false).Style(style.Background(p.hover)).OnClick(func() {
				sheet.links.Set(false)
				a.beginShareClip(draft)
			})
			if !clipAvailable {
				ui.Text(T("Clip mode requires selected lyrics with reliable timing")).Style(style.FontSize(12), style.TextColor(p.muted), style.PaddingX(10))
			}
			ui.Box().Style(style.Height(1), style.Margin(6, 8), style.Background(p.hairline))
			a.shareLinkControls(draft, locked)
		}, ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 8})
		create := a.shareAction(T("Create Listen Link"), nil, linkDisabled || draft.rendering, needsLink)
		if !needsLink {
			create.Style(style.Background(p.hover))
		}
		create.OnClick(func() {
			a.publishOnlineShare(draft)
		})
		a.doneIconButton("share-copy-link", iconLink, 16, p.muted, T("Copy Listen Link")).Disabled(linkDisabled).Tooltip(T("Copy Listen Link")).OnClick(func() {
			if a.copyOnlineShareLink(draft) {
				a.markDone("share-copy-link")
			}
		})
		a.doneIconButton("share-copy-title-link", iconCopy, 16, p.muted, T("Copy Title and Link")).Disabled(linkDisabled).Tooltip(T("Copy Title and Link")).OnClick(func() {
			if a.copyOnlineShareTitleAndLink(draft) {
				a.markDone("share-copy-title-link")
			}
		})
		ui.Spacer()
		a.shareDoneAction("share-copy-lyrics", T("Copy Lyrics"), nil, len(a.shareFragment(draft)) == 0, false).OnClick(func() {
			if a.copyShareLyrics(draft) {
				a.markDone("share-copy-lyrics")
			}
		})
		a.shareAction(T("Save PNG"), nil, imageDisabled, false).Style(style.Background(p.hover)).OnClick(func() { a.saveShareImage(draft) })
		copy := a.shareAction(T("Copy Image"), nil, imageDisabled, !needsLink).OnClick(func() { a.copyShareImage(draft) })
		if needsLink {
			copy.Tooltip(T("Create a listening link before copying or saving the image"))
		}
	})
}

func (a *app) shareAudioControls(draft *shareDraft, modeLabel, qualityName string, disabled, clipAvailable bool) {
	mode := a.shareMenu(T("Listen Mode"), modeLabel, disabled, func(menu *ui.Menu) {
		menu.Item(T("Full Song")).Radio(draft.onlineMode == "full").OnClick(func() {
			if draft.onlineMode == "full" {
				return
			}
			draft.onlineMode = "full"
			draft.onlineError = nil
			draft.onlineRevision++
			a.requestShareRender()
		})
		menu.Item(T("Selected Clip")).Radio(draft.onlineMode == "clip").
			Disabled(!clipAvailable || draft.onlinePublishing).OnClick(func() {
			if draft.onlineMode == "clip" {
				return
			}
			draft.onlineMode = "clip"
			draft.onlineError = nil
			draft.onlineRevision++
			a.requestShareRender()
		})
	})
	if !clipAvailable {
		mode.Tooltip(T("Clip mode requires selected lyrics with reliable timing"))
	}
	a.shareMenu(T("Audio Quality"), qualityName, disabled, func(menu *ui.Menu) {
		for _, quality := range qualityLevels {
			menu.Item(T(quality.label)).Radio(draft.onlineQuality == quality.level).OnClick(func() {
				if quality.level == draft.onlineQuality {
					return
				}
				draft.onlineQuality = quality.level
				draft.onlineRevision++
				a.requestShareRender()
			})
		}
	})
}

// chooseCardTemplate 切换卡片模板并记住选择；缩略图共用这一条更新路径。
func (a *app) chooseCardTemplate(draft *shareDraft, presentation *sharePresentation, id string) {
	if presentation.template == id {
		return
	}
	presentation.template = id
	a.settings.CardTemplate = id
	draft.onlineRevision++
	a.saveLyricChoices()
}

// shareAppearanceControls 是卡片外观的四个开关；换模板不改变它们，改动走和模板相同的更新路径。
func (a *app) shareAppearanceControls(draft *shareDraft, presentation *sharePresentation, disabled bool) {
	// 每个开关的取值与 sharecard 的常量同形，零值即默认。
	for _, option := range []struct {
		title string
		items []struct{ id, label string }
		value func() string
		store func(string)
	}{
		{"Palette", []struct{ id, label string }{{"", N("Follow Cover")}, {"light", N("Light")}, {"dark", N("Dark")}, {"monochrome", N("Monochrome")}},
			func() string { return presentation.palette }, func(id string) { presentation.palette, a.settings.CardPalette = id, id }},
		{"Font", []struct{ id, label string }{{"", N("Sans-serif")}, {"serif", N("Serif")}},
			func() string { return presentation.font }, func(id string) { presentation.font, a.settings.CardFont = id, id }},
		{"Alignment", []struct{ id, label string }{{"", N("Center")}, {"left", N("Left-aligned")}},
			func() string { return presentation.alignment }, func(id string) { presentation.alignment, a.settings.CardAlignment = id, id }},
		{"Text Size", []struct{ id, label string }{{"small", N("Small")}, {"", N("Medium")}, {"large", N("Large")}},
			func() string { return presentation.textSize }, func(id string) { presentation.textSize, a.settings.CardTextSize = id, id }},
	} {
		current := option.value()
		label := option.items[0].label
		for _, item := range option.items {
			if item.id == current {
				label = item.label
			}
		}
		// 限制仅用于本款，不改用户偏好；切回普通模板时仍显示原选择。
		fixed := ""
		switch {
		case presentation.template == "book" && option.title == "Font":
			fixed = N("Serif")
		case presentation.template == "book" && option.title == "Alignment":
			fixed = N("Vertical, right to left")
		case presentation.template == "cyber" && option.title == "Palette":
			fixed = N("Dark")
		}
		if fixed != "" {
			label = fixed
		}
		a.shareMenu(T(option.title), T(label), disabled || fixed != "", func(menu *ui.Menu) {
			for _, item := range option.items {
				menu.Item(T(item.label)).Radio(current == item.id).OnClick(func() {
					if item.id == current {
						return
					}
					option.store(item.id)
					draft.onlineRevision++
					a.saveLyricChoices()
				})
			}
		})
	}
	switch presentation.template {
	case "book":
		ui.Text(T("This book uses vertical serif type, read right to left.")).Style(style.FontSize(12), style.TextColor(a.pal.muted))
	case "cyber":
		ui.Text(T("Cyber keeps a dark background for its neon accents.")).Style(style.FontSize(12), style.TextColor(a.pal.muted))
	}
}

func (a *app) shareLinkControls(draft *shareDraft, disabled bool) {
	label := "Original Song Page"
	hint := "QR code links to the original song page"
	if draft.cardOnline {
		label = "Online Listening Link"
		hint = "Create a listening link before copying or saving the image"
		if a.onlineLinkMatchesDraft(draft) {
			hint = "Content matches the link; availability is checked when exporting"
		} else if draft.onlineURL != "" {
			hint = "Content changed; the old link will not be used"
		}
	}
	a.shareMenu(T("Card Link"), T(label), disabled, func(menu *ui.Menu) {
		menu.Item(T("Online Listening Link")).Radio(draft.cardOnline).OnClick(func() {
			if !draft.cardOnline {
				draft.cardOnline = true
				a.requestShareRender()
			}
		})
		menu.Item(T("Original Song Page")).Radio(!draft.cardOnline).OnClick(func() {
			if draft.cardOnline {
				draft.cardOnline = false
				a.requestShareRender()
			}
		})
	}).Tooltip(T(hint))
}

package app

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/sharecard"
)

// cardTemplate 是一个歌词卡模板：id 交给渲染层，label 是全名，short 是窄窗口下的短名。
type cardTemplate struct{ id, label, short string }

var cardTemplates = []cardTemplate{
	{"", N("Minimal"), ""}, {"cinema", N("Cinematic"), ""}, {"vinyl", N("Vinyl"), N("Vinyl Short")},
	{"polaroid", N("Polaroid"), ""}, {"ticket", N("Ticket"), ""}, {"poster", N("Poster"), ""},
	{"note", N("Note Card"), ""}, {"cassette", N("Cassette"), ""}, {"story", N("Story"), N("Story Short")},
}

// 重点句选中时的实心星标，和描边的 iconStar 成对。
var iconStarFill = fillIcon(`<path d="m12 3 2.7 5.8 6.3.8-4.6 4.3 1.2 6.2L12 17l-5.6 3.1 1.2-6.2L3 9.6l6.3-.8z"/>`)

// 缩略图栏的固定尺寸：间距 6，九张之间共 48；宽高是解码尺寸，显示比例随当前卡片尺寸变化。
const (
	shareThumbGap    = 6
	shareThumbWidth  = 132 // 最大显示尺寸 44 的 3 倍
	shareThumbHeight = 176
)

// shareThumbSize 按左列宽度算出缩略图的显示尺寸：九张一行，宽度夹在 28–44；
// 方形等宽高，竖版 3:4，随当前卡片尺寸变化。
func shareThumbSize(colW float32, square bool) (w, h float32) {
	w = min(44, max(28, float32(math.Floor(float64(colW-48)/9))))
	if square {
		return w, w
	}
	return w, float32(math.Round(float64(w) * 4 / 3))
}

func (a *app) shareDialog() {
	c := ui.Current()
	// 编辑内容更新时只刷新面板，保留对话框与歌词滚动位置。
	ui.DynamicOn(func() *shareDraft { a.shareRev.Get(); return a.sharing }, func(draft *shareDraft) {
		if draft == nil {
			return
		}
		scroll := ui.NewScrollState()
		palette := a.pal
		// 面板可见性与任务生命周期分离，Escape 或遮罩只关闭编辑页。
		open := ensureSignal(&draft.open)
		ui.Watch(open.Get, func(shown, was bool) {
			if !shown && was {
				a.stopSharePreview(draft)
				draft.stopThumbFill()
			}
		})
		a.dialog(open, func(backdrop, panel ui.Element) {
			edit := a.shareEditDialog(draft)
			ui.Dynamic(func() {
				a.shareRev.Get()
				sz := c.Size().Get()
				width, height := sz.Width, sz.Height
				backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.5)))
				panel.Style(style.Width(min(1040, width-48)), style.Padding(20, 24), style.Radius(20), style.Gap(14),
					style.Background(palette.bg), style.BorderWidth(1), style.BorderColor(palette.hairline))
				ui.Row().Style(style.Align(style.Center), style.Gap(16)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
						ui.Text(T("Share Card")).Style(style.FontSize(20), style.FontWeight(700))
						trackLabel := draft.track.Name
						if artists := draft.track.ArtistNames(); artists != "" {
							trackLabel += " · " + artists
						}
						ui.Text(trackLabel).Style(style.FontSize(13), style.TextColor(palette.muted), style.SingleLine(true))
					})
					messageLabel := T("Add Message")
					if draft.edits.message != "" || draft.edits.signature != "" || draft.edits.date != "" {
						messageLabel = T("Edit Message")
					}
					a.shareAction(messageLabel, iconLyrics, draft.onlinePublishing || draft.exporting, false).OnClick(func() { edit(-1) })
					iconButton(iconX, 20, palette.muted, T("Close Share Card")).Key("close-share").OnClick(func() {
						ensureSignal(&draft.open).Set(false)
					})
				})
				a.shareControls(draft)
				panelWidth := min(1040, width-48)
				// 左列宽度决定缩略图尺寸：面板内容宽去掉两列间距后平分。预览列有 16 的内边距，
				// 不算进去缩略图行就会比左列宽，第九张会画到预览舞台上。
				colW := (panelWidth - 48 - 24 - 32) / 2
				thumbW, thumbH := shareThumbSize(colW, a.sharePresentation(draft).square)
				// 三排设置、缩略图栏、试听和结果状态都要在主区之外预留空间。
				linesHeight := height - 296 - 49 - thumbH - 32
				if draft.status != "" {
					linesHeight -= 20
				}
				if draft.onlineMode == "clip" {
					if start, end, ok := draft.clipRange(); ok {
						ui.Column().Disabled(draft.onlinePublishing).Children(func() {
							a.shareClipControls(draft, start, end)
						})
						linesHeight -= 96
					}
				}
				ui.Row().Style(style.Height(max(128, min(470, linesHeight))), style.Gap(24), style.Align(style.Stretch)).Children(func() {
					ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(8)).Children(func() {
						ui.ScrollView().Key("share-lines").TrackScroll(scroll).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
							ui.Column().Style(style.Gap(6)).Children(func() {
								switch {
								case draft.loading:
									ui.Text(T("Loading lyrics…")).Style(style.TextColor(palette.muted))
								case draft.loadError != nil:
									ui.Text(T("Could not load lyrics")).Style(style.TextColor(palette.muted))
									actionButton(T("Retry Lyrics")).OnClick(func() {
										a.loadShareLyrics(draft)
									})
								case len(draft.lines) == 0:
									ui.Text(T("Share the song without lyrics")).Style(style.TextColor(palette.muted))
								default:
									for index, line := range a.shareLines(draft) {
										a.shareLyricRow(draft, index, line, edit)
									}
								}
							})
						})
						a.shareThumbRow(draft, colW, thumbW, thumbH)
					})
					ui.Column().Key("preview").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Align(style.Center), style.Justify(style.Center), style.Gap(10), style.Background(palette.hover), style.Radius(12), style.Padding(16)).Children(func() {
						switch {
						case draft.preview != nil:
							a.shareCardPreview(draft)
						case errors.Is(draft.renderError, sharecard.ErrCapacity):
							ui.Text(T("Too much text. Shorten your message or pick a different template.")).Style(style.FontSize(14), style.TextColor(palette.muted))
						case draft.renderError != nil:
							ui.Text(T("Could not create the card")).Style(style.TextColor(palette.muted))
							actionButton(T("Retry Preview")).OnClick(func() {
								a.requestShareRender()
							})
						default:
							ui.Text(T("Preparing preview…")).Style(style.TextColor(palette.muted))
						}
						if draft.coverError != nil {
							ui.Text(T("Cover unavailable; using a plain background")).Style(style.FontSize(11), style.TextColor(palette.muted))
							actionButton(T("Retry Cover")).OnClick(func() {
								a.loadShareCover(draft)
								a.requestShareRender()
							})
						}
						if !draft.cardOnline && sharecard.PageURL(draft.track.URL) == "" {
							ui.Text(T("No song link; QR code omitted")).Style(style.FontSize(11), style.TextColor(palette.muted))
						}
						if draft.cardOnline && a.onlineLinkMatchesDraft(draft) {
							ui.Text(T("QR code uses the online listening link")).Style(style.FontSize(11), style.TextColor(palette.muted))
						} else if draft.cardOnline && draft.onlineURL != "" {
							ui.Text(T("Online link is for a previous snapshot")).Style(style.FontSize(11), style.TextColor(palette.muted))
						}
						if draft.qrRectOK {
							ui.Text(T("Drag the QR code. Release to avoid text.")).Style(style.FontSize(11), style.TextColor(palette.muted))
							if draft.qr != nil {
								actionButton(T("Reset QR Position")).Disabled(draft.onlinePublishing || draft.exporting).OnClick(func() {
									draft.qr = nil
									// 换一个拖动节点，复位后从默认角落直接开始，不继承旧偏移。
									draft.qrDrag, draft.qrGeneration = ui.Point{}, draft.qrGeneration+1
									a.requestShareRender()
								})
							}
						}
					})
				})
				ui.Column().Style(style.Gap(6)).Children(func() {
					ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(palette.hairline))
					if draft.status != "" {
						ui.Text(draft.status).Style(style.FontSize(12), style.TextColor(palette.muted), style.SingleLine(true)).Tooltip(draft.status)
					}
					ui.Row().Style(style.Wrap(true), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
						ui.Row().Key("share-exports").Style(style.Gap(4)).Children(func() {
							imageDisabled := len(draft.png) == 0 || draft.exporting || draft.onlinePublishing
							a.shareDoneAction("share-copy-lyrics", T("Copy Lyrics"), nil, len(a.shareFragment(draft)) == 0, false).OnClick(func() {
								if a.copyShareLyrics(draft) {
									a.markDone("share-copy-lyrics")
								}
							})
							a.shareAction(T("Copy Image"), nil, imageDisabled, false).OnClick(func() {
								a.copyShareImage(draft)
							})
							a.shareAction(T("Save PNG"), nil, imageDisabled, false).OnClick(func() {
								a.saveShareImage(draft)
							})
						})
						ui.Row().Key("share-link-actions").Style(style.Gap(6)).Children(func() {
							linkDisabled := draft.onlinePublishing || draft.loading || draft.coverLoading || draft.exporting
							a.shareDoneAction("share-copy-title-link", T("Copy Title and Link"), iconCopy, linkDisabled, false).OnClick(func() {
								if a.copyOnlineShareTitleAndLink(draft) {
									a.markDone("share-copy-title-link")
								}
							})
							a.shareDoneAction("share-copy-link", T("Copy Listen Link"), iconCopy, linkDisabled, false).OnClick(func() {
								if a.copyOnlineShareLink(draft) {
									a.markDone("share-copy-link")
								}
							})
							a.shareAction(T("Create Listen Link"), iconLink, linkDisabled || draft.rendering, true).OnClick(func() {
								a.publishOnlineShare(draft)
							})
						})
					})
				})
			})

		})
	})
}

// 选句和图片编辑是并列按钮，编辑时不改变歌词选择、试听范围或在线链接。
func (a *app) shareLyricRow(draft *shareDraft, index int, line lyrics.Line, edit func(int)) {
	c, p := ui.Current(), a.pal
	selected := draft.selected[index]
	row := ui.Row().Key(index).Disabled(draft.onlinePublishing || draft.exporting).
		Style(style.Align(style.Center), style.Radius(10), style.Padding(0, 8, 0, 0))
	if selected {
		row.Style(style.Background(p.accent.Alpha(0.12)), style.BorderWidth(1), style.BorderColor(p.accent.Alpha(0.35)))
	}
	row.Children(func() {
		button := ui.ButtonBase().Label(Tf("Select lyric %d", index+1)).Checked(selected).
			Style(style.Grow(1), style.MinWidth(0), style.Direction(style.Vertical), style.Align(style.Start), style.Padding(12, 14), style.Gap(6), style.Radius(10))
		button.Children(func() {
			ui.Text(line.Text).Style(style.FontSize(16), style.FontWeight(500), style.TextColor(p.text))
			if line.Translation != "" {
				ui.Text(line.Translation).Style(style.FontSize(13), style.TextColor(p.muted))
			}
		})
		button.OnClick(func() {
			a.stopSharePreview(draft)
			draft.clipStart, draft.clipEnd, draft.clipHead = 0, 0, 0
			if c.Modifiers()&ui.Shift != 0 && draft.hasSelectionAnchor {
				for selected := min(draft.selectionAnchor, index); selected <= max(draft.selectionAnchor, index); selected++ {
					draft.selected[selected] = true
				}
			} else {
				draft.selected[index] = !draft.selected[index]
				draft.selectionAnchor, draft.hasSelectionAnchor = index, true
				if !draft.selected[index] && draft.edits.highlight == index+1 {
					draft.edits.highlight = 0
				}
			}
			draft.onlineRevision++
			a.requestShareRender()
		})
		if !selected || strings.TrimSpace(line.Text) == "" {
			return
		}
		highlighted := draft.edits.highlight == index+1
		icon, color := iconStar, p.muted
		if highlighted {
			icon, color = iconStarFill, p.accent
		}
		label := Tf("Highlight lyric %d", index+1)
		iconButton(icon, 16, color, label).Checked(highlighted).Tooltip(label).OnClick(func() {
			if highlighted {
				draft.edits.highlight = 0
			} else {
				draft.edits.highlight = index + 1
			}
			a.requestShareRender()
		})
		a.shareAction(T("Line Breaks"), nil, false, false).Label(Tf("Edit line breaks for lyric %d", index+1)).
			Style(style.Padding(0, 7), style.NoShrink(true)).OnClick(func() { edit(index) })
	})
}

// shareCardPreview 显示成品 PNG，并在二维码上盖一个可拖动的定位框。
// 图片按 Fit(Contain) 居中留白，必须用实际绘制矩形换算，窗口坐标不能当卡片像素。
func (a *app) shareCardPreview(draft *shareDraft) {
	bitmapW, bitmapH := draft.preview.Size()
	stage := ui.Column().Key("card-preview-stage").Style(style.Grow(1), style.Width(style.Fill), style.Overflow(style.Clip))
	stage.Children(func() {
		picture := ui.Image(draft.preview).Fit(ui.Contain).Style(style.Grow(1), style.Width(style.Fill)).Label(T("Card Preview"))
		if !draft.qrRectOK || draft.onlinePublishing || draft.exporting {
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

func (a *app) shareClipControls(draft *shareDraft, start, end time.Duration) {
	// 预览播放时头位每 50ms 前进，靠定时信号重建这一段，替代旧版整帧重绘。
	tick := ui.NewSignal(0)
	ui.Dynamic(func() {
		tick.Get()
		a.shareClipControlsView(draft, start, end, tick)
	})
}

func (a *app) shareClipControlsView(draft *shareDraft, start, end time.Duration, tick *ui.Signal[int]) {
	if draft.clipPreviewActive {
		if draft.clipPreview.Playing() {
			draft.clipHead = draft.clipPreview.Position()
			scheduleIn(tick, 50*time.Millisecond)
		} else {
			draft.clipPreviewActive, draft.clipHead = false, end
		}
	}
	duration := draft.track.Length()
	low, high := start.Seconds(), end.Seconds()
	head := min(max(draft.clipHead, start), end).Seconds()
	ui.Column().Key("clip-timeline").Style(style.Gap(4)).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(12)).Children(func() {
			ui.Textf("%s %s – %s", T("Clip Range:"), shareClipTime(start), shareClipTime(end)).Style(style.FontSize(12), style.TextColor(a.pal.muted))
			ui.Spacer()
			if draft.clipPreviewLoading {
				a.shareAction(T("Stop Preview"), nil, draft.onlinePublishing, false).OnClick(func() {
					a.stopSharePreview(draft)
				})
			} else if draft.clipPreview != nil {
				toggleLabel := T("Play Preview")
				if draft.clipPreviewActive && draft.clipPreview.Playing() {
					toggleLabel = T("Pause Preview")
				}
				toggleIcon := iconPlay
				if draft.clipPreviewActive && draft.clipPreview.Playing() {
					toggleIcon = iconPause
				}
				a.shareAction(toggleLabel, toggleIcon, draft.onlinePublishing, false).OnClick(func() {
					if draft.clipPreview.Playing() {
						draft.clipPreview.Pause()
						draft.clipPreviewActive = false
						draft.clipHead = draft.clipPreview.Position()
						return
					}
					a.playSharePreview(draft)
				})
				a.shareAction(T("Stop Preview"), nil, draft.onlinePublishing, false).OnClick(func() {
					draft.clipPreview.Pause()
					draft.clipPreviewActive = false
					draft.clipHead = start
					draft.clipPreview.Seek(start)
				})
			} else {
				a.shareAction(T("Preview Clip"), iconPlay, draft.onlinePublishing, false).OnClick(func() { a.previewShareClip(draft) })
			}
		})
		lo, hi := ui.NewSignal(low), ui.NewSignal(high)
		ui.RangeSlider(lo, hi, 0, duration.Seconds(), 0).Key("clip-range").
			Style(style.Width(style.Fill)).Label(T("Clip Range:")).OnChange(func() {
			newStart, newEnd := clipSliderTime(lo.Peek()), clipSliderTime(hi.Peek())
			// 两端相遇时仍给被拖动的一端留出可试听的区间。
			minLength := min(100*time.Millisecond, end-start)
			if newStart != start {
				newStart = min(newStart, newEnd-minLength)
			} else {
				newEnd = max(newEnd, newStart+minLength)
			}
			if newStart == start && newEnd == end {
				return
			}
			draft.clipStart, draft.clipEnd = newStart, newEnd
			if draft.clipHead < newStart || draft.clipHead >= newEnd {
				draft.clipHead = newStart
			}
			if draft.clipPreview != nil {
				draft.clipPreview.SetRange(newStart, newEnd, draft.clipHead)
			}
			draft.onlineRevision++
			if draft.cardOnline {
				a.requestShareRender()
			}
		})
		ui.Row().Style(style.Align(style.Center), style.Gap(12)).Children(func() {
			ui.Textf("%s %s / %s", T("Preview Playhead"), shareClipTime(secs(head)), shareClipTime(end)).
				Style(style.FontSize(12), style.TextColor(a.pal.muted))
			position := ui.NewSignal(head)
			glassSlider(position, start.Seconds(), end.Seconds()).Key("clip-playhead").Style(style.Grow(1)).Label(T("Preview Playhead")).
				OnChange(func() {
					draft.clipHead = clipSliderTime(position.Peek())
					if draft.clipPreview != nil {
						draft.clipPreview.Seek(draft.clipHead)
					}
				})
		})
	})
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

func (a *app) shareField(title, value string, disabled bool, checked *bool) ui.Element {
	palette := a.pal
	button := pressGlass(ui.ButtonBase(), 8).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(46), style.Padding(0, 10, 0, 10), style.Gap(6), style.Radius(8)).Label(title).Description(value).Disabled(disabled).FocusRingColor(palette.accent)
	shareButtonFace(button, style.Transparent, palette.hover, palette.press)
	button.Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			ui.Text(title).Style(style.FontSize(11), style.TextColor(palette.muted), style.SingleLine(true))
			ui.Text(value).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(palette.text), style.SingleLine(true))
		})
		if checked == nil {
			ui.Icon(iconDown).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(palette.muted))
			return
		}
		on := *checked
		fill, align := palette.press, style.Start
		if on {
			fill, align = palette.accent, style.End
		}
		ui.Row().Style(style.Width(24), style.Height(14), style.NoShrink(true), style.Padding(2), style.Justify(align), style.Align(style.Center), style.Radius(7), style.Background(fill)).
			Children(func() {
				ui.Box().Style(style.Width(10), style.Height(10)).Draw(func(p *ui.Painter, r ui.Rect) {
					face := palette.onAccent
					if controlGlass(p) {
						face = white.Alpha(0.62)
					}
					drawSwitchKnob(p, r, face)
				})
			})
	})
	if checked != nil {
		button.Role(ui.RoleSwitch).Checked(*checked)
	}
	return button
}

func (a *app) shareMenu(title, value string, disabled bool, build func(*ui.Menu)) ui.Element {
	return a.shareField(title, value, disabled, nil).PopoverMenuButton(build, ui.PopoverMenuButtonOptions{
		Panel: style.Of(style.Background(a.pal.bg), style.BorderWidth(1), style.BorderColor(a.pal.hairline), style.Radius(10)),
	})
}

func (a *app) shareControls(draft *shareDraft) {
	presentation := a.sharePresentation(draft)
	disabled := draft.onlinePublishing || draft.exporting
	ui.Column().Style(style.Padding(4), style.Gap(3), style.Radius(12), style.Background(a.pal.hover)).Children(func() {
		ui.Row().Style(style.Gap(4)).Children(func() {
			a.shareAudioControls(draft, disabled)
			a.shareLinkControls(draft, disabled)
		})
		ui.Box().Style(style.Height(1), style.Margin(0, 8, 0, 8), style.Background(a.pal.hairline))
		ui.Row().Style(style.Gap(4)).Children(func() { a.shareCardControls(draft, presentation, disabled) })
		ui.Row().Style(style.Gap(4)).Children(func() { a.shareAppearanceControls(draft, presentation, disabled) })
	})
}

func (a *app) shareAudioControls(draft *shareDraft, disabled bool) {
	_, _, clipAvailable := shareClipRange(draft.lines, draft.selected, draft.track.Length(), draft.timingReliable)
	modeLabel := T("Full Song")
	if draft.onlineMode == "clip" {
		modeLabel = T("Selected Clip")
	}
	mode := a.shareMenu(T("Listen Mode"), modeLabel, disabled, func(menu *ui.Menu) {
		menu.Item(T("Full Song")).Radio(draft.onlineMode == "full").OnClick(func() {
			a.stopSharePreview(draft)
			draft.onlineMode = "full"
			draft.onlineError = nil
			draft.onlineRevision++
			a.requestShareRender()
		})
		menu.Item(T("Selected Clip")).Radio(draft.onlineMode == "clip").
			Disabled(!clipAvailable || draft.onlinePublishing).OnClick(func() {
			draft.onlineMode = "clip"
			draft.onlineError = nil
			draft.onlineRevision++
			a.requestShareRender()
		})
	})
	if !clipAvailable {
		mode.Tooltip(T("Clip mode requires selected lyrics with reliable timing"))
	}
	qualityLabel := qualityLevels[1].label
	for _, quality := range qualityLevels {
		if quality.level == draft.onlineQuality {
			qualityLabel = quality.label
		}
	}
	a.shareMenu(T("Audio Quality"), T(qualityLabel), disabled, func(menu *ui.Menu) {
		for _, quality := range qualityLevels {
			menu.Item(T(quality.label)).Radio(draft.onlineQuality == quality.level).OnClick(func() {
				a.stopSharePreview(draft)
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

func (a *app) shareCardControls(draft *shareDraft, presentation *sharePresentation, disabled bool) {
	size := T("Portrait (3:4)")
	if presentation.square {
		size = T("Square (1:1)")
	}
	a.shareMenu(T("Card Size"), size, disabled, func(menu *ui.Menu) {
		menu.Item(T("Portrait (3:4)")).Radio(!presentation.square).OnClick(func() {
			presentation.square = false
			a.settings.CardSquare = false
			draft.onlineRevision++
			a.saveLyricChoices()
		})
		menu.Item(T("Square (1:1)")).Radio(presentation.square).OnClick(func() {
			presentation.square = true
			a.settings.CardSquare = true
			draft.onlineRevision++
			a.saveLyricChoices()
		})
	})
	// 开关也控制未选中的歌词列表，因此按整首歌判断是否有译文。
	available := hasTranslation(draft.lines)
	toggleTranslation := func() {
		presentation.hideTranslation = !presentation.hideTranslation
		a.settings.HideCardTranslation = presentation.hideTranslation
		draft.onlineRevision++
		a.saveLyricChoices()
	}
	showTranslation := available && !presentation.hideTranslation
	translationLabel := T("Off")
	if showTranslation {
		translationLabel = T("On")
	}
	if !available {
		translationLabel = T("No translation available")
	}
	translation := a.shareField(T("Translation"), translationLabel, !available || disabled, &showTranslation).
		Label(T("Show Translation"))
	if !available {
		translation.Tooltip(T("No translation available"))
	}
	translation.OnClick(func() {
		toggleTranslation()
	})
	scriptLabel := T("Follow Interface")
	for _, option := range lyricScripts {
		if a.settings.LyricsScript == option.id {
			scriptLabel = T(option.label)
		}
	}
	a.shareMenu(T("Lyrics Display"), scriptLabel, disabled, func(menu *ui.Menu) {
		menu.Item(T("Show Translation")).Checked(!presentation.hideTranslation).Disabled(!available).OnClick(func() {
			toggleTranslation()
		})
		menu.Separator()
		a.lyricScriptItems(menu, &draft.track, func() {
			presentation.lyrics = a.lyricOptions(&draft.track, presentation.hideTranslation)
			draft.onlineRevision++
			a.requestShareRender()
		})
	})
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
		a.shareMenu(T(option.title), T(label), disabled, func(menu *ui.Menu) {
			for _, item := range option.items {
				menu.Item(T(item.label)).Radio(current == item.id).OnClick(func() {
					option.store(item.id)
					draft.onlineRevision++
					a.saveLyricChoices()
				})
			}
		})
	}
}

// shareThumbRow 是左列底部的九张模板缩略图，和「卡片模板」下拉共用同一条切换路径。
func (a *app) shareThumbRow(draft *shareDraft, colW, w, h float32) {
	presentation := a.sharePresentation(draft)
	palette := a.pal
	disabled := draft.onlinePublishing || draft.exporting
	fontSize := float32(11)
	if w < 40 {
		fontSize = 10
	}
	// 左列太窄时整行改为横向滚动，不换行。
	container := ui.Box().Style(style.Width(style.Fill), style.Padding(0, 0, 2, 0))
	if colW < 300 {
		container.Style(style.Overflow(style.ScrollX))
	}
	container.Children(func() {
		row := ui.Row().Style(style.Gap(shareThumbGap), style.NoShrink(true))
		row.Children(func() {
			for _, template := range cardTemplates {
				selected := presentation.template == template.id
				// 窄窗口下四字名换短名；短名只在有译文时使用，英文界面仍显示全名。
				name := T(template.label)
				if w < 40 && template.short != "" && T(template.short) != template.short {
					name = T(template.short)
				}
				button := ui.ButtonBase().Style(style.Direction(style.Vertical), style.Align(style.Center), style.Width(w), style.Gap(4)).
					Disabled(disabled).Label(T(template.label)).FocusRingColor(palette.accent)
				button.Children(func() {
					frame := ui.Box().Style(style.Width(w), style.Height(h), style.Radius(4), style.Overflow(style.Clip), style.Background(palette.hover), style.BorderWidth(1), style.BorderColor(palette.hairline))
					if selected {
						// 2px 边框会把内圆角吃成 2px，选中时加大外圆角，让图角仍是 4px。
						frame.Style(style.BorderWidth(2), style.BorderColor(palette.accent), style.Radius(6))
					} else {
						frame.Style(style.BorderWidth(1), style.BorderColor(style.Transparent), style.Hover(style.BorderColor(palette.accent.Alpha(0.6))))
					}
					if bitmap := draft.thumbs[template.id]; bitmap != nil {
						frame.Children(func() { ui.Image(bitmap).Fit(ui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill)) })
					} else if draft.thumbCapacity[template.id] {
						// 放不下的模板用警示图标占位：一眼能看出没有图，按钮仍可点选。
						frame.Children(func() {
							ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
								ui.Icon(iconAlert).Style(style.Width(16), style.Height(16), style.TextColor(palette.muted))
							})
						})
					}
					nameColor := palette.muted
					if selected {
						nameColor = palette.text
					}
					ui.Text(name).Style(style.FontSize(fontSize), style.TextColor(nameColor), style.TextAlign(style.Center), style.MaxWidth(w+6), style.SingleLine(true)).TooltipTruncated()
				})
				if draft.thumbCapacity[template.id] {
					button.Tooltip(T("Too much text for this template"))
				}
				button.OnClick(func() { a.chooseCardTemplate(draft, presentation, template.id) })
			}
		})
	})
}
func (a *app) shareLinkControls(draft *shareDraft, disabled bool) {
	label := "Original Song Page"
	hint := "QR code links to the original song page"
	if draft.cardOnline {
		label = "Online Listening Link"
		hint = "Copying or saving reuses an active share or creates a listening link"
		if a.onlineLinkMatchesDraft(draft) {
			hint = "QR code uses the online listening link"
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

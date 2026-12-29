package app

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

var iconEditCard = strokeIcon(`<path d="M11 5H6a2 2 0 0 0-2 2v11a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2v-5"/><path d="M18.4 3.6a1.8 1.8 0 0 1 2.5 2.5L12.5 14.5l-3 .8.8-3z"/>`)

// 快捷制卡只截取点击时的播放内容，不覆盖正在编辑的寄语、剪辑和选句。
func (a *app) quickCardDraft(tr *music.Track, line *lyrics.Line, online bool) *shareDraft {
	if !sameTrack(tr, a.pl.Current()) || tr.PlaybackID != a.pl.Current().PlaybackID || a.quitting {
		return nil
	}
	lines, _ := a.pl.Lyrics()
	d := &shareDraft{
		open: ui.NewSignal(false), track: *tr, current: true, position: a.lyricPosition(),
		lines: slices.Clone(lines), selected: make(map[int]bool), cardOnline: online,
		onlineMode: "full", onlineQuality: a.settings.Quality,
	}
	index := initialShareLine(lines, d.position, true)
	if line != nil {
		index = slices.IndexFunc(a.displayedLyrics(tr, lines), func(l lyrics.Line) bool {
			return l.At == line.At && l.Text == line.Text
		})
		if index < 0 {
			return nil
		}
	}
	if index >= 0 {
		d.selected[index] = true
	}
	d.timingReliable = len(lines) > 0 && lines[len(lines)-1].At > 0
	return d
}

func (a *app) startQuickShare(tr *music.Track, line *lyrics.Line, online bool) {
	d := a.quickCardDraft(tr, line, online)
	if d == nil {
		return
	}
	_, loaded := a.pl.Lyrics()
	a.sharePresentation(d)
	delete(a.doneAt, "quick-card")
	delete(a.doneAt, "quick-link")
	a.quickShare = d
	// 刚切歌时播放器还没有歌词，仍按点击时的位置选句。
	if !loaded || a.pl.LyricsFailed() {
		a.loadShareLyrics(d)
	}
	a.loadShareCover(d)
	a.requestShareRenderFor(d)
}

func (a *app) lyricLineActions(row ui.Element, hot, paneMenuOpen *ui.Signal[bool], tr *music.Track, l lyrics.Line, index int) {
	online := strings.TrimSpace(a.settings.ShareServerURL) != ""
	card := T("Copy this lyric card")
	if online {
		card = T("Create a listening link for this line")
	}
	makeCard := func() { a.startQuickShare(tr, &l, online) }
	copyLine := func(value string) {
		if copyText(value) != nil {
			a.say(T("Could not copy lyrics"))
			return
		}
		a.markDone("copy-line")
	}
	menu := func(m *ui.Menu) {
		m.Item(card).Icon(menuIcon(iconCopyImage)).OnClick(makeCard)
		m.Item(T("Copy Lyrics")).Icon(menuIcon(iconCopy)).OnClick(func() { copyLine(l.Text) })
		if l.Translation != "" {
			m.Item(T("Copy with translation")).OnClick(func() { copyLine(l.Text + "\n" + l.Translation) })
		}
		m.Item(T("Copy with timestamp")).OnClick(func() { copyLine("[" + clock(l.At) + "] " + l.Text) })
		a.lineLoopMenu(m, tr, index)
	}
	row.ContextMenu(menu)
	// 鼠标移进弹层会离开歌词行；菜单关闭前不能卸载它依附的按钮。
	menuOpen := ui.NewSignal(false)
	ui.Show(func() bool { return menuOpen.Get() || hot.Get() || row.FocusWithin() }, func() {
		// 原文和译文共用一组操作。占用行间留白，长句不会为图标重新换行。
		tools := ui.Row().Key("lyric-actions").Style(s.Position(s.Absolute), s.Right(4), s.Top(-14), s.PaddingX(2),
			s.Align(s.Center), hintSurface(14))
		a.npDarkGlass(tools)
		tools.Children(func() {
			button := func(b ui.Element, label string) ui.Element {
				return b.Style(s.Width(29), s.Height(26), s.Radius(12), s.Hover(s.Background(white.Alpha(0.16)))).Tooltip(label)
			}
			ui.Dynamic(func() {
				ensureSignal(&a.book.rev).Get()
				a.pageRev.Get()
				lines, _ := a.pl.Lyrics()
				lib := a.trackLib(tr)
				if lib == nil || index >= len(lines) || lines[index].At != l.At || !sameTrack(tr, a.pl.Current()) || tr.Source != "" && lib.id != tr.Source {
					return
				}
				// 即使暂时隐藏了译文，也把未转换的原文、译文一起留下。
				raw := lines[index]
				if raw.At < 0 || tr.ID == "" || strings.TrimSpace(raw.Text) == "" {
					return
				}
				item := &savedLyric{Track: *tr, Listener: lib.listener(), At: raw.At, Text: raw.Text, Translation: raw.Translation}
				item.Track.Source = lib.id
				icon, label := iconHeart, T("Save this line")
				if a.book.find(item) >= 0 {
					icon, label = iconHeartFill, T("Unsave this line")
				}
				button(iconButton(icon, 14, white, label), label).OnClick(func() { a.toggleSavedLyric(item) })
			})
			button(a.doneIconButton("copy-line", iconCopy, 14, white, T("Copy Lyrics")), T("Copy Lyrics")).OnClick(func() { copyLine(l.Text) })
			preview := button(iconButton(iconCopyImage, 15, white, card), card).OnClick(makeCard)
			a.cardHint(preview, card, func() *shareDraft { return a.quickCardDraft(tr, &l, online) })
			more := button(iconButton(iconMore, 16, white, T("Lyric actions")), T("Lyric actions"))
			if a.glassOn(ui.Current()) {
				more.PopoverMenuButton(menu, ui.PopoverMenuButtonOptions{Open: menuOpen})
				ui.Watch(menuOpen.Get, func(open, _ bool) {
					if open {
						paneMenuOpen.Set(true)
						ui.OnCleanup(func() { paneMenuOpen.Set(false) })
					}
				})
			} else {
				more.Menu(menu)
			}
		})
	})
}

// 悬停只展示已渲染的成品，预览层不拦截鼠标，也不触发上传。
func (a *app) quickCardPreview(button ui.Element, d *shareDraft) {
	hoverTip(a, button, T("Copy lyric card"), func(panel ui.Element) {
		w, h := d.preview.Size()
		if w <= 0 || h <= 0 {
			return
		}
		// 窄窗给操作区留出空间，保持原画幅，二维码和正文都不裁边。
		size := ui.Current().Size().Peek()
		scale := min(min(218, size.Width*0.32)/float32(w), min(268, size.Height*0.38)/float32(h))
		a.previewPanel(panel)
		a.musicTint(panel, d.track.Album.ImageURL)
		panel.Style(s.Padding(6))
		ui.Image(d.preview).Fit(ui.Contain).Style(s.Width(float32(w)*scale), s.Height(float32(h)*scale), s.Radius(7)).Label(T("Card Preview"))
	})
}

func (a *app) quickShareButton(tr *music.Track, p palette, compact bool) {
	ui.Dynamic(func() {
		a.shareRev.Get()
		a.settingsRev.Get()
		a.tasksRev.Get()
		online := strings.TrimSpace(a.settings.ShareServerURL) != ""
		d := a.quickShare
		if d == nil || !sameTrack(&d.track, tr) || d.track.PlaybackID != tr.PlaybackID || d.cardOnline != online {
			d = nil
		}
		busy := d != nil && (d.loading || d.coverLoading || d.rendering || d.onlinePublishing || d.exporting)
		ready := online && d != nil && a.shareImageReady(d)
		failed := d != nil && !busy && (d.onlineError != nil || d.renderError != nil || d.status == T("Could not copy image"))
		label, icon := T("Copy lyric card"), iconCopyImage
		switch {
		case busy:
			label = T("Preparing card…")
			if task := d.backgroundTask; d.onlinePublishing && task != nil && task.progress != nil && *task.progress >= 0 {
				label = Tf("Uploading %d%%", min(100, int(*task.progress*100)))
			}
		case failed:
			label, icon = T("Retry"), iconRefresh
		case online && !ready:
			label, icon = T("Create Listen Link"), iconLink
		}
		run := func() {
			switch {
			case ready || failed && !online && a.shareImageReady(d):
				a.copyShareImage(d)
			case failed && d.renderError != nil:
				a.requestShareRenderFor(d)
			case failed:
				a.retryBackgroundShare(d)
			default:
				a.startQuickShare(tr, nil, online)
			}
		}
		hint := label
		if failed && d.status != "" {
			hint = d.status
		} else if busy && d.backgroundTask != nil {
			hint = d.backgroundTask.status
		} else if online && !ready && !busy {
			hint = T("Upload the full song to create a listening link")
		}
		ensureSignal(&a.doneRev).Get()
		shown := label
		if d != nil && !busy && !failed && ui.Current().Now().Sub(a.doneAt["quick-card"]) < doneTime {
			icon, shown = iconCheck, T("Copied")
		}
		if compact {
			b := barButton(iconButton(icon, 16, p.text, label)).Key("bar-share").Style(s.Width(26), s.NoShrink(true)).Disabled(busy).OnClick(run)
			if ready && !busy && !failed && d.preview != nil {
				a.quickCardPreview(b, d)
			} else {
				if busy || failed {
					b.Tooltip(hint)
				} else {
					a.templateHint(b, tr, hint)
				}
			}
			return
		}
		ink := a.readingInk()
		small := ui.Current().Size().Get().Width < 950 || ui.Current().Size().Get().Height < 660
		group := ui.Row().Key("quick-share").Style(s.Height(38), s.Radius(19), s.Align(s.Center), s.Background(ink.Alpha(0.09)), s.BorderWidth(1), s.BorderColor(ink.Alpha(0.12)))
		if a.glassOn(ui.Current()) {
			group.Material(forcedGlass{interactive: true, dark: p.dark})
		}
		group.Children(func() {
			button := func(title string) ui.Element {
				return pressGlass(ui.ButtonBase(), 18).Label(title).Style(s.Height(36), s.PaddingX(11), s.Radius(18), s.Gap(6), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(ink.Alpha(0.1))), s.TextColor(ink))
			}
			main := button(label).Key("make-card").Disabled(busy).OnClick(run)
			if !small {
				main.Style(s.MinWidth(125))
			}
			if ready && !busy && !failed && d.preview != nil {
				a.quickCardPreview(main, d)
			} else if busy || failed {
				main.Tooltip(hint)
			} else {
				a.templateHint(main, tr, hint)
			}
			if ready {
				main.Style(s.Background(p.accent), s.TextColor(p.onAccent), s.Hover(s.Background(pillHoverColor(p.accent))))
			}
			main.Children(func() {
				ui.Icon(icon).Style(s.Width(16), s.Height(16))
				if !small {
					ui.Text(shown).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
				}
			})
			if !ready {
				ui.Box().Style(s.Width(1), s.Height(16), s.Background(ink.Alpha(0.2)))
			}
			if ready {
				title := T("Copy Title and Link")
				button(title).Key("copy-link-text").Tooltip(title).Disabled(busy).OnClick(func() {
					a.copyOnlineShareTitleAndLink(d)
				}).Children(func() {
					glyph := iconLink
					if ui.Current().Now().Sub(a.doneAt["quick-link"]) < doneTime {
						glyph = iconCheck
					}
					ui.Icon(glyph).Style(s.Width(15), s.Height(15))
				})
			}
			if busy && d.onlinePublishing && d.backgroundTask != nil && d.backgroundTask.cancel != nil {
				button(T("Cancel")).Key("cancel-card").Tooltip(T("Cancel")).OnClick(d.backgroundTask.cancel).Children(func() {
					ui.Icon(iconX).Style(s.Width(15), s.Height(15))
				})
				return
			}
			edit := button(T("Edit lyric card")).Key("edit-card").Tooltip(T("Edit lyric card")).OnClick(func() {
				if d != nil && d.cardSnapshot != nil && d.backgroundTask != nil && !d.backgroundTask.removed && a.findShareDraft(*tr, nil) == nil {
					a.openBackgroundShare(d)
					return
				}
				a.openShare(*tr)
			}).Children(func() {
				ui.Icon(iconEditCard).Style(s.Width(15), s.Height(15))
				if !small && !ready && !busy {
					ui.Text(T("Edit")).Style(s.FontSize(13))
				}
			})
			a.templateHint(edit, tr, T("Edit lyric card"))
		})
	})
}

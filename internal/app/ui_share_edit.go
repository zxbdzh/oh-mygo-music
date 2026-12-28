package app

import (
	"maps"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/sharecard"
)

// 超限只提示，不截断输入。
const (
	shareMessageLimit   = 60
	shareSignatureLimit = 16
)

var iconStarFill = fillIcon(`<path d="m12 3 2.7 5.8 6.3.8-4.6 4.3 1.2 6.2L12 17l-5.6 3.1 1.2-6.2L3 9.6l6.3-.8z"/>`)

type shareInlineEdit struct {
	line            int // -1 是寄语，其他值为原始歌词行号。
	preview         *ui.Signal[*shareDraft]
	text, signature *ui.Signal[string]
	date            *ui.Signal[bool]
}

func (a *app) shareLyricsPanel(draft *shareDraft, sheet *shareSheet, edit *shareInlineEdit) {
	p := a.pal
	lines := a.shareLines(draft)
	disabled := sheet.locked(draft)
	begin := func(index int) {
		sheet.page = shareLyricsPage
		sheet.edit.Set(&shareInlineEdit{line: index, preview: ui.NewSignal[*shareDraft](nil)})
	}
	ui.Row().Style(s.Align(s.Center), s.Padding(8, 12), s.Gap(6)).Children(func() {
		ui.Text(Tf("%d lines selected", len(selectedIndexes(draft.selected)))).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
		ui.Spacer()
		available := hasTranslation(draft.lines)
		presentation := a.sharePresentation(draft)
		toggle := func() {
			presentation.hideTranslation = !presentation.hideTranslation
			a.settings.HideCardTranslation = presentation.hideTranslation
			draft.onlineRevision++
			a.saveLyricChoices()
		}
		ui.Text(T("Bilingual")).Style(s.FontSize(12), s.TextColor(p.muted))
		show := ui.NewSignal(available && !presentation.hideTranslation)
		sw := glassSwitch(show, "").Label(T("Show Translation")).Disabled(!available || disabled).OnChange(toggle)
		if !available {
			sw.Tooltip(T("No translation available"))
		}
		iconButton(iconSettings, 15, p.muted, T("Lyrics Display")).Disabled(disabled).Tooltip(T("Lyrics Display")).PopoverMenuButton(func(menu *ui.Menu) {
			menu.Item(T("Show Translation")).Checked(show.Peek()).Disabled(!available).OnClick(toggle)
			menu.Separator()
			a.lyricScriptItems(menu, &draft.track, func() {
				presentation.lyrics = a.lyricOptions(&draft.track, presentation.hideTranslation)
				// 简繁切换可能改变字面。同一行号也不能沿用不再匹配的手动断行。
				shown := a.shareLines(draft)
				for line, text := range draft.edits.breaks {
					if line < 0 || line >= len(shown) || !validShareBreaks(shown[line].Text, text) {
						delete(draft.edits.breaks, line)
					}
				}
				draft.onlineRevision++
				a.requestShareRender()
			})
		})
	})
	ui.ScrollView().Key("share-lines").TrackScroll(sheet.lines).Style(s.Grow(1), s.MinHeight(0), s.Basis(0), s.Padding(2, 9, 10, 9)).Children(func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			switch {
			case draft.loading:
				ui.Text(T("Loading lyrics…")).Style(s.TextColor(p.muted))
			case draft.loadError != nil:
				ui.Text(T("Could not load lyrics")).Style(s.TextColor(p.muted))
				actionButton(T("Retry Lyrics")).Disabled(disabled).OnClick(func() {
					a.loadShareLyrics(draft)
					a.requestShareRender()
				})
			case len(lines) == 0:
				ui.Text(T("Share the song without lyrics")).Style(s.TextColor(p.muted))
			default:
				for index, line := range lines {
					if strings.TrimSpace(line.Text) == "" {
						continue
					}
					if edit != nil && edit.line == index {
						a.shareInlineFields(draft, sheet, edit, line.Text)
					} else {
						a.shareLyricRow(draft, index, line, disabled, begin)
					}
				}
			}
		})
	})
	if edit != nil {
		if edit.line < 0 {
			a.shareInlineFields(draft, sheet, edit, "")
		}
		return
	}
	ui.Box().Style(s.Height(1), s.MarginX(16), s.Background(p.hairline))
	ui.Column().Style(s.Padding(8, 16, 14, 16), s.Gap(6)).Children(func() {
		e := draft.edits
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			label := T("Add Message")
			if e.message != "" || e.signature != "" || e.date != "" {
				label = T("Edit Message")
			}
			ui.Text(T("Image only")).Style(s.FontSize(12), s.TextColor(p.muted)).Tooltip(T("Only shown on the image, not in the listening link."))
			ui.Spacer()
			a.shareAction(label, nil, disabled || draft.loading || draft.coverLoading, false).Style(s.TextColor(p.accent)).OnClick(func() { begin(-1) })
		})
		if e.message != "" {
			ui.Text(e.message).Style(s.FontSize(14), s.MaxLines(2)).TooltipTruncated()
		}
		if byline := strings.TrimSpace(e.signature + "   " + e.date); byline != "" {
			ui.Text(byline).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).TooltipTruncated()
		}
	})
}

func (a *app) shareLyricRow(draft *shareDraft, index int, line lyrics.Line, disabled bool, edit func(int)) {
	c, p := ui.Current(), a.pal
	selected, highlighted := draft.selected[index], draft.edits.highlight == index+1
	row := ui.Row().Key(index).Disabled(disabled).Style(s.Align(s.Start), s.Radius(7), s.Padding(5, 4), s.Hover(s.Background(p.hover)))
	if selected {
		row.Style(s.Background(p.accent.Alpha(0.14)))
	}
	row.Children(func() {
		button := ui.ButtonBase().Label(Tf("Select lyric %d", index+1)).Checked(selected).
			Style(s.Grow(1), s.MinWidth(0), s.Gap(9), s.Align(s.Start), s.Justify(s.Start), s.Padding(7, 5), s.Radius(6))
		button.Children(func() {
			check := ui.Box().Style(s.MarginTop(2), s.Width(15), s.Height(15), s.NoShrink(true), s.Radius(4), s.Align(s.Center), s.Justify(s.Center))
			if selected {
				check.Style(s.Background(p.accent)).Children(func() {
					ui.Icon(iconCheck).Style(s.Width(11), s.Height(11), s.TextColor(p.onAccent))
				})
			} else {
				check.Style(s.BorderWidth(1), s.BorderColor(p.faint))
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
				text := ui.Text(line.Text).Style(s.FontSize(14), s.TextColor(p.text))
				if highlighted {
					text.Style(s.FontWeight(700))
				}
				if line.Translation != "" {
					ui.Text(line.Translation).Style(s.FontSize(12), s.TextColor(p.muted))
				}
			})
		})
		button.OnClick(func() {
			// 手调范围属于听歌片段，选句只改变卡面；没有手调时 clipRange 才按选句推算。
			if c.Modifiers()&ui.Shift != 0 && draft.hasSelectionAnchor {
				for i := min(draft.selectionAnchor, index); i <= max(draft.selectionAnchor, index); i++ {
					if strings.TrimSpace(draft.lines[i].Text) != "" {
						draft.selected[i] = true
					}
				}
			} else {
				draft.selected[index] = !selected
				draft.selectionAnchor, draft.hasSelectionAnchor = index, true
				if selected && highlighted {
					draft.edits.highlight = 0
				}
			}
			draft.onlineRevision++
			a.requestShareRender()
		})
		if !selected {
			return
		}
		icon, color := iconStar, p.muted
		if highlighted {
			icon, color = iconStarFill, p.accent
		}
		label := Tf("Highlight lyric %d", index+1)
		iconButton(icon, 15, color, label).Checked(highlighted).Tooltip(label).OnClick(func() {
			if highlighted {
				draft.edits.highlight = 0
			} else {
				draft.edits.highlight = index + 1
			}
			draft.onlineRevision++
			a.requestShareRender()
		})
		a.shareAction(T("Line Breaks"), nil, disabled || draft.coverLoading, false).Label(Tf("Edit line breaks for lyric %d", index+1)).
			Style(s.PaddingX(5), s.NoShrink(true), s.TextColor(p.accent)).OnClick(func() { edit(index) })
	})
}

// 只允许原文中的字素边界：行首尾和空行无法无损表示成严格递增的公开断点。
func validShareBreaks(lyric, text string) bool {
	original := strings.ReplaceAll(lyric, "\n", "")
	if strings.ReplaceAll(text, "\n", "") != original {
		return false
	}
	if !strings.Contains(text, "\n") {
		return true
	}
	var positions []int
	at := 0
	for _, r := range text {
		if r == '\n' {
			positions = append(positions, at)
		} else {
			at++
		}
	}
	restored, ok := applyShareBreaks(original, positions)
	return ok && restored == text
}

type shareEditValues struct {
	text, signature string
	date            bool
}

func (a *app) shareInlineFields(draft *shareDraft, sheet *shareSheet, edit *shareInlineEdit, lyric string) {
	p := a.pal
	line := edit.line
	initial := shareEditValues{text: draft.edits.message, signature: draft.edits.signature, date: draft.edits.date != ""}
	if line >= 0 {
		initial = shareEditValues{text: draft.edits.breaks[line]}
		if !validShareBreaks(lyric, initial.text) {
			initial.text = lyric
		}
	}
	if edit.text == nil {
		edit.text, edit.signature, edit.date = ui.NewSignal(initial.text), ui.NewSignal(initial.signature), ui.NewSignal(initial.date)
	}
	text, signature, date := edit.text, edit.signature, edit.date
	values := func() shareEditValues {
		return shareEditValues{strings.ReplaceAll(text.Get(), "\r", ""), signature.Get(), date.Get()}
	}
	valid := func(v shareEditValues) bool {
		if line >= 0 {
			return validShareBreaks(lyric, v.text)
		}
		return utf8.RuneCountInString(v.text) <= shareMessageLimit && utf8.RuneCountInString(v.signature) <= shareSignatureLimit
	}
	apply := func(v shareEditValues) shareEdits {
		e := draft.edits
		if line < 0 {
			e.message, e.signature, e.date = strings.TrimSpace(v.text), strings.TrimSpace(v.signature), ""
			if v.date {
				e.date = time.Now().Format("2006.01.02")
			}
			return e
		}
		// 临时预览和取消都不能写入已采用的断行表。
		e.breaks = maps.Clone(e.breaks)
		if v.text == lyric {
			delete(e.breaks, line)
		} else {
			if e.breaks == nil {
				e.breaks = make(map[int]string)
			}
			e.breaks[line] = v.text
		}
		return e
	}
	ui.Watch(values, func(v, _ shareEditValues) {
		if v == initial || !valid(v) {
			edit.preview.Set(nil)
			return
		}
		// 只为停下来的输入出一张大图，既不填缩略图，也不改变公开快照或任务。
		alive := true
		cancel := ui.Current().After(180*time.Millisecond, func() {
			trial := &shareDraft{track: draft.track, cover: draft.cover, lines: draft.lines, selected: draft.selected,
				presentation: draft.presentation, qr: draft.qr, edits: apply(v)}
			card := a.shareImageCard(trial)
			if line < 0 || !draft.cardOnline {
				card.URL = a.shareCardURL(draft)
			}
			go func() {
				data, _, err := sharecard.RenderWithQR(card)
				var bitmap *ui.Bitmap
				if err == nil {
					bitmap, err = ui.DecodeBitmap(data)
				}
				a.post(func() {
					if alive && sheet.edit.Peek() == edit {
						edit.preview.Set(&shareDraft{preview: bitmap, renderError: err, presentation: draft.presentation})
					}
				})
			}()
		})
		ui.OnCleanup(func() { alive = false; cancel() })
	})
	box := ui.Column().Key("share-inline").Style(s.Gap(8), s.Padding(12), s.Radius(8), s.Background(p.accent.Alpha(0.14)), s.NoShrink(true))
	box.Children(func() {
		var input, byline ui.Element
		var focusByline bool
		if line < 0 {
			ui.Text(T("Only shown on the image, not in the listening link.")).Style(s.FontSize(12), s.TextColor(p.muted))
			input = ui.TextArea(text).Placeholder(T("Message")).Key("share-edit-message").Label(T("Message")).Style(s.FontSize(14), s.Height(72))
			byline = ui.TextInput(signature).Placeholder(T("Signature")).Key("share-edit-signature").Label(T("Signature")).Style(s.FontSize(14))
			byline.OnFocus(func(focused bool) {
				if focused {
					focusByline = true
				}
			})
			glassSwitch(date, T("Show Today's Date")).Key("share-edit-date")
		} else {
			ui.Text(T("Edit Line Breaks")).Style(s.FontSize(14), s.FontWeight(700))
			input = ui.TextArea(text).Key("share-edit-text").Label(T("Line Breaks")).Style(s.FontSize(15), s.Height(82))
		}
		input.OnFocus(func(focused bool) {
			if focused {
				focusByline = false
			}
		}).AutoFocus()
		ui.Watch(sheet.zoom.Get, func(zoom, was bool) {
			if !zoom && was {
				if focusByline {
					byline.AutoFocus()
				} else {
					input.AutoFocus()
				}
			}
		})
		ui.Dynamic(func() {
			if !valid(values()) {
				hint := T("Only line breaks may change. Restore the original words to apply.")
				if line < 0 {
					hint = Tf("Use up to %d characters for the message and %d for the signature.", shareMessageLimit, shareSignatureLimit)
				}
				ui.Text(hint).Style(s.FontSize(12), s.TextColor(p.text))
			} else if line >= 0 {
				ui.Text(T("Press Enter to split the line. Keep the words unchanged.")).Style(s.FontSize(12), s.TextColor(p.muted))
			}
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
			reset := T("Reset")
			if line < 0 {
				reset = T("Clear")
			}
			a.shareAction(reset, nil, false, false).Key("share-edit-clear").OnClick(func() {
				text.Set(lyric)
				signature.Set("")
				date.Set(false)
			})
			ui.Spacer()
			a.shareAction(T("Cancel"), nil, false, false).OnClick(func() { sheet.edit.Set(nil) })
			blocked := func() bool {
				a.shareRev.Get()
				return draft.onlinePublishing || draft.exporting || draft.inShareTrial() || !valid(values())
			}
			a.shareAction(T("Apply"), nil, false, true).Disabled(blocked).OnClick(func() {
				if blocked() {
					return
				}
				next := apply(values())
				if line >= 0 && next.breaks[line] != draft.edits.breaks[line] {
					draft.onlineRevision++
				}
				draft.edits = next
				sheet.edit.Set(nil)
				a.requestShareRender()
			})
		})
	})
	if line >= 0 {
		ui.Watch(ui.Current().Size().Get, func(_, _ ui.Size) {
			box.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center})
		})
	}
}

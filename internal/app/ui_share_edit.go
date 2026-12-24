package app

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 寄语和落款的字数上限；超限只提示并禁止提交，不截断输入。
const (
	shareMessageLimit   = 60
	shareSignatureLimit = 16
)

// 在分享面板内挂一次，等编辑框打开才取临时值。后台缩略图刷新不应重置正在输入的内容。
func (a *app) shareEditDialog(draft *shareDraft) func(int) {
	open := ui.NewSignal(false)
	var line int // -1 编辑寄语，其他值为原始歌词行号（从零开始）
	a.dialog(open, func(backdrop, panel ui.Element) {
		p := a.pal
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.36)))
		panel.Style(style.Width(380), style.Padding(20, 24), style.Radius(16), style.Gap(12),
			style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline))
		actions := func(reset string, clear func(), valid func() bool, apply func()) {
			canApply := func() bool {
				return !draft.onlinePublishing && !draft.exporting && valid()
			}
			ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				actionButton(reset).Key("share-edit-clear").OnClick(clear)
				ui.Box().Style(style.Grow(1))
				a.shareAction(T("Cancel"), nil, false, false).OnClick(func() { open.Set(false) })
				ui.Dynamic(func() {
					a.shareRev.Get()
					a.shareAction(T("Apply"), nil, !canApply(), true).OnClick(func() {
						if canApply() {
							apply()
							open.Set(false)
							a.requestShareRender()
						}
					})
				})
			})
		}
		if line < 0 {
			message := ui.NewSignal(draft.edits.message)
			signature := ui.NewSignal(draft.edits.signature)
			showDate := ui.NewSignal(draft.edits.date != "")
			ui.Text(T("Card Message")).Style(style.FontSize(19), style.FontWeight(700))
			ui.Text(T("Only shown on the image, not in the listening link.")).Style(style.FontSize(12), style.TextColor(p.muted))
			ui.TextArea(message).Placeholder(T("Message")).Key("share-edit-message").Label(T("Message")).Style(style.FontSize(14), style.Height(90))
			ui.TextInput(signature).Placeholder(T("Signature")).Key("share-edit-signature").Label(T("Signature")).Style(style.FontSize(14))
			glassSwitch(showDate, T("Show Today's Date")).Key("share-edit-date")
			valid := func() bool {
				return utf8.RuneCountInString(message.Get()) <= shareMessageLimit && utf8.RuneCountInString(signature.Get()) <= shareSignatureLimit
			}
			ui.Dynamic(func() {
				if !valid() {
					ui.Text(Tf("Use up to %d characters for the message and %d for the signature.", shareMessageLimit, shareSignatureLimit)).Style(style.FontSize(12), style.TextColor(p.text))
				}
			})
			actions(T("Clear"), func() {
				message.Set("")
				signature.Set("")
				showDate.Set(false)
			}, valid, func() {
				draft.edits.message = strings.TrimSpace(message.Peek())
				draft.edits.signature = strings.TrimSpace(signature.Peek())
				draft.edits.date = ""
				if showDate.Peek() {
					draft.edits.date = time.Now().Format("2006.01.02")
				}
			})
			return
		}

		lyric := a.shareLines(draft)[line].Text
		sameWords := func(value string) bool {
			return strings.ReplaceAll(value, "\n", "") == strings.ReplaceAll(lyric, "\n", "")
		}
		value := draft.edits.breaks[line]
		if value == "" || !sameWords(value) {
			value = lyric
		}
		input := ui.NewSignal(value)
		valid := func() bool { return sameWords(strings.ReplaceAll(input.Get(), "\r", "")) }
		ui.Text(T("Edit Line Breaks")).Style(style.FontSize(19), style.FontWeight(700))
		ui.Text(T("Press Enter to split this line on the image.")).Style(style.FontSize(12), style.TextColor(p.muted))
		ui.TextArea(input).Key("share-edit-text").Label(T("Line Breaks")).Style(style.FontSize(16), style.Height(124))
		ui.Dynamic(func() {
			if !valid() {
				ui.Text(T("Only line breaks may change. Restore the original words to apply.")).Style(style.FontSize(12), style.TextColor(p.text))
			}
		})
		actions(T("Reset"), func() { input.Set(lyric) }, valid, func() {
			value := strings.ReplaceAll(input.Peek(), "\r", "")
			if value == lyric {
				delete(draft.edits.breaks, line)
				return
			}
			if draft.edits.breaks == nil {
				draft.edits.breaks = map[int]string{}
			}
			draft.edits.breaks[line] = value
		})
	})
	return func(index int) {
		line = index
		open.Set(true)
	}
}

package app

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 切栏、缩窗不创建请求。摘录是本次发送前的独立选择，不复用卡面的选句授权。
func (a *app) shareAIPanel(d *shareDraft, width float32) {
	if d.advisor == nil {
		d.advisor = &cardAdvisor{idea: ui.NewSignal("")}
	}
	s := d.advisor
	muted := func(str string) {
		ui.Text(str).Style(style.FontSize(12), style.TextColor(a.pal.muted), style.MaxWidth(width))
	}
	disabled := d.onlinePublishing || d.exporting || d.clipEditor != nil
	if s.request != nil {
		muted(T("Checking suggestions against this card…"))
		a.shareAction(T("Cancel"), nil, false, false).Key("card-ai-stop").OnClick(func() { s.cancel(); s.request, s.cancel = nil, nil; a.shareChanged(d) })
		return
	}
	if s.notice != "" {
		muted(s.notice)
	}
	if s.choice != nil {
		p := s.choice
		muted(p.Reason)
		part := func(label string, active *bool) {
			value := ui.NewSignal(*active)
			glassCheckbox(value, label).Key(label).OnChange(func() { *active = value.Peek(); a.previewCardIdea(d) })
		}
		part(T("Card layout"), &s.parts.layout)
		if len(p.Lines) > 0 {
			part(T("Suggested lines"), &s.parts.lines)
			var ids []string
			for _, i := range p.Lines {
				ids = append(ids, fmt.Sprint(i+1))
			}
			muted(strings.Join(ids, " · "))
		}
		if p.Highlight != nil {
			part(Tf("Emphasize line %d", *p.Highlight+1), &s.parts.focus)
		}
		if len(p.Breaks) > 0 {
			part(T("Line Breaks"), &s.parts.breaks)
		}
		if p.Message != "" {
			part(T("Replace message"), &s.parts.message)
			muted(p.Message)
		}
		if s.trial != nil && s.trial.renderError != nil {
			muted(s.trial.status)
			if s.trial.status == "" {
				muted(T("Too much text for this template"))
			}
		}
		// 按住时只刷新预览；重建整个面板会卸载按下的按钮，收不到松手事件。
		a.shareAction(T("Hold for original"), nil, false, false).Key("card-ai-compare").OnPress(ensureSignal(&s.compare).Set)
		ui.Row().Style(style.Gap(6)).Children(func() {
			a.shareAction(T("Apply"), nil, disabled || s.trial == nil || s.trial.preview == nil || s.parts == (cardParts{}), true).Key("card-ai-apply").OnClick(func() { a.applyCardIdea(d, false) })
			a.shareAction(T("Cancel"), nil, false, false).Key("card-ai-discard").OnClick(func() { s.choice, s.trial, s.compare = nil, nil, nil; a.shareChanged(d) })
		})
		return
	}
	if s.undo != nil {
		a.shareAction(T("Undo suggestion"), nil, disabled, false).OnClick(func() { a.applyCardIdea(d, true) })
	}
	for i := range s.options {
		p := &s.options[i]
		name := p.Template
		for _, tpl := range cardTemplates {
			if tpl.id == name {
				name = T(tpl.label)
				break
			}
		}
		b := ui.ButtonBase().Key("card-idea-"+p.Template).Label(Tf("Try %s", name)).Disabled(disabled).Style(style.Align(style.Center), style.Gap(10), style.Padding(6), style.Radius(8), style.Justify(style.Start), style.Hover(style.Background(a.pal.hover)))
		b.Children(func() {
			h := float32(80)
			if a.sharePresentation(d).square {
				h = 60
			}
			ui.Image(p.thumb).Fit(ui.Contain).Style(style.Width(60), style.Height(h), style.Radius(4))
			ui.Column().Style(style.MinWidth(0), style.Grow(1), style.Gap(3)).Children(func() {
				ui.Text(name).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true)).TooltipTruncated()
				ui.Text(p.Reason).Style(style.FontSize(12), style.TextColor(a.pal.muted), style.MaxWidth(max(width-98, 90)))
			})
		})
		b.OnClick(func() { s.choice = p; s.parts = cardParts{layout: true}; a.previewCardIdea(d) })
	}
	muted(T("Sends song title, artist, card size, line lengths, templates and your idea. No lyrics unless selected below."))
	ui.TextArea(s.idea).Placeholder(T("Your idea (optional)")).Key("card-idea").Label(T("Card idea")).Style(style.Height(62), style.FontSize(13))
	if len(d.lines) > 0 {
		withLines := ui.NewSignal(s.excerpt != nil)
		glassCheckbox(withLines, T("Suggest lines from an excerpt")).Key("card-excerpt").OnChange(func() {
			s.excerpt = nil
			if withLines.Peek() {
				s.excerpt = map[int]bool{}
			}
			s.notice = ""
			a.shareChanged(d)
		})
	}
	label := T("Suggest layouts")
	invalid := false
	if s.excerpt != nil {
		lines := a.shareLines(d)
		ui.ScrollView().Key("card-excerpt-lines").Style(style.Height(116)).Children(func() {
			ui.Column().Style(style.Gap(7)).Children(func() {
				for i := range lines {
					text, _ := d.cardExcerpt(lines, i)
					if text == "" {
						continue
					}
					active := ui.NewSignal(s.excerpt[i])
					label := fmt.Sprintf("%d · %s", i+1, text)
					glassCheckbox(active, "").Label(label).Key(fmt.Sprint(i)).Children(func() { ui.Text(label).Style(style.FontSize(13), style.MaxWidth(max(90, width-50))) }).OnChange(func() {
						if active.Peek() {
							s.excerpt[i] = true
						} else {
							delete(s.excerpt, i)
						}
						s.notice = ""
						a.shareChanged(d)
					})
				}
			})
		})
		count := 0
		for i := range s.excerpt {
			if text, _ := d.cardExcerpt(lines, i); text != "" {
				count += utf8.RuneCountInString(text)
			} else {
				invalid = true
			}
		}
		muted(Tf("%d/8 lines · %d/300 characters", len(s.excerpt), count))
		invalid = invalid || len(s.excerpt) == 0 || len(s.excerpt) > 8 || count > 300
		label = T("Send these lines once")
	}
	a.shareAction(label, nil, disabled || invalid || d.loading || d.coverLoading, true).Key("card-ai-request").OnClick(func() { a.requestCardIdeas(d) })
}

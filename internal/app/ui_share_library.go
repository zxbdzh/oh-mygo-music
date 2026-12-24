package app

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type cardTemplate struct{ id, label string }

// 前九项也是精选首屏和首批缩略图的调度顺序。冒号仅用于本地标识，不作为公开模板名。
var cardTemplates = []cardTemplate{
	{"", N("Minimal")}, {"cinema", N("Cinematic")}, {"vinyl", N("Vinyl")},
	{"polaroid", N("Polaroid")}, {"ticket", N("Ticket")}, {"poster", N("Poster")},
	{"note", N("Note Card")}, {"cassette", N("Cassette")}, {"story", N("Story")},
	{"swiss", N("Swiss")}, {"magazine", N("Magazine")}, {"cd", N("CD Sleeve")},
	{"receipt", N("Receipt")}, {"journal", N("Journal")}, {"walkman", N("Walkman")},
	{"tiles", N("Tiles")}, {"retro", N("Retro Chat")}, {"chat", N("Chat Bubbles")},
	{"cyber", N("Cyber")}, {"ink", N("Ink Wash")}, {"book", N("Threadbound Book")},
	{"bamboo", N("Bamboo Slips")}, {"dunhuang", N("Dunhuang")},
	{"note:sticker", N("Sticker")}, {"retro:pixel", N("Pixel Chat")},
	{"chat:mint", N("Mint Chat")}, {"chat:night", N("Night Chat")},
	{"chat:pop", N("Pop Chat")}, {"chat:mono", N("Mono Chat")},
}

var shareCategories = []struct {
	label string
	ids   []string
}{
	{N("Featured"), nil},
	{N("Classic"), []string{"", "swiss", "magazine", "poster"}},
	{N("Keepsakes"), []string{"vinyl", "cd", "polaroid", "ticket", "receipt", "cassette"}},
	{N("Paper Goods"), []string{"journal", "note"}},
	{N("Retro"), []string{"walkman", "tiles", "retro"}},
	{N("Dialogues"), []string{"chat"}},
	{N("Atmosphere"), []string{"cinema", "cyber", "story"}},
	{N("Chinese Art"), []string{"ink", "book", "bamboo", "dunhuang"}},
}

func shareTemplateName(id string) string {
	for _, item := range cardTemplates {
		if item.id == id {
			return T(item.label)
		}
	}
	return id
}

func shareCategoryIDs(category int) []string {
	ids := slices.Clone(shareCategories[category].ids)
	if category == 0 {
		for _, item := range cardTemplates[:9] {
			ids = append(ids, item.id)
		}
	}
	// 先排每个入口的首图，再补同一入口的其它款；不把变体挤进九宫格。
	for _, item := range cardTemplates {
		if base, _, variant := strings.Cut(item.id, ":"); variant && slices.Contains(ids, base) {
			ids = append(ids, item.id)
		}
	}
	return ids
}

// 只有实际排过且成功出图才算放得下。默认款超限也不能把同入口可用的变体藏掉。
func shareTemplateChoices(draft *shareDraft, base string, fitsOnly bool) []string {
	var choices []string
	for _, item := range cardTemplates {
		if id, _, _ := strings.Cut(item.id, ":"); id != base {
			continue
		}
		if fitsOnly && (draft.thumbs[item.id] == nil || draft.thumbCapacity[item.id]) {
			continue
		}
		choices = append(choices, item.id)
	}
	return choices
}

func (a *app) shareLibrary(draft *shareDraft, sheet *shareSheet, disabled bool) {
	p, presentation := a.pal, a.sharePresentation(draft)
	current := presentation.template
	category := sheet.category
	ui.Row().Style(s.Align(s.Center), s.Padding(6, 14, 10, 12), s.Gap(6)).Children(func() {
		a.shareAction(T(shareCategories[category].label), iconDown, disabled, false).Label(T("Category")).
			Style(s.PaddingX(5)).PopoverMenuButton(func(menu *ui.Menu) {
			for index, group := range shareCategories {
				menu.Item(T(group.label)).Radio(category == index).OnClick(func() {
					sheet.category = index
					sheet.grid.ScrollTo(0, 0)
					a.prioritizeShareThumbs(draft, shareCategoryIDs(index))
					bump(a.shareRev)
				})
			}
		})
		ui.Spacer()
		fits := ui.NewSignal(sheet.fitsOnly)
		glassSwitch(fits, "").Label(T("Only show fits")).Disabled(disabled).OnChange(func() {
			sheet.fitsOnly = fits.Peek()
			sheet.grid.ScrollTo(0, 0)
			a.prioritizeShareThumbs(draft, shareCategoryIDs(category))
			bump(a.shareRev)
		})
		ui.Text(T("Only show fits")).Style(s.FontSize(12), s.TextColor(p.muted))
	})
	ui.ScrollView().Key("share-templates").TrackScroll(sheet.grid).Style(s.Grow(1), s.MinHeight(0), s.Basis(0), s.Padding(2, 14, 8, 14)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.Gap(10), s.Align(s.Start)).Children(func() {
			shown, pending := 0, false
			for _, base := range shareCategoryIDs(category) {
				if draft.thumbs[base] == nil && !draft.thumbCapacity[base] {
					pending = true
				}
				if strings.Contains(base, ":") {
					continue
				}
				choices := shareTemplateChoices(draft, base, sheet.fitsOnly)
				if len(choices) == 0 {
					continue
				}
				id := choices[0]
				if slices.Contains(choices, current) {
					id = current
				}
				shown++
				a.shareTemplateTile(draft, presentation, base, id, disabled)
			}
			if shown == 0 {
				hint := T("No fits here. Try another size, change the text or turn off the filter.")
				if pending {
					hint = T("Checking which designs fit…")
				}
				ui.Text(hint).Style(s.Width(s.Fill), s.FontSize(13), s.TextColor(p.muted))
			}
		})
	})
	base, _, _ := strings.Cut(current, ":")
	ui.Box().Style(s.Height(1), s.MarginX(16), s.Background(p.hairline))
	ui.Row().Style(s.Align(s.Center), s.Padding(10, 14), s.Gap(6)).Children(func() {
		ui.Text(shareTemplateName(base)).Style(s.Grow(1), s.MinWidth(0), s.FontSize(14), s.FontWeight(600), s.SingleLine(true)).TooltipTruncated()
		if len(shareTemplateChoices(draft, base, false)) < 2 {
			return
		}
		choices := shareTemplateChoices(draft, base, sheet.fitsOnly)
		name := func(id string) string {
			if id == base {
				if base == "note" {
					return T("Grid Paper")
				}
				return T("Default")
			}
			return shareTemplateName(id)
		}
		a.shareMenu(T("Variant"), name(current), disabled || len(choices) == 0, func(menu *ui.Menu) {
			for _, id := range choices {
				menu.Item(name(id)).Radio(current == id).OnClick(func() { a.chooseCardTemplate(draft, presentation, id) })
			}
		}).Style(s.Width(148))
	})
}

func (a *app) shareTemplateTile(draft *shareDraft, presentation *sharePresentation, base, id string, disabled bool) {
	const width = 90
	height := float32(120)
	if presentation.square {
		height = width
	}
	p := a.pal
	selected := presentation.template == id
	button := ui.ButtonBase().Key("template-"+base).Label(shareTemplateName(base)).Description(shareTemplateName(id)).Checked(selected).
		Disabled(disabled).FocusRingColor(p.accent).Style(s.Direction(s.Vertical), s.Width(width), s.Gap(5), s.Align(s.Center), s.Radius(6))
	button.Children(func() {
		ink := p.muted
		frame := ui.Box().Style(s.Width(width), s.Height(height), s.Align(s.Center), s.Justify(s.Center), s.Radius(6),
			s.Overflow(s.Clip), s.Background(p.hover), s.BorderWidth(2), s.BorderColor(s.Transparent), s.Hover(s.BorderColor(p.accent.Alpha(0.6))))
		if selected {
			ink = p.accent
			frame.Style(s.BorderColor(p.accent))
		}
		frame.Children(func() {
			if draft.thumbCapacity[id] {
				ui.Icon(iconAlert).Style(s.Width(18), s.Height(18), s.TextColor(p.muted))
			} else if bitmap := draft.thumbs[id]; bitmap != nil {
				ui.Image(bitmap).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
			}
		})
		ui.Text(shareTemplateName(base)).Style(s.FontSize(12), s.TextColor(ink), s.SingleLine(true), s.MaxWidth(width)).TooltipTruncated()
	})
	if draft.thumbCapacity[id] {
		button.Tooltip(T("Too much text for this template"))
	}
	button.OnClick(func() { a.chooseCardTemplate(draft, presentation, id) })
}

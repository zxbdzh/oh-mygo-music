package app

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/go-text/typesetting/segmenter"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

type stageLyricCache struct {
	lyricDisplayCache
	language string
	textLang string
}

var stageLanguages = []struct{ id, label string }{
	{"", N("Bilingual")},
	{"original", N("Original Lyrics")},
	{"translation", N("Translated Lyrics")},
}

func (a *app) stageLyrics(track *music.Track, source []lyrics.Line) []lyrics.Line {
	return a.stageLyricsWith(track, source, a.settings.StageLanguage)
}

// stageLyricsWith 按给定语言整理歌词，导出实例用自己的语言而不改全局设置。
func (a *app) stageLyricsWith(track *music.Track, source []lyrics.Line, language string) []lyrics.Line {
	if len(source) == 0 {
		a.stageDisplay = stageLyricCache{}
		a.stageLayouts = stageLayoutCache{}
		a.fumePage = fumePage{}
		return source
	}
	// 字形转换仍共用全局选择，但律动语言不能被普通歌词的翻译开关过滤。
	options := a.lyricOptions(track, false)
	cache := &a.stageDisplay
	key, lang := a.lyricKey(track), language
	if cache.source != &source[0] || cache.count != len(source) || cache.key != key || cache.options != options || cache.language != lang {
		shown := lyrics.Display(source, options)
		for index := range shown {
			line := &shown[index]
			switch lang {
			case "original":
				line.Translation = ""
				line.Romanization = ""
			case "translation":
				if strings.TrimSpace(line.Translation) != "" {
					line.Text = line.Translation
					// 译文无逐字时间，只按原行区间生成显示动效，不能套用日文原词的逐字时间。
					line.Words = lyrics.SpreadWords(line.Text, line.At, line.End)
					line.WordsSource = false
				}
				line.Translation = ""
				line.Romanization = ""
				line.BackgroundVocals = nil
			}
			// 来源可能把假名和组合音标拆成两个时间点。显示单元合并完整字素，保留原首尾时间。
			if joins := stageJoinedWords(line.Words); joins != nil {
				line.Words = joins
			}
		}
		*cache = stageLyricCache{
			lyricDisplayCache: lyricDisplayCache{source: &source[0], count: len(source), key: key, options: options, shown: shown},
			language:          lang,
			textLang:          lyrics.Lang(shown),
		}
	}
	return cache.shown
}

func stageJoinedWords(words []lyrics.Word) []lyrics.Word {
	if len(words) < 2 {
		return nil
	}
	var text strings.Builder
	for _, w := range words {
		text.WriteString(w.Text)
	}
	var seg segmenter.Segmenter
	if seg.InitWithString(text.String()) != nil {
		return nil
	}
	it := seg.GraphemeIterator()
	end, offset := 0, 0
	var out []lyrics.Word
	for i, w := range words {
		for end < offset && it.Next() {
			g := it.Grapheme()
			end = g.OffsetInBytes + g.LengthInBytes
		}
		if end > offset {
			if out == nil {
				out = append(make([]lyrics.Word, 0, len(words)), words[:i]...)
			}
			prev := &out[len(out)-1]
			prev.Text += w.Text
			prev.End = max(prev.End, w.End)
		} else if out != nil {
			out = append(out, w)
		}
		offset += len(w.Text)
	}
	return out
}

// stageExportButton 在舞台控件里直接按当前画面导出，不用再回列表找歌。
func (a *app) stageExportButton() {
	b := a.npStageGlassControl(ui.ButtonBase().Key("stage-export").Style(s.Padding(6, 10), s.Gap(4), s.Align(s.Center)).
		FocusRing(false).Label(T("Export Stage Video Now")).Tooltip(T("Export Stage Video Now")))
	fg := a.npStageControlText(b)
	b.Children(func() {
		// TODO(mygo 1.0): .TextColor(b.AnimateColor("fg", fg, ui.Animation{Duration: 120 * time.Millisecond})) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): animations keyed on an element are gone: ui.AnimateColorTo(func() style.Color { … }, a) or ui.NewAnimatedColor, made once (see docs/ui/migration.md#animation)
		ui.Icon(iconDownload).Style(s.Width(15), s.Height(15), s.TextColor(b.AnimateColor("fg", fg, ui.Animation{Duration: 120 * time.Millisecond})))
	})
	b.OnClick(func() {
		a.exportStageVideoNow()
	})
}

func (a *app) stageLanguageButton() {
	selected, label := "", stageLanguages[0].label
	for _, option := range stageLanguages {
		if option.id == a.settings.StageLanguage {
			selected, label = option.id, option.label
		}
	}
	button := a.npStageGlassControl(ui.ButtonBase().Key("stage-language").Style(s.Padding(6, 12), s.Gap(4), s.Align(s.Center)).
		FocusRing(false).Label(T("Stage Language")).Tooltip(T("Stage Language")))
	foreground := a.npStageControlText(button)
	button.Children(func() {
		// TODO(mygo 1.0): .TextColor(button.AnimateColor("fg", foreground, ui.Animation{Duration: 120 * time.Millisecond})) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): animations keyed on an element are gone: ui.AnimateColorTo(func() style.Color { … }, a) or ui.NewAnimatedColor, made once (see docs/ui/migration.md#animation)
		ui.Text(T(label)).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(button.AnimateColor("fg", foreground, ui.Animation{Duration: 120 * time.Millisecond})))
		// TODO(mygo 1.0): .TextColor(button.AnimateColor("fg", foreground, ui.Animation{Duration: 120 * time.Millisecond})) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconDown).Style(s.Width(12), s.Height(12), s.TextColor(button.AnimateColor("fg", foreground, ui.Animation{Duration: 120 * time.Millisecond})))
	})
	a.stageControlMenu(button, func(menu *ui.Menu) {
		for _, option := range stageLanguages {
			item := menu.Item(T(option.label)).Radio(selected == option.id)
			if option.id == "translation" {
				item.Subtitle(T("Use original lyrics when a translation is missing"))
			}
			if item.Chosen() && a.settings.StageLanguage != option.id {
				a.settings.StageLanguage = option.id
				if err := a.settings.save(); err != nil {
					a.toast = T("Could not save display preferences")
				}
			}
		}
	})
}

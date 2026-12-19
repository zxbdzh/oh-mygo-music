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
	return a.stageLyricsWith(track, source, a.stageLookFor(track).Language)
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
func (a *app) stageExportButton(pick func()) {
	hot := ui.NewSignal(false)
	b := a.npStageGlassControl(ui.ButtonBase().Key("stage-export").Style(s.Padding(0, 9), s.Gap(4), s.Align(s.Center)).
		FocusRing(false).Label(T("Export Stage Video Now")).Tooltip(T("Export Stage Video Now"))).OnHover(hot.Set)
	fg := ui.AnimateColorTo(func() s.Color { return a.npStageControlText(hot) }, ui.Animation{Duration: 120 * time.Millisecond})
	b.Children(func() {
		ui.Icon(iconDownload).Style(s.Width(15), s.Height(15), s.TextColor(fg.Get))
	})
	b.OnClick(func() {
		if pick != nil {
			pick()
		}
		a.exportStageVideoNow()
	})
}

func (a *app) stageLanguageButton(narrow bool) {
	hot := ui.NewSignal(false)
	button := a.npStageGlassControl(ui.ButtonBase().Key("stage-language").Style(s.Padding(0, 6), s.Shrink(1), s.Justify(s.Center), s.Gap(3), s.Align(s.Center)).
		FocusRing(false).Label(T("Stage Language")).Tooltip(T("Stage Language"))).OnHover(hot.Set)
	foreground := ui.AnimateColorTo(func() s.Color { return a.npStageControlText(hot) }, ui.Animation{Duration: 120 * time.Millisecond})
	button.Children(func() {
		if narrow {
			button.Style(s.MinWidth(32))
			ui.Icon(iconGlobe).Style(s.Width(16), s.Height(16), s.TextColor(foreground.Get))
			return
		}
		button.Style(s.MinWidth(64))
		ui.Text(func() string {
			a.stageTrialRev.Get()
			return stageVideoLanguageLabel(a.stageLookFor(a.pl.Current()).Language)
		}).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.FontSize(13), s.FontWeight(600), s.TextColor(foreground.Get))
		ui.Icon(iconDown).Style(s.Width(12), s.Height(12), s.TextColor(foreground.Get))
	})
	a.stageControlMenu(button, func(menu *ui.Menu) {
		song := a.stageSong(a.pl.Current())
		selected := a.stageLookFor(a.pl.Current()).Language
		for _, option := range stageLanguages {
			item := menu.Item(T(option.label)).Radio(selected == option.id)
			if option.id == "translation" {
				item.Subtitle(T("Use original lyrics when a translation is missing"))
			}
			item.OnClick(func() {
				if selected == option.id || song != a.stageSong(a.pl.Current()) {
					return
				}
				if a.tryingStage(song) {
					a.stageTrial.look.Language = option.id
					a.changeStageTrial()
				} else if entry := a.songStagePalette(song); entry.Language != nil {
					entry.Language = &option.id
					if err := a.storeStagePalette(song, entry); err != nil {
						a.toast = T("Could not save display preferences")
					}
				} else {
					a.settings.StageLanguage = option.id
					a.saveStageDisplay()
				}
			})
		}
	})
}

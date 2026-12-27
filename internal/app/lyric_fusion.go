package app

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

func lyricTextKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// 两组歌词已按时间排序。逐句只匹配一次，避免重复的副歌串到另一段。
func alignLyricLines(base, donor []lyrics.Line) map[int]int {
	keys := make([]string, len(donor))
	for i, line := range donor {
		keys[i] = lyricTextKey(line.Text)
	}
	const tolerance = 1200 * time.Millisecond
	pairs := make(map[int]int)
	start := 0
	for i, line := range base {
		key := lyricTextKey(line.Text)
		if key == "" || lyrics.IsCredit(line.Text) {
			continue
		}
		for start < len(donor) && donor[start].At < line.At-tolerance {
			start++
		}
		best, gap := -1, tolerance+1
		for j := start; j < len(donor) && donor[j].At <= line.At+tolerance; j++ {
			if delta := (donor[j].At - line.At).Abs(); keys[j] == key && delta < gap {
				best, gap = j, delta
			}
		}
		if best >= 0 {
			pairs[i] = best
			start = best + 1
		}
	}
	return pairs
}

func matchingLines(duration time.Duration, source *music.Lyrics) []lyrics.Line {
	lines := lyrics.FromSource(source)
	for _, line := range lines {
		if line.At < 0 || duration > 0 && (line.At >= duration || line.EndSource && line.End > duration+2*time.Second) {
			return nil
		}
	}
	return lines
}

func fuseLyrics(duration time.Duration, original []lyrics.Line, amll, extra *music.Lyrics, baseName, extraName string) *music.Lyrics {
	primaryName := "AMLL"
	primary, supplement := matchingLines(duration, amll), matchingLines(duration, extra)
	base := original
	changed := false
	if len(base) == 0 {
		if len(primary) == 0 {
			if len(supplement) == 0 {
				return nil
			}
			copy := *extra
			copy.Provider, copy.TranslationProvider = extraName, ""
			return &copy
		}
		base, primary, changed = primary, nil, true
		baseName = primaryName
	}
	// 只有大部分原文和时间都一致才换主时间轴；零星重合的句子不能证明是同一录音。
	pairs := alignLyricLines(base, primary)
	words, previous := 0, 0
	for _, line := range base {
		if line.WordsSource {
			previous++
		}
	}
	for _, j := range pairs {
		if primary[j].WordsSource {
			words++
		}
	}
	if words > 0 && words >= previous && len(pairs)*3 >= max(len(base), len(primary))*2 {
		base, primary, changed = primary, base, true
		baseName, primaryName = primaryName, baseName
	}
	result := &music.Lyrics{Provider: baseName, Lines: make([]music.LyricLine, len(base))}
	var translations []string
	if hasTranslation(base) {
		translations = append(translations, baseName)
	}
	for i, line := range base {
		out := &result.Lines[i]
		*out = music.LyricLine{Start: line.At.Milliseconds(), Text: line.Text, Translation: line.Translation, Romanization: line.Romanization,
			AgentID: line.AgentID, IsChorus: line.IsChorus, SongPart: line.SongPart, BackgroundVocals: line.BackgroundVocals}
		// FromSource 会估算缺失的结束和分词。不能把估算值重新标成真实逐字时间。
		if line.EndSource {
			out.End = line.End.Milliseconds()
		}
		if line.WordsSource {
			for _, word := range line.Words {
				out.Words = append(out.Words, music.LyricWord{Text: word.Text, Start: word.Start.Milliseconds(), End: word.End.Milliseconds()})
			}
		}
	}
	for n, donor := range [][]lyrics.Line{primary, supplement} {
		name := [2]string{primaryName, extraName}[n]
		for i, j := range alignLyricLines(base, donor) {
			line, from := &result.Lines[i], donor[j]
			if line.Translation == "" && from.Translation != "" {
				line.Translation, changed = from.Translation, true
				if !slices.Contains(translations, name) {
					translations = append(translations, name)
				}
			}
			if line.Romanization == "" && from.Romanization != "" {
				line.Romanization, changed = from.Romanization, true
			}
		}
	}
	if !changed {
		return nil
	}
	result.TranslationProvider = strings.Join(translations, " + ")
	return result
}

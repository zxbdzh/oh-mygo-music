package player

import (
	"math"
	"strings"
	"time"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 预读只属于这一轮候选。若结果晚于交接，复用原请求，手动切歌或重载后丢弃旧结果。
func (p *Player) prefetchTransitionLyrics(prep *transitionPreparation, src music.Source) {
	gen := p.gen
	p.requestLyrics(src, prep.track, func(r *lyricResult) {
		if p.transitionNext == prep {
			prep.lyrics = r
		} else if prep.lyricsRevision != 0 {
			p.publishLyrics(gen, prep.playback, prep.lyricsRevision, prep.track, r)
		}
	})
}

// 只使用音源提供的演唱时间，忽略署名及解析器为显示补出的六秒句长。
func sungBoundary(lines []lyrics.Line, first bool) (time.Duration, bool) {
	for i := range lines {
		if !first {
			i = len(lines) - 1 - i
		}
		line := lines[i]
		text := strings.TrimSpace(line.Text)
		if text == "" || lyrics.IsCredit(text) || lyrics.IsInstrumentalVersion(text) {
			continue
		}
		if line.WordsSource && len(line.Words) > 0 {
			word := line.Words[0]
			if !first {
				word = line.Words[len(line.Words)-1]
			}
			if word.Start >= 0 && word.End > word.Start {
				if first {
					return word.Start, true
				}
				return word.End, true
			}
		}
		if first {
			return line.At, line.AtSource && line.At >= 0
		}
		return line.End, line.EndSource && line.End > line.At
	}
	return 0, false
}

func (p *Player) lyricSwitchFrame(event transitionEvent, prep *transitionPreparation) int64 {
	if prep.lyrics == nil || p.lyricsErr != nil || prep.lyrics.err != nil {
		return event.frame
	}
	last, okA := sungBoundary(p.lyrics, false)
	first, okB := sungBoundary(prep.lyrics.lines, true)
	if !okA || !okB {
		return event.frame
	}
	if p.LyricOffset != nil {
		last += p.LyricOffset(p.track)
		first += p.LyricOffset(&prep.track)
	}
	// 两路共享 48 kHz 内容时间，设备倍率已由 Position 折算。首帧仍是新曲进度的原点。
	frames := func(t time.Duration) int64 { return int64(math.Round(t.Seconds() * 48000)) }
	end := frames(last-p.transitionOffset) - p.transition.sourceFrameOf(p.transitionID, event.frame-p.transitionStart)
	start := frames(first-silenceTrimOffset(prep.stream)-300*time.Millisecond) - p.transition.sourceFrameOf(event.id, 0)
	// 等功率曲线在中点等响，尽量在首句前 300ms 切换，但先让上一句唱完。
	delay := max(end, min(event.overlap/2, start))
	return event.frame + min(max(delay, 0), event.overlap)
}

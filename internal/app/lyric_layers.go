package app

import (
	"maps"
	"time"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

const (
	originalLayer = iota
	romanLayer
	translationLayer
)

// 零值沿用旧版字号、透明度和顺序；已有的两个全局开关仍供其他视图使用。
type lyricLayers struct {
	Order  [3]int
	Hidden [3]bool
	Scale  [3]int
	Alpha  [3]int
}

func (v lyricLayers) normalized() lyricLayers {
	var seen [3]bool
	for _, k := range v.Order {
		if k < 0 || k >= 3 || seen[k] {
			v.Order = [3]int{0, 1, 2}
			break
		}
		seen[k] = true
	}
	for k := range 3 {
		if v.Scale[k] == 0 {
			v.Scale[k] = 100
		}
		if v.Alpha[k] == 0 {
			v.Alpha[k] = [3]int{100, 70, 70}[k]
		}
		v.Scale[k] = min(150, max(70, v.Scale[k]))
		v.Alpha[k] = min(100, max(20, v.Alpha[k]))
	}
	if v.Hidden == [3]bool{true, true, true} {
		v.Hidden[0] = false
	}
	return v
}

func (a *app) playbackLayers(tr *music.Track) (lyricLayers, bool) {
	if tr != nil && tr.ID != "" {
		if v, ok := a.settings.SongLyricLayers[a.lyricKey(tr)]; ok {
			return v.normalized(), true
		}
	}
	v := a.settings.PlaybackLayers
	v.Hidden[romanLayer], v.Hidden[translationLayer] = a.settings.HideRomanization, a.settings.HidePlaybackTranslation
	return v.normalized(), false
}

func (a *app) saveLayers(tr *music.Track, v lyricLayers, song, reset bool) {
	if tr != a.pl.Current() {
		return
	}
	next := a.settings
	v = v.normalized()
	if song {
		if tr == nil || tr.ID == "" {
			return
		}
		next.SongLyricLayers = maps.Clone(next.SongLyricLayers)
		if reset {
			delete(next.SongLyricLayers, a.lyricKey(tr))
		} else {
			if next.SongLyricLayers == nil {
				next.SongLyricLayers = make(map[string]lyricLayers)
			}
			next.SongLyricLayers[a.lyricKey(tr)] = v
		}
	} else {
		next.PlaybackLayers = v
		next.HideRomanization, next.HidePlaybackTranslation = v.Hidden[romanLayer], v.Hidden[translationLayer]
	}
	if err := next.save(); err != nil {
		a.say(T("Could not save display preferences"))
		return
	}
	a.settings = next
	a.lyricAt = -2
	bump(a.ps.lyricsRev)
	a.redraw()
}

// 只认可两个明确的独唱声部；缺标记、多人群唱和单人歌都沿用居中。
func duetAgents(lines []lyrics.Line) (left, right string) {
	for _, l := range lines {
		if l.IsChorus || l.AgentID == "" || lyrics.IsCredit(l.Text) {
			continue
		}
		switch l.AgentID {
		case left, right:
			continue
		}
		if left == "" {
			left = l.AgentID
		} else if right == "" {
			right = l.AgentID
		} else {
			return "", ""
		}
	}
	if right == "" {
		return "", ""
	}
	return left, right
}

func vocalLine(v music.LyricVocal) lyrics.Line {
	l := lyrics.Line{Text: v.Text, At: time.Duration(v.Start) * time.Millisecond, End: time.Duration(v.End) * time.Millisecond}
	for _, w := range v.Words {
		if w.End <= w.Start {
			continue
		}
		l.Words = append(l.Words, lyrics.Word{Text: w.Text, Start: time.Duration(w.Start) * time.Millisecond, End: time.Duration(w.End) * time.Millisecond})
		if v.Text == "" {
			l.Text += w.Text
		}
	}
	if len(l.Words) > 0 && l.End <= l.At {
		l.At, l.End = l.Words[0].Start, l.Words[len(l.Words)-1].End
	}
	return l
}

// 主句换行不一定是和声的起止点。只为最近的声部边界预约一次重算。
func nextVocalBoundary(lines []lyrics.Line, pos time.Duration) time.Duration {
	var wait time.Duration
	consider := func(t time.Duration) {
		if t > pos && (wait == 0 || t-pos < wait) {
			wait = t - pos
		}
	}
	for i, l := range lines {
		if l.EndSource && i+1 < len(lines) && l.End > lines[i+1].At {
			consider(l.End)
		}
		for _, v := range l.BackgroundVocals {
			start, end := v.Start, v.End
			if end <= start && len(v.Words) > 0 {
				start, end = v.Words[0].Start, v.Words[len(v.Words)-1].End
			}
			consider(time.Duration(start) * time.Millisecond)
			consider(time.Duration(end) * time.Millisecond)
		}
	}
	return wait
}

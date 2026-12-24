package app

import (
	"strings"
	"time"
)

func (t *clipTimeline) fixed(seconds int) {
	length := time.Duration(seconds) * time.Second
	if length > t.duration {
		t.warn(Tf("Track shorter than %d s", seconds))
		return
	}
	start := max(0, min(t.head, t.duration-length))
	if t.setRange(start, start+length) {
		t.fit()
	}
}

func (t *clipTimeline) fade(out bool) {
	if !t.fadeSupported {
		t.warn(T("Fades unavailable for this output"))
		return
	}
	before := t.edit()
	v := &t.fadeInMs
	if out {
		v = &t.fadeOutMs
	}
	if *v > 0 {
		*v = 0
	} else {
		if (t.end - t.start).Milliseconds() < int64(t.fadeInMs+t.fadeOutMs+250) {
			t.warn(T("Clip too short for these fades"))
			return
		}
		*v = 250
	}
	t.stop()
	t.problem = ""
	t.remember(before)
	t.changed()
}

func (t *clipTimeline) waveTime(bin int) time.Duration {
	return time.Duration(float64(t.duration) * float64(bin) / float64(len(t.wave)))
}

// 波形只有原曲等宽峰值，没有节拍时钟；仅标注明显的局部重音，不外推等间距节拍。
func (t *clipTimeline) toggleBeats() {
	if t.beats != nil {
		t.beats = nil
		t.redraw()
		return
	}
	var mean float32
	for _, v := range t.wave {
		mean += v
	}
	mean /= float32(max(1, len(t.wave)))
	for i := 1; i+1 < len(t.wave); i++ {
		v := t.wave[i]
		if v <= mean || v <= t.wave[i-1] || v < t.wave[i+1] {
			continue
		}
		at := t.waveTime(i)
		if len(t.beats) == 0 || at-t.beats[len(t.beats)-1] >= 220*time.Millisecond {
			t.beats = append(t.beats, at)
		}
	}
	if len(t.beats) == 0 {
		t.warn(T("No clear beats in this waveform"))
		return
	}
	t.warn("")
}

type clipCandidate struct {
	start, end time.Duration
	wave       *float32
}

// 只认来源标注的副歌或连续重复的两行，以真实峰值筛掉无声段，保留原行时间。
func (t *clipTimeline) chorus() (start, end time.Duration) {
	seen := make(map[[2]string]bool)
	var best float64
	for i, l := range t.lines {
		from, to, ok := t.lineTime(i)
		if !ok {
			continue
		}
		if l.IsChorus {
			if i > 0 && t.lines[i-1].IsChorus {
				continue
			}
			for j := i + 1; j < len(t.lines) && t.lines[j].IsChorus; j++ {
				if _, until, valid := t.lineTime(j); valid {
					to = max(to, until)
				}
			}
		} else {
			_, until, valid := t.lineTime(i + 1)
			if !valid {
				continue
			}
			pair := [2]string{strings.TrimSpace(l.Text), strings.TrimSpace(t.lines[i+1].Text)}
			if !seen[pair] {
				seen[pair] = true
				continue
			}
			to = max(to, until)
		}
		lo, hi := t.waveBin(from), t.waveBin(to)
		var energy float64
		for _, v := range t.wave[lo:hi] {
			energy += float64(v)
		}
		if hi > lo && energy/float64(hi-lo) > best {
			best = energy / float64(hi-lo)
			start, end = max(0, from-t.lead), min(t.duration, to+t.tail)
		}
	}
	return
}

// 从原切点附近一秒内找更安静的谷底；没有更好的位置就不移动这一端。
func (t *clipTimeline) valley(at time.Duration) time.Duration {
	best, level := at, t.wave[min(len(t.wave)-1, t.waveBin(at))]
	for i := 1; i+1 < len(t.wave); i++ {
		v := t.wave[i]
		if v >= level || v > t.wave[i-1] || v > t.wave[i+1] {
			continue
		}
		pos := t.waveTime(i).Round(time.Millisecond)
		if (pos - at).Abs() <= time.Second {
			best, level = pos, v
		}
	}
	return best
}

func (t *clipTimeline) suggest(chorus bool) {
	t.candidate = nil
	if len(t.wave) >= 3 && t.hasWave() && t.invalid(t.start, t.end) == "" {
		var start, end time.Duration
		if chorus {
			start, end = t.chorus()
		} else {
			start, end = t.valley(t.start), t.valley(t.end)
		}
		if (start != t.start || end != t.end) && t.invalid(start, end) == "" {
			t.candidate = &clipCandidate{start, end, &t.wave[0]}
			t.warn("")
			return
		}
	}
	t.warn(T("No suggestion · keep editing manually"))
}

func (t *clipTimeline) acceptSuggestion() {
	c := t.candidate
	t.candidate = nil
	if c == nil || !t.hasWave() || &t.wave[0] != c.wave {
		t.warn(T("No suggestion · keep editing manually"))
		return
	}
	if t.setRange(c.start, c.end) {
		t.fit()
	}
}

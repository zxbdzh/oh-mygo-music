package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
)

// 每次进入剪辑、每个录音版本各持有一份；宿主只在 onDone 时回填草稿。
type clipTimeline struct {
	duration, start, end, head              time.Duration
	lines                                   []lyrics.Line
	reliable, video, manual, expanded, loop bool
	lead, tail                              time.Duration
	fadeInMs, fadeOutMs                     int
	wave                                    []float32
	overview, detail                        clipWaveColumns
	loading, playing                        bool
	waveError, playError                    string
	onSeek                                  func(time.Duration)
	onPlay                                  func(from, to time.Duration)
	onStop                                  func()
	onRetryWave, onCancel, onDone, onFollow func()
	onCover, onChange                       func()
	coverAt                                 time.Duration
	coverSet, fadeSupported                 bool

	rev          *ui.Signal[int]
	help         *ui.Signal[bool]
	scroll       *ui.ScrollState
	step         int
	frames       [3]clipFrameStep
	anchor       int // 原始行号加一，零为尚未定位。
	unsnapped    bool
	viewAt, span time.Duration
	drag         *clipDrag
	past, future []clipEdit
	problem      string
	beats        []time.Duration
	candidate    *clipCandidate
}

// 外部加载和试听进度只调用 redraw，不能借重建整个面板刷新，否则拖动会丢失捕获。
func (t *clipTimeline) redraw() { bump(t.rev) }

func (t *clipTimeline) changed() {
	t.redraw()
	if t.onChange != nil {
		t.onChange()
	}
}

type clipEdit struct {
	start, end, lead, tail time.Duration
	manual, coverSet       bool
	coverAt                time.Duration
	fadeInMs, fadeOutMs    int
}

func (t *clipTimeline) edit() clipEdit {
	return clipEdit{t.start, t.end, t.lead, t.tail, t.manual, t.coverSet, t.coverAt, t.fadeInMs, t.fadeOutMs}
}

func (t *clipTimeline) remember(before clipEdit) {
	if before != t.edit() {
		t.past = append(t.past, before)
		t.future, t.candidate = nil, nil
	}
}

func (t *clipTimeline) restore(v clipEdit) {
	coverChanged := t.coverAt != v.coverAt || t.coverSet != v.coverSet
	t.stop()
	t.start, t.end, t.lead, t.tail = v.start, v.end, v.lead, v.tail
	t.manual, t.coverSet, t.coverAt = v.manual, v.coverSet, v.coverAt
	t.fadeInMs, t.fadeOutMs = v.fadeInMs, v.fadeOutMs
	t.problem, t.candidate = "", nil
	if coverChanged && t.onCover != nil {
		t.onCover()
	}
}

func (t *clipTimeline) history(redo bool) {
	from, to := &t.past, &t.future
	if redo {
		from, to = to, from
	}
	if t.drag != nil || len(*from) == 0 {
		return
	}
	n := len(*from) - 1
	*to = append(*to, t.edit())
	t.restore((*from)[n])
	*from = (*from)[:n]
	t.changed()
}

func (t *clipTimeline) minimum() time.Duration {
	limit := 100 * time.Millisecond
	if t.video {
		limit = time.Second
	}
	return min(limit, t.duration)
}

func (t *clipTimeline) invalid(start, end time.Duration) string {
	switch {
	case t.duration <= 0:
		return T("Track duration unknown")
	case start < 0 || end < 0 || start > t.duration || end > t.duration:
		return T("Time outside the track")
	case start >= end:
		return T("Start must be before end")
	case end-start < t.minimum():
		return Tf("Minimum clip: %s", t.minimum().String())
	}
	return ""
}

func (t *clipTimeline) warn(problem string) {
	t.problem = problem
	t.redraw()
}

func (t *clipTimeline) setRange(start, end time.Duration) bool {
	if reason := t.invalid(start, end); reason != "" {
		t.warn(reason)
		return false
	}
	before := t.edit()
	t.stop()
	t.start, t.end, t.manual, t.problem = start, end, true, ""
	// 手势预览不占历史；松手才保存按下前的值。
	if t.drag == nil {
		t.remember(before)
	}
	t.changed()
	return true
}

func (t *clipTimeline) setEdge(right bool, at time.Duration) bool {
	if right {
		return t.setRange(t.start, at)
	}
	return t.setRange(at, t.end)
}

func (t *clipTimeline) edge(right bool) time.Duration {
	if right {
		return t.end
	}
	return t.start
}

// 时间框只接受分:秒.毫秒，不能把非法秒数进位或把过大的输入转成溢出的 Duration。
func (t *clipTimeline) enterTime(right bool, value string) bool {
	m, rest, ok := strings.Cut(strings.TrimSpace(value), ":")
	s, ms, dot := strings.Cut(rest, ".")
	minutes, errM := strconv.ParseUint(m, 10, 32)
	seconds, errS := strconv.ParseUint(s, 10, 8)
	millis, errMS := strconv.ParseUint(ms, 10, 16)
	if !ok || !dot || len(s) != 2 || len(ms) != 3 || errM != nil || errS != nil || errMS != nil || seconds >= 60 {
		t.warn(T("Use mm:ss.mmm, seconds 00–59"))
		return false
	}
	at := (minutes*60+seconds)*1000 + millis
	if t.duration < 0 || at > uint64(t.duration.Milliseconds()) {
		t.warn(T("Time outside the track"))
		return false
	}
	return t.setEdge(right, time.Duration(at)*time.Millisecond)
}

// 逐帧从同一原点按总帧数换算，三种控件分开计数，避免 30 次 33ms 只走 990ms。
type clipFrameStep struct {
	origin, last time.Duration
	count        int
}

func (t *clipTimeline) stepped(which int, at time.Duration, n int) time.Duration {
	if t.video && t.step == 3 {
		f := &t.frames[which]
		if f.last != at {
			*f = clipFrameStep{origin: at}
		}
		f.count += n
		f.last = f.origin + time.Duration(f.count)*time.Second/stageVideoFPS
		return f.last
	}
	return at + time.Duration(n)*[...]time.Duration{10 * time.Millisecond, 100 * time.Millisecond, time.Second}[t.step]
}

func (t *clipTimeline) nudge(right bool, n int) {
	which := 1
	if right {
		which = 2
	}
	t.setEdge(right, t.stepped(which, t.edge(right), n))
}

func (t *clipTimeline) stop() {
	if t.playing && t.onStop != nil {
		t.onStop()
	}
}

func (t *clipTimeline) seek(at time.Duration) {
	if t.duration <= 0 {
		return
	}
	t.head = min(t.duration, max(0, at))
	if t.onSeek != nil {
		t.onSeek(t.head)
	}
	t.changed()
}

// side 为 -1、0、1 时分别试听开头、从指针到结束、结尾。终点不属于选区。
func (t *clipTimeline) listen(side int) {
	if side == 0 && t.playing {
		t.stop()
		t.changed()
		return
	}
	if reason := t.invalid(t.start, t.end); reason != "" {
		t.warn(reason)
		return
	}
	if t.onPlay == nil {
		t.warn(T("Could not preview clip"))
		return
	}
	from, to := t.start, t.end
	switch side {
	case -1:
		to = min(to, from+3*time.Second)
	case 1:
		from = max(from, to-3*time.Second)
	}
	// 指针是第一次起播位置，不是可回拖、可循环的左边界。
	if side != 0 || t.head < from || t.head >= to {
		t.head = from
	}
	t.problem = ""
	t.onPlay(from, to)
	t.changed()
}

func (t *clipTimeline) lineTime(i int) (start, end time.Duration, ok bool) {
	if !t.reliable || i < 0 || i >= len(t.lines) {
		return
	}
	line := t.lines[i]
	if !line.AtSource || line.At < 0 || line.At >= t.duration || strings.TrimSpace(line.Text) == "" {
		return
	}
	end = min(t.duration, lyricSourceEnd(t.lines, i, t.duration))
	return line.At, end, end > line.At
}

func (t *clipTimeline) hasLyrics() bool {
	for i := range t.lines {
		if _, _, ok := t.lineTime(i); ok {
			return true
		}
	}
	return false
}

func (t *clipTimeline) locateLine(index int, extend bool) {
	at, _, ok := t.lineTime(index)
	if !ok {
		t.warn(T("No reliable lyric timing"))
		return
	}
	anchor := t.anchor - 1
	if _, _, valid := t.lineTime(anchor); extend && valid {
		first, last := t.duration, time.Duration(0)
		for i := min(index, anchor); i <= max(index, anchor); i++ {
			if start, end, good := t.lineTime(i); good {
				first, last = min(first, start), max(last, end)
			}
		}
		t.setRange(max(0, first-t.lead), min(t.duration, last+t.tail))
	} else {
		t.anchor, t.problem = index+1, ""
	}
	t.reveal(at)
	t.seek(at)
}

func (t *clipTimeline) follow(lead, tail time.Duration, resume bool) {
	if t.onFollow == nil || !t.hasLyrics() {
		t.warn(T("No reliable lyric timing"))
		return
	}
	before := t.edit()
	t.lead, t.tail, t.problem = min(t.duration, max(0, lead)), min(t.duration, max(0, tail)), ""
	if resume || !t.manual {
		t.stop()
		t.manual = false
		t.onFollow()
		if reason := t.invalid(t.start, t.end); reason != "" {
			t.restore(before)
			t.problem = reason
		}
	}
	t.remember(before)
	t.changed()
}

func (t *clipTimeline) coverOutside() bool {
	return t.video && t.coverSet && (t.coverAt < t.start || t.coverAt >= t.end)
}

func (t *clipTimeline) cover(useHead bool) {
	before := t.edit()
	if useHead {
		if t.head < t.start || t.head >= t.end || t.invalid(t.start, t.end) != "" {
			t.warn(T("Choose a frame inside the clip"))
			return
		}
		// 导出从选区起点计帧。向下取最近一帧，纳秒截断后的整帧不能再退一帧。
		frame := ((t.head-t.start+1)*stageVideoFPS - 1) / time.Second
		t.coverAt = t.start + frame*time.Second/stageVideoFPS
	} else {
		t.coverAt = 0
	}
	t.coverSet, t.problem = useHead, ""
	if t.onCover != nil {
		t.onCover()
	}
	t.remember(before)
	t.changed()
}

func (t *clipTimeline) done() {
	switch {
	case t.invalid(t.start, t.end) != "":
		t.warn(t.invalid(t.start, t.end))
	case !t.video && !t.hasLyrics():
		t.warn(T("Clip mode requires selected lyrics with reliable timing"))
	case t.coverOutside():
		t.warn(T("Cover outside clip · reselect or reset"))
	case (t.fadeInMs > 0 || t.fadeOutMs > 0) && !t.fadeSupported:
		t.warn(T("Fades unavailable for this output"))
	case int64(t.fadeInMs+t.fadeOutMs) > (t.end - t.start).Milliseconds():
		t.warn(T("Clip too short for these fades"))
	case t.onDone != nil:
		t.onDone()
	}
}

package app

import (
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
)

func clipTestView(t *testing.T, c *clipTimeline) (*ui.Tester, ui.Rect) {
	t.Helper()
	a := newTestApp()
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.clipInspector(c, 240, 112)
			a.clipTimelineView(c, 840, 218)
		})
	}, 880, 580)
	settled(tt)
	r, ok := tt.Find(T("Clip timeline"))
	if !ok || r.W <= 0 || r.H <= clipOverview+clipWaveTop {
		t.Fatalf("no usable timeline: %+v", r)
	}
	return tt, r
}

// 平移、缩放、改变宽度和重载录音后，波形不能沿用上一个视窗的峰值。
func TestClipTimelineWaveColumns(t *testing.T) {
	c := &clipTimeline{duration: 80 * time.Millisecond, wave: []float32{.1, .6, 0, .2, .8, .5, .4, 0}}
	check := func(at, span time.Duration, want ...float32) {
		t.Helper()
		if got := c.waveColumns(at, span, len(want)); !slices.Equal(got, want) {
			t.Fatalf("wave at %v for %v: %v, want %v", at, span, got, want)
		}
	}
	check(0, c.duration, .6, .8)
	check(0, 40*time.Millisecond, .6, .2)
	check(20*time.Millisecond, 40*time.Millisecond, .2, .8)
	check(0, c.duration, .6, .8)
	check(0, c.duration, .6, .2, .8, .4)
	c.wave = make([]float32, len(c.wave))
	check(0, c.duration, 0, 0, 0, 0)
	check(20*time.Millisecond, 40*time.Millisecond, 0, 0)
}

// 标签时长比录音长时，重音仍在原曲第 25 秒，录音结束后的空白不能重复末尾峰值。
func TestClipTimelineRecordingClock(t *testing.T) {
	c := &clipTimeline{duration: time.Minute, wave: make([]float32, 5000), reliable: true,
		lines: []lyrics.Line{{Text: "hook", IsChorus: true, AtSource: true, EndSource: true, At: 55 * time.Second, End: 59 * time.Second}}}
	c.wave[2500], c.wave[4999] = 1, .4
	c.toggleBeats()
	if !slices.Equal(c.beats, []time.Duration{25 * time.Second}) {
		t.Fatalf("misplaced beat: %v", c.beats)
	}
	if peaks := c.waveColumns(20*time.Second, 40*time.Second, 8); !slices.Equal(peaks, []float32{0, 1, 0, 0, 0, .4, 0, 0}) {
		t.Fatalf("misplaced peaks: %v", peaks)
	}
	if _, end := c.chorus(); end != 0 {
		t.Fatal("suggested an unrecorded chorus")
	}
}

// 点按选区只定位，拖动越过阈值才平移，松手只入一次历史，滚轮缩放不改切点。
func TestClipTimelineDragZoomHistory(t *testing.T) {
	c := &clipTimeline{duration: 20 * time.Second, start: 5 * time.Second, end: 15 * time.Second}
	tt, r := clipTestView(t, c)
	point := func(f float32) ui.Point { return ui.Point{X: r.X + r.W*f, Y: r.Y + clipWaveTop + 8} }
	tt.Press(point(.5), 0)
	tt.Release(point(.501))
	if c.manual || (c.head-10*time.Second).Abs() > 30*time.Millisecond || len(c.past) != 0 {
		t.Fatalf("slight movement edited the range: %+v, head %v", c.edit(), c.head)
	}
	tt.Press(point(.5), 0)
	tt.MoveTo(point(.62))
	tt.MoveTo(point(.84))
	tt.Release(point(.84))
	if c.end != c.duration || c.start != 10*time.Second || len(c.past) != 1 || !c.manual {
		t.Fatalf("drag to end: %+v, history %d", c.edit(), len(c.past))
	}
	tt.Key(ui.Ctrl, ui.KeyZ)
	if c.start != 5*time.Second || c.manual {
		t.Fatal("undo did not restore following")
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyZ)
	if c.start != 10*time.Second || !c.manual {
		t.Fatal("redo did not restore manual range")
	}
	before := c.edit()
	tt.Scroll(point(.75), 0, -100)
	at, span := c.window()
	if span >= c.duration || (at+span*3/4-15*time.Second).Abs() > time.Millisecond || c.edit() != before {
		t.Fatalf("zoom moved pointer anchor or selection: %v + %v", at, span)
	}
	from, to := point(.75), point(.25)
	from.Y, to.Y = r.Y+r.H-12, r.Y+r.H-12
	tt.Drag(from, to)
	if c.viewAt != 0 || c.edit() != before {
		t.Fatal("overview did not pan independently")
	}
}

// 拖手柄接近真实歌词才吸附，禁用吸附后保留手动位置，右端不能越过左端。
func TestClipTimelineHandles(t *testing.T) {
	c := &clipTimeline{duration: 10 * time.Second, start: 2 * time.Second, end: 8 * time.Second, reliable: true,
		lines: []lyrics.Line{{Text: "alpha", AtSource: true, At: 3 * time.Second, End: 4 * time.Second}}}
	tt, r := clipTestView(t, c)
	at := func(f float32) ui.Point { return ui.Point{X: r.X + f*r.W, Y: r.Y + clipWaveTop + 10} }
	tt.Press(at(.2), 0)
	tt.MoveTo(at(.25))
	tt.Release(at(.305))
	if c.start != 3*time.Second || c.end != 8*time.Second || len(c.past) != 1 {
		t.Fatalf("handle did not snap independently: %+v", c.edit())
	}
	if err := tt.Click(T("Snap lyrics")); err != nil {
		t.Fatal(err)
	}
	tt.Drag(at(.3), at(.305))
	if (c.start - 3050*time.Millisecond).Abs() > time.Millisecond {
		t.Fatalf("unsnapped start %v", c.start)
	}
	tt.Drag(at(.8), at(.15))
	if c.end-c.start != 100*time.Millisecond {
		t.Fatalf("right handle crossed the left: %+v", c.edit())
	}
}

// 重复句按原行定位，Shift 取段忽略推算句尾；手调后的留白不应擅自恢复跟随。
func TestClipTimelineLyricAnchorAndFollow(t *testing.T) {
	c := &clipTimeline{duration: 20 * time.Second, end: 20 * time.Second, reliable: true, lead: time.Second, tail: time.Second,
		lines: []lyrics.Line{
			{Text: "repeat", At: time.Second, AtSource: true},
			{Text: "repeat", At: 10 * time.Second, AtSource: true},
			{Text: "next", At: 12 * time.Second, AtSource: true, End: 13 * time.Second},
			{Text: "estimated", At: 14 * time.Second},
			{Text: "last", At: 17 * time.Second, AtSource: true},
		}}
	c.onFollow = func() { c.start, c.end = 10*time.Second-c.lead, 17*time.Second+c.tail }
	tt, r := clipTestView(t, c)
	at := func(f float32) ui.Point { return ui.Point{X: r.X + f*r.W, Y: r.Y + clipRulerH + 10} }
	tt.Press(at(.55), ui.Shift)
	tt.Release(at(.55))
	if c.head != 10*time.Second || c.manual {
		t.Fatal("Shift without anchor must only locate the second occurrence")
	}
	tt.Press(at(.65), ui.Shift)
	tt.Release(at(.65))
	if !c.manual || c.start != 9*time.Second || c.end != 18*time.Second || len(c.past) != 1 {
		t.Fatalf("wrong source range %+v", c.edit())
	}
	c.follow(2*time.Second, 0, false)
	if !c.manual || c.start != 9*time.Second || c.end != 18*time.Second {
		t.Fatal("padding resumed following without confirmation")
	}
	c.follow(c.lead, c.tail, true)
	if c.manual || c.start != 8*time.Second || c.end != 17*time.Second {
		t.Fatal("explicit follow did not use the new padding")
	}
	tt.Drag(at(.55), at(.9))
	if c.start != 8*time.Second || c.end != c.duration || len(c.past) != 4 {
		t.Fatalf("lyric drag %+v, history %d", c.edit(), len(c.past))
	}
}

// 帮助获得并圈住焦点，关闭只退一层，不能顺便退出宿主或打断试听。
func TestClipTimelineHelpLayers(t *testing.T) {
	a := newTestApp()
	outer := ui.NewSignal(true)
	cancels, plays := 0, 0
	c := &clipTimeline{duration: 30 * time.Second, start: time.Second, end: 20 * time.Second, head: 4 * time.Second,
		expanded: true, playing: true, onCancel: func() { cancels++ }, onPlay: func(_, _ time.Duration) { plays++ }}
	c.setEdge(false, 2*time.Second)
	c.fit()
	tt := ui.NewTester(func() {
		ui.DialogBase(outer, func(_, panel ui.Element) {
			panel.Style(s.Width(860), s.Height(300))
			a.clipTimelineView(c, 860, 290)
		})
	}, 880, 580)
	settled(tt)
	before, span := c.edit(), c.span
	if err := tt.Click(T("Clip shortcuts")); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(ui.Shift, ui.KeyTab)
	if !c.help.Peek() || !tt.Focused(T("Close Shortcut Help")) {
		t.Fatal("keyboard focus left help")
	}
	tt.Key(0, ui.KeyI)
	tt.Key(0, ui.KeyRight)
	tt.Key(ui.Ctrl, ui.KeyZ)
	tt.Scroll(ui.Point{X: 60, Y: 300}, 0, -100)
	tt.Key(0, ui.KeyEscape)
	if c.help.Peek() || !tt.Focused(T("Clip shortcuts")) || !c.expanded || c.edit() != before || c.span != span || c.head != 4*time.Second || !c.playing {
		t.Fatal("help leaked input or failed to return focus")
	}
	for _, key := range []ui.Key{ui.KeyEnter, ui.KeySpace} {
		tt.Key(0, key)
		if err := tt.Click(T("Close Shortcut Help")); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(0, ui.KeyEscape)
	if c.expanded || cancels != 0 || !outer.Peek() {
		t.Fatal("Escape did not stop at collapse")
	}
	tt.Key(0, ui.KeyEscape)
	if cancels != 1 || !outer.Peek() || plays != 0 {
		t.Fatalf("Escape leaked through clip: cancels=%d plays=%d", cancels, plays)
	}
}

// 时间输入和输入法先处理按键；非法输入不换端、不写历史，时间线聚焦后才允许 I/O。
func TestClipTimelineTextAndKeys(t *testing.T) {
	c := &clipTimeline{duration: 60 * time.Second, start: time.Second, end: 9 * time.Second, head: 6 * time.Second, expanded: true}
	tt, r := clipTestView(t, c)
	field, ok := tt.Find(T("Clip start"))
	if !ok {
		t.Fatal("missing start field")
	}
	tt.ClickCount(field.Center(), 2)
	tt.Compose("abc", 2)
	tt.Key(0, ui.KeyEscape)
	tt.Compose("", 0)
	tt.Key(0, ui.KeyI)
	tt.Key(0, ui.KeyRight)
	if !c.expanded || c.manual || c.head != 6*time.Second {
		t.Fatal("field or IME keys reached the timeline")
	}
	for _, value := range []string{"00:61.000", "01:20.000", "00:12.000", "00:08.901", "00:05.200"} {
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(value)
		tt.Key(0, ui.KeyEnter)
		if value != "00:05.200" && (c.start != time.Second || c.problem == "" || len(c.past) > 0) {
			t.Fatalf("accepted invalid value %q", value)
		}
	}
	if c.start != 5200*time.Millisecond || !c.manual || c.problem != "" || len(c.past) != 1 {
		t.Fatalf("corrected input: %+v, %q", c.edit(), c.problem)
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/8, Y: r.Y + 9})
	tt.Key(0, ui.KeyO)
	tt.Key(ui.Shift, ui.KeyLeft)
	tt.Key(0, ui.KeyI)
	if c.end != 7500*time.Millisecond || c.start != 7400*time.Millisecond {
		t.Fatalf("I/O did not share step and validation: %+v", c.edit())
	}
}

// 放大后头尾试听仍按原选段，短段不越界，播放和停止都不写历史。
func TestClipTimelinePreviewRanges(t *testing.T) {
	const start, end = 72400 * time.Millisecond, 85200 * time.Millisecond
	c := &clipTimeline{duration: 206 * time.Second, start: start, end: end, head: end, viewAt: 82 * time.Second, span: 5 * time.Second}
	var from, to time.Duration
	c.onPlay = func(a, b time.Duration) { from, to, c.playing = a, b, true }
	c.onStop = func() { c.playing = false }
	tt, _ := clipTestView(t, c)
	tt.Key(0, ui.KeySpace)
	if from != start || to != end || !c.playing {
		t.Fatal("excluded end was treated as inside the selection")
	}
	tt.Key(0, ui.KeySpace)
	if c.playing {
		t.Fatal("Space did not stop preview")
	}
	// 从中间起播，仍能回拖到选段开头并循环整个选段。
	c.head = start + 4*time.Second
	c.listen(0)
	if from != start || to != end || c.head != start+4*time.Second {
		t.Fatalf("pointer became a new clip boundary: %v–%v @ %v", from, to, c.head)
	}
	for _, check := range []struct {
		label    string
		from, to time.Duration
	}{
		{T("Hear start"), start, start + 3*time.Second},
		{T("Hear end"), end - 3*time.Second, end},
	} {
		if err := tt.Click(check.label); err != nil {
			t.Fatal(err)
		}
		if from != check.from || to != check.to || c.start != start || c.end != end || len(c.past) != 0 {
			t.Fatalf("%s played %v–%v", check.label, from, to)
		}
	}
	c.end = start + time.Second
	for _, side := range []int{-1, 1} {
		c.listen(side)
		if from != start || to != c.end {
			t.Fatal("short preview crossed an edge")
		}
	}
}

// 视频逐帧前后移动不积累误差，裁掉封面后必须先回退或重选才允许完成。
func TestClipTimelineFramesAndCover(t *testing.T) {
	const origin = 2400 * time.Millisecond
	done := 0
	c := &clipTimeline{video: true, duration: 20 * time.Second, start: origin, end: 10 * time.Second, head: origin, step: 3, onDone: func() { done++ }}
	for range stageVideoFPS {
		c.stepHead(1)
		c.nudge(false, 1)
	}
	if c.head != origin+time.Second || c.start != c.head {
		t.Fatalf("frame drift: %v, %v", c.head, c.start)
	}
	for range stageVideoFPS {
		c.stepHead(-1)
		c.nudge(false, -1)
	}
	if c.head != origin || c.start != origin {
		t.Fatal("did not return to the original frame")
	}
	c.stepHead(1)
	c.cover(true)
	if !c.coverSet || c.coverAt != c.head {
		t.Fatal("frame was rounded down twice")
	}
	c.setEdge(false, origin+time.Second)
	c.done()
	if !c.coverOutside() || done != 0 {
		t.Fatal("accepted excluded frame")
	}
	c.history(false)
	c.done()
	if done != 1 || c.coverAt != c.head || c.coverOutside() {
		t.Fatal("undo did not restore the exportable cover")
	}
	c.head = c.end
	c.cover(true)
	if c.coverAt == c.end || c.problem == "" {
		t.Fatal("end frame should be excluded")
	}
}

// 定长不足和不支持的淡化不落稿，峰值标记与切点建议不自动改选段，采用后可撤销。
func TestClipTimelineSuggestionConsent(t *testing.T) {
	c := &clipTimeline{duration: 20 * time.Second, start: 3 * time.Second, end: 9 * time.Second, reliable: true,
		lines: []lyrics.Line{{Text: "hook", IsChorus: true, AtSource: true, EndSource: true, At: 5 * time.Second, End: 9 * time.Second}}}
	before := c.edit()
	c.fixed(30)
	c.fade(false)
	c.suggest(false)
	if c.candidate != nil || c.edit() != before || len(c.past) != 0 {
		t.Fatal("unavailable edit changed the draft")
	}
	c.wave = make([]float32, 2000)
	for i := range c.wave {
		c.wave[i] = .2
	}
	c.wave[200], c.wave[500], c.wave[1000] = 0, .9, 0
	c.toggleBeats()
	c.suggest(true)
	if c.candidate == nil || c.candidate.start != 5*time.Second || len(c.beats) == 0 || c.edit() != before {
		t.Fatal("chorus candidate missing or applied without consent")
	}
	c.suggest(false)
	if c.candidate == nil || c.edit() != before {
		t.Fatal("smart cut did not stay a candidate")
	}
	c.acceptSuggestion()
	if c.start != 2*time.Second || c.end != 10*time.Second || !c.manual {
		t.Fatalf("confirmed quiet cuts: %+v", c.edit())
	}
	c.history(false)
	if c.edit() != before {
		t.Fatal("could not undo suggested range")
	}
	c.suggest(true)
	c.wave = nil
	c.acceptSuggestion()
	if c.edit() != before {
		t.Fatal("stale waveform suggestion applied")
	}
	c.head, c.fadeSupported = 19*time.Second, true
	c.fixed(15)
	c.fade(true)
	if c.end != c.duration || c.end-c.start != 15*time.Second || c.fadeOutMs <= 0 || c.fadeInMs != 0 {
		t.Fatalf("fixed length or fade settings: %+v", c.edit())
	}
}

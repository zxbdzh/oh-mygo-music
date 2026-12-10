package player

import (
	"testing"
	"time"

	"mygo-music/internal/music"
)

// Playing three seconds is three seconds heard.
func TestReportCountsHeardTime(t *testing.T) {
	var r playReport
	r.follow(music.Track{ID: "1", Duration: 600000}, 0)
	r.tick(time.Second, true)
	r.tick(2*time.Second, true)
	r.tick(3*time.Second, true)
	if got := r.heard; got != 3*time.Second {
		t.Errorf("heard %s of a song played for three seconds", got)
	}
}

// A pause moves the position without anything being heard.
func TestReportIgnoresPaused(t *testing.T) {
	var r playReport
	r.follow(music.Track{ID: "1", Duration: 600000}, 0)
	r.tick(time.Second, true)
	r.tick(30*time.Second, false)
	r.tick(31*time.Second, true)
	if got := r.heard; got != 2*time.Second {
		t.Errorf("heard %s while a pause moved the position", got)
	}
}

// A seek forward counts one tick at most, and a seek back not at all.
func TestReportCapsSeek(t *testing.T) {
	var r playReport
	r.follow(music.Track{ID: "1", Duration: 600000}, 0)
	r.tick(time.Second, true)
	r.tick(4*time.Minute, true)
	r.tick(3*time.Minute, true)
	if got := r.heard; got != 2*time.Second {
		t.Errorf("heard %s across two seeks", got)
	}
}

// A track nobody heard isn't reported.
func TestReportSkipsUnheard(t *testing.T) {
	var r playReport
	r.follow(music.Track{ID: "1", Duration: 600000}, 0)
	if end := r.settle(false); end != nil {
		t.Errorf("reported %+v of a track never heard", end)
	}
}

// A play is settled once, however many times it stops.
func TestReportSettlesOnce(t *testing.T) {
	var r playReport
	r.follow(music.Track{ID: "1", Duration: 600000}, 0)
	r.tick(time.Second, true)
	r.tick(2*time.Second, true)
	r.tick(3*time.Second, true)
	if end := r.settle(false); end == nil || end.Heard != 3*time.Second {
		t.Fatalf("first settle: %+v", end)
	}
	if end := r.settle(true); end != nil {
		t.Errorf("settled again: %+v", end)
	}
}

// The track that was playing is settled as interrupted when another begins.
func TestReportSettlesWhenTrackChanges(t *testing.T) {
	p := &Player{after: func(time.Duration, func()) {}}
	var ends []PlayEnd
	p.Reported = func(end PlayEnd) { ends = append(ends, end) }
	first := music.Track{ID: "1", Duration: 600000}
	p.track = &first
	p.beginReport()
	p.report.tick(time.Second, true)
	p.report.tick(2*time.Second, true)
	second := music.Track{ID: "2", Duration: 600000}
	p.track = &second
	p.beginReport()
	if len(ends) != 1 {
		t.Fatalf("settled %d times, want once: %+v", len(ends), ends)
	}
	if ends[0].Track.ID != "1" || ends[0].Heard != 2*time.Second || ends[0].Position != 2*time.Second || ends[0].Finished {
		t.Errorf("settled %+v", ends[0])
	}
}

// A track played to its end is settled as finished.
func TestReportSettlesFinishedAtEnd(t *testing.T) {
	p := &Player{after: func(time.Duration, func()) {}}
	var ends []PlayEnd
	p.Reported = func(end PlayEnd) { ends = append(ends, end) }
	track := music.Track{ID: "1", Duration: 600000}
	p.track = &track
	p.playing = true
	p.stopAfterTrack = true
	p.beginReport()
	p.report.tick(time.Second, true)
	p.report.tick(2*time.Second, true)
	p.ended()
	if len(ends) != 1 || !ends[0].Finished {
		t.Fatalf("settled %+v at the end", ends)
	}
	if ends[0].Heard != 2*time.Second || ends[0].Position != 2*time.Second {
		t.Errorf("heard %s at %s", ends[0].Heard, ends[0].Position)
	}
}

// A source turned off hears nothing, however much of the track played.
func TestReportSkipsSourcesTurnedOff(t *testing.T) {
	p := &Player{after: func(time.Duration, func()) {}}
	p.Record = func(string) bool { return false }
	var ends []PlayEnd
	p.Reported = func(end PlayEnd) { ends = append(ends, end) }
	track := music.Track{ID: "1", Source: "off", Duration: 600000}
	p.track = &track
	p.playing = true
	p.beginReport()
	p.report.tick(time.Second, true)
	p.report.tick(2*time.Second, true)
	p.stopAfterTrack = true
	p.ended()
	if len(ends) != 0 {
		t.Errorf("a source turned off was told %+v", ends)
	}
}

// A pause is not the end of a play: nothing is settled until a track changes.
func TestReportPauseDoesNotSettle(t *testing.T) {
	ch, p := posted()
	defer p.out.Close()
	p.after = func(time.Duration, func()) {}
	for len(ch) > 0 {
		(<-ch)()
	}
	var ends []PlayEnd
	p.Reported = func(end PlayEnd) { ends = append(ends, end) }
	p.beginReport()
	p.report.tick(time.Second, true)
	p.report.tick(2*time.Second, true)
	p.TogglePlay()
	for len(ch) > 0 {
		(<-ch)()
	}
	if len(ends) != 0 {
		t.Errorf("settled %+v on a pause", ends)
	}
}

// 播放中每 30 秒把位置交给音源，官方进度不用等暂停或切歌。
func TestProgressReportsWhilePlaying(t *testing.T) {
	ch, p := posted()
	defer p.out.Close()
	for len(ch) > 0 {
		(<-ch)()
	}
	var pending []func()
	p.after = func(_ time.Duration, fn func()) { pending = append(pending, fn) }
	p.Reported = func(PlayEnd) {}
	calls := make(chan time.Duration, 4)
	p.Progress = func(track music.Track, pos time.Duration) { calls <- pos }
	p.playing = true
	p.track = &music.Track{ID: "1", Duration: 600000}
	p.report.follow(*p.track, 0)
	p.sampleReport()
	for i := 0; i < 30; i++ {
		if len(pending) == 0 {
			t.Fatal("no tick scheduled")
		}
		fn := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		fn()
		for len(ch) > 0 {
			(<-ch)()
		}
	}
	select {
	case <-calls:
	case <-time.After(time.Second):
		t.Fatal("progress never reported after 30 seconds")
	}
	select {
	case <-calls:
		t.Fatal("reported twice within 30 seconds")
	case <-time.After(20 * time.Millisecond):
	}
}

// 续播起播后马上切歌，报告位置不能退回 0，否则续播点会被清掉。
func TestResumeReportsItsStart(t *testing.T) {
	p, ch, _, q := servedQueue(t, "a", "b")
	p.Transitions = func() TransitionSettings { return TransitionSettings{} }
	q[0].Duration = 5000
	q[0].StartAt = 2000
	p.PlayQueue(q, 0)
	settle(t, ch, p)
	// 记录从真正起播才开始，等它跟上；马上切歌时它也必须已经拿着起点。
	deadline := time.After(2 * time.Second)
	for p.report.last == 0 {
		select {
		case fn := <-ch:
			fn()
		case <-deadline:
			t.Fatal("playback never reported")
		}
	}
	if p.report.last < 2*time.Second {
		t.Fatalf("reporting from %v (playFrom %v, pos %v) after resuming at 2s", p.report.last, p.playFrom, p.Position())
	}
}

// 关掉某个源的平台上报时，本机统计仍然收到这次播放。
func TestListenedIgnoresRecordSwitch(t *testing.T) {
	p := New(nil)
	var heard []PlayEnd
	p.Listened = func(end PlayEnd) { heard = append(heard, end) }
	p.Reported = func(PlayEnd) { t.Fatal("reported while the source was switched off") }
	p.Record = func(string) bool { return false }
	p.report.follow(music.Track{ID: "1", Duration: 600000}, 0)
	p.report.tick(time.Second, true)
	p.report.tick(2*time.Second, true)
	p.settleReport(false)
	if len(heard) != 1 || heard[0].Heard != 2*time.Second {
		t.Fatalf("listened %+v", heard)
	}
}

//go:build windows

package app

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/recognition"
)

// threeSeconds is a clip the fingerprint takes: 3 seconds at 48 kHz, loud
// enough not to be taken for silence.
func threeSeconds() []float32 {
	pcm := make([]float32, 48000*recognition.Seconds)
	for i := range pcm {
		pcm[i] = 0.1
	}
	return pcm
}

// untilPhase runs what the app posts until the panel reaches phase, and gives
// up rather than letting a stuck round hang the test run.
func untilPhase(t *testing.T, ch chan func(), a *app, phase recPhase) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		if a.recognition.phase == phase {
			return
		}
		select {
		case fn := <-ch:
			fn()
		case <-deadline:
			t.Fatalf("panel never reached phase %d, at %d", phase, a.recognition.phase)
		}
	}
}

// Clicking the entry starts a round: the panel opens, and the recorder is
// made off the main thread.
func TestRecognitionEntryStartsRound(t *testing.T) {
	a := newTestApp()
	started := make(chan struct{}, 1)
	a.recognitionCapture = func(recSource) (audioCapture, error) {
		capture := newFakeCapture()
		started <- struct{}{}
		return capture, nil
	}
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click("Listen for a song"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("the recorder was never made")
	}
	if !ensureSignal(&a.recognition.open).Get() || a.recognition.phase != recListening {
		t.Fatalf("panel = %+v", a.recognition)
	}
	a.stopRecognition()
}

// A round while the app plays listens to the app's own sound: playback is
// left running, and the panel knows it is not the room.
func TestRecognitionListensToPlayingAudio(t *testing.T) {
	a := newTestApp()
	a.pl.Hold(0)
	started := make(chan struct{}, 1)
	a.recognitionCapture = func(recSource) (audioCapture, error) {
		started <- struct{}{}
		return newFakeCapture(), nil
	}
	a.startRecognition()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("the recorder was never made")
	}
	if !a.recognition.internal {
		t.Fatal("the round listens to the microphone while the app plays")
	}
	if !a.pl.Playing() {
		t.Fatal("starting a round paused playback")
	}
	a.stopRecognition()
}

// A round already open is not replaced by a second one.
func TestRecognitionStartsOneRound(t *testing.T) {
	a := newTestApp()
	var created atomic.Int32
	a.recognitionCapture = func(recSource) (audioCapture, error) {
		created.Add(1)
		return newFakeCapture(), nil
	}
	a.startRecognition()
	a.startRecognition()
	if got := created.Load(); got > 1 {
		t.Fatalf("created %d recorders, want one", got)
	}
	a.stopRecognition()
}

// Cancelling the round releases the recorder, and what the recorder answers
// after that changes nothing.
func TestRecognitionCancelReleasesCapture(t *testing.T) {
	a := newTestApp()
	capture := newFakeCapture()
	a.recognitionCapture = func(recSource) (audioCapture, error) { return capture, nil }
	a.startRecognition()
	select {
	case <-capture.started:
	case <-time.After(2 * time.Second):
		t.Fatal("the recorder never started")
	}
	a.stopRecognition()
	deadline := time.After(2 * time.Second)
	for capture.closed.Load() == 0 {
		select {
		case <-deadline:
			t.Fatal("the recorder was not released")
		case <-time.After(5 * time.Millisecond):
		}
	}
	if ensureSignal(&a.recognition.open).Get() || a.recognition.phase != recIdle {
		t.Fatalf("the panel outlived the round: %+v", a.recognition)
	}
	// 迟到的一轮不能再打开面板或改状态。
	a.finishRecognition(a.recognition.gen+1, []recognition.Candidate{{Name: "Late"}}, nil)
	if ensureSignal(&a.recognition.open).Get() || len(a.recognition.candidates) != 0 {
		t.Fatalf("a late round changed the panel: %+v", a.recognition)
	}
}

// 已打开的环境声面板要显示采集进度和识曲结果，否则虽然后台完成，面板还会停在正在听。
func TestRecognitionShowsCandidates(t *testing.T) {
	a := newTestApp()
	posts := posts(a)
	capture := newFakeCapture()
	capture.pcm, capture.rate = threeSeconds(), 48000
	a.recognitionCapture = func(recSource) (audioCapture, error) { return capture, nil }
	matcher := newFakeMatcher()
	matcher.candidates = []recognition.Candidate{{Service: recognition.Service, ID: "1", Name: "Song", Artists: []string{"Artist"}}}
	a.recognitionClient = matcher
	a.beginRecognition(recSourceAmbient)
	defer a.stopRecognition()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	runPost(t, posts)
	tt.Frame()
	progress, ok := tt.AccessByRole(ui.RoleProgress, "")
	if !ok || progress.Now != 0.5 {
		t.Errorf("capture progress = %v, want 0.5", progress.Now)
	}
	close(capture.release)
	untilPhase(t, posts, a, recMatching)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleProgress, ""); ok {
		t.Error("capture progress stayed visible during matching")
	}
	untilPhase(t, posts, a, recDone)
	if len(a.recognition.candidates) != 1 || a.recognition.candidates[0].Name != "Song" {
		t.Fatalf("candidates = %+v", a.recognition.candidates)
	}
	settled(tt)
	if _, ok := tt.AccessByRole(ui.RoleButton, "Song"); !ok {
		t.Fatalf("finished round did not show its candidate: %+v", a.recognition.candidates)
	}
	select {
	case <-matcher.asked:
	default:
		t.Fatal("the service was never asked")
	}
	matcher.mu.Lock()
	rawdata, duration := matcher.rawdata, matcher.duration
	matcher.mu.Unlock()
	if rawdata == "" || duration != recognition.Seconds {
		t.Fatalf("asked with %d bytes and duration %d", len(rawdata), duration)
	}
}

// A round that could not ask says so; trying again begins a new one.
func TestRecognitionFailureRetries(t *testing.T) {
	a := newTestApp()
	posts := posts(a)
	capture := newFakeCapture()
	capture.pcm, capture.rate = threeSeconds(), 48000
	a.recognitionCapture = func(recSource) (audioCapture, error) { return capture, nil }
	matcher := newFakeMatcher()
	matcher.err = errors.New("service down")
	a.recognitionClient = matcher
	a.startRecognition()
	defer a.stopRecognition()
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	close(capture.release)
	untilPhase(t, posts, a, recFailed)
	if a.recognition.failure != recService {
		t.Fatalf("failure = %d", a.recognition.failure)
	}
	// 重试换一个新采集器，旧的一轮不再改写面板。
	a.recognitionCapture = func(recSource) (audioCapture, error) { return newFakeCapture(), nil }
	settled(tt)
	if err := tt.Click("Try Again"); err != nil {
		t.Fatal(err)
	}
	if !ensureSignal(&a.recognition.open).Get() || a.recognition.phase != recListening {
		t.Fatalf("retry did not begin a round: %+v", a.recognition)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleProgress, ""); !ok {
		t.Fatal("retry did not show capture progress")
	}
}

// A no-match answer is a finished round with nothing found, not a failure.
func TestRecognitionNoMatch(t *testing.T) {
	a := newTestApp()
	posts := posts(a)
	capture := newFakeCapture()
	capture.pcm, capture.rate = threeSeconds(), 48000
	a.recognitionCapture = func(recSource) (audioCapture, error) { return capture, nil }
	matcher := newFakeMatcher()
	matcher.err = recognition.ErrNoMatch
	a.recognitionClient = matcher
	a.startRecognition()
	close(capture.release)
	untilPhase(t, posts, a, recDone)
	if !a.recognition.noMatch || a.recognition.failure != recOK {
		t.Fatalf("state = %+v", a.recognition)
	}
	a.stopRecognition()
}

// waitClosed waits for a recorder to be released, rather than sleeping a fixed
// time and hoping the goroutine got there.
func waitClosed(t *testing.T, c *fakeCapture) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for c.closed.Load() == 0 {
		select {
		case <-deadline:
			t.Fatal("the recorder was not released")
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// Explicitly choosing this app's audio with nothing playing reports that
// source's failure; it must not quietly switch to the microphone.
func TestRecognitionExplicitAppWithoutPlaybackFails(t *testing.T) {
	a := newTestApp()
	a.beginRecognition(recSourceApp)
	if a.recognition.phase != recFailed || a.recognition.failure != recDevice {
		t.Fatalf("state = %+v", a.recognition)
	}
	if a.recognition.source != recSourceApp || a.recognition.active != recSourceApp {
		t.Fatalf("source = %v, active = %v", a.recognition.source, a.recognition.active)
	}
}

// Explicitly choosing system audio while the app plays keeps playback going
// and does not read the app's own audio instead.
func TestRecognitionExplicitSystemKeepsPlayback(t *testing.T) {
	a := newTestApp()
	a.pl.Hold(0)
	capture := newFakeCapture()
	asked := make(chan recSource, 1)
	a.recognitionCapture = func(src recSource) (audioCapture, error) {
		asked <- src
		return capture, nil
	}
	a.beginRecognition(recSourceSystem)
	select {
	case src := <-asked:
		if src != recSourceSystem {
			t.Fatalf("asked for source %v", src)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the recorder was never made")
	}
	if !a.pl.Playing() {
		t.Fatal("choosing system audio paused playback")
	}
	if a.recognition.active != recSourceSystem || a.recognition.internal {
		t.Fatalf("state = %+v", a.recognition)
	}
	a.stopRecognition()
}

// Explicitly choosing the microphone while the app plays neither pauses it
// nor lets a playback change end the round the listener asked for.
func TestRecognitionExplicitAmbientKeepsRound(t *testing.T) {
	a := newTestApp()
	a.pl.Hold(0)
	a.recognitionCapture = func(recSource) (audioCapture, error) { return newFakeCapture(), nil }
	a.beginRecognition(recSourceAmbient)
	if !a.pl.Playing() {
		t.Fatal("choosing the microphone paused playback")
	}
	if a.recognition.active != recSourceAmbient {
		t.Fatalf("active = %v", a.recognition.active)
	}
	a.recognitionPlaybackChanged()
	if !ensureSignal(&a.recognition.open).Get() || a.recognition.phase != recListening {
		t.Fatalf("playback ended a round the listener chose: %+v", a.recognition)
	}
	a.stopRecognition()
}

// Switching sources releases the old recorder and makes the old round's late
// answer change nothing.
func TestRecognitionSwitchSourceReleasesOld(t *testing.T) {
	a := newTestApp()
	made := make(chan *fakeCapture, 4)
	a.recognitionCapture = func(recSource) (audioCapture, error) {
		c := newFakeCapture()
		made <- c
		return c, nil
	}
	a.beginRecognition(recSourceAuto)
	first := <-made
	<-first.started
	gen := a.recognition.gen
	a.switchRecognitionSource(recSourceSystem)
	second := <-made
	<-second.started
	if a.recognition.gen == gen {
		t.Fatal("the generation did not advance")
	}
	waitClosed(t, first)
	if a.recognition.source != recSourceSystem || a.recognition.active != recSourceSystem {
		t.Fatalf("state = %+v", a.recognition)
	}
	a.finishRecognition(gen, []recognition.Candidate{{Name: "Late"}}, nil)
	if len(a.recognition.candidates) != 0 {
		t.Fatalf("a late round changed the panel: %+v", a.recognition)
	}
	a.stopRecognition()
}

// A silent clip says nothing was heard, and is never sent to the service.
func TestRecognitionSilenceFails(t *testing.T) {
	a := newTestApp()
	posts := posts(a)
	capture := newFakeCapture()
	capture.pcm, capture.rate = make([]float32, 48000*recognition.Seconds), 48000
	a.recognitionCapture = func(recSource) (audioCapture, error) { return capture, nil }
	matcher := newFakeMatcher()
	a.recognitionClient = matcher
	a.beginRecognition(recSourceAmbient)
	close(capture.release)
	untilPhase(t, posts, a, recFailed)
	if a.recognition.failure != recSilence {
		t.Fatalf("failure = %d", a.recognition.failure)
	}
	select {
	case <-matcher.asked:
		t.Fatal("silence was sent to the service")
	default:
	}
	a.stopRecognition()
}

// The panel's source buttons switch the round: the old recorder is released
// and the new source takes over.
func TestRecognitionSourcePickerSwitches(t *testing.T) {
	a := newTestApp()
	made := make(chan *fakeCapture, 4)
	a.recognitionCapture = func(recSource) (audioCapture, error) {
		c := newFakeCapture()
		made <- c
		return c, nil
	}
	a.beginRecognition(recSourceAuto)
	first := <-made
	<-first.started
	tt := ui.NewTester(a.view, 1200, 800)
	settled(tt)
	if err := tt.Click("System audio"); err != nil {
		t.Fatal(err)
	}
	second := <-made
	<-second.started
	if a.recognition.source != recSourceSystem || a.recognition.active != recSourceSystem {
		t.Fatalf("state = %+v", a.recognition)
	}
	waitClosed(t, first)
	a.stopRecognition()
}

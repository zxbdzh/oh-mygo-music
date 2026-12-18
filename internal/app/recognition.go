package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"mygo-music/internal/player"
	"mygo-music/internal/recognition"
)

// Listening for a song: one round at a time, started by the listener, three
// seconds of the microphone, the fingerprint computed here, and the service
// asked what it is. Nothing of the recording or the fingerprint is kept, and
// only a candidate the listener picks goes on to the app's search.
const (
	// recognitionSeconds is how much audio one round listens to. It is the
	// length the service's fingerprint takes, as the Android app records.
	recognitionSeconds = 3
	// recognitionCandidates is how many candidates a round shows.
	recognitionCandidates = 3
	// recognitionRoundTimeout bounds everything: preparing the host, the
	// permission, the clip, the fingerprint and the request.
	recognitionRoundTimeout = 60 * time.Second
	// recognitionCaptureTimeout bounds the clip itself: three seconds of
	// audio must arrive well within this, or the device is not delivering.
	recognitionCaptureTimeout = 8 * time.Second
)

// audioCapture records a clip and closes its recorder. Capture blocks until it
// has the clip or ctx ends; Close is safe to call more than once, and from any
// goroutine.
type audioCapture interface {
	Capture(ctx context.Context, seconds int, progress func(done float32)) (pcm []float32, rate int, err error)
	Close()
}

// recognitionClient asks what a fingerprint is.
type recognitionClient interface {
	Recognize(ctx context.Context, rawdata string, duration, limit int) ([]recognition.Candidate, error)
}

// recPhase is where a round is.
type recPhase int

const (
	recIdle recPhase = iota
	// recListening is the microphone being read, and the panel counting down.
	recListening
	// recMatching is the fingerprint computed, and the service asked.
	recMatching
	// recDone is an answer: candidates, or none.
	recDone
	// recFailed is a round that could not ask, or could not be understood.
	recFailed
)

// recFailure says why a round failed, for the panel's sentence.
type recFailure int

const (
	recOK recFailure = iota
	recHost
	recDevice
	// recSystem is the Windows output mix being unavailable.
	recSystem
	recFormat
	recTimeout
	// recSilence is a clip that arrived, but held no audible sound.
	recSilence
	recService
)

// errRecognitionHost says the system has no web view to run the recorder in.
var errRecognitionHost = errors.New("recognition: no web view on this system")

// errRecognitionSystem says the system's output mix could not be captured.
// 与识曲服务失败分开，面板才能给出这一路的提示。
var errRecognitionSystem = errors.New("recognition: system audio unavailable")

// errRecognitionDevice says the microphone or the app's own audio could not be
// captured. 权限、设备与播放器读取失败都归到这里。
var errRecognitionDevice = errors.New("recognition: audio device unavailable")

// errRecognitionSilent says the capture ran but heard nothing at all. 系统
// 输出没有活动的播放流时不会有任何包，这一路要提前说没听到。
var errRecognitionSilent = errors.New("recognition: nothing heard")

// recSource is where a round's audio comes from. The zero value means the
// listener did not choose: the default rule picks. 显式选择的来源失败时只报
// 那一源的错，不会悄悄换到另一源。
type recSource int

const (
	// recSourceAuto is no explicit choice: the app's own audio while it plays,
	// the microphone otherwise.
	recSourceAuto recSource = iota
	// recSourceApp is the app's own playing audio, read from the download.
	recSourceApp
	// recSourceSystem is Windows' output mix, captured by WASAPI loopback.
	recSourceSystem
	// recSourceAmbient is the microphone, recording the room or other devices.
	recSourceAmbient
)

// recognitionState is the panel and the round behind it. Main thread only.
type recognitionState struct {
	open       *ui.Signal[bool]
	rev        *ui.Signal[int]
	phase      recPhase
	internal   bool      // 识别的是应用内正在播放的音频，而不是周围的声音
	source     recSource // 用户显式选的来源；recSourceAuto 表示跟随隐式默认
	active     recSource // 这一轮实际用的来源，供面板高亮与文案
	noMatch    bool
	failure    recFailure
	candidates []recognition.Candidate
	progress   *ui.Signal[float64] // the part of the clip heard, 0 to 1
	gen        uint64              // the round this state is of; older ones can't change it
	cancel     context.CancelFunc
}

// recognitionAvailable says whether this build and system offer the entry.
// Windows is the first platform; elsewhere the entry does not exist.
func recognitionAvailable() bool { return runtime.GOOS == "windows" }

// newRecognitionCapture returns the recorder of a round and the source it
// actually reads. recSourceAuto keeps the existing rule: the app's own audio
// while it plays, the microphone otherwise, and the microphone only when the
// app's own audio cannot be opened. An explicit source never falls back to
// another one: its failure is reported as that source's failure.
func (a *app) newRecognitionCapture(source recSource) (audioCapture, recSource, error) {
	if !recognitionAvailable() {
		return nil, source, errors.New("recognition: not supported on this system")
	}
	if a.recognitionCapture != nil {
		capture, err := a.recognitionCapture(source)
		active := source
		if active == recSourceAuto {
			active = a.defaultRecognitionSource()
		}
		return capture, active, err
	}
	switch source {
	case recSourceApp:
		return a.appAudioCapture()
	case recSourceSystem:
		capture, err := newLoopbackCapture()
		return capture, recSourceSystem, err
	case recSourceAmbient:
		capture, err := newWebViewCapture()
		return capture, recSourceAmbient, err
	default:
		if a.defaultRecognitionSource() == recSourceApp {
			if capture, active, err := a.appAudioCapture(); err == nil {
				return capture, active, nil
			}
		}
		capture, err := newWebViewCapture()
		return capture, recSourceAmbient, err
	}
}

// appAudioCapture opens a second decoder of the playing download. 读不到时
// 归为设备/播放失败，而不是服务失败。
func (a *app) appAudioCapture() (audioCapture, recSource, error) {
	if a.pl == nil || !a.pl.Playing() {
		return nil, recSourceApp, fmt.Errorf("%w: nothing is playing", errRecognitionDevice)
	}
	src, err := a.pl.OpenAudio()
	if err != nil {
		return nil, recSourceApp, fmt.Errorf("%w: %v", errRecognitionDevice, err)
	}
	return &playerCapture{src: src, from: recognitionFrom(a.pl)}, recSourceApp, nil
}

// defaultRecognitionSource is the source the implicit rule would pick now.
func (a *app) defaultRecognitionSource() recSource {
	if a.pl != nil && a.pl.Playing() {
		return recSourceApp
	}
	return recSourceAmbient
}

// recognitionFrom is where the clip of the playing song starts: at the
// position playing, or earlier when the song has less than the clip left.
// 从当前位置往后读，快结束时退一点，保证 3 秒完整。
func recognitionFrom(pl *player.Player) time.Duration {
	from := pl.Position()
	if d := pl.Duration(); d > 0 && from+recognitionSeconds*time.Second > d {
		from = max(d-recognitionSeconds*time.Second, 0)
	}
	return from
}

// playerCapture is the app's own sound: a second decoder of the download
// playing, from where playback was, mixed down to mono. 它只读同一首歌的
// 下载，不暂停也不改变播放；因此不会把两首歌的音频拼进一个指纹。
type playerCapture struct {
	src  player.Audio
	from time.Duration
	once sync.Once
}

// Capture reads the clip from the shared download. Read waits for what has
// not come in yet, so a streaming source takes as long as the network needs.
func (c *playerCapture) Capture(ctx context.Context, seconds int, progress func(done float32)) ([]float32, int, error) {
	rate, channels := c.src.SampleRate(), c.src.Channels()
	if rate <= 0 || channels <= 0 {
		return nil, 0, errors.New("recognition: the player gave no audio format")
	}
	if err := c.src.SetPosition(int64(c.from.Seconds() * float64(rate))); err != nil {
		return nil, 0, fmt.Errorf("recognition: %w", err)
	}
	want := rate * seconds // 单声道样本数
	pcm := make([]float32, 0, want)
	buf := make([]float32, 8192*channels)
	for len(pcm) < want {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		n, err := c.src.Read(buf)
		// 交错的多声道样本取平均，和采集页面的混音一致。
		for i := 0; i+channels <= n; i += channels {
			var sum float32
			for j := 0; j < channels; j++ {
				sum += buf[i+j]
			}
			pcm = append(pcm, sum/float32(channels))
		}
		if progress != nil {
			progress(min(float32(len(pcm))/float32(want), 1))
		}
		if err != nil {
			if len(pcm) >= want {
				break
			}
			if errors.Is(err, io.EOF) {
				// 歌在 3 秒内结束了，凑不出指纹。
				return nil, 0, fmt.Errorf("%w: the song ended", recognition.ErrBadAudio)
			}
			return nil, 0, err
		}
	}
	return pcm[:want], rate, nil
}

// Close lets the shared download go; playback keeps its own.
func (c *playerCapture) Close() {
	c.once.Do(func() { _ = c.src.Close() })
}

// recognitionMatcher returns the client that asks the service.
func (a *app) recognitionMatcher() recognitionClient {
	if a.recognitionClient != nil {
		return a.recognitionClient
	}
	return recognition.NewClient()
}

// startRecognition begins a round with the listener's current choice: the
// implicit default unless they picked a source. A round in progress is not
// restarted; the panel simply stays.
func (a *app) startRecognition() {
	if !recognitionAvailable() || ensureSignal(&a.recognition.open).Get() {
		return
	}
	a.beginRecognition(a.recognition.source)
}

// beginRecognition begins a round from source, closing whatever round there
// was. The implicit default may fall back from the app's audio to the
// microphone; an explicit source is kept, even when it fails.
func (a *app) beginRecognition(source recSource) {
	a.stopRecognition()
	d := &a.recognition
	d.source = source
	d.gen++
	gen := d.gen
	ctx, cancel := context.WithTimeout(context.Background(), recognitionRoundTimeout)
	// 采集器在主线程上建好：它要读播放器的状态，而之后只在它自己的 goroutine 里用。
	capture, active, err := a.newRecognitionCapture(source)
	d.active = active
	if err != nil {
		d.phase, d.failure = recFailed, recognitionFailureOf(err)
		bump(d.rev)
		d.open.Set(true)
		cancel()
		return
	}
	d.phase, d.cancel, d.internal = recListening, cancel, active == recSourceApp
	bump(d.rev)
	d.open.Set(true)
	// 只有隐式默认从应用内退回环境声时才要停声；用户显式选的一路不替
	// 用户停歌，结束后也不自动续播。
	if source == recSourceAuto && active == recSourceAmbient && a.pl != nil && a.pl.Playing() {
		a.pl.PauseForPreview()
	}
	go a.runRecognition(ctx, gen, capture, active)
}

// runRecognition is one round, off the main thread. Every answer is posted
// back with its generation: a round the listener stopped cannot change the
// panel or start anything else.
func (a *app) runRecognition(ctx context.Context, gen uint64, capture audioCapture, active recSource) {
	defer capture.Close()
	cctx, cancel := context.WithTimeout(ctx, recognitionCaptureTimeout)
	pcm, rate, err := capture.Capture(cctx, recognitionSeconds, func(done float32) {
		a.post(func() {
			if a.recognition.gen != gen || !ensureSignal(&a.recognition.open).Get() {
				return
			}
			a.recognition.progress.Set(float64(done))
		})
	})
	cancel()
	if err != nil {
		a.post(func() { a.failRecognition(gen, recognitionFailureOf(err)) })
		return
	}
	// 环境声和系统输出都可能什么都没听到：提前说清楚，不把静音送去匹配。
	// 应用内读的是文件，静音是歌曲自己的事，不按这条处理。
	if active != recSourceApp && recognition.Silent(pcm) {
		a.post(func() { a.failRecognition(gen, recSilence) })
		return
	}
	clip, err := recognition.ResampleToFingerprint(pcm, rate)
	if err != nil {
		a.post(func() { a.failRecognition(gen, recFormat) })
		return
	}
	a.post(func() {
		if a.recognition.gen != gen || !ensureSignal(&a.recognition.open).Get() {
			return
		}
		a.recognition.phase = recMatching
		a.recognition.progress.Set(1)
		bump(a.recognition.rev)
	})
	rawdata, duration, err := recognition.Fingerprint(ctx, clip)
	if err != nil {
		a.post(func() { a.failRecognition(gen, recognitionFailureOf(err)) })
		return
	}
	candidates, err := a.recognitionMatcher().Recognize(ctx, rawdata, duration, recognitionCandidates)
	a.post(func() { a.finishRecognition(gen, candidates, err) })
}

// finishRecognition shows what the service answered, unless that round was
// stopped meanwhile.
func (a *app) finishRecognition(gen uint64, candidates []recognition.Candidate, err error) {
	if a.recognition.gen != gen || !ensureSignal(&a.recognition.open).Get() {
		return
	}
	switch {
	case errors.Is(err, recognition.ErrNoMatch):
		a.recognition.phase, a.recognition.noMatch = recDone, true
	case err != nil:
		a.failRecognition(gen, recognitionFailureOf(err))
		return
	default:
		a.recognition.phase, a.recognition.candidates = recDone, candidates
	}
	bump(a.recognition.rev)
}

// failRecognition ends a round in a failure the panel can explain.
func (a *app) failRecognition(gen uint64, failure recFailure) {
	if a.recognition.gen != gen || !ensureSignal(&a.recognition.open).Get() {
		return
	}
	a.recognition.phase, a.recognition.failure = recFailed, failure
	bump(a.recognition.rev)
}

// recognitionFailureOf sorts an error into what the panel says about it.
// 来源不同，提示就不同：宿主、设备、系统输出和识曲服务要分开。
func recognitionFailureOf(err error) recFailure {
	switch {
	case errors.Is(err, errRecognitionHost):
		return recHost
	case errors.Is(err, errRecognitionSystem):
		return recSystem
	case errors.Is(err, errRecognitionDevice):
		return recDevice
	case errors.Is(err, errRecognitionSilent):
		return recSilence
	case errors.Is(err, context.Canceled):
		return recDevice
	case errors.Is(err, context.DeadlineExceeded):
		return recTimeout
	case errors.Is(err, recognition.ErrBadAudio):
		return recFormat
	default:
		return recService
	}
}

// stopRecognition ends the round, if any, and closes the panel. It forgets
// the round before stopping it, so an answer on its way is dropped rather
// than shown; the recorder releases itself in its own goroutine.
func (a *app) stopRecognition() {
	a.recognition.gen++
	gen := a.recognition.gen
	if a.recognition.cancel != nil {
		a.recognition.cancel()
	}
	// gen 单调递增，不随面板清空归零：否则下一轮会重用旧轮的编号，切换
	// 或重试之后迟到的一轮就能改写新面板。
	open := ensureSignal(&a.recognition.open)
	progress := ensureSignal(&a.recognition.progress)
	a.recognition = recognitionState{open: open, progress: progress, rev: a.recognition.rev, gen: gen}
	open.Set(false)
	progress.Set(0)
}

// recognitionPlaybackChanged stops a round listening when the listener starts
// playing again: their action wins over the round, which was told to pause.
// A source the listener picked is left alone: choosing system audio or the
// microphone while the app plays is exactly how it is meant to be used.
// A round asking the service is left to finish: the microphone is already
// released, and its answer does not play anything.
func (a *app) recognitionPlaybackChanged() {
	if ensureSignal(&a.recognition.open).Get() && a.recognition.phase == recListening &&
		a.recognition.source == recSourceAuto && a.pl != nil && a.pl.Playing() {
		a.stopRecognition()
	}
}

// switchRecognitionSource closes the round and begins another from the source
// the listener picked. The old recorder is released through its context, and
// the old round's late answer cannot change the panel.
func (a *app) switchRecognitionSource(source recSource) {
	// 正在听时点同一条不用重开；失败之后点同一条则是重试。
	if ensureSignal(&a.recognition.open).Get() && a.recognition.phase == recListening && a.recognition.source == source {
		return
	}
	a.beginRecognition(source)
}

// searchRecognitionCandidate searches the app's sources for the song a
// candidate names, as the listener asked: the candidate's ID means nothing
// to a source, and its version has to be one the listener picks.
func (a *app) searchRecognitionCandidate(cand recognition.Candidate) {
	src := a.recognitionSearchSource()
	if src == "" {
		a.toast = T("No source can search for songs. Add or enable one first.")
		return
	}
	query := strings.TrimSpace(cand.Name + " " + strings.Join(cand.Artists, " "))
	if query == "" {
		return
	}
	a.stopRecognition()
	a.searchFor(route{page: pageSearch, src: src, query: query, kind: music.SearchTracks})
}

// recognitionSearchSource is the source a candidate's search goes to: the
// active one if it searches, else the first that does. It never changes the
// active source or the listener's SearchAll setting.
func (a *app) recognitionSearchSource() string {
	if a.library != nil && a.can("search") {
		return a.library.id
	}
	for _, lib := range a.libs {
		if lib.can("search") {
			return lib.id
		}
	}
	return ""
}

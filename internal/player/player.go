package player

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"

	"mygo-music/internal/i18n"
	"mygo-music/internal/listening"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

type RepeatMode int

const (
	RepeatOff RepeatMode = iota
	RepeatAll
	RepeatOne
)

// Player plays a queue of tracks, from whichever source each is of. Its
// methods run on the main thread; loading happens on goroutines, whose results
// post brings back there.
type Player struct {
	post func(func())
	// Quiet is post without a redraw, for what mostly changes nothing, if set.
	Quiet func(func())
	// Source finds the source of an ID, or nil if it's gone.
	Source func(id string) music.Source
	// Failed, if set, hears that a source said the listener has something to
	// do first: ErrSignIn or ErrSetup.
	Failed func(source string, err error)
	// 返回 true 后，仅在当前项的自动换源耗尽时由宿主在主线程回调。
	FindReplacement func(PlaybackFeedback, func()) bool
	// Quality returns the quality to ask sources for, as the settings say.
	Quality func() string
	// Normalize reports whether to even out the loudness of tracks, as
	// the settings say.
	Normalize func() bool
	// Transitions 在开始下一次过渡时读取；当前过渡持有自己的参数快照。
	Transitions func() TransitionSettings
	// Cache keeps the songs played, if set.
	Cache *Cache
	// 手动覆盖优先读取，不改写音源本来的歌词。
	LyricsOverride func(music.Track) *music.Lyrics
	LyricOffset    func(*music.Track) time.Duration
	// 在来源歌词已可显示后异步增强；回调只在主线程执行，不能阻塞首屏。
	MatchLyrics func(music.Track, []lyrics.Line, func(*music.Lyrics, []lyrics.Line)) context.CancelFunc
	// Changed, if set, hears that what plays, where it is or whether it
	// plays changed.
	Changed func()
	media   *systemMedia
	// SleepEnded 在“播完再暂停”到达曲尾并暂停时触发。
	SleepEnded func()
	// Record 报告某个源是否要被通知播放，听众的设置说了算；nil 表示都通知。
	Record func(source string) bool
	// PlayedDone 在某首歌已经告知音源开播后调用，用来刷新书页这类派生数据。
	PlayedDone func(track music.Track)
	// Reported 听见一首歌停下来：heard 是实听时长，finished 是自然播完。
	Reported func(PlayEnd)
	// Listened 收下每次播放的结算，给本机统计用。不走 Record 的源开关，
	// 也不回传网络：关掉某个源的听歌打卡后，本机记录照常。
	Listened func(PlayEnd)
	// Progress, if set, hears where playback stands every progressEvery while
	// it plays, for sources that sync their position to a service.
	Progress func(track music.Track, position time.Duration)
	// 独立于平台上报，接收用户明确授权的跨设备续听事件。
	Checkpoint   func(track music.Track, position, duration time.Duration, reason string)
	BeforeResume func(track music.Track, local func()) bool
	// 交接前由宿主分流点播；暂停、定位和切歌必须撤销尚未接管的候选。
	BeforePick    func(music.Track) bool
	CancelPending func()
	ChapterFailed func(music.Track, error)
	chapters      bool

	// progressAt 是距上次向音源回传位置累计的播放时长。
	progressAt  time.Duration
	queue       []music.Track
	queueIDs    []uint64
	nextQueueID uint64
	order       []int // the queue's indices in play order: shuffled or not
	at          int   // where in order the current track is, -1 for none
	shuffle     bool
	repeat      RepeatMode
	// reshuffleSwitch 让手动切歌时重排待播：当前和已播的次序不动，只换后面。
	reshuffleSwitch bool
	// radioIDs 是电台自己放进队列的位置；换一批推荐时只替换这些，
	// 手动插队的曲目和有意义的播放历史都留着。
	radioIDs map[uint64]bool
	// pinnedIDs 是「下一首播放」插进来的位置；切歌时重排不能把它们
	// 打散，否则用户明确排好的下一首会被随机掉。
	pinnedIDs map[uint64]bool
	volume    float64
	// speed 是内容时间的播放倍率；1 为原速。output 层会把设备时间换算回内容时间。
	speed float64
	// playFrom 是本次播放请求的起点（含续播 StartAt）；播放头追上它之前不做退让。
	playFrom time.Duration

	// A radio goes on with the tracks its feed gives, as the queue nears
	// its end, for as long as nothing else is played.
	radio    string
	feed     func(got func([]music.Track))
	radioGen int  // counts radios, to drop what an old one gives
	feeding  bool // the feed is asked
	awaiting bool // at the queue's end, for what the feed gives

	track              *music.Track
	out                audioOutput
	newOutput          func(audio.Decoder) audioOutput
	stream             stream
	stagePlaybackID    uint64
	stageTempoRevision uint64
	stageTempoEnabled  bool
	watch              *watched      // stream, as out plays it
	info               *music.Stream // what the current track streams
	fade               fader
	gain               float64 // the current track's normalizing gain
	loading            bool
	playing            bool // what the listener wants: false while paused
	err                string
	feedback           PlaybackFeedback
	liveMu             sync.Mutex // 后台解析/缓冲阶段直接写入并按 gen 隔离，不阻塞主线程 post 通道。
	liveGen            int
	liveStage          string
	liveTried          int
	// trace 记录当前播放代的取流步骤，供详情按顺序展示；由 liveMu 保护。
	trace         []TraceStep
	traceGen      int
	gen           int // counts loads, to drop the results of stale ones
	loadCancel    context.CancelFunc
	coverCancel   context.CancelFunc
	sourceSwitch  *sourceSwitch
	playback      *playbackAttempt
	monitorCancel context.CancelFunc

	lyrics           []lyrics.Line
	lyricsSource     *music.Lyrics
	lyricsLoaded     bool
	lyricsErr        error
	lyricsGeneration uint64
	lyricsCancel     context.CancelFunc

	// pending holds a seek asked for while the track loads.
	pending time.Duration
	// A seek playing fades out, then lands, then fades in: meanwhile the
	// position is where it goes.
	seeking bool
	seekTo  time.Duration
	seekGen int

	// remote is set while the current track is a PlaybackRemote source's,
	// which plays it elsewhere: see remote.go.
	remote          *remote
	stopAfterTrack  bool
	sleepRemoteFail func(error)
	// after runs fn after d, on another goroutine; tests replace it.
	after func(d time.Duration, fn func())
	now   func() time.Time
	cmds  commands
	// The volume last asked of a remote source, and whether that's on its
	// way: guarded by cmds.mu.
	volumeAsked  int
	volumeQueued bool

	recorded string     // the track last told its source it played
	report   playReport // 当前播放的计时，结算时回传给源
	sampling bool       // 计时采样链在跑，避免重复启动

	ahead              *ahead // the next track's audio, asked for before its turn
	transition         *transitionOutput
	transitionNext     *transitionPreparation
	transitionCancel   context.CancelFunc
	transitionSequence uint64
	transitionStart    int64
	transitionOffset   time.Duration
	transitionID       uint64
	transitionDone     chan struct{}
	lineLoop           LineLoop
	lineTimer          *time.Timer
}

func New(post func(func())) *Player {
	p := &Player{post: post, at: -1, volume: 0.8, gain: 1, speed: 1}
	p.after = func(d time.Duration, fn func()) { time.AfterFunc(d, fn) }
	p.now = time.Now
	p.newOutput = func(decoder audio.Decoder) audioOutput { return audio.NewPlayer(decoder) }
	// Music, mixed far enough ahead to play on while macOS keeps the app
	// waiting, as it does while its appearance changes.
	audio.SetLatency(audio.LatencyPlayback)
	return p
}

// sync shows the system, and Changed, where playback is.
func (p *Player) sync() {
	p.scheduleLineLoop()
	if p.Changed != nil {
		defer p.Changed()
	}
	if p.track != nil {
		// 暂停后采样链会停，恢复播放从这里重新接上。
		p.sampleReport()
	}
	p.syncSystemMedia()
}

func (p *Player) ended() {
	if p.lineLoop.Lines > 0 && p.out != nil && !p.stopAfterTrack {
		if p.playing && !p.seeking {
			p.restartLineLoop()
		}
		return
	}
	p.lineLoop = LineLoop{}
	// 到达结尾就是这首歌播完了；下一首无论怎么来，这次播放先结算。
	p.checkpoint("finish", p.Position())
	p.settleReport(true)
	p.commitTransitions()
	if p.stopAfterTrack {
		p.stopAfterTrack = false
		if p.monitorCancel != nil {
			p.monitorCancel()
			p.monitorCancel = nil
		}
		if p.playback != nil {
			p.playback.completed = true
		}
		p.playing = false
		if p.out != nil {
			p.out.Pause()
		}
		p.sync()
		if p.SleepEnded != nil {
			p.SleepEnded()
		}
		return
	}
	if p.transitionNext != nil && p.transitionNext.blocked != nil {
		preparation := p.transitionNext
		failure := preparation.blocked
		source := preparation.track.Source
		p.cancelTransitionPreparation()
		p.feedback = PlaybackFeedback{Stage: "resolving"}
		// 失败的是尚未交接的下一首，提示不能作为当前曲的换源依据。
		p.setFailure(source, failure, failureTarget{entry: p.QueueEntryID(preparation.index)})
		if len(preparation.failed) >= maxConsecutiveFailures {
			p.feedback.PausedAfter = len(preparation.failed)
		}
		p.playing = false
		if p.playback != nil {
			p.playback.completed = true
		}
		if p.Failed != nil && (errors.Is(failure, music.ErrSignIn) || errors.Is(failure, music.ErrSetup)) {
			p.Failed(source, failure)
		}
		p.sync()
		return
	}
	if p.transitionNext != nil && len(p.transitionNext.failed) > 0 {
		preparation := p.transitionNext
		for position, index := range p.order {
			if index == preparation.index {
				playback := &playbackAttempt{dir: forward, skipped: len(preparation.failed), failed: preparation.failed}
				p.loadPlayback(position, len(preparation.failed), forward, true, 0, playback)
				return
			}
		}
	}
	if p.repeat == RepeatOne {
		if p.transition != nil {
			p.loadPlayback(p.at, 0, stay, true, 0, p.replayAttempt())
			return
		}
		if p.playback != nil {
			// 只有真实正常结束才开启新一遍；错误仍走原播放的最终失败分支。
			p.playback = p.replayAttempt()
		}
		p.invalidateStageTempo()
		p.stagePlaybackID++
		p.out.Seek(0)
		p.out.Play()
		p.syncSystemMedia()
		if p.playback != nil && p.playback.policy.candidate > 0 {
			p.monitorDownload(p.gen, p.out, p.stream)
		}
		return
	}
	if p.at+1 >= len(p.order) && p.feed != nil {
		p.awaitFeed()
		return
	}
	if p.at+1 >= len(p.order) && p.repeat == RepeatOff {
		if p.playback != nil {
			p.playback.completed = true
		}
		p.playing = false
		p.sync()
		return
	}
	// 预读未赶上曲尾时会重开下一曲，仍按同一个专辑接缝处理。
	if p.transition != nil && !p.chapters && p.continuousAfter(p.at) {
		p.loadPlayback(p.followingIndex(p.at), 0, forward, true, 0, &playbackAttempt{dir: forward, preserveStart: true})
		return
	}
	p.next()
}

// PlayQueue replaces the queue with tracks and plays the one at start, or the
// first after it that can play.
func (p *Player) PlayQueue(tracks []music.Track, start int) {
	if !p.intercept(tracks, start) {
		p.playQueue(tracks, start, forward)
	}
}

// PlayTrack replaces the queue with tracks and plays the one at i, the
// listener's pick: one that can't play stays, saying why, rather than another
// playing in its place.
func (p *Player) PlayTrack(tracks []music.Track, i int) {
	if !p.intercept(tracks, i) {
		p.playQueue(tracks, i, stay)
	}
}

// PlayShuffled replaces the queue with tracks in a random order, any of them
// first, and plays it with shuffle on.
func (p *Player) PlayShuffled(tracks []music.Track) {
	if p.intercept(tracks, 0) {
		return
	}
	p.shuffle = true
	p.playQueue(tracks, -1, forward)
}

// playQueue plays tracks from start; a start below 0, when shuffled, lets
// any track come first.
func (p *Player) playQueue(tracks []music.Track, start, dir int) {
	if len(tracks) == 0 {
		return
	}
	p.endRadio()
	start = min(start, len(tracks)-1)
	p.setQueue(tracks)
	if p.shuffle {
		p.shuffleOrder(start)
		start = 0
	}
	p.loadSkipping(max(start, 0), 0, dir, true, 0)
}

func (p *Player) setQueue(tracks []music.Track) {
	p.queue = append([]music.Track(nil), tracks...)
	p.resetQueueIDs()
	p.order = make([]int, len(p.queue))
	for i := range p.order {
		p.order[i] = i
	}
}

// PlayRadio plays tracks in their order, then goes on with those feed
// gives as the queue nears its end, until something else is played. The
// radio's name says which it is. feed calls got on the main thread.
func (p *Player) PlayRadio(name string, tracks []music.Track, feed func(got func([]music.Track))) {
	if len(tracks) == 0 || p.intercept(tracks, 0) {
		return
	}
	shuffle := p.shuffle
	p.shuffle = false
	p.playQueue(tracks, 0, forward)
	p.shuffle = shuffle
	p.AttachRadio(name, feed)
}

// AttachRadio makes the queue the radio name's, which feed goes on with,
// as after restoring a session that played it.
func (p *Player) AttachRadio(name string, feed func(got func([]music.Track))) {
	p.endRadio()
	p.radio, p.feed = name, feed
	// 现有队列都算这台电台的，换一批时可以被替换。
	p.ensureQueueIDs()
	if p.radioIDs == nil {
		p.radioIDs = map[uint64]bool{}
	}
	for _, id := range p.queueIDs {
		p.radioIDs[id] = true
	}
	p.refill()
	p.sync()
}

// EndRadio stops the radio playing: the song playing plays on, but the
// songs the radio queued after it go, and it adds no more.
func (p *Player) EndRadio() {
	if p.radio == "" && p.feed == nil {
		return
	}
	awaiting := p.awaiting
	p.endRadio()
	if p.at >= 0 && p.at+1 < len(p.order) {
		kept := make([]music.Track, p.at+1)
		keptIDs := make([]uint64, p.at+1)
		var failed map[int]bool
		for i, k := range p.order[:p.at+1] {
			kept[i] = p.queue[k]
			keptIDs[i] = p.QueueEntryID(k)
			if p.playback != nil && p.playback.failed[k] {
				if failed == nil {
					failed = make(map[int]bool)
				}
				failed[i] = true
			}
		}
		if p.playback != nil {
			// 截断按播放顺序重建索引，失败记录只跟随保留下来的原队列位置。
			p.playback.failed = failed
		}
		p.queue, p.order = kept, make([]int, len(kept))
		p.queueIDs = keptIDs
		for i := range p.order {
			p.order[i] = i
		}
	}
	if awaiting {
		// At its end, waiting for more: nothing plays on.
		p.playing = false
	}
	p.sync()
}

func (p *Player) endRadio() {
	p.radioGen++
	p.radio, p.feed, p.feeding, p.awaiting = "", nil, false, false
	p.radioIDs = nil
}

// Radio returns the name of the radio playing, or "".
func (p *Player) Radio() string { return p.radio }

// refill asks the radio for more once the queue is near its end.
func (p *Player) refill() {
	if p.feed == nil || p.feeding || p.at < len(p.order)-2 {
		return
	}
	p.fetchFeed()
}

// FeedMore asks the radio for a batch now, as the wall does when the camera
// reaches the last cover, rather than waiting for playback to near the end.
// Reports whether there was a radio to ask.
func (p *Player) FeedMore() bool {
	if p.feed == nil || p.feeding {
		return false
	}
	p.fetchFeed()
	return true
}

// fetchFeed asks the feed for more and appends what it gives.
func (p *Player) fetchFeed() {
	p.feeding = true
	gen := p.radioGen
	p.feed(func(more []music.Track) {
		if gen != p.radioGen {
			return
		}
		p.feeding = false
		p.appendTracks(more)
		switch {
		case !p.awaiting:
			// 续取不切歌，也要让队列和封面墙看到新条目。
			p.sync()
		case p.at+1 < len(p.order):
			p.awaiting = false
			p.load(p.at + 1)
		default:
			// The radio has nothing more: it stops at its end.
			p.awaiting, p.playing = false, false
			p.err = i18n.T("The station has nothing more right now")
			p.feedback = PlaybackFeedback{Failure: "unavailable"}
			if p.track != nil {
				p.feedback.Source = p.track.Source
			}
			p.sync()
		}
	})
}

// awaitFeed waits at the end of a radio's queue for what its feed gives.
func (p *Player) awaitFeed() {
	p.awaiting = true
	p.syncSystemMedia()
	p.refill()
}

// appendTracks adds tracks to the end of the queue, but those in it.
func (p *Player) appendTracks(tracks []music.Track) {
	type key struct{ source, id string }
	in := make(map[key]bool, len(p.queue))
	for _, t := range p.queue {
		in[key{t.Source, t.ID}] = true
	}
	for _, t := range tracks {
		if k := (key{t.Source, t.ID}); !in[k] {
			in[k] = true
			p.ensureQueueIDs()
			p.order = append(p.order, len(p.queue))
			p.queue = append(p.queue, t)
			p.nextQueueID++
			p.queueIDs = append(p.queueIDs, p.nextQueueID)
			if p.radioIDs != nil {
				p.radioIDs[p.nextQueueID] = true
			}
		}
	}
}

// shuffleOrder puts the order in a random one with first at its head, or
// with any at its head when first is below 0.
func (p *Player) shuffleOrder(first int) {
	rand.Shuffle(len(p.order), func(i, j int) { p.order[i], p.order[j] = p.order[j], p.order[i] })
	for i, v := range p.order {
		if v == first {
			p.order[0], p.order[i] = p.order[i], p.order[0]
		}
	}
}

func (p *Player) ToggleShuffle() {
	if p.chapters {
		return
	}
	p.commitTransitions()
	p.cancelTransitionPreparation()
	p.shuffle = !p.shuffle
	defer p.sync()
	if len(p.order) == 0 {
		return
	}
	cur := p.order[max(p.at, 0)]
	if p.shuffle {
		p.shuffleOrder(cur)
		p.at = 0
	} else {
		for i := range p.order {
			p.order[i] = i
		}
		p.at = cur
	}
	p.prepareTransition()
}

// ReshuffleOnSwitch reports whether a manual song change rerolls what comes
// after the current one.
func (p *Player) ReshuffleOnSwitch() bool { return p.reshuffleSwitch }

// SetReshuffleOnSwitch turns that on or off. Turning it on rerolls the songs
// after the one playing at once; turning it off leaves the order as it is.
func (p *Player) SetReshuffleOnSwitch(on bool) {
	if p.reshuffleSwitch == on {
		return
	}
	p.reshuffleSwitch = on
	// 章节队列（有声书/播客）不重排：打开开关时正在听的第 7 章之后还是第 8 章。
	if !on || p.at < 0 || !p.reshufflesOnNext() {
		return
	}
	p.commitTransitions()
	p.cancelTransitionPreparation()
	// 只换当前之后的次序：正在播的和已经播过的都留在原位。
	p.reshuffleAfter(p.at)
	p.prepareTransition()
	p.sync()
}

// reshuffleAfter shuffles the play order after position pos, keeping the
// song there, everything before it, and a run of "play next" picks right
// after it where they are.
func (p *Player) reshuffleAfter(pos int) {
	p.ensureQueueIDs()
	start := pos + 1
	for start < len(p.order) && p.pinnedIDs[p.queueIDs[p.order[start]]] {
		start++
	}
	if start+1 >= len(p.order) {
		return
	}
	rand.Shuffle(len(p.order)-start, func(i, j int) {
		i += start
		j += start
		p.order[i], p.order[j] = p.order[j], p.order[i]
	})
}

// pickAheadNext moves a random up-next entry right after the current one,
// then rerolls the rest: a manual Next picks a random song instead of the
// displayed next, and the wall shows the rerolled order. A song queued with
// Play Next plays first, as asked.
func (p *Player) pickAheadNext() {
	p.ensureQueueIDs()
	if p.at < 0 || p.at+1 >= len(p.order) {
		return
	}
	if p.pinnedIDs[p.queueIDs[p.order[p.at+1]]] {
		return
	}
	k := p.at + 1 + rand.IntN(len(p.order)-p.at-1)
	if k != p.at+1 {
		v := p.order[k]
		copy(p.order[p.at+2:k+1], p.order[p.at+1:k])
		p.order[p.at+1] = v
	}
	p.reshuffleAfter(p.at + 1)
}

func (p *Player) CycleRepeat() {
	if p.chapters {
		return
	}
	p.commitTransitions()
	p.cancelTransitionPreparation()
	p.repeat = (p.repeat + 1) % 3
	p.prepareTransition()
	p.sync()
}

// Current returns the track playing or loading, or nil.
func (p *Player) Current() *music.Track { return p.track }

// Queue returns the tracks queued, in the order they were given.
func (p *Player) Queue() []music.Track { return p.queue }

// Playing reports what the listener wants: false while paused.
func (p *Player) Playing() bool { return p.playing }

// Remote reports whether the current track is played by a remote source.
func (p *Player) Remote() bool {
	if p.remote != nil {
		return true
	}
	if p.track != nil {
		if src := p.sourceOf(p.AudioTrack()); src != nil && src.Info().Playback == music.PlaybackRemote {
			return true
		}
	}
	return false
}

// StopAfterTrack reports whether playback will pause at the end of the current track.
func (p *Player) StopAfterTrack() bool { return p.stopAfterTrack }

// SetStopAfterTrack enables or disables pausing at the end of the current track.
func (p *Player) SetStopAfterTrack(stop bool) {
	if p.stopAfterTrack == stop {
		return
	}
	p.stopAfterTrack = stop
	if stop {
		// 阻止已准备或即将开始的交叉淡化把下一首提前混入。
		p.cancelTransitionPreparation()
	} else {
		p.prepareTransition()
	}
}

// PauseForSleep pauses playback for the sleep timer, keeping local pause fade
// settings and calling onRemoteFail if a remote pause command fails.
func (p *Player) PauseForSleep(onRemoteFail func(error)) {
	p.cancelPending()
	if !p.playing {
		return
	}
	if p.remote != nil {
		if p.remote.started {
			p.remotePause(onRemoteFail)
			return
		}
		p.sleepRemoteFail = onRemoteFail
		p.playing = false
		p.sync()
		return
	}
	if p.out == nil && !p.loading {
		// 电台续播等待期间没有激活输出，直接停播而不能重走开播分支。
		p.playing = false
		p.awaiting = false
		p.sync()
		return
	}
	p.TogglePlay()
}

// Loading reports whether the current track is still loading.
// Loading reports whether the current track is on its way: loading, or
// waiting for the next of its bytes, after a seek past what has come in.
func (p *Player) Loading() bool {
	return p.loading || p.awaiting || p.watch != nil && p.watch.starved()
}

// Ready reports whether the current track has loaded, to play.
func (p *Player) Ready() bool { return p.out != nil || p.remote != nil && p.remote.started }

// Err returns why the current track did not play, or "".
func (p *Player) Err() string { return p.err }

// Stream returns what the current track streams, once loaded, or nil.
func (p *Player) Stream() *music.Stream { return p.info }

// AudioFormat 从当前解码器取原始格式和采样率，不能拿过渡混音器固定的 48 kHz 当成音源采样率。
func (p *Player) AudioFormat() (format string, hz int) {
	if p.stream == nil {
		return "", 0
	}
	hz = p.stream.SampleRate()
	for source := p.stream; ; {
		switch s := source.(type) {
		case *preparedStream:
			source = s.stream
		case *silenceTrimStream:
			source = s.stream
		case *mp3Stream:
			return "MP3", hz
		case *oggStream:
			return "Ogg Vorbis", hz
		case *wavStream:
			return "WAV", hz
		case *adtsStream:
			return "AAC", hz
		case *decodedStream:
			return s.format, hz
		default:
			return "", hz
		}
	}
}

func (p *Player) Shuffle() bool      { return p.shuffle }
func (p *Player) Repeat() RepeatMode { return p.repeat }

// Lyrics returns the current track's lyrics, and whether they have loaded.
func (p *Player) Lyrics() ([]lyrics.Line, bool) { return p.lyrics, p.lyricsLoaded }

// LyricsFailed 区分请求失败与已加载但没有歌词的曲目。
func (p *Player) LyricsFailed() bool { return p.lyricsErr != nil && !p.LyricsUnsupported() }

func (p *Player) LyricsUnsupported() bool { return errors.Is(p.lyricsErr, music.ErrUnsupported) }

func (p *Player) clearLyrics() {
	if p.lyricsCancel != nil {
		p.lyricsCancel()
		p.lyricsCancel = nil
	}
	p.lyrics, p.lyricsSource, p.lyricsLoaded, p.lyricsErr = nil, nil, false, nil
}

// LyricsSource 返回当前有效歌词，不暴露解析器内部的可变切片。
func (p *Player) LyricsSource() (*music.Lyrics, bool) {
	if p.lyricsSource == nil {
		return nil, p.lyricsLoaded
	}
	source := *p.lyricsSource
	source.Lines = append([]music.LyricLine(nil), source.Lines...)
	for i := range source.Lines {
		source.Lines[i].Words = append([]music.LyricWord(nil), source.Lines[i].Words...)
	}
	return &source, p.lyricsLoaded
}

// 只重载歌词，不重启音频或改变播放位置。
func (p *Player) ReloadLyrics() {
	if p.track == nil {
		return
	}
	p.clearLyrics()
	p.loadLyrics(p.gen, p.sourceOf(p.track), *p.track)
	p.sync()
}

// Downloaded returns the share of the current track downloaded so far, or
// false before it has started to.
func (p *Player) Downloaded() (float64, bool) {
	if p.stream == nil {
		return 0, false
	}
	dl, _ := p.stream.source()
	return dl.Progress(), true
}

// PlayOrder returns the queue's indices in play order, and where the
// current track is among them, -1 for none.
func (p *Player) PlayOrder() ([]int, int) { return p.order, p.at }

func (p *Player) Next() {
	if p.chapters && p.at+1 >= len(p.order) {
		return
	}
	p.commitTransitions()
	// 手动切歌才随机挑下一首；自然播完仍按墙上显示的次序走。
	if p.reshufflesOnNext() && p.at >= 0 && p.at+1 < len(p.order) {
		p.cancelTransitionPreparation()
		p.pickAheadNext()
	}
	p.next()
}

// reshufflesOnNext 决定手动切歌要不要随机重排待播。
// 「切歌时重排」是给歌单的；有声书和播客的章节有固定先后，下一集必须是下一集，
// 否则听第 7 章按一下下一首会随机跳到第 44 章。
func (p *Player) reshufflesOnNext() bool {
	return p.reshuffleSwitch && (p.track == nil || p.track.ShowID == "")
}

// SkipPreview 只读手动切歌的目标，不预取音频或抽签。单曲循环和播完停止只约束自然连播。
// 返回 nil 时，random 区分点击时才抽取的歌曲和暂时没有目标的情况。
func (p *Player) SkipPreview(previous bool) (track *music.Track, random bool) {
	if p.track == nil || p.at < 0 || p.at >= len(p.order) {
		return nil, false
	}
	var at int
	if previous {
		if p.chapters && p.at == 0 {
			return nil, false
		}
		at = p.previousPosition()
	} else {
		if p.chapters && p.at+1 >= len(p.order) {
			return nil, false
		}
		// 插队项优先，或只剩一项可选时，重排也不会改变这一次切歌。
		if p.reshufflesOnNext() && p.at+2 < len(p.order) && !p.Inserted(p.QueueEntryID(p.order[p.at+1])) {
			return nil, true
		}
		at = p.nextPosition()
	}
	if at < 0 || at == p.at {
		return nil, false
	}
	return &p.queue[p.order[at]], false
}

func (p *Player) previousPosition() int {
	if p.at <= 0 {
		return len(p.order) - 1
	}
	return p.at - 1
}

// 队尾电台要等新一批节目；预览不应提前触发补歌。
func (p *Player) nextPosition() int {
	at := p.at + 1
	// 预加载失败时当前曲还是刚播完的歌。手动下一首接在失败段之后，插队则以新顺序为准。
	if n := p.feedback.PausedAfter; n > 0 && p.feedback.FailedAhead() && len(p.order) > n && !p.reshufflesOnNext() {
		last := (p.at + n) % len(p.order)
		if p.QueueEntryID(p.order[last]) == p.feedback.target.entry {
			at = last + 1
		}
	}
	if at >= len(p.order) {
		if p.feed != nil {
			return -1
		}
		at = 0
	}
	return at
}

func (p *Player) next() {
	if len(p.order) == 0 {
		return
	}
	at := p.nextPosition()
	if at < 0 {
		p.stopForFeed()
		p.awaitFeed()
		return
	}
	p.loadSkipping(at, 0, forward, true, 0)
}

// Prev plays the track before this one, however far this one has played:
// once a few seconds in, going back to its start only kept the listener
// pressing twice.
func (p *Player) Prev() {
	if p.chapters && p.at <= 0 {
		return
	}
	p.commitTransitions()
	if len(p.order) == 0 {
		return
	}
	// One that can't play is passed going back, as going forward.
	p.loadSkipping(p.previousPosition(), 0, back, true, 0)
}

// Jump plays the queue's track i, the listener's pick: one that can't play
// stays, saying why.
func (p *Player) Jump(i int) {
	p.commitTransitions()
	for k, v := range p.order {
		if v == i {
			if p.reshufflesOnNext() && p.at >= 0 && k != p.at {
				// 选中的歌先播，随后重排它后面的待播；已播前缀和上一首不动。
				p.cancelTransitionPreparation()
				if k > p.at {
					v := p.order[k]
					copy(p.order[p.at+2:k+1], p.order[p.at+1:k])
					p.order[p.at+1] = v
					k = p.at + 1
				}
				p.reshuffleAfter(k)
			}
			p.loadSkipping(k, 0, stay, true, 0)
			return
		}
	}
}

// Reload reapplies source settings without starting a new song playback.
func (p *Player) Reload() {
	p.commitTransitions()
	if p.track == nil || p.at < 0 || p.at >= len(p.order) {
		return
	}
	if p.playback != nil {
		// 重载是用户要求的新解析，不是新一遍播放；已用机会保留，旧恢复截止不继承。
		p.playback.dir, p.playback.skipped = stay, 0
		p.playback.recovery = nil
		if p.playback.completed {
			// 末尾没有可准备的首帧；释放旧音频但保留结束位置，等明确重播再解析。
			from := p.Position()
			p.stop()
			p.pending = from
			return
		}
	}
	p.loadPlayback(p.at, 0, stay, p.playing, p.Position(), p.playback)
}

// TogglePlay pauses, fading out, or plays, fading in.
func (p *Player) TogglePlay() {
	p.cancelPending()
	if !p.playing && p.track != nil && p.BeforeResume != nil {
		track, gen := p.track, p.gen
		if p.BeforeResume(*track, func() {
			if track == p.track && gen == p.gen && !p.playing {
				p.toggleLocal()
			}
		}) {
			return
		}
	}
	p.toggleLocal()
}

func (p *Player) toggleLocal() {
	p.commitTransitions()
	if !p.playing && p.feedback.FailedAhead() {
		p.RetryCurrent(p.gen)
		return
	}
	if p.remote != nil && p.remote.started {
		p.remoteToggle()
		return
	}
	if p.out == nil {
		switch {
		case p.loading:
			if p.loadCancel != nil && p.playing {
				// 暂停是取消本轮，不是一次来源失败；保留本项和恢复位置。
				p.loadCancel()
				p.loadCancel = nil
				p.gen++
				p.loading, p.playing = false, false
				p.feedback = PlaybackFeedback{}
				p.sync()
				return
			}
			// It plays once loaded, or not.
			p.playing = !p.playing
			p.sync()
		case len(p.order) > 0:
			from := p.pending
			// 手动续播沿用已用机会，只有真实正常结束后的明确重播才从头开始新一遍。
			if p.playback != nil {
				if p.playback.completed {
					p.playback = p.replayAttempt()
					p.stagePlaybackID++
					from = 0
				} else {
					p.playback.dir, p.playback.skipped = stay, 0
					p.playback.recovery = nil
				}
			}
			p.loadPlayback(max(p.at, 0), 0, stay, true, from, p.playback)
		}
		return
	}
	out := p.out
	if p.playing {
		p.checkpoint("pause", p.Position())
		if p.transition != nil {
			p.transition.setAllowed(false)
			// 已听到两路混音但末句还没唱完时，暂停应冻结原交叉，不能从旧曲重开。
			if !p.transition.startedID(p.transitionID) && (p.transitionNext == nil || p.transitionNext.handoff == nil) {
				position := p.Position()
				p.loadPlayback(p.at, 0, stay, false, position, p.playback)
				return
			}
		}
		// 暂停立即隔离旧检测回调；续播不能继承暂停期间累计的停滞时间。
		if p.monitorCancel != nil {
			p.monitorCancel()
			p.monitorCancel = nil
		}
		p.playing = false
		p.fade.fade(0, p.pauseFadeDuration(), func() {
			p.post(func() {
				if p.out == out && !p.playing {
					out.Pause()
					p.sync()
				}
			})
		})
		p.sync()
		return
	}
	// 正常播完后从头播放属于新一遍；普通暂停续播仍保留已用的恢复机会。
	if p.playback != nil {
		if p.playback.completed {
			if p.transition != nil {
				p.loadPlayback(p.at, 0, stay, true, 0, p.replayAttempt())
				return
			}
			p.playback = p.replayAttempt()
			p.invalidateStageTempo()
			p.stagePlaybackID++
			out.Seek(0)
		} else {
			p.playback.dir, p.playback.skipped = stay, 0
			p.playback.recovery = nil
		}
	}
	p.playing = true
	if p.transition != nil {
		p.transition.setAllowed(true)
	} else {
		p.record()
	}
	if !p.seeking && !out.Playing() {
		out.Play()
	}
	if p.playback != nil && p.playback.policy.candidate > 0 {
		p.monitorDownload(p.gen, out, p.stream)
	}
	p.fade.fade(1, p.playFadeDuration(), nil)
	p.prepareTransition()
	p.sync()
}

func (p *Player) PauseForPreview() {
	if p.playing {
		p.TogglePlay()
	}
	if !p.playing && p.out != nil {
		// 试听紧接着起音，不能等常规淡出，也不能让待完成的定位重新起播。
		p.fade.attach(p.out, 0)
		p.out.Pause()
	}
}

// seekGap is how long a seek waits for what plays to fade out, which the
// audio player does over 5 ms, as it pauses: within the next buffer or
// two it sends the system.
const seekGap = 30 * time.Millisecond

// Seek moves to t. Playing, it pauses and plays again around the jump,
// which the audio player fades over a few milliseconds, rather than
// cutting from one sound to the other with a click.
// SeekRev 在播放位置被显式改变（Seek/Hold）时递增，视图据此知道要重画。
func (p *Player) SeekRev() int { return p.seekGen }

func (p *Player) Seek(t time.Duration) {
	p.CancelSourceSwitch()
	if p.lineLoop.Lines > 0 && (t < p.lineLoop.Start || t >= p.lineLoop.End) {
		p.StopLineLoop()
	}
	p.cancelPending()
	p.commitTransitions()
	// 听众自己选了位置，报告不再拿起播点兜底。
	p.playFrom = 0
	p.checkpoint("seek", t)
	if p.playback != nil {
		// 定位延续本次播放；过渡路径也必须先清除完成标记，避免续播又回到曲首。
		p.playback.completed = false
	}
	if p.transition != nil {
		// 网络解码可能正等待数据；通过原加载路径重新定位，先取消旧流以唤醒等待线程。
		p.loadPlayback(p.at, 0, stay, p.playing, t, p.playback)
		return
	}
	p.invalidateStageTempo()
	if p.remote != nil && p.remote.started {
		p.remoteSeek(t)
		return
	}
	if p.out == nil {
		p.pending = t
		// 等待解码时也要通知视图，暂停中的歌词没有播放时钟驱动。
		if p.Changed != nil {
			p.Changed()
		}
		return
	}
	out := p.out
	// One past what has come in waits for it: a frame once that would show.
	p.after(seekGap+starvedAfter+20*time.Millisecond, func() { p.post(func() {}) })
	// Paused, it jumps at once; but a seek on its way paused it only for
	// the jump, and this one takes its place, playing on from there.
	if !out.Playing() && !p.seeking {
		out.Seek(t)
		p.sync()
		return
	}
	p.seekGen++
	gen := p.seekGen
	p.seeking, p.seekTo = true, t
	out.Pause()
	time.AfterFunc(seekGap, func() {
		p.post(func() {
			if gen != p.seekGen || p.out != out {
				return
			}
			p.seeking = false
			out.Seek(t)
			if p.playing || !p.fade.silent() {
				out.Play()
			}
			p.sync()
			p.prepareTransition()
		})
	})
	p.sync()
}

func (p *Player) SetVolume(v float64) {
	p.volume = v
	p.applyGain()
	if p.remote != nil {
		p.remoteVolume(v)
	}
}

// SetSpeed 设置内容时间的播放倍率（0.5–3）。变速要重建解码器，当前曲目
// 会从同一内容位置重新接入，进度条和续播秒数因此不会跳。
func (p *Player) SetSpeed(v float64) {
	if math.IsNaN(v) || v <= 0 {
		return
	}
	v = min(max(v, 0.5), 3)
	if v == p.speed {
		return
	}
	position := p.Position()
	p.speed = v
	// 远控播放器的速度由远端决定；本地只记住下次播放用的倍率。
	if p.out == nil || p.remote != nil && p.remote.started {
		return
	}
	if p.lineLoop.Lines > 0 || p.playback != nil && (p.playback.audio != nil || p.playback.preserveStart) {
		p.loadPlayback(p.at, 0, stay, p.playing, position, p.playback)
		return
	}
	p.loadSkipping(p.at, 0, forward, p.playing, position)
}

// Speed is the content-time playback rate, 1 for normal.
func (p *Player) Speed() float64 { return p.speed }

// applyGain sets the volume of what plays: the listener's, which the ear
// hears in powers, and the track's gain, if normalizing.
func (p *Player) applyGain() {
	g := p.volume * p.volume
	if p.transition != nil {
		gain := 1.0
		if p.Normalize != nil && p.Normalize() {
			gain = p.gain
		}
		p.transition.setGain(p.transitionID, gain)
		p.fade.setGain(g)
		return
	}
	if p.Normalize != nil && p.Normalize() {
		g *= p.gain
	}
	p.fade.setGain(g)
}

// normPreamp lifts normalized tracks, which their gains bring to the quiet
// loudness of ReplayGain, nearer to how loud music plays elsewhere.
const normPreamp = 4

// normGain is the gain that brings a track as loud as others, as its source
// measured it, but never so loud that its peaks would clip.
func normGain(st *music.Stream) float64 {
	if st == nil || st.Gain == 0 && st.Peak == 0 {
		return 1
	}
	g := math.Pow(10, (st.Gain+normPreamp)/20)
	if st.Peak > 0 {
		g = min(g, 1/st.Peak)
	}
	return g
}

func (p *Player) Position() time.Duration {
	switch {
	case p.remote != nil && p.remote.started:
		return p.remotePosition()
	case p.out == nil:
		return p.pending
	case p.seeking:
		return p.seekTo
	}
	position := p.out.Position()
	if p.transition != nil {
		position -= time.Duration(p.transitionStart) * time.Second / 48000
		frame := int64(math.Round(position.Seconds() * 48000))
		position = time.Duration(p.transition.sourceFrameOf(p.transitionID, max(frame, 0))) * time.Second / 48000
		position += p.transitionOffset
	}
	return max(position, 0)
}

func (p *Player) Duration() time.Duration {
	switch {
	case p.track == nil:
		return 0
	case p.remote != nil && p.remote.duration > 0:
		return p.remote.duration
	}
	if p.transition != nil {
		if frames := p.transition.lengthOf(p.transitionID); frames >= 0 {
			// 恢复流从中途开始，但进度条总长仍属于已提交的完整歌曲。
			return time.Duration(frames)*time.Second/48000 + p.transitionOffset
		}
	}
	if duration := measuredChapterDuration(*p.track, p.stream); duration > 0 {
		return duration
	}
	if tr := p.AudioTrack(); tr.Duration > 0 || p.out == nil {
		return tr.Length()
	}
	return p.out.Duration() // a source that didn't say
}

// 番茄章节用完整音轨的时间轴与其他端同步，目录时长可能按字数估算。
func measuredChapterDuration(track music.Track, source stream) time.Duration {
	if track.Source == listening.Source && track.ShowID != "" && source != nil {
		if frames := trustedStreamLength(source); frames > 0 {
			return time.Duration(frames) * time.Second / time.Duration(source.SampleRate())
		}
	}
	return 0
}

// Levels returns the spectrum of what plays now.
func (p *Player) Levels() ([Bands]float32, bool) {
	if p.stream == nil || p.out == nil || !p.playing {
		return [Bands]float32{}, false
	}
	_, spec := p.stream.source()
	frame := int64(p.Position().Seconds() * float64(p.stream.SampleRate()))
	return spec.at(frame)
}

// StageLevelsAt 让舞台用同一个媒体时间绘制歌词和频谱；暂停可读，定位未完成时不读旧数据。
func (p *Player) StageLevelsAt(pos time.Duration) ([Bands]float32, bool) {
	if p.stream == nil || p.out == nil || p.seeking || p.Remote() {
		return [Bands]float32{}, false
	}
	_, spec := p.stream.source()
	if spec == nil {
		return [Bands]float32{}, false
	}
	return spec.at(int64(pos.Seconds() * float64(p.stream.SampleRate())))
}

func (p *Player) stop() {
	p.cancelLineTimer()
	p.cancelPending()
	p.CancelSourceSwitch()
	// 停止不需要重建未听到的缓冲，直接关闭输出先唤醒任何等待网络的解码。
	if p.transition != nil {
		p.transition.Close()
	}
	if p.transitionCancel != nil {
		p.transitionCancel()
		p.transitionCancel = nil
	}
	if p.transitionNext != nil && p.transitionNext.cancel != nil {
		p.transitionNext.cancel()
	}
	p.transitionNext = nil
	if p.transitionDone != nil {
		close(p.transitionDone)
		p.transitionDone = nil
	}
	if p.transition != nil {
		p.transition = nil
		p.transitionStart = 0
		p.transitionID = 0
		p.transitionOffset = 0
	}
	if p.monitorCancel != nil {
		p.monitorCancel()
		p.monitorCancel = nil
	}
	if p.loadCancel != nil {
		p.loadCancel()
		p.loadCancel = nil
	}
	if out := p.out; out != nil {
		// Paused first, it fades out over a few milliseconds, rather than
		// stopping with a click.
		out.Pause()
		time.AfterFunc(100*time.Millisecond, out.Close)
	}
	p.out, p.stream, p.watch, p.info, p.remote = nil, nil, nil, nil, nil
	p.seeking = false
	p.fade.attach(nil, 1)
}

// Which way a load goes past a track that can't play: on to the next, back to
// the one before, or nowhere, staying on it to say why.
const (
	forward = 1
	back    = -1
	stay    = 0
)

// load plays the track at order[at], skipping those that cannot play.
func (p *Player) load(at int) {
	p.loadSkipping(at, 0, forward, true, 0)
}

// stopForFeed stops what plays, at the end of a radio's queue, while its feed
// gives more.
func (p *Player) stopForFeed() {
	p.lineLoop = LineLoop{}
	if was := p.remote; was != nil && was.started && p.playing {
		p.command(was.src, was.src.RemotePause)
	}
	p.stop()
}

// sourceOf returns the source of track t, or nil if it's gone.
func (p *Player) sourceOf(t *music.Track) music.Source {
	if p.Source == nil {
		return nil
	}
	return p.Source(t.Source)
}

// record tells the source of the current track, if it wants to know, that it
// plays, once for each time it's played.
func (p *Player) record() {
	if p.track == nil || !p.playing {
		return
	}
	if p.playback != nil && p.playback.recorded {
		return
	}
	key := p.track.Source + "\x00" + p.track.ID
	if key == p.recorded {
		return
	}
	p.recorded = key
	if p.playback != nil {
		p.playback.recorded = true
	}
	// 开播先结算上一首；上报结束的源不一定也实现 Recorder，两者分开判断。
	p.beginReport()
	p.checkpoint("start", max(p.Position(), p.playFrom))
	if src, ok := p.sourceOf(p.track).(music.Recorder); ok && (p.Record == nil || p.Record(p.track.Source)) {
		t := *p.track
		done := p.PlayedDone
		go func() {
			src.Played(t)
			if done != nil {
				done(t)
			}
		}()
	}
}

// loadSkipping loads the track at order[at], to play or not, from from,
// skipping those that cannot play the way dir goes: skipped of them so far.
func (p *Player) loadSkipping(at, skipped, dir int, play bool, from time.Duration) {
	if p.chapters {
		dir = stay
	}
	p.loadPlayback(at, skipped, dir, play, from, nil)
}

func (p *Player) beginPlayback(at int, play bool, from time.Duration, playback *playbackAttempt, t music.Track, src music.Source) int {
	// 切歌那一帧的位置先算给上一首，结算时不会漏掉最后不到一秒。
	if p.playing && p.out != nil && !p.report.done && playback != p.playback {
		p.checkpoint("switch", p.Position())
	}
	p.report.tick(p.Position(), p.playing)
	if playback != p.playback {
		p.lineLoop = LineLoop{}
		p.stagePlaybackID++
	}
	// 重建音频流只清除待应用的节奏，不重开本次播放的自动换样式额度。
	p.stageTempoRevision++
	if was := p.remote; was != nil && was.started && p.playing && (src == nil || src.Info().ID != was.src.Info().ID) {
		// Whatever plays next isn't its to play.
		p.command(was.src, was.src.RemotePause)
	}
	p.stop()
	p.sleepRemoteFail = nil
	p.gen++
	gen := p.gen
	p.resetTrace(gen)
	p.playback = playback
	p.at = at
	p.track = &t
	p.loading, p.playing, p.err = true, play, ""
	p.feedback = PlaybackFeedback{Stage: "resolving"}
	if playback.recovery != nil {
		p.feedback.Stage = "recovering"
	}
	p.setLiveFeedback(gen, p.feedback.Stage, 0)
	p.awaiting = false
	p.clearLyrics()
	p.pending = from
	// 起播瞬间输出还没定位，结算要用请求的位置兜底，别把续播点写成 0。
	p.playFrom = from
	if !playback.recorded {
		p.recorded = ""
	}
	return gen
}

func (p *Player) publishTrack(gen int, src music.Source, t *music.Track) {
	p.refill()
	p.loadCover(gen, t)
	p.loadLyrics(gen, src, *t)
}

func (p *Player) loadPlayback(at, skipped, dir int, play bool, from time.Duration, playback *playbackAttempt) {
	if playback == nil {
		playback = &playbackAttempt{dir: dir, skipped: skipped}
	}
	t := p.queue[p.order[at]]
	// 音源记住的续播点：调用方没指定起点时，从曲目自带的 StartAt 开始。
	if from == 0 && t.StartAt > 0 && playback.audio == nil {
		from = time.Duration(t.StartAt) * time.Millisecond
	}
	original := t
	if playback.audio != nil {
		t = *playback.audio
	}
	src := p.sourceOf(&t)
	gen := p.beginPlayback(at, play, from, playback, original, src)
	p.syncSystemMedia()
	p.publishTrack(gen, p.sourceOf(p.track), p.track)
	looping := p.lineLoop.Lines > 0
	// 队列和当前曲目已切换，封面墙等视图无需等到音频解析完成。
	if p.Changed != nil {
		p.Changed()
	}

	if src != nil && src.Info().Playback == music.PlaybackRemote {
		p.feedback.Stage = "remote"
		p.loadRemote(gen, src, at, skipped, dir, play, from)
		return
	}
	quality := p.RequestedQuality()
	if playback.audio != nil && playback.reopenQuality != "" {
		quality = playback.reopenQuality
	}
	pre := p.takeAhead(t, quality)
	fresh := playback.audio != nil
	trim := p.Transitions != nil && !looping && !p.chapters && t.ShowID == "" && p.transitionSettings().Crossfade
	preserveEnd := p.continuousAfter(at)
	go func() {
		var info *music.Stream
		var s stream
		var err error
		info, s, err = p.openWithFeedback(context.Background(), src, t, quality, pre, func() {
			p.setLiveStage(gen, "buffering")
		}, func(step TraceStep) {
			p.noteTrace(gen, step)
		}, fresh)
		if err == nil && trim {
			s, err = trimSilenceStream(s, playback.preserveStart, preserveEnd)
		}
		if err == nil && p.Transitions != nil {
			trimmedFrom := max(from-silenceTrimOffset(s), 0)
			var prepared stream
			prepared, err = prepareStream(context.Background(), s, trimmedFrom)
			if err == nil {
				s = prepared
			} else {
				s.Close()
			}
		}
		p.post(func() {
			if gen != p.gen {
				if s != nil {
					s.Close()
				}
				return
			}
			p.loading = false
			if err != nil {
				p.loadFailed(t.Source, err, skipped, dir)
				return
			}
			if err := p.startLoaded(context.Background(), gen, s, info, quality, nil); err != nil {
				s.Close()
				p.stop()
				p.loadFailed(t.Source, err, skipped, dir)
			}
		})
	}()
}

// startLoaded 只在主线程安装已核验的流；协作调用在原截止内等待此处执行。
func (p *Player) startLoaded(ctx context.Context, gen int, s stream, info *music.Stream, quality string, handoff func(func() error) error) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.stream, p.info = s, info
	setStreamTempoEnabled(s, p.stageTempoEnabled)
	p.gain = normGain(info)
	watch := &watched{stream: s, now: p.now, ended: func() { p.post(func() {}) }, failed: make(chan error, 1)}
	p.watch = watch
	from := p.pending
	trimOffset := silenceTrimOffset(s)
	trimmedFrom := max(from-trimOffset, 0)
	var decoder audio.Decoder = watch
	// 区间内只重用本曲的解码流，不混入下一首，也不把定位后的起点当作新的曲首。
	if p.Transitions != nil && p.lineLoop.Lines == 0 {
		// 定位先于输出构造；原生输出会立即预读，不能让未激活的恢复流先返回 EOF。
		positioned := newTransitionDecoder(watch)
		if trimmedFrom > 0 {
			frame := int64(trimmedFrom) * 48000 / int64(time.Second)
			if prepared, ok := s.(*preparedStream); ok {
				frame = prepared.frame * 48000 / int64(prepared.SampleRate())
			}
			if failure := positioned.SetPosition(frame); failure != nil {
				return failure
			}
			positioned.origin = frame
		}
		buffer := newTransitionBuffer(positioned)
		// 第一首也要分析节拍，否则第一次交叉淡化没有 A 尾的节奏可用。
		if settings := p.transitionSettings(); settings.Crossfade && settings.AutoMix {
			buffer.setTempoEnabled(true)
		}
		p.transition = newTransitionOutput(buffer)
		p.transitionID, p.transitionStart = 0, 0
		p.transitionOffset = max(from, trimOffset)
		decoder = p.transition
	}
	factory := p.newOutput
	if factory == nil {
		factory = func(decoder audio.Decoder) audioOutput { return audio.NewPlayer(decoder) }
	}
	if speed := p.speed; speed != 1 {
		build := factory
		factory = func(decoder audio.Decoder) audioOutput {
			return &speedOutput{audioOutput: build(newSpeedDecoder(decoder, speed)), speed: speed}
		}
	}
	out := factory(decoder)
	p.out = out
	defer func() {
		if err != nil {
			// 只撤回本候选，不能调用 stop 取消整轮；下一来源仍使用原预算和定位。
			out.Close()
			if p.out == out {
				p.out, p.stream, p.watch, p.info = nil, nil, nil, nil
				p.pending = from
				p.fade.attach(nil, 1)
			}
		}
	}()
	// From its middle, as a session picked up again, it fades in.
	level := 1.0
	if from > 0 || p.Transitions != nil && p.playFadeDuration() > 0 {
		level = 0
	}
	p.fade.attach(out, level)
	p.applyGain()
	if err := ctx.Err(); err != nil {
		return err
	}
	out.OnEnd(func() {
		p.post(func() {
			if gen == p.gen && p.out == out {
				if p.transition != nil {
					p.commitTransitions()
					return
				}
				if failure := watch.failure(); failure != nil && handoff == nil && p.FindReplacement != nil && p.playing {
					from, source := p.Position(), p.AudioTrack().Source
					p.stop()
					p.pending = from
					p.loadFailed(source, failure, 0, stay)
					return
				}
				if handoff != nil && watch.failure() != nil {
					// 由监控统一固定检测快照，结束回调不能另起一套时间规则。
					return
				}
				p.ended()
			}
		})
	})
	if from > 0 && p.transition == nil {
		position := from
		if prepared, ok := s.(*preparedStream); ok {
			// 准备阶段向下取整到样本；交接使用同一帧，不能四舍五入后重新估算定位。
			position = time.Duration(prepared.frame) * time.Second / time.Duration(prepared.SampleRate())
		}
		out.Seek(position)
	}
	// 主线程已进入回调也不代表及时开播，设备准备与定位后仍须重查原截止。
	if err := ctx.Err(); err != nil {
		return err
	}
	start := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if p.playing {
			out.Play()
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		return nil
	}
	if handoff != nil {
		err = handoff(start)
	} else {
		err = start()
	}
	if err != nil {
		return err
	}
	if p.playing {
		if p.playback != nil {
			// 成功开播截断连续失败链，但同一次播放的恢复机会不能因此返还。
			p.playback.skipped = 0
			p.playback.failed = nil
		}
		p.fade.fade(1, p.playFadeDuration(), nil)
		if p.transition == nil {
			p.record()
		}
	}
	// 正常加载与交叉淡化交接一致，记住核验后的录音身份，供单曲设置和会话恢复使用。
	if info != nil && info.PlaybackID != "" && p.track != nil && p.at >= 0 && p.at < len(p.order) {
		if actual := p.AudioTrack(); actual != p.track {
			actual.PlaybackID = info.PlaybackID
		} else if queued := p.order[p.at]; queued >= 0 && queued < len(p.queue) {
			p.track.PlaybackID = info.PlaybackID
			p.queue[queued].PlaybackID = info.PlaybackID
		}
	}
	p.pending = 0
	p.sync()
	if p.transition != nil {
		p.watchTransitions(gen, out)
	}
	// 预取的是下一项，不能继承上一项的单曲档位。
	if p.playback != nil && p.playback.quality != "" {
		// 仅把插件支持的请求档位用于重取，未知标签不能原样发回插件。
		if info != nil && slices.Contains(music.Qualities, info.Quality) {
			p.playback.reopenQuality = info.Quality
		}
		quality = p.defaultQuality()
	}
	p.getAhead(quality)
	p.prepareTransition()
	return nil
}

type lyricResult struct {
	raw      *music.Lyrics
	lines    []lyrics.Line
	err      error
	override bool
}

func (p *Player) loadLyrics(gen int, src music.Source, t music.Track) {
	expected := p.playback
	p.lyricsGeneration++
	revision := p.lyricsGeneration
	override := p.lyricOverride(t)
	go func() {
		source := override
		var err error
		if source == nil {
			if src == nil || !src.Can("lyrics") {
				err = music.ErrUnsupported
			} else {
				source, err = src.Lyrics(t.ID)
			}
		}
		result := parseLyricResult(source, err, override != nil)
		p.post(func() { p.publishLyrics(gen, expected, revision, t, result) })
	}()
}

func (p *Player) lyricOverride(t music.Track) *music.Lyrics {
	if p.LyricsOverride != nil {
		return p.LyricsOverride(t)
	}
	return nil
}

func parseLyricResult(source *music.Lyrics, err error, override bool) *lyricResult {
	if err != nil {
		return &lyricResult{err: err}
	}
	return &lyricResult{raw: source, lines: lyrics.FromSource(source), override: override}
}

func (p *Player) publishLyrics(gen int, expected *playbackAttempt, revision uint64, t music.Track, r *lyricResult) {
	current := func() bool { return gen == p.gen && p.playback == expected && revision == p.lyricsGeneration }
	if !current() {
		return
	}
	publish := func(raw *music.Lyrics, parsed []lyrics.Line, failure error) {
		p.lyrics, p.lyricsSource = parsed, raw
		p.lyricsLoaded, p.lyricsErr = true, failure
		if p.Changed != nil {
			p.Changed()
		}
	}
	publish(r.raw, r.lines, r.err)
	// 空的覆盖也是用户选择（纯音乐）。同一首歌重载后，上一轮的网络结果也必须丢弃。
	if !r.override && p.MatchLyrics != nil && current() {
		p.lyricsCancel = p.MatchLyrics(t, r.lines, func(raw *music.Lyrics, parsed []lyrics.Line) {
			if current() && len(parsed) > 0 {
				publish(raw, parsed, nil)
			}
		})
	}
}

// 普通连播和交叉淡化共用上限，避免音源异常时把整张歌单逐个试完。
const maxConsecutiveFailures = 3

// loadFailed says why the current track can't play, and skips it the way
// dir goes, unless it stays, nothing in the queue can play, or the listener has
// to do something first, which would stop the next track too.
func (p *Player) loadFailed(source string, err error, skipped, dir int) {
	if p.chapters {
		dir = stay
		if p.ChapterFailed != nil && p.track != nil {
			p.ChapterFailed(*p.track, err)
		}
	}
	p.setFailure(source, err, p.currentFailureTarget())
	needsAction := errors.Is(err, music.ErrSignIn) || errors.Is(err, music.ErrSetup)
	notify := func() {
		if needsAction && p.Failed != nil {
			p.Failed(source, err)
		}
	}
	if p.playing && p.FindReplacement != nil && !p.chapters && !p.Remote() && p.track.ShowID == "" {
		p.rejectAudio(*p.AudioTrack())
		if p.FindReplacement(p.Feedback(), notify) {
			p.playing = false
			p.sync()
			return
		}
	}
	if needsAction {
		p.playing = false
		notify()
		p.sync()
		return
	}
	if dir != stay && skipped+1 >= maxConsecutiveFailures {
		p.feedback.PausedAfter = skipped + 1
	}
	limit := min(len(p.order), maxConsecutiveFailures)
	if dir != stay && skipped+1 < limit {
		failed := p.playback.failed
		if failed == nil {
			failed = make(map[int]bool)
			p.playback.failed = failed
		}
		failed[p.order[p.at]] = true
		// 重排只改变顺序，不开始新的失败区间；跳过已失败位置，但保留重复入队的独立位置。
		for step := 1; step < len(p.order); step++ {
			next := (p.at + dir*step + len(p.order)) % len(p.order)
			if !failed[p.order[next]] {
				attempt := &playbackAttempt{dir: dir, skipped: skipped + 1, failed: failed}
				p.loadPlayback(next, skipped+1, dir, p.playing, 0, attempt)
				return
			}
		}
	}
	p.playing = false
	p.sync()
}

// errorText says what went wrong with a track, in the listener's terms where
// the source's error is one the app knows.
func errorText(err error) string {
	switch {
	case errors.Is(err, errNoSource):
		return i18n.T("The plugin of this song is gone")
	case errors.Is(err, music.ErrUnavailable):
		return i18n.T("This song isn't available")
	case errors.Is(err, music.ErrSignIn):
		return i18n.T("Sign in to play this song")
	case errors.Is(err, context.DeadlineExceeded):
		return i18n.T("Playback timed out; try again")
	case errors.Is(err, music.ErrSetup):
		if reason := music.Reason(err); reason != "" {
			return reason
		}
		return i18n.T("The plugin needs setting up")
	}
	return err.Error()
}

var errNoSource = errors.New("player: no such source")

// open opens track t's audio at quality: what was asked for ahead of it, if
// that worked; or kept in the cache, or else a file on disk, played from
// there, or else streamed into the cache, and kept once it has all come in.
// What failed ahead is asked for again: it may have been a moment's.
func (p *Player) open(src music.Source, t music.Track, quality string, pre *ahead) (*music.Stream, stream, error) {
	return p.openWithFeedback(context.Background(), src, t, quality, pre, nil, nil, false)
}

func (p *Player) openWithFeedback(ctx context.Context, src music.Source, t music.Track, quality string, pre *ahead, buffering func(), note func(TraceStep), fresh bool) (*music.Stream, stream, error) {
	trace := func(kind, result string, err error) {
		if note != nil {
			note(TraceStep{Kind: kind, Result: result, Reason: failureCategory(err)})
		}
	}
	if src == nil {
		if pre != nil {
			pre.close()
		}
		return nil, nil, errNoSource
	}
	var dl *download
	var info *music.Stream
	ok := false
	if pre != nil {
		<-pre.done
		if pre.err == nil {
			info, dl, ok = pre.info, pre.dl, true
			if dl == nil {
				path, _ := music.PathOf(info.URL)
				var err error
				if dl, err = openFile(path); err != nil {
					trace(TracePrefetch, "failed", err)
					return nil, nil, err
				}
			}
			trace(TracePrefetch, "ok", nil)
		} else {
			trace(TracePrefetch, "failed", pre.err)
		}
	}
	// 手动切档必须向音源重新请求，不能用缓存中更高一档的音频代替。
	if !ok && !fresh {
		dl, info, ok = p.Cache.lookup(t.Source, t.ID, quality)
		if ok {
			trace(TraceCache, "ok", nil)
		} else {
			trace(TraceCache, "miss", nil)
		}
	}
	if !ok {
		var err error
		if contextual, ok := src.(interface {
			StreamContext(context.Context, string, string) (*music.Stream, error)
		}); fresh && ok {
			info, err = contextual.StreamContext(ctx, t.ID, quality)
		} else {
			info, err = src.Stream(t.ID, quality)
		}
		if err != nil {
			trace(TraceSource, "failed", err)
			return nil, nil, err
		}
		if info == nil || info.URL == "" || info.IsPreview() || t.Preview {
			trace(TraceSource, "failed", music.ErrUnavailable)
			return nil, nil, music.ErrUnavailable
		}
		trace(TraceSource, "ok", nil)
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if path, isFile := music.PathOf(info.URL); isFile {
			dl, err = openFile(path)
			if err != nil {
				return nil, nil, err
			}
		} else {
			dl = p.Cache.download(t.Source, t.ID, quality, info)
		}
	}
	if info.IsPreview() || t.Preview {
		dl.Close()
		return nil, nil, music.ErrUnavailable
	}
	if buffering != nil {
		buffering()
	}
	// 解码器读格式头也可能等网络，取消候选时要一并唤醒。
	stop := context.AfterFunc(ctx, dl.Close)
	s, err := openStream(dl, t.Duration)
	stop()
	if ctx.Err() != nil {
		if s != nil {
			s.Close()
		}
		dl.Close()
		trace(TraceDecode, "failed", ctx.Err())
		return nil, nil, ctx.Err()
	}
	if err != nil {
		dl.Close()
		trace(TraceDecode, "failed", err)
		return nil, nil, err
	}
	trace(TraceDecode, "ok", nil)
	return info, s, nil
}

// openFile opens a song on disk as a download that has all of it in.
func openFile(path string) (*download, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return opened(f, info.Size()), nil
}

// Session is where playback was left, to pick up again.
type Session struct {
	Queue    []music.Track `json:"queue"`
	Order    []int         `json:"order"`
	At       int           `json:"at"`
	Shuffle  bool          `json:"shuffle"`
	Repeat   RepeatMode    `json:"repeat"`
	Position int64         `json:"position"` // milliseconds
	Radio    string        `json:"radio,omitempty"`
}

// Session returns where playback is, or false with nothing queued.
func (p *Player) Session() (Session, bool) {
	if p.track == nil || p.at < 0 {
		return Session{}, false
	}
	return Session{
		Queue:    p.queue,
		Order:    p.order,
		At:       p.at,
		Shuffle:  p.shuffle,
		Repeat:   p.repeat,
		Position: p.Position().Milliseconds(),
		Radio:    p.radio,
	}, true
}

// Restore picks up a session where it was left, paused, and loads its
// track to play at once when asked.
func (p *Player) Restore(s Session) {
	if s.Current() == nil {
		return
	}
	p.installQueue(s)
	p.loadSkipping(s.At, 0, stay, false, time.Duration(s.Position)*time.Millisecond)
}

// Current 同时核对整个播放顺序，避免从损坏的会话恢复到错误位置。
func (s Session) Current() *music.Track {
	n := len(s.Queue)
	if n == 0 || len(s.Order) != n || s.At < 0 || s.At >= n {
		return nil
	}
	seen := make([]bool, n)
	for _, i := range s.Order {
		if i < 0 || i >= n || seen[i] {
			return nil
		}
		seen[i] = true
	}
	return &s.Queue[s.Order[s.At]]
}

func (p *Player) installQueue(s Session) {
	p.queue, p.order = s.Queue, s.Order
	p.resetQueueIDs()
	p.shuffle, p.repeat = s.Shuffle, s.Repeat%3
}

// Audio is the current track's sound, opened apart from what plays by OpenAudio:
// interleaved stereo at its rate, read as it downloads.
type Audio interface {
	SampleRate() int
	Channels() int
	Read(dst []float32) (int, error)
	// SetPosition goes to a frame, of SampleRate a second.
	SetPosition(frame int64) error
	Close() error
}

// OpenAudio opens the current track's sound again, for decoding apart from what
// plays, as for transcribing an episode. It reads the same download, waiting for
// what has not come in, and fails once the track changes, or for a track that
// plays elsewhere. It works on any goroutine once opened; close it when done.
func (p *Player) OpenAudio() (Audio, error) {
	if p.stream == nil || p.track == nil {
		return nil, errors.New("player: nothing loaded")
	}
	dl, _ := p.stream.source()
	return openShared(dl, p.AudioTrack().Duration)
}

package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
	"mygo-music/internal/stagevideo"
)

// stageVideoOptions 是导出面板选的值，只影响本次导出，不写回舞台设置。
type stageVideoOptions struct {
	style     string
	bg        string
	intensity string
	language  string
	snapshot  stageVideoLook
	beats     bool
	lyrics    bool
	height    int
	// targets 是这次导出后要投稿的平台，空表示只导出不上传。
	targets []string
	posts   map[string]uploadPostFields // 保存确认时的标题和署名，避免录制期间被设置页修改。
	// portrait 为真时输出竖屏 9:16：舞台仍按横屏渲染，编码时上下补虚化背景。
	portrait            bool
	clipStart, clipEnd  time.Duration
	fadeInMs, fadeOutMs int
	coverAt             time.Duration
	cover               string
	work                *videoWork
}

// outputDuration 同时保护编码入口和封面范围，区间为起点包含、终点不含。
func (o stageVideoOptions) outputDuration(total time.Duration) (time.Duration, error) {
	end := o.clipEnd
	if end == 0 {
		end = total
	}
	if o.clipStart < 0 || end <= o.clipStart || end > total {
		return 0, errors.New("invalid stage video time range")
	}
	duration := end - o.clipStart
	if err := stagevideo.ValidateFade(duration, o.fadeInMs, o.fadeOutMs); err != nil {
		return 0, err
	}
	if o.clipEnd == 0 && (o.fadeInMs > 0 || o.fadeOutMs > 0) {
		return 0, errors.New("stage video audio fades require a clip")
	}
	if o.cover == "frame" && (o.coverAt < o.clipStart || o.coverAt >= end) {
		return 0, errors.New("stage video cover frame is outside the time range")
	}
	return duration, nil
}

// 封面时间使用原曲时间，取最近的可导出帧，尾部不足一帧时仍只取区间内的帧。
func (o stageVideoOptions) coverFrameIndex(total int) int {
	frame := int(((o.coverAt-o.clipStart)*stageVideoFPS + time.Second/2) / time.Second)
	return min(total-1, frame)
}

// stageVideoLook 是导出启动时固定的舞台外观：之后舞台怎么改都不影响这次
// 导出。参数与配色都和主舞台同一套。
type stageVideoLook struct {
	Style, Background        string
	FontScale                float32
	Tuning, BackgroundTuning string
	Seed                     string
	Entry                    songStagePalette
	Light                    bool
	// 网页地址可能含有临时凭证，不随作品落盘。语言和强度由各版单独保存。
	url, language, intensity string
}

// stageVideoJob 是一次后台舞台视频导出。它有自己的隐藏窗口、协议令牌和
// 时钟，不碰主舞台的播放器与 WebView，所以导出时还能继续听歌。
type stageVideoJob struct {
	token      string
	win        *mygo.Window
	page       *mygo.Page
	track      music.Track
	epoch      uint64
	instance   uint64
	ready      bool
	presented  bool
	scene      map[string]any
	look       stageVideoLook
	last       stageWebKey
	out        chan stageWebUpdate
	ctx        context.Context
	cancel     context.CancelFunc
	firstFrame chan struct{}
	deadline   *time.Timer

	// 准备工作在后台完成，主线程只读这里的结果；prepared 之后才有值。
	src         music.Source
	quality     string
	duration    time.Duration
	lyricDelay  time.Duration
	dir         string
	audioPath   string
	levels      [][player.Bands]float32
	lines       []lyrics.Line
	linesLoaded bool
	cover       []byte
	prepared    bool

	options stageVideoOptions
	// width/height 是舞台渲染（也就是截图）的画幅；out* 是输出文件的画幅。
	width         int
	height        int
	outWidth      int
	outHeight     int
	outputPath    string
	ffmpegPath    string
	recording     bool
	recordDone    chan struct{}
	recordErr     error
	status        string
	analysisReady bool
	analysisTimer *time.Timer
	task          *backgroundTask
}

// stageVideoToken 给导出页面一个只属于本次任务的动作令牌。
func stageVideoToken() (string, error) {
	var key [24]byte
	if _, err := rand.Read(key[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(key[:]), nil
}

// startStageVideo 为 tr 开一个隐藏的舞台实例，加载与主舞台相同的页面。
// 它只负责把页面和场景跑起来；截图、音频和编码在后续步骤接上。
func (a *app) startStageVideo(tr music.Track, outputPath string, options stageVideoOptions) (*stageVideoJob, error) {
	if a.stageVideo != nil {
		return nil, errors.New("stage video export is already running")
	}
	if tr.Source != "" && a.libOf(tr.Source) == nil {
		return nil, errors.New("stage video source unavailable")
	}
	if !mygo.WebViewAvailable() {
		return nil, errors.New("the stage renderer is unavailable")
	}
	token, err := stageVideoToken()
	if err != nil {
		return nil, err
	}
	height := options.height
	if height != 720 {
		height = stageVideoHeight
	}
	width := height * 16 / 9
	// 竖屏时舞台照旧按横屏渲染（大画面留足细节），输出再裁成 9:16。
	outWidth, outHeight := width, height
	if options.portrait {
		outWidth, outHeight = height, width
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Hidden:         true,
		UseContentSize: true,
		Width:          width,
		Height:         height,
		SkipTaskbar:    true,
		Title:          "mygo stage video",
		// 与主舞台共用 WebView 存储：模组参数、上传的背景图、立绘和表情都在
		// 那里；导出页只读，不打开设置面板。
		Page: mygo.PageOptions{Untrusted: true, BackgroundThrottling: webViewThrottling(), Session: mygo.NewSession("folia-stage")},
	})
	if win == nil {
		return nil, errors.New("could not create the stage window")
	}
	job := &stageVideoJob{token: token, win: win, page: win.Page(), track: tr, epoch: 1, instance: 1, outputPath: outputPath, options: options, width: width, height: height, outWidth: outWidth, outHeight: outHeight}
	// 导出沿用当前舞台的外观，并在启动时固定下来。
	job.look = a.stageVideoLookFor(tr, options)
	if outputPath != "" {
		job.recordDone = make(chan struct{})
	}
	job.ctx, job.cancel = context.WithCancel(context.Background())
	job.out = make(chan stageWebUpdate, 3)
	job.firstFrame = make(chan struct{})
	a.initVideoTrack(job)
	canLyrics := job.src != nil && job.src.Can("lyrics")
	a.stageVideo = job
	go a.runStageVideoUpdates(job)
	// 页面未就绪或素材准备一直没返回，也要让任务结束并允许重试。
	job.deadline = time.AfterFunc(10*time.Minute, func() {
		a.post(func() {
			if a.stageVideo == job && job.scene == nil {
				a.finishStageVideoRecording(job, errors.New("stage preparation timed out"))
			}
		})
	})
	if err := loadStagePage(job.page, job.instance, token); err != nil {
		a.stopStageVideo(job)
		return nil, err
	}
	go a.prepareStageVideo(job, canLyrics)
	return job, nil
}

// 制作和导出绑定同一录音。只带本曲校准，设备的全局延迟不应写入成片。
func (a *app) initVideoTrack(job *stageVideoJob) {
	tr := a.stageVideoTrack(&job.track)
	job.quality, job.duration = a.settings.Quality, tr.Length()
	// 已保存的音源可能被移除，不能去当前音源查同编号的另一首歌。
	if tr.Source == "" && a.library != nil {
		job.src = a.library.src
	} else {
		job.src = a.sourceByID(tr.Source)
	}
	if tr == a.pl.Current() && !a.pl.LyricsFailed() {
		job.lines, job.linesLoaded = a.pl.Lyrics()
	}
	delay := a.settings.SongLyricsOffsets[a.lyricTimingKey(tr)]
	job.lyricDelay = time.Duration(min(lyricOffsetLimit, max(-lyricOffsetLimit, delay))) * time.Millisecond
}

// runStageVideoUpdates 把场景和时钟交给页面，和主舞台的推送是同一套。
func (a *app) runStageVideoUpdates(job *stageVideoJob) {
	for {
		select {
		case <-job.ctx.Done():
			return
		case update := <-job.out:
			scene, serr := json.Marshal(update.scene)
			clock, cerr := json.Marshal(update.clock)
			if serr != nil || cerr != nil {
				continue
			}
			if _, err := job.page.EvalContext(job.ctx, "window.ohStage.update("+string(scene)+","+string(clock)+")"); err != nil && job.ctx.Err() == nil {
				log.Printf("stage video: pushing a frame failed: %v", err)
				a.post(func() {
					if a.stageVideo == job {
						a.finishStageVideoRecording(job, err)
					} else if p := a.videoPreview; p != nil && &p.job == job {
						a.previewViewFailed(p)
					}
				})
				return
			}
		}
	}
}

// stageVideoAction 处理导出页发回的动作。它只认自己的令牌，主舞台的动作
// 仍走 stageWebAction。
func (a *app) stageVideoAction(job *stageVideoJob, action string, epoch uint64, value json.RawMessage) {
	if a.stageVideo != job {
		return
	}
	switch action {
	case "ready":
		if job.ready {
			return
		}
		job.ready = true
		if job.prepared {
			a.pushStageVideoScene(job)
		}
	case "presented":
		if job.presented {
			return
		}
		job.presented = true
		if job.firstFrame != nil {
			close(job.firstFrame)
		}
		if job.deadline != nil {
			job.deadline.Stop()
			job.deadline = nil
		}
		a.armStageVideoAnalysis(job)
		if job.prepared {
			a.startStageVideoRecording(job)
		}
	case "error":
		if epoch != 0 && epoch != job.epoch {
			return
		}
		a.finishStageVideoRecording(job, errors.New("stage renderer reported an error"))
	case "events":
		a.saveStageVideoEvents(job, value)
		a.markStageVideoAnalysis(job)
	case "analysis-ready", "analysis-unavailable":
		// 舞台已读取缓存、无需节拍特效或无法分析时，都可以开始录制。
		a.markStageVideoAnalysis(job)
	default:
		// 导出画面没有播控和设置，交互动作一律忽略。
	}
}

// 导出拿到的是曲目副本，当前曲的录音身份和临时配置需从播放项取。
func (a *app) stageVideoTrack(tr *music.Track) *music.Track {
	if current := a.pl.Current(); sameTrack(current, tr) && current.PlaybackID == tr.PlaybackID {
		return current
	}
	return tr
}

// 确认保存位置、等待编码器或重试期间切歌，都不能改变已选的试用画面。
func (a *app) stageVideoLookFor(tr music.Track, options stageVideoOptions) stageVideoLook {
	look := options.snapshot
	if look.Style == "" {
		track := a.stageVideoTrack(&tr)
		song := a.stageSong(track)
		current := a.stageLookFor(track)
		entry := a.songStagePalette(song)
		if entry.Cover || !entry.hasColors() {
			entry = songStagePalette{}
		}
		seed := stageSongSeed(song)
		if seed == "" {
			seed = tr.Name + "|" + tr.ArtistNames()
		}
		entry.Tunings = nil
		look = stageVideoLook{
			Style: current.Style, Background: current.Background, url: a.stageBackgroundURL(song),
			FontScale: current.FontScale, Seed: seed, Entry: entry, Light: stageWebLight(current.Style, a.pal.dark),
			Tuning: string(a.stageTuning(current, current.Style)), BackgroundTuning: string(a.stageTuning(current, "bg:"+current.Background)),
		}
	}
	// 导出面板另选了样式或背景时，只替换该项的参数。
	if options.style != "" && options.style != look.Style {
		look.Style, look.Light = options.style, stageWebLight(options.style, a.pal.dark)
		look.Tuning = string(a.stageTuning(a.stageLookFor(a.stageVideoTrack(&tr)), options.style))
	}
	if options.bg != "" && options.bg != look.Background {
		look.Background = options.bg
		look.BackgroundTuning = string(a.stageTuning(a.stageLookFor(a.stageVideoTrack(&tr)), "bg:"+options.bg))
	}
	look.language, look.intensity = options.language, options.intensity
	return look
}

// 预览和导出共用画面参数、歌词及配色，各自管理音频地址与生命周期。
func (a *app) videoScene(job *stageVideoJob) ([]lyrics.Line, *stageAudioFile) {
	tr := job.track
	look := job.look
	song := a.stageSong(&tr)
	lines, loaded := job.lines, job.linesLoaded
	if !job.options.lyrics {
		lines = nil
	}
	lines = a.stageLyricsWith(&tr, lines, look.language)
	key := stageWebKey{
		style: look.Style, bg: look.Background, url: look.url,
		language: look.language, intensity: look.intensity,
		tuning: look.Tuning, bgTuning: look.BackgroundTuning, locale: i18n.Language(),
		theme: look.Entry.Theme, colors: look.Entry.Colors, loaded: loaded,
		duration: tr.Length(), title: tr.Name, artist: tr.ArtistNames(), album: tr.Album.Name,
		fontScale: look.FontScale, light: look.Light,
	}
	cover := ""
	if len(job.cover) > 0 {
		cover = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(job.cover)
	}
	scene := map[string]any{
		"epoch": job.epoch, "seed": look.Seed, "mode": look.Style, "bg": look.Background,
		"url": key.url, "lang": key.locale, "cover": cover,
		"title": key.title, "artist": key.artist, "album": key.album,
		"duration": key.duration.Seconds(), "reduced": false,
		"theme": a.webStageTheme(key, look.Entry), "light": key.light,
		"subtitle": key.language == "", "fontScale": key.fontScale, "loading": !loaded,
		"controls": false, "awaitingFirstFrame": true, "settings": false,
		"settingsAccent": stageCSSColor(a.themeAccent()),
		"beatMode":       "", "modelsReady": false, "analysisKey": song.key,
		"lines": webLines(lines),
	}
	if !job.options.lyrics || loaded && len(lines) == 0 {
		// 舞台用空字符串回退到“暂无歌词”，关闭歌词或纯音乐的成片应只保留画面。
		scene["loading"], scene["lyricsMessage"] = false, " "
	}
	var audio *stageAudioFile
	if job.options.beats && len(job.levels) > 0 && song.key != "" && job.audioPath != "" {
		audio = newStageAudioFile(job.token, job.epoch)
		audio.path = job.audioPath
		scene["audio"] = audio.address
		scene["beatMode"] = "on"
		scene["exporting"] = true
		scene["modelsReady"] = a.stageWeb.beats.ready.Load()
	}
	if key.tuning != "" {
		scene["tuning"] = json.RawMessage(key.tuning)
	}
	if key.bgTuning != "" {
		scene["bgTuning"] = json.RawMessage(key.bgTuning)
	}
	job.scene, job.last = scene, key
	return lines, audio
}

func (a *app) pushStageVideoScene(job *stageVideoJob) {
	_, audio := a.videoScene(job)
	a.stageWeb.beats.video.Store(audio)
	// 没有发起分析时，页面不会回传完成事件。
	job.analysisReady = audio == nil
	// 首帧依赖素材。编码器首次下载和音频准备可能远超过 20 秒，不能占用首帧预算。
	if !job.presented {
		if job.deadline != nil {
			job.deadline.Stop()
		}
		job.deadline = time.AfterFunc(20*time.Second, func() {
			a.post(func() {
				if a.stageVideo == job && !job.presented {
					a.finishStageVideoRecording(job, errors.New("stage did not present the first frame"))
				}
			})
		})
	}
	a.sendStageVideo(job, stageWebUpdate{scene: job.scene, clock: job.frameClock(0)})
	a.armStageVideoAnalysis(job)
	if job.presented {
		a.startStageVideoRecording(job)
	}
}

// 导出页保持动画运行，但令 Rate 为零，只按成片帧号推进。准备、分析和编码等待都不计入歌词与节拍时间。
func (job *stageVideoJob) frameClock(frame int) stageWebClock {
	pos := job.options.clipStart.Seconds() + float64(frame)/stageVideoFPS
	return job.clockAt(pos, frame+int(job.options.clipStart.Seconds()*stageVideoFPS))
}

func (job *stageVideoJob) clockAt(pos float64, levelFrame int) stageWebClock {
	clock := stageWebClock{Epoch: job.epoch, Pos: pos - job.lyricDelay.Seconds(), Media: pos, Playing: true}
	if levelFrame >= 0 && levelFrame < len(job.levels) {
		clock.Levels = job.levels[levelFrame][:]
	}
	return clock
}

// sendStageVideo 非阻塞地送出更新；时钟比场景更旧就没意义，满了丢最旧的。
func (a *app) sendStageVideo(job *stageVideoJob, update stageWebUpdate) {
	select {
	case job.out <- update:
	default:
		select {
		case <-job.out:
		default:
		}
		select {
		case job.out <- update:
		default:
		}
	}
}

// prepareStageVideo 在后台把导出需要的东西准备好：音频、离线频谱、歌词和
// 封面。准备结果回到主线程才写进 job，页面 ready 与否由两边的状态决定。
func (a *app) prepareStageVideo(job *stageVideoJob, canLyrics bool) {
	ctx := job.ctx
	a.post(func() {
		if a.stageVideo == job {
			job.status = T("Preparing audio…")
			a.updateStageVideoTask(job)
		}
	})
	dir, err := os.MkdirTemp("", "mygo-stagevideo-")
	if err != nil {
		a.post(func() {
			if a.stageVideo == job {
				if job.outputPath != "" {
					a.finishStageVideoRecording(job, err)
					return
				}
				job.prepared = true
				if job.ready {
					a.pushStageVideoScene(job)
				}
			}
		})
		return
	}
	var (
		wg         sync.WaitGroup
		ffmpegPath string
	)
	if job.outputPath != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			base, pathErr := mygo.App.Path(mygo.PathUserData)
			if pathErr != nil {
				return
			}
			// 首次导出要下载约 80MB 的编码器；进度交给任务卡，不阻塞音频准备。
			if path, err := ensureStageVideoFFmpeg(ctx, base, func(done, total int64) {
				pct := 0
				if total > 0 {
					pct = int(done * 100 / total)
				}
				a.post(func() {
					if a.stageVideo == job {
						job.status = Tf("Downloading the video encoder… %d%%", pct)
						a.updateStageVideoTask(job)
					}
				})
			}); err == nil {
				ffmpegPath = path
			} else {
				log.Printf("stage video: ffmpeg: %v", err)
			}
		}()
	}
	var audioPath string
	var levels [][player.Bands]float32
	if job.src != nil && a.pl.Cache != nil {
		if song, findErr := a.pl.FindSongWithStream(job.src, job.track, job.quality, nil); findErr == nil {
			candidate := filepath.Join(dir, "audio."+song.Type)
			if saveErr := song.SaveToContext(ctx, candidate); saveErr == nil {
				audioPath = candidate
				if got, levelErr := player.AnalyzeStageLevels(candidate, stageVideoFPS, job.duration); levelErr == nil {
					levels = got
				}
			}
		}
	}
	var lines []lyrics.Line
	if !job.linesLoaded && canLyrics {
		if answer := sourceLyrics(ctx, job.src, job.track.ID); answer != nil {
			lines = lyrics.FromSource(answer)
		}
	}
	cover := a.loadStageVideoCover(ctx, job.track, job.options.work)
	wg.Wait()
	a.post(func() {
		if a.stageVideo != job {
			os.RemoveAll(dir)
			return
		}
		job.dir = dir
		job.audioPath = audioPath
		job.levels, job.cover = levels, cover
		if w := job.options.work; w != nil {
			a.saveVideoAlbum(w, cover)
		}
		job.ffmpegPath = ffmpegPath
		// 当前播放歌的歌词已经在启动时快照过，不能用准备阶段取回的空值覆盖。
		if !job.linesLoaded {
			job.lines, job.linesLoaded = lines, true
		}
		job.prepared = true
		job.status = T("Starting…")
		a.updateStageVideoTask(job)
		if job.ready {
			a.pushStageVideoScene(job)
		}
	})
}

// loadStageVideoCover 取封面的小图给舞台；失败不阻止导出，页面会退回默认配色。
func (a *app) loadStageVideoCover(ctx context.Context, track music.Track, work *videoWork) []byte {
	address := track.Album.ImageURL
	if address == "" {
		return nil
	}
	var data []byte
	var err error
	if path, ok := music.PathOf(address); ok {
		// 只信任作品自己保存的封面，不把音源提供的任意本地路径送进成片。
		if work == nil || a.videoWorkPath == "" || filepath.Clean(path) != filepath.Clean(a.videoAlbumPath(work)) {
			return nil
		}
		info, statErr := os.Stat(path)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 {
			return nil
		}
		data, err = os.ReadFile(path)
	} else {
		data, err = music.FetchImageContext(ctx, music.SizedImage(address, 640), 8<<20)
	}
	if err != nil {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, halveTo(img, 640), &jpeg.Options{Quality: 86}); err != nil {
		return nil
	}
	return out.Bytes()
}

// stopStageVideo 释放窗口、推送协程和超时计时器；可以重复调用。
func (a *app) stopStageVideo(job *stageVideoJob) {
	if job == nil {
		return
	}
	if a.stageVideo == job {
		a.stageWeb.beats.video.Store(nil)
		a.stageVideo = nil
	}
	if job.deadline != nil {
		job.deadline.Stop()
		job.deadline = nil
	}
	if job.analysisTimer != nil {
		job.analysisTimer.Stop()
		job.analysisTimer = nil
	}
	// 只通过上下文结束编码进程，输入管道和临时文件统一由录制协程收尾。
	if job.cancel != nil {
		job.cancel()
		job.cancel = nil
	}
	if job.recordDone != nil {
		close(job.recordDone)
		job.recordDone = nil
	}
	if job.win != nil {
		job.win.Destroy()
		job.win = nil
	}
	if job.dir != "" {
		os.RemoveAll(job.dir)
		job.dir = ""
	}
}

// stageVideoActionPath 让动作前缀判断和注册处理器使用同一份规则。
func stageVideoActionPath(path string) (token string, ok bool) {
	token, ok = strings.CutPrefix(path, "/action/")
	return token, ok && token != ""
}

// saveStageVideoEvents 把导出页算好的节拍写进主舞台共用的分析缓存，下次
// 播放或导出同一首歌直接复用。
func (a *app) saveStageVideoEvents(job *stageVideoJob, value json.RawMessage) {
	if len(value) > 2<<20 || a.stageWeb.beats.dir == "" {
		return
	}
	var events struct{ Beats, Downbeats []float64 }
	if json.Unmarshal(value, &events) != nil || len(events.Beats) == 0 {
		return
	}
	key := a.stageSong(&job.track).key
	if key == "" {
		return
	}
	go atomicWrite(filepath.Join(a.stageWeb.beats.dir, key+".json"), value)
}

// 测试替换它，避免真的去下载编码器。
var ensureStageVideoFFmpeg = stagevideo.EnsureFFmpeg

const (
	stageVideoFPS    = 30
	stageVideoWidth  = 1920
	stageVideoHeight = 1080
)

// startStageVideoRecording 在页面首帧画出来后启动 screencast、采样器和
// ffmpeg。录制按真实时间推进，采样器再把帧固定成 30fps 交给编码器。
func (a *app) startStageVideoRecording(job *stageVideoJob) {
	if job.recording || job.outputPath == "" {
		return
	}
	// 有节拍特效时先等页面把整首分析完，否则录到的前段没有律动。
	if job.options.beats && !job.analysisReady {
		return
	}
	if job.ffmpegPath == "" || job.audioPath == "" {
		a.finishStageVideoRecording(job, errors.New("the video encoder is unavailable"))
		return
	}
	clipDuration, err := job.options.outputDuration(job.duration)
	if err != nil {
		a.finishStageVideoRecording(job, err)
		return
	}
	encoder, err := stagevideo.StartEncoderRangeWithFade(job.ctx, job.ffmpegPath, job.audioPath, job.outputPath, job.outWidth, job.outHeight, stageVideoFPS, job.track.Name, job.track.ArtistNames(), job.options.clipStart, clipDuration, job.options.fadeInMs, job.options.fadeOutMs)
	if err != nil {
		a.finishStageVideoRecording(job, err)
		return
	}
	sampler := stagevideo.NewSampler(stageVideoFPS, clipDuration, encoder.Write)
	job.recording = true
	if err := job.win.StartScreencast(85, job.width, job.height, func(jpeg []byte) {
		sampler.Push(jpeg, 0)
	}); err != nil {
		encoder.Kill()
		a.finishStageVideoRecording(job, err)
		return
	}
	job.status = T("Recording stage video…")
	a.updateStageVideoTask(job)
	sampler.Progress = func(done, total int) {
		// 当前帧写入后才请求下一帧，任务卡的更新频率不影响舞台时钟。
		if done < total {
			a.sendStageVideo(job, stageWebUpdate{clock: job.frameClock(done)})
		}
		// 30fps 每帧都发太密，每十帧和最后一帧更新一次任务卡。
		if done%10 != 0 && done != total {
			return
		}
		a.post(func() {
			if a.stageVideo != job || job.task == nil || job.task.state != backgroundTaskRunning || total <= 0 {
				return
			}
			if done == total {
				job.task.progress = nil
				job.task.status = T("Saving video…")
				bump(a.tasksRev)
				return
			}
			value := float64(done) / float64(total)
			job.task.progress = &value
			job.task.status = Tf("Recording %d%%", done*100/total)
			bump(a.tasksRev)
		})
	}
	win := job.win
	go func() {
		written, runErr := sampler.Run(job.ctx)
		win.StopScreencast()
		if runErr == nil && written != sampler.Total() {
			runErr = fmt.Errorf("stagevideo: wrote %d of %d frames", written, sampler.Total())
		}
		if runErr != nil {
			encoder.Kill()
		} else if closeErr := encoder.Close(); closeErr != nil {
			runErr = closeErr
		}
		// 截帧与录制共用取消信号。成片已经写入成功，封面失败不能把它报成导出失败。
		cover := job.cover
		if runErr == nil && job.options.work != nil && job.options.cover != "album" {
			var coverErr error
			if job.options.cover == "frame" {
				frame := job.options.coverFrameIndex(sampler.Total())
				cover, coverErr = stagevideo.CoverFrameIndex(job.ctx, job.ffmpegPath, job.outputPath, frame)
			} else {
				cover, coverErr = stagevideo.CoverFrame(job.ctx, job.ffmpegPath, job.outputPath)
			}
			if coverErr != nil {
				log.Printf("stage video: cover: %v", coverErr)
			}
		}
		a.post(func() {
			if a.stageVideo != job {
				return
			}
			job.cover = cover
			a.finishStageVideoRecording(job, runErr)
		})
	}()
}

// finishStageVideoRecording 收尾一次录制，成功或失败都通知等待的人。
func (a *app) finishStageVideoRecording(job *stageVideoJob, err error) {
	// 取消、超时或页面报错后，迟到的编码回调不得再触发投稿。
	if a.stageVideo != job {
		return
	}
	job.recording = false
	job.recordErr = err
	if err != nil {
		job.status = T("Could not export the video")
		log.Printf("stage video export failed: %v", err)
	} else {
		job.status = T("Video exported")
	}
	if job.recordDone != nil {
		close(job.recordDone)
		job.recordDone = nil
	}
	a.updateStageVideoTask(job)
	// 导出结束就把隐藏窗口和槽位放掉，否则之后再导出会一直说「已有一个律动
	// 视频正在导出」，重试也一样被挡住。上传不碰窗口，停在这里不影响它。
	a.stopStageVideo(job)
	a.startNextStageVideo()
}

// saveStageVideoAs 可被测试替换，避免真的弹保存对话框。
var saveStageVideoAs = func(a *app, name, directory string) (string, error) {
	if directory == "" {
		directory, _ = mygo.App.Path(mygo.PathDownloads)
	}
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: a.win, Title: T("Save video"),
		DefaultPath:       filepath.Join(directory, name),
		Filters:           []mygo.FileFilter{{Name: "MP4", Extensions: []string{"mp4"}}},
		CreateDirectories: true,
	})
}

// pickStageVideoOutput 让听众选保存位置，并记住这次选的目录。
func (a *app) pickStageVideoOutput(track music.Track, shape string) (string, error) {
	name := songFileName(&track, "mp4")
	if shape != "" {
		name = strings.TrimSuffix(name, ".mp4") + " - " + shape + ".mp4"
	}
	path, err := saveStageVideoAs(a, name, a.settings.StageVideoDirectory)
	if err != nil || path == "" {
		return path, err
	}
	if filepath.Ext(path) == "" {
		path += ".mp4"
	}
	if !strings.EqualFold(filepath.Ext(path), ".mp4") {
		return "", errors.New("expected an MP4 file")
	}
	a.settings.StageVideoDirectory = filepath.Dir(path)
	if saveErr := a.settings.save(); saveErr != nil {
		log.Printf("stage video: saving the directory: %v", saveErr)
	}
	return path, nil
}

// armStageVideoAnalysis 给页面一段分析整首歌的时间；超时后照常录制，
// 只是这一段画面没有节拍特效。
func (a *app) armStageVideoAnalysis(job *stageVideoJob) {
	if !job.options.beats || job.analysisReady || job.analysisTimer != nil {
		return
	}
	job.status = T("Analyzing the beat…")
	a.updateStageVideoTask(job)
	job.analysisTimer = time.AfterFunc(5*time.Minute, func() {
		a.post(func() {
			if a.stageVideo != job {
				return
			}
			log.Print("stage video: beat analysis timed out")
			a.markStageVideoAnalysis(job)
		})
	})
}

func (a *app) markStageVideoAnalysis(job *stageVideoJob) {
	if job.analysisReady {
		return
	}
	job.analysisReady = true
	if job.analysisTimer != nil {
		job.analysisTimer.Stop()
		job.analysisTimer = nil
	}
	if job.ready && job.presented {
		a.startStageVideoRecording(job)
	}
}

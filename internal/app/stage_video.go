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
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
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
	beats     bool
	lyrics    bool
	height    int
	// targets 是这次导出后要投稿的平台，空表示只导出不上传。
	targets []string
	// portrait 为真时输出竖屏 9:16：舞台仍按横屏渲染，编码时上下补虚化背景。
	portrait bool
}

// stageVideoLook 是导出启动时固定的舞台外观：之后舞台怎么改都不影响这次
// 导出。参数与配色都和主舞台同一套。
type stageVideoLook struct {
	style, bg, url      string
	language, intensity string
	tuning, bgTuning    string
	seed                string
	entry               songStagePalette
	light               bool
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
	started    time.Time

	// 准备工作在后台完成，主线程只读这里的结果；prepared 之后才有值。
	src         music.Source
	quality     string
	duration    time.Duration
	dir         string
	audioMu     sync.RWMutex // audioPath 会被 HTTP handler 和主线程同时读
	audioPath   string
	levels      [][player.Bands]float32
	lines       []lyrics.Line
	linesLoaded bool
	cover       []byte
	prepared    bool
	prepErr     error

	options stageVideoOptions
	// width/height 是舞台渲染（也就是截图）的画幅；out* 是输出文件的画幅。
	width         int
	height        int
	outWidth      int
	outHeight     int
	outputPath    string
	ffmpegPath    string
	recording     bool
	sampler       *stagevideo.Sampler
	encoder       *stagevideo.Encoder
	recordDone    chan struct{}
	recordErr     error
	status        string
	analysisReady bool
	analysisTimer *time.Timer
	task          *backgroundTask

	// 导出成功后的投稿；uploaded 之后任务卡才结案。
	uploading    bool
	uploaded     bool
	uploadStatus string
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
		Page: mygo.PageOptions{Untrusted: true, Session: mygo.NewSession("folia-stage")},
	})
	if win == nil {
		return nil, errors.New("could not create the stage window")
	}
	job := &stageVideoJob{token: token, win: win, page: win.Page(), track: tr, epoch: 1, instance: 1, started: time.Now(), outputPath: outputPath, options: options, width: width, height: height, outWidth: outWidth, outHeight: outHeight}
	// 导出沿用当前舞台的外观，并在启动时固定下来。
	job.look = a.stageVideoLookFor(tr, options)
	if outputPath != "" {
		job.recordDone = make(chan struct{})
	}
	job.ctx, job.cancel = context.WithCancel(context.Background())
	job.out = make(chan stageWebUpdate, 3)
	job.firstFrame = make(chan struct{})
	job.quality = a.settings.Quality
	job.duration = tr.Length()
	if job.duration <= 0 {
		job.duration = time.Duration(tr.Duration) * time.Millisecond
	}
	if lib := a.trackLib(&tr); lib != nil {
		job.src = lib.src
	}
	// 当前这首歌的歌词已经在内存里；别的歌在后台按音源取。
	if current := a.pl.Current(); current != nil && bindingKeyOf(current) == bindingKeyOf(&tr) {
		job.lines, job.linesLoaded = a.pl.Lyrics()
	}
	canLyrics := job.src != nil && job.src.Can("lyrics")
	a.stageVideo = job
	page := job.page
	page.SetPermissionHandler(func(mygo.PermissionRequest) bool { return false })
	page.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	// 导出页只允许停在舞台自己的入口，任何跳转都拦下。
	page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		u, err := url.Parse(e.URL)
		if err != nil || !(u.Scheme == "mygostage" && u.Host == "localhost" || u.Scheme == "http" && u.Host == "mygostage.localhost") || u.Path != "/mygo/index.html" {
			e.PreventDefault()
		}
	})
	go a.runStageVideoUpdates(job)
	job.deadline = time.AfterFunc(20*time.Second, func() {
		a.post(func() {
			if a.stageVideo == job && !job.presented {
				log.Print("stage video: no first frame")
				a.stopStageVideo(job)
			}
		})
	})
	if err := page.LoadURL(fmt.Sprintf("%s/mygo/index.html?obs=1&instance=%d#%s", stageOrigin, job.instance, token)); err != nil {
		a.stopStageVideo(job)
		return nil, err
	}
	go a.prepareStageVideo(job, canLyrics)
	return job, nil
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
						a.stopStageVideo(job)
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
		log.Printf("stage video: the page reported %s", value)
		a.stopStageVideo(job)
	case "events":
		a.saveStageVideoEvents(job, value)
		a.markStageVideoAnalysis(job)
	case "analysis-unavailable":
		// 没有分析模型时页面只说一句；导出继续用频谱律动。
		a.markStageVideoAnalysis(job)
	default:
		// 导出画面没有播控和设置，交互动作一律忽略。
	}
}

// stageVideoLookFor 固定这次导出的外观：样式、参数、配色与明暗都和启动时
// 的舞台一致，之后舞台再改也不影响这次导出。
func (a *app) stageVideoLookFor(tr music.Track, options stageVideoOptions) stageVideoLook {
	song := a.stageSong(&tr)
	entry := a.songStagePalette(song)
	// 封面配色还没接上时用默认主题，避免把上一首的临时配色带进来。
	if entry.Cover || !entry.hasColors() {
		entry = songStagePalette{}
	}
	style := options.style
	if style == "" {
		style = a.stageStyleFor(&tr)
	}
	bg := options.bg
	if bg == "" {
		bg = a.stageBackgroundFor(&tr)
	}
	if bg == "" {
		bg = "latent"
	}
	seed := stageSongSeed(song)
	if seed == "" {
		seed = tr.Name + "|" + tr.ArtistNames()
	}
	return stageVideoLook{
		style: style, bg: bg, url: a.settings.StageBackgroundURL,
		language: options.language, intensity: options.intensity,
		tuning:   string(a.settings.StageTunings[style]),
		bgTuning: string(a.settings.StageTunings["bg:"+bg]),
		seed:     seed, entry: entry, light: stageWebLight(style, a.pal.dark),
	}
}

// pushStageVideoScene 构造这首歌在导出实例里的场景，并送出第一帧时钟。
func (a *app) pushStageVideoScene(job *stageVideoJob) {
	tr := job.track
	look := job.look
	song := a.stageSong(&tr)
	lines, loaded := job.lines, job.linesLoaded
	if !job.options.lyrics {
		lines = nil
	}
	lines = a.stageLyricsWith(&tr, lines, look.language)
	key := stageWebKey{
		style: look.style, bg: look.bg, url: look.url,
		language: look.language, intensity: look.intensity,
		tuning: look.tuning, bgTuning: look.bgTuning, locale: i18n.Language(),
		theme: look.entry.Theme, colors: look.entry.Colors, loaded: loaded,
		duration: tr.Length(), title: tr.Name, artist: tr.ArtistNames(), album: tr.Album.Name,
		light: look.light,
	}
	cover := ""
	if len(job.cover) > 0 {
		cover = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(job.cover)
	}
	scene := map[string]any{
		"epoch": job.epoch, "seed": look.seed, "mode": look.style, "bg": look.bg,
		"url": key.url, "lang": key.locale, "cover": cover,
		"title": key.title, "artist": key.artist, "album": key.album,
		"duration": key.duration.Seconds(), "reduced": false,
		"theme": a.webStageTheme(key, look.entry), "light": key.light,
		"subtitle": key.language == "", "fontScale": 1, "loading": !loaded,
		"controls": false, "awaitingFirstFrame": true, "settings": false,
		"settingsAccent": stageCSSColor(a.pal.accent),
		"beatMode":       "", "modelsReady": false, "analysisKey": song.key,
		"lines": webLines(lines),
	}
	if len(job.levels) > 0 && job.options.beats {
		// 律动分析由页面按音频自己做；这里只把音频地址交给它。
		scene["beatMode"] = "on"
		scene["modelsReady"] = a.stageWeb.beats.ready.Load()
	}
	if job.audioFile() != "" {
		scene["audio"] = "/analysis/" + job.token + "/" + strconv.FormatUint(job.epoch, 10) + "/audio"
	}
	// 页面会先读分析缓存；缓存已经在盘上时不用等它再 POST 一次。
	if job.options.beats && song.key != "" {
		if _, err := os.Stat(filepath.Join(a.stageWeb.beats.dir, song.key+".json")); err == nil {
			job.analysisReady = true
		}
	}
	if key.tuning != "" {
		scene["tuning"] = json.RawMessage(key.tuning)
	}
	if key.bgTuning != "" {
		scene["bgTuning"] = json.RawMessage(key.bgTuning)
	}
	job.scene, job.last = scene, key
	a.sendStageVideo(job, stageWebUpdate{scene: scene, clock: stageWebClock{Epoch: job.epoch, Pos: 0, Rate: 1, Playing: true}})
	a.tickStageVideo(job)
	a.armStageVideoAnalysis(job)
	if job.presented {
		a.startStageVideoRecording(job)
	}
}

// tickStageVideo 先用真实时间推时钟，让页面动起来；接上音频后改成按播放
// 位置推进，那时这里只负责把位置交给采样器。
func (a *app) tickStageVideo(job *stageVideoJob) {
	go func() {
		ticker := time.NewTicker(time.Second / 30)
		defer ticker.Stop()
		for {
			select {
			case <-job.ctx.Done():
				return
			case <-ticker.C:
				pos := time.Since(job.started)
				if pos > job.duration {
					return
				}
				clock := stageWebClock{Epoch: job.epoch, Pos: pos.Seconds(), Rate: 1, Playing: true}
				if index := int(pos.Seconds() * 30); index >= 0 && index < len(job.levels) {
					clock.Levels = job.levels[index][:]
				}
				a.sendStageVideo(job, stageWebUpdate{clock: clock})
			}
		}
	}()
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
				job.prepared, job.prepErr = true, err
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
				if got, levelErr := player.AnalyzeStageLevels(candidate, 30, job.duration); levelErr == nil {
					levels = got
				}
			}
		}
	}
	var lines []lyrics.Line
	loaded := job.linesLoaded
	if !loaded && canLyrics {
		if answer, lyricErr := job.src.Lyrics(job.track.ID); lyricErr == nil && answer != nil {
			lines, loaded = lyrics.FromSource(answer), true
		}
	}
	cover := a.loadStageVideoCover(ctx, job.track)
	wg.Wait()
	a.post(func() {
		if a.stageVideo != job {
			os.RemoveAll(dir)
			return
		}
		job.dir = dir
		job.setAudioPath(audioPath)
		job.levels, job.cover = levels, cover
		job.ffmpegPath = ffmpegPath
		// 当前播放歌的歌词已经在启动时快照过，不能用准备阶段取回的空值覆盖。
		if !job.linesLoaded && loaded {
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
func (a *app) loadStageVideoCover(ctx context.Context, track music.Track) []byte {
	address := track.Album.ImageURL
	if address == "" {
		return nil
	}
	data, err := music.FetchImageContext(ctx, address, 8<<20)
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
	if job.encoder != nil {
		job.encoder.Kill()
		job.encoder = nil
	}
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

func (j *stageVideoJob) setAudioPath(path string) {
	j.audioMu.Lock()
	j.audioPath = path
	j.audioMu.Unlock()
}

func (j *stageVideoJob) audioFile() string {
	j.audioMu.RLock()
	defer j.audioMu.RUnlock()
	return j.audioPath
}

// serveStageVideoAnalysis 给导出页提供音频和已经保存的节拍事件，返回它是否
// 认领了这个请求；其他 /analysis/ 路径仍归主舞台。
func (a *app) serveStageVideoAnalysis(w http.ResponseWriter, r *http.Request) bool {
	job := a.stageVideo
	if job == nil || r.Method != http.MethodGet {
		return false
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/analysis/"+job.token+"/")
	if !ok {
		return false
	}
	switch {
	case rest == "audio":
		path := job.audioFile()
		if path == "" {
			http.NotFound(w, r)
			return true
		}
		file, err := os.Open(path)
		if err != nil {
			http.NotFound(w, r)
			return true
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return true
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, "audio", info.ModTime(), file)
		return true
	case modelFile(rest):
		path := filepath.Join(a.stageWeb.beats.dir, rest)
		file, err := os.Open(path)
		if err != nil {
			http.NotFound(w, r)
			return true
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return true
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, rest, info.ModTime(), file)
		return true
	case rest == "events":
		key := r.URL.Query().Get("key")
		digest, err := hex.DecodeString(key)
		if err != nil || len(digest) != 32 {
			http.NotFound(w, r)
			return true
		}
		file, err := os.Open(filepath.Join(a.stageWeb.beats.dir, key+".json"))
		if err != nil {
			http.NotFound(w, r)
			return true
		}
		defer file.Close()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.Copy(w, io.LimitReader(file, 2<<20))
		return true
	}
	return true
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
	if job.recording || job.encoder != nil || job.outputPath == "" {
		return
	}
	// 有节拍特效时先等页面把整首分析完，否则录到的前段没有律动。
	if job.options.beats && !job.analysisReady {
		return
	}
	if job.ffmpegPath == "" || job.audioFile() == "" {
		a.finishStageVideoRecording(job, errors.New("the video encoder is unavailable"))
		return
	}
	encoder, err := stagevideo.StartEncoder(job.ffmpegPath, job.audioFile(), job.outputPath, job.outWidth, job.outHeight, stageVideoFPS, job.track.Name, job.track.ArtistNames())
	if err != nil {
		a.finishStageVideoRecording(job, err)
		return
	}
	sampler := stagevideo.NewSampler(stageVideoFPS, job.duration, encoder.Write)
	job.encoder, job.sampler, job.recording = encoder, sampler, true
	// 时钟重置到录制起点，页面和音频都从 0 开始。
	job.started = time.Now()
	if err := job.win.StartScreencast(85, job.width, job.height, func(jpeg []byte) {
		sampler.Push(jpeg, 0)
	}); err != nil {
		a.finishStageVideoRecording(job, err)
		return
	}
	job.status = T("Recording stage video…")
	a.updateStageVideoTask(job)
	sampler.Progress = func(done, total int) {
		// 30fps 每帧都发太密，每十帧和最后一帧更新一次任务卡。
		if done%10 != 0 && done != total {
			return
		}
		a.post(func() {
			if a.stageVideo != job || job.task == nil || job.task.state != backgroundTaskRunning || total <= 0 {
				return
			}
			value := float64(done) / float64(total)
			job.task.progress = &value
			job.task.status = Tf("Recording %d%%", done*100/total)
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
		a.post(func() { a.finishStageVideoRecording(job, runErr) })
	}()
}

// finishStageVideoRecording 收尾一次录制，成功或失败都通知等待的人。
func (a *app) finishStageVideoRecording(job *stageVideoJob, err error) {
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
func (a *app) pickStageVideoOutput(track music.Track) (string, error) {
	path, err := saveStageVideoAs(a, songFileName(&track, "mp4"), a.settings.StageVideoDirectory)
	if err != nil || path == "" {
		return path, err
	}
	a.settings.StageVideoDirectory = filepath.Dir(path)
	if saveErr := a.settings.save(); saveErr != nil {
		log.Printf("stage video: saving the directory: %v", saveErr)
	}
	return path, nil
}

// modelFile 判断导出页请求的是不是节拍分析模型。
func modelFile(name string) bool {
	for _, model := range stageModels {
		if model.name == name {
			return true
		}
	}
	return false
}

// armStageVideoAnalysis 给页面一段分析整首歌的时间；超时后照常录制，
// 只是这一段画面没有节拍特效。
func (a *app) armStageVideoAnalysis(job *stageVideoJob) {
	if !job.options.beats || job.analysisReady || job.analysisTimer != nil {
		return
	}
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

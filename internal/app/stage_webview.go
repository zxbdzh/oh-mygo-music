package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/ai"
	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/stageweb"
)

const stageOrigin = "mygostage://localhost"

type stageWebCover struct {
	path string
	data []byte
}

type stageWebHost struct {
	beats                        stageBeatState
	token                        string
	session                      *mygo.Session
	view                         *mygo.WebView
	cancel                       context.CancelFunc
	out                          chan stageWebUpdate
	open, opening, ready, failed bool
	presented                    bool
	settingsOpen                 bool
	ink                          stageInk
	epoch, coverID               uint64
	instance                     uint64
	track                        *music.Track
	song                         stageSong
	playbackID                   uint64
	songSeed                     string
	last                         stageWebKey
	lines                        *lyrics.Line
	count                        int
	force                        bool
	pos                          time.Duration
	rate                         float64
	playing                      bool
	lastTick                     time.Time
	deadline                     *time.Timer
	cover                        atomic.Pointer[stageWebCover]
}

// 可比较的键让频段和播放位置更新时不必重新序列化整首歌词或封面。
type stageWebKey struct {
	beatMode                                            string
	modelsReady                                         bool
	style, bg, url, language, intensity, tuning, locale string
	bgTuning                                            string
	settingsOpen                                        bool
	theme                                               *ai.StageTheme
	colors                                              ai.StagePalette
	art                                                 *artwork
	reduced, light, loaded, controls                    bool
	duration                                            time.Duration
	title, artist, album                                string
}

type stageWebWord struct {
	Text  string  `json:"text"`
	Start float64 `json:"startTime"`
	End   float64 `json:"endTime"`
}
type stageWebLine struct {
	Romanization     string           `json:"romanization,omitempty"`
	BackgroundVocals []map[string]any `json:"backgroundVocals,omitempty"`
	Text             string           `json:"fullText"`
	Translation      string           `json:"translation,omitempty"`
	Start            float64          `json:"startTime"`
	End              float64          `json:"endTime"`
	Timed            bool             `json:"sourceWordTiming"`
	Words            []stageWebWord   `json:"words"`
	Chorus           bool             `json:"isChorus,omitempty"`
	Agent            string           `json:"agentId,omitempty"`
	Part             string           `json:"songPart,omitempty"`
}
type stageWebClock struct {
	Media   float64   `json:"media"`
	Mix     *float64  `json:"mix,omitempty"`
	Epoch   uint64    `json:"epoch"`
	Pos     float64   `json:"pos"`
	Rate    float64   `json:"rate"`
	Playing bool      `json:"playing"`
	Levels  []float32 `json:"levels,omitempty"`
}
type stageWebUpdate struct {
	scene map[string]any
	clock stageWebClock
}

func (a *app) registerStageProtocol() {
	a.initStageModels()
	assets, err := stageweb.Assets()
	if err != nil {
		a.stageWeb.failed = true
		return
	}
	var key [24]byte
	rand.Read(key[:])
	a.stageWeb.token = hex.EncodeToString(key[:])
	err = mygo.Protocol.HandleFunc("mygostage", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		switch {
		case strings.HasPrefix(r.URL.Path, "/analysis/"):
			if a.serveStageVideoAnalysis(w, r) {
				return
			}
			a.serveStageAnalysis(w, r)
		case strings.HasPrefix(r.URL.Path, "/action/") && r.Method == http.MethodPost:
			token, ok := stageVideoActionPath(r.URL.Path)
			if !ok {
				http.NotFound(w, r)
				return
			}
			var msg struct {
				Instance uint64
				Action   string
				Epoch    uint64
				Value    json.RawMessage
			}
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&msg) != nil {
				http.Error(w, "invalid action", http.StatusBadRequest)
				return
			}
			a.post(func() {
				// 导出实例和主舞台各有自己的令牌，动作不能串台。
				if job := a.stageVideo; job != nil && job.token == token {
					if msg.Instance == job.instance {
						a.stageVideoAction(job, msg.Action, msg.Epoch, msg.Value)
					}
					return
				}
				if token == a.stageWeb.token && msg.Instance == a.stageWeb.instance {
					a.stageWebAction(msg.Action, msg.Epoch, msg.Value)
				}
			})
			w.WriteHeader(http.StatusNoContent)
		case strings.HasPrefix(r.URL.Path, "/cover/"):
			cover := a.stageWeb.cover.Load()
			if cover == nil || r.URL.Path != cover.path {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(cover.data)
		case r.Method == http.MethodGet || r.Method == http.MethodHead:
			// zip.File 不能 Seek；按已知类型流式返回，兼容 Linux 的 MIME 校验。
			name := strings.TrimPrefix(r.URL.Path, "/")
			if !fs.ValidPath(name) {
				http.NotFound(w, r)
				return
			}
			f, err := assets.Open(name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer f.Close()
			switch {
			case strings.HasSuffix(name, ".js"), strings.HasSuffix(name, ".mjs"):
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			case strings.HasSuffix(name, ".css"):
				w.Header().Set("Content-Type", "text/css; charset=utf-8")
			case strings.HasSuffix(name, ".json"):
				w.Header().Set("Content-Type", "application/json")
			case strings.HasSuffix(name, ".html"):
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
			case strings.HasSuffix(name, ".woff2"):
				w.Header().Set("Content-Type", "font/woff2")
			case strings.HasSuffix(name, ".wasm"):
				w.Header().Set("Content-Type", "application/wasm")
			case strings.HasSuffix(name, ".svg"):
				w.Header().Set("Content-Type", "image/svg+xml")
			}
			if r.Method != http.MethodHead {
				_, _ = io.Copy(w, f)
			}
		default:
			http.NotFound(w, r)
		}
	})
	a.stageWeb.failed = err != nil
}

func (a *app) stageWebAction(action string, epoch uint64, value json.RawMessage) {
	s := &a.stageWeb
	if !s.open || s.view == nil {
		return
	}
	if action == "ready" {
		s.ready, s.force = true, true
		return
	}
	if action == "error" {
		if epoch != 0 && epoch != s.epoch {
			return
		}
		a.webStageFailure()
		return
	}
	if !s.ready || epoch != s.epoch || a.pl.Current() != s.track {
		return
	}
	switch action {
	case "presented":
		if s.presented || string(value) != strconv.Quote(s.last.style) {
			return
		}
		s.presented = true
		if s.deadline != nil {
			s.deadline.Stop()
			s.deadline = nil
		}
	case "seek":
		var seconds float64
		if json.Unmarshal(value, &seconds) == nil && seconds >= 0 && seconds <= a.pl.Duration().Seconds() {
			a.seekLyric(time.Duration(seconds * float64(time.Second)))
		}
	case "back":
		a.stageBack()
	case "fullscreen":
		a.toggleStageFullScreen()
	case "pointer":
		a.stageControls.wake, a.stageControls.keyboard = true, false
	case "toggle":
		a.pl.TogglePlay()
	case "events":
		a.saveStageEvents(epoch, value)
	case "analysis-unavailable":
		a.toast = T("Audio analysis unavailable for this track or device")
	case "settings-close":
		s.settingsOpen = false
	case "background-url":
		var address string
		if s.settingsOpen && s.last.bg == "url" && json.Unmarshal(value, &address) == nil {
			a.setStageBackgroundURL(address)
		}
	case "tuning":
		var patch struct {
			Target string
			Value  json.RawMessage
		}
		if !s.settingsOpen || len(value) > 32768 || json.Unmarshal(value, &patch) != nil || len(patch.Value) == 0 || patch.Value[0] != '{' {
			return
		}
		if patch.Target != s.last.style && patch.Target != "bg:"+s.last.bg {
			return
		}
		a.saveStageTuning(patch.Target, patch.Value)
	}
}

func (a *app) saveStageTuning(target string, value json.RawMessage) {
	if a.settings.StageTunings == nil {
		a.settings.StageTunings = make(map[string]json.RawMessage)
	}
	a.settings.StageTunings[target] = value
	a.saveStageDisplay()
}

func (a *app) webStageFailure() {
	a.leaveWebStage()
	a.stageWeb.failed = true
	a.toast = T("Full lyric stage unavailable. Using native lyrics.")
}

func (a *app) leaveWebStage() {
	s := &a.stageWeb
	s.open, s.opening, s.ready, s.presented = false, false, false, false
	s.settingsOpen = false
	s.ink = stageInk{}
	if s.deadline != nil {
		s.deadline.Stop()
		s.deadline = nil
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	if s.view != nil {
		s.view.Destroy()
		s.view = nil
	}
	s.cover.Store(nil)
	s.instance++
	s.beats.audio.Store(nil)
	s.last = stageWebKey{}
	s.lines, s.track, s.out = nil, nil, nil
	s.epoch++
}

func (a *app) openWebStage() {
	s := &a.stageWeb
	s.opening, s.presented = false, false
	if !s.open || a.win == nil || !mygo.WebViewAvailable() {
		a.webStageFailure()
		return
	}
	if s.session == nil {
		s.session = mygo.NewSession("folia-stage")
	}
	view, err := a.win.NewWebView(mygo.WebViewOptions{
		URL: "about:blank", BackgroundColor: "#10141d",
		Page: mygo.PageOptions{Untrusted: true, Session: s.session},
	})
	if err != nil || view == nil {
		a.webStageFailure()
		return
	}
	s.view = view
	page := view.Page()
	page.SetPermissionHandler(func(mygo.PermissionRequest) bool { return false })
	page.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		u, err := url.Parse(e.URL)
		if err != nil || !(u.Scheme == "mygostage" && u.Host == "localhost" || u.Scheme == "http" && u.Host == "mygostage.localhost") || u.Path != "/mygo/index.html" {
			e.PreventDefault()
		}
	})
	s.instance++
	if err := page.LoadURL(fmt.Sprintf("%s/mygo/index.html?obs=1&instance=%d#%s", stageOrigin, s.instance, s.token)); err != nil {
		a.webStageFailure()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel, s.out = cancel, make(chan stageWebUpdate, 3)
	s.deadline = time.AfterFunc(20*time.Second, func() {
		a.post(func() {
			if s.view == view && !s.presented {
				a.webStageFailure()
			}
		})
	})
	go func(out <-chan stageWebUpdate) {
		for {
			select {
			case <-ctx.Done():
				return
			case update := <-out:
				scene, serr := json.Marshal(update.scene)
				clock, cerr := json.Marshal(update.clock)
				if serr != nil || cerr != nil {
					continue
				}
				if _, err := page.EvalContext(ctx, "window.ohStage.update("+string(scene)+","+string(clock)+")"); err != nil && ctx.Err() == nil {
					a.post(func() {
						if s.view == view {
							a.webStageFailure()
						}
					})
					return
				}
			}
		}
	}(s.out)
}

func (a *app) webStageVisible() bool {
	return a.stageWeb.open && a.stageWeb.ready && a.npPane == paneStage
}

// 模组样式一律按深色舞台渲染，内置样式跟随应用明暗。
// 模组是整套深色画面（余烬、粒子等靠 screen 混合叠在深底上），浅色歌曲配色会把它们冲成一片白。
func stageWebLight(style string, appDark bool) bool {
	return !appDark && !strings.HasPrefix(style, "mod:")
}

func webLines(source []lyrics.Line) []stageWebLine {
	out := make([]stageWebLine, len(source))
	for i, line := range source {
		l := stageWebLine{Text: line.Text, Translation: line.Translation, Start: line.At.Seconds(), End: line.End.Seconds(), Timed: line.WordsSource,
			Chorus: line.IsChorus, Agent: line.AgentID, Part: line.SongPart, Words: make([]stageWebWord, 0, len(line.Words))}
		for _, word := range line.Words {
			l.Words = append(l.Words, stageWebWord{word.Text, word.Start.Seconds(), word.End.Seconds()})
		}
		l.Romanization = line.Romanization
		for _, v := range line.BackgroundVocals {
			words := make([]stageWebWord, 0, len(v.Words))
			for _, word := range v.Words {
				words = append(words, stageWebWord{word.Text, float64(word.Start) / 1000, float64(word.End) / 1000})
			}
			l.BackgroundVocals = append(l.BackgroundVocals, map[string]any{"text": v.Text, "startTime": float64(v.Start) / 1000, "endTime": float64(v.End) / 1000, "agentId": v.AgentID, "translation": v.Translation, "words": words})
		}
		out[i] = l
	}
	return out
}

func stageCSSColor(c mygostyle.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func (a *app) mountWebStage(tr *music.Track) bool {
	c := ui.Current()
	s := &a.stageWeb
	// TODO(mygo 1.0): c.WindowHidden() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	if a.win == nil || s.failed || c.WindowHidden() || !a.nowPlaying {
		return false
	}
	if !s.open {
		s.open, s.opening = true, true
		a.win.Update(func() {
			if s.open && s.opening {
				a.openWebStage()
				a.redraw()
			}
		})
	}
	if s.view == nil {
		return false
	}
	// 画面铺到窗口四边，标题栏仅保留透明的原生拖动命中区。
	web := ui.WebView(s.view).Key("folia-stage").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Bottom(0), mygostyle.Left(0), mygostyle.Right(0))
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !a.stageControls.fullScreen {
		ui.Box().Key("stage-top-drag").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Height(topBar())).DragWindow()
	}
	if !s.ready {
		return false
	}
	lines, loaded := a.pl.Lyrics()
	dim, _ := a.quietShown(web, tr, lines, loaded)
	quietUnder(web, dim)
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	sz := c.Size().Get()
	w, _ := sz.Width, sz.Height
	a.stageQuiet(dim, min(64, max(36, w*.045)), w)
	return true
}

func (a *app) updateWebStage(tr *music.Track, art *artwork) {
	c := ui.Current()
	s := &a.stageWeb
	song := a.stageSong(tr)
	playbackID := a.pl.StagePlaybackID()
	newSong := s.track != tr || s.song != song || playbackID != s.playbackID
	if newSong {
		s.epoch++
		s.songSeed = song.key
		if s.songSeed == "" {
			s.songSeed = tr.Name + "|" + tr.ArtistNames() + "|" + strconv.FormatUint(song.entry, 10)
		}
	}
	source, loaded := a.pl.Lyrics()
	lines := a.stageLyrics(tr, source)
	var first *lyrics.Line
	if len(lines) > 0 {
		first = &lines[0]
	}
	entry := a.songStagePalette(song)
	if entry.Cover || !entry.hasColors() {
		entry = songStagePalette{}
	}
	style := a.stageStyleFor(tr)
	key := stageWebKey{style: style, bg: a.stageBackgroundFor(tr), url: a.settings.StageBackgroundURL, language: a.settings.StageLanguage,
		intensity: a.settings.StageIntensity, tuning: string(a.settings.StageTunings[style]), locale: i18n.Language(),
		theme: entry.Theme, colors: entry.Colors, art: art, reduced: c.Preferences().ReduceMotion, light: stageWebLight(style, c.Theme().Dark), loaded: loaded, controls: a.stageControls.shown,
		duration: a.pl.Duration(), title: tr.Name, artist: tr.ArtistNames(), album: tr.Album.Name}
	if key.bg == "" {
		key.bg = "latent"
	}
	key.bgTuning = string(a.settings.StageTunings["bg:"+key.bg])
	key.settingsOpen = s.settingsOpen
	key.beatMode, key.modelsReady = a.stageBeatsFor(tr), s.beats.ready.Load()
	if newSong || key.beatMode != s.last.beatMode || key.modelsReady != s.last.modelsReady {
		a.setStageAnalysisTrack(tr, s.epoch)
	}
	pos, rate, playing := a.lyricPosition(), a.pl.Speed(), a.pl.Playing()
	now := time.Now()
	changed := newSong || s.force || key != s.last || first != s.lines || len(lines) != s.count
	if playing {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(100 * time.Millisecond)
	}
	if !changed && s.playing == playing && s.rate == rate && (pos == s.pos || playing && now.Sub(s.lastTick) < 75*time.Millisecond && math.Abs(float64(pos-s.pos)) < float64(160*time.Millisecond)) {
		return
	}
	update := stageWebUpdate{clock: stageWebClock{Epoch: s.epoch, Pos: pos.Seconds(), Rate: rate, Playing: playing}}
	update.clock.Media = a.pl.Position().Seconds()
	if progress, _, ok := a.pl.Mixing(); ok && style == "monet" {
		update.clock.Mix = &progress
	}
	if levels, ok := a.pl.StageLevelsAt(a.pl.Position()); ok {
		update.clock.Levels = levels[:]
	}
	if changed {
		if newSong || key.art != s.last.art {
			s.cover.Store(nil)
			if art != nil && len(art.stageJPEG) > 0 {
				s.coverID++
				s.cover.Store(&stageWebCover{"/cover/" + strconv.FormatUint(s.coverID, 10), art.stageJPEG})
			}
		}
		coverURL := ""
		if cv := s.cover.Load(); cv != nil {
			coverURL = cv.path
		}
		bg := key.bg
		if bg == "" {
			bg = "latent"
		}
		theme := a.webStageTheme(key, entry)
		s.ink = a.stagePalette.ink
		update.scene = map[string]any{"epoch": s.epoch, "seed": s.songSeed, "mode": style, "bg": bg, "url": key.url, "lang": key.locale, "cover": coverURL,
			"title": key.title, "artist": key.artist, "album": key.album, "duration": key.duration.Seconds(), "reduced": key.reduced, "theme": theme, "light": key.light,
			"subtitle": key.language == "", "fontScale": 1, "loading": !loaded, "controls": key.controls, "awaitingFirstFrame": !s.presented,
			"settingsAccent": stageCSSColor(a.pal.accent)}
		if key.tuning != "" {
			update.scene["tuning"] = json.RawMessage(key.tuning)
		}
		update.scene["settings"] = key.settingsOpen
		update.scene["beatMode"], update.scene["modelsReady"], update.scene["analysisKey"] = key.beatMode, key.modelsReady, song.key
		if audio := s.beats.audio.Load(); audio != nil {
			update.scene["audio"] = audio.address
		}
		if key.bgTuning != "" {
			update.scene["bgTuning"] = json.RawMessage(key.bgTuning)
		}
		if newSong || s.force || first != s.lines || len(lines) != s.count {
			update.scene["lines"] = webLines(lines)
		}
	}
	select {
	case s.out <- update:
		s.force = false
		s.playbackID = playbackID
		s.last, s.pos, s.rate, s.playing, s.lastTick, s.lines, s.count, s.track, s.song = key, pos, rate, playing, now, first, len(lines), tr, song
	default:
		// 合并拥塞期间的时钟，下一次发送完整快照，暂停时也要补上最后一帧。
		s.force = true
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(32 * time.Millisecond)
	}
}

var stageBackgrounds = []struct{ id, label string }{
	{"latent", N("Latent")}, {"common", N("Common")}, {"monet", N("Monet")}, {"nomand", N("Nomand")}, {"sora", N("Sora")}, {"url", N("Embedded webpage")},
}

func (a *app) stageBackgroundMenu(menu *ui.Menu) {
	c := ui.Current()
	bg := a.stageBackgroundFor(a.pl.Current())
	for _, item := range stageBackgrounds {
		menu.Item(T(item.label)).Radio(bg == item.id).Disabled(item.id == "url" && a.settings.StageBackgroundURL == "").OnClick(func() {
			a.saveStageChoice("", item.id)
		})
	}
	menu.Item(T("Use HTTPS address from clipboard")).OnClick(func() {
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		a.setStageBackgroundURL(c.Services().ReadClipboard())
	})
}

func (a *app) setStageBackgroundURL(raw string) {
	address := strings.TrimSpace(raw)
	if address == "" && a.stageWeb.settingsOpen {
		a.settings.StageBackgroundURL = ""
		a.saveStageDisplay()
		return
	}
	u, err := url.Parse(address)
	if err != nil || len(address) > 2048 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		a.toast = T("Use a valid HTTPS webpage address")
		return
	}
	a.settings.StageBackgroundURL = address
	a.saveStageChoice("", "url")
}

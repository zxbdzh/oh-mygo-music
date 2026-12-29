package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"mygo-music/internal/music"
	"mygo-music/internal/mv"
	"mygo-music/internal/plugin"
)

// mvState 是一首歌的 MV 背景在该设备上的全部状态。
//
// 只有真的在放 MV 时才持有播放器与代理：解码器会一直占着显存和带宽，
// 切歌、关闭视图或退出时都要放掉。
type mvState struct {
	key          string // 当前播放器的绑定键，Source\0TrackID
	player       *ui.VideoPlayer
	frame        *ui.Bitmap // 无头验收的占位画面
	proxy        *mv.Proxy
	info         mv.StreamInfo
	err          string // 只保留错误类别，原始错误可能带直链
	failureStage string
	loading      bool
	forceSync    bool
	syncAt       time.Time // 上次硬跳的时间，用来做 1 秒冷却
	epoch        uint64
	cancel       context.CancelFunc
	pan          ui.Point
	panKey       string
	panSize      ui.Point
	// 观看模式：默认藏起歌词与控件，点画面切换 controls；退出时两者一起复位。
	watching bool
	controls bool
}

// mvPluginSources 是插件提供的 MV 源，启动时登记。
// 与内置源同 ID 时优先：插件自己处理加密与登录，装了插件就不必再跑 API 服务。
var mvPluginSources []mv.Source

// mvSources 收集已启用、且声明了 MV 能力的插件；停用的插件不能再当源。
func (a *app) mvSources() []mv.Source {
	var out []mv.Source
	for _, p := range a.plugins {
		if !p.Can("mvSearch") || !p.Can("mvResolve") {
			continue
		}
		if slices.Contains(a.settings.DisabledPlugins, p.Info().ID) {
			continue
		}
		out = append(out, plugin.NewMVSource(p))
	}
	return out
}

// mvSourceFor 按源 ID 构造客户端。空值和未知 ID 都按 B 站处理，兼容旧绑定。
// 网易云源只接受它自己的登录态（首版为空），不把 B 站 Cookie 送过去。
func mvSourceFor(id mv.SourceID, cookie string, quality mv.QualityOptions) mv.Source {
	// 插件优先：同名的内置源只是没装插件时的兜底。
	for _, source := range mvPluginSources {
		if source.ID() == id {
			return source
		}
	}
	switch id {
	case mv.SourceNetease:
		return mv.NewNetease("", "", quality)
	default:
		return mv.NewBilibili(cookie, quality)
	}
}

// mvSearchSource 按源搜索；测试替换它来避开网络。
var mvSearchSource = func(ctx context.Context, source mv.SourceID, query, cookie string) ([]mv.Candidate, error) {
	return mvSourceFor(source, cookie, mv.QualityOptions{}).Search(ctx, query)
}

var mvResolve = func(ctx context.Context, source mv.SourceID, videoID string, options mv.QualityOptions, cookie string) (*mv.Resolved, error) {
	return mvSourceFor(source, cookie, options).Resolve(ctx, videoID)
}

func mvStreamResolver(source mv.SourceID, videoID string, quality mv.QualityOptions, cookie string) func(context.Context) (*mv.Resolved, error) {
	resolve := mvResolve
	return func(ctx context.Context) (*mv.Resolved, error) {
		return resolve(ctx, source, videoID, quality, cookie)
	}
}

// candidateSource 给测试构造的候选兜底：没有源字段时视为 B 站。
func candidateSource(c mv.Candidate) mv.SourceID {
	if c.Source == "" {
		return mv.SourceBilibili
	}
	return c.Source
}

func (a *app) mvQualityOptions() mv.QualityOptions {
	return mv.QualityOptions{MaxHeight: a.settings.MVQuality, Prefer60FPS: a.settings.MV60FPS}
}

// mvShown 只在独立 MV 页启用视频，关闭播放页时立刻停止加载。
// 减少动效只去掉动效，不关 MV：Q18 的口径是不因此额外关闭 MV 和舞台内容。
func (a *app) mvShown() bool {
	return a.nowPlaying.Get() && a.npPane.Get() == paneMV && a.settings.MVBackground &&
		a.pl.Current() != nil && a.pl.Current().ShowID == ""
}

// mvFailureLabel 是 MV 加载失败时角落提示的文案；只有当前这首仍保留失败状态时显示。
func (a *app) mvFailureLabel(tr *music.Track) string {
	if tr == nil || a.mv.key != bindingKeyOf(tr) || a.mv.err == "" {
		return ""
	}
	return T("MV couldn't load · Choose another")
}

// mvSync 让画面跟上音频。
//
// 声音永远来自音频引擎，视频静音，只负责跟时间轴：小漂移微调播放速率，
// 大漂移直接跳，和 ECHO 的三档方案一致；首版固定「平衡」档。
func (a *app) mvSync(tr *music.Track) {
	st := &a.mv
	if st.player == nil || !a.mvShown() {
		return
	}
	p := st.player
	if p.Err() != nil {
		a.mvFailed("player", "video-playback-failed")
		return
	}
	if !p.Ready() {
		// 首帧未到时由 watchMV 以更短的间隔重试，这里不再自己排帧。
		return
	}
	// MV 只跟随音频与自己的音画偏移，歌词校准不能移动视频时间轴。
	target := a.pl.Position() + time.Duration(a.mvOffset(tr))*time.Millisecond
	if dur := p.Duration(); dur > 0 {
		// 视频循环，按视频时长取模定位，MV 比歌短时也有画面。
		target = ((target % dur) + dur) % dur
	}
	if !a.pl.Playing() {
		p.Pause()
		if st.forceSync {
			p.Seek(target)
			p.SetRate(1)
			st.forceSync = false
		}
		return
	}
	if !p.Playing() {
		p.Play()
		st.forceSync = true
	}
	if st.forceSync {
		p.Seek(target)
		p.SetRate(1)
		st.syncAt = a.currentTime()
		st.forceSync = false
	} else {
		drift := target - p.Position()
		switch {
		case drift >= mvTolerance && drift < mvHardSeek:
			// 微调速率让画面追上，不跳帧。
			rate := 1 + float64(drift)/float64(mvHardSeek)
			p.SetRate(min(max(rate, 1-mvMaxRate), 1+mvMaxRate))
		case drift <= -mvTolerance && drift > -mvHardSeek:
			rate := 1 + float64(drift)/float64(mvHardSeek)
			p.SetRate(min(max(rate, 1-mvMaxRate), 1+mvMaxRate))
		case drift >= mvHardSeek || drift <= -mvHardSeek:
			// 超过硬阈值才跳，1 秒冷却防抖。
			if a.currentTime().Sub(st.syncAt) > time.Second {
				p.Seek(target)
				st.syncAt = a.currentTime()
			}
		default:
			p.SetRate(1)
		}
	}
	// 下一次同步由 watchMV 的定时信号驱动。
}

// watchMV 按固定节奏把画面时间轴跟到音频上：首帧未到时更快重试，
// 离开 MV 或播放器释放后自动停止。
func (a *app) watchMV(tr *music.Track) {
	watchTimer(func() string {
		if !a.mvShown() || a.mv.player == nil {
			return ""
		}
		return a.mv.key
	}, func(key string) time.Duration {
		if key == "" {
			return 0
		}
		a.mvSync(tr)
		if p := a.mv.player; p != nil && !p.Ready() {
			return 120 * time.Millisecond
		}
		return 400 * time.Millisecond
	})
}

func (a *app) mvOffset(tr *music.Track) int {
	if a.mvStore == nil {
		return 0
	}
	if b, ok := a.mvStore.CurrentBinding(tr.Source, tr.ID); ok {
		return b.OffsetMs
	}
	return 0
}

// 平衡档参数，和 ECHO 一致；档位常量留在代码里，不做设置项。
const (
	mvTolerance = 450 * time.Millisecond
	mvHardSeek  = 2 * time.Second
	mvMaxRate   = 0.12
)

// openMV 为当前歌曲准备背景视频。同一绑定已经加载时直接复用。
func (a *app) openMV() {
	tr := a.pl.Current()
	if tr == nil {
		return
	}
	a.ensureMVStore()
	if a.mvStore == nil {
		return
	}
	key := bindingKeyOf(tr)
	// 当前这首还没加载完时不要打扰它。
	if a.mv.key == key {
		return
	}
	if a.mv.key != "" {
		a.closeMV()
	}
	binding, ok := a.mvStore.CurrentBinding(tr.Source, tr.ID)
	if !ok {
		// 没有绑定：开着自动匹配就先找一条，下一帧按新绑定加载。
		a.autoMatchMV(tr)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	a.mv.key, a.mv.loading, a.mv.forceSync, a.mv.cancel = key, true, true, cancel
	epoch := a.mv.epoch
	// 初次解析和后续刷新共用本轮设置，登录切换或画质变更会重建这一轮。
	cookie, quality := a.mvCookie(), a.mvQualityOptions()
	resolve := mvStreamResolver(binding.MVSource, binding.VideoID, quality, cookie)

	// 先解析，主线程确认请求仍有效后再创建代理和播放器。
	go func() {
		defer cancel()
		resolved, err := resolve(ctx)
		a.post(func() {
			// 只比较歌曲键会让同一首歌的旧画质结果覆盖新结果。
			current := a.pl.Current()
			if a.quitting || a.mv.epoch != epoch || !a.nowPlaying.Get() || a.npPane.Get() != paneMV ||
				current == nil || bindingKeyOf(current) != key {
				return
			}
			a.mv.cancel = nil
			if err != nil {
				kind := "network-or-service"
				switch {
				case errors.Is(err, mv.ErrUnauthorized):
					kind = "sign-in-required"
				case errors.Is(err, mv.ErrNoCompatibleStream):
					kind = "unsupported-stream"
				case errors.Is(err, context.DeadlineExceeded):
					kind = "timeout"
				}
				// 只有取流/加载失败才换源；清晰度不足和登录失效换源也修不好。
				if kind != "unsupported-stream" && kind != "sign-in-required" &&
					a.retryWithFallback(tr, binding.MVSource) {
					return
				}
				a.mvFailed("resolve", kind)
				return
			}
			a.mvReady(resolved, resolve, cookie)
		})
	}()
}

// mvSourceOrder 是搜索展示、自动匹配和失败回退的顺序：首选源在前，另一个兜底。
func (a *app) mvSourceOrder() []mv.SourceID {
	first := mv.SourceID(a.settings.MVSource)
	if first != mv.SourceNetease && first != mv.SourceBilibili {
		first = mv.SourceNetease
	}
	other := mv.SourceBilibili
	if first == mv.SourceBilibili {
		other = mv.SourceNetease
	}
	return []mv.SourceID{first, other}
}

// fallbackMVBinding 按源顺序取当前源之后的第一条已存在绑定。
func (a *app) fallbackMVBinding(tr *music.Track, after mv.SourceID) (mv.Binding, bool) {
	if a.mvStore == nil || tr == nil {
		return mv.Binding{}, false
	}
	order := a.mvSourceOrder()
	for i, id := range order {
		if id != after {
			continue
		}
		for _, next := range order[i+1:] {
			if b, ok := a.mvStore.Binding(tr.Source, tr.ID, next); ok {
				return b, true
			}
		}
		return mv.Binding{}, false
	}
	return mv.Binding{}, false
}

// retryWithFallback 在当前源取流失败时，切到下一个已有绑定的源并重新加载。
// 只换当前源标记，不新增绑定；两个源都失败时保持原失败提示。
func (a *app) retryWithFallback(tr *music.Track, current mv.SourceID) bool {
	fallback, ok := a.fallbackMVBinding(tr, current)
	if !ok {
		return false
	}
	if err := a.mvStore.SelectSource(tr.Source, tr.ID, fallback.MVSource); err != nil {
		return false
	}
	// 清掉当前键再走 openMV，同一首歌会按新绑定的源重新解析。
	a.mv.key, a.mv.loading = "", false
	a.openMV()
	return true
}

// mvReady 在主线程上接住解析结果，打开播放器。
func (a *app) mvReady(resolved *mv.Resolved, resolve func(context.Context) (*mv.Resolved, error), cookie string) {
	a.mv.info = resolved.StreamInfo
	proxy, err := mv.NewProxy(resolved, resolve, cookie)
	if err != nil {
		a.mvFailed("proxy", "local-proxy-unavailable")
		return
	}
	a.mv.proxy = proxy
	player, err := video.OpenURL(proxy.URL())
	if err != nil {
		a.mvFailed("player", "decoder-open-failed")
		return
	}
	player.SetMuted(true).SetLoop(true)
	a.mv.player, a.mv.loading = player, false
	// 解码器就绪后播放页才能订阅首帧，解析完成时先通知一次。
	bump(a.mvRev)
}

func (a *app) mvFailed(stage, kind string) {
	a.mv.info = a.mv.streamInfo()
	a.releaseMV()
	a.mv.loading, a.mv.failureStage, a.mv.err = false, stage, kind
	bump(a.mvRev)
}

func (st *mvState) streamInfo() mv.StreamInfo {
	if st.proxy != nil {
		return st.proxy.StreamInfo()
	}
	return st.info
}

// mvDiagnostics 仅包含播放阶段与轨道档位，不复制链接、标题、账号或原始错误。
func (a *app) mvDiagnostics() string {
	stage := "idle"
	switch {
	case a.mv.err != "":
		switch a.mv.failureStage {
		case "resolve", "refresh", "proxy", "player":
			stage = a.mv.failureStage
		default:
			stage = "playback"
		}
	case a.mv.loading:
		stage = "resolving"
	case a.mv.player != nil && a.mv.player.Err() != nil:
		stage = "player-error"
	case a.mv.player != nil && a.mv.player.Buffering():
		stage = "buffering"
	case a.mv.player != nil && !a.mv.player.Ready():
		stage = "waiting-for-frame"
	case a.mv.player != nil && a.mv.player.Playing():
		stage = "playing"
	case a.mv.player != nil || a.mv.frame != nil:
		stage = "paused"
	}
	failure := ""
	switch a.mv.err {
	case "unsupported-stream", "timeout", "network-or-service", "sign-in-required", "local-proxy-unavailable", "decoder-open-failed", "video-playback-failed":
		failure = a.mv.err
	case "":
	default:
		failure = "other"
	}
	info := a.mv.streamInfo()
	kind := "unknown"
	switch info.Kind {
	case "dash-avc1", "progressive":
		kind = info.Kind
	}
	resolution := "unknown"
	if pixels := info.Resolution(); pixels > 0 {
		resolution = fmt.Sprintf("%dp", pixels)
	}
	fps := "unknown"
	if info.FPS > 0 {
		fps = fmt.Sprintf("%d", info.FPS)
	}
	return fmt.Sprintf("MV stage: %s\nfailure: %s\nquality limit: %dp\nprefer 60 fps: %t\nselected resolution: %s\nselected fps: %s\nstream type: %s",
		stage, failure, a.mvQualityOptions().Limit(), a.settings.MV60FPS, resolution, fps, kind)
}

// releaseMV 只释放解码器与代理，保留失败状态或当前绑定键供界面提示。
func (a *app) releaseMV() {
	if a.mv.player != nil {
		a.mv.player.Close()
		a.mv.player = nil
	}
	if a.mv.proxy != nil {
		a.mv.proxy.Close()
		a.mv.proxy = nil
	}
}

// closeMV 释放播放器与代理，并清空这首的失败状态。切歌、关闭视图、退出时调用。
func (a *app) closeMV() {
	if a.mv.cancel != nil {
		a.mv.cancel()
	}
	a.releaseMV()
	a.mv = mvState{epoch: a.mv.epoch + 1}
	bump(a.mvRev)
}

// autoMatchMV 在没有绑定时，后台为这首歌找一条 MV 并绑上。
//
// 只在 openMV 里调用，也就是 MV 页签真的会占用画面的时候：离开页签、关掉 MV
// 背景或减少动效都不会联网。同一首歌只试一次，真的什么都搜不到就当没有 MV，
// 退回封面和歌词，不打扰正在听歌的人。
func (a *app) autoMatchMV(tr *music.Track) {
	if !a.settings.MVAutoMatch || a.mvStore == nil || tr == nil {
		return
	}
	key := bindingKeyOf(tr)
	if a.mvAutoTried == nil {
		a.mvAutoTried = map[string]bool{}
	}
	if a.mvAutoTried[key] {
		return
	}
	query := strings.TrimSpace(tr.Name + " " + tr.ArtistNames())
	if query == "" {
		return
	}
	a.mvAutoTried[key] = true
	track, epoch := *tr, a.mv.epoch
	cookie := a.mvCookie()
	// 设置只在开工时读一次，搜索过程中改首选源不影响这一轮。
	order := a.mvSourceOrder()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		pick, ok := autoPickMV(ctx, track, cookie, order)
		a.post(func() { a.autoMatchDone(epoch, key, track, pick, ok) })
	}()
}

// autoPickMV 按源顺序为没有绑定的歌挑一条 MV：前一源没有任何可用结果时才试下一个。
func autoPickMV(ctx context.Context, track music.Track, cookie string, order []mv.SourceID) (mv.Candidate, bool) {
	duration := time.Duration(track.Duration) * time.Millisecond
	for _, source := range order {
		pick, ok := autoPickFromSource(ctx, source, track, duration, cookie)
		if ok {
			return pick, true
		}
		// 整体超时后继续试只会把等待拖得更久。
		if ctx.Err() != nil {
			return mv.Candidate{}, false
		}
	}
	return mv.Candidate{}, false
}

// autoPickFromSource 在一个源里先按严格门槛找，找不到就用歌名再搜一次、直接取第一条。
//
// 兜底是听众定的规则：这类歌常常只有手书、翻制或音频版上传，
// 没有把握的严格门槛会让 MV 页一直空着；宁可先给一个画面，不好再换。
func autoPickFromSource(ctx context.Context, source mv.SourceID, track music.Track, duration time.Duration, cookie string) (mv.Candidate, bool) {
	if query := strings.TrimSpace(track.Name + " " + track.ArtistNames()); query != "" {
		if found, err := mvSearchSource(ctx, source, query, cookie); err == nil {
			ranked := mv.Rank(found, track.Name, track.ArtistNames(), duration, 8)
			if pick, ok := mv.AutoMatch(ranked, track.Name, duration); ok {
				pick.Source = source
				return pick, true
			}
		}
	}
	name := strings.TrimSpace(track.Name)
	if name == "" {
		return mv.Candidate{}, false
	}
	found, err := mvSearchSource(ctx, source, name, cookie)
	if err != nil {
		return mv.Candidate{}, false
	}
	ranked := mv.Rank(found, track.Name, track.ArtistNames(), duration, 8)
	if len(ranked) == 0 {
		return mv.Candidate{}, false
	}
	pick := ranked[0]
	pick.Source = source
	return pick, true
}

// autoMatchDone 在主线程收尾：挑到了就写绑定，两条搜索都空就记下“没搜到”，
// 让 MV 页把原因说出来，而不是让人以为功能没生效。
func (a *app) autoMatchDone(epoch uint64, key string, tr music.Track, pick mv.Candidate, ok bool) {
	// 期间切歌或离开 MV 页签了，这条结果已经过期。
	if a.quitting || a.mv.epoch != epoch {
		return
	}
	if !ok {
		if a.mvAutoNone == nil {
			a.mvAutoNone = map[string]bool{}
		}
		a.mvAutoNone[key] = true
		bump(a.mvRev)
		return
	}
	a.autoMatched(epoch, tr, pick)
}

// mvAutoRefused 报告自动匹配试过但没有把握：MV 页据此说明原因。
func (a *app) mvAutoRefused(tr *music.Track) bool {
	if tr == nil || !a.settings.MVAutoMatch || a.mvStore == nil || !a.mvAutoNone[bindingKeyOf(tr)] {
		return false
	}
	_, bound := a.mvStore.CurrentBinding(tr.Source, tr.ID)
	return !bound
}

// autoMatched 在主线程写入自动匹配的绑定，下一帧的 openMV 会照它加载画面。
func (a *app) autoMatched(epoch uint64, tr music.Track, pick mv.Candidate) {
	// 期间切歌或离开 MV 页签了，这条结果已经过期。
	if a.quitting || a.mv.epoch != epoch || a.mvStore == nil {
		return
	}
	// 听众自己已经挑过一条，自动结果不能覆盖。
	if _, ok := a.mvStore.CurrentBinding(tr.Source, tr.ID); ok {
		return
	}
	_ = a.mvStore.PutBinding(mv.Binding{
		Source:      tr.Source,
		TrackID:     tr.ID,
		MVSource:    candidateSource(pick),
		TrackName:   tr.Name,
		TrackArtist: tr.ArtistNames(),
		VideoID:     pick.VideoID,
		Title:       pick.Title,
		Uploader:    pick.Uploader,
		Thumbnail:   mvThumbnail(pick.Thumbnail),
		DurationMs:  pick.Duration.Milliseconds(),
		Auto:        true,
	})
	bump(a.mvRev)
}

// ensureMVStore 第一次需要时读取绑定与缓存；失败不阻塞播放。
func (a *app) ensureMVStore() {
	if a.mvStore != nil {
		return
	}
	path, err := mvStorePath()
	if err != nil {
		return
	}
	store, err := mv.Open(path)
	if err != nil {
		return
	}
	a.mvStore = store
}

func mvStorePath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "mv.json"), nil
}

func bindingKeyOf(tr *music.Track) string {
	return tr.Source + "\x00" + tr.ID
}

// mvCookie 返回主线程持有的 B 站登录凭据。
func (a *app) mvCookie() string { return a.mvCredential }

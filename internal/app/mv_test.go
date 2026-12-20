package app

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/mv"
	"mygo-music/internal/plugin"
)

// 点击 MV 页签加载已绑定的视频，切到未绑定的歌时取消旧请求。
func TestMVOpensForBoundTrackAndClosesOnTrackChange(t *testing.T) {
	a := newTestApp()
	a.settings.MVBackground = true
	a.settings.MVAutoMatch = false
	tr := music.Track{Source: "fake", ID: "bound", Name: "晴天"}
	a.pl.Cue([]music.Track{tr})
	a.mvStore = newTestMVStore(t, tr.Source, tr.ID)

	// 让解析一直等到切歌取消请求，避免真实联网和固定时长等待。
	started := make(chan context.Context, 1)
	old := mvResolve
	mvResolve = func(ctx context.Context, _ mv.SourceID, _ string, _ mv.QualityOptions, _ string) (*mv.Resolved, error) {
		started <- ctx
		<-ctx.Done()
		return nil, ctx.Err()
	}
	defer func() { mvResolve = old }()
	defer a.closeMV()
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	if err := tt.Click("MV"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mv.key != bindingKeyOf(&tr) || !a.mv.loading {
		t.Fatalf("MV not loading for bound track: key=%q loading=%t", a.mv.key, a.mv.loading)
	}
	ctx := wait(t, started, "MV request")
	a.pl.Cue([]music.Track{{Source: "fake", ID: "next", Name: "雨天"}})
	tt.Frame()
	if ctx.Err() != context.Canceled {
		t.Fatalf("previous MV request after track change: %v", ctx.Err())
	}
	if a.mv.player != nil || a.mv.proxy != nil || a.mv.key != "" || a.mv.loading {
		t.Fatalf("mv state not cleared: %+v", a.mv)
	}
}

// 没绑定的歌不请求 MV。
func TestMVSkipsUnboundTrack(t *testing.T) {
	a := newTestApp()
	a.settings.MVBackground = true
	// 自动匹配会为没绑定的歌联网搜索，这条只验证手动路径不发请求。
	a.settings.MVAutoMatch = false
	a.pl.Cue([]music.Track{{Source: "fake", ID: "unbound", Name: "晴天"}})
	a.mvStore = newTestMVStore(t, "fake", "other")
	a.nowPlaying.Set(true)
	a.npPane.Set(paneMV)
	a.openMV()
	if a.mv.loading || a.mv.key != "" {
		t.Fatalf("mv started for an unbound track: %+v", a.mv)
	}
}

// 没绑定的歌在 MV 页签显示时搜一次并写成自动绑定，之后按它加载画面。
func TestMVAutoMatchBindsWhenMVPageShows(t *testing.T) {
	a := newTestApp()
	old, oldResolve := mvSearchSource, mvResolve
	defer func() { mvSearchSource, mvResolve = old, oldResolve }()
	searches := map[mv.SourceID]int{}
	mvSearchSource = func(_ context.Context, source mv.SourceID, query, _ string) ([]mv.Candidate, error) {
		searches[source]++
		if source != mv.SourceBilibili {
			return nil, nil // 首选源没有结果，回退到 B 站
		}
		return []mv.Candidate{{VideoID: "BVAUTO", Title: query, Duration: 200 * time.Second}}, nil
	}
	mvResolve = func(context.Context, mv.SourceID, string, mv.QualityOptions, string) (*mv.Resolved, error) {
		return nil, errors.New("offline in tests")
	}
	store, err := mv.Open(t.TempDir() + "/mv.json")
	if err != nil {
		t.Fatal(err)
	}
	a.mvStore = store
	tr := song("auto-1", "晴天", "周杰伦")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	ch := posts(a)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneMV)
	// 每帧都会调用 openMV，同一首歌只该搜一轮。
	a.openMV()
	a.openMV()
	runPost(t, ch)
	if searches[mv.SourceNetease] == 0 || searches[mv.SourceBilibili] != 1 {
		t.Fatalf("searches %v, want netease tried and Bilibili searched once", searches)
	}
	binding, ok := store.CurrentBinding("fake", "auto-1")
	if !ok || binding.VideoID != "BVAUTO" || !binding.Auto || binding.MVSource != mv.SourceBilibili {
		t.Fatalf("binding %+v, %v", binding, ok)
	}
	// 下一次 openMV 有绑定可用了，画面开始加载。
	a.openMV()
	if a.mv.key != bindingKeyOf(&tr) {
		t.Fatalf("mv key %q, want %q", a.mv.key, bindingKeyOf(&tr))
	}
}

// 关掉自动匹配后，没绑定的歌不去联网。
func TestMVAutoMatchOffDoesNotSearch(t *testing.T) {
	a := newTestApp()
	old := mvSearchSource
	defer func() { mvSearchSource = old }()
	mvSearchSource = func(context.Context, mv.SourceID, string, string) ([]mv.Candidate, error) {
		t.Error("searched with auto match off")
		return nil, nil
	}
	store, err := mv.Open(t.TempDir() + "/mv.json")
	if err != nil {
		t.Fatal(err)
	}
	a.mvStore = store
	a.settings.MVAutoMatch = false
	tr := song("auto-off", "晴天", "周杰伦")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	a.nowPlaying.Set(true)
	a.npPane.Set(paneMV)
	a.openMV()
}

// 有把握的没找到时，用歌名再搜一次并直接绑第一条。
func TestMVAutoMatchFallsBackToFirstResult(t *testing.T) {
	a := newTestApp()
	old, oldResolve := mvSearchSource, mvResolve
	defer func() { mvSearchSource, mvResolve = old, oldResolve }()
	var queries []string
	mvSearchSource = func(_ context.Context, source mv.SourceID, query, _ string) ([]mv.Candidate, error) {
		if source != mv.SourceBilibili {
			return nil, nil
		}
		queries = append(queries, query)
		// 两条都不满足时长要求，严格门槛会拒绝，兜底才该接手。
		return []mv.Candidate{
			{VideoID: "FIRST", Title: "Emoji 手书", Duration: 90 * time.Second},
			{VideoID: "SECOND", Title: "别的歌", Duration: 200 * time.Second},
		}, nil
	}
	mvResolve = func(context.Context, mv.SourceID, string, mv.QualityOptions, string) (*mv.Resolved, error) {
		return nil, errors.New("offline in tests")
	}
	store, err := mv.Open(t.TempDir() + "/mv.json")
	if err != nil {
		t.Fatal(err)
	}
	a.mvStore = store
	tr := song("fallback-1", "Emoji", "GUMI")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	ch := posts(a)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneMV)
	a.openMV()
	runPost(t, ch)
	binding, ok := store.CurrentBinding("fake", "fallback-1")
	if !ok || binding.VideoID != "FIRST" || !binding.Auto {
		t.Fatalf("binding %+v, %v: want the first result", binding, ok)
	}
	// 兜底那次只用歌名搜。
	if len(queries) != 2 || queries[1] != "Emoji" {
		t.Fatalf("queries %v, want the fallback to search the song name", queries)
	}
}

// 两次都没搜到东西时，MV 页的按钮说明“没搜到”，而不是静悄悄什么都不发生。
func TestMVAutoMatchSaysWhenNothingFound(t *testing.T) {
	a := newTestApp()
	old := mvSearchSource
	defer func() { mvSearchSource = old }()
	mvSearchSource = func(context.Context, mv.SourceID, string, string) ([]mv.Candidate, error) {
		return nil, nil
	}
	store, err := mv.Open(t.TempDir() + "/mv.json")
	if err != nil {
		t.Fatal(err)
	}
	a.mvStore = store
	tr := song("nothing-1", "Emoji", "GUMI")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	ch := posts(a)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneMV)
	a.openMV()
	runPost(t, ch)
	if !a.mvAutoRefused(&tr) {
		t.Fatal("the refusal wasn't recorded")
	}
	tester := ui.NewTester(a.view, 1180, 780)
	settled(tester)
	if err := openNPMore(tester); err != nil {
		t.Fatal(err)
	}
	if _, ok := tester.Find(T("No MV found · Choose")); !ok {
		t.Fatal("the MV page didn't say nothing was found")
	}
}

// 自动结果不覆盖听众自己挑的那一条。
func TestMVAutoMatchKeepsManualBinding(t *testing.T) {
	a := newTestApp()
	a.mvStore = newTestMVStore(t, "fake", "manual-1")
	tr := song("manual-1", "晴天", "周杰伦")
	tr.Source = "fake"
	a.autoMatched(0, tr, mv.Candidate{VideoID: "BVAUTO", Title: "晴天 MV"})
	binding, ok := a.mvStore.CurrentBinding("fake", "manual-1")
	if !ok || binding.VideoID != "BVTEST" || binding.Auto {
		t.Fatalf("binding %+v, %v: the manual choice was replaced", binding, ok)
	}
}

// 离开 MV 页签后才回来的自动结果不写入。
func TestMVAutoMatchDropsStaleResult(t *testing.T) {
	a := newTestApp()
	store, err := mv.Open(t.TempDir() + "/mv.json")
	if err != nil {
		t.Fatal(err)
	}
	a.mvStore = store
	tr := song("stale-1", "晴天", "周杰伦")
	tr.Source = "fake"
	epoch := a.mv.epoch
	a.closeMV() // 切歌或离开页签会让在途的结果过期
	a.autoMatched(epoch, tr, mv.Candidate{VideoID: "BVAUTO", Title: "晴天 MV"})
	if _, ok := store.CurrentBinding("fake", "stale-1"); ok {
		t.Fatal("a stale auto match was written")
	}
}

// 候选写入绑定时必须带音源；同一曲目 ID 在不同音源上不能相撞。
func TestMVBindingUsesSourceAndTrack(t *testing.T) {
	a := newTestApp()
	store, err := mv.Open(t.TempDir() + "/mv.json")
	if err != nil {
		t.Fatal(err)
	}
	a.mvStore = store
	tr := song("same-id", "晴天", "周杰伦")
	tr.Source = "net"
	a.mvDialog = mvDialogState{open: ui.NewSignal(true), track: &tr}
	a.bindMV(mv.Candidate{VideoID: "BV1", Title: "晴天 MV", Uploader: "周杰伦"})
	got, ok := store.CurrentBinding("net", "same-id")
	if !ok || got.VideoID != "BV1" {
		t.Fatalf("binding %+v, %v", got, ok)
	}
	if _, ok := store.CurrentBinding("other", "same-id"); ok {
		t.Fatal("binding leaked to another source")
	}
}

// 打开面板时默认用「歌名 歌手」搜索，候选只截前 8 条。
func TestMVSearchDefaultsToSongAndArtist(t *testing.T) {
	a := newTestApp()
	old := mvSearchAllSources
	defer func() { mvSearchAllSources = old }()
	var asked string
	mvSearchAllSources = func(_ context.Context, query, _ string) ([]mv.Candidate, error) {
		asked = query
		return []mv.Candidate{{Source: mv.SourceBilibili, VideoID: "BV1", Title: "晴天 MV"}}, nil
	}
	ch := posts(a)
	tr := song("t1", "晴天", "周杰伦")
	tr.Source = "net"
	a.openMVDialog(&tr)
	runPost(t, ch)
	if asked != "晴天 周杰伦" || a.mvDialog.query != "晴天 周杰伦" {
		t.Fatalf("query %q / %q", asked, a.mvDialog.query)
	}
	if len(a.mvDialog.candidates) != 1 || a.mvDialog.candidates[0].VideoID != "BV1" {
		t.Fatalf("candidates %+v", a.mvDialog.candidates)
	}
}

// 同名歌在另一个音源已有 MV 时只提示，不改变当前绑定。
func TestMVCrossSourceHint(t *testing.T) {
	a := newTestApp()
	store, err := mv.Open(t.TempDir() + "/mv.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PutBinding(mv.Binding{
		Source: "other", TrackID: "o1", TrackName: "晴天", TrackArtist: "周杰伦", VideoID: "BV9",
	}); err != nil {
		t.Fatal(err)
	}
	a.mvStore = store
	old := mvSearchAllSources
	defer func() { mvSearchAllSources = old }()
	mvSearchAllSources = func(context.Context, string, string) ([]mv.Candidate, error) { return nil, nil }
	ch := posts(a)
	tr := song("t1", "晴天", "周杰伦")
	tr.Source = "net"
	a.openMVDialog(&tr)
	runPost(t, ch)
	if a.mvDialog.hint == "" {
		t.Fatal("no cross-source hint")
	}
}

// 没有绑定的歌也要能从普通歌词页打开 MV 面板。
func TestMVButtonShowsForSongs(t *testing.T) {
	a := newTestApp()
	tr := song("t1", "晴天", "周杰伦")
	a.pl.Cue([]music.Track{tr})
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	if _, ok := tt.Find("MV"); !ok {
		t.Fatal("no MV button")
	}
}

// 减少动效只去掉动效：MV 照常请求。
func TestMVLoadsUnderReducedMotion(t *testing.T) {
	a := newTestApp()
	a.settings.MVBackground = true
	a.settings.MVAutoMatch = false
	tr := song("t1", "晴天", "Artist")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	a.mvStore = newTestMVStore(t, "fake", "t1")
	// 让解析一直等到关闭，避免真实联网。
	started := make(chan context.Context, 1)
	old := mvResolve
	mvResolve = func(ctx context.Context, _ mv.SourceID, _ string, _ mv.QualityOptions, _ string) (*mv.Resolved, error) {
		started <- ctx
		<-ctx.Done()
		return nil, ctx.Err()
	}
	defer func() { mvResolve = old }()
	defer a.closeMV()
	a.nowPlaying.Set(true)
	a.npPane.Set(paneMV)
	tt := ui.NewTester(a.view, 1180, 780)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if a.mv.key != bindingKeyOf(&tr) || !a.mv.loading {
		t.Fatalf("MV not loading under reduce motion: key=%q loading=%t", a.mv.key, a.mv.loading)
	}
	wait(t, started, "MV request")
}

// 首选 MV 源写入后保留，非法值回落到网易。
func TestMVSourcePreferenceSurvivesRestart(t *testing.T) {
	userDataPath, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mygo.App.SetPath(mygo.PathUserData, dir)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, userDataPath) })
	path, err := settingsPath()
	if err != nil {
		t.Fatal(err)
	}
	preferences := defaultSettings()
	preferences.MVSource, preferences.path = string(mv.SourceBilibili), path
	if err := preferences.save(); err != nil {
		t.Fatal(err)
	}
	if loaded := loadSettings(); loaded.MVSource != string(mv.SourceBilibili) {
		t.Fatalf("restored MV source %q, want bilibili", loaded.MVSource)
	}
	if err := os.WriteFile(path, []byte(`{"mvSource":"unknown"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if loaded := loadSettings(); loaded.MVSource != string(mv.SourceNetease) {
		t.Fatalf("unknown MV source %q, want the netease default", loaded.MVSource)
	}
}

// 首选源决定搜索、自动匹配和回退的顺序。
func TestMVSourceOrderFollowsPreference(t *testing.T) {
	a := newTestApp()
	a.settings.MVSource = string(mv.SourceBilibili)
	if order := a.mvSourceOrder(); order[0] != mv.SourceBilibili || order[1] != mv.SourceNetease {
		t.Fatalf("order %v, want bilibili first", order)
	}
	a.settings.MVSource = "bogus"
	if order := a.mvSourceOrder(); order[0] != mv.SourceNetease {
		t.Fatalf("order %v, want the netease default", order)
	}
}

// 画质上限和 60 帧偏好写入后，在重新读取设置时保留。
func TestMVQualityPreferencesSurviveRestart(t *testing.T) {
	userDataPath, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mygo.App.SetPath(mygo.PathUserData, dir)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathUserData, userDataPath) })
	path, err := settingsPath()
	if err != nil {
		t.Fatal(err)
	}
	preferences := defaultSettings()
	preferences.MVQuality, preferences.MV60FPS, preferences.path = 720, false, path
	if err := preferences.save(); err != nil {
		t.Fatal(err)
	}
	loaded := loadSettings()
	if loaded.MVQuality != 720 || loaded.MV60FPS {
		t.Fatalf("restored MV preferences %d / %v", loaded.MVQuality, loaded.MV60FPS)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), `"mvQuality": 720`) {
		t.Fatalf("saved preferences %s, %v", raw, err)
	}
	if err := os.WriteFile(path, []byte(`{"mvBackground":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded = loadSettings()
	if loaded.MVQuality != 1080 || !loaded.MV60FPS {
		t.Fatalf("legacy settings lost the default MV quality preference: %+v", loaded)
	}
}

// 刷新失败只返回通用错误，复制的诊断不包含 Cookie、视频 ID 或上游消息。
func TestMVRefreshUsesCapturedQualityAndSanitizesFailure(t *testing.T) {
	a := newTestApp()
	a.settings.MVQuality, a.mvCredential = 720, "SESSDATA=secret-value"
	oldResolver := mvResolve
	mvResolve = func(_ context.Context, source mv.SourceID, videoID string, options mv.QualityOptions, cookie string) (*mv.Resolved, error) {
		if source != mv.SourceBilibili {
			t.Errorf("MV resolver received unexpected source: %q", source)
		}
		if videoID != "BVTEST" || options.MaxHeight != 720 || cookie != "SESSDATA=secret-value" {
			t.Errorf("MV resolver received unexpected video or preferences: %q, %+v", videoID, options)
		}
		return nil, errors.New("upstream error contains SESSDATA=secret-value")
	}
	defer func() { mvResolve = oldResolver }()
	stale := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer stale.Close()
	options, cookie := a.mvQualityOptions(), a.mvCookie()
	proxy, err := mv.NewProxy(
		&mv.Resolved{
			URL: stale.URL, ExpiresAt: time.Now().Add(time.Hour),
			StreamInfo: mv.StreamInfo{Quality: 80, FPS: 60, Kind: "dash-avc1"},
		},
		mvStreamResolver(mv.SourceBilibili, "BVTEST", options, cookie),
		cookie,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	response, err := http.Get(proxy.URL())
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusBadGateway {
		t.Fatalf("refresh status %d, body %q, error %v", response.StatusCode, body, err)
	}
	if strings.Contains(string(body), "secret-value") || strings.Contains(string(body), "upstream error") {
		t.Fatalf("proxy response exposed an upstream error: %s", body)
	}
	a.mv.key = "bound-track"
	a.mv.proxy = proxy
	a.mvFailed("refresh", "network-or-service")
	diagnostics := a.mvDiagnostics()
	if strings.Contains(diagnostics, "secret-value") || strings.Contains(diagnostics, "upstream error") ||
		strings.Contains(diagnostics, "BVTEST") || strings.Contains(diagnostics, "http") {
		t.Fatalf("diagnostics include private stream details: %s", diagnostics)
	}
	if !strings.Contains(diagnostics, "selected resolution: 1080p") || !strings.Contains(diagnostics, "selected fps: 60") {
		t.Fatalf("diagnostics omitted the selected stream quality: %s", diagnostics)
	}
}

// 同一首歌切换偏好后，旧请求迟到失败不能覆盖新请求状态。
func TestMVDiscardsSupersededLoadResult(t *testing.T) {
	a := newTestApp()
	tr := song("mv-epoch", "MV load")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	a.mvStore = newTestMVStore(t, tr.Source, tr.ID)
	ch := posts(a)
	firstStarted, firstRelease := make(chan struct{}), make(chan struct{})
	secondStarted, secondRelease := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	oldResolver := mvResolve
	mvResolve = func(context.Context, mv.SourceID, string, mv.QualityOptions, string) (*mv.Resolved, error) {
		switch calls.Add(1) {
		case 1:
			close(firstStarted)
			<-firstRelease
			return nil, mv.ErrNoCompatibleStream
		default:
			close(secondStarted)
			<-secondRelease
			return nil, errors.New("new request")
		}
	}
	defer func() { mvResolve = oldResolver }()
	defer func() {
		select {
		case firstRelease <- struct{}{}:
		default:
		}
	}()
	a.nowPlaying.Set(true)
	a.npPane.Set(paneMV)
	a.openMV()
	<-firstStarted
	a.closeMV()
	a.openMV()
	<-secondStarted
	secondRelease <- struct{}{}
	runPost(t, ch)
	if a.mv.err != "network-or-service" || a.mv.failureStage != "resolve" || a.mv.loading {
		t.Fatalf("new request state %+v", a.mv)
	}
	firstRelease <- struct{}{}
	runPost(t, ch)
	if a.mv.failureStage != "resolve" || a.mv.err != "network-or-service" {
		t.Fatalf("late result replaced current request state: %+v", a.mv)
	}
}

// 管理菜单复制的 MV 诊断不包含绑定标识或登录凭据。
func TestMVCopyDiagnosticsMenuOmitsPrivateData(t *testing.T) {
	a := newTestApp()
	tr := song("private-track-id", "Private song")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	a.mvStore = newTestMVStore(t, tr.Source, tr.ID)
	a.mv.key = bindingKeyOf(&tr)
	a.mvCredential = "SESSDATA=private-cookie"
	a.mv.err, a.mv.failureStage = "synthetic upstream details", "untrusted stage"
	a.nowPlaying.Set(true)
	a.npPane.Set(paneMV)
	var copied string
	oldCopy := copyText
	copyText = func(value string) error {
		copied = value
		return nil
	}
	defer func() { copyText = oldCopy }()
	tester := ui.NewTester(a.view, 880, 650)
	tester.MoveTo(ui.Point{X: 160, Y: 60})
	settled(tester)
	if err := clickNPMore(tester, T("Manage MV")); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tester, T("Copy MV diagnostics")); err != nil {
		t.Fatal(err)
	}
	if copied == "" || strings.Contains(copied, "private-cookie") || strings.Contains(copied, "private-track-id") ||
		strings.Contains(copied, "Private song") || strings.Contains(copied, "synthetic upstream details") ||
		strings.Contains(copied, "untrusted stage") {
		t.Fatalf("copied diagnostics exposed private data: %s", copied)
	}
}

// 选择 MV 画质上限后保存实际的质量档位。
func TestMVQualitySelectionSavesPreference(t *testing.T) {
	a := newTestApp()
	a.settingsPage, a.settingsQuery = "playback", "MV Quality Limit"
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	tester := ui.NewTester(a.settingsView, 900, 700)
	settled(tester)
	if err := tester.Click("1080p"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("720p"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if a.settings.MVQuality != 720 {
		t.Fatalf("MV quality limit %d, want 720", a.settings.MVQuality)
	}
	data, err := os.ReadFile(a.settings.path)
	if err != nil || !strings.Contains(string(data), `"mvQuality": 720`) {
		t.Fatalf("saved settings %s, %v", data, err)
	}
}

// 拖动 MV 画面后松手，位置应写入设置并在下一次进入时恢复。
func TestMVBackgroundDragPersistsPosition(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	tr := song("mv-drag", "晴天", "周杰伦")
	a.pl.Cue([]music.Track{tr})
	a.mv.key = bindingKeyOf(&tr)
	frame := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 32, 18)))
	a.mv.frame = frame
	a.nowPlaying.Set(true)
	a.npPane.Set(paneMV)
	a.npT.Set(1)

	tester := ui.NewTester(a.view, 1180, 780)
	tester.Frame()
	picture, ok := tester.Find("MV picture")
	if !ok {
		t.Fatal("MV picture not present")
	}
	x, y := picture.X+picture.W*.08, picture.Y+picture.H*.25
	tester.Press(ui.Point{X: x, Y: y}, 0)
	for step := 1; step <= 6; step++ {
		tester.Advance(16 * time.Millisecond)
		tester.MoveTo(ui.Point{X: x + 40*float32(step)/6, Y: y + 20*float32(step)/6})
	}
	tester.Release(ui.Point{X: x + 40, Y: y + 20})
	tester.Advance(time.Second)
	if a.mv.pan.X == 0 && a.mv.pan.Y == 0 {
		t.Fatalf("drag did not move the canvas: %+v, picture=%+v", a.mv.pan, picture)
	}
	data, err := os.ReadFile(a.settings.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &a.settings); err != nil {
		t.Fatal(err)
	}
	pan := a.mv.pan
	// 真正离开再进入页签，确保重新挂载时从磁盘持久化的百分比还原位置。
	a.npPane.Set(paneLyrics)
	tester.Frame()
	if a.mv.frame != nil || a.mv.key != "" {
		t.Fatal("MV resources survived leaving the pane")
	}
	a.mv.key, a.mv.frame = bindingKeyOf(&tr), frame
	a.npPane.Set(paneMV)
	tester.Frame()
	if difference := a.mv.pan.X - pan.X; difference < -0.01 || difference > 0.01 {
		t.Fatalf("restored position %+v, want %+v", a.mv.pan, pan)
	}
}

// 隐藏歌词只影响视频画面，关掉 MV 背景后歌词要恢复。
func TestMVHiddenLyricsReturnWithoutVideo(t *testing.T) {
	a := newTestApp()
	tr := song("mv-lyrics", "Lyrics fallback")
	a.pl.Cue([]music.Track{tr})
	const line = "A line that stays when the video goes away"
	a.pl.SetLyrics(lyrics.Build("[00:01]"+line, ""))
	a.mv.key = bindingKeyOf(&tr)
	a.mv.frame = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 32, 18)))
	a.nowPlaying.Set(true)
	a.npPane.Set(paneMV)
	a.npT.Set(1)
	a.settings.MVHideLyrics = true
	tester := ui.NewTester(a.view, 880, 650)
	settled(tester)
	if _, ok := tester.Find(line); ok {
		t.Fatal("lyrics visible over the video")
	}
	a.settings.MVBackground = false
	bump(a.settingsRev)
	settled(tester)
	if _, ok := tester.Find(line); !ok {
		t.Fatal("fallback lyrics missing without video")
	}
}

// 窄窗里通过管理菜单修改音画偏移，仍保留这首歌的绑定。
func TestMVManageMenuChangesOffset(t *testing.T) {
	a := newTestApp()
	tr := song("mv-menu", "MV menu")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	a.mvStore = newTestMVStore(t, tr.Source, tr.ID)
	a.mv.key = bindingKeyOf(&tr)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneMV)
	a.npT.Set(1)
	tester := ui.NewTester(a.view, 880, 650)
	tester.MoveTo(ui.Point{X: 160, Y: 60})
	settled(tester)
	clickNPMore(tester, T("Manage MV"))
	if err := chooseMenuItem(tester, T("Advance video by 100 ms")); err != nil {
		t.Fatal(err)
	}
	binding, ok := a.mvStore.CurrentBinding(tr.Source, tr.ID)
	if !ok || binding.OffsetMs != 100 || !a.mv.forceSync {
		t.Fatalf("expected a persisted +100 ms offset and forced sync, got %+v", binding)
	}
}

// 加载失败时保留绑定键并显示可点击的回退提示。
func TestMVFailureShowsFallbackStatus(t *testing.T) {
	a := newTestApp()
	tr := song("t1", "晴天", "周杰伦")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	a.mvStore = newTestMVStore(t, "fake", "t1")
	a.nowPlaying.Set(true)
	a.npPane.Set(paneLyrics)
	a.settings.MVBackground = false
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	a.settings.MVBackground = true
	a.mv.key = bindingKeyOf(&tr)
	a.npPane.Set(paneMV)
	tt.Frame()
	// 模拟异步失败回调，直接赋值不会通知已挂载的播放页。
	a.mvFailed("resolve", "synthetic failure")
	label := a.mvFailureLabel(a.pl.Current())
	if label == "" {
		t.Fatalf("failure state missing: key=%q current=%q err=%q", a.mv.key, bindingKeyOf(a.pl.Current()), a.mv.err)
	}
	tt.Frame()
	if a.mv.err != "synthetic failure" {
		t.Fatalf("failure state changed: err=%q key=%q current=%q", a.mv.err, a.mv.key, bindingKeyOf(a.pl.Current()))
	}
	if _, ok := tt.Find(label); !ok {
		t.Fatal("no MV failure status")
	}
	if a.mv.key == "" {
		t.Fatal("failure cleared the binding key")
	}
}

// MV 歌词原先被展开的待播遮住，缩放后也应能点到歌词并跳到对应进度。
func TestMVSeekWithQueueOpen(t *testing.T) {
	a, lines := stagePreviewSong()
	a.settings.MVBackground = true
	a.npPane.Set(paneMV)
	a.pl.Seek(lines[2].At)
	tt := ui.NewTester(a.view, 1240, 790)
	settled(tt)
	clickPlaying(t, tt, "Queue")
	tt.Resize(880, 580)
	settled(tt)
	if r, ok := tt.Find(lines[1].Text); !ok || r.X+r.W > 880-queueDrawerWidth(880) {
		t.Fatalf("lyrics under queue: %+v", r)
	}
	clickPlaying(t, tt, lines[1].Text)
	if a.pl.Position() != lines[1].At || a.npDrawer.Peek() != paneQueue || a.npPane.Peek() != paneMV {
		t.Fatal("seeking from the lyric changed the MV or its queue")
	}
}

// 观看模式藏起歌词和控件，点画面唤出，Esc 退回复原。
func TestMVWatchModeHidesChromeAndToggles(t *testing.T) {
	a := newTestApp()
	tr := song("mv-watch", "Watch mode")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	const line = "A line that hides in watch mode"
	a.pl.SetLyrics(lyrics.Build("[00:01]"+line, ""))
	a.mvStore = newTestMVStore(t, tr.Source, tr.ID)
	a.mv.key = bindingKeyOf(&tr)
	a.mv.frame = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 32, 18)))
	a.nowPlaying.Set(true)
	a.npPane.Set(paneMV)
	a.npT.Set(1)
	tester := ui.NewTester(a.view, 880, 650)
	tester.MoveTo(ui.Point{X: 160, Y: 60})
	settled(tester)
	clickNPMore(tester, T("Manage MV"))
	if err := chooseMenuItem(tester, T("Watch mode")); err != nil {
		t.Fatal(err)
	}
	settled(tester)
	if _, ok := tester.Find(line); ok {
		t.Fatal("lyrics visible in watch mode")
	}
	if _, ok := tester.Find(T("Close")); ok {
		t.Fatal("top controls visible before the picture is clicked")
	}
	if _, ok := tester.Find(T("Progress")); ok {
		t.Fatal("playback controls visible before the picture is clicked")
	}
	tester.ClickAt(ui.Point{X: 440, Y: 325})
	settled(tester)
	if _, ok := tester.Find(T("Close")); !ok {
		t.Fatal("controls did not appear after clicking the picture")
	}
	// 待播和评论应盖在视频上，点画面或第一次按 Esc 只关闭右栏。
	clickPlaying(t, tester, T("Queue"))
	tester.ClickAt(ui.Point{X: 200, Y: 325})
	if a.npDrawer.Peek() != 0 || !a.mv.controls || !a.mv.watching || a.npPane.Peek() != paneMV {
		t.Fatal("dismissing the queue changed watch mode")
	}
	clickPlaying(t, tester, T("Comments"))
	if a.npDrawer.Peek() != paneComments || a.npPane.Peek() != paneMV {
		t.Fatal("comments replaced the video")
	}
	tester.Key(0, ui.KeyEscape)
	if a.npDrawer.Peek() != 0 || !a.mv.watching {
		t.Fatal("escape did not close the comments first")
	}
	tester.Key(0, ui.KeyEscape)
	settled(tester)
	if a.mv.watching {
		t.Fatal("escape did not leave watch mode")
	}
}

// 两个源都有结果时按源分组，网易在前，组内各自排序。
func TestMVSearchGroupsBothSources(t *testing.T) {
	a := newTestApp()
	old := mvSearchAllSources
	defer func() { mvSearchAllSources = old }()
	mvSearchAllSources = func(context.Context, string, string) ([]mv.Candidate, error) {
		return []mv.Candidate{
			{Source: mv.SourceBilibili, VideoID: "BV1", Title: "晴天"},
			{Source: mv.SourceNetease, VideoID: "1001", Title: "晴天"},
		}, nil
	}
	ch := posts(a)
	tr := song("grouped", "晴天", "周杰伦")
	tr.Duration, tr.Source = 269000, "net"
	a.openMVDialog(&tr)
	runPost(t, ch)
	got := a.mvDialog.candidates
	if len(got) != 2 || got[0].Source != mv.SourceNetease || got[1].Source != mv.SourceBilibili {
		t.Fatalf("candidates %+v, want the netease group first", got)
	}
}

// 手动挑另一个源的候选后当前源跟着换，原有那条绑定仍然保留；重启后仍是这个选择。
func TestMVBindSwitchesSources(t *testing.T) {
	a := newTestApp()
	path := t.TempDir() + "/mv.json"
	store, err := mv.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a.mvStore = store
	tr := song("switch", "晴天", "周杰伦")
	tr.Source = "net"
	a.mvDialog = mvDialogState{open: ui.NewSignal(true), track: &tr}
	a.bindMV(mv.Candidate{Source: mv.SourceNetease, VideoID: "1001", Title: "晴天"})
	if got, ok := store.CurrentBinding("net", "switch"); !ok || got.MVSource != mv.SourceNetease || got.VideoID != "1001" {
		t.Fatalf("binding after netease pick: %+v ok=%v", got, ok)
	}

	a.mvDialog = mvDialogState{open: ui.NewSignal(true), track: &tr}
	a.bindMV(mv.Candidate{Source: mv.SourceBilibili, VideoID: "BV1", Title: "晴天"})
	if got, ok := store.CurrentBinding("net", "switch"); !ok || got.MVSource != mv.SourceBilibili || got.VideoID != "BV1" {
		t.Fatalf("binding after bilibili pick: %+v ok=%v", got, ok)
	}
	if kept, ok := store.Binding("net", "switch", mv.SourceNetease); !ok || kept.VideoID != "1001" {
		t.Fatalf("netease binding lost after switching: %+v ok=%v", kept, ok)
	}

	// 重新打开存储模拟重启：仍然直接用 B 站那条。
	reopened, err := mv.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := reopened.CurrentBinding("net", "switch"); !ok || got.MVSource != mv.SourceBilibili || got.VideoID != "BV1" {
		t.Fatalf("binding after restart: %+v ok=%v", got, ok)
	}
}

// 首选源有合格结果时不会再去搜下一个源。
func TestMVAutoMatchStopsAtFirstSource(t *testing.T) {
	a := newTestApp()
	old, oldResolve := mvSearchSource, mvResolve
	defer func() { mvSearchSource, mvResolve = old, oldResolve }()
	bilibiliSearches := 0
	mvSearchSource = func(_ context.Context, source mv.SourceID, query, _ string) ([]mv.Candidate, error) {
		if source == mv.SourceBilibili {
			bilibiliSearches++
			return nil, nil
		}
		return []mv.Candidate{{VideoID: "1001", Title: query, Duration: 200 * time.Second}}, nil
	}
	mvResolve = func(context.Context, mv.SourceID, string, mv.QualityOptions, string) (*mv.Resolved, error) {
		return nil, errors.New("offline in tests")
	}
	store, err := mv.Open(t.TempDir() + "/mv.json")
	if err != nil {
		t.Fatal(err)
	}
	a.mvStore = store
	tr := song("first-source", "晴天", "周杰伦")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	ch := posts(a)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneMV)
	a.openMV()
	runPost(t, ch)
	if bilibiliSearches != 0 {
		t.Fatalf("searched Bilibili %d times, want 0", bilibiliSearches)
	}
	binding, ok := store.CurrentBinding("fake", "first-source")
	if !ok || binding.MVSource != mv.SourceNetease || binding.VideoID != "1001" {
		t.Fatalf("binding %+v ok=%v, want the netease pick", binding, ok)
	}
}

func newTestMVStore(t *testing.T, source, trackID string) *mv.Store {
	t.Helper()
	store, err := mv.Open(t.TempDir() + "/mv.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PutBinding(mv.Binding{Source: source, TrackID: trackID, VideoID: "BVTEST"}); err != nil {
		t.Fatal(err)
	}
	return store
}

// 两个源各有一条绑定时，当前源取流失败会按顺序换到另一个源。
func TestMVFallsBackToNextSource(t *testing.T) {
	a := newTestApp()
	old := mvResolve
	defer func() { mvResolve = old }()
	var tried []mv.SourceID
	mvResolve = func(_ context.Context, source mv.SourceID, _ string, _ mv.QualityOptions, _ string) (*mv.Resolved, error) {
		tried = append(tried, source)
		return nil, errors.New("offline in tests")
	}
	store, err := mv.Open(t.TempDir() + "/mv.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []mv.Binding{
		{Source: "fake", TrackID: "fallback", MVSource: mv.SourceNetease, VideoID: "1001"},
		{Source: "fake", TrackID: "fallback", MVSource: mv.SourceBilibili, VideoID: "BV1"},
	} {
		if err := store.PutBinding(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SelectSource("fake", "fallback", mv.SourceNetease); err != nil {
		t.Fatal(err)
	}
	a.mvStore = store
	tr := song("fallback", "晴天", "周杰伦")
	tr.Source = "fake"
	a.pl.Cue([]music.Track{tr})
	ch := posts(a)
	a.nowPlaying.Set(true)
	a.npPane.Set(paneMV)
	a.openMV()
	runPost(t, ch) // 首选源失败，换到下一个源
	runPost(t, ch) // 下一个源也失败，停在这里
	if len(tried) != 2 || tried[0] != mv.SourceNetease || tried[1] != mv.SourceBilibili {
		t.Fatalf("tried sources %v, want netease then bilibili", tried)
	}
	if got, _ := store.CurrentBinding("fake", "fallback"); got.MVSource != mv.SourceBilibili {
		t.Fatalf("current source = %q, want bilibili after fallback", got.MVSource)
	}
	if a.mv.err == "" {
		t.Fatal("both sources failed but no failure state was recorded")
	}
}

// 清晰度不兼容和登录失效不触发换源，避免无谓地切走听众的选择。
func TestMVKeepsSourceOnUnsupportedOrAuthFailure(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"unsupported stream", mv.ErrNoCompatibleStream},
		{"sign-in required", mv.ErrUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			old := mvResolve
			defer func() { mvResolve = old }()
			tried := 0
			mvResolve = func(context.Context, mv.SourceID, string, mv.QualityOptions, string) (*mv.Resolved, error) {
				tried++
				return nil, tc.err
			}
			store, err := mv.Open(t.TempDir() + "/mv.json")
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range []mv.Binding{
				{Source: "fake", TrackID: "keep", MVSource: mv.SourceNetease, VideoID: "1001"},
				{Source: "fake", TrackID: "keep", MVSource: mv.SourceBilibili, VideoID: "BV1"},
			} {
				if err := store.PutBinding(b); err != nil {
					t.Fatal(err)
				}
			}
			if err := store.SelectSource("fake", "keep", mv.SourceNetease); err != nil {
				t.Fatal(err)
			}
			a.mvStore = store
			tr := song("keep", "晴天", "周杰伦")
			tr.Source = "fake"
			a.pl.Cue([]music.Track{tr})
			ch := posts(a)
			a.nowPlaying.Set(true)
			a.npPane.Set(paneMV)
			a.openMV()
			runPost(t, ch)
			if tried != 1 {
				t.Fatalf("tried %d sources, want no fallback", tried)
			}
			if got, _ := store.CurrentBinding("fake", "keep"); got.MVSource != mv.SourceNetease {
				t.Fatalf("current source = %q, want the original netease binding", got.MVSource)
			}
		})
	}
}

// staticMVSource 是只用来验证源选择的假源。
type staticMVSource struct{ id mv.SourceID }

func (s staticMVSource) ID() mv.SourceID { return s.id }
func (s staticMVSource) Label() string   { return string(s.id) }
func (s staticMVSource) Search(context.Context, string) ([]mv.Candidate, error) {
	return nil, nil
}
func (s staticMVSource) Resolve(context.Context, string) (*mv.Resolved, error) {
	return nil, errors.New("no")
}
func (s staticMVSource) PageURL(string) string { return "" }

// 装了插件后同名内置源让位：插件自己处理加密，不需要 API 服务。
func TestMVSourceForPrefersPlugin(t *testing.T) {
	old := mvPluginSources
	defer func() { mvPluginSources = old }()
	fake := staticMVSource{id: mv.SourceNetease}
	mvPluginSources = []mv.Source{fake}
	if got := mvSourceFor(mv.SourceNetease, "", mv.QualityOptions{}); got != fake {
		t.Fatalf("source %T, want the plugin", got)
	}
	// 别的源不受影响。
	if _, ok := mvSourceFor(mv.SourceBilibili, "", mv.QualityOptions{}).(*mv.Bilibili); !ok {
		t.Fatal("bilibili source replaced")
	}
}

// 只提供 MV 能力的插件不进侧边栏，但仍留在 Plugins 页并作为 MV 源。
func TestMVCapablePluginStaysOutOfSidebar(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "netease")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"netease-mv","name":"NetEase","mvSource":"netease"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "index.js"), []byte(`
export function mvSearch() { return []; }
export function mvResolve() { return {}; }
`), 0o644)
	p, err := plugin.Load(dir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)

	a := newTestApp()
	a.plugins = append(a.plugins, p)
	a.allLibs = append(a.allLibs, newLibrary(p))
	a.enabledChanged()
	if slices.ContainsFunc(a.libs, func(l *library) bool { return l.id == "netease-mv" }) {
		t.Fatal("MV-only plugin shows in the sidebar")
	}
	tt := pluginsView(a, 780)
	settled(tt)
	clickShortcut(t, tt, "Manage NetEase")
	clickShortcut(t, tt, "Enable NetEase")
	if len(a.mvSources()) != 0 {
		t.Fatal("MV-only plugin was treated as already disabled")
	}
	clickShortcut(t, tt, "Enable NetEase")
	sources := a.mvSources()
	if len(sources) != 1 || sources[0].ID() != mv.SourceNetease {
		t.Fatalf("mv sources %+v", sources)
	}
}

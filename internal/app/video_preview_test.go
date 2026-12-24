package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 以前拖动只更新了下方字幕，预览还在用样式库的缩略图。校准只能影响歌词，不能改掉选帧时间。
func TestVideoPreviewSeekAndCover(t *testing.T) {
	a := newTestApp()
	tr := stageVideoTestTrack()
	a.pl.Cue([]music.Track{tr})
	a.pl.SetLyrics(lyrics.Build("[00:00]开头\n[00:14]中间\n[00:22]结尾", ""))
	a.settings.LyricsOffsetMs = 4700
	a.settings.SongLyricsOffsets = map[string]int{a.lyricTimingKey(a.pl.Current()): 200}
	a.openStageVideoExport(tr)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	p := a.videoPreview
	p.job.out, p.job.ready = make(chan stageWebUpdate, 1), true
	p.updateScene(a)
	if err := tt.Click(T("Video preview position")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case frame := <-p.job.out:
		lines, _ := frame.scene["lines"].([]stageWebLine)
		if len(lines) != 3 || lines[1].Text != "中间" || frame.clock.Media != 15 || frame.clock.Pos != 14.8 || frame.clock.Playing {
			t.Fatalf("预览时钟或作品歌词不符 %v, %v", frame.clock, lines)
		}
	default:
		t.Fatal("拖动后没有给舞台发新时间")
	}
	for _, label := range []string{T("Tall 9:16"), "720p", T("Use Frame as Cover")} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settled(tt)
	}
	if a.videoPreview != p || p.position.Peek() != 15 || a.stageVideoDraft.work.Versions[1].CoverAt != 15*time.Second || a.pl.Position() != 0 {
		t.Fatal("切换画幅或选帧重置了时间，或拖动影响了原曲")
	}
	p.job.options.clipStart = 15 * time.Second
	if clock := p.job.frameClock(0); clock.Pos != 14.8 || clock.Media != 15 {
		t.Fatalf("成片与预览使用了不同的校准 %v", clock)
	}
}

func videoPreviewFixture(t *testing.T) (*app, *ui.Tester, chan func()) {
	t.Helper()
	a := newTestApp()
	without(a, "isLiked")
	ch := posts(a)
	tr := stageVideoTestTrack()
	a.pl.Cue([]music.Track{tr})
	a.pl.SetLyrics(nil)
	a.volume = 0
	out := audio.NewPlayer(&silence{})
	out.SetVolume(0)
	out.Play()
	a.pl.Attach(out)
	t.Cleanup(out.Close)
	path := filepath.Join(t.TempDir(), "preview.wav")
	if err := os.WriteFile(path, testWAV(8000, make([]int16, 2*8000*30)), 0600); err != nil {
		t.Fatal(err)
	}
	fake(a).stream = func(id, quality string) (*music.Stream, error) {
		return &music.Stream{URL: music.FileURL(path), Type: "wav"}, nil
	}
	a.openStageVideoExport(tr)
	tt := ui.NewTester(a.view, 1180, 780)
	settled(tt)
	t.Cleanup(func() {
		if p := a.videoPreview; p != nil {
			p.close(a)
		}
	})
	return a, tt, ch
}

// 只有试听真正开始才让出原曲，暂停或离开后恢复它，用户在底栏的操作优先。
func TestVideoPreviewAudioHandoff(t *testing.T) {
	a, tt, ch := videoPreviewFixture(t)
	click := func(name string) {
		t.Helper()
		if err := tt.Click(T(name)); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	p := a.videoPreview
	click("Play preview")
	if !a.pl.Playing() {
		t.Fatal("音频还未准备好就暂停了原曲")
	}
	click("Video preview position")
	runPost(t, ch)
	tt.Frame()
	if p.audio == nil || !p.audio.Playing() || p.audio.Position() < 14*time.Second || a.pl.Playing() {
		t.Fatal("没有从准备过程中选择的位置试听，或两首歌同时播放")
	}
	path := p.job.audioPath
	click("Pause preview")
	if p.audio.Playing() || !a.pl.Playing() {
		t.Fatal("暂停试听没有交还播放权")
	}
	click("Play preview")
	a.pl.Seek(5 * time.Second)
	tt.Frame()
	if p.audio.Playing() || a.pl.Playing() {
		t.Fatal("用户手动定位后仍有声音")
	}
	click("Play preview")
	click("View Projects")
	settled(tt)
	if a.videoPreview != nil || a.pl.Playing() {
		t.Fatal("用户已暂停的原曲不应在退出时恢复")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("临时音频未清理 %v", err)
	}
}

// 在准备阶段取消、失败后重试，或换掉队列里的同一首歌，旧回调不能抢回原曲。
func TestVideoPreviewLateAudio(t *testing.T) {
	a, tt, ch := videoPreviewFixture(t)
	p := a.videoPreview
	play := func() {
		t.Helper()
		if err := tt.Click(T("Play preview")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	play()
	if err := tt.Click(T("Stop Preview")); err != nil {
		t.Fatal(err)
	}
	runPost(t, ch)
	tt.Frame()
	if !a.pl.Playing() || p.audio != nil || p.active() {
		t.Fatal("取消后仍开始了试听")
	}
	stream := fake(a).stream
	fake(a).stream = nil
	play()
	runPost(t, ch)
	tt.Frame()
	if !a.pl.Playing() || p.state.Peek() != previewFailed {
		t.Fatal("音源失败未保留原曲和重试机会")
	}
	fake(a).stream = stream
	play()
	a.pl.Cue([]music.Track{stageVideoTestTrack()})
	runPost(t, ch)
	tt.Frame()
	if !a.pl.Playing() || p.audio != nil || p.active() {
		t.Fatal("离开原队列项之后仍开始了试听")
	}
	play()
	runPost(t, ch)
	tt.Frame()
	if p.audio == nil || !p.audio.Playing() || a.pl.Playing() {
		t.Fatal("重试未启动试听")
	}
	if err := tt.Click(T("View Projects")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	if a.videoPreview != nil || !a.pl.Playing() {
		t.Fatal("退出制作页没有恢复原曲")
	}
}

// 重开作品时底栏可能在播放别的歌，歌词重试应只访问作品的音源和歌曲。
func TestVideoPreviewLyricsRetry(t *testing.T) {
	a := newTestApp()
	without(a, "isLiked")
	ch := posts(a)
	tr := stageVideoTestTrack()
	a.pl.Cue([]music.Track{song("else", "其他歌曲")})
	a.pl.SetLyrics(lyrics.Build("[00:00]原曲", ""))
	fake(a).lyrics = func(id string) (*music.Lyrics, error) { return nil, music.ErrUnavailable }
	a.openStageVideoExport(tr)
	tt := ui.NewTester(a.view, 880, 580)
	runPost(t, ch)
	settled(tt)
	fake(a).lyrics = func(id string) (*music.Lyrics, error) {
		if id != tr.ID {
			return nil, music.ErrUnavailable
		}
		return &music.Lyrics{LRC: "[00:00]作品"}, nil
	}
	if err := tt.Click(T("Lyrics unavailable · Retry")); err != nil {
		t.Fatal(err)
	}
	runPost(t, ch)
	tt.Frame()
	lines, _ := a.pl.Lyrics()
	if a.videoPreview.line() != "作品" || len(lines) != 1 || lines[0].Text != "原曲" {
		t.Fatal("重试使用了错误的歌词，或改动了原曲")
	}
}

// 缺失的音源不能用底栏音源替代，即使它们有同编号的歌曲。
func TestVideoPreviewMissingSource(t *testing.T) {
	a := newTestApp()
	tr := stageVideoTestTrack()
	a.pl.Cue([]music.Track{tr})
	a.pl.SetLyrics(lyrics.Build("[00:00]其他录音", ""))
	tr.Source = "removed"
	a.openStageVideoExport(tr)
	tt := ui.NewTester(a.view, 880, 580)
	settled(tt)
	if p := a.videoPreview; p.job.src != nil || len(p.lines) > 0 {
		t.Fatal("旧作品借用了另一音源的同号歌曲")
	}
	if err := tt.Click(T("Play preview")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.videoPreview.state.Peek() != previewFailed {
		t.Fatal("缺少音源时应原位提示试听失败")
	}
}

// 剪辑中的空格、头尾循环只控制本次试听，切换画幅前确认放弃后才退出并交还原曲。
func TestVideoPreviewClipLoop(t *testing.T) {
	a, tt, ch := videoPreviewFixture(t)
	p := a.videoPreview
	click := func(label string) {
		t.Helper()
		if err := tt.Click(T(label)); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	// 先让常规制作预览准备测试 WAV，剪辑只读取该文件，不再向音源发请求。
	click("Play preview")
	runPost(t, ch)
	tt.Frame()
	click("Pause preview")
	click("Clip")
	settled(tt)
	e := p.editor
	if e == nil || !e.t.loading {
		t.Fatal("未使用作品音频准备波形")
	}
	runPost(t, ch)
	tt.Frame()
	if e.t.loading || len(e.t.wave) == 0 || e.t.waveError != "" {
		t.Fatal("波形未就绪")
	}
	e.t.setRange(5*time.Second, 18*time.Second)
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !e.t.playing || !a.pl.Playing() {
		t.Fatal("空格没有在准备试听期间保留主播放")
	}
	runPost(t, ch)
	tt.Frame()
	if e.audio == nil || !e.audio.Playing() || a.pl.Playing() || e.from != 5*time.Second || e.to != 18*time.Second {
		t.Fatal("试听没有从选段开始或没有暂停原曲")
	}
	click("Hear end")
	// 手动将解码器置于停止状态，再驱动一次时钟，不等待真实播放时间。
	e.audio.Pause()
	e.tick(a)
	if !e.audio.Playing() || p.position.Peek() != 15 || e.audio.Duration() != 3*time.Second || a.pl.Playing() {
		t.Fatal("结尾循环越过当前试听范围或中途交还原曲")
	}
	click("Loop clip")
	click("Hear start")
	e.audio.Pause()
	e.tick(a)
	if e.t.playing || p.position.Peek() != 8 || !a.pl.Playing() {
		t.Fatal("关闭循环后未停在开头三秒的边界并恢复原曲")
	}
	tt.Frame()
	click("Play Preview")
	click("Tall 9:16")
	settled(tt)
	click("Discard changes")
	settled(tt)
	if a.videoPreview != p || p.editor != nil || e.audio != nil || !a.stageVideoDraft.portrait || a.stageVideoDraft.work.Versions[0].Clip || !a.pl.Playing() {
		t.Fatal("切换画幅时未结束原版试听，或放弃仍然提交了编辑")
	}
}

// 后退也必须先处理未确认的切点；继续编辑不能推进历史，放弃后才真正离开。
func TestVideoClipBackConfirmation(t *testing.T) {
	a, tt, _ := videoPreviewFixture(t)
	clickShare(t, tt, T("Clip"))
	settled(tt)
	e := a.videoPreview.editor
	e.t.start = 2 * time.Second
	n := len(a.history)
	a.back()
	settled(tt)
	clickShare(t, tt, T("Continue Editing"))
	if a.route.page != pageVideoEditor || len(a.history) != n || a.videoPreview.editor.t.start != 2*time.Second {
		t.Fatal("returning to the clip changed the history or the selection")
	}
	a.back()
	settled(tt)
	clickShare(t, tt, T("Discard changes"))
	settled(tt)
	if len(a.history) != n-1 || a.videoPreview != nil || a.stageVideoDraft.work.Versions[0].Clip {
		t.Fatal("discard failed to go back once without committing the cut")
	}
}

// 常规试听先解析出了录音时，剪辑交回的切点不能在下一次导出时换版。
func TestVideoClipPinsPreviewRecording(t *testing.T) {
	a, tt, ch := videoPreviewFixture(t)
	stream := fake(a).stream
	fake(a).stream = func(id, quality string) (*music.Stream, error) {
		st, err := stream(id, quality)
		st.PlaybackID = "preview-take"
		return st, err
	}
	p := a.videoPreview
	p.toggle(a)
	runPost(t, ch)
	p.pause(a, true)
	if err := tt.Click(T("Clip")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	runPost(t, ch)
	p.editor.t.setRange(time.Second, 6*time.Second)
	p.editor.t.onDone()
	w := a.stageVideoDraft.work
	if !w.Versions[0].Clip || w.Versions[1].Clip || w.draft(false).track.PlaybackID != "preview-take" || w.draft(true).track.PlaybackID != "preview-take" {
		t.Fatal("剪辑版本没有保留本次试听的录音，或改动了另一画幅的范围")
	}
}

// 已连接曲库未命中缓存时，同一次剪辑只准备一次音频；关页只清理自己的临时副本。
func TestVideoClipConnectedLibraryPreview(t *testing.T) {
	a, tt, posted := videoPreviewFixture(t)
	wav := testWAV(8000, make([]int16, 2*8000*30))
	var requests atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(wav)
	}))
	defer source.Close()
	fake(a).stream = func(id, quality string) (*music.Stream, error) {
		return &music.Stream{URL: source.URL, Type: "wav", PlaybackID: "take"}, nil
	}
	if err := tt.Click(T("Clip")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	e := a.videoPreview.editor
	e.t.listen(0)
	until(t, posted, func() bool { return !e.t.loading && (e.audio != nil || !e.t.playing) })
	if e.audio == nil || len(e.t.wave) == 0 || e.recording != "take" || requests.Load() != 1 {
		t.Fatalf("missing or mismatched preview: %q %q requests=%d", e.t.waveError, e.t.playError, requests.Load())
	}
	path := e.path
	e.t.onCancel()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("temporary clip remained after closing: %v", err)
	}
}

// 窗口退出会丢弃已送达但还没执行的回调，两个交接点都必须能直接清掉试听副本。
func TestVideoClipQuitBeforeCallback(t *testing.T) {
	for _, stage := range []string{"wave", "decoder"} {
		t.Run(stage, func(t *testing.T) {
			a, tt, posted := videoPreviewFixture(t)
			wav := testWAV(8000, make([]int16, 2*8000*30))
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "audio/wav")
				w.Write(wav)
			}))
			defer server.Close()
			fake(a).stream = func(id, quality string) (*music.Stream, error) {
				return &music.Stream{URL: server.URL, Type: "wav"}, nil
			}
			if err := tt.Click(T("Clip")); err != nil {
				t.Fatal(err)
			}
			settled(tt)
			e := a.videoPreview.editor
			if stage == "decoder" {
				until(t, posted, func() bool { return !e.t.loading })
				e.t.listen(0)
			}
			select {
			case <-posted: // 模拟窗口销毁，故意不运行这个回调。
			case <-time.After(2 * time.Second):
				t.Fatal("no pending clip result")
			}
			p := e.pending.Load()
			if p == nil || p.tempDir == "" || (stage == "decoder" && p.audio == nil) {
				t.Fatal("preview resource not prepared")
			}
			if _, err := os.Stat(p.tempDir); err != nil {
				t.Fatal(err)
			}
			a.quitting = true
			a.videoPreview.close(a)
			if _, err := os.Stat(p.tempDir); !os.IsNotExist(err) {
				t.Fatalf("temporary clip remained on quit: %v", err)
			}
		})
	}
}

// 关闭时仍在准备的解码器不得启动；试听中换掉队列里的同一首歌也不能由旧试听恢复。
func TestVideoClipLateAudio(t *testing.T) {
	a, tt, ch := videoPreviewFixture(t)
	p := a.videoPreview
	p.toggle(a)
	runPost(t, ch)
	p.pause(a, true)
	enter := func() *clipEditor {
		t.Helper()
		if err := tt.Click(T("Clip")); err != nil {
			t.Fatal(err)
		}
		settled(tt)
		runPost(t, ch)
		e := p.editor
		e.t.listen(0)
		return e
	}
	old := enter()
	old.t.onCancel()
	runPost(t, ch)
	settled(tt)
	if old.audio != nil || p.editor != nil || !a.pl.Playing() {
		t.Fatal("关闭后的旧试听回调抢回了播放")
	}
	e := enter()
	runPost(t, ch)
	if e.audio == nil || !e.audio.Playing() || a.pl.Playing() {
		t.Fatal("第二次进入没有开始新试听")
	}
	a.pl.Cue([]music.Track{stageVideoTestTrack()})
	e.t.onCancel()
	if a.pl.Playing() || e.audio != nil {
		t.Fatal("取消剪辑错误恢复了已更换的队列项")
	}
}

// 停止后立刻改听结尾，旧请求成功时应复用解码器，失败时也不能把错误算到新选段上。
func TestVideoClipRestartDuringOpen(t *testing.T) {
	for _, first := range []string{"success", "failure"} {
		t.Run(first, func(t *testing.T) {
			a, tt, posted := videoPreviewFixture(t)
			if err := tt.Click(T("Clip")); err != nil {
				t.Fatal(err)
			}
			settled(tt)
			e := a.videoPreview.editor
			until(t, posted, func() bool { return !e.t.loading })
			if !e.t.hasWave() {
				t.Fatalf("preview waveform not ready: %s", e.t.waveError)
			}
			if first == "failure" {
				// 用非法起点确定性地触发旧请求失败，保留同一份可试听文件。
				e.listen(a, -time.Second, time.Second)
			} else {
				e.t.listen(-1)
			}
			e.t.stop()
			e.t.listen(1)
			runPost(t, posted)
			if first == "failure" {
				if e.audio != nil || !e.t.playing || !a.pl.Playing() {
					t.Fatal("stale error interrupted the new preview or paused the original track")
				}
				runPost(t, posted)
			}
			if e.audio == nil || !e.audio.Playing() || e.audio.Position() < e.t.end-3*time.Second || a.pl.Playing() {
				t.Fatal("pending decoder did not start the latest range")
			}
			e.t.stop()
			if !a.pl.Playing() {
				t.Fatal("stopping preview did not resume the original track")
			}
		})
	}
}

type waitingClipSource struct {
	music.Source
	started chan struct{}
}

func (s waitingClipSource) StreamContext(ctx context.Context, id, quality string) (*music.Stream, error) {
	close(s.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

// 关闭剪辑页应中止等待中的音源请求，迟到回调不能抢占原曲。
func TestVideoClipCancelStream(t *testing.T) {
	a, tt, posted := videoPreviewFixture(t)
	started := make(chan struct{})
	p := a.videoPreview
	p.job.src = waitingClipSource{p.job.src, started}
	if err := tt.Click(T("Clip")); err != nil {
		t.Fatal(err)
	}
	settled(tt)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("source did not receive the editor context")
	}
	p.editor.t.onCancel()
	runPost(t, posted)
	if p.editor != nil || !a.pl.Playing() {
		t.Fatal("late response changed playback after closing the editor")
	}
}

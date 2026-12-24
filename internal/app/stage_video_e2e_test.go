//go:build windows

package app

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
	"mygo-music/internal/upload"
)

// 播放页收起后，透明的手势层曾挡住制作页的歌词点击。用真实网页检查指针会落在哪一层。
func TestVideoPreviewHitTarget(t *testing.T) {
	if os.Getenv("MYGO_E2E") == "" {
		t.Skip("set MYGO_E2E=1 to test the embedded preview")
	}
	mygo.RunOnMain(func() {
		a := newTestApp()
		tr := stageVideoTestTrack()
		a.pl.Cue([]music.Track{tr})
		a.pl.SetLyrics(nil)
		a.openStageVideoExport(tr)
		tt := ui.NewTester(a.view, 1180, 780)
		settled(tt)
		a.win = mygo.NewWindow(mygo.WindowOptions{Hidden: true, SkipTaskbar: true, Content: ui.View(func() {})})
		if a.win == nil {
			t.Error("无法创建隐藏的制作页窗口")
			return
		}
		defer a.win.Destroy()
		view, err := a.newStageView()
		if err != nil || view == nil {
			t.Errorf("无法挂载预览网页 %v", err)
			return
		}
		p := a.videoPreview
		defer p.close(a)
		p.view.Set(view)
		settled(tt)
		if tt.WebViewAt(ui.Point{X: 200, Y: 300}) != nil || tt.WebViewAt(ui.Point{X: 780, Y: 300}) != view {
			t.Error("制作页的网页点击区应覆盖右侧预览，避开左侧表单")
		}
	})
}

// 导出实例要在自己的隐藏窗口里画出当前歌曲的舞台和歌词，这是后续截帧
// 和编码的基础。需要真实 WebView，只在 MYGO_E2E=1 时运行。
func TestStageVideoRendersLyrics(t *testing.T) {
	dir := os.Getenv("MM_STAGEVIDEO_FRAMES")
	if os.Getenv("MYGO_E2E") == "" || dir == "" {
		t.Skip("set MYGO_E2E=1 and MM_STAGEVIDEO_FRAMES to run the stage video test")
	}
	a := newTestApp()
	a.postFn = mygo.RunOnMain
	a.pal = palette{dark: true}
	tr := music.Track{Source: "fake", ID: "stage-video-1", Name: "律动测试", Artists: []music.Artist{{Name: "测试歌手"}}, Duration: 30000}
	lines := lyrics.Build("[00:01]第一句歌词\n[00:04]第二句歌词\n[00:07]第三句歌词", "")

	var job *stageVideoJob
	var err error
	mygo.RunOnMain(func() {
		a.registerStageProtocol()
		a.pl.Cue([]music.Track{tr})
		a.pl.SetLyrics(lines)
		a.settings.StageStyle = "cadenza"
		a.settings.StageBackground = "latent"
		job, err = a.startStageVideo(tr, "", stageVideoOptions{lyrics: true, height: 1080})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mygo.RunOnMain(func() { a.stopStageVideo(job) })

	select {
	case <-job.firstFrame:
	case <-time.After(30 * time.Second):
		t.Fatal("the export page did not present a frame")
	}
	// 首帧确认后歌词可能还在同一帧里排完版，留一点时间再截。
	time.Sleep(300 * time.Millisecond)
	var png []byte
	mygo.RunOnMain(func() { png, err = job.win.CapturePage() })
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(png, []byte("\x89PNG")) {
		t.Fatalf("capture is not a PNG (%d bytes)", len(png))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "stage-video-first-frame.png")
	if err := os.WriteFile(path, png, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("first frame: %s (%d bytes)", path, len(png))
}

// 真实舞台和编码器导出横竖屏 MP4，竖屏接模拟投稿，失败时只在原卡重试该平台。
func TestStageVideoExportsMP4(t *testing.T) {
	dir := os.Getenv("MM_STAGEVIDEO_FRAMES")
	ffmpeg := os.Getenv("MM_FFMPEG")
	if os.Getenv("MYGO_E2E") == "" || dir == "" || ffmpeg == "" {
		t.Skip("set MYGO_E2E=1, MM_STAGEVIDEO_FRAMES and MM_FFMPEG to run the export test")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const seconds = 3
	samples := make([]int16, 44100*seconds*2)
	for i := 0; i < 44100*seconds; i++ {
		v := int16(math.Sin(2*math.Pi*440*float64(i)/44100) * 0.4 * 32767)
		samples[i*2], samples[i*2+1] = v, v
	}
	audio := filepath.Join(dir, "tone.wav")
	if err := os.WriteFile(audio, testWAV(44100, samples), 0o644); err != nil {
		t.Fatal(err)
	}
	previous := ensureStageVideoFFmpeg
	ensureStageVideoFFmpeg = func(context.Context, string, func(int64, int64)) (string, error) {
		return ffmpeg, nil
	}
	defer func() { ensureStageVideoFFmpeg = previous }()

	a := newTestApp()
	ch := posts(a)
	a.restoreUploads(filepath.Join(t.TempDir(), "pending.json"))
	a.pal = palette{dark: true}
	a.pl.Cache = player.NewCache(t.TempDir(), 64<<20)
	src := fake(a)
	src.stream = func(id, quality string) (*music.Stream, error) {
		return &music.Stream{URL: "file:///" + filepath.ToSlash(audio), Type: "wav"}, nil
	}
	src.lyrics = func(id string) (*music.Lyrics, error) {
		return &music.Lyrics{LRC: "[00:01]第一句\n[00:02]第二句"}, nil
	}
	tr := music.Track{Source: "fake", ID: "stage-video-export", Name: "导出测试", Artists: []music.Artist{{Name: "测试歌手"}}, Duration: seconds * 1000}
	output := filepath.Join(dir, "export.mp4")
	os.Remove(output)

	// 模拟边界放在平台入口，导出、任务卡、进度存盘和重试都执行实际逻辑。
	var attempts []uploadAttempt
	fakeUpload(t, func(ctx context.Context, attempt uploadAttempt, progress upload.Progress) error {
		attempts = append(attempts, attempt)
		if len(attempts) == 1 {
			return upload.ErrBilibiliSignInRequired
		}
		if err := progress(upload.Submitting); err != nil {
			return err
		}
		return progress(upload.Verifying)
	})
	defer mygo.RunOnMain(a.stopBackgroundTasks)
	// 测试自己分发回调，等任务卡结案，避免只等到编码完成就销毁窗口。
	wait := func(task *backgroundTask) {
		t.Helper()
		timeout := time.After(2 * time.Minute)
		for task.state == backgroundTaskRunning {
			select {
			case fn := <-ch:
				mygo.RunOnMain(fn)
			case <-timeout:
				t.Fatalf("task did not finish: %s", task.status)
			}
		}
	}
	mygo.RunOnMain(func() {
		a.registerStageProtocol()
		a.pl.Cue([]music.Track{tr})
		a.pl.SetLyrics(lyrics.Build("[00:01]第一句\n[00:02]第二句", ""))
		a.settings.StageStyle = "cadenza"
		a.settings.StageBackground = "latent"
		// Cadenza 没有节拍特效，开启智能动感也必须在分析超时前交付。
		a.beginStageVideoTask(stageVideoDraft{track: tr, style: "cadenza", bg: "latent", lyrics: true, beats: true, height: 1080}, output)
	})
	local := a.backgroundTasks[0]
	localJob := a.stageVideo
	wait(local)
	if local.state != backgroundTaskSucceeded || a.stageVideo != nil || len(attempts) != 0 {
		t.Fatalf("local export: %s, uploads: %d", local.status, len(attempts))
	}
	if localJob == nil || localJob.scene["beatMode"] != "on" || !localJob.analysisReady {
		t.Fatal("export did not exercise the renderer's beat analysis response")
	}
	info, err := os.Stat(output)
	if err != nil {
		t.Fatal(err)
	}
	check := exec.Command(ffmpeg, "-v", "error", "-i", output, "-f", "null", "-")
	if data, err := check.CombinedOutput(); err != nil {
		t.Fatalf("decoding the export failed: %v: %s", err, data)
	}
	t.Logf("exported %s (%d bytes)", output, info.Size())

	portraitOut := filepath.Join(dir, "export-9x16.mp4")
	os.Remove(portraitOut)
	mygo.RunOnMain(func() {
		a.uploadPreset("douyin").Title = "{song} - Live"
		d := stageVideoDraft{track: tr, lyrics: true, height: 1080, portrait: true, targets: []string{"bilibili", "douyin"}}
		d.posts = a.uploadPostsFor(tr, d.targets)
		a.beginStageVideoTask(d, portraitOut)
		a.uploadPreset("douyin").Title = "Changed during export"
	})
	card := a.backgroundTasks[0]
	wait(card)
	if card.state != backgroundTaskFailed || card.retry == nil || len(attempts) != 2 || attempts[1].platform != "douyin" || attempts[1].fields.title != tr.Name+" - Live" {
		t.Fatalf("expected one failure and the confirmed Douyin title: %s, attempts=%d", card.status, len(attempts))
	}
	mygo.RunOnMain(card.retry)
	if a.uploadAsk == nil || !slices.Equal(a.uploadAsk.targets, []string{"bilibili"}) {
		t.Fatal("retry did not select only the failed platform")
	}
	mygo.RunOnMain(func() { a.uploadAsk.run(a.uploadAsk.targets) })
	wait(card)
	if card.state != backgroundTaskSucceeded || len(a.backgroundTasks) != 2 || a.backgroundTasks[0] != card || len(attempts) != 3 || attempts[2].platform != "bilibili" {
		t.Fatalf("retry: %s, attempts=%d", card.status, len(attempts))
	}
	portrait, err := os.Stat(portraitOut)
	if err != nil {
		t.Fatal(err)
	}
	for _, attempt := range attempts {
		if attempt.video != portraitOut || attempt.size != portrait.Size() || attempt.modified != portrait.ModTime().UnixNano() {
			t.Fatal("upload did not reuse the finished portrait file")
		}
	}
	probe := exec.Command(ffmpeg, "-hide_banner", "-i", portraitOut)
	if data, _ := probe.CombinedOutput(); !bytes.Contains(data, []byte("1080x1920")) {
		t.Fatalf("portrait export is not 1080x1920: %s", data)
	}
	t.Logf("exported %s", portraitOut)
}

// 真实歌曲：从本地音乐库选一首，导出整首，检查文件、时长和抽帧。
// 需要本地库、beats 模型目录和 ffmpeg，只在环境变量齐全时运行。
func TestStageVideoRealSong(t *testing.T) {
	dir := os.Getenv("MM_STAGEVIDEO_REAL")
	ffmpeg := os.Getenv("MM_FFMPEG")
	analysis := os.Getenv("MM_STAGE_ANALYSIS")
	localDir := os.Getenv("MM_LOCAL_MUSIC")
	if os.Getenv("MYGO_E2E") == "" || dir == "" || ffmpeg == "" || analysis == "" || localDir == "" {
		t.Skip("set MYGO_E2E, MM_STAGEVIDEO_REAL, MM_FFMPEG, MM_STAGE_ANALYSIS and MM_LOCAL_MUSIC")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	source := local.New(localDir)
	deadline := time.Now().Add(30 * time.Second)
	for source.TrackCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	page, err := source.Browse("songs")
	if err != nil {
		t.Fatal(err)
	}
	var pick music.Track
	best := 4 * time.Minute
	for _, candidate := range page.Sections[0].Tracks {
		duration := time.Duration(candidate.Duration) * time.Millisecond
		if duration >= 60*time.Second && duration < best {
			pick, best = candidate, duration
		}
	}
	if pick.ID == "" {
		t.Fatal("no suitable track in the local library")
	}
	// 这个本地库没有内嵌歌词；验收用一条等长的占位歌词，音频仍是真实文件。
	var lrc strings.Builder
	for i := 1; i*5 < int(best.Seconds()); i++ {
		fmt.Fprintf(&lrc, "[%02d:%02d]验收歌词第 %d 句\n", i*5/60, i*5%60, i)
	}
	t.Logf("exporting %s (%v)", pick.Name, best)

	previousFFmpeg := ensureStageVideoFFmpeg
	ensureStageVideoFFmpeg = func(context.Context, string, func(int64, int64)) (string, error) {
		return ffmpeg, nil
	}
	defer func() { ensureStageVideoFFmpeg = previousFFmpeg }()

	a := newTestApp()
	a.postFn = mygo.RunOnMain
	a.pal = palette{dark: true}
	a.pl.Cache = player.NewCache(t.TempDir(), 1<<30)
	a.local = source
	lib := newLibrary(source)
	a.library, a.libs, a.allLibs = lib, []*library{lib}, []*library{lib}
	a.settings.StageStyle = "cadenza"
	a.settings.StageBackground = "latent"
	a.settings.StageBeatMode = "on"

	output := filepath.Join(dir, songFileName(&pick, "mp4"))
	os.Remove(output)
	var job *stageVideoJob
	mygo.RunOnMain(func() {
		a.pl.Cue([]music.Track{pick})
		a.pl.SetLyrics(lyrics.Build(lrc.String(), ""))
		a.registerStageProtocol()
		// 真实模型和分析缓存已经在磁盘上，指回它们而不是测试的临时目录。
		a.stageWeb.beats.dir = analysis
		a.stageWeb.beats.ready.Store(true)
		job, err = a.startStageVideo(pick, output, stageVideoOptions{
			// Hanabi 自带节拍特效；Cadenza 一类的样式不会触发分析。
			style: "hanabi", lyrics: true, beats: true, intensity: "lively", height: 1080,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mygo.RunOnMain(func() { a.stopStageVideo(job) })
	select {
	case <-job.recordDone:
	case <-time.After(15 * time.Minute):
		t.Fatal("the real song export did not finish")
	}
	if job.recordErr != nil {
		t.Fatal(job.recordErr)
	}
	info, err := os.Stat(output)
	if err != nil || info.Size() == 0 {
		t.Fatalf("output: %v, size %d", err, info.Size())
	}
	check := exec.Command(ffmpeg, "-v", "error", "-i", output, "-f", "null", "-")
	if data, err := check.CombinedOutput(); err != nil {
		t.Fatalf("decoding the export failed: %v: %s", err, data)
	}
	for _, at := range []string{"5", "30", "70"} {
		frame := filepath.Join(dir, "frame-"+at+"s.png")
		shot := exec.Command(ffmpeg, "-v", "error", "-y", "-ss", at, "-i", output, "-frames:v", "1", frame)
		if data, err := shot.CombinedOutput(); err != nil {
			t.Fatalf("extracting frame at %ss: %v: %s", at, err, data)
		}
		t.Logf("frame at %ss: %s", at, frame)
	}
	t.Logf("exported %s (%d bytes)", output, info.Size())
}

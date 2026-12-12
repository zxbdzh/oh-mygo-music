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
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"mygo-music/internal/local"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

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

// 整条链路：隐藏舞台 → screencast → 30fps 采样 → ffmpeg 混流，产出一个
// 能解码的 MP4。需要真实 WebView、真实的 ffmpeg 和一份音频。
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
	a.postFn = mygo.RunOnMain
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

	var job *stageVideoJob
	var err error
	mygo.RunOnMain(func() {
		a.registerStageProtocol()
		a.pl.Cue([]music.Track{tr})
		a.pl.SetLyrics(lyrics.Build("[00:01]第一句\n[00:02]第二句", ""))
		a.settings.StageStyle = "cadenza"
		a.settings.StageBackground = "latent"
		job, err = a.startStageVideo(tr, output, stageVideoOptions{lyrics: true, height: 1080})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mygo.RunOnMain(func() { a.stopStageVideo(job) })
	select {
	case <-job.recordDone:
	case <-time.After(120 * time.Second):
		t.Fatal("the export did not finish")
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
	t.Logf("exported %s (%d bytes)", output, info.Size())

	// 同一份素材再导一次竖屏：舞台照样横屏渲染，产出必须是 1080x1920。
	mygo.RunOnMain(func() { a.stopStageVideo(job) })
	portraitOut := filepath.Join(dir, "export-9x16.mp4")
	os.Remove(portraitOut)
	var vertical *stageVideoJob
	mygo.RunOnMain(func() {
		vertical, err = a.startStageVideo(tr, portraitOut, stageVideoOptions{lyrics: true, height: 1080, portrait: true})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mygo.RunOnMain(func() { a.stopStageVideo(vertical) })
	select {
	case <-vertical.recordDone:
	case <-time.After(120 * time.Second):
		t.Fatal("the portrait export did not finish")
	}
	if vertical.recordErr != nil {
		t.Fatal(vertical.recordErr)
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

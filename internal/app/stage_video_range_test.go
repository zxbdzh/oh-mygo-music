package app

import (
	"testing"
	"time"

	"mygo-music/internal/player"
	"mygo-music/internal/stagevideo"
)

// 编码入口必须拒绝非法范围、整曲淡化和选区外封面，保留合法的零值旧草稿。
func TestStageVideoOutputRangeValidation(t *testing.T) {
	for _, c := range []struct {
		name    string
		options stageVideoOptions
		want    time.Duration
		valid   bool
	}{
		{"whole track", stageVideoOptions{}, 10 * time.Second, true},
		{"clip", stageVideoOptions{clipStart: time.Second, clipEnd: 3 * time.Second}, 2 * time.Second, true},
		{"fade equals clip", stageVideoOptions{clipStart: time.Second, clipEnd: 3 * time.Second, fadeInMs: 1000, fadeOutMs: 1000}, 2 * time.Second, true},
		{"negative start", stageVideoOptions{clipStart: -1, clipEnd: time.Second}, 0, false},
		{"reversed", stageVideoOptions{clipStart: 3 * time.Second, clipEnd: time.Second}, 0, false},
		{"past track end", stageVideoOptions{clipEnd: 11 * time.Second}, 0, false},
		{"whole track fade", stageVideoOptions{fadeInMs: 100}, 0, false},
		{"negative fade", stageVideoOptions{clipEnd: time.Second, fadeOutMs: -1}, 0, false},
		{"oversized fade", stageVideoOptions{clipEnd: 5 * time.Second, fadeInMs: 3001}, 0, false},
		{"overlapping fades", stageVideoOptions{clipEnd: time.Second, fadeInMs: 501, fadeOutMs: 500}, 0, false},
		{"cover at start", stageVideoOptions{clipStart: time.Second, clipEnd: 2 * time.Second, cover: "frame", coverAt: time.Second}, time.Second, true},
		{"cover before start", stageVideoOptions{clipStart: time.Second, clipEnd: 2 * time.Second, cover: "frame", coverAt: time.Second - 1}, 0, false},
		{"cover at excluded end", stageVideoOptions{clipEnd: time.Second, cover: "frame", coverAt: time.Second}, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.options.outputDuration(10 * time.Second)
			if (err == nil) != c.valid || got != c.want {
				t.Fatalf("output duration = %v, %v, want %v (valid=%v)", got, err, c.want, c.valid)
			}
		})
	}
}

// 无效导出应经真实录制入口结束任务，不触及窗口或启动编码进程。
func TestStageVideoRecordingRejectsInvalidRange(t *testing.T) {
	for _, options := range []stageVideoOptions{
		{clipEnd: time.Second, fadeInMs: 501, fadeOutMs: 500},
		{fadeInMs: 100},
		{clipEnd: time.Second, cover: "frame", coverAt: time.Second},
	} {
		a := newTestApp()
		done := make(chan struct{})
		job := &stageVideoJob{
			options: options, duration: 10 * time.Second, recordDone: done,
			outputPath: "unused.mp4", audioPath: "unused.wav", ffmpegPath: "must-not-run",
		}
		a.stageVideo = job
		a.startStageVideoRecording(job)
		if job.recordErr == nil || job.recording || a.stageVideo != nil {
			t.Fatalf("invalid export retained a running job: error=%v recording=%v", job.recordErr, job.recording)
		}
		select {
		case <-done:
		default:
			t.Fatal("invalid export did not notify its waiting caller")
		}
	}
}

// 封面按片段相对帧网格取最近有效帧，毫秒旧草稿和不足一帧的尾部都不能偏出范围。
func TestStageVideoCoverUsesExportFrameIndex(t *testing.T) {
	const start = 72400 * time.Millisecond
	for _, c := range []struct {
		at   time.Duration
		want int
	}{
		{start, 0},
		{start + 2*time.Second/stageVideoFPS, 2},
		{start + 67*time.Millisecond, 2},
		{start + time.Second, 30},
		{start + 1050*time.Millisecond - 1, 31},
	} {
		o := stageVideoOptions{clipStart: start, clipEnd: start + 1050*time.Millisecond, cover: "frame", coverAt: c.at}
		duration, err := o.outputDuration(90 * time.Second)
		if err != nil {
			t.Fatal(err)
		}
		total := stagevideo.NewSampler(stageVideoFPS, duration, nil).Total()
		if got := o.coverFrameIndex(total); got != c.want {
			t.Errorf("cover at %v = frame %d, want %d", c.at, got, c.want)
		}
	}
}

// 歌词、节拍和频谱从原曲切点跟随帧号，30 帧进退必须恰好一秒且不累积毫秒舍入。
func TestStageVideoClipClockUsesOriginalTimeline(t *testing.T) {
	job := stageVideoJob{
		options:    stageVideoOptions{clipStart: 72400 * time.Millisecond, clipEnd: 85200 * time.Millisecond, fadeInMs: 200, fadeOutMs: 350},
		lyricDelay: 125 * time.Millisecond,
		levels:     make([][player.Bands]float32, 2600),
	}
	job.levels[2202][0] = .75
	first := job.frameClock(0)
	for frame := 1; frame <= 30; frame++ {
		clock := job.frameClock(frame)
		if clock.Rate != 0 || clock.Media <= first.Media || clock.Pos != clock.Media-.125 {
			t.Fatalf("frame %d has inconsistent media/lyric clock: %+v", frame, clock)
		}
	}
	atOneSecond := job.frameClock(30)
	if atOneSecond.Media != 73.4 || len(atOneSecond.Levels) == 0 || atOneSecond.Levels[0] != .75 {
		t.Fatalf("30 frames did not follow the original audio timeline: %+v", atOneSecond)
	}
	for frame := 29; frame >= 0; frame-- {
		job.frameClock(frame)
	}
	back := job.frameClock(0)
	if back.Media != first.Media || back.Pos != first.Pos || job.frameClock(300).Media != 82.4 {
		t.Fatalf("frame stepping accumulated time rounding: first=%+v, back=%+v", first, back)
	}
}

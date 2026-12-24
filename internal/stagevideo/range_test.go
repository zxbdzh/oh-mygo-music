package stagevideo

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// 淡化须在启动编码前校验，非法参数不能创建临时文件或启动进程。
func TestEncoderRejectsInvalidFade(t *testing.T) {
	for _, c := range []struct {
		name      string
		duration  time.Duration
		fadeInMs  int
		fadeOutMs int
	}{
		{"negative in", time.Second, -1, 0},
		{"negative out", time.Second, 0, -1},
		{"over limit in", 10 * time.Second, 3001, 0},
		{"over limit out", 10 * time.Second, 0, 3001},
		{"over duration", time.Second, 501, 500},
		{"unknown duration", 0, 1, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := StartEncoderRangeWithFade(t.Context(), "", "", "", 64, 48, 30, "", "", 0, c.duration, c.fadeInMs, c.fadeOutMs)
			if err == nil || !strings.Contains(err.Error(), "fades") {
				t.Fatalf("invalid fades reached the filesystem or ffmpeg: %v", err)
			}
		})
	}
}

// 零淡化不增加滤镜，单端和双端淡化都必须相对裁切后的音频零点计算。
func TestAudioFadeArgs(t *testing.T) {
	for _, c := range []struct {
		name      string
		duration  time.Duration
		fadeInMs  int
		fadeOutMs int
		want      []string
	}{
		{"disabled", 0, 0, 0, nil},
		{"in", time.Second, 300, 0, []string{"-af", "afade=t=in:st=0:d=0.300"}},
		{"out", time.Second, 0, 300, []string{"-af", "afade=t=out:st=0.700000000:d=0.300"}},
		{"both", 1050 * time.Millisecond, 200, 350, []string{"-af", "afade=t=in:st=0:d=0.200,afade=t=out:st=0.700000000:d=0.350"}},
		{"entire clip", 6 * time.Second, 3000, 3000, []string{"-af", "afade=t=in:st=0:d=3.000,afade=t=out:st=3.000000000:d=3.000"}},
		{"submillisecond end", time.Second + time.Second/30, 0, 500, []string{"-af", "afade=t=out:st=0.533333333:d=0.500"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := ValidateFade(c.duration, c.fadeInMs, c.fadeOutMs); err != nil {
				t.Fatal(err)
			}
			if got := audioFadeArgs(c.duration, c.fadeInMs, c.fadeOutMs); !slices.Equal(got, c.want) {
				t.Fatalf("fade arguments = %v, want %v", got, c.want)
			}
		})
	}
}

// 回归：逐帧切点不能先被压成毫秒，否则起止点会各自偏移并改变片长。
func TestAudioRangePreservesFrameBoundary(t *testing.T) {
	start := 1250*time.Millisecond + time.Second/30
	duration := time.Second + time.Second/30
	want := []string{"-ss", "1.283333333", "-t", "1.033333333", "-i", "silence.wav"}
	if got := audioRangeArgs("silence.wav", start, duration); !slices.Equal(got, want) {
		t.Fatalf("frame boundary = %v, want %v", got, want)
	}
	if _, err := CoverFrameIndex(t.Context(), "", "", -1); err == nil {
		t.Fatal("negative cover frame was accepted")
	}
}

// 终点不属于片段，只有真实处在半开区间内的帧才计入导出。
func TestSamplerHalfOpenFrameCount(t *testing.T) {
	for _, c := range []struct {
		duration time.Duration
		want     int
	}{
		{0, 0},
		{1, 1},
		{time.Second, 30},
		{time.Second + 1, 31},
		{1050 * time.Millisecond, 32},
		{12800 * time.Millisecond, 384},
	} {
		if got := NewSampler(30, c.duration, nil).Total(); got != c.want {
			t.Errorf("%v has %d frames, want %d", c.duration, got, c.want)
		}
	}
}

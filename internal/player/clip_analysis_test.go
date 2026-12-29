package player

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// 悬停只读已完成的音频，不能用当前解码器定位或掐断播放。
func TestHoverWaveIndependentDecoder(t *testing.T) {
	pcm := make([]int16, 44100*2)
	pcm[2*22050] = 10000
	source, err := openStream(downloaded(wavBytes(44100, pcm)), 1000)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	p := &Player{stream: source}
	// 未解码的片段不能画成静音，也不能拿环形缓冲区中别的时间的值补齐。
	var region [5]float32
	if p.RecentPeaks(500*time.Millisecond, region[:]) {
		t.Fatal("reported an unmeasured waveform")
	}
	_, spec := source.source()
	buf := make([]float32, 2*fftSize)
	buf[0], buf[1] = .5, .5
	spec.feed(22*fftSize, buf)
	if !p.RecentPeaks(500*time.Millisecond, region[:]) || region[2] != .5 || region[4] != -1 {
		t.Fatalf("incorrect decoded window %v", region)
	}
	got := make(chan []float32, 1)
	p.PreviewPeaks(t.Context(), func(values []float32) { got <- values })
	select {
	case wave := <-got:
		if len(wave) != 100 || wave[50] != 1 || wave[0] != 0 {
			t.Fatalf("unexpected peaks %v", wave)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no peaks")
	}
	if n, err := source.Read(make([]float32, 512)); err != nil || n != 512 {
		t.Fatalf("preview disturbed playback: n=%d err=%v", n, err)
	}
}

// 波形按原曲时间取两声道绝对峰值，桶边界不随非整百采样率累计偏移。
func TestAnalyzeClipPreservesPeakTiming(t *testing.T) {
	const rate = 22050
	pcm := make([]int16, (6*rate+5)*2)
	pcm[220*2] = 4096
	pcm[221*2+1] = -8192
	pcm[(5*rate-1)*2] = -4096
	pcm[(5*rate)*2+1] = 16384
	pcm[(6*rate+4)*2] = 8192
	path := filepath.Join(t.TempDir(), "peaks.wav")
	if err := os.WriteFile(path, wavBytes(rate, pcm), 0o600); err != nil {
		t.Fatal(err)
	}
	peaks, err := AnalyzeClip(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	want := make([]float32, 601)
	want[0], want[1], want[499], want[500], want[600] = .25, .5, .25, 1, .5
	if len(peaks) != len(want) {
		t.Fatalf("got %d buckets, want %d", len(peaks), len(want))
	}
	for i := range want {
		if peaks[i] != want[i] {
			t.Fatalf("peak at %d ms = %g, want %g", i*10, peaks[i], want[i])
		}
	}
}

// 静音必须仍有零值波形，截断在采样帧边界的 WAV 不得伪装成更短的可用音频。
func TestAnalyzeClipDistinguishesSilenceFromTruncation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "silence.wav")
	data := wavBytes(8000, make([]int16, 160))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := AnalyzeClip(t.Context(), path); err != nil || !slices.Equal(got, []float32{0}) {
		t.Fatalf("silent clip: %v, %v", got, err)
	}
	if err := os.WriteFile(path, data[:len(data)-4], 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := AnalyzeClip(t.Context(), path); got != nil || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated clip: %v, %v", got, err)
	}
}

// 非本地路径在访问文件系统之前拒绝，取消的请求不打开素材。
func TestAnalyzeClipRejectsNonlocalAndCanceledRequests(t *testing.T) {
	for _, path := range []string{"https://example.invalid/unused.wav", "file:///unused.wav", `\\example.invalid\share\unused.wav`} {
		if got, err := AnalyzeClip(t.Context(), path); got != nil || !errors.Is(err, errClipLocalFile) {
			t.Fatalf("nonlocal path %q: %v, %v", path, got, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := AnalyzeClip(ctx, "unused.wav"); got != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled clip: %v, %v", got, err)
	}
}

type cancelClipDecoder struct {
	*toneDecoder
	cancel context.CancelFunc
}

func (d cancelClipDecoder) Read(out []float32) (int, error) {
	n, err := d.toneDecoder.Read(out)
	if d.pos == d.Len() {
		d.cancel()
	}
	return n, err
}

// 已累计的波形在后续解码取消时不可交付给调用方。
func TestClipPeaksDiscardPartialResultsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d := cancelClipDecoder{&toneDecoder{rate: 8000, channels: 2, samples: make([]float32, 2*5000)}, cancel}
	if got, frames, err := readClipPeaks(ctx, d); got != nil || frames != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("decode canceled: %d buckets, %d frames, %v", len(got), frames, err)
	}
}

// 超过时长上限的样本不能作为正常的前半段返回。
func TestClipPeaksRejectsOverLimitAudio(t *testing.T) {
	d := &toneDecoder{rate: 100, channels: 1, samples: make([]float32, 100*maxClipSeconds+1)}
	if got, frames, err := readClipPeaks(t.Context(), d); got != nil || frames != 0 || !errors.Is(err, errClipAnalysisLimit) {
		t.Fatalf("decode past limit: %d buckets, %d frames, %v", len(got), frames, err)
	}
}

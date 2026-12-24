package player

import (
	"io"
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// 试听使用真实解码器并限制在选定区间，不需要播放声音或创建窗口。
func TestClipPreviewUsesOnlyTheRequestedDuration(t *testing.T) {
	path, err := filepath.Abs("testdata/seek.flac")
	if err != nil {
		t.Fatal(err)
	}
	preview, err := OpenClipPreview(path, 500*time.Millisecond, 1250*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer preview.Close()
	if preview.Duration() != 750*time.Millisecond {
		t.Fatalf("preview duration %v", preview.Duration())
	}
	if invalid, err := OpenClipPreview(path, time.Second, time.Second); err == nil {
		invalid.Close()
		t.Fatal("accepted an empty audition range")
	}
}

// 调整边界后解码器必须按新终点截断，且能从原终点之后继续读取。
func TestClipDecoderMovesItsEndpoint(t *testing.T) {
	download, err := openFile("testdata/seek.flac")
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := openStream(download, 0)
	if err != nil {
		download.Close()
		t.Fatal(err)
	}
	defer decoded.Close()
	clip := &clipDecoder{stream: decoded}
	start := clipFrame(500*time.Millisecond, clip.SampleRate())
	if err := clip.SetPosition(start); err != nil {
		t.Fatal(err)
	}
	buffer := make([]float32, 64*clip.Channels())
	for _, length := range []int64{16, 32} {
		clip.limit.Store(clip.position + length)
		count, err := clip.Read(buffer)
		if err != nil || count != int(length)*clip.Channels() {
			t.Fatalf("read %d samples, want %d frames: %v", count, length, err)
		}
		if count, err := clip.Read(buffer); count != 0 || err != io.EOF {
			t.Fatalf("read past the clip end: %d samples, %v", count, err)
		}
	}
}

// 主播放器正在淡出时，试听必须立即静音并暂停它，试听音量沿用主播放器的增益曲线。
func TestClipPreviewTakesOverPlaybackVolume(t *testing.T) {
	mainOutput := &transitionTestOutput{playing: true}
	main := &Player{out: mainOutput, playing: true, volume: .4, gain: .9, Normalize: func() bool { return true }}
	main.fade.attach(mainOutput, 1)
	main.applyGain()
	preview, output := memoryClipPreview()
	preview.gain = main.gain
	preview.SetVolume(main.volume, true)
	if math.Abs(output.Volume()-mainOutput.Volume()) > 1e-9 {
		t.Fatalf("preview gain %v, main gain %v", output.Volume(), mainOutput.Volume())
	}
	main.PauseForPreview()
	if main.Playing() || mainOutput.Playing() || mainOutput.Volume() != 0 {
		t.Fatal("main output was not paused immediately")
	}
	preview.SetVolume(0, true)
	if output.Volume() != 0 {
		t.Fatal("preview did not follow mute")
	}
}

// 进度按原曲计时；试听局部、暂停定位和重播使用同一条淡化曲线，且不改试听范围。
func TestClipPreviewKeepsFadeOnSongTimeline(t *testing.T) {
	const ms = time.Millisecond
	preview, output := memoryClipPreview()
	preview.SetRange(2*ms, 10*ms, 2*ms)
	preview.SetFadeRange(2*ms, 10*ms, 4*ms, 4*ms)

	preview.SetRange(2*ms, 6*ms, 3*ms)
	preview.Play()
	output.advance(48)
	if len(output.captured) != 96 || output.captured[0] != .25 || output.captured[1] != -.125 || preview.Position() != 4*ms {
		t.Fatalf("head seek/play advanced to %v, samples = %v", preview.Position(), output.captured[:min(len(output.captured), 2)])
	}
	preview.Pause()
	preview.Seek(5 * ms)
	preview.Play()
	output.captured = nil
	output.advance(96)
	output.advance(1) // 拉取终点后的 EOF；这一步不会增加进度。
	if len(output.captured) != 96 || output.captured[0] != .75 || preview.Playing() || preview.Position() != 6*ms {
		t.Fatalf("head end: %d samples, playing %v, at %v", len(output.captured), preview.Playing(), preview.Position())
	}
	preview.Play()
	output.captured = nil
	output.advance(48)
	if len(output.captured) != 96 || output.captured[0] != 0 || output.captured[1] != 0 || preview.Position() != 3*ms {
		t.Fatalf("head replay advanced to %v, got %d samples", preview.Position(), len(output.captured))
	}

	preview.SetRange(8*ms, 10*ms, 0)
	preview.Play()
	output.captured = nil
	output.advance(97)
	output.advance(1)
	tail := output.captured
	if len(tail) != 192 || tail[0] != .5 || tail[1] != -.25 || tail[96] != .25 || tail[190] != float32(1)/192 || preview.Playing() || preview.Position() != 10*ms {
		t.Fatalf("tail reached %v, playing %v, received %d samples", preview.Position(), preview.Playing(), len(tail))
	}
}

// SetFade 随当前选段移动；修改或关闭淡化需丢弃已经解码的旧样本而不是移动指针。
func TestClipPreviewChangesFadeWithoutMovingHead(t *testing.T) {
	const ms = time.Millisecond
	preview, output := memoryClipPreview()
	preview.SetRange(2*ms, 10*ms, 2*ms)
	preview.SetFade(2*ms, 2*ms)
	preview.SetRange(4*ms, 8*ms, 5*ms)
	preview.Play()
	if _, err := preview.clip.Read(make([]float32, 96)); err != nil {
		t.Fatal(err)
	}
	preview.SetFade(2*ms, 0)
	if preview.Position() != 5*ms || !preview.Playing() {
		t.Fatalf("fade moved or stopped play: %v, %v", preview.Position(), preview.Playing())
	}
	output.advance(1)
	if !slices.Equal(output.captured, []float32{.5, -.25}) {
		t.Fatalf("moving range or old decoded samples changed the gain: %v", output.captured)
	}
	preview.Pause()
	preview.Seek(4 * ms)
	preview.SetFade(0, 0)
	preview.Play()
	output.captured = nil
	output.advance(1)
	if !slices.Equal(output.captured, []float32{1, -.5}) {
		t.Fatalf("disabled fade changed samples: %v", output.captured)
	}
}

type clipTestStream struct {
	*toneDecoder
}

func (*clipTestStream) Close() error                   { return nil }
func (*clipTestStream) source() (*download, *spectrum) { return nil, nil }

func memoryClipPreview() (*ClipPreview, *transitionTestOutput) {
	pcm := make([]float32, (48000/50)*2)
	for i := 0; i < len(pcm); i += 2 {
		pcm[i], pcm[i+1] = 1, -.5
	}
	d := &clipTestStream{&toneDecoder{rate: 48000, channels: 2, samples: pcm}}
	clip := &clipDecoder{stream: d}
	output := &transitionTestOutput{decoder: clip}
	return &ClipPreview{output: output, clip: clip}, output
}

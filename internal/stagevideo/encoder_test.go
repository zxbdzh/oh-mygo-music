package stagevideo

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// 系统 ffmpeg 只有 libx264 时用 libx264，下载的构建仍用 OpenH264。
func TestPickStageVideoCodec(t *testing.T) {
	for _, c := range []struct{ list, want string }{
		{" V....D libx264              libx264 H.264 / AVC", "libx264"},
		{" V....D libopenh264          libopenh264", "libopenh264"},
		{" V....D libopenh264\n V....D libx264", "libopenh264"},
		{"", "libopenh264"},
	} {
		if got := pickStageVideoCodec(c.list); got != c.want {
			t.Errorf("%q picked %q, want %q", c.list, got, c.want)
		}
	}
}

// 回归：WebView 有时少截一列，横屏视频编码后仍应是方形像素且可以解码。
func TestEncoderWritesMP4(t *testing.T) {
	ffmpeg := os.Getenv("MM_FFMPEG")
	if ffmpeg == "" {
		t.Skip("set MM_FFMPEG to run the encoder test")
	}
	var frame bytes.Buffer
	if err := jpeg.Encode(&frame, image.NewRGBA(image.Rect(0, 0, 639, 360)), nil); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	audio := filepath.Join(dir, "tone.wav")
	if err := os.WriteFile(audio, testToneWAV(44100, 1.0), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.mp4")
	encoder, err := StartEncoder(t.Context(), ffmpeg, audio, out, 640, 360, 30, "标题", "歌手")
	if err != nil {
		t.Fatal(err)
	}
	for range 30 {
		if err := encoder.Write(frame.Bytes()); err != nil {
			encoder.Kill()
			t.Fatal(err)
		}
	}
	if err := encoder.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(out)
	if err != nil || info.Size() == 0 {
		t.Fatalf("output: %v, size %d", err, info.Size())
	}
	cover, err := CoverFrame(t.Context(), ffmpeg, out)
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(cover)); err != nil || cfg.Width != 640 || cfg.Height != 360 {
		t.Fatalf("exported cover = %+v, %v", cfg, err)
	}
	// 让 ffmpeg 自己解一遍，确认容器和两条轨道都完整。
	check := exec.Command(ffmpeg, "-hide_banner", "-nostats", "-i", out, "-f", "null", "-")
	data, err := check.CombinedOutput()
	if err != nil {
		t.Fatalf("decoding the output failed: %v: %s", err, data)
	}
	if !bytes.Contains(data, []byte("640x360 [SAR 1:1 DAR 16:9]")) {
		t.Fatalf("landscape output lost its 16:9 aspect ratio: %s", data)
	}
	t.Logf("encoded %s (%d bytes)", out, info.Size())
}

// 竖屏导出交给 ffmpeg 的滤镜要真的产出 9:16、方形像素，不是靠缩放硬拉。
func TestStageVideoFilterPortrait(t *testing.T) {
	ffmpeg := os.Getenv("MM_FFMPEG")
	frames := os.Getenv("MM_STAGEVIDEO_FRAMES")
	if ffmpeg == "" || frames == "" {
		t.Skip("set MM_FFMPEG and MM_STAGEVIDEO_FRAMES to run the encoder test")
	}
	dir := t.TempDir()
	audio := filepath.Join(dir, "tone.wav")
	if err := os.WriteFile(audio, testToneWAV(44100, 1.0), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "portrait.mp4")
	encoder, err := StartEncoder(t.Context(), ffmpeg, audio, out, 1080, 1920, 30, "标题", "歌手")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 30; i++ {
		data, err := os.ReadFile(filepath.Join(frames, fmt.Sprintf("%03d.jpg", i)))
		if err != nil {
			encoder.Kill()
			t.Fatal(err)
		}
		if err := encoder.Write(data); err != nil {
			encoder.Kill()
			t.Fatal(err)
		}
	}
	if err := encoder.Close(); err != nil {
		t.Fatal(err)
	}
	probe := exec.Command(ffmpeg, "-hide_banner", "-i", out)
	data, _ := probe.CombinedOutput()
	if !strings.Contains(string(data), "1080x1920") || !strings.Contains(string(data), "SAR 1:1") {
		t.Fatalf("portrait output is not 1080x1920 with square pixels: %s", data)
	}
}

// 取消后立即导出到同一路径，旧任务的清理不能删掉新任务的文件或覆盖已有视频。
func TestEncoderCancelAndRestart(t *testing.T) {
	ffmpeg := os.Getenv("MM_FFMPEG")
	if ffmpeg == "" {
		t.Skip("set MM_FFMPEG")
	}
	dir := t.TempDir()
	audio, out := filepath.Join(dir, "tone.wav"), filepath.Join(dir, "saved.mp4")
	if err := os.WriteFile(audio, testToneWAV(44100, 1), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	start := func(ctx context.Context) *Encoder {
		e, err := StartEncoder(ctx, ffmpeg, audio, out, 640, 360, 30, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	ctx, cancel := context.WithCancel(t.Context())
	old := start(ctx)
	cancel()
	next := start(t.Context())
	defer next.Kill()
	old.Kill()
	if _, err := os.Stat(next.temp); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old.temp); !os.IsNotExist(err) {
		t.Fatal("left a partial video")
	}
	if b, err := os.ReadFile(out); err != nil || string(b) != "original" {
		t.Fatalf("original video changed: %v", err)
	}
}

func testToneWAV(rate int, seconds float64) []byte {
	frames := int(float64(rate) * seconds)
	samples := make([]int16, frames*2)
	for i := 0; i < frames; i++ {
		v := int16(math.Sin(2*math.Pi*440*float64(i)/float64(rate)) * 0.4 * 32767)
		samples[i*2], samples[i*2+1] = v, v
	}
	data := make([]byte, len(samples)*2)
	for i, v := range samples {
		binary.LittleEndian.PutUint16(data[i*2:], uint16(v))
	}
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+len(data)))
	b.WriteString("WAVEfmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, uint16(1))
	binary.Write(&b, binary.LittleEndian, uint16(2))
	binary.Write(&b, binary.LittleEndian, uint32(rate))
	binary.Write(&b, binary.LittleEndian, uint32(rate*2*2))
	binary.Write(&b, binary.LittleEndian, uint16(4))
	binary.Write(&b, binary.LittleEndian, uint16(16))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(len(data)))
	b.Write(data)
	return b.Bytes()
}

// 截取片段只对音频输入定位，完整导出不能带上次片段的起止参数。
func TestAudioRangeArgs(t *testing.T) {
	if got := audioRangeArgs("audio", 1250*time.Millisecond, 3550*time.Millisecond); !slices.Equal(got, []string{"-ss", "1.250", "-t", "3.550", "-i", "audio"}) {
		t.Fatalf("片段参数 %v", got)
	}
	if got := audioRangeArgs("audio", 0, 0); !slices.Equal(got, []string{"-i", "audio"}) {
		t.Fatalf("整首参数 %v", got)
	}
	if _, err := StartEncoderRange(t.Context(), "", "", "", 0, 0, 0, "", "", -1, 0); err == nil {
		t.Fatal("负数起点未拦截")
	}
	if _, err := CoverFrameAt(t.Context(), "", "", -1); err == nil {
		t.Fatal("负数封面时间未拦截")
	}
}

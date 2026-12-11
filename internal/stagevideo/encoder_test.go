package stagevideo

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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

// 编码器要把采样器写出的 JPEG 和音频合成一个能解码的 MP4。
// 需要真实的 ffmpeg 和一组现成帧，只在环境变量指定时运行。
func TestEncoderWritesMP4(t *testing.T) {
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
	out := filepath.Join(dir, "out.mp4")
	encoder, err := StartEncoder(ffmpeg, audio, out, 640, 360, 30, "标题", "歌手")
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
	info, err := os.Stat(out)
	if err != nil || info.Size() == 0 {
		t.Fatalf("output: %v, size %d", err, info.Size())
	}
	// 让 ffmpeg 自己解一遍，确认容器和两条轨道都完整。
	check := exec.Command(ffmpeg, "-v", "error", "-i", out, "-f", "null", "-")
	if data, err := check.CombinedOutput(); err != nil {
		t.Fatalf("decoding the output failed: %v: %s", err, data)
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
	encoder, err := StartEncoder(ffmpeg, audio, out, 1080, 1920, 30, "标题", "歌手")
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

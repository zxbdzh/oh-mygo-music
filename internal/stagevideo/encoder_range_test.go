package stagevideo

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"testing"
	"time"
)

// 仅用本地 ffmpeg 和无声 WAV 核对成片时长、半开区间帧数、画面顺序与精确封面帧。
func TestEncoderSilentRangeOutput(t *testing.T) {
	ffmpeg := os.Getenv("MM_FFMPEG")
	if ffmpeg == "" {
		t.Skip("set MM_FFMPEG to a local ffmpeg executable")
	}
	const width, height, fps, rate = 64, 48, 30, 48000
	colors := []color.RGBA{{R: 255, A: 255}, {G: 255, A: 255}, {B: 255, A: 255}}
	frames := make([][]byte, len(colors))
	for i, c := range colors {
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		var frame bytes.Buffer
		if err := jpeg.Encode(&frame, img, &jpeg.Options{Quality: 95}); err != nil {
			t.Fatal(err)
		}
		frames[i] = frame.Bytes()
	}
	for _, c := range []struct {
		name      string
		start     time.Duration
		duration  time.Duration
		fadeInMs  int
		fadeOutMs int
	}{
		{"whole", 0, 0, 0, 0},
		{"exact frames", 1250 * time.Millisecond, time.Second, 0, 0},
		{"partial final frame", 1250 * time.Millisecond, 1050 * time.Millisecond, 0, 0},
		{"faded clip", 1250 * time.Millisecond, 1050 * time.Millisecond, 200, 350},
		{"submillisecond boundary", 1250*time.Millisecond + time.Second/30, time.Second + 100*time.Microsecond, 0, 0},
		{"reference excerpt", 72400 * time.Millisecond, 12800 * time.Millisecond, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			// 素材必须比选段更长，避免漏传 -t 时也因碰到文件末尾而通过。
			sourceDuration := max(3*time.Second, c.start+c.duration+time.Second)
			dir := t.TempDir()
			audio := filepath.Join(dir, "silence.wav")
			if err := os.WriteFile(audio, silentRangeWAV(rate, sourceDuration), 0o600); err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(dir, "range.mp4")
			var encoder *Encoder
			var err error
			switch {
			case c.duration == 0:
				encoder, err = StartEncoder(ctx, ffmpeg, audio, out, width, height, fps, "合成测试", "离线夹具")
			case c.fadeInMs == 0 && c.fadeOutMs == 0:
				encoder, err = StartEncoderRange(ctx, ffmpeg, audio, out, width, height, fps, "合成测试", "离线夹具", c.start, c.duration)
			default:
				encoder, err = StartEncoderRangeWithFade(ctx, ffmpeg, audio, out, width, height, fps, "合成测试", "离线夹具", c.start, c.duration, c.fadeInMs, c.fadeOutMs)
			}
			if err != nil {
				t.Fatal(err)
			}
			// 无声素材无法呈现音量变化，同时核对真正启动进程的裁切与淡化参数。
			if c.start > 0 {
				i := slices.Index(encoder.cmd.Args, audio)
				if i < 5 || !slices.Equal(encoder.cmd.Args[i-5:i], []string{"-ss", ffmpegTime(c.start), "-t", ffmpegTime(c.duration), "-i"}) {
					encoder.Kill()
					t.Fatalf("audio seek was not applied to its input: %v", encoder.cmd.Args)
				}
			}
			for _, arg := range audioFadeArgs(c.duration, c.fadeInMs, c.fadeOutMs) {
				if !slices.Contains(encoder.cmd.Args, arg) {
					encoder.Kill()
					t.Fatalf("audio fade was not passed to ffmpeg: %v", encoder.cmd.Args)
				}
			}
			duration := c.duration
			if duration == 0 {
				duration = sourceDuration
			}
			count := int((duration*fps + time.Second - 1) / time.Second)
			for frame := range count {
				if err := encoder.Write(frames[frame%len(frames)]); err != nil {
					encoder.Kill()
					t.Fatalf("write frame %d: %v: %s", frame, err, encoder.stderr.String())
				}
			}
			if err := encoder.Close(); err != nil {
				t.Fatal(err)
			}
			decoded := runSilentRangeFFmpeg(t, ffmpeg, "-v", "error", "-threads", "1", "-i", out, "-map", "0:v:0", "-an", "-pix_fmt", "rgb24", "-threads", "1", "-f", "rawvideo", "-")
			const frameSize = width * height * 3
			if len(decoded) != count*frameSize {
				t.Fatalf("decoded %d bytes, want %d frames (%d bytes)", len(decoded), count, count*frameSize)
			}
			for frame := range count {
				pixel := frame*frameSize + (height/2*width+width/2)*3
				got := color.RGBA{R: decoded[pixel], G: decoded[pixel+1], B: decoded[pixel+2], A: 255}
				assertSilentRangeColor(t, got, colors[frame%len(colors)])
			}
			probe := runSilentRangeFFmpeg(t, ffmpeg, "-hide_banner", "-i", out, "-map", "0:v:0", "-an", "-f", "null", "-")
			match := regexp.MustCompile(`Duration: (\d+):(\d+):(\d+\.\d+)`).FindSubmatch(probe)
			if match == nil {
				t.Fatalf("missing output duration: %s", probe)
			}
			hours, _ := strconv.Atoi(string(match[1]))
			minutes, _ := strconv.Atoi(string(match[2]))
			seconds, _ := strconv.ParseFloat(string(match[3]), 64)
			actual := time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute + time.Duration(seconds*float64(time.Second))
			// CFR 画面按整帧结束，ffmpeg 的摘要时长另有 10ms 显示精度。
			if actual < duration-10*time.Millisecond || actual > duration+time.Second/fps+10*time.Millisecond {
				t.Fatalf("MP4 duration = %v, selected %v", actual, duration)
			}
			pcm := runSilentRangeFFmpeg(t, ffmpeg, "-v", "error", "-threads", "1", "-i", out, "-map", "0:a:0", "-vn", "-ac", "1", "-ar", strconv.Itoa(rate), "-f", "s16le", "-")
			audioDuration := time.Duration(len(pcm)/2) * time.Second / rate
			// AAC 解码可能保留最后一个 1024 采样包的填充，不能多出整段原音频。
			if audioDuration < duration-time.Millisecond || audioDuration > duration+1024*time.Second/rate+time.Millisecond {
				t.Fatalf("decoded audio duration = %v, selected %v", audioDuration, duration)
			}
			if len(pcm) == 0 || bytes.Count(pcm, []byte{0}) != len(pcm) {
				t.Fatal("the silent fixture produced non-silent output")
			}
			for _, frame := range []int{0, 2, count - 1} {
				cover, err := CoverFrameIndex(ctx, ffmpeg, out, frame)
				if err != nil {
					t.Fatal(err)
				}
				img, err := jpeg.Decode(bytes.NewReader(cover))
				if err != nil {
					t.Fatal(err)
				}
				assertSilentRangeColor(t, img.At(width/2, height/2), colors[frame%len(colors)])
			}
			if _, err := CoverFrameIndex(ctx, ffmpeg, out, count); err == nil {
				t.Fatal("cover extraction accepted the excluded end frame")
			}
			t.Logf("selected=%v MP4=%v audio=%v frames=%d", duration, actual, audioDuration, count)
		})
	}
}

func runSilentRangeFFmpeg(t *testing.T, ffmpeg string, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, append([]string{"-nostdin"}, args...)...)
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg %v: %v: %s", args, err, out)
	}
	return out
}

func assertSilentRangeColor(t *testing.T, got color.Color, want color.RGBA) {
	t.Helper()
	pixel := color.RGBAModel.Convert(got).(color.RGBA)
	for i, pair := range [][2]uint8{{pixel.R, want.R}, {pixel.G, want.G}, {pixel.B, want.B}} {
		if difference := int(pair[0]) - int(pair[1]); difference < -30 || difference > 30 {
			t.Fatalf("frame channel %d = %d, want %d (pixel=%v)", i, pair[0], pair[1], pixel)
		}
	}
}

func silentRangeWAV(rate int, duration time.Duration) []byte {
	samples := int(duration * time.Duration(rate) / time.Second)
	data := make([]byte, 44+samples*2)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 1)
	binary.LittleEndian.PutUint32(data[24:], uint32(rate))
	binary.LittleEndian.PutUint32(data[28:], uint32(rate*2))
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(samples*2))
	return data
}

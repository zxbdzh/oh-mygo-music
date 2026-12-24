package stagevideo

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// stageVideoCodec 选这份 ffmpeg 支持的 H.264 编码器；探测失败就按下载
// 构建的默认值交给 ffmpeg 报错。
func stageVideoCodec(ffmpeg string) string {
	out, err := exec.Command(ffmpeg, "-hide_banner", "-encoders").Output()
	if err != nil {
		return "libopenh264"
	}
	return pickStageVideoCodec(string(out))
}

// pickStageVideoCodec 从 ffmpeg -encoders 的输出里挑编码器，优先 OpenH264。
func pickStageVideoCodec(list string) string {
	if bytes.Contains([]byte(list), []byte("libopenh264")) {
		return "libopenh264"
	}
	if bytes.Contains([]byte(list), []byte("libx264")) {
		return "libx264"
	}
	return "libopenh264"
}

// stageVideoFilter 把舞台帧铺成输出画幅。竖屏时舞台仍按横屏录制，这里把
// 画面等比缩到宽度、上下用同一帧放大模糊后的背景填满，不留黑边。
func stageVideoFilter(width, height int) string {
	if width >= height {
		// 缩放会用非方形像素保留截图的微小尺寸偏差，输出应严格按所选画幅显示。
		return fmt.Sprintf("scale=%d:%d:flags=lanczos,setsar=1", width, height)
	}
	// 背景先缩成 1/8 再模糊、放回原尺寸：够糊，也省掉全尺寸高斯模糊的开销。
	smallWidth, smallHeight := width/8, height/8
	return fmt.Sprintf(
		"split=2[bgsrc][src];"+
			"[bgsrc]scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,"+
			"scale=%d:%d,gblur=sigma=10,scale=%d:%d:flags=bicubic[bg];"+
			"[src]scale=%d:-2:flags=lanczos[fg];"+
			"[bg][fg]overlay=(W-w)/2:(H-h)/2,setsar=1",
		width, height, width, height, smallWidth, smallHeight, width, height, width)
}

// CoverFrame 从成片开头选一张代表帧。缺少专辑封面或重启后补投时不用重新录制。
func CoverFrame(ctx context.Context, ffmpeg, video string) ([]byte, error) {
	return coverFrame(ctx, ffmpeg, video, -1, "thumbnail=15")
}

// CoverFrameAt 按成片时间提取指定帧，零表示第一帧。
func CoverFrameAt(ctx context.Context, ffmpeg, video string, at time.Duration) ([]byte, error) {
	if at < 0 {
		return nil, fmt.Errorf("invalid cover time")
	}
	return coverFrame(ctx, ffmpeg, video, at, "")
}

// CoverFrameIndex 提取零基的成片帧号，避免 30 FPS 时间被毫秒舍入后落到后一帧。
func CoverFrameIndex(ctx context.Context, ffmpeg, video string, frame int) ([]byte, error) {
	if frame < 0 {
		return nil, fmt.Errorf("invalid cover frame")
	}
	return coverFrame(ctx, ffmpeg, video, -1, fmt.Sprintf("select=eq(n\\,%d)", frame))
}

func coverFrame(ctx context.Context, ffmpeg, video string, at time.Duration, filter string) ([]byte, error) {
	args := []string{"-nostdin", "-v", "error", "-threads", "2"}
	if at >= 0 {
		args = append(args, "-ss", strconv.FormatFloat(at.Seconds(), 'f', 3, 64))
	}
	args = append(args, "-i", video, "-an")
	if filter != "" {
		args = append(args, "-vf", filter)
	}
	args = append(args, "-frames:v", "1", "-c:v", "mjpeg", "-q:v", "2", "-f", "image2pipe", "-")
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	hideWindow(cmd)
	frame, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("extract video cover: %w", err)
	}
	if len(frame) == 0 {
		return nil, fmt.Errorf("extract video cover: no video frame")
	}
	return frame, nil
}

// Encoder 把采样器写出的 JPEG 帧接给 ffmpeg，和音频一起封装成 MP4。
type Encoder struct {
	ctx    context.Context
	cmd    *exec.Cmd
	in     io.WriteCloser
	stderr bytes.Buffer
	output string
	temp   string
	frames int
}

// StartEncoder 启动 ffmpeg。输出先写临时文件，Close 成功后才原子替换
// 目标，失败不会留下半成品。
func StartEncoder(ctx context.Context, ffmpeg, audioPath, outputPath string, width, height, fps int, title, artist string) (*Encoder, error) {
	return StartEncoderRange(ctx, ffmpeg, audioPath, outputPath, width, height, fps, title, artist, 0, 0)
}

// StartEncoderRange 从指定时间开始读取音频，时长为零时沿用整首。
func StartEncoderRange(ctx context.Context, ffmpeg, audioPath, outputPath string, width, height, fps int, title, artist string, start, duration time.Duration) (*Encoder, error) {
	return StartEncoderRangeWithFade(ctx, ffmpeg, audioPath, outputPath, width, height, fps, title, artist, start, duration, 0, 0)
}

// ValidateFade 校验整数毫秒淡化，单端最多 3000ms，合计不得超过片长。
func ValidateFade(duration time.Duration, fadeInMs, fadeOutMs int) error {
	if fadeInMs < 0 || fadeInMs > 3000 || fadeOutMs < 0 || fadeOutMs > 3000 {
		return fmt.Errorf("stagevideo: audio fades must be between 0 and 3000 milliseconds")
	}
	if fadeInMs+fadeOutMs > 0 && (duration <= 0 || time.Duration(fadeInMs+fadeOutMs)*time.Millisecond > duration) {
		return fmt.Errorf("stagevideo: audio fades exceed the clip duration")
	}
	return nil
}

// StartEncoderRangeWithFade 在片段零点施加音频淡化。淡化非零时必须提供片长，
// 参数无效时在创建文件或启动 ffmpeg 前返回错误，零淡化沿用原编码参数。
func StartEncoderRangeWithFade(ctx context.Context, ffmpeg, audioPath, outputPath string, width, height, fps int, title, artist string, start, duration time.Duration, fadeInMs, fadeOutMs int) (*Encoder, error) {
	if start < 0 || duration < 0 {
		return nil, fmt.Errorf("invalid audio range")
	}
	if err := ValidateFade(duration, fadeInMs, fadeOutMs); err != nil {
		return nil, err
	}
	if fps <= 0 {
		fps = 30
	}
	// 取消后可以立即重试。旧进程退出时只能清理自己的临时文件。
	f, err := os.CreateTemp(filepath.Dir(outputPath), ".mygo-*.part.mp4")
	if err != nil {
		return nil, err
	}
	temp := f.Name()
	if err := f.Close(); err != nil {
		os.Remove(temp)
		return nil, err
	}
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		// 小尺寸或纯色的 JPEG 首帧不足以可靠探测编码，直接声明管道的实际格式。
		"-f", "image2pipe", "-c:v", "mjpeg", "-framerate", strconv.Itoa(fps), "-i", "-",
	}
	args = append(args, audioRangeArgs(audioPath, start, duration)...)
	args = append(args, audioFadeArgs(duration, fadeInMs, fadeOutMs)...)
	// 已选段的画面由采样器精确计数；只在整首时用较短的轨道收尾。
	if duration == 0 {
		args = append(args, "-shortest")
	}
	args = append(args,
		"-map", "0:v:0", "-map", "1:a:0",
		// WebView 截图可能比目标少一两像素，统一缩放到输出画幅。
		"-vf", stageVideoFilter(width, height),
		// 下载的 LGPL 构建只有 OpenH264；系统 ffmpeg 通常只有 libx264。
		"-c:v", stageVideoCodec(ffmpeg), "-b:v", "8M", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "192k",
		"-movflags", "+faststart",
		"-metadata", "title="+title, "-metadata", "artist="+artist,
		temp,
	)
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	hideWindow(cmd)
	encoder := &Encoder{ctx: ctx, cmd: cmd, output: outputPath, temp: temp}
	cmd.Stderr = &encoder.stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		os.Remove(temp)
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		os.Remove(temp)
		in.Close()
		return nil, err
	}
	encoder.in = in
	return encoder, nil
}

// 整毫秒保留原参数格式，逐帧切点保留纳秒，避免两端各舍入一次改变片长。
func ffmpegTime(at time.Duration) string {
	precision := 3
	if at%time.Millisecond != 0 {
		precision = 9
	}
	return strconv.FormatFloat(at.Seconds(), 'f', precision, 64)
}

// -ss 和 -t 都只限制音频输入。输出级 -t 会按视频时间基取整，丢掉不足一帧的片尾。
func audioRangeArgs(audioPath string, start, duration time.Duration) []string {
	var args []string
	if start > 0 {
		args = append(args, "-ss", ffmpegTime(start))
	}
	if duration > 0 {
		args = append(args, "-t", ffmpegTime(duration))
	}
	return append(args, "-i", audioPath)
}

// 淡出从片段末尾倒推，-ss 已将音频输入重置到片段零点。
func audioFadeArgs(duration time.Duration, fadeInMs, fadeOutMs int) []string {
	var filters []string
	if fadeInMs > 0 {
		filters = append(filters, "afade=t=in:st=0:d="+strconv.FormatFloat(float64(fadeInMs)/1000, 'f', 3, 64))
	}
	if fadeOutMs > 0 {
		start := duration - time.Duration(fadeOutMs)*time.Millisecond
		filters = append(filters, "afade=t=out:st="+strconv.FormatFloat(start.Seconds(), 'f', 9, 64)+":d="+strconv.FormatFloat(float64(fadeOutMs)/1000, 'f', 3, 64))
	}
	if len(filters) == 0 {
		return nil
	}
	return []string{"-af", strings.Join(filters, ",")}
}

// Write 交一帧 JPEG；ffmpeg 按固定帧率读 image2pipe。
func (e *Encoder) Write(jpeg []byte) error {
	if e.in == nil {
		return fmt.Errorf("stagevideo: the encoder is closed")
	}
	if _, err := e.in.Write(jpeg); err != nil {
		return err
	}
	e.frames++
	return nil
}

// Frames 是已经写出的帧数。
func (e *Encoder) Frames() int { return e.frames }

// Close 关闭输入并等待编码完成，成功后把临时文件换成目标。
func (e *Encoder) Close() error {
	if e.in != nil {
		e.in.Close()
		e.in = nil
	}
	err := e.cmd.Wait()
	if err != nil {
		os.Remove(e.temp)
		return fmt.Errorf("stagevideo: ffmpeg: %v: %s", err, tailText(e.stderr.String(), 2048))
	}
	if err := e.ctx.Err(); err != nil {
		os.Remove(e.temp)
		return err
	}
	if err := os.Rename(e.temp, e.output); err != nil {
		os.Remove(e.temp)
		return err
	}
	return nil
}

// Kill 立刻结束编码，用于取消导出。
func (e *Encoder) Kill() {
	if e.cmd != nil && e.cmd.Process != nil {
		_ = e.cmd.Process.Kill()
	}
	if e.in != nil {
		e.in.Close()
		e.in = nil
	}
	_ = e.cmd.Wait()
	os.Remove(e.temp)
}

func tailText(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[len(s)-limit:]
}

package stagevideo

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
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

// Encoder 把采样器写出的 JPEG 帧接给 ffmpeg，和音频一起封装成 MP4。
type Encoder struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	stderr bytes.Buffer
	output string
	temp   string
	frames int
}

// StartEncoder 启动 ffmpeg。输出先写临时文件，Close 成功后才原子替换
// 目标，失败不会留下半成品。
func StartEncoder(ffmpeg, audioPath, outputPath string, width, height, fps int, title, artist string) (*Encoder, error) {
	if fps <= 0 {
		fps = 30
	}
	temp := outputPath + ".part.mp4"
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "image2pipe", "-framerate", strconv.Itoa(fps), "-i", "-",
		"-i", audioPath,
		"-map", "0:v:0", "-map", "1:a:0",
		// WebView 截图可能比目标少一两像素，统一缩放到输出画幅。
		"-vf", fmt.Sprintf("scale=%d:%d:flags=lanczos", width, height),
		// 下载的 LGPL 构建只有 OpenH264；系统 ffmpeg 通常只有 libx264。
		"-c:v", stageVideoCodec(ffmpeg), "-b:v", "8M", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "192k",
		"-shortest", "-movflags", "+faststart",
		"-metadata", "title=" + title, "-metadata", "artist=" + artist,
		temp,
	}
	cmd := exec.Command(ffmpeg, args...)
	hideWindow(cmd)
	encoder := &Encoder{cmd: cmd, output: outputPath, temp: temp}
	cmd.Stderr = &encoder.stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		in.Close()
		return nil, err
	}
	encoder.in = in
	return encoder, nil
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
	os.Remove(e.temp)
}

func tailText(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[len(s)-limit:]
}

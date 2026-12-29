package player

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/audio"
)

const (
	clipBucketsPerSecond = 100
	// ClipPeakInterval 是相邻两个波形峰值在原曲时间轴上的间隔。
	ClipPeakInterval = time.Second / clipBucketsPerSecond
	maxClipSeconds   = 2 * 60 * 60
	maxClipBytes     = 1 << 30
)

var (
	errClipAnalysisLimit = errors.New("player: audio exceeds the waveform analysis limit")
	errClipLocalFile     = errors.New("player: waveform analysis requires a local regular file")
)

// RecentPeaks 给长节目和仍在传输的录音复用播放器的采样环；未测到的区间以负值标识。
func (p *Player) RecentPeaks(at time.Duration, dst []float32) bool {
	if p.stream == nil || p.Remote() || p.seeking {
		return false
	}
	_, spec := p.stream.source()
	if spec == nil {
		return false
	}
	spec.mu.RLock()
	defer spec.mu.RUnlock()
	found := false
	for i := range dst {
		dst[i] = -1
		pos := at + time.Duration(i-len(dst)/2)*100*time.Millisecond
		if pos < 0 {
			continue
		}
		start := int64(pos.Seconds()*float64(spec.rate)) / fftSize
		end := int64((pos+100*time.Millisecond).Seconds()*float64(spec.rate)) / fftSize
		for j := start; j <= end; j++ {
			m := &spec.ring[j%int64(len(spec.ring))]
			if m.chunk == j {
				dst[i], found = max(dst[i], m.peak), true
			}
		}
	}
	return found
}

// PreviewPeaks 只分析播放器已持有的完整录音。独立解码器不会移动播放头或发起取流。
// 由调用方在主线程取快照，离开预览后取消，长节目避免为一次悬停解码数小时。
func (p *Player) PreviewPeaks(ctx context.Context, ready func([]float32)) {
	if p.stream == nil || p.Remote() || p.Duration() > 15*time.Minute {
		return
	}
	dl, _ := p.stream.source()
	if dl == nil {
		return
	}
	duration := p.Duration().Milliseconds()
	go func() {
		// 只等已有传输，不为悬停重开下载。用户移开、取消或切歌时立即结束等待。
		if dl.finished != nil {
			select {
			case <-ctx.Done():
				return
			case <-dl.finished:
			}
		}
		dl.mu.Lock()
		complete := dl.done && dl.err == nil && dl.n > 0 && dl.n <= maxClipBytes
		dl.mu.Unlock()
		if !complete || ctx.Err() != nil {
			return
		}
		stream, err := openShared(dl, duration)
		if err != nil {
			return
		}
		defer stream.Close()
		peaks, _, err := readClipPeaks(ctx, stream)
		if err == nil && ctx.Err() == nil {
			ready(peaks)
		}
	}()
}

// AnalyzeClip 从调用方已授权的本地普通文件解码全曲；第 i 桶从原曲 i*10ms
// 开始（对齐到采样帧，末桶可以更短），峰值相对整曲最大绝对振幅归一化。
// 静音返回真实的零值；取消、超限或解码失败不返回部分波形。
func AnalyzeClip(ctx context.Context, path string) ([]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// 不接受 URL 或直接 UNC/设备路径；路径授权及本地文件来源由调用方负责。
	slashes := strings.ReplaceAll(path, `\`, "/")
	if path == "" || strings.HasPrefix(slashes, "//") || strings.HasPrefix(slashes, "/??/") ||
		strings.Contains(strings.TrimPrefix(path, filepath.VolumeName(path)), ":") || !localClipDrive(path) {
		return nil, errClipLocalFile
	}
	// 输入是调用方控制的素材路径，不是任意路径的文件系统沙箱。
	// 打开前排除命名管道等特殊文件，避免等待写入端。
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errClipLocalFile
	}
	dl, err := openFile(path)
	if err != nil {
		return nil, err
	}
	defer dl.Close()
	if dl.size > maxClipBytes {
		return nil, errClipAnalysisLimit
	}
	dl.analysis = ctx
	decoded, err := openStream(dl, 0)
	if err == nil {
		// 打开期间也可能取消，返回前仍需释放已经取得的解码器。
		defer decoded.Close()
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	peaks, frames, err := readClipPeaks(ctx, decoded)
	if err != nil {
		return nil, err
	}
	if length := trustedStreamLength(decoded); length >= 0 && frames != length {
		return nil, io.ErrUnexpectedEOF
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return peaks, nil
}

func readClipPeaks(ctx context.Context, decoder audio.Decoder) ([]float32, int64, error) {
	rate, channels := int64(decoder.SampleRate()), decoder.Channels()
	if rate < clipBucketsPerSecond || rate > 768000 || channels < 1 || channels > 2 {
		return nil, 0, errors.New("player: invalid audio format for waveform analysis")
	}
	maxFrames := rate * maxClipSeconds
	if source, ok := decoder.(stream); ok && trustedStreamLength(source) > maxFrames {
		return nil, 0, errClipAnalysisLimit
	}
	var peaks []float32
	var frames int64
	var peak, highest float32
	buf := make([]float32, 4096*channels)
	// 直接按帧分桶，不用音源时长标签或取整后的固定步长，防止累积偏移。
	var lastBoundary int64
	boundary := (rate + clipBucketsPerSecond - 1) / clipBucketsPerSecond
	for {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		n, err := decoder.Read(buf)
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		if err != nil && err != io.EOF {
			return nil, 0, err
		}
		if n < 0 || n > len(buf) || n%channels != 0 {
			return nil, 0, errors.New("player: invalid decoded sample count")
		}
		if frames+int64(n/channels) > maxFrames {
			return nil, 0, errClipAnalysisLimit
		}
		for i := 0; i < n; i += channels {
			for _, sample := range buf[i : i+channels] {
				if sample != sample || math.IsInf(float64(sample), 0) {
					return nil, 0, errors.New("player: invalid decoded sample value")
				}
				peak = max(peak, sample, -sample)
			}
			frames++
			if frames == boundary {
				peaks = append(peaks, peak)
				highest, peak = max(highest, peak), 0
				lastBoundary = frames
				boundary = (int64(len(peaks)+1)*rate + clipBucketsPerSecond - 1) / clipBucketsPerSecond
			}
		}
		if err == io.EOF {
			break
		}
		if n == 0 {
			return nil, 0, io.ErrNoProgress
		}
	}
	if frames == 0 {
		return nil, 0, io.ErrUnexpectedEOF
	}
	if frames > lastBoundary {
		peaks = append(peaks, peak)
		highest = max(highest, peak)
	}
	if highest > 0 {
		for i := range peaks {
			peaks[i] /= highest
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	return peaks, frames, nil
}

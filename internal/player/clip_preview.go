package player

import (
	"errors"
	"io"
	"math"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/audio"
)

type ClipPreview struct {
	output audioOutput
	clip   *clipDecoder
	start  time.Duration
	end    time.Duration
	gain   float64

	fadeIn, fadeOut    time.Duration
	fadeStart, fadeEnd time.Duration
	fixedFadeRange     bool
}

func OpenClipPreview(path string, start, end time.Duration) (*ClipPreview, error) {
	if start < 0 || end <= start {
		return nil, errors.New("invalid preview range")
	}
	download, err := openFile(path)
	if err != nil {
		return nil, err
	}
	decoded, err := openStream(download, 0)
	if err != nil {
		download.Close()
		return nil, err
	}
	first := clipFrame(start, decoded.SampleRate())
	if err := decoded.SetPosition(first); err != nil {
		decoded.Close()
		return nil, err
	}
	clip := &clipDecoder{stream: decoded, position: first, closed: make(chan struct{})}
	clip.limit.Store(clipFrame(end, decoded.SampleRate()))
	preview := &ClipPreview{output: audio.NewPlayer(clip), clip: clip, start: start, end: end, gain: 1}
	preview.Seek(start)
	return preview, nil
}

func (song *Song) OpenClipPreview(path string, start, end time.Duration) (*ClipPreview, error) {
	preview, err := OpenClipPreview(path, start, end)
	if err == nil {
		preview.gain = normGain(song.st)
	}
	return preview, err
}

func (preview *ClipPreview) SetRange(start, end, position time.Duration) {
	preview.start, preview.end = start, end
	preview.clip.limit.Store(clipFrame(end, preview.clip.SampleRate()))
	preview.updateFade()
	// 重定位会丢弃旧边界下预解码的样本，也能在延长终点后继续读取。
	preview.Seek(position)
}

func (preview *ClipPreview) Seek(position time.Duration) {
	last := max(preview.start, preview.end-time.Millisecond)
	preview.output.Seek(min(max(position, preview.start), last))
}

func (preview *ClipPreview) SetVolume(volume float64, normalize bool) {
	gain := volume * volume
	if normalize {
		gain *= preview.gain
	}
	preview.output.SetVolume(gain)
}

// SetFade 将线性淡化绑定到当前试听范围，SetRange 改变边界时随之更新。
func (preview *ClipPreview) SetFade(in, out time.Duration) {
	preview.fadeIn, preview.fadeOut = in, out
	preview.fixedFadeRange = false
	preview.refreshFade()
}

// SetFadeRange 将线性淡化绑定到原曲上的 [start, end)，不会随头尾试听范围移动。
// 非正时长关闭对应淡化，超长时截到该区间，重叠时取较小增益；区间外不改音量。
func (preview *ClipPreview) SetFadeRange(start, end, in, out time.Duration) {
	preview.fadeIn, preview.fadeOut = in, out
	preview.fadeStart, preview.fadeEnd = start, end
	preview.fixedFadeRange = true
	preview.refreshFade()
}

func (preview *ClipPreview) refreshFade() {
	if preview.updateFade() {
		if at := preview.Position(); clipFrame(at, preview.clip.SampleRate()) < preview.clip.limit.Load() {
			// 定位会丢弃已按旧增益预读的样本，不改变暂停/播放状态。
			preview.output.Seek(max(at, preview.start))
		}
	}
}

func (preview *ClipPreview) updateFade() bool {
	start, end := preview.start, preview.end
	if preview.fixedFadeRange {
		start, end = preview.fadeStart, preview.fadeEnd
	}
	rate := preview.clip.SampleRate()
	var next *clipFade
	if start >= 0 && end > start {
		first, last := clipFrame(start, rate), clipFrame(end, rate)
		length := end - start
		in := min(clipFrame(min(max(preview.fadeIn, 0), length), rate), last-first)
		out := min(clipFrame(min(max(preview.fadeOut, 0), length), rate), last-first)
		if in > 0 || out > 0 {
			next = &clipFade{first, last, in, out}
		}
	}
	old := preview.clip.fade.Load()
	if old == next || old != nil && next != nil && *old == *next {
		return false
	}
	preview.clip.fade.Store(next)
	return true
}

func (preview *ClipPreview) Play() {
	if !preview.Playing() {
		at := preview.Position()
		if clipFrame(at, preview.clip.SampleRate()) >= preview.clip.limit.Load() {
			at = preview.start
		}
		// MyGo 在混音先于声卡到达末尾时也会从曲首重播；从已听到的位置定位后才能安全续播。
		preview.output.Seek(max(at, preview.start))
	}
	preview.output.Play()
}

func (preview *ClipPreview) Pause() { preview.output.Pause() }

func (preview *ClipPreview) Playing() bool { return preview.output.Playing() }

func (preview *ClipPreview) Position() time.Duration { return preview.output.Position() }

func (preview *ClipPreview) Duration() time.Duration { return preview.end - preview.start }

func (preview *ClipPreview) Close() {
	preview.output.Close()
	// 解码线程退出并释放文件后，调用方才能删除 Windows 上的试听文件。
	<-preview.clip.closed
}

func clipFrame(at time.Duration, rate int) int64 {
	return int64(math.Round(at.Seconds() * float64(rate)))
}

type clipDecoder struct {
	stream
	limit    atomic.Int64
	fade     atomic.Pointer[clipFade]
	position int64
	closed   chan struct{}
}

type clipFade struct {
	start, end, in, out int64 // 原曲采样帧
}

// 输出沿用整曲时间轴，实际终点由 Read 的可变边界决定。
func (clip *clipDecoder) Len() int64 { return -1 }

func (clip *clipDecoder) SetPosition(frame int64) error {
	if frame == clip.position {
		return nil
	}
	if err := clip.stream.SetPosition(frame); err != nil {
		return err
	}
	clip.position = frame
	return nil
}

func (clip *clipDecoder) Read(samples []float32) (int, error) {
	channels := int64(clip.Channels())
	remaining := (clip.limit.Load() - clip.position) * channels
	if remaining <= 0 {
		return 0, io.EOF
	}
	count, err := clip.stream.Read(samples[:min(int64(len(samples)), remaining)])
	if fade := clip.fade.Load(); fade != nil {
		for i, frame := int64(0), clip.position; i < int64(count); i, frame = i+channels, frame+1 {
			if frame < fade.start || frame >= fade.end {
				continue
			}
			gain := float32(1)
			if fade.in > 0 && frame < fade.start+fade.in {
				gain = float32(frame-fade.start) / float32(fade.in)
			}
			if fade.out > 0 && frame >= fade.end-fade.out {
				gain = min(gain, float32(fade.end-frame)/float32(fade.out))
			}
			for ch := range channels {
				samples[i+ch] *= gain
			}
		}
	}
	clip.position += int64(count) / channels
	return count, err
}

func (clip *clipDecoder) Close() error {
	err := clip.stream.Close()
	close(clip.closed)
	return err
}

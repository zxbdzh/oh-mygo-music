package player

import (
	"io"
	"math"
	"sync/atomic"

	"github.com/egoist/mygo/audio"
)

// EqualizerBands 按中心频率从低到高记录增益，单位 dB。
type EqualizerBands [5]float64

func EqualizerFrequencies() [5]int { return [5]int{60, 230, 910, 3600, 14000} }

const EqualizerLimit = 10

func (bands EqualizerBands) Clamped() EqualizerBands {
	for i, db := range bands {
		if math.IsNaN(db) {
			db = 0
		}
		bands[i] = math.Round(min(EqualizerLimit, max(-EqualizerLimit, db))*2) / 2
	}
	return bands
}

// 主线程只发布不可变曲线。换曲时沿用曲线，各输出独立保存滤波历史。
type equalizer struct {
	curve atomic.Pointer[EqualizerBands]
}

func (p *Player) SetEqualizer(enabled bool, bands EqualizerBands) {
	bands = bands.Clamped()
	if !enabled || bands == (EqualizerBands{}) {
		p.equalizer.curve.Store(nil)
		return
	}
	p.equalizer.curve.Store(&bands)
}

type equalizerDecoder struct {
	audio.Decoder
	eq            *equalizer
	active        *EqualizerBands
	filters       [5]peakFilter
	count         int
	gain, release float64
}

type peakFilter struct {
	b0, b1, b2, a2 float64
	z1, z2         [2]float64
}

func (d *equalizerDecoder) configure(curve *EqualizerBands) {
	d.active, d.count, d.gain = curve, 0, 1
	rate := d.SampleRate()
	if curve == nil || rate <= 0 {
		return
	}
	d.release = 1 - math.Exp(-1/(0.06*float64(rate)))
	for i, hz := range EqualizerFrequencies() {
		// 超过奈奎斯特频率的频段无法重现，不能折回低频。
		if curve[i] == 0 || 2*hz >= rate {
			continue
		}
		// 峰值双二阶滤波器，Q = 1，归一化后分子、分母的一次项相同。
		a := math.Pow(10, curve[i]/40)
		sin, cos := math.Sincos(2 * math.Pi * float64(hz) / float64(rate))
		alpha := sin / 2
		a0 := 1 + alpha/a
		d.filters[d.count] = peakFilter{b0: (1 + alpha*a) / a0, b1: -2 * cos / a0, b2: (1 - alpha*a) / a0, a2: (1 - alpha/a) / a0}
		d.count++
	}
}

func (d *equalizerDecoder) Read(buf []float32) (int, error) {
	n, err := d.Decoder.Read(buf)
	if curve := d.eq.curve.Load(); curve != d.active {
		d.configure(curve)
	}
	if d.count == 0 {
		return n, err
	}
	channels := d.Channels()
	// MyGo 只播放前两个声道。每个声道保留独立历史，限幅共用增益以保持声像。
	for frame := 0; frame < n; frame += channels {
		var samples [2]float64
		peak := 0.0
		for ch := 0; ch < min(channels, 2); ch++ {
			x := float64(buf[frame+ch])
			for i := range d.count {
				f := &d.filters[i]
				y := f.b0*x + f.z1[ch]
				f.z1[ch] = f.b1*(x-y) + f.z2[ch]
				f.z2[ch] = f.b2*x - f.a2*y
				x = y
			}
			samples[ch] = x
			peak = max(peak, math.Abs(x))
		}
		// 瞬时压峰，约 60 ms 恢复，避免把大信号直接截成方波。
		d.gain += (1 - d.gain) * d.release
		if peak > 0.95 {
			d.gain = min(d.gain, 0.95/peak)
		}
		for ch := 0; ch < min(channels, 2); ch++ {
			buf[frame+ch] = float32(samples[ch] * d.gain)
		}
	}
	return n, err
}

func (d *equalizerDecoder) SetPosition(frame int64) error {
	if err := d.Decoder.SetPosition(frame); err != nil {
		return err
	}
	d.configure(d.eq.curve.Load())
	return nil
}

func (d *equalizerDecoder) Close() error {
	if c, ok := d.Decoder.(io.Closer); ok {
		return c.Close()
	}
	return nil
}

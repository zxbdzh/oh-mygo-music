package player

import (
	"encoding/binary"
	"math"
	"os"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"mygo-music/internal/music"
)

func eqLevel(pcm []float32) float64 {
	var power float64
	for _, sample := range pcm {
		power += float64(sample) * float64(sample)
	}
	return 10 * math.Log10(power/float64(len(pcm)))
}

// 每段在中心频率达到指定增益，低音增强不会同时抬高高音。
func TestEqualizerGain(t *testing.T) {
	for _, rate := range []int{44100, 48000} {
		for i, hz := range []int{60, 230, 910, 3600, 14000} {
			for _, db := range []float64{-6, 4.5} {
				var bands EqualizerBands
				bands[i] = db
				var p Player
				p.SetEqualizer(true, bands)
				tone := newToneDecoder(rate, 1, float64(hz))
				out := readAll(t, &equalizerDecoder{Decoder: tone, eq: &p.equalizer})
				gain := eqLevel(out[rate:]) - eqLevel(tone.samples[rate:])
				if math.Abs(gain-db) > 0.03 || math.IsNaN(gain) {
					t.Fatalf("%d Hz at %d: got %.3f dB, want %.1f", hz, rate, gain, db)
				}
			}
		}
	}
	var p Player
	p.SetEqualizer(true, EqualizerBands{10})
	tone := newToneDecoder(48000, 1, 3600)
	out := readAll(t, &equalizerDecoder{Decoder: tone, eq: &p.equalizer})
	if delta := eqLevel(out[48000:]) - eqLevel(tone.samples[48000:]); math.Abs(delta) > 0.05 {
		t.Fatalf("3600 Hz changed %g dB", delta)
	}
}

// 单声道低采样率输入只处理能还原的频段，过高的频段不能折回低频。
func TestEqualizerMono(t *testing.T) {
	var p Player
	mono := &toneDecoder{rate: 16000, channels: 1, samples: make([]float32, 16000)}
	for i := range mono.samples {
		mono.samples[i] = float32(.1 * math.Sin(2*math.Pi*230*float64(i)/16000))
	}
	d := &equalizerDecoder{Decoder: mono, eq: &p.equalizer}
	p.SetEqualizer(true, EqualizerBands{4: 10})
	if !slices.Equal(readAll(t, d), mono.samples) {
		t.Fatal("14 kHz altered 16 kHz audio")
	}
	p.SetEqualizer(true, EqualizerBands{1: 100, 4: 10})
	if err := d.SetPosition(0); err != nil {
		t.Fatal(err)
	}
	if gain := eqLevel(readAll(t, d)[8000:]) - eqLevel(mono.samples[8000:]); !(math.Abs(gain-10) < .03) {
		t.Fatalf("mono gain = %g dB", gain)
	}
}

// 大信号不能削波，左右声道的幅度比例和静音声道必须保持。
func TestEqualizerLimiter(t *testing.T) {
	var p Player
	p.SetEqualizer(true, EqualizerBands{10, 10, 10, 10, 10})
	for _, ratio := range []float32{1, -0.5, 0} {
		tone := newToneDecoder(48000, 1, 910)
		for i := 0; i < len(tone.samples); i += 2 {
			tone.samples[i] *= 2
			tone.samples[i+1] = ratio * tone.samples[i]
		}
		out := readAll(t, &equalizerDecoder{Decoder: tone, eq: &p.equalizer})
		var peak float64
		for i := 0; i < len(out); i += 2 {
			peak = max(peak, math.Abs(float64(out[i])))
			if out[i+1] != ratio*out[i] {
				t.Fatalf("stereo image changed at %d", i)
			}
		}
		if !(peak >= .94 && peak < 1) {
			t.Fatalf("peak = %g", peak)
		}
	}
}

// 运行中关闭或平直后逐样本旁路，定位不能带回之前的滤波尾音。
func TestEqualizerBypassAndSeek(t *testing.T) {
	var p Player
	tone := newToneDecoder(48000, 1, 60)
	d := &equalizerDecoder{Decoder: tone, eq: &p.equalizer}
	buf := make([]float32, 1024)
	for _, enabled := range []bool{false, true} {
		p.SetEqualizer(true, EqualizerBands{8})
		d.Read(buf)
		if slices.Equal(buf, tone.samples[2*tone.pos-1024:2*tone.pos]) {
			t.Fatal("enabled EQ had no effect")
		}
		if err := d.SetPosition(0); err != nil {
			t.Fatal(err)
		}
		d.Read(buf)
		if buf[0] != 0 || buf[1] != 0 {
			t.Fatal("seek retained filter state")
		}
		bands := EqualizerBands{8}
		if enabled {
			bands = EqualizerBands{}
		}
		p.SetEqualizer(enabled, bands)
		d.Read(buf)
		if !slices.Equal(buf, tone.samples[1024:2048]) {
			t.Fatal("bypass changed samples")
		}
	}
}

// 向模拟输出送入真实解码的正弦波，手动切歌重建输出后仍应保留增益。
func TestEqualizerTrackChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, posted, source := transitionPlayerFixture(t)
		data, err := os.ReadFile(source.file)
		if err != nil {
			t.Fatal(err)
		}
		tone := newToneDecoder(48000, 4, 910)
		for i, v := range tone.samples {
			binary.LittleEndian.PutUint16(data[44+2*i:], uint16(int16(v*32767)))
		}
		if err := os.WriteFile(source.file, data, 0600); err != nil {
			t.Fatal(err)
		}
		p.SetVolume(1)
		p.SetEqualizer(true, EqualizerBands{2: -6})
		p.PlayQueue([]music.Track{{ID: "a", Source: "test"}, {ID: "b", Source: "test"}}, 0)
		for _, id := range []string{"a", "b"} {
			if id == "b" {
				p.Next()
			}
			for range 60 {
				synctest.Wait()
				pumpTransitionPosts(posted)
				advanceTransitionPlayer(p, posted, 480)
			}
			if p.out == nil || p.Current().ID != id {
				t.Fatalf("missing output for %s", id)
			}
			pcm := p.out.(*transitionTestOutput).captured
			if len(pcm) < 19200 {
				t.Fatalf("short output for %s: %d", id, len(pcm))
			}
			gain := eqLevel(pcm[len(pcm)-19200:]) - eqLevel(tone.samples[:19200])
			t.Logf("%s: %.3f dB", id, gain)
			if math.IsNaN(gain) || math.Abs(gain+6) > .05 {
				t.Fatalf("%s: %.3f dB", id, gain)
			}
		}
		p.stop()
		time.Sleep(200 * time.Millisecond)
		pumpTransitionPosts(posted)
	})
}

// 验证五段全开时每个 10 ms 的双声道输出块都无需分配内存。
func TestEqualizerAllocations(t *testing.T) {
	d := benchmarkEQDecoder()
	buf := make([]float32, 960)
	if allocs := testing.AllocsPerRun(50, func() { d.Read(buf) }); allocs != 0 {
		t.Fatalf("%g allocations per block", allocs)
	}
}

func benchmarkEQDecoder() *equalizerDecoder {
	var p Player
	p.SetEqualizer(true, EqualizerBands{5, 2, -1, 3, 4})
	return &equalizerDecoder{Decoder: newToneDecoder(48000, 1, 910), eq: &p.equalizer}
}

// 计量 48 kHz 双声道连续输出 10 ms 所需的时间和分配。
func BenchmarkEqualizer(b *testing.B) {
	d := benchmarkEQDecoder()
	tone := d.Decoder.(*toneDecoder)
	buf := make([]float32, 960)
	b.ReportAllocs()
	for b.Loop() {
		tone.pos = 0
		d.Read(buf)
	}
}

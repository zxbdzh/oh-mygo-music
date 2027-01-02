package player

import (
	"time"

	"github.com/egoist/mygo/audio"
)

// 音频设备是可替换的系统边界；无头行为测试逐帧拉取解码结果，不启动真实声卡。
type audioOutput interface {
	Play()
	Pause()
	Close()
	Seek(time.Duration)
	Position() time.Duration
	Duration() time.Duration
	Playing() bool
	OnEnd(func()) func()
	SetVolume(float64) *audio.Player
}

// 接歌和变速都完成后再调音，避免对预读的下一首重复处理。
func (p *Player) openOutput(decoder audio.Decoder) audioOutput {
	build := p.newOutput
	if build == nil {
		build = func(d audio.Decoder) audioOutput { return audio.NewPlayer(d) }
	}
	if p.speed != 1 {
		decoder = newSpeedDecoder(decoder, p.speed)
	}
	out := build(&equalizerDecoder{Decoder: decoder, eq: &p.equalizer})
	if p.speed != 1 {
		return &speedOutput{audioOutput: out, speed: p.speed}
	}
	return out
}

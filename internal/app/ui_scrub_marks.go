package app

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// 所有位置都用音频时间。歌词有校正偏移，播放器循环区间已经换算过。
type scrubMarks struct {
	gaps  []lyrics.Quiet
	saved []time.Duration
}

func (a *app) timelineMarks(tr *music.Track, lines []lyrics.Line, duration time.Duration) scrubMarks {
	var marks scrubMarks
	if tr == nil || tr.ShowID != "" || duration <= 0 {
		return marks
	}
	offset := a.lyricOffset(tr)
	// 和换句提示一样，保留上一句的收尾。没有两侧人声时不猜前奏、尾奏。
	for _, q := range lyrics.Quiets(lines, 0, 4*time.Second+1) {
		if q.From == 0 {
			continue
		}
		q.From = max(0, q.From+offset+time.Second)
		q.To = min(duration, q.To+offset)
		if q.To > q.From {
			marks.gaps = append(marks.gaps, q)
		}
	}
	lib := a.trackLib(tr)
	if lib == nil || tr.Source != "" && tr.Source != lib.id {
		return marks
	}
	key := lyricSongKey{lib.id, lib.listener(), tr.ID, tr.PlaybackID}
	for _, line := range a.book.items {
		if line.songKey() != key {
			continue
		}
		at := line.At + offset
		if at >= 0 && at < duration {
			marks.saved = append(marks.saved, at)
		}
	}
	slices.Sort(marks.saved)
	return marks
}

func (m scrubMarks) label(at time.Duration, loop player.LineLoop) string {
	if loop.Lines > 0 && at >= loop.Start && at < loop.End {
		if loop.Lines == 1 {
			return T("Looping one line")
		}
		return Tf("Looping %d lines", loop.Lines)
	}
	if i, _ := slices.BinarySearch(m.saved, at-time.Second); i < len(m.saved) && m.saved[i] <= at+time.Second {
		return T("Saved")
	}
	for _, gap := range m.gaps {
		if at >= gap.From && at < gap.To {
			return Tf("Interlude · %s left", clock(gap.To-at))
		}
	}
	return ""
}

func (m scrubMarks) draw(p *ui.Painter, r ui.Rect, duration time.Duration, ink s.Color, alpha float32) {
	if duration <= 0 || r.W <= 0 || alpha < .01 {
		return
	}
	x := func(t time.Duration) float32 { return r.X + r.W*float32(t)/float32(duration) }
	cy := r.Center().Y
	// 间奏用短线，收藏用带描边的圆点，既不挤占点击区域，也不只靠颜色区分。
	for _, gap := range m.gaps {
		lo, hi := x(gap.From), x(gap.To)
		if hi-lo >= 3 {
			p.Fill(ui.Rect{X: lo, Y: cy + 4, W: hi - lo, H: 2}, ink.Alpha(.85*alpha), 1)
		}
	}
	last := r.X - 8
	for _, at := range m.saved {
		cx := x(at)
		if cx-last < 6 {
			continue
		}
		last = cx
		dot := ui.Rect{X: cx - 3, Y: cy - 6, W: 6, H: 6}
		p.Fill(dot, s.Hex("#ffb445").Alpha(alpha), 3)
		p.Border(dot, s.Hex("#392716").Alpha(.8*alpha), 1, 3)
	}
}

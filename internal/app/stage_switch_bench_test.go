package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// probeLyrics builds song-length lyrics because three preview lines understate cache rebuild work.
func probeLyrics(prefix string, n int) *music.Lyrics {
	l := &music.Lyrics{}
	for i := range n {
		l.Lines = append(l.Lines, music.LyricLine{
			Start: int64(i) * 3000,
			End:   int64(i)*3000 + 2600,
			Text:  fmt.Sprintf("%s line %d: let the evening wind pass slowly", prefix, i+1),
		})
	}
	return l
}

// BenchmarkStageSwitch measures the actual Next call and the following main-thread frames.
func BenchmarkStageSwitch(b *testing.B) {
	benchmarkStageSwitch(b, false)
}

// 单测两种新主题在有封面及真实字时间下的稳态与换句成本。
func BenchmarkStageArtwork(b *testing.B) {
	benchmarkStageSwitch(b, true)
}

func benchmarkStageSwitch(b *testing.B, withArt bool) {
	for _, style := range stageStyles {
		if withArt && style.id != "cadenza" && style.id != "fume" {
			continue
		}
		b.Run(style.label, func(b *testing.B) {
			var steady, change, nextCall, switched, lyricFrame []time.Duration
			b.ReportAllocs()
			for range b.N {
				b.StopTimer()
				a := newTestApp()
				tracks := []music.Track{
					song("bench-a", "Northern Lights", "Example Artist"),
					song("bench-b", "Evening Wind", "Example Artist"),
				}
				for i := range tracks {
					tracks[i].Source = "fake"
					tracks[i].Duration = 240000
				}
				lines := lyrics.FromSource(probeLyrics("Northern Lights", 80))
				if withArt {
					tracks[0].Album.ImageURL = "stage-cover"
					giveCover(a, "stage-cover", coverImage(s.RGB(20, 80, 110), s.RGB(220, 143, 83)))
					for i := range lines {
						lines[i].WordsSource = true
					}
				}
				a.pl.Cue(tracks)
				a.pl.SetLyrics(lines)
				a.settings.StageStyle = style.id
				a.nowPlaying, a.npPane = true, paneStage
				pos := time.Minute
				// Frame 会排空立即请求的动画帧。逐帧设置暂停位置，只量这张真实画面的一次强制渲染；
				// 播放时的唤醒次数另在 perf_test 及停帧测试中测量。
				tt := ui.NewTesterWith(a.view, 1750, 1160, ui.TesterOptions{Dark: true})
				a.pl.Seek(pos)
				settled(tt)
				b.StartTimer()
				for frame := range 120 {
					pos = time.Minute + time.Duration(frame)*16*time.Millisecond
					a.pl.Seek(pos)
					start := time.Now()
					tt.Frame()
					steady = append(steady, time.Since(start))
				}
				for frame := range 12 {
					pos = 63*time.Second + time.Duration(frame)*50*time.Millisecond
					a.pl.Seek(pos)
					start := time.Now()
					tt.Frame()
					change = append(change, time.Since(start))
				}
				start := time.Now()
				a.pl.Next()
				nextCall = append(nextCall, time.Since(start))
				start = time.Now()
				tt.Frame()
				switched = append(switched, time.Since(start))
				a.pl.SetLyrics(lyrics.FromSource(probeLyrics("Evening Wind", 80)))
				start = time.Now()
				tt.Frame()
				lyricFrame = append(lyricFrame, time.Since(start))
			}
			slices.Sort(steady)
			slices.Sort(change)
			slices.Sort(nextCall)
			slices.Sort(switched)
			slices.Sort(lyricFrame)
			b.ReportMetric(float64(steady[len(steady)*95/100])/1e6, "ms/steadyP95")
			b.ReportMetric(float64(steady[len(steady)*99/100])/1e6, "ms/steadyP99")
			b.ReportMetric(float64(change[len(change)*95/100])/1e6, "ms/changeP95")
			b.ReportMetric(float64(change[len(change)*99/100])/1e6, "ms/changeP99")
			b.ReportMetric(float64(nextCall[len(nextCall)*95/100])/1e6, "ms/nextP95")
			b.ReportMetric(float64(switched[len(switched)*95/100])/1e6, "ms/firstFrameP95")
			b.ReportMetric(float64(lyricFrame[len(lyricFrame)*95/100])/1e6, "ms/lyricFrameP95")
		})
	}
}

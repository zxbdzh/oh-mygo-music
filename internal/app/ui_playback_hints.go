package app

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// 共用的紧凑行只读歌曲摘要，不创建可播放控件，也不发起取流。
func (a *app) hintTrack(tr *music.Track, compact bool) {
	ui.Row().Style(s.Align(s.Center), s.Gap(9)).Children(func() {
		size := float32(34)
		if compact {
			size = 28
		}
		a.cover(tr.Album.ImageURL, 80, size, 6).Style(s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(tr.Name).Style(s.FontSize(13), s.FontWeight(500), s.SingleLine(true))
			if by := tr.ArtistNames(); !compact && by != "" {
				ui.Text(by).Style(s.FontSize(11), s.TextColor(darkPalette.muted), s.SingleLine(true))
			}
		})
		if tr.Duration > 0 {
			ui.Text(clock(tr.Length())).Style(s.FontSize(11), s.TextColor(darkPalette.muted), s.FontFeatures("tnum"), s.NoShrink(true))
		}
	})
}

func (a *app) queueHint(button ui.Element, title string) {
	hoverTip(a, button, title, func(panel ui.Element) {
		a.revealHint(panel, title, func(panel ui.Element) {
			if a.pl.Current() == nil {
				return
			}
			a.previewPanel(panel)
			if tr, _ := a.pl.SkipPreview(false); tr != nil {
				a.musicTint(panel, tr.Album.ImageURL)
			}
			panel.Style(s.Width(278), s.Y(-14))
			ui.Dynamic(func() {
				a.ps.queueRev.Get()
				order, at := a.pl.PlayOrder()
				queue := a.pl.Queue()
				if at < 0 || at >= len(order) {
					ui.Text(title)
					return
				}
				ui.Row().Style(s.Align(s.Center)).Children(func() {
					ui.Text(title).Style(s.FontSize(13), s.FontWeight(600))
					ui.Spacer()
					ui.Textf("%d / %d", at+1, len(order)).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(darkPalette.muted))
				})
				// 对齐打开后的待播清单，不把循环回到的首曲或尚未返回的电台补歌算成新条目。
				if at+1 == len(order) {
					ui.Text(T("End of queue")).Style(s.FontSize(12), s.TextColor(darkPalette.muted))
				}
				limit := 3
				if a.settings.HintDensity == "rich" {
					limit = 5
				}
				for _, index := range order[at+1 : min(at+1+limit, len(order))] {
					a.hintTrack(&queue[index], false)
				}
			})
		})
	})
}

func (a *app) lyricsHint(button ui.Element, tr *music.Track) {
	hoverTip(a, button, T("Lyrics"), func(panel ui.Element) {
		a.revealHint(panel, T("Lyrics"), func(panel ui.Element) {
			a.previewPanel(panel)
			a.musicTint(panel, tr.Album.ImageURL)
			panel.Style(s.MaxWidth(320), s.Y(-14), s.Gap(5))
			tick := ui.NewSignal(0)
			ui.Dynamic(func() {
				tick.Get()
				a.ps.lyricsRev.Get()
				a.ps.seekRev.Get()
				a.settingsRev.Get()
				lines, loaded := a.pl.Lyrics()
				lines = a.displayedLyrics(tr, lines)
				if len(lines) == 0 {
					msg := T("Loading lyrics…")
					if loaded || a.pl.LyricsFailed() || a.pl.LyricsUnsupported() {
						msg = a.emptyLyricsLabel(tr)
					}
					ui.Text(msg).Style(s.FontSize(13))
					return
				}
				pos := a.lyricPosition()
				i := lyrics.Index(lines, pos)
				current := previewLyric(lines, pos)
				prev := i - 1
				if current == "" {
					prev = i
				}
				for ; prev >= 0; prev-- {
					if line := lines[prev]; strings.TrimSpace(line.Text) != "" && !lyrics.IsCredit(line.Text) {
						hintLine(clock(line.At) + "  ·  " + line.Text)
						break
					}
				}
				// 只在长间奏期间按秒刷新，普通歌词仍只在换句时更新。
				if i+1 < len(lines) {
					next := lines[i+1].At
					if i >= 0 && next-lines[i].End > 4*time.Second {
						if pos < lines[i].End+time.Second {
							next = lines[i].End + time.Second
						} else {
							left := (next - pos + time.Second - 1) / time.Second
							ui.Text(Tf("Interlude %s · Next line in %ds", clock(next-lines[i].End), int(left))).Style(s.FontSize(14), s.FontFeatures("tnum"))
							next -= (left - 1) * time.Second
						}
					}
					if a.ps.playing.Get() {
						scheduleIn(tick, time.Duration(float64(next-pos)/max(0.5, a.pl.Speed()))+20*time.Millisecond)
					}
				}
				if current != "" {
					ui.Text(current).Style(s.FontSize(15), s.FontWeight(600), s.MaxLines(3))
					if translation := lines[i].Translation; translation != "" && translation != current {
						ui.Text(translation).Style(s.FontSize(13), s.TextColor(darkPalette.muted), s.MaxLines(2))
					}
				}
				for _, line := range lines[i+1:] {
					if strings.TrimSpace(line.Text) != "" && !lyrics.IsCredit(line.Text) {
						ui.Text(Tf("%s · %s", T("Next line"), line.Text)).Style(s.FontSize(12), s.TextColor(darkPalette.muted), s.MaxLines(2))
						return
					}
				}
				if current == "" {
					ui.Text(T("Lyrics")).Style(s.FontSize(13))
				}
			})
		})
	})
}

func (a *app) qualityHint(button ui.Element, tr *music.Track, stream *music.Stream, lift float32) {
	title := Tf("Actual quality: %s", a.streamQualityText(stream))
	hoverTip(a, button, title, func(panel ui.Element) {
		a.previewPanel(panel)
		panel.Style(s.Width(220), s.Y(-lift), s.Gap(6))
		ui.Text(title).Style(s.FontSize(14), s.FontWeight(600), s.MaxLines(2))
		row := func(label, value string) {
			if value == "" {
				value = "—"
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(10), s.FontSize(12)).Children(func() {
				ui.Text(label).Style(s.NoShrink(true), s.TextColor(darkPalette.muted))
				ui.Text(value).Style(s.Grow(1), s.MinWidth(0), s.TextAlign(s.End), s.SingleLine(true), s.FontFeatures("tnum"))
			})
		}
		format, hz := a.pl.AudioFormat()
		if typ := strings.ToLower(stream.Type); format == "" && player.IsSongType(typ) {
			format = strings.ToUpper(typ)
		}
		if hz <= 0 {
			hz = stream.SampleRate
		}
		var rate, bitrate string
		if hz > 0 {
			rate = fmt.Sprintf("%g kHz", float64(hz)/1000)
		}
		// 音源有的给 bit/s，有的给 kbit/s。仅有文件大小时标注为估算均值。
		if bits := stream.BitRate; bits > 0 {
			if bits >= 10000 {
				bits = (bits + 500) / 1000
			}
			bitrate = fmt.Sprintf("%d kbps", bits)
		} else if seconds := a.pl.Duration().Seconds(); seconds > 0 && stream.Size > 0 {
			bitrate = fmt.Sprintf("≈ %.0f kbps", float64(stream.Size)*8/seconds/1000)
		}
		row(T("Source"), a.actualPlaybackSourceName(tr, stream, a.pl.Feedback()))
		row(T("Audio format"), format)
		row(T("Bitrate"), bitrate)
		row(T("Sample rate"), rate)
	})
}

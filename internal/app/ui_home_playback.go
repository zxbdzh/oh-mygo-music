package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 续播卡排在三张大卡的第一张：正在播放或上次听到的歌，及其播放控制和下一首入口。
func (a *app) homeResume(tr *music.Track, cw, ch float32) {
	card := a.homeCard(cw, ch, tr.Album.ImageURL, func(ink, dim, fill s.Color) {
		ui.Column().Style(s.Position(s.Absolute), s.Top(12), s.Left(14), s.Right(14), s.Bottom(12), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Height(24), s.Gap(5), s.Align(s.Center)).Children(func() {
				ui.Icon(iconWaveform).Style(s.Width(14), s.Height(14), s.TextColor(dim))
				ui.Text(func() string {
					if a.ps.playing.Get() {
						return T("Now Playing")
					}
					return T("Continue Listening")
				}).Style(s.FontSize(12.5), s.TextColor(dim), s.NoShrink(true))
				a.queueSourceLink(dim)
			})
			ui.ButtonBase().Label(T("Open Now Playing")+" · "+tr.Name).Style(s.Grow(1), s.Direction(s.Vertical), s.Justify(s.End), s.Gap(3), s.MinWidth(0)).OnClick(func() { a.nowPlaying.Set(true) }).Children(func() {
				ui.Text(tr.Name).Tooltip(tr.Name).Style(s.FontSize(20), s.FontWeight(700), s.TextColor(ink), s.SingleLine(true), s.LineHeight(1.15))
				a.artistLinks(tr, dim, ink, true).Style(s.FontSize(13), s.SingleLine(true))
			})
			ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				ui.DynamicOn(a.ps.playing.Get, func(playing bool) {
					icon, text := iconPlay, T("Resume")
					if playing {
						icon, text = iconPause, T("Pause")
					}
					b := pillButton(icon, text, ink, fill).Label(text).Style(s.Height(30), s.Padding(0, 10)).OnClick(a.pl.TogglePlay)
					if cw >= 340 {
						b.Children(func() {
							ui.Text(func() string { return clock(a.ps.pos.Get()) }).Style(s.FontSize(12), s.FontFeatures("tnum"))
						})
					}
				})
				open := func(icon *ui.SVG, label string, pane int) {
					iconButton(icon, 16, dim, label).Style(s.Width(28), s.Height(28)).OnClick(func() { a.choosePane(pane); a.nowPlaying.Set(true) })
				}
				if tr.ShowID == "" || a.trackLib(tr).can("lyrics") {
					open(iconMic, T("Lyrics"), paneLyrics)
				}
				// 窄卡只留歌词入口，给下一首留出位置。
				if tr.ShowID == "" && cw >= 380 {
					open(iconWaveform, T("Stage"), paneStage)
				}
				a.homeNext(dim)
			})
		})
	})
	card.Key("resume")
}

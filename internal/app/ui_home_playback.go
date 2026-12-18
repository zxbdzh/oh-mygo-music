package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 续播卡排在最近播放一行的第一张：正在播放或上次听到的歌，及其播放控制和下一首入口。
func (a *app) homeResume(tr *music.Track, cw float32) {
	p := a.pal
	hovered := ui.NewSignal(false)
	card := a.homeCard(cw, hovered, func() {
		cover := a.cover(tr.Album.ImageURL, 200, heroCover, 10)
		cover.Style(s.NoShrink(true))
		cover.Style(coverZoom(hovered)...)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.DynamicOn(a.ps.playing.Get, func(playing bool) {
				label := T("Continue Listening")
				if playing {
					label = T("Now Playing")
				}
				ui.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
					ui.Icon(iconWaveform).Style(s.Width(13), s.Height(13), s.TextColor(p.muted))
					ui.Text(label).Style(s.FontSize(12.5), s.TextColor(p.muted), s.SingleLine(true))

					// 文字栏够宽时在右上角给出队列来源，窄卡只留状态。
					if cw-32-heroCover-14 >= 220 {
						ui.Box().Style(s.Grow(1))
						a.queueSourceLink(p.muted)
					}
				})
			})
			ui.ButtonBase().Label(T("Open Now Playing")+" · "+tr.Name).Style(s.MinWidth(0), s.Direction(s.Vertical), s.Gap(3)).OnClick(func() { a.nowPlaying.Set(true) }).Children(func() {
				ui.Text(tr.Name).Tooltip(tr.Name).Style(s.FontSize(17), s.FontWeight(600), s.SingleLine(true))
				a.artistLinks(tr, p.muted, p.text, true).Style(s.FontSize(13), s.SingleLine(true))
			})
			ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				ui.DynamicOn(a.ps.playing.Get, func(playing bool) {
					icon, text := iconPlay, T("Resume")
					if playing {
						icon, text = iconPause, T("Pause")
					}
					pillButton(icon, text, p.text, p.bg).Label(text).Style(s.Height(30), s.Padding(0, 10)).OnClick(a.pl.TogglePlay)
				})
				if tr.ShowID == "" || a.trackLib(tr).can("lyrics") {
					iconButton(iconMic, 16, p.muted, T("Lyrics")).Style(s.Width(28), s.Height(28)).OnClick(func() { a.choosePane(paneLyrics); a.nowPlaying.Set(true) })
				}
				// 文字栏窄时先让位给下一首，律动入口只在宽卡上出现。
				if tr.ShowID == "" && cw-32-heroCover-14 >= 250 {
					iconButton(iconWaveform, 16, p.muted, T("Stage")).Style(s.Width(28), s.Height(28)).OnClick(func() { a.choosePane(paneStage); a.nowPlaying.Set(true) })
				}
				// 文字栏够宽才放下一首，否则留给播放和歌词。
				if cw-32-heroCover-14 >= 220 {
					a.homeNext(p.muted)
				}
			})
		})
	})
	card.Key("resume").ContextMenu(a.songItems(tr, ""))
}

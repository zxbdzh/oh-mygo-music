package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 网页要保持挂载才能首绘。交接前由原生舞台接住画面和点击，播控仍在它上面。
func (a *app) nativeStage(tr *music.Track, accent style.Color) {
	stage := ui.Column().Key("native-stage").Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0))
	if a.stageWeb.open && !a.stageWeb.presented {
		// 跟最终舞台用同一套明暗与封面色。底色不能随切页动画变透明，否则会露出未完成的网页。
		key := stageWebKey{light: stageWebLight(a.stageStyleFor(tr), ui.Current().Theme().Dark), art: a.npArt}
		entry := a.songStagePalette(a.stageSong(tr))
		if entry.Cover || !entry.hasColors() {
			entry = songStagePalette{}
		}
		ink, _ := stageThemeInk(key, entry)
		a.stagePalette.ink = ink
		accent = ink.accent
		stage.Style(style.Background(ink.bg)).Label(T("Preparing lyric stage…"))
	} else {
		a.npMotion.apply(stage)
	}
	stage.Children(func() { a.stage(tr, accent) })
}

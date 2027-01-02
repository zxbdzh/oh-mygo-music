package app

import (
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// dossierLyricCredits 只从歌词头部明确写出的署名里取名字：没有资料返回 nil，
// 不给署名猜歌手 ID，也不写任何全局或源数据。解析在 internal/lyrics 里。
func dossierLyricCredits(l *music.Lyrics) *music.WorkCredits {
	return lyrics.HeaderCredits(l)
}

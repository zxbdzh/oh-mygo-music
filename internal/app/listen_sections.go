package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 听歌报告的区块标题和统计标签由音源返回，是数据契约，不随界面语言变化；
// 界面上的同名标题另用 T 翻译。本文件的中文字符串因此豁免 i18n 的中文扫描。

// 0.6.12 用标题而非类型标识分区。只认本页的契约，陌生内容交回 browse，不将它当空数据吞掉。
type listenSections struct {
	total, week, month, years, recap, today, rank *music.Section
}

func listenSectionsOf(page *music.Browse) (s listenSections, ok bool) {
	for i := range page.Sections {
		sec := &page.Sections[i]
		var dest **music.Section
		switch sec.Title {
		case "总收听":
			dest = &s.total
		case "本周分布":
			dest = &s.week
		case "本月分布":
			dest = &s.month
		case "年度足迹":
			dest = &s.years
		case "今日收听":
			dest = &s.today
		case "本月排行":
			dest = &s.rank
		default:
			if sec.Title != "最近报告" && !strings.HasPrefix(sec.Title, "最近报告 · ") {
				return s, false
			}
			dest = &s.recap
		}
		if *dest != nil || len(sec.Links)+len(sec.Filters)+len(sec.Albums)+len(sec.Artists)+len(sec.Shows)+len(sec.Stations)+len(sec.Playlists) != 0 || sec.MorePage != "" || sec.Input != nil || sec.Pager {
			return s, false
		}
		if len(sec.Tracks) > 0 && dest != &s.today && dest != &s.rank ||
			len(sec.Bars) > 0 && dest != &s.years && dest != &s.recap && dest != &s.week && dest != &s.month ||
			len(sec.Stats) > 0 && dest != &s.total && dest != &s.recap {
			return s, false
		}
		*dest = sec
	}
	return s, s.total != nil && len(s.total.Stats) > 0 && s.total.Stats[0].Label == "累计"
}

// isFavoriteStat 判断周报的统计项是否属于歌曲、歌手、风格这些偏好数据。
func isFavoriteStat(label string) bool {
	return strings.Contains(label, "歌曲") || strings.Contains(label, "歌手") || strings.Contains(label, "风格") || strings.Contains(label, "最爱")
}

// favoriteStatIcon 按偏好数据的标签选图标，其余用图表。
func favoriteStatIcon(label string) *ui.SVG {
	switch {
	case strings.Contains(label, "歌手"):
		return iconUser
	case strings.Contains(label, "歌曲"):
		return iconNote
	case strings.Contains(label, "风格"):
		return iconRadio
	}
	return iconCharts
}

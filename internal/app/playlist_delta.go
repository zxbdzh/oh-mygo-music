package app

import (
	"slices"

	"mygo-music/internal/music"
)

// 音源只给总数和分页，没有可靠的变更版本。仅当数量增量全部由新 ID 解释、
// 新旧歌曲顺序一致才拼接缓存；有重排、重复或缺口就继续正常翻页。
func mergePlaylistGrowth(old, prefix []music.Track, total int) []music.Track {
	delta := total - len(old)
	if delta <= 0 || len(prefix) >= total || len(prefix) < delta+min(2, len(old)) || len(old) == 0 {
		return nil
	}
	known := make(map[string]bool, len(old)+delta)
	for _, tr := range old {
		if tr.ID == "" || known[tr.ID] {
			return nil
		}
		known[tr.ID] = true
	}
	matched := 0
	for _, tr := range prefix {
		if tr.ID == "" {
			return nil
		}
		if !known[tr.ID] {
			known[tr.ID] = true
			continue
		}
		if matched >= len(old) || tr.ID != old[matched].ID {
			return nil
		}
		matched++
	}
	if len(prefix)-matched != delta {
		return nil
	}
	return slices.Concat(prefix, old[matched:])
}

// 有些歌单把新增曲目放在末尾。首屏完全一致时，从旧末尾前取一小段重叠区核实，
// 不能验证就回到正常分页；只有新尾页明确结束才允许拼接。
func playlistTailGrowth(pager music.PlaylistPager, pid string, old, head []music.Track, total int) []music.Track {
	if len(head) < 2 || len(head) >= len(old) || total <= len(old) || total-len(old) >= len(head) {
		return nil
	}
	for i, tr := range head {
		if old[i].ID != tr.ID {
			return nil
		}
	}
	start := len(old) - min(3, len(head)-(total-len(old)))
	if start <= len(head) {
		return nil
	}
	page, err := answered(pager.PlaylistTracks(pid, start))
	if err != nil || page.More || start+len(page.Tracks) != total || page.Total > 0 && page.Total != total {
		return nil
	}
	for i, tr := range old[start:] {
		if page.Tracks[i].ID != tr.ID {
			return nil
		}
	}
	merged := slices.Concat(head, old[len(head):start], page.Tracks)
	seen := make(map[string]bool, total)
	for _, tr := range merged {
		if tr.ID == "" || seen[tr.ID] {
			return nil
		}
		seen[tr.ID] = true
	}
	return merged
}

package app

import "mygo-music/internal/music"

// 歌单写入不能混入其他来源、播客或同一首歌的重复条目。
func atlasTracks(source string, tracks []music.Track) []music.Track {
	seen := map[string]bool{}
	var out []music.Track
	for _, tr := range tracks {
		if tr.ID == "" || tr.ShowID != "" || tr.Unavailable || tr.Source != "" && tr.Source != source || seen[tr.ID] {
			continue
		}
		seen[tr.ID] = true
		tr.Source = source
		out = append(out, tr)
	}
	return out
}

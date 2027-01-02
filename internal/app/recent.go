package app

import (
	"time"

	"mygo-music/internal/music"
)

const recentLimit = 100

// 两个音源的同号歌曲可能是不同录音，当前会话新听的歌排在磁盘记录之前。
func mergeRecent(groups ...[]music.Track) []music.Track {
	seen := make(map[trackKey]bool)
	var recent []music.Track
	for _, tracks := range groups {
		for _, tr := range tracks {
			key := trackKey{tr.Source, tr.ID}
			if tr.ID == "" || seen[key] || tr.Unavailable {
				continue
			}
			seen[key] = true
			recent = append(recent, tr)
			if len(recent) == recentLimit {
				return recent
			}
		}
	}
	return recent
}

// 时间只保留到最近播放列表的上限。启动读盘晚于点歌完成时，优先用本次会话的记录。
func (a *app) setRecent(tracks []music.Track, dates map[trackKey]time.Time) {
	at := make(map[trackKey]time.Time, len(tracks))
	for _, tr := range tracks {
		key := trackKey{tr.Source, tr.ID}
		at[key] = a.recentAt[key]
		if dates[key].After(at[key]) {
			at[key] = dates[key]
		}
	}
	a.recentTracks, a.recentAt = tracks, at
}

// 按本地自然日分组。平台只给歌曲、没给时间的条目仍在「全部」中。
func recentDay(at, now time.Time) int {
	if at.IsZero() {
		return 0
	}
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	switch {
	case !at.Before(today):
		return 1
	case !at.Before(today.AddDate(0, 0, -1)):
		return 2
	default:
		return 3
	}
}

func (a *app) loadListeningHistory() {
	generation := a.recentGeneration
	writes := a.listenWrites
	go func() {
		events, _ := readPlayStats()
		totals := make(map[trackKey]listenTotal)
		for _, ev := range events {
			countListen(totals, ev)
		}
		var tracks []music.Track
		dates := make(map[trackKey]time.Time)
		for i := len(events) - 1; i >= 0 && len(tracks) < recentLimit; i-- {
			e := events[i]
			key := trackKey{e.Source, e.TrackID}
			if _, ok := dates[key]; ok || e.Source == "" || e.TrackID == "" {
				continue
			}
			dates[key] = e.At
			tr := music.Track{Source: e.Source, ID: e.TrackID, Name: e.Title, Duration: e.Duration,
				Album: music.Album{ID: e.AlbumID, Name: e.Album, ImageURL: e.Cover}}
			for j, name := range e.Artists {
				artist := music.Artist{Name: name}
				if j < len(e.ArtistIDs) {
					artist.ID = e.ArtistIDs[j]
				}
				tr.Artists = append(tr.Artists, artist)
			}
			tracks = append(tracks, tr)
		}
		if len(tracks) == 0 {
			return
		}
		a.post(func() {
			if generation != a.recentGeneration {
				return // 清除记录期间完成的读取不能把旧记录放回来。
			}
			// 刚好跨过一次结算时重新取一致的快照，不能双算或覆盖刚听完的一首。
			if writes != a.listenWrites {
				a.loadListeningHistory()
				return
			}
			a.listenTotals = totals
			a.setRecent(mergeRecent(a.recentTracks, tracks), dates)
			if a.route.page == pageHome || a.route.page == pageRecent || a.route.page == pageSongDossier {
				bump(a.pageRev)
			}
		})
	}()
}

func (a *app) listeningHistory() []music.Track {
	return a.historyFor(a.library)
}

func (a *app) historyFor(lib *library) []music.Track {
	var available []music.Track
	for _, tr := range a.recentTracks {
		if tr.Source == lib.id {
			available = append(available, tr)
		}
	}
	// 插件返回的最近播放可以省略来源，入队前补齐，不能跟着浏览音源变化。
	for _, tr := range lib.recent {
		if tr.Source == "" {
			tr.Source = lib.id
		}
		if tr.Source == lib.id {
			available = append(available, tr)
		}
	}
	return mergeRecent(available)
}

package app

import (
	"slices"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 先收齐可取得的曲目再一次追加。途中失败不改变队列，重试也不会重复加入前几页。
func (a *app) queuePlaylist(lib *library, id string) {
	if lib.queuingPl[id] {
		return
	}
	lib.queuingPl[id] = true
	epoch := lib.pageEpoch
	pager, paged := lib.src.(music.PlaylistPager)
	paged = paged && lib.can("playlistTracks")
	finish := func(tracks []music.Track, err error) {
		if !a.libraryCurrent(lib, epoch) {
			return
		}
		delete(lib.queuingPl, id)
		if err != nil {
			a.say(a.problem(lib, err, T("Couldn't load this playlist"), "Playlist"))
			return
		}
		tracks = playable(tracks)
		if len(tracks) == 0 {
			a.say(T("No playable songs in this playlist"))
			return
		}
		for i := range tracks {
			if tracks[i].Source == "" {
				tracks[i].Source = lib.id
			}
		}
		a.pl.EnqueueAll(tracks)
		a.say(Tf("Added %s to queue", i18n.Songs(len(tracks))))
	}
	if lib.neteaseLikedPlaylist(id) && lib.likedComplete() {
		finish(slices.Clone(lib.likedList), nil)
		return
	}
	pl := lib.playlists[id]
	if pl != nil && (!paged || pl.TrackCount <= len(pl.Tracks)) {
		finish(pl.Tracks, nil)
		return
	}
	// 独立快照：后台翻页时，详情页可能也在续查、编辑或刷新同一歌单。
	if pl != nil {
		pl = &music.Playlist{TrackCount: pl.TrackCount, Tracks: slices.Clone(pl.Tracks)}
	}
	a.say(T("Adding playlist to queue…"))
	go func() {
		var err error
		if pl == nil {
			pl, err = answered(lib.src.Playlist(id))
		}
		var tracks []music.Track
		if err == nil {
			tracks = pl.Tracks
			if paged && len(tracks) < pl.TrackCount {
				tracks, err = remainingPlaylist(pager, id, lib.id, tracks, pl.TrackCount)
			}
		}
		a.post(func() { finish(tracks, err) })
	}()
}

func remainingPlaylist(pager music.PlaylistPager, id, source string, tracks []music.Track, total int) ([]music.Track, error) {
	// 个别来源的相邻页会重叠。用原始返回数推进偏移，不用去重后的队列长度。
	key := func(tr music.Track) trackKey {
		if tr.Source == "" {
			tr.Source = source
		}
		return trackKey{tr.Source, tr.ID}
	}
	seen := make(map[trackKey]bool, len(tracks))
	for _, tr := range tracks {
		seen[key(tr)] = true
	}
	for offset := len(tracks); offset < total; {
		page, err := answered(pager.PlaylistTracks(id, offset))
		if err != nil {
			return nil, err
		}
		// 重叠页仍能按返回条数前进。声称有下一页却不返回曲目时，不能把半张歌单入队。
		if page.More && len(page.Tracks) == 0 {
			return nil, errNoAnswer
		}
		for _, tr := range page.Tracks {
			if !seen[key(tr)] {
				seen[key(tr)] = true
				tracks = append(tracks, tr)
			}
		}
		if !page.More {
			break
		}
		offset += len(page.Tracks)
	}
	return tracks, nil
}

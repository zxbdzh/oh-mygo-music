package app

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"mygo-music/internal/music"
)

type orderTestSource struct {
	*fakeSource
	read func(string, []string, bool) (*music.PlaylistOrder, error)
}

func (s *orderTestSource) PlaylistOrder(pid string, known []string, liked bool) (*music.PlaylistOrder, error) {
	return s.read(pid, known, liked)
}

func orderTestApp() (*app, *orderTestSource, chan func()) {
	a := editTestApp()
	s := &orderTestSource{fakeSource: fake(a)}
	s.info.ID, a.id, a.route.src = "netease", "netease", "netease"
	a.src = s
	a.mineLoaded = true
	a.mine[0].TrackCount, a.mine[0].OrderRevision = 2, "r1"
	a.mine = append(a.mine, music.Playlist{ID: "fixed", Mine: true, Fixed: true, TrackCount: 2, OrderRevision: "r1"})
	return a, s, posts(a)
}

// 同数量重排不应只看首数。只按云端给的序列排列，主页、弹窗和详情共用结果。
func TestCloudOrderPlaylist(t *testing.T) {
	a, src, ch := orderTestApp()
	a.indexPlaylistDetail(a.library, a.playlists["10"])
	a.locations.opened["10"] = true
	var reads int
	src.read = func(pid string, known []string, liked bool) (*music.PlaylistOrder, error) {
		reads++
		if liked || pid != "10" || !slices.Equal(known, []string{"1", "2"}) {
			t.Errorf("wrong playlist input: %q %v %v", pid, known, liked)
		}
		return &music.PlaylistOrder{IDs: []string{"2", "1"}}, nil
	}
	a.mine[0].OrderRevision = "r2"
	a.syncPlaylistIndex(a.library)
	until(t, ch, func() bool { return !a.locations.busy })
	if got := deltaIDs(a.playlists["10"].Tracks); got != "21" || reads != 1 {
		t.Fatalf("unchanged count left stale order %s, calls=%d", got, reads)
	}
	a.syncPlaylistIndex(a.library)
	if a.locations.busy {
		t.Fatal("same version repeated the order request")
	}
	src.read = func(string, []string, bool) (*music.PlaylistOrder, error) {
		return &music.PlaylistOrder{IDs: []string{"3", "2"}, Tracks: deltaSongs("3")}, nil
	}
	a.mine[0].OrderRevision = "r3"
	a.syncPlaylistIndex(a.library)
	until(t, ch, func() bool { return !a.locations.busy })
	if deltaIDs(a.playlists["10"].Tracks) != "32" || a.membership("10").IDs["1"] || !a.membership("10").IDs["3"] {
		t.Fatal("same-size replacement did not reach membership and detail")
	}
}

// 添加成功后使用云端插入位置，不把本机临时追加的末位当成永久顺序。
func TestCloudOrderAfterAdd(t *testing.T) {
	a, src, ch := orderTestApp()
	a.indexPlaylistDetail(a.library, a.playlists["10"])
	src.addTo = func(string, []string) error { return nil }
	src.read = func(pid string, known []string, liked bool) (*music.PlaylistOrder, error) {
		return &music.PlaylistOrder{IDs: []string{"1", "3", "2"}}, nil
	}
	tr := song("3", "new")
	a.addToThen(a.library, "10", &tr, nil)
	runPost(t, ch) // 添加成功，等待只读的排序请求。
	until(t, ch, func() bool { return !a.locations.busy })
	if deltaIDs(a.membership("10").Tracks) != "132" || !playlistHasTracks(a.library, a.mine[0], []music.Track{tr}) {
		t.Fatal("confirmed add did not follow cloud order")
	}
	if a.playlistCount(&music.Playlist{ID: "10", TrackCount: 2}) != 3 || playlistPickChoices(a.library, "")[0].TrackCount != 3 {
		t.Fatal("home or picker kept the stale count")
	}
}

// 旧喜欢缓存首次进入按固定歌单重排，随后不重复拉取；点红心后保留云端的中间位置。
func TestCloudOrderLiked(t *testing.T) {
	a, src, ch := orderTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.likedList = deltaSongs("123")
	a.likedPaged = paged{loaded: true, total: 3}
	a.likedCache.ready, a.likedCache.fixed = true, a.fixedCounts()
	a.syncLikedPage(a.library, a.likedList, nil)
	var calls int
	src.read = func(pid string, known []string, liked bool) (*music.PlaylistOrder, error) {
		calls++
		if pid != "fixed" || !liked || len(known) != calls+2 {
			t.Errorf("wrong input for cloud order: %s %v", pid, known)
		}
		if calls == 1 {
			return &music.PlaylistOrder{IDs: []string{"3", "2", "1"}}, nil
		}
		return &music.PlaylistOrder{IDs: []string{"3", "4", "2", "1"}}, nil
	}
	a.checkLikedCounts(a.library)
	a.open(route{page: pagePlaylist, id: "fixed"})
	until(t, ch, func() bool { return !a.likedFresh && !a.likedPaged.loading })
	if deltaIDs(a.likedList) != "321" || a.playlistCount(&a.mine[2]) != 3 {
		t.Fatal("liked list disagrees with its cloud order or home count")
	}
	a.toggleLike(&music.Track{ID: "4", Name: "New"})
	until(t, ch, func() bool { return len(a.likeWrites) == 0 && !a.likedFresh })
	<-a.playlistWriting
	if deltaIDs(a.likedList) != "3421" || a.playlistCount(&a.mine[2]) != 4 || calls != 2 {
		t.Fatal("local head insertion overrode cloud order")
	}
	b, _, ch := orderTestApp()
	b.settings.path = a.settings.path
	b.restoreLikedCache(b.library)
	runPost(t, ch)
	b.open(route{page: pagePlaylist, id: "fixed"})
	if b.likedFresh || b.likedPaged.loading || deltaIDs(b.likedList) != "3421" {
		t.Fatal("restart lost order or requested an unchanged version")
	}
}

// 旧缓存无版本时第一次打开即纠正本地末尾追加；写入回执还没同步到云端时，拒绝回滚。
func TestCloudOrderUpgradeAndDelayedWrite(t *testing.T) {
	a, src, ch := orderTestApp()
	a.indexPlaylistDetail(a.library, a.playlists["10"])
	a.membership("10").Order = ""
	src.read = func(string, []string, bool) (*music.PlaylistOrder, error) {
		return &music.PlaylistOrder{IDs: []string{"2", "1"}}, nil
	}
	a.loadPlaylist(a.library, "10", false)
	until(t, ch, func() bool { return !a.locations.busy })
	if deltaIDs(a.playlists["10"].Tracks) != "21" {
		t.Fatal("legacy order survived opening")
	}
	a.confirmPlaylistMembers(a.library, "10", map[string]bool{"3": true}, true, song("3", "New"))
	a.finishPlaylistEdit(a.library, "10", true)
	until(t, ch, func() bool { return !a.locations.busy })
	if a.locations.err == nil || !a.membership("10").IDs["3"] {
		t.Fatal("late cloud order removed a confirmed addition")
	}
	src.read = func(string, []string, bool) (*music.PlaylistOrder, error) {
		return &music.PlaylistOrder{IDs: []string{"3", "2", "1"}}, nil
	}
	a.checkPlaylistIndex(a.library, false)
	until(t, ch, func() bool { return !a.locations.busy })
	if deltaIDs(a.playlists["10"].Tracks) != "321" || len(a.membership("10").Edits) != 0 {
		t.Fatal("cloud order did not replace the temporary local position")
	}
}

// 不完整、重复和暂时不可用的有序列表不能替换旧数据。
func TestCloudOrderRejectsBadReply(t *testing.T) {
	a, src, ch := orderTestApp()
	a.indexPlaylistDetail(a.library, a.playlists["10"])
	a.locations.opened["10"] = true
	for _, ids := range [][]string{nil, {"1", "1"}, {"1", "missing"}} {
		src.read = func(string, []string, bool) (*music.PlaylistOrder, error) {
			if ids == nil {
				return nil, errors.New("failed")
			}
			return &music.PlaylistOrder{IDs: ids}, nil
		}
		a.locations.refresh["10"] = true
		a.checkPlaylistIndex(a.library, false)
		until(t, ch, func() bool { return !a.locations.busy })
		if a.locations.err == nil || deltaIDs(a.playlists["10"].Tracks) != "12" {
			t.Fatal("incomplete snapshot replaced the old order")
		}
	}
}

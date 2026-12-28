package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

func deltaSongs(ids string) []music.Track {
	var tracks []music.Track
	for _, id := range ids {
		tracks = append(tracks, song(string(id), "Song "+string(id)))
	}
	return tracks
}

func deltaIDs(tracks []music.Track) string {
	var ids string
	for _, tr := range tracks {
		ids += tr.ID
	}
	return ids
}

// 本机红心成功后，侧栏总数追上不再扫表；手机新增只取头部，减少和手动刷新核对全部。
func TestLikedDeltaRequests(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	a.mineLoaded = true
	a.mine = []music.Playlist{{ID: "liked", Fixed: true, Mine: true, TrackCount: 8}}
	remote := "abcdefgh"
	var offsets []int
	fake(a).liked = func(offset int) (*music.Page, error) {
		offsets = append(offsets, offset)
		end := min(offset+4, len(remote))
		return &music.Page{Tracks: deltaSongs(remote[offset:end]), Total: len(remote), More: end < len(remote)}, nil
	}
	a.open(route{page: pageLiked})
	check := func(want ...int) {
		t.Helper()
		until(t, ch, func() bool { return !a.likedPaged.loading && !a.likedFresh })
		if !slices.Equal(offsets, want) || deltaIDs(a.likedList) != remote || a.likedCache.scanErr != nil {
			t.Fatalf("offsets %v, want %v; got %s, want %s; %v", offsets, want, deltaIDs(a.likedList), remote, a.likedCache.scanErr)
		}
		offsets = nil
	}
	check(0, 4)
	changeCount := func() {
		a.mine[0].TrackCount = len(remote)
		a.checkLikedCounts(a.library)
	}
	for _, list := range []string{"xabcdefgh", "abcdefgh"} {
		remote = list
		a.toggleLike(&music.Track{ID: "x", Name: "X"})
		runPost(t, ch)
		changeCount()
		check()
	}
	remote = "yzabcdefgh"
	changeCount()
	check(0)
	remote = "yzabcdegh"
	changeCount()
	check(0, 4, 8)
	remote = "yzabXdegh"
	a.likedAt = time.Time{}
	a.freshenLiked(a.library)
	check(0, 4, 8)
}

// 自建和已收藏歌单首次进入都只查当前歌单，重启后复用完整顺序；自动增量不替代手动全查。
func TestPlaylistDeltaRequests(t *testing.T) {
	for _, saved := range []bool{false, true} {
		t.Run(fmt.Sprintf("saved=%v", saved), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			remote := "abcdefghijkl"
			var offsets []int
			start := func() (*app, chan func()) {
				a := editTestApp()
				a.settings.path = path
				a.mineLoaded = true
				pl := music.Playlist{ID: "target", Name: "Target", Mine: !saved, Saved: saved, TrackCount: len(remote)}
				if saved {
					a.saved = append(a.saved, pl)
				} else {
					a.mine = append(a.mine, pl)
				}
				fake(a).playlist = func(pid string) (*music.Playlist, error) {
					if pid != pl.ID {
						t.Errorf("scanned unrelated list %s", pid)
					}
					offsets = append(offsets, 0)
					return &music.Playlist{ID: pid, Name: pl.Name, Mine: pl.Mine, Saved: saved, TrackCount: len(remote), Tracks: deltaSongs(remote[:4])}, nil
				}
				fake(a).playlistTracks = func(pid string, offset int) (*music.Page, error) {
					offsets = append(offsets, offset)
					end := min(offset+4, len(remote))
					return &music.Page{Tracks: deltaSongs(remote[offset:end]), More: end < len(remote), Total: len(remote)}, nil
				}
				ch := posts(a)
				a.open(route{page: pagePlaylist, id: pl.ID})
				return a, ch
			}
			a, ch := start()
			check := func(want ...int) {
				t.Helper()
				until(t, ch, func() bool { return !a.loadingPl["target"] && !a.locations.loading && !a.locations.busy })
				if a.playlistWriting != nil {
					<-a.playlistWriting
				}
				pl := a.playlists["target"]
				if pl == nil || !slices.Equal(offsets, want) || deltaIDs(pl.Tracks) != remote || a.locations.err != nil {
					t.Fatalf("requests %v want %v; got %+v, want %s; %v", offsets, want, pl, remote, a.locations.err)
				}
				offsets = nil
			}
			check(0, 4, 8)
			a, ch = start()
			check()
			a.plAt["target"] = time.Time{}
			a.loadPlaylist(a.library, "target", false)
			check()
			change := func(list string) {
				remote = list
				a.playlistSummary("target").TrackCount = len(list)
				a.syncPlaylistIndex(a.library)
			}
			change("Xabcdefghijkl")
			check(0)
			change("XabcdefghijklY")
			check(0, 10)
			change("XabcdefgijklY")
			check(0, 4, 8, 12)
			remote = "XabcdefQijklY"
			tt := ui.NewTester(a.view, 1080, 760)
			settled(tt)
			if err := tt.Click(T("More")); err != nil {
				t.Fatal(err)
			}
			if err := chooseMenuItem(tt, T("Refresh")); err != nil {
				t.Fatal(err)
			}
			check(0, 4, 8, 12)
		})
	}
}

// 成功增删直接更新曲目与数量，重进详情不重新请求网络。
func TestPlaylistDeltaLocalEdits(t *testing.T) {
	a := editTestApp()
	ch := posts(a)
	var reads atomic.Int32
	fake(a).playlist = func(string) (*music.Playlist, error) { reads.Add(1); return nil, music.ErrUnavailable }
	fake(a).playlists = func() ([]music.Playlist, error) { reads.Add(1); return nil, music.ErrUnavailable }
	fake(a).addTo = func(string, []string) error { return nil }
	fake(a).removeFrom = func(string, []string) error { return nil }
	a.mine[0].TrackCount = 2
	a.indexPlaylistDetail(a.library, a.playlists["10"])
	tr := song("3", "Third")
	a.addToThen(a.library, "10", &tr, nil)
	runPost(t, ch)
	if a.mine[0].TrackCount != 3 || deltaIDs(a.playlists["10"].Tracks) != "123" {
		t.Fatal("lost confirmed add")
	}
	a.removeFrom(a.library, "10", &tr)
	runPost(t, ch)
	a.loadPlaylist(a.library, "10", false)
	if a.mine[0].TrackCount != 2 || deltaIDs(a.membership("10").Tracks) != "12" || a.locations.busy || a.freshPl["10"] || reads.Load() != 0 {
		t.Fatalf("local edits triggered %d remote reads", reads.Load())
	}
}

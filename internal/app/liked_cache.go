package app

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"mygo-music/internal/music"
	"mygo-music/internal/sharecard"
)

// 喜欢页要保留顺序和展示资料，不能只用普通歌单的 ID 集合。
type likedSnapshot struct {
	Tracks []music.Track
	More   bool
	Total  int
	Fixed  map[string]int
}

type likedCache struct {
	tried, reading, requested bool
	ready, stale              bool
	fixed                     map[string]int
	waiting                   []string
}

func (lib *library) likedComplete() bool {
	pg := lib.likedPaged
	return lib.likedCache.ready && !lib.likedCache.stale && pg.loaded && !pg.more && (pg.total == 0 || len(lib.likedList) >= pg.total)
}

// Fixed 不一定是喜欢列表，只把数量变化当作复查信号，不把固定歌单的内容视为喜欢。
func (lib *library) fixedCounts() map[string]int {
	if !lib.mineLoaded {
		return nil
	}
	counts := make(map[string]int)
	for _, pl := range lib.mine {
		if pl.Fixed {
			counts[pl.ID] = pl.TrackCount
		}
	}
	return counts
}

func (a *app) checkLikedCounts(lib *library) {
	c := &lib.likedCache
	if !c.ready || !lib.mineLoaded {
		return
	}
	counts := lib.fixedCounts()
	if c.fixed == nil {
		c.fixed = counts
		a.saveLikedCache(lib)
	} else if !maps.Equal(c.fixed, counts) {
		c.stale = true
		if a.library == lib && a.route.page == pageLiked {
			a.freshenLiked(lib)
		}
	}
}

// 不持久化带签名的临时地址、登录信息和本地路径；普通网页和封面仍可复用。
func likedPublicURL(raw string) string {
	if strings.ContainsAny(raw, "?#") {
		return ""
	}
	return sharecard.PageURL(raw)
}

func (a *app) saveLikedCache(lib *library) {
	dir := a.playlistIndexDir(lib)
	if dir == "" {
		return
	}
	if !lib.likedPaged.loaded {
		// 本机写入抢在冷启动读取之前时，旧文件不能在下次启动时恢复已取消的喜欢。
		if lib.likedCache.reading || !lib.likedCache.tried {
			a.writePlaylistCache(filepath.Join(dir, "liked.json"), func() ([]byte, error) { return []byte("null"), nil })
		}
		return
	}
	// 列表增删会换切片，翻页只在末尾追加。后台只复制本次长度以内的记录。
	snapshot := likedSnapshot{lib.likedList, lib.likedPaged.more, lib.likedPaged.total, lib.likedCache.fixed}
	a.writePlaylistCache(filepath.Join(dir, "liked.json"), func() ([]byte, error) {
		snapshot.Tracks = slices.Clone(snapshot.Tracks)
		if snapshot.Tracks == nil {
			snapshot.Tracks = []music.Track{}
		}
		for i := range snapshot.Tracks {
			tr := &snapshot.Tracks[i]
			tr.URL, tr.Album.ImageURL = likedPublicURL(tr.URL), likedPublicURL(tr.Album.ImageURL)
			tr.Artists, tr.Album.Artists = slices.Clone(tr.Artists), slices.Clone(tr.Album.Artists)
			for _, artists := range [][]music.Artist{tr.Artists, tr.Album.Artists} {
				for j := range artists {
					artists[j].ImageURL = likedPublicURL(artists[j].ImageURL)
				}
			}
		}
		return json.Marshal(snapshot)
	})
}

func (a *app) rememberLikedPage(lib *library, first bool) {
	if lib.listener() == "" {
		return
	}
	if first {
		lib.likedCache.ready, lib.likedCache.stale = true, false
		lib.likedCache.fixed = lib.fixedCounts()
	}
	a.saveLikedCache(lib)
}

// 登录后预读一次；页面和播放栏共用同一份本地结果。
func (a *app) restoreLikedCache(lib *library) {
	c := &lib.likedCache
	if c.tried || lib.likedPaged.loaded || !lib.can("liked") {
		return
	}
	dir := a.playlistIndexDir(lib)
	if dir == "" {
		return
	}
	c.tried, c.reading = true, true
	who, epoch, rev := lib.listener(), lib.pageEpoch, lib.likedListRev
	prev := a.playlistWriting
	go func() {
		if prev != nil {
			<-prev
		}
		var saved likedSnapshot
		data, err := os.ReadFile(filepath.Join(dir, "liked.json"))
		ok := err == nil && json.Unmarshal(data, &saved) == nil && saved.Tracks != nil && saved.Total >= 0 && (!saved.More || len(saved.Tracks) > 0)
		for _, tr := range saved.Tracks {
			if tr.ID == "" || tr.Source != "" && tr.Source != lib.id {
				ok = false
				break
			}
		}
		a.post(func() {
			if a.quitting || !a.libraryCurrent(lib, epoch) || lib.listener() != who {
				return
			}
			c.reading = false
			if ok && lib.likedListRev == rev && !lib.likedPaged.loaded {
				lib.likedList = saved.Tracks
				lib.likedPaged = paged{loaded: true, more: saved.More, total: saved.Total}
				lib.likedAt = time.Now()
				c.ready, c.fixed = true, saved.Fixed
				a.syncLikedPage(lib, saved.Tracks, nil)
				a.checkLikedCounts(lib)
				bump(a.pageRev)
			}
			a.resumeLikedRequests(lib)
		})
	}()
}

func (a *app) resumeLikedRequests(lib *library) {
	c := &lib.likedCache
	if c.reading {
		return
	}
	if c.requested {
		c.requested = false
		if !lib.likedPaged.loaded {
			a.loadLikedPage(lib)
		}
	}
	if len(c.waiting) > 0 && !lib.likedComplete() && !lib.signedOut() {
		a.askLiked(lib, c.waiting)
	}
	c.waiting = nil
}

package app

import (
	"encoding/json"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"mygo-music/internal/music"
	"mygo-music/internal/sharecard"
)

// 喜欢页要保留顺序和展示资料，不能只用普通歌单的 ID 集合。
type likedSnapshot struct {
	Tracks           []music.Track            `json:"tracks"`
	Artwork          bool                     `json:"artwork"`
	LikedAt          map[string]time.Time     `json:"likedAt,omitempty"`
	More             bool                     `json:"more"`
	Total            int                      `json:"total"`
	Fixed            map[string]int           `json:"fixed,omitempty"`
	Order            string                   `json:"order,omitempty"`
	NextOffset       int                      `json:"nextOffset,omitempty"`
	RefreshPending   bool                     `json:"refreshPending,omitempty"`
	RefreshTracks    []music.Track            `json:"refreshTracks,omitempty"`
	RefreshOffset    int                      `json:"refreshOffset,omitempty"`
	RefreshTotal     int                      `json:"refreshTotal,omitempty"`
	RefreshOverrides map[string]likedOverride `json:"refreshOverrides,omitempty"`
}

type likedOverride struct {
	Track music.Track `json:"track"`
	Liked bool        `json:"liked"`
}

type likedCache struct {
	tried, reading, requested bool
	ready, stale              bool
	fixed                     map[string]int
	order                     string
	likedAt                   map[string]time.Time // 仅记录来源确认成功的本机收藏，不用检查时间代替。
	growthTotal               int                  // 自动检测到的新增总数；手动刷新始终完整读取。
	waiting                   []string
	scanActive                bool
	scanPaused                bool
	scanPauseRequested        bool
	scanOffset                int
	scanErr                   error
	refreshPending            bool
	repairArtwork             bool
	refreshTracks             []music.Track
	refreshOffset             int
	refreshTotal              int
	refreshOverrides          map[string]likedOverride
	refreshRequested          bool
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
	defer a.checkLikedOrder(lib)
	if c.fixed == nil {
		c.fixed = counts
		a.saveLikedCache(lib)
	} else if !maps.Equal(c.fixed, counts) {
		c.growthTotal = 0
		if len(counts) == 1 && len(c.fixed) == 1 && !lib.likedPaged.more && !c.refreshPending {
			for id, total := range counts {
				previous, same := c.fixed[id]
				if same && total == len(lib.likedList) && lib.likedPaged.total == total {
					// 本机确认的红心已经改变了缓存长度，摘要追上时只推进基线。
					c.fixed, c.stale = counts, false
					a.saveLikedCache(lib)
					return
				}
				if same && total > len(lib.likedList) && previous <= len(lib.likedList) {
					c.growthTotal = total
				}
			}
		}
		c.stale = true
		if a.library == lib && a.route.page == pageLiked && c.scanErr == nil {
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

var neteaseImageHost = regexp.MustCompile(`^p[0-9]+\.music\.126\.net$`)

// 网易云封面用 param 指定尺寸。仅重建公开 CDN 的固定模板，不保留签名、其他参数或片段。
func cachedArtworkURL(raw string) string {
	if !strings.ContainsAny(raw, "?#") {
		return likedPublicURL(raw)
	}
	u, err := url.Parse(sharecard.PageURL(raw))
	if err != nil || u.Scheme != "https" || !neteaseImageHost.MatchString(u.Host) || u.Query().Get("param") != "{size}y{size}" {
		return ""
	}
	u.RawQuery = "param=%7Bsize%7Dy%7Bsize%7D"
	u.Fragment, u.RawFragment = "", ""
	return u.String()
}

// 旧快照没有尺寸模板。只修复旧格式，避免真正无封面的歌曲每次重启都触发刷新。
func needsArtworkRepair(lib *library, current bool, tracks []music.Track) bool {
	return lib.id == "netease" && !current && slices.ContainsFunc(tracks, func(tr music.Track) bool {
		return tr.Album.ImageURL == ""
	})
}

func cachedTracks(tracks []music.Track) []music.Track {
	tracks = slices.Clone(tracks)
	for i := range tracks {
		tr := &tracks[i]
		tr.URL, tr.Album.ImageURL = likedPublicURL(tr.URL), cachedArtworkURL(tr.Album.ImageURL)
		tr.Artists, tr.Album.Artists = slices.Clone(tr.Artists), slices.Clone(tr.Album.Artists)
		for _, artists := range [][]music.Artist{tr.Artists, tr.Album.Artists} {
			for j := range artists {
				artists[j].ImageURL = cachedArtworkURL(artists[j].ImageURL)
			}
		}
	}
	return tracks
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
	c := &lib.likedCache
	snapshot := likedSnapshot{
		Tracks:           lib.likedList,
		Artwork:          true,
		LikedAt:          maps.Clone(c.likedAt),
		More:             lib.likedPaged.more,
		Total:            lib.likedPaged.total,
		Fixed:            maps.Clone(c.fixed),
		Order:            c.order,
		NextOffset:       c.scanOffset,
		RefreshPending:   c.refreshPending,
		RefreshTracks:    c.refreshTracks,
		RefreshOffset:    c.refreshOffset,
		RefreshTotal:     c.refreshTotal,
		RefreshOverrides: maps.Clone(c.refreshOverrides),
	}
	a.writePlaylistCache(filepath.Join(dir, "liked.json"), func() ([]byte, error) {
		snapshot.Tracks = cachedTracks(snapshot.Tracks)
		if snapshot.Tracks == nil {
			snapshot.Tracks = []music.Track{}
		}
		snapshot.RefreshTracks = cachedTracks(snapshot.RefreshTracks)
		for id, override := range snapshot.RefreshOverrides {
			clean := cachedTracks([]music.Track{override.Track})
			if len(clean) > 0 {
				override.Track = clean[0]
				snapshot.RefreshOverrides[id] = override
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
		lib.likedCache.ready = true
		lib.likedCache.fixed = lib.fixedCounts()
	}
	if pl := lib.likedOrderList(); pl != nil && !lib.likedPaged.more {
		lib.likedCache.order = orderKey(pl)
	}
	a.saveLikedCache(lib)
}

// 登录后预读一次；页面和播放栏共用同一份本地结果。
func (a *app) restoreLikedCache(lib *library) {
	c := &lib.likedCache
	if c.tried || lib.likedPaged.loaded || !lib.can("liked") || lib.can("account") && (!lib.accountAsked || lib.accountBusy || lib.accountFailed || lib.account == nil) {
		return
	}
	dir := a.playlistIndexDir(lib)
	if dir == "" {
		return
	}
	c.tried, c.reading = true, true
	who, epoch, rev := lib.listener(), lib.pageEpoch, lib.likedListRev
	prev := a.playlistWriting
	started := time.Now()
	go func() {
		if prev != nil {
			<-prev
		}
		var saved likedSnapshot
		data, err := os.ReadFile(filepath.Join(dir, "liked.json"))
		ok := err == nil && json.Unmarshal(data, &saved) == nil && saved.Tracks != nil && saved.Total >= 0 && saved.NextOffset >= 0 && saved.RefreshOffset >= 0 && (!saved.More || len(saved.Tracks) > 0)
		validTracks := func(tracks []music.Track) bool {
			for _, tr := range tracks {
				if tr.ID == "" || tr.Source != "" && tr.Source != lib.id {
					return false
				}
			}
			return true
		}
		ok = ok && validTracks(saved.Tracks) && validTracks(saved.RefreshTracks)
		for id, override := range saved.RefreshOverrides {
			if id == "" || override.Track.ID != id || !validTracks([]music.Track{override.Track}) {
				ok = false
				break
			}
		}
		a.post(func() {
			if a.quitting || !a.libraryCurrent(lib, epoch) || lib.listener() != who {
				return
			}
			c.reading = false
			traceCollection(lib, "liked.page", "disk", 0, len(saved.Tracks), started, ok && lib.likedListRev == rev && !lib.likedPaged.loaded)
			if a.scanPaused(lib, scanLikes) {
				c.scanPaused = true
			}
			if ok && lib.likedListRev == rev && !lib.likedPaged.loaded {
				lib.likedList = saved.Tracks
				c.likedAt = saved.LikedAt
				lib.likedPaged = paged{loaded: true, more: saved.More, total: saved.Total}
				lib.likedAt = time.Now()
				c.ready, c.fixed = true, saved.Fixed
				c.order = saved.Order
				c.scanOffset = saved.NextOffset
				if c.scanOffset == 0 && saved.More {
					c.scanOffset = len(saved.Tracks) // 兼容没有 offset 的旧缓存。
				}
				c.refreshPending = saved.RefreshPending
				c.refreshTracks = saved.RefreshTracks
				c.refreshOffset = saved.RefreshOffset
				if c.refreshOffset == 0 && len(saved.RefreshTracks) > 0 {
					c.refreshOffset = len(saved.RefreshTracks)
				}
				c.refreshTotal = saved.RefreshTotal
				c.refreshOverrides = saved.RefreshOverrides
				if needsArtworkRepair(lib, saved.Artwork, saved.Tracks) || needsArtworkRepair(lib, saved.Artwork, saved.RefreshTracks) {
					// 先展示旧列表，进入喜欢页时沿用可暂停的刷新流程，成功前不替换旧数据。
					c.refreshPending, c.refreshTracks = true, nil
					c.repairArtwork = true
					c.refreshOffset, c.refreshTotal = 0, 0
				}
				a.syncLikedPage(lib, saved.Tracks, nil)
				a.checkLikedCounts(lib)
				bump(a.pageRev)
			}
			if c.scanPaused {
				a.publishLikedScanProgress(lib)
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
		if c.refreshPending {
			a.freshenLiked(lib)
		} else if !lib.likedPaged.loaded || lib.likedPaged.more {
			a.startLikedScan(lib)
		}
	}
	if pending := lib.pendingHeart; pending != nil {
		if lib.likedComplete() {
			a.finishHeartClick(lib, pending.ID, true)
		} else {
			a.askLiked(lib, []string{pending.ID})
		}
	}
	if tr := a.pl.Current(); tr != nil && a.trackLib(tr) == lib && a.heartUnconfirmed(lib, tr) {
		a.askLiked(lib, []string{tr.ID})
	}
	if len(c.waiting) > 0 && !lib.likedComplete() && !lib.signedOut() {
		a.askLiked(lib, c.waiting)
	}
	c.waiting = nil
}

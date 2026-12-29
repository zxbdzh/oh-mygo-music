package app

import (
	"log"
	"time"

	"mygo-music/internal/music"
)

// 网易云把本人的喜欢列表放在自建歌单中（specialType=5），未声明内置 liked 导航。
// 其他音源的 Fixed 可能是完全不同的列表，收藏别人的固定歌单也不能映射到本人。
func (lib *library) neteaseLikedPlaylist(id string) bool {
	if lib == nil || lib.id != "netease" || id == "" || !lib.can("liked") || lib.listener() == "" || lib.accountUnknown() || lib.signedOut() {
		return false
	}
	for _, pl := range lib.mine {
		if pl.ID == id {
			return pl.Mine && pl.Fixed
		}
	}
	return false
}

// 网易云的喜欢歌单摘要封面可能落后一首。只替换展示副本，不改云端摘要或普通歌单封面。
func (lib *library) playlistDisplay(pl *music.Playlist) *music.Playlist {
	if len(lib.likedList) == 0 || !lib.neteaseLikedPlaylist(pl.ID) {
		return pl
	}
	first := lib.likedList[0]
	if first.Source != "" && first.Source != lib.id {
		return pl
	}
	display := *pl
	if first.Album.ImageURL != "" {
		display.ImageURL = first.Album.ImageURL
	}
	display.TrackCount = lib.playlistCount(pl)
	return &display
}

func (lib *library) collectionRoute(r route) route {
	if r.page == pagePlaylist && lib.neteaseLikedPlaylist(r.id) {
		return route{page: pageLiked, src: r.src}
	}
	return r
}

// 只记固定类别、偏移和耗时。宿主的一次插件调用可能命中缓存或拆成多个 HTTP 请求。
func traceCollection(lib *library, op, via string, offset, count int, started time.Time, ok bool) {
	if lib.id == "netease" {
		log.Printf("[collection] op=%s via=%s offset=%d count=%d ok=%t ms=%d", op, via, offset, count, ok, time.Since(started).Milliseconds())
	}
}

func (lib *library) readLikedPage(offset int) (*music.Page, error) {
	start := time.Now()
	page, err := answered(lib.src.Liked(offset))
	count := 0
	if err == nil {
		count = len(page.Tracks)
	}
	traceCollection(lib, "liked.page", "plugin", offset, count, start, err == nil)
	return page, err
}

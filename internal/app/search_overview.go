package app

import "mygo-music/internal/music"

// searchOverviewID 标记搜索页的「综合」排法：route.kind 仍是进入前的真实分类，
// 插件永远收不到这个标记，综合自身也不发请求。
const searchOverviewID = "overview"

// searchOverviewKinds 是这个音源能在综合里分区展示的音乐分类，按展示顺序；
// 听书来源只认 shows，不进综合。
func searchOverviewKinds(lib *library) []music.SearchKind {
	var kinds []music.SearchKind
	for _, kind := range []music.SearchKind{music.SearchTracks, music.SearchAlbums, music.SearchArtists, music.SearchPlaylists} {
		if canSearchKind(lib, kind) {
			kinds = append(kinds, kind)
		}
	}
	return kinds
}

// showSearchKind 从综合回到某个真实分类的搜索页。
func (a *app) showSearchKind(kind music.SearchKind) {
	r := a.route
	r.id, r.kind = "", kind
	a.resetPagePosition(r)
	a.show(r)
}

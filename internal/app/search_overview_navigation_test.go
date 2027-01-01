package app

import (
	"testing"

	"mygo-music/internal/music"
)

// 综合页与分类页共用同一批结果，进出综合都不能丢掉输入框里没提交的草稿；
// 换一个查询才把输入框换成新查询。AI 的 discoveryID 仍算另一个页面。
func TestSearchOverviewDraft(t *testing.T) {
	a := newTestApp()
	const query = "夜航"
	kind := func(k music.SearchKind) route {
		return route{page: pageSearch, src: "fake", query: query, kind: k}
	}
	overview := func(k music.SearchKind) route {
		r := kind(k)
		r.id = searchOverviewID
		return r
	}

	a.show(kind(music.SearchTracks))
	if a.query != query {
		t.Fatalf("the field shows %q, want %q", a.query, query)
	}
	a.query = "夜航 没打完的草稿"

	// 进综合、换分类、再出综合：草稿都留着。
	for _, r := range []route{overview(music.SearchTracks), kind(music.SearchAlbums), overview(music.SearchAlbums), kind(music.SearchTracks)} {
		a.show(r)
		if a.query != "夜航 没打完的草稿" {
			t.Fatalf("showing %+v replaced the draft with %q", r, a.query)
		}
	}

	// 换查询才更新输入框。
	next := kind(music.SearchTracks)
	next.query = "迷星叫"
	a.show(next)
	if a.query != "迷星叫" {
		t.Fatalf("a new query left the field at %q", a.query)
	}

	// AI 找歌是另一个页面，进去要换成它的查询。
	ai := kind(music.SearchTracks)
	ai.id, ai.query = discoveryID, "找一些适合下雨天通勤的歌"
	if key := ai.searchFieldKey(); key.id != discoveryID {
		t.Fatalf("the AI search lost its id: %+v", key)
	}
	a.show(ai)
	if a.query != ai.query {
		t.Fatalf("the AI search left the field at %q", a.query)
	}

	// 非搜索页的 id 不受影响。
	playlist := route{page: pagePlaylist, src: "fake", id: "10"}
	if key := playlist.searchFieldKey(); key.id != "10" {
		t.Fatalf("a playlist page lost its id: %+v", key)
	}
}

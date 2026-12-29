package plugin

import (
	"errors"
	"testing"

	"mygo-music/internal/music"
)

// 用真实 JS 导出核对资源身份、分页和写操作参数，以及替代曲目的播放来源。
func TestResourceCalls(t *testing.T) {
	p := load(t, plain, `
export function commentsOf({kind, id, offset}) {
  return {comments: [{id, text: kind}], total: offset};
}
export function likeCommentOf({kind, id, commentId, on}) {
  if (kind !== 'playlist' || id !== 'pl' || commentId !== 'c' || on !== false) throw Error('wrong like target');
}
export function postCommentOf({kind, id, text}) { return {author: kind, id, text}; }
export function alternatives({id}) { return [{id, source: 'other'}]; }
`)
	page, err := p.CommentsOf("album", "a", 7)
	if err != nil || page.Total != 7 || len(page.Comments) != 1 || page.Comments[0].ID != "a" || page.Comments[0].Text != "album" {
		t.Fatalf("commentsOf: %+v, %v", page, err)
	}
	if err := p.LikeCommentOf("playlist", "pl", "c", false); err != nil {
		t.Fatal(err)
	}
	cm, err := p.PostCommentOf("show", "s", "hello")
	if err != nil || cm.ID != "s" || cm.Author != "show" || cm.Text != "hello" {
		t.Fatalf("postCommentOf: %+v, %v", cm, err)
	}
	tracks, err := p.Alternatives("original")
	if err != nil || len(tracks) != 1 || tracks[0].ID != "original" || tracks[0].Source != "x" {
		t.Fatalf("alternatives: %+v, %v", tracks, err)
	}
}

// 用真实 JS 桥确认顺序、增量曲目来源与版本，不让插件伪造其他音源。
func TestPlaylistOrderBridge(t *testing.T) {
	p := load(t, plain, `
export function playlists() { return [{id: 'a', orderRevision: 'v2'}]; }
export function playlistOrder({id, known, liked}) {
  if (id !== 'a' || known.join(',') !== '2,1' || !liked) throw Error('incorrect arguments');
  return {ids: ['1', '3', '2'], tracks: [{id: '3', source: 'wrong'}], revision: 'v2'};
}`)
	lists, err := p.Playlists()
	if err != nil || !p.Can("playlistOrder") || len(lists) != 1 || lists[0].OrderRevision != "v2" {
		t.Fatal("playlist order capability or revision missing")
	}
	order, err := p.PlaylistOrder("a", []string{"2", "1"}, true)
	if err != nil || len(order.IDs) != 3 || order.IDs[1] != "3" || len(order.Tracks) != 1 || order.Tracks[0].Source != "x" || order.Revision != "v2" {
		t.Fatalf("wrong ordered reply: %+v %v", order, err)
	}
}

// 歌手与歌单详情中的推荐歌曲和内嵌歌单都应经提供详情的插件播放。
func TestResourceSectionSources(t *testing.T) {
	p := load(t, plain, `const sections = [{tracks:[{id:'one',source:'other'}], playlists:[{tracks:[{id:'two'}]}]}];
export function artist() {return {sections};}
export function playlist() {return {sections};}`)
	ar, err := p.Artist("artist")
	if err != nil {
		t.Fatal(err)
	}
	pl, err := p.Playlist("playlist")
	if err != nil {
		t.Fatal(err)
	}
	for _, sections := range [][]music.Section{ar.Sections, pl.Sections} {
		if len(sections) != 1 || sections[0].Tracks[0].Source != "x" || sections[0].Playlists[0].Tracks[0].Source != "x" {
			t.Errorf("unstamped section: %+v", sections)
		}
	}
}

// 老插件没有对应导出时，读写接口保持不支持，不回退到歌曲评论。
func TestResourceCallsUnsupported(t *testing.T) {
	p := load(t, plain, `export function comments() { return {comments: []}; }`)
	_, list := p.CommentsOf("album", "a", 0)
	like := p.LikeCommentOf("album", "a", "c", true)
	_, post := p.PostCommentOf("album", "a", "hello")
	_, alt := p.Alternatives("a")
	for _, err := range []error{list, like, post, alt} {
		if !errors.Is(err, music.ErrUnsupported) {
			t.Errorf("missing export returned %v", err)
		}
	}
}

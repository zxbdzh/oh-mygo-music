package app

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"mygo-music/internal/music"
)

// 署名只在同一音源内比较。没有 ID 的名字不与有 ID 的同名人自动合并。
func artistKey(ar music.Artist) string {
	if ar.ID != "" {
		return "id:" + ar.ID
	}
	if name := strings.TrimSpace(ar.Name); name != "" {
		return "name:" + strings.ToLower(name)
	}
	return ""
}

type creditPair struct{ left, right string }

func partners(u, v string) creditPair {
	return creditPair{min(u, v), max(u, v)}
}

type collabMap struct {
	people map[string]music.Artist
	works  [3]map[creditPair][]*music.Track
}

func (g *collabMap) artist(ar music.Artist) string {
	key := artistKey(ar)
	if key != "" {
		old := g.people[key]
		ar.ImageURL = cmp.Or(ar.ImageURL, old.ImageURL)
		ar.Name = cmp.Or(strings.TrimSpace(ar.Name), old.Name, ar.ID)
		g.people[key] = ar
	}
	return key
}

// 一个来源可能在歌单、专辑、歌手页重复返回同一曲目，且署名不一定同样完整。
// 以关系、角色、曲目三者去重；不要因为先见到精简行就漏掉后面的署名。
func (lib *library) collabIndex(seed *music.Track) *collabMap {
	g := &collabMap{people: map[string]music.Artist{}}
	for i := range g.works {
		g.works[i] = make(map[creditPair][]*music.Track)
	}
	type credit struct {
		mode int
		pair creditPair
		id   string
	}
	seen := map[credit]bool{}
	add := func(t *music.Track) {
		if t.ID == "" || t.ShowID != "" || (t.Source != "" && t.Source != lib.id) || len(t.Artists) == 0 || (len(t.Artists) == 1 && t.Credits == nil) {
			return
		}
		// 文件标签和插件都是外部输入。异常超长的名单不做平方级两两配对，避免卡住绘制线程。
		const maxNames = 96
		if len(t.Artists) > maxNames || t.Credits != nil && len(t.Credits.Writers)+len(t.Credits.Producers) > maxNames {
			return
		}
		for i, ar := range t.Artists {
			u := g.artist(ar)
			if u == "" {
				continue
			}
			link := func(mode int, others []music.Artist) {
				for _, other := range others {
					v := g.artist(other)
					if v == "" || u == v {
						continue
					}
					pair := partners(u, v)
					key := credit{mode, pair, t.ID}
					if !seen[key] {
						seen[key] = true
						g.works[mode][pair] = append(g.works[mode][pair], t)
					}
				}
			}
			link(0, t.Artists[i+1:])
			if t.Credits != nil {
				link(1, t.Credits.Writers)
				link(2, t.Credits.Producers)
			}
		}
	}
	include := func(rows []music.Track) {
		for i := range rows {
			add(&rows[i])
		}
	}
	if seed != nil {
		add(seed)
	}
	if d := lib.browses["songs"]; d != nil && d.page != nil {
		for _, section := range d.page.Sections {
			include(section.Tracks)
		}
	}
	include(lib.likedList)
	include(lib.recent)
	for _, id := range slices.Sorted(maps.Keys(lib.artists)) {
		if ar := lib.artists[id].page; ar != nil {
			g.artist(ar.Artist)
			include(ar.Tracks)
			include(ar.HotTracks)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(lib.albums)) {
		if al := lib.albums[id].album; al != nil {
			include(al.Tracks)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(lib.playlists)) {
		if pl := lib.playlists[id]; pl != nil {
			include(pl.Tracks)
		}
	}
	return g
}

type collabView struct {
	center string
	kind   int
	pair   creditPair
	zoom   float32
	x, y   float32
}

type collabState struct {
	route    route
	seed     *music.Track
	root     music.Artist
	view     collabView
	previous []collabView
	// 头像补查：正在补查的歌手键、已尝试的键，以及是否已因失败停止。
	avatarBusy    string
	avatarStopped bool
	avatarTried   map[string]bool
}

func (a *app) openCollaborations(lib *library, artist music.Artist, tr *music.Track) {
	r := route{page: pageCollabs, src: lib.id, id: artist.ID, query: artist.Name}
	lib.connections = collabState{route: r, root: artist}
	if tr != nil {
		seed := *tr
		lib.connections.seed = &seed
	}
	if a.route == r {
		bump(a.pageRev)
	}
	a.open(r)
}

// 星图只画中心附近至多九位合作人；完整伙伴列表仍可从“换组合”选择。
func (g *collabMap) neighbors(v collabView) []string {
	works := g.works[v.kind]
	var names []string
	for pair := range works {
		if pair.left == v.center {
			names = append(names, pair.right)
		} else if pair.right == v.center {
			names = append(names, pair.left)
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(works[partners(v.center, b)]), len(works[partners(v.center, a)])), cmp.Compare(g.people[a].Name, g.people[b].Name), cmp.Compare(a, b))
	})
	return names
}

func (g *collabMap) tracks(v collabView, src string) []music.Track {
	var out []music.Track
	for _, t := range g.works[v.kind][v.pair] {
		tr := *t
		tr.Source = src
		out = append(out, tr)
	}
	return out
}

package app

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"mygo-music/internal/music"
)

// 歌曲档案只读本音源已经载入的曲目：先用同 ID 的更完整记录补全种子，
// 再列出有明确依据的关联作品。不按歌名、专辑名或没有 ID 的同名猜关系，也不发新的资料查询。

// dossierWork 是一首关联作品，以及它和种子之间的实际依据。
type dossierWork struct {
	track  music.Track
	reason string
}

// maxDossierWorks 是档案页最多列出的关联作品数，也是候选的容量上限。
const maxDossierWorks = 6

// songDossier 返回补全后的种子曲目和至多 maxDossierWorks 首关联作品。
// 依据只有两种：同一专辑 ID，或共用的创作人/艺人 ID；没有依据的一律不列。
func (lib *library) songDossier(seed music.Track) (music.Track, []dossierWork) {
	out := seed
	if seed.ID == "" || (seed.Source != "" && seed.Source != lib.id) {
		return out, nil
	}
	// 第一遍只补全种子。同 ID 的播客行不补：节目和歌曲不共用资料。
	lib.eachDossierTrack(func(t *music.Track) {
		if t.ID == out.ID && t.ShowID == "" && (t.Source == "" || t.Source == lib.id) {
			fillDossierTrack(&out, t)
		}
	})
	// 先用真实缓存补种子，再让网络组为种子补来的同源资料补缺口：已有的明确资料优先；
	// 补进来的署名要赶在算依据之前到位，本地已载入的共同创作人作品才不会漏。
	lib.fillDossierCache(&out)
	extra := lib.dossierExtras[out.ID]
	if extra != nil {
		lib.fillDossierExtraSeed(extra, &out)
	}
	people := dossierPeople(&out)
	var album, other dossierGroup
	// 两条依据各译一次，不为每个不相关的候选翻译或分配。
	sameAlbum, roles := T("Same album"), albumCreditRoles()
	lib.eachDossierTrack(func(t *music.Track) {
		if !lib.dossierCandidate(t, &out) {
			return
		}
		considerDossierTrack(t, &out, people, &album, &other, sameAlbum, roles)
	})
	if extra != nil {
		lib.mergeDossierExtraWorks(extra, &out, people, &album, &other, sameAlbum, roles)
	}
	works := make([]dossierWork, 0, len(album.works)+len(other.works))
	works = append(works, album.works...)
	works = append(works, other.works...)
	if len(works) > maxDossierWorks {
		works = works[:maxDossierWorks]
	}
	// 合并完只对最终留下的至多 maxDossierWorks 行补一次缓存和头像：只补缺口，不逐组重复，也不回写已载入的缓存。
	for i := range works {
		lib.fillDossierCache(&works[i].track)
	}
	if extra != nil {
		lib.fillDossierCache(&out) // 补查给种子带进来的新署名，按已载入的歌手页补名字
	}
	avatars := lib.dossierAvatarIndex(extra)
	fillDossierAvatars(&out, avatars)
	for i := range works {
		fillDossierAvatars(&works[i].track, avatars)
	}
	return out, works
}

// dossierGroup 按首次出现的顺序保存至多 maxDossierWorks 首作品，同 ID 只占一行。
// 有了上限，成千上万的已载入曲目也只留下这么几条，不为落选的建条目。
type dossierGroup struct {
	works []dossierWork
	index map[string]int
}

func (g *dossierGroup) full() bool { return len(g.works) == maxDossierWorks }

func (g *dossierGroup) find(id string) *dossierWork {
	if at, ok := g.index[id]; ok {
		return &g.works[at]
	}
	return nil
}

func (g *dossierGroup) add(t *music.Track, reason string) {
	if g.index == nil {
		g.index = map[string]int{}
	}
	g.index[t.ID] = len(g.works)
	g.works = append(g.works, dossierWork{track: *t, reason: reason})
}

func (g *dossierGroup) remove(id string) {
	at, ok := g.index[id]
	if !ok {
		return
	}
	g.works = slices.Delete(g.works, at, at+1)
	delete(g.index, id)
	for i := at; i < len(g.works); i++ {
		g.index[g.works[i].track.ID] = i
	}
}

// considerDossierTrack 把一条已通过筛选的候选按依据归组：同 ID 的行只补全已有条目，
// 同专辑优先且满了就不再收，其余按共用的人归入另一组。
func considerDossierTrack(t, seed *music.Track, people map[string]bool, album, other *dossierGroup, sameAlbum string, roles []string) {
	if at := album.find(t.ID); at != nil {
		fillDossierTrack(&at.track, t)
		return
	}
	if at := other.find(t.ID); at != nil {
		fillDossierTrack(&at.track, t)
		// 后到的同专辑依据更直接，挪到前面那组，顺序仍按首次出现。
		if sameDossierAlbum(t, seed) && !album.full() {
			album.add(&at.track, sameAlbum)
			other.remove(t.ID)
		}
		return
	}
	// 同专辑优先：这一组满了就不再收，后来的同专辑曲目也不挤进共用创作人那组。
	if sameDossierAlbum(t, seed) {
		if !album.full() {
			album.add(t, sameAlbum)
		}
		return
	}
	if other.full() {
		return
	}
	if role, ar, ok := sharedDossierPerson(t, people); ok {
		other.add(t, roles[role]+" · "+ar.Name)
	}
}

// dossierExtraAlbum 取出补查记录里能用的专辑页：必须就是种子这张专辑，空 ID 或换了 ID 的整页不用。
func dossierExtraAlbum(extra *dossierExtra, seed *music.Track) *music.AlbumPage {
	if extra == nil || extra.album == nil || seed.Album.ID == "" || extra.album.Album.ID != seed.Album.ID {
		return nil
	}
	return extra.album
}

// dossierAlbumRow 取出专辑页里能当这张专辑曲目的一行：标了别的专辑 ID 的冲突行整行不用；
// 没标专辑 ID 的行按已核实的专辑头补上 ID 和它缺的资料，只返回副本，不改接口给的原数据。
func dossierAlbumRow(page *music.AlbumPage, t *music.Track) (music.Track, bool) {
	if t.Album.ID != "" && t.Album.ID != page.Album.ID {
		return music.Track{}, false
	}
	row := *t
	if row.Album.ID == "" {
		row.Album.ID = page.Album.ID
		row.Album.Name = cmp.Or(row.Album.Name, page.Album.Name)
		row.Album.ImageURL = cmp.Or(row.Album.ImageURL, page.Album.ImageURL)
		row.Album.Released = cmp.Or(row.Album.Released, page.Album.Released)
	}
	return row, true
}

// fillDossierExtraSeed 用种子自己的补查资料补缺口：专辑头只在同 ID 时补，
// 曲目署名只取专辑页里确实同 ID 的那一行，没有这一行就不补署名。
func (lib *library) fillDossierExtraSeed(extra *dossierExtra, out *music.Track) {
	page := dossierExtraAlbum(extra, out)
	if page == nil {
		return
	}
	out.Album.Name = cmp.Or(out.Album.Name, page.Album.Name)
	out.Album.ImageURL = cmp.Or(out.Album.ImageURL, page.Album.ImageURL)
	out.Album.Released = cmp.Or(out.Album.Released, page.Album.Released)
	for i := range page.Tracks {
		t := &page.Tracks[i]
		if t.ID != out.ID || t.ShowID != "" || (t.Source != "" && t.Source != lib.id) {
			continue
		}
		row, ok := dossierAlbumRow(page, t)
		if !ok {
			continue // 同曲 ID 却标了别的专辑：不是这张专辑的记录，不补
		}
		fillDossierTrack(out, &row)
		return
	}
}

// mergeDossierExtraWorks 把补查到的同源作品按依据归组：专辑页里标了别的专辑的行不是这张专辑的曲目，不收；
// 其余照常按同专辑或共用的人归组，同 ID 只占一行，各组仍受上限约束。
func (lib *library) mergeDossierExtraWorks(extra *dossierExtra, seed *music.Track, people map[string]bool, album, other *dossierGroup, sameAlbum string, roles []string) {
	consider := func(t *music.Track) {
		if lib.dossierCandidate(t, seed) {
			considerDossierTrack(t, seed, people, album, other, sameAlbum, roles)
		}
	}
	if page := dossierExtraAlbum(extra, seed); page != nil {
		for i := range page.Tracks {
			row, ok := dossierAlbumRow(page, &page.Tracks[i])
			if !ok {
				continue
			}
			consider(&row)
		}
	}
	for i := range extra.tracks {
		consider(&extra.tracks[i])
	}
}

// dossierAvatarIndex 为这一份档案统一收一次头像表：先是这份档案补查记录里按同 ID 核过的图，
// 再是已打开的同源歌手页里按同 ID 核过的合作人头像；歌手页按键排序，同一 ID 只取第一张，重复构建结果一致。
func (lib *library) dossierAvatarIndex(extra *dossierExtra) map[string]string {
	out := map[string]string{}
	if extra != nil {
		for id, url := range extra.avatars {
			if id != "" && url != "" {
				out[id] = url
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(lib.artists)) {
		d := lib.artists[key]
		if d == nil {
			continue
		}
		for id, url := range d.partnerAvatars {
			if id == "" || url == "" {
				continue
			}
			if _, have := out[id]; !have {
				out[id] = url
			}
		}
	}
	return out
}

// fillDossierAvatars 只按严格相同的歌手 ID 补头像：已有的图不换，没有 ID 的人不按名字拿图；
// 改前先复制切片，不写回补查记录、歌手页或已载入的曲目。
func fillDossierAvatars(tr *music.Track, avatars map[string]string) {
	fill := func(list []music.Artist) []music.Artist {
		out, changed := list, false
		for i := range list {
			url := avatars[list[i].ID]
			if list[i].ID == "" || list[i].ImageURL != "" || url == "" {
				continue
			}
			if !changed {
				out, changed = slices.Clone(list), true // 先复制再改，不动原切片
			}
			out[i].ImageURL = url
		}
		return out
	}
	tr.Artists = fill(tr.Artists)
	if tr.Credits != nil {
		credits := *tr.Credits
		credits.Writers = fill(credits.Writers)
		credits.Producers = fill(credits.Producers)
		tr.Credits = &credits
	}
}

// eachDossierTrack 按固定顺序给出本音源已载入的曲目；map 的键先排序，结果不随遍历次序变化。
func (lib *library) eachDossierTrack(fn func(*music.Track)) {
	each := func(rows []music.Track) {
		for i := range rows {
			fn(&rows[i])
		}
	}
	sections := func(b *music.Browse) {
		if b == nil {
			return
		}
		for _, section := range b.Sections {
			each(section.Tracks)
		}
	}
	each(lib.likedList)
	each(lib.recent)
	if d := lib.browses["songs"]; d != nil {
		sections(d.page)
	}
	sections(lib.home)
	for _, id := range slices.Sorted(maps.Keys(lib.dossiers)) {
		tr := lib.dossiers[id]
		fn(&tr)
	}
	for _, id := range slices.Sorted(maps.Keys(lib.albums)) {
		if d := lib.albums[id]; d != nil && d.album != nil {
			each(d.album.Tracks)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(lib.artists)) {
		if d := lib.artists[id]; d != nil && d.page != nil {
			each(d.page.Tracks)
			each(d.page.HotTracks)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(lib.playlists)) {
		if pl := lib.playlists[id]; pl != nil {
			each(pl.Tracks)
		}
	}
	for _, r := range slices.SortedFunc(maps.Keys(lib.searches), compareDossierRoutes) {
		if d := lib.searches[r]; d != nil {
			each(d.res.Tracks)
		}
	}
}

func compareDossierRoutes(x, y route) int {
	return cmp.Or(cmp.Compare(x.page, y.page), cmp.Compare(x.src, y.src), cmp.Compare(x.id, y.id), cmp.Compare(x.query, y.query), cmp.Compare(x.kind, y.kind))
}

// dossierCandidate 只收本音源、有 ID、不是节目、不是种子自己、也不同名的曲目。
func (lib *library) dossierCandidate(t, seed *music.Track) bool {
	if t.ID == "" || t.ShowID != "" || (t.Source != "" && t.Source != lib.id) || t.ID == seed.ID {
		return false
	}
	name := strings.TrimSpace(t.Name)
	// 完全无名称的行不列，档案不摆空白条目。
	if name == "" {
		return false
	}
	// 同名不同 ID 可能是别的版本，档案不给它编依据。
	return !strings.EqualFold(name, strings.TrimSpace(seed.Name))
}

// sameDossierAlbum 只认专辑 ID；没有 ID 的同名专辑不算同一张。
func sameDossierAlbum(t, seed *music.Track) bool {
	return seed.Album.ID != "" && t.Album.ID == seed.Album.ID
}

// dossierPeople 是种子里带 ID 的艺人与创作人；没有 ID 的名字不参与关联判断。
func dossierPeople(tr *music.Track) map[string]bool {
	people := map[string]bool{}
	add := func(list []music.Artist) {
		for _, ar := range list {
			if ar.ID != "" {
				people[ar.ID] = true
			}
		}
	}
	add(tr.Artists)
	if tr.Credits != nil {
		add(tr.Credits.Writers)
		add(tr.Credits.Producers)
	}
	return people
}

// sharedDossierPerson 找出候选里与种子共用 ID 且有名字的人，以及他在候选里的角色序号。
// 不匹配就返回 false，不拼字符串；名字为空的人不拿来当依据，档案不把空名字或 ID 当姓名展示。
func sharedDossierPerson(t *music.Track, people map[string]bool) (int, music.Artist, bool) {
	lists := [3][]music.Artist{t.Artists, nil, nil}
	if t.Credits != nil {
		lists[1], lists[2] = t.Credits.Writers, t.Credits.Producers
	}
	for i, list := range lists {
		for _, ar := range list {
			name := strings.TrimSpace(ar.Name)
			if ar.ID == "" || name == "" || !people[ar.ID] {
				continue
			}
			ar.Name = name
			return i, ar, true
		}
	}
	return 0, music.Artist{}, false
}

// fillDossierTrack 只补 out 缺失的字段：不覆盖已有的明确资料，不带入播放状态，也不改动两边的原切片。
func fillDossierTrack(out *music.Track, more *music.Track) {
	out.Name = cmp.Or(out.Name, more.Name)
	out.Duration = cmp.Or(out.Duration, more.Duration)
	out.Artists = unionDossierArtists(out.Artists, more.Artists)
	if more.Credits != nil {
		credits := music.WorkCredits{}
		if out.Credits != nil {
			credits = *out.Credits // 复制一份，不写调用方原来的署名
		}
		credits.Writers = unionDossierArtists(credits.Writers, more.Credits.Writers)
		credits.Producers = unionDossierArtists(credits.Producers, more.Credits.Producers)
		out.Credits = &credits
	}
	// 曲目明确列出的档位只在空缺时补，不改原切片。
	if len(out.Qualities) == 0 && len(more.Qualities) > 0 {
		out.Qualities = slices.Clone(more.Qualities)
	}
	// 专辑 ID 冲突说明这不是同一份资料，只补同 ID 或缺 ID 的那一侧。
	if out.Album.ID == "" || more.Album.ID == "" || out.Album.ID == more.Album.ID {
		out.Album.ID = cmp.Or(out.Album.ID, more.Album.ID)
		out.Album.Name = cmp.Or(out.Album.Name, more.Album.Name)
		out.Album.ImageURL = cmp.Or(out.Album.ImageURL, more.Album.ImageURL)
		out.Album.Released = cmp.Or(out.Album.Released, more.Album.Released)
	}
}

// fillDossierCache 用本库已载入的专辑头和歌手页补 out 缺失的名字、头像和发行日：
// 只认同 ID 且不冲突的条目，只改 out 自己的副本，不回写缓存，也不发查询。
func (lib *library) fillDossierCache(out *music.Track) {
	if d := lib.albums[out.Album.ID]; out.Album.ID != "" && d != nil && d.album != nil {
		if head := d.album.Album; head.ID == out.Album.ID {
			out.Album.Name = cmp.Or(out.Album.Name, head.Name)
			out.Album.ImageURL = cmp.Or(out.Album.ImageURL, head.ImageURL)
			out.Album.Released = cmp.Or(out.Album.Released, head.Released)
		}
	}
	out.Artists = lib.fillDossierArtists(out.Artists)
	if out.Credits != nil {
		credits := *out.Credits // 复制一份，不写调用方原来的署名
		credits.Writers = lib.fillDossierArtists(credits.Writers)
		credits.Producers = lib.fillDossierArtists(credits.Producers)
		out.Credits = &credits
	}
}

// fillDossierArtists 先合成去重副本：同 ID 的重复署名只留一位，后条只补前面缺的字段。
// 再按同源 ID 从已载入的歌手页补齐名字和头像，最终仍无名字的人不列；不改输入切片。
func (lib *library) fillDossierArtists(list []music.Artist) []music.Artist {
	merged := unionDossierArtists(nil, list) // 合成出的新切片，不与输入共用底层
	out := merged[:0]
	for i, ar := range merged {
		if ar.ID != "" && (strings.TrimSpace(ar.Name) == "" || ar.ImageURL == "") {
			if d := lib.artists[ar.ID]; d != nil && d.page != nil && d.page.Artist.ID == ar.ID {
				if strings.TrimSpace(ar.Name) == "" {
					merged[i].Name = strings.TrimSpace(d.page.Artist.Name)
				}
				merged[i].ImageURL = cmp.Or(merged[i].ImageURL, d.page.Artist.ImageURL)
			}
		}
		if strings.TrimSpace(merged[i].Name) == "" {
			continue
		}
		out = append(out, merged[i])
	}
	return out
}

// unionDossierArtists 保留 dst 已有的署名，再补上 src 里 dst 没有的人，返回新切片。
// 同一人的后一条只补前面缺的字段，不改 src，也不覆盖已有的明确资料。
func unionDossierArtists(dst, src []music.Artist) []music.Artist {
	if len(src) == 0 {
		return dst
	}
	at := make(map[string]int, len(dst))
	out := slices.Clone(dst)
	for i, ar := range out {
		if key := artistKey(ar); key != "" {
			at[key] = i
		}
	}
	for _, ar := range src {
		key := artistKey(ar)
		if key == "" {
			continue
		}
		i, ok := at[key]
		if !ok {
			at[key] = len(out)
			out = append(out, ar)
			continue
		}
		out[i].Name = cmp.Or(out[i].Name, ar.Name)
		out[i].ImageURL = cmp.Or(out[i].ImageURL, ar.ImageURL)
	}
	return out
}

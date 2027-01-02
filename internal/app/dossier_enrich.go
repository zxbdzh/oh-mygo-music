package app

import (
	"errors"
	"strings"
	"time"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// 档案页只在当前资料有缺项时，向本音源按需补查：一次只发一个请求，延迟到期才发，
// 回答回到主线程后再排下一个。补到的资料只放在 dossierExtra 里，不写 lib.albums、
// lib.artists 和搜索记录；换页、换代或换了音源之后，迟到的回答一律不落库。

// dossierExtra 是一首歌的档案按需补到的同源资料；视图只读这里的状态和署名。
type dossierExtra struct {
	album        *music.AlbumPage   // 同专辑 ID 的专辑页
	tracks       []music.Track      // 歌手作品搜索里署名对得上的同源歌曲
	avatars      map[string]string  // 歌手 ID → 按同 ID 核实过的头像
	credits      *music.WorkCredits // 歌词头明确写出的署名，只有名字
	busy, failed bool
	versions     *dossierVersionsState // 「其他版本」的一次手动查询

	// 已问过且不再自动重试的步骤：成功但没有内容也算问过，手动重试也不重发。
	albumDone, lyricsDone, tracksDone bool
	epoch                             uint64 // 这份资料属于哪一代页面
}

const (
	// 首个请求只隔一个短间隔，让页面先画出来；之后的请求都至少隔星图头像那样的间隔。
	dossierFirstGap = 300 * time.Millisecond
	// 头像最多补查三位，主唱优先。
	dossierMaxAvatars = 3
	// 本地关联作品少于这个数时，才按歌手名找同源作品。
	dossierWantedWorks = 3
)

// dossierAskKind 是补查的四种请求。
type dossierAskKind int

const (
	dossierAskAlbum dossierAskKind = iota
	dossierAskLyrics
	dossierAskAvatar
	dossierAskTracks
)

// dossierAsk 是一个待发的请求：查什么，以及凭什么去查。
type dossierAsk struct {
	kind dossierAskKind
	id   string // 专辑或歌手的 ID
	name string // 歌手名，搜索用
}

// dossierCanAsk 报告这首歌能不能向 lib 补查：本地源、缺 ID、节目和别的音源的曲目都不联网。
func dossierCanAsk(lib *library, tr music.Track) bool {
	if lib == nil || lib.id == local.ID || lib.needsSetup || lib.needsSignIn || tr.ID == "" || tr.ShowID != "" {
		return false
	}
	return tr.Source == "" || tr.Source == lib.id
}

// dossierExtraOf 取这首歌的补查记录，没有就按当前代建一份。
func dossierExtraOf(lib *library, tr music.Track) *dossierExtra {
	if lib.dossierExtras == nil {
		lib.dossierExtras = map[string]*dossierExtra{}
	}
	e := lib.dossierExtras[tr.ID]
	if e == nil {
		e = &dossierExtra{epoch: lib.pageEpoch}
		lib.dossierExtras[tr.ID] = e
	}
	return e
}

// enrichDossier 在渲染时调用：只排队、不发请求、不 bump，页面每次重建都调也不会重复发。
// 没有可补的项时什么都不排；不允许联网的曲目返回 nil。
func (a *app) enrichDossier(lib *library, tr music.Track, works []dossierWork) *dossierExtra {
	if !dossierCanAsk(lib, tr) {
		return nil
	}
	e := dossierExtraOf(lib, tr)
	if e.failed {
		// 接口出错后整条停下：重建页面也不再自动重发，等用户手动重试。
		return e
	}
	a.dossierQueue(lib, tr, works, e, dossierFirstGap)
	return e
}

// retryDossier 是手动重试：接口出错停下的那条链接着排，已问过且有结论的步骤不重发。
func (a *app) retryDossier(lib *library, tr music.Track, works []dossierWork) {
	if !dossierCanAsk(lib, tr) {
		return
	}
	e := dossierExtraOf(lib, tr)
	e.failed = false
	a.dossierQueue(lib, tr, works, e, dossierFirstGap)
	bump(a.pageRev)
}

// dossierQueue 排下一个请求：没有可发的就什么都不做，还在路上也不重复排。
func (a *app) dossierQueue(lib *library, tr music.Track, works []dossierWork, e *dossierExtra, gap time.Duration) {
	if e.busy || !a.dossierCurrent(lib, tr.ID, e) {
		return
	}
	ask, ok := e.next(lib, tr, works)
	if !ok {
		return
	}
	if (ask.kind == dossierAskAvatar || ask.kind == dossierAskTracks) && gap < collabAvatarGap {
		gap = collabAvatarGap
	}
	e.busy = true
	sessionAfter(gap, func() {
		if !a.dossierCurrent(lib, tr.ID, e) {
			// 页面已换：这次不查，回到这份档案时由重建重新排。
			e.busy = false
			return
		}
		go a.dossierAsk(lib, tr, works, e, ask)
	})
}

// dossierCurrent 报告这份记录是不是当前页正在等的那一份：换页、换代或换了音源都不算。
func (a *app) dossierCurrent(lib *library, id string, e *dossierExtra) bool {
	return a.libraryCurrent(lib, e.epoch) && lib.dossierExtras[id] == e &&
		a.route.page == pageSongDossier && a.route.src == lib.id && a.route.id == id
}

// dossierAsk 在后台发一个请求，回到主线程才落库；出错就整条停下，等手动重试。
func (a *app) dossierAsk(lib *library, tr music.Track, works []dossierWork, e *dossierExtra, ask dossierAsk) {
	var (
		album   *music.AlbumPage
		credits *music.WorkCredits
		search  *music.SearchResult
		err     error
	)
	switch ask.kind {
	case dossierAskAlbum:
		album, err = answered(lib.src.Album(ask.id))
	case dossierAskLyrics:
		lyrics, lyricsErr := lib.src.Lyrics(ask.id)
		err = lyricsErr
		if lyricsErr == nil {
			// 解析放在后台，主线程只接收已经整理好的署名。
			credits = dossierLyricCredits(lyrics)
		} else if errors.Is(lyricsErr, music.ErrUnsupported) {
			// 没有歌词能力不阻断后续头像和关联作品补齐。
			err = nil
		}
	case dossierAskAvatar:
		search, err = answered(lib.src.Search(ask.name, music.SearchArtists, 0))
	case dossierAskTracks:
		search, err = answered(lib.src.Search(ask.name, music.SearchTracks, 0))
	}
	a.post(func() {
		e.busy = false
		if !a.dossierCurrent(lib, tr.ID, e) {
			return // 迟到的回答不写进新页面
		}
		if err != nil {
			// 接口异常、登录或配置失败都只停在这里：不弹登录框，也不把页面带走。
			e.failed = true
			bump(a.pageRev)
			return
		}
		nextTr, nextWorks := tr, works
		e.apply(lib, tr, works, ask, album, credits, search)
		if ask.kind == dossierAskAlbum {
			// 专辑可能一次补齐词曲和关联作品，只在这一步重算后续缺项。
			nextTr, nextWorks = lib.songDossier(tr)
		}
		bump(a.pageRev)
		a.dossierQueue(lib, nextTr, nextWorks, e, collabAvatarGap)
	})
}

// apply 把一次回答落进记录：只认同 ID 同源的内容；没有内容也记为问过，不再重发。
func (e *dossierExtra) apply(lib *library, tr music.Track, works []dossierWork, ask dossierAsk, album *music.AlbumPage, credits *music.WorkCredits, search *music.SearchResult) {
	switch ask.kind {
	case dossierAskAlbum:
		e.albumDone = true
		// 专辑页必须就是问的那张：ID 空的、换了 ID 的都不算这份档案的资料。
		if album != nil && album.Album.ID != "" && album.Album.ID == ask.id {
			e.album = &music.AlbumPage{Album: album.Album, Tracks: dossierSameSource(lib, album.Tracks)}
		}
	case dossierAskLyrics:
		e.lyricsDone = true
		e.credits = credits
	case dossierAskAvatar:
		var url string
		for _, got := range search.Artists {
			if got.ID != "" && got.ID == ask.id {
				url = got.ImageURL
				break
			}
		}
		if e.avatars == nil {
			e.avatars = map[string]string{}
		}
		// 搜到但没有同 ID 的人：记空值当作无图，接着排下一位，不拿同名别人的图顶替。
		e.avatars[ask.id] = url
	case dossierAskTracks:
		e.tracksDone = true
		e.tracks = dossierArtistWorks(lib, tr, works, search.Tracks)
	}
}

// next 按固定顺序给出下一个该发的请求：专辑、歌词署名、头像、歌手作品。
// 已经载入的专辑页直接用，不再发请求。
func (e *dossierExtra) next(lib *library, tr music.Track, works []dossierWork) (dossierAsk, bool) {
	if !e.albumDone && tr.Album.ID != "" && lib.can("album") && dossierLacksAlbum(tr, works) {
		if d := lib.albums[tr.Album.ID]; d != nil && d.album != nil && d.album.Album.ID == tr.Album.ID {
			// 只读已载入的缓存，不写回去。
			e.albumDone = true
			e.album = &music.AlbumPage{Album: d.album.Album, Tracks: dossierSameSource(lib, d.album.Tracks)}
		} else {
			return dossierAsk{kind: dossierAskAlbum, id: tr.Album.ID}, true
		}
	}
	if !e.lyricsDone && lib.can("lyrics") && dossierLacksCredits(tr) {
		return dossierAsk{kind: dossierAskLyrics, id: tr.ID}, true
	}
	if id, name, ok := e.nextAvatar(lib, tr); ok {
		return dossierAsk{kind: dossierAskAvatar, id: id, name: name}, true
	}
	if !e.tracksDone && len(works) < dossierWantedWorks && canSearchKind(lib, music.SearchTracks) {
		if name := dossierArtistName(tr); name != "" {
			return dossierAsk{kind: dossierAskTracks, name: name}, true
		}
	}
	return dossierAsk{}, false
}

// nextAvatar 给出下一个缺头像的歌手：主唱优先，最多查三位，同 ID 只查一次。
func (e *dossierExtra) nextAvatar(lib *library, tr music.Track) (id, name string, ok bool) {
	if len(e.avatars) >= dossierMaxAvatars || !canSearchKind(lib, music.SearchArtists) {
		return "", "", false
	}
	lists := [][]music.Artist{tr.Artists}
	if tr.Credits != nil {
		lists = append(lists, tr.Credits.Writers, tr.Credits.Producers)
	}
	seen := map[string]bool{}
	for _, list := range lists {
		for _, ar := range list {
			name := strings.TrimSpace(ar.Name)
			if ar.ID == "" || name == "" || ar.ImageURL != "" || seen[ar.ID] {
				continue
			}
			// 已载入的歌手页里就有这张图：直接用缓存，不为它发请求。
			if d := lib.artists[ar.ID]; d != nil && d.page != nil && d.page.Artist.ID == ar.ID && d.page.Artist.ImageURL != "" {
				continue
			}
			seen[ar.ID] = true
			if _, asked := e.avatars[ar.ID]; asked {
				continue
			}
			return ar.ID, name, true
		}
	}
	return "", "", false
}

// dossierLacksAlbum 报告专辑这一项还缺什么：发行日、封面，或一首关联作品都没有。
func dossierLacksAlbum(tr music.Track, works []dossierWork) bool {
	return tr.Album.Released == "" || tr.Album.ImageURL == "" || len(works) == 0
}

// dossierLacksCredits 报告词曲或制作署名是否还缺；缺的才去问歌词。
func dossierLacksCredits(tr music.Track) bool {
	return tr.Credits == nil || len(tr.Credits.Writers) == 0 || len(tr.Credits.Producers) == 0
}

// dossierArtistName 只从有 ID 的歌手中选真实名字，搜索结果才有机会按 ID 核实。
func dossierArtistName(tr music.Track) string {
	for _, ar := range tr.Artists {
		if ar.ID != "" {
			if name := strings.TrimSpace(ar.Name); name != "" {
				return name
			}
		}
	}
	return ""
}

// dossierSameSource 只留本音源、有 ID、不是节目的行；别的音源的答案不混进这份档案。
func dossierSameSource(lib *library, tracks []music.Track) []music.Track {
	out := make([]music.Track, 0, len(tracks))
	for _, t := range tracks {
		if t.ID == "" || t.ShowID != "" || (t.Source != "" && t.Source != lib.id) {
			continue
		}
		out = append(out, t)
	}
	return out
}

// dossierArtistWorks 只留搜索首屏里署名有同 ID 的人、且同源的歌曲：按名字找回来的同名歌不算。
func dossierArtistWorks(lib *library, tr music.Track, works []dossierWork, found []music.Track) []music.Track {
	people := dossierPeople(&tr)
	seen := map[string]bool{tr.ID: true}
	for _, w := range works {
		seen[w.track.ID] = true
	}
	var out []music.Track
	for i := range found {
		t := found[i]
		if t.ID == "" || t.ShowID != "" || (t.Source != "" && t.Source != lib.id) || seen[t.ID] {
			continue
		}
		if _, _, ok := sharedDossierPerson(&t, people); !ok {
			continue
		}
		seen[t.ID] = true
		out = append(out, t)
		if len(out) == maxDossierWorks {
			break
		}
	}
	return out
}

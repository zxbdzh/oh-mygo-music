package app

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 档案页的探索入口只按本音源的能力出现：相似歌曲只跳转；其他版本点开才向本音源要一次候选。
// 候选只用来打开下一份档案：不播放、不改队列、不写搜索记录，也不发任何自动请求。

// maxDossierVersions 是档案内展开的候选上限：够挑版本，又不把档案撑成长列表。
const maxDossierVersions = 5

// dossierVersionsState 是一首歌「其他版本」的一次按需查询：属于哪个音源、哪一代页面、哪首歌。
// dead 表示这份查询已作废（页面换过），迟到的回答和再次渲染都不再认它。
type dossierVersionsState struct {
	lib    *library
	seed   music.Track
	epoch  uint64
	dead   bool
	open   bool // 入口已点开，候选区展开
	busy   bool
	err    string
	tracks []music.Track
}

// dossierVersionsOf 取这首歌当前的候选查询；换了音源、换代或换了歌的记录整个不算。
func dossierVersionsOf(lib *library, tr music.Track) *dossierVersionsState {
	if lib == nil || lib.dossierExtras == nil {
		return nil
	}
	e := lib.dossierExtras[tr.ID]
	if e == nil || !dossierVersionsLive(lib, tr, e.versions) {
		return nil
	}
	return e.versions
}

// dossierVersionsLive 报告这份查询是不是这首歌、这个音源、这一代页面记下的那一份。
func dossierVersionsLive(lib *library, tr music.Track, st *dossierVersionsState) bool {
	if lib == nil || lib.dossierExtras == nil || st == nil || st.dead {
		return false
	}
	e := lib.dossierExtras[tr.ID]
	return e != nil && e.versions == st && st.lib == lib && st.seed.ID == tr.ID && st.epoch == lib.pageEpoch
}

// dossierExplore 是档案页的探索入口：相似歌曲和其他版本，按音源能力给，窄窗换行也点得到。
func (a *app) dossierExplore(tr music.Track) {
	lib := a.songDossierLib(&tr)
	if lib == nil || tr.ShowID != "" {
		return
	}
	similar := lib.can("similar")
	versions := a.dossierVersionsSource(lib, tr) != dossierVersionsNone
	if !similar && !versions {
		return
	}
	p := a.pal
	ui.Column().Key("dossier-explore").Style(style.Gap(8), style.Margin(10, 0, 0, 0), style.AlignSelf(style.Start), style.MinWidth(0)).Children(func() {
		ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
			if similar {
				pillButton(iconSimilar, T("Similar Songs"), p.subtle, p.text).Key("dossier-similar").Label(T("Similar Songs")).
					Style(style.Height(30), style.Padding(0, 10)).OnClick(func() { a.openSimilar(lib, tr) })
			}
			if versions {
				pillButton(iconAlbum, T("Other versions"), p.subtle, p.text).Key("dossier-versions").Label(T("Other versions")).
					Style(style.Height(30), style.Padding(0, 10)).OnClick(func() { a.askDossierVersions(lib, tr) })
			}
		})
		// 候选区跟着页面重建刷新：点开、失败和结果回来都只 bump 页面修订号。
		if st := dossierVersionsOf(lib, tr); st != nil && st.open {
			a.dossierVersionList(st)
		}
	})
}

// dossierVersionList 是入口下方展开的候选区：查询中、失败或没有结果都只在本区说明。
func (a *app) dossierVersionList(st *dossierVersionsState) {
	p := a.pal
	note := func(text string) {
		ui.Text(text).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
	}
	ui.Column().Key("dossier-version-list").Style(style.Gap(2), style.MinWidth(0)).Children(func() {
		switch {
		case st.busy:
			note(T("Loading…"))
		case st.err != "":
			note(st.err)
			// 失败只留一次手动重试，不自动再问。
			actionButton(T("Retry")).Key("dossier-versions-retry").OnClick(func() { a.askDossierVersions(st.lib, st.seed) })
		case len(st.tracks) == 0:
			note(T("Nothing found"))
		}
		for i := range st.tracks {
			tr := st.tracks[i]
			ui.ButtonBase().Key("dossier-version-"+tr.ID).Label(tr.Name).
				Style(style.Align(style.Center), style.Gap(10), style.Padding(4, 8), style.Radius(8), style.Hover(style.Background(p.hover))).
				OnClick(func() { a.openSongDossier(tr) }).
				Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(tr.Name).Style(style.FontSize(13), style.SingleLine(true)).TooltipTruncated()
						if meta := dossierVersionMeta(tr); meta != "" {
							ui.Text(meta).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
						}
					})
					// 轻量箭头只提示这一行点开的是下一份档案。
					ui.Icon(iconForward).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(p.faint))
				})
		}
	})
}

// dossierVersionMeta 是候选的次要信息：歌手和专辑，都没有就不写。
func dossierVersionMeta(tr music.Track) string {
	meta := artistNames(tr.Artists)
	if tr.Album.Name != "" {
		if meta != "" {
			meta += " · "
		}
		meta += tr.Album.Name
	}
	return meta
}

// 其他版本的两种来路：音源自己指出的版本，和本音源按歌名搜回来的版本。
const (
	dossierVersionsNone = iota
	dossierVersionsFinder
	dossierVersionsSearch
)

// dossierVersionsSource 报告这首歌的候选从哪里来：放不了又正好有版本指引的曲目问音源自己，
// 其余按标题主干加歌手在本音源搜；两者都没有就不给入口。
func (a *app) dossierVersionsSource(lib *library, tr music.Track) int {
	if src, finder := a.alternativeSource(&tr); finder != nil && src == lib && tr.Unavailable {
		return dossierVersionsFinder
	}
	// 普通搜索按歌手 ID 核实候选，没有可核实歌手的歌不给一个必然无效的入口。
	if canSearchKind(lib, music.SearchTracks) && dossierArtistName(tr) != "" && dossierVersionQuery(tr) != "" {
		return dossierVersionsSearch
	}
	return dossierVersionsNone
}

// askDossierVersions 是手动要一次候选：正在查时不重复发，失败后只有再点才重试。
func (a *app) askDossierVersions(lib *library, tr music.Track) {
	if lib == nil {
		return
	}
	by := a.dossierVersionsSource(lib, tr)
	query := dossierVersionQuery(tr)
	if by == dossierVersionsNone || (by == dossierVersionsSearch && query == "") {
		return
	}
	st := dossierVersionsOf(lib, tr)
	if st == nil {
		st = &dossierVersionsState{lib: lib, epoch: lib.pageEpoch}
		dossierExtraOf(lib, tr).versions = st
	}
	if st.busy {
		return
	}
	_, finder := a.alternativeSource(&tr)
	st.seed, st.open, st.busy, st.err, st.tracks = tr, true, true, "", nil
	bump(a.pageRev)
	go func() {
		var (
			found []music.Track
			err   error
		)
		if by == dossierVersionsFinder {
			found, err = finder.Alternatives(tr.ID)
		} else {
			var res *music.SearchResult
			// 直接问音源，不走搜索页：查询不留在搜索记录里，也不写 lib.searches。
			res, err = answered(lib.src.Search(query, music.SearchTracks, 0))
			if err == nil {
				found = res.Tracks
			}
		}
		a.post(func() {
			if !a.dossierVersionsCurrent(st) {
				// 页面已换：这份查询整个作废，busy 也清掉，回来时从头开始。
				st.dead, st.busy = true, false
				if e := lib.dossierExtras[st.seed.ID]; e != nil && e.versions == st {
					e.versions = nil
				}
				return
			}
			st.busy = false
			if err != nil {
				// 只在本区说明失败，不弹登录框，也不把页面带走。
				a.sourceResult(lib, "Search", err)
				st.err = T("Couldn't load other versions")
			} else {
				st.tracks = dossierOtherVersions(lib, tr, found, by == dossierVersionsSearch)
			}
			bump(a.pageRev)
		})
	}()
}

// dossierVersionsCurrent 报告这份查询是不是当前页正在等的那一份：换页、换代或换了音源都不算。
func (a *app) dossierVersionsCurrent(st *dossierVersionsState) bool {
	if st == nil || st.dead || a.library == nil {
		return false
	}
	return a.libraryCurrent(st.lib, st.epoch) && a.library == st.lib && dossierVersionsLive(st.lib, st.seed, st) &&
		a.route.page == pageSongDossier && a.route.src == st.lib.id && a.route.id == st.seed.ID
}

// dossierVersionQuery 是本音源搜索用的词：标题主干加歌手，版本后缀不参与查询。
func dossierVersionQuery(tr music.Track) string {
	stem, _ := playbackTitle(tr.Name)
	return strings.TrimSpace(stem + " " + tr.ArtistNames())
}

// dossierOtherVersions 只留本音源里这首歌放得了的其他版本：播放标题的主干相同、歌手相同、
// ID 不与种子冲突；节目、别的音源和同名的重复行都不列。搜索回来的候选还须歌手 ID 逐个对得上，
// 同名不同 ID 的人不算这首歌的版本。
func dossierOtherVersions(lib *library, seed music.Track, found []music.Track, strictArtists bool) []music.Track {
	stem, _ := playbackTitle(seed.Name)
	stem = strings.TrimSpace(stem)
	if stem == "" || len(seed.Artists) == 0 {
		return nil
	}
	out := make([]music.Track, 0, maxDossierVersions)
	seen := map[string]bool{seed.ID: true}
	for i := range found {
		t := found[i]
		if t.ID == "" || t.ShowID != "" || t.Unavailable || seen[t.ID] || strings.TrimSpace(t.Name) == "" {
			continue
		}
		if t.Source != "" && t.Source != lib.id {
			continue
		}
		// 名字与种子完全相同的只是同一首歌又列了一次；主干不同的歌不算版本。
		if t.Name == seed.Name {
			continue
		}
		if name, _ := playbackTitle(t.Name); !strings.EqualFold(strings.TrimSpace(name), stem) {
			continue
		}
		if !sameArtists(seed.Artists, t.Artists) {
			continue
		}
		if strictArtists && !dossierSameArtistIDs(seed.Artists, t.Artists) {
			continue
		}
		seen[t.ID] = true
		t.Source = lib.id // 答案可能省略来源，打开候选档案时仍按本音源算。
		out = append(out, t)
		if len(out) == maxDossierVersions {
			break
		}
	}
	return out
}

// dossierSameArtistIDs 报告两边的歌手 ID 集合是否完全一致：搜索回来的候选只有名字相同、
// ID 对不上的一律不算这首歌的版本。
func dossierSameArtistIDs(seed, got []music.Artist) bool {
	ids := func(list []music.Artist) map[string]bool {
		out := map[string]bool{}
		for _, ar := range list {
			if ar.ID != "" {
				out[ar.ID] = true
			}
		}
		return out
	}
	x, y := ids(seed), ids(got)
	if len(x) == 0 || len(x) != len(y) {
		return false
	}
	for id := range x {
		if !y[id] {
			return false
		}
	}
	return true
}

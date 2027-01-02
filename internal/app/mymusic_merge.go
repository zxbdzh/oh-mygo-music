package app

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
)

// 基线只含 Android 能往返的字段。可携带文件中的专辑 ID、网页及本机禁播标记不参与差异计算。
func (t mmTrack) wire() mmTrack {
	t.Key = t.key()
	t.AlbumID, t.Link, t.Unavailable = "", "", false
	t.Extra = mmSafeExtra(t.Extra)
	return t
}

func (m mmLibrary) wire() mmLibrary {
	out := mmLibrary{Lists: []mmList{}, Favorites: []mmFavorite{}}
	for _, l := range m.Lists {
		l.Source, l.Kind = nil, ""
		tracks := make([]mmTrack, len(l.Tracks))
		for i, t := range l.Tracks {
			tracks[i] = t.wire()
		}
		l.Tracks = tracks
		out.Lists = append(out.Lists, l)
	}
	for _, f := range m.Favorites {
		if f.Track != nil {
			t := f.Track.wire()
			f.Track = &t
		}
		out.Favorites = append(out.Favorites, f)
	}
	return out
}

func mmWireTrack(t mmTrack) bool {
	return t.valid() && t.Key == t.key() && t.Cover == mmPublic(t.Cover) && t.Link == "" && t.AlbumID == "" && !t.Unavailable && maps.Equal(t.Extra, mmSafeExtra(t.Extra)) && (t.Ext == "" || mmID(t.Ext))
}

func (m mmLibrary) valid() bool {
	ids := map[string]bool{}
	for _, p := range m.Lists {
		if p.Bound != nil || !mmID(p.ID) || ids[p.ID] || strings.TrimSpace(p.Name) == "" || !mmDate(p.Created) || !mmDate(p.Updated) || p.Deleted != "" && (!mmDate(p.Deleted) || len(p.Tracks) != 0) || p.Kind != "" || p.Source != nil || p.Tracks == nil {
			return false
		}
		ids[p.ID] = true
		seen := map[string]bool{}
		for _, t := range p.Tracks {
			if !mmWireTrack(t) || seen[t.Key] {
				return false
			}
			seen[t.Key] = true
		}
	}
	seen := map[string]bool{}
	for _, f := range m.Favorites {
		provider, id, ok := strings.Cut(f.Key, ":")
		if !ok || !mmOnline(provider) || !mmID(id) || seen[f.Key] || !mmDate(f.Added) {
			return false
		}
		seen[f.Key] = true
		if f.Deleted != "" {
			if !mmDate(f.Deleted) || f.Track != nil {
				return false
			}
		} else if f.Track == nil || !mmWireTrack(*f.Track) || f.Track.Key != f.Key {
			return false
		}
	}
	return true
}

// 同步拉回后恢复文件专属元数据，按歌单和歌曲身份匹配，绝不按曲名猜测。
func (m mmLibrary) enrich(local mmLibrary) mmLibrary {
	out := m.copy()
	lists := map[string]mmList{}
	for _, l := range local.Lists {
		lists[l.ID] = l
	}
	enrich := func(t, old mmTrack) mmTrack {
		t.Link, t.AlbumID, t.Unavailable = old.Link, old.AlbumID, old.Unavailable
		return t
	}
	for i, p := range out.Lists {
		prev := lists[p.ID]
		p.Source = prev.Source
		tracks := map[string]mmTrack{}
		for _, t := range prev.Tracks {
			tracks[t.key()] = t
		}
		p.Tracks = slices.Clone(p.Tracks)
		for j, t := range p.Tracks {
			p.Tracks[j] = enrich(t, tracks[t.key()])
		}
		out.Lists[i] = p
	}
	fav := map[string]mmTrack{}
	for _, f := range local.Favorites {
		if f.Track != nil {
			fav[f.Key] = *f.Track
		}
	}
	for i, f := range out.Favorites {
		if f.Track != nil {
			tr := enrich(*f.Track, fav[f.Key])
			out.Favorites[i].Track = &tr
		}
	}
	return out
}

func mmSameList(x, y mmList) bool {
	return x.ID == y.ID && x.Name == y.Name && x.Deleted == y.Deleted && slices.EqualFunc(x.Tracks, y.Tracks, func(a, b mmTrack) bool { return a.Key == b.Key && a.Title == b.Title && a.Artist == b.Artist })
}

func mmSameFav(x, y mmFavorite) bool {
	if x.Key != y.Key || x.Added != y.Added || x.Deleted != y.Deleted {
		return false
	}
	if x.Track == nil || y.Track == nil {
		return x.Track == y.Track
	}
	return x.Track.Title == y.Track.Title && x.Track.Artist == y.Track.Artist
}

func (f mmFavorite) change() int64 {
	when := f.Deleted
	if when == "" {
		when = f.Added
	}
	d, _ := time.Parse(time.RFC3339Nano, when)
	return d.UnixMilli()
}

type mmConflict struct{ Here, There mmList }
type mmPlan struct {
	Remote            mmLibrary
	Result            mmLibrary
	Conflicts         []mmConflict
	Revision, Binding string
	Create, ReadOnly  bool
	Changes, Deletes  []string
}

func mmIndex[T any](items []T, key func(T) string) map[string]T {
	out := map[string]T{}
	for _, item := range items {
		out[key(item)] = item
	}
	return out
}

// 远端缺一整行可能是截断、旧备份或切换账号。只接受有 deletedAt 的明确删除。
func mmMerge(base, local, remote mmLibrary, choices map[string]string, now string) (mmPlan, error) {
	p := mmPlan{Remote: remote, Result: mmLibrary{Lists: []mmList{}, Favorites: []mmFavorite{}}}
	missing := errors.New(T("Sync stopped because records disappeared without deletion markers. The drive may have been restored from a backup."))
	id := func(l mmList) string { return l.ID }
	b, l, r := mmIndex(base.Lists, id), mmIndex(local.Lists, id), mmIndex(remote.Lists, id)
	for k := range b {
		if l[k].ID == "" || r[k].ID == "" {
			return p, missing
		}
	}
	for _, item := range slices.Concat(local.Lists, remote.Lists) {
		k := item.ID
		x, y, z := l[k], r[k], b[k]
		if x.ID == "" && y.ID == "" {
			continue
		}
		delete(l, k)
		delete(r, k)
		chosen := x
		switch {
		case mmSameList(x, y), mmSameList(x, z):
			chosen = y
		case mmSameList(y, z):
		default:
			p.Conflicts = append(p.Conflicts, mmConflict{x, y})
			switch choices[k] {
			case "remote":
				chosen = y
			case "local":
			case "merge":
				if x.Deleted != "" {
					chosen = y
				} else if y.Deleted == "" {
					chosen.Tracks = mmUnion(x.Tracks, y.Tracks, func(k string) string { return k })
					chosen.Updated = now
				}
			default:
				continue
			}
		}
		if !mmSameList(chosen, x) || !mmSameList(chosen, y) {
			direction := T("Download")
			if !mmSameList(chosen, y) {
				direction = T("Upload")
				// Android 的冲突签名忽略封面、专辑和 extra。本机改曲序时，保留对端补全的元数据。
				if len(y.Tracks) > 0 && len(chosen.Tracks) > 0 {
					other := mmIndex(y.Tracks, func(t mmTrack) string { return t.Key })
					chosen.Tracks = slices.Clone(chosen.Tracks)
					for i, t := range chosen.Tracks {
						if remote, ok := other[t.Key]; ok && remote.Title == t.Title && remote.Artist == t.Artist {
							chosen.Tracks[i] = remote
						}
					}
				}
			}
			if chosen.Deleted != "" {
				p.Deletes = append(p.Deletes, Tf("%s · Delete playlist · %s", direction, chosen.Name))
			} else {
				p.Changes = append(p.Changes, Tf("%s · %s · %d songs", direction, chosen.Name, len(chosen.Tracks)))
				// 歌单还在也可能移除曲目，等量替换时只展示首数会掩盖丢歌风险。
				kept := mmIndex(chosen.Tracks, func(t mmTrack) string { return t.Key })
				for i, before := range []mmList{x, y} {
					removed := 0
					for _, tr := range before.Tracks {
						if _, ok := kept[tr.Key]; !ok {
							removed++
						}
					}
					if removed > 0 {
						p.Deletes = append(p.Deletes, Tf("%s · Remove from %s · %d songs", []string{T("Local"), T("Drive")}[i], before.Name, removed))
					}
				}
			}
		}
		p.Result.Lists = append(p.Result.Lists, chosen)
	}
	key := func(f mmFavorite) string { return f.Key }
	bf, lf, rf := mmIndex(base.Favorites, key), mmIndex(local.Favorites, key), mmIndex(remote.Favorites, key)
	for k := range bf {
		if lf[k].Key == "" || rf[k].Key == "" {
			return p, missing
		}
	}
	for _, item := range slices.Concat(local.Favorites, remote.Favorites) {
		k := item.Key
		x, y, z := lf[k], rf[k], bf[k]
		if x.Key == "" && y.Key == "" {
			continue
		}
		delete(lf, k)
		delete(rf, k)
		chosen := x
		if mmSameFav(x, y) || mmSameFav(x, z) || !mmSameFav(y, z) && y.change() > x.change() {
			chosen = y
		}
		if !mmSameFav(x, y) {
			direction := T("Download")
			if !mmSameFav(chosen, y) {
				direction = T("Upload")
			}
			if chosen.Deleted != "" {
				p.Deletes = append(p.Deletes, Tf("%s · Remove from favorites · %s", direction, k))
			} else {
				p.Changes = append(p.Changes, Tf("%s · Add to favorites · %s", direction, chosen.Track.Title))
			}
		}
		p.Result.Favorites = append(p.Result.Favorites, chosen)
	}
	return p, nil
}

func (p mmPlan) needsWrite() bool {
	// Android 的签名不比较歌单之间的排列，避免仅因行序不同反复 PUT。
	id := func(l mmList) string { return l.ID }
	key := func(f mmFavorite) string { return f.Key }
	return p.Create || !maps.EqualFunc(mmIndex(p.Remote.Lists, id), mmIndex(p.Result.Lists, id), mmSameList) || !maps.EqualFunc(mmIndex(p.Remote.Favorites, key), mmIndex(p.Result.Favorites, key), mmSameFav)
}

// 回退只恢复内容，保留最近同步基线。新增过的远端记录需生成反向墓碑，下一次预览确认后才会上传。
func (s mmStore) rollback(now string) mmLibrary {
	out := s.Previous.copy()
	if s.Base == nil {
		return out
	}
	lists := mmIndex(out.Lists, func(l mmList) string { return l.ID })
	fav := mmIndex(out.Favorites, func(f mmFavorite) string { return f.Key })
	for _, l := range s.Base.Lists {
		if _, ok := lists[l.ID]; !ok {
			l.Deleted, l.Updated, l.Tracks = now, now, []mmTrack{}
			out.Lists = append(out.Lists, l)
		}
	}
	for _, f := range s.Base.Favorites {
		if _, ok := fav[f.Key]; !ok {
			f.Deleted, f.Track = now, nil
			out.Favorites = append(out.Favorites, f)
		}
	}
	return out
}

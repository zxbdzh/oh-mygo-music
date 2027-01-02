package app

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"mygo-music/internal/listening"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

const mmSuffix = ".mymusic.json"
const mmFavorites = "favorites"
const mmLimit = 64 << 20

// 文件来源只作说明，不转换成 Android 的 link（绑定后可能自动覆盖曲目）。
type mmSource struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
}

type mmTrack struct {
	Key         string            `json:"key,omitempty"`
	Provider    string            `json:"provider"`
	ID          string            `json:"id"`
	Title       string            `json:"title"`
	Artist      string            `json:"artist"`
	Album       string            `json:"album"`
	AlbumID     string            `json:"albumId,omitempty"`
	Duration    int               `json:"durationSec"`
	Cover       string            `json:"cover,omitempty"`
	Link        string            `json:"link,omitempty"`
	Extra       map[string]string `json:"extra,omitempty"`
	Ext         string            `json:"ext,omitempty"`
	Unavailable bool              `json:"unavailable,omitempty"`
}

type mmList struct {
	Bound   *struct{} `json:"link,omitempty"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind,omitempty"`
	Created string    `json:"createdAt,omitempty"`
	Source  *mmSource `json:"source,omitempty"`
	Tracks  []mmTrack `json:"tracks"`
	ID      string    `json:"id,omitempty"`
	Updated string    `json:"updatedAt,omitempty"`
	Deleted string    `json:"deletedAt,omitempty"`
}

type mmFile struct {
	Type     string   `json:"type"`
	Version  int      `json:"version"`
	Exported string   `json:"exportedAt"`
	App      string   `json:"app"`
	Lists    []mmList `json:"playlists"`
}

type mmFavorite struct {
	Key     string   `json:"key"`
	Added   string   `json:"addedAt"`
	Deleted string   `json:"deletedAt,omitempty"`
	Track   *mmTrack `json:"track,omitempty"`
}

type mmLibrary struct {
	Lists     []mmList     `json:"playlists"`
	Favorites []mmFavorite `json:"favorites"`
}

type mmStore struct {
	Version  int
	Current  mmLibrary
	Previous *mmLibrary
	Binding  string
	Base     *mmLibrary
}

func mmNow() string        { return time.Now().UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano) }
func mmDate(v string) bool { _, err := time.Parse(time.RFC3339Nano, v); return err == nil }
func mmID(s string) bool {
	return s != "" && len(s) <= 1024 && !strings.ContainsAny(s, `/\?#@&=`) && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) < 0
}

func mmOnline(s string) bool {
	return mmID(s) && !strings.EqualFold(s, local.ID) && s != listening.Source && !strings.Contains(s, ":")
}

func mmPublic(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" || strings.ContainsAny(s, `?#\`) {
		return ""
	}
	return s
}

func mmSafeExtra(extra map[string]string) map[string]string {
	var out map[string]string
	for k, v := range extra {
		switch k {
		case "audio_id", "copyright_id", "hash", "album_id", "songmid", "mid", "vid", "subsonic_cover", "mbid", "isrc", "track", "disc", "year":
			if mmID(v) {
				if out == nil {
					out = map[string]string{}
				}
				out[k] = v
			}
		}
	}
	return out
}

func (t mmTrack) valid() bool {
	return mmOnline(t.Provider) && mmID(t.ID) && t.Duration >= 0 && t.Duration <= 2147483647
}

func (t mmTrack) key() string { return t.Provider + ":" + t.ID }

// Android 只在导入比较时忽略酷狗 hash 的大小写，同步身份和导出原值不变。
func mmImportKey(key string) string {
	if strings.HasPrefix(key, "kugou:") {
		return strings.ToLower(key)
	}
	return key
}

func mmNameKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

func (t mmTrack) portable() mmTrack {
	t.Key, t.Ext = "", ""
	t.Link, t.Cover, t.Extra = mmPublic(t.Link), mmPublic(t.Cover), mmSafeExtra(t.Extra)
	if !mmID(t.AlbumID) {
		t.AlbumID = ""
	}
	return t
}

func mmSong(provider string, tr music.Track) mmTrack {
	if tr.Source != "" {
		provider = tr.Source
	}
	if tr.ShowID != "" {
		provider = ""
	}
	return mmTrack{Provider: provider, ID: tr.ID, Title: tr.Name, Artist: tr.ArtistNames(), Album: tr.Album.Name, AlbumID: tr.Album.ID, Duration: max(0, int(tr.Duration/1000)), Cover: tr.Album.ImageURL, Link: tr.URL, Unavailable: tr.Unavailable}.portable()
}

func (a *app) mmPlayable(t mmTrack) music.Track {
	lib := a.libOf(t.Provider)
	tr := music.Track{Source: t.Provider, ID: t.ID, Name: t.Title, Duration: int64(t.Duration) * 1000, Album: music.Album{ID: t.AlbumID, Name: t.Album, ImageURL: t.Cover}, URL: t.Link}
	if t.Artist != "" {
		tr.Artists = []music.Artist{{Name: t.Artist}}
	}
	tr.Unavailable = t.Unavailable || lib == nil || !lib.can("stream") || lib.needsSetup || lib.needsSignIn
	return tr
}

func mmRead(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New(T("Could not read the file or it is too large"))
	}
	return b, nil
}

func mmReadFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return mmRead(f, mmLimit)
}

// 缺插件仍有有效身份，只有格式错误、本地曲目和重复项跳过并计数。
func mmDecode(b []byte) ([]mmList, int, error) {
	var f struct {
		Type      string
		Version   int
		Playlists []json.RawMessage
	}
	if len(b) > mmLimit || !utf8.Valid(b) || json.Unmarshal(b, &f) != nil || f.Type != "mymusic.playlists" || f.Version != 1 || f.Playlists == nil {
		return nil, 0, errors.New(T("Select a mymusic.playlists v1 file"))
	}
	var lists []mmList
	skipped := 0
	for _, raw := range f.Playlists {
		var p struct {
			Name, Kind, CreatedAt string
			Source                *mmSource
			Tracks                []json.RawMessage
		}
		if json.Unmarshal(raw, &p) != nil || p.Tracks == nil || p.Kind != "" && p.Kind != "playlist" && p.Kind != mmFavorites {
			return nil, 0, errors.New(T("Unsupported playlist structure or type"))
		}
		l := mmList{Name: strings.TrimSpace(p.Name), Kind: p.Kind, Source: p.Source, Tracks: []mmTrack{}}
		if l.Name == "" {
			l.Name = T("Untitled Playlist")
		}
		if mmDate(p.CreatedAt) {
			l.Created = p.CreatedAt
		}
		if l.Source != nil && (!mmOnline(l.Source.Provider) || !mmID(l.Source.ID)) {
			l.Source = nil
		}
		seen := map[string]bool{}
		for _, entry := range p.Tracks {
			var t mmTrack
			if json.Unmarshal(entry, &t) != nil || !t.valid() || seen[mmImportKey(t.key())] {
				skipped++
				continue
			}
			seen[mmImportKey(t.key())] = true
			l.Tracks = append(l.Tracks, t.portable())
		}
		lists = append(lists, l)
	}
	return lists, skipped, nil
}

func mmEncode(lists []mmList) ([]byte, error) {
	file := mmFile{Type: "mymusic.playlists", Version: 1, Exported: mmNow(), App: "Oh MyGO Music"}
	for _, p := range lists {
		if p.Deleted != "" {
			continue
		}
		l := mmList{Name: p.Name, Kind: "playlist", Source: p.Source, Created: p.Created, Tracks: []mmTrack{}}
		if p.Kind == mmFavorites {
			l.Kind = mmFavorites
		}
		seen := map[string]bool{}
		for _, t := range p.Tracks {
			if !t.valid() {
				return nil, errors.New(T("Export stopped because a song is offline or has an invalid ID"))
			}
			if !seen[t.key()] {
				seen[t.key()] = true
				l.Tracks = append(l.Tracks, t.portable())
			}
		}
		file.Lists = append(file.Lists, l)
	}
	b, err := json.Marshal(file)
	if err != nil || len(b) > mmLimit || len(file.Lists) == 0 {
		return nil, errors.New(T("No playlists to export or the file is too large"))
	}
	return b, nil
}

func (m mmLibrary) visible() []mmList {
	fav := mmList{Name: T("My Favorites"), Kind: mmFavorites}
	for _, f := range m.Favorites {
		if f.Deleted == "" && f.Track != nil {
			fav.Tracks = append(fav.Tracks, *f.Track)
		}
	}
	out := []mmList{fav}
	for _, l := range m.Lists {
		if l.Deleted == "" {
			out = append(out, l)
		}
	}
	return out
}

func (m mmLibrary) copy() mmLibrary {
	// 曲目与附加字段不可变，编辑时只复制被修改的容器。
	return mmLibrary{Lists: slices.Clone(m.Lists), Favorites: slices.Clone(m.Favorites)}
}

func (m mmLibrary) named(name string) int {
	key := mmNameKey(name)
	for i, l := range m.Lists {
		if l.Deleted == "" && mmNameKey(l.Name) == key {
			return i
		}
	}
	return -1
}

func mmUnion(first, second []mmTrack, key func(string) string) []mmTrack {
	out := slices.Clone(first)
	seen := map[string]bool{}
	for _, t := range first {
		seen[key(t.key())] = true
	}
	for _, t := range second {
		if !seen[key(t.key())] {
			out = append(out, t)
			seen[key(t.key())] = true
		}
	}
	return out
}

func (m *mmLibrary) add(l mmList, separate bool, now string) {
	if l.Kind == mmFavorites && !separate {
		index := map[string]int{}
		for i, f := range m.Favorites {
			index[mmImportKey(f.Key)] = i
		}
		for _, t := range l.Tracks {
			f := mmFavorite{Key: t.key(), Added: now, Track: &t}
			key := mmImportKey(f.Key)
			if i, ok := index[key]; ok {
				if m.Favorites[i].Deleted != "" {
					// 重新收藏时沿用墓碑的原始身份，避免基线记录消失。
					f.Key = m.Favorites[i].Key
					_, t.ID, _ = strings.Cut(f.Key, ":")
					m.Favorites[i] = f
				}
				continue
			}
			index[key] = len(m.Favorites)
			m.Favorites = append(m.Favorites, f)
		}
		return
	}
	l.Name = strings.TrimSpace(l.Name)
	if i := m.named(l.Name); i >= 0 {
		if !separate {
			p := &m.Lists[i]
			p.Tracks = mmUnion(p.Tracks, l.Tracks, mmImportKey)
			p.Updated = now
			return
		}
		base := l.Name
		for n := 2; m.named(l.Name) >= 0; n++ {
			l.Name = fmt.Sprintf("%s（%d）", base, n)
		}
	}
	l.Kind, l.ID, l.Updated, l.Deleted = "", rand.Text(), now, ""
	if l.Created == "" {
		l.Created = now
	}
	l.Tracks = mmUnion([]mmTrack{}, l.Tracks, mmImportKey)
	m.Lists = append(m.Lists, l)
}

func (m *mmLibrary) remove(l mmList, index int, now string) {
	if l.Kind == mmFavorites {
		for i, f := range m.Favorites {
			if f.Key == l.Tracks[index].key() {
				f.Deleted, f.Track = now, nil
				m.Favorites[i] = f
				return
			}
		}
		return
	}
	for i, p := range m.Lists {
		if p.ID == l.ID {
			if index < 0 {
				p.Deleted, p.Tracks = now, []mmTrack{}
			} else {
				p.Tracks = slices.Delete(slices.Clone(p.Tracks), index, index+1)
			}
			p.Updated = now
			m.Lists[i] = p
			return
		}
	}
}

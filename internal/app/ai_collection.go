package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"mygo-music/internal/ai"
	"mygo-music/internal/music"
)

type playlistProfile struct {
	Source, Account, PlaylistID           string
	Genre, Mood, Language, Artists, Notes string
}

// 选择记录与手写偏好分开限量，日常加歌不能挤掉明确要求。
type collectionChoice struct {
	Source, Account, PlaylistID, PlaylistName string
	TrackID, TrackName, Artists               string
	Rejected                                  bool
}

const choiceLimit = 60

func (s *preferenceStore) profile(lib *library, id string) playlistProfile {
	for _, p := range s.profiles {
		if p.Source == lib.id && p.Account == lib.listener() && p.PlaylistID == id {
			return p
		}
	}
	return playlistProfile{Source: lib.id, Account: lib.listener(), PlaylistID: id}
}

func (s *preferenceStore) setProfile(p playlistProfile) bool {
	before := s.profiles
	s.profiles = slices.DeleteFunc(slices.Clone(before), func(old playlistProfile) bool {
		return old.Source == p.Source && old.Account == p.Account && old.PlaylistID == p.PlaylistID
	})
	if p.Genre != "" || p.Mood != "" || p.Language != "" || p.Artists != "" || p.Notes != "" {
		s.profiles = append(s.profiles, p)
	}
	if !s.save() {
		s.profiles = before
		return false
	}
	return true
}

// 同一首歌对同一歌单只留最后一次选择，撤销能覆盖之前的正反馈。
func (s *preferenceStore) setChoice(c collectionChoice, forget bool) bool {
	before := s.choices
	seen := 0
	if !forget {
		seen = 1
	}
	s.choices = slices.DeleteFunc(slices.Clone(before), func(old collectionChoice) bool {
		if old.Source != c.Source || old.Account != c.Account {
			return false
		}
		if old.TrackID == c.TrackID && old.PlaylistID == c.PlaylistID {
			return true
		}
		seen++
		return seen > choiceLimit
	})
	if !forget {
		s.choices = slices.Insert(s.choices, 0, c)
	}
	if !s.save() {
		s.choices = before
		return false
	}
	return true
}

func (s *preferenceStore) choicesFor(lib *library) []collectionChoice {
	var out []collectionChoice
	for _, c := range s.choices {
		if c.Source == lib.id && c.Account == lib.listener() {
			out = append(out, c)
		}
	}
	return out
}

func (p playlistProfile) description() string {
	var parts []string
	for _, field := range [][2]string{{"Genre", p.Genre}, {"Mood", p.Mood}, {"Language", p.Language}, {"Artists", p.Artists}, {"Listener requirements", p.Notes}} {
		if field[1] != "" {
			parts = append(parts, field[0]+": "+field[1])
		}
	}
	return strings.Join(parts, "; ")
}

// 在 UI 线程取快照，后台只访问音源方法和本次请求的数据。
type candidatePool struct {
	exclude   string
	source    music.Source
	fetch     bool
	smart     bool
	lists     []music.Playlist
	profiles  map[string]playlistProfile
	choices   []collectionChoice
	preferred string
}

func (a *app) candidatePool(lib *library, tr music.Track) candidatePool {
	pool := candidatePool{source: lib.src, fetch: len(lib.mine) == 0 && lib.can("playlists"), lists: slices.Clone(lib.mine), smart: a.settings.AISmartCollection}
	if !pool.smart {
		return pool
	}
	if a.aiPrefs != nil {
		pool.profiles = make(map[string]playlistProfile)
		for _, p := range a.aiPrefs.profiles {
			if p.Source == lib.id && p.Account == lib.listener() {
				pool.profiles[p.PlaylistID] = p
			}
		}
		if !a.settings.AIStopLearning {
			pool.choices = a.aiPrefs.choicesFor(lib)
		}
		for _, p := range a.aiPrefs.forListener(lib.id, lib.listener()) {
			if tr.ID != "" && p.TrackID == tr.ID && p.PlaylistID != "" {
				pool.preferred = p.PlaylistID
				break
			}
		}
	}
	lists := pool.lists
	pool.lists = lists[:0]
	for _, pl := range lists {
		if !pl.Mine || pl.Fixed {
			continue
		}
		if loaded := lib.playlists[pl.ID]; loaded != nil {
			pl.Tracks = loaded.Tracks
		}
		// 已有曲目不能再加入，否则撤销可能删除原来的歌。画像只取前百首。
		if tr.ID != "" && slices.ContainsFunc(pl.Tracks, func(t music.Track) bool { return t.ID == tr.ID }) {
			continue
		}
		pl.Tracks = slices.Clone(pl.Tracks[:min(len(pl.Tracks), 100)])
		pool.lists = append(pool.lists, pl)
	}
	return pool
}

type rankedPlaylist struct {
	list      music.Playlist
	score     int
	supported bool
}

// 允许从歌单后部选出同歌手、同专辑和用户点名的目标。关键词只用于初筛，不能触发自动写入。
func (p candidatePool) rank(pl music.Playlist, tr music.Track) (rankedPlaylist, bool) {
	r := rankedPlaylist{list: pl}
	profile := p.profiles[pl.ID]
	text := strings.ToLower(pl.Name + " " + pl.Description + " " + profile.Genre + " " + profile.Mood + " " + profile.Language + " " + profile.Artists)
	for _, artist := range tr.Artists {
		if artist.Name != "" && strings.Contains(text, strings.ToLower(artist.Name)) {
			r.score += 5
			break
		}
	}
	for _, term := range []string{tr.Name, tr.Album.Name} {
		if term != "" && strings.Contains(text, strings.ToLower(term)) {
			r.score += 3
		}
	}
	artists := tr.ArtistNames()
	matches := 0
	for _, song := range pl.Tracks {
		if song.ID == tr.ID && tr.ID != "" {
			return r, false
		}
		if (artists != "" && strings.EqualFold(song.ArtistNames(), artists)) || (tr.Album.ID != "" && tr.Album.ID == song.Album.ID) {
			matches++
		}
	}
	r.score += min(8, matches*2)
	// 同曲撤销排除此目标。同歌手撤销降权，且不允许自动加入。
	negative := false
	for _, c := range p.choices {
		if c.PlaylistID != pl.ID {
			continue
		}
		if c.TrackID == tr.ID && tr.ID != "" {
			if c.Rejected {
				return r, false
			}
			r.score += 20
			r.supported = true
		} else if artists != "" && strings.EqualFold(c.Artists, artists) {
			if c.Rejected {
				r.score -= 8
				negative = true
			} else {
				r.score += 4
				r.supported = true
			}
		}
	}
	if p.preferred == pl.ID {
		r.score += 1000
		r.supported = true
	}
	r.supported = (r.supported || matches >= 2) && !negative && (p.preferred == "" || p.preferred == pl.ID)
	return r, true
}

// 返回本地有独立依据的唯一首选。模型自报高置信度本身不足以自动收藏。
func (p candidatePool) selectLists(ctx context.Context, tr music.Track, samples int) ([]ai.Candidate, string) {
	lists := p.lists
	if p.fetch {
		var err error
		lists, err = p.source.Playlists()
		if err != nil {
			return nil, ""
		}
	}
	var ranked []rankedPlaylist
	seen := make(map[string]bool)
	for _, pl := range lists {
		if !pl.Mine || pl.Fixed || pl.ID == "" || pl.ID == p.exclude || seen[pl.ID] {
			continue
		}
		seen[pl.ID] = true
		if !p.smart {
			ranked = append(ranked, rankedPlaylist{list: pl})
			if len(ranked) == 20 {
				break
			}
		} else if r, ok := p.rank(pl, tr); ok {
			ranked = append(ranked, r)
		}
	}
	var supported string
	if p.smart {
		slices.SortStableFunc(ranked, func(x, y rankedPlaylist) int { return cmp.Compare(y.score, x.score) })
		ranked = ranked[:min(6, len(ranked))]
		samples = min(3, samples)
		if len(ranked) > 0 && ranked[0].supported && (len(ranked) == 1 || ranked[0].score > ranked[1].score) {
			supported = ranked[0].list.ID
		}
	}
	var out []ai.Candidate
	for _, r := range ranked {
		if ctx.Err() != nil {
			return nil, ""
		}
		pl := r.list
		c := ai.Candidate{ID: pl.ID, Name: pl.Name, Description: pl.Description, TrackCount: pl.TrackCount}
		if p.smart {
			if label := p.profiles[pl.ID].description(); label != "" {
				c.Description = strings.TrimSpace(c.Description + "\n" + label)
			}
			if p.preferred == pl.ID {
				c.Description += "\nPreviously chosen by the listener for this song."
			} else if r.score != 0 {
				c.Description += fmt.Sprintf("\nLocal match score: %d", r.score)
			}
		}
		if samples > 0 {
			tracks := pl.Tracks
			if !p.smart || len(tracks) == 0 {
				if full, err := p.source.Playlist(pl.ID); err == nil && full != nil {
					tracks = full.Tracks
				}
			}
			if p.smart && tr.ID != "" && slices.ContainsFunc(tracks, func(t music.Track) bool { return t.ID == tr.ID }) {
				if supported == pl.ID {
					supported = ""
				}
				continue
			}
			for _, t := range tracks[:min(samples, len(tracks))] {
				line := t.Name
				if names := t.ArtistNames(); names != "" {
					line += " - " + names
				}
				c.Samples = append(c.Samples, line)
			}
		}
		out = append(out, c)
	}
	return out, supported
}

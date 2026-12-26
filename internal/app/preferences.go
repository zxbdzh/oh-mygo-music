package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
)

const preferenceLimit = 20

// Preference is one thing the listener taught the AI by adopting an adjusted
// playlist for a song.
type Preference struct {
	Source       string    `json:"source"`
	Account      string    `json:"account"`
	Text         string    `json:"text"`
	TrackID      string    `json:"trackId,omitempty"`
	TrackName    string    `json:"trackName,omitempty"`
	Artists      string    `json:"artists,omitempty"`
	Album        string    `json:"album,omitempty"`
	CoverURL     string    `json:"coverUrl,omitempty"`
	PlaylistID   string    `json:"playlistId"`
	PlaylistName string    `json:"playlistName,omitempty"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// preferenceStore keeps what the AI learned in ai-preferences.json in the user
// data directory, readable and editable by the listener.
type preferenceStore struct {
	path       string
	items      []Preference
	profiles   []playlistProfile
	choices    []collectionChoice
	unreadable bool
}

func preferencesPath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ai-preferences.json"), nil
}

func newPreferenceStore(path string) *preferenceStore {
	s := &preferenceStore{path: path}
	if b, err := os.ReadFile(path); err == nil {
		// 坏文件按空库处理且保留原文，避免一次解析失败抹掉用户数据。
		var file struct {
			Preferences []Preference       `json:"preferences"`
			Profiles    []playlistProfile  `json:"profiles"`
			Choices     []collectionChoice `json:"choices"`
		}
		if json.Unmarshal(b, &file) == nil {
			s.items, s.profiles, s.choices = file.Preferences, file.Profiles, file.Choices
			s.trim()
		} else {
			s.unreadable = true
		}
	} else if !os.IsNotExist(err) {
		s.unreadable = true
	}
	return s
}

// add appends a preference and keeps the file.
func (s *preferenceStore) add(p Preference) bool {
	before := s.items
	p.UpdatedAt = time.Now()
	s.items = append(s.items, p)
	s.trim()
	if !s.save() {
		s.items = before
		return false
	}
	return true
}

// 每个音源账号独立保留最近的记录，手动添加和采纳调整共用上限。
func (s *preferenceStore) trim() {
	if len(s.items) <= preferenceLimit {
		return
	}
	counts := make(map[[2]string]int)
	kept := make([]Preference, 0, len(s.items))
	for index := len(s.items) - 1; index >= 0; index-- {
		preference := s.items[index]
		key := [2]string{preference.Source, preference.Account}
		if counts[key] < preferenceLimit {
			counts[key]++
			kept = append(kept, preference)
		}
	}
	slices.Reverse(kept)
	s.items = kept
}

// remove drops the preference shown at index, which is the listener's list
// order, and keeps the file.
func (s *preferenceStore) remove(source, account string, at int) bool {
	var seen int
	for i := len(s.items) - 1; i >= 0; i-- {
		p := s.items[i]
		if p.Source == source && p.Account == account {
			if seen == at {
				before := s.items
				s.items = slices.Delete(slices.Clone(before), i, i+1)
				if !s.save() {
					s.items = before
					return false
				}
				return true
			}
			seen++
		}
	}
	return false
}

// forListener returns the retained preferences for a source and account,
// newest first, as the model sees them.
func (s *preferenceStore) forListener(source, account string) []Preference {
	var out []Preference
	for i := len(s.items) - 1; i >= 0; i-- {
		if p := s.items[i]; p.Source == source && p.Account == account {
			out = append(out, p)
		}
	}
	return out
}

func (s *preferenceStore) save() bool {
	if s.unreadable {
		return false
	}
	if s.path == "" {
		return true
	}
	b, err := json.MarshalIndent(map[string]any{"preferences": s.items, "profiles": s.profiles, "choices": s.choices}, "", "  ")
	if err != nil || os.MkdirAll(filepath.Dir(s.path), 0o755) != nil {
		return false
	}
	if err := os.WriteFile(s.path+".part", b, 0o600); err != nil {
		return false
	}
	return os.Rename(s.path+".part", s.path) == nil
}

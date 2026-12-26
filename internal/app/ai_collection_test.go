package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"mygo-music/internal/ai"
	"mygo-music/internal/music"
)

func (a *app) aiCandidates(lib *library, tr *music.Track, samples int) []ai.Candidate {
	lists, _ := a.candidatePool(lib, *tr).selectLists(context.Background(), *tr, samples)
	return lists
}

// 同一批合成歌单，比较首选覆盖、发出的样本量和本机候选耗时，不发到外部服务。
func TestSmartCollectionComparison(t *testing.T) {
	a := newTestApp()
	f := fake(a)
	for n := range 26 {
		id := fmt.Sprint(n)
		pl := music.Playlist{ID: id, Name: "mix " + id, Mine: true}
		for i := range 100 {
			pl.Tracks = append(pl.Tracks, song(fmt.Sprintf("s-%d-%d", n, i), "sample", "artist "+id))
		}
		a.mine = append(a.mine, pl)
	}
	f.playlist = func(id string) (*music.Playlist, error) {
		for _, pl := range a.mine {
			if pl.ID == id {
				return &pl, nil
			}
		}
		return nil, fmt.Errorf("unknown list %s", id)
	}
	for _, smart := range []bool{false, true} {
		a.settings.AISmartCollection = smart
		hits, samples := 0, 0
		start := time.Now()
		for _, id := range []string{"1", "5", "21", "25"} {
			tr := song("new", "new track", "artist "+id)
			lists, auto := a.candidatePool(a.library, tr).selectLists(context.Background(), tr, 100)
			if slices.ContainsFunc(lists, func(c ai.Candidate) bool { return c.ID == id }) {
				hits++
			}
			if smart && (len(lists) != 6 || lists[0].ID != id || auto != id) {
				t.Fatalf("expected local match %s, got %s, auto=%s", id, lists[0].ID, auto)
			}
			for _, list := range lists {
				samples += len(list.Samples)
			}
		}
		t.Logf("smart=%t candidate hits=%d/4 samples/request=%d local time=%v", smart, hits, samples/4, time.Since(start))
		if smart && (hits != 4 || samples != 72) || !smart && (hits != 2 || samples != 8000) {
			t.Fatal("unexpected shortlist coverage or sample count")
		}
	}
}

// 画像能把后排歌单提到前面，撤销后同曲不能重新自动加入；换账号不复用记录。
func TestSmartCollectionIsolation(t *testing.T) {
	a := newTestApp()
	a.account = &music.Account{ID: "one"}
	a.settings.AISmartCollection = true
	for n := range 9 {
		a.mine = append(a.mine, music.Playlist{ID: fmt.Sprint(n), Name: "Mix", Mine: true})
	}
	tr := song("new", "New", "River")
	path := filepath.Join(t.TempDir(), "ai-preferences.json")
	s := newPreferenceStore(path)
	p := s.profile(a.library, "8")
	p.Artists, p.Notes = "River", "avoid live versions"
	s.setProfile(p)
	c := collectionChoice{Source: a.id, Account: "one", TrackID: "other", Artists: "River", PlaylistID: "8"}
	s.setChoice(c, false)
	a.aiPrefs = newPreferenceStore(path)
	choose := func() ([]ai.Candidate, string) {
		return a.candidatePool(a.library, tr).selectLists(context.Background(), tr, 0)
	}
	got, auto := choose()
	if got[0].ID != "8" || auto != "8" || !strings.Contains(got[0].Description, p.Notes) {
		t.Fatalf("lost profile %v, auto %q", got, auto)
	}
	a.settings.AIStopLearning = true
	if lists, target := choose(); lists[0].ID != "8" || target != "" {
		t.Fatal("pausing learning must ignore choices but retain the edited profile")
	}
	a.settings.AIStopLearning = false
	c.TrackID, c.Rejected = tr.ID, true
	a.aiPrefs.setChoice(c, false)
	got, auto = choose()
	if auto != "" || slices.ContainsFunc(got, func(c ai.Candidate) bool { return c.ID == "8" }) {
		t.Fatalf("offered undone choice: %v", got)
	}
	a.account = &music.Account{ID: "two"}
	if a.aiPrefs.profile(a.library, "8").Notes != "" || len(a.aiPrefs.choicesFor(a.library)) != 0 {
		t.Fatal("leaked profile to another account")
	}
}

// 即使原曲在样本之外，已有歌曲也不能重复添加。点击前换账号或失去权限同样阻止写入。
func TestSmartExistingTrackAndStaleOffer(t *testing.T) {
	a := newTestApp()
	a.settings.AISmartCollection = true
	a.account = &music.Account{ID: "first"}
	a.mine = []music.Playlist{{ID: "p", Mine: true, Name: "Road"}}
	tr := song("new", "Sky")
	r := a.newSuggestionRequest(a.library, tr, false)
	lists, _ := r.pool.selectLists(context.Background(), tr, 0)
	o := a.collectionOffer(a.library, r, suggestionResult{candidates: lists})
	if !o.canAdd("p") || o.canAdd("unknown") {
		t.Fatal("expected only the offered playlist to be writable")
	}
	a.mine[0].Fixed = true
	if o.canAdd("p") {
		t.Fatal("playlist is now read-only")
	}
	a.mine[0].Fixed = false
	a.account = &music.Account{ID: "second"}
	if o.canAdd("p") {
		t.Fatal("wrong listener")
	}
	a.account = &music.Account{ID: "first"}
	a.playlists["p"] = &music.Playlist{Tracks: append(make([]music.Track, 101), tr)}
	if o.canAdd("p") || len(a.aiCandidates(a.library, &tr, 0)) != 0 {
		t.Fatal("existing track beyond the sample limit is still offered")
	}
}

// 只限制当前音源账号的历史记录，更新同一首歌不会额外占位。
func TestSmartBoundedHistory(t *testing.T) {
	store := newPreferenceStore("")
	choice := collectionChoice{Source: "fake", Account: "other", PlaylistID: "mix", TrackID: "one"}
	store.setChoice(choice, false)
	choice.Account = "listener"
	for n := range choiceLimit + 1 {
		choice.TrackID = fmt.Sprint(n)
		store.setChoice(choice, false)
	}
	choice.Rejected = true
	store.setChoice(choice, false)
	if len(store.choices) != choiceLimit+1 || !store.choices[0].Rejected || store.choices[choiceLimit].Account != "other" ||
		slices.ContainsFunc(store.choices, func(c collectionChoice) bool { return c.TrackID == "0" }) {
		t.Fatal("history evicted the wrong choice")
	}
}

// 文件损坏时不能让一次无关的收藏覆盖原来的偏好。
func TestSmartCollectionPreservesUnreadableStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ai-preferences.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newPreferenceStore(path)
	if s.setProfile(playlistProfile{PlaylistID: "x", Mood: "calm"}) {
		t.Fatal("reported success for damaged file")
	}
	if s.add(Preference{Text: "new"}) || len(s.items) != 0 {
		t.Fatal("unsaved preference remained in memory")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "{" {
		t.Fatalf("damaged store overwritten: %s (%v)", b, err)
	}
}

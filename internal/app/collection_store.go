package app

import (
	"encoding/json"
	"log"
	"os"
	"slices"

	"mygo-music/internal/ai"
	"mygo-music/internal/music"
)

// 只落盘未处理的推荐和未决目标；不保存请求配置、模型凭据或可执行动作。
type pendingCollection struct {
	Source, Account string
	Track           music.Track
	Pick            ai.Suggestion
	Name            string
	Choices         []ai.Candidate
	Added           map[string]bool
	Verify          map[string]bool
	Smart, Remember bool
}

func (a *app) loadCollections(path string) {
	q := &a.collections
	data, err := os.ReadFile(path)
	if !os.IsNotExist(err) {
		var items []pendingCollection
		if err != nil || json.Unmarshal(data, &items) != nil || slices.ContainsFunc(items, func(v pendingCollection) bool {
			return v.Source == "" || v.Track.ID == "" || v.Track.Source != "" && v.Track.Source != v.Source
		}) {
			log.Print("Cannot read pending collections; preserving original file")
			return
		}
		q.saved = items
	}
	q.path = path
	a.restoreCollections()
}

func (a *app) saveCollections() {
	q := &a.collections
	if q.path == "" {
		return
	}
	items := slices.Clone(q.saved)
	for _, r := range q.rows {
		if r.bar == nil && !r.askFailed && r.task == nil {
			continue
		}
		item := pendingCollection{Source: r.lib.id, Account: r.account, Track: r.track}
		if b := r.bar; b != nil {
			item.Pick, item.Name = b.pick, b.name
			if o := b.offer; o != nil {
				item.Smart, item.Remember, item.Added = true, o.remember, o.added
				item.Verify = map[string]bool{}
				for id := range o.verify {
					item.Verify[id] = true
				}
				for _, j := range r.jobs {
					if j.state != collectDone {
						item.Verify[j.pid] = true
					}
				}
				for _, c := range o.result.candidates {
					item.Choices = append(item.Choices, ai.Candidate{ID: c.ID, Name: c.Name})
				}
			}
		}
		items = append(items, item)
	}
	data, err := json.Marshal(items)
	if err == nil {
		err = atomicWrite(q.path, data)
	}
	if err != nil {
		log.Printf("Save pending collections: %v", err)
	}
}

func (a *app) restoreCollections() {
	q := &a.collections
	if r := a.aiBar.row; r != nil && !r.valid(a) {
		a.aiBar.open.Set(false)
		a.aiBar = aiBarState{open: a.aiBar.open}
		q.hold = false
	}
	defer bump(a.aiRev)
	// 未登录、切换账号、关闭推荐时都不展示旧卡；恢复仅供查看，不触发自动写入。
	if !a.settings.AIEnabled || a.settings.AIAutoSuggestDisabled {
		return
	}
	q.saved = slices.DeleteFunc(q.saved, func(v pendingCollection) bool {
		lib := a.libOf(v.Source)
		if lib == nil || lib.listener() != v.Account || lib.signedOut() || lib.accountUnknown() || !lib.can("addToPlaylist") {
			return false
		}
		r := a.collectionRow(lib, v.Track, music.Playlist{})
		r.later = true
		if v.Pick.PlaylistID == "" && v.Pick.NewName == "" {
			r.askFailed = true
			return true
		}
		if a.aiAsked == nil {
			a.aiAsked = map[string]bool{}
		}
		a.aiAsked[v.Source+"\x00"+v.Account+"\x00"+v.Track.ID] = true
		r.bar = &aiBarState{row: r, lib: lib, track: v.Track, pick: v.Pick, name: v.Name, stage: aiBarDone}
		if v.Smart {
			o := &collectionOffer{lib: lib, account: v.Account, track: v.Track, remember: v.Remember, result: suggestionResult{pick: v.Pick, name: v.Name, candidates: v.Choices}, pending: map[string]bool{}, added: map[string]bool{}}
			for id, added := range v.Added {
				if added {
					o.added[id] = true
				}
			}
			o.verify = v.Verify
			r.bar.offer = o
		}
		return true
	})
	a.advanceCollection()
}

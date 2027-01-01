package app

import (
	"context"
	"slices"
	"time"

	"mygo-music/internal/ai"
	"mygo-music/internal/music"
	"mygo-music/internal/websearch"
)

type suggestionRequest struct {
	track    music.Track
	account  string
	pool     candidatePool
	input    ai.SuggestInput
	config   ai.Config
	provider websearch.Provider
	query    string
	stage    aiBarStage
	samples  int
	timeout  time.Duration
}

func (a *app) newSuggestionRequest(lib *library, tr music.Track, auto bool) suggestionRequest {
	prefs, learned := a.aiPreferenceTexts(lib, tr.ID)
	r := suggestionRequest{
		track: tr, account: lib.listener(), pool: a.candidatePool(lib, tr),
		input: ai.SuggestInput{
			Song:        ai.Song{Name: tr.Name, Artists: tr.ArtistNames(), Album: tr.Album.Name},
			Preferences: prefs, Smart: a.settings.AISmartCollection,
		},
		config: a.aiConfig(a.settings.AICollectionModel, !learned), stage: aiBarThinking,
		samples: aiSampleCount(a.settings.AIManualSamples), timeout: 120 * time.Second,
	}
	if !learned {
		r.provider = a.aiWebProvider()
		if r.provider != nil {
			r.query, r.stage = aiSearchQuery(r.input.Song), aiBarSearching
		}
	}
	if auto {
		r.pool.exclude = a.favoriteTarget(lib, &tr).Playlist
		r.samples, r.timeout = aiSampleCount(a.settings.AIAutoSamples), 30*time.Second
	}
	return r
}

type suggestionResult struct {
	pick       ai.Suggestion
	name       string
	sources    []websearch.Result
	candidates []ai.Candidate
	supported  string
}

func (r suggestionResult) nameOf(id string) string {
	for _, c := range r.candidates {
		if c.ID == id {
			return c.Name
		}
	}
	return id
}

// 手动与喜欢后的推荐使用同一套候选、联网降级和模型校验。后台不读取 UI 状态。
func (r suggestionRequest) ask(ctx context.Context, thinking func([]websearch.Result)) (suggestionResult, error) {
	var result suggestionResult
	result.candidates, result.supported = r.pool.selectLists(ctx, r.track, r.samples)
	if len(result.candidates) == 0 || ctx.Err() != nil {
		return result, ctx.Err()
	}
	if r.provider != nil {
		web, cancel := context.WithTimeout(ctx, 20*time.Second)
		hits, err := r.provider.Search(web, r.query)
		cancel()
		if err == nil {
			result.sources = hits[:min(5, len(hits))]
		}
	}
	thinking(result.sources)
	r.input.Candidates, r.input.WebResults = result.candidates, toWebResults(result.sources)
	request, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	pick, err := ai.Suggest(request, newAIClient(r.config), r.input)
	result.pick, result.name = pick, result.nameOf(pick.PlaylistID)
	return result, err
}

// 每张推荐卡持有当时的音源、账号和已校验的候选。换歌后仍写入原曲，换账号后拒绝写入。
type collectionOffer struct {
	lib            *library
	account        string
	track          music.Track
	result         suggestionResult
	remember       bool
	pending, added map[string]bool
	verify         map[string]bool // 上次退出时尚未确认的写入，重新点选后先核实。
	written        []*collectionWrite
}

func (a *app) collectionOffer(lib *library, req suggestionRequest, result suggestionResult) *collectionOffer {
	if !req.pool.smart {
		return nil
	}
	return &collectionOffer{lib: lib, account: req.account, track: req.track, result: result,
		remember: !a.settings.AIStopLearning, pending: map[string]bool{}, added: map[string]bool{}}
}

func (o *collectionOffer) valid() bool {
	return o.lib.listener() == o.account && o.lib.can("addToPlaylist") && !o.lib.signedOut()
}

func writableTarget(lib *library, id string) bool {
	// 非当前音源可能只为这次请求临时拉过候选，没有启动侧栏。
	return !lib.mineLoaded && len(lib.mine) == 0 || slices.ContainsFunc(lib.mine, func(pl music.Playlist) bool {
		return pl.ID == id && pl.Mine && !pl.Fixed
	})
}

func (a *app) rememberChoice(lib *library, tr music.Track, id, name string, rejected bool) {
	if a.aiPrefs == nil || !a.settings.AIEnabled || !a.settings.AISmartCollection || a.settings.AIStopLearning {
		return
	}
	if !a.aiPrefs.setChoice(collectionChoice{Source: lib.id, Account: lib.listener(), TrackID: tr.ID, TrackName: tr.Name,
		Artists: tr.ArtistNames(), PlaylistID: id, PlaylistName: name, Rejected: rejected}, false) {
		a.say(T("Could not save AI preferences"))
	}
	bump(a.settingsRev)
}

// 推荐与点击之间，歌单可能已经刷新或收到其他入口的写入。
func (o *collectionOffer) canAdd(id string) bool {
	return o.canChoose(id) && slices.ContainsFunc(o.result.candidates, func(c ai.Candidate) bool { return c.ID == id })
}

// “其他歌单”可选本轮候选以外的目标，但也要排除已添加和正在写入的歌单。
func (o *collectionOffer) canChoose(id string) bool {
	return o.valid() && writableTarget(o.lib, id) && !o.pending[id] && !o.added[id] &&
		!playlistHasTracks(o.lib, music.Playlist{ID: id}, []music.Track{o.track})
}

func (a *app) addChoice(o *collectionOffer, id string) {
	if j := a.collectionJob(o.lib, o.track.ID, id); j != nil && (j.state == collectFailed || j.paused) {
		a.retryCollection(j)
		return
	}
	if !o.canAdd(id) {
		return
	}
	name, remember := o.result.nameOf(id), o.remember
	if j := a.collectionJob(o.lib, o.track.ID, id); j != nil && j.state != collectDone {
		return
	}
	o.pending[id] = true
	bump(a.aiRev)
	a.enqueueSong(o.lib, id, &o.track, o.verify[id], func(err error) {
		delete(o.pending, id)
		bump(a.aiRev)
		if err != nil || !o.valid() {
			return
		}
		o.added[id] = true
		if j := a.collectionJob(o.lib, o.track.ID, id); j != nil && !j.check {
			o.written = append(o.written, j)
		}
		if remember {
			a.rememberChoice(o.lib, o.track, id, name, false)
		}
		// 多选保留其余入口，最后一个完成才收起。
		if len(o.added) == 1+len(o.result.pick.Alternatives) {
			a.dismissOffer(o)
			a.collectionReceipt(o, name)
		}
	})
}

func (a *app) chooseOtherPlaylist(o *collectionOffer) {
	if !o.valid() {
		return
	}
	a.dismissOffer(o)
	a.openPlaylistPick(o.lib, "", o.track)
	a.playlistPick.offer = o
}

// 模型只能预填名字，创建和加歌仍要让听众确认。
func (a *app) proposePlaylist(o *collectionOffer) {
	if !o.valid() || o.lib != a.library || !o.lib.can("createPlaylist") {
		return
	}
	a.dismissOffer(o)
	a.newPlaylist(&o.track)
	a.naming.name, a.naming.offer = o.result.pick.NewName, o
}

func (a *app) dismissOffer(o *collectionOffer) {
	if a.collections.hold && a.aiBar.offer == o {
		a.finishCollection(a.aiBar.row, false)
		return
	}
	for _, r := range a.collections.rows {
		if r.bar != nil && r.bar.offer == o {
			a.finishCollection(r, false)
			break
		}
	}
	if a.aiBar.offer == o && a.aiBar.row == nil {
		a.closeAIBar(o.track.ID)
	}
	if a.aiSuggestion.offer == o {
		a.dropAIBackgroundTask(a.aiSuggestion.task)
		a.aiSuggestion.task = nil
		ensureSignal(&a.aiSuggestion.open).Set(false)
	}
}

package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/ai"
	"mygo-music/internal/music"
)

// 同一播放音源内可以跨歌调整，换账号、模型服务或整条播放队列后不续接。
type personalDJ struct {
	scope assistantScope
	lib   *library
	epoch uint64
	model string
	draft *ui.Signal[string]

	requests []string
	preview  []music.Track
	notice   string
	request  context.Context
	cancel   context.CancelFunc

	entries     map[uint64]bool
	refills     int
	last        uint64
	updating    bool
	autoRequest bool
	autoFill    bool
	next        bool
}

func (d *personalDJ) current(a *app) bool {
	return !a.quitting && a.dj == d && a.libraryCurrent(d.lib, d.epoch) &&
		d.scope == a.assistantSong(a.pl.Current()).assistantScope && a.pl.Radio() == "" &&
		d.model == a.settings.aiModel(a.settings.AIDJModel) && a.settings.aiReady(a.settings.AIDJModel)
}

func (a *app) openDJ() {
	if !a.settings.aiReady(a.settings.AIDJModel) {
		a.assistantSettings()
		return
	}
	song := a.assistantSong(a.pl.Current())
	lib := a.libOf(song.Source)
	if lib == nil || song.Source == "" || a.pl.Radio() != "" {
		a.say(T("Leave the station to use Personal DJ."))
		return
	}
	if a.dj == nil || !a.dj.current(a) {
		a.stopDJ()
		a.dj = &personalDJ{scope: song.assistantScope, lib: lib, epoch: lib.pageEpoch,
			model: a.settings.aiModel(a.settings.AIDJModel), draft: ui.NewSignal("")}
		if order, at := a.pl.PlayOrder(); at >= 0 && at < len(order) {
			a.dj.last = a.pl.QueueEntryID(order[at])
		}
	}
	a.djOpen.Set(true)
}

func (d *personalDJ) cancelRequest() {
	if d.cancel != nil {
		d.cancel()
		d.cancel, d.request = nil, nil
	}
}

func (a *app) stopDJ() {
	if a.dj != nil {
		a.dj.cancelRequest()
		a.dj = nil
		a.djOpen.Set(false)
	}
}

func djText(tr music.Track) string {
	s := []rune(suggestionSong(tr))
	return string(s[:min(160, len(s))])
}

func djSamples(tracks []music.Track) []string {
	var out []string
	for _, tr := range tracks {
		if tr.ShowID == "" && tr.Name != "" {
			out = append(out, djText(tr))
			if len(out) == 8 {
				break
			}
		}
	}
	return out
}

// 只让后台持有本轮快照；排序只接受这份候选里的序号，不使用模型提供的歌曲地址。
type djPool struct {
	input  ai.DJInput
	source string
	seen   map[string]bool
	tracks []music.Track
}

func (b *djPool) add(tracks []music.Track, limit int) {
	for _, tr := range tracks {
		if tr.ID == "" || tr.Name == "" || tr.Unavailable || tr.ShowID != "" || b.seen[tr.ID] || tr.Source != "" && tr.Source != b.source {
			continue
		}
		tr.Source = b.source
		b.seen[tr.ID] = true
		b.tracks = append(b.tracks, tr)
		b.input.Candidates = append(b.input.Candidates, fmt.Sprintf("%d. %s (%ds)", len(b.tracks), djText(tr), tr.Duration/1000))
		limit--
		if limit == 0 {
			break
		}
	}
}

func (a *app) djExcluded(d *personalDJ) map[string]bool {
	seen := map[string]bool{}
	for _, tr := range a.pl.Queue() {
		if tr.Source == d.lib.id || tr.Source == "" {
			seen[tr.ID] = true
		}
	}
	return seen
}

func (a *app) djPool(d *personalDJ, requests []string) *djPool {
	lib := d.lib
	liked, recent := lib.likedList, a.historyFor(lib)
	b := &djPool{source: lib.id, seen: a.djExcluded(d), input: ai.DJInput{
		Requests: requests, Playing: djText(*a.pl.Current()), Liked: djSamples(liked), Recent: djSamples(recent),
	}}
	if !a.settings.PlayStatsOff {
		b.input.Skipped = djSamples(lib.djSkipped)
		for _, tr := range lib.djSkipped {
			b.seen[tr.ID] = true
		}
	}
	b.add(liked, 10)
	b.add(recent, 10)
	return b
}

func (b *djPool) pick(ctx context.Context, client *ai.Client, src music.Source, search bool) ([]music.Track, error) {
	if search {
		q, err := client.FindSongs(ctx, strings.Join(b.input.Requests, "\n"), b.input.Playing)
		if err != nil && len(b.tracks) == 0 {
			return nil, err
		}
		if !q.History {
			for _, word := range q.Keywords {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if res, err := answered(src.Search(word, music.SearchTracks, 0)); err == nil {
					b.add(res.Tracks, 10)
				}
			}
		}
	}
	if len(b.tracks) == 0 || ctx.Err() != nil {
		return nil, ctx.Err()
	}
	order, err := client.DJOrder(ctx, b.input)
	var tracks []music.Track
	for _, i := range order {
		tracks = append(tracks, b.tracks[i])
	}
	return tracks, err
}

func (a *app) askDJ(d *personalDJ, refill bool) {
	if !d.current(a) || d.request != nil {
		return
	}
	requests := slices.Clone(d.requests)
	if !refill {
		question := strings.TrimSpace(d.draft.Peek())
		if question == "" {
			return
		}
		// 保留最初的场景和最近三次调整。
		if len(requests) == 4 {
			requests = slices.Delete(requests, 1, 2)
		}
		requests = append(requests, question)
		d.refills = 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	d.request, d.cancel, d.notice = ctx, cancel, ""
	d.autoRequest = refill
	b := a.djPool(d, requests)
	cfg := a.aiConfig(d.model, false)
	src, search := d.lib.src, canSearchKind(d.lib, music.SearchTracks)
	bump(a.assistant.rev)
	go func() {
		defer cancel()
		tracks, err := b.pick(ctx, newAIClient(cfg), src, search)
		a.post(func() {
			if d.request != ctx || a.dj != d {
				return
			}
			if !d.current(a) {
				a.stopDJ()
				return
			}
			defer bump(a.assistant.rev)
			d.request, d.cancel = nil, nil
			if err != nil || len(tracks) == 0 {
				d.refills = 0
				d.notice = T("No new matches. Try a different mood.")
				if err != nil {
					d.notice = T("DJ could not prepare a mix. Try again.")
				}
				return
			}
			if refill {
				a.queueDJ(d, tracks, false)
				return
			}
			d.requests, d.preview = requests, tracks
			d.draft.Set("")
		})
	}()
}

// 记住队列条目而非曲目 ID：同一首歌被手动点入两次也不能误删。
func (a *app) queueDJ(d *personalDJ, tracks []music.Track, replace bool) {
	if !d.current(a) || d.request != nil {
		return
	}
	seen := a.djExcluded(d)
	var add []music.Track
	for _, tr := range tracks {
		if tr.Source == d.lib.id && !tr.Unavailable && !seen[tr.ID] {
			seen[tr.ID] = true
			add = append(add, tr)
		}
	}
	if len(add) == 0 {
		d.notice = T("These songs are already queued.")
		d.refills = 0
		d.preview = nil
		bump(a.assistant.rev)
		return
	}
	// 批量移除和追加都会同步触发 Changed，不要在中间状态误判成清空队列。
	d.updating = true
	defer func() { d.updating = false }()
	order, at := a.pl.PlayOrder()
	if at < 0 || at >= len(order) {
		return
	}
	d.last = a.pl.QueueEntryID(order[at])
	if replace {
		var places []int
		for pos, index := range order {
			if pos > at && d.entries[a.pl.QueueEntryID(index)] {
				places = append(places, pos)
			}
		}
		a.pl.RemovePlaced(places)
		d.entries = map[uint64]bool{}
		d.refills = 0
		if d.autoFill {
			d.refills = 3
		}
		d.autoFill = false
	}
	base := len(a.pl.Queue())
	if d.next {
		a.pl.EnqueueMix(add, d.entries)
	} else {
		a.pl.EnqueueAll(add)
	}
	for i := base; i < len(a.pl.Queue()); i++ {
		d.entries[a.pl.QueueEntryID(i)] = true
	}
	d.preview, d.notice = nil, T("Added to the end of the queue.")
	if d.next {
		d.notice = T("DJ picks follow any manual inserts.")
	}
	bump(a.assistant.rev)
}

func (a *app) syncDJ(ids []uint64, at int) {
	d := a.dj
	if d == nil || d.updating {
		return
	}
	if at < 0 || at >= len(ids) || !d.current(a) || d.last != 0 && !slices.Contains(ids, d.last) && !d.entries[ids[at]] {
		a.stopDJ()
		return
	}
	current := ids[at]
	changed := d.last != current
	d.last = current
	if d.entries == nil {
		return
	}
	pending := 0
	for _, id := range ids[at+1:] {
		if d.entries[id] {
			pending++
		}
	}
	// 手动清空时停止续播；只有进入 DJ 歌曲才可发起下一轮，不响应重绘或拖动排序。
	if pending == 0 && (!changed || !d.entries[current]) {
		d.refills = 0
		if d.request != nil && d.autoRequest {
			d.cancelRequest()
		}
	}
	if changed && d.entries[current] && pending <= 1 && d.refills > 0 && d.request == nil {
		d.refills--
		a.askDJ(d, true)
	}
	bump(a.assistant.rev)
}

package player

import (
	"slices"
	"time"

	"mygo-music/internal/music"
)

func (p *Player) resetQueueIDs() {
	p.radioIDs = nil // 换了一整队，旧的电台归属作废
	p.pinnedIDs = nil
	p.queueIDs = make([]uint64, len(p.queue))
	for index := range p.queueIDs {
		p.nextQueueID++
		p.queueIDs[index] = p.nextQueueID
	}
}

func (p *Player) ensureQueueIDs() {
	if len(p.queueIDs) != len(p.queue) {
		p.resetQueueIDs()
	}
}

// QueueEntryID identifies one queued position, including repeated songs.
func (p *Player) QueueEntryID(index int) uint64 {
	p.ensureQueueIDs()
	if index < 0 || index >= len(p.queueIDs) {
		return 0
	}
	return p.queueIDs[index]
}

// Inserted reports whether this entry came from a manual insertion.
func (p *Player) Inserted(id uint64) bool { return p.pinnedIDs[id] }

// FromRadio reports whether this entry came from a radio's recommendations.
func (p *Player) FromRadio(id uint64) bool { return p.radioIDs[id] }

func (p *Player) queuedIndex(id uint64) int {
	p.ensureQueueIDs()
	if id == 0 {
		return -1
	}
	return slices.Index(p.queueIDs, id)
}

// JumpQueued ignores actions from a row whose queued position has gone away.
func (p *Player) JumpQueued(id uint64) {
	p.commitTransitions()
	if index := p.queuedIndex(id); index >= 0 && (p.at < 0 || p.at >= len(p.order) || p.order[p.at] != index) {
		p.Jump(index)
	}
}

// RemoveQueued removes a position without treating repeated songs as one.
func (p *Player) RemoveQueued(id uint64) {
	if p.chapters {
		return
	}
	p.commitTransitions()
	index := p.queuedIndex(id)
	if index < 0 {
		return
	}
	position := slices.Index(p.order, index)
	if position < 0 {
		return
	}
	current := position == p.at
	p.cancelTransitionPreparation()
	removed := p.QueueEntryID(index)
	if p.feedback.FailedAhead() && p.feedback.target.entry == removed {
		p.err, p.feedback = "", PlaybackFeedback{}
	}
	p.queue = slices.Delete(slices.Clone(p.queue), index, index+1)
	p.queueIDs = slices.Delete(p.queueIDs, index, index+1)
	delete(p.radioIDs, removed)
	delete(p.pinnedIDs, removed)
	p.order = slices.Delete(slices.Clone(p.order), position, position+1)
	for order, queued := range p.order {
		if queued > index {
			p.order[order]--
		}
	}
	if p.playback != nil {
		failed := make(map[int]bool, len(p.playback.failed))
		for queued, value := range p.playback.failed {
			if queued == index {
				continue
			}
			if queued > index {
				queued--
			}
			failed[queued] = value
		}
		p.playback.failed = failed
	}
	if !current && position < p.at {
		p.at--
	}
	if p.remote != nil {
		p.remote.queueChanged = true
	}
	p.dropAhead()
	if current {
		if len(p.order) == 0 {
			p.clearQueue()
			return
		}
		next := position
		if next >= len(p.order) {
			next = 0
		}
		p.loadSkipping(next, 0, forward, p.playing, 0)
		return
	}
	p.sync()
	p.prepareTransition()
}

func (p *Player) clearQueue() {
	p.dropAhead()
	p.queue, p.order, p.queueIDs, p.pinnedIDs = nil, nil, nil, nil
	p.stopForFeed()
	// 停止会取消加载，但旧来源的不可取消结果仍须由代次门禁拒绝。
	p.gen++
	p.endRadio()
	p.track, p.playback = nil, nil
	p.at, p.pending = -1, 0
	p.loading, p.playing, p.err = false, false, ""
	p.feedback = PlaybackFeedback{}
	p.clearLyrics()
	p.sync()
}

// PlayNext inserts a new queue entry immediately after the current track.
// Without a current track it starts playback instead.
func (p *Player) PlayNext(track music.Track) {
	if p.chapters {
		return
	}
	p.insertTrack(track, false, 0)
}

// PlayInserted 立即播一首，保留原来的待播顺序和重复位置。
func (p *Player) PlayInserted(track music.Track) {
	p.PlayInsertedAt(track, 0)
}

// PlayInsertedAt 在解析前就指定起点，避免准备好的音频仍从曲首交接。
func (p *Player) PlayInsertedAt(track music.Track, from time.Duration) {
	if p.intercept([]music.Track{track}, 0) {
		return
	}
	p.insertTrack(track, true, max(0, from))
}

// PlayTrackInOrder 从点中的歌顺播，点播失败时留在原处提示。
func (p *Player) PlayTrackInOrder(tracks []music.Track, i int) func() bool {
	return p.playInOrder(tracks, i, stay)
}

// PlayQueueInOrder 从列表开始顺播，跳过无法播放的歌。
func (p *Player) PlayQueueInOrder(tracks []music.Track, start int) func() bool {
	return p.playInOrder(tracks, start, forward)
}

func (p *Player) playInOrder(tracks []music.Track, start, dir int) func() bool {
	if p.intercept(tracks, start) {
		return func() bool { return false }
	}
	if len(tracks) == 0 {
		return func() bool { return false }
	}
	p.commitTransitions()
	p.ensureQueueIDs()
	// playQueue 会分配全新的切片，旧队列和位置身份可以直接留给撤销。
	queue, order, ids := p.queue, p.order, p.queueIDs
	at, from, playing, shuffle := p.at, p.Position(), p.playing, p.shuffle
	radio, feed, radioIDs, pinned := p.radio, p.feed, p.radioIDs, p.pinnedIDs
	p.shuffle = false
	p.playQueue(tracks, start, dir)
	replacement := slices.Clone(p.queueIDs)
	return func() bool {
		p.commitTransitions()
		// 插队、删除、切换列表后，过期的撤销不能覆盖用户的新操作。
		if !slices.Equal(p.queueIDs, replacement) || p.shuffle || p.feed != nil {
			return false
		}
		p.shuffle = shuffle
		if at < 0 || at >= len(order) {
			p.clearQueue()
			return true
		}
		p.endRadio()
		p.queue, p.order, p.queueIDs = queue, order, ids
		p.radio, p.feed, p.radioIDs, p.pinnedIDs = radio, feed, radioIDs, pinned
		p.loadSkipping(at, 0, stay, playing, from)
		return true
	}
}

func (p *Player) insertTrack(track music.Track, playNow bool, from time.Duration) {
	p.commitTransitions()
	if track.Unavailable {
		return
	}
	p.cancelTransitionPreparation()
	// 新入队是独立位置，不能继承另一个位置已经成功开播的版本。
	track.PlaybackID = ""
	if p.track == nil || p.at < 0 || p.at >= len(p.order) {
		if !playNow {
			p.PlayTrack([]music.Track{track}, 0)
			return
		}
		p.endRadio()
		p.setQueue([]music.Track{track})
		p.loadSkipping(0, 0, stay, true, from)
		return
	}
	insert := p.order[p.at] + 1
	p.ensureQueueIDs()
	p.queue = slices.Insert(p.queue, insert, track)
	p.nextQueueID++
	p.queueIDs = slices.Insert(p.queueIDs, insert, p.nextQueueID)
	if p.pinnedIDs == nil {
		p.pinnedIDs = map[uint64]bool{}
	}
	p.pinnedIDs[p.nextQueueID] = true
	for index, queued := range p.order {
		if queued >= insert {
			p.order[index]++
		}
	}
	// 同时调整原队列与实际播放顺序，随机模式下也只改变紧邻的下一项。
	p.order = slices.Insert(p.order, p.at+1, insert)
	if p.playback != nil && len(p.playback.failed) > 0 {
		failed := make(map[int]bool, len(p.playback.failed))
		for queued, value := range p.playback.failed {
			if queued >= insert {
				queued++
			}
			failed[queued] = value
		}
		p.playback.failed = failed
	}
	if p.remote != nil {
		// 来源可能已接收旧队列；等其自然切歌时接管，而不是重启当前歌曲。
		p.remote.queueChanged = true
	}
	p.dropAhead()
	if playNow {
		p.loadSkipping(p.at+1, 0, stay, true, from)
		return
	}
	if p.awaiting {
		p.load(p.at + 1)
		return
	}
	if p.out != nil {
		quality := music.Qualities[len(music.Qualities)/2]
		if p.Quality != nil {
			quality = p.Quality()
		}
		p.getAhead(quality)
	}
	p.sync()
	p.prepareTransition()
}

// PlayNextAll inserts several tracks after the current one, keeping their own
// order. Without a current track it starts them as a queue instead.
func (p *Player) PlayNextAll(tracks []music.Track) {
	if p.chapters {
		return
	}
	var playable []music.Track
	for _, tr := range tracks {
		if !tr.Unavailable {
			playable = append(playable, tr)
		}
	}
	if len(playable) == 0 {
		return
	}
	if p.track == nil || p.at < 0 || p.at >= len(p.order) {
		p.PlayQueue(playable, 0)
		return
	}
	// 倒着插，每次都会落在当前歌之后，最终顺序与列表一致。
	for i := len(playable) - 1; i >= 0; i-- {
		p.PlayNext(playable[i])
	}
}

// ReplaceRadioPending replaces the radio's not-yet-played positions with
// tracks, keeping the song playing, what already played, and anything the
// listener queued by hand. The queue is rebuilt in play order, so positions
// the views hold keep meaning the same song.
func (p *Player) ReplaceRadioPending(tracks []music.Track) {
	if p.at < 0 || p.at >= len(p.order) || len(p.queue) == 0 {
		return
	}
	var playable []music.Track
	for _, tr := range tracks {
		if !tr.Unavailable {
			playable = append(playable, tr)
		}
	}
	if len(playable) == 0 {
		return
	}
	p.commitTransitions()
	p.cancelTransitionPreparation()
	p.dropAhead()
	p.ensureQueueIDs()

	type kept struct {
		track music.Track
		id    uint64
		old   int
		radio bool
	}
	keep := make([]kept, 0, len(p.queue))
	for k, index := range p.order {
		id := p.queueIDs[index]
		radio := k <= p.at || p.radioIDs[id]
		if k > p.at && radio {
			// 旧的电台推荐由新一批替换。
			continue
		}
		keep = append(keep, kept{p.queue[index], id, index, k <= p.at})
	}
	oldToNew := make(map[int]int, len(keep))
	p.queue = p.queue[:0]
	p.queueIDs = p.queueIDs[:0]
	p.radioIDs = map[uint64]bool{}
	for _, e := range keep {
		oldToNew[e.old] = len(p.queue)
		p.queue = append(p.queue, e.track)
		p.queueIDs = append(p.queueIDs, e.id)
		if e.radio {
			p.radioIDs[e.id] = true
		}
	}
	for _, tr := range playable {
		p.nextQueueID++
		p.queue = append(p.queue, tr)
		p.queueIDs = append(p.queueIDs, p.nextQueueID)
		p.radioIDs[p.nextQueueID] = true
	}
	// 重建后按播放顺序排，当前仍在原来的播放位置 at。
	p.order = make([]int, len(p.queue))
	for i := range p.order {
		p.order[i] = i
	}
	if p.playback != nil && len(p.playback.failed) > 0 {
		failed := make(map[int]bool, len(p.playback.failed))
		for old, value := range p.playback.failed {
			if index, ok := oldToNew[old]; ok {
				failed[index] = value
			}
		}
		p.playback.failed = failed
	}
	// 队列切片可能换了底层数组，当前曲目的指针要跟着重新指。
	p.track = &p.queue[p.at]
	resume := p.awaiting && p.at+1 < len(p.order)
	p.awaiting = false
	if p.remote != nil {
		p.remote.queueChanged = true
	}
	if resume {
		p.load(p.at + 1)
		return
	}
	p.prepareTransition()
	p.sync()
}

// EnqueueAll puts tracks at the end of the queue, after what plays next.
// Without a current track it plays them instead.
func (p *Player) EnqueueAll(tracks []music.Track) {
	p.EnqueueMix(tracks, nil)
}

// EnqueueMix follows manual insertions and earlier picks of this mix.
// A nil mix appends after the whole queue instead.
func (p *Player) EnqueueMix(tracks []music.Track, mix map[uint64]bool) {
	if p.chapters {
		return
	}
	var playable []music.Track
	for _, tr := range tracks {
		if !tr.Unavailable {
			playable = append(playable, tr)
		}
	}
	if len(playable) == 0 {
		return
	}
	if p.track == nil || p.at < 0 || p.at >= len(p.order) {
		p.PlayQueue(playable, 0)
		return
	}
	p.commitTransitions()
	p.ensureQueueIDs()
	// 只调整播放顺序，不重建队列或改变当前条目，手动插入始终优先。
	pos := len(p.order)
	if mix != nil {
		pos = p.at + 1
		for pos < len(p.order) {
			id := p.queueIDs[p.order[pos]]
			if !p.Inserted(id) && !mix[id] {
				break
			}
			pos++
		}
	}
	p.enqueueAt(playable, pos)
}

// EnqueueBefore 以队列条目而非歌曲 ID 定位。拖动期间若目标已经播放或被移除，不能退化成追加。
func (p *Player) EnqueueBefore(track music.Track, before uint64) bool {
	if p.chapters || track.Unavailable || p.track == nil || before == 0 {
		return false
	}
	p.commitTransitions()
	index := p.queuedIndex(before)
	pos := slices.Index(p.order, index)
	if index < 0 || p.at < 0 || pos <= p.at {
		return false
	}
	p.enqueueAt([]music.Track{track}, pos)
	return true
}

func (p *Player) enqueueAt(playable []music.Track, pos int) {
	p.cancelTransitionPreparation()
	p.dropAhead()
	base := len(p.queue)
	added := make([]int, len(playable))
	for i, tr := range playable {
		tr.PlaybackID = "" // 新入队是独立位置，不继承别处的播放版本
		p.nextQueueID++
		p.queue = append(p.queue, tr)
		p.queueIDs = append(p.queueIDs, p.nextQueueID)
		added[i] = base + i
	}
	p.order = slices.Insert(slices.Clone(p.order), pos, added...)
	if p.remote != nil {
		p.remote.queueChanged = true
	}
	p.sync()
	p.prepareTransition()
}

// RemovePlaced takes the queued positions (in play order) out of the queue,
// but the one playing, which plays on.
func (p *Player) RemovePlaced(places []int) {
	if p.chapters {
		return
	}
	p.ensureQueueIDs()
	ids := make([]uint64, 0, len(places))
	for _, k := range places {
		if k >= 0 && k < len(p.order) && k != p.at {
			ids = append(ids, p.queueIDs[p.order[k]])
		}
	}
	// 先按位置取到队列条目，再逐个按条目删除；条目编号不随删除移动。
	for _, id := range ids {
		p.RemoveQueued(id)
	}
}

// ClearUpcoming takes out of the queue every track after the one playing.
func (p *Player) ClearUpcoming() {
	if p.chapters {
		return
	}
	places := make([]int, 0, len(p.order))
	for k := p.at + 1; k < len(p.order); k++ {
		places = append(places, k)
	}
	p.RemovePlaced(places)
}

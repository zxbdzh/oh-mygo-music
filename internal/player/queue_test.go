package player

import (
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"mygo-music/internal/music"
)

// 手动预览遵循播放顺序而非自然连播；章节、电台边界和临时随机不能假报下一首。
func TestSkipPreview(t *testing.T) {
	p := New(func(func()) {})
	p.Cue([]music.Track{{ID: "a"}, {ID: "b"}, {ID: "c"}})
	p.order, p.at, p.repeat = []int{0, 2, 1}, 0, RepeatOne
	check := func(previous bool, want string, random bool) {
		t.Helper()
		tr, shuffle := p.SkipPreview(previous)
		if shuffle != random || (tr == nil) != (want == "") || tr != nil && tr.ID != want {
			t.Fatalf("previous=%v: got %v random=%v, want %q random=%v", previous, tr, shuffle, want, random)
		}
	}
	check(true, "b", false)
	check(false, "c", false)
	p.chapters = true
	check(true, "", false)
	p.at = 2
	check(false, "", false)
	p.chapters = false
	check(false, "a", false)
	p.feed = func(func([]music.Track)) { t.Fatal("preview requested radio tracks") }
	check(false, "", false)
	p.feed, p.at = nil, 0
	p.SetReshuffleOnSwitch(true)
	before := append([]int(nil), p.order...)
	check(false, "", true)
	if !reflect.DeepEqual(before, p.order) || p.at != 0 {
		t.Fatal("preview changed the play order")
	}
	p.PlayNext(music.Track{ID: "pinned"})
	check(false, "pinned", false)
}

// 重复歌曲的队列位置独立，移除一项不重启当前输出或改变其余实际顺序。
func TestRemoveQueuedKeepsCurrentAndDuplicatePositions(t *testing.T) {
	p := &Player{at: -1}
	p.Cue([]music.Track{{ID: "a"}, {ID: "b"}, {ID: "b"}, {ID: "c"}})
	p.order = []int{3, 0, 2, 1}
	p.at, p.shuffle, p.repeat = 1, true, RepeatOne
	p.track = &p.queue[0]
	p.Hold(42 * time.Second)
	removed, surviving := p.QueueEntryID(2), p.QueueEntryID(1)
	changed := 0
	p.Changed = func() { changed++ }
	p.RemoveQueued(removed)
	order, at := p.PlayOrder()
	var got []string
	for _, index := range order {
		got = append(got, p.Queue()[index].ID)
	}
	if !reflect.DeepEqual(got, []string{"c", "a", "b"}) || at != 1 {
		t.Fatalf("remaining order %v at %d", got, at)
	}
	if p.Current().ID != "a" || p.Position() != 42*time.Second || !p.Playing() || !p.Shuffle() || p.Repeat() != RepeatOne {
		t.Fatal("removing a queued position interrupted playback")
	}
	if p.QueueEntryID(1) != surviving || changed != 1 {
		t.Fatal("removal lost the surviving position or session notification")
	}
	p.RemoveQueued(removed)
	if len(p.Queue()) != 3 || changed != 1 {
		t.Fatal("stale removal affected a different position")
	}
}

// 暂停移除当前项按实际顺序接续，跨过失败项也不会开播或恢复已删除的位置。
func TestRemoveQueuedCurrentKeepsPauseAndRestorableOrder(t *testing.T) {
	p, posted, tracks := pickyQueue()
	defer p.stop()
	p.Restore(Session{Queue: tracks, Order: []int{2, 0, 1}, At: 1, Repeat: RepeatOne, Shuffle: true, Position: 12000})
	settle(t, posted, p)
	p.RemoveQueued(p.QueueEntryID(0))
	settle(t, posted, p)
	if p.Current().ID != "c" || p.Playing() || p.out.Playing() {
		t.Fatalf("paused removal selected %+v playing=%t", p.Current(), p.Playing())
	}
	session, ok := p.Session()
	if !ok || len(session.Queue) != 2 || session.Queue[0].ID != "b" || session.Queue[1].ID != "c" ||
		!reflect.DeepEqual(session.Order, []int{1, 0}) || session.At != 0 || session.Position != 0 {
		t.Fatalf("incorrect remaining session: %+v", session)
	}
}

// 移除最后一个位置后清空会话，旧加载结果不能重新安装已移除的歌曲。
func TestRemoveQueuedLastRejectsLateLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, posted, tracks := pickyQueue()
		defer p.stop()
		p.PlayTrack(tracks[:1], 0)
		p.RemoveQueued(p.QueueEntryID(0))
		synctest.Wait()
		pumpTransitionPosts(posted)
		if p.Current() != nil || p.Playing() || p.Loading() || p.Ready() || len(p.Queue()) != 0 {
			t.Fatal("a late result revived the removed song")
		}
		if _, ok := p.Session(); ok {
			t.Fatal("empty queue still has a saved playback")
		}
	})
}

// 插队后旧行的移除仍作用于原位置，整队替换后过期选播和移除均不作用于新队列。
func TestQueuedActionsKeepTheirPositionAcrossEdits(t *testing.T) {
	p := &Player{at: -1}
	p.Cue([]music.Track{{ID: "a"}, {ID: "b"}, {ID: "c"}})
	target := p.QueueEntryID(2)
	p.PlayNext(music.Track{ID: "new"})
	p.RemoveQueued(target)
	if len(p.Queue()) != 3 || p.Queue()[2].ID != "b" {
		t.Fatalf("stale index removed the wrong song: %+v", p.Queue())
	}
	p.Cue([]music.Track{{ID: "replacement"}})
	p.JumpQueued(target)
	p.RemoveQueued(target)
	if len(p.Queue()) != 1 || p.Current().ID != "replacement" {
		t.Fatal("an obsolete row acted on a replacement queue")
	}
}

// 开启切歌时重排只打乱当前之后的待播，正在播的和已播过的次序不动。
func TestReshuffleOnSwitchKeepsHistory(t *testing.T) {
	p := New(func(func()) {})
	var tracks []music.Track
	for i := range 8 {
		tracks = append(tracks, music.Track{ID: string(rune('a' + i))})
	}
	p.Cue(tracks)
	p.at = 2
	p.track = &p.queue[2]
	p.SetReshuffleOnSwitch(true)
	if !p.ReshuffleOnSwitch() || p.Current().ID != "c" {
		t.Fatalf("switching on changed the song to %v", p.Current())
	}
	order, at := p.PlayOrder()
	if at != 2 {
		t.Fatalf("the song playing moved to %d", at)
	}
	for k := 0; k <= at; k++ {
		if order[k] != k {
			t.Fatalf("the played order %v changed", order[:at+1])
		}
	}
	seen := make([]bool, len(tracks))
	for k := at + 1; k < len(order); k++ {
		index := order[k]
		if index <= at || seen[index] {
			t.Fatalf("the up-next order %v is not a permutation of the rest", order[at+1:])
		}
		seen[index] = true
	}
}

// 章节队列（有声书/播客）有固定先后：开着「切歌时重排」按下一首也必须是下一章，
// 不能随机跳到别的章节。
func TestManualNextKeepsEpisodeOrder(t *testing.T) {
	for range 5 {
		p := New(func(func()) {})
		var tracks []music.Track
		for i := range 8 {
			tracks = append(tracks, music.Track{ID: string(rune('a' + i)), ShowID: "book"})
		}
		p.Cue(tracks)
		p.at = 2
		p.track = &p.queue[2]
		p.SetReshuffleOnSwitch(true)
		order, _ := p.PlayOrder()
		for k := range order {
			if order[k] != k {
				t.Fatalf("turning reshuffle on reordered the episodes: %v", order)
			}
		}
		p.Next()
		if got := p.Current().ID; got != "d" {
			t.Fatalf("next on an episode queue picked %s, want d", got)
		}
	}
}

// 手动下一首随机挑一首待播并重排其余；上一首仍回到刚播过的那首。
func TestManualNextRerollsAndPrevReturns(t *testing.T) {
	p := New(func(func()) {})
	var tracks []music.Track
	for i := range 8 {
		tracks = append(tracks, music.Track{ID: string(rune('a' + i))})
	}
	p.Cue(tracks)
	p.at = 2
	p.track = &p.queue[2]
	p.SetReshuffleOnSwitch(true)
	before := p.Current().ID
	p.Next()
	if p.at != 3 {
		t.Fatalf("next moved to %d", p.at)
	}
	if got := p.Current().ID; got < "d" || got > "h" {
		t.Fatalf("next picked %s, want one of the songs after the current one", got)
	}
	p.Prev()
	if p.at != 2 || p.Current().ID != before {
		t.Fatalf("previous returned to %v at %d, want %s at 2", p.Current(), p.at, before)
	}
}

// 自然播完不重排，仍按墙上当时显示的下一首走。
func TestAutoNextFollowsTheShownOrder(t *testing.T) {
	p := New(func(func()) {})
	var tracks []music.Track
	for i := range 8 {
		tracks = append(tracks, music.Track{ID: string(rune('a' + i))})
	}
	p.Cue(tracks)
	p.at = 2
	p.track = &p.queue[2]
	p.SetReshuffleOnSwitch(true)
	order, at := p.PlayOrder()
	want := p.queue[order[at+1]].ID
	p.next()
	if p.at != at+1 || p.Current().ID != want {
		t.Fatalf("automatic next played %s, want the shown %s", p.Current().ID, want)
	}
}

// 手点封面先播选中的那首，再重排它后面的待播；上一首是刚才的歌。
func TestJumpRerollsAfterThePick(t *testing.T) {
	p := New(func(func()) {})
	var tracks []music.Track
	for i := range 8 {
		tracks = append(tracks, music.Track{ID: string(rune('a' + i))})
	}
	p.Cue(tracks)
	p.at = 2
	p.track = &p.queue[2]
	p.SetReshuffleOnSwitch(true)
	before := p.Current().ID
	p.Jump(6)
	if p.at != 3 || p.Current().ID != "g" {
		t.Fatalf("jump played %v at %d, want g at 3", p.Current(), p.at)
	}
	order, _ := p.PlayOrder()
	for k := 0; k <= 2; k++ {
		if order[k] != k {
			t.Fatalf("the played order %v changed", order[:3])
		}
	}
	p.Prev()
	if p.Current().ID != before {
		t.Fatalf("previous went to %s, want %s", p.Current().ID, before)
	}
}

// 开了切歌时重排，「下一首播放」插进来的歌仍先播：打开开关和按下一首
// 都不能把它随机掉。
func TestReshuffleKeepsPlayNextFirst(t *testing.T) {
	p := New(func(func()) {})
	var tracks []music.Track
	for i := range 8 {
		tracks = append(tracks, music.Track{ID: string(rune('a' + i))})
	}
	p.Cue(tracks)
	p.at = 2
	p.track = &p.queue[2]
	p.PlayNext(music.Track{ID: "queued"})
	p.SetReshuffleOnSwitch(true)
	p.Next()
	if p.Current().ID != "queued" {
		t.Fatalf("next played %s, want the queued song", p.Current().ID)
	}
	p.Next()
	if p.at != 4 {
		t.Fatalf("the next song did not follow the queued one: at %d", p.at)
	}
}

// 刷新漫游只替换电台自己的待播项：当前歌、播放历史和手动插队都留下，
// 替换后队列按播放顺序重建，当前仍在原来的播放位置。
func TestReplaceRadioPendingKeepsCurrentHistoryAndManual(t *testing.T) {
	p := New(func(func()) {})
	p.Cue([]music.Track{{ID: "a"}, {ID: "b"}, {ID: "c"}})
	p.order = []int{2, 0, 1}
	p.at = 1
	p.track = &p.queue[0]
	p.radioIDs = map[uint64]bool{}
	for _, id := range p.queueIDs {
		p.radioIDs[id] = true
	}
	p.PlayNext(music.Track{ID: "manual"})
	order, at := p.PlayOrder()
	oldIDs := make([]uint64, len(order))
	for k, index := range order {
		oldIDs[k] = p.QueueEntryID(index)
	}
	manualID := p.QueueEntryID(1)
	if p.Queue()[1].ID != "manual" || at != 1 {
		t.Fatalf("queued %v at %d", p.Queue(), at)
	}

	p.ReplaceRadioPending([]music.Track{{ID: "n1"}, {ID: "n2"}})

	var names []string
	order, at = p.PlayOrder()
	for _, index := range order {
		names = append(names, p.Queue()[index].ID)
	}
	if !reflect.DeepEqual(names, []string{"c", "a", "manual", "n1", "n2"}) || at != 1 {
		t.Fatalf("after replacing: %v at %d", names, at)
	}
	if p.Current().ID != "a" {
		t.Fatalf("the song playing became %s", p.Current().ID)
	}
	for k := 0; k < 3; k++ {
		if p.QueueEntryID(k) != oldIDs[k] {
			t.Errorf("kept entry %d changed id %d to %d", k, oldIDs[k], p.QueueEntryID(k))
		}
	}
	if p.radioIDs[manualID] {
		t.Error("the hand-queued entry was marked as the radio's")
	}
	for _, k := range []int{0, 1, 3, 4} {
		if !p.radioIDs[p.QueueEntryID(k)] {
			t.Errorf("entry %d is not marked as the radio's", k)
		}
	}
}

// 旧电台推荐全部换掉；没有可播的新歌时不动队列。
func TestReplaceRadioPendingDropsOldBatchOrNothing(t *testing.T) {
	p := New(func(func()) {})
	p.Cue([]music.Track{{ID: "a"}, {ID: "b"}, {ID: "c"}})
	p.track = &p.queue[0]
	p.radioIDs = map[uint64]bool{}
	for _, id := range p.queueIDs {
		p.radioIDs[id] = true
	}
	p.ReplaceRadioPending([]music.Track{{ID: "x", Unavailable: true}})
	if len(p.Queue()) != 3 || p.Current().ID != "a" {
		t.Fatalf("an empty batch changed the queue: %v", p.Queue())
	}
	p.ReplaceRadioPending([]music.Track{{ID: "n1"}})
	if got := len(p.Queue()); got != 2 || p.Queue()[1].ID != "n1" {
		t.Fatalf("replaced with %v, want a and n1", p.Queue())
	}
}

// 来源仍持有旧队列时，移除待播项不重启当前歌，并在自然切歌时接管后继。
func TestRemoveQueuedOverridesRemoteQueueWithoutRestart(t *testing.T) {
	rig := newRemoteRig(t, 3)
	defer rig.p.stop()
	rig.src.set(playingState("a", 42000), nil)
	rig.settled()
	rig.poll(time.Second)
	before := rig.p.Position()
	rig.p.RemoveQueued(rig.p.QueueEntryID(1))
	if rig.p.Current().ID != "a" || rig.p.Position() != before || !rig.p.Playing() {
		t.Fatal("removing a future track restarted remote playback")
	}
	select {
	case command := <-rig.src.cmd:
		t.Fatalf("unexpected remote command %q during removal", command)
	default:
	}
	rig.src.set(playingState("b", 1000), nil)
	rig.poll(time.Second)
	rig.await("play")
	rig.settle()
	if rig.p.Current().ID != "c" || len(rig.p.Queue()) != 2 || !rig.p.Playing() {
		t.Fatal("remote source revived its removed track")
	}
}

// 点击已经播放的队列位置不从头重载，仍保持原来的播放进度。
func TestJumpQueuedCurrentDoesNotRestart(t *testing.T) {
	p := New(func(func()) {})
	p.Cue([]music.Track{{ID: "a"}, {ID: "b"}})
	p.Hold(42 * time.Second)
	p.JumpQueued(p.QueueEntryID(0))
	if p.Position() != 42*time.Second || p.Loading() || p.Current().ID != "a" {
		t.Fatal("selecting the current queue position restarted it")
	}
}

// 淡化准备前后移除其他位置不回放当前歌曲，旧预加载也不能接入被移除的待播项。
func TestRemoveQueuedAcrossTransitionHandoff(t *testing.T) {
	for _, after := range []bool{false, true} {
		t.Run(map[bool]string{false: "before", true: "after"}[after], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, posted, source := transitionPlayerFixture(t)
				p.PlayQueue([]music.Track{{ID: "a", Source: "test"}, {ID: "b", Source: "test"}, {ID: "c", Source: "test"}}, 0)
				for step := 0; step < 8; step++ {
					synctest.Wait()
					pumpTransitionPosts(posted)
				}
				remove := p.QueueEntryID(1)
				if after {
					for step := 0; step < 350 && p.Current().ID != "b"; step++ {
						advanceTransitionPlayer(p, posted, 480)
					}
					remove = p.QueueEntryID(0)
				}
				output, position, current := p.out, p.Position(), p.Current().ID
				p.RemoveQueued(remove)
				if p.out != output || p.Position() != position || p.Current().ID != current {
					t.Fatal("editing another queue position restarted the current output")
				}
				for step := 0; step < 500 && p.Current().ID != "c"; step++ {
					advanceTransitionPlayer(p, posted, 480)
					if !after && p.Current().ID == "b" {
						t.Fatal("a removed prepared track was handed off")
					}
				}
				if p.Current().ID != "c" {
					t.Fatalf("remaining successor never played: current=%+v error=%s", p.Current(), p.Err())
				}
				synctest.Wait()
				for _, recorded := range source.records() {
					if !after && recorded == "b" {
						t.Fatal("the removed prepared song was recorded as played")
					}
				}
				p.stop()
				time.Sleep(200 * time.Millisecond)
				pumpTransitionPosts(posted)
			})
		})
	}
}

// 播放中移除当前项直接接续后继；原位置在末尾时从剩余实际顺序开头继续。
func TestRemoveQueuedCurrentContinuesPlaying(t *testing.T) {
	for _, last := range []bool{false, true} {
		t.Run(map[bool]string{false: "successor", true: "wrap"}[last], func(t *testing.T) {
			p, posted, tracks := pickyQueue()
			defer p.stop()
			start, want := 0, "c"
			if last {
				start, want = 2, "a"
			}
			p.PlayTrack(tracks, start)
			settle(t, posted, p)
			p.RemoveQueued(p.QueueEntryID(start))
			settle(t, posted, p)
			if p.Current().ID != want || !p.Playing() || len(p.Queue()) != 2 {
				t.Fatalf("current removal did not continue: track=%+v playing=%t", p.Current(), p.Playing())
			}
		})
	}
}

// 下一首插入保留当前进度及其余播放顺序，随机播放时也不能重洗整个队列。
func TestPlayNextKeepsCurrentAndRemainingOrder(t *testing.T) {
	for _, shuffled := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordered", true: "shuffled"}[shuffled], func(t *testing.T) {
			p := New(func(func()) {})
			p.Cue([]music.Track{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}})
			p.at = 1
			want := []string{"a", "b", "picked", "c", "d"}
			if shuffled {
				p.order = []int{2, 0, 3, 1}
				want = []string{"c", "a", "picked", "d", "b"}
			}
			p.shuffle = shuffled
			p.track = &p.queue[p.order[p.at]]
			current := p.Current().ID
			p.Hold(42 * time.Second)
			p.repeat = RepeatOne
			changed := 0
			p.Changed = func() { changed++ }
			p.PlayNext(music.Track{ID: "picked", Source: "other", PlaybackID: "old-playback"})
			order, at := p.PlayOrder()
			var got []string
			for _, queued := range order {
				got = append(got, p.Queue()[queued].ID)
			}
			if !reflect.DeepEqual(got, want) || at != 1 {
				t.Fatalf("play order %v at %d, want %v at 1", got, at, want)
			}
			if p.Current().ID != current || !p.Playing() || p.Position() != 42*time.Second || p.Shuffle() != shuffled || p.Repeat() != RepeatOne {
				t.Fatalf("insertion interrupted playback: current %+v, position %s", p.Current(), p.Position())
			}
			if queued := p.Queue()[order[at+1]]; queued.Source != "other" || queued.PlaybackID != "" {
				t.Fatalf("new queue position inherited another playback: %+v", queued)
			}
			if _, ok := p.Session(); !ok || changed != 1 {
				t.Fatal("queue insertion was not announced for session persistence")
			}
		})
	}
}

// 空队列直接播放；已有队列则保留原曲目，下一次切歌实际播放新插入的位置。
func TestPlayNextStartsOrAdvancesToInsertedTrack(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(map[bool]string{false: "queued", true: "empty"}[empty], func(t *testing.T) {
			p, posted, queue := pickyQueue()
			defer p.stop()
			if !empty {
				p.PlayTrack(queue, 0)
				settle(t, posted, p)
			}
			p.PlayNext(queue[2])
			if !empty {
				if p.Current().ID != "a" || len(p.Queue()) != 4 {
					t.Fatal("insertion replaced the original queue or current track")
				}
				p.Next()
			}
			settle(t, posted, p)
			if p.Current().ID != "c" || !p.Playing() || p.Err() != "" {
				t.Fatalf("inserted track did not play: %+v, error %q", p.Current(), p.Err())
			}
		})
	}
}

// 重复入队是独立位置；插入不能把旧位置的失败记录或已播身份错误转移给新项。
func TestPlayNextKeepsFailedPositionsDistinct(t *testing.T) {
	p := New(func(func()) {})
	p.Cue([]music.Track{{ID: "a"}, {ID: "b"}, {ID: "b", PlaybackID: "played-b"}})
	p.playback = &playbackAttempt{failed: map[int]bool{2: true}, recoveryUsed: true}
	p.PlayNext(p.Queue()[2])
	if !reflect.DeepEqual(p.playback.failed, map[int]bool{3: true}) || !p.playback.recoveryUsed {
		t.Fatalf("insertion lost playback history: %+v", p.playback)
	}
	if p.Queue()[1].PlaybackID != "" || p.Queue()[3].PlaybackID != "played-b" {
		t.Fatalf("repeated track inherited or lost a played version: %+v", p.Queue())
	}
}

// 来源仍持有旧队列时，等其自然切歌再接管下一项，插入本身不能重启当前曲目。
func TestPlayNextOverridesOldRemoteQueueWithoutRestartingCurrent(t *testing.T) {
	rig := newRemoteRig(t, 3)
	defer rig.p.stop()
	rig.src.set(playingState("a", 42000), nil)
	rig.settled()
	rig.poll(time.Second)
	position := rig.p.Position()
	rig.p.PlayNext(music.Track{ID: "picked", Source: "remote", Duration: 200000})
	if rig.p.Current().ID != "a" || rig.p.Position() != position || !rig.p.Playing() {
		t.Fatal("insertion restarted remote playback")
	}
	select {
	case command := <-rig.src.cmd:
		t.Fatalf("insertion sent an unexpected remote command: %s", command)
	default:
	}
	rig.src.set(playingState("b", 1000), nil)
	rig.poll(time.Second)
	rig.await("play")
	rig.settle()
	if rig.p.Current().ID != "picked" || !rig.p.Playing() {
		t.Fatalf("remote source bypassed inserted track: %+v", rig.p.Current())
	}
}

// 电台已经等待后续歌曲时，手动插入可继续播放，不必等待旧电台请求返回。
func TestPlayNextResumesRadioWaitingForFeed(t *testing.T) {
	p, posted, queue := pickyQueue()
	defer p.stop()
	p.PlayRadio("station", queue[:1], func(func([]music.Track)) {})
	settle(t, posted, p)
	p.Next()
	if !p.Loading() {
		t.Fatal("radio did not wait for its feed")
	}
	p.PlayNext(queue[2])
	settle(t, posted, p)
	if p.Current().ID != "c" || !p.Playing() || p.Radio() != "station" {
		t.Fatalf("manual insertion did not resume the radio: %+v", p.Current())
	}
}

// 从收藏句插播只改变本次起点，重播仍从头开始，下一首不变。
func TestPlayInsertedAt(t *testing.T) {
	for _, queued := range []bool{false, true} {
		p := New(func(func()) {})
		if queued {
			p.Cue([]music.Track{{ID: "now"}, {ID: "next"}})
		}
		p.PlayInsertedAt(music.Track{ID: "picked"}, 3*time.Second)
		if p.Current().ID != "picked" || p.Current().StartAt != 0 || p.Position() != 3*time.Second {
			t.Fatalf("unexpected pick %v at %v", p.Current(), p.Position())
		}
		if tr, ok := p.UpNext(); queued && (!ok || tr.ID != "next") {
			t.Fatal("lost next song")
		}
	}
}

// 随机队列插播同一首后，自然结束仍回到原待播位置，不挤掉重复项。
func TestPlayInsertedResumesShuffledQueue(t *testing.T) {
	p := New(func(func()) {})
	p.Cue([]music.Track{{ID: "a"}, {ID: "b"}, {ID: "c"}})
	p.order, p.shuffle = []int{0, 2, 1}, true
	next := p.QueueEntryID(2)
	if shown, ok := p.UpNext(); !ok || shown.ID != "c" {
		t.Fatalf("插播前预告的下一首没有遵循随机顺序：%v", shown)
	}
	p.PlayInserted(music.Track{ID: "c", PlaybackID: "old", StartAt: 1200})
	if p.Current().ID != "c" || p.Current().PlaybackID != "" || p.Position() != 1200*time.Millisecond || p.QueueEntryID(p.order[p.at]) == next {
		t.Fatalf("插播位置或续播点错误：%+v", p.Current())
	}
	p.ended()
	if !p.Shuffle() || p.QueueEntryID(p.order[p.at]) != next || p.queue[p.order[p.at+1]].ID != "b" {
		t.Fatalf("原待播顺序被改变：%v，位置 %d", p.order, p.at)
	}
}

// 点播失败留在所选曲目，列表播放则跳过失败项，撤销恢复原来的暂停位置和电台。
func TestPlayInOrderUndo(t *testing.T) {
	p, ch, tracks := pickyQueue()
	defer p.stop()
	p.Restore(Session{Queue: tracks, Order: []int{2, 0, 1}, At: 1, Shuffle: true, Position: 1200})
	settle(t, ch, p)
	from := p.Position()
	p.AttachRadio("radio", func(func([]music.Track)) {})
	entry := p.QueueEntryID(0)
	undo := p.PlayTrackInOrder(tracks, 1)
	settle(t, ch, p)
	if p.Shuffle() || p.Current().ID != "b" || p.Err() == "" || !undo() {
		t.Fatal("点播失败时没有停在所选曲目或无法撤销")
	}
	if p.Current().ID != "a" || from <= 0 || p.Position() != from || p.Playing() || !p.Shuffle() || p.Radio() != "radio" || p.QueueEntryID(0) != entry || !reflect.DeepEqual(p.order, []int{2, 0, 1}) {
		session, _ := p.Session()
		t.Fatalf("撤销没有恢复原播放状态：%+v，撤销前进度 %s", session, from)
	}
	undo = p.PlayQueueInOrder(tracks, 1)
	settle(t, ch, p)
	if p.Current().ID != "c" || p.Shuffle() {
		t.Fatal("顺播未跳过失败曲目")
	}
	p.PlayNext(tracks[0])
	if undo() || len(p.Queue()) != 4 {
		t.Fatal("过期撤销覆盖了新插入的位置")
	}
}

// 原队列为空时撤销应直接停止，不能逐个移除并依次触发其它歌曲的加载。
func TestPlayInOrderUndoEmptyQueue(t *testing.T) {
	p := New(func(func()) {})
	changes := 0
	p.Changed = func() { changes++ }
	undo := p.PlayTrackInOrder([]music.Track{{ID: "a"}, {ID: "b"}, {ID: "c"}}, 1)
	if !undo() || undo() || changes != 2 || p.Current() != nil || len(p.Queue()) != 0 || p.Loading() {
		t.Fatalf("撤销后切歌 %d 次，当前曲目 %+v", changes, p.Current())
	}
}

// 接着听要排在用户插入的下一首后面，补歌也要接在同一批推荐之后，不打乱原来的顺序。
func TestEnqueueMixKeepsManualNext(t *testing.T) {
	p := New(func(func()) {})
	p.Cue([]music.Track{{ID: "a"}, {ID: "b"}, {ID: "c"}})
	p.order = []int{0, 2, 1}
	p.PlayNext(music.Track{ID: "manual"})
	mix := map[uint64]bool{}
	p.EnqueueMix([]music.Track{{ID: "x"}, {ID: "gone", Unavailable: true}}, mix)
	mix[p.QueueEntryID(4)] = true
	p.EnqueueMix([]music.Track{{ID: "y"}}, mix)
	order, at := p.PlayOrder()
	if at != 0 || len(order) != 6 || p.Current().ID != "a" {
		t.Fatalf("interrupted playback: %v at %d", order, at)
	}
	for i, want := range []string{"a", "manual", "x", "y", "c", "b"} {
		if got := p.Queue()[order[i]].ID; got != want {
			t.Fatalf("position %d: %s, want %s", i, got, want)
		}
	}
}

// 加入待播排在现有播放顺序之后，当前歌与原有位置不变，不可用的歌不入队。
func TestEnqueueAllAppendsAfterPlayOrder(t *testing.T) {
	p := &Player{}
	p.Cue([]music.Track{{ID: "a"}, {ID: "b"}})
	p.at = 0
	p.track = &p.queue[p.order[0]]
	changed := 0
	p.Changed = func() { changed++ }
	p.EnqueueAll([]music.Track{{ID: "x", PlaybackID: "old"}, {ID: "gone", Unavailable: true}, {ID: "z"}})
	order, at := p.PlayOrder()
	var got []string
	for _, queued := range order {
		got = append(got, p.Queue()[queued].ID)
	}
	if !reflect.DeepEqual(got, []string{"a", "b", "x", "z"}) || at != 0 || p.Current().ID != "a" {
		t.Fatalf("play order %v at %d current %q", got, at, p.Current().ID)
	}
	if queued := p.Queue()[order[2]]; queued.PlaybackID != "" {
		t.Fatalf("new queue position inherited another playback: %+v", queued)
	}
	if changed == 0 {
		t.Fatal("queue change was not announced for session persistence")
	}
	p.EnqueueAll(nil)
	if len(p.Queue()) != 4 {
		t.Fatal("an empty addition changed the queue")
	}
}

// 拖放前后即使随机队列里有同名条目，也只插在指定位置；过期目标不能改成队尾。
func TestExploreInsertBefore(t *testing.T) {
	p := &Player{}
	p.Cue([]music.Track{{ID: "playing"}, {ID: "twice"}, {ID: "twice"}})
	p.order = []int{0, 2, 1}
	id := p.QueueEntryID(1)
	track := music.Track{ID: "new", PlaybackID: "old"}
	if !p.EnqueueBefore(track, id) || !reflect.DeepEqual(p.order, []int{0, 2, 3, 1}) || p.Current().ID != "playing" || p.Queue()[3].PlaybackID != "" {
		t.Fatalf("inserted at the wrong position: %v", p.order)
	}
	p.RemoveQueued(id)
	if p.EnqueueBefore(track, id) || p.EnqueueBefore(track, p.QueueEntryID(0)) || len(p.Queue()) != 3 {
		t.Fatal("accepted obsolete or already playing target")
	}
}

// 按展示位置移除会跳过当前项；清空待播只留下已播和正在播的歌。
func TestRemovePlacedAndClearUpcoming(t *testing.T) {
	p := &Player{}
	p.Cue([]music.Track{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}})
	p.at = 1
	p.track = &p.queue[p.order[1]]
	p.RemovePlaced([]int{0, 1, 3})
	order, at := p.PlayOrder()
	var got []string
	for _, queued := range order {
		got = append(got, p.Queue()[queued].ID)
	}
	if !reflect.DeepEqual(got, []string{"b", "c"}) || at != 0 || p.Current().ID != "b" {
		t.Fatalf("after removing places: order %v at %d current %q", got, at, p.Current().ID)
	}
	p.ClearUpcoming()
	if order, _ := p.PlayOrder(); len(order) != 0 && p.Current() == nil {
		t.Fatalf("clearing upcoming lost the song playing: %v", order)
	}
	if p.Current().ID != "b" || len(p.Queue()) != 1 {
		t.Fatalf("after clearing upcoming: queue %v current %+v", p.Queue(), p.Current())
	}
}

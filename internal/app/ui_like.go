package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 只查询露出的红心。重新显示时复查过期结果，失败后也等到下次刷新再试。
func (l *library) needsLikeCheck(id string) bool {
	if l.likesPending[id] || l.likeWrites[id] != nil {
		return false
	}
	_, known := l.liked[id]
	if known && l.likedCache.ready && !l.likedCache.stale && !l.likesFailed[id] && !l.likeChecked[id].IsZero() {
		return false
	}
	return !known || time.Since(l.likeChecked[id]) > listsFresh
}

// wantLike notes that the heart of tr may show, to ask its source about it.
func (a *app) wantLike(tr *music.Track) {
	lib := a.favoriteLib(tr)
	if lib == nil {
		return
	}
	if a.favoriteTarget(lib, tr) != (favoriteTarget{}) {
		// 非浏览音源可能从未启动，不能把身份未知当作匿名账号。
		if lib.accountUnknown() && !lib.accountAsked && !lib.accountBusy && sameTrack(tr, a.pl.Current()) {
			a.loadAccount(lib)
		}
		return
	}
	if !lib.can("isLiked") {
		return
	}
	if tr.ShowID == "" {
		if lib.likedCache.reading || lib.accountBusy && lib.listener() == "" {
			lib.likedCache.waiting = append(lib.likedCache.waiting, tr.ID)
			return
		}
		// 只有读到末页才能断言没出现的歌曲未被喜欢；播客单集仍单独核对。
		if lib.likedComplete() {
			return
		}
	}
	if !lib.needsLikeCheck(tr.ID) {
		return
	}
	// 换歌、滚动和切页只重建局部视图，不能等主窗口再次构建才发出批量查询。
	if len(lib.wantLikes) == 0 && a.winCtx != nil {
		a.winCtx.Post(a.askLikes)
	}
	lib.wantLikes = append(lib.wantLikes, tr.ID)
}

// askLikes asks the sources about the hearts this frame showed, as it ends.
func (a *app) askLikes() {
	for _, lib := range a.libs {
		if len(lib.wantLikes) > 0 {
			a.askLiked(lib, lib.wantLikes)
			lib.wantLikes = nil
		}
	}
}

// askLiked asks a source about tracks, which show not liked until it answers.
func (a *app) askLiked(lib *library, ids []string) {
	seen := make(map[string]bool, len(ids))
	var ask []string
	for _, id := range ids {
		if !seen[id] && lib.needsLikeCheck(id) {
			seen[id] = true
			ask = append(ask, id)
		}
	}
	if len(ask) == 0 {
		return
	}
	if lib.liked == nil {
		lib.liked = map[string]bool{}
	}
	// 复查时保留旧值，避免已喜欢的红心在网络往返期间闪回空心。
	for _, id := range ask {
		if _, known := lib.liked[id]; !known {
			lib.liked[id] = false
		}
		lib.likesPending[id] = true
	}
	who := lib.listener()
	epoch := lib.likeEpoch
	versions := make(map[string]uint64, len(ask))
	for _, id := range ask {
		versions[id] = lib.likeVersions[id]
	}
	go func() {
		started := time.Now()
		liked, err := lib.src.IsLiked(ask)
		traceCollection(lib, "hearts", "plugin", 0, len(ask), started, err == nil)
		a.post(func() {
			defer bump(a.likesRev)
			// Forgotten meanwhile, as the listener signed out, it's asked anew;
			// and it's no one else's who signed in since.
			if lib.liked == nil || lib.listener() != who || lib.likeEpoch != epoch {
				return
			}
			if a.libOf(lib.id) == lib {
				a.sourceResult(lib, "Check likes", err)
			}
			for _, id := range ask {
				if !lib.likesPending[id] || lib.likeVersions[id] != versions[id] {
					continue
				}
				delete(lib.likesPending, id)
				lib.likeChecked[id] = time.Now()
				if err != nil {
					// 保留占位，避免视图重绘时对失败来源无限重发查询。
					lib.likesFailed[id] = true
				} else {
					delete(lib.likesFailed, id)
					lib.liked[id] = liked[id]
					if !liked[id] {
						delete(lib.likedCache.likedAt, id)
					}
				}
				a.resolveShortcutLike(lib, id, err == nil)
				a.finishHeartClick(lib, id, err == nil)
			}
		})
	}()
}

// 喜欢页和播放栏共用同一份结果。列表只能确认已列出的歌曲，不能覆盖在途点击。
func (a *app) syncLikedPage(lib *library, tracks, previous []music.Track) {
	if lib.liked == nil {
		lib.liked = map[string]bool{}
	}
	now := time.Now()
	// 本地命中与网络刷新可能落在同一时刻，不能用检查时间判断一首歌是否仍在新列表里。
	var present map[string]bool
	if len(previous) > 0 {
		present = make(map[string]bool, len(tracks))
	}
	for _, tr := range tracks {
		id := tr.ID
		if present != nil {
			present[id] = true
		}
		if lib.likeWrites[id] != nil {
			continue
		}
		lib.liked[id] = true
		lib.likeChecked[id] = now
		delete(lib.likesPending, id)
		delete(lib.likesFailed, id)
		a.resolveShortcutLike(lib, id, true)
		a.finishHeartClick(lib, id, true)
	}
	var recheck []string
	for _, tr := range previous {
		id := tr.ID
		if lib.likeWrites[id] != nil || present[id] {
			continue
		}
		delete(lib.liked, id)
		delete(lib.likeChecked, id)
		// 从第一页消失也可能只是被挤到下一页，丢弃旧查询后再核实。
		if lib.likesPending[id] {
			delete(lib.likesPending, id)
			lib.likeVersions[id]++
			a.resolveShortcutLike(lib, id, false)
			recheck = append(recheck, id)
		}
	}
	if len(recheck) > 0 {
		a.askLiked(lib, recheck)
	}
	bump(a.likesRev)
}

// listener is the ID of who is signed in to the source, or "".
func (l *library) listener() string {
	if l.account == nil {
		return ""
	}
	return l.account.ID
}

// isLiked reports whether the listener likes tr.
func (a *app) isLiked(tr *music.Track) bool {
	ensureSignal(&a.likesRev).Get()
	liked, _ := a.favoriteStatus(a.favoriteLib(tr), tr)
	return liked
}

// canLike reports whether tr's source likes it: an episode it may not, though
// it likes songs.
func (l *library) canLike(tr *music.Track) bool {
	if tr.ShowID != "" {
		return l.can("likeEpisode")
	}
	return l.can("like")
}

// toggleLike likes a song or an episode, or unlikes it, at once in the app
// and then with its source, which may refuse: the heart goes back then.
// Signed out, it asks the listener to sign in.
func (a *app) toggleLike(tr *music.Track) {
	lib := a.favoriteLib(tr)
	if !a.canFavorite(lib, tr) {
		return
	}
	if a.favoriteTarget(lib, tr) != (favoriteTarget{}) {
		a.toggleFavorite(lib, *tr, false)
		return
	}
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	if !lib.favoriteAccountReady() {
		if lib.accountUnknown() || lib.accountFailed {
			a.loadAccount(lib)
		}
		a.say(T("Checking…"))
		return
	}
	if a.deferHeartClick(lib, tr) {
		return
	}
	if lib.liked == nil {
		lib.liked = map[string]bool{}
	}
	a.setLike(lib, *tr, !lib.liked[tr.ID], false)
}

type likeWrite struct {
	reply     chan<- error
	confirmed bool
	track     music.Track
	quiet     bool
}

func (a *app) setLike(lib *library, tr music.Track, like, quiet bool) {
	if a.favoriteLib(&tr) != lib || !lib.favoriteAccountReady() || !lib.canLike(&tr) || a.favoriteTarget(lib, &tr) != (favoriteTarget{}) {
		return
	}
	id := tr.ID
	if pending := a.shortcutLikePending; pending != nil && pending.lib == lib && pending.track.ID == id {
		a.shortcutLikePending = nil
	}
	// 同曲目串行写入；回滚只依据服务端已确认的状态，不依赖前一次乐观更新。
	write := lib.likeWrites[id]
	if write == nil {
		write = &likeWrite{confirmed: lib.liked[id]}
		lib.likeWrites[id] = write
		defer a.sendLike(lib, id, write)
	}
	write.track, write.quiet = tr, quiet
	lib.liked[id] = like
	lib.likeChecked[id] = time.Now()
	bump(a.likesRev)
	delete(lib.likesPending, id)
	delete(lib.likesFailed, id)
	lib.likeVersions[id]++
}

func (a *app) sendLike(lib *library, id string, write *likeWrite) {
	tr, quiet, like := write.track, write.quiet, lib.liked[id]
	version, who, epoch := lib.likeVersions[id], lib.listener(), lib.likeEpoch
	send := lib.src.Like
	if tr.ShowID != "" {
		send = lib.src.LikeEpisode
	}
	go func() {
		err := send(id, like)
		a.post(func() {
			if write.reply != nil {
				if lib.likeWrites[id] != write || lib.listener() != who || lib.likeEpoch != epoch || lib.likeVersions[id] != version {
					write.reply <- music.ErrUnsupported
				} else {
					write.reply <- err
				}
				write.reply = nil
			}
			if lib.likeWrites[id] != write {
				return
			}
			// 旧账号结果不能覆盖新缓存，也不能留下阻塞后续收藏的写入占位。
			if lib.listener() != who || lib.likeEpoch != epoch || lib.liked == nil {
				delete(lib.likeWrites, id)
				return
			}
			if err == nil {
				write.confirmed = like
				a.likedChanged(lib, tr, like)
			}
			if a.libOf(lib.id) != lib || !lib.favoriteAccountReady() || !lib.canLike(&tr) || a.favoriteTarget(lib, &tr) != (favoriteTarget{}) {
				// 停用来源会复用此缓存；只结算已发请求，取消后续意图并释放占位。
				lib.liked[id] = write.confirmed
				bump(a.likesRev)
				delete(lib.likeWrites, id)
				return
			}
			if lib.likeVersions[id] != version {
				if err == nil && like == lib.liked[id] {
					delete(lib.likeWrites, id)
					return
				}
				a.sendLike(lib, id, write)
				return
			}
			delete(lib.likeWrites, id)
			if err != nil {
				lib.liked[id] = write.confirmed
				bump(a.likesRev)
				if !quiet {
					a.actionFailed(lib, err, T("That didn't work. Try again later."), "Like")
					return
				}
			} else if like && !quiet {
				// 来源确认后，才让点下这次喜欢的心形轻弹一次。
				ensureSignal(&a.likePop).Set(likePop{lib: lib, id: id, version: version})
			}
			a.sourceResult(lib, "Like", err)
		})
	}()
}

// likedChanged shows on the liked songs' page what was liked or unliked.
func (a *app) likedChanged(lib *library, tr music.Track, like bool) {
	lib.likeChecked[tr.ID] = time.Now()
	if like {
		if lib.likedCache.likedAt == nil {
			lib.likedCache.likedAt = make(map[string]time.Time)
		}
		lib.likedCache.likedAt[tr.ID] = lib.likeChecked[tr.ID]
	} else {
		delete(lib.likedCache.likedAt, tr.ID)
	}
	lib.likedCache.growthTotal = 0
	cloudOrder := lib.likedOrderList() != nil && lib.likedPaged.loaded
	if cloudOrder || lib.likedCache.refreshPending || lib.likedPaged.more {
		lib.likedCache.refreshPending = true
		if lib.likedCache.refreshOverrides == nil {
			lib.likedCache.refreshOverrides = make(map[string]likedOverride)
		}
		lib.likedCache.refreshOverrides[tr.ID] = likedOverride{Track: tr, Liked: like}
		// 成功增删会移动所有后续偏移，重查第一页并保留本机修改。
		lib.likedCache.refreshTracks = nil
		lib.likedCache.refreshOffset, lib.likedCache.refreshTotal = 0, 0
	}
	// 未打开喜欢页时，取消喜欢前后列表可能都为空，无法通过切片判断写入。
	lib.likedListRev++
	// A new list: the player may be playing the old one.
	var list []music.Track
	if like {
		list = append(list, tr)
	}
	for _, t := range lib.likedList {
		if t.ID != tr.ID {
			list = append(list, t)
		}
	}
	// 未载入的尾页也可能包含刚取消喜欢的歌曲。
	if lib.likedPaged.more && lib.likedPaged.total > 0 {
		if like {
			lib.likedPaged.total += len(list) - len(lib.likedList)
		} else {
			lib.likedPaged.total = max(len(list), lib.likedPaged.total-1)
		}
	}
	lib.likedList = list
	if lib.likedPaged.loaded && !lib.likedPaged.more {
		lib.likedPaged.total = len(list)
	}
	a.saveLikedCache(lib)
	if cloudOrder && !lib.likedPaged.loading && !lib.likedFresh && !lib.likedCache.scanPaused {
		a.freshenLiked(lib)
	}
	// 心形会先乐观更新，列表只在来源确认后增删。
	if a.library == lib && (a.route.page == pageLiked || cloudOrder) {
		bump(a.pageRev)
	}
	if like && (lib.likeWrites[tr.ID] == nil || lib.liked[tr.ID]) && a.favoriteTarget(lib, &tr) == (favoriteTarget{}) {
		a.autoSuggestPlaylist(lib, tr)
	}
}

// likeCurrent likes the song playing, or unlikes it, from the keyboard (⌘D),
// which shows no heart: a toast says which it did.
func (a *app) likeCurrent() {
	tr := a.pl.Current()
	if tr == nil {
		return
	}
	lib := a.favoriteLib(tr)
	if !a.canFavorite(lib, tr) || a.deferHeartClick(lib, tr) {
		return
	}
	a.toggleLike(tr)
	if a.favoriteTarget(lib, tr) != (favoriteTarget{}) || !lib.favoriteAccountReady() {
		return
	}
	if !a.isLiked(tr) {
		a.playNotice(T("Removed from Liked Songs"))
	} else {
		a.playNotice(T("Added to Liked Songs"))
	}
}

// likeButton is a heart that likes tr: filled in red once liked. Liking
// likePop is the like a source confirmed, for the heart that asked to bounce.
type likePop struct {
	lib     *library
	id      string
	version uint64
}

// likeButton is a heart that likes tr: filled in red once liked. It fills at
// once, and the heart that was clicked bounces once when its source confirmed
// the like; hearts elsewhere only change color, and one the source refuses
// goes back without a bounce. Unliking lets it give a little. A source that
// has no likes shows none.
func (a *app) likeButton(tr *music.Track, size float32, color s.Color, likedInk ...s.Color) ui.Element {
	lib := a.favoriteLib(tr)
	if !a.canFavorite(lib, tr) {
		return ui.Element{}
	}
	a.wantLike(tr)
	liked := ui.NewMemo(func() bool { return a.isLiked(tr) })
	checking := ui.NewMemo(func() bool {
		a.likesRev.Get()
		return a.heartUnconfirmed(lib, tr)
	})
	icon := func() *ui.SVG {
		if checking.Get() {
			return iconHeartChecking
		}
		if liked.Get() {
			return iconHeartFill
		}
		return iconHeart
	}
	ink := func() s.Color {
		if liked.Get() {
			if len(likedInk) > 0 {
				return likedInk[0]
			}
			return a.pal.accent
		}
		return color
	}
	label := func() string {
		if checking.Get() {
			return T("Checking like status…")
		}
		if liked.Get() {
			return T("Unlike")
		}
		return T("Like")
	}
	b := iconButtonDyn(icon, size, ink, label)
	a.heartPlaylists(b, lib, tr, label)
	scale := ui.NewAnimated(1, ui.Animation{Spring: ui.SpringOptions{Duration: 550 * time.Millisecond, Bounce: 0.55}})
	b.Style(s.Scale(scale.Get))
	var asked uint64 // the like this heart waits for its source to confirm
	b.OnClick(func() {
		switch {
		case lib.signedOut():
		case liked.Get():
			scale.Jump(0.8)
			scale.Set(1)
		}
		before := lib.likeVersions[tr.ID]
		a.toggleLike(tr)
		if a.isLiked(tr) && lib.likeVersions[tr.ID] != before {
			asked = lib.likeVersions[tr.ID]
		}
	})
	// 只有点下这次喜欢的那个心形轻弹一次；已取消、换了歌或行被复用后都不补播。
	ui.Watch(func() bool {
		pop := ensureSignal(&a.likePop).Get()
		return asked != 0 && pop.version == asked && pop.id == tr.ID && pop.lib == lib
	}, func(again, _ bool) {
		if !again {
			return
		}
		asked = 0
		if !ui.Current().Preferences().ReduceMotion {
			scale.Jump(0.75)
			scale.Set(1)
		}
	})
	return b
}

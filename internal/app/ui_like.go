package app

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// likes are the songs and episodes the listener likes, which hearts show
// filled. A source can't always list them all: those shown are asked about, a
// frame's at a time, once each.

// wantLike notes that the heart of tr may show, to ask its source about it.
func (a *app) wantLike(tr *music.Track) {
	lib := a.trackLib(tr)
	if !lib.can("isLiked") {
		return
	}
	if _, known := lib.liked[tr.ID]; known {
		return
	}
	if lib.liked == nil {
		lib.liked = map[string]bool{}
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
		if _, known := lib.liked[id]; !known && !seen[id] {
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
	// Asked: they don't come up again, whatever it answers.
	for _, id := range ask {
		lib.liked[id] = false
		lib.likesPending[id] = true
	}
	who := lib.listener()
	epoch := lib.likeEpoch
	versions := make(map[string]uint64, len(ask))
	for _, id := range ask {
		versions[id] = lib.likeVersions[id]
	}
	go func() {
		liked, err := lib.src.IsLiked(ask)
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
				if lib.likeVersions[id] != versions[id] {
					continue
				}
				delete(lib.likesPending, id)
				if err != nil {
					// 保留占位，避免视图重绘时对失败来源无限重发查询。
					lib.likesFailed[id] = true
				} else {
					delete(lib.likesFailed, id)
					lib.liked[id] = liked[id]
				}
				a.resolveShortcutLike(lib, id, err == nil)
			}
		})
	}()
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
	return a.trackLib(tr).liked[tr.ID]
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
	lib := a.trackLib(tr)
	if lib.signedOut() {
		a.promptSignIn(lib)
		return
	}
	if !lib.canLike(tr) {
		return
	}
	if lib.liked == nil {
		lib.liked = map[string]bool{}
	}
	a.setLike(lib, *tr, !lib.liked[tr.ID], false)
}

type likeWrite struct {
	confirmed bool
	track     music.Track
	quiet     bool
}

func (a *app) setLike(lib *library, tr music.Track, like, quiet bool) {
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
			if a.libOf(lib.id) != lib {
				// 停用来源会复用此缓存；只结算已发请求，取消后续意图并释放占位。
				lib.liked[id] = write.confirmed
				bump(a.likesRev)
				delete(lib.likeWrites, id)
				return
			}
			if lib.likeVersions[id] != version {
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
			}
			a.sourceResult(lib, "Like", err)
		})
	}()
}

// likedChanged shows on the liked songs' page what was liked or unliked.
func (a *app) likedChanged(lib *library, tr music.Track, like bool) {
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
	lib.likedList = list
	// 心形会先乐观更新，列表只在来源确认后增删。
	if a.library == lib && a.route.page == pageLiked {
		bump(a.pageRev)
	}
	if like {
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
	lib := a.trackLib(tr)
	if !lib.canLike(tr) {
		return
	}
	a.toggleLike(tr)
	switch {
	case lib.signedOut():
		return // asked to sign in
	case !a.isLiked(tr):
		a.toast = T("Removed from Liked Songs")
	default:
		a.toast = T("Added to Liked Songs")
	}
}

// likeButton is a heart that likes tr: filled in red once liked. Liking
// pops it in on a spring while a ring swells around it and confetti flies
// out; unliking lets it give a little. A source that has no likes shows none.
func (a *app) likeButton(tr *music.Track, size float32, color s.Color, likedInk ...s.Color) ui.Element {
	c := ui.Current()
	lib := a.trackLib(tr)
	if !lib.canLike(tr) {
		return ui.Element{}
	}
	a.wantLike(tr)
	liked := ui.NewMemo(func() bool { return a.isLiked(tr) })
	icon := func() *ui.SVG {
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
		if liked.Get() {
			return T("Unlike")
		}
		return T("Like")
	}
	// The burst goes on a wrapper, which the heart's pop does not scale.
	wrap := ui.Box().Style(s.Align(s.Center), s.Justify(s.Center))
	var b ui.Element
	wrap.Children(func() { b = iconButtonDyn(icon, size, ink, label) })
	scale := ui.NewAnimated(1, ui.Animation{Spring: ui.SpringOptions{Duration: 550 * time.Millisecond, Bounce: 0.55}})
	b.Style(s.Scale(scale.Get))
	burst := ui.NewSignal(time.Time{})
	b.OnClick(func() {
		switch {
		case lib.signedOut():
		case liked.Get():
			scale.Jump(0.8)
			scale.Set(1)
		default:
			scale.Jump(0.2)
			scale.Set(1)
			burst.Set(c.Now())
		}
		a.toggleLike(tr)
	})
	accent := a.pal.accent
	ui.Effect(func() {
		if !burst.Get().IsZero() {
			wrap.Repaint()
		}
	})
	wrap.DrawOver(func(p *ui.Painter, r ui.Rect) {
		start := burst.Peek()
		if start.IsZero() {
			return
		}
		if drawBurst(p, r, size, p.Now().Sub(start), accent) {
			p.AnimationFrame()
		}
	})
	return wrap
}

// burstColors are the confetti's colors, around the heart's red.
var burstColors = []s.Color{
	s.Hex("#ff4d6d"), s.Hex("#ff9f1c"), s.Hex("#ffd166"),
	s.Hex("#c77dff"), s.Hex("#4cc9f0"), s.Hex("#ff70a6"),
}

const burstTime = 750 * time.Millisecond

// drawBurst draws the burst of a heart of size in r, at elapsed since the
// like, and reports whether it goes on.
func drawBurst(p *ui.Painter, r ui.Rect, size float32, elapsed time.Duration, accent s.Color) bool {
	t := float32(elapsed) / float32(burstTime)
	if t >= 1 || t < 0 {
		return false
	}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	out := func(x float32) float32 { return 1 - (1-x)*(1-x)*(1-x) } // ease out

	// The ring swells from the heart and thins away, in the first half.
	if rt := t * 2; rt < 1 {
		radius := size * (0.35 + 0.65*out(rt))
		width := size * 0.22 * (1 - rt)
		ring := (&ui.Path{}).Circle(cx, cy, radius)
		p.StrokePath(ring, width, accent.Alpha(0.9*(1-rt)))
	}

	// Two rings of confetti fly out, slowing, shrinking and fading; the
	// inner one a little behind and turned, as if thrown at once.
	for ring := range 2 {
		lag := float32(ring) * 0.08
		pt := (t - 0.12 - lag) / (0.88 - lag)
		if pt <= 0 {
			continue
		}
		pt = min(pt, 1)
		const n = 7
		dist := size * (0.55 + (1.15-0.25*float32(ring))*out(pt))
		dot := size * (0.16 - 0.04*float32(ring)) * (1 - pt*pt)
		alpha := 1 - pt*pt
		for i := range n {
			angle := (float64(i)/n + float64(ring)*0.5/n - 0.25) * 2 * math.Pi
			x := cx + dist*float32(math.Cos(angle))
			y := cy + dist*float32(math.Sin(angle))
			color := burstColors[(i+ring*3)%len(burstColors)].Alpha(alpha)
			p.Fill(ui.Rect{X: x - dot, Y: y - dot, W: 2 * dot, H: 2 * dot}, color, dot)
		}
	}
	return true
}

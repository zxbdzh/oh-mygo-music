package app

import (
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// 间奏期间显示热评，点开评论时保留原来的播放页面。

const (
	quietLeast = 8 * time.Second         // the shortest quiet a comment shows in
	quietLead  = 1200 * time.Millisecond // into the quiet before it shows
	quietTail  = 1000 * time.Millisecond // before the singing, it is gone
	quietSlot  = 10 * time.Second        // about how long each shows in a long quiet
	quietRunes = 140                     // the longest comment shown
)

// quietState is the quiet parts of the song Now Playing shows, and the
// comment shown in one, kept as it fades away.
type quietState struct {
	track  string
	lines  int // how many lines they were found among
	first  *lyrics.Line
	loaded bool
	quiets []lyrics.Quiet
	cm     *music.Comment
}

// quietComment returns the hot comment to show at pos, nil for none, and
// how long until that changes, 0 for never.
func (a *app) quietComment(tr *music.Track, lines []lyrics.Line, loaded bool, pos time.Duration) (*music.Comment, time.Duration) {
	if !a.settings.HotComments {
		return nil, 0
	}
	qs := &a.quiet
	key := a.lyricKey(tr)
	var first *lyrics.Line
	if len(lines) > 0 {
		first = &lines[0]
	}
	if qs.track != key || qs.lines != len(lines) || qs.first != first || qs.loaded != loaded || qs.quiets == nil {
		qs.track, qs.lines, qs.first, qs.loaded = key, len(lines), first, loaded
		qs.quiets = lyrics.Quiets(lines, tr.Length(), quietLeast)
		if len(lines) == 0 && loaded && tr.Length() >= quietLeast {
			qs.quiets = []lyrics.Quiet{{From: 0, To: tr.Length()}}
		}
		if qs.quiets == nil {
			qs.quiets = []lyrics.Quiet{}
		}
	}
	var hot []*music.Comment
	if cs := &a.comments; cs.track == tr.Source+"\x00"+tr.ID {
		for _, cm := range cs.topComments() {
			if n := utf8.RuneCountInString(cm.Text); n > 0 && n <= quietRunes {
				hot = append(hot, cm)
			}
		}
	}
	if len(hot) == 0 {
		return nil, 0
	}
	shown := 0 // the comments the quiets before showed
	for _, q := range qs.quiets {
		from, to := q.From+quietLead, q.To-quietTail
		if pos < from {
			return nil, from - pos
		}
		// As many as fit about a slot each, sharing the quiet evenly.
		slots := max(1, int((to-from+quietSlot/2)/quietSlot))
		each := (to - from) / time.Duration(slots)
		if pos < to {
			slot := min(int((pos-from)/each), slots-1)
			next := to
			if slot+1 < slots {
				next = from + time.Duration(slot+1)*each
			}
			return hot[(shown+slot)%len(hot)], next - pos
		}
		shown += slots
	}
	return nil, 0
}

// 热评可能先于歌词或在暂停后返回，是否显示由歌曲位置决定，与歌词控件是否挂载无关。
func (a *app) quietShown(tr *music.Track, lines []lyrics.Line, loaded bool) (dim float32, shown bool, wait time.Duration) {
	c := ui.Current()
	pl := a.pl
	// 失败后必须能原位重试，主动选择空白样式时也不叠加文字。
	if pl.LyricsFailed() || a.npPane.Get() == paneStage && a.stageStyleFor(tr) == "mod:blank:blank" {
		return 0, false, 0
	}
	if a.npPane.Get() == paneStage && (a.stagePanelOpen.Get() || a.npDrawer.Get() != 0) {
		return 0, false, 0
	}
	cm, next := a.quietComment(tr, lines, loaded, a.lyricPosition())
	if pl.Playing() && !c.WindowHidden().Get() && next > 0 {
		wait = time.Duration(float64(next)/max(0.5, pl.Speed())) + 20*time.Millisecond
	}
	if cm != nil {
		dim = 1
		a.quiet.cm = cm
	}
	return dim, cm != nil, wait
}

// quietFaded is how much of the lyrics shows under a hot comment.
const quietFaded = 0.06

// quietUnder fades e, the lyrics, under a hot comment as far in as dim,
// and hides it once the comment is all in.
func quietUnder(e ui.Element, dim float32) ui.Element {
	if dim > 0.98 {
		e.Style(s.Opacity(0)).IgnoreInput(true)
	} else if dim > 0.01 {
		e.Style(ui.LiveOpacity(1 - (1-quietFaded)*dim))
	}
	return e
}

// quietCard shows the hot comment kept, top down the pane, as far in as
// dim.
func (a *app) quietCard(dim, top float32) {
	a.hotCard(dim, 22, func(card ui.Element) { card.Style(s.Position(s.Absolute), s.Top(top), s.Left(0), s.Right(24)) })
}

// 间奏只显示两行短评，在下方给随时出现的播放控件留出空间。
func (a *app) stageQuiet(dim, f, w float32) {
	if dim <= 0.01 || a.quiet.cm == nil {
		return
	}
	ui.Column().Key("quiet-stage").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(100), s.Align(s.Center)).PassThrough(true).Children(func() {
		a.hotCard(dim, min(24, max(18, f*0.45)), func(card ui.Element) { card.Style(s.Width(min(760, w*0.72))) })
	})
}

// hotCard shows the hot comment kept, its words at size, as far in as dim;
// place puts it where it goes.
func (a *app) hotCard(dim, size float32, place func(ui.Element)) {
	cm := a.quiet.cm
	if dim <= 0.01 || cm == nil {
		return
	}
	card := ui.ButtonBase().Key("quiet").Style(s.Direction(s.Vertical), s.Align(s.Start), s.Padding(16, 12), s.Gap(14), s.Radius(14)).FocusRing(false).Label(T("View Comments"))
	place(card)
	// Each comment rises in on its own as it takes the last one's place.
	card.Style(s.Opacity(dim), s.Enter(s.Y(16), s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Pose: true, Opacity: true, Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 700 * time.Millisecond, Bounce: 0.1}}}))
	ink := white
	if a.readingLight() {
		ink = readingInk
	}
	text, label, author, likes := ink.Alpha(0.92), ink.Alpha(0.5), ink.Alpha(0.6), ink.Alpha(0.45)
	hover := ink.Alpha(0.06)
	if a.stageChromeLight() {
		ink := a.stagePalette.ink
		text, label, author, likes = ink.primary, ink.secondary, ink.secondary, ink.secondary
		hover = ink.primary.Alpha(0.04)
	}
	card.Style(s.Hover(s.Background(hover)))
	card.Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.TextColor(label)).Children(func() {
			ui.Icon(iconComment).Style(s.Width(14), s.Height(14))
			ui.Text(T("Top Comment")).Style(s.FontSize(12.5), s.FontWeight(700), s.LetterSpacing(0.6))
		})
		lines := 6
		if a.npPane.Peek() == paneStage {
			lines = 2
		}
		ui.Text(cm.Text).Style(s.FontSize(size), s.FontWeight(600), s.LineHeight(1.5), s.TextColor(text), s.MaxLines(lines))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			a.avatar(cm.AvatarURL, 22, text.Alpha(0.12))
			ui.Text(cm.Author).Style(s.FontSize(13), s.TextColor(author), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			if cm.Likes > 0 {
				ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Margin(0, 0, 0, 6), s.TextColor(likes)).Children(func() {
					ui.Icon(iconThumb).Style(s.Width(13), s.Height(13))
					ui.Text(count(cm.Likes)).Style(s.FontSize(12), s.FontFeatures("tnum"))
				})
			}
		})
	})
	card.OnClick(func() {
		a.setNowPlayingDrawer(paneComments)
	})
}

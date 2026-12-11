package app

import (
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

// Through the quiet parts of a song, its intro, an interlude or its outro,
// the lyrics dim, and one of its top comments rises in where they were, down
// the lyrics pane or in the middle of the stage, with who wrote it and how
// many liked it, giving way as the singing comes back. A long quiet shows a
// few, one after another; a song without lyrics shows them all along. A click
// on one opens the comments. The listener turns them on (settings.HotComments)
// for a source with comments.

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

// quietShown returns how far a hot comment has come in on el, the
// lyrics, from 0 to 1, keeping it to show as it goes, and whether one
// shows now.
func (a *app) quietShown(el ui.Element, tr *music.Track, lines []lyrics.Line, loaded bool) (float32, bool) {
	c := ui.Current()
	pl := a.pl
	cm, next := a.quietComment(tr, lines, loaded, a.lyricPosition())
	// TODO(mygo 1.0): c.WindowHidden() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	if pl.Playing() && !c.WindowHidden() && next > 0 {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(time.Duration(float64(next)/max(0.5, pl.Speed())) + 20*time.Millisecond)
	}
	to := float32(0)
	if cm != nil {
		to = 1
	}
	dim := el.AnimateTo("quiet", to, ui.Animation{Duration: 600 * time.Millisecond})
	if cm != nil {
		a.quiet.cm = cm
	}
	return dim, cm != nil
}

// quietFaded is how much of the lyrics shows under a hot comment.
const quietFaded = 0.06

// quietUnder fades e, the lyrics, under a hot comment as far in as dim,
// and hides it once the comment is all in.
func quietUnder(e ui.Element, dim float32) ui.Element {
	if dim > 0.98 {
		e.Invisible()
	} else if dim > 0.01 {
		e.Style(ui.LiveOpacity(1 - (1-quietFaded)*dim))
	}
	return e
}

// quietCard shows the hot comment kept, top down the pane, as far in as
// dim.
func (a *app) quietCard(dim, top float32) {
	a.hotCard(dim, 22, func(card ui.Element) { card.Absolute().Top(top).Left(0).Right(24) })
}

// stageQuiet shows the hot comment kept in the middle of the stage, w
// wide, its lines sung at f, as far in as dim.
func (a *app) stageQuiet(dim, f, w float32) {
	if dim <= 0.01 || a.quiet.cm == nil {
		return
	}
	ui.Column().Key("quiet-stage").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center)).PassThrough(true).Children(func() {
		a.hotCard(dim, min(34, max(24, f*0.55)), func(card ui.Element) { card.Style(s.Width(min(760, w*0.6))) })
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
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	seen := ui.Local(card, "seen", func() string { return "" })
	if *seen != cm.ID {
		*seen = cm.ID
		// TODO(mygo 1.0): animations keyed on an element are gone: Jump, Velocity and Settled are methods of the *ui.Animated made once (see docs/ui/migration.md#animation)
		card.Jump("in", 0)
	}
	// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
	in := card.AnimateTo("in", 1, ui.Animation{Spring: ui.SpringOptions{Duration: 700 * time.Millisecond, Bounce: 0.1}})
	// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
	// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
	card.Style(ui.LiveOpacity(min(dim, max(0, in)))).Translate(0, (1-in)*16)
	text, label, author, likes := white.Alpha(0.92), white.Alpha(0.5), white.Alpha(0.6), white.Alpha(0.45)
	hover := white.Alpha(0.06)
	if a.stageChromeLight() {
		ink := a.stagePalette.ink
		text, label, author, likes = ink.primary, ink.secondary, ink.secondary, ink.secondary
		hover = ink.primary.Alpha(0.04)
	}
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if card.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		card.Style(s.Background(hover))
	}
	card.Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.TextColor(label)).Children(func() {
			ui.Icon(iconComment).Style(s.Width(14), s.Height(14))
			ui.Text(T("Top Comment")).Style(s.FontSize(12.5), s.FontWeight(700), s.LetterSpacing(0.6))
		})
		ui.Text(cm.Text).Style(s.FontSize(size), s.FontWeight(600), s.LineHeight(1.5), s.TextColor(text), s.MaxLines(6))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			a.avatar(cm.AvatarURL, 22, text.Alpha(0.12))
			ui.Text(cm.Author).Style(s.FontSize(13), s.TextColor(author), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if cm.Likes > 0 {
				ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Margin(0, 0, 0, 6), s.TextColor(likes)).Children(func() {
					ui.Icon(iconThumb).Style(s.Width(13), s.Height(13))
					ui.Text(count(cm.Likes)).Style(s.FontSize(12), s.FontFeatures("tnum"))
				})
			}
		})
	})
	// TODO(mygo 1.0): this handler changes a.npPane, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	card.OnClick(func() {
		a.npPane = paneComments
	})
}

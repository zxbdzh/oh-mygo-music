package app

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/listening"
)

var iconAudiobook = strokeIcon(`<path d="M 12 6 Q 7 3 2 5 V 19 Q 7 17 12 20 Q 17 17 22 19 V 5 Q 17 3 12 6 V 20"/>`)

func (a *app) bookSwitch(p palette, wide bool) {
	v := &a.books
	ensureSignal(&v.rev).Get()
	label, icon, tip := T("Audiobooks"), iconAudiobook, T("Choose a book in Tomato")
	click := func() { a.startBook(bookPick{}) }
	if v.cancel != nil {
		label, icon, tip = T("Cancel audiobook loading"), iconX, T("Cancel audiobook loading")
		click = a.cancelBook
	} else if m := a.bookMode; m != nil {
		label, icon, tip = T("Music"), iconNote, T("Return to music")
		if tr := m.Current(); tr != nil {
			tip = strings.Join([]string{tr.Name, clock(time.Duration(m.Position) * time.Millisecond), speedText(a.settings.PlaybackSpeed)}, " · ")
		}
		click = a.returnMusic
	} else if last := v.status.Latest; last != nil && v.status.User != "" && v.status.Legacy == 0 {
		name, chapter, _ := strings.Cut(last.ID, "-")
		if last.Album.Name != "" {
			name = last.Album.Name
		}
		if last.Name != "" {
			chapter = last.Name
		}
		tip = Tf("Resume %s", name) + " · " + chapter + " · " + clock(time.Duration(last.StartAt)*time.Millisecond) + " · " + speedText(a.bookSpeed(v.status.User).Value)
	}
	button := barButton(roundButton(16, p.text, label)).Key("book-switch").Tooltip(tip).OnClick(click)
	if wide {
		button.Style(s.Width(82), s.Gap(5))
	}
	button.Children(func() {
		ui.Icon(icon).Style(s.Width(16), s.Height(16), s.NoShrink(true))
		if wide {
			if v.cancel != nil {
				label = T("Preparing…")
			}
			ui.Text(label).Style(s.FontSize(12), s.FontWeight(600), s.SingleLine(true))
		}
	})
}

func (a *app) bookSkip(seconds int, ink s.Color) {
	label, face := T("Back 15 seconds"), "−15"
	if seconds > 0 {
		label, face = T("Forward 15 seconds"), "+15"
	}
	barButton(roundButton(16, ink, label)).Key(seconds).Tooltip(label).OnClick(func() {
		pl := a.pl
		pos := max(0, pl.Position()+time.Duration(seconds)*time.Second)
		// 章末不是下一章的第一帧，不能让定位本身触发换章。
		if d := pl.Duration(); d > 0 {
			pos = min(pos, max(0, d-time.Millisecond))
		}
		pl.Seek(pos)
	}).Children(func() {
		ui.Text(face).Style(s.FontSize(13), s.FontWeight(650), s.FontFeatures("tnum"))
	})
}

func (a *app) bookPrompt() {
	v, p := &a.books, a.pal
	open := ensureSignal(&v.prompt)
	a.dialog(open, func(backdrop, panel ui.Element) {
		problem := v.problem
		if problem == nil {
			return
		}
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		panel.Style(s.Width(410), s.Padding(20), s.Gap(12), s.Radius(16), s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.hairline))
		title, detail := T("Cannot play this chapter"), problem.message
		if problem.claim {
			title = T("Use previous listening records?")
			detail = T("These records have no account. Adding them to this profile does not turn on sync.")
		}
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			ui.Text(title).Style(s.Grow(1), s.FontSize(18), s.FontWeight(650), s.TextColor(p.text))
			iconButton(iconX, 14, p.muted, T("Close")).OnClick(func() { open.Set(false) })
		})
		ui.Text(detail).Style(s.FontSize(13), s.LineHeight(1.5), s.TextColor(p.muted))
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			q := problem.pick
			if problem.claim {
				actionButton(T("Not now")).OnClick(func() { open.Set(false); a.claimBooks(q, "keep") })
				primaryButton(T("Add to this profile")).OnClick(func() { open.Set(false); a.claimBooks(q, "import") })
				return
			}
			pick := T("Choose a chapter")
			r := route{src: listening.Source, page: pageShow, id: q.ShowID}
			if q.ShowID == "" {
				pick, r.page = T("Choose a book"), pageHome
			}
			actionButton(pick).OnClick(func() { open.Set(false); a.open(r) })
			primaryButton(T("Retry")).OnClick(func() { open.Set(false); a.startBook(q) })
		})
	})
}

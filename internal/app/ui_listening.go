package app

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/listening"
	"mygo-music/internal/music"
)

func (v *listeningView) summary() string {
	switch {
	case v.message != "":
		return v.message
	case v.busy:
		return T("Syncing…")
	case v.session == nil:
		return T("Off")
	case v.status.Last > 0:
		return T("Last synced ") + time.UnixMilli(v.status.Last).Format("01-02 15:04")
	default:
		return T("Waiting for the first sync")
	}
}

func (a *app) listeningButton(lib *library, p palette) {
	v := &a.books
	ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
		actionButton(T("Audiobook progress sync")).Key("listening-settings").OnClick(func() {
			v.draft = listening.Config{Directory: "myMusic/"}
			if a.settings.Listening != nil {
				v.draft = *a.settings.Listening
			}
			v.password, v.book, v.resume = "", "", nil
			ensureSignal(&v.open).Set(true)
			a.readListener(lib)
			bump(v.rev)
		})
		ui.DynamicOn(ensureSignal(&v.rev).Get, func(int) {
			ui.Text(v.summary()).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
		})
	})
}

func (a *app) listeningDialog() {
	a.bookPrompt()
	v, p := &a.books, a.pal
	open := ensureSignal(&v.open)
	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			v.password = ""
			v.resume = nil
		}
	})
	a.dialog(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.35)))
		panel.Style(s.Width(470), s.Padding(22), s.Radius(18), s.Gap(12), s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.hairline))
		ui.DynamicOn(ensureSignal(&v.rev).Get, func(int) {
			lib := a.libOf(listening.Source)
			if lib == nil {
				return
			}
			title := T("Audiobook progress sync")
			if v.book != "" {
				title = T("Choose where to continue")
			}
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Text(title).Style(s.FontSize(17), s.FontWeight(700), s.TextColor(p.text))
				ui.Spacer()
				actionButton(T("Close")).OnClick(func() { open.Set(false) })
			})
			if v.book != "" {
				a.listeningChoices(v.book, p)
				if v.message != "" {
					ui.Text(v.message).Style(s.FontSize(12), s.TextColor(p.muted))
				}
				return
			}
			name := T("Guest")
			if v.status.User == "" {
				name = T("Waiting for identity")
			} else if v.status.User != "guest" {
				name = T("Signed in")
				if lib.account != nil {
					name = lib.account.Name
				}
			}
			ui.Text(name+"  ·  "+v.summary()).Style(s.FontSize(13), s.TextColor(p.muted))
			ui.ScrollView().Style(s.MaxHeight(370), s.Gap(10)).Children(func() {
				if v.session == nil {
					credHint := T("Reuses myMusic's address and folder. The password goes to the Windows Credential Manager.")
					if runtime.GOOS == "darwin" {
						credHint = T("Reuses myMusic's address and folder. The password goes to the macOS Keychain.")
					}
					ui.Text(credHint).Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
					field := func(label, hint string, value *string, secret bool) {
						ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Text(label).Style(s.Width(64), s.FontSize(13))
							draftInput(value).Placeholder(hint).Password(secret).Key(label).Label(label).Disabled(v.saving).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13))
						})
					}
					field(T("Server"), "https://example.com/dav/", &v.draft.Server, false)
					field(T("Folder"), "myMusic/", &v.draft.Directory, false)
					field(T("Username"), T("WebDAV username"), &v.draft.Username, false)
					field(T("Password"), T("Leave empty to keep the saved one"), &v.password, true)
					blocked := v.saving || v.status.User == ""
					if v.status.Legacy > 0 {
						ui.Text(fmt.Sprintf(T("%d books from the old profile: sync them to this one?"), v.status.Legacy)).Style(s.FontSize(13))
						ui.Row().Style(s.Gap(8)).Children(func() {
							actionButton(T("Merge into this profile and turn on")).Disabled(blocked).OnClick(func() { a.configureListening(lib, "import") })
							actionButton(T("Keep old records on this computer and turn on")).Disabled(blocked).OnClick(func() { a.configureListening(lib, "keep") })
						})
					} else {
						actionButton(T("Turn on sync")).Disabled(blocked).OnClick(func() { a.configureListening(lib, "keep") })
					}
				} else {
					c := v.session.Config
					ui.Text(c.Server+"  ·  "+c.Directory).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(p.muted))
					ui.Row().Style(s.Gap(10)).Children(func() {
						actionButton(T("Sync now")).Disabled(v.busy || v.saving).OnClick(func() { a.syncListening(true) })
						actionButton(T("Turn off sync")).Disabled(v.saving).OnClick(func() { a.configureListening(lib, "") })
					})
					books := make([]string, 0, len(v.status.Marks))
					for book := range v.status.Marks {
						books = append(books, book)
					}
					sort.Slice(books, func(i, j int) bool {
						return v.status.Marks[books[i]].Updated > v.status.Marks[books[j]].Updated
					})
					if len(books) > 10 {
						books = books[:10]
					}
					if len(books) > 0 {
						ui.Text(T("Recent positions")).Style(s.FontSize(13), s.FontWeight(600))
					}
					for _, book := range books {
						a.listeningChoices(book, p)
					}
				}
			})
		})
	})
}

// 最近进度只读：显示那台设备停在哪儿，点了就从那条进度接着听。
func (a *app) listeningChoices(book string, p palette) {
	v := &a.books
	mark, ok := v.status.Marks[book]
	if !ok {
		return
	}
	name := T("Book ") + book
	chapters := map[string]string{}
	if lib := a.libOf(listening.Source); lib != nil {
		if d := lib.shows[book]; d != nil && d.show != nil {
			name = d.show.Name
			for _, episode := range d.episodes {
				chapters[episode.ID] = episode.Name
			}
		}
	}
	chapter := chapters[book+"-"+mark.Chapter]
	if chapter == "" {
		chapter = T("Chapter ") + mark.Chapter
	}
	label := fmt.Sprintf(T("Device %.6s"), mark.Device)
	if mark.Device == v.status.Device {
		label = T("This computer")
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(name).Style(s.FontSize(14), s.FontWeight(600), s.SingleLine(true))
			ui.Text(chapter+"   "+clock(time.Duration(mark.Position/1000)*time.Second)).Style(s.FontSize(13), s.SingleLine(true))
			ui.Text(label+"  ·  "+time.UnixMilli(mark.Updated).Format("01-02 15:04")).Style(s.FontSize(12), s.TextColor(p.muted))
		})
		actionButton(T("Continue")).Disabled(v.saving).OnClick(func() {
			track := music.Track{Source: listening.Source, ShowID: book, ID: book + "-" + mark.Chapter, Name: chapter, Resume: true}
			a.playTrackFrom(name, []music.Track{track}, 0)
		})
	})
}

func (a *app) configureListening(lib *library, legacy string) {
	v := &a.books
	p, ok := lib.src.(listening.Plugin)
	if !ok || v.saving {
		return
	}
	a.cancelBook()
	password, c, user := v.password, v.draft, v.status.User
	v.password, v.saving = "", true
	v.epoch++
	epoch := v.epoch
	bump(v.rev)
	go func() {
		req := listening.Request{"user": user, "op": "disable"}
		var err error
		if legacy != "" {
			c, err = c.Normalize()
			if err == nil {
				err = c.Store(password)
			}
			req = listening.Request{"user": user, "op": "enable", "binding": c.Binding(), "legacy": legacy}
		}
		r := listening.Result{Err: err}
		if err == nil {
			r = p.Listening(context.Background(), req)
		}
		a.post(func() {
			if v.epoch != epoch {
				return
			}
			v.saving = false
			if r.Err == nil {
				if old := v.session; old != nil {
					old.Close()
					v.session = nil
					v.busy = false
					v.again = false
				}
				if v.local != nil {
					v.local.Close()
					v.local = nil
				}
				if legacy != "" {
					a.settings.Listening = &c
					if a.settings.save() != nil {
						r.Err = errors.New(T("Could not save the WebDAV settings, try again"))
					} else {
						v.session = listening.New(p, c, r)
						a.syncListening(false)
					}
				}
				if canResumeBooks(lib) && v.session == nil && v.local == nil {
					v.local = listening.New(p, listening.Config{}, r)
				}
				lib.homeAt = time.Time{}
				if d := lib.browses["history"]; d != nil {
					d.at = time.Time{}
				}
			}
			a.listeningResult(r)
			a.restoreBook()
		})
	}()
}

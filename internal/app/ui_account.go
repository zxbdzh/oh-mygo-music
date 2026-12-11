package app

import (
	"fmt"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
	"rsc.io/qr"
)

// mygoOpenFolders asks for folders of music with the native dialog.
func mygoOpenFolders(a *app) ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:             T("Add a Music Folder"),
		ButtonLabel:       T("Add"),
		Directory:         true,
		Multiple:          true,
		CreateDirectories: false,
	})
}

// signInDialog is signing in to a source. The source does it its own way, in
// the listener's browser or wherever, which can take minutes.
type signInDialog struct {
	open    bool
	lib     *library
	waiting bool
	gen     int // counts the ones started, to tell the last
	err     string
	prompt  music.SignInPrompt // what the source wants shown
	qr      *qr.Code           // prompt's QR, encoded

	// asked is when the dialog first showed this sign-in on its way, by the
	// view's clock, and last is the error of the one before. Until it has
	// gone on for signInSettle, the dialog shows what it did, as one that
	// answers at once would otherwise flash its wait, and move the dialog
	// for it, as the wait takes a line where an error may take two.
	asked time.Time
	last  string
}

const signInSettle = 250 * time.Millisecond

// loadAccount asks a source who is signed in.
func (a *app) loadAccount(lib *library) {
	if !lib.can("account") || lib.accountBusy || a.libOf(lib.id) != lib {
		return
	}
	lib.accountBusy = true
	epoch := lib.pageEpoch
	go func() {
		acc, err := lib.src.Account()
		a.post(func() {
			lib.accountBusy = false
			// 设置变更会换代个人缓存；旧查询只结束等待，再为当前平台重新确认身份。
			if epoch != lib.pageEpoch {
				a.loadAccount(lib)
				return
			}
			first := !lib.accountAsked
			lib.accountAsked = true
			if err != nil {
				a.problem(lib, err, T("Couldn't reach this plugin"), "Account")
				return
			}
			a.sourceResult(lib, "Account", err)
			was := lib.account
			lib.account = acc
			switch {
			case first && was == nil && acc != nil && lib.homeErr == "" && !lib.needsSignIn:
				// What it listed as it started was already this listener's, and
				// loading it again could only move it. But hearts asked about
				// before they were known are dropped as someone else's.
				lib.liked = nil
			case (was == nil) != (acc == nil), was != nil && acc != nil && was.ID != acc.ID:
				// 同一插件可能切换两个均已登录的平台，不能继续显示上一账号的个人列表。
				a.afterAccount(lib)
			}
			// 账号确认后，补上因身份未知而等待的全局收藏键。
			if acc != nil {
				a.resumeShortcutLike(lib)
			}
		})
	}()
}

// afterAccount loads anew what's personal to who listens to a source.
func (a *app) afterAccount(lib *library) {
	if a.pl != nil {
		a.pl.InvalidateSource(lib.id)
	}
	a.invalidateDownloads(lib.id)
	a.discardPagePositions(lib)
	lib.accountAsked = true
	lib.forget()
	lib.mine, lib.saved, lib.home, lib.recent = nil, nil, nil, nil
	lib.needsSignIn, lib.askedSignIn = false, false
	a.loadMine(lib)
	a.loadHome(lib)
	if a.route.src == lib.id {
		a.reload(a.route)
	}
}

// promptSignIn asks the listener to sign in to a source, showing the window it
// asks in. A source that has no accounts has nothing to ask.
func (a *app) promptSignIn(lib *library) {
	if !lib.can("signIn") {
		a.toast = Tf("%s isn't available right now", lib.name())
		return
	}
	a.showMain()
	a.signIn = signInDialog{open: true, lib: lib, gen: a.signIn.gen + 1}
}

// startSignIn signs in to the source asked about, off the main thread: it
// waits for the listener at the source. A sign-in that ends after they closed
// the dialog still counts.
func (a *app) startSignIn() {
	d := &a.signIn
	lib := d.lib
	if lib == nil || d.waiting {
		return
	}
	d.waiting, d.err, d.last = true, "", d.err
	d.prompt, d.qr = music.SignInPrompt{}, nil
	d.asked = time.Time{}
	gen := d.gen
	if a.signInOver != nil {
		a.signInOver.Store(a.win)
	}
	if p, ok := lib.src.(music.Prompter); ok {
		p.OnSignInPrompt(func(prompt music.SignInPrompt) {
			a.post(func() {
				if a.signIn.gen == gen {
					a.signInPrompted(prompt)
				}
			})
		})
	}
	go func() {
		var acc *music.Account
		var err error
		acc, err = lib.src.SignIn()
		a.post(func() {
			a.sourceResult(lib, "Sign In", err)
			current := a.signIn.gen == gen
			if current {
				a.signIn.waiting = false
			}
			if err != nil {
				log := err.Error()
				if current {
					a.signIn.err = log
				}
				return
			}
			if current {
				a.signIn.open = false
			}
			lib.account = acc
			a.afterAccount(lib)
			// Signed in to another source from the settings: that's the one they're
			// after. One finishing after they closed the dialog doesn't move them.
			if current && a.library != lib {
				a.switchSource(lib.id)
			}
		})
	}()
}

// signInPrompted shows what the source wants shown. A QR that can't be encoded
// leaves its text, which should say how else to go on.
func (a *app) signInPrompted(prompt music.SignInPrompt) {
	d := &a.signIn
	d.prompt, d.qr = prompt, nil
	if prompt.QR != "" {
		code, err := qr.Encode(prompt.QR, qr.M)
		if err != nil {
			d.err = err.Error()
			return
		}
		d.qr = code
	}
}

// signOut signs out of a source.
func (a *app) signOut(lib *library) {
	lib.account = nil
	a.afterAccount(lib)
	go func() {
		err := lib.src.SignOut()
		a.post(func() {
			if err != nil {
				a.actionFailed(lib, err, T("Couldn't sign out"), "Sign Out")
				return
			}
			a.sourceResult(lib, "Sign Out", nil)
		})
	}()
}

// signInDialog says which source the listener signs in to, while it waits for
// them there.
func (a *app) signInDialog(p palette) {
	c := ui.Current()
	d := &a.signIn
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep d.open in a *ui.Signal and pass it
	ui.DialogBase(&d.open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		// What it holds changes its height, and it follows at once: a spring
		// moved it, and its text with it, by fractions of a pixel for as long
		// as half a second after a sign-in failed.
		// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		panel.Style(style.Width(360)).Padding(24).Radius(18).Gap(10).
			Background(p.bg).Border(1, p.hairline).Shadow(0, 24, 60, -12, style.RGBA(0, 0, 0, 0.4)).
			Transition(ui.ElementTransition{Animation: &ui.Snappy, Colors: true, Enter: &ui.Motion{Scale: 0.94}, Exit: &ui.Motion{Scale: 0.96}})
		name := ""
		if d.lib != nil {
			name = d.lib.name()
		}
		ui.Text(Tf("Sign in to %s", name)).Style(style.FontSize(17), style.FontWeight(700))
		waiting := d.waiting
		if waiting && d.prompt.Text == "" && d.qr == nil {
			if d.asked.IsZero() {
				d.asked = c.Now()
			}
			if left := signInSettle - c.Now().Sub(d.asked); left > 0 {
				waiting = false
				// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
				c.After(left)
			}
		}
		text := T("You'll finish signing in with the plugin, on a page it opens.")
		switch {
		case d.err != "":
			text = d.err
		case waiting && d.prompt.Text != "":
			text = d.prompt.Text
		case waiting && d.lib != nil && a.signInPages[d.lib.id] != nil:
			text = T("Continue in the window that opened.")
		case waiting:
			text = T("Waiting for you to finish signing in…")
		case d.last != "":
			text = d.last
		}
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(text).Style(style.FontSize(13), style.TextColor(p.muted), style.LineHeight(1.45))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if code := d.qr; code != nil && waiting && d.err == "" {
			// On white whatever the appearance, for cameras to read it.
			ui.Row().Style(style.Justify(style.Center), style.Margin(6, 0, 2, 0)).Children(func() {
				ui.Box().Style(style.Width(208), style.Height(208), style.Radius(12), style.Background(style.Hex("#ffffff"))).
					Draw(func(pt *ui.Painter, r ui.Rect) { drawQR(pt, r, code, 14) })
			})
		}
		ui.Row().Style(style.Gap(10), style.Justify(style.End), style.Margin(8, 0, 0, 0)).Children(func() {
			// TODO(mygo 1.0): this handler changes d.open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			pillButton(nil, T("Cancel"), p.hover.Over(p.bg), p.text).Key("cancel").OnClick(func() {
				d.open = false
				// Its page goes too. Put away otherwise, the dialog leaves it to
				// finish signing in on.
				if d.lib != nil {
					a.closeSignInPage(d.lib.id)
				}
			})
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if !waiting && pillButton(nil, T("Sign In"), p.accent, p.onAccent).Key("ok").Clicked() {
				a.startSignIn()
			}
		})
	}).Key("sign-in")

}

// drawQR draws a QR code in r, as crisp squares inside a quiet zone of pad.
func drawQR(p *ui.Painter, r ui.Rect, code *qr.Code, pad float32) {
	n := code.Size
	cell := (min(r.W, r.H) - 2*pad) / float32(n)
	x0 := r.X + (r.W-cell*float32(n))/2
	y0 := r.Y + (r.H-cell*float32(n))/2
	ink := style.Hex("#141416")
	for y := range n {
		for x := range n {
			if code.Black(x, y) {
				// A hair larger, so neighbors join without seams.
				p.Fill(ui.Rect{X: x0 + float32(x)*cell, Y: y0 + float32(y)*cell, W: cell + 0.3, H: cell + 0.3}, ink, 0)
			}
		}
	}
}

// accountRow sits at the foot of the sidebar: who is signed in to the source,
// with a dropdown of the settings and signing out; or a way to sign in, if it
// has accounts; or else the way to the settings.
func (a *app) accountRow() {
	p := a.pal
	lib := a.library
	// As tall as what takes its place, and no way to sign in to whoever may be.
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if lib.account == nil && lib.accountUnknown() {
		s := a.pageShimmer()
		ui.Row().Key("account-unknown").Style(style.Height(40), style.Padding(0, 8, 0, 8), style.Gap(10), style.Align(style.Center)).Children(func() {
			s.bone(13).Style(style.Width(26), style.Height(26))
			s.text(13, 1.3).Style(style.Width(96))
		})
		return
	}
	b := ui.ButtonBase().Key("account").Style(style.Height(40), style.Padding(0, 8, 0, 8), style.Gap(10), style.Radius(10), style.Align(style.Center), style.Justify(style.Start)).FocusRing(false)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() || a.accountOpen && lib.account != nil {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Style(style.Background(p.hover))
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if lib.account == nil {
		a.accountOpen = false
		if lib.can("signIn") {
			label := Tf("Sign in to %s", lib.name())
			b.Label(label).Children(func() {
				// TODO(mygo 1.0): .Background(p.press) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(26), style.Height(26), style.Radius(13), style.Background(p.press), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(iconUser).Style(style.Width(14), style.Height(14), style.TextColor(p.muted))
				})
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(label).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			})
			b.OnClick(func() {
				a.promptSignIn(lib)
			})
			return
		}
		b.Label(T("Settings")).Children(func() {
			ui.Box().Style(style.Width(26), style.Height(26), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(iconSettings).Style(style.Width(15), style.Height(15), style.TextColor(p.muted))
			})
			// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(T("Settings")).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.muted))
		})
		b.OnClick(func() {
			a.openSettings()
		})
		return
	}
	acc := lib.account
	b.Label(acc.Name).Expanded(a.accountOpen).Children(func() {
		a.avatar(acc.ImageURL, 26, p.press)
		ui.Text(acc.Name).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		// TODO(mygo 1.0): .TextColor(p.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconUpDown).Style(style.Width(13), style.Height(13), style.TextColor(p.faint))
	})
	// TODO(mygo 1.0): this handler changes a.accountOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	b.OnClick(func() {
		a.accountOpen = !a.accountOpen
	})
	a.accountMenu(b)
}

// accountMenu drops up from the account row, as wide as it, in the colors
// of the volume popover: the listener's own page, if the source has one, and
// the settings, then signing out.
func (a *app) accountMenu(row ui.Element) {
	pop := popoverColors(a.pal.dark)
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep a.accountOpen in a *ui.Signal and pass it
	ui.PopoverBase(row, &a.accountOpen, func(panel ui.Element) {
		panel.AttachTo(row, style.AnchorTopStart, style.AnchorBottomStart).Margin(0, 0, 6, 0).Padding(5).Gap(1).
			Radius(12).Background(pop.fill).Border(0.5, pop.edge).Shadow(0, 8, 24, -4, style.RGBA(0, 0, 0, 0.2)).
			Role(ui.RoleMenu).FocusGroup(ui.Vertical).Label(T("Account"))
		if w := row.Bounds().W; w > 0 {
			panel.Style(style.Width(w))
		}
		shortcut := "Ctrl+,"
		if runtime.GOOS == "darwin" {
			shortcut = "⌘,"
		}
		first := true
		if acc := a.library.account; acc != nil && acc.Page != "" {
			first = false
			a.menuItem(iconUser, T("My Page"), "").AutoFocus().OnClick(func() {
				a.accountOpen = false
				a.openMyPage(a.library)
			})
		}
		settings := a.menuItem(iconSettings, T("Settings…"), shortcut)
		if first {
			settings.AutoFocus()
		}
		// TODO(mygo 1.0): this handler changes a.accountOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		settings.OnClick(func() {
			a.accountOpen = false
			a.openSettings()
		})
		// TODO(mygo 1.0): .Background(pop.edge) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Height(0.5), style.Margin(4, 8), style.Background(pop.edge))
		a.menuItem(iconSignOut, T("Sign Out"), "").OnClick(func() {
			a.accountOpen = false
			a.signOut(a.library)
		})
	}).Key("account-menu")

}

// openMyPage opens the listener's own page at lib, loaded anew each time: they
// follow and save on other pages, and it keeps up. What it had shows meanwhile.
func (a *app) openMyPage(lib *library) {
	r := route{page: pageBrowse, id: lib.account.Page, src: lib.id}
	a.open(r)
	a.loadBrowse(lib, r.id, true)
}

// menuItem is an item of a dropdown: an icon, its label, and the shortcut
// that does the same, if any.
func (a *app) menuItem(icon *ui.SVG, label, shortcut string) ui.Element {
	p := a.pal
	b := ui.ButtonBase().Key(label).Role(ui.RoleMenuItem).Label(label).Style(style.Height(30), style.Padding(0, 8, 0, 8), style.Gap(9), style.Radius(7), style.Align(style.Center), style.Justify(style.Start)).FocusRing(false)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() || b.FocusVisible() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Style(style.Background(p.press))
	}
	b.Children(func() {
		// TODO(mygo 1.0): .TextColor(p.muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon).Style(style.Width(15), style.Height(15), style.TextColor(p.muted))
		ui.Text(label).Style(style.FontSize(13), style.Grow(1))
		if shortcut != "" {
			// TODO(mygo 1.0): .TextColor(p.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(shortcut).Style(style.FontSize(12), style.TextColor(p.faint))
		}
	})
	return b
}

// avatar shows a listener's picture, round, over empty while it loads.
func (a *app) avatar(url string, size float32, empty style.Color) {
	bmp := bitmap(a.art.get(sized(url, int(size*3)), false))
	box := ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size/2), style.NoShrink(true))
	in := artIn(box, bmp)
	if in < 1 {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		box.Style(style.Background(empty))
	}
	box.Children(func() { artImage(bmp, size/2, in) })
}

// myPlaylists lists the listener's playlists under a header that opens
// and closes them: those they made, if mine, with a button to make one
// and a menu to rename them, or else with a menu to unsave them.
func (a *app) myPlaylists(title string, lists []music.Playlist, mine bool, collapsed *bool) {
	c := ui.Current()
	canCreate := mine && a.can("createPlaylist")
	if len(lists) == 0 && !canCreate {
		return
	}
	p := a.pal
	ui.Row().Key(fmt.Sprint("lists-", mine)).Style(style.Align(style.Center), style.Margin(18, 4, 6, 6)).Children(func() {
		b := ui.ButtonBase().Key("toggle").Style(style.Grow(1), style.Height(26), style.Padding(0, 4, 0, 4), style.Gap(6), style.Radius(6), style.Align(style.Center), style.Justify(style.Start)).Role(ui.RoleDisclosure).Label(title)
		// TODO(mygo 1.0): this handler changes *collapsed, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		b.OnClick(func() {
			*collapsed = !*collapsed
		})
		b.Expanded(!*collapsed)
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if b.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Style(style.Background(p.hover))
		}
		b.Children(func() {
			// TODO(mygo 1.0): .TextColor(p.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(title).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(p.faint), style.Grow(1))
			arrow := iconDown
			if *collapsed {
				arrow = iconForward
			}
			// TODO(mygo 1.0): .TextColor(p.faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(arrow).Style(style.Width(12), style.Height(12), style.TextColor(p.faint))
		})
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		if canCreate && iconButton(iconPlus, 13, p.faint, T("New Playlist")).Key("new").Style(style.Width(26), style.Height(26), style.Radius(6)).Clicked() {
			a.newPlaylist(nil)
		}
	})
	if *collapsed {
		return
	}
	for i := range lists {
		pl := &lists[i]
		selected := a.route.page == pagePlaylist && a.route.id == pl.ID && !a.nowPlaying
		b := ui.ButtonBase().Key(pl.ID).Style(style.Height(34), style.Padding(0, 8, 0, 8), style.Gap(10), style.Radius(8), style.Align(style.Center), style.Justify(style.Start)).FocusRing(false).Label(pl.Name)
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		switch {
		case selected:
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Style(style.Background(p.press))
		case b.Hovered():
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Style(style.Background(p.hover))
		}
		b.Children(func() {
			a.cover(pl.ImageURL, 80, 22, 5)
			ui.Text(pl.Name).Style(style.FontSize(13), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		})
		switch {
		case mine && pl.Fixed:
		case mine && (a.can("renamePlaylist") || a.can("deletePlaylist")):
			b.ContextMenu(func(m *ui.Menu) { a.playlistMenu(m, pl) })
		case !mine && a.can("savePlaylist"):
			b.ContextMenu(func(m *ui.Menu) {
				m.Item(T("Remove from Saved")).OnClick(func() {
					a.toggleSaved(*pl)
				})
			})
		}
		b.OnClick(func() {
			a.open(route{page: pagePlaylist, id: pl.ID})
		})
	}
}

// playlistMenu has what can be done with a playlist of the listener's, as far
// as the source can.
func (a *app) playlistMenu(m *ui.Menu, pl *music.Playlist) {
	// TODO(mygo 1.0): Chosen() is gone: run the code in .OnClick(func() { … })
	if a.can("renamePlaylist") && m.Item(T("Rename…")).Chosen() {
		a.startRename(pl)
	}
	if a.can("deletePlaylist") {
		if a.can("renamePlaylist") {
			m.Separator()
		}
		m.Item(T("Delete Playlist…")).OnClick(func() {
			a.confirmDelete(pl)
		})
	}
}

package app

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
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
	open    *ui.Signal[bool]
	rev     *ui.Signal[int]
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
	if lib.accountFailed {
		bump(a.pageRev)
	}
	epoch := lib.pageEpoch
	go func() {
		acc, err := lib.src.Account()
		a.post(func() {
			lib.accountBusy = false
			a.endRefresh("account")
			// 设置变更会换代个人缓存；旧查询只结束等待，再为当前平台重新确认身份。
			if epoch != lib.pageEpoch {
				a.loadAccount(lib)
				return
			}
			first := !lib.accountAsked
			lib.accountAsked, lib.accountFailed = true, err != nil
			defer a.resumeLikedRequests(lib)
			// 身份没确认时，后续手动重试不能代为执行之前的收藏按键。
			if pending := a.shortcutLikePending; pending != nil && pending.lib == lib && (err != nil || acc == nil) {
				a.shortcutLikePending = nil
			}
			if err != nil {
				a.problem(lib, err, T("Couldn't reach this plugin"), "Account")
				bump(a.pageRev)
				return
			}
			a.sourceResult(lib, "Account", err)
			was := lib.account
			lib.account = acc
			a.deviceChanged()
			a.listeningAccount(lib, true)
			defer a.restoreCollections()
			bump(a.pageRev)
			switch {
			case first && was == nil && acc != nil && lib.homeErr == "" && !lib.needsSignIn:
				// What it listed as it started was already this listener's, and
				// loading it again could only move it. But hearts asked about
				// before they were known are dropped as someone else's.
				lib.liked = nil
				clear(lib.likesPending)
				clear(lib.likesFailed)
				bump(a.likesRev)
				a.syncPlaylistIndex(lib)
				a.restoreLikedCache(lib)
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
	if lib.id == "qqmusic" {
		a.leaveQQReport()
		lib.qqReconfirm = true
	}
	defer a.restoreCollections()
	defer bump(a.pageRev)
	defer bump(a.likesRev)
	if a.library == lib && a.accountOpen != nil {
		a.accountOpen.Set(false)
	}
	if a.pl != nil {
		a.pl.InvalidateSource(lib.id)
	}
	a.invalidateDownloads(lib.id)
	a.discardPagePositions(lib)
	lib.accountAsked, lib.accountFailed = true, false
	lib.forget()
	lib.mine, lib.saved, lib.home, lib.recent = nil, nil, nil, nil
	lib.needsSignIn, lib.askedSignIn = false, false
	a.restoreLikedCache(lib)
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
		a.say(Tf("%s isn't available right now", lib.name()))
		return
	}
	a.showMain()
	open := ensureSignal(&a.signIn.open)
	a.signIn = signInDialog{open: open, rev: ui.NewSignal(0), lib: lib, gen: a.signIn.gen + 1}
	open.Set(true)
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
	bump(d.rev)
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
				defer bump(a.signIn.rev)
			}
			if err != nil {
				log := err.Error()
				if current {
					a.signIn.err = log
				}
				return
			}
			if current {
				ensureSignal(&a.signIn.open).Set(false)
			}
			lib.account = acc
			a.deviceChanged()
			a.afterAccount(lib)
			a.listeningAccount(lib, true)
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
	defer bump(d.rev)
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
	a.listeningAccount(lib, false)
	lib.account = nil
	a.afterAccount(lib)
	go func() {
		err := lib.src.SignOut()
		a.post(func() {
			if err != nil {
				a.actionFailed(lib, err, T("Couldn't sign out"), "Sign Out")
				return
			}
			a.listeningAccount(lib, true)
			a.sourceResult(lib, "Sign Out", nil)
		})
	}()
}

// signInDialog says which source the listener signs in to, while it waits for
// them there.
func (a *app) signInDialog(p palette) {
	c := ui.Current()
	d := &a.signIn
	a.dialog(ensureSignal(&d.open), func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.35)))
		// What it holds changes its height, and it follows at once: a spring
		// moved it, and its text with it, by fractions of a pixel for as long
		// as half a second after a sign-in failed.
		panel.Style(style.Width(360), style.Padding(24), style.Radius(18), style.Gap(10),
			style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline), style.Shadow(style.BoxShadow{Y: 24, Blur: 60, Spread: -12, Color: style.RGBA(0, 0, 0, 0.4)})).Style(style.Enter(style.Scale(0.94)), style.Exit(style.Scale(0.96)), ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true}))
		name := ""
		if d.lib != nil {
			name = d.lib.name()
		}
		ui.Text(Tf("Sign in to %s", name)).Style(style.FontSize(17), style.FontWeight(700))
		rev := ensureSignal(&d.rev)
		// 短时间内连续失败时保留原文字节点，避免提示重新布局时跳动。
		ui.Watch(rev.Get, func(_, _ int) {
			if d.waiting && d.prompt.Text == "" && d.qr == nil && d.asked.IsZero() {
				d.asked = c.Now()
			}
			if d.waiting && !d.asked.IsZero() {
				scheduleIn(rev, signInSettle-c.Now().Sub(d.asked))
			}
		})
		showWait := func() bool {
			rev.Get()
			return d.waiting && (d.prompt.Text != "" || d.qr != nil || !d.asked.IsZero() && c.Now().Sub(d.asked) >= signInSettle)
		}
		ui.Text(func() string {
			waiting := showWait()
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
			return text
		}).Style(style.FontSize(13), style.TextColor(p.muted), style.LineHeight(1.45))
		ui.DynamicOn(rev.Get, func(int) {
			waiting := showWait()
			if code := d.qr; code != nil && waiting && d.err == "" {
				// On white whatever the appearance, for cameras to read it.
				ui.Row().Style(style.Justify(style.Center), style.Margin(6, 0, 2, 0)).Children(func() {
					ui.Box().Style(style.Width(208), style.Height(208), style.Radius(12), style.Background(style.Hex("#ffffff"))).
						Draw(func(pt *ui.Painter, r ui.Rect) { drawQR(pt, r, code, 14) })
				})
			}
			ui.Row().Style(style.Gap(10), style.Justify(style.End), style.Margin(8, 0, 0, 0)).Children(func() {
				pillButton(nil, T("Cancel"), p.hover.Over(p.bg), p.text).Key("cancel").OnClick(func() {
					ensureSignal(&d.open).Set(false)
					// Its page goes too. Put away otherwise, the dialog leaves it to
					// finish signing in on.
					if d.lib != nil {
						a.closeSignInPage(d.lib.id)
					}
				})
				if !waiting {
					pillButton(nil, T("Sign In"), p.accent, p.onAccent).Key("ok").OnClick(func() {
						a.startSignIn()
					})
				}
			})
		})
	})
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

// 顶栏只显示当前音源的账号操作，设置入口固定在侧栏底部。
func (a *app) accountRow() {
	lib, p := a.library, a.pal
	if lib.account == nil {
		switch {
		case lib.accountUnknown() && (!lib.accountFailed || lib.accountBusy):
			a.pageShimmer().bone(14).Style(style.Width(28), style.Height(28))
		case lib.accountUnknown():
			label := T("Recheck account")
			iconButtonWith(func() { refreshIcon(16, a.refreshing("account")) }, 16, p.accent, label).Tooltip(label).Disabled(a.refreshing("account")).OnClick(func() {
				if a.beginRefresh("account") {
					a.loadAccount(lib)
				}
			})
		case lib.can("signIn"):
			label := Tf("Sign in to %s", lib.name())
			b := iconButton(iconUser, 16, p.muted, label).OnClick(func() { a.promptSignIn(lib) })
			a.accountHint(b, lib, label)
		}
		return
	}
	acc := lib.account
	b := pressGlass(ui.ButtonBase(), 16).Key("account").Label(acc.Name).Tooltip(acc.Name).Expanded(a.accountOpen.Peek()).
		Style(style.Width(32), style.Height(32), style.Radius(16), style.Align(style.Center), style.Justify(style.Center), style.Hover(style.Background(p.hover)))
	b.Children(func() {
		if acc.ImageURL == "" {
			ui.Icon(iconUser).Style(style.Width(16), style.Height(16), style.TextColor(p.text))
			return
		}
		a.avatar(acc.ImageURL, 28, p.press)
	})
	b.OnClick(func() { a.accountOpen.Set(!a.accountOpen.Peek()) })
	a.accountHint(b, lib, acc.Name)
	a.accountMenu(b)
}

// 菜单从头像下方展开，固定宽度以容纳账号名和快捷键。
func (a *app) accountMenu(row ui.Element) {
	pop := popoverColors(a.pal.dark)
	a.popover(row, a.accountOpen, func(panel ui.Element) {
		panel.Style(style.Margin(0, 0, 6, 0), style.Padding(5), style.Gap(1),
			style.Radius(12), style.Background(pop.fill), style.BorderWidth(0.5), style.BorderColor(pop.edge),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: -4, Color: style.RGBA(0, 0, 0, 0.2)}),
		).Role(ui.RoleMenu).FocusGroup(ui.Vertical).Label(T("Account"))
		panel.Style(style.Width(192))
		if acc := a.library.account; acc != nil {
			ui.Text(acc.Name).Style(style.Margin(5, 9), style.TextColor(a.pal.muted), style.FontSize(13), style.SingleLine(true))
		}
		shortcut := "Ctrl+,"
		if runtime.GOOS == "darwin" {
			shortcut = "⌘,"
		}
		first := true
		if acc := a.library.account; acc != nil && acc.Page != "" {
			first = false
			a.menuItem(iconUser, T("My Page"), "").AutoFocus().OnClick(func() {
				a.accountOpen.Set(false)
				a.openMyPage(a.library)
			})
		}
		settings := a.menuItem(iconSettings, T("Settings…"), shortcut)
		if first {
			settings.AutoFocus()
		}
		settings.OnClick(func() {
			a.accountOpen.Set(false)
			a.openSettings()
		})
		ui.Box().Style(style.Height(0.5), style.Margin(4, 8), style.Background(pop.edge))
		a.menuItem(iconSignOut, T("Sign Out"), "").OnClick(func() {
			a.accountOpen.Set(false)
			a.signOut(a.library)
		})
		panel.Key("account-menu")
	}, popoverPlace(ui.SideBottom, style.End))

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
	b := pressGlass(ui.ButtonBase(), 7).Key(label).Role(ui.RoleMenuItem).Label(label).Style(style.Height(30), style.Padding(0, 8, 0, 8), style.Gap(9), style.Radius(7), style.Align(style.Center), style.Justify(style.Start)).FocusRing(false)
	b.Style(style.Hover(style.Background(p.press)), style.FocusVisible(style.Background(p.press)))
	b.Children(func() {
		ui.Icon(icon).Style(style.Width(15), style.Height(15), style.TextColor(p.muted))
		ui.Text(label).Style(style.FontSize(13), style.Grow(1))
		if shortcut != "" {
			ui.Text(shortcut).Style(style.FontSize(12), style.TextColor(p.faint))
		}
	})
	return b
}

// avatar shows a listener's picture, round, over empty while it loads.
func (a *app) avatar(url string, size float32, empty style.Color) {
	bmp := ui.NewMemo(func() *ui.Bitmap { return bitmap(a.art.watch(sized(url, int(size*3)), false)) })
	box := ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size/2), style.NoShrink(true))
	in := artIn(bmp.Get)
	box.Style(style.Background(func() style.Color {
		if in.Get() < 1 {
			return empty
		}
		return style.Transparent
	}))
	box.Children(func() { artImage(bmp.Get, size/2, in) })
}

// myPlaylists lists the listener's playlists under a header that opens
// and closes them: those they made, if mine, with a button to make one, a
// filter, and a menu to rename, pin or unsave them.
func (a *app) myPlaylists(title string, lists []music.Playlist, mine bool, collapsed *bool, filter *string) {
	canCreate := mine && a.can("createPlaylist")
	if len(lists) == 0 && !canCreate {
		return
	}
	p := a.pal
	// 折叠只更换下方的列表，标题保留焦点，回车可以再次展开。
	expanded := ui.NewSignal(!*collapsed)
	label := T("Filter Saved Playlists")
	if mine {
		label = T("Filter My Playlists")
	}
	searching := ui.NewSignal(*filter != "")
	// 仅主动点搜索时聚焦，不让页面刷新或切换音源抢走输入焦点。
	focusSearch := false
	ui.Row().Key(fmt.Sprint("lists-", mine)).Style(style.Align(style.Center), style.MarginTop(sidebarSize(12, 6)), style.PaddingTop(sidebarSize(9, 5)),
		style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.hairline), style.MarginBottom(sidebarSize(4, 2)), style.MarginX(4)).Children(func() {
		b := pressGlass(ui.ButtonBase(), 6).Key("toggle").Style(style.Grow(1), style.MinWidth(0), style.Height(26), style.PaddingX(4), style.Gap(5), style.Radius(6), style.Align(style.Center), style.Justify(style.Start)).Role(ui.RoleDisclosure).Label(title)
		b.OnClick(func() {
			*collapsed = !*collapsed
			expanded.Set(!*collapsed)
		})
		b.Expanded(expanded)
		b.Style(style.Hover(style.Background(p.hover)))
		b.Children(func() {
			ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.muted), style.MinWidth(0), style.Shrink(1), style.SingleLine(true)).TooltipTruncated()
			ui.Icon(func() *ui.SVG {
				if expanded.Get() {
					return iconDown
				}
				return iconForward
			}).Style(style.Width(12), style.Height(12), style.TextColor(p.faint))
		})
		if len(lists) > 0 {
			ui.Show(func() bool { return !expanded.Get() || !searching.Get() }, func() {
				iconButton(iconSearch, 14, p.muted, label).Key("search").Style(style.Width(26), style.Height(26), style.Radius(6)).OnClick(func() {
					focusSearch = true
					*collapsed = false
					expanded.Set(true)
					searching.Set(true)
				})
			})
		}
		if canCreate {
			iconButton(iconPlus, 13, p.faint, T("New Playlist")).Key("new").Style(style.Width(26), style.Height(26), style.Radius(6)).OnClick(func() {
				a.newPlaylist(nil)
			})
		}
	})
	ui.Show(expanded, func() {
		// 输入时只重建下面的行，输入框本身留着焦点和内容。
		query := ui.NewSignal(*filter)
		if len(lists) > 0 {
			ui.Show(searching, func() {
				a.filterField(p, 28).Style(style.Margin(2, 4, 4, 4)).Children(func() {
					in := filterInput(p, query, label, func() { *filter = query.Peek() }, func() { searching.Set(false) })
					in.Key(fmt.Sprint("filter-", mine)).Style(style.FontSize(12))
					if focusSearch {
						in.AutoFocus()
						focusSearch = false
					}
				})
			})
		}
		var pins []string
		if mine {
			pins = a.pinsOf()
		}
		// 只跟过滤词重建，打字以外的刷新仍由侧栏整体重建处理。
		ui.DynamicOn(func() string { return strings.TrimSpace(query.Get()) }, func(q string) {
			shown := pinnedFirst(lists, pins)
			if q = strings.ToLower(q); q != "" {
				var matched []music.Playlist
				for _, pl := range shown {
					if playlistMatch(q, pl.Name) {
						matched = append(matched, pl)
					}
				}
				shown = matched
			}
			if len(shown) == 0 && q != "" {
				ui.Text(T("No playlists found")).Style(style.FontSize(12), style.TextColor(p.faint), style.PaddingX(sidebarSize(8, 7)))
				return
			}
			for i := range shown {
				pl := a.library.playlistDisplay(&shown[i])
				selected := a.route.page == pagePlaylist && a.route.id == pl.ID ||
					a.route.page == pageLiked && mine && a.library.neteaseLikedPlaylist(pl.ID)
				b := ui.ButtonBase().Key(pl.ID).Style(style.Height(sidebarSize(38, 34)), style.PaddingX(sidebarSize(8, 7)), style.Gap(sidebarSize(8, 7)), style.Radius(7), style.Align(style.Center), style.Justify(style.Start)).Label(pl.Name).TooltipTruncated()
				b.Style(style.Pressed(style.Scale(0.987)), roundBtnTransition)
				// 曲目行拖到自己的歌单上松手就加入：固定歌单和已保存的歌单不收。
				droppable := mine && !pl.Fixed && a.can("addToPlaylist")
				over := ui.NewSignal("")
				if droppable {
					lib, epoch := a.library, a.pageEpoch
					accept := func(tr *music.Track) bool {
						return tr != nil && tr.ID != "" && a.library == lib && a.libraryCurrent(lib, epoch) && !lib.signedOut() && (tr.Source == "" || tr.Source == lib.id)
					}
					b.OnDrop(func(tr *music.Track, _ ui.Point) {
						if accept(tr) {
							a.addTo(lib, pl.ID, tr)
						}
					})
					b.OnDragOver(func(tr *music.Track, in bool) {
						switch {
						case !in || !accept(tr):
							over.Set("")
						case playlistHasTracks(lib, *pl, []music.Track{*tr}):
							over.Set(T("Already added"))
						default:
							// 来源负责最终排序，不能把没有位置参数的写入说成置顶或追加。
							over.Set(T("Add to Playlist"))
						}
					})
				}
				if selected {
					a.navSelection(b)
					if a.revealPlaylist {
						a.revealPlaylist = false
						// 把吸顶行占用的高度一起露出来；点击已经可见的歌单不会跳到正中。
						b.Children(func() {
							ui.Box().Style(style.Position(style.Absolute), style.Top(sidebarSize(-58, -48)), style.Left(0), style.Right(0), style.Bottom(0)).PassThrough(true).ScrollIntoView(ui.ScrollIntoViewOptions{})
						})
					}
				} else {
					pressGlass(b, 7).Style(style.TextColor(p.text), style.Hover(style.Background(p.hover)))
				}
				b.Children(func() {
					if droppable {
						fadeLayer(p.accent.Alpha(0.16), func() bool { return over.Get() != "" }, 7)
						ui.DynamicOn(over.Get, func(label string) {
							if label != "" {
								a.dropBadge(b, label+" · "+pl.Name, false)
							}
						})
					}
					// InView 在首帧画完才更新。切页重建时先用已有封面；未缓存的仍只在视口附近加载。
					slot := ui.Box().Style(style.Width(26), style.Height(26), style.NoShrink(true))
					a.playlistHint(slot, a.library, pl)
					slot.Children(func() {
						cover := func() { a.cover(pl.ImageURL, 80, 26, 5) }
						if pl.ImageURL == "" || a.art.art[sized(pl.ImageURL, 80)] != nil {
							cover()
							return
						}
						near := slot.InView(ui.InViewOptions{Margin: style.Pad(200, 0, 200, 0)})
						ui.Show(near.Get, cover)
					})
					ui.Text(pl.Name).Style(style.FontSize(13), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				})
				b.ContextMenu(func(m *ui.Menu) { a.playlistMenu(m, pl) })
				b.OnClick(func() {
					a.open(route{page: pagePlaylist, id: pl.ID})
				})
			}
		})
	})
}

// 从侧栏、推荐卡片或详情加入的都是整张歌单，不能受当前页筛选影响。
func (a *app) queuePlaylistItem(m *ui.Menu, lib *library, id string) {
	// 不为菜单展开触发分页。只有已经完整加载的歌单才给出确切的重复数。
	var tracks []music.Track
	if lib.neteaseLikedPlaylist(id) && lib.likedComplete() {
		tracks = lib.likedList
	} else if pl := lib.playlists[id]; pl != nil && (pl.TrackCount == len(pl.Tracks) || !lib.can("playlistTracks")) {
		tracks = pl.Tracks
	}
	matches := a.queuedMatches(lib.id, tracks)
	m.Item(T("Add to Queue")).Icon(menuIcon(iconEnqueue)).Tooltip(a.queueMenuHint(false, matches)).Disabled(lib.queuingPl[id] || id == "").OnClick(func() {
		a.queuePlaylist(lib, id)
	})
}

func (a *app) playlistMenu(m *ui.Menu, pl *music.Playlist) {
	id := pl.ID
	a.queuePlaylistItem(m, a.library, id)
	lib := a.library
	if lib.playlistSummary(id) != nil && lib.listener() != "" && lib.can("playlist") {
		epoch, who := lib.pageEpoch, lib.listener()
		m.Item(T("Refresh")).Icon(menuIcon(iconRefresh)).OnClick(func() {
			if lib != a.library || !a.libraryCurrent(lib, epoch) || lib.listener() != who || lib.playlistSummary(id) == nil {
				return
			}
			idx := a.preparePlaylistIndex(lib)
			idx.opened[id], idx.refresh[id], idx.full[id] = true, true, true
			a.checkPlaylistIndex(lib, false)
		})
	}
	if loaded := a.playlists[id]; a.extendedAI && loaded != nil && len(loaded.Tracks) > 0 && !isBooks(a.library) {
		m.Item(T("Organize with AI…")).Icon(menuIcon(iconSparkles)).OnClick(func() { a.openOrganizer(loaded) })
	}
	mine := a.editable(id)
	if mine == nil {
		if a.isSaved(pl) && a.can("savePlaylist") {
			m.Item(T("Remove from Saved")).OnClick(func() { a.toggleSaved(*pl) })
		}
		return
	}
	pl = mine
	m.Separator()
	pins := a.pinsOf()
	at := slices.Index(pins, pl.ID)
	if at > 0 {
		m.Item(T("Move Up")).Icon(menuIcon(iconUpDown)).OnClick(func() {
			a.movePin(pl.ID, -1)
		})
	}
	if at >= 0 && at+1 < len(pins) {
		m.Item(T("Move Down")).Icon(menuIcon(iconUpDown)).OnClick(func() {
			a.movePin(pl.ID, 1)
		})
	}
	if at >= 0 {
		m.Item(T("Unpin")).OnClick(func() {
			a.pinPlaylist(pl.ID, false)
		})
	} else {
		m.Item(T("Pin to Top")).OnClick(func() {
			a.pinPlaylist(pl.ID, true)
		})
	}
	if a.can("renamePlaylist") || a.can("deletePlaylist") {
		m.Separator()
	}
	if a.can("renamePlaylist") {
		m.Item(T("Rename…")).OnClick(func() {
			a.startRename(pl)
		})
	}
	if a.can("deletePlaylist") {
		m.Item(T("Delete Playlist…")).OnClick(func() {
			a.confirmDelete(pl)
		})
	}
}

// pinsOf 是当前音源置顶的自建歌单，按显示顺序。
func (a *app) pinsOf() []string {
	return a.settings.PlaylistPins[a.library.id]
}

// setPins 记下当前音源的置顶顺序，立即写盘：置顶只在本机，跨重启保留。
func (a *app) setPins(pins []string) {
	all := make(map[string][]string, len(a.settings.PlaylistPins)+1)
	for id, p := range a.settings.PlaylistPins {
		all[id] = p
	}
	if len(pins) == 0 {
		delete(all, a.library.id)
	} else {
		all[a.library.id] = pins
	}
	a.settings.PlaylistPins = all
	a.settings.save()
	bump(a.pageRev)
}

// pinPlaylist 置顶歌单或取消置顶；新置顶的排在已有置顶之后。
func (a *app) pinPlaylist(id string, pin bool) {
	pins := slices.Clone(a.pinsOf())
	if !pin {
		if i := slices.Index(pins, id); i >= 0 {
			a.setPins(slices.Delete(pins, i, i+1))
		}
		return
	}
	if !slices.Contains(pins, id) {
		a.setPins(append(pins, id))
	}
}

// movePin 在置顶区里上移或下移一位，不越过置顶区。
func (a *app) movePin(id string, by int) {
	pins := slices.Clone(a.pinsOf())
	at := slices.Index(pins, id)
	to := at + by
	if at < 0 || to < 0 || to >= len(pins) {
		return
	}
	pins[at], pins[to] = pins[to], pins[at]
	a.setPins(pins)
}

// pinnedFirst 把置顶的歌单按置顶顺序排在前面，其余照音源给的顺序；置顶里
// 找不到或重复的 ID 跳过。
func pinnedFirst(lists []music.Playlist, pins []string) []music.Playlist {
	if len(pins) == 0 {
		return lists
	}
	out := make([]music.Playlist, 0, len(lists))
	seen := make(map[string]bool, len(pins))
	for _, id := range pins {
		if seen[id] {
			continue
		}
		if i := slices.IndexFunc(lists, func(pl music.Playlist) bool { return pl.ID == id }); i >= 0 {
			seen[id] = true
			out = append(out, lists[i])
		}
	}
	for _, pl := range lists {
		if !seen[pl.ID] {
			out = append(out, pl)
		}
	}
	return out
}
